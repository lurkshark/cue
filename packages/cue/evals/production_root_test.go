package evals_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/lurkshark/cue/packages/cue"
)

const projectMarker = ".cue/project.json"

var (
	storyImport     = regexp.MustCompile(`(?is)\bimport\b.*\b(story|source)\b|\b(story|source)\b.*\bimport\b`)
	projectOverride = regexp.MustCompile(`--project([[:space:]]+|=)[^[:space:]]+`)
)

func Test_CUE_001_InitAndReopen(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	const name = "Evening Broadcast"
	root := filepath.Join(parent, name)
	created := initProject(t, name)
	assertVersionedMarker(t, filepath.Join(root, projectMarker))

	before := snapshotTree(t, root)
	assertFailure(t, "PROJECT_EXISTS", "init", name)
	assertTree(t, root, before)

	for _, cwd := range []string{root, parent, root} {
		t.Chdir(cwd)
		args := []string{"next"}
		if cwd == parent {
			args = []string{"--project", name, "next"}
		}
		result := runCommand(t, args...)
		assertIntake(t, result, created)
		if !hasGuidance(result.body, storyImport) {
			t.Errorf("%q did not guide the caller to import a story: %s", args, result.body)
		}
	}
}

func Test_CUE_001_RefuseUnrelatedNonemptyDirectory(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	root := filepath.Join(parent, "unrelated")
	requireOK(t, os.Mkdir(root, 0o755))
	requireOK(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("Keep these notes.\n"), 0o644))
	before := snapshotTree(t, parent)
	assertFailure(t, "PROJECT_EXISTS", "init", root)
	assertTree(t, parent, before)
}

func Test_CUE_002_NearestPhysicalRootAndExactOverride(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	outer, inner := nestedProjects(t, parent)
	if outer.id.Project == inner.id.Project {
		t.Fatalf("two productions have the same project identity %q", outer.id.Project)
	}
	caller := filepath.Join(inner.root, "work", "notes")
	requireOK(t, os.MkdirAll(filepath.Join(caller, ".cue"), 0o755))
	alias := filepath.Join(outer.root, "shared-notes")
	requireOK(t, os.Symlink(caller, alias))

	t.Chdir(outer.root)
	assertIntake(t, runCommand(t, "next"), outer.id)
	t.Chdir(inner.root)
	assertIntake(t, runCommand(t, "next"), inner.id)
	t.Chdir(caller)
	assertIntake(t, runCommand(t, "next"), inner.id)
	t.Chdir(alias)
	t.Setenv("PWD", alias)
	assertIntake(t, runCommand(t, "next"), inner.id)

	t.Chdir(caller)
	assertIntake(t, runCommand(t, "--project", outer.root, "next"), outer.id)
	before := snapshotTree(t, parent)
	assertNoProject(t, "--project", ".", "next")
	assertNoProject(t, "--project", "missing-production", "next")
	assertTree(t, parent, before)
}

func Test_CUE_002_MissingProjectDoesNotCreateState(t *testing.T) {
	parent := t.TempDir()
	caller := filepath.Join(parent, "work", "notes")
	requireOK(t, os.MkdirAll(caller, 0o755))
	t.Chdir(caller)
	before := snapshotTree(t, parent)
	assertNoProject(t, "next")
	assertTree(t, parent, before)
}

func Test_CUE_003_CorruptMarkerWithNoEnclosingProduction(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	requireOK(t, os.Mkdir(filepath.Join(root, ".cue"), 0o755))
	requireOK(t, os.WriteFile(filepath.Join(root, projectMarker), []byte("{broken"), 0o644))
	before := snapshotTree(t, root)
	assertFailure(t, "INVALID_PROJECT", "next")
	assertTree(t, root, before)
}

