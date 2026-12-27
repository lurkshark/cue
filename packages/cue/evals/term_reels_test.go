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

type termReelMatch struct {
	glossaryMatch
	Occurrence   int    `json:"occurrence"`
	Ref          string `json:"ref"`
	SourceDigest string `json:"source_digest"`
	Stage        string `json:"stage"`
	Timing       string `json:"timing"`
	StartMS      *int   `json:"start_ms"`
	EndMS        *int   `json:"end_ms"`
}

type termReelSkip struct {
	unresolvedLine
	Occurrence int    `json:"occurrence"`
	Reason     string `json:"reason"`
}

type termReelView struct {
	batchReelView
	Matches  []termReelMatch `json:"matches"`
	Skipped  []termReelSkip  `json:"skipped"`
	Guidance string          `json:"guidance"`
}

func Test_CUE_046_TermMatchesFollowCanonicalOccurrencesAndManualTiming(t *testing.T) {
	root, current, source := glossaryProject(t)
	const term = "sous la voûte"
	const lead = "Wait at the arch."
	const first = "Meet me sous la voûte, before dawn."
	const second = "Stay sous la voûte until the bell."
	const decoy = "The mark reads sous la voûtelette."
	const repeated = "Sous is a direction. Say sous la voûte, then repeat sous la voûte."
	doc := dialogueScene(source, spokenCue("lead", "pilot", lead), spokenCue("z-line", "dispatcher", first),
		spokenCue("a-line", "pilot", second), spokenCue("decoy", "dispatcher", decoy))
	doc.Cues = slices.Insert(doc.Cues, 2, sceneCue{ID: "hold", Kind: "pause", DurationMS: 120, Description: "Wait a beat."})
	current = writeBookScene(t, current, "z-opening", doc)
	current = writeBookScene(t, current, "a-untimed", dialogueScene(source, spokenCue("z-line", "pilot", repeated)))
	draft := dialogueScene(source, spokenCue("unrecorded", "dispatcher", second))
	draft.Draft = true
	current = writeBookScene(t, current, "draft", draft)
	current = writeBookScene(t, current, "outtake", dialogueScene(source, spokenCue("excluded", "dispatcher", first)))
	current = assertSceneWrite(t, current, runCommand(t, "retire", "scene:outtake", "--base", current.Revision,
		"--reason", "Cut this scene from the production."))
	current, recorded, _ := transcriptTake(t, current, "z-opening", "selected", 3000, 1100)
	current, alternate, _ := transcriptTake(t, current, "z-opening", "alternate", 3000, -3400)
	current, untimed, _ := transcriptTake(t, current, "a-untimed", "untranscribed", 2500, -2300)
	current = importTranscript(t, current, recorded,
		transcriptSegment{100, 400, lead},
		transcriptSegment{500, 1100, "Meet me sous la voute, before dawn."},
		transcriptSegment{1300, 1750, second},
		transcriptSegment{1900, 2300, "The mark reads sous la voûte."})
	current = importTranscript(t, current, alternate, transcriptSegment{2400, 2950, strings.Join([]string{lead, first, second, decoy}, " ")})

	caller := t.TempDir()
	t.Chdir(caller)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	beforeProject, beforeCaller := snapshotTree(t, root), snapshotTree(t, caller)
	request := []string{"--project", root, "compare", "--term", term}
	view := readTermReel(t, current, runRecordingCommand(t, request...))
	want := []glossaryMatch{
		{glossaryLine{"scene:z-opening", "z-line", "dispatcher"}, first, lead, second},
		{glossaryLine{"scene:z-opening", "a-line", "pilot"}, second, first, decoy},
		{glossaryLine{"scene:a-untimed", "z-line", "pilot"}, repeated, "", ""},
		{glossaryLine{"scene:a-untimed", "z-line", "pilot"}, repeated, "", ""},
		{glossaryLine{"scene:draft", "unrecorded", "dispatcher"}, second, "", ""},
	}
	if len(view.Matches) != len(want) {
		t.Fatalf("found %d canonical occurrences, want %d", len(view.Matches), len(want))
	}
	for i, match := range view.Matches {
		if ordinal := []int{1, 1, 1, 2, 1}[i]; match.glossaryMatch != want[i] || match.Occurrence != ordinal {
			t.Errorf("match %d = %+v, want %+v with occurrence %d", i, match, want[i], ordinal)
		}
	}
	for i, bounds := range [][2]int{{500, 1100}, {1300, 1750}} {
		match := view.Matches[i]
		assertTermReelIdentity(t, match, recorded)
		if match.Timing != "estimated" || match.StartMS == nil || match.EndMS == nil ||
			*match.StartMS < bounds[0] || *match.EndMS > bounds[1] || *match.EndMS <= *match.StartMS {
			t.Errorf("cue %s needs an estimate within its aligned segment, got %+v", match.Cue, match)
		}
	}
	for _, match := range view.Matches[2:] {
		if match.Timing != "untimed" || match.StartMS != nil || match.EndMS != nil {
			t.Errorf("cue %s needs an explicit untimed entry, got %+v", match.Cue, match)
		}
	}
	assertTermReelIdentity(t, view.Matches[2], untimed)
	assertTermReelIdentity(t, view.Matches[3], untimed)
	if match := view.Matches[4]; match.Ref != "" || match.SourceDigest != "" {
		t.Errorf("unrecorded scene reports audio identity %+v", match)
	}
	override := readTermReel(t, current, runRecordingCommand(t, append(slices.Clone(request), "--at", "z-opening:z-line:680:811")...))
	if len(override.Matches) != len(want) {
		t.Fatalf("a manual range filtered the match list to %d occurrences", len(override.Matches))
	}
	manual := override.Matches[0]
	assertTermReelIdentity(t, manual, recorded)
	if manual.glossaryMatch != want[0] || manual.Occurrence != 1 || manual.Timing != "explicit" ||
		manual.StartMS == nil || *manual.StartMS != 680 || manual.EndMS == nil || *manual.EndMS != 811 {
		t.Errorf("manual range did not take precedence over the estimate: %+v", manual)
	}
	for i := 1; i < len(want); i++ {
		got, prior := override.Matches[i], view.Matches[i]
		if !reflect.DeepEqual(got, prior) {
			t.Errorf("overriding the first cue changed match %d from %+v to %+v", i, prior, got)
		}
	}
	assertTree(t, root, beforeProject)
	assertTree(t, caller, beforeCaller)
}

