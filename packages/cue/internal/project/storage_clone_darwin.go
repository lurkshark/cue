package project

import (
	"os"

	"golang.org/x/sys/unix"
)

func cloneStorageMedia(root *os.Root, name string, source *os.File) (bool, error) {
	// Darwin clones the source's mode. Use the streamed path for files
	// whose mode differs from the usual read-only media file.
	info, err := source.Stat()
	if err != nil || info.Mode() != 0o444 {
		return false, err
	}
	parent, err := root.Open(".")
	if err != nil {
		return false, err
	}
	defer parent.Close()
	err = unix.Fclonefileat(int(source.Fd()), int(parent.Fd()), name, unix.CLONE_NOOWNERCOPY)
	return err == nil, nil
}
