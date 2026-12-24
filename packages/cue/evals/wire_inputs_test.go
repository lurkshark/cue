package evals_test

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func Test_CUE_184_OpenRouterWirePresets(t *testing.T) {
	t.Run("integrated-scene", func(t *testing.T) {
		assertWirePreset(t, "integrated-scene@1", "openrouter", false)
	})
	t.Run("layered-scene", func(t *testing.T) {
		assertWirePreset(t, "layered-scene@1", "openrouter", true)
	})
}

func Test_CUE_185_FalWirePresets(t *testing.T) {
	t.Run("integrated-fal", func(t *testing.T) {
		assertWirePreset(t, "integrated-fal@1", "fal", false)
	})
	t.Run("layered-fal", func(t *testing.T) {
		assertWirePreset(t, "layered-fal@1", "fal", true)
	})
}

func assertWirePreset(t *testing.T, preset, seedVia string, layered bool) {
	t.Helper()
	f := newWireScene(t, preset)
	dispatcher := f.permit(t, "dispatcher", 2*reelRate, 2400)
	pilot := f.permit(t, "pilot", 3*reelRate, 3700)
	f.permit(t, "spare", 2*reelRate, 4800)
	f.attach(t, "pilot", "listening", wireReferenceWAV(2*reelRate, 5900))
	f.save(t)
	wantIDs := []string{"performance"}
	if layered {
		wantIDs = append(wantIDs, "room", "bell")
	}
	creative := f.creativeJobs(t, wantIDs...)
	if layered {
		var voices []string
		for _, turn := range creative[0].Turns {
			voices = append(voices, turn.Voice)
		}
		wantVoices := []string{dramaPilotID, dramaDispatcherID, dramaPilotID}
		if !slices.Equal(voices, wantVoices) {
			t.Fatalf("Drama fixture speaks in order %v, want %v", voices, wantVoices)
		}
	}
	before := snapshotTree(t, f.root)
	wires := f.export(t, "01", wantIDs...)
	for i, request := range creative {
		via := seedVia
		var refs [][]byte
		if request.Job == "performance" {
			if layered {
				via = "openrouter"
			} else {
				refs = [][]byte{pilot, dispatcher}
			}
		}
		assertWireJob(t, wires[i], request, via, refs)
	}
	assertTree(t, f.root, before)
}

func Test_CUE_184_OpenRouterWireAuditions(t *testing.T) {
	assertWireAuditions(t, "layered-scene@1", "openrouter")
}

func Test_CUE_185_FalWireAuditions(t *testing.T) {
	assertWireAuditions(t, "layered-fal@1", "fal")
}

func assertWireAuditions(t *testing.T, preset, via string) {
	t.Helper()
	f := newWireScene(t, preset)
	pilot := f.permit(t, "pilot", 2*reelRate, 3700)
	f.permit(t, "dispatcher", 3*reelRate, 2400)
	f.attach(t, "pilot", "listening", wireReferenceWAV(2*reelRate, 5900))
	f.save(t)
	const cueID = "opening"
	draft := sceneDocument{Title: "Uncast reading", Source: f.doc.Source, Draft: true,
		Cues: []sceneCue{{ID: cueID, Kind: "dialogue", Text: castingLine}}}
	f.current = writeBookScene(t, f.current, "02", draft)
	for _, tc := range []struct {
		job  string
		args []string
		refs [][]byte
	}{
		{"audition", []string{"cast", "02", cueID, castingDirection}, nil},
		{"test-line", []string{"test-line", "01", cueID}, [][]byte{pilot}},
	} {
		t.Run(tc.job, func(t *testing.T) {
			quote := (&castingFixture{quoteHost: f.host, current: f.current}).inspectQuote(t, f.call(t, tc.args...), false)
			var creative layeredJob
			requireOK(t, json.Unmarshal(quote.Request, &creative))
			if creative.Job != tc.job || strings.TrimSpace(creative.Prompt) == "" {
				t.Fatalf("expected a frozen %s request with a prompt", tc.job)
			}
			before := snapshotTree(t, f.root)
			wire := f.export(t, quote.Quote, tc.job)
			assertWireJob(t, wire[0], creative, via, tc.refs)
			assertTree(t, f.root, before)
		})
	}
}

