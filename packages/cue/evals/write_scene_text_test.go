package evals_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func Test_CUE_431_ScriptTextIncludesStagedCuesAndRoundTripsWithoutAChange(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup, "Save the original line")
	original := evalAt[string](t, root, previewTime, authoringScene+".script.text")
	const stageCode = `scene = project.scene("07")
scene.line("opening").set_text("The lantern has stopped.")
scene.line("opening").set_direction("Surprised")
scene.pause(900, id="hesitation")
scene.effect("bell", description="Three strikes", id="bell-cue", duration_ms=1400, at_ms=100, before=scene.line("opening"))
text = scene.script.text
report(text)
scene.set_script(text)
report(scene.script.text)
report(project.base.scene("07").script.text)`
	_, stage := preview(t, root, previewTime, stageCode)
	requireAuthoringReports(t, stage, 3)
	var script string
	requireOK(t, json.Unmarshal(stage.Reports[0], &script))
	assertScriptSequence(t, script, "[effect bell #bell-cue 1400ms at 100ms] Three strikes", "@keeper #opening (Surprised)", "The lantern has stopped.", "[pause 900ms #hesitation]")
	assertEqualJSON(t, stage.Reports[1], stage.Reports[0])
	assertEqualJSON(t, stage.Reports[2], []byte(strconv.Quote(original)))
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, stage).ID, "Save the staged cues"))
	const roundTrip = `scene = project.scene("07")
scene.set_script(scene.script.text)
report(scene.script.text)`
	_, noop := preview(t, root, previewTime, roundTrip)
	requireAuthoringReports(t, noop, 1)
	assertEqualJSON(t, noop.Reports[0], stage.Reports[0])
	if len(noop.Changes) != 0 {
		t.Errorf("setting script text returned by Cue saved a change: %+v", noop.Changes)
	}
}

func Test_CUE_431_TimedDialogueRoundTripPreservesTheRecordingRequest(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	permittedPlanningReference(t, root)
	_, added := preview(t, root, previewTime, `scene = project.scene("07")
scene.say("keeper", "Wait here.", id="zero", at_ms=0)
scene.say("keeper", "I see it now.", id="answer", at_ms=275, direction="Look over at 500ms")
scene.say("keeper", "There it goes.", id="untimed", direction="Look over at 500ms")
report(scene.script.text)`)
	requireAuthoringReports(t, added, 1)
	var stagedText string
	requireOK(t, json.Unmarshal(added.Reports[0], &stagedText))
	assertScriptIncludes(t, stagedText, "@keeper #zero at 0ms\nWait here.",
		"@keeper #answer at 275ms (Look over at 500ms)\nI see it now.",
		"@keeper #untimed (Look over at 500ms)\nThere it goes.")
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, added).ID, "Save the planned starts"))

	digest := evalAt[string](t, root, previewTime, keeperRequests+"[0].digest")
	if digest == "" {
		t.Fatal("the original performance request has no digest")
	}
	_, roundTrip := preview(t, root, previewTime, `scene = project.scene("07")
scene.set_script(scene.script.text)
report([scene.line("zero").at_ms, scene.line("answer").at_ms, scene.line("untimed").at_ms, scene.line("answer").direction])
report(production.compile(scene)[0].digest)`)
	requireAuthoringReports(t, roundTrip, 2)
	assertEqualJSON(t, roundTrip.Reports[0], []byte(`[0, 275, null, "Look over at 500ms"]`))
	assertEqualJSON(t, roundTrip.Reports[1], []byte(strconv.Quote(digest)))
	if len(roundTrip.Changes) != 0 {
		t.Errorf("round-tripping dialogue saved %d changes, want none", len(roundTrip.Changes))
	}
}

