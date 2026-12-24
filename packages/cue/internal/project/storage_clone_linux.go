package project

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func cloneStorageMedia(root *os.Root, name string, source *os.File) (bool, error) {
	dest, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o444)
	if err != nil {
		return false, err
	}
	cloneErr := unix.IoctlFileClone(int(dest.Fd()), int(source.Fd()))
	closeErr := dest.Close()
	if cloneErr != nil || closeErr != nil {
		return false, errors.Join(closeErr, root.Remove(name))
	}
	return true, nil
}
