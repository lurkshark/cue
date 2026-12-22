package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type editorialRemedy struct {
	issueRemedy
	Significant     bool `json:"significant"`
	AdditionalSpend bool `json:"additional_spend"`
}

type issueResolution struct {
	Action      string `json:"action"`
	Actor       string `json:"actor"`
	Reason      string `json:"reason"`
	BasedOn     string `json:"based_on"`
	AudioSHA256 string `json:"audio_sha256"`
	Policy      string `json:"policy"`
}

type editorialIssue struct {
	issueReceipt
	Remedies         []editorialRemedy `json:"remedies"`
	Resolution       *issueResolution  `json:"resolution"`
	PriorResolutions []issueResolution `json:"prior_resolutions"`
}

func Test_CUE_062_RemedyAuthorityDependsOnPolicyAndBothFlags(t *testing.T) {
	for _, tc := range []struct {
		name, policy, action string
		significant, spend   bool
		producerRequired     bool
	}{
		{"delegated local edit", "delegated", "edit", false, false, false},
		{"delegated significant edit without spending", "delegated", "edit", true, false, true},
		{"delegated extra spending without creative change", "delegated", "regenerate", false, true, true},
		{"consultative local edit", "consultative", "edit", false, false, true},
		{"consultative regeneration", "consultative", "regenerate", true, true, true},
		{"consultative acceptance", "consultative", "accept", false, false, true},
		{"autonomous paid retake within brief", "autonomous", "regenerate", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newReviewFixture(t, reviewRate+1)
			if tc.policy != "delegated" {
				f.current, _ = answerInterview(t, f.current, "editorial_policy", tc.policy,
					"--reason", "The producer chose who makes the editorial decisions.")
			}
			call := ledgerReopen(t, f)
			input := bellIssue(f.take)
			if tc.significant && tc.action == "edit" {
				input.Recommendation = "accept"
			}
			filed := fileEditorialIssue(t, f, call, input, tc.action, tc.significant, tc.spend)
			actor, expectedActor := "", "agent"
			if tc.producerRequired {
				before := snapshotTree(t, f.root)
				blocked := call(issueDecisionArgs(filed, tc.action, "agent", "I prefer this remedy.")...)
				assertIssueDecisionRejected(t, blocked)
				assertWorkflowGuidance(t, blocked.body, `(?i)\bproducer\b`)
				assertOpenEditorialIssue(t, f.current, call, filed)
				assertTree(t, f.root, before)
				actor, expectedActor = "producer", "producer"
			}
			const reason = "Preserve the harbor delivery and make the reply clear."
			result := runRecordingCommand(t, append([]string{"--project", f.root},
				issueDecisionArgs(filed, tc.action, actor, reason)...)...)
			chosen := assertIssueResolution(t, f.current, result, filed, tc.action, expectedActor, reason, tc.policy)
			reopened := readEditorialIssue(t, f.current, call("issues", filed.ID))
			if reopened.IssueVersion != chosen.IssueVersion || reopened.Resolution == nil || *reopened.Resolution != *chosen.Resolution {
				t.Fatalf("reopened issue lost the recorded %s choice: %+v", expectedActor, reopened)
			}
			if tc.policy == "autonomous" {
				next := call("next")
				assertLedgerSuccess(t, next, f.current)
				assertWorkflowGuidance(t, next.body, `(?i)\b(spend\w*|purchas\w*|budget|grant\w*|authoriz\w*)\b`)
			}
		})
	}
}