func Test_CUE_431_TimedDialogueCanOmitAnIDAndRemoveItsStart(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup, "Save the voice and initial scene")
	const setScript = authoringScene + ".set_script"
	const text = "@keeper at 325ms\nWait by the door."
	commitIntake(t, root, setScript+"("+strconv.Quote(text)+")", "Add a timed line without an ID")
	stored := evalAt[string](t, root, previewTime, authoringScene+".script.text")
	header := regexp.MustCompile(`(?m)^@keeper #([a-zA-Z0-9_-]+) at 325ms$`).FindStringSubmatch(stored)
	if len(header) != 2 {
		t.Fatalf("expected a generated ID before the planned start in %q", stored)
	}
	start := authoringScene + ".line(" + strconv.Quote(header[1]) + ").at_ms"
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, start), []byte(`325`))
	withoutStart := strings.Replace(stored, " at 325ms\n", "\n", 1)
	commitIntake(t, root, setScript+"("+strconv.Quote(withoutStart)+")", "Remove the planned start from the same line")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, start), []byte(`null`))
}

func Test_CUE_431_InvalidDialogueStartsReportTheOffendingHeader(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup, "Save a scene to protect from invalid replacement")
	const bad = `@keeper #negative at -1ms (Quiet)
First line.

@keeper #malformed at later
Second line.

@keeper #fraction at 2.5ms
Third line.`
	result := assertAuthoringFailure(t, root, authoringScene+".set_script("+strconv.Quote(bad)+")", "")
	failure := scriptFailure(t, result, "INVALID_SCRIPT")
	lines := strings.Split(bad, "\n")
	for _, line := range []int{1, 4, 7} {
		if !hasAuthoringScriptDiagnostic(failure.Message, line, lines[line-1]) {
			t.Errorf("missing diagnostic for script line %d %q: %s", line, lines[line-1], result.body)
		}
	}
}

func Test_CUE_432_ReplaceScriptKeepsExistingCueIdentityAndAssignsMissingID(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+`scene.line("opening").set_direction("Dry")
scene.pause(175, id="old-pause")`, "Save the original line and pause")
	const line = authoringScene + `.line("opening")`
	before := evalAt[struct{ Ref string }](t, root, previewTime, line)
	if before.Ref == "" {
		t.Fatal("the original cue needs a stable reference")
	}
	const script = `@keeper #opening (Dry)
The lantern has gone out.

@keeper
We should look from the shed.

[effect bell #bell 500ms] A single strike.`
	commitIntake(t, root, authoringScene+".set_script("+strconv.Quote(script)+")", "Change the opening words and replace the remaining cues")
	result := callInNewProcess(t, root, previewTime, "eval", line)
	after := evalValue[struct{ Ref string }](t, result)
	if after.Ref != before.Ref {
		t.Errorf("cue identity changed from %q to %q", before.Ref, after.Ref)
	}
	text := evalAt[string](t, root, previewTime, authoringScene+".script.text")
	assertScriptSequence(t, text, "@keeper #opening (Dry)", "The lantern has gone out.", "We should look from the shed.", "[effect bell #bell 500ms] A single strike.")
	if strings.Contains(text, "#old-pause") || strings.Contains(text, "The lantern is moving.") {
		t.Errorf("the replacement left an obsolete cue: %q", text)
	}
	scriptFailure(t, callScript(t, root, "", previewTime, "", "eval", authoringScene+`.cue("old-pause")`), "")
	assigned := regexp.MustCompile(`(?m)^@keeper[ \t]+#([^\s()]+)\s*\nWe should look from the shed\.$`).FindStringSubmatch(text)
	if len(assigned) != 2 || assigned[1] == "opening" || assigned[1] == "bell" || assigned[1] == "old-pause" {
		t.Fatalf("the line without an ID needs its own address in script text: %q", text)
	}
	assignedLine := authoringScene + ".line(" + strconv.Quote(assigned[1]) + ")"
	if got := evalAt[string](t, root, previewTime, assignedLine+".text"); got != "We should look from the shed." {
		t.Errorf("looking up the assigned cue returned %q", got)
	}
	_, noop := preview(t, root, previewTime, authoringScene+".set_script("+strconv.Quote(text)+")")
	if len(noop.Changes) != 0 {
		t.Errorf("round-tripping the assigned cue ID saved a change: %+v", noop.Changes)
	}
}

