package project

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

const (
	MixArtifactPrefix = "render:"
	mixArtifactSchema = `CREATE TABLE IF NOT EXISTS mix_artifacts (
		id TEXT PRIMARY KEY,
		digest TEXT NOT NULL,
		stage TEXT NOT NULL,
		manifest TEXT NOT NULL
	) STRICT`
)

var (
	ErrMixArtifactMissing = errors.New("render artifact is not in this project")
	ErrMixArtifactStore   = errors.New("cannot access retained render audio")
)

type MixStage string

const (
	MixPreview MixStage = "preview"
	MixRender  MixStage = "render"
	MixMaster  MixStage = "master"
)

type MixArtifact struct {
	Ref      string    `json:"ref"`
	Digest   string    `json:"digest"`
	Stage    MixStage  `json:"stage"`
	Manifest MixReport `json:"manifest"`
}

func (p *Project) SaveSceneMix(mix SceneMix, stage MixStage) (MixArtifact, error) {
	artifact := MixArtifact{Stage: stage}
	temp := "mix-stage-" + rand.Text()
	digest := sha256.New()
	err := p.stageMedia(temp, func(file *os.File) error {
		report, err := mix.Render(io.MultiWriter(file, digest))
		if err != nil {
			return err
		}
		if stage == MixMaster && report.Overloads != 0 {
			return sceneProblem(ErrMixOverload, mix.Scene, fmt.Sprintf("peak %.6g across %d overloaded samples", report.Peak, report.Overloads))
		}
		artifact.Manifest = report
		return nil
	})
	if errors.Is(err, ErrMixOverload) {
		return MixArtifact{}, err
	}
	if err != nil {
		return MixArtifact{}, fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	defer p.metadata.Remove(temp)
	artifact.Digest = fmt.Sprintf("%x", digest.Sum(nil))
	record, err := json.Marshal(artifact)
	if err != nil {
		return MixArtifact{}, err
	}
	id := fmt.Sprintf("%x", sha256.Sum256(record))
	artifact.Ref = MixArtifactPrefix + id
	manifest, err := json.Marshal(artifact.Manifest)
	if err != nil {
		return MixArtifact{}, err
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return MixArtifact{}, err
	}
	defer tx.close()
	if _, err := tx.Exec(mixArtifactSchema); err != nil {
		return MixArtifact{}, err
	}
	if _, err := tx.Exec(`INSERT INTO mix_artifacts (id, digest, stage, manifest) VALUES (?, ?, ?, ?)
		ON CONFLICT (id) DO NOTHING`, id, artifact.Digest, artifact.Stage, string(manifest)); err != nil {
		return MixArtifact{}, err
	}
	// An uncut PCM16 master can be byte-identical to its retained original.
	// Both catalog references can then use the same immutable WAV.
	if artifact.Digest != mix.SourceDigest || p.verifyMedia(recordingMediaName(artifact.Digest, "wav"), artifact.Digest) != nil {
		if err := p.publishMedia(temp, mixWAVName(artifact.Digest), artifact.Digest); err != nil {
			return MixArtifact{}, fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return MixArtifact{}, err
	}
	return artifact, nil
}

func mixWAVName(digest string) string { return "mix-" + digest + ".wav" }

func (p *Project) ExportSceneMix(ref, path string) (Identity, error) {
	id, ok := strings.CutPrefix(ref, MixArtifactPrefix)
	if !ok || !validMediaDigest(id) {
		return Identity{}, sceneProblem(ErrMixArtifactMissing, ref, "use a reference from cue render or cue master")
	}
	identity, digest, err := p.mixArtifactDigest(id)
	if errors.Is(err, ErrMixArtifactMissing) {
		return Identity{}, sceneProblem(err, ref, "use a render reference from this project")
	}
	if err != nil {
		return Identity{}, err
	}
	if !validMediaDigest(digest) {
		return Identity{}, sceneProblem(ErrMixArtifactStore, ref, "invalid stored WAV digest")
	}
	file, err := p.openStoredMedia(mixWAVName(digest))
	if errors.Is(err, fs.ErrNotExist) {
		file, err = p.openStoredMedia(recordingMediaName(digest, "wav"))
	}
	if err != nil {
		return Identity{}, sceneProblem(ErrMixArtifactStore, ref, err.Error())
	}
	defer file.Close()
	err = WriteAudioExport(path, func(w io.Writer) error {
		actual := sha256.New()
		if _, err := io.Copy(io.MultiWriter(w, actual), file); err != nil {
			return err
		}
		if fmt.Sprintf("%x", actual.Sum(nil)) != digest {
			return sceneProblem(ErrMixArtifactStore, ref, "the retained WAV differs from its digest")
		}
		return nil
	})
	if err != nil && !errors.Is(err, ErrMixArtifactStore) {
		err = exportDestinationError(path, err)
	}
	return identity, err
}

func (p *Project) mixArtifactDigest(id string) (Identity, string, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, "", err
	}
	if tx == nil {
		return Identity{}, "", ErrMixArtifactMissing
	}
	defer tx.close()
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'mix_artifacts' AND type = 'table')`).Scan(&exists); err != nil {
		return Identity{}, "", err
	}
	if !exists {
		return Identity{}, "", ErrMixArtifactMissing
	}
	var digest string
	err = tx.QueryRow(`SELECT digest FROM mix_artifacts WHERE id = ?`, id).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, "", ErrMixArtifactMissing
	}
	if err != nil {
		return Identity{}, "", err
	}
	identity, err := tx.identity(p.initial)
	return identity, digest, err
}
