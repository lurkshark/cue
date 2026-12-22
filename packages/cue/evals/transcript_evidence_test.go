package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type transcriptSegment struct {
	StartMS int    `json:"start_ms"`
	EndMS   int    `json:"end_ms"`
	Text    string `json:"text"`
}

type transcriptMatch struct {
	Cue        string `json:"cue"`
	Voice      string `json:"voice"`
	ScriptText string `json:"script_text"`
	Timing     string `json:"timing"`
	StartMS    *int   `json:"start_ms"`
	EndMS      *int   `json:"end_ms"`
}

type transcriptDifference struct {
	Kind           string   `json:"kind"`
	Cue            string   `json:"cue"`
	Voice          string   `json:"voice"`
	ScriptText     string   `json:"script_text"`
	TranscriptText string   `json:"transcript_text"`
	ListenArgs     []string `json:"listen_args"`
}

type transcriptReview struct {
	Take        string                 `json:"take"`
	AudioSHA256 string                 `json:"audio_sha256"`
	Matches     []transcriptMatch      `json:"matches"`
	Differences []transcriptDifference `json:"differences"`
	NextArgs    []string               `json:"next_args"`
}

func Test_CUE_041_AlignmentRetainsNormalizedRepeatedPhrasesInOrder(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", dialogueScene(source,
		spokenCue("repeat-z", "dispatcher", "ÉCHO, check in!"),
		spokenCue("middle", "dispatcher", "Record the lantern code."),
		spokenCue("repeat-a", "dispatcher", "Écho, check in!"),
	))
	current, take, _ := transcriptTake(t, current, "01", "local:rehearsal", 2600, 1900)

	caller := t.TempDir()
	reopen := voiceSampleReopen(t, caller)
	scope := []string{"--project", root}
	segments := []transcriptSegment{
		{110, 440, "Well, écho check in."},
		{570, 910, "RECORD the lantern code"},
		{1440, 1790, "écho CHECK IN"},
	}
	const file = "transcript.json"
	writeStory(t, filepath.Join(root, file), "{invalid competing input")
	writeTranscript(t, filepath.Join(caller, file), take.Digest, segments...)
	imported := reopen(append(scope, "import", "transcript", file, "--take", strings.TrimPrefix(take.Ref, "take:"))...)
	ref := alignmentRef(t, current, imported)
	requireOK(t, os.Remove(filepath.Join(caller, file)))

	shown := reopen(append(scope, "show", ref)...)
	assertProjectResult(t, shown, imported.projectIdentity)
	var alignment struct {
		transcriptReview
		Ref           string              `json:"ref"`
		Segments      []transcriptSegment `json:"segments"`
		UnmatchedText []string            `json:"unmatched_text"`
	}
	requireOK(t, json.Unmarshal(shown.body, &alignment))
	if alignment.Ref != ref || alignment.Take != take.Ref || alignment.AudioSHA256 != take.Digest ||
		!slices.Equal(alignment.Segments, segments) {
		t.Errorf("alignment must preserve the take identity and original ordered segments: %s", shown.body)
	}
	assertCueMatches(t, alignment.Matches, "estimated", "repeat-z", "middle", "repeat-a")
	for i, match := range alignment.Matches {
		if match.Voice != "dispatcher" || match.StartMS == nil || match.EndMS == nil ||
			*match.StartMS < segments[i].StartMS || *match.EndMS > segments[i].EndMS || *match.StartMS >= *match.EndMS {
			t.Errorf("cue %s needs its own estimate in segment %+v, got %+v", match.Cue, segments[i], match)
		}
	}
	if len(alignment.UnmatchedText) != 1 || !strings.EqualFold(strings.Trim(alignment.UnmatchedText[0], " ,.!?"), "well") {
		t.Errorf("alignment must retain the unmatched introduction, got %q", alignment.UnmatchedText)
	}
	diff := readTranscriptReview(t, imported.projectIdentity, reopen(append(scope, "review", take.Ref, "--diff")...))
	if len(diff.Differences) != 1 || diff.Differences[0].Kind != "addition" ||
		!strings.EqualFold(strings.Trim(diff.Differences[0].TranscriptText, " ,.!?"), "well") {
		t.Errorf("case and punctuation differences must leave only the unmatched introduction, got %+v", diff.Differences)
	}
}

