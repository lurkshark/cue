package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const (
	stagedSourceFrames = 48001
	stagedStartMS      = 200
	stagedEndMS        = 300
	stagedGapMS        = 25
	stagedResultFrames = stagedSourceFrames - (stagedEndMS-stagedStartMS-stagedGapMS)*mixFramesPerMS

	stagedScene  = "scene = project.scene(\"01\")\n"
	stagedAudio  = "scene.edit.audio.replace(200, 300, audio.silence(25))"
	stagedRepair = "scene.set_edit(" + stagedAudio + ")\n"
	stagedReason = "Shorten the interruption while preserving the performance."
)

func Test_CUE_092_PreviewUpdatesEditTimingAndMixWithoutChoosing(t *testing.T) {
	f := newStagePerformance(t)
	issue := f.fileIssue(t, f.take, "interruption", 220, 250)
	before := snapshotTree(t, f.root)
	detail := f.call(t, "issues", issue.ID)
	result := f.run(t, f.now, stagedScene+`
before = scene.mix.render()
`+stagedRepair+`
report(scene.edit.audio)
after = scene.mix.render()
report(after)
report(scene.take("performance").audio)
report(project.impact().summary())
listen(before, label="Original mix")
listen(after, label="Shortened mix")
`)
	receipt := f.readRun(t, result, "Original mix", "Shortened mix")
	reports := workingPreviewReports(t, result, 4)
	for _, index := range []int{0, 1} {
		assertEditTimeMap(t, readEditReport(t, receipt, index), stagedResultFrames, f.repairMap())
	}
	assertClipMetadata(t, reports[2], f.take, 0, stagedSourceFrames)
	impact := readWorkingImpactReport(t, reports[3])
	assertImpactSet(t, "affected scenes", impact.AffectedScenes, f.take.Scene)
	if !slices.ContainsFunc(impact.Listening, func(job impactJob) bool { return job.Scene == f.take.Scene }) {
		t.Errorf("the staged repair must request listening for %s, got %+v", f.take.Scene, impact)
	}
	for i, want := range [][]int16{f.pcm, f.repairedPCM()} {
		audition := receipt.Audio[i]
		if audition.DurationMS != (len(want)/2+mixFramesPerMS-1)/mixFramesPerMS {
			t.Errorf("%s has wrong duration: %+v", audition.Label, audition)
		}
		assertListenStereo(t, f.export(t, audition.Handle), want)
	}

	assertEquivalentWorkflowResults(t, detail, f.call(t, "issues", issue.ID))
	assertOpenEditorialIssue(t, f.current, func(args ...string) commandResult { return f.call(t, args...) }, issue)
	assertTree(t, f.root, before)
	f.rejectApply(t, "audition-is-private", stagedScene+stagedRepair, issue.ID)
}

func Test_CUE_092_RejectsAnEditFromAnotherSceneWithIdenticalBytes(t *testing.T) {
	f := newStagePerformance(t)
	foreign := f.addOtherScene(t)
	if foreign.Digest != f.take.Digest || foreign.Ref == f.take.Ref {
		t.Fatalf("fixture requires distinct takes with identical bytes: %+v and %+v", f.take, foreign)
	}
	before := snapshotTree(t, f.root)
	result := f.run(t, f.now, stagedScene+`
foreign = project.scene("02").take("performance").audio
scene.set_edit(scene.edit.audio.replace(200, 300, foreign.clip(100, 125)))
`)
	assertHostedRejection(t, result)
	assertWorkflowGuidance(t, result.body, `(?i)harbor-return|scene:02|own(?:ership|ed)?|belong|different (?:scene|take|source)`)
	assertTree(t, f.root, before)
}

