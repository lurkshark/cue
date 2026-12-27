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

	"github.com/lurkshark/cue/packages/cue/internal/media"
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
	names := []string{media.MasterStem}
	write := func(writers map[string]io.Writer) (MixReport, error) {
		report, err := mix.Render(writers[media.MasterStem])
		if err == nil && stage == MixMaster && report.Overloads != 0 {
			err = sceneProblem(ErrMixOverload, mix.Scene, fmt.Sprintf("peak %.6g across %d overloaded samples", report.Peak, report.Overloads))
		}
		return report, err
	}
	if mix.writeStems != nil {
		names = append(names, media.DialogueStem, media.EffectsStem, media.AmbienceStem, media.MusicStem, media.UnscoredStem)
		write = mix.writeStems
	}
	writers := make(map[string]io.Writer, len(names))
	digests := make(map[string]string, len(names))
	// Keep each artifact in the existing publication staging area until the
	// complete set of WAVs and the common manifest are ready.
	var stageWAVs func([]string) error
	stageWAVs = func(remaining []string) error {
		if len(remaining) == 0 {
			var err error
			result.Manifest, err = write(writers)
			return err
		}
		name, temp := remaining[0], "mix-stage-"+rand.Text()
		hash := sha256.New()
		if err := p.stageMedia(temp, func(file *os.File) error {
			writers[name] = io.MultiWriter(file, hash)
			return stageWAVs(remaining[1:])
		}); err != nil {
			return err
		}
		digest := fmt.Sprintf("%x", hash.Sum(nil))
		staged[temp], digests[name] = digest, digest
		return nil
	}
	if err := stageWAVs(names); err != nil {
		if errors.Is(err, ErrMixOverload) || errors.Is(err, ErrPlacementMixLimit) {
			return MixArtifacts{}, err
		}
		return MixArtifacts{}, fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	refs := make([]MixArtifactRef, 0, len(names))
	if mix.writeStems != nil {
		result.Stems = make(map[string]MixArtifactRef, len(names))
	}
	for _, name := range names {
		ref := MixArtifactRef{Digest: digests[name]}
		record, err := json.Marshal(MixArtifact{MixArtifactRef: ref, Stage: stage, Manifest: result.Manifest})
		if err != nil {
			return MixArtifacts{}, err
		}
		ref.Ref = fmt.Sprintf("%s%x", MixArtifactPrefix, sha256.Sum256(record))
		if name == media.MasterStem {
			result.MixArtifactRef = ref
		}
		if result.Stems != nil {
			result.Stems[name] = ref
		}
		refs = append(refs, ref)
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
