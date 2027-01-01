package evals_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func requireSceneStale(t *testing.T, root string, want bool) {
	t.Helper()
	if got := evalAt[bool](t, root, previewTime, authoringScene+".stale"); got != want {
		t.Errorf("%s.stale = %t, want %t", decisionScene, got, want)
	}
}

func Test_CUE_519_SceneStaleTracksEarlierApprovalsOfEachInput(t *testing.T) {
	for _, test := range []struct{ target, edit string }{
		{"", decisionLineEdit},
		{decisionVoice, `project.voice("keeper").set_direction("Brisk and certain")`},
		{decisionScript, decisionLineEdit},
		{decisionTake, decisionLineEdit},
		{decisionScene, editScene + `scene.set_edit(scene.edit.audio.clip(10, 130))`},
	} {
		name := test.target
		if name == "" {
			name = "no prior approval"
		}
		t.Run(name, func(t *testing.T) {
			root := policyRecordingProject(t)
			requireSceneStale(t, root, false)
			if test.target == decisionScene {
				approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake)
			}
			if test.target != "" {
				approveDecisionTargets(t, root, test.target)
			}
			requireSceneStale(t, root, false)
			change := saveRecordingScript(t, root, "", test.edit)
			requireSceneStale(t, root, false)
			receiptOf(t, applyAt(t, root, previewTime, change.ID, "Commit the targeted input change"))
			requireSceneStale(t, root, test.target != "")
			if test.target != "" {
				approveDecisionTargets(t, root, test.target)
				requireSceneStale(t, root, false)
			}
		})
	}
}

func Test_CUE_510_SceneApprovalRechecksUpstreamVerdictsAtCommitAndThenStaysValid(t *testing.T) {
	root := policyRecordingProject(t)
	approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake)
	staged := saveRecordingScript(t, root, "", stageDecision(decisionScene, "approve", "Approve the complete recorded scene"))
	now := previewTime.Add(time.Second)
	successJSON[json.RawMessage](t, attestDecision(t, root, now, decisionVoice, "revise", "The producer requests a different voice card"))
	result := applyAt(t, root, now.Add(time.Second), staged.ID, "Try to commit the scene approval after the upstream decision")
	requireDecisionDiagnostic(t, result, "", decisionVoice)
	if got := decisionLedger(t, root, now); containsExactValue(got, "Approve the complete recorded scene") {
		t.Errorf("scene was approved despite the changed upstream verdict: %s", got)
	}

	successJSON[json.RawMessage](t, attestDecision(t, root, now.Add(2*time.Second), decisionVoice, "approve", "The producer reconsiders this exact card"))
	_, fresh := preview(t, root, now.Add(3*time.Second), stageDecision(decisionScene, "approve", "Approve with all current upstream approvals"))
	receiptOf(t, applyAt(t, root, now.Add(4*time.Second), onlyChange(t, fresh).ID, "Commit the now-eligible approval"))
	successJSON[json.RawMessage](t, attestDecision(t, root, now.Add(5*time.Second), decisionTake, "revise", "The producer requests another take later"))
	requireApprovalState(t, root, decisionScene, "approved")
	requireSceneStale(t, root, false)
}

func Test_CUE_510_SceneApprovalCannotCommitAfterCastOrSelectionChanges(t *testing.T) {
	for _, test := range []struct{ name, update string }{
		{"cast", editScene + `scene.set_script(scene.script.text.replace("@keeper", "@caller"))`},
		{"selection", editScene + `scene.select_take("performance", project.take("alternate"))`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := policyRecordingProject(t)
			path, _ := recordingWAV(t, t.TempDir(), "alternate.wav", 2, 48*150, 2800)
			commitRecording(t, root, "07", "performance", "alternate", path)
			commitIntake(t, root, `project.add_voice("caller", name="Caller", direction="Precise")`, "Register a second voice")
			approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake)
			const reason = "Approve the earlier cast and selected take"
			staged := saveRecordingScript(t, root, "", stageDecision(decisionScene, "approve", reason))
			commitIntake(t, root, test.update, "Change the current "+test.name)
			now := previewTime.Add(time.Second)
			result := applyAt(t, root, now, staged.ID, "Try to approve the earlier scene")
			scriptFailure(t, result, "")
			if got := decisionLedger(t, root, now); containsExactValue(got, reason) {
				t.Errorf("a stale scene approval was committed: %s", got)
			}
		})
	}
}

