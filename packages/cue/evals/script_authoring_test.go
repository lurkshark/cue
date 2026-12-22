package evals_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	authoringReason = "Adapt the crossing for rehearsal."
	crossingTitle   = "At the Floodgate"
	crossingPlace   = "south floodgate"
	crossingText    = "Water ran beneath the floodgate.\r\n"
	narratorLine    = "By morning, the river had reached the gate."
	narratorCue     = "z-opening"
	narratorTurn    = "Steady, with a breath before the final word."
	characterLine   = "Wait for the second knock."
	characterCue    = "a-warning"
	characterTurn   = "Whisper, then lean on “second.”"
	closingLine     = "The water kept rising."
	closingCue      = "b-closing"
	closingTurn     = "Leave the last word hanging."
	knockCue        = "gate-knock"
	knockSound      = "knock"
	knockText       = "Two dull knocks against wet oak."
	knockDuration   = 650
	pauseCue        = "hold"
	pauseDuration   = 425
)

var (
	crossingNarrator  = voiceCard{Name: "Narrator", Direction: "Quiet and even."}
	crossingCharacter = voiceCard{Name: "Gatekeeper", Direction: "Low and close.", Character: "Has stood watch all night."}
)

func Test_CUE_079_ComposeFromSourceAndReopenInCommands(t *testing.T) {
	root := filepath.Join(t.TempDir(), "production")
	base := initProject(t, root)
	textPath := filepath.Join(t.TempDir(), "crossing.txt")
	writeStory(t, textPath, crossingText)
	scope := []string{"--project", root}
	source := importStory(t, base, textPath, "crossing", scope...)

	script := crossingScript("crossing", false)
	applied := hostedCommand(t, script, append(scope, workingApplyArgs("create-crossing", authoringReason, "-")...)...)
	readWorkingCommit(t, applied, source.projectIdentity, authoringReason, true)
	assertCrossing(t, applied, "crossing", false, scope)
	assertSceneOrder(t, applied.projectIdentity, []string{"scene:crossing"}, nil, scope...)
}

func Test_CUE_079_FillTheExistingOpeningInPlace(t *testing.T) {
	root, base, _ := sceneBookProject(t, "integrated-scene@1")
	path := filepath.Join(t.TempDir(), "crossing.txt")
	writeStory(t, path, crossingText)
	base = importStory(t, base, path, "crossing").projectIdentity
	before := runRecordingCommand(t, "show", "scene:01")
	assertLedgerSuccess(t, before, base)
	var opening sceneView
	requireOK(t, json.Unmarshal(before.body, &opening))
	if !opening.Draft || opening.Source != "source:pier" || len(opening.Cues) != 0 {
		t.Fatalf("expected the empty setup opening citing the first source, got %s", before.body)
	}
	closing := readyScene(opening.Source)
	base = writeBookScene(t, base, "closing", closing)
	brief := readInterview(t, runRecordingCommand(t, "show", "brief"))

	applied := hostedCommand(t, crossingScript("01", true), workingApplyArgs("fill-opening", authoringReason, "-")...)
	readWorkingCommit(t, applied, base, authoringReason, true)
	t.Chdir(filepath.Dir(root))
	scope := []string{"--project", root}
	assertCrossing(t, applied, "01", true, scope)
	assertSceneOrder(t, applied.projectIdentity, []string{"scene:01", "scene:closing"}, nil, scope...)
	assertBookDocument(t, applied.projectIdentity, "scene:closing", closing, scope...)
	got := assertExchangeBrief(t, applied.projectIdentity, "", brief.Text, scope...)
	if got.BriefRevision != brief.BriefRevision {
		t.Errorf("filling the opening changed the brief revision from %s to %s", brief.BriefRevision, got.BriefRevision)
	}
}

