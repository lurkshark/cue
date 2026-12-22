package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	originalReading    = "dock-original"
	replacementReading = "dock-retake"
	savedRepair        = "dock-short-pause"
	recallReason       = "Return to the earlier pause while preserving the later cut for comparison."
	laterCut           = stagedScene + "scene.set_edit(scene.edit.audio.remove(420, 500))\n"
)

func Test_CUE_101_NamedEditReplaysItsOriginalCutsAfterNewerWork(t *testing.T) {
	f := newStagePerformance(t)
	replacementPCM := listenStereoSamples(stagedSourceFrames + 233)
	for i := range replacementPCM {
		replacementPCM[i] = -replacementPCM[i] / 2
	}
	incoming := filepath.Join(t.TempDir(), "replacement.wav")
	requireOK(t, os.WriteFile(incoming, pcm16WAV(reelRate, 2, replacementPCM), 0o644))
	var replacement recordingView
	f.current, replacement = importRecording(t, f.current, incoming, "01", "performance", "replacement", "--project", f.root)
	requireOK(t, os.Remove(incoming))
	for _, reading := range []struct{ name, ref string }{
		{originalReading, "current"},
		{replacementReading, "t2"},
	} {
		assertLedgerSuccess(t, f.call(t, "takes", "01", "--keep", reading.name, reading.ref, "--reason", keepReason), f.current)
	}

	f.commit(t, "shorten-pause", stagedScene+stagedRepair)
	old := f.currentEdit(t)
	originalMaster := f.master(t)
	if old.Digest != originalMaster.Digest {
		t.Fatalf("edit digest %q differs from the initial master digest %q", old.Digest, originalMaster.Digest)
	}
	keepEditedReading(t, f)
	f.commit(t, "cut-later-passage", laterCut)
	live := f.currentEdit(t)
	if live.Ref == old.Ref || live.Digest == old.Digest {
		t.Fatalf("fixture did not create a different active edit: %+v", live)
	}
	f.cache, f.now = t.TempDir(), f.now.Add(2*time.Hour)
	status, takes := f.call(t, "status", "01"), f.call(t, "takes", "01")

	detail := f.call(t, "show", old.Ref)
	assertLedgerSuccess(t, detail, f.current)
	var shown struct {
		Ref    string `json:"ref"`
		Scene  string `json:"scene"`
		Digest string `json:"digest"`
		editAudioReport
	}
	requireOK(t, json.Unmarshal(detail.body, &shown))
	if shown.Ref != old.Ref || shown.Scene != f.take.Scene || shown.Digest != old.Digest {
		t.Fatalf("show did not identify the saved edit: %s", detail.body)
	}
	assertEditTimeMap(t, shown.editAudioReport, stagedResultFrames, f.repairMap())

	repairPCM := f.repairedPCM()
	listen := f.call(t, "listen", old.Ref, "--stereo")
	assertLedgerSuccess(t, listen, f.current)
	view := assertListenInterval(t, listen, old.Digest, reelRate, 0, len(repairPCM)/2)
	assertListenStereo(t, listenAudioURL(t, view.AudioURL), repairPCM)

	replayPath := filepath.Join(t.TempDir(), "saved.wav")
	replay := f.call(t, "takes", "01", "--compare", savedRepair, "--out", replayPath)
	assertLedgerSuccess(t, replay, f.current)
	assertRecallReel(t, replay, replayPath, []recallClip{
		{savedRepair, old.Digest, repairPCM, analysisSpan{0, (len(repairPCM)/2 + reelFramesPerMS - 1) / reelFramesPerMS}},
	})

	clips := []recallClip{
		{originalReading, f.take.Digest, f.pcm, analysisSpan{193, 281}},
		{replacementReading, replacement.Digest, replacementPCM, analysisSpan{251, 327}},
		{savedRepair, old.Digest, repairPCM, analysisSpan{178, 263}},
	}
	args := []string{"takes", "01", "--compare"}
	for _, clip := range clips {
		args = append(args, fmt.Sprintf("%s:%d:%d", clip.label, clip.StartMS, clip.EndMS))
	}
	path := filepath.Join(t.TempDir(), "comparison.wav")
	reel := f.call(t, append(args, "--out", path)...)
	assertLedgerSuccess(t, reel, f.current)
	assertRecallReel(t, reel, path, clips)
	assertPlaybackFailure(t, f.call(t, "takes", "01", "--keep", savedRepair, "edited", "--reason", keepReason), "PERFORMANCE_NAME_CONFLICT")
	assertEquivalentWorkflowResults(t, status, f.call(t, "status", "01"))
	assertEquivalentWorkflowResults(t, takes, f.call(t, "takes", "01"))
	assertDecisions(t, f.current, f.call(t, "history"))
}

