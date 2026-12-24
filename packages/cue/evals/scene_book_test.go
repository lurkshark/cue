package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func Test_CUE_012_SceneImportsPreservePlaybackOrderAndDocument(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	const draftID = "z-draft"
	const draftRef = "scene:" + draftID
	current = assertSceneWrite(t, current, runCommand(t, "add-scene", draftID, source))
	if draft := showBookScene(t, current, draftRef).sceneDocument; !draft.Draft || draft.Source != source {
		t.Fatalf("expected a draft of %s, got %+v", source, draft)
	}
	for _, args := range [][]string{
		{"add-scene", draftID, source},
		{"add-scene", "missing-source", "source:missing"},
	} {
		assertSceneRejection(t, runCommand(t, args...), "")
	}
	assertSceneOrder(t, current, []string{"scene:01", draftRef}, nil)

	original := readyScene(source)
	current = writeBookScene(t, current, "01", original)
	inserted := readyScene(source)
	inserted.Title = "Last Light"
	current = writeBookScene(t, current, "a-ending", inserted)
	order := []string{"scene:01", draftRef, "scene:a-ending"}
	assertSceneOrder(t, current, order, nil)

	draft := sceneDocument{Title: "The crossing", Source: source, Draft: true, Notes: "Keep the waiting silence"}
	current = writeBookScene(t, current, draftID, draft)
	assertBookDocument(t, current, draftRef, draft)

	edited := readyScene(source)
	edited.Title = draft.Title
	edited.Notes = draft.Notes
	edited.Cues[1].Text = "Māra, the west light is out.\r\nCan you hear me?"
	edited.Turns[0].Delivery = "With a pause after Māra"
	oldBase := current.Revision
	current = assertSceneWrite(t, current, runCommand(t, "add-scene", "m-spare", source))
	order = append(order, "scene:m-spare")
	file := sceneInput(t, edited)
	for _, tc := range []struct {
		base []string
		code string
	}{
		{nil, ""},
		{[]string{"--base", oldBase}, "STALE_SCENE_BASE"},
	} {
		args := append([]string{"import", "scene", file, "--id", draftID}, tc.base...)
		assertSceneRejection(t, runCommand(t, args...), tc.code)
		assertSceneOrder(t, current, order, nil)
		assertBookDocument(t, current, draftRef, draft)
	}

	scope := []string{"--project", root}
	name := filepath.Base(file)
	writeStory(t, filepath.Join(root, name), "{invalid competing input")
	t.Chdir(filepath.Dir(file))
	current = assertSceneWrite(t, current, runCommand(t,
		append(scope, "import", "scene", name, "--id", draftID, "--base", current.Revision)...))
	requireOK(t, os.Remove(file))
	t.Chdir(filepath.Dir(root))
	assertSceneOrder(t, current, order, nil, scope...)
	assertBookDocument(t, current, draftRef, edited, scope...)
	assertBookDocument(t, current, "scene:01", original, scope...)
	assertBookDocument(t, current, "scene:a-ending", inserted, scope...)
}

