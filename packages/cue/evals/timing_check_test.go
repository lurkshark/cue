package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	timingScene       = "lock-gate"
	timingSound       = "latch"
	timingLine        = "offer"
	timingLineText    = "Would you like me to open the gate?"
	timingTranscript  = "would you like me to open the gate"
	timingSoundPlanMS = 2490
	timingSoundMS     = 2730
	timingLinePlanMS  = 2900
	timingLineMS      = 25730
	timingDurationMS  = 28000
)

type timingPosition struct {
	Cue            string `json:"cue"`
	PlannedStartMS *int   `json:"planned_start_ms"`
	StartMS        *int   `json:"start_ms"`
	Timing         string `json:"timing"`
	Text           string `json:"text"`
}

type timingReceipt struct {
	Scene  string `json:"scene"`
	Ref    string `json:"ref"`
	Digest string `json:"digest"`
	Stage  string `json:"stage"`
	Sounds []struct {
		Cue            string  `json:"cue"`
		PlannedStartMS *int    `json:"planned_start_ms"`
		Before         *string `json:"before"`
		After          *string `json:"after"`
	} `json:"sounds"`
	Sound            *timingPosition `json:"sound"`
	Line             *timingPosition `json:"line"`
	LineMinusSoundMS *int            `json:"line_minus_sound_ms"`
	Plan             json.RawMessage `json:"plan"`
}

func Test_CUE_052_TimingListsSoundsAndNeighboringDialogue(t *testing.T) {
	f := newTimingFixture(t)
	caller := t.TempDir()
	t.Chdir(caller)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, caller)
	result := f.call(t, "review", timingScene, "--timing")
	view := readTimingReceipt(t, f.current, result)
	want := []struct {
		cue, before, after string
		start              int
	}{
		{"water", "", "lookout", 0},
		{timingSound, "lookout", timingLine, timingSoundPlanMS},
		{"motif", timingLine, "", -1},
	}
	if len(view.Sounds) != len(want) {
		t.Fatalf("want the three sound cues in scene order, got %s", result.body)
	}
	for i, expected := range want {
		got := view.Sounds[i]
		if got.Cue != expected.cue || !timingNeighbor(got.Before, expected.before) || !timingNeighbor(got.After, expected.after) {
			t.Errorf("want sound %q between dialogue %q and %q, got %s", expected.cue, expected.before, expected.after, result.body)
		}
		if expected.start < 0 && got.PlannedStartMS != nil || expected.start >= 0 && (got.PlannedStartMS == nil || *got.PlannedStartMS != expected.start) {
			t.Errorf("unexpected planned start for %s in %s", expected.cue, result.body)
		}
	}
	assertTree(t, caller, before)
}