func Test_CUE_093_ApplyPersistsTheExactRepairAndRequiresEditedEvidence(t *testing.T) {
	f := newStagePerformance(t)
	originalMaster := f.master(t)
	const rawNote = "Heard the original performance through the last frame."
	assertLedgerSuccess(t, f.call(t, heardReviewArgs(f.take.Ref, f.take.Digest, rawNote, 0, f.take.DurationMS)...), f.current)
	chosen := f.choose(t, f.fileIssue(t, f.take, "interruption", 220, 250), "edit", "agent", "delegated")

	result := f.apply(t, "shorten-interruption", stagedScene+stagedLinkedRepair(chosen.ID)+`
listen(scene.mix.render(), label="Committed mix")
`)
	readWorkingCommit(t, result, f.current, stagedReason, true)
	f.current = result.projectIdentity
	audition := f.readRun(t, result, "Committed mix").Audio[0]
	assertListenStereo(t, f.export(t, audition.Handle), f.repairedPCM())

	edited := f.currentEdit(t)
	if edited.TotalFrames != stagedResultFrames || edited.Digest == f.take.Digest ||
		edited.Status != "unknown" || edited.CoveredFrames == nil || *edited.CoveredFrames != 0 {
		t.Fatalf("the committed edit needs its own clock and listening coverage: %+v", edited)
	}
	master := f.master(t)
	assertMixSource(t, master.Manifest, f.take)
	spans := make([]editMapSpan, 0, len(master.Manifest.TimeMap.Spans))
	for _, span := range master.Manifest.TimeMap.Spans {
		spans = append(spans, span.editMapSpan)
	}
	var rendered editAudioReport
	rendered.Frames, rendered.TimeMap.Spans = master.Manifest.Frames, spans
	assertEditTimeMap(t, rendered, stagedResultFrames, f.repairMap())
	masterPath, committed := exportMix(t, f.immutableClipFixture, master)
	assertEditPCM(t, committed, f.repairedPCM())
	_, original := exportMix(t, f.immutableClipFixture, originalMaster)
	assertEditPCM(t, original, f.pcm)
	f.assertOriginal(t)
	assertReviewCoverageFields(t, f.call(t, "status", "01").body, f.take, "complete", stagedSourceFrames)

	currentIssue := f.issue(t, chosen.ID)
	if currentIssue.Resolution == nil || *currentIssue.Resolution != *chosen.Resolution {
		t.Fatalf("commit did not retain the recorded choice: %+v", currentIssue)
	}
	next := f.call(t, "next")
	assertLedgerSuccess(t, next, f.current)
	var handoff issueHandoff
	requireOK(t, json.Unmarshal(next.body, &handoff))
	if len(handoff.IssueOutcomes) != 0 || len(handoff.NextArgs) == 0 {
		t.Fatalf("resume must request rechecking the committed edit: %s", next.body)
	}
	recheck := f.call(t, handoff.NextArgs...)
	assertLedgerSuccess(t, recheck, f.current)
	var recheckWindow listenView
	requireOK(t, json.Unmarshal(recheck.body, &recheckWindow))
	if recheckWindow.Digest != edited.Digest || recheckWindow.SourceSampleRate != 48000 ||
		recheckWindow.StartFrame >= (stagedStartMS+stagedGapMS)*mixFramesPerMS ||
		recheckWindow.EndFrame <= stagedStartMS*mixFramesPerMS {
		t.Errorf("resume must target the changed passage on the edited clock: %s", recheck.body)
	}

	page := f.call(t, "review", edited.Ref)
	assertLedgerSuccess(t, page, f.current)
	var view reviewPage
	requireOK(t, json.Unmarshal(page.body, &view))
	if view.Ref != edited.Ref || view.Scene != f.take.Scene || view.Stage != edited.Stage || view.Digest != edited.Digest ||
		view.SourceSampleRate != 48000 || view.StartFrame != 0 || view.EndFrame != stagedResultFrames {
		t.Fatalf("review did not reopen the committed edit on its own clock: %s", page.body)
	}
	reviewPath := filepath.Join(t.TempDir(), "review.wav")
	assertListenInterval(t, f.call(t, fillWorkflowArgs(t, view.ListenArgs, reviewPath)...), edited.Digest, 48000, 0, stagedResultFrames)
	reviewWAV, err := os.ReadFile(reviewPath)
	requireOK(t, err)
	masterPreview := readListenResult(t, f.call(t, "listen", masterPath, "--compact"))
	rate, channels, reviewed := readListenWAV(t, reviewWAV)
	wantRate, wantChannels, wantReview := readListenWAV(t, listenAudioURL(t, masterPreview.AudioURL))
	if rate != wantRate || channels != wantChannels {
		t.Errorf("review playback format = %d Hz, %d channels, want %d Hz, %d channels", rate, channels, wantRate, wantChannels)
	}
	assertEditPCM(t, reviewed, wantReview)

	const heard = "The interruption no longer masks the reply, and both joins sound clean."
	window := analysisSpan{190, 240}
	beforeVerify := f.call(t, "issues", chosen.ID)
	for _, invalid := range []string{f.take.Ref, audition.Handle} {
		rejected := f.call(t, verifyIssueArgs(currentIssue, "pass", invalid, window, heard)...)
		assertPlaybackFailure(t, rejected, "VERIFICATION_RESULT_UNAVAILABLE")
		assertSceneErrorSubject(t, rejected, invalid)
		assertEquivalentWorkflowResults(t, beforeVerify, f.call(t, "issues", chosen.ID))
	}
	assertLedgerSuccess(t, f.call(t, verifyIssueArgs(currentIssue, "pass", edited.Ref, window, heard)...), f.current)
	detail := f.call(t, "issues", chosen.ID)
	assertLedgerSuccess(t, detail, f.current)
	var checked struct {
		issueReceipt
		Verification *issueVerification
	}
	requireOK(t, json.Unmarshal(detail.body, &checked))
	want := issueVerification{edited.Ref, edited.Digest, edited.Stage, window, "agent", "pass", heard}
	if checked.IssueVersion == currentIssue.IssueVersion || checked.Verification == nil || *checked.Verification != want {
		t.Fatalf("expected verification bound to %s at %+v, got %s", edited.Ref, window, detail.body)
	}
	assertReviewUnapproved(t, detail)
}

