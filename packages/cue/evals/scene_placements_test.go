package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

type placementView struct {
	ID             string  `json:"id"`
	SoundID        string  `json:"sound_id"`
	DryDigest      string  `json:"dry_digest"`
	Anchor         string  `json:"anchor"`
	SourceStart    int     `json:"source_start_frame"`
	SourceEnd      int     `json:"source_end_frame"`
	StartFrame     int     `json:"start_frame"`
	DirectEndFrame int     `json:"direct_end_frame"`
	EndFrame       int     `json:"end_frame"`
	GainDB         float64 `json:"gain_db"`
	Pan            float64 `json:"pan"`
}

const (
	halfPlacementGainDB = -6.020599913279624
	placementSound      = `bell = project.sound("bell").audio` + "\n"
)

func Test_CUE_112_RepeatedSoundMixesAtExactFramesAndRetainsItsDecay(t *testing.T) {
	f := newPlacementScene(t)
	f.commit(t, "courtyard-location", stagedScene+`scene.set_location("Courtyard", exterior=True)`)
	const startA, startB = 999 * reelFramesPerMS, 1000 * reelFramesPerMS
	const dryFrames, trimmedFrames = 4*reelFramesPerMS + 1, 2*reelFramesPerMS + 1
	const delay = 3 * reelFramesPerMS
	dry := slices.Repeat([]int16{8000, 4000}, dryFrames)
	for i := 0; i < reelFramesPerMS; i++ {
		dry[2*i], dry[2*i+1] = 2000, -6000
		dry[2*(dryFrames-1-i)], dry[2*(dryFrames-1-i)+1] = -6000, 2000
	}
	sound := importPlacementSound(t, f, "bell", dry)
	work := stagedScene + placementSound + fmt.Sprintf(`
scene.place(bell, id="gate", at_ms=999, anchor="timeline", fade_out_ms=1)
scene.place(bell, id="arch", at_ms=1000, anchor="timeline", trim_start_ms=1, trim_end_ms=1,
            fade_in_ms=1, gain_db=%[1]v, pan=1,
            acoustics={"reflections": [{"delay_ms": 3, "gain_db": %[1]v, "pan": -1}]})
`, halfPlacementGainDB)
	before := snapshotTree(t, f.root)
	preview := f.run(t, f.now, work+`
report({"name": scene.location, "exterior": scene.exterior})
report(scene.placement("arch"))
report([p.id for p in scene.placements("bell")])
mix = scene.mix.render()
report(mix)
listen(mix, label="Courtyard bells")
listen(bell, label="Shared dry bell")
`)
	auditions := f.readRun(t, preview, "Courtyard bells", "Shared dry bell").Audio
	reports := workingPreviewReports(t, preview, 4)
	var location struct {
		Name     string
		Exterior bool
	}
	var arch placementView
	var ids []string
	var audioClock struct {
		Frames     int `json:"frames"`
		Channels   int `json:"channels"`
		SampleRate int `json:"sample_rate"`
	}
	requireOK(t, json.Unmarshal(reports[0], &location))
	requireOK(t, json.Unmarshal(reports[1], &arch))
	requireOK(t, json.Unmarshal(reports[2], &ids))
	requireOK(t, json.Unmarshal(reports[3], &audioClock))
	const frames = startB + trimmedFrames + delay
	wantArch := placementView{
		ID: "arch", SoundID: "bell", DryDigest: sound.Digest, Anchor: "timeline",
		SourceStart: reelFramesPerMS, SourceEnd: dryFrames - reelFramesPerMS,
		StartFrame: startB, DirectEndFrame: startB + trimmedFrames, EndFrame: frames, GainDB: halfPlacementGainDB, Pan: 1,
	}
	if location.Name != "Courtyard" || !location.Exterior || arch != wantArch ||
		!slices.Equal(ids, []string{"gate", "arch"}) ||
		audioClock.Frames != frames || audioClock.Channels != 2 || audioClock.SampleRate != reelRate {
		t.Fatalf("unexpected staged location, placements or mix clock: %s", preview.body)
	}
	want := make([]float64, 2*frames)
	for i, sample := range f.pcm {
		want[i] = float64(sample)
	}
	for i := range dryFrames {
		fade := min(1, float64(dryFrames-1-i)/(reelFramesPerMS-1))
		for channel := range 2 {
			want[2*(startA+i)+channel] += float64(dry[2*i+channel]) * fade
		}
	}
	for i := range trimmedFrames {
		fade := min(1, float64(i)/(reelFramesPerMS-1))
		want[2*(startB+i)+1] += 2000 * fade
		want[2*(startB+i+delay)] += 1500 * fade
	}
	got := f.samples(t, auditions[0].Handle, frames)
	for frame := range frames {
		assertTreatmentFrame(t, got, frame, int(math.Round(want[2*frame])), int(math.Round(want[2*frame+1])), 1)
	}
	assertListenStereo(t, f.export(t, auditions[1].Handle), dry)
	assertTree(t, f.root, before)

	f.commit(t, "courtyard-bells", work)
	wantGate := placementView{
		ID: "gate", SoundID: "bell", DryDigest: sound.Digest, Anchor: "timeline", SourceEnd: dryFrames,
		StartFrame: startA, DirectEndFrame: startA + dryFrames, EndFrame: startA + dryFrames,
	}
	if shown := showPlacements(t, f, "01"); !slices.Equal(shown, []placementView{wantGate, wantArch}) {
		t.Errorf("reopened scene has placements %+v, want %+v and %+v", shown, wantGate, wantArch)
	}
	reopened := f.run(t, f.now, stagedScene+`listen(scene.mix.render(), label="Reopened mix")`)
	replayed := f.readRun(t, reopened, "Reopened mix").Audio[0]
	assertListenStereo(t, f.export(t, replayed.Handle), got)
}

