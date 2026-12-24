package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

type issueRemedy struct {
	Action    string `json:"action"`
	Rationale string `json:"rationale"`
}

type issueTradeoff struct {
	Quality         string `json:"quality"`
	Continuity      string `json:"continuity"`
	PerformanceRisk string `json:"performance_risk"`
	Cost            string `json:"cost"`
}

type issueInput struct {
	ID          string `json:"id"`
	Ref         string `json:"ref"`
	AudioSHA256 string `json:"audio_sha256"`
	Stage       string `json:"stage"`
	analysisSpan
	Expected       string                   `json:"expected"`
	Observed       string                   `json:"observed"`
	Evidence       string                   `json:"evidence"`
	Remedies       []issueRemedy            `json:"remedies"`
	Recommendation string                   `json:"recommendation"`
	Tradeoffs      map[string]issueTradeoff `json:"tradeoffs"`
}

type issueReceipt struct {
	issueInput
	Scene        string   `json:"scene"`
	IssueVersion string   `json:"issue_version"`
	ListenArgs   []string `json:"listen_args"`
}

func Test_CUE_060_IssueRetainsExactPlayableEvidenceAfterReopen(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	call := ledgerReopen(t, f)
	before := readIssueList(t, f.current, call("issues"))
	assertImpactSet(t, "initial issues", issueIDs(before))

	// The caller's file must win even though project discovery is overridden.
	const name = "bell issue.json"
	writeStory(t, filepath.Join(f.root, name), "{invalid competing issue")
	path := filepath.Join(f.caller, name)
	input := bellIssue(f.take)
	writeIssueInput(t, path, input)
	first := readIssue(t, f.current, call("issue", "01", name))
	assertIssueRecord(t, first, input, f.take.Scene)
	requireOK(t, os.Remove(path))
	assertDecisions(t, f.current, call("history"))

	// This second defect deliberately cites an alternate instead of the raw selection.
	alternate := filepath.Join(t.TempDir(), "alternate.wav")
	alternatePCM := slices.Repeat([]int16{-2400, -4900, 1500, 6100}, reviewRate/4)
	requireOK(t, os.WriteFile(alternate, pcm16WAV(reviewRate, 1, alternatePCM), 0o644))
	var alternateTake recordingView
	f.current, alternateTake = importRecording(t, f.current, alternate, "01", "performance", "spare-read")
	requireOK(t, os.Remove(alternate))
	secondInput := bellIssue(alternateTake)
	secondInput.ID, secondInput.Recommendation = "spare-gap", "accept"
	secondInput.Remedies = secondInput.Remedies[1:]
	delete(secondInput.Tradeoffs, "edit")
	secondInput.StartMS, secondInput.EndMS = 0, 107
	writeIssueInput(t, path, secondInput)
	second := readIssue(t, f.current, call("issue", "01", path))
	assertIssueRecord(t, second, secondInput, f.take.Scene)
	requireOK(t, os.Remove(path))

	// Reopening well after a review handle would expire must still lead to the retained audio.
	later := func(args ...string) commandResult {
		return f.offline.reopen(t, f.caller, f.offline.now.Add(2*time.Hour), args...)
	}
	reopen := func(args ...string) commandResult {
		return later(append([]string{"--project", f.root}, args...)...)
	}
	assertImpactSet(t, "reopened issues", issueIDs(readIssueList(t, f.current, reopen("issues"))), first.ID, second.ID)
	for _, tc := range []struct {
		saved issueReceipt
		take  recordingView
		pcm   []int16
	}{
		{first, f.take, f.pcm},
		{second, alternateTake, alternatePCM},
	} {
		shown := readIssue(t, f.current, reopen("issues", tc.saved.ID))
		assertIssueRecord(t, shown, tc.saved.issueInput, f.take.Scene)
		if shown.IssueVersion != tc.saved.IssueVersion {
			t.Errorf("issue %s version changed on reopen", shown.ID)
		}
		heard := playTranscriptWindow(t, later, shown.ListenArgs, tc.take, tc.pcm)
		if heard.StartFrame != analysisFrame(shown.StartMS, reviewRate) ||
			heard.EndFrame != min(tc.take.Frames, analysisFrame(shown.EndMS, reviewRate)) {
			t.Errorf("issue %s playback must use its exact reported interval, got [%d, %d)", shown.ID, heard.StartFrame, heard.EndFrame)
		}
	}
	assertRecordingReport(t, f.current, "01", reopen("check", "01"), currentRecording("performance", f.take))
}