func Test_CUE_093_CommitRechecksSourceAndPolicyAfterStaging(t *testing.T) {
	for _, name := range []string{"source bytes", "policy"} {
		t.Run(name, func(t *testing.T) {
			f := newStagePerformance(t)
			chosen := f.choose(t, f.fileIssue(t, f.take, "interruption", 220, 250), "edit", "agent", "delegated")
			before := f.master(t)
			source := pcm16WAV(48000, 2, f.pcm)
			asset := storedRecording(t, f.root, source)
			info, err := os.Stat(asset)
			requireOK(t, err)
			replaceSource := func(data []byte) {
				t.Helper()
				mode := info.Mode().Perm()
				requireOK(t, os.Chmod(asset, mode|0o200))
				requireOK(t, os.WriteFile(asset, data, mode))
				requireOK(t, os.Chmod(asset, mode))
			}

			var afterCompeting map[string]treeEntry
			var stdout, stderr bytes.Buffer
			args := append([]string{"--project", f.root}, workingApplyArgs("changed-after-staging", stagedReason, "-")...)
			script := stagedScene + stagedLinkedRepair(chosen.ID)
			status := cue.RunWith(args, strings.NewReader(script), &stdout, &stderr, playbackEnv(f.cache), func() time.Time {
				// The apply clock is sampled after evaluation and before the write transaction.
				if afterCompeting == nil {
					if name == "source bytes" {
						changed := slices.Clone(source)
						changed[len(changed)-1] ^= 1
						replaceSource(changed)
					} else {
						f.changePolicy(t, "consultative")
					}
					afterCompeting = snapshotTree(t, f.root)
				}
				return f.now
			}, recordingOfflineTransport{t})
			result := decodePlaybackResult(t, status, stdout.Bytes(), stderr.Bytes())
			if afterCompeting == nil {
				t.Fatalf("apply did not reach the commit boundary: %s", result.body)
			}
			assertRepairRejection(t, result)
			if name == "source bytes" {
				assertPlaybackFailure(t, result, "STALE_AUDIO_SOURCE")
				assertSceneErrorSubject(t, result, f.take.Ref)
			} else {
				assertWorkflowGuidance(t, result.body, `(?i)policy|producer|stale|changed.*(?:revision|project)|same.*revision`)
			}
			assertTree(t, f.root, afterCompeting)
			if name == "source bytes" {
				replaceSource(source)
			}
			if unchanged := f.master(t); unchanged.Ref != before.Ref || unchanged.Digest != before.Digest {
				t.Errorf("rejected apply changed the active master: before %+v, after %+v", before, unchanged)
			}
		})
	}
}