func Test_CUE_003_InvalidNearestProjectNeverFallsThrough(t *testing.T) {
	for _, test := range []struct {
		name   string
		damage func(t *testing.T, outer, inner string)
	}{
		{"malformed JSON", func(t *testing.T, _, inner string) {
			requireOK(t, os.WriteFile(filepath.Join(inner, projectMarker), []byte("{broken"), 0o644))
		}},
		{"incomplete JSON object", func(t *testing.T, _, inner string) {
			requireOK(t, os.WriteFile(filepath.Join(inner, projectMarker), []byte("{}"), 0o644))
		}},
		{"linked marker", func(t *testing.T, outer, inner string) {
			marker := filepath.Join(inner, projectMarker)
			requireOK(t, os.Remove(marker))
			requireOK(t, os.Symlink(filepath.Join(outer, projectMarker), marker))
		}},
		{"dangling marker link", func(t *testing.T, _, inner string) {
			marker := filepath.Join(inner, projectMarker)
			requireOK(t, os.Remove(marker))
			requireOK(t, os.Symlink("absent.json", marker))
		}},
		{"linked metadata directory", func(t *testing.T, outer, inner string) {
			metadata := filepath.Join(inner, ".cue")
			requireOK(t, os.RemoveAll(metadata))
			requireOK(t, os.Symlink(filepath.Join(outer, ".cue"), metadata))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			parent := t.TempDir()
			t.Chdir(parent)
			outer, inner := nestedProjects(t, parent)
			test.damage(t, outer.root, inner.root)
			before := snapshotTree(t, parent)

			assertInvalidSelection(t, outer.root, inner.root)
			assertTree(t, parent, before)
			t.Chdir(inner.root)
			assertIntake(t, runCommand(t, "--project", outer.root, "next"), outer.id)
		})
	}
}

func Test_CUE_003_UnreadableMarkerNeverFallsThrough(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	outer, inner := nestedProjects(t, parent)
	marker := filepath.Join(inner.root, projectMarker)
	info, err := os.Stat(marker)
	requireOK(t, err)
	mode := info.Mode().Perm()
	before := snapshotTree(t, parent)
	requireOK(t, os.Chmod(marker, 0))
	t.Cleanup(func() { requireOK(t, os.Chmod(marker, mode)) })
	if _, err := os.ReadFile(marker); err == nil {
		t.Skip("this user can read a mode-000 marker")
	} else if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("marker is unreadable for an unexpected reason: %v", err)
	}

	assertInvalidSelection(t, outer.root, inner.root)
	info, err = os.Lstat(marker)
	requireOK(t, err)
	if info.Mode() != 0 {
		t.Errorf("unreadable marker mode changed to %v", info.Mode())
	}
	requireOK(t, os.Chmod(marker, mode))
	assertTree(t, parent, before)
}

func Test_CUE_003_ExplicitRootMayBeASymlink(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	root := filepath.Join(parent, "production")
	want := initProject(t, root)
	requireOK(t, os.Symlink(root, filepath.Join(parent, "production alias")))
	assertIntake(t, runCommand(t, "--project", "production alias", "next"), want)
}

type projectIdentity struct {
	Project  string `json:"project"`
	Revision string `json:"revision"`
}

type production struct {
	root string
	id   projectIdentity
}

func nestedProjects(t *testing.T, parent string) (outer, inner production) {
	t.Helper()
	outer.root = filepath.Join(parent, "production")
	outer.id = initProject(t, outer.root)
	inner.root = filepath.Join(outer.root, "production")
	inner.id = initProject(t, inner.root)
	return outer, inner
}

type commandResult struct {
	projectIdentity
	Stage string `json:"stage"`
	Error struct {
		Code string `json:"code"`
	} `json:"error"`

	status      int
	body        []byte
	stdoutBytes int
}

func runCommand(t *testing.T, args ...string) commandResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	status := cue.Run(args, strings.NewReader(""), &stdout, &stderr)
	body := bytes.TrimSpace(stdout.Bytes())
	var result commandResult
	if err := json.Unmarshal(body, &result); err != nil || !bytes.HasPrefix(body, []byte("{")) {
		t.Fatalf("cue %q must return one JSON object on stdout, got status %d, stdout %q, stderr %q (%v)", args, status, body, stderr.String(), err)
	}
	result.status, result.body, result.stdoutBytes = status, body, stdout.Len()
	return result
}