func Test_CUE_433_ReportsEveryInvalidScriptLineAndSavesNothing(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup, "Save a script to protect from invalid replacement")
	const bad = `@keeper #valid
A valid answer.

@stranger #wrong
Who is there?

[effect bell #valid 900ms] A duplicate ID.
[pause -9ms #bad-duration]
[wobble strange #broken] A malformed directive.
`
	lines := strings.Split(bad, "\n")
	for _, test := range []struct {
		name, call, header string
		offset             int
	}{
		{"scene script", authoringScene + ".set_script", "", 0},
		{"project script", "project.set_script", "[scene 07] An uncommitted title\n[scene 08] Uncommitted additional scene\n", 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			code := authoringScene + `.set_beat("Discard this edit")` + "\n" + test.call + "(" + strconv.Quote(test.header+bad) + ")"
			result := assertAuthoringFailure(t, root, code, "")
			var diagnostic any
			requireOK(t, json.Unmarshal(result.body, &diagnostic))
			for _, line := range []int{4, 7, 8, 9} {
				if !hasAuthoringScriptDiagnostic(diagnostic, line+test.offset, lines[line-1]) {
					t.Errorf("missing diagnostic for script line %d %q in %s", line+test.offset, lines[line-1], result.body)
				}
			}
			assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:07")
			if stored := evalAt[string](t, root, previewTime, authoringScene+".script.text"); !strings.Contains(stored, "The lantern is moving.") {
				t.Errorf("a failed replacement changed the scene script: %q", stored)
			}
		})
	}
	t.Run("scene header in a single scene", func(t *testing.T) {
		const header = "[scene 08] Wrong scope"
		code := authoringScene + ".set_script(" + strconv.Quote(header+"\n@keeper #line\nWait here.") + ")"
		result := assertAuthoringFailure(t, root, code, "")
		var diagnostic any
		requireOK(t, json.Unmarshal(result.body, &diagnostic))
		if !hasAuthoringScriptDiagnostic(diagnostic, 1, header) {
			t.Errorf("missing diagnostic for the scene header in scene text: %s", result.body)
		}
	})
}

func hasAuthoringScriptDiagnostic(value any, line int, offending string) bool {
	switch value := value.(type) {
	case map[string]any:
		if value["line"] == float64(line) || value["line_number"] == float64(line) {
			for _, field := range value {
				if s, ok := field.(string); ok && strings.Contains(s, offending) {
					return true
				}
			}
		}
		for _, field := range value {
			if hasAuthoringScriptDiagnostic(field, line, offending) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if hasAuthoringScriptDiagnostic(item, line, offending) {
				return true
			}
		}
	case string:
		prefix := regexp.MustCompile(fmt.Sprintf(`(?i)(?:\bline[ \t]+%d\b|^\s*%d[:.)])`, line, line))
		nextDiagnostic := regexp.MustCompile(`(?i)(?:\bline[ \t]+[0-9]+\b|^\s*[0-9]+[:.)])`)
		lines := strings.Split(value, "\n")
		for i, text := range lines {
			if loc := prefix.FindStringIndex(text); loc != nil {
				detail := text[loc[1]:]
				if next := nextDiagnostic.FindStringIndex(detail); next != nil {
					detail = detail[:next[0]]
				} else if i+1 < len(lines) && !nextDiagnostic.MatchString(lines[i+1]) {
					detail += "\n" + lines[i+1]
				}
				if strings.Contains(detail, offending) {
					return true
				}
			}
		}
	}
	return false
}