func Test_CUE_094_RequiresEveryAffectedLinkAndRejectsExtraLinks(t *testing.T) {
	f := newStagePerformance(t)
	foreign := f.addOtherScene(t)
	first := f.fileIssue(t, f.take, "inside-cut", 225, 275)
	direct := f.choose(t, first, "edit", "agent", "delegated")
	shifted := f.choose(t, f.fileIssue(t, f.take, "shifted-reply", 700, 750), "edit", "agent", "delegated")
	earlier := f.choose(t, f.fileIssue(t, f.take, "earlier-breath", 40, 65), "edit", "agent", "delegated")
	other := f.choose(t, f.fileIssue(t, foreign, "other-scene", 225, 275), "edit", "agent", "delegated")

	script := stagedScene + stagedRepair
	links := repairLink(direct) + repairLink(shifted)
	// A staged title change exposes partial writes if repair validation runs too late.
	withTitle := "project.brief.update(title=\"The revised harbor title\")\nreport(project.title)\n"
	for _, tc := range []struct {
		name, links, subject string
	}{
		{"no links", "", direct.ID + "|" + shifted.ID},
		{"omits shifted issue", repairLink(direct), shifted.ID},
		{"omits issue inside cut", repairLink(shifted), direct.ID},
		{"stale issue version", repairLink(first) + repairLink(shifted), direct.ID},
		{"extra issue on unchanged span", links + repairLink(earlier), earlier.ID},
		{"extra issue on another scene with same source digest", links + repairLink(other), other.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.rejectApply(t, "repair-batch", withTitle+tc.links+script, tc.subject)
		})
	}

	// Open work before the changed span and in another scene is independent.
	f.commit(t, "repair-batch", links+script)
	for _, want := range []editorialIssue{earlier, other} {
		if got := f.issue(t, want.ID); !reflect.DeepEqual(got, want) {
			t.Errorf("repair changed the unrelated issue %s: %+v", want.ID, got)
		}
	}
	_, pcm := exportMix(t, f.immutableClipFixture, f.master(t))
	assertEditPCM(t, pcm, f.repairedPCM())
}

func Test_CUE_094_RequiresAnAuthorizedEditChoiceUnderConsultativePolicy(t *testing.T) {
	f := newStagePerformance(t)
	f.changePolicy(t, "consultative")
	input := f.fileIssue(t, f.take, "interruption", 220, 250)
	script := stagedScene + stagedLinkedRepair(input.ID)
	for _, action := range []string{"edit", "accept"} {
		rejected := f.call(t, issueDecisionArgs(input, action, "agent", stagedReason)...)
		assertPlaybackFailure(t, rejected, "ISSUE_PRODUCER_REQUIRED")
		assertSceneErrorSubject(t, rejected, "issue:"+input.ID)
	}
	f.rejectApply(t, "producer-repair", script, "(?i)producer")
	accepted := f.choose(t, input, "accept", "producer", "consultative")
	f.rejectApply(t, "producer-repair", script, `(?i)edit|accept`)
	assertLedgerSuccess(t, f.call(t, verifyIssueArgs(accepted, "fail", f.take.Ref, input.analysisSpan,
		"The original interruption still obscures the reply.")...), f.current)
	input = f.issue(t, input.ID)
	f.choose(t, input, "edit", "producer", "consultative")
	f.commit(t, "producer-repair", script)
	_, pcm := exportMix(t, f.immutableClipFixture, f.master(t))
	assertEditPCM(t, pcm, f.repairedPCM())
}

func Test_CUE_094_AwaitingVerificationStillNeedsACurrentLink(t *testing.T) {
	f := newStagePerformance(t)
	chosen := f.choose(t, f.fileIssue(t, f.take, "interruption", 220, 250), "edit", "agent", "delegated")
	// Keep the timing map unchanged during the first edit so the same raw
	// evidence has an unambiguous location in the still-unverified edit.
	f.commit(t, "lower-noise", stagedScene+`
a = scene.edit.audio
scene.set_edit(a.replace(200, 300, a.clip(200, 300).gain(-6)), issue="interruption")
`)
	first := f.currentEdit(t)
	waiting := f.issue(t, chosen.ID)

	f.rejectApply(t, "remove-noise", stagedScene+stagedRepair, chosen.ID)
	f.commit(t, "remove-noise", repairLink(waiting)+stagedScene+stagedRepair)
	second := f.currentEdit(t)
	if second.Ref == first.Ref || second.Digest == first.Digest {
		t.Fatalf("second repair reused the previous edited result: %+v and %+v", first, second)
	}
	current := f.issue(t, chosen.ID)
	rejected := f.call(t, verifyIssueArgs(current, "pass", first.Ref, analysisSpan{190, 240}, "Checked the earlier edit.")...)
	assertPlaybackFailure(t, rejected, "VERIFICATION_RESULT_UNAVAILABLE")
	assertSceneErrorSubject(t, rejected, first.Ref)
}

