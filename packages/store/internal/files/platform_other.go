//go:build !unix && !windows

package files

import (
	"io/fs"
	"os"
)

const readOnlyFlags = os.O_RDONLY

func hasHardLinks(*os.Root, string, fs.FileInfo) (bool, error) {
	return false, nil
}