func Test_CUE_060_InvalidIssueReportsLeaveExistingIssuesIntact(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	source := showBookScene(t, f.current, f.take.Scene).Source
	f.current = writeBookScene(t, f.current, "closing", readyScene(source))
	otherPath := filepath.Join(t.TempDir(), "same audio.wav")
	requireOK(t, os.WriteFile(otherPath, f.original, 0o644))
	var otherScene recordingView
	f.current, otherScene = importRecording(t, f.current, otherPath, "closing", "performance", "closing-read")
	call := ledgerReopen(t, f)
	path := filepath.Join(t.TempDir(), "issue.json")
	valid := bellIssue(f.take)
	writeIssueInput(t, path, valid)
	saved := readIssue(t, f.current, call("issue", "01", path))
	before := snapshotTree(t, f.root)

	for _, tc := range []struct {
		name       string
		change     func(*issueInput)
		staleAudio bool
	}{
		{"blank evidence", func(i *issueInput) { i.Evidence = " \r\n\t" }, false},
		{"blank expectation", func(i *issueInput) { i.Expected = "" }, false},
		{"blank observation", func(i *issueInput) { i.Observed = " " }, false},
		{"missing remedy rationale", func(i *issueInput) { i.Remedies[0].Rationale = "" }, false},
		{"single choice", func(i *issueInput) {
			i.Remedies = i.Remedies[:1]
			delete(i.Tradeoffs, "regenerate")
			delete(i.Tradeoffs, "accept")
		}, false},
		{"recommendation absent from choices", func(i *issueInput) { i.Remedies = i.Remedies[1:]; delete(i.Tradeoffs, "edit") }, false},
		{"unsupported remedy", func(i *issueInput) {
			i.Remedies[1].Action = "publish"
			i.Tradeoffs["publish"] = i.Tradeoffs["regenerate"]
			delete(i.Tradeoffs, "regenerate")
		}, false},
		{"wrong digest", func(i *issueInput) { i.AudioSHA256 = strings.Repeat("0", 64) }, true},
		{"another scene with identical audio", func(i *issueInput) { i.Ref = otherScene.Ref }, false},
		{"wrong stage", func(i *issueInput) { i.Stage = "edited" }, false},
		{"negative start", func(i *issueInput) { i.StartMS = -1 }, false},
		{"empty interval", func(i *issueInput) { i.StartMS = i.EndMS }, false},
		{"reversed interval", func(i *issueInput) { i.StartMS = i.EndMS + 1 }, false},
		{"past EOF", func(i *issueInput) { i.EndMS++ }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := bellIssue(f.take)
			input.ID = "candidate"
			tc.change(&input)
			writeIssueInput(t, path, input)
			result := call("issue", "01", path)
			assertIssueRejection(t, result, tc.staleAudio, f.take.Ref)
			assertTree(t, f.root, before)
		})
	}

	// Keep the retained path and duration the same while changing its bytes.
	asset := storedRecording(t, f.root, f.original)
	mode := before[asset].mode.Perm()
	damaged := slices.Clone(f.original)
	damaged[len(damaged)-1] ^= 1
	replace := func(body []byte) {
		t.Helper()
		requireOK(t, os.Chmod(asset, mode|0o200))
		requireOK(t, os.WriteFile(asset, body, mode))
		requireOK(t, os.Chmod(asset, mode))
	}
	replace(damaged)
	retry := bellIssue(f.take)
	retry.ID = "damaged-source"
	writeIssueInput(t, path, retry)
	damagedTree := snapshotTree(t, f.root)
	assertIssueRejection(t, call("issue", "01", path), true, f.take.Ref)
	assertTree(t, f.root, damagedTree)
	replace(f.original)
	assertTree(t, f.root, before)
	assertImpactSet(t, "issues after rejections", issueIDs(readIssueList(t, f.current, call("issues"))), valid.ID)
	reopened := readIssue(t, f.current, call("issues", valid.ID))
	assertIssueRecord(t, reopened, valid, f.take.Scene)
	if reopened.IssueVersion != saved.IssueVersion {
		t.Error("a rejected report changed the saved issue version")
	}
}

