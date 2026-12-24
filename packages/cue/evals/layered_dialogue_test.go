package evals_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
)

type layeredDraft struct {
	Version        int                     `json:"version"`
	DialogueSHA256 string                  `json:"dialogue_sha256"`
	LeadInMS       int                     `json:"lead_in_ms,omitempty"`
	Gaps           []layeredGap            `json:"gaps"`
	Layers         map[string]layeredLayer `json:"layers"`
	TailMS         int                     `json:"tail_ms,omitempty"`
}

type layeredGap struct {
	Name       string   `json:"name"`
	AtMS       int      `json:"at_ms"`
	DurationMS int      `json:"duration_ms,omitempty"`
	FadeMS     int      `json:"fade_ms,omitempty"`
	Effects    []string `json:"effects,omitempty"`
	HoldMS     *int     `json:"hold_ms,omitempty"`
}

type layeredLayer struct {
	AudioSHA256   string         `json:"audio_sha256"`
	Anchor        string         `json:"anchor,omitempty"`
	Gap           string         `json:"gap,omitempty"`
	After         string         `json:"after,omitempty"`
	OffsetMS      int            `json:"offset_ms,omitempty"`
	TrimStartMS   int            `json:"trim_start_ms,omitempty"`
	TrimEndMS     int            `json:"trim_end_ms,omitempty"`
	NormalizePeak float64        `json:"normalize_peak,omitempty"`
	FadeInMS      int            `json:"fade_in_ms,omitempty"`
	FadeOutMS     int            `json:"fade_out_ms,omitempty"`
	GainDB        float64        `json:"gain_db,omitempty"`
	Pan           float64        `json:"pan,omitempty"`
	Acoustics     map[string]any `json:"acoustics,omitempty"`
	Until         *layeredEnd    `json:"until,omitempty"`
	CrossfadeMS   int            `json:"crossfade_ms,omitempty"`
	DuckDB        *float64       `json:"duck_db,omitempty"`
}

type layeredEnd struct {
	Anchor string `json:"anchor,omitempty"`
	Gap    string `json:"gap,omitempty"`
	After  string `json:"after,omitempty"`
}

type layeredActivitySpan struct {
	StartFrame int `json:"start_frame"`
	EndFrame   int `json:"end_frame"`
}

type layeredReport struct {
	mixReport
	Clock string `json:"clock"`
	Gaps  []struct {
		Name        string `json:"name"`
		SourceFrame int    `json:"source_frame"`
		StartFrame  int    `json:"start_frame"`
		EndFrame    int    `json:"end_frame"`
	} `json:"gaps"`
	SpeechSpans []struct {
		Cue        string `json:"cue"`
		StartFrame int    `json:"start_frame"`
		EndFrame   int    `json:"end_frame"`
	} `json:"speech_spans"`
	ActiveSpeechSpans []layeredActivitySpan `json:"active_speech_spans"`
	Layers            map[string]struct {
		Digest           string   `json:"source_digest"`
		GainDB           *float64 `json:"gain_db"`
		SourceStartFrame int      `json:"source_start_frame"`
		SourceEndFrame   int      `json:"source_end_frame"`
		StartFrame       int      `json:"start_frame"`
		DirectEndFrame   int      `json:"direct_end_frame"`
		EndFrame         int      `json:"end_frame"`
	} `json:"layers"`
}

