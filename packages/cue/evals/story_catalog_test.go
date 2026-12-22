package evals_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func Test_CUE_004_ImportPreservesSourceBytes(t *testing.T) {
	for _, tc := range []struct {
		name, id, text string
		absolute       bool
	}{
		{"caller-relative", "Zed_9-draft", "# Café — 海\r\n# The harbor was quiet.\n# e\u0301 🐦", false},
		{"absolute", "9", "# Scène neuf\r\n# The door opened.\r\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			t.Chdir(parent)
			root := filepath.Join(parent, "production")
			initial := initProject(t, root)
			caller := filepath.Join(root, "work", "notes")
			requireOK(t, os.MkdirAll(caller, 0o755))
			t.Chdir(caller)

			// A shell could write the marker. Cue must store these bytes as source text.
			marker := filepath.Join(parent, "source-executed")
			quotedMarker := "'" + strings.ReplaceAll(marker, "'", "'\\''") + "'"
			body := "printf ran > " + quotedMarker + "\n" + tc.text
			path := filepath.Join(caller, "original story.txt")
			requireOK(t, os.WriteFile(path, []byte(body), 0o644))
			arg := path
			if !tc.absolute {
				arg = filepath.Base(path)
			}
			imported := importStory(t, initial, arg, tc.id)
			requireOK(t, os.Remove(path))
			t.Chdir(root)
			assertStory(t, imported.projectIdentity, imported.Ref, body)
			if _, err := os.Lstat(marker); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("import or show executed source text, marker lookup returned %v", err)
			}
		})
	}
}

func Test_CUE_005_CatalogOrderAndRetryReceipt(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initial := initProject(t, root)
	const firstText = "The signal lantern blinked twice."
	const secondText = "The last ferry pulled away in silence."
	writeStory(t, "first.txt", firstText)
	writeStory(t, "second.txt", secondText)
	first := importStory(t, initial, "first.txt", "zulu")
	second := importStory(t, first.projectIdentity, "second.txt", "alpha")
	assertCatalog(t, second.projectIdentity, []string{first.Ref, second.Ref}, []string{firstText, secondText})

	requireOK(t, os.Rename("first.txt", "moved.txt"))
	retry := runCommand(t, "import", "source", "moved.txt", "--id", "zulu")
	if got := readStoryResult(t, retry); retry.status != 0 || got.projectIdentity != first.projectIdentity || got.Ref != first.Ref || got.Digest != first.Digest {
		t.Errorf("retry must reuse the original import receipt, got status %d and %s", retry.status, retry.body)
	}
	assertCatalog(t, second.projectIdentity, []string{first.Ref, second.Ref}, []string{firstText, secondText})
}

func Test_CUE_005_StatusBeforeImport(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initial := initProject(t, root)
	assertCatalog(t, initial, nil, nil)
}

func Test_CUE_005_RejectedImportsLeaveCatalogIntact(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initial := initProject(t, root)
	const original = "The red light turned green.\r\n"
	writeStory(t, "original.txt", original)
	writeStory(t, "changed.txt", strings.ReplaceAll(original, "\r\n", "\n"))
	writeStory(t, "invalid.txt", "Not UTF-8: \xff")
	writeStory(t, "empty.txt", "")
	imported := importStory(t, initial, "original.txt", "signal")

	idHint := regexp.MustCompile(`(?i)\b(id|identifier|letter|digit|character)s?\b`)
	conflictHint := regexp.MustCompile(`(?i)\b(id|identifier|another|original|existing|different)\b`)
	pathHint := regexp.MustCompile(`(?i)\b(path|file|exists?|locate)\b`)
	encodingHint := regexp.MustCompile(`(?i)\b(utf[- ]?8|encod\w*|convert|resave)\b`)
	emptyHint := regexp.MustCompile(`(?i)\b(non[- ]?empty|empty|text|content)\b`)
	type invalidImport struct {
		cause, path, id string
		hint            *regexp.Regexp
	}
	tests := []invalidImport{
		{"changed bytes", "changed.txt", "signal", conflictHint},
		{"missing file", "missing.txt", "spare", pathHint},
		{"invalid UTF-8", "invalid.txt", "spare", encodingHint},
		{"empty file", "empty.txt", "spare", emptyHint},
	}
	for _, id := range []string{"", "-draft", "_draft", "ébauche", "drañt", "../draft", "two/parts", "source:signal", "two words", "draft.txt"} {
		tests = append(tests, invalidImport{"invalid ID", "original.txt", id, idHint})
	}
	codes := make(map[string]string)
	for _, tc := range tests {
		t.Run(tc.cause+"/"+tc.id, func(t *testing.T) {
			result := runCommand(t, "import", "source", tc.path, "--id", tc.id)
			var diagnostic struct {
				Error struct{ Hint string }
			}
			requireOK(t, json.Unmarshal(result.body, &diagnostic))
			if result.status == 0 || strings.TrimSpace(result.Error.Code) == "" || !tc.hint.MatchString(diagnostic.Error.Hint) {
				t.Errorf("%s for ID %q needs a diagnostic code and corrective hint, got status %d and %s", tc.cause, tc.id, result.status, result.body)
			}
			if tc.cause != "empty file" && result.Error.Code != "" {
				if prior, ok := codes[result.Error.Code]; ok && prior != tc.cause {
					t.Errorf("%s and %s share diagnostic code %q", prior, tc.cause, result.Error.Code)
				}
				codes[result.Error.Code] = tc.cause
			}
			assertCatalog(t, imported.projectIdentity, []string{imported.Ref}, []string{original})
			assertStory(t, imported.projectIdentity, imported.Ref, original)
		})
	}
	recovered := importStory(t, imported.projectIdentity, "changed.txt", "spare")
	assertCatalog(t, recovered.projectIdentity, []string{imported.Ref, recovered.Ref}, []string{original})
}

