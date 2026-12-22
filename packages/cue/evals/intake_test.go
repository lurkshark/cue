package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func Test_CUE_001_Create(t *testing.T) {
	t.Chdir(t.TempDir())
	first := run(t, "", "init", "one play")
	second := run(t, "", "init", "two")
	if field(t, first, "project") == field(t, second, "project") {
		t.Fatal("reused project identity")
	}
	for path, created := range map[string]result{"one play": first, "two": second} {
		data, err := os.ReadFile(filepath.Join(path, ".cue", "project.json"))
		check(t, err)
		var obj map[string]any
		check(t, json.Unmarshal(data, &obj))
		if obj == nil {
			t.Fatal("expected marker object")
		}
		t.Chdir(path)
		sameVersion(t, run(t, "", "next"), created)
		t.Chdir("..")
		run(t, "PROJECT_EXISTS", "init", path)
		sameVersion(t, run(t, "", "--project", path, "next"), created)
	}
}

func Test_CUE_002_Resume(t *testing.T) {
	t.Chdir(t.TempDir())
	created := run(t, "", "init", "play")
	t.Chdir("play")
	var guidance string
	for i := 0; i < 2; i++ {
		next := run(t, "", "next")
		sameVersion(t, next, created)
		equal(t, next["stage"], "source")
		equal(t, next["next_args"], []any{"import", "source", "PATH", "--id", "story"})
		if i == 0 {
			guidance = field(t, next, "guidance")
		}
		equal(t, next["guidance"], guidance)
	}
}

func Test_CUE_003_Selection(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	outer := run(t, "", "init", "outer")
	inner := run(t, "", "init", "outer/inner")
	check(t, os.MkdirAll("outer/inner/notes/day", 0700))
	t.Chdir("outer/inner")
	sameVersion(t, run(t, "", "next"), inner)
	t.Chdir("notes/day")
	sameVersion(t, run(t, "", "next"), inner)
	sameVersion(t, run(t, "", "--project", "../../..", "next"), outer)
	sameVersion(t, run(t, "", "--project", filepath.Join(root, "outer"), "next"), outer)
	t.Chdir(root)
	if err := os.Symlink("inner/notes/day", "outer/link"); err == nil {
		t.Chdir("outer/link")
		t.Setenv("PWD", filepath.Join(root, "outer/link"))
		sameVersion(t, run(t, "", "next"), inner)
	}
}

func Test_CUE_004_Boundaries(t *testing.T) {
	t.Chdir(t.TempDir())
	missing := func(path string, args ...string) {
		t.Helper()
		got := run(t, "NO_PROJECT", args...)
		problem := got["error"].(map[string]any)
		if !strings.Contains(field(t, problem, "hint"), "--project") {
			t.Fatalf("missing recovery: %v", got)
		}
		if _, err := os.Stat(filepath.Join(path, ".cue", "project.json")); !os.IsNotExist(err) {
			t.Fatalf("unexpected marker at %s: %v", path, err)
		}
	}
	missing(".", "next")
	outer := run(t, "", "init", "outer")
	check(t, os.Mkdir("outer/empty", 0700))
	t.Chdir("outer")
	missing("empty", "--project", "empty", "next")
	sameVersion(t, run(t, "", "next"), outer)
	run(t, "", "init", "inner")
	check(t, os.Mkdir("inner/notes", 0700))
	t.Chdir("inner/notes")
	marker := "../.cue/project.json"
	broken := []byte(`{"unfinished":`)
	check(t, os.WriteFile(marker, broken, 0600))
	for _, args := range [][]string{{"next"}, {"--project", "..", "next"}} {
		run(t, "INVALID_PROJECT", args...)
		data, err := os.ReadFile(marker)
		check(t, err)
		equal(t, data, broken)
		if _, err := os.Stat(".cue/project.json"); !os.IsNotExist(err) {
			t.Fatal("created a project inside notes")
		}
		sameVersion(t, run(t, "", "--project", "../..", "next"), outer)
	}
}
