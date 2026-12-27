//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package entry

import (
	"os"
	"syscall"
)

func ownedPlaybackDir(info os.FileInfo) bool {
	return info.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}
func lockPlaybackDir(d *os.File) error { return syscall.Flock(int(d.Fd()), syscall.LOCK_EX) }
