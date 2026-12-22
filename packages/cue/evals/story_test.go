package evals_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
)

const story = "Élodie — 海\r\n\r\nThe light went out.\n"

func omitStory(t *testing.T, got result) {
	t.Helper()
	if _, present := got["text"]; present || strings.Contains(fmt.Sprint(got), "Élodie") {
		t.Fatalf("story leaked in %v", got)
	}
}

func importStory(t *testing.T) result {
	t.Helper()
	t.Chdir(t.TempDir())
	run(t, "", "init", "play")
	t.Chdir("play")
	check(t, os.WriteFile("words", []byte(story), 0600))
	return run(t, "", "import", "source", "words", "--id", "story")
}

func Test_CUE_005_Import(t *testing.T) {
	t.Chdir(t.TempDir())
	target := run(t, "", "init", "play")
	run(t, "", "init", "other")
	check(t, os.WriteFile("play/input file", []byte("wrong story"), 0600))
	t.Chdir("other")
	before := run(t, "", "next")
	check(t, os.WriteFile("input file", []byte(story), 0600))
	got := run(t, "", "--project", "../play", "import", "source", "input file", "--id", "story")
	equal(t, field(t, got, "project"), target["project"])
	if field(t, got, "revision") == target["revision"] {
		t.Fatal("import did not advance the revision")
	}
	equal(t, got["ref"], "source:story")
	equal(t, got["sha256"], fmt.Sprintf("%x", sha256.Sum256([]byte(story))))
	omitStory(t, got)
	equal(t, run(t, "", "next"), before)
	sameVersion(t, run(t, "", "--project", "../play", "next"), got)
}

func Test_CUE_006_Show(t *testing.T) {
	receipt := importStory(t)
	assertStory := func() {
		got := run(t, "", "show", "source:story")
		sameVersion(t, got, receipt)
		equal(t, field(t, got, "sha256"), field(t, receipt, "sha256"))
		equal(t, field(t, got, "ref"), field(t, receipt, "ref"))
		equal(t, got["text"], story)
	}
	assertStory()
	check(t, os.Rename("words", "saved"))
	assertStory()
	check(t, os.WriteFile("words", []byte("replacement"), 0600))
	assertStory()
}

func Test_CUE_007_Brief(t *testing.T) {
	receipt := importStory(t)
	got := run(t, "", "next")
	sameVersion(t, got, receipt)
	equal(t, got["stage"], "brief")
	guidance := strings.ToLower(field(t, got, "guidance"))
	if !(strings.Contains(guidance, "adapt") || strings.Contains(guidance, "treatment")) || !(strings.Contains(guidance, "audience") || strings.Contains(guidance, "listen")) {
		t.Fatalf("expected questions about approach and audience: %s", guidance)
	}
	for _, word := range []string{"provider", "strategy"} {
		if strings.Contains(strings.ToLower(fmt.Sprint(got["next_args"])), word) || strings.Contains(guidance, "choose a "+word) {
			t.Fatalf("premature selection: %v", got)
		}
	}
	omitStory(t, got)
}

func Test_CUE_008_Preserve(t *testing.T) {
	t.Chdir(t.TempDir())
	run(t, "", "init", "play")
	t.Chdir("play")
	before := run(t, "", "next")
	for _, input := range [][]byte{nil, {}, {'a', 0xff}} {
		if input != nil {
			check(t, os.WriteFile("in", input, 0600))
		}
		run(t, "INVALID_SOURCE", "import", "source", "in", "--id", "story")
		equal(t, run(t, "", "next"), before)
	}
	check(t, os.WriteFile("in", []byte(story), 0600))
	run(t, "", "import", "source", "in", "--id", "story")
	after := run(t, "", "next")
	saved := run(t, "", "show", "source:story")
	check(t, os.WriteFile("in", []byte("different words"), 0600))
	run(t, "SOURCE_EXISTS", "import", "source", "in", "--id", "story")
	equal(t, run(t, "", "next"), after)
	equal(t, run(t, "", "show", "source:story"), saved)
}