func Test_CUE_006_NextAsksForCreativeIntent(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initial := initProject(t, root)
	writeStory(t, "draft.txt", "The lighthouse went dark just before dawn.")
	const id = "Fog_Watch-7"
	imported := importStory(t, initial, "draft.txt", id)

	result := runCommand(t, "next")
	assertProjectResult(t, result, imported.projectIdentity)
	var guidance struct{ Question, Task string }
	requireOK(t, json.Unmarshal(result.body, &guidance))
	lead := guidance.Question
	if lead == "" {
		lead = guidance.Task
	}
	creative := regexp.MustCompile(`(?i)\b(adapt\w*|title|name|audience|drama\w*|intent|tone|approach|treatment|faithful\w*|fidelity|listen\w*|preserv\w*)\b`)
	modelSelection := regexp.MustCompile(`(?i)\b(which|what)\s+(model|provider|strategy)\b`)
	if !strings.Contains(lead, id) || !strings.Contains(lead, "?") || !creative.MatchString(lead) || modelSelection.MatchString(lead) {
		t.Errorf("next must lead with a creative question naming %s, got %s", imported.Ref, result.body)
	}
	supplyIntent := regexp.MustCompile(`(?is)\b(ask|answer|capture|collect|describe|discuss|explain|give|provide|record|respond|say|share|specify|state|tell|write)\b.*\b(adapt\w*|approach|audience|creativ\w*|intent\w*|producer|question|title|tone|treatment|want)\b`)
	if !hasGuidance(result.body, supplyIntent) {
		t.Errorf("next must tell the caller how to supply creative intent, got %s", result.body)
	}
	modelFirst := regexp.MustCompile(`(?im)(^|[.!?]\s+)\s*(choose|pick|select)\s+(a\s+|the\s+|your\s+)?(model|provider|strategy)\s+(first|then|before\s+(sharing|providing|answering))\b`)
	if hasGuidance(result.body, modelFirst) {
		t.Errorf("next must put creative intent before model selection, got %s", result.body)
	}
}

func Test_CUE_006_SourceCommandsSelectTheProject(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	outer, inner := nestedProjects(t, parent)
	caller := filepath.Join(inner.root, "work")
	requireOK(t, os.Mkdir(caller, 0o755))
	callerAlias := filepath.Join(outer.root, "linked work")
	requireOK(t, os.Symlink(caller, callerAlias))
	rootAlias := filepath.Join(parent, "outer alias")
	requireOK(t, os.Symlink(outer.root, rootAlias))
	t.Chdir(callerAlias)
	t.Setenv("PWD", callerAlias)

	const outerText = "A coastal forecast for the enclosing production."
	const innerText = "A witness account for the nested production."
	writeStory(t, "outer.txt", outerText)
	writeStory(t, "inner.txt", innerText)
	writeStory(t, filepath.Join(outer.root, "outer.txt"), "Invalid competing input: \xff")
	outerImport := importStory(t, outer.id, "outer.txt", "opening", "--project", rootAlias)
	innerImport := importStory(t, inner.id, "inner.txt", "opening")

	assertStory(t, innerImport.projectIdentity, innerImport.Ref, innerText)
	assertStory(t, outerImport.projectIdentity, outerImport.Ref, outerText, "--project", rootAlias)
	assertCatalog(t, innerImport.projectIdentity, []string{innerImport.Ref}, []string{innerText})
	assertCatalog(t, outerImport.projectIdentity, []string{outerImport.Ref}, []string{outerText}, "--project", rootAlias)
}

