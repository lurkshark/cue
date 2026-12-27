package evals_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type listeningWindow struct {
	analysisSpan
	Label string `json:"label"`
}

type listeningPlanEntry struct {
	listeningWindow
	File string `json:"file"`
	Ref  string `json:"ref"`
}

type listeningCandidate struct {
	listeningWindow
	ListenArgs []string `json:"listen_args"`
	Score      *float64 `json:"score"`
	Uncertain  *bool    `json:"uncertain"`
}

type listeningWindowResult struct {
	Ref        string               `json:"ref"`
	Digest     string               `json:"digest"`
	Count      *int                 `json:"count"`
	Candidates []listeningCandidate `json:"candidates"`
	Plan       json.RawMessage      `json:"plan"`
	Guidance   string               `json:"guidance"`
}

func Test_CUE_050_CoveragePlanPlaysThroughFractionalEOF(t *testing.T) {
	f := newReviewFixture(t, 43*reviewRate+1)
	const name = "long rehearsal.wav"
	requireOK(t, os.WriteFile(filepath.Join(f.caller, name), f.original, 0o644))
	writeStory(t, filepath.Join(f.root, name), "Invalid competing project-relative audio.")
	beforeProject, beforeCaller := snapshotTree(t, f.root), snapshotTree(t, f.caller)

	for _, tc := range []struct {
		name, source string
		scope        []string
	}{
		{"caller file beside a broken project marker", name, nil},
		{"retained take with its incoming file removed", f.take.Ref, []string{"--project", f.root}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(f.caller)
			result := runRecordingCommand(t, append(slices.Clone(tc.scope), "windows", tc.source)...)
			view := readListeningWindows(t, result, f.take.Digest)
			if len(tc.scope) > 0 {
				assertProjectResult(t, result, f.current)
				if view.Ref != f.take.Ref {
					t.Errorf("plan identifies ref %q, want %q", view.Ref, f.take.Ref)
				}
			}
			var entries []listeningPlanEntry
			requireOK(t, json.Unmarshal(view.Plan, &entries))
			if len(entries) < 2 {
				t.Fatal("a long recording needs multiple overlapping windows")
			}

			var lastStart, lastEnd int
			var wantIndex []batchIndexEntry
			var reelEnd int
			for i, entry := range entries {
				if strings.TrimSpace(entry.Label) == "" || entry.StartMS < 0 || entry.StartMS >= entry.EndMS ||
					entry.EndMS > f.take.DurationMS || (i == 0 && entry.StartMS != 0) ||
					(i > 0 && (entry.StartMS <= lastStart || entry.StartMS >= lastEnd || entry.EndMS <= lastEnd)) {
					t.Fatalf("window %d must advance with overlap after [%d, %d), got %+v", i+1, lastStart, lastEnd, entry)
				}
				if len(tc.scope) > 0 && (entry.Ref != f.take.Ref || entry.File != "") ||
					len(tc.scope) == 0 && (entry.File == "" || entry.Ref != "") {
					t.Errorf("window %d uses the wrong selector for %q: %+v", i+1, tc.source, entry)
				}
				start := analysisFrame(entry.StartMS, reviewRate)
				end := min(analysisFrame(entry.EndMS, reviewRate), f.take.Frames)
				if i != 0 {
					reelEnd += reelGapFrames
				}
				clipEnd := reelEnd + (end-start)*reelRate/reviewRate
				wantIndex = append(wantIndex, batchIndexEntry{Label: entry.Label, SourceDigest: f.take.Digest,
					SourceSampleRate: reviewRate, SourceStartFrame: start, SourceEndFrame: end,
					ReelStartFrame: reelEnd, ReelEndFrame: clipEnd})
				reelEnd, lastStart, lastEnd = clipEnd, entry.StartMS, entry.EndMS
			}
			if lastEnd != f.take.DurationMS {
				t.Fatalf("plan ends at %d ms, want %d ms to include the fractional tail", lastEnd, f.take.DurationMS)
			}

			output := filepath.Join(t.TempDir(), "coverage reel.wav")
			args := append(slices.Clone(tc.scope), "listen", "--batch", "-", "--out", output)
			reel := readBatchReel(t, runReelCommand(t, string(view.Plan), args...))
			if !slices.Equal(reel.Index, wantIndex) || reel.ReelEndFrame != reelEnd {
				t.Errorf("batch playback did not preserve planned labels, source intervals, and reel offsets: %+v", reel.Index)
			}
			rate, channels, pcm := readListenWAV(t, readPlaybackWAV(t, filepath.Dir(output), filepath.Base(output)))
			if rate != reelRate || channels != 2 || len(pcm) != 2*reelEnd {
				t.Fatalf("coverage reel has %d samples at %d Hz with %d channels, want %d stereo frames at 48 kHz",
					len(pcm), rate, channels, reelEnd)
			}
			// The final source frame is a negative spike far below the rest of the signal.
			threshold := f.pcm[len(f.pcm)-1] / 2
			for _, sample := range pcm[len(pcm)-6:] {
				if sample >= threshold {
					t.Fatalf("reel tail sample = %d, want below %d to retain the last source frame", sample, threshold)
				}
			}
			assertTree(t, f.root, beforeProject)
			assertTree(t, f.caller, beforeCaller)
		})
	}
}