func Test_CUE_118_LayeredDialogueRetainsItsFramesAndRebasesNamedGaps(t *testing.T) {
	// There is a recorded 6 ms pause at 42 ms. Neither of the new gaps
	// replaces it. The second cut has room tone on both sides of the boundary.
	dialogue := append(layeredDialoguePCM(), 10, -11, 20, -21, 30, -31)
	m := layeredFrame
	for i := m(68); i < m(72); i++ {
		dialogue[2*i], dialogue[2*i+1] = 1600, -800
	}
	pauseAt := 42
	f := newLayeredFixture(t, dialogue, sceneCue{
		ID: "wait", Kind: "pause", Description: "A measured pause", StartMS: &pauseAt, DurationMS: 6,
	})
	f.importTake(t, "performance", "alternate-read", []int16{4000, 1000, 2500, 500})
	f.confirmSpeech(t)

	draft := f.draft()
	draft.LeadInMS, draft.TailMS = 3, 5
	draft.Gaps = []layeredGap{
		{Name: "breath", AtMS: 50, DurationMS: 8},
		{Name: "turn", AtMS: 70, DurationMS: 12, FadeMS: 2},
	}
	path := writeLayeredDraft(t, draft)
	t.Chdir(filepath.Dir(path))
	writeStory(t, filepath.Join(f.root, filepath.Base(path)), "an invalid draft in the project root")
	path = filepath.Base(path)

	report := f.check(t, path)
	assertMixLevels(t, report.mixReport, m(128)+3, 7000.0/32768, false)
	if report.Clock != "chapter" {
		t.Errorf("mix clock = %q, want chapter-local coordinates", report.Clock)
	}
	assertLayeredGap(t, report, 0, "breath", m(50), m(53), m(61))
	assertLayeredGap(t, report, 1, "turn", m(70), m(81), m(93))
	if len(report.Gaps) != 2 {
		t.Errorf("want exactly two named gaps, got %+v", report.Gaps)
	}
	assertLayeredSpeech(t, report, "opening", m(13), m(43))
	assertLayeredSpeech(t, report, "closing", m(100), m(113))
	assertLayeredDialogueMap(t, report, f.dialogue.Digest,
		[4]int{0, m(50), m(3), m(53)},
		[4]int{m(50), m(70), m(61), m(81)},
		[4]int{m(70), m(100) + 3, m(93), m(123) + 3},
	)

	pcm := f.render(t, path, report)
	want := make([]int16, 2*(m(128)+3))
	copy(want[2*m(3):], dialogue[:2*m(50)])
	copy(want[2*m(61):], dialogue[2*m(50):2*m(70)])
	copy(want[2*m(93):], dialogue[2*m(70):])
	// Apart from the two 2 ms fade windows, the entire WAV has exact source
	// samples or silence. Check the ramps in both channels independently.
	assertEditPCM(t, pcm[:2*m(79)], want[:2*m(79)])
	assertEditPCM(t, pcm[2*m(81):2*m(93)], want[2*m(81):2*m(93)])
	assertEditPCM(t, pcm[2*m(95):], want[2*m(95):])
	for _, fade := range []struct{ start, end int }{{m(81) - 1, m(79)}, {m(93), m(95) - 1}} {
		assertTreatmentFrame(t, pcm, fade.start, 0, 0, 1)
		assertTreatmentFrame(t, pcm, fade.end, 1600, -800, 1)
		mid := (fade.start + fade.end) / 2
		assertTreatmentFrame(t, pcm, mid, 800, -400, 18)
	}
}

func Test_CUE_118_LayeredDialogueRejectsInvalidOriginalGaps(t *testing.T) {
	f := newLayeredFixture(t, layeredDialoguePCM())
	f.confirmSpeech(t)
	for _, tc := range []struct {
		name, subject string
		gaps          []layeredGap
	}{
		{"negative source time", "before", []layeredGap{{Name: "before", AtMS: -1, DurationMS: 6}}},
		{"past source EOF", "past", []layeredGap{{Name: "past", AtMS: 101, DurationMS: 6}}},
		{"out of source order", "early", []layeredGap{
			{Name: "late", AtMS: 70, DurationMS: 6}, {Name: "early", AtMS: 50, DurationMS: 6},
		}},
		{"duplicate name", "slot", []layeredGap{
			{Name: "slot", AtMS: 50, DurationMS: 6}, {Name: "slot", AtMS: 70, DurationMS: 6},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := f.draft()
			draft.LeadInMS = 10
			draft.Gaps = tc.gaps
			f.reject(t, draft, "INVALID_MIX_DRAFT", tc.subject)
		})
	}

	wrong := f.draft()
	alternate := f.importTake(t, "performance", "spare", []int16{4000, -1000})
	wrong.DialogueSHA256 = alternate.Digest
	f.reject(t, wrong, "STALE_AUDIO_SOURCE", f.dialogue.Ref)

	wrong = f.draft()
	wrong.Version++
	f.reject(t, wrong, "INVALID_MIX_DRAFT", "")
}

