package evals_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	hostedChoiceReason  = "The words are clear enough in the original performance."
	hostedCheckEvidence = "Rechecked the original passage at the cited time."
)

func Test_CUE_106_PreviewAndApplyFileChooseAndVerifyWithCommandEvidence(t *testing.T) {
	f := newStagePerformance(t)
	input := hostedIssueInput(f.take, "keep-reply", 605, 711)
	script := hostedIssueScript(t, "issue", input) + hostedResolve("issue", "accept") + hostedVerify("issue", "pass", input.Ref, input.analysisSpan, hostedCheckEvidence)
	const read = `
report(project.issues(scene="01", target="issue:keep-reply"))
report(project.history(target="issue:keep-reply"))
`
	before := snapshotTree(t, f.root)
	baseline := f.call(t, "status")
	preview := editorialReports(t, f, f.run(t, f.now, script+read), 2)
	staged := editorialField[[]issueReceipt](t, preview[0], "issues")
	if len(staged) != 1 {
		t.Fatalf("queries should see the privately filed and checked issue, got %s", preview[0])
	}
	assertIssueRecord(t, staged[0], input, f.take.Scene)
	assertEditorialIssueEvents(t, preview[1], input, "accept", verificationEvidence(f.take, input.analysisSpan, "pass", hostedCheckEvidence))
	assertPlaybackFailure(t, f.call(t, "issues", input.ID), "ISSUE_NOT_FOUND")
	assertTree(t, f.root, before)

	result := f.apply(t, "file-resolve-verify", script)
	readWorkingCommit(t, result, f.current, stagedReason, false)
	detail := f.call(t, "issues", input.ID)
	shown := readIssue(t, f.current, detail)
	assertIssueRecord(t, shown, input, f.take.Scene)
	check := verificationEvidence(f.take, input.analysisSpan, "pass", hostedCheckEvidence)
	if got := editorialField[issueVerification](t, detail.body, "verification"); got != check {
		t.Errorf("persisted verification = %+v, want %+v", got, check)
	}
	assertEditorialIssueEvents(t, f.call(t, "history", "issue:"+input.ID).body, input, "accept", check)
	outcomes := editorialField[[]issueOutcome](t, f.call(t, "next").body, "issue_outcomes")
	if len(outcomes) != 1 || outcomes[0].ID != input.ID || outcomes[0].Verification.Ref != check.Ref ||
		outcomes[0].Verification.AudioSHA256 != check.AudioSHA256 || outcomes[0].Verification.analysisSpan != check.analysisSpan {
		t.Errorf("resume did not identify the verified result: %+v", outcomes)
	}
	assertEditorialFields(t, f.call(t, "status").body, baseline.body, "approvals", "scenes")
	assertDecisions(t, f.current, f.call(t, "history"))
}

func Test_CUE_106_LateFailureRollsBackEveryIssueVersion(t *testing.T) {
	f := newStagePerformance(t)
	first := hostedIssueInput(f.take, "first-word", 600, 650)
	second := hostedIssueInput(f.take, "second-word", 720, 780)
	a := f.fileIssue(t, f.take, first.ID, first.StartMS, first.EndMS)
	b := f.choose(t, f.fileIssue(t, f.take, second.ID, second.StartMS, second.EndMS), "accept", "agent", "delegated")
	prefix := hostedIssueScript(t, "first", first) + hostedResolve("first", "accept") +
		hostedVerify("first", "pass", first.Ref, first.analysisSpan, hostedCheckEvidence) +
		hostedIssueScript(t, "second", second) + hostedVerify("second", "fail", second.Ref, second.analysisSpan, "The word is still obscured.")
	before := snapshotTree(t, f.root)
	t.Run("late script failure after two valid checks", func(t *testing.T) {
		result := f.apply(t, "multi-issue-key", prefix+"report(project.issues())\nproject.scene(\"missing-after-checks\")\n")
		assertHostedRejection(t, result)
		assertPlaybackFailure(t, result, "SCENE_NOT_FOUND")
		assertSceneErrorSubject(t, result, "missing-after-checks")
		if got := f.issue(t, first.ID); !reflect.DeepEqual(got, a) {
			t.Errorf("first issue changed after rollback: %+v", got)
		}
		if got := f.issue(t, second.ID); !reflect.DeepEqual(got, b) {
			t.Errorf("second issue changed after rollback: %+v", got)
		}
		assertTree(t, f.root, before)
	})

	readWorkingCommit(t, f.apply(t, "multi-issue-key", prefix), f.current, stagedReason, false)
	firstDetail, secondDetail := f.call(t, "issues", first.ID), f.call(t, "issues", second.ID)
	if got := editorialField[issueVerification](t, firstDetail.body, "verification"); got.Outcome != "pass" || got.AudioSHA256 != f.take.Digest {
		t.Errorf("first issue did not close with evidence: %s", firstDetail.body)
	}
	current := readEditorialIssue(t, f.current, secondDetail)
	if current.Resolution != nil || current.IssueVersion == b.IssueVersion {
		t.Errorf("failed verification should reopen the second issue at a new version: %s", secondDetail.body)
	}
	history := editorialField[[]issueHistoryEvent](t, f.call(t, "history", "issue:"+second.ID).body, "history")
	if len(history) == 0 || history[len(history)-1].Action != "verify" ||
		history[len(history)-1].Verification == nil || history[len(history)-1].Verification.Outcome != "fail" {
		t.Errorf("second issue history lost its failed check: %+v", history)
	}
}