func Test_CUE_046_RejectsAmbiguousAndUnrelatedManualSelections(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", dialogueScene(source,
		spokenCue("single", "dispatcher", "Check the signal."),
		spokenCue("multiple", "dispatcher", "Signal received. Check the signal, then repeat the signal."),
		spokenCue("other", "dispatcher", "Close the gate."),
	))
	current, _, _ = transcriptTake(t, current, "01", "selected", 1000, 2200)
	before := snapshotTree(t, root)
	for _, tc := range []struct {
		name      string
		selectors []string
	}{
		{"duplicate cue", []string{"01:single:200:300", "01:single:310:420"}},
		{"multiple occurrences in one cue", []string{"01:multiple:210:340"}},
		{"unrelated cue", []string{"01:other:330:480"}},
		{"unknown scene", []string{"missing:single:200:300"}},
		{"outside the selected take", []string{"01:single:950:1050"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"compare", "--term", "signal", "--out", "partial.wav"}
			for _, selector := range tc.selectors {
				args = append(args, "--at", selector)
			}
			assertInterviewRejection(t, runRecordingCommand(t, args...))
			assertTree(t, root, before)
		})
	}
}

func Test_CUE_047_TermReelPagesAndStereoExportPlayAvailableOccurrences(t *testing.T) {
	root, current, source := glossaryProject(t)
	const term = "night watch"
	const line = "Check in with the night watch."
	for _, id := range []string{"z-opening", "untimed", "a-closing"} {
		voice := "dispatcher"
		if id == "a-closing" {
			voice = "pilot"
		}
		current = writeBookScene(t, current, id, dialogueScene(source, spokenCue("check-in", voice, line)))
	}
	current, first, firstPCM := importTermReelTake(t, current, "z-opening", 26000, 1900)
	current, skipped, _ := transcriptTake(t, current, "untimed", "untimed", 900, -2300)
	current, last, lastPCM := importTermReelTake(t, current, "a-closing", 500, -4200)
	current = importTranscript(t, current, first, transcriptSegment{410, 25110, line})
	current = importTranscript(t, current, last, transcriptSegment{130, 435, line})
	// The selector order is deliberately the reverse of the authored scene order.
	scope := []string{"--project", root}
	request := append(slices.Clone(scope), "compare", "--term", term,
		"--at", "a-closing:check-in:150:370", "--at", "z-opening:check-in:700:24220")
	var wantPCM []int16
	var wantIndex []batchIndexEntry
	wantPCM, wantIndex = appendStereoReelClip(wantPCM, wantIndex, "z-opening check-in dispatcher", first.Digest, firstPCM, 700*48, 24220*48)
	wantPCM, wantIndex = appendStereoReelClip(wantPCM, wantIndex, "a-closing check-in pilot", last.Digest, lastPCM, 150*48, 370*48)

	caller := t.TempDir()
	t.Chdir(caller)
	call := func(args ...string) commandResult { return runRecordingCommand(t, args...) }
	projectCall := func(args ...string) commandResult { return call(append(slices.Clone(scope), args...)...) }
	reviewState := make([]map[string]map[string]any, 0, 3)
	for _, take := range []recordingView{first, skipped, last} {
		reviewState = append(reviewState, assertTranscriptReviewState(t, current, take, projectCall))
	}
	beforeProject, beforeCaller := snapshotTree(t, root), snapshotTree(t, caller)
	args := append(slices.Clone(request), "--page", "1")
	total := len(wantPCM) / 6
	number := 1
	for start := 0; start < total; number++ {
		result := call(args...)
		page := readTermReel(t, current, result)
		if result.stdoutBytes > reelInlineLimit {
			t.Errorf("page %d exceeded the %d-byte transport limit with %d bytes", number, reelInlineLimit, result.stdoutBytes)
		}
		end := page.ReelEndFrame
		if page.Page != number || page.ReelStartFrame != start || end <= start || end > total {
			t.Fatalf("page %d must advance from reel frame %d through at most %d, got page %d covering [%d, %d)",
				number, start, total, page.Page, page.ReelStartFrame, end)
		}
		assertTermReelPage(t, page, wantPCM, wantIndex, start, end)
		if number == 1 {
			assertTermReelSkip(t, page, skipped.Scene, "check-in")
			if !strings.Contains(page.Guidance, "--at") {
				t.Errorf("missing manual timing guidance for skipped occurrences: %q", page.Guidance)
			}
		} else {
			direct := readTermReel(t, current, call(append(slices.Clone(request), "--page", strconv.Itoa(number))...))
			if !reflect.DeepEqual(page, direct) {
				t.Errorf("direct page %d differed from the continuation", number)
			}
		}
		if end < total && (len(page.NextArgs) == 0 || !slices.Contains(page.NextArgs, term)) {
			t.Fatalf("page %d needs runnable continuation for %q, got %q", number, term, page.NextArgs)
		}
		if end == total && len(page.NextArgs) != 0 {
			t.Errorf("final page offers a continuation %q", page.NextArgs)
		}
		start, args = end, page.NextArgs
	}
	if number <= 2 {
		t.Error("the large reel must be paged")
	}
	assertTree(t, caller, beforeCaller)

	const output = "night watch.wav"
	export := readTermReel(t, current, call(append(slices.Clone(request), "--out", output)...))
	assertTermReelSkip(t, export, skipped.Scene, "check-in")
	if export.SampleRate != reelRate || export.Channels != 2 ||
		export.ReelStartFrame != 0 || export.ReelEndFrame != len(wantPCM)/2 || export.AudioURL != "" {
		t.Errorf("export must identify the full stereo WAV, got path %q at %d Hz, %d channels and frames [%d, %d)",
			export.Path, export.SampleRate, export.Channels, export.ReelStartFrame, export.ReelEndFrame)
	}
	if export.Path == "" {
		t.Fatal("export must report the WAV path")
	}
	gotPath, err := filepath.Abs(export.Path)
	requireOK(t, err)
	gotPath, err = filepath.EvalSymlinks(gotPath)
	requireOK(t, err)
	wantPath, err := filepath.EvalSymlinks(filepath.Join(caller, output))
	requireOK(t, err)
	if gotPath != wantPath {
		t.Errorf("export reported %q, want %q", gotPath, wantPath)
	}
	assertTermReelIndex(t, export.Index, wantIndex)
	assertListenStereo(t, readPlaybackWAV(t, caller, output), wantPCM)
	withExport := snapshotTree(t, caller)
	assertPlaybackFailure(t, call(append(slices.Clone(request), "--out", output)...), "AUDIO_OUTPUT_EXISTS")
	assertInterviewRejection(t, call(append(slices.Clone(request), "--out", "conflict.wav", "--page", "1")...))
	assertTree(t, caller, withExport)
	assertTree(t, root, beforeProject)
	for i, take := range []recordingView{first, skipped, last} {
		assertTranscriptVerdictUnchanged(t, reviewState[i], assertTranscriptReviewState(t, current, take, projectCall))
	}
}

