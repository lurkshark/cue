//go:build !unix

package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

func openStorageUsageDir(parent *os.File, info fs.FileInfo) (*os.File, error) {
	path := filepath.Join(parent.Name(), info.Name())
	current, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !current.IsDir() {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	child, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	opened, err := child.Stat()
	if err != nil || !os.SameFile(opened, current) {
		child.Close()
		return nil, err
	}
	return child, nil
}

func storageFileInode(fs.FileInfo) (storageInode, bool) { return storageInode{}, false }

func storageFileHasAliases(fs.FileInfo) bool { return false }