func Test_CUE_113_EditOneOccurrenceAndKeepPriorMixAndUnrelatedReviews(t *testing.T) {
	f := newPlacementScene(t)
	other := f.addOtherScene(t)
	f.commit(t, "quiet-gap", stagedScene+`scene.set_edit(scene.edit.audio.replace(500, 501, audio.silence(1)))`)
	edit := f.currentEdit(t)
	performance := slices.Clone(f.pcm)
	clear(performance[2*500*reelFramesPerMS : 2*501*reelFramesPerMS])
	dry := slices.Repeat([]int16{8000, 4000}, 2*reelFramesPerMS)
	importPlacementSound(t, f, "bell", dry)
	replacement := slices.Repeat([]int16{-4000, 12000}, reelFramesPerMS)
	newSound := importPlacementSound(t, f, "wood", replacement)
	f.commit(t, "place-the-bells", stagedScene+placementSound+fmt.Sprintf(`
scene.place(bell, id="gate", at_ms=20, anchor="timeline", gain_db=%v)
scene.place(bell, id="arch", at_ms=30, anchor="timeline")
project.scene("02").place(bell, id="gate", at_ms=40, anchor="timeline")
`, halfPlacementGainDB))
	placements := showPlacements(t, f, "01")
	if len(placements) != 2 {
		t.Fatalf("expected two persisted placements, got %+v", placements)
	}
	prior := readPlacementMixReview(t, f, "01")
	otherMix := readPlacementMixReview(t, f, "02")
	call := func(args ...string) commandResult { return f.call(t, args...) }
	for _, evidence := range []struct{ ref, digest string }{
		{prior.Ref, prior.Digest}, {otherMix.Ref, otherMix.Digest}, {f.take.Ref, f.take.Digest},
	} {
		assertLedgerSuccess(t, call(heardReviewArgs(evidence.ref, evidence.digest, "Heard the opening interval.", 0, 50)...), f.current)
	}
	approveTarget(t, f.current, call, f.take.Ref)
	status := call("status", "01")
	takeApproval := readApproval(t, f.current, status, f.take.Ref, "approved")
	scriptApproval := readApproval(t, f.current, status, "script:01", "pending")
	otherMix = readPlacementMixReview(t, f, "02")
	if heard := readPlacementMixReview(t, f, "01"); heard.Status != "partial" || heard.CoveredFrames == nil || *heard.CoveredFrames != 50*reelFramesPerMS {
		t.Fatalf("the original mix should carry its own heard interval: %+v", heard)
	}

	work := stagedScene + fmt.Sprintf(`
gate = scene.placement("gate")
gate.adjust_gain(%[1]v)
listen(scene.mix.render(), label="Adjusted")
gate.set_gain(%[2]v)
listen(scene.mix.render(), label="Set")
gate.replace(project.sound("wood").audio)
listen(scene.mix.render(), label="Replaced")
`, -halfPlacementGainDB, 2*halfPlacementGainDB)
	result := f.apply(t, "edit-the-gate", work)
	readWorkingCommit(t, result, f.current, stagedReason, true)
	f.current = result.projectIdentity
	auditions := f.readRun(t, result, "Adjusted", "Set", "Replaced").Audio
	for i, tc := range []struct {
		pcm    []int16
		factor int
	}{{dry, 1}, {dry, 4}, {replacement, 4}} {
		assertListenStereo(t, f.export(t, auditions[i].Handle), placementExpectedPCM(performance, dry, tc.pcm, tc.factor))
	}
	placements[0].SoundID, placements[0].DryDigest = "wood", newSound.Digest
	placements[0].SourceEnd = reelFramesPerMS
	placements[0].DirectEndFrame = 21 * reelFramesPerMS
	placements[0].EndFrame, placements[0].GainDB = placements[0].DirectEndFrame, 2*halfPlacementGainDB
	if shown := showPlacements(t, f, "01"); !slices.Equal(shown, placements) {
		t.Fatalf("replacement or sibling changed unexpectedly: got %+v, want %+v", shown, placements)
	}
	filtered := f.run(t, f.now, stagedScene+`report([[p.id for p in scene.placements(id)] for id in ["bell", "wood"]])`)
	assertLedgerSuccess(t, filtered, f.current)
	var ids [][]string
	requireOK(t, json.Unmarshal(workingPreviewReports(t, filtered, 1)[0], &ids))
	if !reflect.DeepEqual(ids, [][]string{{"arch"}, {"gate"}}) {
		t.Errorf("sound lookup should follow the replacement, got %v", ids)
	}
	updated := readPlacementMixReview(t, f, "01")
	if updated.Ref == prior.Ref || updated.Digest == prior.Digest || updated.Status != "unknown" ||
		updated.CoveredFrames == nil || *updated.CoveredFrames != 0 || updated.TotalFrames != f.take.Frames {
		t.Errorf("changed mix should start fresh coverage: %+v (prior %+v)", updated, prior)
	}
	status = call("status", "01")
	assertReviewCoverageFields(t, status.body, f.take, "partial", 50*reelFramesPerMS)
	if got := f.currentEdit(t); !reflect.DeepEqual(got, edit) {
		t.Errorf("placement changes affected the performance edit: got %+v, want %+v", got, edit)
	}
	if take := readApproval(t, f.current, status, f.take.Ref, "approved"); take.Token != takeApproval.Token {
		t.Errorf("changing the mix changed the raw take token: %+v", take)
	}
	if script := readApproval(t, f.current, status, "script:01", "pending"); script.Token != scriptApproval.Token {
		t.Errorf("changing the mix changed the script token: %+v", script)
	}
	if got := readPlacementMixReview(t, f, "02"); !reflect.DeepEqual(got, otherMix) {
		t.Errorf("scene 02 lost its mix identity or coverage: got %+v, want %+v", got, otherMix)
	}
	assertRecordingReport(t, f.current, "02", call("check", "02"), currentRecording("performance", other))

	f.commit(t, "remove-the-gate", stagedScene+`scene.placement("gate").remove()`)
	if shown := showPlacements(t, f, "01"); !slices.Equal(shown, placements[1:]) {
		t.Fatalf("removal must preserve the arch placement: %+v", shown)
	}
	f.now = f.now.Add(2 * time.Hour)
	assertPlacementMixPlayback(t, f, prior.Ref, placementExpectedPCM(performance, dry, dry, 2))
	assertPlacementMixPlayback(t, f, updated.Ref, placementExpectedPCM(performance, dry, replacement, 4))
	assertPlacementMixPlayback(t, f, readPlacementMixReview(t, f, "01").Ref, placementExpectedPCM(performance, dry, nil, 1))
}

