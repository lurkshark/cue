package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	roomRecipe  = "@project/room"
	roomPath    = "recipes/room.star"
	roomLibrary = "project:lib/room.star"
	roomDetail  = "project:lib/detail.star"
)

func Test_CUE_144_DiscoverAndInspectRecipesAndLibrariesWithoutExecution(t *testing.T) {
	root, base := newRecipeProject(t)
	const description = "Compare a room treatment"
	library := recipeSource("Reusable room settings", "[]", "{}", "settings = 1 // 0\n")
	source := recipeSource(description, `["project.read","audio.render"]`, `{"preset":{"type":"string","default":"hall"}}`,
		"report(1 // 0)\n")
	writeStory(t, "lib/room.star", library)
	writeStory(t, roomPath, source)

	assertRecipeList(t, hostedCommand(t, "", "api", "recipes"), base.Project, "recipes", nil)
	assertLedgerRejection(t, hostedCommand(t, "", "run", roomRecipe))
	assertRecipeList(t, hostedCommand(t, "", "api", "libraries"), base.Project, "libraries",
		map[string]string{"@project/lib/room": "Reusable room settings"})
	inspected := readRecipeDocument(t, hostedCommand(t, "", "show", "@project/lib/room"), base.Project)
	assertRecipeSource(t, inspected, "@project/lib/room", library)
	if inspected.APIVersion != 1 || inspected.Description != "Reusable room settings" || inspected.Capabilities == nil || len(inspected.Capabilities) != 0 {
		t.Errorf("library inspection lost header metadata: %+v", inspected)
	}

	registerRoomRecipe(t, base.Project)
	caller := t.TempDir()
	t.Chdir(caller)
	assertRecipeList(t, hostedCommand(t, "", "--project", root, "api", "recipes"), base.Project, "recipes",
		map[string]string{roomRecipe: description})
	doc := readRecipeDocument(t, hostedCommand(t, "", "--project", root, "show", roomRecipe), base.Project)
	assertRecipeSource(t, doc, roomRecipe, source)
	if doc.APIVersion != 1 || doc.Description != description || !slices.Equal(slices.Sorted(slices.Values(doc.Capabilities)), []string{"audio.render", "project.read"}) {
		t.Errorf("recipe inspection lost header metadata: %+v", doc)
	}
	assertHostedValue(t, doc.Arguments, map[string]any{"preset": map[string]any{"type": "string", "default": "hall"}})
	// It is valid code that would fail if any discovery command evaluated it.
	assertPlaybackFailure(t, hostedCommand(t, "", "--project", root, "run", roomRecipe), "SCRIPT_FAILED")
}

func Test_CUE_144_RegistrationPinsSourceAndTransitiveImports(t *testing.T) {
	root, base := newRecipeProject(t)
	source := recipeSource("Report the room", "[]", "{}",
		"load(\""+roomLibrary+"\", \"room\")\nreport([\"first\", room()])\n")
	source = strings.ReplaceAll(source, "\n", "\r\n")
	library := writeRoomLibrary(t)
	leaf := writeRoomDetail(t, "háll")
	writeStory(t, roomPath, source)
	registerRoomRecipe(t, base.Project)

	caller := filepath.Join(root, "notes")
	requireOK(t, os.MkdirAll(filepath.Join(caller, "lib"), 0o755))
	writeStory(t, filepath.Join(caller, "lib", "detail.star"), "invalid competing module !\n")
	t.Chdir(caller)
	assertPinnedRoom(t, base.Project, source, library, leaf)
	assertRecipeReports(t, hostedCommand(t, "", "run", roomRecipe), base.Project, []any{"first", "háll"})

	liveLeaf := recipeSource("A new room", "[]", "{}", "detail = \"outdoors\"\n")
	writeStory(t, "../lib/detail.star", liveLeaf)
	assertRecipeReports(t, hostedCommand(t, "", "run", "../"+roomPath), base.Project, []any{"first", "outdoors"})
	assertRecipeReports(t, hostedCommand(t, "", "run", roomRecipe), base.Project, []any{"first", "háll"})

	liveSource := strings.Replace(source, "\"first\"", "\"second\"", 1)
	writeStory(t, "../"+roomPath, liveSource)
	assertRecipeReports(t, hostedCommand(t, "", "run", "../"+roomPath), base.Project, []any{"second", "outdoors"})
	assertPinnedRoom(t, base.Project, source, library, leaf)
	requireOK(t, os.Remove("../lib/detail.star"))
	requireOK(t, os.Remove("../lib/room.star"))
	requireOK(t, os.Remove("../"+roomPath))
	assertRecipeReports(t, hostedCommand(t, "", "run", roomRecipe), base.Project, []any{"first", "háll"})
	assertPinnedRoom(t, base.Project, source, library, leaf)

	writeStory(t, "../"+roomPath, liveSource)
	writeStory(t, "../lib/room.star", library)
	writeStory(t, "../lib/detail.star", liveLeaf)
	registerRoomRecipe(t, base.Project)
	assertPinnedRoom(t, base.Project, liveSource, library, liveLeaf)
	assertRecipeReports(t, hostedCommand(t, "", "run", roomRecipe), base.Project, []any{"second", "outdoors"})
}

