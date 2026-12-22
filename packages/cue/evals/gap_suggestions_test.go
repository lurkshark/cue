package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type gapSuggestion struct {
	Cue    string `json:"cue"`
	After  string `json:"after"`
	Timing string `json:"timing"`
}

type gapSuggestionResult struct {
	Draft       json.RawMessage `json:"draft"`
	Suggestions []gapSuggestion `json:"suggestions"`
	Silences    []gapSilence    `json:"candidate_silences"`
}

type gapSilence struct {
	StartMS int `json:"start_ms"`
	EndMS   int `json:"end_ms"`
}

func Test_CUE_125_SuggestBuildsAnEditableLayeredDraftFromCurrentRecordings(t *testing.T) {
	f := newGapSuggestionScene(t)
	// Two spoken cues share a transcript segment. The estimate for "warning"
	// ends inside a loud PCM region and needs a local audio check before cutting.
	f.bindTranscript(t, f.dialogue)
	result, draft := f.suggest(t)
	if draft.DialogueSHA256 != f.dialogue.Digest {
		t.Errorf("draft dialogue digest = %q, want selected take %q", draft.DialogueSHA256, f.dialogue.Digest)
	}
	want := []gapSuggestion{
		{Cue: "poker", After: "opening"},
		{Cue: "glass", After: "settle"},
		{Cue: "china", After: "warning"},
	}
	if len(result.Suggestions) != len(want) {
		t.Fatalf("want three ordered effect associations, got %+v", result.Suggestions)
	}
	for i, suggestion := range result.Suggestions {
		expected := want[i]
		if suggestion.Cue != expected.Cue || suggestion.After != expected.After {
			t.Errorf("effect association %d = %+v, want %s after %s", i, suggestion, expected.Cue, expected.After)
		}
		if i < 2 && suggestion.Timing == "uncertain" {
			continue
		}
		if suggestion.Timing != "estimated" {
			t.Errorf("effect %s timing = %q, want an estimate grounded in the bound transcript", suggestion.Cue, suggestion.Timing)
		}
		// A cut at either edge of a voiced run is avoided by the fixture's margin.
		// Any quiet cut within the correct inter-line interval is valid.
		quiet := [][2]int{{930, 1180}, {1770, 4400}, {5020, 5480}}[i]
		slot := effectInsert(t, draft, expected.Cue)
		if slot.AtMS <= quiet[0] || slot.AtMS >= quiet[1] {
			t.Errorf("cut for %s at %d ms is outside its quiet inter-line interval %v", expected.Cue, slot.AtMS, quiet)
		}
		if layer := draft.Layers[expected.Cue]; layer.AudioSHA256 != f.sounds[expected.Cue].Digest {
			t.Errorf("layer %s did not bind the selected isolated recording: %+v", expected.Cue, layer)
		}
	}
	room, score := draft.Layers["room"], draft.Layers["score"]
	if room.Anchor != "start" || room.OffsetMS != 0 || room.AudioSHA256 != f.sounds["room"].Digest {
		t.Errorf("room should start at chapter zero using its selected take: %+v", room)
	}
	if (score.Anchor != "start" && score.Anchor != "finish" && score.Gap == "" && score.After == "") ||
		score.AudioSHA256 != f.sounds["score"].Digest {
		t.Errorf("score should use an explicit standalone anchor and its selected take: %+v", score)
	}

	path := writeLayeredDraft(t, result.Draft)
	check := f.check(t, path)
	for id, layer := range check.Layers {
		if layer.Digest != f.sounds[id].Digest {
			t.Errorf("compiled layer %s uses digest %s, want selected recording %s", id, layer.Digest, f.sounds[id].Digest)
		}
	}
	if len(check.SpeechSpans) != 0 {
		t.Errorf("transcript estimates became confirmed speech spans: %+v", check.SpeechSpans)
	}
	f.render(t, path, check)
}

