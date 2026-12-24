package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"testing"
)

func Test_CUE_116_EnvelopesShapeTheFinishedDryMasterBeforePlacements(t *testing.T) {
	dry := slices.Repeat([]int16{2000, -3000}, stagedSourceFrames)
	for frame := 110 * reelFramesPerMS; frame < 125*reelFramesPerMS; frame++ {
		dry[2*frame], dry[2*frame+1] = 32000, -32000
	}
	for frame := 200 * reelFramesPerMS; frame < 215*reelFramesPerMS; frame++ {
		dry[2*frame], dry[2*frame+1] = 600, -900
	}
	original := append(slices.Repeat([]int16{4000, 5000}, 50*reelFramesPerMS), dry...)
	f := &stagePerformanceFixture{newImmutableClipFixture(t, reelRate, 2, original), original}
	f.commit(t, "remove-dry-leader", stagedScene+"scene.set_edit(scene.edit.audio.remove(0, 50))\n")
	master := f.master(t)
	_, masterPCM := exportMix(t, f.immutableClipFixture, master)
	assertEditPCM(t, masterPCM, dry)
	if master.Digest == f.take.Digest {
		t.Fatal("the edited dry master must have a different digest from the raw take")
	}
	bell := slices.Repeat([]int16{18000, 700}, 12*reelFramesPerMS)
	importPlacementSound(t, f, "bell", bell)

	type envelope struct {
		start, end, fadeIn, fadeOut int
		target                      float64
	}
	envelopes := []envelope{
		{100, 110, 2, 2, 0},
		{110, 125, 0, 0, math.Pow(10, -96.0/20)},
		{200, 215, 0, 0, math.Pow(10, 24.0/20)},
		{340, 360, 1, 3, 0.5},
	}
	work := envelopeScript(master.Digest, fmt.Sprintf(`[
		{"start_ms": 100, "end_ms": 110, "mute": True, "fade_in_ms": 2, "fade_out_ms": 2},
		{"start_ms": 110, "end_ms": 125, "gain_db": -96},
		{"start_ms": 200, "end_ms": 215, "gain_db": 24},
		{"start_ms": 340, "end_ms": 360, "gain_db": %v, "fade_in_ms": 1, "fade_out_ms": 3},
	]`, halfPlacementGainDB)) + placementSound + `
scene.place(bell, id="over-the-patch", at_ms=99, anchor="timeline")
`
	before := snapshotTree(t, f.root)
	preview := auditionAutomation(t, f, work, "Envelope preview")
	if len(preview) != len(dry) {
		t.Fatalf("envelope mix has %d stereo frames, want %d", len(preview)/2, len(dry)/2)
	}
	peak := 0.0
	for frame := range len(dry) / 2 {
		gain := 1.0
		for _, e := range envelopes {
			offset := frame - e.start*reelFramesPerMS
			length := (e.end - e.start) * reelFramesPerMS
			if offset >= 0 && offset < length {
				progress := 1.0
				if e.fadeIn > 0 {
					progress = min(progress, float64(offset)/float64(e.fadeIn*reelFramesPerMS-1))
				}
				if e.fadeOut > 0 {
					progress = min(progress, float64(length-1-offset)/float64(e.fadeOut*reelFramesPerMS-1))
				}
				gain = 1 + (e.target-1)*progress
				break
			}
		}
		for channel := range 2 {
			index := 2*frame + channel
			want := float64(dry[index]) * gain
			if offset := index - 2*99*reelFramesPerMS; offset >= 0 && offset < len(bell) {
				want += float64(bell[offset])
			}
			peak = max(peak, math.Abs(want)/32768)
			tolerance := 0.0
			if gain != 0 && gain != 1 {
				tolerance = 1
			}
			if delta := math.Abs(float64(preview[index]) - math.Round(want)); delta > tolerance {
				t.Fatalf("frame %d channel %d = %d, want %.0f (tolerance %.0f)", frame, channel, preview[index], math.Round(want), tolerance)
			}
		}
	}
	assertTree(t, f.root, before)

	f.commit(t, "apply-dry-envelopes", work)
	assertEditPCM(t, auditionAutomation(t, f, stagedScene, "Reopened envelope mix"), preview)
	before = snapshotTree(t, f.root)
	check := f.call(t, "mix-check", "01")
	assertLedgerSuccess(t, check, f.current)
	var report mixReport
	requireOK(t, json.Unmarshal(check.body, &report))
	assertMixLevels(t, report, len(dry)/2, peak, false)
	assertTree(t, f.root, before)
	f.assertOriginal(t)
}