func Test_CUE_047_UntimedTermListGuidesAPlayableManualRetry(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	request := []string{"compare", "--term", "harbor light"}
	before := snapshotTree(t, f.root)
	result := f.run(t, request...)
	view := readTermReel(t, f.current, result)
	if len(view.Matches) != 1 || view.Matches[0].Cue != "answer" || view.Matches[0].Timing != "untimed" ||
		view.AudioURL != "" || len(view.Index) != 0 {
		t.Fatalf("untimed comparison must list its occurrence and show an empty reel: %s", result.body)
	}
	assertTermReelIdentity(t, view.Matches[0], f.take)
	assertTermReelSkip(t, view, f.take.Scene, "answer")
	guidance, err := json.Marshal(view.Guidance)
	requireOK(t, err)
	assertWorkflowGuidance(t, guidance, `\b(?:review|listen)\b`)
	assertWorkflowGuidance(t, guidance, `--at\b`)

	noAudio := filepath.Join(t.TempDir(), "empty.wav")
	export := readTermReel(t, f.current, f.run(t, append(slices.Clone(request), "--out", noAudio)...))
	if !reflect.DeepEqual(export.Matches, view.Matches) || export.Path != "" {
		t.Error("export without playable audio must return the same match and omit an output path")
	}
	assertPlaybackFileAbsent(t, noAudio)

	manual := readTermReel(t, f.current, f.run(t, append(request, "--at", "01:answer:15:75")...))
	if len(manual.Index) != 1 || len(manual.Skipped) != 0 {
		t.Fatalf("manual retry must play the previously untimed occurrence, got %d entries and skips %+v",
			len(manual.Index), manual.Skipped)
	}
	assertTermReelIndex(t, manual.Index, []batchIndexEntry{{
		Label:        "01 answer dispatcher",
		SourceDigest: f.take.Digest, SourceSampleRate: reviewRate, SourceStartFrame: 15 * 16, SourceEndFrame: 75 * 16,
		ReelEndFrame: (75 - 15) * 16,
	}})
	rate, channels, pcm := readListenWAV(t, listenAudioURL(t, manual.AudioURL))
	if rate != reviewRate || channels != 1 || !slices.Equal(pcm, f.pcm[15*16:75*16]) {
		t.Error("manual retry did not play the requested samples from the retained take")
	}
	assertTranscriptReviewState(t, f.current, f.take, func(args ...string) commandResult { return f.run(t, args...) })
	assertTree(t, f.root, before)
}