func Test_CUE_434_ProjectScriptUpdatesNamedScenesAndAssignsOnlySource(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+`untouched = project.add_scene("02", title="The shed", source=story)
untouched.say(voice, "The old rope is inside.", id="rope")`, "Save an existing and an unmentioned scene")
	const untouched = `project.scene("02")`
	untouchedScript := evalAt[string](t, root, previewTime, untouched+".script.text")
	const script = `[scene 11] The crossing
@keeper #crossing
Watch the tide.

[scene 07] A changed pier
@keeper #opening
The lantern is out.

[scene 03] The landing
@keeper #landing
Tie the boat here.
`
	commitIntake(t, root, "project.set_script("+strconv.Quote(script)+")", "Update one scene and add two in screenplay order")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:07", "scene:02", "scene:11", "scene:03")
	for _, want := range []struct{ id, title, dialogue string }{
		{"07", "A changed pier", "The lantern is out."},
		{"11", "The crossing", "Watch the tide."},
		{"03", "The landing", "Tie the boat here."},
	} {
		scene := "project.scene(" + strconv.Quote(want.id) + ")"
		if got := evalAt[string](t, root, previewTime, scene+".title"); got != want.title {
			t.Errorf("scene %q title is %q, want %q", want.id, got, want.title)
		}
		assertScriptIncludes(t, evalAt[string](t, root, previewTime, scene+".script.text"), want.dialogue)
		assertAuthoringSource(t, evalAt[json.RawMessage](t, root, previewTime, scene+".source"), "story")
	}
	if got := evalAt[string](t, root, previewTime, untouched+".title"); got != "The shed" {
		t.Errorf("project screenplay changed the unmentioned title to %q", got)
	}
	if got := evalAt[string](t, root, previewTime, untouched+".script.text"); got != untouchedScript {
		t.Errorf("project screenplay changed the unmentioned script to %q", got)
	}
}

func Test_CUE_434_MultipleSourcesLeaveNewSceneDraftUntilExplicitCitation(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+`project.add_source("alternate", "The old market was empty.")`, "Save two sources")
	const script = `[scene 03] The market
@keeper #market
The stalls have closed.`
	const scene = `project.scene("03")`
	commitIntake(t, root, "project.set_script("+strconv.Quote(script)+")\n"+scene+`.set_beat("Look for the market keeper.")`, "Save a scene with ambiguous sourcing")
	if got := evalAt[string](t, root, previewTime, scene+".status"); got != "draft" {
		t.Errorf("the scene with several possible sources has status %q, want draft", got)
	}
	blockers := evalAt[[]string](t, root, previewTime, scene+".blockers")
	if len(blockers) != 1 || !strings.Contains(strings.ToLower(blockers[0]), "source") {
		t.Errorf("only the source should block readiness, got %q", blockers)
	}
	commitIntake(t, root, scene+`.set_source(project.source("alternate"))`, "Cite the story that describes the market")
	assertAuthoringSource(t, evalAt[json.RawMessage](t, root, previewTime, scene+".source"), "alternate")
	assertAuthoringSource(t, evalAt[json.RawMessage](t, root, previewTime, authoringScene+".source"), "story")
	if got := evalAt[string](t, root, previewTime, scene+".status"); got != "ready" {
		t.Errorf("the explicitly sourced scene has status %q, want ready", got)
	}
}

func Test_CUE_435_IndependentContentEditsAndImpactDoNotStaleSceneChange(t *testing.T) {
	for _, change := range []struct{ name, code string }{
		{"add a scene", `project.add_scene("11", title="The landing", source=project.source("story"))`},
		{"edit a scene", `project.scene("02").set_title("The empty shed")`},
		{"add a voice", `project.add_voice("visitor", name="Visitor", direction="Breathless")`},
		{"edit a voice", `project.voice("caller").set_direction("Whispered")`},
		{"add a source", `project.add_source("new", "The ferryman knows the way.")`},
		{"edit a source", `project.source("alternate").set_text("The storm passed the ferry route.")`},
		{"change another scene's source", `project.scene("02").set_source(project.source("alternate"))`},
	} {
		t.Run(change.name, func(t *testing.T) {
			root := authoringProject(t)
			commitIntake(t, root, authoringSetup+`project.add_voice("caller", name="Caller", direction="Clipped")
project.add_source("alternate", "A storm crossed the ferry route.")
project.add_scene("02", title="The shed", source=story)`, "Save independent scenes, voices and sources")
			const chosen = "The signal pier"
			_, stage := preview(t, root, previewTime, authoringScene+`.set_title("The signal pier")
report(project.impact())`)
			saved := onlyChange(t, stage)
			intervening := commitIntake(t, root, change.code, "Commit work unrelated to the saved title")
			applied := applyAt(t, root, previewTime, saved.ID, "Apply the original title preview")
			receipt, _ := receiptOf(t, applied)
			if receipt.PriorRevision != intervening.Revision {
				t.Errorf("saved change should apply over revision %q, got %s", intervening.Revision, applied.body)
			}
			result := callInNewProcess(t, root, previewTime, "eval", authoringScene+".title")
			if got := evalValue[string](t, result); got != chosen {
				t.Errorf("the earlier preview had title %q, got %q", chosen, got)
			}
		})
	}
}

