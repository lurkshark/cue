package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const frozenSelectionReason = "The pause gives the interruption room and preserves the reply."

const frozenPauses = pauseCandidates + "compare()\n"

func Test_CUE_098_ApplyUsesTheCapturedEditAndAuditionAcrossProcesses(t *testing.T) {
	f := newStagePerformance(t)
	issue := f.choose(t, f.fileIssue(t, f.take, "signal", 220, 250), "edit", "producer", "delegated")
	recipe := filepath.Join(t.TempDir(), "repair.star")
	requireOK(t, os.WriteFile(recipe, []byte(frozenPauses), 0o600))
	saved := readFrozenRun(t, f.call(t, "run", "--propose", recipe), f.current, f.now, 3)
	requireOK(t, os.WriteFile(recipe, []byte(`fail("The saved choice must never execute this file again.")`), 0o600))
	f.cache = t.TempDir()

	chosen := saved[2]
	detail := readFrozenChoice(t, f.call(t, "show", chosen.ID), f.current)
	assertFrozenRepairs(t, detail, issue)
	assertSavedWindows(t, detail, pauseWindow(2))
	before := f.master(t)
	listening := f.call(t, "listen", chosen.ID)
	assertLedgerSuccess(t, listening, f.current)
	audition := readListenResult(t, listening)
	window := pauseWindow(2)
	if audition.SourceSampleRate != 48000 || audition.StartFrame != window.StartMS*mixFramesPerMS ||
		audition.EndFrame != window.EndMS*mixFramesPerMS {
		t.Fatalf("the audition must report the saved bounds on its own clock, got [%d, %d) at %d Hz",
			audition.StartFrame, audition.EndFrame, audition.SourceSampleRate)
	}
	assertListenStereo(t, listenAudioURL(t, audition.AudioURL), frozenPCMWindow(pausePCM(f.pcm, 140), window))

	receipt := f.applyChoice(t, chosen)
	master := f.master(t)
	assertMixSource(t, master.Manifest, f.take)
	_, pcm := exportMix(t, f.immutableClipFixture, master)
	assertEditPCM(t, pcm, pausePCM(f.pcm, 140))
	_, _, previewPCM := readListenWAV(t, listenAudioURL(t, audition.AudioURL))
	assertEditPCM(t, pcm[2*audition.StartFrame:2*audition.EndFrame], previewPCM)
	f.assertOriginal(t)
	_, original := exportMix(t, f.immutableClipFixture, before)
	assertEditPCM(t, original, f.pcm)

	scene := showBookScene(t, f.current, f.take.Scene, "--project", f.root)
	var answer string
	for _, cue := range scene.Cues {
		if cue.ID == "answer" {
			answer = cue.Text
		}
	}
	if answer != "Hold for 140 ms before replying." {
		t.Errorf("the selected option must apply its captured dialogue, got %q", answer)
	}
	if updated := f.issue(t, issue.ID); !reflect.DeepEqual(updated.Resolution, issue.Resolution) {
		t.Errorf("apply changed the producer's recorded remedy: %+v", updated.Resolution)
	}
	assertDecisions(t, f.current, f.call(t, "history"))
	assertFrozenChoiceHistory(t, f, chosen, receipt)
	reopened := readFrozenChoice(t, f.call(t, "show", chosen.ID), f.current)
	assertImpactSet(t, "siblings of the selected option", reopened.Siblings, saved[0].ID, saved[1].ID)
}

func Test_CUE_098_ApplyRecomputesTheAffectedIssuesOnUnchangedAudio(t *testing.T) {
	for _, span := range []analysisSpan{{245, 257}, {620, 651}} {
		t.Run(fmt.Sprintf("new defect at %d ms", span.StartMS), func(t *testing.T) {
			fixture := newFrozenSelection(t)
			f := fixture.stagePerformanceFixture
			before := f.master(t)
			// The second issue overlaps the cut or falls on the portion it shifts.
			newIssue := f.fileIssue(t, f.take, "new-defect", span.StartMS, span.EndMS)
			if got := f.master(t); got.Ref != before.Ref || got.Digest != before.Digest {
				t.Fatalf("the new issue changed the source render: %+v", got)
			}
			fixture.rejectUnchanged(t, fixture.options[1], f.now,
				`(?i)new-defect|new.*(?:issue|defect)|affected.*issue|overlap`, fixture.chosenIssue.ID, newIssue.ID)
		})
	}
}

