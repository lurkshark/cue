package evals_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func recipeScript(description, args, body string) string {
	return `# cue {"api":1,"description":` + strconv.Quote(description) + `,"args":` + args + "}\n" + body + "\n"
}

func libraryScript(body string) string {
	return "# cue {\"api\":1}\n" + body + "\n"
}

func stageScriptAsset(kind, name, source string) string {
	return "project.add_" + kind + "(" + strconv.Quote(name) + ", " + strconv.Quote(source) + ")\n"
}

func commitScriptAssets(t *testing.T, root, code string) {
	t.Helper()
	_, staged := preview(t, root, previewTime, code)
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, staged).ID, "Save the named script assets"))
}

func runProjectRecipe(t *testing.T, root, name string, flags ...string) commandResult {
	t.Helper()
	return callScript(t, root, "", previewTime, "", append([]string{"run", "@project/" + name}, flags...)...)
}

func scriptHelpArgument(body any, name string) (map[string]any, bool) {
	switch node := body.(type) {
	case map[string]any:
		if descriptor, ok := node[name].(map[string]any); ok {
			return descriptor, true
		}
		if node["name"] == name {
			return node, true
		}
		for _, element := range node {
			if got, ok := scriptHelpArgument(element, name); ok {
				return got, true
			}
		}
	case []any:
		for _, element := range node {
			if got, ok := scriptHelpArgument(element, name); ok {
				return got, true
			}
		}
	}
	return nil, false
}

func Test_CUE_408_HelpInspectsRecipeWithoutRunningIt(t *testing.T) {
	root := t.TempDir()
	identity := initProject(t, root)
	const description = "Calculate a label from a rehearsal count."
	const args = `{"name":{"type":"string"},"count":{"type":"int","default":7,"min":5,"max":12}}`
	const body = `project.brief.update(title="This title must never be saved by help")
fail("recipe execution sentinel")`
	commitScriptAssets(t, root, stageScriptAsset("recipe", "rehearsal-label", recipeScript(description, args, body)))
	list := callScript(t, root, "", previewTime, "", "help", "recipes")
	successJSON[json.RawMessage](t, list)
	if !strings.Contains(string(list.body), "rehearsal-label") {
		t.Errorf("recipes help did not list the committed recipe: %s", list.body)
	}
	help := callScript(t, root, "", previewTime, "", "help", "@project/rehearsal-label")
	details := successJSON[any](t, help)
	if !strings.Contains(string(help.body), description) {
		t.Errorf("recipe help omitted its declared description: %s", help.body)
	}
	name, found := scriptHelpArgument(details, "name")
	if !found || name["type"] != "string" {
		t.Errorf("recipe help omitted the required string argument: %s", help.body)
	}
	count, found := scriptHelpArgument(details, "count")
	if !found || count["type"] != "int" || count["default"] != float64(7) || count["min"] != float64(5) || count["max"] != float64(12) {
		t.Errorf("recipe help omitted the declared count type, default or bounds: %s", help.body)
	}
	if got := evalAt[string](t, root, previewTime, "project.title"); got == "This title must never be saved by help" {
		t.Errorf("help executed the recipe: %q", got)
	}
	if changes := evalAt[[]savedChange](t, root, previewTime, "project.changes"); len(changes) != 1 {
		t.Errorf("help saved a change: %+v", changes)
	}
	if help.Project != "" && help.Project != identity.Project {
		t.Errorf("help resolved a different project: %s", help.body)
	}
}

func Test_CUE_408_InvalidRecipeHeaderNamesTheField(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	for _, test := range []struct{ name, header, field string }{
		{"missing-description", `{"api":1,"args":{}}`, "description"},
		{"missing-args", `{"api":1,"description":"Summarize a rehearsal"}`, "args"},
		{"missing-type", `{"api":1,"description":"Summarize a rehearsal","args":{"count":{}}}`, "type"},
		{"bad-default", `{"api":1,"description":"Summarize a rehearsal","args":{"count":{"type":"int","default":"many"}}}`, "default"},
		{"bad-range", `{"api":1,"description":"Summarize a rehearsal","args":{"count":{"type":"int","min":12,"max":5}}}`, "min"},
	} {
		t.Run(test.name, func(t *testing.T) {
			code := stageScriptAsset("recipe", "bad-header", "# cue "+test.header+"\nreport(1)\n")
			result := callScript(t, root, "", previewTime, "", "run", "-e", code)
			diagnostic := scriptFailure(t, result, "")
			if !commandMention(test.field).MatchString(diagnostic.Subject + " " + diagnostic.Message) {
				t.Errorf("expected the invalid field %q in %s", test.field, result.body)
			}
		})
	}
	if got := evalAt[[]savedChange](t, root, previewTime, "project.changes"); len(got) != 0 {
		t.Errorf("invalid recipe definitions saved changes: %+v", got)
	}
}

