package files

import (
	"errors"
	"io/fs"
	"os"
)

func PublishDirectory(root *os.Root, stagedName, name string) error {
	stagedName = trimTrailingSeparators(stagedName)
	name = trimTrailingSeparators(name)
	// Rename can replace an empty directory, so check for any entry first.
	switch _, err := root.Lstat(name); {
	case err == nil:
		return &os.PathError{Op: "publish directory", Path: name, Err: fs.ErrExist}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}

	staged, err := OpenDirectory(root, stagedName)
	if err != nil {
		return err
	}
	if err := errors.Join(syncDirectory(staged, "."), staged.Close()); err != nil {
		return err
	}
	if err := root.Rename(stagedName, name); err != nil {
		return err
	}
	return syncDirectory(root, parentPath(name))
}
