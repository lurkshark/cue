//go:build !darwin && !linux

package project

import "os"

func cloneStorageMedia(*os.Root, string, *os.File) (bool, error) { return false, nil }