func Test_CUE_409_RecipeReceivesTypedArgumentsAndDefaults(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	const args = `{"label":{"type":"string"},"count":{"type":"int","default":3,"min":2,"max":5},"enabled":{"type":"bool","default":true},"scale":{"type":"number","default":1.25}}`
	const body = `report([args["label"], args["count"] + 1, not args["enabled"], args["scale"] * 2])
report([type(args["label"]), type(args["count"]), type(args["enabled"]), type(args["scale"])])`
	commitScriptAssets(t, root, stageScriptAsset("recipe", "coerce", recipeScript("Report typed rehearsal values", args, body)))
	for _, test := range []struct {
		name, values string
		flags        []string
	}{
		{"defaults", `["0012",4,false,2.5]`, []string{"--arg", "label=0012"}},
		{"inclusive-lower-bound", `["off",3,true,3]`, []string{"--arg", "label=off", "--arg", "count=2", "--arg", "enabled=false", "--arg", "scale=1.5"}},
		{"inclusive-upper-bound", `["true",6,false,2.5]`, []string{"--arg", "label=true", "--arg", "count=5"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			output := decodePreview(t, runProjectRecipe(t, root, "coerce", test.flags...))
			assertScriptReports(t, output, test.values, `["string","int","bool","float"]`)
		})
	}
}

func Test_CUE_409_InvalidRecipeArgumentsFailBeforeExecution(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	const args = `{"label":{"type":"string"},"count":{"type":"int","default":3,"min":2,"max":5}}`
	const sentinel = "recipe reached its first operation"
	commitScriptAssets(t, root, stageScriptAsset("recipe", "check-args", recipeScript("Check binding order", args, `fail("`+sentinel+`")`)))
	control := scriptFailure(t, runProjectRecipe(t, root, "check-args", "--arg", "label=valid"), "")
	if !strings.Contains(control.Message, sentinel) {
		t.Fatalf("the valid control must reach the recipe body, got %+v", control)
	}
	for _, test := range []struct {
		name, key string
		flags     []string
	}{
		{"missing", "label", nil},
		{"unknown", "extra", []string{"--arg", "label=valid", "--arg", "extra=1"}},
		{"repeated", "label", []string{"--arg", "label=valid", "--arg", "label=second"}},
		{"too-small", "count", []string{"--arg", "label=valid", "--arg", "count=1"}},
		{"too-large", "count", []string{"--arg", "label=valid", "--arg", "count=6"}},
		{"wrong-type", "count", []string{"--arg", "label=valid", "--arg", "count=many"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runProjectRecipe(t, root, "check-args", test.flags...)
			diagnostic := scriptFailure(t, result, "")
			if strings.Contains(diagnostic.Message, sentinel) || !commandMention(test.key).MatchString(diagnostic.Subject+" "+diagnostic.Message) {
				t.Errorf("expected input validation for %q before execution, got %s", test.key, result.body)
			}
		})
	}
}

func Test_CUE_410_LibraryValuesFunctionsAndTransitiveImports(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	const leaf = `base = 10
def increment(value):
    return value + 1`
	const top = `load("project:lib/leaf.star", "base", "increment")
start = base * 2
def scale():
    return increment(start)`
	const body = `load("project:lib/top.star", "start", "scale")
report([start, scale()])`
	commitScriptAssets(t, root, stageScriptAsset("library", "leaf", libraryScript(leaf))+
		stageScriptAsset("library", "top", libraryScript(top))+
		stageScriptAsset("recipe", "read-libraries", recipeScript("Read library exports", `{}`, body)))
	got := decodePreview(t, runProjectRecipe(t, root, "read-libraries"))
	assertScriptReports(t, got, `[20,21]`)
	if len(got.Changes) != 0 || len(got.Audio) != 0 {
		t.Errorf("pure library invocation caused effects: %+v", got)
	}
}

