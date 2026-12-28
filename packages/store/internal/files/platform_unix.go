//go:build unix

package files

import (
	"io/fs"
	"os"
	"syscall"
)

// Never block on a FIFO that has replaced the regular file since Lstat.
const readOnlyFlags = os.O_RDONLY | syscall.O_NONBLOCK

func hasHardLinks(_ *os.Root, _ string, info fs.FileInfo) (bool, error) {
	return info.Sys().(*syscall.Stat_t).Nlink > 1, nil
}