func Test_CUE_113_RejectInvalidPlacementsAndOnlyCheckOverloadOnTheFinalSum(t *testing.T) {
	f := newPlacementScene(t)
	hot := slices.Repeat([]int16{24000, -24000}, reelFramesPerMS)
	importPlacementSound(t, f, "bell", hot)
	importPlacementSound(t, f, "inverse", slices.Repeat([]int16{-24000, 24000}, reelFramesPerMS))
	const first = `scene.place(bell, id="first", at_ms=50, anchor="timeline")` + "\n"
	f.commit(t, "one-hot-placement", stagedScene+placementSound+first)
	prior := readPlacementMixReview(t, f, "01")

	const add = `scene.place(bell, id="second", at_ms=50, anchor="timeline")` + "\n"
	for _, tc := range []struct{ name, script, code, subject string }{
		{"duplicate", first, "INVALID_PLACEMENT", "first"},
		{"negative timeline position", `scene.place(bell, id="bad", at_ms=-1, anchor="timeline")`, "INVALID_PLACEMENT", "bad"},
		{"trim removes whole sound", `scene.place(bell, id="bad", at_ms=0, anchor="timeline", trim_end_ms=1)`, "INVALID_PLACEMENT", "bad"},
		{"invalid pan", `scene.place(bell, id="bad", at_ms=0, anchor="timeline", pan=1.01)`, "INVALID_PLACEMENT", "bad"},
		{"invalid acoustic return", `scene.place(bell, id="bad", at_ms=0, anchor="timeline", acoustics={"reflections":[{"delay_ms":501,"gain_db":-3,"pan":0}]})`, "INVALID_PLACEMENT", "bad"},
		{"invalid gain mutation", `scene.placement("first").set_gain(float("nan"))`, "INVALID_PLACEMENT", "first"},
		{"overload from summed occurrences", add, "MIX_OVERLOAD", "scene:01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rejectPlacementApply(t, f, "second-placement", stagedScene+placementSound+tc.script+"\n", tc.code, tc.subject)
		})
	}
	// The same two loud overlapping occurrences can be committed when a third
	// contribution cancels one of them before the final PCM16 encode.
	f.commit(t, "second-placement", stagedScene+placementSound+add+`
scene.place(project.sound("inverse").audio, id="cancel", at_ms=50, anchor="timeline")
`)
	if rows := showPlacements(t, f, "01"); len(rows) != 3 {
		t.Fatalf("all three occurrences should persist, got %+v", rows)
	}
	current := readPlacementMixReview(t, f, "01")
	if current.Digest != prior.Digest {
		t.Errorf("cancellation should give the exact original mix bytes, got %s and %s", current.Digest, prior.Digest)
	}
	want := slices.Clone(f.pcm)
	for i, sample := range hot {
		want[2*50*reelFramesPerMS+i] += sample
	}
	assertPlacementMixPlayback(t, f, prior.Ref, want)
	assertPlacementMixPlayback(t, f, current.Ref, want)
}

