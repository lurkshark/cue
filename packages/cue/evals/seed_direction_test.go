package evals_test

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	seedTerm         = "glass key"
	seedReading      = "glahs kee"
	seedPilotOpening = "Bring the glass key, please."
	seedPilotClosing = "The lock is open."
	seedReply        = "I heard the latch."
	seedPilotNote    = "A measured alto with crisp consonants."
	seedRoom         = "River against the pilings"
	seedEffect       = "Strike the glass key against the rail"
	seedPause        = "Leave the latch hanging in silence"
	seedMusic        = "Accordion waltz reserved for the music edit"
	seedAgentGuide   = "Coach the agent to discuss casting before generating."
)

func Test_CUE_164_SeedRendersOneOrderedPerformance(t *testing.T) {
	f := newSeedScene(t)
	f.permit(t, "pilot")
	f.permit(t, "dispatcher")
	f.setReading(t)
	f.doc.Notes = "Keep the glass key clear of the words."
	f.doc.Turns[0].Delivery = "[after a breath] " + seedPilotOpening
	f.doc.Turns[1].Delivery = "Reply on a held breath near the glass key"
	f.writeScene(t)

	plan := f.job(t, "plan", "01")
	prompt := f.job(t, "prompts", "01").Prompt
	if strings.TrimSpace(plan.RequestDigest) == "" || strings.TrimSpace(prompt) == "" {
		t.Fatal("expected a fingerprinted performance and model-facing prompt")
	}
	// Compare the authored sequence against the prompt, including an ambience
	// bed spanning multiple foreground events and a separate score cue.
	assertSeedOrder(t, prompt, seedRoom, "Bring the glahs kee, please.", seedEffect,
		seedPause, seedReply, seedPilotClosing)
	for _, part := range []string{f.doc.Beat, f.doc.Location, f.doc.Notes, f.doc.Turns[1].Delivery,
		f.doc.Turns[2].Delivery, "after a breath"} {
		if strings.Count(prompt, part) != 1 {
			t.Errorf("prompt should render %q once, got %q", part, prompt)
		}
	}
	if strings.Contains(prompt, seedPilotOpening) || strings.Contains(prompt, seedMusic) {
		t.Errorf("prompt leaked canonical spelling into speech or included a score cue: %q", prompt)
	}
	if !regexp.MustCompile(`(?i)(no (background )?(music|score)|without (music|a score)|unscored|do not (add|include) (music|a score))`).MatchString(prompt) {
		t.Errorf("prompt omitted the unscored recording constraint: %q", prompt)
	}
	for _, event := range []struct {
		description string
		start       string
		length      string
		end         string
	}{
		{seedRoom, "0.125", "6.25", "6.375"},
		{seedEffect, "2.25", "0.375", "2.625"},
		{seedPause, "3.125", "0.625", "3.75"},
	} {
		line := regexp.MustCompile(`(?m)^.*` + regexp.QuoteMeta(event.description) + `.*$`).FindString(prompt)
		if !strings.Contains(line, event.start) || !(strings.Contains(line, event.length) || strings.Contains(line, event.end)) {
			t.Errorf("%q needs its start and duration or end in seconds, got %q", event.description, line)
		}
	}
	assertBookDocument(t, f.current, "scene:01", f.doc)
}

func Test_CUE_164_SeedRejectsInvalidDirectionBeforeExport(t *testing.T) {
	for _, tc := range []struct {
		name, code, subject string
		edit                func(*sceneDocument)
	}{
		{"draft", "SCENE_DRAFT", "01", func(doc *sceneDocument) { doc.Draft = true }},
		{"canonical acting markup", "INVALID_SEED_DIRECTION", "open", func(doc *sceneDocument) {
			doc.Cues[1].Text = "Bring [under breath] the glass key, please."
		}},
		{"inline direction divides a reading", "INVALID_SEED_DIRECTION", "open", func(doc *sceneDocument) {
			doc.Turns[0].Delivery = "Bring the glass [under breath] key, please."
		}},
		{"foreground beat clocks reverse cue order", "INVALID_SEED_DIRECTION", "hold", func(doc *sceneDocument) {
			early := 1500
			doc.Cues[3].StartMS = &early
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSeedScene(t)
			f.permit(t, "pilot")
			f.permit(t, "dispatcher")
			f.setReading(t)
			tc.edit(&f.doc)
			f.writeScene(t)
			f.rejectExport(t, tc.code, tc.subject)
		})
	}
}