func Test_CUE_435_SceneIterationMakesMembershipChangesStale(t *testing.T) {
	for _, change := range []struct {
		name, code string
		order      []string
	}{
		{"addition", `project.add_scene("11", title="The landing", source=project.source("story"), after=project.scene("07"))`,
			[]string{"scene:07", "scene:11", "scene:02"}},
		{"retirement", `project.scene("02").retire("The shed is unavailable")`, []string{"scene:07"}},
	} {
		t.Run(change.name, func(t *testing.T) {
			root := authoringProject(t)
			commitIntake(t, root, authoringSetup+`project.add_scene("02", title="The shed", source=story)`, "Save two scenes")
			const code = `for scene in project.scenes:
    report(scene.title)
project.scene("07").set_title("A title based on the earlier scene order")`
			_, output := preview(t, root, previewTime, code)
			requireAuthoringReports(t, output, 2)
			assertEqualJSON(t, output.Reports[0], []byte(`"The pier"`))
			assertEqualJSON(t, output.Reports[1], []byte(`"The shed"`))
			saved := onlyChange(t, output)
			intervening := commitIntake(t, root, change.code, "Change the membership of the active scenes")
			result := applyAt(t, root, previewTime, saved.ID, "Try to apply the membership-dependent title")
			diagnostic := scriptFailure(t, result, "STALE_CHANGE")
			changed, err := json.Marshal(diagnostic.Changed)
			requireOK(t, err)
			if !strings.Contains(strings.ToLower(string(changed)), "scenes") {
				t.Errorf("missing changed scene collection in %s", result.body)
			}
			read := callInNewProcess(t, root, previewTime, "eval", "project.scenes")
			assertAuthoringSceneOrder(t, evalValue[json.RawMessage](t, read), change.order...)
			if read.projectIdentity != intervening.projectIdentity {
				t.Errorf("failed apply changed committed revision %q to %q", intervening.Revision, read.Revision)
			}
			if got := evalAt[string](t, root, previewTime, authoringScene+".title"); got != "The pier" {
				t.Errorf("the stale title was committed: %q", got)
			}
		})
	}
}

const currentAuthoringStory = `project.source("story")`

func Test_CUE_436_SourceEditStagesARevisionAndPreservesOrderAndText(t *testing.T) {
	root := authoringProject(t)
	const original = "L'aube à Montréal.\r\nOld signal.\n"
	const revised = "L'aube à Montréal.\r\n月 e\u0301chos.  \nUn dernier signal."
	sources := `project.add_source("before", "First source")` + "\n" +
		`project.add_source("story", ` + strconv.Quote(original) + ")\n" +
		`project.add_source("after", "Last source")`
	initial := commitIntake(t, root, sources, "Save three sources in order")
	code := "working = " + currentAuthoringStory + "\n" +
		`base = project.base.source("story")` + "\n" +
		"working.set_text(" + strconv.Quote(revised) + ")\n" +
		"report(" + authoringSourceFields("working") + ")\n" +
		"report(" + authoringSourceFields("base") + ")\n" +
		"report(project.sources)\nreport(project.base.sources)\n" +
		"report([source.text for source in project.sources])"
	result, staged := preview(t, root, previewTime, code)
	requireAuthoringReports(t, staged, 5)
	if result.projectIdentity != initial.projectIdentity {
		t.Errorf("the preview changed the project revision from %q to %q", initial.Revision, result.Revision)
	}
	workingState := decodeAuthoringSource(t, staged.Reports[0])
	baseState := decodeAuthoringSource(t, staged.Reports[1])
	if workingState.Text != revised || baseState.Text != original {
		t.Errorf("working text is %q and base text is %q, want %q and %q", workingState.Text, baseState.Text, revised, original)
	}
	if string(workingState.Revision) == string(baseState.Revision) {
		t.Errorf("the working and base source share revision %s", workingState.Revision)
	}
	assertAuthoringSources(t, staged.Reports[2])
	assertAuthoringSources(t, staged.Reports[3])
	wantTexts, err := json.Marshal([]string{"First source", revised, "Last source"})
	requireOK(t, err)
	assertEqualJSON(t, staged.Reports[4], wantTexts)
	assertAuthoringSourceState(t, readAuthoringSource(t, root, currentAuthoringStory), baseState)

	saved := onlyChange(t, staged)
	applied := callInNewProcess(t, root, previewTime, "apply", saved.ID, "--reason", "Commit the exact corrected source")
	receiptOf(t, applied)
	latest := readAuthoringSource(t, root, currentAuthoringStory)
	if latest.Text != revised || string(latest.Revision) == string(baseState.Revision) {
		t.Errorf("the committed source has text %q and revision %s, want corrected text %q and a new revision", latest.Text, latest.Revision, revised)
	}
	listed := callInNewProcess(t, root, previewTime, "eval", "project.sources")
	assertAuthoringSources(t, evalValue[json.RawMessage](t, listed))
	read := callInNewProcess(t, root, previewTime, "eval", "[source.text for source in project.sources]")
	assertEqualJSON(t, evalValue[json.RawMessage](t, read), wantTexts)
	if read.projectIdentity != applied.projectIdentity {
		t.Errorf("the reopened project revision is %q, want %q", read.Revision, applied.Revision)
	}
}

