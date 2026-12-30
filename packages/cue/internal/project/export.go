package project

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var (
	ErrExportExists = errors.New("export destination already exists")
	ErrExportPath   = errors.New("cannot write export destination")
)

func (p *Project) ExportDocument(ref, path string) (Identity, error) {
	identity, body, err := p.exportDocumentBody(ref)
	if err != nil {
		return Identity{}, err
	}
	if err := writeExport(path, body); err != nil {
		return Identity{}, exportDestinationError(path, err)
	}
	return identity, nil
}

func exportDestinationError(path string, err error) error {
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w %q", ErrExportExists, path)
	}
	return fmt.Errorf("%w %q: %w", ErrExportPath, path, err)
}

func (p *Project) exportDocumentBody(ref string) (Identity, []byte, error) {
	var identity Identity
	var doc any
	switch {
	case ref == briefRef:
		id, brief, err := p.ShowBrief("")
		return id, []byte(brief.Text), err
	case strings.HasPrefix(ref, ScenePrefix):
		id, scene, err := p.ShowScene(ref, "")
		if err != nil {
			return Identity{}, nil, err
		}
		identity, doc = id, scene.Document()
	case strings.HasPrefix(ref, VoicePrefix):
		id, voice, err := p.ShowVoice(ref)
		if err != nil {
			return Identity{}, nil, err
		}
		identity, doc = id, struct {
			Name      string `json:"name"`
			Direction string `json:"direction"`
			Character string `json:"character,omitempty"`
			FishID    string `json:"fish_id,omitempty"`
		}{voice.Name, voice.Direction, voice.Character, voice.FishID}
	default:
		return Identity{}, nil, fmt.Errorf("%w %q", ErrDocumentRef, ref)
	}
	body, err := json.MarshalIndent(doc, "", "  ")
	return identity, append(body, '\n'), err
}

func writeExport(path string, body []byte) error {
	dir, name, err := openExportDestination(path)
	if err != nil {
		return err
	}
	defer dir.Close()

	file, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return errors.Join(err, dir.Remove(name))
	}
	return nil
}

// WriteAudioExport publishes a complete audio file at a fresh path.
func WriteAudioExport(path string, write func(io.Writer) error) error {
	return writeStagedExport(path, 0o644, write)
}

func writeStagedExport(path string, mode fs.FileMode, write func(io.Writer) error) error {
	dir, name, err := openExportDestination(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	stage := ".cue-export-" + rand.Text()
	file, err := dir.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer dir.Remove(stage)
	if err := errors.Join(write(file), file.Close()); err != nil {
		return err
	}
	return dir.Link(stage, name)
}

func openExportDestination(path string) (*os.Root, string, error) {
	if !filepath.IsAbs(path) {
		caller, err := physicalCaller()
		if err != nil {
			return nil, "", err
		}
		// Keep the original components so a link followed by ".." is checked.
		path = caller + string(filepath.Separator) + path
	}
	parent, name := filepath.Split(path)
	if !filepath.IsLocal(name) || name == "." || strings.EqualFold(name, metadataDir) {
		return nil, "", errors.New("expected a file path outside project metadata")
	}
	dir, err := openExportParent(parent)
	return dir, name, err
}

func openExportParent(path string) (*os.Root, error) {
	volume := filepath.VolumeName(path)
	root, err := os.OpenRoot(volume + string(filepath.Separator))
	if err != nil {
		return nil, err
	}
	dirs := []*os.Root{root}
	defer func() {
		for _, dir := range dirs {
			dir.Close()
		}
	}()
	for _, name := range strings.Split(filepath.ToSlash(path[len(volume):]), "/") {
		switch {
		case name == "" || name == ".":
			continue
		case name == "..":
			if len(dirs) > 1 {
				dirs[len(dirs)-1].Close()
				dirs = dirs[:len(dirs)-1]
			}
			continue
		}
		parent := dirs[len(dirs)-1]
		// macOS exposes these system directories as aliases at the volume root.
		if runtime.GOOS == "darwin" && len(dirs) == 1 && (name == "var" || name == "tmp") {
			if target, err := parent.Readlink(name); err == nil && target == "private/"+name {
				private, err := openExportChild(parent, "private")
				if err != nil {
					return nil, err
				}
				dirs = append(dirs, private)
				parent = private
			}
		}
		child, err := openExportChild(parent, name)
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, child)
	}
	parent := dirs[len(dirs)-1]
	dirs = dirs[:len(dirs)-1]
	return parent, nil
}

func openExportChild(parent *os.Root, name string) (*os.Root, error) {
	if strings.EqualFold(name, metadataDir) {
		return nil, errors.New("project metadata is protected")
	}
	if !filepath.IsLocal(name) {
		return nil, fmt.Errorf("invalid destination component %q", name)
	}
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("destination component %q must be a real directory", name)
	}
	// Also recognize filesystem aliases for the metadata directory.
	if metadata, err := parent.Lstat(metadataDir); err == nil && os.SameFile(info, metadata) {
		return nil, errors.New("project metadata is protected")
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	if opened, err := child.Stat("."); err != nil || !os.SameFile(info, opened) {
		child.Close()
		return nil, fmt.Errorf("destination directory %q changed while opening it", name)
	}
	return child, nil
}

// WriteReelDirectory creates a fresh directory and rolls it back if the WAV
// cannot be written. The parent is resolved with the standard export rules.
func WriteReelDirectory(path string, write func(io.Writer) error) (string, error) {
	const wav = "reel.wav"
	destination, err := filepath.Abs(filepath.Join(path, wav))
	if err != nil {
		return "", err
	}

	parent, name, err := openExportDestination(strings.TrimRight(path, string(filepath.Separator)))
	if err != nil {
		return "", err
	}
	defer parent.Close()
	if err := parent.Mkdir(name, 0o755); err != nil {
		return "", err
	}
	writeErr := func() error {
		dir, err := openExportChild(parent, name)
		if err != nil {
			return err
		}
		defer dir.Close()
		file, err := dir.OpenFile(wav, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		if err := errors.Join(write(file), file.Close()); err != nil {
			return errors.Join(err, dir.Remove(wav))
		}
		return nil
	}()
	if writeErr != nil {
		return "", errors.Join(writeErr, parent.Remove(name))
	}
	return destination, nil
}

func (p *Project) ExportTake(ref, path string) (Identity, Take, error) {
	identity, take, err := p.ShowTake(ref)
	if err != nil {
		return Identity{}, Take{}, err
	}
	file, err := p.OpenTakeOriginal(take)
	if err != nil {
		return Identity{}, Take{}, sceneProblem(ErrReviewSource, take.Ref, "the retained original is unavailable")
	}
	defer file.Close()
	return identity, take, exportVerifiedAudio(path, take.Ref, take.Digest, file)
}

// Verify the bytes written to the staging file before publishing its name.
func exportVerifiedAudio(path, ref, digest string, file io.Reader) error {
	err := WriteAudioExport(path, func(out io.Writer) error {
		hash := sha256.New()
		if _, err := io.Copy(io.MultiWriter(out, hash), file); err != nil {
			return err
		}
		if fmt.Sprintf("%x", hash.Sum(nil)) != digest {
			return sceneProblem(ErrReviewSource, ref, "retained audio differs from its digest")
		}
		return nil
	})
	if err != nil && !errors.Is(err, ErrReviewSource) {
		err = exportDestinationError(path, err)
	}
	return err
}