func Test_CUE_106_CombinedRepairChecksAnUnlinkedStagedIssueAndCommitsWhenLinked(t *testing.T) {
	f := newStagePerformance(t)
	first := hostedIssueInput(f.take, "interruption", 220, 250)
	later := hostedIssueInput(f.take, "shifted-reply", 700, 745)
	existing := f.fileIssue(t, f.take, first.ID, first.StartMS, first.EndMS)
	stage := stagedScene + hostedIssueScript(t, "first", first) + hostedResolve("first", "edit") +
		hostedIssueScript(t, "later", later)
	const linkFirst = `project.link_repair("interruption", first.issue_version)` + "\n"
	before := snapshotTree(t, f.root)
	t.Run("omitted shifted issue", func(t *testing.T) {
		// File the second issue after set_edit as well. Commit must validate the final combined batch.
		script := stagedScene + hostedIssueScript(t, "first", first) + hostedResolve("first", "edit") + linkFirst +
			stagedRepair + hostedIssueScript(t, "later", later)
		result := f.rejectApply(t, "combined-repair", script, later.ID)
		assertPlaybackFailure(t, result, "INVALID_REPAIR_LINK")
		assertSceneErrorSubject(t, result, "issue:"+later.ID)
	})
	t.Run("linking an undecided staged issue", func(t *testing.T) {
		result := f.rejectApply(t, "combined-repair", stage+linkFirst+
			"project.link_repair(\"shifted-reply\", later.issue_version)\n"+stagedRepair, later.ID)
		assertPlaybackFailure(t, result, "REPAIR_DECISION_REQUIRED")
		assertSceneErrorSubject(t, result, "issue:"+later.ID)
	})
	t.Run("staged audio cannot serve as a committed repair", func(t *testing.T) {
		script := stage + hostedResolve("later", "edit") + linkFirst +
			"project.link_repair(\"shifted-reply\", later.issue_version)\n" + stagedRepair +
			hostedVerify("later", "pass", f.take.Ref, analysisSpan{625, 670}, hostedCheckEvidence)
		result := f.apply(t, "combined-repair", script)
		assertHostedRejection(t, result)
		assertPlaybackFailure(t, result, "VERIFICATION_RESULT_UNAVAILABLE")
		assertSceneErrorSubject(t, result, f.take.Ref)
		assertTree(t, f.root, before)
	})
	if got := f.issue(t, first.ID); !reflect.DeepEqual(got, existing) {
		t.Errorf("rejected edits changed the existing issue: %+v", got)
	}
	assertPlaybackFailure(t, f.call(t, "issues", later.ID), "ISSUE_NOT_FOUND")
	assertTree(t, f.root, before)

	f.commit(t, "combined-repair", stage+hostedResolve("later", "edit")+linkFirst+
		"project.link_repair(\"shifted-reply\", later.issue_version)\n"+stagedRepair)
	edit := f.currentEdit(t)
	master := f.master(t)
	_, pcm := exportMix(t, f.immutableClipFixture, master)
	assertEditPCM(t, pcm, f.repairedPCM())
	f.assertOriginal(t)

	// A later script verifies the committed edited audio in its own time coordinates.
	span := analysisSpan{625, 670}
	result := f.apply(t, "verify-shifted-reply", hostedIssueScript(t, "later", later)+
		hostedVerify("later", "pass", edit.Ref, span, "The shifted reply is clear after the shortened pause."))
	readWorkingCommit(t, result, f.current, stagedReason, false)
	check := editorialField[issueVerification](t, f.call(t, "issues", later.ID).body, "verification")
	if check.Ref != edit.Ref || check.AudioSHA256 != edit.Digest || check.Stage != "edited" ||
		check.analysisSpan != span || check.Outcome != "pass" || check.Actor != "agent" {
		t.Errorf("verification failed to bind the committed edit and edited clock: %+v", check)
	}
}

