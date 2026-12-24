package evals_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type glossaryLine struct {
	Scene string `json:"scene"`
	Cue   string `json:"cue"`
	Voice string `json:"voice"`
}

type glossaryMatch struct {
	glossaryLine
	Text   string `json:"text"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type glossaryChange struct {
	glossaryLine
	Before string `json:"before"`
	After  string `json:"after"`
}

type glossaryPreview struct {
	Changes []glossaryChange `json:"changes"`
	Blocked []struct {
		glossaryLine
		Reason string `json:"reason"`
	} `json:"blocked"`
}

func Test_CUE_044_InventoryAndExactLookupAcrossScenes(t *testing.T) {
	root, current, source := glossaryProject(t)
	const first = "Meet me sous la voûte, just past the arch."
	const second = "Wait sous la voûte until the tide turns."
	opening := dialogueScene(source,
		spokenCue("welcome", "dispatcher", "Mira Vell lives in Port Serein."),
		spokenCue("z-meeting", "pilot", first),
		spokenCue("a-followup", "dispatcher", "Then go sous la voûte again."),
		spokenCue("mist", "pilot", "They call this mist brumëling."),
	)
	opening.Cues = slices.Insert(opening.Cues, 2, sceneCue{ID: "hold", Kind: "pause", Description: "Wait for a reply", DurationMS: 300})
	closing := dialogueScene(source,
		spokenCue("parcel", "pilot", "Bring the Glass Almanac."),
		spokenCue("meeting", "dispatcher", second),
		spokenCue("return", "pilot", "Keep it dry. The brumëlinghood has started."),
	)
	current = writeBookScene(t, current, "z-opening", opening)
	current = writeBookScene(t, current, "a-closing", closing)
	current = writeBookScene(t, current, "outtake", dialogueScene(source,
		spokenCue("deleted", "pilot", "Mira Vell waits sous la voûte.")))
	current = assertSceneWrite(t, current, runCommand(t, "retire", "scene:outtake", "--base", current.Revision,
		"--reason", "Keep this exchange out of the production."))

	caller := t.TempDir()
	t.Chdir(caller)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	call := func(args ...string) commandResult {
		return runRecordingCommand(t, append([]string{"--project", root, "terms"}, args...)...)
	}
	beforeProject, beforeCaller := snapshotTree(t, root), snapshotTree(t, caller)
	assertFailure(t, "INVALID_PROJECT", "terms")
	inventory := call()
	assertInterviewSuccess(t, inventory, current.Project)
	assertProjectResult(t, inventory, current)
	var view struct {
		Suggestions []struct{ Term string } `json:"suggestions"`
	}
	requireOK(t, json.Unmarshal(inventory.body, &view))
	var terms []string
	for _, candidate := range view.Suggestions {
		terms = append(terms, candidate.Term)
	}
	last := -1
	for _, term := range []string{"Mira Vell", "Port Serein", "brumëling", "Glass Almanac"} {
		index := slices.Index(terms, term)
		if index <= last {
			t.Errorf("expected suggestion %q in first-appearance order, got %q", term, terms)
		} else {
			last = index
		}
	}

	for _, tc := range []struct {
		query string
		want  []glossaryMatch
	}{
		{"sous la voûte", []glossaryMatch{
			{glossaryLine{"scene:z-opening", "z-meeting", "pilot"}, first, "Mira Vell lives in Port Serein.", "Then go sous la voûte again."},
			{glossaryLine{"scene:z-opening", "a-followup", "dispatcher"}, "Then go sous la voûte again.", first, "They call this mist brumëling."},
			{glossaryLine{"scene:a-closing", "meeting", "dispatcher"}, second, "Bring the Glass Almanac.", "Keep it dry. The brumëlinghood has started."},
		}},
		{"brumëling", []glossaryMatch{
			{glossaryLine{"scene:z-opening", "mist", "pilot"}, "They call this mist brumëling.", "Then go sous la voûte again.", ""},
		}},
		{"tide turns", []glossaryMatch{
			{glossaryLine{"scene:a-closing", "meeting", "dispatcher"}, second, "Bring the Glass Almanac.", "Keep it dry. The brumëlinghood has started."},
		}},
		{"voût", nil},
	} {
		t.Run(tc.query, func(t *testing.T) {
			result := call("--find", tc.query)
			assertProjectResult(t, result, current)
			var view struct{ Matches []glossaryMatch }
			requireOK(t, json.Unmarshal(result.body, &view))
			if !slices.Equal(view.Matches, tc.want) {
				t.Errorf("lookup %q returned %+v, want %+v", tc.query, view.Matches, tc.want)
			}
		})
	}
	assertTree(t, root, beforeProject)
	assertTree(t, caller, beforeCaller)
}

func Test_CUE_044_TermsHelpBypassesBrokenProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	topic := runCommand(t, "help", "terms")
	if topic.status != 0 {
		t.Fatalf("expected terms help from inside a broken project, got %s", topic.body)
	}
	assertEquivalentWorkflowResults(t, topic, runCommand(t, "terms", "--help"))
	for _, result := range []commandResult{topic, runCommand(t, "help")} {
		for _, form := range []string{
			`\bterms\s+\[?--find\s+<?TEXT\b`, `\bterms\s+--set\s+<?TERM>?\s+<?READING\b`,
			`--remove\s+<?TERM\b`, `--apply\s+--base\s+<?REV\b`,
		} {
			assertWorkflowGuidance(t, result.body, form)
		}
	}
	assertTree(t, root, before)
}

func Test_CUE_045_SetAndRemovePreviewThenPersistSpokenReadings(t *testing.T) {
	root, current, source := glossaryProject(t)
	const original = "“silver reed,” silver; Silver reed? silvery, mésilver, silverβ, silver\u0301."
	const shortOnly = "“SIL-ver reed,” SIL-ver; Silver reed? silvery, mésilver, silverβ, silver\u0301."
	const both = "“SILL vuh REED,” SIL-ver; Silver reed? silvery, mésilver, silverβ, silver\u0301."
	const revised = "“SILL-vuh REED,” SIL-ver; Silver reed? silvery, mésilver, silverβ, silver\u0301."
	opening := dialogueScene(source, spokenCue("signal", "dispatcher", original))
	opening.Notes = "Listen for silver reed."
	opening.Turns[0].Delivery = "Stress silver reed."
	opening.Cues = append(opening.Cues, sceneCue{ID: "rustle", Kind: "sfx", Description: "Rustle a silver reed.", DurationMS: 500})
	closing := dialogueScene(source, spokenCue("repeat", "pilot", "Say 'silver reed', then stop."))
	current = writeBookScene(t, current, "z-opening", opening)
	current = writeBookScene(t, current, "a-closing", closing)
	first := glossaryLine{"scene:z-opening", "signal", "dispatcher"}
	second := glossaryLine{"scene:a-closing", "repeat", "pilot"}
	short := glossaryReading{"silver", "SIL-ver"}
	long := glossaryReading{"silver reed", "SILL vuh REED"}
	updated := glossaryReading{long.Term, "SILL-vuh REED"}
	for _, operation := range []struct {
		args    []string
		changes []glossaryChange
		entries []glossaryReading
	}{
		{[]string{"--set", short.Term, short.Reading}, []glossaryChange{
			{first, original, shortOnly}, {second, "Say 'silver reed', then stop.", "Say 'SIL-ver reed', then stop."},
		}, []glossaryReading{short}},
		{[]string{"--set", long.Term, long.Reading}, []glossaryChange{
			{first, shortOnly, both}, {second, "Say 'SIL-ver reed', then stop.", "Say 'SILL vuh REED', then stop."},
		}, []glossaryReading{short, long}},
		{[]string{"--set", updated.Term, updated.Reading}, []glossaryChange{
			{first, both, revised}, {second, "Say 'SILL vuh REED', then stop.", "Say 'SILL-vuh REED', then stop."},
		}, []glossaryReading{short, updated}},
		{[]string{"--remove", long.Term}, []glossaryChange{
			{first, revised, shortOnly}, {second, "Say 'SILL-vuh REED', then stop.", "Say 'SIL-ver reed', then stop."},
		}, []glossaryReading{short}},
		{[]string{"--remove", short.Term}, []glossaryChange{
			{first, shortOnly, original}, {second, "Say 'SIL-ver reed', then stop.", "Say 'silver reed', then stop."},
		}, nil},
	} {
		args := append([]string{"--project", root, "terms"}, operation.args...)
		before := snapshotTree(t, root)
		preview := runRecordingCommand(t, args...)
		assertInterviewSuccess(t, preview, current.Project)
		assertProjectResult(t, preview, current)
		view := readGlossaryPreview(t, preview)
		if !slices.Equal(view.Changes, operation.changes) || len(view.Blocked) != 0 {
			t.Errorf("%q preview returned %+v, want only %+v", operation.args, view, operation.changes)
		}
		assertTree(t, root, before)
		current = assertSceneWrite(t, current, runRecordingCommand(t, append(args, "--apply", "--base", preview.Revision)...))

		// Read the persisted glossary in a fresh process from outside the project.
		reopen := voiceSampleReopen(t, t.TempDir())
		for _, id := range []string{"z-opening", "a-closing"} {
			assertGlossaryReadings(t, current, reopen("--project", root, "context", id), operation.entries...)
		}
		assertBookDocument(t, current, first.Scene, opening)
		assertBookDocument(t, current, second.Scene, closing)
	}
}

func Test_CUE_045_RejectsMarkupAndMissingOrStaleBases(t *testing.T) {
	root, current, source := glossaryProject(t)
	doc := dialogueScene(source, spokenCue("read", "dispatcher", "Check the harbor lantern."))
	current = writeBookScene(t, current, "01", doc)
	reading := glossaryReading{"lantern", "LAN-tern"}
	current = assertSceneWrite(t, current, runCommand(t, "terms", "--set", reading.Term, reading.Reading, "--apply", "--base", current.Revision))
	stale := current.Revision
	current, _ = answerInterview(t, current, "title", "The Night Crossing")
	before := snapshotTree(t, root)
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"invalid markup preview", []string{"--set", "harbor", "[whisper"}},
		{"invalid markup apply", []string{"--set", "harbor", "[whisper", "--apply", "--base", current.Revision}},
		{"set without base", []string{"--set", "harbor", "HAR-bor", "--apply"}},
		{"remove without base", []string{"--remove", reading.Term, "--apply"}},
		{"stale set", []string{"--set", "harbor", "HAR-bor", "--apply", "--base", stale}},
		{"stale removal", []string{"--remove", reading.Term, "--apply", "--base", stale}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runCommand(t, append([]string{"terms"}, tc.args...)...)
			assertInterviewRejection(t, result)
			if (strings.Contains(tc.name, "markup") || strings.HasPrefix(tc.name, "stale")) && result.Error.Code == "USAGE" {
				t.Errorf("expected a reading diagnostic for valid arguments, got %s", result.body)
			}
			assertTree(t, root, before)
			assertGlossaryReadings(t, current, runCommand(t, "context", "01"), reading)
			assertBookDocument(t, current, "scene:01", doc)
		})
	}
}

func Test_CUE_045_BlockedLinePreventsApplyingAnOtherwiseValidBatch(t *testing.T) {
	root, current, source := glossaryProject(t)
	const term, reading = "glass key", "GLASS kee"
	const valid = "[whisper] Bring the glass key."
	current = writeBookScene(t, current, "01", dialogueScene(source, spokenCue("clear", "dispatcher", valid)))
	const split = "Bring the glass [whisper] key."
	current = writeBookScene(t, current, "split", dialogueScene(source, spokenCue("blocked", "pilot", split)))
	before := snapshotTree(t, root)
	args := []string{"terms", "--set", term, reading}
	preview := runCommand(t, args...)
	assertInterviewSuccess(t, preview, current.Project)
	assertProjectResult(t, preview, current)
	view := readGlossaryPreview(t, preview)
	want := glossaryChange{glossaryLine{"scene:01", "clear", "dispatcher"}, valid, "[whisper] Bring the GLASS kee."}
	if !slices.Equal(view.Changes, []glossaryChange{want}) {
		t.Errorf("preview must show the eligible line with its adjacent markup intact, got %s", preview.body)
	}
	assertTree(t, root, before)
	applied := runCommand(t, append(args, "--apply", "--base", preview.Revision)...)
	assertInterviewRejection(t, applied)
	if applied.Error.Code == "USAGE" {
		t.Errorf("expected a substitution conflict diagnostic, got %s", applied.body)
	}
	blocked := glossaryLine{"scene:split", "blocked", "pilot"}
	for _, result := range []commandResult{preview, applied} {
		view := readGlossaryPreview(t, result)
		if len(view.Blocked) != 1 || view.Blocked[0].glossaryLine != blocked || strings.TrimSpace(view.Blocked[0].Reason) == "" {
			t.Errorf("expected the blocked scene, cue, speaker and reason, got %s", result.body)
		}
	}
	assertTree(t, root, before)
	assertGlossaryReadings(t, current, runCommand(t, "context", "01"))
	assertGlossaryReadings(t, current, runCommand(t, "context", "split"))
}

type glossaryReading struct{ Term, Reading string }

func glossaryProject(t *testing.T) (string, projectIdentity, string) {
	t.Helper()
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	pilot := voiceCard{Name: "Ferry Pilot", Direction: "Speak clearly over the waves."}
	path := filepath.Join(t.TempDir(), "pilot.json")
	writeVoiceCard(t, path, pilot)
	current, _ = importVoice(t, current, path, "pilot", pilot)
	return root, current, source
}

func readGlossaryPreview(t *testing.T, result commandResult) glossaryPreview {
	t.Helper()
	var view glossaryPreview
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func assertGlossaryReadings(t *testing.T, current projectIdentity, result commandResult, want ...glossaryReading) {
	t.Helper()
	assertProjectResult(t, result, current)
	var view struct{ Pronunciations []glossaryReading }
	requireOK(t, json.Unmarshal(result.body, &view))
	if len(view.Pronunciations) != len(want) {
		t.Errorf("context pronunciations = %+v, want %+v", view.Pronunciations, want)
		return
	}
	for _, entry := range want {
		if !slices.Contains(view.Pronunciations, entry) {
			t.Errorf("context pronunciation %+v is absent from %+v", entry, view.Pronunciations)
		}
	}
}
