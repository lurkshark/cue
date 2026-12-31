package evals_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	reviewJoinsRef     = "@builtin/review-joins"
	reviewJoinsExample = "cue run " + reviewJoinsRef + " --arg scene=01"
)

func Test_CUE_374_WorkflowsExplainsWhenAndHowToScript(t *testing.T) {
	t.Chdir(t.TempDir())
	help := hostedCommand(t, "", "help", "workflows")
	if help.status != 0 {
		t.Fatalf("workflow help should work outside a project, got %s", help.body)
	}
	description := editorialField[string](t, help.body, "description")
	script := `\b(?:script\w*|automat\w*)\b`
	for _, task := range []string{
		`\b(?:many|multiple|several|across|spanning|every|all)\b[^.!?]*\bscenes?\b`,
		`\b(?:repeat\w*|recurr\w*|reus\w*|again)\b`,
	} {
		assertScriptingText(t, description, `(?:`+task+`[^\n]*`+script+`|`+script+`[^\n]*`+task+`)`)
	}
	for _, mode := range []struct{ command, purpose string }{
		{`\bcue eval\b`, `\b(?:question\w*|quer\w*|ask\w*|inspect\w*|read-only)\b`},
		{`\bcue run\b`, `\bpreview\w*\b`},
		{`\bcue run\b`, `\b(?:edit\w*|chang\w*|modif\w*)\b`},
		{`\bcue api\b`, `\b(?:operation\w*|function\w*|method\w*)\b`},
	} {
		assertScriptingText(t, description, `(?:`+mode.command+`[^.!?]*`+mode.purpose+`|`+mode.purpose+`[^.!?]*`+mode.command+`)`)
	}
	for _, limit := range []string{
		`\b(?:place|submit|make)\w*\b[^.!?]*\border\w*\b`,
		`\b(?:grant|authoriz)\w*\b[^.!?]*\bspend\w*\b`,
		`\b(?:grant|giv|authoriz)\w*\b[^.!?]*\bpermission\w*\b`,
		`\bapprov\w*\b[^.!?]*\b(?:work|result\w*|edit\w*|take\w*)\b`,
	} {
		assertScriptingText(t, description, `\bscripts?\b[^.!?]*\b(?:cannot|can['’]t|never|may not|must not|do not|don['’]t)\b[^.!?]*`+limit)
	}
}

