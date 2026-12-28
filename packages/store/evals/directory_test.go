package evals

import (
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/lurkshark/cue/packages/store"
)

func Test_STO_008_PublishDirectoryMovesTheWholeStage(t *testing.T) {
	root := openRoot(t)
	must(t, root.Mkdir("stage", 0o700))
	must(t, store.Stage(root, "stage/audio", writeText("samples")))
	must(t, store.Stage(root, "stage/receipt", writeText("details")))
	before := stat(t, root, "stage")
	audio, receipt := stat(t, root, "stage/audio"), stat(t, root, "stage/receipt")

	must(t, store.PublishDirectory(root, "stage", "kept"))
	checkAbsent(t, root, "stage")
	if !os.SameFile(before, stat(t, root, "kept")) {
		t.Error("published directory is not the staged directory")
	}
	checkUnchanged(t, root, "kept/audio", audio, "samples")
	checkUnchanged(t, root, "kept/receipt", receipt, "details")
}

func Test_STO_008_PublishDirectoryPreservesBothNamesOnCollision(t *testing.T) {
	for _, kind := range []string{"empty directory", "populated directory", "file", "dangling link"} {
		t.Run(kind, func(t *testing.T) {
			root := openRoot(t)
			must(t, root.Mkdir("stage", 0o700))
			must(t, store.Stage(root, "stage/new", writeText("staged")))
			switch kind {
			case "empty directory", "populated directory":
				must(t, root.Mkdir("kept", 0o700))
				if kind == "populated directory" {
					must(t, store.Stage(root, "kept/old", writeText("retained")))
				}
			case "file":
				must(t, store.Stage(root, "kept", writeText("retained")))
			case "dangling link":
				symlink(t, root, "absent", "kept")
			}
			src, dest := stat(t, root, "stage"), stat(t, root, "kept")
			wantError(t, store.PublishDirectory(root, "stage", "kept"), fs.ErrExist)
			if !os.SameFile(src, stat(t, root, "stage")) || !os.SameFile(dest, stat(t, root, "kept")) {
				t.Error("collision changed a directory entry")
			}
			checkContents(t, root, "stage/new", "staged")
			switch kind {
			case "empty directory", "populated directory":
				checkAbsent(t, root, "kept/new")
				if kind == "populated directory" {
					checkContents(t, root, "kept/old", "retained")
				}
			case "file":
				checkUnchanged(t, root, "kept", dest, "retained")
			case "dangling link":
				checkLinkTarget(t, root, "kept", "absent")
			}
		})
	}
}

func Test_STO_008_PublishDirectoryRefusesFilesAndLinks(t *testing.T) {
	root := openRoot(t)
	must(t, store.Stage(root, "file", writeText("data")))
	if err := store.PublishDirectory(root, "file", "kept"); err == nil {
		t.Error("published a regular file as a directory")
	}
	checkContents(t, root, "file", "data")
	checkAbsent(t, root, "kept")
	t.Run("link to a directory", func(t *testing.T) {
		must(t, root.Mkdir("target", 0o700))
		symlink(t, root, "target", "link")
		for _, name := range []string{"link", "link/"} {
			if err := store.PublishDirectory(root, name, "kept"); err == nil {
				t.Errorf("published directory link %q", name)
			}
			checkLinkTarget(t, root, "link", "target")
			checkAbsent(t, root, "kept")
		}
	})
}

func Test_STO_009_CheckReplaceableLeavesEntriesAlone(t *testing.T) {
	root := openRoot(t)
	wantError(t, store.CheckReplaceable(root, "cache"), fs.ErrNotExist)
	checkAbsent(t, root, "cache")
	must(t, store.Replace(root, "cache", writeText("new")))
	before := stat(t, root, "cache")
	must(t, store.CheckReplaceable(root, "cache"))
	checkUnchanged(t, root, "cache", before, "new")

	reject := func(t *testing.T, name string) {
		t.Helper()
		if err := store.CheckReplaceable(root, name); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected refusal for existing %q, got %v", name, err)
		}
	}
	t.Run("directory", func(t *testing.T) {
		must(t, root.Mkdir("dir", 0o700))
		must(t, store.Stage(root, "dir/audio", writeText("keep")))
		reject(t, "dir")
		checkContents(t, root, "dir/audio", "keep")
	})
	t.Run("symlink", func(t *testing.T) {
		symlink(t, root, "cache", "link")
		reject(t, "link")
		checkLinkTarget(t, root, "link", "cache")
		checkUnchanged(t, root, "cache", before, "new")
	})
	t.Run("hard link", func(t *testing.T) {
		must(t, root.Link("cache", "hard"))
		reject(t, "hard")
		checkUnchanged(t, root, "hard", before, "new")
		checkUnchanged(t, root, "cache", before, "new")
	})
}
