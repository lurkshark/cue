package evals_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const authoringStory = "The keeper returns to the pier."
const authoringSetup = `story = project.add_source("story", "` + authoringStory + `")
voice = project.add_voice("keeper", name="Keeper", direction="Quiet and deliberate")
scene = project.add_scene("07", title="The pier", source=story)
scene.set_beat("The keeper notices a signal.")
scene.say(voice, "The lantern is moving.", id="opening")
`

const authoringScene = `project.scene("07")`

func authoringProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	initProject(t, root)
	return root
}

func Test_CUE_422_VoiceCardOptionalFieldsAreIndependent(t *testing.T) {
	root := authoringProject(t)
	const setup = `story = project.add_source("story", "A crossing at dawn.")
narrator = project.add_voice("narrator", name="Narrator", direction="Plain and clear")
project.add_voice("pilot", name="Pilot", direction="Measured", character="Knows every tide")
receiver = project.add_voice("receiver", name="Receiver", direction="Curt")
receiver.set_provider_voice("synthetic-provider-voice")
liaison = project.add_voice("liaison", name="Liaison", direction="Careful", character="New to the station")
liaison.set_provider_voice("synthetic-liaison")
scene = project.add_scene("07", title="The crossing", source=story)
scene.say(narrator, "We crossed at dawn.", id="opening")`
	commitIntake(t, root, setup, "Save ordinary and optional voice cards")
	for _, want := range []struct {
		id, name, direction, character, provider string
	}{
		{"narrator", "Narrator", "Plain and clear", "", ""},
		{"pilot", "Pilot", "Measured", "Knows every tide", ""},
		{"receiver", "Receiver", "Curt", "", "synthetic-provider-voice"},
		{"liaison", "Liaison", "Careful", "New to the station", "synthetic-liaison"},
	} {
		t.Run(want.id, func(t *testing.T) {
			voice := "project.voice(" + strconv.Quote(want.id) + ")"
			got := evalAt[[]*string](t, root, previewTime, "["+voice+".name, "+voice+".direction, "+voice+".character, "+voice+".provider_voice]")
			values := make([]string, len(got))
			for i, v := range got {
				if v != nil {
					values[i] = *v
				}
			}
			if expected := []string{want.name, want.direction, want.character, want.provider}; !slices.Equal(values, expected) {
				t.Errorf("voice %q has %q, want %q", want.id, values, expected)
			}
		})
	}
	text := evalAt[string](t, root, previewTime, authoringScene+".script.text")
	assertScriptIncludes(t, text, "@narrator #opening", "We crossed at dawn.")
	for _, field := range []string{"name", "direction"} {
		t.Run("empty "+field, func(t *testing.T) {
			args := `name="Caller", direction=""`
			if field == "name" {
				args = `name="", direction="Steady"`
			}
			scriptFailure(t, callScript(t, root, "", previewTime, "", "run", "-e", `project.add_voice("invalid", `+args+`)`), "")
		})
	}
}

func Test_CUE_423_VoiceChangesKeepIdentityAndRejectEmptyFields(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+`project.add_voice("caller", name="Caller", direction="Brisk", character="A visitor")`, "Save two voices")
	const keeper = `project.voice("keeper")`
	const caller = `[project.voice("caller").name, project.voice("caller").direction, project.voice("caller").character, project.voice("caller").provider_voice]`
	before := evalAt[struct{ Ref string }](t, root, previewTime, keeper)
	other := evalAt[json.RawMessage](t, root, previewTime, caller)
	const edits = `voice = project.voice("keeper")
voice.set_name("Watchkeeper")
voice.set_direction("Patient and clear")
voice.set_character("Remembers the old signals")
voice.set_provider_voice("synthetic-watchkeeper")
`
	commitIntake(t, root, edits, "Update the keeper's voice card")
	after := evalAt[struct{ Ref string }](t, root, previewTime, keeper)
	if before.Ref != "voice:keeper" || after.Ref != before.Ref {
		t.Errorf("the voice identity changed from %q to %q", before.Ref, after.Ref)
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, caller), other)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime,
		"["+keeper+".name, "+keeper+".direction, "+keeper+".character, "+keeper+".provider_voice]"),
		[]byte(`["Watchkeeper", "Patient and clear", "Remembers the old signals", "synthetic-watchkeeper"]`))
	_, noop := preview(t, root, previewTime, edits)
	if len(noop.Changes) != 0 {
		t.Errorf("repeating identical voice fields saved changes: %+v", noop.Changes)
	}
	for _, field := range []string{"name", "direction"} {
		t.Run("empty "+field, func(t *testing.T) {
			assertAuthoringFailure(t, root, "voice = "+keeper+"\n"+`voice.set_character("This must not persist")`+"\nvoice.set_"+field+`("")`, "")
		})
	}
}