func Test_CUE_052_TimingUsesSelectedRawAudioAndMarksMissingEvidence(t *testing.T) {
	f := newTimingFixture(t)
	checkPair := func(t *testing.T, sound, line string) timingReceipt {
		t.Helper()
		return readTimingReceipt(t, f.current, f.call(t, "review", timingScene, "--timing", sound, line))
	}
	t.Run("no recording", func(t *testing.T) {
		view := checkPair(t, timingSound, timingLine)
		assertTimingPlannedPair(t, view)
		assertTimingUnavailable(t, view.Sound)
		assertTimingUnavailable(t, view.Line)
		assertTimingOffset(t, view)
		if view.Ref != "" || view.Digest != "" {
			t.Errorf("an unrecorded scene reported raw audio %q with digest %q", view.Ref, view.Digest)
		}
	})
	pcm, path := timingRecording(t)
	var selected, alternate recordingView
	f.current, selected = importRecording(t, f.current, path, timingScene, "performance", "field-read")
	f.current, alternate = importRecording(t, f.current, path, timingScene, "performance", "spare-read")
	requireOK(t, os.Remove(path))
	// The identical bytes have distinct take IDs. Only the alternate initially
	// has an alignment, and its conflicting line time must never leak through.
	f.current = importTranscript(t, f.current, alternate, transcriptSegment{3800, 4500, timingLineText})
	t.Run("alignment exists only on the alternate", func(t *testing.T) {
		view := checkPair(t, timingSound, timingLine)
		assertTimingPlannedPair(t, view)
		assertTimingTake(t, view, selected)
		assertTimingEstimate(t, view.Sound, timingSoundMS, 30)
		assertTimingUnavailable(t, view.Line)
		assertTimingOffset(t, view)
	})
	f.current = importTranscript(t, f.current, selected, transcriptSegment{timingLineMS, timingLineMS + 650, timingTranscript})
	history := f.call(t, "history", selected.Ref)
	t.Run("two raw positions", func(t *testing.T) {
		view := checkPair(t, timingSound, timingLine)
		assertTimingPlannedPair(t, view)
		assertTimingTake(t, view, selected)
		assertTimingEstimate(t, view.Sound, timingSoundMS, 30)
		assertTimingEstimate(t, view.Line, timingLineMS, 0)
		assertTimingOffset(t, view)
		if view.LineMinusSoundMS == nil || *view.LineMinusSoundMS <= 20000 {
			t.Errorf("expected the sound to lead by about 23 seconds, got %+v", view)
		}
		assertTimingBatch(t, f, view, selected, pcm)
	})
	t.Run("sound has no planned start", func(t *testing.T) {
		view := checkPair(t, "motif", timingLine)
		assertTimingTake(t, view, selected)
		if view.Sound == nil || view.Sound.Cue != "motif" || view.Sound.PlannedStartMS != nil {
			t.Fatalf("expected motif with no planned start, got %+v", view.Sound)
		}
		assertTimingUnavailable(t, view.Sound)
		assertTimingEstimate(t, view.Line, timingLineMS, 0)
		assertTimingOffset(t, view)
	})
	assertEquivalentWorkflowResults(t, history, f.call(t, "history", selected.Ref))
}

func Test_CUE_053_TimingOverridesAreIndependentAndReadOnly(t *testing.T) {
	f := newTimingFixture(t)
	f.current, _ = answerInterview(t, f.current, "editorial_policy", "consultative", "--reason", "Discuss the gate cue before editing.")
	pcm, path := timingRecording(t)
	var take recordingView
	f.current, take = importRecording(t, f.current, path, timingScene, "performance", "field-read")
	requireOK(t, os.Remove(path))
	emptyHistory := f.call(t, "history", take.Ref)
	t.Run("manual points without estimates", func(t *testing.T) {
		view := readTimingReceipt(t, f.current, f.call(t, "review", timingScene, "--timing", "motif", timingLine,
			"--sound-ms", "1010", "--line-ms", "26700"))
		assertTimingTake(t, view, take)
		if view.Sound == nil || view.Sound.Cue != "motif" || view.Sound.PlannedStartMS != nil || view.Line == nil || view.Line.Text != timingLineText {
			t.Fatalf("manual timing should keep the selected cue and line text, got %+v", view)
		}
		assertTimingExplicit(t, view.Sound, 1010)
		assertTimingExplicit(t, view.Line, 26700)
		assertTimingOffset(t, view)
		assertTimingBatch(t, f, view, take, pcm)
	})
	assertEquivalentWorkflowResults(t, emptyHistory, f.call(t, "history", take.Ref))
	f.current = importTranscript(t, f.current, take, transcriptSegment{timingLineMS, timingLineMS + 650, timingTranscript})
	assertProjectResult(t, f.call(t, heardReviewArgs(take.Ref, take.Digest, "The lookout speaks clearly.", 100, 320)...), f.current)
	history := f.call(t, "history", take.Ref)
	status := f.call(t, "status", timingScene)
	document := f.call(t, "show", "scene:"+timingScene)
	recording := f.call(t, "show", take.Ref)
	workflow := f.call(t, "next")
	request := []string{"review", timingScene, "--timing", timingSound, timingLine}
	for _, tc := range []struct {
		name       string
		flags      []string
		sound      int
		line       int
		soundIsSet bool
		lineIsSet  bool
	}{
		{"sound only at zero", []string{"--sound-ms", "0"}, 0, timingLineMS, true, false},
		{"line only before sound", []string{"--line-ms", "1100"}, timingSoundMS, 1100, false, true},
		{"both in reverse order", []string{"--line-ms", "1300", "--sound-ms", strconv.Itoa(timingDurationMS - 1)}, timingDurationMS - 1, 1300, true, true},
		{"coincident", []string{"--sound-ms", "2730", "--line-ms", "2730"}, 2730, 2730, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := readTimingReceipt(t, f.current, f.call(t, append(slices.Clone(request), tc.flags...)...))
			assertTimingPlannedPair(t, view)
			assertTimingTake(t, view, take)
			if tc.soundIsSet {
				assertTimingExplicit(t, view.Sound, tc.sound)
			} else {
				assertTimingEstimate(t, view.Sound, tc.sound, 30)
			}
			if tc.lineIsSet {
				assertTimingExplicit(t, view.Line, tc.line)
			} else {
				assertTimingEstimate(t, view.Line, tc.line, 0)
			}
			assertTimingOffset(t, view)
			assertTimingBatch(t, f, view, take, pcm)
		})
	}
	assertEquivalentWorkflowResults(t, history, f.call(t, "history", take.Ref))
	assertEquivalentWorkflowResults(t, status, f.call(t, "status", timingScene))
	assertEquivalentWorkflowResults(t, document, f.call(t, "show", "scene:"+timingScene))
	assertEquivalentWorkflowResults(t, recording, f.call(t, "show", take.Ref))
	assertEquivalentWorkflowResults(t, workflow, f.call(t, "next"))
}