func Test_CUE_165_SeedSlotsFollowFirstSpeechInEachScene(t *testing.T) {
	f := newSeedScene(t)
	// Registration and permission order disagree with the opening scene.
	dispatcher := f.permit(t, "dispatcher")
	pilot := f.permit(t, "pilot")
	f.listening(t, "pilot")
	f.listening(t, "reader")
	f.writeScene(t)
	for _, path := range f.inputs {
		requireOK(t, os.Remove(path))
	}
	checkCast := func(t *testing.T, scene string, first, second seedReference, firstDirection, secondDirection string) {
		t.Helper()
		job := f.job(t, "prompts", scene)
		assertSeedReferences(t, job.References, first, second)
		for i, direction := range []string{firstDirection, secondDirection} {
			slot := []string{"@Audio1", "@Audio2"}[i]
			line := regexp.MustCompile(`(?m)^.*` + regexp.QuoteMeta(direction) + `.*$`).FindString(job.Prompt)
			if !strings.Contains(line, slot) || strings.Count(job.Prompt, direction) != 1 {
				t.Errorf("cast should put %q once beside %s, got %q", direction, slot, job.Prompt)
			}
		}
		if strings.Contains(job.Prompt, "@Audio3") {
			t.Errorf("a repeated speaker or unused cast received another slot: %q", job.Prompt)
		}
	}
	checkCast(t, "01", pilot, dispatcher, seedPilotNote, dispatcherCard.Direction)
	f.doc.Cues[1], f.doc.Cues[4] = f.doc.Cues[4], f.doc.Cues[1]
	f.current = writeBookScene(t, f.current, "return", f.doc)
	checkCast(t, "return", dispatcher, pilot, dispatcherCard.Direction, seedPilotNote)
	checkCast(t, "01", pilot, dispatcher, seedPilotNote, dispatcherCard.Direction)
	f.writeScene(t)
	checkCast(t, "01", dispatcher, pilot, dispatcherCard.Direction, seedPilotNote)
}

func Test_CUE_165_SeedRequiresCurrentVerifiedGenerationMedia(t *testing.T) {
	for _, name := range []string{"no attachment", "listening permission only", "withdrawn permission",
		"missing retained WAV", "different retained WAV", "silent WAV with matching digest"} {
		t.Run(name, func(t *testing.T) {
			f := newSeedScene(t)
			f.permit(t, "pilot")
			f.writeScene(t)
			code := "GENERATION_REFERENCE_REQUIRED"
			switch name {
			case "listening permission only":
				f.listening(t, "dispatcher")
			case "withdrawn permission":
				f.listening(t, "dispatcher")
				f.permit(t, "dispatcher")
				result := runStrategyCommand(t, "", "reference", "--voice", "dispatcher", "--withdraw-generation",
					"--base", f.current.Revision, "--reason", "Permission ended after the local review.")
				f.current = assertSceneWrite(t, f.current, result)
			case "missing retained WAV", "different retained WAV", "silent WAV with matching digest":
				code = "INVALID_GENERATION_REFERENCE"
				ref := f.permit(t, "dispatcher")
				wav := retainedVoiceWAV(t, f.root, ref.Digest)
				switch name {
				case "missing retained WAV":
					requireOK(t, os.Remove(storedRecording(t, f.root, wav)))
				case "different retained WAV":
					damageRetainedRecording(t, f.root, wav)
				case "silent WAV with matching digest":
					injectSilentSeedReference(t, f.root, ref, wav)
				}
			}
			f.rejectExport(t, code, "dispatcher")
		})
	}
}