func Test_CUE_101_SavedEditRejectsChangedRenderOrOriginal(t *testing.T) {
	f := newStagePerformance(t)
	f.commit(t, "keep-first-cut", stagedScene+stagedRepair)
	old := f.currentEdit(t)
	keepEditedReading(t, f)
	f.commit(t, "keep-working", laterCut)
	status := f.call(t, "status", "01")

	for _, tc := range []struct {
		name    string
		samples []int16
	}{
		{"render bytes", f.repairedPCM()},
		{"original bytes", f.pcm},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restore := damageRetainedRecording(t, f.root, pcm16WAV(reelRate, 2, tc.samples))
			t.Cleanup(restore)
			f.cache = t.TempDir()
			before := snapshotTree(t, f.root)
			target := filepath.Join(t.TempDir(), "must-not-write.wav")
			for _, args := range [][]string{
				{"listen", old.Ref, "--stereo", "--out", target},
				{"takes", "01", "--compare", savedRepair, "--out", target},
			} {
				assertPlaybackFailure(t, f.call(t, args...), "STALE_AUDIO_SOURCE")
				assertPlaybackFileAbsent(t, target)
				assertTree(t, f.root, before)
			}
		})
	}
	assertEquivalentWorkflowResults(t, status, f.call(t, "status", "01"))
	recovered := f.call(t, "listen", old.Ref, "--stereo")
	assertLedgerSuccess(t, recovered, f.current)
	assertListenStereo(t, listenAudioURL(t, readListenResult(t, recovered).AudioURL), f.repairedPCM())
}

func Test_CUE_102_RecallOldDirectAndProposedEditsAndCommitANewChild(t *testing.T) {
	f := newStagePerformance(t)
	recipe := filepath.Join(t.TempDir(), "first-cut.star")
	requireOK(t, os.WriteFile(recipe, []byte(stagedScene+stagedRepair), 0o600))
	result := f.call(t, workingApplyArgs("direct-first-cut", stagedReason, recipe)...)
	readWorkingCommit(t, result, f.current, stagedReason, true)
	f.current = result.projectIdentity
	first := f.currentEdit(t)
	requireOK(t, os.Remove(recipe))

	const proposedCut = stagedScene + `
edit = scene.edit.audio.insert(420, audio.silence(35))
candidate = scene.candidate(label="Leave a longer beat", edit=edit)
candidate.listen(399, 500)
candidate.propose()
`
	requireOK(t, os.WriteFile(recipe, []byte(proposedCut), 0o600))
	saved := f.call(t, "run", "--propose", recipe)
	option := readFrozenRun(t, saved, f.current, f.now, 1)[0]
	requireOK(t, os.WriteFile(recipe, []byte(`fail("Recall must resolve the saved value without rereading the recipe.")`), 0o600))
	proposalReceipt := f.applyChoice(t, option)
	middle := f.currentEdit(t)
	const laterReason = "Trim the handoff after the pause."
	result = frozenRun(t, f, laterCut, workingApplyArgs("direct-later-cut", laterReason, "-")[1:]...)
	readWorkingCommit(t, result, f.current, laterReason, true)
	f.current = result.projectIdentity
	live := f.currentEdit(t)
	f.cache = t.TempDir()

	history := []recalledEditRow{
		{first.Ref, stagedReason, "", false},
		{middle.Ref, proposalReceipt.Reason, first.Ref, false},
		{live.Ref, laterReason, middle.Ref, true},
	}
	t.Run("catalog shows the chronological parent chain", func(t *testing.T) {
		assertRecallHistory(t, f, history)
	})

	before := snapshotTree(t, f.root)
	originalExpression := "scene.edit_at(" + strconv.Quote(strings.TrimPrefix(first.Ref, "edit:")) + ").audio"
	proposalExpression := "scene.edit_at(" + strconv.Quote(option.ID) + ").audio"
	stage := stagedScene + "scene.set_edit(" + originalExpression + ")\n"
	preview := f.run(t, f.now, stagedScene+
		"earlier = "+originalExpression+"\n"+
		"proposal = "+proposalExpression+"\n"+
		"scene.set_edit(earlier)\n"+
		`report(scene.edit.audio)
report(proposal)
listen(scene.edit.audio, label="Staged earlier cut")
listen(proposal, label="Saved proposal")
`)
	report := f.readRun(t, preview, "Staged earlier cut", "Saved proposal")
	reports := workingPreviewReports(t, preview, 2)
	for i, want := range []string{first.Digest, option.PreviewDigest} {
		var audio struct{ Digest string }
		requireOK(t, json.Unmarshal(reports[i], &audio))
		if audio.Digest != want {
			t.Errorf("recalled value %d has digest %q, want %q", i, audio.Digest, want)
		}
	}
	assertEditTimeMap(t, readEditReport(t, report, 0), stagedResultFrames, f.repairMap())
	firstPCM := f.repairedPCM()
	at := 2 * 420 * reelFramesPerMS
	middlePCM := slices.Insert(slices.Clone(firstPCM), at, make([]int16, 2*35*reelFramesPerMS)...)
	assertListenStereo(t, f.export(t, report.Audio[0].Handle), firstPCM)
	assertListenStereo(t, f.export(t, report.Audio[1].Handle), middlePCM)
	assertTree(t, f.root, before)

	// Returning to the earlier edit changes this passage on the current edited
	// clock, so the recorded decision must cover the new commit.
	input := bellIssue(f.take)
	input.ID, input.Ref, input.AudioSHA256, input.Stage = "later-join", live.Ref, live.Digest, live.Stage
	input.analysisSpan = analysisSpan{431, 455}
	issuePath := filepath.Join(t.TempDir(), "later-join.json")
	writeIssueInput(t, issuePath, input)
	issue := readEditorialIssue(t, f.current, f.call(t, "issue", "01", issuePath))
	rejected := f.rejectApply(t, "recall-without-remedy", stage, issue.ID)
	assertPlaybackFailure(t, rejected, "INVALID_REPAIR_LINK")
	assertSceneErrorSubject(t, rejected, "issue:"+issue.ID)
	chosen := f.choose(t, issue, "edit", "agent", "delegated")
	commit := frozenRun(t, f, stage+repairLink(chosen), workingApplyArgs("recall-earlier-cut", recallReason, "-")[1:]...)
	readWorkingCommit(t, commit, f.current, recallReason, true)
	f.current = commit.projectIdentity
	restored := f.currentEdit(t)
	if restored.Digest != first.Digest || restored.Ref == first.Ref || restored.Ref == middle.Ref || restored.Ref == live.Ref {
		t.Fatalf("expected a fresh edit identity for restored audio %q, got %+v", first.Digest, restored)
	}
	history[2].Current = false
	assertRecallHistory(t, f, append(history, recalledEditRow{restored.Ref, recallReason, live.Ref, true}))
	assertFrozenChoiceHistory(t, f, option, proposalReceipt)
	laterPCM := slices.Delete(slices.Clone(middlePCM), at, 2*500*reelFramesPerMS)
	for _, version := range []struct {
		edit reviewCoverage
		pcm  []int16
	}{
		{restored, firstPCM},
		{live, laterPCM},
	} {
		playback := f.call(t, "listen", version.edit.Ref, "--stereo")
		assertLedgerSuccess(t, playback, f.current)
		view := assertListenInterval(t, playback, version.edit.Digest, reelRate, 0, len(version.pcm)/2)
		assertListenStereo(t, listenAudioURL(t, view.AudioURL), version.pcm)
	}
}