func Test_CUE_079_MembershipUsesStagedOrderAndRetainsDrafts(t *testing.T) {
	root, base, source := sceneBookProject(t, "integrated-scene@1")
	base = writeBookScene(t, base, "01", readyScene(source))
	middle := readyScene(source)
	middle.Draft = true
	middle.Turns = nil
	base = writeBookScene(t, base, "z-middle", middle)
	base = writeBookScene(t, base, "a-last", readyScene(source))
	const id, ref = "z-middle", "scene:z-middle"
	const retireReason = "Rehearse the outer scenes first."
	const restoreReason = "Resume the gate exchange."
	order := []string{"01", id, "a-last"}
	active := []string{"01", "a-last"}
	refs := []string{"scene:01", ref, "scene:a-last"}
	activeRefs := []string{"scene:01", "scene:a-last"}
	inspect := "report([s.id for s in project.scenes])\n"
	draftBefore := hostedCommand(t, `report(project.scene("z-middle").script.summary())`, "run", "-")
	assertLedgerSuccess(t, draftBefore, base)
	beforeReports := workingPreviewReports(t, draftBefore, 1)
	draft := readAuthoringSummary(t, beforeReports[0])
	if !slices.ContainsFunc(draft.Blockers, func(blocker string) bool {
		return strings.Contains(blocker, "answer") && strings.Contains(strings.ToLower(blocker), "deliver")
	}) {
		t.Errorf("draft summary must identify the undirected line, got %s", beforeReports[0])
	}

	// Change membership while iterating and read both the live collection and the base.
	retire := inspect + `visited = []
for scene in project.scenes:
    if scene.id == "01":
        project.retire_scene("z-middle", "Rehearse the outer scenes first.")
    visited.append(scene.id)
report(visited)
` + inspect + `report([project.scene("z-middle").id, [s.id for s in project.base.scenes]])
`
	applied := hostedCommand(t, retire, workingApplyArgs("retire-middle", retireReason, "-")...)
	readWorkingCommit(t, applied, base, retireReason, true)
	reports := authoringReports(t, applied, 4)
	assertHostedValue(t, reports[0], order)
	assertHostedValue(t, reports[1], order)
	assertHostedValue(t, reports[2], active)
	assertHostedValue(t, reports[3], []any{id, order})

	t.Chdir(filepath.Dir(root))
	scope := []string{"--project", root}
	retired := applied.projectIdentity
	assertSceneOrder(t, retired, activeRefs, []string{ref}, scope...)
	assertBookDocument(t, retired, ref, middle, scope...)
	retireEvent := sceneEvent{"retire", retired.Revision, retireReason}
	assertSceneHistory(t, showBookScene(t, retired, ref, scope...), retireEvent)
	assertNextScene(t, retired, id, false, scope...)

	for _, tc := range []struct {
		name, script, code string
	}{
		{"second retirement", `project.retire_scene("z-middle", "Already out.")`, "SCENE_RETIRED"},
		{"reuse of retired ID", `project.add_scene("z-middle", title="Replacement", source=project.source("pier"))`, "SCENE_RETIRED"},
		{"restoration without reason", `project.restore_scene("z-middle", " \t")`, "SCENE_REASON_REQUIRED"},
		{"restoration of active scene", `project.restore_scene("a-last", "Already active.")`, "SCENE_ALREADY_ACTIVE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rejected := hostedCommand(t, tc.script, append(scope, workingApplyArgs("invalid-membership", retireReason, "-")...)...)
			assertPlaybackFailure(t, rejected, tc.code)
			assertSceneOrder(t, retired, activeRefs, []string{ref}, scope...)
		})
	}

	restore := `project.restore_scene("z-middle", "Resume the gate exchange.")
` + inspect + `report(project.scene("z-middle").script.summary())
`
	applied = hostedCommand(t, restore, append(scope, workingApplyArgs("restore-middle", restoreReason, "-")...)...)
	readWorkingCommit(t, applied, retired, restoreReason, true)
	current := applied.projectIdentity
	reports = authoringReports(t, applied, 2)
	assertHostedValue(t, reports[0], order)
	if got := readAuthoringSummary(t, reports[1]); !slices.Equal(got.Blockers, draft.Blockers) {
		t.Errorf("restored blockers = %v, want %v", got.Blockers, draft.Blockers)
	}
	assertSceneOrder(t, current, refs, nil, scope...)
	assertBookDocument(t, current, ref, middle, scope...)
	assertSceneHistory(t, showBookScene(t, current, ref, scope...), retireEvent, sceneEvent{"restore", current.Revision, restoreReason})
	assertNextScene(t, current, id, true, scope...)
}

