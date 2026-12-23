package project

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/lurkshark/cue/packages/cue/internal/media"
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
	return stageMediaFile(p.metadata, name, write)
}

func stageMediaFile(root *os.Root, name string, write func(*os.File) error) error {
	file, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o444)
	if err != nil {
		return err
	}
	err = write(file)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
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
	switch err := p.metadata.Link(stage, name); {
	case errors.Is(err, fs.ErrExist):
		return false, p.verifyMedia(name, digest)
	case err != nil:
		return false, err
	}
	// Sync the published name before SQLite durably commits a reference to it.
	if err := syncMediaDirectory(p.metadata); err != nil {
		return false, errors.Join(err, p.metadata.Remove(name))
	}
	return true, nil
}

func syncMediaDirectory(root *os.Root) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func (p *Project) openStoredMedia(name string) (*os.File, error) {
	return openStoredFile(p.metadata, name)
}

var errStoredFileChanged = errors.New("changed while opening it")

func openStoredFile(root *os.Root, name string) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("retained media %q must be a regular file", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !os.SameFile(info, opened) {
		file.Close()
		return nil, fmt.Errorf("retained media %q %w", name, errStoredFileChanged)
	}
	return file, nil
}

func (p *Project) verifyMedia(name, digest string) error {
	file, err := p.openStoredMedia(name)
	if err != nil {
		return err
	}
	defer file.Close()
	actual, err := media.Digest(file)
	if err != nil {
		return err
	}
	if actual != digest {
		return fmt.Errorf("retained media %q does not match its digest", name)
	}
	return nil
}