func Test_CUE_166_SeedPromptInspectionAndLocalExport(t *testing.T) {
	f := newSeedScene(t)
	f.useStrategy(t, "studio@1", seedStrategy())
	dispatcher := f.permit(t, "dispatcher")
	pilot := f.permit(t, "pilot")
	f.listening(t, "pilot")
	f.writeScene(t)

	caller := t.TempDir()
	t.Chdir(caller)
	writeStory(t, filepath.Join(f.root, "request.json"), "A competing destination in the project root.")
	before := snapshotTree(t, f.root)
	inspect := runStrategyCommand(t, "", "--project", f.root, "prompts", "scene:01")
	view := readSeedJob(t, f.current, inspect)
	assertSeedReferences(t, view.References, pilot, dispatcher)
	if view.Prompt == "" || strings.Contains(string(inspect.body), seedAgentGuide) {
		t.Errorf("prompts must expose model text and keep strategy coaching out of the receipt: %s", inspect.body)
	}

	result := runStrategyCommand(t, "", "--project", f.root, "compile", "01", "--out", "request.json")
	assertProjectResult(t, result, f.current)
	body, err := os.ReadFile(filepath.Join(caller, "request.json"))
	requireOK(t, err)
	full := decodeSeedJob(t, body)
	if full.Prompt != view.Prompt || full.Via != "openrouter" || full.Model != strategySeedModel {
		t.Errorf("export does not contain the inspected prompt and selected model route: %+v", full.seedRoute)
	}
	if strings.Contains(string(body), seedAgentGuide) {
		t.Error("compile export included agent coaching")
	}
	for _, field := range []string{`"input_references"`, `"audio_urls"`, `"response_format"`, `"provider"`} {
		if bytes.Contains(body, []byte(field)) {
			t.Errorf("compile export included provider envelope field %s", field)
		}
	}
	if len(full.References) != 2 {
		t.Fatalf("expected two exported generation attachments, got %d", len(full.References))
	}
	for i, want := range []seedReference{pilot, dispatcher} {
		got := full.References[i]
		assertSeedReferenceIdentity(t, i, got, want)
		wav, err := base64.StdEncoding.DecodeString(got.Data)
		requireOK(t, err)
		expected := retainedVoiceWAV(t, f.root, want.Digest)
		if !bytes.Equal(wav, expected) {
			t.Errorf("export reference %d WAV has digest %s, want %s", i, voiceSampleDigest(wav), want.Digest)
		}
		if bytes.Contains(inspect.body, []byte(got.Data)) || bytes.Contains(result.body, []byte(got.Data)) {
			t.Errorf("reference %d data leaked into stdout", i)
		}
	}

	occupied := runStrategyCommand(t, "", "--project", f.root, "compile", "01", "--out", "request.json")
	assertPlaybackFailure(t, occupied, "EXPORT_EXISTS")
	preserved, err := os.ReadFile(filepath.Join(caller, "request.json"))
	requireOK(t, err)
	if !bytes.Equal(preserved, body) {
		t.Error("compile overwrote the existing export")
	}
	assertTree(t, f.root, before)
}

