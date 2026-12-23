package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_146_TreatmentDiscoveryAndIndependentImportedSettings(t *testing.T) {
	root, base := newRecipeProject(t)
	playback := newClipPlayback(t)
	dry := treatmentTones(4800, 250, 750, 3600)
	bell := newTreatmentFile(t, dry)
	imported := playback.run(t, playback.now, "--project", root, "sound", "bell", filepath.Join(bell.dir, treatmentSource))
	assertInterviewSuccess(t, imported, base.Project)

	writeStory(t, "lib/detail.star", recipeSource("Shop window cutoff", "[]", "{}", "cutoff = 1500\n"))
	writeStory(t, "lib/room.star", recipeSource("Make independent room settings", "[]", "{}", `load("project:lib/detail.star", "cutoff")
def settings():
    return {"gain_db": -4, "acoustics": {"lowpass_hz": cutoff}}
`))
	source := recipeSource("Compare two treatments of the same dry bell", `["project.read","audio.render"]`, "{}", `load("project:lib/room.star", "settings")
left = settings()
original = settings()
left["pan"] = -1
left["acoustics"]["lowpass_hz"] = 900
bell = project.sound("bell").audio
report(original)
listen(audio.treat(bell, **left), label="Left window")
listen(audio.treat(bell, **original), label="Original window")
listen(bell, label="Dry bell")
`)
	writeStory(t, roomPath, source)
	registerRoomRecipe(t, base.Project)

	caller := t.TempDir()
	requireOK(t, os.Mkdir(filepath.Join(caller, "lib"), 0o755))
	writeStory(t, filepath.Join(caller, "lib", "detail.star"), "a conflicting caller library !\n")
	t.Chdir(caller)
	f := immutableClipFixture{playbackFixture: playback, root: root, current: imported.projectIdentity}
	before := snapshotTree(t, root)
	result := playback.run(t, playback.now, "--project", root, "run", roomRecipe)
	run := f.readRun(t, result, "Left window", "Original window", "Dry bell")
	assertRecipeReports(t, result, base.Project, map[string]any{"gain_db": -4, "acoustics": map[string]any{"lowpass_hz": 1500}})
	left := readTreatmentPCM(t, bell.render(t, `{"gain_db":-4,"pan":-1,"acoustics":{"lowpass_hz":900}}`))
	original := readTreatmentPCM(t, bell.render(t, `{"acoustics":{"lowpass_hz":1500},"gain_db":-4}`))
	if slices.Equal(left, original) || slices.Equal(original, dry) {
		t.Fatal("fixture must distinguish the two settings and the dry audio")
	}
	for i, want := range [][]int16{left, original, dry} {
		assertListenStereo(t, f.export(t, run.Audio[i].Handle), want)
	}
	assertTree(t, root, before)
	findHostedSymbol(t, readHostedAPI(t, hostedCommand(t, "", "api", "treatments")), "audio.treat")
}

