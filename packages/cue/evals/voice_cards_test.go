package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func Test_CUE_010_NarratorNeedsOnlyNameAndDirection(t *testing.T) {
	_, source := interviewProject(t)
	card := voiceCard{Name: "Night Watch Narrator", Direction: "Stay measured through the final weather warning.\nLeave room for silence."}
	writeVoiceCard(t, "narrator.json", card)
	initial, narrator := importVoice(t, source.projectIdentity, "narrator.json", "night-watch", card)
	requireOK(t, os.Remove("narrator.json"))

	ready, _ := completeInterview(t, initial, "layered-scene@1")
	setup := runCommand(t, "setup")
	assertInterviewSuccess(t, setup, ready.Project)
	assertVoice(t, setup.projectIdentity, narrator)
	status := assertVoiceCatalog(t, setup.projectIdentity, []voiceSummary{narrator.voiceSummary})
	var catalog struct{ Scenes []struct{ Ref string } }
	requireOK(t, json.Unmarshal(status.body, &catalog))
	if len(catalog.Scenes) != 1 || catalog.Scenes[0].Ref != "scene:01" {
		t.Errorf("status must list voices separately from scenes, got %s", status.body)
	}
	if hasGuidance(status.body, regexp.MustCompile(regexp.QuoteMeta(card.Direction))) {
		t.Errorf("status disclosed the full voice direction: %s", status.body)
	}
}

func Test_CUE_010_OptionalFieldsAndProjectScope(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	outer, inner := nestedProjects(t, parent)
	caller := filepath.Join(inner.root, "work")
	requireOK(t, os.Mkdir(caller, 0o755))
	t.Chdir(caller)

	character := voiceCard{Name: "Lookout", Direction: "Speak over the wind.", Character: "A retired ferry pilot."}
	provider := voiceCard{Name: "Forecast Reader", Direction: "Read the headings crisply.", FishID: "synthetic-reference-a"}
	both := voiceCard{Name: "Dispatcher", Direction: "Keep the calls brief.", Character: "New to the port.", FishID: "synthetic-reference-b"}
	writeVoiceCard(t, "speaker.json", character)
	writeVoiceCard(t, "provider.json", provider)
	writeVoiceCard(t, "combined.json", both)
	writeStory(t, filepath.Join(outer.root, "provider.json"), "{invalid competing input")

	innerID, local := importVoice(t, inner.id, "speaker.json", "speaker", character)
	outerID, external := importVoice(t, outer.id, "provider.json", "speaker", provider, "--project", outer.root)
	innerID, combined := importVoice(t, innerID, filepath.Join(caller, "combined.json"), "dispatcher", both)
	assertVoice(t, innerID, local)
	assertVoice(t, innerID, combined)
	assertVoice(t, outerID, external, "--project", outer.root)
	assertVoiceCatalog(t, innerID, []voiceSummary{local.voiceSummary, combined.voiceSummary})
	assertVoiceCatalog(t, outerID, []voiceSummary{external.voiceSummary}, "--project", outer.root)
}

func Test_CUE_011_SemanticUpdatesPreserveIdentity(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initial := initProject(t, root)
	card := voiceCard{Name: "Léa", Direction: "Read slowly.", FishID: "synthetic-first"}
	writeVoiceCard(t, "reader.json", card)
	first, reader := importVoice(t, initial, "reader.json", "reader", card)
	lookoutCard := voiceCard{Name: "Lookout", Direction: "Watch the horizon."}
	writeVoiceCard(t, "lookout.json", lookoutCard)
	current, lookout := importVoice(t, first, "lookout.json", "lookout", lookoutCard)

	writeStory(t, "equivalent.json", `{
		"fish_id" : "synthetic-first", "direction": "Read slowly.", "name": "L\u00e9a"
	}`)
	retry := runCommand(t, "import", "voice", "equivalent.json", "--id", "reader", "--base", current.Revision)
	assertProjectResult(t, retry, current)
	if got := readVoiceSummary(t, retry, reader.Ref); got != reader.voiceSummary {
		t.Errorf("equivalent JSON changed the card revision: got %v, want %v", got, reader.voiceSummary)
	}
	assertVoice(t, current, reader)

	for _, change := range []voiceCard{
		{Name: card.Name, Direction: "Leave a pause before each number.", FishID: card.FishID},
		{Name: card.Name, Direction: "Leave a pause before each number.", FishID: "synthetic-second"},
	} {
		writeVoiceCard(t, "reader.json", change)
		result := runCommand(t, "import", "voice", "reader.json", "--id", "reader", "--base", current.Revision)
		assertInterviewSuccess(t, result, current.Project)
		updated := readVoiceSummary(t, result, reader.Ref)
		if result.Revision == current.Revision || updated.VoiceRevision == reader.VoiceRevision {
			t.Errorf("a changed card must advance both revisions, got %s", result.body)
		}
		current, reader = result.projectIdentity, voiceView{updated, change}
		assertVoice(t, current, reader)
		assertVoice(t, current, lookout)
		assertVoiceCatalog(t, current, []voiceSummary{reader.voiceSummary, lookout.voiceSummary})
	}
}