func Test_CUE_098_ApplyRejectsChangedEvidenceAndSupersededRemedies(t *testing.T) {
	for _, tc := range []struct{ name, outcome string }{
		{"new verification evidence and a replacement remedy", "fail"},
		{"a superseding issue after passing verification", "pass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStagePerformance(t)
			issue := f.choose(t, f.fileIssue(t, f.take, "signal", 220, 250), "edit", "agent", "delegated")
			f.commit(t, "first-repair", stagedScene+`
a = scene.edit.audio
scene.set_edit(a.replace(200, 300, a.clip(200, 300).gain(-6)), issue="signal")
`)
			priorEdit := f.currentEdit(t)
			waiting := f.issue(t, issue.ID)
			options := readFrozenRun(t, frozenRun(t, f, frozenPauses, "--propose", "-"), f.current, f.now, 3)
			before := f.master(t)
			evidence := "The interruption still obscures the reply at the current level."
			if tc.outcome == "pass" {
				evidence = "The reduced interruption leaves the reply intelligible."
			}
			assertLedgerSuccess(t, f.call(t, verifyIssueArgs(waiting, tc.outcome, priorEdit.Ref, analysisSpan{180, 320}, evidence)...), f.current)

			affected := []string{issue.ID}
			if tc.outcome == "pass" {
				followUp := bellIssue(f.take)
				followUp.ID = "follow-up"
				followUp.StartMS, followUp.EndMS = 222, 248
				followUp.Evidence = "A second listen isolated a click within the original interruption."
				filed := f.call(t, "issue", f.take.Scene, verificationIssueFile(t, followUp, issue.ID))
				affected = append(affected, readEditorialIssue(t, f.current, filed).ID)
			} else {
				f.choose(t, f.issue(t, issue.ID), "accept", "agent", "delegated")
			}
			if got := f.master(t); got.Ref != before.Ref || got.Digest != before.Digest {
				t.Fatalf("editorial evidence changed the active render: %+v", got)
			}
			fixture := frozenSelection{f, issue, options}
			fixture.rejectUnchanged(t, options[1], f.now,
				`(?i)evidence|decision|remedy|supersed|issue.*(?:changed|version|resolved)|signal|follow-up`, affected...)
		})
	}
}

func Test_CUE_099_RejectedChoicesExplainWhyAndPreserveLiveState(t *testing.T) {
	t.Run("expired at the exact deadline", func(t *testing.T) {
		f := newFrozenSelection(t)
		option := f.options[1]
		f.rejectUnchanged(t, option, time.UnixMilli(option.ExpiresAt), `(?i)expir`, f.chosenIssue.ID)
	})
	t.Run("foreign project", func(t *testing.T) {
		f := newFrozenSelection(t)
		foreign := filepath.Join(t.TempDir(), "other")
		foreignID := initProject(t, foreign)
		before := f.call(t, "--project", foreign, "status")
		assertLedgerSuccess(t, before, foreignID)
		original := f.call(t, "status", "01")
		args := append([]string{"--project", foreign}, frozenApplyArgs(f.options[1].ID)...)
		assertFrozenApplyRejection(t, f.call(t, args...),
			`(?i)foreign|different.project|(?:no|unknown|missing).*proposal|(?:choice|proposal).*(?:not found|not in|does not belong)`)
		assertEquivalentWorkflowResults(t, before, f.call(t, "--project", foreign, "status"))
		assertEquivalentWorkflowResults(t, original, f.call(t, "status", "01"))
	})
	t.Run("content base advanced", func(t *testing.T) {
		f := newFrozenSelection(t)
		f.current = assertSceneWrite(t, f.current, f.call(t, "answer", "title", "New production title"))
		f.rejectUnchanged(t, f.options[1], f.now, `(?i)base|revision|project.*chang`, f.chosenIssue.ID)
	})
	t.Run("delegated remedy lost its authority", func(t *testing.T) {
		f := newFrozenSelection(t)
		f.changePolicy(t, "consultative")
		f.rejectUnchanged(t, f.options[1], f.now, `(?i)policy|authority|producer`, f.chosenIssue.ID)
	})
	t.Run("applying requires a reason and grants no caller override", func(t *testing.T) {
		f := newFrozenSelection(t)
		option := f.options[1]
		before := f.call(t, "status", "01")
		for _, args := range [][]string{
			{"apply", option.ID},
			{"apply", option.ID, "--reason", "  "},
			append(frozenApplyArgs(option.ID), "--actor", "producer"),
		} {
			assertInterviewRejection(t, f.call(t, args...))
			assertEquivalentWorkflowResults(t, before, f.call(t, "status", "01"))
		}
		if got := readFrozenChoice(t, f.call(t, "show", option.ID), f.current); got.Applicability != "applicable" {
			t.Errorf("a rejected invocation consumed the available choice: %+v", got.frozenSummary)
		}
	})
	t.Run("altered source at the same base", func(t *testing.T) {
		f := newFrozenSelection(t)
		option := f.options[1]
		beforeStatus, beforeHistory, beforeMaster := f.call(t, "status", "01"), f.call(t, "history", "issue:"+f.chosenIssue.ID), f.master(t)
		original := pcm16WAV(48000, 2, f.pcm)
		changed := slices.Clone(original)
		changed[len(changed)-1] ^= 1
		restore := replaceFrozenMedia(t, f.root, original, changed)
		t.Cleanup(restore)
		assertFrozenApplyRejection(t, f.call(t, frozenApplyArgs(option.ID)...), `(?i)source|input|digest|original`)
		restore()
		assertEquivalentWorkflowResults(t, beforeStatus, f.call(t, "status", "01"))
		assertEquivalentWorkflowResults(t, beforeHistory, f.call(t, "history", "issue:"+f.chosenIssue.ID))
		if after := f.master(t); after.Ref != beforeMaster.Ref || after.Digest != beforeMaster.Digest {
			t.Errorf("the altered source changed active master from %q to %q", beforeMaster.Ref, after.Ref)
		}
		f.assertOriginal(t)
	})
	t.Run("altered frozen audio and renderer format", func(t *testing.T) {
		f := newFrozenSelection(t)
		preview := pausePCM(f.pcm, 60)
		t.Cleanup(replaceFrozenMedia(t, f.root, pcm16WAV(48000, 2, preview), pcm16WAV(44100, 2, preview)))
		f.rejectUnchanged(t, f.options[1], f.now, `(?i)renderer|format|digest|damag|alter|preview.*(?:chang|mismatch)`, f.chosenIssue.ID)
	})
}