func Test_CUE_050_EndingsIncludeFinalSpeechIsland(t *testing.T) {
	t.Chdir(t.TempDir())
	const finalEnd = 7070
	islands := []analysisSpan{{450, 1050}, {2500, 3110}, {6460, finalEnd}}
	for _, tailMS := range []int{0, 500} {
		name := "ends at speech"
		if tailMS != 0 {
			name = "ends in silence"
		}
		t.Run(name, func(t *testing.T) {
			pcm := make([]int16, analysisFrame(finalEnd+tailMS, reviewRate))
			for i, island := range islands {
				addSpeechLikeIsland(pcm, island, []float64{6600, 5300, 2100}[i])
			}
			const source = "separated lines.wav"
			digest := writeWindowsWAV(t, source, pcm)
			result := runRecordingCommand(t, "windows", source, "--endings")
			candidates := readListeningCandidates(t, result, digest, finalEnd+tailMS)
			if len(candidates) != len(islands) {
				t.Fatalf("want one ending per speech island, got %+v", candidates)
			}
			for _, island := range islands {
				ending := candidateNear(t, candidates, island.EndMS, 120, func(c listeningCandidate) int { return c.EndMS })
				played := playListeningCandidate(t, ending, digest, pcm)
				if played.StartFrame >= analysisFrame(island.EndMS, reviewRate) ||
					(island.EndMS < finalEnd+tailMS && played.EndFrame <= analysisFrame(island.EndMS, reviewRate)) ||
					(island.EndMS == finalEnd+tailMS && played.EndFrame != len(pcm)) {
					t.Errorf("ending playback [%d, %d) missed the context at %d ms", played.StartFrame, played.EndFrame, island.EndMS)
				}
			}
		})
	}
}

func Test_CUE_050_FocusModesLocateSeparateSignalsAndKeepContext(t *testing.T) {
	t.Chdir(t.TempDir())
	const source, duration = "effects.wav", 4300
	bursts := []analysisSpan{{823, 1213}, {2976, 3506}}
	pcm := make([]int16, analysisFrame(duration, reviewRate))
	for i, burst := range bursts {
		start, end := analysisFrame(burst.StartMS, reviewRate), analysisFrame(burst.EndMS, reviewRate)
		for frame := start; frame < end; frame++ {
			seconds := float64(frame-start) / reviewRate
			hz := []float64{523, 1013}[i]
			pcm[frame] = int16(20000 * math.Exp(-seconds/0.35) * math.Cos(2*math.Pi*hz*seconds))
		}
	}
	digest := writeWindowsWAV(t, source, pcm)
	before := snapshotTree(t, ".")
	for _, mode := range []string{"--events", "--tones", "--attacks"} {
		t.Run(mode, func(t *testing.T) {
			result := runRecordingCommand(t, "windows", source, mode)
			candidates := readListeningCandidates(t, result, digest, duration)
			if len(candidates) != len(bursts) {
				t.Fatalf("want two separated candidates in %s, got %+v", mode, candidates)
			}
			for _, burst := range bursts {
				candidate := candidateNear(t, candidates, burst.StartMS, 100, func(c listeningCandidate) int { return c.StartMS })
				if mode == "--tones" {
					assertAnalysisSpanNear(t, candidate.analysisSpan, burst, 120)
				}
				played := playListeningCandidate(t, candidate, digest, pcm)
				if played.StartFrame >= analysisFrame(burst.StartMS, reviewRate) || played.EndFrame <= analysisFrame(burst.StartMS, reviewRate) {
					t.Errorf("%s playback [%d, %d) must surround the onset at %d ms", mode, played.StartFrame, played.EndFrame, burst.StartMS)
				}
			}
			assertTree(t, ".", before)
		})
	}
}