func Test_CUE_041_RejectsTranscriptForWrongAudioOrInvalidTimes(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	current, original, _ := transcriptTake(t, current, "01", "selected", 1000, -1190)
	current, alternate, _ := transcriptTake(t, current, "01", "alternate", 1000, 2710)
	file := filepath.Join(t.TempDir(), "candidate.json")
	valid := transcriptSegment{200, 400, "Can you see the harbor light?"}
	before := snapshotTree(t, root)
	for _, tc := range []struct {
		name, digest string
		segments     []transcriptSegment
	}{
		{"different take's digest", alternate.Digest, []transcriptSegment{valid}},
		{"reverse range", original.Digest, []transcriptSegment{valid, {700, 600, "Reverse."}}},
		{"empty range", original.Digest, []transcriptSegment{valid, {600, 600, "No interval."}}},
		{"segments out of order", original.Digest, []transcriptSegment{valid, {20, 170, "Earlier."}}},
		{"negative start", original.Digest, []transcriptSegment{{-1, 17, "Early."}}},
		{"past EOF", original.Digest, []transcriptSegment{valid, {900, original.DurationMS + 1, "Late."}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTranscript(t, file, tc.digest, tc.segments...)
			result := runRecordingCommand(t, "import", "transcript", file, "--take", "selected")
			assertInterviewRejection(t, result)
			if result.Error.Code == "USAGE" {
				t.Errorf("valid argv needs a transcript diagnostic for %s, got %s", tc.name, result.body)
			}
			assertTree(t, root, before)
			assertProjectResult(t, runRecordingCommand(t, "show", original.Ref), current)
		})
	}

	// An end boundary equal to the duration is valid.
	valid.EndMS = original.DurationMS
	current = importTranscript(t, current, original, valid)
	assertRecordingCheck(t, current, "01", currentRecording("performance", original))
}

func Test_CUE_042_DifferencesLeadToPlayableApproximateEvidence(t *testing.T) {
	_, current, source := sceneBookProject(t, "integrated-scene@1")
	const before = "Check the relay before the watch."
	const after = "Log the reading after the watch."
	const target = "Report the northern lantern now and close the gate gently before dawn."
	document := dialogueScene(source,
		spokenCue("before", "dispatcher", before),
		spokenCue("report", "dispatcher", target),
		spokenCue("after", "dispatcher", after),
	)
	current = writeBookScene(t, current, "01", document)
	current, take, pcm := transcriptTake(t, current, "01", "rehearsal", 14000, 4200)
	current, copyTake, _ := transcriptTake(t, current, "01", "same-bytes", 14000, 4200)
	if take.Digest != copyTake.Digest {
		t.Fatal("fixture needs two take identities for identical bytes")
	}
	segment := transcriptSegment{6200, 7420,
		before + " Report the eastern lantern now please and close the gate before dawn. " + after}
	offline := playbackFixture{cache: t.TempDir(), now: time.UnixMilli(1900000000000)}
	call := func(args ...string) commandResult { return offline.run(t, offline.now, args...) }
	baseline := assertTranscriptReviewState(t, current, take, call)
	current = importTranscript(t, current, take, segment)
	assertTranscriptVerdictUnchanged(t, baseline, assertTranscriptReviewState(t, current, take, call))
	diff := readTranscriptReview(t, current, call("review", take.Ref, "--diff"))
	if diff.Take != take.Ref || diff.AudioSHA256 != take.Digest {
		t.Errorf("diff must identify the exact take and original digest: %+v", diff)
	}
	assertCueMatches(t, diff.Matches, "estimated", "before", "report", "after")
	for i, match := range diff.Matches {
		if want := []string{before, target, after}[i]; match.ScriptText != want || match.Voice != "dispatcher" {
			t.Errorf("review must preserve the surrounding script %q and its speaker, got %+v", want, match)
		}
		if match.StartMS == nil || match.EndMS == nil || *match.StartMS < segment.StartMS || *match.EndMS > segment.EndMS ||
			*match.StartMS >= *match.EndMS {
			t.Fatalf("shared-segment cue %s needs a playable estimate within the segment, got %+v", match.Cue, match)
		}
	}
	if len(diff.Differences) != 3 {
		t.Fatalf("expected three differences, got %+v", diff.Differences)
	}

	wants := map[string][2]string{
		"substitution": {"northern", "eastern"},
		"omission":     {"gently", ""},
		"addition":     {"", "please"},
	}
	for _, item := range diff.Differences {
		want, found := wants[item.Kind]
		if !found || item.Cue != "report" || item.Voice != "dispatcher" ||
			!strings.EqualFold(strings.Trim(item.ScriptText, " ,.!?"), want[0]) ||
			!strings.EqualFold(strings.Trim(item.TranscriptText, " ,.!?"), want[1]) {
			t.Errorf("wrong difference or speaker context: %+v", item)
		}
		delete(wants, item.Kind)
		if len(item.ListenArgs) == 0 || item.ListenArgs[0] == "cue" {
			t.Fatalf("difference needs runnable listening args: %+v", item)
		}
		heard := playTranscriptWindow(t, call, item.ListenArgs, take, pcm)
		report := diff.Matches[1]
		if heard.StartFrame >= *report.EndMS*16 || heard.EndFrame <= *report.StartMS*16 ||
			(heard.StartFrame == 0 && heard.EndFrame == take.Frames) {
			t.Errorf("playback window [%d, %d) must focus on the reported line at [%d, %d) ms",
				heard.StartFrame, heard.EndFrame, *report.StartMS, *report.EndMS)
		}
	}

	assertTranscriptVerdictUnchanged(t, baseline, assertTranscriptReviewState(t, current, take, call))
	assertManualTranscriptReview(t, current, copyTake, pcm, call, "before", "report", "after")
	assertBookDocument(t, current, "scene:01", document)
	assertRecordingCheck(t, current, "01", currentRecording("performance", take))
}

