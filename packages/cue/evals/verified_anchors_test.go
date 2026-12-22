package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

const (
	anchorSetup = stagedScene + placementSound + "take = scene.take(\"performance\")\n"
	lineHit     = `scene.place(bell, id="line-hit", after=scene.line("answer"), offset_ms=35)` + "\n"
	doorHit     = `scene.place(bell, id="door-hit", at=take.marker("door-opens"))` + "\n"
	fixedHit    = `scene.place(bell, id="fixed-hit", at_ms=800, anchor="timeline")` + "\n"
)

func Test_CUE_114_VerifiedAnchorsFollowTheEditWhileTimelineStaysFixed(t *testing.T) {
	f, dry := newAnchorFixture(t)
	markAnchor(t, f, f.take, "answer", 300, 400)
	markAnchor(t, f, f.take, "door-opens", 650, 650)
	f.commit(t, "place-verified-effects", anchorSetup+lineHit+doorHit+fixedHit)

	originalStarts := map[string]int{"line-hit": 435 * reelFramesPerMS, "door-hit": 650 * reelFramesPerMS, "fixed-hit": 800 * reelFramesPerMS}
	assertAnchorStarts(t, showPlacements(t, f, "01"), dry, originalStarts)
	original := readPlacementMixReview(t, f, "01")
	originalPCM := mixAnchorEffects(f.pcm, dry, originalStarts)
	assertPlacementMixPlayback(t, f, original.Ref, originalPCM)

	// Cut before both anchors and insert a pause after the line but before its
	// offset elapses. The delay is measured from the mapped end on the output clock.
	const cutStart, cutEnd = 50 * reelFramesPerMS, 170*reelFramesPerMS + 1
	const pauseAt, pauseFrames = 295 * reelFramesPerMS, 85 * reelFramesPerMS
	edit := anchorSetup + fmt.Sprintf(`
a = scene.edit.audio.remove_frames(%d, %d)
scene.set_edit(a.insert_frames(%d, audio.silence(85)))
`, cutStart, cutEnd, pauseAt)
	movedStarts := map[string]int{
		"line-hit":  originalStarts["line-hit"] - (cutEnd - cutStart),
		"door-hit":  originalStarts["door-hit"] - (cutEnd - cutStart) + pauseFrames,
		"fixed-hit": originalStarts["fixed-hit"],
	}
	cut := append(append([]int16(nil), f.pcm[:2*cutStart]...), f.pcm[2*cutEnd:]...)
	performance := append(append(append([]int16(nil), cut[:2*pauseAt]...), make([]int16, 2*pauseFrames)...), cut[2*pauseAt:]...)
	wantPCM := mixAnchorEffects(performance, dry, movedStarts)
	const inspect = `
report([scene.placement(id) for id in ["line-hit", "door-hit", "fixed-hit"]])
listen(scene.mix.render(), label="Staged anchored mix")
`
	before := snapshotTree(t, f.root)
	preview := f.run(t, f.now, edit+inspect)
	audio := f.readRun(t, preview, "Staged anchored mix").Audio[0]
	var placements []placementView
	requireOK(t, json.Unmarshal(workingPreviewReports(t, preview, 1)[0], &placements))
	assertAnchorStarts(t, placements, dry, movedStarts)
	assertListenStereo(t, f.export(t, audio.Handle), wantPCM)
	assertTree(t, f.root, before)

	f.commit(t, "retime-verified-effects", edit)
	assertAnchorStarts(t, showPlacements(t, f, "01"), dry, movedStarts)
	updated := readPlacementMixReview(t, f, "01")
	if updated.Ref == original.Ref || updated.Digest == original.Digest {
		t.Fatalf("the edited mix must have its own identity: before %+v, after %+v", original, updated)
	}
	assertPlacementMixPlayback(t, f, updated.Ref, wantPCM)
	assertPlacementMixPlayback(t, f, original.Ref, originalPCM)
	f.assertOriginal(t)
}

func Test_CUE_115_ConflictingAnchorArgumentsAndWrongDigestAreRejected(t *testing.T) {
	f, _ := newAnchorFixture(t)
	markAnchor(t, f, f.take, "answer", 300, 400)
	markAnchor(t, f, f.take, "door-opens", 650, 650)
	for _, tc := range []struct{ name, anchors string }{
		{"timeline and line", `at_ms=800, anchor="timeline", after=scene.line("answer")`},
		{"timeline and marker", `at_ms=800, anchor="timeline", at=take.marker("door-opens")`},
		{"line and marker", `after=scene.line("answer"), at=take.marker("door-opens")`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := fmt.Sprintf("scene.place(bell, id=\"conflict\", %s)\n", tc.anchors)
			rejectPlacementApply(t, f, "conflicting-anchors", anchorSetup+fixedHit+script, "INVALID_PLACEMENT", "conflict")
		})
	}
	before := snapshotTree(t, f.root)
	wrongDigest := voiceSampleDigest(pcm16WAV(reelRate, 2, []int16{321, 456}))
	wrong := f.call(t, "mark", f.take.Ref, "answer", "550", "600", "--sha", wrongDigest)
	assertPlaybackFailure(t, wrong, "STALE_AUDIO_SOURCE", `\S`)
	assertSceneErrorSubject(t, wrong, f.take.Ref)
	assertTree(t, f.root, before)
	f.commit(t, "use-intact-confirmation", anchorSetup+lineHit)
	if placements := showPlacements(t, f, "01"); len(placements) != 1 || placements[0].StartFrame != 435*reelFramesPerMS {
		t.Fatalf("the rejected mark changed the confirmed line end: %+v", placements)
	}
}