func Test_CUE_146_LoadRejectsInvalidGraphsAndModuleEffects(t *testing.T) {
	root, base := newRecipeProject(t)
	const all = `["project.read","audio.render","project.edit"]`
	library := recipeSource("An importable library", all, "{}", "value = 17\n")
	writeStory(t, "outside.star", library)
	outside := filepath.Join(t.TempDir(), "external.star")
	writeStory(t, outside, library)
	requireOK(t, os.Symlink(outside, "lib/escape.star"))
	writeStory(t, "lib/version.star", strings.Replace(library, `"api_version":1`, `"api_version":2`, 1))
	writeStory(t, "lib/cycle-a.star", recipeSource("First cycle member", "[]", "{}", "load(\"project:lib/cycle-b.star\", \"value\")\n"))
	writeStory(t, "lib/cycle-b.star", recipeSource("Second cycle member", "[]", "{}", "load(\"project:lib/cycle-a.star\", \"value\")\n"))

	const marker = "unwanted library output"
	for _, effect := range []struct{ name, statement string }{
		{"mutation", `project.brief.update(title="Unexpected library edit")`},
		{"render", `audio.silence(10)`},
		{"listen", `listen(audio.silence(10), label="unwanted library output")`},
		{"report", `report("unwanted library output")`},
		{"print", `print("unwanted library output")`},
	} {
		body := "def initialize():\n    " + effect.statement + "\ninitialize()\nvalue = 17\n"
		writeStory(t, "lib/"+effect.name+".star", recipeSource("Initialize via a function", all, "{}", body))
	}
	call, now := newHostedBoundary(t, nil)
	before := snapshotTree(t, root)
	for _, tc := range []struct{ module, code, subject string }{
		{"project:lib/../outside.star", "INVALID_RECIPE_REF", "project:lib/../outside.star"},
		{"outside.star", "INVALID_RECIPE_REF", "outside.star"},
		{"project:lib/escape.star", "RECIPE_SOURCE_UNAVAILABLE", "project:lib/escape.star"},
		{"project:lib/version.star", "INVALID_RECIPE_HEADER", "project:lib/version.star"},
		{"project:lib/cycle-a.star", "", ""},
		{"project:lib/mutation.star", "", ""},
		{"project:lib/render.star", "", ""},
		{"project:lib/listen.star", "", ""},
		{"project:lib/report.star", "", ""},
		{"project:lib/print.star", "", ""},
	} {
		t.Run(tc.module, func(t *testing.T) {
			source := recipeSource("Load a settings value", all, "{}", fmt.Sprintf("load(%q, \"value\")\nreport(value)\n", tc.module))
			key := "library-load-" + tc.module
			result, stderr := call(t, now, source, workingApplyArgs(key, "Exercise library initialization.", "-")...)
			assertLedgerRejection(t, result)
			if tc.code != "" {
				assertPlaybackFailure(t, result, tc.code)
				assertSceneErrorSubject(t, result, tc.subject)
			}
			assertNoTreatmentEffects(t, result)
			if strings.Contains(stderr, marker) {
				t.Errorf("module initialization emitted output on stderr: %q", stderr)
			}
		})
	}
	assertLedgerSuccess(t, hostedCommand(t, "", "status"), base)
	assertTree(t, root, before)
}

func Test_CUE_146_LibraryBudgetsCountDistinctTransitiveLibrariesAndBytes(t *testing.T) {
	_, base := newRecipeProject(t)
	t.Run("distinct libraries", func(t *testing.T) {
		writeStory(t, "lib/shared.star", recipeSource("A shared dependency", "[]", "{}", "value = 1\n"))
		var body strings.Builder
		for i := range 15 {
			name := fmt.Sprintf("part-%02d", i)
			library := "value = 1\n"
			if i < 2 {
				library = "load(\"project:lib/shared.star\", shared=\"value\")\nvalue = shared\n"
			}
			writeStory(t, "lib/"+name+".star", recipeSource("One branch of the graph", "[]", "{}", library))
			fmt.Fprintf(&body, "load(%q, part_%02d=\"value\")\n", "project:lib/"+name+".star", i)
		}
		fits := recipeSource("Exactly sixteen distinct libraries", "[]", "{}", body.String()+"report(part_14)\n")
		assertTreatmentBudgetFits(t, base, fits)
		writeStory(t, "lib/extra.star", recipeSource("One extra dependency", "[]", "{}", "value = 1\n"))
		exceeds := recipeSource("Seventeen distinct libraries", "[]", "{}", body.String()+
			"load(\"project:lib/extra.star\", \"value\")\nreport(value)\n")
		assertTreatmentBudgetExceeded(t, base, exceeds)
	})
	t.Run("dependency bytes", func(t *testing.T) {
		const half = 128 << 10
		room := recipeSource("The entry dependency", "[]", "{}", `load("project:lib/detail.star", "cutoff")
def settings():
    return cutoff
# `)
		detail := recipeSource("A transitive dependency", "[]", "{}", "cutoff = 1\n# ")
		pad := func(s string) string {
			n := half - len(s)
			return s + strings.Repeat("é", n/2) + strings.Repeat(" ", n%2)
		}
		writeStory(t, "lib/room.star", pad(room))
		writeStory(t, "lib/detail.star", pad(detail))
		source := recipeSource("Read settings through two libraries", "[]", "{}", "load(\"project:lib/room.star\", \"settings\")\nreport(settings())\n")
		assertTreatmentBudgetFits(t, base, source)
		writeStory(t, "lib/detail.star", pad(detail)+"x")
		assertTreatmentBudgetExceeded(t, base, source)
	})
}