func Test_CUE_099_ListeningNotesAdvanceTheTokenAndKeepTheChoiceApplicable(t *testing.T) {
	f := newStagePerformance(t)
	f.changePolicy(t, "consultative")
	call := func(args ...string) commandResult { return f.call(t, args...) }
	approveTarget(t, f.current, call, f.take.Ref)
	f.choose(t, f.fileIssue(t, f.take, "signal", 220, 250), "edit", "producer", "consultative")
	options := readFrozenRun(t, frozenRun(t, f, stagedScene+`
candidate = scene.candidate(label="Keep the reply", edit=`+stagedAudio+`, issue="signal")
candidate.listen(180, 340)
candidate.propose()
`, "--propose", "-"), f.current, f.now, 1)
	approved := readApproval(t, f.current, call("status", "01"), f.take.Ref, "approved")
	assertLedgerSuccess(t, call(heardReviewArgs(f.take.Ref, f.take.Digest, "Heard the original interruption in context.", 180, 350)...), f.current)
	assertLedgerSuccess(t, call(decideArgs(approved, "note", "agent", "The reply is audible on both channels.")...), f.current)
	noted := readApproval(t, f.current, call("status", "01"), f.take.Ref, "approved")
	if noted.Token == approved.Token {
		t.Fatal("the note must advance the approval target's decision token")
	}
	assertStaleDecision(t, call(decideArgs(approved, "revise", "agent", "This uses the old token.")...), f.take.Ref)
	option := options[0]
	if got := readFrozenChoice(t, call("show", option.ID), f.current); got.Applicability != "applicable" {
		t.Errorf("a listening note invalidated the otherwise applicable choice: %+v", got.frozenSummary)
	}
	events := readDecisions(t, f.current, call("history"))
	f.applyChoice(t, option)
	readApproval(t, f.current, call("status", "01"), f.take.Ref, "approved")
	assertDecisions(t, f.current, call("history"), events...)
}