func initProject(t *testing.T, path string) projectIdentity {
	t.Helper()
	result := runCommand(t, "init", path)
	id := result.projectIdentity
	if result.status != 0 || strings.TrimSpace(id.Project) == "" || strings.TrimSpace(id.Revision) == "" || id.Project == id.Revision {
		t.Fatalf("cue init %q must succeed with distinct project and revision strings, got status %d and %s", path, result.status, result.body)
	}
	return id
}

func assertIntake(t *testing.T, result commandResult, want projectIdentity) {
	t.Helper()
	if result.status != 0 || result.projectIdentity != want || result.Stage != "source" {
		t.Errorf("cue next must reopen %+v at the source stage, got status %d and %s", want, result.status, result.body)
	}
}

func assertFailure(t *testing.T, code string, args ...string) commandResult {
	t.Helper()
	result := runCommand(t, args...)
	if result.status == 0 || result.Error.Code != code {
		t.Errorf("cue %q must fail with %s, got status %d and %s", args, code, result.status, result.body)
	}
	return result
}

func assertNoProject(t *testing.T, args ...string) {
	t.Helper()
	result := assertFailure(t, "NO_PROJECT", args...)
	if !hasGuidance(result.body, projectOverride) {
		t.Errorf("cue %q must give a --project example with a path, got %s", args, result.body)
	}
}

func assertInvalidSelection(t *testing.T, outer, inner string) {
	t.Helper()
	t.Chdir(inner)
	assertFailure(t, "INVALID_PROJECT", "next")
	t.Chdir(outer)
	assertFailure(t, "INVALID_PROJECT", "--project", inner, "next")
}

func assertVersionedMarker(t *testing.T, path string) {
	t.Helper()
	body, err := os.ReadFile(path)
	requireOK(t, err)
	var marker map[string]any
	requireOK(t, json.Unmarshal(body, &marker))
	for key, value := range marker {
		if !strings.Contains(strings.ToLower(key), "version") {
			continue
		}
		switch version := value.(type) {
		case string:
			if strings.TrimSpace(version) != "" {
				return
			}
		case float64:
			return
		}
	}
	t.Errorf("marker %q has no format version: %s", path, body)
}

// Inspect guidance text and argument arrays without fixing their wording or label.
func hasGuidance(body []byte, pattern *regexp.Regexp) bool {
	var value any
	if json.Unmarshal(body, &value) != nil {
		return false
	}
	return matchesGuidance(value, pattern)
}

func matchesGuidance(value any, pattern *regexp.Regexp) bool {
	switch value := value.(type) {
	case string:
		return pattern.MatchString(value)
	case []any:
		var args []string
		for _, item := range value {
			if arg, ok := item.(string); ok {
				args = append(args, arg)
			} else if matchesGuidance(item, pattern) {
				return true
			}
		}
		return pattern.MatchString(strings.Join(args, " "))
	case map[string]any:
		for _, field := range value {
			if matchesGuidance(field, pattern) {
				return true
			}
		}
	}
	return false
}

type treeEntry struct {
	mode fs.FileMode
	data string
}

func snapshotTree(t *testing.T, root string) map[string]treeEntry {
	t.Helper()
	tree := make(map[string]treeEntry)
	requireOK(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		state := treeEntry{mode: info.Mode()}
		switch {
		case state.mode.IsRegular():
			var data []byte
			data, err = os.ReadFile(path)
			state.data = string(data)
		case state.mode&fs.ModeSymlink != 0:
			state.data, err = os.Readlink(path)
		}
		tree[path] = state
		return err
	}))
	return tree
}

func assertTree(t *testing.T, root string, want map[string]treeEntry) {
	t.Helper()
	got := snapshotTree(t, root)
	for path, entry := range want {
		if observed, ok := got[path]; !ok || observed != entry {
			t.Errorf("command changed or removed %q", path)
		}
	}
	for path := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("command created %q", path)
		}
	}
}

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
