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
	"maps"
	"os"
	"slices"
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

type MixArtifactRef struct {
	Ref    string `json:"ref"`
	Digest string `json:"digest"`
}

type MixArtifact struct {
	MixArtifactRef
	Stage    MixStage  `json:"stage"`
	Manifest MixReport `json:"manifest"`
}

type MixArtifacts struct {
	MixArtifact
	Stems map[string]MixArtifactRef `json:"stems,omitempty"`
}

func (p *Project) SaveSceneMix(mix SceneMix, stage MixStage) (MixArtifacts, error) {
	var result MixArtifacts
	result.Stage = stage
	staged := make(map[string]string)
	defer func() {
		for name := range staged {
			p.metadata.Remove(name)
		}
	}()
	stageWAV := func(write func(io.Writer) error) (MixArtifactRef, error) {
		temp := "mix-stage-" + rand.Text()
		digest := sha256.New()
		if err := p.stageMedia(temp, func(file *os.File) error {
			return write(io.MultiWriter(file, digest))
		}); err != nil {
			if errors.Is(err, ErrMixOverload) {
				return MixArtifactRef{}, err
			}
			return MixArtifactRef{}, fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
		}
		ref := MixArtifactRef{Digest: fmt.Sprintf("%x", digest.Sum(nil))}
		staged[temp] = ref.Digest
		record, err := json.Marshal(MixArtifact{MixArtifactRef: ref, Stage: stage, Manifest: result.Manifest})
		if err != nil {
			return MixArtifactRef{}, err
		}
		ref.Ref = fmt.Sprintf("%s%x", MixArtifactPrefix, sha256.Sum256(record))
		return ref, nil
	}
	master, err := stageWAV(func(w io.Writer) error {
		report, err := mix.Render(w)
		if err != nil {
			return err
		}
		if stage == MixMaster && report.Overloads != 0 {
			return sceneProblem(ErrMixOverload, mix.Scene, fmt.Sprintf("peak %.6g across %d overloaded samples", report.Peak, report.Overloads))
		}
		result.Manifest = report
		return nil
	})
	if err != nil {
		return MixArtifacts{}, err
	}
	result.MixArtifactRef = master
	refs := []MixArtifactRef{master}
	if mix.layered != nil && len(mix.layered.stems) != 0 {
		result.Stems = map[string]MixArtifactRef{"master": master}
		for _, name := range slices.Sorted(maps.Keys(mix.layered.stems)) {
			if name == "master" {
				continue
			}
			artifact, err := stageWAV(mix.layered.stems[name].WriteWAV)
			if err != nil {
				return MixArtifacts{}, err
			}
			result.Stems[name] = artifact
			refs = append(refs, artifact)
		}
	}
	manifest, err := json.Marshal(result.Manifest)
	if err != nil {
		return MixArtifacts{}, err
	}
	err = p.publishMixArtifacts(staged, mix.SourceDigest, func(tx *catalogTx) error {
		return tx.recordMixArtifacts(refs, stage, manifest)
	})
	if err != nil {
		return MixArtifacts{}, err
	}
	return result, nil
}

func (tx *catalogTx) recordMixArtifacts(refs []MixArtifactRef, stage MixStage, manifest []byte) error {
	if _, err := tx.Exec(mixArtifactSchema); err != nil {
		return err
	}
	for _, ref := range refs {
		id := strings.TrimPrefix(ref.Ref, MixArtifactPrefix)
		if _, err := tx.Exec(`INSERT INTO mix_artifacts (id, digest, stage, manifest) VALUES (?, ?, ?, ?)
			ON CONFLICT (id) DO NOTHING`, id, ref.Digest, stage, string(manifest)); err != nil {
			return err
		}
	}
	return nil
}

func (p *Project) publishMixArtifacts(staged map[string]string, originalDigest string, record func(*catalogTx) error) error {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return err
	}
	defer tx.close()
	var published []string
	committed := false
	defer func() {
		if !committed {
			for _, name := range published {
				p.metadata.Remove(name)
			}
		}
	}()
	if err := record(tx); err != nil {
		return err
	}
	for temp, digest := range staged {
		// An uncut PCM16 render may share its original's immutable bytes.
		if digest == originalDigest && p.verifyMedia(recordingMediaName(digest, "wav"), digest) == nil {
			continue
		}
		name := mixWAVName(digest)
		created, err := p.linkMedia(temp, name, digest)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
		}
		if created {
			published = append(published, name)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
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
	file, err := p.openRenderWAV(ref, digest)
	if err != nil {
		return Identity{}, err
	}
	defer file.Close()
	err = WriteAudioExport(path, func(w io.Writer) error {
		return copyRenderWAV(w, file, ref, digest)
	})
	if err != nil && !errors.Is(err, ErrMixArtifactStore) {
		err = exportDestinationError(path, err)
	}
	return identity, err
}

func (p *Project) openRenderWAV(ref, digest string) (*os.File, error) {
	if !validMediaDigest(digest) {
		return nil, sceneProblem(ErrMixArtifactStore, ref, "invalid stored WAV digest")
	}
	file, err := p.openStoredMedia(mixWAVName(digest))
	if errors.Is(err, fs.ErrNotExist) {
		file, err = p.openStoredMedia(recordingMediaName(digest, "wav"))
	}
	if err != nil {
		return nil, sceneProblem(ErrMixArtifactStore, ref, err.Error())
	}
	return file, nil
}

func copyRenderWAV(dst io.Writer, src io.Reader, ref, digest string) error {
	actual := sha256.New()
	if _, err := io.Copy(io.MultiWriter(dst, actual), src); err != nil {
		return err
	}
	if fmt.Sprintf("%x", actual.Sum(nil)) != digest {
		return sceneProblem(ErrMixArtifactStore, ref, "the retained WAV differs from its digest")
	}
	return nil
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
