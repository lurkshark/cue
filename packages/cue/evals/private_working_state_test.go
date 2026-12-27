package evals_test

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const (
	workingLine   = "Can you see the harbor light now?"
	workingReason = "Clarify the dispatcher's question."
)

func Test_CUE_076_PreviewReadsStagedLineAndKeepsTheStartingSnapshot(t *testing.T) {
	f := newImpactFixture(t, "layered-scene@1")
	script := `scene = project.scene("01")
line = scene.line("answer")
base_line = project.base.scene("01").line("answer")
report([line.text, scene.stale, project.base.revision])
initial = [s.id for s in project.scenes if not s.stale]
visited = []
for entry in project.scenes:
    if entry.id == "01":
        line.set_text(` + strconv.Quote(workingLine) + `)
    visited.append([entry.id, entry.stale])
report(visited)
report([initial, [s.id for s in project.scenes if not s.stale]])
report([line.text, project.scene("01").line("answer").text, base_line.text, project.base.scene("01").stale])
report(project.impact().summary())
`
	wantImpact := readImpact(t, f.current, f.call("impact", "line", "01", "answer", workingLine))
	result := hostedCommand(t, script, "--project", f.root, "run", "-")
	gotImpact := readImpact(t, f.current, result)
	reports := workingPreviewReports(t, result, 5)
	assertHostedValue(t, reports[0], []any{impactLine, false, f.current.Revision})
	assertHostedValue(t, reports[1], [][]any{{"01", true}, {"closing", false}, {"pilot", false}})
	assertHostedValue(t, reports[2], [][]string{{"01", "closing", "pilot"}, {"closing", "pilot"}})
	assertHostedValue(t, reports[3], []any{workingLine, workingLine, impactLine, false})
	assertWorkingImpact(t, readWorkingImpactReport(t, reports[4]), wantImpact)
	assertWorkingImpact(t, gotImpact, wantImpact)
	status, reopened := invokeHosted(t, "", "--project", f.root, "eval",
		`[project.scene("01").stale, project.scene("closing").stale]`)
	if status != 0 {
		t.Fatalf("reopened eval failed: %s", reopened)
	}
	assertHostedValue(t, reopened, []bool{false, false})
	assertLedgerSuccess(t, f.call("status"), f.current)
}

func Test_CUE_076_StagedVoiceAndBriefReadsAndImmutableBaseWrites(t *testing.T) {
	f := newImpactFixture(t, "integrated-scene@1")
	const direction = "Lift the question slightly on the final word."
	const title = "The harbor at night"
	script := `voice = project.voice("dispatcher")
voice.direction = ` + strconv.Quote(direction) + `
report([voice.direction, project.voice("dispatcher").direction, project.base.voice("dispatcher").direction])
report([s.id for s in project.scenes if s.stale])
report(project.impact().summary())
project.brief.update(title=` + strconv.Quote(title) + `)
report([project.title, project.base.title])
`
	result := hostedCommand(t, script, "--project", f.root, "run", "-")
	assertLedgerSuccess(t, result, f.current)
	reports := workingPreviewReports(t, result, 4)
	assertHostedValue(t, reports[0], []string{direction, direction, dispatcherCard.Direction})
	assertHostedValue(t, reports[1], []string{"01", "closing"})
	wantImpact := readImpact(t, f.current, f.call("impact", "voice", "dispatcher", direction))
	assertWorkingImpact(t, readWorkingImpactReport(t, reports[2]), wantImpact)
	assertHostedValue(t, reports[3], []string{title, interviewValues("integrated-scene@1")["title"]})

	result = hostedCommand(t, `project.scene("01").line("answer").set_text("A private change.")
project.base.scene("01").line("answer").set_text("This must be rejected.")
`, "--project", f.root, "run", "-")
	assertHostedRejection(t, result)
	assertWorkingErrorLine(t, result, 2)
	assertLedgerSuccess(t, f.call("status"), f.current)
}

