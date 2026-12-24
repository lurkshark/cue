package evals_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_070_EvalReturnsSingleTypedJSONValue(t *testing.T) {
	root, current, _ := sceneBookProject(t, "integrated-scene@1")
	title := "Le dernier signal — 夜"
	current, _ = answerInterview(t, current, "title", title)
	caller := filepath.Join(root, "notes")
	requireOK(t, os.Mkdir(caller, 0o755))
	t.Chdir(caller)
	before := snapshotTree(t, root)
	for _, tc := range []struct {
		expr string
		want any
	}{
		{"project.title", title},
		{"project.revision", current.Revision},
		{"None", nil},
		{"True", true},
		{"9007199254740993", int64(9007199254740993)},
		{`{"scene": project.scene("01").id, "count": len(project.scenes)}`, map[string]any{"scene": "01", "count": 1}},
		{`[c.id for c in project.scene("01").cues]`, []string{}},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			assertHostedValue(t, evalHosted(t, tc.expr), tc.want)
		})
	}
	assertTree(t, root, before)
}

func Test_CUE_070_QueriesFollowSceneOrderAndCurrentRecordingSelections(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	opening := readyScene(source)
	start := 0
	opening.Cues[0].StartMS = &start
	current = writeBookScene(t, current, "01", opening)
	current = writeBookScene(t, current, "z-retired", readyScene(source))
	current = writeBookScene(t, current, "z-lock", readyScene(source))
	current = writeBookScene(t, current, "a-ferry", readyScene(source))
	current = assertSceneWrite(t, current, runCommand(t, "retire", "scene:z-retired",
		"--base", current.Revision, "--reason", "Cut this scene from playback."))
	var sound, performance recordingView
	current, _ = importRecording(t, current,
		writeRecordingWAV(t, t.TempDir(), "reading.wav", 5100), "01", "performance", "opening:reading")
	current, sound = importRecording(t, current,
		writeRecordingWAV(t, t.TempDir(), "chime.wav", -3900), "01", "chime", "opening:chime")
	current, performance = importRecording(t, current,
		writeRecordingWAV(t, t.TempDir(), "alternate.wav", -7000), "01", "performance", "opening:alternate")
	call := func(args ...string) commandResult { return runRecordingCommand(t, args...) }
	current = assertSceneWrite(t, current, call(selectionArgs("01", performance.Ref, current.Revision, "Keep the clearer reply.")...))
	for _, target := range []string{"script:01", "voice:dispatcher", performance.Ref, sound.Ref, "scene:01"} {
		approveTarget(t, current, call, target)
	}
	before := snapshotTree(t, root)

	status := call("status")
	assertLedgerSuccess(t, status, current)
	var catalog struct{ Scenes []struct{ Ref string } }
	requireOK(t, json.Unmarshal(status.body, &catalog))
	var sceneIDs []string
	for _, scene := range catalog.Scenes {
		sceneIDs = append(sceneIDs, strings.TrimPrefix(scene.Ref, "scene:"))
	}
	assertHostedValue(t, evalHosted(t, "[s.id for s in project.scenes]"), sceneIDs)
	assertHostedValue(t, evalHosted(t, `project.scene("z-retired").id`), "z-retired")

	scene := showBookScene(t, current, "scene:01")
	cueRows := make([][]string, 0, len(scene.Cues))
	for _, cue := range scene.Cues {
		cueRows = append(cueRows, []string{cue.ID, cue.Kind})
	}
	assertHostedValue(t, evalHosted(t, `[[c.id, c.kind] for c in project.scene("01").cues]`), cueRows)
	assertHostedValue(t, evalHosted(t, `[[c.start_ms, c.duration_ms] for c in project.scene("01").cues if c.kind == "sfx"]`),
		[][]int{{*scene.Cues[0].StartMS, scene.Cues[0].DurationMS}})

	shownVoice := readVoiceSummary(t, call("show", "voice:dispatcher"), "voice:dispatcher")
	voice := evalHosted(t, `project.voice("dispatcher")`)
	var identity struct{ ID, Type, Revision string }
	requireOK(t, json.Unmarshal(voice, &identity))
	if identity.ID != "dispatcher" || strings.TrimSpace(identity.Type) == "" || identity.Revision != shownVoice.VoiceRevision {
		t.Errorf("voice summary must identify the same voice and card revision as show, got %s", voice)
	}

	check := call("check", "01")
	assertRecordingReport(t, current, "01", check, currentRecording("performance", performance), currentRecording("chime", sound))
	var selection struct{ Jobs []recordingCheckJob }
	requireOK(t, json.Unmarshal(check.body, &selection))
	var selectedIDs []string
	for _, job := range selection.Jobs {
		selectedIDs = append(selectedIDs, strings.TrimPrefix(job.Take, "take:"))
	}
	const selected = `[project.scene("01").take(job).id for job in ["performance", "chime"]]`
	const stale = `[s.id for s in project.scenes if s.stale]`
	assertHostedValue(t, evalHosted(t, selected), selectedIDs)
	assertHostedValue(t, evalHosted(t, stale), []string{})
	assertHostedValue(t, evalHosted(t, `project.scene("a-ferry").take("performance")`), nil)
	assertTree(t, root, before)

	opening.Cues[1].Text = "Can you hear the second signal?"
	current = writeBookScene(t, current, "01", opening, "--base", current.Revision)
	readApproval(t, current, call("status", "01"), "scene:01", "stale")
	before = snapshotTree(t, root)
	assertHostedValue(t, evalHosted(t, stale), []string{"01"})
	assertHostedValue(t, evalHosted(t, selected), selectedIDs)
	assertHostedValue(t, evalHosted(t, "project.revision"), current.Revision)
	assertHostedValue(t, evalHosted(t, `project.scene("01").id`), "01")
	assertHostedValue(t, evalHosted(t, `project.voice("dispatcher")`), voice)
	assertTree(t, root, before)
}

