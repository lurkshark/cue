package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
)

type issueVerification struct {
	Ref         string `json:"ref"`
	AudioSHA256 string `json:"audio_sha256"`
	Stage       string `json:"stage"`
	analysisSpan
	Actor    string `json:"actor"`
	Outcome  string `json:"outcome"`
	Evidence string `json:"evidence"`
}

func Test_CUE_064_AcceptanceRequiresCurrentChoiceAndExactRetainedAudio(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	call := ledgerReopen(t, f)

	// The first take stays selected. Cite an alternate with the same bytes to
	// catch verification that silently uses the selection or compares only hashes.
	path := filepath.Join(t.TempDir(), "identical audio.wav")
	requireOK(t, os.WriteFile(path, f.original, 0o644))
	var cited recordingView
	f.current, cited = importRecording(t, f.current, path, "01", "performance", "cited-alternate")
	filed := fileVerificationIssue(t, f, call, bellIssue(cited), "")
	const evidence = "The next word makes the reply clear in context."
	span := analysisSpan{StartMS: 913, EndMS: cited.DurationMS}
	before := snapshotTree(t, f.root)
	assertLedgerRejection(t, call(verifyIssueArgs(filed, "pass", cited.Ref, span, evidence)...))
	assertOpenEditorialIssue(t, f.current, call, filed)
	assertTree(t, f.root, before)

	chosen := chooseVerificationRemedy(t, f, call, filed, "accept", "Keep the natural overlap.")
	page := readReviewPage(t, f.current, cited, call("review", cited.Ref))
	saved := call("issues", filed.ID)
	before = snapshotTree(t, f.root)
	for _, tc := range []struct {
		name, version, ref, evidence, code string
		span                               analysisSpan
	}{
		{"version before selection", filed.IssueVersion, cited.Ref, evidence, "STALE_ISSUE_VERSION", span},
		{"blank evidence", chosen.IssueVersion, cited.Ref, " \t\r\n", "", span},
		{"different take with identical bytes", chosen.IssueVersion, f.take.Ref, evidence, "", span},
		{"playback handle for the cited original", chosen.IssueVersion, page.ListenArgs[1], evidence, "", span},
		{"caller file with identical bytes", chosen.IssueVersion, path, evidence, "", span},
		{"negative start", chosen.IssueVersion, cited.Ref, evidence, "", analysisSpan{-1, span.EndMS}},
		{"empty window", chosen.IssueVersion, cited.Ref, evidence, "", analysisSpan{span.StartMS, span.StartMS}},
		{"reversed window", chosen.IssueVersion, cited.Ref, evidence, "", analysisSpan{span.EndMS, span.StartMS}},
		{"past EOF", chosen.IssueVersion, cited.Ref, evidence, "", analysisSpan{span.StartMS, span.EndMS + 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := chosen
			request.IssueVersion = tc.version
			result := call(verifyIssueArgs(request, "pass", tc.ref, tc.span, tc.evidence)...)
			assertLedgerRejection(t, result)
			if tc.code != "" {
				if result.Error.Code != tc.code {
					t.Errorf("want %s, got %s", tc.code, result.body)
				}
				assertSceneErrorSubject(t, result, "issue:"+filed.ID)
			}
			assertEquivalentWorkflowResults(t, saved, call("issues", filed.ID))
			assertTree(t, f.root, before)
		})
	}

	asset := storedRecording(t, f.root, f.original)
	mode := before[asset].mode.Perm()
	damaged := slices.Clone(f.original)
	damaged[len(damaged)-1] ^= 1
	requireOK(t, os.Chmod(asset, mode|0o200))
	requireOK(t, os.WriteFile(asset, damaged, mode))
	requireOK(t, os.Chmod(asset, mode))
	damagedTree := snapshotTree(t, f.root)
	for _, outcome := range []string{"pass", "fail"} {
		assertIssueRejection(t, call(verifyIssueArgs(chosen, outcome, cited.Ref, span, evidence)...), true, cited.Ref)
		assertTree(t, f.root, damagedTree)
	}
	requireOK(t, os.Chmod(asset, mode|0o200))
	requireOK(t, os.WriteFile(asset, f.original, mode))
	requireOK(t, os.Chmod(asset, mode))
	assertTree(t, f.root, before)
	assertEquivalentWorkflowResults(t, saved, call("issues", filed.ID))

	assertLedgerSuccess(t, call(verifyIssueArgs(chosen, "pass", cited.Ref, span, evidence)...), f.current)
	assertRecordingReport(t, f.current, "01", call("check", "01"), currentRecording("performance", f.take))
}