func keepEditedReading(t *testing.T, f *stagePerformanceFixture) {
	t.Helper()
	assertLedgerSuccess(t, f.call(t, "takes", "01", "--keep", savedRepair, "edited", "--reason", keepReason), f.current)
}

type recallClip struct {
	label, digest string
	samples       []int16
	analysisSpan
}

func assertRecallReel(t *testing.T, result commandResult, path string, clips []recallClip) {
	t.Helper()
	view := readBatchReel(t, result)
	if len(view.Index) != len(clips) {
		t.Fatalf("expected %d labeled clips, got %+v", len(clips), view.Index)
	}
	var pcm []int16
	var index []batchIndexEntry
	for i, clip := range clips {
		label := view.Index[i].Label
		if !strings.Contains(label, clip.label) {
			t.Errorf("clip %d label %q does not identify %q", i+1, label, clip.label)
		}
		pcm, index = appendStereoReelClip(pcm, index, label, clip.digest, clip.samples,
			clip.StartMS*reelFramesPerMS, min(clip.EndMS*reelFramesPerMS, len(clip.samples)/2))
	}
	if view.SampleRate != reelRate || view.Channels != 2 || view.ReelStartFrame != 0 ||
		view.ReelEndFrame != len(pcm)/2 || !slices.Equal(view.Index, index) || len(view.NextArgs) != 0 {
		t.Errorf("comparison index or clock differs from the expected stereo reel: %+v", view)
	}
	assertListenStereo(t, readPlaybackWAV(t, filepath.Dir(path), filepath.Base(path)), pcm)
}

type recalledEditRow struct {
	Ref     string `json:"ref"`
	Reason  string `json:"reason"`
	Parent  string `json:"parent"`
	Current bool   `json:"current"`
}

func assertRecallHistory(t *testing.T, f *stagePerformanceFixture, want []recalledEditRow) {
	t.Helper()
	result := f.call(t, "takes", "01")
	assertLedgerSuccess(t, result, f.current)
	var catalog struct {
		Edits []struct {
			recalledEditRow
			Current *bool `json:"current"`
		} `json:"edits"`
	}
	requireOK(t, json.Unmarshal(result.body, &catalog))
	if len(catalog.Edits) != len(want) {
		t.Fatalf("expected %d committed edits with reasons, parents and current flags, got %s", len(want), result.body)
	}
	for i, row := range catalog.Edits {
		if row.Current == nil {
			t.Fatalf("edit %q is missing a current flag", row.Ref)
		}
		got := row.recalledEditRow
		got.Current = *row.Current
		if got != want[i] {
			t.Errorf("edit %d = %+v, want %+v", i+1, got, want[i])
		}
	}
}