func Test_CUE_011_RejectedUpdatesLeaveCardsIntact(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initial := initProject(t, root)
	readerCard := voiceCard{Name: "Reader", Direction: "Read slowly."}
	writeVoiceCard(t, "reader.json", readerCard)
	assertNoProject(t, "--project", "missing-production", "import", "voice", "reader.json", "--id", "reader", "--base", initial.Revision)
	first, reader := importVoice(t, initial, "reader.json", "reader", readerCard)
	lookoutCard := voiceCard{Name: "Lookout", Direction: "Watch the horizon."}
	writeVoiceCard(t, "lookout.json", lookoutCard)
	current, lookout := importVoice(t, first, "lookout.json", "lookout", lookoutCard)
	writeVoiceCard(t, "changed.json", voiceCard{Name: "Reader", Direction: "Read quickly."})
	writeVoiceCard(t, "empty-direction.json", voiceCard{Name: "Reader", Direction: ""})
	writeStory(t, "unknown-field.json", `{"name":"Reader","direction":"Read quickly.","extra":"unexpected"}`)

	metadata := filepath.Join(root, ".cue")
	before := snapshotTree(t, metadata)
	for _, tc := range []struct {
		name, file string
		base       []string
	}{
		{"missing base", "changed.json", nil},
		{"stale base after unrelated edit", "changed.json", []string{"--base", first.Revision}},
		{"stale base with equivalent content", "reader.json", []string{"--base", first.Revision}},
		{"empty direction", "empty-direction.json", []string{"--base", current.Revision}},
		{"unknown field", "unknown-field.json", []string{"--base", current.Revision}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"import", "voice", tc.file, "--id", "reader"}, tc.base...)
			assertInterviewRejection(t, runCommand(t, args...))
			assertTree(t, metadata, before)
			assertVoice(t, current, reader)
			assertVoice(t, current, lookout)
			assertVoiceCatalog(t, current, []voiceSummary{reader.voiceSummary, lookout.voiceSummary})
		})
	}
}

type voiceCard struct {
	Name      string `json:"name"`
	Direction string `json:"direction"`
	Character string `json:"character,omitempty"`
	FishID    string `json:"fish_id,omitempty"`
}

type voiceSummary struct {
	Ref           string `json:"ref"`
	VoiceRevision string `json:"voice_revision"`
}

type voiceView struct {
	voiceSummary
	voiceCard
}

func writeVoiceCard(t *testing.T, file string, card voiceCard) {
	t.Helper()
	body, err := json.Marshal(card)
	requireOK(t, err)
	writeStory(t, file, string(body))
}

func importVoice(t *testing.T, previous projectIdentity, path, id string, card voiceCard, scope ...string) (projectIdentity, voiceView) {
	t.Helper()
	result := runCommand(t, append(scope, "import", "voice", path, "--id", id)...)
	assertInterviewSuccess(t, result, previous.Project)
	if result.Revision == previous.Revision {
		t.Fatalf("creating voice %q must advance the project revision, got %s", id, result.body)
	}
	return result.projectIdentity, voiceView{readVoiceSummary(t, result, "voice:"+id), card}
}

func readVoiceSummary(t *testing.T, result commandResult, ref string) voiceSummary {
	t.Helper()
	var voice voiceSummary
	requireOK(t, json.Unmarshal(result.body, &voice))
	if voice.Ref != ref || strings.TrimSpace(voice.VoiceRevision) == "" {
		t.Fatalf("expected %s with a card revision, got %s", ref, result.body)
	}
	return voice
}

func assertVoice(t *testing.T, id projectIdentity, want voiceView, scope ...string) {
	t.Helper()
	result := runCommand(t, append(scope, "show", want.Ref)...)
	assertProjectResult(t, result, id)
	var got voiceView
	requireOK(t, json.Unmarshal(result.body, &got))
	if got != want {
		t.Errorf("show %s = %+v, want %+v", want.Ref, got, want)
	}
}

func assertVoiceCatalog(t *testing.T, id projectIdentity, want []voiceSummary, scope ...string) commandResult {
	t.Helper()
	result := runCommand(t, append(scope, "status")...)
	assertProjectResult(t, result, id)
	var catalog struct{ Voices []voiceSummary }
	requireOK(t, json.Unmarshal(result.body, &catalog))
	if len(catalog.Voices) != len(want) {
		t.Fatalf("status must list %d voice summaries, got %s", len(want), result.body)
	}
	for i, voice := range catalog.Voices {
		if voice != want[i] {
			t.Errorf("voice summary %d = %+v, want %+v", i, voice, want[i])
		}
	}
	return result
}