func Test_CUE_117_InvalidIntervalsLeaveTheMixAndRevisionIntact(t *testing.T) {
	f := newPlacementScene(t)
	digest := f.master(t).Digest
	const good = `{"start_ms": 100, "end_ms": 110, "gain_db": -6}`
	f.commit(t, "valid-envelope", envelopeScript(digest, "["+good+"]"))
	before := snapshotTree(t, f.root)
	for _, tc := range []struct{ name, intervals, diagnostic string }{
		{"overlap", good + `,{"start_ms": 105, "end_ms": 115, "mute": True}`, `(?i)overlap`},
		{"negative start", `{"start_ms": -1, "end_ms": 5, "mute": True}`, `(?i)start|bound|negative|range`},
		{"past dry EOF", `{"start_ms": 998, "end_ms": 1002, "mute": True}`, `(?i)end|bound|duration|range|EOF`},
		{"empty span", `{"start_ms": 80, "end_ms": 80, "mute": True}`, `(?i)empty|end|length|span|range`},
		{"both targets", `{"start_ms": 70, "end_ms": 80, "mute": True, "gain_db": -6}`, `(?i)target|mute|gain`},
		{"missing target", `{"start_ms": 70, "end_ms": 80}`, `(?i)target|mute|gain`},
		{"single oversized fade", `{"start_ms": 70, "end_ms": 80, "mute": True, "fade_out_ms": 11}`, `(?i)fade`},
		{"combined oversized fades", `{"start_ms": 70, "end_ms": 80, "mute": True, "fade_in_ms": 6, "fade_out_ms": 5}`, `(?i)fade`},
		{"gain below floor", `{"start_ms": 70, "end_ms": 80, "gain_db": -96.01}`, `(?i)gain|decibel|range`},
		{"gain above ceiling", `{"start_ms": 70, "end_ms": 80, "gain_db": 24.01}`, `(?i)gain|decibel|range`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := envelopeScript(digest, "["+tc.intervals+"]")
			result := f.apply(t, "invalid-envelope", work)
			assertHostedRejection(t, result)
			assertWorkflowGuidance(t, result.body, tc.diagnostic)
			assertLedgerSuccess(t, f.call(t, "status"), f.current)
			assertTree(t, f.root, before)
		})
	}
}

func Test_CUE_117_DryEditInvalidatesEnvelopeTimingUntilRechecked(t *testing.T) {
	f := newPlacementScene(t)
	const first = `[{"start_ms": 100, "end_ms": 110, "mute": True}]`
	const recut = stagedScene + `
a = scene.edit.audio.remove(0, 25)
scene.set_edit(a.insert(900, audio.silence(25)))
`
	const render = "report(scene.mix.render())\n"
	oldDigest := f.master(t).Digest
	f.commit(t, "first-envelope", envelopeScript(oldDigest, first))
	before := snapshotTree(t, f.root)
	rejected := f.run(t, f.now, recut+render)
	assertHostedRejection(t, rejected)
	assertWorkflowGuidance(t, rejected.body, `(?i)recheck|reconfirm|check.*(dry|timing)|stale|digest|sha256`)
	const moved = `[{"start_ms": 75, "end_ms": 85, "mute": True}]`
	rejected = f.apply(t, "recut-envelope", recut+envelopeScript(oldDigest, moved)+render)
	assertInterviewRejection(t, rejected)
	assertNoHostedReports(t, rejected)
	assertWorkflowGuidance(t, rejected.body, `(?i)recheck|reconfirm|check.*(dry|timing)|stale|digest|sha256`)
	assertLedgerSuccess(t, f.call(t, "status"), f.current)
	assertTree(t, f.root, before)

	// The insertion keeps the original duration. The digest still changes.
	dryPreview := f.run(t, f.now, recut+`listen(scene.edit.audio, label="Recut dry performance")`)
	dry := f.readRun(t, dryPreview, "Recut dry performance").Audio[0]
	wav := f.export(t, dry.Handle)
	want := slices.Clone(f.pcm)
	clear(want[2*900*reelFramesPerMS : 2*925*reelFramesPerMS])
	assertListenStereo(t, wav, want)
	newDigest := voiceSampleDigest(wav)
	if newDigest == oldDigest {
		t.Fatal("recutting the dry audio must change its digest even at the same duration")
	}
	f.commit(t, "recut-envelope", recut+envelopeScript(newDigest, moved)+render)
	clear(want[2*75*reelFramesPerMS : 2*85*reelFramesPerMS])
	got := auditionAutomation(t, f, stagedScene, "Rechecked envelope mix")
	assertEditPCM(t, got, want)
}