func Test_CUE_013_ReadySceneRequiresResolvedDialogueAndDirection(t *testing.T) {
	_, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "incomplete", sceneDocument{
		Title: "The relay", Source: source, Draft: true,
		Cues: []sceneCue{{ID: "answer", Kind: "dialogue", Voice: "dispatcher"}},
	})
	if !showBookScene(t, current, "scene:incomplete").Draft {
		t.Fatal("incomplete imported scene must be marked as a draft")
	}

	for _, tc := range []struct {
		name, subject string
		edit          func(*sceneDocument)
	}{
		{"missing title", "", func(s *sceneDocument) { s.Title = "" }},
		{"missing source", "", func(s *sceneDocument) { s.Source = "" }},
		{"unknown source", "", func(s *sceneDocument) { s.Source = "source:unimported" }},
		{"missing beat", "", func(s *sceneDocument) { s.Beat = "" }},
		{"no dialogue", "", func(s *sceneDocument) { s.Cues, s.Turns = s.Cues[:1], nil }},
		{"missing voice", "", func(s *sceneDocument) { s.Cues[1].Voice = "" }},
		{"unresolved voice", "outsider", func(s *sceneDocument) { s.Cues[1].Voice = "outsider" }},
		{"missing canonical text", "", func(s *sceneDocument) { s.Cues[1].Text = " \t" }},
		{"duplicate cue ID", "answer", func(s *sceneDocument) {
			s.Cues = append(s.Cues, sceneCue{ID: "answer", Kind: "pause", Description: "Wait", DurationMS: 50})
		}},
		{"duplicate turn", "answer", func(s *sceneDocument) { s.Turns = append(s.Turns, s.Turns[0]) }},
		{"unknown turn cue", "unwritten-line", func(s *sceneDocument) {
			s.Turns = append(s.Turns, sceneTurn{Cue: "unwritten-line", Delivery: "Urgently"})
		}},
		{"turn for sound cue", "chime", func(s *sceneDocument) {
			s.Turns = append(s.Turns, sceneTurn{Cue: "chime", Delivery: "Quietly"})
		}},
		{"missing turn", "answer", func(s *sceneDocument) { s.Turns = nil }},
		{"missing delivery", "answer", func(s *sceneDocument) { s.Turns[0].Delivery = "" }},
		{"blank delivery", "answer", func(s *sceneDocument) { s.Turns[0].Delivery = " \t" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := readyScene(source)
			tc.edit(&doc)
			result := runCommand(t, "import", "scene", sceneInput(t, doc), "--id", "reject")
			assertSceneRejection(t, result, "")
			if tc.subject != "" {
				assertSceneErrorSubject(t, result, tc.subject)
			}
			assertSceneOrder(t, current, []string{"scene:01", "scene:incomplete"}, nil)
		})
	}

	doc := readyScene(source)
	doc.Cues = append(doc.Cues, sceneCue{ID: "confirm", Kind: "dialogue", Voice: "dispatcher", Text: "Message received."})
	doc.Turns = append(doc.Turns, sceneTurn{Cue: "confirm", Delivery: "Over a breath"})
	current = writeBookScene(t, current, "01", doc)
	assertBookDocument(t, current, "scene:01", doc)
}

func Test_CUE_014_ContextUsesCitedSourceCastAndStrategy(t *testing.T) {
	for _, tc := range []struct {
		strategy, guidance string
	}{
		{"integrated-scene@1", `(?i)\b(whole|full|complete|single)\b[^.!?]*\b(scene|performance|recording|track)\b|\b(scene|performance|recording|track)\b[^.!?]*\b(at once|as a whole|together)\b`},
		{"layered-scene@1", `(?i)\b(separat\w*|independent\w*|individual\w*)\b[^.!?]*\b(dialogue|effects?|ambience|sound|layers?|tracks?|mix\w*|edit\w*)\b|\b(dialogue|effects?|ambience|sound|layers?|tracks?|mix\w*|edit\w*)\b[^.!?]*\b(separat\w*|independent\w*|individual\w*)\b`},
	} {
		t.Run(tc.strategy, func(t *testing.T) {
			root, current, firstSource := sceneBookProject(t, tc.strategy)
			const citedText = "The sluice gate rose at daybreak.\r\nThe river carried blue paper lanterns."
			input := filepath.Join(t.TempDir(), "sluice.txt")
			writeStory(t, input, citedText)
			cited := importStory(t, current, input, "sluice")
			requireOK(t, os.Remove(input))

			otherCard := voiceCard{Name: "Lock Keeper", Direction: "Speak as if alone in the wheelhouse."}
			otherFile := filepath.Join(t.TempDir(), "keeper.json")
			writeVoiceCard(t, otherFile, otherCard)
			current, other := importVoice(t, cited.projectIdentity, otherFile, "lock-keeper", otherCard)
			unrelated := readyScene(firstSource)
			unrelated.Cues[1].Voice = "lock-keeper"
			unrelated.Cues[1].Text = "Inspect the wheelhouse latch."

			zero, offset := 0, 425
			scene := readyScene(cited.Ref)
			scene.Beat = "The dispatcher mistakes a lantern for a distress signal"
			scene.Notes = "Fade under the last syllable"
			scene.Cues[0].StartMS = &offset
			scene.Cues = append(scene.Cues,
				sceneCue{ID: "hold", Kind: "pause", Description: "Wait a breath", DurationMS: 275},
				sceneCue{ID: "water", Kind: "ambience", Description: "Water slaps the gate", DurationMS: 2400, StartMS: &zero},
				sceneCue{ID: "radio", Kind: "music", Description: "One muted chord", DurationMS: 900},
			)
			current = writeBookScene(t, current, "sluice", scene)
			current = writeBookScene(t, current, "01", unrelated)
			t.Chdir(filepath.Dir(root))
			scope := []string{"--project", root}
			assertBookDocument(t, current, "scene:sluice", scene, scope...)
			assertSceneContext(t, current, runCommand(t, append(scope, "context", "sluice")...),
				scene, citedText, firstSourceText, other, tc.strategy, tc.guidance)

			t.Chdir(root)
			scene.Cues[0].DurationMS = 1250
			scene.Notes = "Hold the music through the cut"
			current = writeBookScene(t, current, "sluice", scene, "--base", current.Revision)
			assertBookDocument(t, current, "scene:01", unrelated)
			assertSceneContext(t, current, runCommand(t, "context", "sluice"),
				scene, citedText, firstSourceText, other, tc.strategy, tc.guidance)
		})
	}
}