func Test_CUE_166_SeedDigestMatchesHostedAndTracksOnlyModelInputs(t *testing.T) {
	f := newSeedScene(t)
	initial := seedStrategy()
	f.useStrategy(t, "studio@1", initial)
	f.permit(t, "pilot")
	f.permit(t, "dispatcher")
	f.writeScene(t)

	request := func(t *testing.T) seedJob {
		t.Helper()
		const script = `report([request.summary() for request in production.compile(project.scene("01"))])`
		hosted := runStrategyCommand(t, script, "run", "-")
		assertProjectResult(t, hosted, f.current)
		want := f.job(t, "plan", "01")
		report := authoringReports(t, hosted, 1)[0]
		var jobs []seedJob
		requireOK(t, json.Unmarshal(report, &jobs))
		if len(jobs) != 1 || jobs[0].Job != "performance" || jobs[0].RequestDigest != want.RequestDigest || strings.TrimSpace(want.RequestDigest) == "" {
			t.Fatalf("hosted request summaries %s disagree with plan fingerprint %q", report, want.RequestDigest)
		}
		if want.Prompt != "" || jobs[0].Prompt != "" {
			t.Error("request summaries included model prompt text")
		}
		return want
	}
	baseline := request(t)
	baselinePrompt := f.job(t, "prompts", "01").Prompt
	check := func(t *testing.T, want seedJob, equal bool) {
		t.Helper()
		got := request(t)
		if (got.RequestDigest == want.RequestDigest) != equal {
			t.Errorf("request digest = %q, reference = %q, equality expected %t", got.RequestDigest, want.RequestDigest, equal)
		}
	}

	t.Run("guidance and strategy version", func(t *testing.T) {
		guidance := initial
		guidance.Guidance = "Different coaching with the identical model template."
		f.useStrategy(t, "studio@2", guidance)
		check(t, baseline, true)
	})
	t.Run("turn entry order", func(t *testing.T) {
		slices.Reverse(f.doc.Turns)
		f.writeScene(t)
		check(t, baseline, true)
	})
	// The later byte-replacement check reuses this path.
	moved := filepath.Join(t.TempDir(), "moved pilot.wav")
	t.Run("identical reference from another path", func(t *testing.T) {
		body, err := os.ReadFile(f.inputs["pilot"])
		requireOK(t, err)
		requireOK(t, os.WriteFile(moved, body, 0o644))
		requireOK(t, os.Remove(f.inputs["pilot"]))
		f.inputs["pilot"] = moved
		f.permit(t, "pilot")
		check(t, baseline, true)
	})
	t.Run("literal prompt whitespace", func(t *testing.T) {
		rewritten := initial
		rewritten.Performance.Template = strings.Replace(initial.Performance.Template, "Cast:", "Cast: ", 1)
		before := f.job(t, "prompts", "01").Prompt
		f.useStrategy(t, "studio@3", rewritten)
		after := f.job(t, "prompts", "01").Prompt
		if after != strings.Replace(before, "Cast:", "Cast: ", 1) || before == after {
			t.Errorf("template whitespace did not survive exactly:\nold: %q\nnew: %q", before, after)
		}
		check(t, baseline, false)
	})
	t.Run("route and its model", func(t *testing.T) {
		fal := initial
		fal.Performance.Via, fal.Performance.Model = "fal", strategyFalModel
		f.useStrategy(t, "studio@4", fal)
		if prompt := f.job(t, "prompts", "01").Prompt; prompt != baselinePrompt {
			t.Errorf("route and model should be the only input changes, got prompt %q", prompt)
		}
		check(t, baseline, false)
	})
	t.Run("different WAV at the same path", func(t *testing.T) {
		f.useStrategy(t, "studio@5", initial)
		check(t, baseline, true)
		writeSeedWAV(t, f.inputs["pilot"], 1001)
		f.permit(t, "pilot")
		check(t, baseline, false)
	})
}

type seedRoute struct {
	Via   string `json:"via"`
	Model string `json:"model"`
}

type seedJob struct {
	seedRoute
	Job           string          `json:"job"`
	Prompt        string          `json:"prompt"`
	RequestDigest string          `json:"request_digest"`
	References    []seedReference `json:"references"`
}

type seedReferenceIdentity struct {
	Slot   string `json:"slot"`
	Voice  string `json:"voice"`
	Digest string `json:"digest"`
}

type seedReference struct {
	seedReferenceIdentity
	Data string `json:"data"`
}

type seedSceneFixture struct {
	root    string
	current projectIdentity
	doc     sceneDocument
	inputs  map[string]string
}