func Test_CUE_099_ConcurrentProcessesCommitOnlyOneSibling(t *testing.T) {
	f := newFrozenSelection(t)
	base := f.current
	var results [2]commandResult
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	for i := range results {
		dir := t.TempDir()
		args := append([]string{"--project", f.root}, frozenApplyArgs(f.options[i].ID)...)
		ready.Add(1)
		done.Go(func() {
			ready.Done()
			<-start
			results[i] = f.reopen(t, dir, f.now, args...)
		})
	}
	ready.Wait()
	close(start)
	done.Wait()

	winning, losing := -1, -1
	for i, result := range results {
		if result.status == 0 {
			if winning >= 0 {
				t.Fatalf("both siblings committed: %s and %s", results[winning].body, result.body)
			}
			winning = i
		} else {
			losing = i
		}
	}
	if winning == -1 {
		t.Fatalf("one competing writer must commit, got %s and %s", results[0].body, results[1].body)
	}
	option := f.options[winning]
	receipt := readFrozenApply(t, results[winning], base, option, f.now)
	f.current = results[winning].projectIdentity
	assertFrozenApplyRejection(t, results[losing], siblingConflict)
	assertFrozenChoiceHistory(t, f.stagePerformanceFixture, option, receipt)
	if got := decodeFrozenApplyReceipt(t, f.call(t, "history", f.options[losing].ID)); got.ID != "" {
		t.Errorf("losing sibling has a successful apply receipt: %+v", got)
	}
	_, pcm := exportMix(t, f.immutableClipFixture, f.master(t))
	assertEditPCM(t, pcm, pausePCM(f.pcm, []int{25, 60}[winning]))
	f.rejectUnchanged(t, f.options[losing], f.now, siblingConflict, f.chosenIssue.ID)
	// An unattempted third sibling is also discarded by the winning selection.
	f.rejectUnchanged(t, f.options[2], f.now, siblingConflict, f.chosenIssue.ID)
}

func Test_CUE_100_NextResumesTheComparisonThenTheCommittedVerification(t *testing.T) {
	f := newFrozenSelection(t)
	pending := f.call(t, "next")
	assertLedgerSuccess(t, pending, f.current)
	var step issueHandoff
	requireOK(t, json.Unmarshal(pending.body, &step))
	if slices.Contains(step.NextArgs, "proposals") {
		listed := assertProposalCount(t, f.call(t, step.NextArgs...), f.current, len(f.options))
		if !reflect.DeepEqual(listed, f.options) {
			t.Errorf("resume listed %+v, want the pending choices %+v", listed, f.options)
		}
	} else {
		var missing []string
		for _, option := range f.options {
			if !hasGuidance(pending.body, regexp.MustCompile(regexp.QuoteMeta(option.ID))) {
				missing = append(missing, option.ID)
			}
		}
		if len(missing) > 0 {
			t.Errorf("next must expose the pending options %v, got %s", missing, pending.body)
		}
	}

	chosen, discarded := f.options[1], f.options[2]
	f.applyChoice(t, chosen)
	active := f.currentEdit(t)
	issue := f.issue(t, f.chosenIssue.ID)
	next := f.call(t, "next")
	assertLedgerSuccess(t, next, f.current)
	step = issueHandoff{}
	requireOK(t, json.Unmarshal(next.body, &step))
	if len(step.IssueOutcomes) != 0 || len(step.NextArgs) == 0 {
		t.Fatalf("expected a recheck on the committed edit, got %s", next.body)
	}
	recheck := f.call(t, step.NextArgs...)
	assertLedgerSuccess(t, recheck, f.current)
	var result listenView
	requireOK(t, json.Unmarshal(recheck.body, &result))
	if result.Digest != active.Digest || result.SourceSampleRate != 48000 ||
		result.StartFrame > 200*mixFramesPerMS || result.EndFrame < 260*mixFramesPerMS {
		t.Errorf("next must lead to the changed window on the committed edit's clock: %s", recheck.body)
	}

	window := analysisSpan{180, 340}
	const evidence = "The interruption leaves enough room for the reply."
	before := f.call(t, "history", "issue:"+issue.ID)
	for _, ref := range []string{discarded.ID, discarded.Previews[0]} {
		rejected := f.call(t, verifyIssueArgs(issue, "pass", ref, window, evidence)...)
		assertPlaybackFailure(t, rejected, "VERIFICATION_RESULT_UNAVAILABLE")
		assertSceneErrorSubject(t, rejected, ref)
		assertEquivalentWorkflowResults(t, before, f.call(t, "history", "issue:"+issue.ID))
	}
	assertLedgerSuccess(t, f.call(t, verifyIssueArgs(issue, "pass", active.Ref, window, evidence)...), f.current)
	var checked struct{ Verification issueVerification }
	requireOK(t, json.Unmarshal(f.call(t, "issues", issue.ID).body, &checked))
	want := issueVerification{active.Ref, active.Digest, active.Stage, window, "agent", "pass", evidence}
	if checked.Verification != want {
		t.Errorf("verification = %+v, want %+v", checked.Verification, want)
	}
}