func Test_CUE_113_AffectedIssueAuthorizationCoversTheDirectSound(t *testing.T) {
	const placement = `scene.place(bell, id="gate", at_ms=100, anchor="timeline")`
	assertPlacementRepairAuthorization(t, placement, "under-direct-sound", 100, 101)
}

func Test_CUE_113_AffectedIssueAuthorizationCoversTheReflectionTail(t *testing.T) {
	const placement = `scene.place(bell, id="gate", at_ms=100, anchor="timeline",
            acoustics={"reflections": [{"delay_ms": 25, "gain_db": -6, "pan": 0}]})`
	assertPlacementRepairAuthorization(t, placement, "under-reflection", 125, 126)
}

func assertPlacementRepairAuthorization(t *testing.T, placement, issueID string, startMS, endMS int) {
	t.Helper()
	f := newPlacementScene(t)
	importPlacementSound(t, f, "bell", slices.Repeat([]int16{8000, 4000}, reelFramesPerMS))
	near := f.fileIssue(t, f.take, "before-placement", 95, 100)
	covered := f.fileIssue(t, f.take, issueID, startMS, endMS)
	work := stagedScene + placementSound + placement + "\n"
	const key = "affected-placement"
	const audition = `listen(scene.mix.render(), label="Bell over the disputed moment")`
	rejectPlacementApply(t, f, key, work, "INVALID_REPAIR_LINK", "issue:"+covered.ID)
	preview := f.run(t, f.now, work+audition)
	f.readRun(t, preview, "Bell over the disputed moment")
	// A separate placement that misses both disputed intervals needs no remedy.
	f.commit(t, "unrelated-bell", stagedScene+placementSound+`scene.place(bell, id="arch", at_ms=90, anchor="timeline")`)
	f.changePolicy(t, "consultative")
	near = f.issue(t, near.ID)
	covered = f.issue(t, covered.ID)
	rejectPlacementApply(t, f, key, repairLink(covered)+work, "REPAIR_DECISION_REQUIRED", "issue:"+covered.ID)
	denied := f.call(t, issueDecisionArgs(covered, "edit", "agent", stagedReason)...)
	assertPlaybackFailure(t, denied, "ISSUE_PRODUCER_REQUIRED")
	assertSceneErrorSubject(t, denied, "issue:"+covered.ID)
	chosen := f.choose(t, covered, "edit", "producer", "consultative")
	rejectPlacementApply(t, f, key, repairLink(covered)+work, "STALE_ISSUE_VERSION", "issue:"+covered.ID)
	rejectPlacementApply(t, f, key, repairLink(chosen)+repairLink(near)+work, "INVALID_REPAIR_LINK", "issue:"+near.ID)
	f.commit(t, key, repairLink(chosen)+work)
	if got := f.issue(t, near.ID); got.IssueVersion != near.IssueVersion || got.Resolution != nil {
		t.Errorf("commit affected a nonoverlapping issue: %+v", got)
	}
	result := f.call(t, "issues", covered.ID)
	got := readEditorialIssue(t, f.current, result)
	var detail struct{ Verification *issueVerification }
	requireOK(t, json.Unmarshal(result.body, &detail))
	if !reflect.DeepEqual(got.Resolution, chosen.Resolution) || detail.Verification != nil {
		t.Errorf("commit must preserve the producer's decision and leave verification outstanding: %s", result.body)
	}
}