func Test_CUE_094_AmbiguousOccurrenceRequestsClarification(t *testing.T) {
	f := newStagePerformance(t)
	f.commit(t, "repeat-reply", stagedScene+`
a = scene.edit.audio
scene.set_edit(a.insert(600, a.clip(200, 300)))
`)
	chosen := f.choose(t, f.fileIssue(t, f.take, "repeated-interruption", 220, 250), "edit", "agent", "delegated")
	// The raw evidence identifies both occurrences. Changing one occurrence
	// cannot establish which one was meant by the report.
	result := f.rejectApply(t, "remove-one-occurrence", repairLink(chosen)+stagedScene+`
a = scene.edit.audio
scene.set_edit(a.remove(600, 700))
`, chosen.ID)
	assertWorkflowGuidance(t, result.body, `(?i)ambig|more than one|multiple|two (?:copies|occurrences)`)
	assertWorkflowGuidance(t, result.body, `(?i)clarif|specify|identify which|which (?:copy|occurrence|range)`)
}

type stagePerformanceFixture struct {
	immutableClipFixture
	pcm []int16
}

func newStagePerformance(t *testing.T) *stagePerformanceFixture {
	t.Helper()
	pcm := listenStereoSamples(stagedSourceFrames)
	return &stagePerformanceFixture{newImmutableClipFixture(t, 48000, 2, pcm), pcm}
}

func (f *stagePerformanceFixture) call(t *testing.T, args ...string) commandResult {
	t.Helper()
	// Reopen at the public boundary from a new caller directory.
	if !slices.Contains(args, "--project") {
		args = append([]string{"--project", f.root}, args...)
	}
	return f.reopen(t, t.TempDir(), f.now, args...)
}

func (f *stagePerformanceFixture) apply(t *testing.T, key, script string) commandResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args := append([]string{"--project", f.root}, workingApplyArgs(key, stagedReason, "-")...)
	status := cue.RunWith(args, strings.NewReader(script), &stdout, &stderr, playbackEnv(f.cache),
		func() time.Time { return f.now }, recordingOfflineTransport{t})
	return decodePlaybackResult(t, status, stdout.Bytes(), stderr.Bytes())
}

func (f *stagePerformanceFixture) commit(t *testing.T, key, script string) {
	t.Helper()
	result := f.apply(t, key, script)
	readWorkingCommitAt(t, result, f.current, stagedReason, true, f.now.UnixMilli())
	f.current = result.projectIdentity
}

func (f *stagePerformanceFixture) rejectApply(t *testing.T, key, script, subjectPattern string) commandResult {
	t.Helper()
	before := snapshotTree(t, f.root)
	result := f.apply(t, key, script)
	assertRepairRejection(t, result)
	assertWorkflowGuidance(t, result.body, subjectPattern)
	assertLedgerSuccess(t, f.call(t, "status"), f.current)
	assertTree(t, f.root, before)
	return result
}

func assertRepairRejection(t *testing.T, result commandResult) {
	t.Helper()
	assertLedgerRejection(t, result)
	assertNoHostedReports(t, result)
	var diagnostic struct{ Error struct{ Message string } }
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	if strings.Contains(diagnostic.Error.Message, "field or method") {
		t.Errorf("repair validation was not reached: %s", result.body)
	}
}

func (f *stagePerformanceFixture) changePolicy(t *testing.T, policy string) {
	t.Helper()
	f.current = assertSceneWrite(t, f.current,
		f.call(t, "answer", "editorial_policy", policy, "--reason", "The producer will make each remedy choice."))
}

