//go:build unix

package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

func openStorageUsageDir(parent *os.File, info fs.FileInfo) (*os.File, error) {
	path := filepath.Join(parent.Name(), info.Name())
	// Open the child through the parent descriptor and reject even a link
	// swapped in after Readdir observed a directory at this name.
	fd, err := unix.Openat(int(parent.Fd()), info.Name(), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
		return nil, nil
	}
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

func storageFileInode(info fs.FileInfo) (storageInode, bool) {
	stat := info.Sys().(*syscall.Stat_t)
	return storageInode{device: uint64(stat.Dev), file: uint64(stat.Ino)}, true
}

func storageFileHasAliases(info fs.FileInfo) bool {
	return info.Sys().(*syscall.Stat_t).Nlink > 1
}