func Test_CUE_117_ReplacementSuppressesOnlyTheCheckedSpanAndWarnsAboutDialogue(t *testing.T) {
	f := newPlacementScene(t)
	bell := slices.Repeat([]int16{8000, 4000}, 12*reelFramesPerMS)
	importPlacementSound(t, f, "bell", bell)
	for _, tc := range []struct{ name, settings string }{
		{"longer than trimmed replacement", "at_ms=100, trim_end_ms=5, replace_ms=8"},
		{"past end of dry scene", "at_ms=999, replace_ms=4"},
		{"negative span", "at_ms=100, replace_ms=-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := stagedScene + placementSound + fmt.Sprintf(
				"scene.place(bell, id=\"patch\", anchor=\"timeline\", %s)\n", tc.settings)
			rejectPlacementApply(t, f, "place-local-replacement", work, "INVALID_PLACEMENT", "patch")
		})
	}
	f.commit(t, "place-local-replacement", replacementPatch)
	want := slices.Clone(f.pcm)
	clear(want[2*100*reelFramesPerMS : 2*104*reelFramesPerMS])
	for i, sample := range bell {
		want[2*100*reelFramesPerMS+i] += sample
	}
	assertPlacementMixPlayback(t, f, readPlacementMixReview(t, f, "01").Ref, want)
	before := snapshotTree(t, f.root)
	result := f.call(t, "mix-check", "scene:01")
	assertLedgerSuccess(t, result, f.current)
	assertWorkflowGuidance(t, result.body, `(?i)dialogue|speech`)
	assertWorkflowGuidance(t, result.body, `(?i)suppress|attenuat|obscur|mask|under|cover|remov|silenc|replac`)
	assertTree(t, f.root, before)
	f.assertOriginal(t)
}

func Test_CUE_117_MutingAndReplacingDisputedAudioRequireTheCurrentEditChoice(t *testing.T) {
	for _, kind := range []string{"mute", "replacement"} {
		t.Run(kind, func(t *testing.T) {
			f := newPlacementScene(t)
			digest := f.master(t).Digest
			work := envelopeScript(digest, `[{"start_ms": 100, "end_ms": 104, "mute": True}]`)
			if kind == "replacement" {
				importPlacementSound(t, f, "bell", slices.Repeat([]int16{8000, 4000}, 4*reelFramesPerMS))
				work = replacementPatch
			}
			f.changePolicy(t, "consultative")
			issue := f.fileIssue(t, f.take, "disputed-patch", 101, 103)
			neighbor := f.fileIssue(t, f.take, "before-patch", 90, 100)
			before := snapshotTree(t, f.root)
			auditionAutomation(t, f, work, "Private patch")
			assertTree(t, f.root, before)

			const key = "apply-disputed-patch"
			subject := "issue:" + issue.ID
			rejectPlacementApply(t, f, key, work, "INVALID_REPAIR_LINK", subject)
			rejectPlacementApply(t, f, key, repairLink(issue)+work, "REPAIR_DECISION_REQUIRED", subject)
			denied := f.call(t, issueDecisionArgs(issue, "edit", "agent", stagedReason)...)
			assertPlaybackFailure(t, denied, "ISSUE_PRODUCER_REQUIRED")
			assertSceneErrorSubject(t, denied, subject)

			accepted := f.choose(t, issue, "accept", "producer", "consultative")
			rejectPlacementApply(t, f, key, repairLink(accepted)+work, "REPAIR_DECISION_REQUIRED", subject)
			failedCheck := f.call(t, verifyIssueArgs(accepted, "fail", f.take.Ref, issue.analysisSpan,
				"The original still masks the start of the reply.")...)
			assertLedgerSuccess(t, failedCheck, f.current)
			issue = f.issue(t, issue.ID)
			chosen := f.choose(t, issue, "edit", "producer", "consultative")
			rejectPlacementApply(t, f, key, repairLink(issue)+work, "STALE_ISSUE_VERSION", subject)
			f.commit(t, key, repairLink(chosen)+work)
			reopened := auditionAutomation(t, f, stagedScene, "Authorized patch")
			want := slices.Clone(f.pcm)
			span := want[2*100*reelFramesPerMS : 2*104*reelFramesPerMS]
			if kind == "mute" {
				clear(span)
			} else {
				copy(span, slices.Repeat([]int16{8000, 4000}, 4*reelFramesPerMS))
			}
			assertEditPCM(t, reopened, want)
			if got := f.issue(t, neighbor.ID); got.IssueVersion != neighbor.IssueVersion || got.Resolution != nil {
				t.Errorf("patch affected the neighboring issue: %+v", got)
			}
		})
	}
}

const replacementPatch = stagedScene + placementSound + `
scene.place(bell, id="patch", at_ms=100, anchor="timeline", replace_ms=4)
`

func envelopeScript(digest, intervals string) string {
	return stagedScene + fmt.Sprintf("scene.set_envelopes(%q, %s)\n", digest, intervals)
}

func auditionAutomation(t *testing.T, f *stagePerformanceFixture, work, label string) []int16 {
	t.Helper()
	result := f.run(t, f.now, work+fmt.Sprintf("\nlisten(scene.mix.render(), label=%q)\n", label))
	receipt := f.readRun(t, result, label)
	rate, channels, pcm := readListenWAV(t, f.export(t, receipt.Audio[0].Handle))
	if rate != reelRate || channels != 2 || len(pcm) == 0 {
		t.Fatalf("scene audition has %d Hz, %d channels, and %d samples", rate, channels, len(pcm))
	}
	return pcm
}