func Test_CUE_060_IssueHelpBypassesBrokenProject(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	t.Chdir(f.caller)
	before := snapshotTree(t, f.caller)
	for _, tc := range []struct{ topic, shape string }{
		{"issue", `\bissue\s+<?SCENE>?\s+<?FILE\b`},
		{"issues", `\bissues\s+\[<?ID\b`},
	} {
		t.Run(tc.topic, func(t *testing.T) {
			help := f.run(t, "help", tc.topic)
			if help.status != 0 {
				t.Fatalf("expected help for %s inside a broken project, got %s", tc.topic, help.body)
			}
			assertEquivalentWorkflowResults(t, help, f.run(t, tc.topic, "--help"))
			assertWorkflowGuidance(t, help.body, tc.shape)
			assertWorkflowGuidance(t, f.run(t, "help").body, tc.shape)
		})
	}
	assertTree(t, f.caller, before)
}

type issueReportAction struct {
	Scene         string   `json:"scene"`
	Ref           string   `json:"ref"`
	AudioSHA256   string   `json:"audio_sha256"`
	Stage         string   `json:"stage"`
	IssueArgs     []string `json:"issue_args"`
	MissingInputs []string `json:"missing_inputs"`
}

func Test_CUE_061_FirstListenAndReviewOfferIssueIntake(t *testing.T) {
	for _, command := range [][]string{{"listen"}, {"review"}, {"review", "--diff"}} {
		t.Run(strings.Join(command, " "), func(t *testing.T) {
			f := newReviewFixture(t, reviewRate+1)
			call := ledgerReopen(t, f)
			response := call(append([]string{command[0], f.take.Ref}, command[1:]...)...)
			assertLedgerSuccess(t, response, f.current)
			report := readIssueReportAction(t, response, f.take.Scene)
			if report.Ref != f.take.Ref || report.AudioSHA256 != f.take.Digest || report.Stage != "raw" {
				t.Errorf("issue action identified %q at %q (%s), want raw %s at %s",
					report.Ref, report.AudioSHA256, report.Stage, f.take.Ref, f.take.Digest)
			}
			assertImpactSet(t, "issues before the listener files a report", issueIDs(readIssueList(t, f.current, call("issues"))))
			path := filepath.Join(t.TempDir(), "listener report.json")
			input := bellIssue(f.take)
			input.Ref, input.AudioSHA256, input.Stage = report.Ref, report.AudioSHA256, report.Stage
			writeIssueInput(t, path, input)
			args := fillWorkflowArgs(t, report.IssueArgs, path)
			filed := readIssue(t, f.current, f.reopen(t, args...))
			assertIssueRecord(t, filed, input, f.take.Scene)
		})
	}
}

func Test_CUE_061_ReviewWithNoAudioRequestsListenerInput(t *testing.T) {
	f := newTimingFixture(t)
	result := f.call(t, "review", timingScene, "--timing", timingSound, timingLine)
	assertLedgerSuccess(t, result, f.current)
	report := readIssueReportAction(t, result, "scene:"+timingScene)
	if report.Ref != "" || report.AudioSHA256 != "" {
		t.Errorf("review without a recording supplied an audio identity: %+v", report)
	}
	for _, key := range []string{"ref", "audio_sha256"} {
		if !slices.Contains(report.MissingInputs, key) {
			t.Errorf("review without a recording should identify %s as missing", key)
		}
	}
}

