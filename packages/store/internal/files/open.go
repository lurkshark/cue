package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

var ErrFileChanged = errors.New("file changed while opening")

func OpenDirectory(root *os.Root, name string) (*os.Root, error) {
	name = trimTrailingSeparators(name)
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q must be a real directory", name)
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return nil, checkOpenFailure(root, name, info, err)
	}
	opened, err := dir.Stat(".")
	if err == nil {
		err = checkOpened(root, name, info, opened)
	}
	if err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}

func trimTrailingSeparators(name string) string {
	// A trailing separator can make Lstat follow a symlink.
	for len(name) > 1 && os.IsPathSeparator(name[len(name)-1]) {
		name = name[:len(name)-1]
	}
	return name
}

func OpenFile(root *os.Root, name string) (*os.File, error) {
	info, err := regularFileInfo(root, name)
	if err != nil {
		return nil, err
	}
	file, err := root.OpenFile(name, readOnlyFlags, 0)
	if err != nil {
		return nil, checkOpenFailure(root, name, info, err)
	}
	opened, err := file.Stat()
	if err == nil {
		err = checkOpened(root, name, info, opened)
	}
	if err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func regularFileInfo(root *os.Root, name string) (fs.FileInfo, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q must be a regular file", name)
	}
	return info, nil
}

func checkOpenFailure(root *os.Root, name string, before fs.FileInfo, openErr error) error {
	current, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !os.SameFile(before, current)) {
		return errors.Join(fmt.Errorf("%q: %w", name, ErrFileChanged), openErr)
	}
	return openErr
}

func checkOpened(root *os.Root, name string, before, opened fs.FileInfo) error {
	if !os.SameFile(before, opened) {
		return fmt.Errorf("%q: %w", name, ErrFileChanged)
	}
	// Also detect a symlink swapped in that points back to the same inode.
	current, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !os.SameFile(opened, current)) {
		return errors.Join(fmt.Errorf("%q: %w", name, ErrFileChanged), err)
	}
	return err
}
