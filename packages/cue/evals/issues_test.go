package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const issueEvidenceAudio = `project.take("keeper").audio`

func fileIssueCode(id, audio string, start, end int, options string) string {
	return fmt.Sprintf(`scene.add_issue(id=%q, audio=%s, start_ms=%d, end_ms=%d, expected="A soft strike", observed="A sharp strike"%s)`, id, audio, start, end, options)
}

func fileIssue(t *testing.T, root, id, audio string, start, end int, options string) {
	t.Helper()
	commitIntake(t, root, editScene+fileIssueCode(id, audio, start, end, options), "File the listening evidence")
}

func issueExpr(id string) string {
	return fmt.Sprintf(`project.issue(%q)`, id)
}

func issueChoiceCode(id, action, reason string) string {
	return fmt.Sprintf(`%s.choose(%q, reason=%q)`, issueExpr(id), action, reason)
}

func chooseIssue(t *testing.T, root, id, action, reason string) {
	t.Helper()
	commitIntake(t, root, issueChoiceCode(id, action, reason), "Save the agent's remedy choice")
}

func verifyIssueCode(id, outcome string, start, end int, evidence string) string {
	return fmt.Sprintf(`%s.verify(%q, start_ms=%d, end_ms=%d, evidence=%q)`, issueExpr(id), outcome, start, end, evidence)
}

func requireIssueText(t *testing.T, raw json.RawMessage, values ...string) {
	t.Helper()
	for _, value := range values {
		if !containsExactValue(raw, value) {
			t.Errorf("missing %q in %s", value, raw)
		}
	}
}

func requireIssueDiagnostic(t *testing.T, result commandResult, ids ...string) scriptDiagnostic {
	t.Helper()
	failure := scriptFailure(t, result, "")
	detail := failure.Subject + " " + failure.Message + " " + failure.Hint
	for _, id := range ids {
		if !strings.Contains(detail, id) && !containsExactValue(result.body, id) && !containsExactValue(result.body, "issue:"+id) {
			t.Errorf("diagnostic must identify issue %q: %s", id, result.body)
		}
	}
	return failure
}

func Test_CUE_521_IssueKeepsItsExactRetainedRecordingAndIdenticalReports(t *testing.T) {
	root, _ := performanceEditProject(t)
	before := takeStereo(t, root, "keeper")
	alternate, _ := recordingWAV(t, t.TempDir(), "alternate.wav", 2, 48*460, -2500)
	commitRecording(t, root, "07", "performance", "alternate", alternate)
	commitIntake(t, root, editScene+`scene.select_take("performance", project.take("alternate"))`, "Select a different recording")
	const id = "strike"
	code := editScene + fileIssueCode(id, issueEvidenceAudio, 17, 46, "")
	commitIntake(t, root, code, "File the exact evidence from the earlier reading")

	detail := evalAt[json.RawMessage](t, root, previewTime, issueExpr(id))
	requireIssueText(t, detail, "A soft strike", "A sharp strike")
	if !containsIssueRange(detail, 17, 46) {
		t.Errorf("issue must report the saved source range: %s", detail)
	}
	issues := evalAt[[]json.RawMessage](t, root, previewTime, "project.issues")
	if len(issues) != 1 {
		t.Fatalf("expected one saved issue, got %s", issues)
	}
	want := before.PCM[17*96 : 46*96]
	assertSamples(t, scriptEditWAV(t, root, issueExpr(id)+".audio").PCM, want)

	again := passageReports(t, root, editScene+"same = "+fileIssueCode(id, issueEvidenceAudio, 17, 46, "")+"\nreport(same)")
	// The repeated call sees the saved issue and creates no second change.
	if len(again.Changes) != 0 || len(again.Reports) != 1 {
		t.Fatalf("an identical report must return the saved issue without a change: %+v", again)
	}
	assertEqualJSON(t, again.Reports[0], detail)
	scriptFailure(t, runRecordingScript(t, root, "", strings.Replace(code, "A sharp strike", "A long strike", 1)), "")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, issueExpr(id)), detail)
}

