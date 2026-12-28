package files

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func cloneFile(root *os.Root, name string, source *os.File) (bool, error) {
	// Darwin clones the source's mode. Stream files whose mode differs from
	// the read-only mode used for stored files.
	info, err := source.Stat()
	if err != nil || info.Mode() != 0o444 {
		return false, err
	}
	parent, err := root.Open(parentPath(name))
	if err != nil {
		return false, err
	}
	defer parent.Close()
	_, leaf := filepath.Split(name)
	err = unix.Fclonefileat(int(source.Fd()), int(parent.Fd()), leaf, unix.CLONE_NOOWNERCOPY)
	return err == nil, nil
}