func Test_CUE_115_AnEstimatedLineStillNeedsManualConfirmation(t *testing.T) {
	f, dry := newAnchorFixture(t)
	f.current = importTranscript(t, f.current, f.take, transcriptSegment{300, 400, impactLine})
	result := f.call(t, "compare", "--term", impactTerm)
	matches := readTermReel(t, f.current, result).Matches
	if len(matches) != 1 || matches[0].Cue != "answer" || matches[0].Timing != "estimated" ||
		matches[0].StartMS == nil || matches[0].EndMS == nil {
		t.Fatalf("the transcript fixture must provide a timed estimate for the line: %s", result.body)
	}
	f.commit(t, "fixed-effect", anchorSetup+fixedHit)
	lastGood := readPlacementMixReview(t, f, "01")
	before := snapshotTree(t, f.root)
	work := anchorSetup + lineHit
	assertUnresolvedAnchorImpact(t, f, work, "line-hit")
	assertAnchorRenderBlocked(t, f, work, "line-hit")
	assertTree(t, f.root, before)
	assertPlacementMixPlayback(t, f, lastGood.Ref, mixAnchorEffects(f.pcm, dry, map[string]int{"fixed-hit": 800 * reelFramesPerMS}))

	// Use deliberately different times from the estimate.
	markAnchor(t, f, f.take, "answer", 305, 465)
	f.commit(t, "place-confirmed-effect", work)
	assertAnchorStarts(t, showPlacements(t, f, "01"), dry, map[string]int{"line-hit": 500 * reelFramesPerMS, "fixed-hit": 800 * reelFramesPerMS})
}

func Test_CUE_115_CutAndRepeatedSourceAnchorsBlockTheSceneMix(t *testing.T) {
	f, dry := newAnchorFixture(t)
	markAnchor(t, f, f.take, "answer", 300, 400)
	markAnchor(t, f, f.take, "door-opens", 650, 650)
	f.commit(t, "place-verified-effects", anchorSetup+lineHit+doorHit+fixedHit)
	lastGood := readPlacementMixReview(t, f, "01")
	before := snapshotTree(t, f.root)
	for _, tc := range []struct{ name, edit, placement string }{
		{"line beginning cut", "a.remove(280, 325)", "line-hit"},
		{"line interior cut with both ends surviving", "a.remove(330, 360)", "line-hit"},
		{"line removed", "a.remove(295, 405)", "line-hit"},
		{"line repeated", "a.insert(900, a.clip(295, 405))", "line-hit"},
		{"marker removed", "a.remove(640, 660)", "door-hit"},
		{"marker repeated", "a.insert(900, a.clip(640, 660))", "door-hit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := anchorSetup + "a = scene.edit.audio\nscene.set_edit(" + tc.edit + ")\n"
			assertUnresolvedAnchorImpact(t, f, work, tc.placement)
			assertAnchorRenderBlocked(t, f, work, tc.placement)
			assertTree(t, f.root, before)
		})
	}
	if current := readPlacementMixReview(t, f, "01"); !reflect.DeepEqual(current, lastGood) {
		t.Errorf("failed renders changed the mix review: before %+v, after %+v", lastGood, current)
	}
	assertPlacementMixPlayback(t, f, lastGood.Ref, mixAnchorEffects(f.pcm, dry,
		map[string]int{"line-hit": 435 * reelFramesPerMS, "door-hit": 650 * reelFramesPerMS, "fixed-hit": 800 * reelFramesPerMS}))
}