func Test_CUE_185_FalWireReferenceCount(t *testing.T) {
	f := newWireScene(t, "integrated-fal@1")
	pilot := f.permit(t, "pilot", 2*reelRate, 1700)
	dispatcher := f.permit(t, "dispatcher", 2*reelRate, 2400)
	ordered := [][]byte{pilot, dispatcher}
	for i := 3; i <= 6; i++ {
		ordered = append(ordered, f.addSpeaker(t, i))
	}
	f.save(t)
	t.Run("six permitted speakers", func(t *testing.T) {
		assertFalPerformance(t, f, ordered...)
	})
	f.addSpeaker(t, 7)
	f.save(t)
	f.reject(t)
}

func Test_CUE_185_FalWireReferenceDuration(t *testing.T) {
	f := newWireScene(t, "integrated-fal@1")
	pilot := f.permit(t, "pilot", 2*reelRate, 1700)
	dispatcher := f.permit(t, "dispatcher", 30*reelRate, 2400)
	f.save(t)
	t.Run("inclusive bounds", func(t *testing.T) {
		assertFalPerformance(t, f, pilot, dispatcher)
	})
	f.permit(t, "pilot", 2*reelRate-1, 1700)
	f.reject(t)
	f.permit(t, "pilot", 2*reelRate, 1700)
	f.permit(t, "dispatcher", 30*reelRate+1, 2400)
	f.reject(t)
}

func Test_CUE_185_FalWireReferenceBytes(t *testing.T) {
	const maxBytes = 15_000_000
	for _, size := range []int{maxBytes, maxBytes + 2} {
		t.Run(fmt.Sprintf("%d-byte WAV", size), func(t *testing.T) {
			f := newWireScene(t, "integrated-fal@1")
			pilot := f.permit(t, "pilot", 2*reelRate, 1700)
			dispatcher := f.permit(t, "dispatcher", 2*reelRate, 2400)
			f.save(t)
			padded := f.padRetainedReference(t, "pilot", pilot, size)
			if size == maxBytes {
				assertFalPerformance(t, f, padded, dispatcher)
			} else {
				f.reject(t)
			}
		})
	}
}

func Test_CUE_185_RejectsIncompatibleFalRoutes(t *testing.T) {
	root, current, _ := sceneBookProject(t, "layered-fal@1")
	wrongModel := integratedStrategyFixture()
	wrongModel.Performance.Via = "fal"
	wrongAdapter := wrongModel
	wrongAdapter.Performance.Model = strategyFalModel
	wrongAdapter.Performance.Adapter = "drama"
	for _, tc := range []struct {
		name string
		def  strategyDefinition
	}{
		{"wrong-model", wrongModel},
		{"wrong-adapter", wrongAdapter},
	} {
		id := tc.name + "@1"
		result := runStrategyCommand(t, "", "--project", root, "import", "strategy", writeStrategyFile(t, t.TempDir(), tc.def), "--id", id)
		assertPlaybackFailure(t, result, "INVALID_STRATEGY")
		assertSceneErrorSubject(t, result, id)
		assertProjectResult(t, runStrategyCommand(t, "", "--project", root, "status"), current)
	}
}

type wireSceneFixture struct {
	root    string
	current projectIdentity
	doc     sceneDocument
	host    *quoteHost
}

