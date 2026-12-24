//go:build !unix && !windows

package project

import (
	"io/fs"
	"os"
)

func cacheFileHasHardLinks(*os.Root, string, fs.FileInfo) (bool, error) {
	return false, nil
}