func Test_CUE_119_LayeredSoundsUseSelectedSourcesAndResolvedAnchors(t *testing.T) {
	f := newLayeredFixture(t, layeredDialoguePCM(),
		layeredSoundCue("ring", "sfx"), layeredSoundCue("click", "sfx"),
		layeredSoundCue("wind", "ambience"), layeredSoundCue("score", "music"))
	f.confirmSpeech(t)
	m := layeredFrame
	ringPCM := slices.Repeat([]int16{4000, 2000}, m(15))
	ringPCM[0], ringPCM[len(ringPCM)-1] = 21000, -24000 // discarded by the trims
	ring := f.importTake(t, "ring", "isolated-ring", ringPCM)
	f.importTake(t, "ring", "other-ring", slices.Repeat([]int16{12000, -8000}, m(15)))
	clickPCM := slices.Repeat([]int16{1800, -1100}, m(1))
	click := f.importTake(t, "click", "isolated-click", clickPCM)
	windPCM := slices.Repeat([]int16{900, 600}, m(5))
	wind := f.importTake(t, "wind", "isolated-wind", windPCM)
	musicPCM := slices.Repeat([]int16{-700, 1300}, m(5))
	music := f.importTake(t, "score", "imported-music", musicPCM)

	draft := f.draft()
	draft.LeadInMS = 3
	draft.Gaps = []layeredGap{{Name: "window", AtMS: 50, DurationMS: 15}}
	draft.Layers = map[string]layeredLayer{
		"wind":  {AudioSHA256: wind.Digest, Anchor: "start", OffsetMS: 2},
		"click": {AudioSHA256: click.Digest, After: "closing", OffsetMS: -5},
		"score": {AudioSHA256: music.Digest, Anchor: "finish", OffsetMS: -2},
		"ring": {
			AudioSHA256: ring.Digest, Gap: "window", OffsetMS: 2,
			TrimStartMS: 2, TrimEndMS: 3, NormalizePeak: 0.5,
			FadeInMS: 1, FadeOutMS: 2, GainDB: halfPlacementGainDB, Pan: 0.5,
			Acoustics: map[string]any{"width": 0.5},
		},
	}
	path := writeLayeredDraft(t, draft)
	report := f.check(t, path)
	assertLayeredLayer(t, report, "wind", wind, 0, m(5), m(2), m(7), m(7))
	assertLayeredLayer(t, report, "ring", ring, m(2), m(12), m(55), m(65), m(65))
	assertLayeredLayer(t, report, "click", click, 0, m(1), m(103), m(104), m(104))
	assertLayeredLayer(t, report, "score", music, 0, m(5), m(116), m(121), m(121))

	// Check and render use equivalent JSON whose layer keys appear in
	// opposite orders.
	orderedLayers := struct {
		Wind  layeredLayer `json:"wind"`
		Score layeredLayer `json:"score"`
		Ring  layeredLayer `json:"ring"`
		Click layeredLayer `json:"click"`
	}{
		draft.Layers["wind"], draft.Layers["score"], draft.Layers["ring"], draft.Layers["click"],
	}
	equivalent := struct {
		layeredDraft
		Layers any `json:"layers"`
	}{draft, orderedLayers}
	pcm := f.render(t, writeLayeredDraft(t, equivalent), report)

	want := make([]int16, 2*m(121))
	dialogue := layeredDialoguePCM()
	copy(want[2*m(3):], dialogue[:2*m(50)])
	copy(want[2*m(68):], dialogue[2*m(50):])
	addLayeredPCM(want, windPCM, m(2))
	addLayeredPCM(want, clickPCM, m(103))
	addLayeredPCM(want, musicPCM, m(116))
	// The trimmed peak is 4000, so normalization scales it by 16384/4000.
	// Half gain and half width yield 7168 and 5120 before pan, which halves
	// the left channel. Neither the discarded peak nor either fade sets gain.
	for i := range m(10) {
		level := min(1, float64(i)/float64(m(1)-1), float64(m(10)-1-i)/float64(m(2)-1))
		frame := m(55) + i
		want[2*frame] = int16(math.Round(3584 * level))
		want[2*frame+1] = int16(math.Round(5120 * level))
	}
	assertMixLevels(t, report.mixReport, m(121), 7000.0/32768, false)
	assertLayeredPCM(t, pcm, want, 1)
}