func Test_CUE_061_NextLeadsWithOpenIssueAndKeepsPlannedWork(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	source := showBookScene(t, f.current, f.take.Scene).Source
	f.current = writeBookScene(t, f.current, "closing", readyScene(source))
	call := ledgerReopen(t, f)
	input := bellIssue(f.take)
	path := filepath.Join(t.TempDir(), "issue.json")
	writeIssueInput(t, path, input)
	assertRecordingReport(t, f.current, "01", call("check", "01"), currentRecording("performance", f.take))
	type productionStep struct {
		Stage    string   `json:"stage"`
		NextArgs []string `json:"next_args"`
	}
	var planned productionStep
	normal := call("next")
	assertLedgerSuccess(t, normal, f.current)
	requireOK(t, json.Unmarshal(normal.body, &planned))
	if !slices.Contains(planned.NextArgs, "closing") || !slices.Contains(planned.NextArgs, "import") {
		t.Fatalf("fixture needs planned recording work in the other scene, got %q", planned.NextArgs)
	}

	readIssue(t, f.current, call("issue", "01", path))
	for _, mode := range []struct {
		policy, authority string
	}{
		{"delegated", `(?i)\b(agent|director)\b[^.!?]*\b(local|reversib\w*)\b`},
		{"consultative", `(?i)\bproducer\b[^.!?]*\b(choos\w*|decid\w*|decision|select\w*)\b`},
		{"autonomous", `(?i)\b(agent|director)\b[^.!?]*\b(brief|choos\w*|decid\w*)\b`},
	} {
		t.Run(mode.policy, func(t *testing.T) {
			if mode.policy != "delegated" {
				f.current, _ = answerInterview(t, f.current, "editorial_policy", mode.policy, "--reason", "The producer changed who chooses the remedy.")
			}
			result := call("next")
			assertLedgerSuccess(t, result, f.current)
			var next struct {
				OpenIssues  []issueReceipt  `json:"open_issues"`
				PlannedWork *productionStep `json:"planned_work"`
				NextArgs    []string        `json:"next_args"`
			}
			requireOK(t, json.Unmarshal(result.body, &next))
			if len(next.OpenIssues) != 1 {
				t.Fatalf("next must surface the awaiting remedy, got %s", result.body)
			}
			open := next.OpenIssues[0]
			if open.ID != input.ID || open.Recommendation != input.Recommendation ||
				!reflect.DeepEqual(open.Tradeoffs, input.Tradeoffs) {
				t.Errorf("next lost the recommended action or the comparison for each choice: %+v", open)
			}
			assertPolicy(t, result, mode.policy, "", "", mode.authority)
			assertWorkflowGuidance(t, result.body, `\b(?:cue )?decide\s+issue:`+regexp.QuoteMeta(input.ID)+`\b`)
			if next.PlannedWork == nil || next.PlannedWork.Stage != planned.Stage ||
				!slices.Equal(next.PlannedWork.NextArgs, planned.NextArgs) {
				t.Errorf("next must preserve normal work separately from the open issue, got %+v", next.PlannedWork)
			}
			if !slices.Contains(next.NextArgs, "issues") || !slices.Contains(next.NextArgs, input.ID) {
				t.Fatalf("next needs a runnable path to the pending issue, got %q", next.NextArgs)
			}
			shown := readIssue(t, f.current, f.reopen(t, next.NextArgs...))
			assertIssueRecord(t, shown, input, f.take.Scene)
			playTranscriptWindow(t, func(args ...string) commandResult { return f.reopen(t, args...) }, shown.ListenArgs, f.take, f.pcm)
			after := readIssue(t, f.current, call("issues", input.ID))
			assertIssueRecord(t, after, input, f.take.Scene)
			if after.IssueVersion != shown.IssueVersion {
				t.Error("replaying the issue evidence changed the issue version")
			}
			var resumed struct {
				OpenIssues []issueReceipt `json:"open_issues"`
			}
			resume := call("next")
			assertLedgerSuccess(t, resume, f.current)
			requireOK(t, json.Unmarshal(resume.body, &resumed))
			assertImpactSet(t, "issues still awaiting a choice after replay", issueIDs(resumed.OpenIssues), input.ID)
			assertDecisions(t, f.current, call("history"))
			if len(readReviewObservations(t, f.current, call("history", f.take.Ref))) != 0 {
				t.Error("replaying evidence recorded listening coverage")
			}
			assertRecordingReport(t, f.current, "01", call("check", "01"), currentRecording("performance", f.take))
		})
	}
}