func Test_CUE_063_ChosenRemedyDeterminesNextTask(t *testing.T) {
	for _, tc := range []struct {
		action   string
		patterns []string
	}{
		{"edit", []string{`\b(audition\w*|listen\w*|replay\w*)\b`, `\b(verif\w*|check\w*)\b`}},
		{"regenerate", []string{`\b(revis\w*|new|adjust\w*|chang\w*)\s+(?:the\s+)?direction\b`}},
		{"accept", []string{`\b(re[- ]?check\w*|listen again|replay\w*|re[- ]?audition\w*)\b`}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			f := newReviewFixture(t, reviewRate+1)
			call := ledgerReopen(t, f)
			input := bellIssue(f.take) // The suggested edit must not override a different authorized choice.
			filed := fileEditorialIssue(t, f, call, input, tc.action, false, tc.action == "regenerate")
			const reason = "Keep the dispatcher's phrasing.\r\nPreserve the quiet « Can »."
			command := issueDecisionArgs(filed, tc.action, "producer", reason)
			chosen := assertIssueResolution(t, f.current, runRecordingCommand(t, command...), filed, tc.action, "producer", reason, "delegated")
			after := snapshotTree(t, f.root)
			reopened := readEditorialIssue(t, f.current, call("issues", filed.ID))
			if reopened.IssueVersion != chosen.IssueVersion || reopened.Resolution == nil || *reopened.Resolution != *chosen.Resolution {
				t.Fatalf("reopened issue changed its chosen resolution: %+v", reopened)
			}
			if reopened.AudioSHA256 != filed.AudioSHA256 || reopened.Ref != filed.Ref || reopened.analysisSpan != filed.analysisSpan {
				t.Errorf("selection changed the cited evidence: %+v", reopened.issueInput)
			}
			assertIssueDecisionRejected(t, call(command...))

			next := call("next")
			assertLedgerSuccess(t, next, f.current)
			var step struct {
				Task     string   `json:"task"`
				NextArgs []string `json:"next_args"`
			}
			requireOK(t, json.Unmarshal(next.body, &step))
			if len(step.NextArgs) == 0 || step.NextArgs[0] == "cue" {
				t.Fatalf("expected a resume action for %s, got %s", tc.action, next.body)
			}
			task, err := json.Marshal(step.Task)
			requireOK(t, err)
			for _, pattern := range tc.patterns {
				assertWorkflowGuidance(t, task, "(?i)"+pattern)
			}
			if tc.action == "regenerate" {
				for _, arg := range step.NextArgs {
					if slices.Contains([]string{"gen", "generate", "submit", "--submit"}, arg) {
						t.Errorf("regeneration choice offered submission before revised direction: %q", step.NextArgs)
					}
				}
			}
			assertRecordingReport(t, f.current, "01", call("check", "01"), currentRecording("performance", f.take))
			readApproval(t, f.current, call("status", "01"), f.take.Ref, "pending")
			if got := readReviewObservations(t, f.current, call("history", f.take.Ref)); len(got) != 0 {
				t.Errorf("choosing a remedy reported unheard coverage: %+v", got)
			}
			assertTree(t, f.root, after)
		})
	}
}

func Test_CUE_063_PolicyChangeReopensIssueAndPreservesEarlierRationale(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	call := ledgerReopen(t, f)
	// A report using the original issue intake format remains eligible for a local edit.
	input := bellIssue(f.take)
	path := filepath.Join(t.TempDir(), "legacy issue.json")
	writeIssueInput(t, path, input)
	filed := readEditorialIssue(t, f.current, call("issue", f.take.Scene, path))
	requireOK(t, os.Remove(path))
	const editReason = "Preserve the performance by fading the chime tail."
	edit := assertIssueResolution(t, f.current, call(issueDecisionArgs(filed, "edit", "", editReason)...),
		filed, "edit", "agent", editReason, "delegated")

	const policyReason = "The producer wants to hear each remedy before choosing."
	f.current, _ = answerInterview(t, f.current, "editorial_policy", "consultative", "--reason", policyReason)
	next := call("next")
	assertLedgerSuccess(t, next, f.current)
	assertPolicy(t, next, "consultative", "delegated", policyReason)
	var resume struct {
		NextArgs []string `json:"next_args"`
	}
	requireOK(t, json.Unmarshal(next.body, &resume))
	if !slices.Contains(resume.NextArgs, "issues") || !slices.Contains(resume.NextArgs, filed.ID) {
		t.Fatalf("resume must lead to a fresh decision on %q, got %q", filed.ID, resume.NextArgs)
	}
	reopenedRead := f.reopen(t, resume.NextArgs...)
	reopened := readEditorialIssue(t, f.current, reopenedRead)
	assertPolicy(t, reopenedRead, "consultative", "", "", `(?i)\bproducer\b`)
	if reopened.Resolution != nil || reopened.IssueVersion == edit.IssueVersion || reopened.IssueVersion == filed.IssueVersion ||
		!slices.Equal(reopened.PriorResolutions, []issueResolution{*edit.Resolution}) {
		t.Fatalf("policy change must invalidate the selection and its old version while keeping its rationale: %+v", reopened)
	}
	assertOpenEditorialIssue(t, f.current, call, reopened)
	playTranscriptWindow(t, func(args ...string) commandResult { return f.reopen(t, args...) }, reopened.ListenArgs, f.take, f.pcm)

	before := snapshotTree(t, f.root)
	assertIssueDecisionRejected(t, call(issueDecisionArgs(edit, "accept", "producer", "Using the old policy's version.")...))
	blocked := call(issueDecisionArgs(reopened, "edit", "", "The old policy let me do this.")...)
	assertIssueDecisionRejected(t, blocked)
	assertWorkflowGuidance(t, blocked.body, `(?i)\bproducer\b`)
	assertOpenEditorialIssue(t, f.current, call, reopened)
	assertTree(t, f.root, before)

	const acceptReason = "The producer wants to keep the natural overlap and recheck intelligibility."
	accept := assertIssueResolution(t, f.current, call(issueDecisionArgs(reopened, "accept", "producer", acceptReason)...),
		reopened, "accept", "producer", acceptReason, "consultative")
	after := readEditorialIssue(t, f.current, call("issues", filed.ID))
	if after.Resolution == nil || *after.Resolution != *accept.Resolution ||
		!slices.Equal(after.PriorResolutions, []issueResolution{*edit.Resolution}) {
		t.Fatalf("the new choice must preserve the earlier choice and rationale on reopen: %+v", after)
	}

	// Returning to the same named policy must not revive a superseded choice.
	f.current, _ = answerInterview(t, f.current, "editorial_policy", "autonomous", "--reason", "Allow the director to propose a retake.")
	f.current, _ = answerInterview(t, f.current, "editorial_policy", "consultative", "--reason", "The producer resumes deciding remedies.")
	again := readEditorialIssue(t, f.current, call("issues", filed.ID))
	if again.Resolution != nil || again.IssueVersion == after.IssueVersion ||
		!slices.Equal(again.PriorResolutions, []issueResolution{*edit.Resolution, *accept.Resolution}) {
		t.Fatalf("returning to consultative must still require a fresh decision: %+v", again)
	}
	assertOpenEditorialIssue(t, f.current, call, again)
}