func Test_CUE_119_LayeredDraftRejectsUnavailableAndUnsafeLayers(t *testing.T) {
	f := newLayeredFixture(t, layeredDialoguePCM(),
		layeredSoundCue("ring", "sfx"), layeredSoundCue("unrecorded", "music"))
	f.confirmSpeech(t)
	sourcePCM := slices.Repeat([]int16{3400, -2500}, layeredFrame(10))
	ring := f.importTake(t, "ring", "first-ring", sourcePCM)
	alternate := f.importTake(t, "ring", "other-ring", []int16{1800, 1600})
	for _, tc := range []struct {
		name, code, id string
		layer          layeredLayer
	}{
		{"missing selected recording", "RECORDING_CHECK_FAILED", "unrecorded",
			layeredLayer{AudioSHA256: ring.Digest, Anchor: "start"}},
		{"digest of an unselected take", "STALE_AUDIO_SOURCE", "ring",
			layeredLayer{AudioSHA256: alternate.Digest, Anchor: "start"}},
		{"competing anchors", "INVALID_MIX_DRAFT", "ring",
			layeredLayer{Anchor: "start", After: "closing"}},
		{"missing gap", "INVALID_MIX_DRAFT", "ring", layeredLayer{Gap: "unknown"}},
		{"negative resolved start", "INVALID_MIX_DRAFT", "ring",
			layeredLayer{Anchor: "start", OffsetMS: -1}},
		{"start beyond dialogue finish", "INVALID_MIX_DRAFT", "ring",
			layeredLayer{Anchor: "finish", OffsetMS: 1}},
		{"trim leaves no direct signal", "INVALID_MIX_DRAFT", "ring",
			layeredLayer{Anchor: "start", TrimStartMS: 4, TrimEndMS: 6}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layer := tc.layer
			if layer.AudioSHA256 == "" {
				layer.AudioSHA256 = ring.Digest
			}
			draft := f.draft()
			draft.Layers[tc.id] = layer
			f.reject(t, draft, tc.code, tc.id)
		})
	}
	t.Run("unsafe gap cut", func(t *testing.T) {
		draft := f.draft()
		draft.Gaps = []layeredGap{{Name: "over-speech", AtMS: 80, DurationMS: 20}}
		draft.Layers["ring"] = layeredLayer{AudioSHA256: ring.Digest, Gap: "over-speech"}
		f.reject(t, draft, "INVALID_MIX_DRAFT", "over-speech")
	})
	wav := pcm16WAV(48000, 2, sourcePCM)
	restore := damageRetainedRecording(t, f.root, wav)
	t.Cleanup(restore)
	draft := f.draft()
	draft.Layers["ring"] = layeredLayer{AudioSHA256: ring.Digest, Anchor: "start"}
	f.reject(t, draft, "STALE_AUDIO_SOURCE", "ring")
}