func Test_CUE_100_RetryReturnsItsOwnReceiptAfterANewerSelection(t *testing.T) {
	f := newFrozenSelection(t)
	first := f.options[1]
	firstReceipt := f.applyChoice(t, first)
	edited := f.currentEdit(t)
	waiting := f.issue(t, f.chosenIssue.ID)
	assertLedgerSuccess(t, f.call(t, verifyIssueArgs(waiting, "pass", edited.Ref, analysisSpan{180, 340},
		"The reply follows the interruption clearly.")...), f.current)
	f.now = f.now.Add(time.Minute)

	f.choose(t, f.fileIssue(t, f.take, "late-noise", 700, 750), "edit", "agent", "delegated")
	later := readFrozenRun(t, frozenRun(t, f.stagePerformanceFixture, stagedScene+`
a = scene.edit.audio
candidate = scene.candidate(label="Soften the late noise", edit=a.replace(650, 720, a.clip(650, 720).gain(-8)), issue="late-noise")
candidate.listen(640, 730)
candidate.propose()
`, "--propose", "-"), f.current, f.now, 1)[0]
	laterReceipt := f.applyChoice(t, later)
	if firstReceipt.ID == laterReceipt.ID {
		t.Fatalf("distinct choices share receipt %q", firstReceipt.ID)
	}
	before := f.call(t, "status", "01")
	beforeMaster := f.master(t)
	if active := f.currentEdit(t); active.Ref == edited.Ref || active.Digest == edited.Digest {
		t.Fatalf("the later selection did not replace the first active edit: %+v", active)
	}
	history := f.call(t, "history", "issue:late-noise")
	for _, want := range []frozenApplyReceipt{firstReceipt, laterReceipt} {
		args := append([]string{"--project", f.root}, frozenApplyArgs(want.Proposal)...)
		retry := f.reopen(t, t.TempDir(), time.UnixMilli(later.ExpiresAt+1), args...)
		assertInterviewSuccess(t, retry, f.current.Project)
		if got := decodeFrozenApplyReceipt(t, retry); got != want {
			t.Errorf("retry of %s returned %+v, want %+v", want.Proposal, got, want)
		}
	}
	assertEquivalentWorkflowResults(t, before, f.call(t, "status", "01"))
	assertEquivalentWorkflowResults(t, history, f.call(t, "history", "issue:late-noise"))
	assertFrozenChoiceHistory(t, f.stagePerformanceFixture, first, firstReceipt)
	assertFrozenChoiceHistory(t, f.stagePerformanceFixture, later, laterReceipt)
	if master := f.master(t); master.Ref != beforeMaster.Ref || master.Digest != beforeMaster.Digest {
		t.Errorf("retry changed the active master from %q (%s) to %q (%s)",
			beforeMaster.Ref, beforeMaster.Digest, master.Ref, master.Digest)
	}
}

type frozenSelection struct {
	*stagePerformanceFixture
	chosenIssue editorialIssue
	options     []frozenSummary
}

func newFrozenSelection(t *testing.T) frozenSelection {
	t.Helper()
	return saveFrozenSelection(t, newStagePerformance(t))
}

func saveFrozenSelection(t *testing.T, f *stagePerformanceFixture) frozenSelection {
	t.Helper()
	issue := f.choose(t, f.fileIssue(t, f.take, "signal", 220, 250), "edit", "agent", "delegated")
	options := readFrozenRun(t, frozenRun(t, f, frozenPauses, "--propose", "-"), f.current, f.now, 3)
	return frozenSelection{f, issue, options}
}

const siblingConflict = `(?i)sibling|another (?:choice|alternative|option)|already (?:chosen|selected|applied|committed)|comparison.*(?:chosen|selected|committed)`

func frozenApplyArgs(id string) []string {
	return []string{"apply", id, "--reason", frozenSelectionReason}
}

type frozenApplyReceipt struct {
	ID            string `json:"id"`
	Proposal      string `json:"proposal"`
	Actor         string `json:"actor"`
	Reason        string `json:"reason"`
	PriorRevision string `json:"prior_revision"`
	Revision      string `json:"revision"`
	RecordedAt    int64  `json:"recorded_at"`
}

func decodeFrozenApplyReceipt(t *testing.T, result commandResult) frozenApplyReceipt {
	t.Helper()
	var response struct{ Receipt frozenApplyReceipt }
	requireOK(t, json.Unmarshal(result.body, &response))
	return response.Receipt
}

