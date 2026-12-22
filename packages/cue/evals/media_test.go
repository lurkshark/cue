package evals_test

import (
	"os"
	"path/filepath"
	"testing"
)

func Test_CUE_033_IndependentCopy(t *testing.T) {
	ready(t)
	before := run(t, "", "next")
	original := wave(8000, 1, 80)
	check(t, os.WriteFile("external", original, 0600))
	probe := run(t, "", "probe", "external")
	path := filepath.Join(".cue", field(t, probe, "sha256")+".wav")
	for _, symbolic := range []bool{false, true} {
		if symbolic {
			if err := os.Symlink("../external", path); err != nil {
				t.Logf("symlink unavailable: %v", err)
				continue
			}
		} else {
			check(t, os.Link("external", path))
		}
		info, err := os.Lstat(path)
		check(t, err)
		run(t, "MEDIA_CONFLICT", "import", "take", "external")
		equal(t, run(t, "", "next"), before)
		still, err := os.Lstat(path)
		check(t, err)
		if !os.SameFile(info, still) {
			t.Fatal("replaced link")
		}
		data, err := os.ReadFile("external")
		check(t, err)
		equal(t, data, original)
		check(t, os.Remove(path))
	}
	run(t, "", "import", "take", "external")
	check(t, os.Rename("external", "moved"))
	run(t, "", "review", takeRef, "0", "80", "--out", "excerpt.wav")
	checkAudio(t, "excerpt.wav", 1, 8000, original[58:])
}

func Test_CUE_034_StoredLink(t *testing.T) {
	original := wave(16000, 2, 80)
	receipt := take(t, original)
	before := run(t, "", "next")
	path := filepath.Join(".cue", field(t, receipt, "sha256")+".wav")
	check(t, os.Rename(path, "saved"))
	if err := os.Symlink("../in.wav", path); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	run(t, "DAMAGED_TAKE", "review", takeRef, "0", "80", "--out", "excerpt.wav")
	if _, err := os.Stat("excerpt.wav"); !os.IsNotExist(err) {
		t.Fatal("wrote excerpt from linked media")
	}
	equal(t, run(t, "", "next"), before)
	check(t, os.Remove(path))
	check(t, os.Rename("saved", path))
	run(t, "", "review", takeRef, "0", "80", "--out", "excerpt.wav")
	checkAudio(t, "excerpt.wav", 2, 16000, original[58:])
}