func Test_CUE_512_VoiceSampleAndPermissionAreApprovalInputs(t *testing.T) {
	root := policyRecordingProject(t)
	requireScriptHelp(t, root, "voice.add_sample", "voice-references")
	path, _ := recordingWAV(t, t.TempDir(), "voice.wav", 2, 48*2300, 2600)
	approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake)
	approveDecisionTargets(t, root, decisionScene)
	add := saveRecordingScript(t, root, "", `project.voice("keeper").add_sample(files["sample"].audio, label="Voice for listening")`, "sample="+path)
	receiptOf(t, applyAt(t, root, previewTime, add.ID, "Retain an offline listening sample"))
	requireApprovalState(t, root, decisionVoice, "stale")
	requireApprovalState(t, root, decisionScene, "stale")
	requireApprovalState(t, root, decisionTake, "approved")
	requireSceneStale(t, root, true)

	approveDecisionTargets(t, root, decisionVoice)
	set := saveRecordingScript(t, root, "", `project.voice("keeper").set_reference(files["sample"].audio)`, "sample="+path)
	receiptOf(t, callScript(t, root, "", previewTime, "", "apply", set.ID, "--permit-generation", "keeper", "--reason", "Record the producer's permission"))
	requireApprovalState(t, root, decisionVoice, "stale")
	approveDecisionTargets(t, root, decisionVoice)
	commitIntake(t, root, `project.voice("keeper").clear_reference("Permission withdrawn")`, "Withdraw generation permission")
	requireApprovalState(t, root, decisionVoice, "stale")
	requireApprovalState(t, root, decisionTake, "approved")
}

func Test_CUE_511_TargetHistoriesKeepEditsAndDecisionsInOrder(t *testing.T) {
	root := policyRecordingProject(t)
	const editReason = "Record the script before editorial review"
	commitIntake(t, root, decisionLineEdit, editReason)

	for _, test := range []struct{ target, expr string }{
		{decisionVoice, `project.voice("keeper").history()`},
		{decisionScript, authoringScene + ".script.history()"},
		{decisionTake, `project.take("keeper").history()`},
		{decisionScene, authoringScene + ".history()"},
	} {
		t.Run(test.target, func(t *testing.T) {
			earlier := evalAt[[]json.RawMessage](t, root, previewTime, test.expr)
			firstReason := "Agent notes " + test.target
			lastReason := "Producer notes " + test.target
			commitIntake(t, root, stageDecision(test.target, "note", firstReason), "Record the agent's observation")
			now := previewTime.Add(time.Second)
			successJSON[json.RawMessage](t, attestDecision(t, root, now, test.target, "note", lastReason))
			current := evalValue[[]json.RawMessage](t, callInNewProcess(t, root, now, "eval", test.expr))
			if len(earlier) == 0 || len(current) != len(earlier)+2 {
				t.Fatalf("history should keep edits followed by two distinct decisions, got before %s and after %s", earlier, current)
			}
			for i, entry := range current {
				var item struct{ Kind string }
				requireOK(t, json.Unmarshal(entry, &item))
				if item.Kind == "" {
					t.Errorf("history entry %d needs a kind, got %s", i, entry)
				}
				if i < len(earlier) {
					assertEqualJSON(t, entry, earlier[i])
				}
			}
			if !containsExactValue(current[len(earlier)], firstReason) || !containsExactValue(current[len(earlier)+1], lastReason) {
				t.Errorf("history must show the agent and producer decisions in recorded order, got %s", current)
			}
		})
	}
}

func Test_CUE_511_DecisionPreviewShowsReasonHeardEvidenceAndBlockers(t *testing.T) {
	root := policyRecordingProject(t)
	audio := listenAt(t, root, previewTime, decisionTake, "--start", "12", "--end", "35")
	_, heard := attestHeard(t, root, previewTime, audio.Audio.ID, "Heard a short range of the selected recording")
	const reason = "The producer should assess the current scene"
	result, output := preview(t, root, previewTime, stageDecision(decisionScene, "note", reason))
	change := onlyChange(t, output)
	for _, expected := range []string{decisionScene, reason, decisionScript} {
		if !containsExactValue(result.body, expected) && !strings.Contains(string(result.body), expected) {
			t.Errorf("decision preview needs to show %q, got %s", expected, result.body)
		}
	}
	if !containsExactValue(result.body, heard.ID) && (!strings.Contains(string(result.body), "12") || !strings.Contains(string(result.body), "35")) {
		t.Errorf("decision preview must identify the previously heard range, got %s", result.body)
	}
	stored := callInNewProcess(t, root, previewTime, "eval", changeExpr(change.ID))
	successJSON[json.RawMessage](t, stored)
	if !containsExactValue(stored.body, reason) {
		t.Errorf("saved decision preview lost its individual reason, got %s", stored.body)
	}
}

