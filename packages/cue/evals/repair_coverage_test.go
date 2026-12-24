package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func Test_CUE_103_EditedReviewMapsMovesRepeatsFadesAndSilence(t *testing.T) {
	const sourceFrames = 21800*reelFramesPerMS + 1
	pcm := listenStereoSamples(sourceFrames)
	for i := range pcm {
		pcm[i] /= 4 // Leave headroom for both contributions to the crossfade.
	}
	f := &stagePerformanceFixture{immutableClipFixture: newImmutableClipFixture(t, reelRate, 2, pcm), pcm: pcm}
	raw := reviewObservation{f.take.Ref, f.take.Digest, "raw", 0, f.take.DurationMS, "agent", "The reading is clear except for the misplaced reply."}
	reportRepairHeard(t, f, raw)

	const recipe = stagedScene + `
a = scene.edit.audio
reply = a.clip(20800, 21100)
scene.set_edit(audio.join([
    a.clip(0, 20800),
    a.clip(21500, 21700),
    reply,
    audio.silence(60),
    reply,
    a.clip(21100, 21500),
    a.clip_frames(21700 * 48, 21800 * 48 + 1),
], crossfade_ms=[0, 40, 0, 0, 0, 0]))
`
	issue := f.choose(t, f.fileIssue(t, f.take, "misplaced-reply", 21600, 21660), "edit", "agent", "delegated")
	f.commit(t, "move-reply", repairLink(issue)+recipe)
	f.cache = t.TempDir()
	edit := f.currentEdit(t)
	const endFrame = 22120*reelFramesPerMS + 1
	if edit.Digest == f.take.Digest || edit.TotalFrames != endFrame {
		t.Fatalf("expected a distinct edit ending at frame %d, got %+v", endFrame, edit)
	}
	assertRepairCoverage(t, edit, "unknown", 0)
	assertRepairResume(t, f, edit, analysisSpan{20900, 20960})

	shown := f.call(t, "show", edit.Ref)
	assertLedgerSuccess(t, shown, f.current)
	var detail struct {
		Ref    string `json:"ref"`
		Digest string `json:"digest"`
		Scene  string `json:"scene"`
		editAudioReport
	}
	requireOK(t, json.Unmarshal(shown.body, &detail))
	if detail.Ref != edit.Ref || detail.Digest != edit.Digest || detail.Scene != f.take.Scene || detail.Frames != endFrame {
		t.Fatalf("show must identify the same committed edit as review: %s", shown.body)
	}

	const pageStart = 18000 * reelFramesPerMS
	result := f.call(t, "review", edit.Ref, "--page", "2")
	assertLedgerSuccess(t, result, f.current)
	var page struct {
		reviewPage
		editAudioReport
	}
	requireOK(t, json.Unmarshal(result.body, &page))
	if page.Page != 2 || page.Ref != edit.Ref || page.Digest != edit.Digest || page.Scene != f.take.Scene ||
		page.Stage != "edited" || page.SourceSampleRate != reelRate || page.StartFrame != pageStart || page.EndFrame != endFrame {
		t.Fatalf("page 2 must keep the edit's absolute frame coordinates and final frame: %s", result.body)
	}

	// Both source contributors are present in [20960, 21000), and the
	// 20800–21100 ms source span appears a second time after the silence.
	frame := func(ms int) int { return ms * reelFramesPerMS }
	source := func(start, end, out int) editMapSpan {
		return editMapSpan{Kind: "source", SourceDigest: f.take.Digest, SourceStart: frame(start), SourceEnd: frame(end),
			ResultStart: frame(out), ResultEnd: frame(out + end - start)}
	}
	want := []editMapSpan{
		source(18000, 20800, 18000),
		source(21500, 21700, 20800),
		source(20800, 21100, 20960),
		{Kind: "gap", ResultStart: frame(21260), ResultEnd: frame(21320)},
		source(20800, 21100, 21320),
		source(21100, 21500, 21620),
		{Kind: "source", SourceDigest: f.take.Digest, SourceStart: frame(21700), SourceEnd: sourceFrames,
			ResultStart: frame(22020), ResultEnd: endFrame},
	}
	assertRepairPageMap(t, detail.TimeMap.Spans, pageStart, endFrame, want)
	for _, span := range page.TimeMap.Spans {
		if span.ResultStart < pageStart || span.ResultEnd > endFrame {
			t.Errorf("page map contains a span outside the page: %+v", span)
		}
	}
	assertRepairPageMap(t, page.TimeMap.Spans, pageStart, endFrame, want)

	path := filepath.Join(t.TempDir(), "edit-page.wav")
	play := f.call(t, fillWorkflowArgs(t, page.ListenArgs, path)...)
	assertLedgerSuccess(t, play, f.current)
	assertListenInterval(t, play, edit.Digest, reelRate, pageStart, endFrame)
	wav, err := os.ReadFile(path)
	requireOK(t, err)
	rate, channels, samples := readListenWAV(t, wav)
	if rate != 16000 || channels != 1 || len(samples) == 0 {
		t.Fatalf("page handle must export playable compact audio, got %d Hz, %d channels, %d samples", rate, channels, len(samples))
	}
	assertRepairCoverage(t, f.currentEdit(t), "unknown", 0)

	reportRepairHeard(t, f, reviewObservation{edit.Ref, edit.Digest, "edited", 20900, 20990, "agent", "The moved line comes in clearly."})
	reportRepairHeard(t, f, reviewObservation{edit.Ref, edit.Digest, "edited", 20960, 21340, "agent", "Heard the fade, the pause, and the repeated line."})
	assertRepairCoverage(t, f.currentEdit(t), "partial", 440*reelFramesPerMS)
	assertReviewCoverageFields(t, f.call(t, "status", "01").body, f.take, "complete", sourceFrames)
	assertRepairObservations(t, f, raw.Ref, raw)
}