func Test_CUE_070_UnknownIDsIdentifyTheSubjectAndOfferRecovery(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	writeBookScene(t, current, "01", readyScene(source))
	before := snapshotTree(t, root)
	for _, tc := range []struct{ expr, code, subject, hint string }{
		{`project.scene("absent-scene")`, "SCENE_NOT_FOUND", "absent-scene", `(?i)\b(status|01)\b`},
		{`project.voice("absent-voice")`, "VOICE_NOT_FOUND", "absent-voice", `(?i)\b(status|dispatcher)\b`},
		{`project.scene("01").take("absent-job")`, "INVALID_RECORDING_JOB", "absent-job", `(?i)\b(check|performance|chime)\b`},
	} {
		t.Run(tc.subject, func(t *testing.T) {
			result := hostedCommand(t, "", "eval", tc.expr)
			assertPlaybackFailure(t, result, tc.code, tc.hint)
			assertSceneErrorSubject(t, result, tc.subject)
		})
	}
	assertTree(t, root, before)
}

func Test_CUE_071_RunUsesCallerAndProjectIndependently(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	closing := readyScene(source)
	closing.Title = "The lantern goes out"
	current = writeBookScene(t, current, "z-closing", closing)
	caller := filepath.Join(root, "notes")
	requireOK(t, os.Mkdir(caller, 0o755))
	other := filepath.Join(filepath.Dir(root), "other")
	otherID := initProject(t, other)
	t.Chdir(other)
	const otherTitle = "A different show"
	answerInterview(t, otherID, "title", otherTitle)
	t.Chdir(caller)

	const script = `def scene_ids(scenes):
    ids = []
    for scene in scenes:
        ids.append(scene.id)
    return [item for item in ids if item != "unused"]

private = "Unrequested script value"
report(project.title)
report(scene_ids(project.scenes))
report(project.scenes, fields=["title", "id"])
`
	const relative = "../../other/inspect.star"
	// This path resolves from the caller into another valid production.
	writeStory(t, relative, script)
	writeStory(t, "-", "Invalid competing file for stdin. !")
	// The same relative path from the explicit project resolves to different bytes.
	explicitRoot := filepath.Join(other, "explicit", "production")
	explicit := []string{"--project", explicitRoot}
	explicitID := initProject(t, explicitRoot)
	decoyDir := filepath.Join(other, "other")
	requireOK(t, os.Mkdir(decoyDir, 0o755))
	writeStory(t, filepath.Join(decoyDir, "inspect.star"), "Invalid competing script. !")
	t.Chdir(explicitRoot)
	const explicitTitle = "The breakwater"
	explicitID, _ = answerInterview(t, explicitID, "title", explicitTitle)
	t.Chdir(caller)
	parent := filepath.Dir(root)
	before := snapshotTree(t, parent)

	for _, tc := range []struct {
		name  string
		scope []string
		id    projectIdentity
		title string
		ids   []string
		rows  [][]string
	}{
		{"discover from caller", nil, current, interviewValues("integrated-scene@1")["title"],
			[]string{"01", "z-closing"}, [][]string{{"", "01"}, {closing.Title, "z-closing"}}},
		{"explicit override", explicit, explicitID, explicitTitle, []string{}, [][]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, input := range []struct{ path, stdin string }{
				{relative, "Invalid competing stdin. !"},
				{"-", script},
			} {
				args := append(slices.Clone(tc.scope), "run", input.path)
				result := hostedCommand(t, input.stdin, args...)
				assertLedgerSuccess(t, result, tc.id)
				var receipt struct {
					Mode    string
					Reports []json.RawMessage
				}
				requireOK(t, json.Unmarshal(result.body, &receipt))
				if receipt.Mode != "preview" || len(receipt.Reports) != 3 {
					t.Fatalf("want preview metadata and only three explicit reports, got %s", result.body)
				}
				assertHostedValue(t, receipt.Reports[0], tc.title)
				assertHostedValue(t, receipt.Reports[1], tc.ids)
				var table struct {
					Fields []string
					Rows   [][]string
				}
				requireOK(t, json.Unmarshal(receipt.Reports[2], &table))
				if !slices.Equal(table.Fields, []string{"title", "id"}) || table.Rows == nil ||
					!reflect.DeepEqual(table.Rows, tc.rows) {
					t.Errorf("field projection must return values in requested column and active scene order, got %s", receipt.Reports[2])
				}
				for _, hidden := range []string{"Unrequested script value", firstSourceText, closing.Cues[1].Text, otherTitle} {
					if bytes.Contains(result.body, []byte(hidden)) {
						t.Errorf("run exposed an unrequested value %q in %s", hidden, result.body)
					}
				}
			}
		})
	}
	assertTree(t, parent, before)
}

