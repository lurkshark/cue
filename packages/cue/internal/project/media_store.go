package project

import (
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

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