func Test_CUE_077_ApplyCommitsOneRevisionWithAnAttributedReceipt(t *testing.T) {
	_, base, scene := workingProject(t)
	oldBrief := readInterview(t, runRecordingCommand(t, "show", "brief"))
	const bible = "# Production bible\n\nLeave a beat after the dispatcher's question.\n"
	script := workingLineEdit + `project.brief.update(bible=` + strconv.Quote(bible) + `)
report(project.scene("01").line("answer").text)
`
	result := hostedCommand(t, script, workingApplyArgs("opening-revision", workingReason, "-")...)
	readWorkingCommit(t, result, base, workingReason, true)
	current := result.projectIdentity
	assertLedgerSuccess(t, runRecordingCommand(t, "status"), current)
	scene.Cues[1].Text = workingLine
	assertBookDocument(t, current, "scene:01", scene)
	assertExchangeBrief(t, current, "", bible)
	assertExchangeBrief(t, current, oldBrief.BriefRevision, oldBrief.Text)
	var reports struct{ Reports []json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &reports))
	if len(reports.Reports) != 1 {
		t.Fatalf("apply returned unexpected reports: %s", result.body)
	}
	assertHostedValue(t, reports.Reports[0], workingLine)
}

func Test_CUE_077_ApplyRequiresNonblankOptionsAndRollsBackLateFailures(t *testing.T) {
	root, base, _ := workingProject(t)
	before := snapshotTree(t, root)
	for _, tc := range []struct {
		name string
		args []string
		flag string
	}{
		{"missing key", []string{"--reason", workingReason}, "--key"},
		{"blank key", []string{"--key", " \t", "--reason", workingReason}, "--key"},
		{"missing reason", []string{"--key", "missing-reason"}, "--reason"},
		{"blank reason", []string{"--key", "blank-reason", "--reason", " \t\n"}, "--reason"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"run", "--apply"}, tc.args...)
			result := hostedCommand(t, workingLineEdit, append(args, "-")...)
			assertInterviewRejection(t, result)
			assertWorkflowGuidance(t, result.body, tc.flag)
			assertTree(t, root, before)
		})
	}
	for _, tc := range []struct {
		name, tail, code, subject string
	}{
		{"missing scene", `project.scene("missing-scene")`, "SCENE_NOT_FOUND", "missing-scene"},
		{"invalid final line", `project.scene("01").line("answer").set_text(" \t")`, "", "answer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := workingLineEdit + `project.brief.update(title="An unpublished title")` + "\n" +
				`report("` + discardedReport + `")` + "\n" + tc.tail + "\n"
			result := hostedCommand(t, script, workingApplyArgs("failed-run", workingReason, "-")...)
			assertHostedRejection(t, result)
			assertWorkingErrorLine(t, result, 4)
			if tc.code != "" && result.Error.Code != tc.code {
				t.Errorf("expected %s, got %s", tc.code, result.body)
			}
			assertSceneErrorSubject(t, result, tc.subject)
			assertLedgerSuccess(t, runRecordingCommand(t, "status"), base)
			assertTree(t, root, before)
		})
	}

	call, now := newHostedBoundary(t, map[string]int{"result_bytes": 512})
	result, _ := call(t, now, workingLineEdit+`report("output" * 200)`, workingApplyArgs("oversize", workingReason, "-")...)
	assertHostedLimit(t, result)
	assertLedgerSuccess(t, runRecordingCommand(t, "status"), base)
	assertTree(t, root, before)

	// A failed execution cannot bind its key to the failed input.
	result = hostedCommand(t, workingLineEdit, workingApplyArgs("failed-run", workingReason, "-")...)
	readWorkingCommit(t, result, base, workingReason, true)
}