func Test_CUE_126_UntimedSuggestionsStayUncertainAndHonorManualTemplate(t *testing.T) {
	f := newGapSuggestionScene(t)
	// A transcript available for a different take supplies no evidence about
	// the selected performance, even when its text matches the script.
	f.bindTranscript(t, f.alternate)
	before := assertTranscriptReviewState(t, f.current, f.dialogue, func(args ...string) commandResult {
		return f.call(t, args...)
	})
	first, _ := f.suggest(t)
	if len(first.Suggestions) != 3 {
		t.Fatalf("want timing status for all three effects, got %+v", first.Suggestions)
	}
	for _, entry := range first.Suggestions {
		if entry.Timing != "uncertain" {
			t.Errorf("timing without evidence for %s = %q, want uncertain", entry.Cue, entry.Timing)
		}
	}
	for _, candidate := range first.Silences {
		if candidate.StartMS < 0 || candidate.StartMS >= candidate.EndMS || candidate.EndMS > f.dialogue.DurationMS {
			t.Fatalf("invalid candidate silence %+v", candidate)
		}
		for _, speech := range gapSceneSpeech {
			if candidate.StartMS < speech.end && speech.start < candidate.EndMS {
				t.Errorf("candidate silence %+v overlaps audible source dialogue [%d,%d)", candidate, speech.start, speech.end)
			}
		}
	}
	for _, point := range []int{1040, 2900, 5250} {
		if !slices.ContainsFunc(first.Silences, func(s gapSilence) bool {
			return s.StartMS <= point && point < s.EndMS
		}) {
			t.Errorf("expected a silence candidate around %d ms, got %+v", point, first.Silences)
		}
	}

	previous := writeLayeredDraft(t, first.Draft)
	previousBytes, err := os.ReadFile(previous)
	requireOK(t, err)

	template := f.draft()
	override := layeredGap{Name: "director-cut", AtMS: 1060, Effects: []string{"poker"}, HoldMS: new(83)}
	poker := layeredLayer{AudioSHA256: f.sounds["poker"].Digest, OffsetMS: 27, GainDB: -4}
	template.Gaps = []layeredGap{override}
	template.Layers["poker"] = poker
	path := writeLayeredDraft(t, template)
	templateBytes, err := os.ReadFile(path)
	requireOK(t, err)
	manual, draft := f.suggest(t, path)
	if got := effectInsert(t, draft, "poker"); !reflect.DeepEqual(got, override) || !reflect.DeepEqual(draft.Layers["poker"], poker) {
		t.Errorf("manual cut or layer settings changed: gap %+v, layer %+v", got, draft.Layers["poker"])
	}
	if !slices.Contains(manual.Suggestions, gapSuggestion{Cue: "poker", After: "opening", Timing: "explicit"}) {
		t.Errorf("manual override provenance missing: %+v", manual.Suggestions)
	}
	check := f.check(t, writeLayeredDraft(t, manual.Draft))
	if len(check.SpeechSpans) != 0 {
		t.Errorf("manual draft timing became verified line anchors: %+v", check.SpeechSpans)
	}

	stale := template
	stale.DialogueSHA256 = f.alternate.Digest
	assertMixRejection(t, f.call(t, "suggest", "01", writeLayeredDraft(t, stale)), "STALE_AUDIO_SOURCE", f.dialogue.Ref)
	stale = template
	stale.Layers["poker"] = layeredLayer{AudioSHA256: f.alternateEffect.Digest}
	assertMixRejection(t, f.call(t, "suggest", "01", writeLayeredDraft(t, stale)), "STALE_AUDIO_SOURCE", "poker")

	for file, want := range map[string][]byte{previous: previousBytes, path: templateBytes} {
		got, err := os.ReadFile(file)
		requireOK(t, err)
		if !slices.Equal(got, want) {
			t.Errorf("suggest changed existing draft %s", file)
		}
	}
	after := assertTranscriptReviewState(t, f.current, f.dialogue, func(args ...string) commandResult {
		return f.call(t, args...)
	})
	assertTranscriptVerdictUnchanged(t, before, after)
}

type gapAuditionWindow struct {
	mixAudition
	Cue string `json:"cue"`
}

type gapAuditionResult struct {
	Draft   json.RawMessage     `json:"draft"`
	Windows []gapAuditionWindow `json:"windows"`
}

func Test_CUE_127_AuditionReturnsOrderedContextThatMatchesTheFullRender(t *testing.T) {
	f := newGapSuggestionScene(t)
	draft := f.auditionDraft(t)
	path := writeLayeredDraft(t, draft)
	report := f.check(t, path)
	pcm := f.render(t, path, report)

	all := f.audition(t, path)
	var cues []string
	for _, window := range all.Windows {
		cues = append(cues, window.Cue)
		f.assertWindow(t, window, report, pcm)
	}
	if want := []string{"room", "poker", "glass", "china", "score"}; !slices.Equal(cues, want) {
		t.Errorf("audition cue order = %v, want %v", cues, want)
	}

	window := requireGapWindow(t, f.audition(t, path, "china"), "china")
	layer := report.Layers["china"]
	if window.OutputStart >= layer.StartFrame || window.OutputEnd <= layer.DirectEndFrame {
		t.Errorf("cue audition should include context on both sides of %s, got [%d,%d)", window.Cue, window.OutputStart, window.OutputEnd)
	}
	f.assertWindow(t, window, report, pcm)
}