func newSeedScene(t *testing.T) *seedSceneFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	for _, card := range []struct{ id, name, direction string }{
		{"pilot", "Harbor Pilot", seedPilotNote},
		{"reader", "Local Reader", "Take a slower pace."},
	} {
		path := filepath.Join(t.TempDir(), card.id+".json")
		voice := voiceCard{Name: card.name, Direction: card.direction}
		writeVoiceCard(t, path, voice)
		current, _ = importVoice(t, current, path, card.id, voice)
	}
	inputs := make(map[string]string)
	dir := t.TempDir()
	for i, voice := range []string{"dispatcher", "pilot", "reader"} {
		inputs[voice] = filepath.Join(dir, voice+".wav")
		writeSeedWAV(t, inputs[voice], int16((i+1)*3000))
	}
	room, bell, hold, score := 125, 2250, 3125, 3750
	doc := sceneDocument{
		Title: "Lockside", Source: source, Beat: "The harbor crew recognizes the latch",
		Location: "a rain-dark pier", Notes: "Hold the final breath.",
		Cues: []sceneCue{
			{ID: "river", Kind: "ambience", Description: seedRoom, DurationMS: 6250, StartMS: &room},
			spokenCue("open", "pilot", seedPilotOpening),
			{ID: "ring", Kind: "sfx", Description: seedEffect, DurationMS: 375, StartMS: &bell},
			{ID: "hold", Kind: "pause", Description: seedPause, DurationMS: 625, StartMS: &hold},
			spokenCue("reply", "dispatcher", seedReply),
			{ID: "score", Kind: "music", Description: seedMusic, DurationMS: 2000, StartMS: &score},
			spokenCue("close", "pilot", seedPilotClosing),
		},
		Turns: []sceneTurn{
			{Cue: "open", Delivery: "Speak into the open hatch"},
			{Cue: "reply", Delivery: "Reply on a held breath"},
			{Cue: "close", Delivery: "Relax on the last word"},
		},
	}
	return &seedSceneFixture{root: root, current: current, doc: doc, inputs: inputs}
}

func writeSeedWAV(t *testing.T, path string, amplitude int16) {
	t.Helper()
	pcm := slices.Repeat([]int16{amplitude, -amplitude, -amplitude, amplitude}, 48000)
	requireOK(t, os.WriteFile(path, pcm16WAV(48000, 2, pcm), 0o644))
}

func (f *seedSceneFixture) permit(t *testing.T, voice string) seedReference {
	t.Helper()
	result := runStrategyCommand(t, "", "reference", f.inputs[voice], "--voice", voice,
		"--purpose", "generation", "--permit-generation")
	f.current = assertSceneWrite(t, f.current, result)
	state := readVoiceSampleState(t, f.current, runStrategyCommand(t, "", "show", "voice:"+voice))
	if state.GenerationReference == nil || state.GenerationReference.Digest == "" {
		t.Fatal("fixture needs a retained generation digest")
	}
	return seedReference{seedReferenceIdentity: seedReferenceIdentity{Voice: voice, Digest: state.GenerationReference.Digest}}
}

func (f *seedSceneFixture) listening(t *testing.T, voice string) {
	t.Helper()
	// A listening alternative has different bytes from all permitted recordings.
	path := filepath.Join(t.TempDir(), "comparison.wav")
	writeSeedWAV(t, path, 700)
	result := runStrategyCommand(t, "", "reference", path, "--voice", voice, "--purpose", "listening")
	f.current = assertSceneWrite(t, f.current, result)
}

func (f *seedSceneFixture) setReading(t *testing.T) {
	t.Helper()
	f.current = assertSceneWrite(t, f.current, runStrategyCommand(t, "", "terms", "--set",
		seedTerm, seedReading, "--apply", "--base", f.current.Revision))
}

func (f *seedSceneFixture) writeScene(t *testing.T) {
	t.Helper()
	f.current = writeBookScene(t, f.current, "01", f.doc, "--base", f.current.Revision)
}

func seedStrategy() strategyDefinition {
	def := integratedStrategyFixture()
	def.Guidance = seedAgentGuide
	return def
}