func Test_CUE_521_InvalidFieldsRangesAndRemediesNeverSaveAnIssue(t *testing.T) {
	root, _ := performanceEditProject(t)
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	good := editScene + fileIssueCode("strike", issueEvidenceAudio, 17, 46, "")
	for _, test := range []struct{ name, code string }{
		{"blank ID", strings.Replace(good, `"strike"`, `" "`, 1)},
		{"blank expectation", strings.Replace(good, `"A soft strike"`, `" "`, 1)},
		{"blank observation", strings.Replace(good, `"A sharp strike"`, `""`, 1)},
		{"negative start", editScene + fileIssueCode("strike", issueEvidenceAudio, -1, 46, "")},
		{"empty range", editScene + fileIssueCode("strike", issueEvidenceAudio, 46, 46, "")},
		{"past end", editScene + fileIssueCode("strike", issueEvidenceAudio, 460, 501, "")},
		{"unknown remedy", editScene + fileIssueCode("strike", issueEvidenceAudio, 17, 46, `, remedies=["polish"]`)},
		{"unoffered recommendation", editScene + fileIssueCode("strike", issueEvidenceAudio, 17, 46, `, remedies=["edit"], recommend="accept"`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			scriptFailure(t, runRecordingScript(t, root, "", test.code), "")
		})
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.issues"), []byte("[]"))
}

const shiftedIssueRepair = editScene + `
a = scene.edit.audio
scene.set_edit(audio.concat([a.clip(0, 130), a.clip(130, 170).gain(-6), a.clip(170, a.duration_ms)]), issue="strike")
`

func shiftedIssueProject(t *testing.T) string {
	t.Helper()
	root, _ := performanceEditProject(t)
	replacePerformance(t, root, `audio.concat([audio.silence(30), scene.edit.audio])`, "Add a lead-in before filing the evidence")
	fileIssue(t, root, "strike", issueEvidenceAudio, 100, 140, "")
	chooseIssue(t, root, "strike", "edit", "A local gain change preserves the reading")
	return root
}

func Test_CUE_525_VerificationUsesCommittedMixClockAndContainsWholeRepair(t *testing.T) {
	root := shiftedIssueProject(t)
	const evidence = "The repaired strike is softer with the lead-in intact"
	check := verifyIssueCode("strike", "pass", 130, 170, evidence)
	pending := saveRecordingScript(t, root, "", shiftedIssueRepair)
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", check), "strike")
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", shiftedIssueRepair+"\n"+check), "strike")
	// Auditioning an unrelated retained recording cannot establish a repair.
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", `listen(project.take("keeper").audio.clip(100, 140))`+"\n"+check), "strike")
	receiptOf(t, applyAt(t, root, previewTime, pending.ID, "Apply the repair on the shifted clock"))

	after := scriptEditWAV(t, root, placementMix)
	if slices.Equal(after.PCM[130*96:170*96], takeStereo(t, root, "keeper").PCM[100*96:140*96]) {
		t.Fatal("fixture repair must change the passage at 130–170 ms")
	}
	resume := callScript(t, root, "", previewTime, "", "next")
	successJSON[json.RawMessage](t, resume)
	if !containsIssueRange(resume.body, 130, 170) {
		t.Errorf("next must give the changed passage on the mix clock: %s", resume.body)
	}
	for _, span := range [][2]int{{100, 140}, {131, 170}, {130, 169}} {
		requireIssueDiagnostic(t, runRecordingScript(t, root, "", verifyIssueCode("strike", "pass", span[0], span[1], evidence)), "strike")
	}
	commitIntake(t, root, check, "Save the check of the committed mix")
	requireIssueText(t, evalAt[json.RawMessage](t, root, previewTime, issueExpr("strike")), evidence, "pass")
}

func containsIssueRange(raw json.RawMessage, start, end float64) bool {
	var root any
	if json.Unmarshal(raw, &root) != nil {
		return false
	}
	var matches func(any) bool
	matches = func(value any) bool {
		switch item := value.(type) {
		case map[string]any:
			if item["start_ms"] == start && item["end_ms"] == end {
				return true
			}
			for _, child := range item {
				if matches(child) {
					return true
				}
			}
		case []any:
			return slices.ContainsFunc(item, matches)
		}
		return false
	}
	return matches(root)
}

func Test_CUE_526_FailReopensAndPassClosesWithEvidenceWithoutApproval(t *testing.T) {
	root, _ := performanceEditProject(t)
	replacePerformance(t, root, `scene.edit.audio.clip(200, 240)`, "Keep a short edit while considering whether to accept the original")
	fileIssue(t, root, "strike", issueEvidenceAudio, 100, 140, "")
	beforeApprovals := evalAt[json.RawMessage](t, root, previewTime, approvalsExpr)
	chooseIssue(t, root, "strike", "accept", "The earlier reading may work as heard")
	bad := verifyIssueCode("strike", "pass", 0, 40, "This is the short edit and not the cited evidence")
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", bad), "strike")
	const failedEvidence = "The sharp attack still distracts"
	commitIntake(t, root, verifyIssueCode("strike", "fail", 100, 140, failedEvidence), "Reject the result based on the original source clock")
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", verifyIssueCode("strike", "pass", 100, 140, "A choice is required again")), "strike")
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", editScene+fileIssueCode("too-soon", issueEvidenceAudio, 100, 140, `, supersedes="strike"`)), "strike")

	chooseIssue(t, root, "strike", "accept", "The renewed review should judge how it reads in context")
	const passedEvidence = "The attack now reads as an intentional accent"
	commitIntake(t, root, verifyIssueCode("strike", "pass", 100, 140, passedEvidence), "Save a passing check")
	result := evalAt[json.RawMessage](t, root, previewTime, issueExpr("strike"))
	requireIssueText(t, result, passedEvidence, "pass")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, approvalsExpr), beforeApprovals)
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", issueChoiceCode("strike", "edit", "A closed issue cannot choose again")), "strike")

	fileIssue(t, root, "strike-followup", issueEvidenceAudio, 110, 149, `, supersedes="strike"`)
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", editScene+fileIssueCode("second-successor", issueEvidenceAudio, 110, 149, `, supersedes="strike"`)), "strike")
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", editScene+fileIssueCode("premature-grandchild", issueEvidenceAudio, 110, 149, `, supersedes="strike-followup"`)), "strike-followup")
	chooseIssue(t, root, "strike-followup", "accept", "Accept the follow-up with a documented check")
	commitIntake(t, root, verifyIssueCode("strike-followup", "pass", 110, 149, "The follow-up is clear"), "Close the successor")
	fileIssue(t, root, "strike-final", issueEvidenceAudio, 110, 149, `, supersedes="strike-followup"`)
	requireIssueText(t, evalAt[json.RawMessage](t, root, previewTime, issueExpr("strike")), failedEvidence, passedEvidence, "strike-followup")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, approvalsExpr), beforeApprovals)
}