func Test_CUE_071_RunDoesNotResolveFromTheScriptOrReturnImplicitReports(t *testing.T) {
	root, current, _ := sceneBookProject(t, "integrated-scene@1")
	path := filepath.Join(root, "unreported.star")
	writeStory(t, path, "title = project.title\n[scene.id for scene in project.scenes]\n")
	caller := t.TempDir()
	t.Chdir(caller)
	assertNoProject(t, "run", path)

	result := hostedCommand(t, "", "--project", root, "run", path)
	assertLedgerSuccess(t, result, current)
	var receipt struct{ Reports *[]json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if receipt.Reports == nil || len(*receipt.Reports) != 0 {
		t.Errorf("run without report calls must return an empty reports array, got %s", result.body)
	}
}

func Test_CUE_071_LateScriptFailureLocatesOperationAndDiscardsReports(t *testing.T) {
	root, current, _ := sceneBookProject(t, "integrated-scene@1")
	const script = `def inspect():
    return project.scene("missing-scene")

report("A report staged before the error")
inspect()
`
	caller := t.TempDir()
	t.Chdir(caller)
	const file = "broken read.star"
	writeStory(t, file, script)
	beforeProject, beforeCaller := snapshotTree(t, root), snapshotTree(t, caller)
	for _, input := range []struct{ file, stdin string }{{file, ""}, {"-", script}} {
		result := hostedCommand(t, input.stdin, "--project", root, "run", input.file)
		assertPlaybackFailure(t, result, "SCENE_NOT_FOUND")
		assertSceneErrorSubject(t, result, "missing-scene")
		var receipt struct {
			Error struct {
				Line      int
				Operation string
			}
			Reports []json.RawMessage
		}
		requireOK(t, json.Unmarshal(result.body, &receipt))
		if receipt.Error.Line != 2 || receipt.Error.Operation != "project.scene" {
			t.Errorf("failure must locate the lookup in the function at line 2, got %s", result.body)
		}
		if len(receipt.Reports) != 0 || bytes.Contains(result.body, []byte("A report staged before the error")) {
			t.Errorf("failed script published its earlier report, got %s", result.body)
		}
		assertTree(t, root, beforeProject)
		assertTree(t, caller, beforeCaller)
	}
	assertLedgerSuccess(t, runRecordingCommand(t, "--project", root, "status"), current)
}

func Test_CUE_072_APIListsFamiliesAndDocumentsRunnableOperations(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	caller := t.TempDir()
	t.Chdir(caller)
	noProject := hostedCommand(t, "", "api")
	assertHostedFamilies(t, noProject)
	noProjectTake := hostedCommand(t, "", "api", "Scene.take")
	take := findHostedSymbol(t, readHostedAPI(t, noProjectTake), "Scene.take")

	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	writeStory(t, "Scene.take", "Invalid competing file for API topic lookup. !")
	before := snapshotTree(t, caller)
	topics := []struct {
		name    string
		symbols []string
	}{
		{"project", []string{"project.title", "project.revision", "project.scenes", "project.scene", "project.voice"}},
		{"Scene", []string{"Scene.id", "Scene.cues", "Scene.stale", "Scene.take"}},
		{"Cue", []string{"Cue.id", "Cue.kind", "Cue.start_ms", "Cue.duration_ms"}},
		{"Voice", []string{"Voice.id"}},
		{"Take", []string{"Take.id"}},
		{"report", []string{"report"}},
	}
	assertEquivalentWorkflowResults(t, noProject, hostedCommand(t, "", "api"))
	for _, topic := range topics {
		t.Run(topic.name, func(t *testing.T) {
			view := readHostedAPI(t, hostedCommand(t, "Invalid competing stdin. !", "api", topic.name))
			for _, name := range topic.symbols {
				findHostedSymbol(t, view, name)
			}
		})
	}
	assertEquivalentWorkflowResults(t, noProjectTake, hostedCommand(t, "", "api", "Scene.take"))
	if !strings.Contains(take.Signature, "job") || !strings.Contains(take.Returns, "Take") || !slices.Contains(take.Modes, "eval") {
		t.Errorf("Scene.take must describe its job argument, Take return, and eval mode, got %+v", take)
	}
	for _, name := range []string{"Cue.start_ms", "Cue.duration_ms"} {
		timing := findHostedSymbol(t, readHostedAPI(t, hostedCommand(t, "", "api", name)), name)
		if !regexp.MustCompile(`(?i)\b(ms|milliseconds?)\b`).MatchString(timing.Units) {
			t.Errorf("%s must identify its millisecond units, got %+v", name, timing)
		}
	}
	report := findHostedSymbol(t, readHostedAPI(t, hostedCommand(t, "", "api", "report")), "report")
	if !strings.Contains(report.Signature, "value") || !strings.Contains(report.Signature, "fields") ||
		!slices.Contains(report.Modes, "run") || slices.Contains(report.Modes, "eval") {
		t.Errorf("report must document its value, field projection, and run availability, got %+v", report)
	}

	unknown := hostedCommand(t, "", "api", "Scene.tkae")
	assertPlaybackFailure(t, unknown, "API_SYMBOL_NOT_FOUND", `\bScene\.take\b`)
	assertSceneErrorSubject(t, unknown, "Scene.tkae")
	assertTree(t, caller, before)

	t.Chdir(root)
	projectBefore := snapshotTree(t, root)
	title := findHostedSymbol(t, readHostedAPI(t, hostedCommand(t, "", "api", "project.title")), "project.title")
	for _, symbol := range []hostedAPISymbol{title, take, report} {
		for _, example := range symbol.Examples {
			status, stdout := invokeHosted(t, example.Stdin, example.Args...)
			if status != 0 || !json.Valid(stdout) {
				t.Errorf("%s example %q must run as documented, got status %d and %s", symbol.Name, example.Args, status, stdout)
			}
		}
	}
	assertLedgerSuccess(t, runRecordingCommand(t, "status"), current)
	assertTree(t, root, projectBefore)
}

func Test_CUE_072_HostedCommandHelpBypassesBrokenProject(t *testing.T) {
	t.Chdir(t.TempDir())
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, ".")
	for _, tc := range []struct{ command, shape string }{
		{"eval", `\beval\s+<?EXPR\b`},
		{"run", `\brun\s+<?FILE(?:\.star)?>?\s*\|\s*-`},
		{"api", `\bapi\s+\[<?TOPIC\b`},
	} {
		t.Run(tc.command, func(t *testing.T) {
			help := hostedCommand(t, "", "help", tc.command)
			if help.status != 0 {
				t.Fatalf("help %s must work inside a broken project, got %s", tc.command, help.body)
			}
			assertEquivalentWorkflowResults(t, help, hostedCommand(t, "", tc.command, "--help"))
			assertWorkflowGuidance(t, help.body, tc.shape)
			assertWorkflowGuidance(t, hostedCommand(t, "", "help").body, tc.shape)
		})
	}
	assertTree(t, ".", before)
}