func (f *seedSceneFixture) useStrategy(t *testing.T, id string, def strategyDefinition) {
	t.Helper()
	f.current = importStrategy(t, f.current, id, def)
	f.current = applyStrategy(t, f.current, id)
}

func (f *seedSceneFixture) job(t *testing.T, command, scene string) seedJob {
	t.Helper()
	return readSeedJob(t, f.current, runStrategyCommand(t, "", command, scene))
}

func readSeedJob(t *testing.T, current projectIdentity, result commandResult) seedJob {
	t.Helper()
	assertProjectResult(t, result, current)
	return decodeSeedJob(t, result.body)
}

func decodeSeedJob(t *testing.T, body []byte) seedJob {
	t.Helper()
	var receipt struct{ Jobs []seedJob }
	requireOK(t, json.Unmarshal(body, &receipt))
	if len(receipt.Jobs) != 1 || receipt.Jobs[0].Job != "performance" {
		t.Fatalf("expected one integrated performance job, got %d jobs", len(receipt.Jobs))
	}
	return receipt.Jobs[0]
}

func assertSeedOrder(t *testing.T, prompt string, parts ...string) {
	t.Helper()
	last := -1
	for _, part := range parts {
		at := strings.Index(prompt, part)
		if at <= last || strings.Count(prompt, part) != 1 {
			t.Errorf("expected %q once and in cue order, got %q", part, prompt)
		}
		last = at
	}
}

func assertSeedReferences(t *testing.T, got []seedReference, want ...seedReference) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("expected %d reference summaries, got %d", len(want), len(got))
	}
	for i := range want {
		assertSeedReferenceIdentity(t, i, got[i], want[i])
		if got[i].Data != "" {
			t.Errorf("reference summary %d included audio data", i)
		}
	}
}

func assertSeedReferenceIdentity(t *testing.T, index int, got, want seedReference) {
	t.Helper()
	want.Slot = fmt.Sprintf("@Audio%d", index+1)
	if got.seedReferenceIdentity != want.seedReferenceIdentity {
		t.Errorf("reference %d identity = %+v, want %+v", index, got.seedReferenceIdentity, want.seedReferenceIdentity)
	}
}

func (f *seedSceneFixture) rejectExport(t *testing.T, code, subject string) {
	t.Helper()
	destination := filepath.Join(t.TempDir(), "rejected.json")
	before := snapshotTree(t, f.root)
	rejected := runStrategyCommand(t, "", "compile", "01", "--out", destination)
	assertPlaybackFailure(t, rejected, code)
	assertSceneErrorSubject(t, rejected, subject)
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("rejected compilation published an output or returned an unexpected stat error: %v", err)
	}
	assertTree(t, f.root, before)
}

// Fault injection only. Keep a valid permitted binding and matching hash so the
// compiler must check for silence after byte verification.
func injectSilentSeedReference(t *testing.T, root string, ref seedReference, wav []byte) {
	t.Helper()
	rate, channels, pcm := readListenWAV(t, wav)
	silent := pcm16WAV(uint32(rate), uint16(channels), make([]int16, len(pcm)))
	digest := voiceSampleDigest(silent)
	original := storedRecording(t, root, wav)
	path := filepath.Join(filepath.Dir(original), strings.Replace(filepath.Base(original), ref.Digest, digest, 1))
	if original == path {
		t.Fatal("fault injection needs the retained WAV path containing its digest")
	}
	requireOK(t, os.WriteFile(path, silent, 0o444))
	db, err := sql.Open("sqlite", filepath.Join(root, ".cue", "catalog.sqlite"))
	requireOK(t, err)
	defer db.Close()
	update, err := db.Exec(`UPDATE voice_generation_events SET digest = ? WHERE voice_id = ? AND digest = ?`,
		digest, ref.Voice, ref.Digest)
	requireOK(t, err)
	rows, err := update.RowsAffected()
	requireOK(t, err)
	if rows != 1 {
		t.Fatalf("expected one damaged permission record, updated %d", rows)
	}
}