func Test_CUE_064_UnavailableRepairsAndReplacementsCannotBeVerified(t *testing.T) {
	for _, tc := range []struct{ remedy, missing string }{
		{"edit", "edit:uncommitted"},
		{"regenerate", "take:unrecorded"},
	} {
		t.Run(tc.remedy, func(t *testing.T) {
			f := newReviewFixture(t, reviewRate+1)
			call := ledgerReopen(t, f)
			filed := fileVerificationIssue(t, f, call, bellIssue(f.take), "")
			chosen := chooseVerificationRemedy(t, f, call, filed, tc.remedy, "Try another way to make the first word clear.")
			saved := call("issues", filed.ID)
			before := snapshotTree(t, f.root)
			for _, ref := range []string{tc.missing, f.take.Ref} {
				for _, outcome := range []string{"pass", "fail"} {
					result := call(verifyIssueArgs(chosen, outcome, ref, filed.analysisSpan, "Checked the attempted remedy.")...)
					assertLedgerRejection(t, result)
					assertEquivalentWorkflowResults(t, saved, call("issues", filed.ID))
					assertTree(t, f.root, before)
				}
			}
		})
	}
}

func Test_CUE_064_VerifyHelpBypassesBrokenProject(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	t.Chdir(f.caller)
	before := snapshotTree(t, f.caller)
	topic := f.run(t, "help", "verify")
	assertEquivalentWorkflowResults(t, topic, f.run(t, "verify", "--help"))
	for _, result := range []commandResult{topic, f.run(t, "help")} {
		assertWorkflowGuidance(t, result.body, `\bverify\s+<?ISSUE>?\s+<?VERSION>?\s+[\[{]?pass\|fail\b.*\bREF\b.*\bSTART_MS\b.*\bEND_MS\b.*--evidence\s+<?TEXT\b`)
	}
	assertWorkflowGuidance(t, f.run(t, "help", "history").body, `\bhistory\s+<?issue:ID\b`)
	assertTree(t, f.caller, before)
}

func Test_CUE_065_FailedVerificationReopensTheChoiceAndPassClosesIt(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	call := ledgerReopen(t, f)
	baseline := readApproval(t, f.current, call("status", "01"), f.take.Ref, "pending")
	normalNext := readInterview(t, call("next"))
	filed := fileVerificationIssue(t, f, call, bellIssue(f.take), "")
	first := chooseVerificationRemedy(t, f, call, filed, "accept", "Check if the sentence is understandable in the original.")
	fail := verificationEvidence(f.take, analysisSpan{891, 970}, "fail", "The consonant is still masked.\r\nThe next word is clear.")
	assertLedgerSuccess(t, call(verifyIssueArgs(first, fail.Outcome, fail.Ref, fail.analysisSpan, fail.Evidence)...), f.current)

	read := call("issues", filed.ID)
	reopened := readEditorialIssue(t, f.current, read)
	if reopened.IssueVersion == first.IssueVersion || reopened.Resolution != nil {
		t.Fatalf("a failed check must reopen the remedy choice at a fresh version, got %s", read.body)
	}
	assertOpenEditorialIssue(t, f.current, call, reopened)
	assertIssueHandoff(t, f, call)
	assertLedgerRejection(t, call(verifyIssueArgs(first, "pass", fail.Ref, fail.analysisSpan, "Retrying a stale version.")...))
	readApproval(t, f.current, call("status", "01"), f.take.Ref, "pending")
	assertDecisions(t, f.current, call("history"))

	second := chooseVerificationRemedy(t, f, call, reopened, "accept", "Recheck the chime and listen through the entire reply.")
	pass := verificationEvidence(f.take, analysisSpan{853, f.take.DurationMS}, "pass", "Listened through the reply. « Can » is understood in context.")
	closed := verifyIssuePass(t, f, call, second, pass)
	next := assertIssueHandoff(t, f, call, issueOutcome{filed.ID, pass})
	if len(next.OpenIssues) != 0 || !slices.Equal(next.NextArgs, normalNext.NextArgs) {
		t.Errorf("passing must close the remedy task and resume production, got open issues %+v and next_args %q", next.OpenIssues, next.NextArgs)
	}
	assertLedgerRejection(t, call(issueDecisionArgs(closed, "edit", "", "Trying to change a closed issue.")...))
	history := readVerificationHistory(t, f, call, filed.ID)
	want := []issueHistoryEvent{
		{Action: "file"},
		{Action: "decide", Resolution: first.Resolution},
		{Action: "verify", Verification: &fail},
		{Action: "decide", Resolution: second.Resolution},
		{Action: "verify", Verification: &pass},
	}
	if !reflect.DeepEqual(history, want) {
		t.Errorf("issue history must retain the report, both choices, and both verification events in order, got %s", call("history", "issue:"+filed.ID).body)
	}
	assertDecisions(t, f.current, call("history"))
	if got := readApproval(t, f.current, call("status", "01"), f.take.Ref, "pending"); !reflect.DeepEqual(got, baseline) {
		t.Errorf("verification changed the take's approval token or blockers from %+v to %+v", baseline, got)
	}
}