func newWireScene(t *testing.T, preset string) *wireSceneFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, preset)
	f := &wireSceneFixture{root: root, current: current, host: newQuoteHost(t, root)}
	dispatcher := dispatcherCard
	dispatcher.FishID = dramaDispatcherID
	path := filepath.Join(t.TempDir(), "dispatcher.json")
	writeVoiceCard(t, path, dispatcher)
	f.current = assertSceneWrite(t, f.current, f.call(t, "import", "voice", path, "--id", "dispatcher", "--base", f.current.Revision))
	f.addVoice(t, "pilot", dramaPilotID)
	f.addVoice(t, "spare", "synthetic-fish-spare")
	f.doc = readyScene(source)
	f.doc.Cues = []sceneCue{
		{ID: "room", Kind: "ambience", Description: "Water laps at the pier", DurationMS: 4200},
		spokenCue("opening", "pilot", "Listen closely, the bell is ringing now."),
		{ID: "bell", Kind: "sfx", Description: "A single bronze bell", DurationMS: 875},
		spokenCue("reply", "dispatcher", "I heard it—don’t move."),
		{ID: "hold", Kind: "pause", Description: "Wait for the echo", DurationMS: 330},
		spokenCue("closing", "pilot", "It has gone quiet again."),
		{ID: "score", Kind: "music", Description: "Cello over the credits", DurationMS: 1000},
	}
	f.doc.Turns = []sceneTurn{
		{Cue: "closing", Delivery: "Ease off the last syllable."},
		{Cue: "reply", Delivery: "Keep the warning low."},
		{Cue: "opening", Delivery: "Start under your breath."},
	}
	return f
}

func (f *wireSceneFixture) call(t *testing.T, args ...string) commandResult {
	t.Helper()
	return f.host.call(t, "", args...)
}

func (f *wireSceneFixture) addVoice(t *testing.T, id, fishID string) {
	t.Helper()
	card := voiceCard{Name: "Performer " + id, Direction: "Speak clearly and quietly.", FishID: fishID}
	path := filepath.Join(t.TempDir(), "voice.json")
	writeVoiceCard(t, path, card)
	f.current, _ = importVoice(t, f.current, path, id, card)
}

func (f *wireSceneFixture) addSpeaker(t *testing.T, index int) []byte {
	t.Helper()
	id := fmt.Sprintf("crew-%d", index)
	f.addVoice(t, id, "synthetic-fish-"+id)
	f.doc.Cues = append(f.doc.Cues, spokenCue(id, id, "Keep a lookout for the signal."))
	f.doc.Turns = append(f.doc.Turns, sceneTurn{Cue: id, Delivery: "Call out softly."})
	return f.permit(t, id, 2*reelRate, int16(2500+index*100))
}

func (f *wireSceneFixture) permit(t *testing.T, voice string, frames int, amp int16) []byte {
	t.Helper()
	wav := wireReferenceWAV(frames, amp)
	f.attach(t, voice, "generation", wav)
	return wav
}

func wireReferenceWAV(frames int, amp int16) []byte {
	pcm := slices.Repeat([]int16{amp, -amp / 2}, frames)
	return pcm16WAV(reelRate, 2, pcm)
}

func (f *wireSceneFixture) attach(t *testing.T, voice, purpose string, wav []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.wav")
	requireOK(t, os.WriteFile(path, wav, 0o600))
	args := []string{"reference", path, "--voice", voice, "--purpose", purpose}
	if purpose == "generation" {
		args = append(args, "--permit-generation")
	}
	f.current = assertSceneWrite(t, f.current, f.call(t, args...))
	requireOK(t, os.Remove(path))
}

func (f *wireSceneFixture) save(t *testing.T) {
	t.Helper()
	f.current = writeBookScene(t, f.current, "01", f.doc, "--base", f.current.Revision)
}

// A normally attached WAV is canonical 48 kHz stereo PCM16, so an in-range
// clip cannot independently exceed 15 MB. Model a retained WAV with a valid
// ancillary RIFF chunk and a matching permission digest to exercise that limit.
func (f *wireSceneFixture) padRetainedReference(t *testing.T, voice string, original []byte, size int) []byte {
	t.Helper()
	_, _, samples := readListenWAV(t, original)
	format, data := pcm16Chunks(reelRate, 2, samples)
	padded := riffWAV(format, wavChunk{"JUNK", make([]byte, size-len(original)-8)}, data)
	priorDigest, digest := voiceSampleDigest(original), voiceSampleDigest(padded)
	path := storedRecording(t, f.root, original)
	paddedPath := strings.Replace(path, priorDigest, digest, 1)
	if path == paddedPath || len(padded) != size {
		t.Fatal("fixture needs a digest-addressed WAV at the requested byte size")
	}
	requireOK(t, os.WriteFile(paddedPath, padded, 0o600))
	db, err := sql.Open("sqlite", filepath.Join(f.root, ".cue", "catalog.sqlite"))
	requireOK(t, err)
	defer db.Close()
	update, err := db.Exec(`UPDATE voice_generation_events SET digest = ? WHERE voice_id = ? AND digest = ?`, digest, voice, priorDigest)
	requireOK(t, err)
	rows, err := update.RowsAffected()
	requireOK(t, err)
	if rows != 1 {
		t.Fatalf("fixture changed %d generation bindings, want one", rows)
	}
	return padded
}