func Test_CUE_047_TermReelHelpBypassesBrokenProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	topic := runRecordingCommand(t, "help", "compare")
	assertEquivalentWorkflowResults(t, topic, runRecordingCommand(t, "compare", "--help"))
	for _, result := range []commandResult{topic, runRecordingCommand(t, "help")} {
		assertWorkflowGuidance(t, result.body, `\bcompare\s+--term\s+<?TEXT\b.*--at\s+<?SCENE:CUE:START_MS:END_MS\b.*--page\s+<?N\b.*--out\s+<?(?:NEW\.wav|FILE)\b`)
	}
	assertTree(t, root, before)
}

func readTermReel(t *testing.T, current projectIdentity, result commandResult) termReelView {
	t.Helper()
	assertInterviewSuccess(t, result, current.Project)
	assertProjectResult(t, result, current)
	assertReviewUnapproved(t, result)
	var view termReelView
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func assertTermReelIdentity(t *testing.T, match termReelMatch, take recordingView) {
	t.Helper()
	if match.Ref != take.Ref || match.SourceDigest != take.Digest || match.Stage != "raw" {
		t.Errorf("match %s:%s identifies %s (%s, %s), want raw %s (%s)", match.Scene, match.Cue,
			match.Ref, match.SourceDigest, match.Stage, take.Ref, take.Digest)
	}
}

func assertTermReelSkip(t *testing.T, view termReelView, scene, cue string) {
	t.Helper()
	if len(view.Skipped) != 1 || view.Skipped[0].unresolvedLine != (unresolvedLine{scene, cue}) ||
		view.Skipped[0].Occurrence != 1 || strings.TrimSpace(view.Skipped[0].Reason) == "" {
		t.Errorf("expected a reason for skipping %s:%s, got %+v", scene, cue, view.Skipped)
	}
}

func importTermReelTake(t *testing.T, current projectIdentity, scene string, durationMS int, amplitude int16) (projectIdentity, recordingView, []int16) {
	t.Helper()
	pcm := make([]int16, durationMS*reelFramesPerMS*2)
	for frame := 0; frame < len(pcm)/2; frame++ {
		// Reverse the ramp at each end to avoid a sudden jump between samples.
		step := frame / 3 % 514
		value := amplitude + int16(min(step, 514-step))
		pcm[2*frame], pcm[2*frame+1] = value-300, value+300
	}
	path := filepath.Join(t.TempDir(), "term performance.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(reelRate, 2, pcm), 0o644))
	current, take := importRecording(t, current, path, scene, "performance", scene+":read")
	requireOK(t, os.Remove(path))
	return current, take, pcm
}

func assertTermReelPage(t *testing.T, page termReelView, stereoPCM []int16, stereoIndex []batchIndexEntry, start, end int) {
	t.Helper()
	rate, channels, pcm := readListenWAV(t, listenAudioURL(t, page.AudioURL))
	if rate != reviewRate || page.SampleRate != rate || channels != 1 || page.Channels != channels || len(pcm) != end-start {
		t.Fatalf("page %d WAV must play %d frames in 16 kHz mono, got %d Hz, %d channels and %d samples",
			page.Page, end-start, rate, channels, len(pcm))
	}
	const compactSampleTolerance = 2
	for i, sample := range pcm {
		offset := (start + i) * 6
		want := (int(stereoPCM[offset]) + int(stereoPCM[offset+1])) / 2
		if delta := int(sample) - want; delta < -compactSampleTolerance || delta > compactSampleTolerance {
			t.Fatalf("reel frame %d = %d, want %d within %d PCM16 units", start+i, sample, want, compactSampleTolerance)
		}
	}
	var want []batchIndexEntry
	for _, entry := range stereoIndex {
		from, to := max(start, entry.ReelStartFrame/3), min(end, entry.ReelEndFrame/3)
		if from >= to {
			continue
		}
		entry.SourceEndFrame = entry.SourceStartFrame + 3*to - entry.ReelStartFrame
		entry.SourceStartFrame += 3*from - entry.ReelStartFrame
		entry.ReelStartFrame, entry.ReelEndFrame = from, to
		want = append(want, entry)
	}
	assertTermReelIndex(t, page.Index, want)
}

func assertTermReelIndex(t *testing.T, got, want []batchIndexEntry) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("reel index has %d entries, want %d", len(got), len(want))
	}
	labels := make(map[string]bool)
	for i, entry := range got {
		if strings.TrimSpace(entry.Label) == "" || labels[entry.Label] {
			t.Errorf("index entry %d needs a distinct label, got %q", i, entry.Label)
		}
		labels[entry.Label] = true
		expected := want[i]
		for _, token := range strings.Fields(expected.Label) {
			if !strings.Contains(strings.ToLower(entry.Label), token) {
				t.Errorf("label %q must identify %q", entry.Label, token)
			}
		}
		entry.Label, expected.Label = "", ""
		if entry != expected {
			t.Errorf("index entry %d = %+v, want %+v", i, entry, expected)
		}
	}
}
