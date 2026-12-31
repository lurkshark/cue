package evals_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func Test_CUE_363_StorageDoesNotAccessLinkedOrOutsideData(t *testing.T) {
	root := t.TempDir()
	id := initProject(t, root)
	outside := t.TempDir()
	initProject(t, outside)
	outsideMetadata := filepath.Join(outside, ".cue")
	outsideFile := filepath.Join(outsideMetadata, "outside-only.txt")
	writeStory(t, outsideFile, "Private notes from a competing project.")
	exportFile := filepath.Join(root, "production-export.wav")
	writeStory(t, exportFile, "An export outside the selected project's .cue directory.")

	var observedLinks []string
	for _, target := range []struct{ name, path string }{
		{"linked-file", outsideFile}, {"linked-directory", outsideMetadata},
	} {
		// Inspecting the first link itself cannot update the outside link. Even a
		// metadata-only lookup that follows the first link reaches the second one.
		bridge := filepath.Join(outside, target.name)
		link := filepath.Join(root, ".cue", target.name)
		requireOK(t, os.Symlink(target.path, bridge))
		requireOK(t, os.Symlink(bridge, link))
		before := resetStorageLinkAccess(t, bridge)
		_, err := os.Stat(link)
		requireOK(t, err)
		if storageLinkAccess(t, bridge) != before {
			observedLinks = append(observedLinks, bridge)
		}
	}

	offline := playbackFixture{cache: t.TempDir(), now: time.UnixMilli(1900000000000)}
	for _, args := range storageTotalsArgs() {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			before := make(map[string]unix.Timespec, len(observedLinks))
			for _, link := range observedLinks {
				before[link] = resetStorageLinkAccess(t, link)
			}
			fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
			requireOK(t, err)
			t.Cleanup(func() { requireOK(t, unix.Close(fd)) })
			for _, path := range []string{outside, outsideMetadata, exportFile} {
				_, err := unix.InotifyAddWatch(fd, path, unix.IN_OPEN|unix.IN_ACCESS)
				requireOK(t, err)
			}

			result := offline.reopen(t, outside, offline.now, append([]string{"--project", root}, args...)...)
			var events [4096]byte
			if n, err := unix.Read(fd, events[:]); err != unix.EAGAIN {
				requireOK(t, err)
				if n > 0 {
					t.Error("storage opened or read data outside the selected .cue directory")
				}
			}
			for link, atime := range before {
				if storageLinkAccess(t, link) != atime {
					t.Errorf("storage followed symbolic link to %q", link)
				}
			}
			assertLedgerSuccess(t, result, id)
		})
	}
}

func resetStorageLinkAccess(t *testing.T, path string) unix.Timespec {
	t.Helper()
	times := []unix.Timespec{{Sec: 1}, {Nsec: unix.UTIME_OMIT}}
	requireOK(t, unix.UtimesNanoAt(unix.AT_FDCWD, path, times, unix.AT_SYMLINK_NOFOLLOW))
	return storageLinkAccess(t, path)
}

func storageLinkAccess(t *testing.T, path string) unix.Timespec {
	t.Helper()
	var stat unix.Stat_t
	requireOK(t, unix.Lstat(path, &stat))
	return stat.Atim
}