func Test_CUE_127_RefinementsChangeOnlyTheirRequestedInputAndRebaseSpeechOnce(t *testing.T) {
	f := newGapSuggestionScene(t)
	base := f.auditionDraft(t)
	path := writeLayeredDraft(t, base)
	original, err := os.ReadFile(path)
	requireOK(t, err)
	before := f.check(t, path)
	originalPCM := f.render(t, path, before)
	for _, tc := range []struct {
		flag, value string
		change      func(*layeredDraft)
		deltaMS     int
	}{
		{"--at-ms", "1100", func(d *layeredDraft) { d.Gaps[0].AtMS = 1100 }, 0},
		{"--hold-ms", "120", func(d *layeredDraft) { d.Gaps[0].HoldMS = new(120) }, 45},
		{"--offset-ms", "82", func(d *layeredDraft) {
			layer := d.Layers["poker"]
			layer.OffsetMS = 82
			d.Layers["poker"] = layer
		}, 52},
		{"--gain-db", "-8.5", func(d *layeredDraft) {
			layer := d.Layers["poker"]
			layer.GainDB = -8.5
			d.Layers["poker"] = layer
		}, 0},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			var want layeredDraft
			requireOK(t, json.Unmarshal(original, &want))
			tc.change(&want)
			result := f.audition(t, path, "poker", tc.flag, tc.value)
			window := requireGapWindow(t, result, "poker")
			var got layeredDraft
			requireOK(t, json.Unmarshal(result.Draft, &got))
			if !reflect.DeepEqual(got, want) {
				gotJSON, _ := json.Marshal(got)
				wantJSON, _ := json.Marshal(want)
				t.Errorf("refinement must affect only its requested setting\ngot  %s\nwant %s", gotJSON, wantJSON)
			}
			refinedPath := writeLayeredDraft(t, result.Draft)
			after := f.check(t, refinedPath)
			f.assertShift(t, want, before, after, tc.deltaMS)
			pcm := f.render(t, refinedPath, after)
			if slices.Equal(pcm, originalPCM) {
				t.Error("refinement should change the rendered audio")
			}
			f.assertWindow(t, window, after, pcm)
		})
	}

	t.Run("trim an isolated recording in a separate draft", func(t *testing.T) {
		var trimmed layeredDraft
		requireOK(t, json.Unmarshal(original, &trimmed))
		poker := trimmed.Layers["poker"]
		poker.TrimEndMS += 40
		trimmed.Layers["poker"] = poker
		trimmedPath := writeLayeredDraft(t, trimmed)
		after := f.check(t, trimmedPath)
		f.assertShift(t, trimmed, before, after, -40)
		window := requireGapWindow(t, f.audition(t, trimmedPath, "poker"), "poker")
		f.assertWindow(t, window, after, f.render(t, trimmedPath, after))
	})

	// An override through voiced material is still subject to the layered cut checks.
	assertMixRejection(t, f.call(t, "audition", "01", path, "poker", "--at-ms", "500"), "INVALID_MIX_DRAFT", "fire")
	got, err := os.ReadFile(path)
	requireOK(t, err)
	if !slices.Equal(got, original) {
		t.Error("audition overwrote its input draft")
	}
	window := requireGapWindow(t, f.audition(t, path, "poker"), "poker")
	f.assertWindow(t, window, before, originalPCM)
}

type gapSuggestionScene struct {
	layeredFixture
	sounds          map[string]recordingView
	alternate       recordingView
	alternateEffect recordingView
}

var gapSceneSpeech = []struct {
	cue, text  string
	start, end int
}{
	{"opening", "The fire burns low.", 400, 930},
	{"settle", "Come and sit here by the hearth.", 1180, 1770},
	{"warning", "Mind the cups on the tray.", 4400, 5020},
	{"closing", "Leave them by the door.", 5480, 6100},
}