func Test_CUE_006_SourceCommandsRejectMissingAndInvalidProjects(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	outer, inner := nestedProjects(t, parent)
	input := filepath.Join(parent, "story.txt")
	writeStory(t, input, "The midnight weather report began.")
	commands := [][]string{{"import", "source", input, "--id", "story"}, {"show", "source:story"}, {"status"}}
	before := snapshotTree(t, parent)
	for _, args := range commands {
		t.Chdir(parent)
		assertNoProject(t, args...)
		t.Chdir(inner.root)
		assertNoProject(t, append([]string{"--project", parent}, args...)...)
	}
	assertTree(t, parent, before)

	marker := filepath.Join(inner.root, projectMarker)
	for _, damage := range []string{"corrupt marker", "linked marker", "linked metadata directory"} {
		t.Run(damage, func(t *testing.T) {
			switch damage {
			case "corrupt marker":
				writeStory(t, marker, "{broken")
			case "linked marker":
				requireOK(t, os.Remove(marker))
				requireOK(t, os.Symlink(filepath.Join(outer.root, projectMarker), marker))
			case "linked metadata directory":
				metadata := filepath.Dir(marker)
				requireOK(t, os.Remove(marker))
				requireOK(t, os.Remove(metadata))
				requireOK(t, os.Symlink(filepath.Join(outer.root, ".cue"), metadata))
			}
			before := snapshotTree(t, parent)
			for _, args := range commands {
				t.Chdir(inner.root)
				assertFailure(t, "INVALID_PROJECT", args...)
				t.Chdir(outer.root)
				assertFailure(t, "INVALID_PROJECT", append([]string{"--project", inner.root}, args...)...)
			}
			assertTree(t, parent, before)
		})
	}
}

type storyResult struct {
	projectIdentity
	Ref    string `json:"ref"`
	Digest string `json:"digest"`
	Text   string `json:"text"`
}

func readStoryResult(t *testing.T, result commandResult) storyResult {
	t.Helper()
	var story storyResult
	requireOK(t, json.Unmarshal(result.body, &story))
	return story
}

func writeStory(t *testing.T, path, body string) {
	t.Helper()
	requireOK(t, os.WriteFile(path, []byte(body), 0o644))
}

func importStory(t *testing.T, previous projectIdentity, path, id string, scope ...string) storyResult {
	t.Helper()
	result := runCommand(t, append(scope, "import", "source", path, "--id", id)...)
	story := readStoryResult(t, result)
	if result.status != 0 || story.Project != previous.Project || story.Revision == previous.Revision || strings.TrimSpace(story.Revision) == "" || story.Ref != "source:"+id || story.Digest == "" {
		t.Fatalf("import of %q must return its ref, digest and a new project revision, got status %d and %s", path, result.status, result.body)
	}
	body, err := os.ReadFile(path)
	requireOK(t, err)
	digest := sha256.Sum256(body)
	if want := hex.EncodeToString(digest[:]); story.Digest != want {
		t.Errorf("import digest = %q, want %q", story.Digest, want)
	}
	return story
}

func assertStory(t *testing.T, identity projectIdentity, ref, body string, scope ...string) {
	t.Helper()
	result := runCommand(t, append(scope, "show", ref)...)
	assertProjectResult(t, result, identity)
	story := readStoryResult(t, result)
	digest := sha256.Sum256([]byte(body))
	if story.Text != body || story.Digest != hex.EncodeToString(digest[:]) {
		t.Errorf("show %s = text %q, digest %q, want text %q and digest %x", ref, story.Text, story.Digest, body, digest)
	}
}

func assertCatalog(t *testing.T, identity projectIdentity, refs, bodies []string, scope ...string) {
	t.Helper()
	result := runCommand(t, append(scope, "status")...)
	assertProjectResult(t, result, identity)
	var catalog struct{ Sources []struct{ Ref string } }
	requireOK(t, json.Unmarshal(result.body, &catalog))
	var got []string
	for _, source := range catalog.Sources {
		got = append(got, source.Ref)
	}
	if !slices.Equal(got, refs) {
		t.Errorf("status listed sources as %q, want import order %q", got, refs)
	}
	for _, body := range bodies {
		encoded, err := json.Marshal(strings.TrimSpace(body))
		requireOK(t, err)
		if strings.Contains(string(result.body), string(encoded[1:len(encoded)-1])) {
			t.Errorf("status disclosed source text: %s", result.body)
		}
	}
}

func assertProjectResult(t *testing.T, result commandResult, want projectIdentity) {
	t.Helper()
	if result.status != 0 || result.projectIdentity != want {
		t.Errorf("expected successful result for %+v, got status %d and %s", want, result.status, result.body)
	}
}