func Test_CUE_522_OpenIssueShowsRemediesAuthorityAndChoiceWithoutChoosing(t *testing.T) {
	root, path := performanceEditProject(t)
	const id = "crackle"
	fileIssue(t, root, id, issueEvidenceAudio, 20, 60, `, remedies={"edit": "Preserve the rhythm", "regenerate": "A new reading costs more", "accept": "Avoid disturbing the continuity"}, recommend="edit"`)
	before := evalAt[json.RawMessage](t, root, previewTime, issueExpr(id))
	requireIssueText(t, before, "edit", "regenerate", "accept", "Preserve the rhythm", "A new reading costs more", "Avoid disturbing the continuity")
	var summary struct {
		Recommendation string
	}
	requireOK(t, json.Unmarshal(before, &summary))
	if summary.Recommendation != "edit" {
		t.Errorf("the issue must recommend edit: %s", before)
	}
	detail := strings.ToLower(string(before))
	for _, expected := range []string{"quality", "continuity", "risk", "cost"} {
		if !strings.Contains(detail, expected) {
			t.Errorf("the report should compare remedies by %s: %s", expected, before)
		}
	}
	next := callScript(t, root, "", previewTime, "", "next")
	successJSON[json.RawMessage](t, next)
	detail = strings.ToLower(string(before) + string(next.body))
	for _, expected := range []string{"agent", "producer", ".choose(", "attest"} {
		if !strings.Contains(detail, expected) {
			t.Errorf("open issue guidance should include %q: %s", expected, detail)
		}
	}

	_ = scriptEditWAV(t, root, issueExpr(id)+".audio")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, issueExpr(id)), before)
	// Reporting and playback leave the delegated local remedy unchosen.
	chooseIssue(t, root, id, "edit", "The explicit choice preserves the original performance")

	// The active open issue comes first, in filing order, even if its ID sorts later.
	fileIssue(t, root, "z-first", issueEvidenceAudio, 110, 140, "")
	fileIssue(t, root, "a-second", issueEvidenceAudio, 210, 240, "")
	requireNextIssue(t, root, "z-first")
	chooseIssue(t, root, "z-first", "edit", "Investigate the first remaining report")
	requireNextIssue(t, root, "a-second")
	chooseIssue(t, root, "a-second", "edit", "Investigate the second remaining report")
	requireNextIssue(t, root, id)

	// Change the exact retained bytes after filing and selecting the remedy.
	original, err := os.ReadFile(path)
	requireOK(t, err)
	damaged := slices.Clone(original)
	damaged[len(damaged)-1] ^= 1
	for _, retained := range findRetainedAudio(t, root, original) {
		requireOK(t, os.WriteFile(retained, damaged, 0o600))
	}
	next = callScript(t, root, "", previewTime, "", "next")
	successJSON[json.RawMessage](t, next)
	detail = strings.ToLower(string(next.body))
	if !strings.Contains(detail, id) || !strings.Contains(detail, "exact") && !strings.Contains(detail, "new report") {
		t.Errorf("resume must identify the issue and ask for the exact bytes or a new report: %s", next.body)
	}
}