func Test_CUE_436_SourceEditRejectsEmptyTextAndKeepsAddSourceConflict(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, `project.add_source("story", "The original passage.")`, "Save the original passage")
	const corrected = "The corrected passage.\r\n"
	edit := currentAuthoringStory + ".set_text(" + strconv.Quote(corrected) + ")"
	commitIntake(t, root, edit, "Correct the passage under its existing ID")
	before := readAuthoringSource(t, root, currentAuthoringStory)
	_, repeated := preview(t, root, previewTime, edit)
	if len(repeated.Changes) != 0 {
		t.Errorf("setting the same source text saved a change: %+v", repeated.Changes)
	}
	assertAuthoringFailure(t, root, currentAuthoringStory+`.set_text("A staged edit to discard")`+"\n"+currentAuthoringStory+`.set_text("")`, "")
	conflict := assertAuthoringFailure(t, root, `project.add_source("story", "The original passage.")`, "story")
	scriptFailure(t, conflict, "SOURCE_EXISTS")
	assertAuthoringSourceState(t, readAuthoringSource(t, root, currentAuthoringStory), before)
}

func Test_CUE_437_SceneCitationsKeepHistoricalTextUntilRebound(t *testing.T) {
	root := authoringProject(t)
	const original = "Le phare.\r\nSignal e\u0301teint.\n"
	const corrected = "Le phare.\nSignal allumé.\r\n"
	const latestText = "灯台.\r\nDeux signaux."
	const first = authoringScene
	const other = `project.scene("02")`
	const later = `project.scene("11")`
	setup := "story = project.add_source(\"story\", " + strconv.Quote(original) + ")\n" +
		`voice = project.add_voice("keeper", name="Keeper", direction="Quiet and deliberate")
scene = project.add_scene("07", title="The pier", source=story)
scene.say(voice, "The lantern is moving.", id="opening")
other = project.add_scene("02", title="The shed", source=story)
other.say(voice, "I can see the light from here.", id="answer")`
	commitIntake(t, root, setup, "Write two scenes from the original story")
	firstScript := evalAt[string](t, root, previewTime, first+".script.text")
	originalSource := readAuthoringSource(t, root, currentAuthoringStory)
	if originalSource.Text != original {
		t.Errorf("original source text is %q, want %q", originalSource.Text, original)
	}
	assertAuthoringSourceState(t, readAuthoringSource(t, root, first+".source"), originalSource)
	assertAuthoringSourceState(t, readAuthoringSource(t, root, other+".source"), originalSource)

	commitIntake(t, root, currentAuthoringStory+".set_text("+strconv.Quote(corrected)+")", "Change the original story")
	correctedSource := readAuthoringSource(t, root, currentAuthoringStory)
	if correctedSource.Text != corrected || string(correctedSource.Revision) == string(originalSource.Revision) {
		t.Errorf("the correction has text %q and revision %s, want %q and a new revision", correctedSource.Text, correctedSource.Revision, corrected)
	}
	assertAuthoringSourceState(t, readAuthoringSource(t, root, first+".source"), originalSource)
	commitIntake(t, root, `project.add_scene("11", title="Later arrival", source=project.source("story"))`, "Cite the corrected story in a new scene")
	assertAuthoringSourceState(t, readAuthoringSource(t, root, later+".source"), correctedSource)

	commitIntake(t, root, first+`.retire("Hold the first scene")`, "Retire the first scene")
	commitIntake(t, root, currentAuthoringStory+".set_text("+strconv.Quote(latestText)+")", "Correct the story while the first scene is retired")
	latestSource := readAuthoringSource(t, root, currentAuthoringStory)
	if latestSource.Text != latestText || string(latestSource.Revision) == string(correctedSource.Revision) || string(latestSource.Revision) == string(originalSource.Revision) {
		t.Errorf("latest source has text %q and revision %s, want %q and a third revision", latestSource.Text, latestSource.Revision, latestText)
	}
	assertAuthoringSourceState(t, readAuthoringSource(t, root, first+".source"), originalSource)
	commitIntake(t, root, first+`.restore("Return to the first scene")`, "Restore the first scene")
	assertAuthoringSourceState(t, readAuthoringSource(t, root, first+".source"), originalSource)

	const rebind = first + `.set_source(project.source("story"))`
	code := rebind + "\nreport(" + authoringSourceFields(first+".source") + ")\nreport(" + first + ".script.text)"
	_, staged := preview(t, root, previewTime, code)
	requireAuthoringReports(t, staged, 2)
	assertAuthoringSourceState(t, decodeAuthoringSource(t, staged.Reports[0]), latestSource)
	wantScript, err := json.Marshal(firstScript)
	requireOK(t, err)
	assertEqualJSON(t, staged.Reports[1], wantScript)
	saved := onlyChange(t, staged)
	receiptOf(t, applyAt(t, root, previewTime, saved.ID, "Refresh only the first scene's citation"))
	assertAuthoringSourceState(t, readAuthoringSource(t, root, first+".source"), latestSource)
	assertAuthoringSourceState(t, readAuthoringSource(t, root, other+".source"), originalSource)
	assertAuthoringSourceState(t, readAuthoringSource(t, root, later+".source"), correctedSource)
	result := callInNewProcess(t, root, previewTime, "eval", first+".script.text")
	if got := evalValue[string](t, result); got != firstScript {
		t.Errorf("refreshing the citation changed the script from %q to %q", firstScript, got)
	}

	commitIntake(t, root, currentAuthoringStory+`.set_text("Les trois signaux.")`, "Edit the story after refreshing the first scene's citation")
	assertAuthoringSourceState(t, readAuthoringSource(t, root, first+".source"), latestSource)
}