func Test_CUE_063_RejectsUnavailableRemediesAndRequiresVerifiedEvidence(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	call := ledgerReopen(t, f)
	input := bellIssue(f.take)
	input.Remedies = []issueRemedy{input.Remedies[0], input.Remedies[2]}
	delete(input.Tradeoffs, "regenerate")
	filed := fileEditorialIssue(t, f, call, input, "edit", false, false)
	before := snapshotTree(t, f.root)
	for _, tc := range []struct {
		name, version, action, reason string
	}{
		{"unoffered remedy", filed.IssueVersion, "regenerate", "Try another reading."},
		{"project revision instead of issue version", f.current.Revision, "edit", "Preserve the delivery."},
		{"blank reason", filed.IssueVersion, "edit", " \t\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := filed
			request.IssueVersion = tc.version
			assertIssueDecisionRejected(t, call(issueDecisionArgs(request, tc.action, "producer", tc.reason)...))
			assertOpenEditorialIssue(t, f.current, call, filed)
			assertTree(t, f.root, before)
		})
	}

	// Substitute decodable WAV bytes at the retained path, keeping the interval valid.
	asset := storedRecording(t, f.root, f.original)
	mode := before[asset].mode.Perm()
	replace := func(body []byte) {
		t.Helper()
		requireOK(t, os.Chmod(asset, mode|0o200))
		requireOK(t, os.WriteFile(asset, body, mode))
		requireOK(t, os.Chmod(asset, mode))
	}
	damaged := slices.Clone(f.original)
	damaged[len(damaged)-1] ^= 1
	replace(damaged)
	damagedState := snapshotTree(t, f.root)
	const editReason = "Fade the tail after checking the original chime."
	result := call(issueDecisionArgs(filed, "edit", "producer", editReason)...)
	assertIssueRejection(t, result, true, f.take.Ref)
	assertTree(t, f.root, damagedState)
	replace(f.original)
	assertOpenEditorialIssue(t, f.current, call, filed)
	assertTree(t, f.root, before)
	chosen := assertIssueResolution(t, f.current, call(issueDecisionArgs(filed, "edit", "producer", editReason)...),
		filed, "edit", "producer", editReason, "delegated")

	// A new report with different verified audio must get its own decision.
	var replacement recordingView
	f.current, replacement, _ = transcriptTake(t, f.current, "01", "alternate-read", 1250, 3100)
	newEvidence := bellIssue(replacement)
	newEvidence.ID, newEvidence.Evidence = "alternate-overlap", "The chime is clear. The reply starts too early."
	separate := fileEditorialIssue(t, f, call, newEvidence, "edit", false, false)
	wrongBase := separate
	wrongBase.IssueVersion = chosen.IssueVersion
	assertIssueDecisionRejected(t, call(issueDecisionArgs(wrongBase, "accept", "producer", "Using a decision for the other recording.")...))
	assertOpenEditorialIssue(t, f.current, call, separate)
	assertIssueResolution(t, f.current, call(issueDecisionArgs(separate, "accept", "producer", "The alternate reply is intelligible.")...),
		separate, "accept", "producer", "The alternate reply is intelligible.", "delegated")
}