func libraryRunWithAssets(t *testing.T, root, assets string) commandResult {
	t.Helper()
	registration := callScript(t, root, "", previewTime, "", "run", "-e", assets)
	if registration.status != 0 {
		return registration
	}
	change := onlyChange(t, decodePreview(t, registration))
	applied := applyAt(t, root, previewTime, change.ID, "Store imports for the test recipe")
	if applied.status != 0 {
		return applied
	}
	receiptOf(t, applied)
	return runProjectRecipe(t, root, "check-libraries")
}

func Test_CUE_410_LibraryRejectsUnknownCyclesAndHostEffects(t *testing.T) {
	const recipe = `load("project:lib/top.star", "value")
report(value)`
	for _, test := range []struct{ name, source, other, explanation string }{
		{"unknown-library", `load("project:lib/missing-import.star", "value")`, "", `missing-import`},
		{"cycle", `load("project:lib/other.star", "value")`, `load("project:lib/top.star", "value")`, `(?i)cycl|recurs`},
		{"project-read-at-load", `value = project.title`, "", `(?i)\bproject\b|title|initializ`},
		{"project-edit-at-load", "project.brief.update(title=\"Load-time edit\")\nvalue = 1", "", `(?i)\bproject\b|update|initializ`},
		{"report-at-load", "report(\"Load-time report\")\nvalue = 1", "", `(?i)report|effect|initializ|top.level`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			assets := stageScriptAsset("library", "top", libraryScript(test.source))
			if test.other != "" {
				assets += stageScriptAsset("library", "other", libraryScript(test.other))
			}
			assets += stageScriptAsset("recipe", "check-libraries", recipeScript("Reject invalid imports", `{}`, recipe))
			result := libraryRunWithAssets(t, root, assets)
			diagnostic := scriptFailure(t, result, "")
			if !regexp.MustCompile(test.explanation).MatchString(diagnostic.Message + " " + diagnostic.Subject + " " + diagnostic.Operation) {
				t.Errorf("diagnostic should identify the forbidden load: %s", result.body)
			}
			if got := evalAt[string](t, root, previewTime, "project.title"); got == "Load-time edit" {
				t.Errorf("library initialization changed the project title to %q", got)
			}
		})
	}
}

func Test_CUE_410_LibraryCountBoundary(t *testing.T) {
	for _, count := range []int{16, 17} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			var assets, body strings.Builder
			for n := 0; n < count; n++ {
				name := fmt.Sprintf("part-%02d", n)
				assets.WriteString(stageScriptAsset("library", name, libraryScript("value = "+strconv.Itoa(n))))
				fmt.Fprintf(&body, "load(\"project:lib/%s.star\", value_%d=\"value\")\n", name, n)
			}
			fmt.Fprintf(&body, "report(value_%d)", count-1)
			assets.WriteString(stageScriptAsset("recipe", "check-libraries", recipeScript("Read each numbered library", `{}`, body.String())))
			result := libraryRunWithAssets(t, root, assets.String())
			if count == 16 {
				assertScriptReports(t, decodePreview(t, result), `15`)
				return
			}
			diagnostic := scriptFailure(t, result, "")
			if !regexp.MustCompile(`(?i)\b(?:16|17|libraries)\b`).MatchString(diagnostic.Message + " " + diagnostic.Limit) {
				t.Errorf("expected the library count limit, got %s", result.body)
			}
		})
	}
}

func Test_CUE_410_LibraryBytesCountEachDistinctFileOnce(t *testing.T) {
	left := libraryScript("load(\"project:lib/shared.star\", \"value\")\nleft = value\n# café")
	right := libraryScript("load(\"project:lib/shared.star\", \"value\")\nright = value\n# 月")
	leaf := libraryScript("value = 12")
	const body = `load("project:lib/left.star", "left")
load("project:lib/right.star", "right")
report(left + right)`
	for _, bytes := range []int{256 * 1024, 256*1024 + 1} {
		t.Run(strconv.Itoa(bytes), func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			padding := bytes - len(left) - len(right) - len(leaf) - len("#\n")
			shared := leaf + "#" + strings.Repeat("x", padding) + "\n"
			assets := stageScriptAsset("library", "shared", shared) +
				stageScriptAsset("library", "left", left) +
				stageScriptAsset("library", "right", right) +
				stageScriptAsset("recipe", "check-libraries", recipeScript("Read one shared module twice", `{}`, body))
			result := libraryRunWithAssets(t, root, assets)
			if bytes == 256*1024 {
				assertScriptReports(t, decodePreview(t, result), `24`)
				return
			}
			diagnostic := scriptFailure(t, result, "")
			if !regexp.MustCompile(`(?i)256|262144|byte|size`).MatchString(diagnostic.Message + " " + diagnostic.Limit) {
				t.Errorf("expected the imported byte limit, got %s", result.body)
			}
		})
	}
}

