package project

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/store"
)

type AudioInputError struct{ Err error }

func (e *AudioInputError) Error() string { return e.Err.Error() }
func (e *AudioInputError) Unwrap() error { return e.Err }

func absoluteAudioPath(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	caller, err := physicalCaller()
	if err != nil {
		return "", err
	}
	// Keep path components intact, including ".." after a symlink.
	return caller + string(filepath.Separator) + path, nil
}

func (p *Project) stageMedia(name string, write func(*os.File) error) error {
	return store.Stage(p.metadata, name, write)
}

func (p *Project) stageOriginal(path, stage string) (media.ProbeResult, error) {
	input, err := media.OpenAudio(path)
	if err != nil {
		return media.ProbeResult{}, &AudioInputError{err}
	}
	defer input.Close()
	var facts media.ProbeResult
	err = p.stageMedia(stage, func(file *os.File) error {
		if _, err := io.Copy(file, input); err != nil {
			return err
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		var err error
		facts, err = media.Inspect(file, path)
		if err != nil {
			return &AudioInputError{err}
		}
		if facts.Peak == 0 {
			return media.ErrSilentAudio
		}
		return nil
	})
	return facts, err
}

func validMediaDigest(digest string) bool {
	_, err := hex.DecodeString(digest)
	return len(digest) == 64 && err == nil
}

func (p *Project) publishMedia(stage, name, digest string) error {
	_, err := p.linkMedia(stage, name, digest)
	return err
}

// linkMedia reports whether this call created the name. A catalog writer can
// remove only its own newly published files if the transaction rolls back.
func (p *Project) linkMedia(stage, name, digest string) (bool, error) {
	return store.Publish(p.metadata, stage, name, digest)
}

// restoreMedia repairs a cataloged name while the caller holds the catalog
// writer transaction. A successful repair remains valid if that transaction
// rolls back, since the name already belonged to these exact bytes.
func (p *Project) restoreMedia(stage, name, digest string, check func() error) (bool, error) {
	err := p.verifyMediaChecked(name, digest, check)
	switch {
	case err == nil:
		return false, nil
	case errors.Is(err, fs.ErrNotExist):
		if err := p.verifyMediaChecked(stage, digest, check); err != nil {
			return false, err
		}
		return p.linkMedia(stage, name, digest)
	case errors.Is(err, store.ErrDigestMismatch):
		err = store.Replace(p.metadata, name, func(file *os.File) error {
			source, err := p.openStoredMedia(stage)
			if err != nil {
				return err
			}
			defer source.Close()
			hash := sha256.New()
			if _, err := io.Copy(io.MultiWriter(file, hash), programCheckedReader{source, check}); err != nil {
				return err
			}
			if hex.EncodeToString(hash.Sum(nil)) != digest {
				return store.ErrDigestMismatch
			}
			return file.Sync()
		})
		return err == nil, err
	default:
		return false, err
	}
}

func restoredMediaPath(name string) string {
	return filepath.Join(metadataDir, name)
}

func (p *Project) canShareRenderOriginal(digest string) bool {
	// Playback opens an existing mix WAV before trying the original.
	_, err := p.metadata.Lstat(mixWAVName(digest))
	return errors.Is(err, fs.ErrNotExist) && p.verifyMedia(recordingMediaName(digest, "wav"), digest) == nil
}

func (p *Project) publishRenderMedia(tx *catalogTx, staged map[string]string, scene bool, sharedOriginal string, published *[]string) ([]string, error) {
	var restored []string
	seen := make(map[string]bool)
	for _, stage := range slices.Sorted(maps.Keys(staged)) {
		digest := staged[stage]
		if seen[digest] {
			continue
		}
		seen[digest] = true
		if digest == sharedOriginal && p.canShareRenderOriginal(digest) {
			continue
		}
		name := mixWAVName(digest)
		if scene {
			name = renderWAVName(digest)
		}
		known, err := tx.retainedRenderDigest(scene, digest)
		if err != nil {
			return nil, err
		}
		if known {
			repaired, err := p.restoreMedia(stage, name, digest, tx.ctx.Err)
			if err != nil {
				return nil, sceneProblem(ErrMixArtifactStore, restoredMediaPath(name), err.Error())
			}
			if repaired {
				restored = append(restored, restoredMediaPath(name))
			}
			continue
		}
		created, err := p.linkMedia(stage, name, digest)
		if err != nil {
			return nil, sceneProblem(ErrMixArtifactStore, restoredMediaPath(name), err.Error())
		}
		if created && published != nil {
			*published = append(*published, name)
		}
	}
	slices.Sort(restored)
	return restored, nil
}

func (tx *catalogTx) retainedRenderDigest(scene bool, digest string) (bool, error) {
	table, query := "mix_artifacts", `SELECT EXISTS(SELECT 1 FROM mix_artifacts WHERE digest = ?)`
	args := []any{digest}
	if scene {
		table = "scene_renders"
		query = `SELECT EXISTS(SELECT 1 FROM scene_renders WHERE json_extract(receipt, '$.digest') = ?
			UNION ALL SELECT 1 FROM scene_renders, json_each(receipt, '$.stems') AS stem
			WHERE json_extract(stem.value, '$.digest') = ?)`
		args = append(args, digest)
	}
	return tx.hasAudioDigest(table, query, args...)
}

func (tx *catalogTx) hasAudioDigest(table, query string, args ...any) (bool, error) {
	exists, err := tx.hasDeliveryTable(table)
	if err != nil || !exists {
		return false, err
	}
	var found bool
	err = tx.QueryRow(query, args...).Scan(&found)
	return found, err
}

func (p *Project) openStoredMedia(name string) (*os.File, error) {
	return store.OpenFile(p.metadata, name)
}

func (p *Project) verifyMedia(name, digest string) error {
	return store.Verify(p.metadata, name, digest)
}

func (p *Project) verifyMediaChecked(name, digest string, check func() error) error {
	actual, _, err := store.Measure(p.metadata, name, check)
	if err != nil {
		return err
	}
	if actual != digest {
		return fmt.Errorf("%q: %w", name, store.ErrDigestMismatch)
	}
	return nil
}