func Test_CUE_144_InvalidRegistrationPreservesThePreviousVersion(t *testing.T) {
	_, base := newRecipeProject(t)
	source := recipeSource("Usable before and after failed registration", "[]", "{}", "report(17)\n")
	writeStory(t, roomPath, source)
	registerRoomRecipe(t, base.Project)
	// This module exists on disk. A relative load cannot select it.
	writeStory(t, "lib/room.star", recipeSource("A room", "[]", "{}", "value = 42\n"))

	for _, tc := range []struct{ name, input string }{
		{"malformed header", "# cue {\nreport(99)\n"},
		{"incompatible API", strings.Replace(source, `"api_version":1`, `"api_version":99`, 1)},
		{"missing dependency", recipeSource("Broken import", "[]", "{}",
			"load(\"project:lib/missing.star\", \"value\")\nreport(value)\n")},
		{"non-project load", recipeSource("Undeclared namespace", "[]", "{}",
			"load(\"lib/room.star\", \"value\")\nreport(value)\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeStory(t, roomPath, tc.input)
			assertLedgerRejection(t, hostedCommand(t, "", "register", roomRecipe))
			doc := readRecipeDocument(t, hostedCommand(t, "", "show", roomRecipe), base.Project)
			assertRecipeSource(t, doc, roomRecipe, source)
			assertRecipeReports(t, hostedCommand(t, "", "run", roomRecipe), base.Project, 17)
		})
	}
}

func Test_CUE_145_RecipeArgumentsPreserveTypesDefaultsAndLiteralText(t *testing.T) {
	_, base := newRecipeProject(t)
	source := recipeSource("Echo typed inputs", "[]", typedRecipeSchema, `report([
    args["title"], args["active"], args["count"], args["gain"], args["tag"],
    [type(args[k]) for k in ["title", "active", "count", "gain", "tag"]],
])
`)
	writeStory(t, roomPath, source)
	registerRoomRecipe(t, base.Project)
	const literal = "glass=window\n\")\nreport(project.title)\n# café"
	types := []string{"string", "bool", "int", "float", "string"}
	assertRecipeReports(t, hostedCommand(t, "", "run", roomRecipe, "--arg", "title="+literal,
		"--arg", "active=false", "--arg", "count=2", "--arg", "gain=-1.25"), base.Project,
		[]any{literal, false, 2, -1.25, "foyer", types})
	assertRecipeReports(t, hostedCommand(t, "", "run", roomRecipe, "--arg", "gain=3.75", "--arg", "count=5",
		"--arg", "title=True", "--arg", "tag=gallery", "--arg", "active=true"), base.Project,
		[]any{"True", true, 5, 3.75, "gallery", types})
}