func Test_CUE_424_AppendAndInsertUseTheSameActiveSceneOrder(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+`project.add_scene("02", title="The shed", source=story)`, "Save two scenes in playback order")
	script := evalAt[string](t, root, previewTime, authoringScene+".script.text")
	const edits = `story = project.source("story")
project.add_scene("10", title="The crossing", source=story)
draft = project.add_scene("03", title="The gate", source=story, after=project.scene("07"))
report(draft.status)
report(project.scenes)`
	_, stage := preview(t, root, previewTime, edits)
	requireAuthoringReports(t, stage, 2)
	assertEqualJSON(t, stage.Reports[0], []byte(`"draft"`))
	assertAuthoringSceneOrder(t, stage.Reports[1], "scene:07", "scene:03", "scene:02", "scene:10")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:07", "scene:02")
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, stage).ID, "Insert the gate and append the crossing"))
	result := callInNewProcess(t, root, previewTime, "eval", "project.scenes")
	assertAuthoringSceneOrder(t, evalValue[json.RawMessage](t, result), "scene:07", "scene:03", "scene:02", "scene:10")
	for _, id := range []string{"03", "10"} {
		scene := "project.scene(" + strconv.Quote(id) + ")"
		assertAuthoringSource(t, evalAt[json.RawMessage](t, root, previewTime, scene+".source"), "story")
	}
	if after := evalAt[string](t, root, previewTime, authoringScene+".script.text"); after != script {
		t.Errorf("inserting a scene changed an existing script: %q, want %q", after, script)
	}
	assertAuthoringFailure(t, root, `project.scene("07").set_title("Discard this")
project.add_scene("11", title="No story", source=project.source("missing-story"))`, "missing-story")
}

func Test_CUE_425_ReadinessNamesMissingFieldsAndUsesBothDirections(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, `story = project.add_source("story", "A crossing at dawn.")
project.add_source("alternate", "A different crossing.")
project.add_voice("keeper", name="Keeper", direction="Quiet and deliberate")
project.set_script("[scene 07] The pier\n[effect bell #signal] One strike.")`, "Save a sound-only draft with two possible sources")
	assertAuthoringReadiness(t, root, "draft", "source", "beat", "line|dialogue|speech|spoken")
	commitIntake(t, root, authoringScene+`.set_title("")`, "Clear the draft title")
	assertAuthoringReadiness(t, root, "draft", "title", "source", "beat", "line|dialogue|speech|spoken")
	commitIntake(t, root, `scene = project.scene("07")
scene.set_title("The pier")
scene.set_source(project.source("story"))
scene.set_beat("The keeper notices the lantern.")
voice = project.voice("keeper")
scene.say(voice, "The lantern is moving.", id="opening", direction="")
scene.say(voice, "Go now.", id="closing", direction="Urgent")`, "Complete the scene with inherited and local delivery directions")
	assertAuthoringReadiness(t, root, "ready")
	commitIntake(t, root, authoringScene+`.line("opening").remove()
project.scene("07").line("closing").remove()`, "Remove both spoken lines")
	assertAuthoringReadiness(t, root, "draft", "line|dialogue|speech|spoken")
}