func Test_CUE_375_ReviewAndListenHelpRunsJoinRecipe(t *testing.T) {
	f := newImmutableClipFixture(t, reelRate, 2, listenStereoSamples(900*reelFramesPerMS))
	commands := make(map[string][]string)
	for _, topic := range []string{"review", "listen"} {
		t.Run(topic, func(t *testing.T) {
			help := hostedCommand(t, "", "help", topic)
			assertEquivalentWorkflowResults(t, help, hostedCommand(t, "", topic, "--help"))
			description := editorialField[string](t, help.body, "description")
			examples := editorialField[[]string](t, help.body, "examples")
			if example := regexp.MustCompile(`\bcue run @builtin/review-joins --arg scene=01\b`).FindString(description); example != "" {
				commands[topic] = discoveryExampleArgs(t, example)
			} else if index := slices.Index(examples, reviewJoinsExample); index >= 0 {
				commands[topic] = discoveryExampleArgs(t, examples[index])
			} else {
				t.Errorf("help %s should name %q", topic, reviewJoinsExample)
			}
			assertScriptingText(t, description, `\b(?:hear|audition|listen to|play)\w*\b[^.!?]*\b(?:(?:all|the)\b[^.!?]*\bjoins|(?:every|each)\b[^.!?]*\bjoin)\b`)
			const savedEdit = `\b(?:sav|commit)\w*[^.!?]*\bedit\b`
			const requires = `\b(?:needs?|requir\w*|must|only|with|has|have|when|after)\b`
			assertScriptingText(t, description, `(?:`+requires+`[^.!?]*\bscene\b[^.!?]*`+savedEdit+`|\bscene\b[^.!?]*`+requires+`[^.!?]*`+savedEdit+`|`+requires+`[^.!?]*`+savedEdit+`[^.!?]*\bscene\b)`)
			const noJoins = `\b(?:no|zero|without)\s+joins\b`
			const noAudio = `\b(?:(?:play\w*|hear\w*|return\w*|produce\w*)\s+(?:nothing|no (?:audio|auditions?|playback))|nothing to (?:play|hear)|no (?:audio|auditions?|playback)|silent)\b`
			assertScriptingText(t, description, `(?:`+noJoins+`[^.!?]*`+noAudio+`|`+noAudio+`[^.!?]*`+noJoins+`)`)
		})
	}

	for _, tc := range []struct {
		key, edit string
		joins     int
	}{
		{"single-clip", `a.clip(0, 400)`, 0},
		{"multiple-clips", `audio.join([a.clip(0, 200), a.clip(300, 500), a.clip(600, 800)])`, 2},
	} {
		t.Run(tc.key, func(t *testing.T) {
			const setup = "scene = project.scene(\"01\")\na = scene.take(\"performance\").audio\n"
			apply := workingApplyArgs(tc.key, "Save the selected excerpts.", "-")
			f.current = assertSceneWrite(t, f.current, hostedCommand(t, setup+"scene.set_edit("+tc.edit+")\n", apply...))
			for _, topic := range []string{"review", "listen"} {
				args := commands[topic]
				if args == nil {
					// Check the saved-edit fixture even when the baseline omits the command.
					args = discoveryExampleArgs(t, reviewJoinsExample)
				}
				result := runTreatmentScript(t, f.playbackFixture, "", "", args...)
				review := readJoinReview(t, result, f.current)
				joins := review.joins(t)
				if len(joins) != tc.joins || len(review.Audio) != tc.joins {
					t.Fatalf("%s example should find and audition %d joins, got %d joins and %d auditions", topic, tc.joins, len(joins), len(review.Audio))
				}
				for i, audition := range review.Audio {
					if audition.Handle == "" || audition.Label == "" || audition.Label != joins[i].Label {
						t.Errorf("%s example should return a playable handle for join %d, got %+v", topic, i+1, audition)
						continue
					}
					f.samples(t, audition.Handle, joins[i].OutputEnd-joins[i].OutputStart)
				}
			}
		})
	}
}

func Test_CUE_376_BuiltinsAreSeparateFromRegisteredRecipes(t *testing.T) {
	t.Chdir(t.TempDir())
	outside := readBuiltinRecipeList(t, hostedCommand(t, "", "api", "recipes"))
	_, project := newRecipeProject(t)
	before := hostedCommand(t, "", "api", "recipes")
	assertRecipeList(t, before, project.Project, "recipes", nil)
	inside := readBuiltinRecipeList(t, before)
	if !maps.Equal(inside, outside) {
		t.Errorf("built-in recipes depend on project discovery, inside %v and outside %v", inside, outside)
	}

	const sameName = "@project/review-joins"
	const description = "Project recipe with the same name as a built-in"
	writeStory(t, "recipes/review-joins.star", recipeSource(description, "[]", "{}", "report(1)\n"))
	writeStory(t, "recipes/unregistered.star", recipeSource("Unregistered recipe", "[]", "{}", "report(2)\n"))
	registration := hostedCommand(t, "", "register", sameName)
	assertInterviewSuccess(t, registration, project.Project)
	after := hostedCommand(t, "", "api", "recipes")
	assertLedgerSuccess(t, after, registration.projectIdentity)
	assertRecipeList(t, after, project.Project, "recipes", map[string]string{sameName: description})
	listed := readBuiltinRecipeList(t, after)
	if !maps.Equal(listed, inside) {
		t.Errorf("registering a project recipe changed built-in summaries from %v to %v", inside, listed)
	}
	for ref, description := range listed {
		doc := readRecipeDocument(t, hostedCommand(t, "", "show", ref), project.Project)
		if doc.Ref != ref || doc.Description != description {
			t.Errorf("built-in summary %q %q differs from inspected recipe %q %q", ref, description, doc.Ref, doc.Description)
		}
	}
}