func Test_CUE_438_CurrentSourceReadOrEditMakesSavedChangeStale(t *testing.T) {
	const titleChange = `project.brief.update(title="A title based on the old source")`
	const winnerText = "The lantern was out at the pier."
	for _, tc := range []struct {
		name, code string
	}{
		{"read current text", `report(project.source("story").text)` + "\n" + titleChange},
		{"read current revision", `report(project.source("story").revision)` + "\n" + titleChange},
		{"edit current text", `project.source("story").set_text("A proposed different correction.")` + "\n" + titleChange},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := authoringProject(t)
			commitIntake(t, root, `project.add_source("story", "The lantern lit the pier.")
project.brief.update(title="The pier")`, "Save the source and the brief title")
			_, staged := preview(t, root, previewTime, tc.code)
			saved := onlyChange(t, staged)
			intervening := commitIntake(t, root, currentAuthoringStory+".set_text("+strconv.Quote(winnerText)+")", "Commit the newer source revision")
			result := callInNewProcess(t, root, previewTime, "apply", saved.ID, "--reason", "Try to apply the older preview")
			diagnostic := scriptFailure(t, result, "STALE_CHANGE")
			story := regexp.MustCompile(`\bstory\b`)
			if !slices.ContainsFunc(diagnostic.Changed, func(changed json.RawMessage) bool { return story.Match(changed) }) {
				t.Errorf("the stale diagnostic must name the story source in changed: %s", result.body)
			}
			read := callInNewProcess(t, root, previewTime, "eval", `[project.source("story").text, project.title]`)
			if got := evalValue[[]string](t, read); !slices.Equal(got, []string{winnerText, "The pier"}) || read.projectIdentity != intervening.projectIdentity {
				t.Errorf("the stale apply changed project content or revision: %s, want revision %q", read.body, intervening.Revision)
			}
		})
	}
}

