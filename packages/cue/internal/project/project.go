package project

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	metadataDir   = ".cue"
	markerName    = "project.json"
	markerVersion = 1
)

var (
	ErrExists  = errors.New("project destination is occupied")
	ErrMissing = errors.New("project marker not found")
)

type Identity struct {
	Project  string `json:"project"`
	Revision string `json:"revision"`
}

type marker struct {
	Version int `json:"version"`
	Identity
}

func Init(path string) (Identity, error) {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(path, 0o755); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return Identity{}, occupied(path)
			}
			return Identity{}, err
		}
	case err != nil:
		return Identity{}, err
	case !info.IsDir():
		return Identity{}, occupied(path)
	}

	root, err := os.OpenRoot(path)
	if err != nil {
		return Identity{}, err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return Identity{}, err
	}
	_, readErr := dir.Readdirnames(1)
	dir.Close()
	switch {
	case readErr == nil:
		return Identity{}, occupied(path)
	case readErr != io.EOF:
		return Identity{}, readErr
	}

	// An exclusive directory creation lets only one initializer publish a marker.
	if err := root.Mkdir(metadataDir, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return Identity{}, occupied(path)
		}
		return Identity{}, err
	}
	id := Identity{Project: "project_" + rand.Text(), Revision: "revision_" + rand.Text()}
	if err := publishMarker(root, marker{Version: markerVersion, Identity: id}); err != nil {
		root.Remove(metadataDir)
		return Identity{}, err
	}
	return id, nil
}

func occupied(path string) error {
	return fmt.Errorf("%w at %q", ErrExists, path)
}

func publishMarker(root *os.Root, value marker) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	metadata, err := root.OpenRoot(metadataDir)
	if err != nil {
		return err
	}
	defer metadata.Close()

	const tempName = "project.json.tmp"
	temp, err := metadata.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer metadata.Remove(tempName)
	_, err = temp.Write(append(data, '\n'))
	if err == nil {
		err = temp.Sync()
	}
	if err := errors.Join(err, temp.Close()); err != nil {
		return err
	}
	return metadata.Rename(tempName, markerName)
}

func Resolve(override string) (Identity, error) {
	if override != "" {
		info, err := os.Stat(override)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return Identity{}, ErrMissing
		case err != nil:
			return Identity{}, err
		case !info.IsDir():
			return Identity{}, ErrMissing
		}
		root, err := filepath.EvalSymlinks(override)
		if err != nil {
			return Identity{}, err
		}
		return readMarker(root)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return Identity{}, err
	}
	root, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return Identity{}, err
	}
	for {
		id, err := readMarker(root)
		if !errors.Is(err, ErrMissing) {
			return id, err
		}
		parent := filepath.Dir(root)
		if parent == root {
			return Identity{}, ErrMissing
		}
		root = parent
	}
}

func readMarker(root string) (Identity, error) {
	dir := filepath.Join(root, metadataDir)
	info, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Identity{}, ErrMissing
	case err != nil:
		return Identity{}, err
	case info.Mode()&fs.ModeSymlink != 0:
		return Identity{}, fmt.Errorf("project metadata directory %q is a symbolic link", dir)
	case !info.IsDir():
		return Identity{}, ErrMissing
	}
	metadata, err := os.OpenRoot(dir)
	if err != nil {
		return Identity{}, err
	}
	defer metadata.Close()
	if opened, err := metadata.Stat("."); err != nil || !os.SameFile(info, opened) {
		return Identity{}, fmt.Errorf("project metadata directory %q changed while opening it", dir)
	}

	path := filepath.Join(dir, markerName)
	info, err = metadata.Lstat(markerName)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Identity{}, ErrMissing
	case err != nil:
		return Identity{}, err
	case !info.Mode().IsRegular():
		return Identity{}, fmt.Errorf("project marker %q must be a regular file", path)
	}
	file, err := metadata.Open(markerName)
	if err != nil {
		return Identity{}, err
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return Identity{}, fmt.Errorf("project marker %q changed while opening it", path)
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return Identity{}, err
	}
	var value marker
	if !utf8.Valid(data) || json.Unmarshal(data, &value) != nil {
		return Identity{}, fmt.Errorf("project marker %q contains malformed JSON", path)
	}
	if value.Version != markerVersion {
		return Identity{}, fmt.Errorf("project marker %q requires format version %d", path, markerVersion)
	}
	id := value.Identity
	if strings.TrimSpace(id.Project) == "" || strings.TrimSpace(id.Revision) == "" || id.Project == id.Revision {
		return Identity{}, fmt.Errorf("project marker %q requires distinct project and revision identities", path)
	}
	return id, nil
}