func Test_CUE_377_RecipeAndLibraryDiscoveryWithoutProject(t *testing.T) {
	caller := t.TempDir()
	t.Chdir(caller)
	before := snapshotTree(t, caller)
	for _, action := range []string{"recipes", "libraries"} {
		t.Run(action, func(t *testing.T) {
			result := hostedCommand(t, "", "api", action)
			if result.status != 0 {
				t.Fatalf("api %s should succeed outside a project, got %s", action, result.body)
			}
			var fields map[string]json.RawMessage
			requireOK(t, json.Unmarshal(result.body, &fields))
			for _, key := range []string{"project", "revision"} {
				if _, found := fields[key]; found {
					t.Errorf("projectless result contains %s: %s", key, result.body)
				}
			}
			entries := editorialField[[]json.RawMessage](t, result.body, action)
			if entries == nil || len(entries) != 0 {
				t.Errorf("api %s should return an empty array, got %s", action, fields[action])
			}
			guidance := editorialField[string](t, result.body, "guidance")
			assertScriptingText(t, guidance, `(?:\b`+action+`\b[^.!?]*\bproject\b|\bproject\b[^.!?]*\b`+action+`\b)`)
			assertScriptingText(t, guidance, `(?:--project\s+\S+\s+api\s+`+action+`\b|\b(?:run|use|re-?run|repeat|list)\b[^.!?]*\b(?:from|inside|within|in)\b[^.!?]*\bproject\b|\b(?:enter|open|cd|switch to|change to)\b[^.!?]*\bproject\b)`)
		})
	}
	assertTree(t, caller, before)
}

func Test_CUE_377_RecipeAndLibraryDiscoveryPreservesProjectErrors(t *testing.T) {
	root, project := newRecipeProject(t)
	writeStory(t, "lib/room.star", recipeSource("Use the room settings", "[]", "{}", "settings = 1\n"))
	broken := filepath.Join(root, "broken")
	initProject(t, broken)
	writeStory(t, filepath.Join(broken, projectMarker), "{broken")
	caller := filepath.Join(broken, "notes")
	requireOK(t, os.Mkdir(caller, 0o755))
	newer, _, _ := catalogSourceProject(t)
	setCatalogVersion(t, newer, readCatalogVersion(t, newer)+1)
	t.Chdir(caller)
	before := snapshotTree(t, root)
	beforeNewer := snapshotTree(t, newer)
	for _, action := range []string{"recipes", "libraries"} {
		t.Run(action, func(t *testing.T) {
			assertPlaybackFailure(t, hostedCommand(t, "", "api", action), "INVALID_PROJECT")
			assertPlaybackFailure(t, hostedCommand(t, "", "--project", broken, "api", action), "INVALID_PROJECT")
			assertPlaybackFailure(t, hostedCommand(t, "", "--project", caller, "api", action), "NO_PROJECT")
			assertPlaybackFailure(t, hostedCommand(t, "", "--project", newer, "api", action), "CATALOG_TOO_NEW")
			var want map[string]string
			if action == "libraries" {
				want = map[string]string{"@project/lib/room": "Use the room settings"}
			}
			assertRecipeList(t, hostedCommand(t, "", "--project", root, "api", action), project.Project, action, want)
			t.Chdir(newer)
			assertPlaybackFailure(t, hostedCommand(t, "", "api", action), "CATALOG_TOO_NEW")
		})
	}
	assertTree(t, root, before)
	assertTree(t, newer, beforeNewer)
}

func readBuiltinRecipeList(t *testing.T, result commandResult) map[string]string {
	t.Helper()
	if result.status != 0 {
		t.Errorf("api recipes should succeed, got %s", result.body)
		return nil
	}
	var response struct{ Builtin []recipeDocument }
	requireOK(t, json.Unmarshal(result.body, &response))
	builtins := make(map[string]string)
	for _, entry := range response.Builtin {
		if !strings.HasPrefix(entry.Ref, "@builtin/") || strings.TrimSpace(entry.Description) == "" {
			t.Errorf("expected a built-in ref and description, got %+v", entry)
		}
		if _, present := builtins[entry.Ref]; present {
			t.Errorf("built-in recipe %q appears more than once", entry.Ref)
		}
		builtins[entry.Ref] = entry.Description
	}
	if _, ok := builtins[reviewJoinsRef]; !ok {
		t.Errorf("api recipes must list %q in builtin, got %s", reviewJoinsRef, result.body)
	}
	return builtins
}

func assertScriptingText(t *testing.T, description, pattern string) {
	t.Helper()
	if !regexp.MustCompile(`(?i)` + pattern).MatchString(description) {
		t.Errorf("expected guidance matching %q", pattern)
	}
}