func (f *wireSceneFixture) creativeJobs(t *testing.T, wantIDs ...string) []layeredJob {
	t.Helper()
	result := f.call(t, "prompts", "01")
	assertLedgerSuccess(t, result, f.current)
	var view struct{ Jobs []layeredJob }
	requireOK(t, json.Unmarshal(result.body, &view))
	result = f.call(t, "plan", "01")
	assertLedgerSuccess(t, result, f.current)
	var plan struct{ Jobs []layeredJob }
	requireOK(t, json.Unmarshal(result.body, &plan))
	if len(view.Jobs) != len(wantIDs) || len(plan.Jobs) != len(wantIDs) {
		t.Fatalf("prompts returned %d jobs and plan returned %d, want %v", len(view.Jobs), len(plan.Jobs), wantIDs)
	}
	for i, id := range wantIDs {
		job, planned := &view.Jobs[i], plan.Jobs[i]
		if job.Job != id || planned.Job != id || planned.RequestDigest == "" || (job.Prompt == "" && len(job.Turns) == 0) {
			t.Fatalf("expected model inputs and a planned fingerprint for %s at position %d", id, i+1)
		}
		job.RequestDigest = planned.RequestDigest
	}
	return view.Jobs
}

type wireExportJob struct {
	Job           string          `json:"job"`
	RequestDigest string          `json:"request_digest"`
	Via           string          `json:"via"`
	Endpoint      string          `json:"endpoint"`
	Body          json.RawMessage `json:"body"`
}

func (f *wireSceneFixture) export(t *testing.T, selector string, wantIDs ...string) []wireExportJob {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wire.json")
	result := f.call(t, "compile", selector, "--wire", "--out", path)
	assertInterviewSuccess(t, result, f.current.Project)
	assertProjectResult(t, result, f.current)
	body, err := os.ReadFile(path)
	requireOK(t, err)
	var file struct {
		projectIdentity
		Jobs []wireExportJob
	}
	requireOK(t, json.Unmarshal(body, &file))
	if file.projectIdentity != f.current {
		t.Errorf("wire export identity = %+v, want %+v", file.projectIdentity, f.current)
	}
	var ids []string
	for _, job := range file.Jobs {
		ids = append(ids, job.Job)
	}
	if !slices.Equal(ids, wantIDs) {
		t.Fatalf("wire job order = %v, want %v", ids, wantIDs)
	}
	var receipt struct{ Jobs []map[string]json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	for _, job := range receipt.Jobs {
		if _, exists := job["body"]; exists {
			t.Error("compile stdout disclosed a complete provider body")
		}
	}
	return file.Jobs
}

func (f *wireSceneFixture) reject(t *testing.T) {
	t.Helper()
	f.creativeJobs(t, "performance")
	path := filepath.Join(t.TempDir(), "rejected.json")
	result := f.call(t, "compile", "01", "--wire", "--out", path)
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" {
		t.Errorf("wire compilation must reject the fal reference, got %s", result.body)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("rejected compilation must leave the destination absent, stat error = %v", err)
	}
	assertProjectResult(t, f.call(t, "status"), f.current)
}

func assertFalPerformance(t *testing.T, f *wireSceneFixture, refs ...[]byte) {
	t.Helper()
	creative := f.creativeJobs(t, "performance")
	wire := f.export(t, "01", "performance")
	assertWireJob(t, wire[0], creative[0], "fal", refs)
}