func Test_CUE_080_PreviewReportsAdditionsAndDiscardsThem(t *testing.T) {
	_, base, _ := workingProject(t)
	path := filepath.Join(t.TempDir(), "crossing.txt")
	writeStory(t, path, crossingText)
	base = importStory(t, base, path, "crossing").projectIdentity
	beforeStatus := runRecordingCommand(t, "status")
	beforeBrief := runRecordingCommand(t, "show", "brief")
	beforeOpening := runRecordingCommand(t, "show", "scene:01")

	preview := hostedCommand(t, crossingScript("crossing", false), "run", "-")
	impact := readImpact(t, base, preview)
	assertImpactSet(t, "affected scenes", impact.AffectedScenes, "scene:crossing")
	var additions struct {
		Impact struct {
			Scenes []string `json:"added_scenes"`
			Voices []string `json:"added_voices"`
		}
	}
	requireOK(t, json.Unmarshal(preview.body, &additions))
	assertImpactSet(t, "added scenes", additions.Impact.Scenes, "scene:crossing")
	assertImpactSet(t, "added voices", additions.Impact.Voices, "voice:z-narrator", "voice:a-keeper")
	reports := workingPreviewReports(t, preview, 1)
	summary := readAuthoringSummary(t, reports[0])
	if !slices.Equal(summary.Roles, []string{"z-narrator", "a-keeper"}) {
		t.Errorf("preview must expose the new voices in the new scene, got %s", reports[0])
	}
	assertEquivalentWorkflowResults(t, beforeStatus, runRecordingCommand(t, "status"))
	assertEquivalentWorkflowResults(t, beforeBrief, runRecordingCommand(t, "show", "brief"))
	assertEquivalentWorkflowResults(t, beforeOpening, runRecordingCommand(t, "show", "scene:01"))
}

func Test_CUE_080_InvalidAuthoringRollsBackTheWholeBatch(t *testing.T) {
	_, base, source := sceneBookProject(t, "layered-scene@1")
	base = writeBookScene(t, base, "01", readyScene(source))
	path := filepath.Join(t.TempDir(), "crossing.txt")
	writeStory(t, path, crossingText)
	base = importStory(t, base, path, "crossing").projectIdentity
	beforeStatus := runRecordingCommand(t, "status")
	beforeBrief := runRecordingCommand(t, "show", "brief")
	beforeOpening := runRecordingCommand(t, "show", "scene:01")
	assertRecordingCheck(t, base, "01", missingRecording("performance"), missingRecording("chime"))
	prefix := crossingScript("crossing", false)
	for _, tc := range []struct {
		name, tail, code, subject string
	}{
		{"missing source", `project.add_scene("missing", title="A scene", source=project.source("absent-source"))`, "SOURCE_NOT_FOUND", "absent-source"},
		{"duplicate across cue kinds", `scene.pause(110, id="z-opening")`, "INVALID_SCENE", narratorCue},
		{"zero pause", `scene.pause(0, id="zero-pause")`, "INVALID_SCENE", "zero-pause"},
		{"negative sound duration", `scene.effect("knock", description="Another knock.", id="negative-sound", duration_ms=-20)`, "INVALID_SCENE", "negative-sound"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := hostedCommand(t, prefix+tc.tail+"\n", workingApplyArgs("validate-crossing", authoringReason, "-")...)
			assertHostedRejection(t, result)
			assertPlaybackFailure(t, result, tc.code)
			assertWorkingErrorLine(t, result, strings.Count(prefix, "\n")+1)
			assertSceneErrorSubject(t, result, tc.subject)
			assertEquivalentWorkflowResults(t, beforeStatus, runRecordingCommand(t, "status"))
			assertEquivalentWorkflowResults(t, beforeBrief, runRecordingCommand(t, "show", "brief"))
			assertEquivalentWorkflowResults(t, beforeOpening, runRecordingCommand(t, "show", "scene:01"))
			assertRecordingCheck(t, base, "01", missingRecording("performance"), missingRecording("chime"))
		})
	}
	// The same IDs and key must be available once the final invalid operation is removed.
	applied := hostedCommand(t, prefix, workingApplyArgs("validate-crossing", authoringReason, "-")...)
	readWorkingCommit(t, applied, base, authoringReason, true)
	assertRecordingCheck(t, applied.projectIdentity, "01", missingRecording("performance"))
}