func Test_CUE_065_SupersedingIssueUpdatesHandoffAndPreservesEarlierHistory(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	var reread recordingView
	f.current, reread, _ = transcriptTake(t, f.current, "01", "consistent-vowel", 1150, 4000)
	call := ledgerReopen(t, f)
	original := pronunciationIssue(f.take)
	original.ID = "harbor-exception"
	followUp := pronunciationIssue(reread)
	followUp.ID = "harbor-consistency"
	followUp.Observed = "The speaker now uses the agreed vowel, with a faint breath before the word."
	followUp.Evidence = "The vowel matches the other actor's reading despite the breath."

	first := fileVerificationIssue(t, f, call, original, "")
	before := snapshotTree(t, f.root)
	assertLedgerRejection(t, call("issue", f.take.Scene, verificationIssueFile(t, followUp, first.ID)))
	assertTree(t, f.root, before)
	first = chooseVerificationRemedy(t, f, call, first, "accept", "Allow the dispatcher to keep the regional vowel for this version.")
	oldPass := verificationEvidence(f.take, original.analysisSpan, "pass", "The different vowel is audible and works as the agreed exception.")
	verifyIssuePass(t, f, call, first, oldPass)
	oldHistory := readVerificationHistory(t, f, call, first.ID)

	independent := fileVerificationIssue(t, f, call, bellIssue(f.take), "")
	independent = chooseVerificationRemedy(t, f, call, independent, "accept", "Keep the natural chime overlap.")
	chime := verificationEvidence(f.take, independent.analysisSpan, "pass", "The reply stays clear under the chime.")
	verifyIssuePass(t, f, call, independent, chime)
	assertIssueHandoff(t, f, call, issueOutcome{first.ID, oldPass}, issueOutcome{independent.ID, chime})

	second := fileVerificationIssue(t, f, call, followUp, first.ID)
	linked := call("issues", second.ID)
	var relation struct {
		Supersedes string `json:"supersedes"`
	}
	assertLedgerSuccess(t, linked, f.current)
	requireOK(t, json.Unmarshal(linked.body, &relation))
	if relation.Supersedes != first.ID {
		t.Errorf("new report lost its link to %q, got %s", first.ID, linked.body)
	}
	assertIssueHandoff(t, f, call, issueOutcome{independent.ID, chime})
	second = chooseVerificationRemedy(t, f, call, second, "accept", "Keep the consistent vowel after listening to the breath.")
	newPass := verificationEvidence(reread, followUp.analysisSpan, "pass", "Both actors now use the agreed vowel. The breath is quiet.")
	verifyIssuePass(t, f, call, second, newPass)
	assertIssueHandoff(t, f, call, issueOutcome{second.ID, newPass}, issueOutcome{independent.ID, chime})
	history := readVerificationHistory(t, f, call, first.ID)
	want := append(slices.Clone(oldHistory), issueHistoryEvent{Action: "supersede", SupersededBy: second.ID})
	if !reflect.DeepEqual(history, want) || len(oldHistory) != 3 || oldHistory[2].Verification == nil ||
		*oldHistory[2].Verification != oldPass {
		t.Errorf("supersession must append the link and preserve the original exception and evidence, got %s", call("history", "issue:"+first.ID).body)
	}
	assertDecisions(t, f.current, call("history"))
	readApproval(t, f.current, call("status"), reread.Ref, "pending")
}

func pronunciationIssue(take recordingView) issueInput {
	return issueInput{
		ID: "harbor-vowel", Ref: take.Ref, AudioSHA256: take.Digest, Stage: "raw",
		analysisSpan: analysisSpan{StartMS: 713, EndMS: take.DurationMS},
		Expected:     "Both actors use the same vowel in harbor.",
		Observed:     "The dispatcher uses a regional vowel.",
		Evidence:     "The first vowel in harbor sounds different from the other actor's reading.",
		Remedies: []issueRemedy{
			{"regenerate", "Record the word with revised pronunciation direction."},
			{"accept", "Keep the performance if the pronunciation works in context."},
		},
		Recommendation: "accept",
		Tradeoffs: map[string]issueTradeoff{
			"regenerate": {"Can match the vowel", "May change the pause", "May lose the quieter delivery", "Requires another performance"},
			"accept":     {"Preserves the spoken reading", "Keeps the recorded pause", "Keeps the stronger delivery", "Requires a listening recheck"},
		},
	}
}