func Test_CUE_145_InvalidArgumentsFailBeforeRecipeExecution(t *testing.T) {
	_, base := newRecipeProject(t)
	source := recipeSource("Validation precedes this failure", "[]", typedRecipeSchema, "fail(\"recipe body was reached\")\n")
	writeStory(t, roomPath, source)
	current := registerRoomRecipe(t, base.Project)
	valid := []string{"title=Lobby", "active=true", "count=3", "gain=0.5"}

	for _, tc := range []struct {
		name, key, value string
		index            int
	}{
		{"missing string", "title", "", 0},
		{"missing bool", "active", "", 1},
		{"missing int", "count", "", 2},
		{"missing number", "gain", "", 3},
		{"fractional int", "count", "count=2.5", 2},
		{"invalid bool", "active", "active=maybe", 1},
		{"invalid number", "gain", "gain=quiet", 3},
		{"nonfinite number", "gain", "gain=NaN", 3},
		{"int below minimum", "count", "count=1", 2},
		{"number above maximum", "gain", "gain=3.76", 3},
		{"extra argument", "extra", "extra=unused", -1},
		{"repeated argument", "title", "title=Lobby", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := slices.Clone(valid)
			switch {
			case tc.index < 0:
				values = append(values, tc.value)
			case tc.value == "":
				values = slices.Delete(values, tc.index, tc.index+1)
			default:
				values[tc.index] = tc.value
			}
			args := workingApplyArgs("validation", "Exercise argument validation.", roomRecipe)
			for _, value := range values {
				args = append(args, "--arg", value)
			}
			result := hostedCommand(t, "", args...)
			assertPlaybackFailure(t, result, "INVALID_RECIPE_ARGUMENT")
			assertSceneErrorSubject(t, result, tc.key)
			if bytes.Contains(result.body, []byte("recipe body was reached")) {
				t.Errorf("invalid arguments reached the recipe: %s", result.body)
			}
		})
	}
	assertLedgerSuccess(t, hostedCommand(t, "", "status"), current)
	control := hostedCommand(t, "", "run", roomRecipe, "--arg", valid[0], "--arg", valid[1], "--arg", valid[2], "--arg", valid[3])
	assertPlaybackFailure(t, control, "SCRIPT_FAILED")
	if !bytes.Contains(control.body, []byte("recipe body was reached")) {
		t.Errorf("valid arguments did not reach the recipe: %s", control.body)
	}
}

func Test_CUE_145_ApplyReceiptAndRetryUseEffectiveArgumentsAndPinnedDependencies(t *testing.T) {
	_, base := newRecipeProject(t)
	library := writeRoomLibrary(t)
	leaf := writeRoomDetail(t, "Glass")
	source := recipeSource("Set the working title", `["project.read","project.edit"]`,
		`{"title":{"type":"string"},"active":{"type":"bool","default":true},"count":{"type":"int","default":2},"gain":{"type":"number","default":-1.5}}`, `load("project:lib/room.star", "room")
if args["active"]:
    project.brief.update(title=room() + ": " + args["title"])
report(project.brief.title)
`)
	writeStory(t, roomPath, source)
	registered := registerRoomRecipe(t, base.Project)
	const reason = "Apply the chosen room title."
	args := workingApplyArgs("room-title", reason, roomRecipe)
	first := hostedCommand(t, "", append(slices.Clone(args), "--arg", "title=Lobby", "--arg", "count=3")...)
	readWorkingCommit(t, first, registered, reason, true)
	assertRecipeReports(t, first, base.Project, "Glass: Lobby")
	assertHostedValue(t, evalHosted(t, "project.title"), "Glass: Lobby")
	var run struct {
		Receipt struct {
			ScriptDigest string            `json:"script_digest"`
			Arguments    json.RawMessage   `json:"arguments"`
			Dependencies map[string]string `json:"dependencies"`
		} `json:"receipt"`
	}
	requireOK(t, json.Unmarshal(first.body, &run))
	assertHostedValue(t, run.Receipt.Arguments, map[string]any{"title": "Lobby", "active": true, "count": 3, "gain": -1.5})
	if run.Receipt.ScriptDigest != voiceSampleDigest([]byte(source)) || !reflect.DeepEqual(run.Receipt.Dependencies, recipeDependencies(library, leaf)) {
		t.Errorf("apply receipt lost exact script or transitive dependencies: %s", first.body)
	}
	later, _ := answerInterview(t, first.projectIdentity, "title", "A later director title")

	// Changing only a transitive file has no effect until re-registration.
	writeStory(t, "lib/detail.star", leaf+"# A byte-only change.\n")
	call, now := newHostedBoundary(t, nil)
	equivalent := append(slices.Clone(args), "--arg", "count=3", "--arg", "gain=-1.5", "--arg", "active=true", "--arg", "title=Lobby")
	retry, _ := call(t, now.Add(time.Minute), "", equivalent...)
	assertEquivalentWorkflowResults(t, first, retry)
	assertPlaybackFailure(t, hostedCommand(t, "", append(slices.Clone(args), "--arg", "title=Lobby", "--arg", "count=4")...), "RUN_KEY_CONFLICT")
	assertLedgerSuccess(t, hostedCommand(t, "", "status"), later)

	registerRoomRecipe(t, base.Project)
	assertPlaybackFailure(t, hostedCommand(t, "", equivalent...), "RUN_KEY_CONFLICT")
	assertHostedValue(t, evalHosted(t, "project.title"), "A later director title")

	writeStory(t, "lib/detail.star", leaf)
	registerRoomRecipe(t, base.Project)
	assertEquivalentWorkflowResults(t, first, hostedCommand(t, "", equivalent...))
	assertHostedValue(t, evalHosted(t, "project.title"), "A later director title")
}