func Test_CUE_042_UntimedMatchesKeepManualReviewAvailable(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	call := func(args ...string) commandResult { return f.run(t, args...) }
	baseline := assertTranscriptReviewState(t, f.current, f.take, call)
	assertManualTranscriptReview(t, f.current, f.take, f.pcm, call, "answer")
	assertTranscriptVerdictUnchanged(t, baseline, assertTranscriptReviewState(t, f.current, f.take, call))

	f.current = importTranscript(t, f.current, f.take, transcriptSegment{100, 800, "Can you see the harbor light?"})
	assertTranscriptVerdictUnchanged(t, baseline, assertTranscriptReviewState(t, f.current, f.take, call))
	equal := readTranscriptReview(t, f.current, call("review", f.take.Ref, "--diff"))
	assertCueMatches(t, equal.Matches, "estimated", "answer")
	if len(equal.Differences) != 0 {
		t.Errorf("identical text was reported as a discrepancy: %+v", equal.Differences)
	}
	assertTranscriptVerdictUnchanged(t, baseline, assertTranscriptReviewState(t, f.current, f.take, call))
	assertRecordingCheck(t, f.current, "01", currentRecording("performance", f.take))
}

func assertManualTranscriptReview(t *testing.T, current projectIdentity, take recordingView, pcm []int16, call func(...string) commandResult, cues ...string) {
	t.Helper()
	diff := readTranscriptReview(t, current, call("review", take.Ref, "--diff"))
	if diff.Take != take.Ref || diff.AudioSHA256 != take.Digest || len(diff.Differences) != 0 {
		t.Errorf("untimed review must identify its take and report no inferred differences: %+v", diff)
	}
	assertCueMatches(t, diff.Matches, "untimed", cues...)
	for _, match := range diff.Matches {
		if match.StartMS != nil || match.EndMS != nil || match.Voice != "dispatcher" {
			t.Errorf("untimed match must identify the speaker without inventing a range: %+v", match)
		}
	}
	if len(diff.NextArgs) == 0 {
		t.Fatal("untimed review needs a runnable manual review command")
	}
	page := readReviewPage(t, current, take, call(diff.NextArgs...))
	playTranscriptWindow(t, call, page.ListenArgs, take, pcm)
}

func assertCueMatches(t *testing.T, matches []transcriptMatch, timing string, cues ...string) {
	t.Helper()
	var got []string
	for _, match := range matches {
		got = append(got, match.Cue)
		if match.Timing != timing {
			t.Errorf("cue %s timing = %q, want %q", match.Cue, match.Timing, timing)
		}
	}
	if !slices.Equal(got, cues) {
		t.Fatalf("matched dialogue cues = %q, want %q", got, cues)
	}
}

func playTranscriptWindow(t *testing.T, call func(...string) commandResult, args []string, take recordingView, pcm []int16) listenView {
	t.Helper()
	output := filepath.Join(t.TempDir(), "evidence.wav")
	if slices.Contains(args, "<path>") {
		args = fillWorkflowArgs(t, args, output)
	}
	result := call(args...)
	view := readListenResult(t, result)
	if view.StartFrame < 0 || view.StartFrame >= view.EndFrame || view.EndFrame > len(pcm) {
		t.Fatalf("invalid playback window [%d, %d) for %d frames", view.StartFrame, view.EndFrame, len(pcm))
	}
	assertListenInterval(t, result, take.Digest, take.SampleRate, view.StartFrame, view.EndFrame)
	var wav []byte
	if view.AudioURL != "" {
		wav = listenAudioURL(t, view.AudioURL)
	} else {
		var err error
		wav, err = os.ReadFile(output)
		requireOK(t, err)
	}
	rate, channels, samples := readListenWAV(t, wav)
	if rate != reviewRate || channels != 1 || !slices.Equal(samples, pcm[view.StartFrame:view.EndFrame]) {
		t.Errorf("evidence window did not play %s's retained audio", take.Ref)
	}
	return view
}

