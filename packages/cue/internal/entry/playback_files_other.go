//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package entry

import "os"

func ownedPlaybackDir(info os.FileInfo) bool { return true }
func lockPlaybackDir(d *os.File) error       { return nil }
