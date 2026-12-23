//go:build unix

package project

import (
	"io/fs"
	"os"
	"syscall"
)

func cacheFileHasHardLinks(_ *os.Root, _ string, info fs.FileInfo) (bool, error) {
	return info.Sys().(*syscall.Stat_t).Nlink > 1, nil
}