func readTranscriptReview(t *testing.T, current projectIdentity, result commandResult) transcriptReview {
	t.Helper()
	assertInterviewSuccess(t, result, current.Project)
	assertProjectResult(t, result, current)
	assertReviewUnapproved(t, result)
	var view transcriptReview
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func assertTranscriptReviewState(t *testing.T, current projectIdentity, take recordingView, call func(...string) commandResult) map[string]map[string]any {
	t.Helper()
	history := call("history", take.Ref)
	if observations := readReviewObservations(t, current, history); len(observations) != 0 {
		t.Errorf("transcript evidence or playback recorded an observation: %+v", observations)
	}
	status := call("status", strings.TrimPrefix(take.Scene, "scene:"))
	assertProjectResult(t, status, current)
	assertReviewCoverageFields(t, status.body, take, "unknown", 0)
	shown := call("show", take.Ref)
	assertProjectResult(t, shown, current)
	assertReviewUnapproved(t, shown)

	// Compare public recording state even if a verdict appears outside the heard
	// observations or coverage fields. Transcript imports may advance the revision.
	state := make(map[string]map[string]any)
	for command, result := range map[string]commandResult{"history take": history, "status scene": status, "show take": shown} {
		var fields map[string]any
		requireOK(t, json.Unmarshal(result.body, &fields))
		delete(fields, "revision")
		delete(fields, "next_args")
		state[command] = fields
	}
	return state
}

func assertTranscriptVerdictUnchanged(t *testing.T, before, after map[string]map[string]any) {
	t.Helper()
	for command, want := range before {
		if got := after[command]; !reflect.DeepEqual(got, want) {
			t.Errorf("transcript evidence must leave %s without a recorded verification or failure: before %+v, after %+v", command, want, got)
		}
	}
}

func writeTranscript(t *testing.T, path, digest string, segments ...transcriptSegment) {
	t.Helper()
	body, err := json.Marshal(struct {
		AudioSHA256 string              `json:"audio_sha256"`
		Segments    []transcriptSegment `json:"segments"`
	}{digest, segments})
	requireOK(t, err)
	writeStory(t, path, string(body))
}

func alignmentRef(t *testing.T, current projectIdentity, result commandResult) string {
	t.Helper()
	assertInterviewSuccess(t, result, current.Project)
	var receipt struct{ Ref string }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if id, ok := strings.CutPrefix(receipt.Ref, "alignment:"); !ok || id == "" {
		t.Fatalf("transcript import must return a showable alignment reference: %s", result.body)
	}
	return receipt.Ref
}

func importTranscript(t *testing.T, current projectIdentity, take recordingView, segments ...transcriptSegment) projectIdentity {
	t.Helper()
	file := filepath.Join(t.TempDir(), "transcript.json")
	writeTranscript(t, file, take.Digest, segments...)
	result := runRecordingCommand(t, "import", "transcript", file, "--take", strings.TrimPrefix(take.Ref, "take:"))
	alignmentRef(t, current, result)
	return result.projectIdentity
}

func transcriptTake(t *testing.T, current projectIdentity, scene, id string, durationMS int, amplitude int16) (projectIdentity, recordingView, []int16) {
	t.Helper()
	pcm := make([]int16, durationMS*(reviewRate/1000))
	for i := range pcm {
		pcm[i] = amplitude + int16(i%257)
	}
	path := filepath.Join(t.TempDir(), id+".wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(reviewRate, 1, pcm), 0o644))
	current, take := importRecording(t, current, path, scene, "performance", id)
	requireOK(t, os.Remove(path))
	return current, take, pcm
}

func spokenCue(id, voice, value string) sceneCue {
	return sceneCue{ID: id, Kind: "dialogue", Voice: voice, Text: value}
}

func dialogueScene(source string, cues ...sceneCue) sceneDocument {
	document := readyScene(source)
	document.Cues, document.Turns = cues, nil
	for _, cue := range cues {
		document.Turns = append(document.Turns, sceneTurn{Cue: cue.ID, Delivery: "At a measured pace."})
	}
	return document
}

func Test_CUE_041_TranscriptHelpBypassesBrokenProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	for _, tc := range []struct {
		topic []string
		shape string
	}{
		{[]string{"import", "transcript"}, `\bimport transcript\s+<?FILE>?\s+--take\s+<?(?:take:)?ID\b`},
		{[]string{"review"}, `\breview\b[^\r\n]*--diff\b`},
		{[]string{"show"}, `\bshow\b[^\r\n]*\balignment:ID\b`},
	} {
		t.Run(strings.Join(tc.topic, " "), func(t *testing.T) {
			help := runCommand(t, append([]string{"help"}, tc.topic...)...)
			assertEquivalentWorkflowResults(t, help, runCommand(t, append(slices.Clone(tc.topic), "--help")...))
			assertWorkflowGuidance(t, runCommand(t, "help").body, tc.shape)
			assertWorkflowGuidance(t, help.body, tc.shape)
		})
	}
	assertTree(t, root, before)
}
