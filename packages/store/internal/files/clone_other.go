//go:build !darwin && !linux

package files

import "os"

func cloneFile(*os.Root, string, *os.File) (bool, error) { return false, nil }