func bellIssue(take recordingView) issueInput {
	return issueInput{
		ID: "bell-overlap", Ref: take.Ref, AudioSHA256: take.Digest, Stage: "raw",
		analysisSpan: analysisSpan{StartMS: 853, EndMS: take.DurationMS},
		Expected:     "The bell should decay before the dispatcher speaks.",
		Observed:     "The bell masks the first word of the radio reply.",
		Evidence:     "The vowel of « Can » emerges at the tail of the bell.\r\nThe next word is clear.",
		Remedies: []issueRemedy{
			{"edit", "Lower the bell tail under the entrance to recover the consonant."},
			{"regenerate", "Direct a longer gap before the reply and record a new take."},
			{"accept", "Keep the overlap because the reply remains intelligible from the next word."},
		},
		Recommendation: "edit",
		Tradeoffs: map[string]issueTradeoff{
			"edit":       {"Improves consonant clarity", "Preserves the existing phrasing", "May expose a gain transition", "One local edit and recheck"},
			"regenerate": {"Could separate bell and speech", "A retake may change pacing", "May lose the strong delivery", "Requires another recording"},
			"accept":     {"Leaves the first word masked", "Keeps the original transition", "Preserves the current delivery", "No new recording or edit"},
		},
	}
}

func writeIssueInput(t *testing.T, path string, input issueInput) {
	t.Helper()
	body, err := json.Marshal(input)
	requireOK(t, err)
	writeStory(t, path, string(body))
}

func readIssue(t *testing.T, current projectIdentity, result commandResult) issueReceipt {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var issue issueReceipt
	requireOK(t, json.Unmarshal(result.body, &issue))
	return issue
}

func readIssueList(t *testing.T, current projectIdentity, result commandResult) []issueReceipt {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var list struct{ Issues *[]issueReceipt }
	requireOK(t, json.Unmarshal(result.body, &list))
	if list.Issues == nil {
		t.Fatalf("expected an issues array, got %s", result.body)
	}
	return *list.Issues
}

func issueIDs(records []issueReceipt) []string {
	var ids []string
	for _, issue := range records {
		ids = append(ids, issue.ID)
	}
	return ids
}

func assertIssueRecord(t *testing.T, issue issueReceipt, input issueInput, scene string) {
	t.Helper()
	assertImpactSet(t, "offered remedies", issue.Remedies, input.Remedies...)
	got := issue.issueInput
	got.Remedies, input.Remedies = nil, nil
	if strings.TrimSpace(issue.IssueVersion) == "" || issue.Scene != scene || !reflect.DeepEqual(got, input) ||
		!slices.Contains(issue.ListenArgs, "listen") || issue.ListenArgs[0] == "cue" {
		t.Fatalf("issue must preserve its scene, version, evidence, remedy comparison and runnable playback, got %+v", issue)
	}
}

func assertIssueRejection(t *testing.T, result commandResult, stale bool, ref string) {
	t.Helper()
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" || stale && result.Error.Code != "STALE_AUDIO_SOURCE" {
		t.Errorf("expected an actionable issue diagnostic, got %s", result.body)
	}
	if stale {
		assertSceneErrorSubject(t, result, ref)
	}
}

func readIssueReportAction(t *testing.T, result commandResult, scene string) issueReportAction {
	t.Helper()
	var view struct {
		IssueReport *issueReportAction `json:"issue_report"`
	}
	requireOK(t, json.Unmarshal(result.body, &view))
	report := view.IssueReport
	if report == nil {
		t.Fatal("the first project listening or review response must offer an issue_report action")
	}
	if report.Scene != scene || !slices.Contains(report.IssueArgs, "issue") ||
		!(slices.Contains(report.IssueArgs, scene) || slices.Contains(report.IssueArgs, strings.TrimPrefix(scene, "scene:"))) {
		t.Errorf("issue_report should identify %s and offer its issue command, got %+v", scene, report)
	}
	for _, field := range []string{"evidence", "expected", "observed"} {
		if !slices.Contains(report.MissingInputs, field) {
			t.Errorf("issue_report should request %s from the listener, got %v", field, report.MissingInputs)
		}
	}
	return *report
}