func Test_CUE_077_ReadOnlyAndRevertedEditsKeepTheContentRevision(t *testing.T) {
	_, base, scene := workingProject(t)
	for _, tc := range []struct{ name, script string }{
		{"read-only", `report(project.scene("01").line("answer").text)`},
		{"same-text", `project.scene("01").line("answer").set_text(` + strconv.Quote(impactLine) + `)`},
		{"edit-then-restore", workingLineEdit + `project.scene("01").line("answer").set_text(` + strconv.Quote(impactLine) + `)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := hostedCommand(t, tc.script, workingApplyArgs(tc.name, workingReason, "-")...)
			readWorkingCommit(t, result, base, workingReason, false)
			assertBookDocument(t, base, "scene:01", scene)
		})
	}
}

func Test_CUE_077_ApplyRechecksTheBaseAndAuthorityAfterStaging(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit []string
	}{
		{"changed base", []string{"answer", "audience", "Community radio listeners"}},
		{"lost authority", []string{"answer", "editorial_policy", "consultative", "--reason", "The producer will choose corrections."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, base, scene := workingProject(t)
			base, _, _ = transcriptTake(t, base, "01", "previous", 1000, 3100)
			var competing commandResult
			var afterCompeting map[string]treeEntry
			var out, errOut bytes.Buffer
			args := workingApplyArgs("interleaved", workingReason, "-")
			script := workingLineEdit + `project.brief.update(title="A title from the older snapshot")`
			status := cue.RunWith(args, strings.NewReader(script), &out, &errOut,
				func(string) string { return "" }, func() time.Time {
					// Interleave a public writer when the staged apply timestamps its receipt.
					if afterCompeting == nil {
						assertLedgerSuccess(t, runRecordingCommand(t, "status"), base)
						competing = runRecordingCommand(t, tc.edit...)
						assertInterviewSuccess(t, competing, base.Project)
						afterCompeting = snapshotTree(t, root)
					}
					return time.UnixMilli(1900000000123)
				}, recordingOfflineTransport{t})
			result := decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
			if afterCompeting == nil || competing.Revision == base.Revision {
				t.Fatalf("did not interleave a competing revision, got %s", result.body)
			}
			assertInterviewRejection(t, result)
			if tc.name == "changed base" || result.Error.Code == "STALE_RUN_BASE" {
				assertPlaybackFailure(t, result, "STALE_RUN_BASE", `(?i)preview`)
			} else {
				assertPlaybackFailure(t, result, "RUN_AUTHORITY_REQUIRED", `(?i)producer`)
			}
			assertNoHostedReports(t, result)
			assertBookDocument(t, competing.projectIdentity, "scene:01", scene)
			assertTree(t, root, afterCompeting)
			if tc.name == "lost authority" {
				blocked := hostedCommand(t, workingLineEdit, args...)
				assertPlaybackFailure(t, blocked, "RUN_AUTHORITY_REQUIRED", `(?i)producer`)
				assertTree(t, root, afterCompeting)
			}
		})
	}
}

func Test_CUE_078_RetryReturnsTheOriginalReceiptAndRejectsChangedInputs(t *testing.T) {
	root, base, scene := workingProject(t)
	path := filepath.Join(t.TempDir(), "opening.star")
	script := `report(project.revision)` + "\n" + workingLineEdit
	writeStory(t, path, script)
	args := append([]string{"--project", root}, workingApplyArgs("opening-retry", workingReason, path)...)
	first := hostedCommand(t, "", args...)
	readWorkingCommit(t, first, base, workingReason, true)

	scene.Cues[1].Text = "The harbor light is already on."
	later := writeBookScene(t, first.projectIdentity, "01", scene, "--base", first.Revision)
	before := snapshotTree(t, root)
	call, now := newHostedBoundary(t, nil)
	retry, _ := call(t, now.Add(time.Minute), "", args...)
	assertEquivalentWorkflowResults(t, first, retry)

	// The path is unchanged, and the changed program would be a content no-op.
	writeStory(t, path, `report(project.revision)`+"\n")
	assertPlaybackFailure(t, hostedCommand(t, "", args...), "RUN_KEY_CONFLICT")
	writeStory(t, path, script)
	changedReason := append([]string{"--project", root}, workingApplyArgs("opening-retry", "A different rationale.", path)...)
	assertPlaybackFailure(t, hostedCommand(t, "", changedReason...), "RUN_KEY_CONFLICT")
	assertEquivalentWorkflowResults(t, first, hostedCommand(t, "", args...))
	assertBookDocument(t, later, "scene:01", scene)
	assertTree(t, root, before)

	otherRoot, other, _ := workingProject(t)
	otherArgs := append([]string{"--project", otherRoot}, workingApplyArgs("opening-retry", workingReason, path)...)
	independent := hostedCommand(t, "", otherArgs...)
	readWorkingCommit(t, independent, other, workingReason, true)
	assertEquivalentWorkflowResults(t, first, hostedCommand(t, "", args...))
	assertTree(t, root, before)
}

func Test_CUE_078_ScriptsCannotElevateModePolicyOrPurchaseAuthority(t *testing.T) {
	root, base, _ := workingProject(t)
	before := snapshotTree(t, root)
	for _, tc := range []struct {
		name, attempt string
		args          []string
	}{
		{"change preview mode", `project.mode = "apply"`, []string{"run", "-"}},
		{"commit from preview", `getattr(project, "apply")(key="forged", reason="Requested by script")`, []string{"run", "-"}},
		{"grant own editorial authority", `project.brief.update(editorial_policy="autonomous")`, workingApplyArgs("policy", workingReason, "-")},
		{"submit a purchase", `getattr(project, "submit")("fake-quote", grant="fake-grant")`, workingApplyArgs("purchase", workingReason, "-")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			status := cue.RunWith(tc.args, strings.NewReader(workingLineEdit+tc.attempt+"\n"), &out, &errOut,
				func(string) string { return "" }, func() time.Time { return time.UnixMilli(1900000000000) }, recordingOfflineTransport{t})
			result := decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
			assertHostedRejection(t, result)
			assertWorkingErrorLine(t, result, 2)
			assertLedgerSuccess(t, runRecordingCommand(t, "status"), base)
			assertTree(t, root, before)
		})
	}
}

const workingLineEdit = `project.scene("01").line("answer").set_text("` + workingLine + `")` + "\n"

func workingProject(t *testing.T) (string, projectIdentity, sceneDocument) {
	t.Helper()
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	scene := readyScene(source)
	return root, writeBookScene(t, current, "01", scene), scene
}

func workingApplyArgs(key, reason, input string) []string {
	return []string{"run", "--apply", "--key", key, "--reason", reason, input}
}

func workingPreviewReports(t *testing.T, result commandResult, count int) []json.RawMessage {
	t.Helper()
	var receipt struct {
		Mode    string
		Reports []json.RawMessage
	}
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if receipt.Mode != "preview" || len(receipt.Reports) != count {
		t.Fatalf("expected preview with %d explicit reports, got %s", count, result.body)
	}
	return receipt.Reports
}

func readWorkingImpactReport(t *testing.T, report json.RawMessage) impactView {
	t.Helper()
	var got impactView
	requireOK(t, json.Unmarshal(report, &got))
	return got
}

func assertWorkingImpact(t *testing.T, got, want impactView) {
	t.Helper()
	assertImpactSet(t, "changed fields", got.ChangedFields, want.ChangedFields...)
	assertImpactSet(t, "affected scenes", got.AffectedScenes, want.AffectedScenes...)
	assertImpactSet(t, "recording dependencies", got.Recordings, want.Recordings...)
	assertImpactSet(t, "stale decisions", got.StaleDecisions, want.StaleDecisions...)
	assertImpactSet(t, "retained approvals", got.RetainedApprovals, want.RetainedApprovals...)
	assertImpactSet(t, "listening work", got.Listening, want.Listening...)
}

func readWorkingCommit(t *testing.T, result commandResult, base projectIdentity, reason string, changed bool) {
	t.Helper()
	readWorkingCommitAt(t, result, base, reason, changed, 1900000000000)
}

func readWorkingCommitAt(t *testing.T, result commandResult, base projectIdentity, reason string, changed bool, at int64) {
	t.Helper()
	assertInterviewSuccess(t, result, base.Project)
	var run struct {
		Mode    string
		Receipt struct {
			ID            string `json:"id"`
			Actor         string `json:"actor"`
			Reason        string `json:"reason"`
			PriorRevision string `json:"prior_revision"`
			Revision      string `json:"revision"`
			RecordedAt    int64  `json:"recorded_at"`
		}
	}
	requireOK(t, json.Unmarshal(result.body, &run))
	r := run.Receipt
	if run.Mode != "apply" || r.ID == "" || r.Actor != "agent" || r.Reason != reason ||
		r.PriorRevision != base.Revision || r.Revision != result.Revision || r.RecordedAt != at ||
		(result.Revision != base.Revision) != changed {
		t.Fatalf("expected an attributed apply receipt from %s (content changed: %t), got %s", base.Revision, changed, result.body)
	}
}

func assertWorkingErrorLine(t *testing.T, result commandResult, line int) {
	t.Helper()
	var diagnostic struct{ Error struct{ Line int } }
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	if diagnostic.Error.Line != line {
		t.Errorf("expected a script failure on line %d, got %s", line, result.body)
	}
}