func Test_CUE_120_EffectInsertDelaysDialogueByDirectFramesAndHold(t *testing.T) {
	dialogue := layeredDialoguePCM()
	f := newLayeredFixture(t, dialogue, layeredSoundCue("ring", "sfx"), layeredSoundCue("click", "sfx"))
	f.confirmSpeech(t)
	m := layeredFrame
	ringPCM := slices.Repeat([]int16{6000, 2000}, m(40))
	ring := f.importTake(t, "ring", "insert-ring", ringPCM)

	first := f.draft()
	first.LeadInMS = 10
	hold := 5
	first.Gaps = []layeredGap{{Name: "signal", AtMS: 50, Effects: []string{"ring"}, HoldMS: &hold}}
	first.Layers["ring"] = layeredLayer{AudioSHA256: ring.Digest, OffsetMS: 4, TrimStartMS: 5, TrimEndMS: 5}
	path := writeLayeredDraft(t, first)
	report := f.check(t, path)
	assertMixLevels(t, report.mixReport, m(149), 7000.0/32768, false)
	assertLayeredGap(t, report, 0, "signal", m(50), m(60), m(99))
	assertLayeredLayer(t, report, "ring", ring, m(5), m(35), m(64), m(94), m(94))
	assertLayeredSpeech(t, report, "closing", m(126), m(139))
	pcm := f.render(t, path, report)
	want := make([]int16, 2*m(149))
	copy(want[2*m(10):], dialogue[:2*m(50)])
	copy(want[2*m(99):], dialogue[2*m(50):])
	copy(want[2*m(64):], ringPCM[2*m(5):2*m(35)])
	assertEditPCM(t, pcm, want)
	assertTreatmentFrame(t, pcm, m(129), 7000, -5500, 0)

	// Import a second cue only for the next draft. Its fractional final
	// millisecond must move the closing line by the exact five extra frames.
	clickPCM := slices.Repeat([]int16{900, -1800}, m(10)+5)
	click := f.importTake(t, "click", "insert-click", clickPCM)
	second := f.draft()
	second.LeadInMS = first.LeadInMS
	second.Gaps = []layeredGap{{Name: "signal", AtMS: 50, Effects: []string{"ring", "click"}}}
	second.Layers["ring"] = layeredLayer{
		AudioSHA256: ring.Digest, OffsetMS: 4, TrimStartMS: 9, TrimEndMS: 13,
		Acoustics: map[string]any{"reflections": []map[string]any{
			{"delay_ms": 64, "gain_db": halfPlacementGainDB, "pan": -1},
		}},
	}
	second.Layers["click"] = layeredLayer{AudioSHA256: click.Digest, OffsetMS: 3, TrimStartMS: 1, TrimEndMS: 2}
	path = writeLayeredDraft(t, second)
	report = f.check(t, path)
	assertMixLevels(t, report.mixReport, m(146), 7000.0/32768, false)
	assertLayeredGap(t, report, 0, "signal", m(50), m(60), m(92)+5)
	assertLayeredLayer(t, report, "ring", ring, m(9), m(27), m(64), m(82), m(146))
	assertLayeredLayer(t, report, "click", click, m(1), m(8)+5, m(85), m(92)+5, m(92)+5)
	assertLayeredSpeech(t, report, "closing", m(119)+5, m(132)+5)
	assertLayeredDialogueMap(t, report, f.dialogue.Digest,
		[4]int{0, m(50), m(10), m(60)}, [4]int{m(50), m(100), m(92) + 5, m(142) + 5},
	)

	pcm = f.render(t, path, report)
	want = make([]int16, 2*m(146))
	copy(want[2*m(10):], dialogue[:2*m(50)])
	copy(want[2*(m(92)+5):], dialogue[2*m(50):])
	copy(want[2*m(64):], ringPCM[2*m(9):2*m(27)])
	copy(want[2*m(85):], clickPCM[2*m(1):2*(m(8)+5)])
	addLayeredPCM(want, slices.Repeat([]int16{2000, 0}, m(18)), m(128))
	assertTreatmentFrame(t, pcm, m(122)+5, 7000, -5500, 0)
	assertTreatmentFrame(t, pcm, m(128)+5, 2800, -500, 1) // return plus speech
	assertTreatmentFrame(t, pcm, m(146)-1, 2000, 0, 1)
	assertLayeredPCM(t, pcm, want, 1)
}

func Test_CUE_120_InvalidInsertsLeaveDialogueAndRecordingsIntact(t *testing.T) {
	dialogue := layeredDialoguePCM()
	// The channels cancel in the downmix around 60 ms, outside the confirmed
	// speech spans, but neither channel is quiet enough for an insert.
	copy(dialogue[2*layeredFrame(58):], slices.Repeat([]int16{8000, -8000}, layeredFrame(4)))
	f := newLayeredFixture(t, dialogue, layeredSoundCue("ring", "sfx"))
	f.confirmSpeech(t)
	ring := f.importTake(t, "ring", "isolated-ring", slices.Repeat([]int16{3400, 2300}, layeredFrame(10)))
	negativeHold := -1
	for _, tc := range []struct {
		name, subject  string
		effects        []string
		atMS, offsetMS int
		holdMS         *int
	}{
		{"unknown sound cue", "unknown", []string{"unknown"}, 50, 0, nil},
		{"dialogue cue", "opening", []string{"opening"}, 50, 0, nil},
		{"repeated effect", "ring", []string{"ring", "ring"}, 50, 0, nil},
		{"negative relative offset", "ring", []string{"ring"}, 50, -1, nil},
		{"negative final hold", "signal", []string{"ring"}, 50, 0, &negativeHold},
		{"nonquiet source boundary", "signal", []string{"ring"}, 60, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := f.draft()
			draft.Gaps = []layeredGap{{Name: "signal", AtMS: tc.atMS, Effects: tc.effects, HoldMS: tc.holdMS}}
			for _, id := range tc.effects {
				draft.Layers[id] = layeredLayer{AudioSHA256: ring.Digest, OffsetMS: tc.offsetMS}
			}
			f.reject(t, draft, "INVALID_MIX_DRAFT", tc.subject)
		})
	}
	draft := f.draft()
	draft.Gaps = []layeredGap{{Name: "signal", AtMS: 50, Effects: []string{"ring"}}}
	f.reject(t, draft, "INVALID_MIX_DRAFT", "ring")
}