func requireNextIssue(t *testing.T, root, id string) {
	t.Helper()
	next := successJSON[struct {
		Task     string
		NextArgs []string `json:"next_args"`
	}](t, callScript(t, root, "", previewTime, "", "next"))
	if !strings.Contains(next.Task+" "+strings.Join(next.NextArgs, " "), id) {
		t.Errorf("next task should concern %q, got %+v", id, next)
	}
}

func Test_CUE_523_RemediesFollowDelegatedConsultativeAndAutonomousAuthority(t *testing.T) {
	root, _ := performanceEditProject(t)
	for _, tc := range []struct {
		mode        string
		action      string
		significant bool
		agent       bool
	}{
		{"delegated", "edit", false, true},
		{"delegated", "accept", false, true},
		{"delegated", "edit", true, false},
		{"delegated", "accept", true, false},
		{"delegated", "regenerate", false, false},
		{"consultative", "edit", false, false},
		{"consultative", "accept", false, false},
		{"consultative", "regenerate", false, false},
		{"autonomous", "edit", true, true},
		{"autonomous", "accept", true, true},
		{"autonomous", "regenerate", false, false},
	} {
		name := tc.mode + "-" + tc.action
		if tc.significant {
			name += "-significant"
		}
		t.Run(name, func(t *testing.T) {
			setEditorialPolicy(t, root, tc.mode)
			options := ""
			if tc.significant {
				options = fmt.Sprintf(`, significant=[%q]`, tc.action)
			}
			fileIssue(t, root, name, issueEvidenceAudio, 20, 65, options)
			const reason = "Compare the performance before acting on this remedy"
			choose := issueChoiceCode(name, tc.action, reason)
			actor := "agent"
			if tc.agent {
				commitIntake(t, root, choose, "Save the permitted agent choice")
			} else {
				requireIssueDiagnostic(t, runRecordingScript(t, root, "", choose), name)
				successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "issue:"+name, tc.action, reason))
				actor = "producer"
			}
			requireIssueText(t, evalAt[json.RawMessage](t, root, previewTime, issueExpr(name)), tc.action, reason, actor)
		})
	}
}