func newGapSuggestionScene(t *testing.T) gapSuggestionScene {
	t.Helper()
	root, current, source := sceneBookProject(t, "layered-scene@1")
	doc := readyScene(source)
	doc.Cues, doc.Turns = nil, nil
	wind := layeredSoundCue("room", "ambience")
	wind.DurationMS = 480
	doc.Cues = append(doc.Cues, wind)
	dialogue := make([]int16, 2*layeredFrame(7400)+2)
	pauseAt := 2900
	for i, speech := range gapSceneSpeech {
		doc.Cues = append(doc.Cues, spokenCue(speech.cue, "dispatcher", speech.text))
		doc.Turns = append(doc.Turns, sceneTurn{Cue: speech.cue, Delivery: "Quiet but clear."})
		// Opposite stereo polarities make a mono-only silence check unreliable.
		for frame := layeredFrame(speech.start); frame < layeredFrame(speech.end); frame++ {
			sample := int16(2400 + 800*i + frame%83)
			dialogue[2*frame], dialogue[2*frame+1] = sample, -sample
		}
		if i < 3 {
			doc.Cues = append(doc.Cues, layeredSoundCue([]string{"poker", "glass", "china"}[i], "sfx"))
		}
		if i == 1 {
			doc.Cues = append(doc.Cues, sceneCue{ID: "wait", Kind: "pause", Description: "A fixed pause", StartMS: &pauseAt, DurationMS: 140})
		}
	}
	doc.Cues = append(doc.Cues, layeredSoundCue("score", "music"))
	f := gapSuggestionScene{
		layeredFixture: layeredFixture{root: root, current: writeBookScene(t, current, "01", doc)},
		sounds:         make(map[string]recordingView),
	}
	f.dialogue = f.importTake(t, "performance", "selected-dialogue", dialogue)
	f.alternate = f.importTake(t, "performance", "other-dialogue", slices.Repeat([]int16{5500, 3200}, layeredFrame(7300)))
	for i, sound := range []struct {
		id       string
		duration int
	}{{"room", 480}, {"poker", 200}, {"glass", 140}, {"china", 150}, {"score", 350}} {
		sample := int16(1100 + 500*i)
		pcm := slices.Repeat([]int16{sample, -sample / 3}, layeredFrame(sound.duration))
		f.sounds[sound.id] = f.importTake(t, sound.id, sound.id+"-selected", pcm)
	}
	f.alternateEffect = f.importTake(t, "poker", "other-poker", slices.Repeat([]int16{1200, 5500}, layeredFrame(320)))
	return f
}

func (f *gapSuggestionScene) bindTranscript(t *testing.T, take recordingView) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "cue transcript.json")
	writeTranscript(t, file, take.Digest,
		transcriptSegment{380, 1800, gapSceneSpeech[0].text + " " + gapSceneSpeech[1].text},
		transcriptSegment{4350, 4950, gapSceneSpeech[2].text},
		transcriptSegment{5450, 6160, gapSceneSpeech[3].text},
	)
	result := f.call(t, "import", "transcript", file, "--take", strings.TrimPrefix(take.Ref, "take:"))
	alignmentRef(t, f.current, result)
	f.current = result.projectIdentity
}

func (f gapSuggestionScene) suggest(t *testing.T, template ...string) (gapSuggestionResult, layeredDraft) {
	t.Helper()
	result := f.call(t, append([]string{"suggest", "01"}, template...)...)
	assertLedgerSuccess(t, result, f.current)
	var suggestion gapSuggestionResult
	requireOK(t, json.Unmarshal(result.body, &suggestion))
	var draft layeredDraft
	requireOK(t, json.Unmarshal(suggestion.Draft, &draft))
	if draft.Version != 1 || draft.DialogueSHA256 == "" {
		t.Fatalf("want a versioned editable layered draft, got %s", suggestion.Draft)
	}
	return suggestion, draft
}

func effectInsert(t *testing.T, draft layeredDraft, cue string) layeredGap {
	t.Helper()
	for _, gap := range draft.Gaps {
		if slices.Contains(gap.Effects, cue) {
			return gap
		}
	}
	t.Fatalf("want an insert gap for %s, got %+v", cue, draft.Gaps)
	return layeredGap{}
}