func Test_CUE_080_StrategyChangeRevalidatesTheExistingScript(t *testing.T) {
	_, base, source := sceneBookProject(t, "integrated-scene@1")
	scene := readyScene(source)
	scene.Cues[0].ID = "performance"
	base = writeBookScene(t, base, "01", scene)
	brief := readInterview(t, runRecordingCommand(t, "show", "brief"))
	assertRecordingCheck(t, base, "01", missingRecording("performance"))

	const script = `project.set_strategy("layered-scene@1")`
	args := workingApplyArgs("layer-the-opening", "Record the sound separately.", "-")
	rejected := hostedCommand(t, script, args...)
	assertHostedRejection(t, rejected)
	assertPlaybackFailure(t, rejected, "INVALID_RECORDING_JOB")
	assertSceneErrorSubject(t, rejected, "performance")
	assertBookDocument(t, base, "scene:01", scene)
	assertRecordingCheck(t, base, "01", missingRecording("performance"))

	// An unambiguous sound cue can be recorded as a separate job after switching.
	scene.Cues[0].ID = "pier-chime"
	base = writeBookScene(t, base, "01", scene, "--base", base.Revision)
	preview := hostedCommand(t, script, "run", "-")
	impact := readImpact(t, base, preview)
	assertImpactSet(t, "changed fields", impact.ChangedFields, "strategy")
	assertImpactSet(t, "affected scenes", impact.AffectedScenes, "scene:01")
	assertRecordingCheck(t, base, "01", missingRecording("performance"))

	applied := hostedCommand(t, script, args...)
	readWorkingCommit(t, applied, base, "Record the sound separately.", true)
	current := applied.projectIdentity
	assertBookDocument(t, current, "scene:01", scene)
	assertRecordingCheck(t, current, "01", missingRecording("performance"), missingRecording("pier-chime"))
	context := runRecordingCommand(t, "context", "01")
	assertLedgerSuccess(t, context, current)
	var view struct{ Strategy string }
	requireOK(t, json.Unmarshal(context.body, &view))
	if view.Strategy != "layered-scene@1" {
		t.Errorf("reopened context should use the applied strategy, got %s", context.body)
	}
	got := assertExchangeBrief(t, current, "", brief.Text)
	if got.BriefRevision != brief.BriefRevision {
		t.Errorf("strategy change rewrote the frozen brief, got revision %s, want %s", got.BriefRevision, brief.BriefRevision)
	}
}

func crossingScript(id string, exterior bool) string {
	exteriorArg := "False"
	if exterior {
		exteriorArg = "True"
	}
	return fmt.Sprintf(`project.set_strategy("integrated-scene@1")
narrator = project.add_voice("z-narrator", name=%q, direction=%q)
keeper = project.add_voice("a-keeper", name=%q, direction=%q, character=%q)
scene = project.add_scene(%q, title=%q, source=project.source("crossing"))
scene.set_location(%q, exterior=%s)
scene.say(narrator, %q, id=%q, direction=%q)
scene.effect(%q, description=%q, id=%q, duration_ms=%d)
scene.say(keeper, %q, id=%q, direction=%q)
scene.pause(%d, id=%q)
scene.say(narrator, %q, id=%q, direction=%q)
report(scene.script.summary())
`, crossingNarrator.Name, crossingNarrator.Direction, crossingCharacter.Name, crossingCharacter.Direction,
		crossingCharacter.Character, id, crossingTitle, crossingPlace, exteriorArg,
		narratorLine, narratorCue, narratorTurn, knockSound, knockText, knockCue, knockDuration,
		characterLine, characterCue, characterTurn, pauseDuration, pauseCue, closingLine, closingCue, closingTurn)
}

type authoringSummary struct {
	Cues []struct {
		ID   string
		Kind string
	}
	Roles    []string
	Blockers []string
}