func Test_CUE_014_ContextIncludesRecordedPronunciation(t *testing.T) {
	help := runCommand(t, "help", "terms")
	if help.status != 0 && help.Error.Code == "USAGE" {
		t.Skip("reading-glossary has not introduced cue terms yet")
	}
	if help.status != 0 {
		t.Fatalf("cue help terms failed: %s", help.body)
	}

	root, current, source := sceneBookProject(t, "integrated-scene@1")
	const term, reading = "Ternholm", "TERN-home"
	doc := readyScene(source)
	doc.Cues[1].Text = "Can you see the " + term + " light?"
	current = writeBookScene(t, current, "01", doc)

	before := runCommand(t, "context", "01")
	assertProjectResult(t, before, current)
	if hasGuidance(before.body, regexp.MustCompile(regexp.QuoteMeta(reading))) {
		t.Errorf("context already contains the unrecorded reading %q: %s", reading, before.body)
	}

	current = assertSceneWrite(t, current, runCommand(t,
		"terms", "--set", term, reading, "--apply", "--base", current.Revision))
	t.Chdir(filepath.Dir(root))
	scope := []string{"--project", root}
	result := runCommand(t, append(scope, "context", "01")...)
	assertProjectResult(t, result, current)
	type pronunciation struct{ Term, Reading string }
	var context struct {
		Pronunciations []pronunciation `json:"pronunciations"`
	}
	requireOK(t, json.Unmarshal(result.body, &context))
	if !slices.Contains(context.Pronunciations, pronunciation{Term: term, Reading: reading}) {
		t.Errorf("context must include the recorded pronunciation of %q as %q: %s", term, reading, result.body)
	}
	assertBookDocument(t, current, "scene:01", doc, scope...)
}