func Test_CUE_104_ChangedRepairRestoresTheEarliestCheckAndKeepsItsHistory(t *testing.T) {
	f := newStagePerformance(t)
	rawWindow := analysisSpan{530, 560}
	first := f.choose(t, f.fileIssue(t, f.take, "early-reply", rawWindow.StartMS, rawWindow.EndMS), "edit", "agent", "delegated")
	second := f.choose(t, f.fileIssue(t, f.take, "late-reply", 780, 810), "edit", "agent", "delegated")
	f.commit(t, "trim-opening", repairLink(first)+repairLink(second)+stagedScene+
		"scene.set_edit(scene.edit.audio.remove(0, 300))\n")
	old := f.currentEdit(t)
	assertRepairResume(t, f, old, analysisSpan{230, 260})
	oldHeard := reviewObservation{old.Ref, old.Digest, "edited", 120, 280, "agent", "Heard the early reply after the first trim."}
	reportRepairHeard(t, f, oldHeard)
	assertRepairCoverage(t, f.currentEdit(t), "partial", 160*reelFramesPerMS)
	oldPass := passRepairCheck(t, f, first.ID, old, analysisSpan{225, 265}, "The early reply follows the cue clearly.")
	assertRepairResume(t, f, old, analysisSpan{480, 510})

	second = f.issue(t, second.ID)
	f.commit(t, "tighten-opening", repairLink(second)+stagedScene+
		"scene.set_edit(scene.edit.audio.remove(0, 100))\n")
	f.cache = t.TempDir()
	active := f.currentEdit(t)
	if active.Ref == old.Ref || active.Digest == old.Digest {
		t.Fatalf("the second trim must create a distinct edit, got %+v and %+v", old, active)
	}
	assertRepairCoverage(t, active, "unknown", 0)
	assertRepairObservations(t, f, old.Ref, oldHeard)
	assertRepairObservations(t, f, active.Ref)

	// Both numeric ranges fit in the new edit. Neither the original take's
	// digest nor the previous edit's digest identifies that audio.
	for _, stale := range []struct {
		digest string
		window analysisSpan
	}{
		{f.take.Digest, rawWindow},
		{old.Digest, analysisSpan{130, 160}},
	} {
		result := f.call(t, heardReviewArgs(active.Ref, stale.digest, "These offsets came from a different recording.", stale.window.StartMS, stale.window.EndMS)...)
		assertPlaybackFailure(t, result, "STALE_AUDIO_SOURCE")
		assertSceneErrorSubject(t, result, active.Ref)
	}
	outsideEdit := f.call(t, heardReviewArgs(active.Ref, active.Digest, "These offsets fit only the raw take.", 800, 900)...)
	assertPlaybackFailure(t, outsideEdit, "INVALID_HEARD_RANGE")
	assertSceneErrorSubject(t, outsideEdit, active.Ref)
	assertRepairObservations(t, f, active.Ref)

	// The earlier pass belongs to the previous timing. It must return to
	// the front of the check queue before the later reply.
	window := analysisSpan{130, 160}
	handoff := assertRepairResume(t, f, active, window)
	if len(handoff.IssueOutcomes) != 0 {
		t.Errorf("prior pass on %s still appears as a current outcome: %+v", old.Ref, handoff.IssueOutcomes)
	}
	before := f.call(t, "history", "issue:"+first.ID)
	first = f.issue(t, first.ID)
	result := f.call(t, verifyIssueArgs(first, "pass", active.Ref, rawWindow, "These offsets are from the raw take.")...)
	assertPlaybackFailure(t, result, "INVALID_ISSUE_RANGE")
	assertSceneErrorSubject(t, result, active.Ref)
	assertEquivalentWorkflowResults(t, before, f.call(t, "history", "issue:"+first.ID))
	assertRepairResume(t, f, active, window)

	newHeard := reviewObservation{active.Ref, active.Digest, "edited", 125, 165, "agent", "Heard the early reply at its new output position."}
	reportRepairHeard(t, f, newHeard)
	assertRepairCoverage(t, f.currentEdit(t), "partial", 40*reelFramesPerMS)
	newPass := passRepairCheck(t, f, first.ID, active, analysisSpan{125, 165}, "The shorter lead-in preserves the clear reply.")
	handoff = assertRepairResume(t, f, active, analysisSpan{380, 410})
	summary := newPass
	summary.Evidence = ""
	if !slices.Equal(handoff.IssueOutcomes, []issueOutcome{{first.ID, summary}}) {
		t.Errorf("handoff must identify the newly verified edit %s, got %+v", active.Ref, handoff.IssueOutcomes)
	}
	history := f.call(t, "history", "issue:"+first.ID)
	assertLedgerSuccess(t, history, f.current)
	var events struct{ History []issueHistoryEvent }
	requireOK(t, json.Unmarshal(history.body, &events))
	var passes []issueVerification
	for _, event := range events.History {
		if event.Verification != nil && event.Verification.Outcome == "pass" {
			passes = append(passes, *event.Verification)
		}
	}
	if !slices.Equal(passes, []issueVerification{oldPass, newPass}) {
		t.Errorf("issue history must preserve both passes in order, got %s", history.body)
	}
	assertRepairObservations(t, f, old.Ref, oldHeard)
	assertRepairObservations(t, f, active.Ref, newHeard)
}