func readAuthoringSummary(t *testing.T, raw json.RawMessage) authoringSummary {
	t.Helper()
	var summary authoringSummary
	requireOK(t, json.Unmarshal(raw, &summary))
	return summary
}

func authoringReports(t *testing.T, result commandResult, count int) []json.RawMessage {
	t.Helper()
	var receipt struct{ Reports []json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if len(receipt.Reports) != count {
		t.Fatalf("expected %d explicit reports, got %s", count, result.body)
	}
	return receipt.Reports
}

func assertCrossing(t *testing.T, applied commandResult, id string, exterior bool, scope []string) {
	t.Helper()
	current := applied.projectIdentity
	reports := authoringReports(t, applied, 1)
	summary := readAuthoringSummary(t, reports[0])
	var order []string
	for _, cue := range summary.Cues {
		order = append(order, cue.ID+":"+cue.Kind)
	}
	wantOrder := []string{narratorCue + ":dialogue", knockCue + ":sfx", characterCue + ":dialogue", pauseCue + ":pause", closingCue + ":dialogue"}
	if !slices.Equal(order, wantOrder) || !slices.Equal(summary.Roles, []string{"z-narrator", "a-keeper"}) {
		t.Errorf("expected staged cue order %v and both speaking roles in first-use order, got %s", wantOrder, reports[0])
	}
	if !slices.ContainsFunc(summary.Blockers, regexp.MustCompile(`(?i)\bbeat\b`).MatchString) {
		t.Errorf("expected a draft blocker for the missing beat, got %s", reports[0])
	}

	child := playbackFixture{cache: t.TempDir()}
	cwd := t.TempDir()
	at := time.UnixMilli(1900000000000)
	scene := child.reopen(t, cwd, at, append(scope, "show", "scene:"+id)...)
	assertLedgerSuccess(t, scene, current)
	var shown sceneDocument
	requireOK(t, json.Unmarshal(scene.body, &shown))
	var metadata struct {
		Exterior *bool
		Cues     []struct{ Sound string }
	}
	requireOK(t, json.Unmarshal(scene.body, &metadata))
	if metadata.Exterior == nil || *metadata.Exterior != exterior {
		t.Errorf("expected exterior=%t for %q, got %s", exterior, crossingPlace, scene.body)
	}
	if len(shown.Cues) != 5 || strings.TrimSpace(shown.Cues[3].Description) == "" {
		t.Fatalf("expected five authored cues including a described pause, got %s", scene.body)
	}
	if metadata.Cues[1].Sound != knockSound {
		t.Errorf("expected cue %q to retain its authored effect name %q, got %s", knockCue, knockSound, scene.body)
	}
	want := sceneDocument{Title: crossingTitle, Source: "source:crossing", Draft: true, Location: crossingPlace,
		Cues: []sceneCue{
			{ID: narratorCue, Kind: "dialogue", Voice: "z-narrator", Text: narratorLine},
			{ID: knockCue, Kind: "sfx", Description: knockText, DurationMS: knockDuration},
			{ID: characterCue, Kind: "dialogue", Voice: "a-keeper", Text: characterLine},
			{ID: pauseCue, Kind: "pause", Description: shown.Cues[3].Description, DurationMS: pauseDuration},
			{ID: closingCue, Kind: "dialogue", Voice: "z-narrator", Text: closingLine},
		},
		Turns: []sceneTurn{{Cue: narratorCue, Delivery: narratorTurn}, {Cue: characterCue, Delivery: characterTurn}, {Cue: closingCue, Delivery: closingTurn}},
	}
	raw, err := json.Marshal(shown)
	requireOK(t, err)
	assertHostedValue(t, raw, want)
	for _, voice := range []struct {
		id   string
		card voiceCard
	}{{"z-narrator", crossingNarrator}, {"a-keeper", crossingCharacter}} {
		result := child.reopen(t, cwd, at, append(scope, "show", "voice:"+voice.id)...)
		assertLedgerSuccess(t, result, current)
		readVoiceSummary(t, result, "voice:"+voice.id)
		var got voiceCard
		requireOK(t, json.Unmarshal(result.body, &got))
		if got != voice.card {
			t.Errorf("reopened card %s = %+v, want %+v", voice.id, got, voice.card)
		}
	}
}