const typedRecipeSchema = `{"title":{"type":"string"},` +
	`"active":{"type":"bool"},` +
	`"count":{"type":"int","min":2,"max":5},` +
	`"gain":{"type":"number","min":-1.25,"max":3.75},` +
	`"tag":{"type":"string","default":"foyer"}}`

func newRecipeProject(t *testing.T) (string, projectIdentity) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "show")
	base := initProject(t, root)
	t.Chdir(root)
	requireOK(t, os.Mkdir("recipes", 0o755))
	requireOK(t, os.Mkdir("lib", 0o755))
	return root, base
}

func recipeSource(description, capabilities, arguments, body string) string {
	return fmt.Sprintf("# cue {\"api_version\":1,\"description\":%q,\"capabilities\":%s,\"arguments\":%s}\n%s",
		description, capabilities, arguments, body)
}

func writeRoomLibrary(t *testing.T) string {
	t.Helper()
	source := recipeSource("Return the room setting", "[]", "{}",
		"load(\""+roomDetail+"\", \"detail\")\ndef room():\n    return detail\n")
	writeStory(t, "lib/room.star", source)
	return source
}

func writeRoomDetail(t *testing.T, value string) string {
	t.Helper()
	source := recipeSource("Define the room setting", "[]", "{}", "detail = \""+value+"\"\n")
	writeStory(t, "lib/detail.star", source)
	return source
}

func registerRoomRecipe(t *testing.T, project string) projectIdentity {
	t.Helper()
	result := hostedCommand(t, "", "register", roomRecipe)
	assertInterviewSuccess(t, result, project)
	return result.projectIdentity
}

func recipeDependencies(library, leaf string) map[string]string {
	return map[string]string{roomLibrary: voiceSampleDigest([]byte(library)), roomDetail: voiceSampleDigest([]byte(leaf))}
}

type recipeDocument struct {
	Ref          string
	Digest       string
	Source       string
	Description  string
	APIVersion   int `json:"api_version"`
	Capabilities []string
	Arguments    json.RawMessage
	Dependencies map[string]string
}

func readRecipeDocument(t *testing.T, result commandResult, project string) recipeDocument {
	t.Helper()
	assertInterviewSuccess(t, result, project)
	var doc recipeDocument
	requireOK(t, json.Unmarshal(result.body, &doc))
	return doc
}

func assertRecipeSource(t *testing.T, doc recipeDocument, ref, source string) {
	t.Helper()
	if doc.Ref != ref || doc.Source != source || doc.Digest != voiceSampleDigest([]byte(source)) {
		t.Errorf("expected exact source and byte digest for %s, got %+v", ref, doc)
	}
}

func assertPinnedRoom(t *testing.T, project, source, library, leaf string) {
	t.Helper()
	doc := readRecipeDocument(t, hostedCommand(t, "", "show", roomRecipe), project)
	assertRecipeSource(t, doc, roomRecipe, source)
	if !reflect.DeepEqual(doc.Dependencies, recipeDependencies(library, leaf)) {
		t.Errorf("expected exact direct and transitive pins, got %v", doc.Dependencies)
	}
}

func assertRecipeList(t *testing.T, result commandResult, project, key string, want map[string]string) {
	t.Helper()
	assertInterviewSuccess(t, result, project)
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal(result.body, &fields))
	var entries []recipeDocument
	requireOK(t, json.Unmarshal(fields[key], &entries))
	if entries == nil || len(entries) != len(want) {
		t.Fatalf("expected %s summaries for %v, got %s", key, want, result.body)
	}
	for _, entry := range entries {
		if description, found := want[entry.Ref]; !found || entry.Description != description || entry.Source != "" {
			t.Errorf("unexpected %s summary: %+v", key, entry)
		}
	}
}

func assertRecipeReports(t *testing.T, result commandResult, project string, want any) {
	t.Helper()
	assertInterviewSuccess(t, result, project)
	var run struct{ Reports []json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &run))
	if len(run.Reports) != 1 {
		t.Fatalf("expected one report, got %s", result.body)
	}
	assertHostedValue(t, run.Reports[0], want)
}