func Test_CUE_014_InvalidSoundTimingLeavesSceneIntact(t *testing.T) {
	_, current, source := sceneBookProject(t, "integrated-scene@1")
	original := readyScene(source)
	current = writeBookScene(t, current, "01", original)
	dialogue, err := json.Marshal(original.Cues[1])
	requireOK(t, err)
	for _, tc := range []struct {
		name, sound string
	}{
		{"blank description", `{"id":"chime","kind":"sfx","description":" \t","duration_ms":1100}`},
		{"missing duration", `{"id":"chime","kind":"sfx","description":"A falling chime"}`},
		{"zero duration", `{"id":"chime","kind":"sfx","description":"A falling chime","duration_ms":0}`},
		{"negative duration", `{"id":"chime","kind":"sfx","description":"A falling chime","duration_ms":-1}`},
		{"negative start", `{"id":"chime","kind":"sfx","description":"A falling chime","duration_ms":1100,"start_ms":-1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := struct {
				sceneDocument
				Cues []json.RawMessage `json:"cues"`
			}{original, []json.RawMessage{json.RawMessage(tc.sound), dialogue}}
			file := sceneInput(t, payload)
			assertSceneRejection(t, runCommand(t, "import", "scene", file, "--id", "01", "--base", current.Revision), "")
			assertBookDocument(t, current, "scene:01", original)
		})
	}
}

func Test_CUE_015_RetireAndRestoreMiddleScene(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	middle := readyScene(source)
	middle.Title = "Under the Lift Bridge"
	middle.Cues[1].Text = "The second lamp has gone dark."
	const id, ref = "z-middle", "scene:z-middle"
	current = writeBookScene(t, current, id, middle)
	staleBase := current.Revision
	current = writeBookScene(t, current, "a-last", readyScene(source))
	order := []string{"scene:01", ref, "scene:a-last"}
	const retireReason = "Cut this chapter from the rehearsal order."
	const restoreReason = "The producer wants the bridge exchange back."
	assertSceneOrder(t, current, order, nil)

	assertSceneRejection(t, runCommand(t, "retire", ref, "--base", staleBase, "--reason", retireReason), "STALE_SCENE_BASE")
	assertInterviewRejection(t, runCommand(t, "retire", ref, "--base", current.Revision, "--reason", " \t"))
	assertInterviewRejection(t, runCommand(t, "retire", ref, "--base", current.Revision))
	assertSceneOrder(t, current, order, nil)

	current = assertSceneWrite(t, current, runCommand(t, "retire", ref, "--base", current.Revision, "--reason", retireReason))
	retiredAt := current.Revision
	t.Chdir(filepath.Dir(root))
	scope := []string{"--project", root}
	active := []string{"scene:01", "scene:a-last"}
	assertSceneOrder(t, current, active, []string{ref}, scope...)
	assertBookDocument(t, current, ref, middle, scope...)
	assertSceneHistory(t, showBookScene(t, current, ref, scope...), sceneEvent{"retire", retiredAt, retireReason})
	assertNextScene(t, current, id, false, scope...)

	for _, args := range [][]string{
		{"retire", ref, "--base", current.Revision, "--reason", "Keep it out"},
		{"add-scene", id, source},
		{"import", "scene", sceneInput(t, middle), "--id", id},
		{"import", "scene", sceneInput(t, middle), "--id", id, "--base", current.Revision},
	} {
		assertSceneRejection(t, runCommand(t, append(scope, args...)...), "")
		assertSceneOrder(t, current, active, []string{ref}, scope...)
	}
	assertInterviewRejection(t, runCommand(t, append(scope, "restore", ref, "--base", current.Revision, "--reason", " \t")...))
	assertInterviewRejection(t, runCommand(t, append(scope, "restore", ref, "--base", current.Revision)...))
	assertSceneOrder(t, current, active, []string{ref}, scope...)

	current = assertSceneWrite(t, current, runCommand(t, append(scope, "add-scene", "new-outro", source)...))
	order = append(order, "scene:new-outro")
	active = append(active, "scene:new-outro")
	assertSceneRejection(t, runCommand(t, append(scope, "restore", ref, "--base", retiredAt, "--reason", restoreReason)...), "STALE_SCENE_BASE")
	assertSceneOrder(t, current, active, []string{ref}, scope...)
	current = assertSceneWrite(t, current, runCommand(t, append(scope, "restore", ref, "--base", current.Revision, "--reason", restoreReason)...))
	assertSceneRejection(t, runCommand(t, append(scope, "restore", ref, "--base", current.Revision, "--reason", "Restore again")...), "")
	assertSceneOrder(t, current, order, nil, scope...)
	assertBookDocument(t, current, ref, middle, scope...)
	assertSceneHistory(t, showBookScene(t, current, ref, scope...),
		sceneEvent{"retire", retiredAt, retireReason}, sceneEvent{"restore", current.Revision, restoreReason})
}

func Test_CUE_015_RestoredDraftReturnsToNext(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	const id, ref = "01", "scene:01"
	draft := sceneDocument{Source: source, Draft: true}
	assertBookDocument(t, current, ref, draft)
	assertNextScene(t, current, id, true)
	base := current.Revision
	const retireReason = "Set the unfinished opening aside."
	const restoreReason = "Finish adapting the opening."
	current = assertSceneWrite(t, current, runCommand(t, "retire", ref, "--base", base, "--reason", retireReason))
	retiredAt := current.Revision
	t.Chdir(filepath.Dir(root))
	scope := []string{"--project", root}
	assertSceneOrder(t, current, nil, []string{ref}, scope...)
	assertNextScene(t, current, id, false, scope...)
	assertBookDocument(t, current, ref, draft, scope...)
	assertSceneRejection(t, runCommand(t, append(scope, "restore", ref, "--base", base, "--reason", restoreReason)...), "STALE_SCENE_BASE")
	assertNextScene(t, current, id, false, scope...)

	current = assertSceneWrite(t, current, runCommand(t, append(scope, "restore", ref, "--base", current.Revision, "--reason", restoreReason)...))
	assertSceneOrder(t, current, []string{ref}, nil, scope...)
	assertBookDocument(t, current, ref, draft, scope...)
	assertSceneHistory(t, showBookScene(t, current, ref, scope...),
		sceneEvent{"retire", retiredAt, retireReason}, sceneEvent{"restore", current.Revision, restoreReason})
	assertNextScene(t, current, id, true, scope...)
}

type sceneDocument struct {
	Title    string      `json:"title"`
	Source   string      `json:"source"`
	Beat     string      `json:"beat"`
	Notes    string      `json:"notes"`
	Draft    bool        `json:"draft"`
	Location string      `json:"location"`
	Cues     []sceneCue  `json:"cues,omitempty"`
	Turns    []sceneTurn `json:"turns,omitempty"`
}

type sceneCue struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Voice       string `json:"voice,omitempty"`
	Text        string `json:"text,omitempty"`
	Description string `json:"description,omitempty"`
	DurationMS  int    `json:"duration_ms,omitempty"`
	StartMS     *int   `json:"start_ms,omitempty"`
}

type sceneTurn struct {
	Cue      string `json:"cue"`
	Delivery string `json:"delivery,omitempty"`
}

type sceneEvent struct {
	Action   string `json:"action"`
	Revision string `json:"revision"`
	Reason   string `json:"reason"`
}

type sceneView struct {
	sceneDocument
	Ref     string       `json:"ref"`
	History []sceneEvent `json:"history"`
}

const firstSourceText = "The watchers logged a signal on the east pier.\r\n"

var dispatcherCard = voiceCard{Name: "Harbor Dispatcher", Direction: "Speak softly until the signal changes."}

func sceneBookProject(t *testing.T, strategy string) (string, projectIdentity, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "production")
	identity := initProject(t, root)
	t.Chdir(root)
	input := filepath.Join(t.TempDir(), "pier.txt")
	writeStory(t, input, firstSourceText)
	source := importStory(t, identity, input, "pier")
	card := filepath.Join(t.TempDir(), "dispatcher.json")
	writeVoiceCard(t, card, dispatcherCard)
	identity, _ = importVoice(t, source.projectIdentity, card, "dispatcher", dispatcherCard)
	identity, _ = completeInterview(t, identity, strategy)
	setup := runCommand(t, "setup")
	assertInterviewSuccess(t, setup, identity.Project)
	return root, setup.projectIdentity, source.Ref
}

func readyScene(source string) sceneDocument {
	return sceneDocument{
		Title: "The Last Watch", Source: source, Beat: "The dispatcher recognizes the harbor signal",
		Location: "east pier", Notes: "Leave the signal exposed",
		Cues: []sceneCue{
			{ID: "chime", Kind: "sfx", Description: "A falling chime", DurationMS: 1100},
			{ID: "answer", Kind: "dialogue", Voice: "dispatcher", Text: "Can you see the harbor light?"},
		},
		Turns: []sceneTurn{{Cue: "answer", Delivery: "Quietly, over the radio"}},
	}
}

func sceneInput(t *testing.T, document any) string {
	t.Helper()
	body, err := json.Marshal(document)
	requireOK(t, err)
	path := filepath.Join(t.TempDir(), "scene.json")
	writeStory(t, path, string(body))
	return path
}

func writeBookScene(t *testing.T, previous projectIdentity, id string, doc sceneDocument, flags ...string) projectIdentity {
	t.Helper()
	args := append([]string{"import", "scene", sceneInput(t, doc), "--id", id}, flags...)
	return assertSceneWrite(t, previous, runCommand(t, args...))
}

func assertSceneWrite(t *testing.T, previous projectIdentity, result commandResult) projectIdentity {
	t.Helper()
	assertInterviewSuccess(t, result, previous.Project)
	if previous.Revision == result.Revision {
		t.Fatalf("scene write must advance the project revision, got %s", result.body)
	}
	return result.projectIdentity
}

func assertSceneRejection(t *testing.T, result commandResult, code string) {
	t.Helper()
	assertInterviewRejection(t, result)
	if (code != "" && result.Error.Code != code) || (code == "" && result.Error.Code == "USAGE") {
		t.Errorf("expected a scene diagnostic for the rejected operation (code %q if specified), got %s", code, result.body)
	}
}

func assertSceneErrorSubject(t *testing.T, result commandResult, want string) {
	t.Helper()
	var diagnostic struct{ Error struct{ Subject string } }
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	subject := regexp.MustCompile(`\b` + regexp.QuoteMeta(want) + `\b`)
	if !subject.MatchString(diagnostic.Error.Subject) {
		t.Errorf("expected error.subject to identify %q, got %s", want, result.body)
	}
}

func showBookScene(t *testing.T, current projectIdentity, ref string, scope ...string) sceneView {
	t.Helper()
	result := runCommand(t, append(scope, "show", ref)...)
	assertProjectResult(t, result, current)
	var scene sceneView
	requireOK(t, json.Unmarshal(result.body, &scene))
	if scene.Ref != ref {
		t.Errorf("show %s returned %s", ref, result.body)
	}
	return scene
}

func assertBookDocument(t *testing.T, current projectIdentity, ref string, want sceneDocument, scope ...string) {
	t.Helper()
	got := showBookScene(t, current, ref, scope...).sceneDocument
	wantJSON, err := json.Marshal(want)
	requireOK(t, err)
	gotJSON, err := json.Marshal(got)
	requireOK(t, err)
	if string(wantJSON) != string(gotJSON) {
		t.Errorf("show %s document changed\ngot  %s\nwant %s", ref, gotJSON, wantJSON)
	}
}

func assertSceneOrder(t *testing.T, current projectIdentity, active, retired []string, scope ...string) {
	t.Helper()
	result := runCommand(t, append(scope, "status")...)
	assertProjectResult(t, result, current)
	type sceneSummary struct{ Ref string }
	var status struct {
		Scenes        []sceneSummary `json:"scenes"`
		RetiredScenes []sceneSummary `json:"retired_scenes"`
	}
	requireOK(t, json.Unmarshal(result.body, &status))
	refs := func(items []sceneSummary) []string {
		var refs []string
		for _, item := range items {
			refs = append(refs, item.Ref)
		}
		return refs
	}
	if !slices.Equal(refs(status.Scenes), active) || !slices.Equal(refs(status.RetiredScenes), retired) {
		t.Errorf("wanted active order %v and retired scenes %v, got %s", active, retired, result.body)
	}
}

func assertSceneContext(t *testing.T, current projectIdentity, result commandResult, scene sceneDocument, citedText, otherText string, unused voiceView, strategy, guidance string) {
	t.Helper()
	assertProjectResult(t, result, current)
	var context struct {
		Cues   []sceneCue
		Voices []voiceView
	}
	requireOK(t, json.Unmarshal(result.body, &context))
	var timed []sceneCue
	for _, cue := range context.Cues {
		if cue.Kind != "dialogue" {
			timed = append(timed, cue)
		}
	}
	var expected []sceneCue
	for _, cue := range scene.Cues {
		if cue.Kind != "dialogue" {
			expected = append(expected, cue)
		}
	}
	if !reflect.DeepEqual(timed, expected) {
		t.Errorf("context must preserve ordered timed cues and keep them free of speech, got %s", result.body)
	}
	if len(context.Voices) != 1 || context.Voices[0].Ref != "voice:dispatcher" || context.Voices[0].Direction != dispatcherCard.Direction {
		t.Errorf("context must expose the used voice and direction, got %s", result.body)
	}
	for _, want := range []string{interviewValues(strategy)["treatment"], interviewValues(strategy)["audience"], scene.Source, citedText, scene.Beat, scene.Notes, strategy} {
		if !hasGuidance(result.body, regexp.MustCompile(regexp.QuoteMeta(want))) {
			t.Errorf("context lacks %q, got %s", want, result.body)
		}
	}
	for _, absent := range []string{otherText, unused.Ref, unused.Direction} {
		if hasGuidance(result.body, regexp.MustCompile(regexp.QuoteMeta(absent))) {
			t.Errorf("context included unrelated material %q, got %s", absent, result.body)
		}
	}
	if !hasGuidance(result.body, regexp.MustCompile(guidance)) {
		t.Errorf("context lacks guidance for %s, got %s", strategy, result.body)
	}
}

func assertSceneHistory(t *testing.T, scene sceneView, want ...sceneEvent) {
	t.Helper()
	var membership []sceneEvent
	for _, event := range scene.History {
		if event.Action == "retire" || event.Action == "restore" {
			membership = append(membership, event)
		}
	}
	if !slices.Equal(membership, want) {
		t.Errorf("%s membership history = %+v, want %+v", scene.Ref, membership, want)
	}
}

func assertNextScene(t *testing.T, current projectIdentity, id string, draftActive bool, scope ...string) {
	t.Helper()
	result := runCommand(t, append(scope, "next")...)
	assertProjectResult(t, result, current)
	var next struct {
		Task, Question string
		NextArgs       []string `json:"next_args"`
	}
	requireOK(t, json.Unmarshal(result.body, &next))
	ref := regexp.MustCompile(`(^|[^A-Za-z0-9_-])(?:scene:)?` + regexp.QuoteMeta(id) + `([^A-Za-z0-9_-]|$)`)
	mentionsDraft := ref.MatchString(next.Task+" "+next.Question) ||
		slices.Contains(next.NextArgs, id) || slices.Contains(next.NextArgs, "scene:"+id)
	if !draftActive && hasGuidance(result.body, regexp.MustCompile(regexp.QuoteMeta("scene:"+id)+`([^A-Za-z0-9_-]|$)`)) {
		mentionsDraft = true
	}
	if mentionsDraft != draftActive {
		t.Errorf("expected next to reference %s only while active (active = %t), got %s", id, draftActive, result.body)
	}
	if draftActive && !regexp.MustCompile(`(?i)\b(adapt\w*|draft\w*|finish\w*|incomplete|beat|dialogue|script\w*)\b`).
		MatchString(strings.Join([]string{result.Stage, next.Task, next.Question}, " ")) {
		t.Errorf("next did not identify unfinished adaptation work for %s, got %s", id, result.body)
	}
}