func Test_CUE_050_SilenceHasNoFocusedCandidates(t *testing.T) {
	t.Chdir(t.TempDir())
	const source, duration = "room silence.wav", 2301
	digest := writeWindowsWAV(t, source, make([]int16, analysisFrame(duration, reviewRate)-1))
	for _, mode := range []string{"--endings", "--events", "--tones", "--attacks"} {
		result := runRecordingCommand(t, "windows", source, mode)
		if result.status != 0 {
			t.Errorf("%s must accept digital silence, got %s", mode, result.body)
			continue
		}
		if got := readListeningCandidates(t, result, digest, duration); len(got) != 0 {
			t.Errorf("%s invented candidates in digital silence: %+v", mode, got)
		}
	}
}

func Test_CUE_050_WindowsHelpBypassesBrokenProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	help := runRecordingCommand(t, "help", "windows")
	if help.status != 0 {
		t.Fatalf("expected windows help despite the broken project, got %s", help.body)
	}
	assertEquivalentWorkflowResults(t, help, runRecordingCommand(t, "windows", "--help"))
	for _, result := range []commandResult{help, runRecordingCommand(t, "help")} {
		assertWorkflowGuidance(t, result.body, `\bwindows\s+<?FILE>?\s*\|\s*<?REF\b`)
		for _, mode := range []string{"endings", "events", "tones", "attacks", "sound"} {
			assertWorkflowGuidance(t, result.body, "--"+mode+`\b`)
		}
	}
	assertWorkflowGuidance(t, help.body, `\blisten\s+--batch\s+-(?:[^\w-]|$)`)
	assertTree(t, root, before)
}

func Test_CUE_051_SoundSearchRanksScaledRepeatsAndFlagsWeakEvidence(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	const sampleMS, duration, weakAt = 400, 7700, 3690
	sample := listeningSearchSample(sampleMS, 0)
	interference := listeningSearchSample(sampleMS, 1)
	pcm := make([]int16, analysisFrame(duration, reviewRate))
	type repeatedSound struct {
		at   int
		gain float64
	}
	repeats := []repeatedSound{{719, 0.48}, {2417, 1.65}, {7009, 0.14}}
	for _, occurrence := range repeats {
		start := analysisFrame(occurrence.at, reviewRate)
		for i, value := range sample {
			pcm[start+i] = int16(math.Round(occurrence.gain * float64(value)))
		}
	}
	for i, value := range sample {
		// Keep a diminished copy under a different pattern. The partial
		// resemblance should rank below the clean copies despite being louder.
		pcm[analysisFrame(weakAt, reviewRate)+i] = value/2 + interference[i]*2/3
	}
	const file, sampleFile = "session recording.wav", "three knocks.wav"
	digest := writeWindowsWAV(t, file, pcm)
	current, take := importRecording(t, current, file, "01", "performance", "windows-search")
	requireOK(t, os.Remove(file))
	caller := t.TempDir()
	t.Chdir(caller)
	writeWindowsWAV(t, sampleFile, sample)
	writeStory(t, filepath.Join(root, sampleFile), "Invalid competing project-relative sample.")
	scope := []string{"--project", root}
	projectCall := func(args ...string) commandResult {
		return runRecordingCommand(t, append(slices.Clone(scope), args...)...)
	}
	beforeState := assertTranscriptReviewState(t, current, take, projectCall)
	beforeProject, beforeCaller := snapshotTree(t, root), snapshotTree(t, caller)
	result := projectCall("windows", take.Ref, "--sound", sampleFile)
	view := readListeningWindows(t, result, digest)
	candidates := checkedListeningCandidates(t, view, duration)
	assertProjectResult(t, result, current)
	if view.Ref != take.Ref {
		t.Errorf("search ref = %q, want %q", view.Ref, take.Ref)
	}
	previous := math.Inf(1)
	for _, candidate := range candidates {
		if candidate.Score == nil || math.IsInf(*candidate.Score, 0) || math.IsNaN(*candidate.Score) || candidate.Uncertain == nil {
			t.Fatalf("each match needs a finite score and explicit uncertainty, got %+v", candidate)
		}
		if *candidate.Score > previous {
			t.Errorf("matches must be ranked by descending score, got %v after %v", *candidate.Score, previous)
		}
		previous = *candidate.Score
	}
	startMS := func(c listeningCandidate) int { return c.StartMS }
	weak := candidateNear(t, candidates, weakAt, 100, startMS)
	if !*weak.Uncertain {
		t.Errorf("the masked resemblance at %d ms must be marked uncertain", weak.StartMS)
	}
	playListeningCandidate(t, weak, digest, pcm)
	for _, occurrence := range repeats {
		match := candidateNear(t, candidates, occurrence.at, 85, startMS)
		assertAnalysisSpanNear(t, match.analysisSpan, analysisSpan{occurrence.at, occurrence.at + sampleMS}, 85)
		if *match.Uncertain || *match.Score <= *weak.Score {
			t.Errorf("the clean copy at %d ms (gain %.2f) should rank above the uncertain match", occurrence.at, occurrence.gain)
		}
		played := playListeningCandidate(t, match, digest, pcm)
		if played.StartFrame >= analysisFrame(occurrence.at, reviewRate) ||
			played.EndFrame <= analysisFrame(occurrence.at+sampleMS, reviewRate) {
			t.Errorf("playback [%d, %d) missed context for the occurrence at %d ms", played.StartFrame, played.EndFrame, occurrence.at)
		}
	}
	for _, candidate := range candidates {
		if !*candidate.Uncertain && !slices.ContainsFunc(repeats, func(occurrence repeatedSound) bool {
			return absWindowsDifference(candidate.StartMS, occurrence.at) <= 85
		}) {
			t.Errorf("unexpected strong match at %d ms", candidate.StartMS)
		}
	}
	if !regexp.MustCompile(`(?i)\b(listen\w*|audition\w*|by ear)\b`).MatchString(view.Guidance) {
		t.Errorf("similarity guidance should direct the caller to listen, got %q", view.Guidance)
	}
	assertTranscriptVerdictUnchanged(t, beforeState, assertTranscriptReviewState(t, current, take, projectCall))
	assertTree(t, root, beforeProject)
	assertTree(t, caller, beforeCaller)
}