func Test_CUE_426_SoundDurationsAndStartsRemainNonSpeech(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, `story = project.add_source("story", "Sounds from the pier.")
scene = project.add_scene("07", title="The pier", source=story)
scene.set_beat("Wait for the bell.")
scene.effect("bell", description="One strike", id="signal", at_ms=200)
scene.ambience("rain", description="Rain on tin", id="rain", duration_ms=3000, at_ms=500)
scene.music("instrumental", description="A quiet closing chord", id="score", duration_ms=1500, at_ms=800)
scene.pause(650, id="wait", at_ms=1200)`, "Save the sound cues without dialogue")
	assertAuthoringReadiness(t, root, "draft", "line|dialogue|speech|spoken")
	for _, cue := range []struct {
		id                 string
		duration, position int
	}{
		{"signal", 1000, 200}, {"rain", 3000, 500}, {"score", 1500, 800}, {"wait", 650, 1200},
	} {
		t.Run(cue.id, func(t *testing.T) {
			expr := authoringScene + ".cue(" + strconv.Quote(cue.id) + ")"
			got := evalAt[[]int](t, root, previewTime, "["+expr+".duration_ms, "+expr+".at_ms]")
			if want := []int{cue.duration, cue.position}; !slices.Equal(got, want) {
				t.Errorf("duration and start for %q are %v, want %v", cue.id, got, want)
			}
			result := callScript(t, root, "", previewTime, "", "eval", authoringScene+".line("+strconv.Quote(cue.id)+")")
			scriptFailure(t, result, "")
		})
	}
	for _, test := range []struct{ name, call string }{
		{"blank-effect", `effect("bell", description="", id="blank-effect")`},
		{"blank-ambience", `ambience("rain", description="", id="blank-ambience", duration_ms=2000)`},
		{"blank-music", `music("chord", description="", id="blank-music", duration_ms=500)`},
		{"no-ambience-length", `ambience("wind", description="Wind on the pier", id="no-ambience-length")`},
		{"no-music-length", `music("chord", description="A closing chord", id="no-music-length")`},
		{"zero-pause", `pause(0, id="zero-pause")`},
		{"negative-effect", `effect("bell", description="One strike", id="negative-effect", duration_ms=-10)`},
		{"negative-start", `effect("bell", description="One strike", id="negative-start", at_ms=-1)`},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertAuthoringFailure(t, root, authoringScene+".set_beat(\"Discard this\")\n"+authoringScene+"."+test.call, test.name)
		})
	}
}

func Test_CUE_427_RetireAndRestoreKeepSceneScriptAndPosition(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+`project.add_scene("02", title="The shed", source=story)
project.add_scene("09", title="The gate", source=story, after=project.scene("07"))`, "Save a scene between two neighbors")
	const target = `project.scene("09")`
	commitIntake(t, root, target+`.say(project.voice("keeper"), "Wait here.", id="gate-line")`, "Write the middle scene")
	before := evalAt[string](t, root, previewTime, target+".script.text")
	assertAuthoringFailure(t, root, target+`.restore("It is already active")`, "")
	commitIntake(t, root, target+`.retire("Postpone the gate")`, "Retire the middle scene")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:07", "scene:02")
	if retired := evalAt[string](t, root, previewTime, target+".script.text"); retired != before {
		t.Errorf("retired scene script is %q, want %q", retired, before)
	}
	assertAuthoringFailure(t, root, target+`.retire("Still postponed")`, "")
	assertAuthoringFailure(t, root, `project.add_scene("09", title="Reused gate", source=project.source("story"))`, "")
	commitIntake(t, root, target+`.restore("We need the gate after all")`, "Restore the middle scene")
	result := callInNewProcess(t, root, previewTime, "eval", "project.scenes")
	assertAuthoringSceneOrder(t, evalValue[json.RawMessage](t, result), "scene:07", "scene:09", "scene:02")
	if restored := evalAt[string](t, root, previewTime, target+".script.text"); restored != before {
		t.Errorf("restored scene script is %q, want %q", restored, before)
	}
}

func Test_CUE_428_ImpactNamesOnlyChangedFieldsAndAffectedScenes(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+`voice = project.add_voice("caller", name="Caller", direction="Brisk")
scene = project.add_scene("02", title="The shed", source=story)
scene.set_beat("The shed gets a visitor.")
scene.say(voice, "I found the key.", id="key")
project.add_scene("09", title="The gate", source=story)`, "Save affected and unaffected scenes")
	const edits = `scene = project.scene("07")
scene.set_title("The empty pier")
scene.set_beat("Notice the second light.")
scene.set_title("The pier")
scene.line("opening").set_text("The other lantern is moving.")
report(project.impact())`
	_, stage := preview(t, root, previewTime, edits)
	requireAuthoringReports(t, stage, 1)
	assertAuthoringImpact(t, stage.Reports[0], []string{"beat", "text"}, []string{"scene:07"})
	assertEqualJSON(t, onlyChange(t, stage).Impact, stage.Reports[0])

	_, voice := preview(t, root, previewTime, `project.voice("caller").set_direction("Low and careful")
report(project.impact())`)
	requireAuthoringReports(t, voice, 1)
	assertAuthoringImpact(t, voice.Reports[0], []string{"direction"}, []string{"scene:02"})
	assertEqualJSON(t, onlyChange(t, voice).Impact, voice.Reports[0])
}