func assertTreatmentBudgetFits(t *testing.T, base projectIdentity, source string) {
	t.Helper()
	writeStory(t, roomPath, source)
	registerRoomRecipe(t, base.Project)
	assertRecipeReports(t, hostedCommand(t, "", "run", roomPath), base.Project, 1)
	assertRecipeReports(t, hostedCommand(t, source, "run", "-"), base.Project, 1)
	assertRecipeReports(t, hostedCommand(t, "", "run", roomRecipe), base.Project, 1)
}

func assertTreatmentBudgetExceeded(t *testing.T, base projectIdentity, source string) {
	t.Helper()
	previous := readRecipeDocument(t, hostedCommand(t, "", "show", roomRecipe), base.Project)
	writeStory(t, roomPath, source)
	for _, tc := range []struct {
		name, stdin string
		args        []string
	}{
		{"file", "", []string{"run", roomPath}},
		{"stdin", source, []string{"run", "-"}},
		{"register", "", []string{"register", roomRecipe}},
	} {
		result := hostedCommand(t, tc.stdin, tc.args...)
		if result.status == 0 || result.Error.Code != "LIMIT_EXCEEDED" {
			t.Errorf("%s must reject the oversized library graph with LIMIT_EXCEEDED, got %.300s", tc.name, result.body)
			continue
		}
		assertInterviewRejection(t, result)
		assertNoTreatmentEffects(t, result)
	}
	current := readRecipeDocument(t, hostedCommand(t, "", "show", roomRecipe), base.Project)
	if current.Digest != previous.Digest || !maps.Equal(current.Dependencies, previous.Dependencies) {
		t.Error("rejected registration replaced the previous source or dependency pins")
	}
	assertRecipeReports(t, hostedCommand(t, "", "run", roomRecipe), base.Project, 1)
	assertLedgerSuccess(t, hostedCommand(t, "", "status"), base)
}

func assertNoTreatmentEffects(t *testing.T, result commandResult) {
	t.Helper()
	assertNoHostedReports(t, result)
	var output struct {
		Audio      []json.RawMessage
		Receipt    json.RawMessage
		Candidates []json.RawMessage
	}
	requireOK(t, json.Unmarshal(result.body, &output))
	if len(output.Audio) != 0 || len(output.Candidates) != 0 || (len(output.Receipt) != 0 && string(output.Receipt) != "null") {
		t.Errorf("rejected run published an effect: %.500s", result.body)
	}
}

func Test_CUE_147_DeclaredAndCallerCapabilitiesBothLimitImportedCalls(t *testing.T) {
	_, base := newRecipeProject(t)
	playback := newClipPlayback(t)
	const all = `["project.read","audio.render","project.edit"]`
	for _, tc := range []struct{ name, without, operation string }{
		{"project.read", `["audio.render","project.edit"]`, "project.title"},
		{"audio.render", `["project.read","project.edit"]`, "audio.silence(10)"},
		{"project.edit", `["project.read","audio.render"]`, "project.brief.update(title=\"Private working title\")"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			library := recipeSource("An explicit host call after import", all, "{}", "def operate():\n    "+tc.operation+"\n")
			writeStory(t, "lib/room.star", library)
			const body = `load("project:lib/room.star", "operate")
report(17)
operate()
`
			allowed := recipeSource("All capabilities declared", all, "{}", body)
			denied := recipeSource("Missing the operation's capability", tc.without, "{}", body)
			assertRecipeReports(t, runTreatmentScript(t, playback, all, allowed, "run", "-"), base.Project, 17)

			for _, scope := range []struct{ name, source, granted string }{
				{"declaration", denied, all},
				{"caller", allowed, tc.without},
			} {
				t.Run(scope.name, func(t *testing.T) {
					writeStory(t, roomPath, scope.source)
					registerRoomRecipe(t, base.Project)
					for i, input := range []string{"-", roomPath, roomRecipe} {
						key := fmt.Sprintf("capability-%s-%s-%d", tc.name, scope.name, i)
						args := workingApplyArgs(key, "Exercise the caller's scope.", input)
						result := runTreatmentScript(t, playback, scope.granted, scope.source, args...)
						if result.status == 0 || result.Error.Code != "RECIPE_CAPABILITY_REQUIRED" ||
							!bytes.Contains(result.body, []byte(tc.name)) {
							t.Errorf("%s must reject missing %s with RECIPE_CAPABILITY_REQUIRED, got %.300s", input, tc.name, result.body)
							continue
						}
						assertInterviewRejection(t, result)
						assertNoTreatmentEffects(t, result)
					}
				})
			}
			assertLedgerSuccess(t, hostedCommand(t, "", "status"), base)
		})
	}
}