type hostedAPISymbol struct {
	Name, Signature, Returns, Units string
	Modes                           []string
	Examples                        []struct {
		Args  []string
		Stdin string
	}
}

func assertHostedFamilies(t *testing.T, result commandResult) {
	t.Helper()
	if result.status != 0 {
		t.Fatalf("API catalog must work without a project, got %s", result.body)
	}
	var catalog struct{ Families []string }
	requireOK(t, json.Unmarshal(result.body, &catalog))
	for _, name := range []string{"project", "Scene", "Cue", "Voice", "Take", "report"} {
		if !slices.Contains(catalog.Families, name) {
			t.Errorf("API catalog omitted %q from %q", name, catalog.Families)
		}
	}
}

func readHostedAPI(t *testing.T, result commandResult) []hostedAPISymbol {
	t.Helper()
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("API topic lookup failed with status %d and %s", result.status, result.body)
	}
	var topic struct{ Symbols []hostedAPISymbol }
	requireOK(t, json.Unmarshal(result.body, &topic))
	if len(topic.Symbols) == 0 {
		t.Fatalf("API topic needs symbol descriptions, got %s", result.body)
	}
	return topic.Symbols
}

func findHostedSymbol(t *testing.T, symbols []hostedAPISymbol, name string) hostedAPISymbol {
	t.Helper()
	for _, symbol := range symbols {
		if symbol.Name == name {
			if strings.TrimSpace(symbol.Signature) == "" || strings.TrimSpace(symbol.Returns) == "" ||
				len(symbol.Modes) == 0 || len(symbol.Examples) == 0 {
				t.Errorf("symbol needs a signature, return type, modes and runnable examples, got %+v", symbol)
			}
			for _, example := range symbol.Examples {
				if len(example.Args) == 0 || !slices.Contains(symbol.Modes, example.Args[0]) {
					t.Errorf("%s example needs arguments for a documented mode, got %q", name, example.Args)
				}
			}
			return symbol
		}
	}
	t.Fatalf("API topic omitted %s from %+v", name, symbols)
	return hostedAPISymbol{}
}