func Test_CUE_106_ValidatesEvidenceAndKeepsAuthorityOutsideScripts(t *testing.T) {
	f := newStagePerformance(t)
	f.changePolicy(t, "consultative")
	input := hostedIssueInput(f.take, "consulted-reply", 605, 709)
	badAudio := input
	badAudio.AudioSHA256 = strings.Repeat("0", 64)
	prefix := hostedIssueScript(t, "issue", input)
	before := snapshotTree(t, f.root)
	for _, tc := range []struct {
		name, script, code, subject string
	}{
		{"stale audio digest", hostedIssueScript(t, "issue", badAudio), "STALE_AUDIO_SOURCE", f.take.Ref},
		{"producer must decide", prefix + hostedResolve("issue", "accept"), "ISSUE_PRODUCER_REQUIRED", "issue:" + input.ID},
		{"forged producer", prefix + `issue.resolve("accept", version=issue.issue_version, reason="I approve", actor="producer")`, "", ""},
		{"changed policy", prefix + `project.brief.update(editorial_policy="autonomous")`, "", ""},
		{"self approval", prefix + `getattr(project, "approve")("script:01", reason="I approve")`, "", ""},
		{"purchase authorization", prefix + `getattr(project, "submit")("fake-quote", grant="fake-grant")`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := f.apply(t, "authority", tc.script+"\n")
			assertHostedRejection(t, result)
			if tc.code != "" {
				assertPlaybackFailure(t, result, tc.code)
				assertSceneErrorSubject(t, result, tc.subject)
			} else {
				// Reject at the forbidden operation, after successfully staging the valid issue.
				assertWorkingErrorLine(t, result, 2)
			}
			assertPlaybackFailure(t, f.call(t, "issues", input.ID), "ISSUE_NOT_FOUND")
			assertTree(t, f.root, before)
		})
	}

	t.Run("validate a producer's recorded choice without impersonating them", func(t *testing.T) {
		chosen := f.choose(t, f.fileIssue(t, f.take, input.ID, input.StartMS, input.EndMS), "accept", "producer", "consultative")
		before := snapshotTree(t, f.root)
		for _, tc := range []struct {
			script, code string
		}{
			{hostedVerify("issue", "pass", input.Ref, input.analysisSpan, " "), "VERIFICATION_EVIDENCE_REQUIRED"},
			{strings.Replace(hostedVerify("issue", "pass", input.Ref, input.analysisSpan, hostedCheckEvidence),
				"version=issue.issue_version", `version="old-version"`, 1), "STALE_ISSUE_VERSION"},
		} {
			result := f.apply(t, "consulted-check", prefix+tc.script)
			assertHostedRejection(t, result)
			assertPlaybackFailure(t, result, tc.code)
			assertSceneErrorSubject(t, result, "issue:"+input.ID)
			assertTree(t, f.root, before)
		}
		readWorkingCommit(t, f.apply(t, "consulted-check", prefix+
			hostedVerify("issue", "pass", input.Ref, input.analysisSpan, hostedCheckEvidence)), f.current, stagedReason, false)
		detail := f.call(t, "issues", input.ID)
		if got := editorialField[issueResolution](t, detail.body, "resolution"); got != *chosen.Resolution {
			t.Errorf("producer decision changed during verification: %+v", got)
		}
		if got := editorialField[issueVerification](t, detail.body, "verification"); got.Actor != "agent" || got.Outcome != "pass" {
			t.Errorf("verification must record the checking agent: %+v", got)
		}
	})
	assertDecisions(t, f.current, f.call(t, "history"))
}

func hostedIssueInput(take recordingView, id string, start, end int) issueInput {
	input := bellIssue(take)
	input.ID, input.StartMS, input.EndMS = id, start, end
	return input
}

func hostedIssueScript(t *testing.T, variable string, input issueInput) string {
	t.Helper()
	// The fixture fields are strings, integers, lists and dictionaries with string keys.
	body, err := json.Marshal(input)
	requireOK(t, err)
	return fmt.Sprintf("%s = project.issue(\"01\", %s)\n", variable, body)
}

func hostedResolve(variable, action string) string {
	reason := hostedChoiceReason
	if action == "edit" {
		reason = stagedReason
	}
	return fmt.Sprintf("%s.resolve(%q, version=%s.issue_version, reason=%q)\n", variable, action, variable, reason)
}

func hostedVerify(variable, outcome, ref string, span analysisSpan, evidence string) string {
	return fmt.Sprintf("%s.verify(%q, %q, %d, %d, version=%s.issue_version, evidence=%q)\n",
		variable, outcome, ref, span.StartMS, span.EndMS, variable, evidence)
}

func assertEditorialIssueEvents(t *testing.T, report []byte, input issueInput, action string, check issueVerification) {
	t.Helper()
	events := editorialField[[]issueHistoryEvent](t, report, "history")
	var actions []string
	for _, event := range events {
		actions = append(actions, event.Action)
	}
	if !slices.Equal(actions, []string{"file", "decide", "verify"}) {
		t.Fatalf("expected ordered file, decide and verify events, got %s", report)
	}
	want := issueResolution{Action: action, Actor: "agent", Reason: hostedChoiceReason, AudioSHA256: input.AudioSHA256, Policy: "delegated"}
	if got := events[1].Resolution; got == nil || got.BasedOn == "" {
		t.Errorf("resolution did not record a base version: %s", report)
	} else {
		want.BasedOn = got.BasedOn
		if *got != want {
			t.Errorf("resolution = %+v, want %+v", *got, want)
		}
	}
	if got := events[2].Verification; got == nil || *got != check {
		t.Errorf("verification = %+v, want %+v", got, check)
	}
}
