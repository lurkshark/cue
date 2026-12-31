package evals_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func Test_CUE_381_StorageSurvivesRemovalOfOpenDirectory(t *testing.T) {
	root := t.TempDir()
	id := initProject(t, root)
	metadata := filepath.Join(root, ".cue")
	catalog := regularStorageBytes(t, metadata)
	stage, err := os.MkdirTemp(metadata, "program-stage-")
	requireOK(t, err)
	writeStory(t, filepath.Join(stage, "partial.wav"), "temporary audio")
	const keep = "surviving notes"
	writeStory(t, filepath.Join(metadata, "z-notes"), keep)

	// Stop at the directory read, after open, so the removal always
	// happens in the window that used to produce SOURCE_CATALOG_FAILED.
	paused := pauseBeforeRead(t, root, t.TempDir(), "", stage, time.Now(), []uint64{unix.SYS_GETDENTS64}, "storage")
	requireOK(t, os.RemoveAll(stage))
	assertStorageUsage(t, paused.finish(t), id, map[string]int64{
		"catalog": catalog, "other": int64(len(keep)),
	})
}