func Test_CUE_147_ExecutionModeStillControlsGrantedOperations(t *testing.T) {
	_, base := newRecipeProject(t)
	playback := newClipPlayback(t)
	const all = `["project.read","audio.render","project.edit"]`
	const title = "Private working title"
	source := recipeSource("Stage and inspect a title", all, "{}", `project.brief.update(title="Private working title")
report(project.title)
`)
	before := evalHosted(t, "project.title")
	assertRecipeReports(t, runTreatmentScript(t, playback, all, source, "run", "-"), base.Project, title)
	assertLedgerSuccess(t, hostedCommand(t, "", "status"), base)
	if !bytes.Equal(evalHosted(t, "project.title"), before) {
		t.Error("preview published the staged title")
	}

	for _, expr := range []string{`project.brief.update(title="Private working title")`, `listen(audio.silence(10), label="audition")`} {
		result := runTreatmentScript(t, playback, all, "", "eval", expr)
		assertHostedRejection(t, result)
		assertNoTreatmentEffects(t, result)
	}
	const reason = "Commit the selected working title."
	applied := runTreatmentScript(t, playback, all, source, workingApplyArgs("selected-title", reason, "-")...)
	readWorkingCommit(t, applied, base, reason, true)
	assertHostedValue(t, evalHosted(t, "project.title"), title)
}

func runTreatmentScript(t *testing.T, playback playbackFixture, granted, source string, args ...string) commandResult {
	t.Helper()
	getenv := func(key string) string {
		if key == "CUE_HOST_CAPABILITIES" {
			return granted
		}
		return playbackEnv(playback.cache)(key)
	}
	var stdout, stderr bytes.Buffer
	status := cue.RunWith(args, strings.NewReader(source), &stdout, &stderr, getenv,
		func() time.Time { return playback.now }, recordingOfflineTransport{t})
	return decodePlaybackResult(t, status, stdout.Bytes(), stderr.Bytes())
}