func evalHosted(t *testing.T, expr string) json.RawMessage {
	t.Helper()
	status, stdout := invokeHosted(t, "", "eval", expr)
	if status != 0 {
		t.Fatalf("eval %q failed with status %d and %s", expr, status, stdout)
	}
	return stdout
}

func assertHostedValue(t *testing.T, raw json.RawMessage, want any) {
	t.Helper()
	wantJSON, err := json.Marshal(want)
	requireOK(t, err)
	decode := func(body []byte) any {
		t.Helper()
		if !json.Valid(body) {
			t.Fatalf("expected exactly one JSON value, got %q", body)
		}
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		var value any
		requireOK(t, decoder.Decode(&value))
		return value
	}
	if !reflect.DeepEqual(decode(raw), decode(wantJSON)) {
		t.Errorf("JSON value = %s, want %s", raw, wantJSON)
	}
}

func hostedCommand(t *testing.T, stdin string, args ...string) commandResult {
	t.Helper()
	status, stdout := invokeHosted(t, stdin, args...)
	return decodePlaybackResult(t, status, stdout, nil)
}

func invokeHosted(t *testing.T, stdin string, args ...string) (int, []byte) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	status := cue.RunWith(args, strings.NewReader(stdin), &stdout, &stderr,
		func(string) string { return "" }, func() time.Time { return time.UnixMilli(1900000000000) }, recordingOfflineTransport{t})
	if !json.Valid(stdout.Bytes()) {
		t.Fatalf("cue %q must emit one JSON value, got status %d, stdout %q and stderr %q", args, status, stdout.String(), stderr.String())
	}
	return status, stdout.Bytes()
}