func readFrozenApply(t *testing.T, result commandResult, base projectIdentity, option frozenSummary, at time.Time) frozenApplyReceipt {
	t.Helper()
	assertInterviewSuccess(t, result, base.Project)
	receipt := decodeFrozenApplyReceipt(t, result)
	if result.Revision == base.Revision || receipt.ID == "" || receipt.Proposal != option.ID ||
		receipt.Actor != "agent" || receipt.Reason != frozenSelectionReason ||
		receipt.PriorRevision != base.Revision || receipt.Revision != result.Revision || receipt.RecordedAt != at.UnixMilli() {
		t.Fatalf("expected an attributed receipt linking %q to its new content revision, got %s", option.ID, result.body)
	}
	return receipt
}

func (f *stagePerformanceFixture) applyChoice(t *testing.T, option frozenSummary) frozenApplyReceipt {
	t.Helper()
	result := f.call(t, frozenApplyArgs(option.ID)...)
	receipt := readFrozenApply(t, result, f.current, option, f.now)
	f.current = result.projectIdentity
	return receipt
}

func assertFrozenChoiceHistory(t *testing.T, f *stagePerformanceFixture, option frozenSummary, want frozenApplyReceipt) {
	t.Helper()
	result := f.call(t, "history", option.ID)
	assertLedgerSuccess(t, result, f.current)
	if got := decodeFrozenApplyReceipt(t, result); got != want {
		t.Errorf("history for %s has receipt %+v, want %+v", option.ID, got, want)
	}
}

func (f frozenSelection) rejectUnchanged(t *testing.T, option frozenSummary, at time.Time, reason string, issues ...string) {
	t.Helper()
	beforeStatus, beforeHistory, beforeMaster := f.call(t, "status", "01"), f.call(t, "history"), f.master(t)
	issueHistory := make([]commandResult, len(issues))
	for i, id := range issues {
		issueHistory[i] = f.call(t, "history", "issue:"+id)
	}
	args := append([]string{"--project", f.root}, frozenApplyArgs(option.ID)...)
	assertFrozenApplyRejection(t, f.reopen(t, t.TempDir(), at, args...), reason)
	assertEquivalentWorkflowResults(t, beforeStatus, f.call(t, "status", "01"))
	assertEquivalentWorkflowResults(t, beforeHistory, f.call(t, "history"))
	for i, id := range issues {
		assertEquivalentWorkflowResults(t, issueHistory[i], f.call(t, "history", "issue:"+id))
	}
	if after := f.master(t); after.Ref != beforeMaster.Ref || after.Digest != beforeMaster.Digest {
		t.Errorf("rejected choice changed master from %s (%s) to %s (%s)",
			beforeMaster.Ref, beforeMaster.Digest, after.Ref, after.Digest)
	}
}

func assertFrozenApplyRejection(t *testing.T, result commandResult, reason string) {
	t.Helper()
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" {
		t.Fatalf("valid apply arguments need a diagnostic for the rejected choice, got %s", result.body)
	}
	var failure struct {
		Error   struct{ Message, Hint, Subject string }
		Receipt json.RawMessage
	}
	requireOK(t, json.Unmarshal(result.body, &failure))
	if !regexp.MustCompile(reason).MatchString(strings.Join([]string{result.Error.Code, failure.Error.Message, failure.Error.Subject}, " ")) {
		t.Errorf("expected a specific rejection matching %q, got %s", reason, result.body)
	}
	if !regexp.MustCompile(`(?i)preview|--propose|fresh (?:proposal|comparison)|new (?:proposal|comparison)`).MatchString(failure.Error.Hint) {
		t.Errorf("expected guidance to prepare a fresh preview, got %s", result.body)
	}
	if len(failure.Receipt) != 0 && string(failure.Receipt) != "null" {
		t.Errorf("rejected apply returned a commit receipt: %s", result.body)
	}
}

func replaceFrozenMedia(t *testing.T, root string, original, changed []byte) func() {
	t.Helper()
	path := storedRecording(t, root, original)
	info, err := os.Stat(path)
	requireOK(t, err)
	mode := info.Mode().Perm()
	write := func(data []byte) {
		t.Helper()
		requireOK(t, os.Chmod(path, mode|0o200))
		requireOK(t, os.WriteFile(path, data, mode))
		requireOK(t, os.Chmod(path, mode))
	}
	write(changed)
	return func() { write(original) }
}