func Test_CUE_520_ReviewedRevisionRejectsNewTargetVersionAndDecisionButAllowsUnrelatedEdits(t *testing.T) {
	for _, test := range []string{"target content", "target decision", "unrelated work"} {
		t.Run(test, func(t *testing.T) {
			root := policyRecordingProject(t)
			base := callScript(t, root, "", previewTime, "", "eval", "project.revision")
			now := previewTime.Add(time.Second)
			switch test {
			case "target content":
				commitIntake(t, root, decisionLineEdit, "Edit the reviewed target")
			case "target decision":
				successJSON[json.RawMessage](t, attestDecision(t, root, now, decisionScript, "note", "Another producer decision on the reviewed target", "--revision", base.Revision))
			case "unrelated work":
				commitIntake(t, root, titleEdit("An unrelated brief edit"), "Edit the brief only")
				successJSON[json.RawMessage](t, attestDecision(t, root, now, "voice:keeper", "note", "An unrelated voice note"))
			}
			before := decisionLedger(t, root, now)
			const reason = "Decision based on the version the producer reviewed"
			result := attestDecision(t, root, now.Add(time.Second), decisionScript, "approve", reason, "--revision", base.Revision)
			if test == "unrelated work" {
				successJSON[json.RawMessage](t, result)
				events := evalAt[[]editorialEvent](t, root, now.Add(time.Second), decisionsExpr)
				if len(events) == 0 || eventVersion(events[len(events)-1]) == "" || !containsExactValue(result.body, eventVersion(events[len(events)-1])) {
					t.Errorf("approval result must name the version it covers, got %s, events %+v", result.body, events)
				}
			} else {
				requireDecisionDiagnostic(t, result, "STALE_DECISION", decisionScript)
				assertEqualJSON(t, decisionLedger(t, root, now), before)
			}
		})
	}
}

func Test_CUE_520_ConcurrentAttestationsOfTheSameReviewedRevisionAreAtomic(t *testing.T) {
	root := policyRecordingProject(t)
	reviewed := callScript(t, root, "", previewTime, "", "eval", "project.revision")
	now := previewTime.Add(time.Second)
	const leftReason, rightReason = "First concurrent producer report", "Second concurrent producer report"
	left, right := concurrentEditorialCommands(t, root, now,
		attestDecisionArgs(decisionScript, "approve", leftReason, "--revision", reviewed.Revision),
		attestDecisionArgs(decisionScript, "revise", rightReason, "--revision", reviewed.Revision))
	if left.status == 0 {
		requireDecisionDiagnostic(t, right, "STALE_DECISION", decisionScript)
	} else {
		successJSON[json.RawMessage](t, right)
		requireDecisionDiagnostic(t, left, "STALE_DECISION", decisionScript)
	}
	ledger := decisionLedger(t, root, now)
	if containsExactValue(ledger, leftReason) != (left.status == 0) || containsExactValue(ledger, rightReason) != (right.status == 0) {
		t.Errorf("decision history should keep only the successful concurrent report, got %s", ledger)
	}
}

func Test_CUE_520_SuggestedAttestationCarriesTheReviewedRevision(t *testing.T) {
	root := policyRecordingProject(t)
	setEditorialPolicy(t, root, "consultative")
	result, staged := preview(t, root, previewTime, decisionLineEdit)
	change := onlyChange(t, staged)
	blocked := applyAt(t, root, previewTime, change.ID, "Try to apply before consulting")
	scriptFailure(t, blocked, "RUN_AUTHORITY_REQUIRED")
	// The producer command may appear in the preview's needs or in the
	// apply diagnostic, as argv or as a displayed command.
	var suggested string
	for _, body := range [][]byte{result.body, blocked.body} {
		if strings.Contains(string(body), "attest") && strings.Contains(string(body), "decision") &&
			strings.Contains(string(body), change.ID) && strings.Contains(string(body), "--revision") &&
			strings.Contains(string(body), result.Revision) {
			suggested = string(body)
		}
	}
	if suggested == "" {
		t.Errorf("producer guidance must suggest attest decision with the preview's change and --revision %s, got %s and %s", result.Revision, result.body, blocked.body)
	}
}

func Test_CUE_517_ConcurrentApplyAndProducerApprovalCannotBothCommit(t *testing.T) {
	root := policyRecordingProject(t)
	reviewed, staged := preview(t, root, previewTime, decisionLineEdit)
	change := onlyChange(t, staged)
	now := previewTime.Add(time.Second)
	const reason = "Producer approves the version before the concurrent edit"
	apply, attest := concurrentEditorialCommands(t, root, now, []string{"apply", change.ID, "--reason", "Commit the proposed edit"},
		attestDecisionArgs(decisionScript, "approve", reason, "--revision", reviewed.Revision))
	if apply.status == 0 {
		receiptOf(t, apply)
		requireDecisionDiagnostic(t, attest, "STALE_DECISION", decisionScript)
	} else {
		successJSON[json.RawMessage](t, attest)
		requireStaleDecisionChange(t, apply, decisionScript)
	}
	ledger := decisionLedger(t, root, now)
	if containsExactValue(ledger, reason) != (attest.status == 0) {
		t.Errorf("decision ledger should reflect only a committed attestation, got %s", ledger)
	}
	line := evalAt[string](t, root, now, authoringScene+`.line("opening").text`)
	if (line == "The lantern stopped moving.") != (apply.status == 0) {
		t.Errorf("line content should reflect only a committed apply, got %q", line)
	}
}