func Test_CUE_051_RejectsSilentSampleWithAnActionableDiagnostic(t *testing.T) {
	t.Chdir(t.TempDir())
	const source, silent = "source.wav", "silent sample.wav"
	writeWindowsWAV(t, source, listeningSearchSample(400, 0))
	writeWindowsWAV(t, silent, make([]int16, reviewRate/5))
	before := snapshotTree(t, ".")
	result := runRecordingCommand(t, "windows", source, "--sound", silent)
	assertInterviewRejection(t, result)
	var diagnostic struct {
		Error struct{ Subject string }
	}
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	if result.Error.Code != "SILENT_AUDIO" || diagnostic.Error.Subject != silent {
		t.Errorf("expected SILENT_AUDIO identifying the silent sample, got %s", result.body)
	}
	assertTree(t, ".", before)
}

func readListeningWindows(t *testing.T, result commandResult, digest string) listeningWindowResult {
	t.Helper()
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("windows must succeed, got status %d and %s", result.status, result.body)
	}
	var view listeningWindowResult
	requireOK(t, json.Unmarshal(result.body, &view))
	if view.Digest != digest {
		t.Errorf("windows digest = %q, want source digest %q", view.Digest, digest)
	}
	assertReviewUnapproved(t, result)
	return view
}

func readListeningCandidates(t *testing.T, result commandResult, digest string, duration int) []listeningCandidate {
	t.Helper()
	return checkedListeningCandidates(t, readListeningWindows(t, result, digest), duration)
}

func checkedListeningCandidates(t *testing.T, view listeningWindowResult, duration int) []listeningCandidate {
	t.Helper()
	if view.Count == nil || *view.Count != len(view.Candidates) {
		t.Fatalf("focused windows need a count matching their %d candidates", len(view.Candidates))
	}
	labels := make(map[string]bool)
	for _, candidate := range view.Candidates {
		if strings.TrimSpace(candidate.Label) == "" || labels[candidate.Label] || candidate.StartMS < 0 ||
			candidate.EndMS <= candidate.StartMS || candidate.EndMS > duration {
			t.Errorf("candidate must have a distinct label and a valid absolute interval, got %+v", candidate)
		}
		labels[candidate.Label] = true
	}
	return view.Candidates
}