func Test_CUE_053_TimingRejectsWrongCueKindsAndOutOfRangeOffsets(t *testing.T) {
	f := newTimingFixture(t)
	_, path := timingRecording(t)
	current, take := importRecording(t, f.current, path, timingScene, "performance", "field-read")
	status := f.call(t, "status", timingScene)
	history := f.call(t, "history", take.Ref)
	for _, tc := range []struct {
		name, code, subject string
		args                []string
	}{
		{"dialogue as sound", "INVALID_TIMING_CUE", "lookout", []string{"lookout", timingLine}},
		{"pause as sound", "INVALID_TIMING_CUE", "hold", []string{"hold", timingLine}},
		{"music as dialogue", "INVALID_TIMING_CUE", "motif", []string{timingSound, "motif"}},
		{"negative sound", "INVALID_TIMING_RANGE", timingSound, []string{timingSound, timingLine, "--sound-ms", "-1"}},
		{"sound past EOF", "INVALID_TIMING_RANGE", timingSound, []string{timingSound, timingLine, "--sound-ms", strconv.Itoa(timingDurationMS + 1)}},
		{"line at EOF", "INVALID_TIMING_RANGE", timingLine, []string{timingSound, timingLine, "--line-ms", strconv.Itoa(timingDurationMS)}},
		{"fractional line", "INVALID_TIMING_RANGE", timingLine, []string{timingSound, timingLine, "--line-ms", "1.5"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := f.call(t, append([]string{"review", timingScene, "--timing"}, tc.args...)...)
			assertInterviewRejection(t, result)
			if result.Error.Code != tc.code {
				t.Errorf("expected %s, got %s", tc.code, result.body)
			}
			assertSceneErrorSubject(t, result, tc.subject)
			var view timingReceipt
			requireOK(t, json.Unmarshal(result.body, &view))
			if len(view.Plan) != 0 && string(view.Plan) != "null" && string(view.Plan) != "[]" {
				t.Errorf("rejected query returned a playback plan: %s", result.body)
			}
			assertProjectResult(t, f.call(t, "status", timingScene), current)
		})
	}
	assertEquivalentWorkflowResults(t, status, f.call(t, "status", timingScene))
	assertEquivalentWorkflowResults(t, history, f.call(t, "history", take.Ref))
}