type layeredFixture struct {
	root     string
	current  projectIdentity
	dialogue recordingView
}

func newLayeredFixture(t *testing.T, dialogue []int16, between ...sceneCue) layeredFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, "layered-scene@1")
	doc := readyScene(source)
	doc.Cues = append([]sceneCue{
		{ID: "opening", Kind: "dialogue", Voice: "dispatcher", Text: "Give me a moment."},
	}, between...)
	doc.Cues = append(doc.Cues, sceneCue{ID: "closing", Kind: "dialogue", Voice: "dispatcher", Text: "All clear."})
	doc.Turns = []sceneTurn{{Cue: "opening", Delivery: "Calm"}, {Cue: "closing", Delivery: "With relief"}}
	f := layeredFixture{root: root, current: writeBookScene(t, current, "01", doc)}
	f.dialogue = f.importTake(t, "performance", "selected-read", dialogue)
	return f
}

func (f *layeredFixture) importTake(t *testing.T, job, id string, pcm []int16) recordingView {
	t.Helper()
	path := filepath.Join(t.TempDir(), id+".wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(48000, 2, pcm), 0o644))
	var take recordingView
	f.current, take = importRecording(t, f.current, path, "01", job, id, "--project", f.root)
	requireOK(t, os.Remove(path))
	return take
}

func (f *layeredFixture) confirmSpeech(t *testing.T) {
	t.Helper()
	for _, mark := range []struct {
		cue        string
		start, end int
	}{{"opening", 10, 40}, {"closing", 77, 90}} {
		result := f.call(t, "mark", f.dialogue.Ref, mark.cue, strconv.Itoa(mark.start), strconv.Itoa(mark.end),
			"--sha", f.dialogue.Digest)
		f.current = assertSceneWrite(t, f.current, result)
	}
}

func layeredDialoguePCM() []int16 {
	m := layeredFrame
	pcm := make([]int16, 2*m(100))
	copy(pcm[2*m(10):], slices.Repeat([]int16{-1600, 1200}, m(30)))
	copy(pcm[2*m(77):], slices.Repeat([]int16{800, -500}, m(13)))
	pcm[2*m(80)], pcm[2*m(80)+1] = 7000, -5500
	return pcm
}

func layeredSoundCue(id, kind string) sceneCue {
	// The planned duration deliberately differs from the recorded media.
	return sceneCue{ID: id, Kind: kind, Description: id + " for the scene", DurationMS: 60}
}

func layeredFrame(ms int) int { return ms * mixFramesPerMS }

func (f layeredFixture) draft() layeredDraft {
	return layeredDraft{Version: 1, DialogueSHA256: f.dialogue.Digest, Gaps: []layeredGap{}, Layers: map[string]layeredLayer{}}
}

func writeLayeredDraft(t *testing.T, draft any) string {
	t.Helper()
	body, err := json.Marshal(draft)
	requireOK(t, err)
	path := filepath.Join(t.TempDir(), "layered draft.json")
	writeStory(t, path, string(body))
	return path
}

func (f layeredFixture) call(t *testing.T, args ...string) commandResult {
	t.Helper()
	return runRecordingCommand(t, append([]string{"--project", f.root}, args...)...)
}

func (f layeredFixture) check(t *testing.T, path string) layeredReport {
	t.Helper()
	before := snapshotTree(t, f.root)
	result := f.call(t, "mix-check", "01", path)
	assertTree(t, f.root, before)
	assertLedgerSuccess(t, result, f.current)
	var report layeredReport
	requireOK(t, json.Unmarshal(result.body, &report))
	assertMixSource(t, report.mixReport, f.dialogue)
	return report
}

func (f layeredFixture) render(t *testing.T, path string, checked layeredReport) []int16 {
	t.Helper()
	result := f.call(t, "render", f.dialogue.Scene, path)
	assertLedgerSuccess(t, result, f.current)
	var artifact struct {
		mixArtifact
		Manifest layeredReport `json:"manifest"`
	}
	requireOK(t, json.Unmarshal(result.body, &artifact))
	if artifact.Ref == "" || artifact.Digest == "" || result.Stage != "preview" {
		t.Fatalf("want a separate preview reference and digest, got %s", result.body)
	}
	if !reflect.DeepEqual(checked, artifact.Manifest) {
		t.Errorf("render manifest disagrees with mix-check:\ncheck:  %+v\nrender: %+v", checked, artifact.Manifest)
	}
	out := filepath.Join(t.TempDir(), "layered preview.wav")
	assertLedgerSuccess(t, f.call(t, "export", artifact.Ref, out), f.current)
	wav := assertMixWAVDigest(t, artifact.mixArtifact, out)
	return treatmentPCM(t, wav, checked.Frames)
}

func (f layeredFixture) reject(t *testing.T, draft layeredDraft, code, subject string) {
	t.Helper()
	path := writeLayeredDraft(t, draft)
	before := snapshotTree(t, f.root)
	for _, cmd := range []string{"mix-check", "render"} {
		assertMixRejection(t, f.call(t, cmd, "01", path), code, subject)
	}
	assertTree(t, f.root, before)
}

func assertLayeredGap(t *testing.T, report layeredReport, i int, name string, source, start, end int) {
	t.Helper()
	if len(report.Gaps) <= i {
		t.Errorf("gap %q missing from report %+v", name, report.Gaps)
		return
	}
	got := report.Gaps[i]
	if got.Name != name || got.SourceFrame != source || got.StartFrame != start || got.EndFrame != end {
		t.Errorf("gap %d = %+v, want %q at source frame %d mapped to [%d, %d)", i, got, name, source, start, end)
	}
}

func assertLayeredSpeech(t *testing.T, report layeredReport, cue string, start, end int) {
	t.Helper()
	for _, span := range report.SpeechSpans {
		if span.Cue == cue && span.StartFrame == start && span.EndFrame == end {
			return
		}
	}
	t.Errorf("speech spans %+v lack %q at [%d, %d)", report.SpeechSpans, cue, start, end)
}

func assertLayeredDialogueMap(t *testing.T, report layeredReport, digest string, want ...[4]int) {
	t.Helper()
	var got [][4]int
	for _, span := range report.TimeMap.Spans {
		if span.Kind != "source" || span.SourceDigest != digest {
			continue
		}
		n := len(got)
		if n > 0 && got[n-1][1] == span.SourceStart && got[n-1][3] == span.ResultStart {
			got[n-1][1], got[n-1][3] = span.SourceEnd, span.ResultEnd
			continue
		}
		got = append(got, [4]int{span.SourceStart, span.SourceEnd, span.ResultStart, span.ResultEnd})
	}
	if !slices.Equal(got, want) {
		t.Errorf("dialogue source-to-result spans = %v, want %v", got, want)
	}
}

func assertLayeredLayer(t *testing.T, report layeredReport, cue string, take recordingView, sourceStart, sourceEnd, start, directEnd, end int) {
	t.Helper()
	got, ok := report.Layers[cue]
	if !ok || got.Digest != take.Digest || got.SourceStartFrame != sourceStart || got.SourceEndFrame != sourceEnd ||
		got.StartFrame != start || got.DirectEndFrame != directEnd || got.EndFrame != end {
		t.Errorf("layer %q = %+v, want %s [%d, %d) at [%d, %d) with tail through %d",
			cue, got, take.Digest, sourceStart, sourceEnd, start, directEnd, end)
	}
}

func addLayeredPCM(dst, src []int16, start int) {
	for i, sample := range src {
		dst[2*start+i] += sample
	}
}

func assertLayeredPCM(t *testing.T, got, want []int16, tolerance int) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("PCM length = %d samples, want %d", len(got), len(want))
	}
	for i, sample := range got {
		if delta := int(sample) - int(want[i]); delta < -tolerance || delta > tolerance {
			t.Fatalf("frame %d channel %d = %d, want %d within %d", i/2, i%2, sample, want[i], tolerance)
		}
	}
}