func Test_CUE_411_NamedRecipeReadsCommittedVersionsAndRecordsThem(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	const name = "commit-label"
	oldLeaf := libraryScript(`suffix = "Old library"`)
	newLeaf := libraryScript(`suffix = "New library"`)
	adapter := libraryScript("load(\"project:lib/tail.star\", \"suffix\")\ndef label(prefix):\n    return prefix + suffix")
	const recipeFormat = `load("project:lib/adapter.star", "label")
project.brief.update(title=label(%q))
report(project.title)`
	oldRecipe := recipeScript("Write the first title", `{}`, fmt.Sprintf(recipeFormat, "Old recipe / "))
	newRecipe := recipeScript("Write the second title", `{}`, fmt.Sprintf(recipeFormat, "New recipe / "))
	commitScriptAssets(t, root, stageScriptAsset("library", "tail", oldLeaf)+
		stageScriptAsset("library", "adapter", adapter)+stageScriptAsset("recipe", name, oldRecipe))
	recipes := evalAt[[]struct{ Ref string }](t, root, previewTime, "project.recipes")
	if len(recipes) != 1 || recipes[0].Ref != "@project/"+name {
		t.Errorf("project.recipes should identify the committed recipe, got %+v", recipes)
	}
	assertDefaultResultsOmit(t, root, []string{"project.recipes"}, []string{"digest", "recipe_digest"}, oldRecipe)
	assertSummaryMatchesReport(t, root, "project.recipes", "ref", strconv.Quote("@project/"+name))
	for _, dir := range []string{"lib", "recipes"} {
		requireOK(t, os.MkdirAll(filepath.Join(root, dir), 0o700))
	}
	writeScriptInput(t, filepath.Join(root, "lib"), "tail.star", []byte(`fail("Loose library ran")`))
	looseRecipe := writeScriptInput(t, filepath.Join(root, "recipes"), name+".star", []byte(`report("Explicit loose script")`))
	assertScriptReports(t, decodePreview(t, callScript(t, root, "", previewTime, "", "run", looseRecipe)), `"Explicit loose script"`)

	_, pendingLibrary := preview(t, root, previewTime, stageScriptAsset("library", "tail", newLeaf))
	oldOutput := decodePreview(t, runProjectRecipe(t, root, name))
	assertScriptReports(t, oldOutput, `"Old recipe / Old library"`)
	oldChange := onlyChange(t, oldOutput)
	oldApplied := applyAt(t, root, previewTime, oldChange.ID, "Apply the original recipe result")
	_, oldReceipt := receiptOf(t, oldApplied)
	assertRecipeVersions(t, oldReceipt, oldRecipe, adapter, oldLeaf)
	evalTitle(t, root, previewTime, "Old recipe / Old library", oldApplied.projectIdentity)

	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, pendingLibrary).ID, "Replace the shared library"))
	_, pendingRecipe := preview(t, root, previewTime, stageScriptAsset("recipe", name, newRecipe))
	withNewLibrary := decodePreview(t, runProjectRecipe(t, root, name))
	assertScriptReports(t, withNewLibrary, `"Old recipe / New library"`)
	_, libraryReceipt := receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, withNewLibrary).ID, "Apply the original recipe with its updated library"))
	assertRecipeVersions(t, libraryReceipt, oldRecipe, adapter, newLeaf)

	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, pendingRecipe).ID, "Replace the recipe"))
	latest := decodePreview(t, runProjectRecipe(t, root, name))
	assertScriptReports(t, latest, `"New recipe / New library"`)
	_, latestReceipt := receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, latest).ID, "Apply the updated recipe"))
	assertRecipeVersions(t, latestReceipt, newRecipe, adapter, newLeaf)
	saved := evalAt[json.RawMessage](t, root, previewTime, changeExpr(oldChange.ID)+".receipt")
	assertEqualJSON(t, saved, oldReceipt)
}