func Test_CUE_053_TimingHelpBypassesBrokenProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	topic := runRecordingCommand(t, "help", "review")
	assertEquivalentWorkflowResults(t, topic, runRecordingCommand(t, "review", "--help"))
	for _, result := range []commandResult{topic, runRecordingCommand(t, "help")} {
		assertWorkflowGuidance(t, result.body, `\breview\s+<?SCENE>?\s+--timing\b.*SOUND_ID.*LINE_ID.*--sound-ms\b.*--line-ms\b`)
	}
	assertTree(t, root, before)
}

type timingFixture struct {
	root    string
	current projectIdentity
}

func newTimingFixture(t *testing.T) timingFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	lookout := spokenCue("lookout", "dispatcher", "The lower landing is clear.")
	offer := spokenCue(timingLine, "dispatcher", timingLineText)
	soundStart, lineStart, zero := timingSoundPlanMS, timingLinePlanMS, 0
	offer.StartMS = &lineStart
	doc := dialogueScene(source, lookout, offer)
	doc.Cues = []sceneCue{
		{ID: "water", Kind: "ambience", Description: "Water against the wall", StartMS: &zero, DurationMS: 1000},
		lookout,
		{ID: timingSound, Kind: "sfx", Description: "The gate latch clicks", StartMS: &soundStart, DurationMS: 150},
		{ID: "hold", Kind: "pause", Description: "Wait a beat", DurationMS: 120},
		offer,
		{ID: "motif", Kind: "music", Description: "Closing chord", DurationMS: 1000},
	}
	current = writeBookScene(t, current, timingScene, doc)
	return timingFixture{root: root, current: current}
}

func (f timingFixture) call(t *testing.T, args ...string) commandResult {
	t.Helper()
	return runRecordingCommand(t, append([]string{"--project", f.root}, args...)...)
}

func timingRecording(t *testing.T) ([]int16, string) {
	t.Helper()
	pcm := make([]int16, timingDurationMS*reelFramesPerMS*2)
	addAnalysisStereoTone(pcm, reelRate, 140, 650, 200)
	addAnalysisStereoTone(pcm, reelRate, timingSoundMS, timingSoundMS+150, 1250)
	addAnalysisStereoTone(pcm, reelRate, timingLineMS, timingLineMS+650, 310)
	path := filepath.Join(t.TempDir(), "lock-gate.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(reelRate, 2, pcm), 0o644))
	return pcm, path
}

func readTimingReceipt(t *testing.T, current projectIdentity, result commandResult) timingReceipt {
	t.Helper()
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("timing review failed with status %d and %s", result.status, result.body)
	}
	assertProjectResult(t, result, current)
	assertReviewUnapproved(t, result)
	var view timingReceipt
	requireOK(t, json.Unmarshal(result.body, &view))
	if view.Scene != "scene:"+timingScene {
		t.Errorf("timing review identified scene %q, want scene:%s", view.Scene, timingScene)
	}
	return view
}

func timingNeighbor(got *string, want string) bool {
	if got == nil {
		return want == ""
	}
	return *got == want
}

func assertTimingTake(t *testing.T, view timingReceipt, take recordingView) {
	t.Helper()
	if view.Ref != take.Ref || view.Digest != take.Digest || view.Stage != "raw" {
		t.Errorf("timing review source is %q (%s, %s), want raw %q (%s)", view.Ref, view.Digest, view.Stage, take.Ref, take.Digest)
	}
}

func assertTimingPlannedPair(t *testing.T, view timingReceipt) {
	t.Helper()
	for _, expected := range []struct {
		position *timingPosition
		cue      string
		planned  int
	}{
		{view.Sound, timingSound, timingSoundPlanMS}, {view.Line, timingLine, timingLinePlanMS},
	} {
		got := expected.position
		if got == nil || got.Cue != expected.cue || got.PlannedStartMS == nil || *got.PlannedStartMS != expected.planned {
			t.Fatalf("want cue %q with planned start %d ms, got %+v", expected.cue, expected.planned, got)
		}
	}
	if view.Line.Text != timingLineText {
		t.Errorf("timing check line text = %q, want %q", view.Line.Text, timingLineText)
	}
}