func (f *stagePerformanceFixture) addOtherScene(t *testing.T) recordingView {
	t.Helper()
	doc := showBookScene(t, f.current, f.take.Scene, "--project", f.root).sceneDocument
	doc.Title = "Harbor return"
	f.current = assertSceneWrite(t, f.current, f.call(t, "import", "scene", sceneInput(t, doc), "--id", "02"))
	path := filepath.Join(t.TempDir(), "identical.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(48000, 2, f.pcm), 0o644))
	var other recordingView
	f.current, other = importRecording(t, f.current, path, "02", "performance", "harbor-return", "--project", f.root)
	requireOK(t, os.Remove(path))
	return other
}

func (f *stagePerformanceFixture) fileIssue(t *testing.T, take recordingView, id string, start, end int) editorialIssue {
	t.Helper()
	input := bellIssue(take)
	input.ID, input.StartMS, input.EndMS = id, start, end
	path := filepath.Join(t.TempDir(), "issue.json")
	writeIssueInput(t, path, input)
	return readEditorialIssue(t, f.current, f.call(t, "issue", take.Scene, path))
}

func (f *stagePerformanceFixture) choose(t *testing.T, issue editorialIssue, action, actor, policy string) editorialIssue {
	t.Helper()
	return assertIssueResolution(t, f.current, f.call(t, issueDecisionArgs(issue, action, actor, stagedReason)...),
		issue, action, actor, stagedReason, policy)
}

func (f *stagePerformanceFixture) issue(t *testing.T, id string) editorialIssue {
	t.Helper()
	return readEditorialIssue(t, f.current, f.call(t, "issues", id))
}

func (f *stagePerformanceFixture) master(t *testing.T) mixArtifact {
	t.Helper()
	return readMixArtifact(t, f.immutableClipFixture, f.call(t, "master", "01"), "master")
}

func (f *stagePerformanceFixture) currentEdit(t *testing.T) reviewCoverage {
	t.Helper()
	status := f.call(t, "status", "01")
	assertLedgerSuccess(t, status, f.current)
	var view struct{ Review []reviewCoverage }
	requireOK(t, json.Unmarshal(status.body, &view))
	for _, edit := range view.Review {
		if strings.HasPrefix(edit.Ref, "edit:") && edit.Stage != "" && edit.Stage != "raw" && edit.Digest != "" {
			return edit
		}
	}
	t.Fatalf("status did not identify the current committed edit: %s", status.body)
	return reviewCoverage{}
}

func (f *stagePerformanceFixture) assertOriginal(t *testing.T) {
	t.Helper()
	assertShownRecording(t, f.call(t, "show", f.take.Ref), f.take)
	path := filepath.Join(t.TempDir(), "retained.wav")
	assertLedgerSuccess(t, f.call(t, "listen", f.take.Ref, "--stereo", "--out", path), f.current)
	retained, err := os.ReadFile(path)
	requireOK(t, err)
	assertListenStereo(t, retained, f.pcm)
}

func (f *stagePerformanceFixture) repairedPCM() []int16 {
	pcm := make([]int16, 0, 2*stagedResultFrames)
	pcm = append(pcm, f.pcm[:2*stagedStartMS*mixFramesPerMS]...)
	pcm = append(pcm, make([]int16, 2*stagedGapMS*mixFramesPerMS)...)
	return append(pcm, f.pcm[2*stagedEndMS*mixFramesPerMS:]...)
}

func (f *stagePerformanceFixture) repairMap() []editMapSpan {
	prefix := stagedStartMS * mixFramesPerMS
	afterGap := prefix + stagedGapMS*mixFramesPerMS
	return []editMapSpan{
		{Kind: "source", SourceDigest: f.take.Digest, SourceStart: 0, SourceEnd: prefix, ResultStart: 0, ResultEnd: prefix},
		{Kind: "gap", ResultStart: prefix, ResultEnd: afterGap},
		{Kind: "source", SourceDigest: f.take.Digest, SourceStart: stagedEndMS * mixFramesPerMS, SourceEnd: stagedSourceFrames,
			ResultStart: afterGap, ResultEnd: stagedResultFrames},
	}
}

func stagedLinkedRepair(id string) string {
	return fmt.Sprintf("scene.set_edit(%s, issue=%q)\n", stagedAudio, id)
}

func repairLink(issue editorialIssue) string {
	return fmt.Sprintf("project.link_repair(%q, %q)\n", issue.ID, issue.IssueVersion)
}