func reportRepairHeard(t *testing.T, f *stagePerformanceFixture, want reviewObservation) {
	t.Helper()
	result := f.call(t, heardReviewArgs(want.Ref, want.Digest, want.Note, want.StartMS, want.EndMS)...)
	assertLedgerSuccess(t, result, f.current)
	var got reviewObservation
	requireOK(t, json.Unmarshal(result.body, &got))
	if got != want {
		t.Errorf("heard receipt = %+v, want %+v", got, want)
	}
	assertReviewUnapproved(t, result)
}

func assertRepairObservations(t *testing.T, f *stagePerformanceFixture, ref string, want ...reviewObservation) {
	t.Helper()
	if got := readReviewObservations(t, f.current, f.call(t, "history", ref)); !slices.Equal(got, want) {
		t.Errorf("observations for %s = %+v, want %+v", ref, got, want)
	}
}

func assertRepairCoverage(t *testing.T, edit reviewCoverage, state string, frames int) {
	t.Helper()
	if edit.Stage != "edited" || edit.Status != state || edit.CoveredFrames == nil || *edit.CoveredFrames != frames {
		t.Errorf("expected %s edited coverage with %d heard frames, got %+v", state, frames, edit)
	}
}

func assertRepairResume(t *testing.T, f *stagePerformanceFixture, edit reviewCoverage, window analysisSpan) issueHandoff {
	t.Helper()
	next := f.call(t, "next")
	assertLedgerSuccess(t, next, f.current)
	var handoff struct {
		issueHandoff
		Window struct {
			Ref        string `json:"ref"`
			SampleRate int    `json:"sample_rate"`
			reviewFrames
		} `json:"verification_window"`
	}
	requireOK(t, json.Unmarshal(next.body, &handoff))
	start, end := window.StartMS*reelFramesPerMS, window.EndMS*reelFramesPerMS
	if handoff.Window.Ref != edit.Ref || handoff.Window.SampleRate != reelRate ||
		handoff.Window.reviewFrames != (reviewFrames{start, end}) || len(handoff.NextArgs) == 0 {
		t.Fatalf("next must resume the check on %s at edited frames [%d, %d), got %s", edit.Ref, start, end, next.body)
	}
	play := f.call(t, handoff.NextArgs...)
	assertLedgerSuccess(t, play, f.current)
	result := readListenResult(t, play)
	if result.Digest != edit.Digest || result.SourceSampleRate != reelRate || result.StartFrame > start || result.EndFrame < end {
		t.Errorf("resume playback must cover edited frames [%d, %d) on %s, got %+v", start, end, edit.Ref,
			reviewFrames{result.StartFrame, result.EndFrame})
	}
	return handoff.issueHandoff
}