func assertTimingUnavailable(t *testing.T, position *timingPosition) {
	t.Helper()
	if position == nil || position.StartMS != nil || position.Timing != "unavailable" {
		t.Fatalf("expected an explicitly unavailable raw position, got %+v", position)
	}
}

func assertTimingEstimate(t *testing.T, position *timingPosition, want, tolerance int) {
	t.Helper()
	if position == nil || position.StartMS == nil || position.Timing != "estimated" || absWindowsDifference(*position.StartMS, want) > tolerance {
		t.Fatalf("expected an estimate within %d ms of %d, got %+v", tolerance, want, position)
	}
}

func assertTimingExplicit(t *testing.T, position *timingPosition, want int) {
	t.Helper()
	if position == nil || position.StartMS == nil || position.Timing != "explicit" || *position.StartMS != want {
		t.Fatalf("expected explicit raw position %d ms, got %+v", want, position)
	}
}

func assertTimingOffset(t *testing.T, view timingReceipt) {
	t.Helper()
	if view.Sound.StartMS == nil || view.Line.StartMS == nil {
		if view.LineMinusSoundMS != nil {
			t.Error("a missing position produced a numeric offset")
		}
		return
	}
	want := *view.Line.StartMS - *view.Sound.StartMS
	if view.LineMinusSoundMS == nil {
		t.Errorf("line_minus_sound_ms is missing, want %d", want)
	} else if *view.LineMinusSoundMS != want {
		t.Errorf("line_minus_sound_ms = %d, want signed difference %d", *view.LineMinusSoundMS, want)
	}
}

func assertTimingBatch(t *testing.T, f timingFixture, view timingReceipt, take recordingView, pcm []int16) {
	t.Helper()
	var plan []listeningPlanEntry
	requireOK(t, json.Unmarshal(view.Plan, &plan))
	var wantPCM []int16
	var wantIndex []batchIndexEntry
	var coversSound, coversLine bool
	for _, clip := range plan {
		if clip.Ref != take.Ref || clip.File != "" || clip.StartMS < 0 || clip.StartMS >= clip.EndMS || clip.EndMS > take.DurationMS {
			t.Fatalf("invalid raw take window: %+v", clip)
		}
		covers := func(position *timingPosition) bool {
			return clip.StartMS <= *position.StartMS && *position.StartMS < clip.EndMS && strings.Contains(clip.Label, position.Cue)
		}
		coversSound = coversSound || covers(view.Sound)
		coversLine = coversLine || covers(view.Line)
		start, end := clip.StartMS*reelFramesPerMS, clip.EndMS*reelFramesPerMS
		wantPCM, wantIndex = appendStereoReelClip(wantPCM, wantIndex, clip.Label, take.Digest, pcm, start, end)
	}
	if !coversSound || !coversLine {
		t.Fatalf("plan must cover and label both positions, got %s", view.Plan)
	}
	if absWindowsDifference(*view.Sound.StartMS, *view.Line.StartMS) > 20000 {
		for _, clip := range plan {
			if clip.StartMS <= min(*view.Sound.StartMS, *view.Line.StartMS) && clip.EndMS > max(*view.Sound.StartMS, *view.Line.StartMS) {
				t.Errorf("the distant events need focused excerpts, got a single window spanning both: %+v", clip)
			}
		}
	}
	output := filepath.Join(t.TempDir(), "timing reel.wav")
	result := runReelCommand(t, string(view.Plan), "--project", f.root, "listen", "--batch", "-", "--out", output)
	assertProjectResult(t, result, f.current)
	reel := readBatchReel(t, result)
	if !slices.Equal(reel.Index, wantIndex) || reel.ReelEndFrame != len(wantPCM)/2 {
		t.Errorf("batch reel did not preserve the plan's labels or raw intervals, got %+v, want %+v", reel.Index, wantIndex)
	}
	wav, err := os.ReadFile(output)
	requireOK(t, err)
	assertListenStereo(t, wav, wantPCM)
}