func candidateNear(t *testing.T, candidates []listeningCandidate, ms, tolerance int, offset func(listeningCandidate) int) listeningCandidate {
	t.Helper()
	var nearby []listeningCandidate
	for _, candidate := range candidates {
		if absWindowsDifference(offset(candidate), ms) <= tolerance {
			nearby = append(nearby, candidate)
		}
	}
	if len(nearby) != 1 {
		t.Fatalf("want one candidate within %d ms of %d ms, got %d in %+v", tolerance, ms, len(nearby), candidates)
	}
	return nearby[0]
}

func absWindowsDifference(a, b int) int { return max(a-b, b-a) }

func playListeningCandidate(t *testing.T, candidate listeningCandidate, digest string, source []int16) listenView {
	t.Helper()
	args := candidate.ListenArgs
	if !slices.Contains(args, "listen") || len(args) == 0 || args[0] == "cue" {
		t.Fatalf("candidate %q needs runnable listen_args, got %q", candidate.Label, args)
	}
	output := filepath.Join(t.TempDir(), "context.wav")
	if slices.Contains(args, "<path>") {
		args = fillWorkflowArgs(t, args, output)
	}
	result := runRecordingCommand(t, args...)
	view := readListenResult(t, result)
	start, end := analysisFrame(candidate.StartMS, reviewRate), min(len(source), analysisFrame(candidate.EndMS, reviewRate))
	if view.StartFrame < 0 || view.StartFrame > start || view.EndFrame < end || view.EndFrame > len(source) ||
		(start > 0 && view.StartFrame == start) || (end < len(source) && view.EndFrame == end) ||
		(view.StartFrame == 0 && view.EndFrame == len(source)) {
		t.Fatalf("listen_args for %q played [%d, %d), want a focused window with context around [%d, %d)",
			candidate.Label, view.StartFrame, view.EndFrame, start, end)
	}
	assertListenInterval(t, result, digest, reviewRate, view.StartFrame, view.EndFrame)
	var wav []byte
	if view.AudioURL != "" {
		wav = listenAudioURL(t, view.AudioURL)
	} else {
		var err error
		wav, err = os.ReadFile(output)
		requireOK(t, err)
	}
	rate, channels, pcm := readListenWAV(t, wav)
	if rate != reviewRate || channels != 1 || !slices.Equal(pcm, source[view.StartFrame:view.EndFrame]) {
		t.Errorf("playback for %q did not contain the claimed compact audio from the source", candidate.Label)
	}
	return view
}

func writeWindowsWAV(t *testing.T, name string, pcm []int16) string {
	t.Helper()
	wav := pcm16WAV(reviewRate, 1, pcm)
	requireOK(t, os.WriteFile(name, wav, 0o644))
	return voiceSampleDigest(wav)
}

func addSpeechLikeIsland(pcm []int16, island analysisSpan, level float64) {
	start, end := analysisFrame(island.StartMS, reviewRate), analysisFrame(island.EndMS, reviewRate)
	for frame := start; frame < end; frame++ {
		seconds := float64(frame-start) / reviewRate
		fundamental := 147*seconds + 21*seconds*seconds
		voice := 0.55*math.Sin(2*math.Pi*fundamental) + 0.25*math.Sin(2*math.Pi*3*fundamental) + 0.2*math.Sin(2*math.Pi*7*fundamental)
		envelope := min(1, seconds/0.025) * (0.63 + 0.37*math.Cos(2*math.Pi*5*seconds))
		pcm[frame] = int16(level * envelope * voice)
	}
}

func listeningSearchSample(ms, variant int) []int16 {
	pcm := make([]int16, analysisFrame(ms, reviewRate))
	onsets := []int{0, 109, 241}
	pitches := []float64{430, 725, 590}
	if variant != 0 {
		onsets = []int{0, 72, 195, 307}
		pitches = []float64{970, 335, 1150, 820}
	}
	for i, onset := range onsets {
		start := analysisFrame(onset, reviewRate)
		end := min(len(pcm), start+analysisFrame(98, reviewRate))
		for frame := start; frame < end; frame++ {
			seconds := float64(frame-start) / reviewRate
			ring := 0.7*math.Cos(2*math.Pi*pitches[i]*seconds) + 0.3*math.Cos(2*math.Pi*(1.61*pitches[i])*seconds)
			pcm[frame] += int16(12400 * math.Exp(-seconds/0.04) * ring)
		}
	}
	return pcm
}