func Test_CUE_147_BuiltinReviewsActualJoinsAndCannotBeShadowed(t *testing.T) {
	const builtin = "@builtin/review-joins"
	const projectRecipe = "@project/review-joins"
	const watch = `["project.read","audio.render"]`
	const sceneArg = "scene=01"

	pcm := make([]int16, 2*2000*reelFramesPerMS)
	for i := range len(pcm) / 2 {
		pcm[2*i], pcm[2*i+1] = int16(1000+i%7333), int16(-1200-i%3571)
	}
	f := newImmutableClipFixture(t, reelRate, 2, pcm)
	run := func(t *testing.T, granted string, args ...string) commandResult {
		t.Helper()
		return runTreatmentScript(t, f.playbackFixture, granted, "", append([]string{"--project", f.root}, args...)...)
	}
	builtinArgs := []string{"run", builtin, "--arg", sceneArg}
	readBuiltin := func(t *testing.T) recipeDocument {
		t.Helper()
		doc := readRecipeDocument(t, run(t, watch, "show", builtin), f.current.Project)
		if doc.Source == "" || doc.APIVersion != 1 {
			t.Fatalf("expected an inspectable pinned built-in, got %+v", doc)
		}
		assertRecipeSource(t, doc, builtin, doc.Source)
		return doc
	}

	t.Run("uncut performance has no joins", func(t *testing.T) {
		review := readJoinReview(t, run(t, watch, builtinArgs...), f.current)
		if len(review.joins(t)) != 0 || len(review.Audio) != 0 {
			t.Errorf("uncut selection invented join contexts: %+v", review)
		}
	})

	t.Run("existing joins survive a conflicting project recipe", func(t *testing.T) {
		edit := `scene = project.scene("01")
a = scene.take("performance").audio
scene.set_edit(audio.join([a.clip(0, 300), a.clip(700, 1100), a.clip(1400, 1800)], crossfade_ms=[40, 0]))
`
		args := workingApplyArgs("two-real-joins", "Keep the three selected passages.", "-")
		applied := runTreatmentScript(t, f.playbackFixture, "", edit, append([]string{"--project", f.root}, args...)...)
		f.current = assertSceneWrite(t, f.current, applied)
		master := readMixArtifact(t, f, callMix(t, f, "master", "01"), "master")
		_, rendered := exportMix(t, f, master)
		if len(rendered)/2 != 1060*reelFramesPerMS {
			t.Fatal("fixture must contain the committed edit with both joins")
		}

		first := readBuiltin(t)
		requireOK(t, os.Mkdir(filepath.Join(f.root, "recipes"), 0o755))
		const collision = "Selected the project recipe"
		writeStory(t, filepath.Join(f.root, "recipes", "review-joins.star"),
			recipeSource("A conflicting project recipe", "[]", `{"scene":{"type":"string"}}`, fmt.Sprintf("report(%q)\n", collision)))
		assertPlaybackFailure(t, run(t, watch, "register", builtin), "INVALID_RECIPE_REF")
		assertLedgerSuccess(t, run(t, watch, "register", projectRecipe), f.current)
		assertRecipeReports(t, run(t, watch, "run", projectRecipe, "--arg", sceneArg), f.current.Project, collision)
		after := readBuiltin(t)
		assertRecipeSource(t, after, builtin, first.Source)
		if !maps.Equal(first.Dependencies, after.Dependencies) {
			t.Errorf("project registration changed built-in pins from %v to %v", first.Dependencies, after.Dependencies)
		}

		before := snapshotTree(t, f.root)
		review := readJoinReview(t, run(t, watch, builtinArgs...), f.current)
		joins := review.joins(t)
		bounds := [][2]int{{260 * reelFramesPerMS, 300 * reelFramesPerMS}, {660 * reelFramesPerMS, 660 * reelFramesPerMS}}
		if len(joins) != len(bounds) || len(review.Audio) != len(bounds) {
			t.Fatalf("expected two real joins with two auditions, got %d joins and %d auditions", len(joins), len(review.Audio))
		}
		labels := make(map[string]bool)
		for i, point := range bounds {
			window, handle := joins[i], review.Audio[i]
			start, end := window.OutputStart, window.OutputEnd
			if window.Label == "" || labels[window.Label] || window.Label != handle.Label ||
				window.StartFrame != point[0] || window.EndFrame != point[1] ||
				start < 0 || start >= point[0] || end <= point[1] || end > len(rendered)/2 || end-start > 3500*reelFramesPerMS {
				t.Fatalf("join %d must uniquely label a bounded output window around %v, got %+v and %+v", i, point, window, handle)
			}
			labels[window.Label] = true
			path := filepath.Join(t.TempDir(), "join.wav")
			cold := f.reopen(t, t.TempDir(), f.now, "--project", f.root, "listen", handle.Handle, "--out", path)
			assertLedgerSuccess(t, cold, f.current)
			assertListenStereo(t, readPlaybackWAV(t, filepath.Dir(path), filepath.Base(path)), rendered[2*start:2*end])
		}

		denied := run(t, `["project.read"]`, builtinArgs...)
		assertPlaybackFailure(t, denied, "RECIPE_CAPABILITY_REQUIRED")
		assertNoTreatmentEffects(t, denied)
		assertLedgerSuccess(t, run(t, watch, "status"), f.current)
		assertTree(t, f.root, before)
	})
}

type joinReview struct {
	Mode string
	auditionRun
}

type joinContext struct {
	Label       string
	StartFrame  int `json:"start_frame"`
	EndFrame    int `json:"end_frame"`
	OutputStart int `json:"output_start_frame"`
	OutputEnd   int `json:"output_end_frame"`
}

func readJoinReview(t *testing.T, result commandResult, current projectIdentity) joinReview {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var review joinReview
	requireOK(t, json.Unmarshal(result.body, &review))
	if review.Mode != "preview" || len(review.Reports) != 1 {
		t.Fatalf("expected a private preview with one join list, got %s", result.body)
	}
	return review
}

func (r joinReview) joins(t *testing.T) []joinContext {
	t.Helper()
	var joins []joinContext
	requireOK(t, json.Unmarshal(r.Reports[0], &joins))
	if joins == nil {
		t.Fatal("expected a join list")
	}
	return joins
}