func passRepairCheck(t *testing.T, f *stagePerformanceFixture, id string, edit reviewCoverage, span analysisSpan, evidence string) issueVerification {
	t.Helper()
	result := f.call(t, verifyIssueArgs(f.issue(t, id), "pass", edit.Ref, span, evidence)...)
	assertLedgerSuccess(t, result, f.current)
	var got issueOutcome
	requireOK(t, json.Unmarshal(result.body, &got))
	want := issueVerification{edit.Ref, edit.Digest, "edited", span, "agent", "pass", evidence}
	if got.ID != id || got.Verification != want {
		t.Fatalf("expected a passing check bound to the edited audio: %+v, got %s", want, result.body)
	}
	return got.Verification
}

func assertRepairPageMap(t *testing.T, spans []editMapSpan, start, end int, want []editMapSpan) {
	t.Helper()
	// Restrict the full map to the page and rebase the result clock for the
	// shared contributor assertion. Source coordinates stay absolute.
	var report editAudioReport
	report.Frames = end - start
	for _, span := range spans {
		first, last := max(start, span.ResultStart), min(end, span.ResultEnd)
		if first >= last {
			continue
		}
		if span.Kind == "source" {
			span.SourceStart += first - span.ResultStart
			span.SourceEnd -= span.ResultEnd - last
		}
		span.ResultStart, span.ResultEnd = first-start, last-start
		report.TimeMap.Spans = append(report.TimeMap.Spans, span)
	}
	want = slices.Clone(want)
	for i := range want {
		want[i].ResultStart -= start
		want[i].ResultEnd -= start
	}
	assertEditTimeMap(t, report, end-start, want)
}