func Test_CUE_438_ReadOfPinnedOlderCitationDoesNotDependOnCurrentSource(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup, "Save the scene and its original cited story")
	original := readAuthoringSource(t, root, currentAuthoringStory)
	commitIntake(t, root, currentAuthoringStory+`.set_text("The pier was empty.")`, "Move the current source past the scene's citation")
	code := "report(" + authoringSourceFields(authoringScene+".source") + ")\n" +
		authoringScene + `.set_title("A title based on the cited story")`
	_, stage := preview(t, root, previewTime, code)
	requireAuthoringReports(t, stage, 1)
	assertAuthoringSourceState(t, decodeAuthoringSource(t, stage.Reports[0]), original)
	saved := onlyChange(t, stage)
	intervening := commitIntake(t, root, currentAuthoringStory+`.set_text("Someone returned to the pier.")`, "Revise the current story again")
	applied := callInNewProcess(t, root, previewTime, "apply", saved.ID, "--reason", "Apply the title based on the unchanged citation")
	receipt, _ := receiptOf(t, applied)
	if receipt.PriorRevision != intervening.Revision {
		t.Errorf("the saved title should apply over %q, got %s", intervening.Revision, applied.body)
	}
	read := callInNewProcess(t, root, previewTime, "eval", authoringScene+".title")
	if got := evalValue[string](t, read); got != "A title based on the cited story" {
		t.Errorf("the saved title is %q", got)
	}
	assertAuthoringSourceState(t, readAuthoringSource(t, root, authoringScene+".source"), original)
}

type authoringSourceState struct {
	Revision json.RawMessage
	Text     string
}

func authoringSourceFields(expr string) string {
	return "[" + expr + ".revision, " + expr + ".text]"
}

func decodeAuthoringSource(t *testing.T, value json.RawMessage) authoringSourceState {
	t.Helper()
	var fields []json.RawMessage
	requireOK(t, json.Unmarshal(value, &fields))
	if len(fields) != 2 || string(fields[0]) == "null" || string(fields[0]) == `""` {
		t.Fatalf("expected a source revision and text, got %s", value)
	}
	state := authoringSourceState{Revision: fields[0]}
	requireOK(t, json.Unmarshal(fields[1], &state.Text))
	return state
}

func readAuthoringSource(t *testing.T, root, expr string) authoringSourceState {
	t.Helper()
	result := callInNewProcess(t, root, previewTime, "eval", authoringSourceFields(expr))
	return decodeAuthoringSource(t, evalValue[json.RawMessage](t, result))
}

func assertAuthoringSourceState(t *testing.T, got, want authoringSourceState) {
	t.Helper()
	assertEqualJSON(t, got.Revision, want.Revision)
	if got.Text != want.Text {
		t.Errorf("source revision %s has text %q, want %q", got.Revision, got.Text, want.Text)
	}
}

func assertAuthoringSources(t *testing.T, value json.RawMessage) {
	t.Helper()
	var sources []struct{ Ref string }
	requireOK(t, json.Unmarshal(value, &sources))
	want := []string{"source:before", "source:story", "source:after"}
	if len(sources) != len(want) {
		t.Fatalf("expected three sources in their original order, got %s", value)
	}
	for i, source := range sources {
		if source.Ref != want[i] {
			t.Errorf("source at position %d is %q, want %q", i, source.Ref, want[i])
		}
	}
}