func Test_CUE_115_SelectedTakeChangeRequiresExplicitRemapping(t *testing.T) {
	f, dry := newAnchorFixture(t)
	markAnchor(t, f, f.take, "answer", 300, 400)
	markAnchor(t, f, f.take, "door-opens", 650, 650)
	f.commit(t, "place-verified-effects", anchorSetup+lineHit+doorHit+fixedHit)
	lastGood := readPlacementMixReview(t, f, "01")
	priorPCM := mixAnchorEffects(f.pcm, dry,
		map[string]int{"line-hit": 435 * reelFramesPerMS, "door-hit": 650 * reelFramesPerMS, "fixed-hit": 800 * reelFramesPerMS})
	newPCM := make([]int16, len(f.pcm))
	for i := range newPCM {
		newPCM[i] = -f.pcm[i]
	}
	path := filepath.Join(t.TempDir(), "alternate.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(reelRate, 2, newPCM), 0o600))
	var alternate recordingView
	f.current, alternate = importRecording(t, f.current, path, "01", "performance", "alternate", "--project", f.root)
	requireOK(t, os.Remove(path))
	pick := f.call(t, selectionArgs("01", alternate.Ref, f.current.Revision, "Use the clearer alternate reading.")...)
	f.current = assertSceneWrite(t, f.current, pick)
	assertRecordingReport(t, f.current, "01", f.call(t, "check", "01"), currentRecording("performance", alternate))
	before := snapshotTree(t, f.root)
	assertUnresolvedAnchorImpact(t, f, anchorSetup, "line-hit", "door-hit")
	assertAnchorRenderBlocked(t, f, anchorSetup, "line-hit", "door-hit")
	assertTree(t, f.root, before)
	assertPlacementMixPlayback(t, f, lastGood.Ref, priorPCM)

	markAnchor(t, f, alternate, "answer", 330, 480)
	markAnchor(t, f, alternate, "door-opens", 710, 710)
	f.commit(t, "remap-alternate-effects", anchorSetup+`
scene.placement("line-hit").remove()
scene.placement("door-hit").remove()
`+lineHit+doorHit)
	remapped := map[string]int{"line-hit": 515 * reelFramesPerMS, "door-hit": 710 * reelFramesPerMS, "fixed-hit": 800 * reelFramesPerMS}
	assertAnchorStarts(t, showPlacements(t, f, "01"), dry, remapped)
	assertPlacementMixPlayback(t, f, readPlacementMixReview(t, f, "01").Ref, mixAnchorEffects(newPCM, dry, remapped))
	assertPlacementMixPlayback(t, f, lastGood.Ref, priorPCM)
}

func newAnchorFixture(t *testing.T) (*stagePerformanceFixture, []int16) {
	t.Helper()
	pcm := listenStereoSamples(stagedSourceFrames)
	for i := range pcm {
		pcm[i] /= 8
	}
	f := &stagePerformanceFixture{newImmutableClipFixture(t, reelRate, 2, pcm), pcm}
	dry := []int16{6500, -4200, 3300, -2100, 1700, -1100}
	importPlacementSound(t, f, "bell", dry)
	return f, dry
}

func markAnchor(t *testing.T, f *stagePerformanceFixture, take recordingView, name string, startMS, endMS int) {
	t.Helper()
	result := f.call(t, "mark", take.Ref, name, strconv.Itoa(startMS), strconv.Itoa(endMS), "--sha", take.Digest)
	assertInterviewSuccess(t, result, f.current.Project)
	f.current = result.projectIdentity
}

func assertAnchorStarts(t *testing.T, placements []placementView, dry []int16, want map[string]int) {
	t.Helper()
	if len(placements) != len(want) {
		t.Fatalf("expected %d placements, got %+v", len(want), placements)
	}
	seen := make(map[string]bool, len(want))
	for _, p := range placements {
		start, ok := want[p.ID]
		end := start + len(dry)/2
		if !ok || seen[p.ID] || p.StartFrame != start || p.DirectEndFrame != end || p.EndFrame != end {
			t.Errorf("placement %s has output span [%d,%d) with direct end %d, want [%d,%d) once", p.ID, p.StartFrame, p.EndFrame, p.DirectEndFrame, start, end)
		}
		seen[p.ID] = true
	}
}

func mixAnchorEffects(performance, dry []int16, starts map[string]int) []int16 {
	out := append([]int16(nil), performance...)
	for _, start := range starts {
		for i, sample := range dry {
			out[2*start+i] += sample
		}
	}
	return out
}

func assertUnresolvedAnchorImpact(t *testing.T, f *stagePerformanceFixture, work string, placements ...string) {
	t.Helper()
	result := f.run(t, f.now, work+"report(project.impact().summary())\n")
	reports := editorialReports(t, f, result, 1)
	rows := editorialField[[]struct {
		Scene     string `json:"scene"`
		Placement string `json:"placement"`
		Reason    string `json:"reason"`
	}](t, reports[0], "unresolved_placements")
	seen := make(map[string]int, len(rows))
	for _, row := range rows {
		if row.Scene != "scene:01" || row.Reason == "" {
			t.Errorf("impact must identify the scene and explain the unresolved placement: %+v", row)
		}
		seen[row.Placement]++
	}
	if len(rows) != len(placements) {
		t.Errorf("expected only unresolved placements %v, got %+v", placements, rows)
	}
	for _, id := range placements {
		if seen[id] != 1 {
			t.Errorf("expected one unresolved entry for %s, got %+v", id, rows)
		}
	}
}

func assertAnchorRenderBlocked(t *testing.T, f *stagePerformanceFixture, work string, placements ...string) {
	t.Helper()
	result := f.apply(t, "render-with-unresolved-anchor", work+`listen(scene.mix.render(), label="Final scene mix")`)
	assertPlaybackFailure(t, result, "UNRESOLVED_PLACEMENT_ANCHOR", `\S`)
	assertNoHostedReports(t, result)
	var diagnostic struct{ Error struct{ Subject string } }
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	for _, id := range placements {
		if diagnostic.Error.Subject == id {
			return
		}
	}
	t.Errorf("render failure must identify an unresolved placement %v, got %s", placements, result.body)
}