func newPlacementScene(t *testing.T) *stagePerformanceFixture {
	t.Helper()
	pcm := slices.Repeat([]int16{2000, -3000}, stagedSourceFrames)
	return &stagePerformanceFixture{newImmutableClipFixture(t, reelRate, 2, pcm), pcm}
}

func importPlacementSound(t *testing.T, f *stagePerformanceFixture, id string, pcm []int16) soundAssetView {
	t.Helper()
	path := filepath.Join(t.TempDir(), id+".wav")
	wav := pcm16WAV(reelRate, 2, pcm)
	requireOK(t, os.WriteFile(path, wav, 0o600))
	result := f.call(t, "sound", id, path)
	frames := len(pcm) / 2
	sound := readImportedSound(t, result, f.current.Project, "sound:"+id, voiceSampleDigest(wav), reelRate, 0, frames, frames)
	f.current = result.projectIdentity
	requireOK(t, os.Remove(path))
	return sound
}

func showPlacements(t *testing.T, f *stagePerformanceFixture, id string) []placementView {
	t.Helper()
	result := f.call(t, "show", "scene:"+id)
	assertLedgerSuccess(t, result, f.current)
	var shown struct{ Placements []placementView }
	requireOK(t, json.Unmarshal(result.body, &shown))
	return shown.Placements
}

func readPlacementMixReview(t *testing.T, f *stagePerformanceFixture, id string) reviewCoverage {
	t.Helper()
	result := f.call(t, "status", id)
	assertLedgerSuccess(t, result, f.current)
	var status struct{ Review []reviewCoverage }
	requireOK(t, json.Unmarshal(result.body, &status))
	var mix reviewCoverage
	for _, row := range status.Review {
		if row.Stage == "mix" {
			if mix.Ref != "" {
				t.Fatalf("expected one current mix review for %s, got %s", id, result.body)
			}
			mix = row
		}
	}
	if mix.Ref == "" || mix.Digest == "" {
		t.Fatalf("no playable mix review identity for %s: %s", id, result.body)
	}
	return mix
}

func rejectPlacementApply(t *testing.T, f *stagePerformanceFixture, key, work, code, subject string) {
	t.Helper()
	before := snapshotTree(t, f.root)
	result := f.apply(t, key, work)
	assertPlaybackFailure(t, result, code, `\S`)
	assertSceneErrorSubject(t, result, subject)
	assertNoHostedReports(t, result)
	assertLedgerSuccess(t, f.call(t, "status"), f.current)
	assertTree(t, f.root, before)
}

func assertPlacementMixPlayback(t *testing.T, f *stagePerformanceFixture, ref string, want []int16) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "mix.wav")
	assertLedgerSuccess(t, f.call(t, "listen", ref, "--stereo", "--out", file), f.current)
	wav, err := os.ReadFile(file)
	requireOK(t, err)
	assertListenStereo(t, wav, want)
}

func placementExpectedPCM(base, sibling, gate []int16, divisor int) []int16 {
	pcm := slices.Clone(base)
	for i, sample := range gate {
		pcm[2*20*reelFramesPerMS+i] += sample / int16(divisor)
	}
	for i, sample := range sibling {
		pcm[2*30*reelFramesPerMS+i] += sample
	}
	return pcm
}