func assertRecipeVersions(t *testing.T, receipt json.RawMessage, sources ...string) {
	t.Helper()
	for _, source := range sources {
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(source)))
		if !strings.Contains(string(receipt), strconv.Quote(digest)) {
			t.Errorf("receipt is missing source version %s: %s", digest, receipt)
		}
	}
}

func Test_CUE_411_ProjectCannotShadowBuiltInImportStory(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	const story = "A built-in rehearsal story\r\nCafé"
	path := writeScriptInput(t, t.TempDir(), "story.txt", []byte(story))
	const ref = "@builtin/import-story"
	help := successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "help", "recipes"))
	if !strings.Contains(string(help), ref) {
		t.Errorf("recipes help should list the built-in %s, got %s", ref, help)
	}
	counterfeit := recipeScript("Attempt to shadow a built-in", `{"id":{"type":"string"}}`, `project.add_source(args["id"], "Counterfeit text")`)
	shadow := callScript(t, root, "", previewTime, "", "run", "-e", stageScriptAsset("recipe", "import-story", counterfeit))
	if shadow.status != 0 {
		diagnostic := scriptFailure(t, shadow, "")
		if !regexp.MustCompile(`(?i)import-story|reserved|built-in|builtin`).MatchString(diagnostic.Message + " " + diagnostic.Subject) {
			t.Errorf("expected a diagnostic for the built-in name, got %s", shadow.body)
		}
	} else {
		change := onlyChange(t, decodePreview(t, shadow))
		receiptOf(t, applyAt(t, root, previewTime, change.ID, "Register the project-local name"))
	}
	staged := decodePreview(t, callScript(t, root, "", previewTime, "", "run", ref, "--arg", "id=opening", "--file", "story="+path))
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, staged).ID, "Import the story using the built-in"))
	if got := evalAt[string](t, root, previewTime, `project.source("opening").text`); got != story {
		t.Errorf("built-in imported %q, want the named file contents %q", got, story)
	}
}

func Test_CUE_416_RecipeAndLibraryRequireAPIVersion(t *testing.T) {
	for _, kind := range []string{"recipe", "library"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			const header = `# cue {"description":"Missing an API version","args":{}}`
			source := header + "\nvalue = 1\n"
			if kind == "library" {
				source = "# cue {}\nvalue = 1\n"
			}
			result := callScript(t, root, "", previewTime, "", "run", "-e", stageScriptAsset(kind, "missing-api", source))
			diagnostic := scriptFailure(t, result, "")
			if !commandMention("api").MatchString(diagnostic.Subject + " " + diagnostic.Message) {
				t.Errorf("missing API declaration should identify api, got %s", result.body)
			}
		})
	}
}

func Test_CUE_416_UnsupportedRecipeAndLibraryVersionsNameBothVersions(t *testing.T) {
	const sentinel = "incompatible script body started"
	for _, kind := range []string{"recipe", "library"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			source := libraryScript("value = fail(" + strconv.Quote(sentinel) + ")")
			if kind == "recipe" {
				source = recipeScript("Require an unavailable API version", `{}`, `fail("`+sentinel+`")`)
			}
			source = strings.Replace(source, `"api":1`, `"api":309`, 1)
			assets := stageScriptAsset(kind, "unsupported-api", source)
			if kind == "library" {
				const body = `load("project:lib/unsupported-api.star", "value")
report(value)`
				assets += stageScriptAsset("recipe", "check-libraries", recipeScript("Load the incompatible library", `{}`, body))
			}
			result := callScript(t, root, "", previewTime, "", "run", "-e", assets)
			if result.status == 0 {
				change := onlyChange(t, decodePreview(t, result))
				result = applyAt(t, root, previewTime, change.ID, "Store the versioned asset")
				if result.status == 0 {
					name := "unsupported-api"
					if kind == "library" {
						name = "check-libraries"
					}
					result = runProjectRecipe(t, root, name)
				}
			}
			diagnostic := scriptFailure(t, result, "")
			detail := diagnostic.Subject + " " + diagnostic.Message + " " + diagnostic.Hint
			if strings.Contains(detail, sentinel) || !regexp.MustCompile(`\b309\b`).MatchString(detail) || !regexp.MustCompile(`\b1\b`).MatchString(detail) {
				t.Errorf("expected declared API 309 and supported API 1 before evaluation, got %s", result.body)
			}
		})
	}
}