func (f *gapSuggestionScene) auditionDraft(t *testing.T) layeredDraft {
	t.Helper()
	for _, speech := range gapSceneSpeech {
		result := f.call(t, "mark", f.dialogue.Ref, speech.cue, strconv.Itoa(speech.start), strconv.Itoa(speech.end),
			"--sha", f.dialogue.Digest)
		f.current = assertSceneWrite(t, f.current, result)
	}
	draft := f.draft()
	draft.LeadInMS, draft.TailMS = 35, 55
	draft.Gaps = []layeredGap{
		{Name: "fire", AtMS: 1040, Effects: []string{"poker", "glass"}, HoldMS: new(75)},
		{Name: "wait", AtMS: 2900, DurationMS: 140},
		{Name: "dishes", AtMS: 5250, Effects: []string{"china"}, HoldMS: new(60)},
	}
	draft.Layers = map[string]layeredLayer{
		"room":  {AudioSHA256: f.sounds["room"].Digest, Anchor: "start"},
		"poker": {AudioSHA256: f.sounds["poker"].Digest, OffsetMS: 30, TrimStartMS: 10, TrimEndMS: 20, GainDB: -2},
		"glass": {AudioSHA256: f.sounds["glass"].Digest, OffsetMS: 20},
		"china": {AudioSHA256: f.sounds["china"].Digest, OffsetMS: 40},
		"score": {AudioSHA256: f.sounds["score"].Digest, Anchor: "finish"},
	}
	return draft
}

func (f gapSuggestionScene) audition(t *testing.T, path string, args ...string) gapAuditionResult {
	t.Helper()
	result := f.call(t, append([]string{"audition", "01", path}, args...)...)
	assertLedgerSuccess(t, result, f.current)
	var audition gapAuditionResult
	requireOK(t, json.Unmarshal(result.body, &audition))
	return audition
}

func requireGapWindow(t *testing.T, result gapAuditionResult, cue string) gapAuditionWindow {
	t.Helper()
	if len(result.Windows) != 1 || result.Windows[0].Cue != cue {
		t.Fatalf("want one audition window for %s, got %d windows", cue, len(result.Windows))
	}
	return result.Windows[0]
}

func (f gapSuggestionScene) assertWindow(t *testing.T, window gapAuditionWindow, report layeredReport, pcm []int16) {
	t.Helper()
	start, end := window.OutputStart, window.OutputEnd
	layer, ok := report.Layers[window.Cue]
	if !ok || start < 0 || end <= start || end > len(pcm)/2 || end-start > layeredFrame(3500) ||
		start > layer.StartFrame || end < layer.DirectEndFrame {
		t.Fatalf("bad contextual bounds [%d,%d) for %s at [%d,%d)", start, end, window.Cue, layer.StartFrame, layer.DirectEndFrame)
	}
	var wav []byte
	if window.Handle != "" {
		path := filepath.Join(t.TempDir(), "cue window.wav")
		assertLedgerSuccess(t, f.call(t, "listen", window.Handle, "--out", path), f.current)
		var err error
		wav, err = os.ReadFile(path)
		requireOK(t, err)
	} else {
		wav = listenAudioURL(t, window.AudioURL)
	}
	assertListenStereo(t, wav, pcm[2*start:2*end])
}

func (f gapSuggestionScene) assertShift(t *testing.T, draft layeredDraft, before, after layeredReport, deltaMS int) {
	t.Helper()
	m := layeredFrame
	delta := m(deltaMS)
	fireAt := draft.Gaps[0].AtMS
	fireDuration := m(435 + deltaMS)
	fireStart := m(draft.LeadInMS + fireAt)
	assertLayeredGap(t, after, 0, "fire", m(fireAt), fireStart, fireStart+fireDuration)
	waitStart := m(2900+draft.LeadInMS) + fireDuration
	assertLayeredGap(t, after, 1, "wait", m(2900), waitStart, waitStart+m(140))
	dishStart := m(5250+draft.LeadInMS+140) + fireDuration
	assertLayeredGap(t, after, 2, "dishes", m(5250), dishStart, dishStart+m(250))

	shiftMS := []int{35, 35 + 435 + deltaMS, 35 + 435 + deltaMS + 140, 35 + 435 + deltaMS + 140 + 250}
	for i, speech := range gapSceneSpeech {
		assertLayeredSpeech(t, after, speech.cue, m(speech.start+shiftMS[i]), m(speech.end+shiftMS[i]))
	}
	poker := draft.Layers["poker"]
	pokerStart := fireStart + m(poker.OffsetMS)
	pokerEnd := pokerStart + m(200-poker.TrimStartMS-poker.TrimEndMS)
	assertLayeredLayer(t, after, "poker", f.sounds["poker"], m(poker.TrimStartMS), m(200-poker.TrimEndMS), pokerStart, pokerEnd, pokerEnd)
	glassStart := pokerEnd + m(20)
	assertLayeredLayer(t, after, "glass", f.sounds["glass"], 0, m(140), glassStart, glassStart+m(140), glassStart+m(140))
	if after.Frames-before.Frames != delta {
		t.Errorf("changing one insert should change render duration by %d frames once, got %d", delta, after.Frames-before.Frames)
	}
}
