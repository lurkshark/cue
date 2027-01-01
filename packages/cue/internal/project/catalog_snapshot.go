package project

import (
	"errors"
	"io"
	"io/fs"
	"os"

	"github.com/lurkshark/cue/packages/store"
)

var errCatalogChanged = errors.New("catalog changed during the read")

func (p *Project) withCatalogSnapshot(read func(*Project) error) error {
	dir, err := os.MkdirTemp("", "cue-catalog-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	files := []string{catalogName, catalogName + "-journal", catalogName + "-wal"}
	stats := make([]fs.FileInfo, len(files))
	for i, name := range files {
		file, err := store.OpenFile(p.metadata, name)
		if i > 0 && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		stats[i], err = file.Stat()
		if err == nil {
			var dst *os.File
			dst, err = root.Create(name)
			if err == nil {
				_, err = io.Copy(dst, file)
				err = errors.Join(err, dst.Close())
			}
		}
		file.Close()
		if err != nil {
			return err
		}
	}
	for i, name := range files {
		before := stats[i]
		after, err := p.metadata.Lstat(name)
		if before == nil && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if before == nil || err != nil || !os.SameFile(before, after) ||
			before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
			return errCatalogChanged
		}
	}
	return read(&Project{initial: p.initial, metadata: root})
}