func Test_CUE_429_OneAuthoringRunSurvivesANewProcess(t *testing.T) {
	root := authoringProject(t)
	const code = `story = project.add_source("story", "At dawn, the signal was clear.\n")
keeper = project.add_voice("keeper", name="Keeper", direction="Low and thoughtful")
visitor = project.add_voice("visitor", name="Visitor", direction="Out of breath", character="First time at the pier")
scene = project.add_scene("07", title="Morning signal", source=story)
scene.set_beat("The visitor understands the signal.")
scene.set_location("North pier", exterior=True)
scene.set_notes("Keep the bell behind the words.")
scene.say(keeper, "We keep a light here.", id="opening", direction="Dry")
first = scene.line("opening")
scene.pause(800, id="wait", after=first)
scene.effect("bell", description="Two quick strikes", id="signal", duration_ms=1200, before=first)
scene.say(visitor, "I saw it from the road.", id="response", after=scene.cue("wait"))
second = scene.line("response")
scene.ambience("rain", description="Rain on a tin roof", id="rain", duration_ms=12000, at_ms=500)
scene.music("closing", description="A slow chord", id="score", duration_ms=1500, after=second)
scene.cue("score").move(after=scene.cue("rain"))
scene.line("response").set_text("I saw it from the ferry.")
scene.line("response").set_direction("Relieved")
scene.pause(250, id="temporary", before=first)
scene.cue("temporary").remove()
report(scene.script.text)`
	_, stage := preview(t, root, previewTime, code)
	requireAuthoringReports(t, stage, 1)
	var text string
	requireOK(t, json.Unmarshal(stage.Reports[0], &text))
	assertScriptSequence(t, text, "[effect bell #signal 1200ms] Two quick strikes", "@keeper #opening (Dry)", "We keep a light here.", "[pause 800ms #wait]", "@visitor #response (Relieved)", "I saw it from the ferry.", "[ambience rain #rain 12000ms at 500ms] Rain on a tin roof.", "[music closing #score 1500ms] A slow chord")
	if strings.Contains(text, "#temporary") || strings.Contains(text, "the road") {
		t.Errorf("superseded cue values remain in the staged script: %q", text)
	}
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, stage).ID, "Save the morning scene"))
	const read = `[project.source("story").text, project.voice("keeper").name, project.voice("keeper").direction,
project.voice("visitor").name, project.voice("visitor").direction, project.voice("visitor").character,
project.scene("07").title, project.scene("07").beat, project.scene("07").location.name,
project.scene("07").location.exterior, project.scene("07").notes, project.scene("07").script.text]`
	result := callInNewProcess(t, root, previewTime, "eval", read)
	want, err := json.Marshal([]any{"At dawn, the signal was clear.\n", "Keeper", "Low and thoughtful", "Visitor", "Out of breath",
		"First time at the pier", "Morning signal",
		"The visitor understands the signal.", "North pier", true, "Keep the bell behind the words.", text})
	requireOK(t, err)
	assertEqualJSON(t, evalValue[json.RawMessage](t, result), want)
	citation := callInNewProcess(t, root, previewTime, "eval", authoringScene+".source")
	assertAuthoringSource(t, evalValue[json.RawMessage](t, citation), "story")
	order := callInNewProcess(t, root, previewTime, "eval", "project.scenes")
	assertAuthoringSceneOrder(t, evalValue[json.RawMessage](t, order), "scene:07")
}

func Test_CUE_430_InvalidCueAbortsTheWholeRun(t *testing.T) {
	root := authoringProject(t)
	const other = `other = project.add_scene("02", title="The shed", source=story)
other.pause(150, id="elsewhere")`
	commitIntake(t, root, authoringSetup+other, "Save the two scenes used for invalid cue attempts")
	for _, test := range []struct{ cue, line string }{
		{"unknown-voice-line", `scene.say("no-such-voice", "Who is there?", id="unknown-voice-line")`},
		{"opening", `scene.effect("bell", description="A strike", id="opening")`},
		{"bad-length", `scene.ambience("rain", description="Rain on tin", id="bad-length", duration_ms=-3)`},
		{"missing-before", `scene.pause(100, id="missing-before", before=project.scene("02").cue("elsewhere"))`},
		{"missing-after", `scene.effect("bell", description="A strike", id="missing-after", after=project.scene("02").cue("elsewhere"))`},
	} {
		t.Run(test.cue, func(t *testing.T) {
			assertAuthoringFailure(t, root, "scene = "+authoringScene+"\n"+`scene.set_title("Discard the staged title")
scene.pause(50, id="staged-before-error")
`+test.line, test.cue)
		})
	}
}