func Test_CUE_063_IssueDecisionHelpBypassesBrokenProject(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	t.Chdir(f.caller)
	before := snapshotTree(t, f.caller)
	help := f.run(t, "help", "decide")
	assertEquivalentWorkflowResults(t, help, f.run(t, "decide", "--help"))
	for _, result := range []commandResult{help, f.run(t, "help")} {
		assertWorkflowGuidance(t, result.body, `\bdecide\s+issue:ID\s+\[?\{?edit\|regenerate\|accept\b.*--revision\b.*--reason\b.*--actor\b`)
	}
	assertTree(t, f.caller, before)
}

func fileEditorialIssue(t *testing.T, f reviewFixture, call func(...string) commandResult, input issueInput, flaggedAction string, significant, spend bool) editorialIssue {
	t.Helper()
	report := struct {
		issueInput
		Remedies []editorialRemedy `json:"remedies"`
	}{issueInput: input}
	for _, remedy := range input.Remedies {
		selected := remedy.Action == flaggedAction
		report.Remedies = append(report.Remedies, editorialRemedy{remedy, selected && significant, selected && spend})
	}
	body, err := json.Marshal(report)
	requireOK(t, err)
	path := filepath.Join(t.TempDir(), "editorial issue.json")
	writeStory(t, path, string(body))
	filed := readEditorialIssue(t, f.current, call("issue", f.take.Scene, path))
	assertImpactSet(t, "remedies with authority flags", filed.Remedies, report.Remedies...)
	if filed.Resolution != nil || filed.AudioSHA256 != input.AudioSHA256 {
		t.Fatalf("filed issue must preserve the evidence while awaiting a choice: %+v", filed)
	}
	requireOK(t, os.Remove(path))
	return filed
}

func readEditorialIssue(t *testing.T, current projectIdentity, result commandResult) editorialIssue {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var issue editorialIssue
	requireOK(t, json.Unmarshal(result.body, &issue))
	if strings.TrimSpace(issue.IssueVersion) == "" {
		t.Fatalf("missing issue version: %s", result.body)
	}
	return issue
}

func issueDecisionArgs(issue editorialIssue, action, actor, reason string) []string {
	args := []string{"decide", "issue:" + issue.ID, action, "--revision", issue.IssueVersion, "--reason", reason}
	if actor != "" {
		args = append(args, "--actor", actor)
	}
	return args
}

func assertIssueResolution(t *testing.T, current projectIdentity, result commandResult, base editorialIssue, action, actor, reason, policy string) editorialIssue {
	t.Helper()
	chosen := readEditorialIssue(t, current, result)
	want := issueResolution{action, actor, reason, base.IssueVersion, base.AudioSHA256, policy}
	if chosen.IssueVersion == base.IssueVersion || chosen.Resolution == nil || *chosen.Resolution != want {
		t.Fatalf("expected a new issue version and a resolution bound to its evidence and policy, want %+v, got %s", want, result.body)
	}
	return chosen
}

func assertOpenEditorialIssue(t *testing.T, current projectIdentity, call func(...string) commandResult, base editorialIssue) {
	t.Helper()
	result := call("next")
	assertLedgerSuccess(t, result, current)
	var view struct {
		OpenIssues []issueReceipt `json:"open_issues"`
	}
	requireOK(t, json.Unmarshal(result.body, &view))
	if !slices.Contains(issueIDs(view.OpenIssues), base.ID) {
		t.Fatalf("expected issue %q to remain in the pending choices, got %s", base.ID, result.body)
	}
	shown := readEditorialIssue(t, current, call("issues", base.ID))
	if shown.Resolution != nil || shown.IssueVersion != base.IssueVersion ||
		!slices.Equal(shown.PriorResolutions, base.PriorResolutions) {
		t.Fatalf("expected the same pending issue and rationale history, got %+v", shown)
	}
}

func assertIssueDecisionRejected(t *testing.T, result commandResult) {
	t.Helper()
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" {
		t.Fatalf("expected an issue decision diagnostic for valid arguments, got %s", result.body)
	}
}