func assertWireJob(t *testing.T, wire wireExportJob, creative layeredJob, via string, wavs [][]byte) {
	t.Helper()
	if wire.Via != via || creative.RequestDigest == "" || wire.RequestDigest != creative.RequestDigest {
		t.Errorf("%s wire route/fingerprint = %s/%s, want %s/%s", wire.Job, wire.Via, wire.RequestDigest, via, creative.RequestDigest)
	}
	if via == "fal" && wire.Endpoint != strategyFalModel {
		t.Errorf("%s fal endpoint = %q, want %q", wire.Job, wire.Endpoint, strategyFalModel)
	}
	var body map[string]json.RawMessage
	requireOK(t, json.Unmarshal(wire.Body, &body))
	if via == "fal" {
		wantKeys := []string{"prompt", "output_format"}
		if len(wavs) > 0 {
			wantKeys = append(wantKeys, "audio_urls")
			var urls []string
			requireOK(t, json.Unmarshal(body["audio_urls"], &urls))
			assertWireWAVs(t, urls, wavs)
		}
		assertWireKeys(t, body, wantKeys...)
		assertWireString(t, body, "prompt", creative.Prompt)
		assertWireString(t, body, "output_format", "mp3")
		return
	}
	wantKeys := []string{"model", "input", "response_format", "provider"}
	if len(wavs) > 0 {
		wantKeys = append(wantKeys, "input_references")
		var refs []map[string]json.RawMessage
		requireOK(t, json.Unmarshal(body["input_references"], &refs))
		var urls []string
		for _, ref := range refs {
			assertWireKeys(t, ref, "type", "input_audio")
			assertWireString(t, ref, "type", "input_audio")
			var audio map[string]json.RawMessage
			requireOK(t, json.Unmarshal(ref["input_audio"], &audio))
			assertWireKeys(t, audio, "data")
			var uri string
			requireOK(t, json.Unmarshal(audio["data"], &uri))
			urls = append(urls, uri)
		}
		assertWireWAVs(t, urls, wavs)
	}
	assertWireKeys(t, body, wantKeys...)
	assertWireString(t, body, "response_format", "mp3")
	model, supplier := strategySeedModel, "bytedance"
	if len(creative.Turns) == 0 {
		assertWireString(t, body, "input", creative.Prompt)
	} else {
		model, supplier = strategyDramaModel, "fish-audio"
		var turns []map[string]json.RawMessage
		requireOK(t, json.Unmarshal(body["input"], &turns))
		if len(turns) != len(creative.Turns) {
			t.Fatalf("Drama input has %d turns, want %d", len(turns), len(creative.Turns))
		}
		for i, turn := range turns {
			assertWireKeys(t, turn, "voice", "text")
			assertWireString(t, turn, "voice", creative.Turns[i].Voice)
			assertWireString(t, turn, "text", creative.Turns[i].Text)
		}
	}
	assertWireString(t, body, "model", model)
	var provider map[string]json.RawMessage
	requireOK(t, json.Unmarshal(body["provider"], &provider))
	assertWireKeys(t, provider, "only")
	var only []string
	requireOK(t, json.Unmarshal(provider["only"], &only))
	if !slices.Equal(only, []string{supplier}) {
		t.Errorf("provider.only = %v, want [%s]", only, supplier)
	}
}

func assertWireKeys(t *testing.T, object map[string]json.RawMessage, want ...string) {
	t.Helper()
	got := slices.Sorted(maps.Keys(object))
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("JSON object has keys %v, want %v", got, want)
	}
}

func assertWireString(t *testing.T, object map[string]json.RawMessage, key, want string) {
	t.Helper()
	var value *string
	requireOK(t, json.Unmarshal(object[key], &value))
	if value == nil || *value != want {
		t.Errorf("%s = %s, want JSON string %q", key, object[key], want)
	}
}

func assertWireWAVs(t *testing.T, urls []string, want [][]byte) {
	t.Helper()
	if len(urls) != len(want) {
		t.Fatalf("wire body has %d reference URLs, want %d", len(urls), len(want))
	}
	for i, url := range urls {
		encoded, ok := strings.CutPrefix(url, "data:audio/wav;base64,")
		if !ok {
			t.Fatalf("reference %d must be an audio/wav base64 data URI", i+1)
		}
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		requireOK(t, err)
		if !bytes.Equal(decoded, want[i]) {
			t.Errorf("reference %d decoded WAV digest = %s, want %s", i+1, voiceSampleDigest(decoded), voiceSampleDigest(want[i]))
		}
	}
}