func verificationIssueFile(t *testing.T, input issueInput, supersedes string) string {
	t.Helper()
	body, err := json.Marshal(struct {
		issueInput
		Supersedes string `json:"supersedes,omitempty"`
	}{input, supersedes})
	requireOK(t, err)
	path := filepath.Join(t.TempDir(), "issue.json")
	writeStory(t, path, string(body))
	return path
}

func fileVerificationIssue(t *testing.T, f reviewFixture, call func(...string) commandResult, input issueInput, supersedes string) editorialIssue {
	t.Helper()
	return readEditorialIssue(t, f.current, call("issue", f.take.Scene, verificationIssueFile(t, input, supersedes)))
}

func chooseVerificationRemedy(t *testing.T, f reviewFixture, call func(...string) commandResult, filed editorialIssue, action, reason string) editorialIssue {
	t.Helper()
	return assertIssueResolution(t, f.current, call(issueDecisionArgs(filed, action, "", reason)...),
		filed, action, "agent", reason, "delegated")
}

func verifyIssueArgs(issue editorialIssue, outcome, ref string, span analysisSpan, evidence string) []string {
	return []string{"verify", issue.ID, issue.IssueVersion, outcome, ref, strconv.Itoa(span.StartMS), strconv.Itoa(span.EndMS), "--evidence", evidence}
}

func verificationEvidence(take recordingView, span analysisSpan, outcome, evidence string) issueVerification {
	return issueVerification{
		Ref: take.Ref, AudioSHA256: take.Digest, Stage: "raw", analysisSpan: span,
		Actor: "agent", Outcome: outcome, Evidence: evidence,
	}
}

func verifyIssuePass(t *testing.T, f reviewFixture, call func(...string) commandResult, chosen editorialIssue, want issueVerification) editorialIssue {
	t.Helper()
	assertLedgerSuccess(t, call(verifyIssueArgs(chosen, want.Outcome, want.Ref, want.analysisSpan, want.Evidence)...), f.current)
	result := call("issues", chosen.ID)
	shown := readEditorialIssue(t, f.current, result)
	var detail struct {
		Verification *issueVerification `json:"verification"`
	}
	requireOK(t, json.Unmarshal(result.body, &detail))
	if shown.IssueVersion == chosen.IssueVersion || detail.Verification == nil || *detail.Verification != want {
		t.Fatalf("issue detail must show the current version and exact passing verification, got %s", result.body)
	}
	assertReviewUnapproved(t, result)
	return shown
}

type issueHistoryEvent struct {
	Action       string             `json:"action"`
	Resolution   *issueResolution   `json:"resolution"`
	Verification *issueVerification `json:"verification"`
	SupersededBy string             `json:"superseded_by"`
}

func readVerificationHistory(t *testing.T, f reviewFixture, call func(...string) commandResult, id string) []issueHistoryEvent {
	t.Helper()
	ref := "issue:" + id
	result := call("history", ref)
	assertLedgerSuccess(t, result, f.current)
	var receipt struct {
		Ref     string              `json:"ref"`
		History []issueHistoryEvent `json:"history"`
	}
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if receipt.Ref != ref || len(receipt.History) == 0 {
		t.Fatalf("expected the event history of %s, got %s", ref, result.body)
	}
	return receipt.History
}

type issueOutcome struct {
	ID           string            `json:"id"`
	Verification issueVerification `json:"verification"`
}

type issueHandoff struct {
	OpenIssues    []issueReceipt `json:"open_issues"`
	NextArgs      []string       `json:"next_args"`
	IssueOutcomes []issueOutcome `json:"issue_outcomes"`
}

func assertIssueHandoff(t *testing.T, f reviewFixture, call func(...string) commandResult, want ...issueOutcome) issueHandoff {
	t.Helper()
	result := call("next")
	assertLedgerSuccess(t, result, f.current)
	var view issueHandoff
	requireOK(t, json.Unmarshal(result.body, &view))
	// The handoff can omit the evidence text available in issue detail and history.
	got := slices.Clone(view.IssueOutcomes)
	for i := range got {
		got[i].Verification.Evidence = ""
	}
	for i := range want {
		want[i].Verification.Evidence = ""
	}
	assertImpactSet(t, "current outcomes in the handoff", got, want...)
	return view
}