func Test_CUE_524_ChoiceNeedsOfferedRemedyReasonAndCurrentPolicy(t *testing.T) {
	root, _ := performanceEditProject(t)
	const id = "strike"
	fileIssue(t, root, id, issueEvidenceAudio, 20, 65, `, remedies=["edit", "accept"]`)
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", issueChoiceCode(id, "regenerate", "A retake was not offered")), id)
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", issueChoiceCode(id, "edit", " ")), id)
	scriptFailure(t, attestDecision(t, root, previewTime, "issue:"+id, "edit", " "), "")
	const firstReason = "Discard this preview when policy changes"
	pending := saveRecordingScript(t, root, "", issueChoiceCode(id, "edit", firstReason))
	setEditorialPolicy(t, root, "autonomous")
	requireIssueDiagnostic(t, applyAt(t, root, previewTime.Add(time.Second), pending.ID, "Try the pre-policy remedy"), id)

	const oldReason = "Prefer a reversible repair under the current policy"
	chooseIssue(t, root, id, "edit", oldReason)
	setEditorialPolicy(t, root, "consultative")
	setEditorialPolicy(t, root, "autonomous")
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", verifyIssueCode(id, "pass", 20, 65, "The previous choice does not revive")), id)
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", editScene+`scene.set_edit(scene.edit.audio.gain(-3), issue="strike")`), id)
	const newReason = "The updated policy still allows accepting this performance"
	chooseIssue(t, root, id, "accept", newReason)
	requireIssueText(t, evalAt[json.RawMessage](t, root, previewTime, issueExpr(id)), oldReason, newReason)

	// Failing the check adds evidence and makes an earlier reviewed revision stale.
	reviewed := callScript(t, root, "", previewTime, "", "eval", "project.revision").Revision
	commitIntake(t, root, verifyIssueCode(id, "fail", 20, 65, "New evidence shows that the strike still intrudes"), "Record the failed check")
	scriptFailure(t, attestDecision(t, root, previewTime, "issue:"+id, "accept", "Choose from the superseded review", "--revision", reviewed), "STALE_DECISION")
	chooseIssue(t, root, id, "edit", "The new evidence calls for a repair")
}

func Test_CUE_524_ChoosingRegenerateDoesNotOrderOrInstallAnything(t *testing.T) {
	root, _ := performanceEditProject(t)
	fileIssue(t, root, "strike", issueEvidenceAudio, 20, 65, "")
	before := evalAt[json.RawMessage](t, root, previewTime, "project.takes")
	original := takeStereo(t, root, "keeper")
	result := attestDecision(t, root, previewTime, "issue:strike", "regenerate", "Compare a fresh reading before making any purchase")
	successJSON[json.RawMessage](t, result)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.takes"), before)
	assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, original.PCM)
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", verifyIssueCode("strike", "pass", 20, 65, "There is no replacement yet")), "strike")
}

func Test_CUE_530_ChoiceMustBeCommittedBeforeTheChangeThatCarriesItOut(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 3000, 1100)
	fileIssue(t, root, "strike", issueEvidenceAudio, 30, 60, "")
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	choice := issueChoiceCode("strike", "edit", "Lower the strike without generating new audio")
	edit := editScene + `scene.add_envelope(id="repair", start_ms=30, end_ms=60, gain_db=-3, issue="strike")`
	failed := runRecordingScript(t, root, "", choice+"\n"+edit)
	failure := requireIssueDiagnostic(t, failed, "strike")
	detail := strings.ToLower(failure.Message + " " + failure.Hint)
	if !strings.Contains(detail, "apply") || !strings.Contains(detail, "choice") && !strings.Contains(detail, "remedy") {
		t.Errorf("the failure must say to apply the choice first: %s", failed.body)
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
	commitIntake(t, root, choice, "Apply the remedy before carrying it out")
	commitIntake(t, root, edit, "Carry out the saved local remedy")
}