func assertAuthoringFailure(t *testing.T, root, code, subject string) commandResult {
	t.Helper()
	const saved = "project.changes"
	before := callInNewProcess(t, root, previewTime, "eval", saved)
	beforeChanges := evalValue[json.RawMessage](t, before)
	result := callScript(t, root, "", previewTime, "", "run", "-e", code)
	if subject != "" {
		assertIntakeNamesField(t, result, subject)
	} else {
		scriptFailure(t, result, "")
	}
	var output runPreview
	requireOK(t, json.Unmarshal(result.body, &output))
	if len(output.Changes) != 0 {
		t.Errorf("the failed run returned saved changes: %s", result.body)
	}
	after := callInNewProcess(t, root, previewTime, "eval", saved)
	assertEqualJSON(t, evalValue[json.RawMessage](t, after), beforeChanges)
	if after.projectIdentity != before.projectIdentity {
		t.Errorf("failed run changed the project from %s to %s", before.Revision, after.Revision)
	}
	return result
}

func requireAuthoringReports(t *testing.T, stage runPreview, count int) {
	t.Helper()
	if len(stage.Reports) != count {
		t.Fatalf("got %d reports, want %d: %+v", len(stage.Reports), count, stage.Reports)
	}
}

func assertAuthoringSceneOrder(t *testing.T, encoded json.RawMessage, want ...string) {
	t.Helper()
	var scenes []struct{ Ref string }
	requireOK(t, json.Unmarshal(encoded, &scenes))
	got := make([]string, 0, len(scenes))
	for _, scene := range scenes {
		got = append(got, scene.Ref)
	}
	if !slices.Equal(got, want) {
		t.Errorf("active scenes in playback order are %v, want %v", got, want)
	}
}

func assertAuthoringSource(t *testing.T, encoded json.RawMessage, want string) {
	t.Helper()
	var ref string
	if err := json.Unmarshal(encoded, &ref); err != nil {
		var source struct{ Ref string }
		requireOK(t, json.Unmarshal(encoded, &source))
		ref = source.Ref
	}
	if strings.TrimPrefix(ref, "source:") != want {
		t.Errorf("scene cites %s, want %q", encoded, want)
	}
}

func assertAuthoringReadiness(t *testing.T, root, status string, blockerNames ...string) {
	t.Helper()
	got := evalAt[struct {
		Status   string
		Blockers []string
	}](t, root, previewTime, `{"status": `+authoringScene+`.status, "blockers": `+authoringScene+`.blockers}`)
	if got.Status != status || len(got.Blockers) != len(blockerNames) {
		t.Errorf("readiness is %+v, want %q with blockers %q", got, status, blockerNames)
	}
	for _, name := range blockerNames {
		pattern := regexp.MustCompile(`(?i)\b(?:` + name + `)\b`)
		if !slices.ContainsFunc(got.Blockers, pattern.MatchString) {
			t.Errorf("no blocker identifies %q in %q", name, got.Blockers)
		}
	}
}

func assertAuthoringImpact(t *testing.T, encoded json.RawMessage, wantFields, wantScenes []string) {
	t.Helper()
	var impact struct {
		ChangedFields  []string `json:"changed_fields"`
		AffectedScenes []string `json:"affected_scenes"`
	}
	requireOK(t, json.Unmarshal(encoded, &impact))
	slices.Sort(impact.ChangedFields)
	slices.Sort(impact.AffectedScenes)
	if !slices.Equal(impact.ChangedFields, wantFields) || !slices.Equal(impact.AffectedScenes, wantScenes) {
		t.Errorf("impact is %s, want fields %v and scenes %v", encoded, wantFields, wantScenes)
	}
}

func assertScriptIncludes(t *testing.T, text string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if !strings.Contains(text, fragment) {
			t.Errorf("script %q should include %q", text, fragment)
		}
	}
}

func assertScriptSequence(t *testing.T, text string, fragments ...string) {
	t.Helper()
	rest := text
	for _, fragment := range fragments {
		_, tail, ok := strings.Cut(rest, fragment)
		if !ok {
			t.Fatalf("script %q does not contain %q at the expected position in %q", text, fragment, fragments)
		}
		rest = tail
	}
}
