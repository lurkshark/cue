package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const saveNoChanges = "report(project.title)\n"

func Test_CUE_148_SaveStagesContentAndKeepsBothProjectsIndependent(t *testing.T) {
	parent := newStagePerformance(t)
	callParent := func(args ...string) commandResult { return parent.call(t, args...) }
	issue := parent.fileIssue(t, parent.take, "unclear-reply", 240, 280)
	line := savedLine(t, parent)
	sourceRef := showBookScene(t, parent.current, parent.take.Scene, "--project", parent.root).Source
	originalSource := readStoryResult(t, callParent("show", sourceRef))
	assertLedgerSuccess(t, callParent("takes", "01", "--keep", "first-reading", "current", "--reason", keepReason), parent.current)

	child := saveWorkingCopy(t, parent, "different-reading", saveScript(t, workingLineEdit))
	if child.current.Revision == parent.current.Revision {
		t.Fatal("staged content reused the parent's content revision")
	}
	if got := savedLine(t, child); got != workingLine {
		t.Errorf("saved line = %q, want staged line %q", got, workingLine)
	}
	if got := savedLine(t, parent); got != line {
		t.Errorf("saving changed the parent line to %q", got)
	}
	childSource := readStoryResult(t, child.call(t, "show", sourceRef))
	if childSource.Text != originalSource.Text || childSource.Digest != originalSource.Digest {
		t.Errorf("saved source lost its original text or digest: %+v", childSource)
	}
	child.assertOriginal(t)
	reading := child.call(t, "takes", "01", "--compare", "first-reading")
	assertLedgerSuccess(t, reading, child.current)

	callChild := func(args ...string) commandResult { return child.call(t, args...) }
	childIssue := child.choose(t, child.issue(t, issue.ID), "accept", "agent", "delegated")
	if parent.issue(t, issue.ID).Resolution != nil {
		t.Fatal("choosing in the child resolved the parent's issue")
	}
	parent.choose(t, issue, "regenerate", "producer", "delegated")
	if got := child.issue(t, issue.ID).Resolution; !reflect.DeepEqual(got, childIssue.Resolution) {
		t.Errorf("parent's later choice changed the child's choice to %+v", got)
	}

	approveTarget(t, child.current, callChild, "script:01")
	parentToken := readApproval(t, parent.current, callParent("status"), "script:01", "pending")
	assertLedgerSuccess(t, callParent(decideArgs(parentToken, "revise", "producer", "The parent reading needs a different emphasis.")...), parent.current)
	readApproval(t, child.current, callChild("status"), "script:01", "approved")

	childNote := reviewObservation{child.take.Ref, child.take.Digest, "raw", 0, 50, "agent", "Child heard the opening."}
	parentNote := reviewObservation{parent.take.Ref, parent.take.Digest, "raw", 100, 150, "agent", "Parent heard the reply."}
	reportRepairHeard(t, child, childNote)
	reportRepairHeard(t, parent, parentNote)
	assertRepairObservations(t, child, child.take.Ref, childNote)
	assertRepairObservations(t, parent, parent.take.Ref, parentNote)
	const childLine = "A fresh line for the child."
	child.commit(t, "child-line", fmt.Sprintf(`project.scene("01").line("answer").set_text(%q)`, childLine)+"\n")
	if got := savedLine(t, parent); got != line {
		t.Errorf("child's later edit changed the parent's line to %q", got)
	}
	parent.commit(t, "parent-line", `project.scene("01").line("answer").set_text("A fresh line for the parent.")`+"\n")
	if got := savedLine(t, child); got != childLine {
		t.Errorf("child line after both commits = %q, want %q", got, childLine)
	}
}

func Test_CUE_149_SaveRejectsConflictsAndUnsuccessfulExecution(t *testing.T) {
	f := newStagePerformance(t)
	good := saveScript(t, workingLineEdit)
	outside := t.TempDir()
	outsideTarget := filepath.Join(outside, "escape")
	initial := snapshotTree(t, f.root)
	originalLine := savedLine(t, f)

	for _, tc := range []struct {
		label, name, file, code string
		flags                   []string
		limits                  map[string]int
	}{
		{label: "traversal", name: "../escape", file: good},
		{label: "absolute path", name: outsideTarget, file: good},
		{label: "propose", name: "mixed-propose", file: good, flags: []string{"--propose"}},
		{label: "apply", name: "mixed-apply", file: good, flags: []string{"--apply", "--key", "mixed", "--reason", "Stage the new line."}},
		{label: "late failure", name: "failed", file: saveScript(t, workingLineEdit+`fail("Late save failure.")`+"\n"), code: "SCRIPT_FAILED"},
		{label: "canceled execution", name: "canceled", file: saveScript(t, workingLineEdit+"for i in range(250):\n    pass\n"),
			code: "LIMIT_EXCEEDED", limits: map[string]int{"steps": 64}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			args := append([]string{"--project", f.root, "run", "--save", tc.name}, tc.flags...)
			run, _ := newHostedBoundary(t, tc.limits)
			result, _ := run(t, f.now, "", append(args, tc.file)...)
			assertSaveRejected(t, f, tc.name, result, tc.code)
			assertTree(t, f.root, initial)
			assertPlaybackFileAbsent(t, outsideTarget)
			if got := savedLine(t, f); got != originalLine {
				t.Errorf("rejected save changed the parent line to %q", got)
			}
		})
	}

	child := saveWorkingCopy(t, f, "occupied", good)
	before := snapshotTree(t, child.root)
	result := f.call(t, "run", "--save", "occupied", saveScript(t, saveNoChanges))
	assertInterviewRejection(t, result)
	assertTree(t, child.root, before)
	if again := showSavedCopy(t, f, "occupied"); again.root != child.root || again.current != child.current {
		t.Errorf("duplicate name displaced the original saved project: %+v", again.current)
	}
}

func Test_CUE_149_SaveChecksRepairAuthorityAndKeepsOnlyLocalProjectInputs(t *testing.T) {
	f := newStagePerformance(t)
	f.changePolicy(t, "consultative")
	issue := f.fileIssue(t, f.take, "interruption", 220, 250)
	repair := stagedScene + stagedLinkedRepair(issue.ID)
	path := saveScript(t, repair)
	before := snapshotTree(t, f.root)
	const name = "authorized-repair"
	rejected := f.call(t, "run", "--save", name, path)
	assertSaveRejected(t, f, name, rejected, "")
	assertRepairRejection(t, rejected)
	assertWorkflowGuidance(t, rejected.body, "(?i)producer")
	assertTree(t, f.root, before)

	chosen := f.choose(t, issue, "edit", "producer", "consultative")
	parentStatus := f.call(t, "status", "01")
	// These bytes are unique to the private audition and have no catalog reference.
	preview := f.run(t, f.now, `listen(audio.silence(133), label="Private scratch")`)
	private := f.readRun(t, preview, "Private scratch").Audio[0]
	scratchBytes := f.export(t, private.Handle)
	const secret = "cue-eval-fake-provider-credential"
	const disposable = "cue-eval-disposable-cache"
	writeStory(t, filepath.Join(f.root, ".env"), "OPENROUTER_API_KEY="+secret+"\n")
	writeStory(t, filepath.Join(f.root, ".cue", "unreferenced-cache"), disposable)

	var out, errOut bytes.Buffer
	status := cue.RunWith([]string{"--project", f.root, "run", "--save", name, path}, strings.NewReader(""), &out, &errOut,
		func(key string) string {
			if key == "OPENROUTER_API_KEY" {
				return secret
			}
			return playbackEnv(f.cache)(key)
		}, func() time.Time { return f.now }, recordingOfflineTransport{t})
	run := decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
	if run.status != 0 {
		t.Fatalf("saving with a recorded producer remedy failed: %s", run.body)
	}
	child := showSavedCopy(t, f, name)
	if bytes.Contains(run.body, []byte(secret)) {
		t.Error("save receipt contained the provider credential")
	}
	assertCopyExcludes(t, child.root, scratchBytes, []byte(secret), []byte(disposable))
	assertInterviewRejection(t, child.call(t, "listen", private.Handle))
	assertEquivalentWorkflowResults(t, parentStatus, f.call(t, "status", "01"))
	edit := child.currentEdit(t)
	assertSavedAudio(t, child, edit.Ref, edit.Digest, child.repairedPCM())
	if got := child.issue(t, issue.ID).Resolution; !reflect.DeepEqual(got, chosen.Resolution) {
		t.Errorf("authorized correction changed the recorded remedy to %+v", got)
	}

	// Withhold the parent's marker and local media separately. The child may
	// live below the parent, so moving the entire parent directory would hide both.
	for _, file := range []string{
		filepath.Join(f.root, projectMarker), storedRecording(t, f.root, pcm16WAV(reelRate, 2, f.pcm)),
	} {
		withholdSavedEvidence(t, file)
	}
	child.assertOriginal(t)
	assertSavedAudio(t, child, edit.Ref, edit.Digest, child.repairedPCM())
}

func Test_CUE_150_SavePreservesEvidenceAndStalesOnlyDependentReviews(t *testing.T) {
	f := newStagePerformance(t)
	other := f.addOtherScene(t)
	edit, audition, history := prepareSaveEvidence(t, f)
	dependent := []string{"script:01", f.take.Ref, f.take.Scene}
	retained := []string{"voice:dispatcher", "script:02", other.Ref, other.Scene}
	call := func(args ...string) commandResult { return f.call(t, args...) }
	for _, target := range []string{"voice:dispatcher", dependent[0], dependent[1], dependent[2], retained[1], retained[2], retained[3]} {
		approveTarget(t, f.current, call, target)
	}
	decisions := readDecisions(t, f.current, call("history"))
	note := reviewObservation{edit.Ref, edit.Digest, "edited", 31, 75, "agent", "The direct edit keeps the reply clear."}
	reportRepairHeard(t, f, note)
	pinned := pinSavedRecipe(t, f)

	child := saveWorkingCopy(t, f, "alternative-script", saveScript(t, workingLineEdit))
	for _, target := range dependent {
		readApproval(t, f.current, call("status"), target, "approved")
		readApproval(t, child.current, child.call(t, "status"), target, "stale")
	}
	for _, target := range retained {
		readApproval(t, child.current, child.call(t, "status"), target, "approved")
	}
	assertDecisions(t, child.current, child.call(t, "history"), decisions...)
	assertRepairObservations(t, child, edit.Ref, note)
	assertSavedIssueHistory(t, child, "opening-defect", history)

	replay := child.call(t, "issues", "opening-defect")
	var shown struct {
		ListenArgs []string `json:"listen_args"`
	}
	requireOK(t, json.Unmarshal(replay.body, &shown))
	if !slices.Contains(shown.ListenArgs, f.take.Ref) {
		t.Fatalf("issue lost the link to its original cited recording: %s", replay.body)
	}
	assertLedgerSuccess(t, child.call(t, shown.ListenArgs...), child.current)
	priorEdit := child.call(t, "listen", edit.Ref, "--stereo")
	assertLedgerSuccess(t, priorEdit, child.current)
	assertListenInterval(t, priorEdit, history[len(history)-1].Verification.AudioSHA256, reelRate, 0, edit.TotalFrames)
	wantAudition := f.export(t, audition.Handle)
	withholdSavedEvidence(t, f.cache)
	if got := exportSavedAudition(t, child, audition.Handle); !bytes.Equal(got, wantAudition) {
		t.Error("direct audition replay in the saved copy changed its WAV bytes")
	}
	deadline := time.UnixMilli(audition.ExpiresAt)
	lastValid := child.reopen(t, child.root, deadline.Add(-time.Millisecond), "show", audition.Handle)
	assertLedgerSuccess(t, lastValid, child.current)
	expired := child.reopen(t, child.root, deadline, "show", audition.Handle)
	assertPlaybackFailure(t, expired, "AUDIO_HANDLE_EXPIRED")
	assertSceneErrorSubject(t, expired, audition.Handle)
	assertSavedRecipe(t, child, pinned)
}

func Test_CUE_150_DamagedReferencedEvidencePreventsPublication(t *testing.T) {
	for _, damage := range []string{"missing cited recording", "tampered frozen preview"} {
		t.Run(damage, func(t *testing.T) {
			f := newStagePerformance(t)
			prepareSaveEvidence(t, f)
			options := proposeSavedOptions(t, f)
			var subject string
			if damage == "missing cited recording" {
				subject = f.take.Ref
				withholdSavedEvidence(t, storedRecording(t, f.root, pcm16WAV(reelRate, 2, f.pcm)))
			} else {
				option := options[2]
				subject = option.ID
				detail := readFrozenChoice(t, f.call(t, "show", option.ID), f.current)
				// The full comparison WAV is retained by digest, separate from its audition cache.
				wav := savedMediaByDigest(t, f.root, detail.PreviewDigest)
				original := mustReadSavedFile(t, wav)
				damaged := slices.Clone(original)
				damaged[len(damaged)-1] ^= 1
				t.Cleanup(replaceFrozenMedia(t, f.root, original, damaged))
			}
			before := snapshotTree(t, f.root)
			const name = "bad-evidence"
			result := f.call(t, "run", "--save", name, saveScript(t, saveNoChanges))
			assertSaveRejected(t, f, name, result, "")
			if result.Error.Code == "USAGE" {
				t.Errorf("a valid save invocation must reach evidence validation: %s", result.body)
			}
			assertSceneErrorSubject(t, result, subject)
			assertTree(t, f.root, before)
		})
	}
}

func Test_CUE_151_SaveTwiceReplaysAllWindowsAndAppliesOnlyTheLocalChoice(t *testing.T) {
	parent := newStagePerformance(t)
	edit, audition, _ := prepareSaveEvidence(t, parent)
	approveTarget(t, parent.current, func(args ...string) commandResult { return parent.call(t, args...) }, "script:01")
	pinned := pinSavedRecipe(t, parent)
	originals := proposeSavedOptions(t, parent)
	wantAudition := exportSavedAudition(t, parent, audition.Handle)
	parentBefore := snapshotSaveState(t, parent)
	first := saveWorkingCopy(t, parent, "first-copy", saveScript(t, saveNoChanges))
	assertSaveState(t, parent, parentBefore)
	copies := assertCopiedOptions(t, parent, first, originals, "applicable")
	firstBefore := snapshotSaveState(t, first)
	assertForeignSaveOptions(t, first, originals)
	grandchild := saveWorkingCopy(t, first, "second-copy", saveScript(t, saveNoChanges))
	if grandchild.current.Project == parent.current.Project || grandchild.root == parent.root {
		t.Fatal("the second save reused the original project")
	}
	assertSaveState(t, first, firstBefore)
	grandchildren := assertCopiedOptions(t, first, grandchild, copies, "applicable")
	assertSavedRecipe(t, grandchild, pinned)
	t.Run("direct audition without ancestor caches", func(t *testing.T) {
		withholdSavedEvidence(t, parent.cache)
		withholdSavedEvidence(t, first.cache)
		if got := exportSavedAudition(t, grandchild, audition.Handle); !bytes.Equal(got, wantAudition) {
			t.Error("grandchild changed the original direct audition's WAV bytes")
		}
	})

	assertForeignSaveOptions(t, grandchild, originals)
	assertForeignSaveOptions(t, grandchild, copies)
	for _, ancestor := range []*stagePerformanceFixture{parent, first, grandchild} {
		if got := ancestor.currentEdit(t); got.Digest != edit.Digest || got.TotalFrames != edit.TotalFrames {
			t.Errorf("save or rejected selection changed the prior direct edit in %s: %+v", ancestor.root, got)
		}
	}
	// Check the original deadline while the local option is still pending.
	expiry := time.UnixMilli(originals[0].ExpiresAt)
	expired := grandchild.reopen(t, grandchild.root, expiry, "show", grandchildren[0].ID)
	if got := readFrozenChoice(t, expired, grandchild.current); got.Applicability != "expired" {
		t.Errorf("copied choice did not expire at the original deadline: %+v", got.frozenSummary)
	}
	assertFrozenApplyRejection(t, grandchild.reopen(t, grandchild.root, expiry, frozenApplyArgs(grandchildren[0].ID)...), "(?i)expired|expir")

	chosen := grandchildren[2]
	parts := make([]listenView, 0, 2)
	for args := []string{"listen", chosen.ID}; len(args) > 0; {
		result := grandchild.call(t, args...)
		assertLedgerSuccess(t, result, grandchild.current)
		part := readListenResult(t, result)
		parts = append(parts, part)
		args = part.NextArgs
		if len(parts) > 2 {
			t.Fatalf("the selected option returned more than its two saved windows: %s", result.body)
		}
	}
	if len(parts) != 2 {
		t.Fatalf("the selected option returned %d of two saved windows", len(parts))
	}
	receipt := grandchild.applyChoice(t, chosen)
	assertFrozenChoiceHistory(t, grandchild, chosen, receipt)
	_, final := exportMix(t, grandchild.immutableClipFixture, grandchild.master(t))
	for _, part := range parts {
		if part.EndFrame > len(final)/2 {
			t.Fatalf("committed master is too short to include the saved window ending at frame %d", part.EndFrame)
		}
		assertListenStereo(t, listenAudioURL(t, part.AudioURL), final[2*part.StartFrame:2*part.EndFrame])
	}
	if got := savedLine(t, grandchild); got != "Hold for 140 ms before replying." {
		t.Errorf("applying the local choice did not restore its staged dialogue: %q", got)
	}
	for _, sibling := range grandchildren[:2] {
		assertFrozenApplyRejection(t, grandchild.call(t, frozenApplyArgs(sibling.ID)...), siblingConflict)
	}
	assertSaveState(t, parent, parentBefore)
	assertSaveState(t, first, firstBefore)
}

func Test_CUE_151_StagedEditLeavesInvalidatedOptionsPlayableButStale(t *testing.T) {
	parent := newStagePerformance(t)
	prepareSaveEvidence(t, parent)
	options := proposeSavedOptions(t, parent)
	first := saveWorkingCopy(t, parent, "unchanged-input", saveScript(t, saveNoChanges))
	firstOptions := assertProposalCount(t, first.call(t, "proposals"), first.current, 3)
	child := saveWorkingCopy(t, first, "changed-input", saveScript(t, workingLineEdit))
	stale := assertCopiedOptions(t, first, child, firstOptions, "stale")
	for _, option := range stale {
		assertFrozenApplyRejection(t, child.call(t, frozenApplyArgs(option.ID)...), "(?i)stale|changed|base")
	}
	if got := savedLine(t, child); got != workingLine {
		t.Errorf("rejecting stale options changed the child's staged line to %q", got)
	}
	if got := assertProposalCount(t, parent.call(t, "proposals"), parent.current, 3); !reflect.DeepEqual(got, options) {
		t.Errorf("staged child changed the parent's pending comparison: %+v", got)
	}
	if got := assertProposalCount(t, first.call(t, "proposals"), first.current, 3); !reflect.DeepEqual(got, firstOptions) {
		t.Errorf("staged child changed the first copy's pending comparison: %+v", got)
	}
}

func snapshotSaveState(t *testing.T, f *stagePerformanceFixture) []commandResult {
	t.Helper()
	queries := [][]string{{"status", "01"}, {"takes", "01"}, {"proposals"}, {"history"}, {"history", "issue:signal"}}
	state := make([]commandResult, 0, len(queries))
	for _, args := range queries {
		result := f.call(t, args...)
		assertLedgerSuccess(t, result, f.current)
		state = append(state, result)
	}
	return state
}

func assertSaveState(t *testing.T, f *stagePerformanceFixture, before []commandResult) {
	t.Helper()
	for i, result := range snapshotSaveState(t, f) {
		assertEquivalentWorkflowResults(t, before[i], result)
	}
}

func assertForeignSaveOptions(t *testing.T, f *stagePerformanceFixture, options []frozenSummary) {
	t.Helper()
	for _, option := range options {
		assertPlaybackFailure(t, f.call(t, "show", option.ID), "PROPOSAL_NOT_FOUND")
		assertPlaybackFailure(t, f.call(t, frozenApplyArgs(option.ID)...), "PROPOSAL_NOT_FOUND")
	}
}

func saveScript(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "working-copy.star")
	writeStory(t, path, content)
	return path
}

func saveWorkingCopy(t *testing.T, parent *stagePerformanceFixture, name, input string) *stagePerformanceFixture {
	t.Helper()
	result := parent.call(t, "run", "--save", name, input)
	if result.status != 0 {
		t.Fatalf("saving %q failed: %s", name, result.body)
	}
	return showSavedCopy(t, parent, name)
}

func showSavedCopy(t *testing.T, parent *stagePerformanceFixture, name string) *stagePerformanceFixture {
	t.Helper()
	result := parent.call(t, "show", "revision:"+name)
	if result.status != 0 {
		t.Fatalf("saved copy %q is not discoverable: %s", name, result.body)
	}
	var location struct{ Path string }
	requireOK(t, json.Unmarshal(result.body, &location))
	if !filepath.IsAbs(location.Path) || location.Path == parent.root {
		t.Fatalf("revision:%s must give a distinct absolute project path, got %s", name, result.body)
	}

	child := *parent
	child.root, child.cache, child.now = location.Path, t.TempDir(), parent.now.Add(time.Minute)
	status := child.reopen(t, child.root, child.now, "status")
	if status.status != 0 || status.Project == "" || status.Project == parent.current.Project || status.Revision == "" {
		t.Fatalf("a fresh process must discover the child at %q, got %s", child.root, status.body)
	}
	child.current = status.projectIdentity
	assertLedgerSuccess(t, child.call(t, "status"), child.current)
	return &child
}

func savedLine(t *testing.T, project *stagePerformanceFixture) string {
	t.Helper()
	scene := showBookScene(t, project.current, project.take.Scene, "--project", project.root)
	for _, cue := range scene.Cues {
		if cue.ID == "answer" {
			return cue.Text
		}
	}
	t.Fatal("the fixture scene is missing the reply")
	return ""
}

func assertSaveRejected(t *testing.T, f *stagePerformanceFixture, name string, result commandResult, code string) {
	t.Helper()
	if code != "" {
		assertPlaybackFailure(t, result, code)
	} else {
		assertInterviewRejection(t, result)
	}
	assertNoHostedReports(t, result)
	assertInterviewRejection(t, f.call(t, "show", "revision:"+name))
}

func prepareSaveEvidence(t *testing.T, f *stagePerformanceFixture) (reviewCoverage, hostedAudition, []issueHistoryEvent) {
	t.Helper()
	issue := f.choose(t, f.fileIssue(t, f.take, "opening-defect", 48, 70), "edit", "producer", "delegated")
	result := f.apply(t, "soften-opening", repairLink(issue)+stagedScene+`
a = scene.edit.audio
scene.set_edit(a.replace(40, 90, a.clip(40, 90).gain(-6)))
listen(scene.edit.audio.clip(31, 97), label="Direct repair audition")
`)
	readWorkingCommit(t, result, f.current, stagedReason, true)
	f.current = result.projectIdentity
	audition := f.readRun(t, result, "Direct repair audition").Audio[0]
	edit := f.currentEdit(t)
	passRepairCheck(t, f, issue.ID, edit, analysisSpan{47, 72}, "The opening is even and the first word remains clear.")
	return edit, audition, assertSavedIssueHistory(t, f, issue.ID, nil)
}

func assertSavedIssueHistory(t *testing.T, f *stagePerformanceFixture, id string, want []issueHistoryEvent) []issueHistoryEvent {
	t.Helper()
	result := f.call(t, "history", "issue:"+id)
	assertLedgerSuccess(t, result, f.current)
	var view struct{ History []issueHistoryEvent }
	requireOK(t, json.Unmarshal(result.body, &view))
	var actions []string
	for _, event := range view.History {
		actions = append(actions, event.Action)
	}
	if !slices.Equal(actions, []string{"file", "decide", "verify"}) {
		t.Fatalf("issue %s lost its file, decision, or verification event: %s", id, result.body)
	}
	if view.History[1].Resolution == nil || view.History[2].Verification == nil {
		t.Fatalf("issue %s lost the remedy or verification details: %s", id, result.body)
	}
	if want != nil && !reflect.DeepEqual(view.History, want) {
		t.Errorf("issue %s changed its historical evidence or decision: %s", id, result.body)
	}
	return view.History
}

func pinSavedRecipe(t *testing.T, f *stagePerformanceFixture) recipeDocument {
	t.Helper()
	requireOK(t, os.MkdirAll(filepath.Join(f.root, "lib"), 0o755))
	requireOK(t, os.MkdirAll(filepath.Join(f.root, "recipes"), 0o755))
	writeRoomLibrary(t)
	writeRoomDetail(t, "frozen harbor")
	writeStory(t, filepath.Join(f.root, roomPath), recipeSource("Describe the room", "[]", "{}",
		"load(\""+roomLibrary+"\", \"room\")\nreport(room())\n"))
	assertLedgerSuccess(t, f.call(t, "register", roomRecipe), f.current)
	pinned := readRecipeDocument(t, f.call(t, "show", roomRecipe), f.current.Project)
	requireOK(t, os.Remove(filepath.Join(f.root, roomPath)))
	requireOK(t, os.Remove(filepath.Join(f.root, "lib", "room.star")))
	writeRoomDetail(t, "unregistered live library")
	assertSavedRecipe(t, f, pinned)
	return pinned
}

func assertSavedRecipe(t *testing.T, f *stagePerformanceFixture, want recipeDocument) {
	t.Helper()
	got := readRecipeDocument(t, f.call(t, "show", roomRecipe), f.current.Project)
	if !reflect.DeepEqual(got, want) || len(got.Dependencies) != 2 {
		t.Errorf("saved recipe lost its exact source or transitive pins: %+v", got)
	}
	assertRecipeReports(t, f.call(t, "run", roomRecipe), f.current.Project, "frozen harbor")
}

func proposeSavedOptions(t *testing.T, f *stagePerformanceFixture) []frozenSummary {
	t.Helper()
	signal := f.fileIssue(t, f.take, "signal", 220, 250)
	f.choose(t, signal, "edit", "producer", "delegated")
	// Each option keeps two independently replayable windows.
	script := strings.Replace(frozenPauses, "candidate.propose()", "candidate.listen(600, 710)\n        candidate.propose()", 1)
	return readFrozenRun(t, f.call(t, "run", "--propose", saveScript(t, script)), f.current, f.now, 3)
}

func assertCopiedOptions(t *testing.T, parent, child *stagePerformanceFixture, options []frozenSummary, state string) []frozenSummary {
	t.Helper()
	copied := assertProposalCount(t, child.call(t, "proposals"), child.current, len(options))
	seen := make(map[string]bool)
	for _, option := range options {
		seen[option.ID] = true
	}
	for i, old := range options {
		fresh := copied[i]
		if fresh.ID == "" || seen[fresh.ID] || fresh.Label != old.Label || fresh.PreviewDigest != old.PreviewDigest ||
			fresh.ExpiresAt != old.ExpiresAt || fresh.Applicability != state {
			t.Fatalf("copy lost the local identity, applicability, expiry or digest of option %d: %+v -> %+v", i, old, fresh)
		}
		if state == "applicable" && fresh.Base != child.current.Revision {
			t.Errorf("applicable option %q is bound to %q, want child revision %q", fresh.Label, fresh.Base, child.current.Revision)
		}
		seen[fresh.ID] = true
		want := readFrozenChoice(t, parent.call(t, "show", old.ID), parent.current)
		got := readFrozenChoice(t, child.call(t, "show", fresh.ID), child.current)
		if !reflect.DeepEqual(got.frozenSummary, fresh) || got.Policy != want.Policy || got.Renderer != want.Renderer ||
			!reflect.DeepEqual(got.Source, want.Source) || !reflect.DeepEqual(got.Repairs, want.Repairs) {
			t.Errorf("copy lost frozen inputs or authority for %q: %+v", fresh.Label, got)
		}
		var originalOps, copiedOps any
		requireOK(t, json.Unmarshal(want.Operations, &originalOps))
		requireOK(t, json.Unmarshal(got.Operations, &copiedOps))
		if !reflect.DeepEqual(copiedOps, originalOps) {
			t.Errorf("copy changed the frozen operations for %q", fresh.Label)
		}
		var siblings []string
		for _, sibling := range copied {
			if sibling.ID != fresh.ID {
				siblings = append(siblings, sibling.ID)
			}
		}
		assertImpactSet(t, "child-local siblings", got.Siblings, siblings...)
		assertSavedWindows(t, got, pauseWindow(i), analysisSpan{600, 710})

		args := []string{"listen", got.ID}
		for j, window := range got.Windows {
			if len(args) == 0 {
				t.Fatalf("missing continuation to the next window of %q", got.Label)
			}
			original := parent.call(t, "listen", old.ID, "--part", fmt.Sprint(j+1))
			assertLedgerSuccess(t, original, parent.current)
			originalPart := assertListenInterval(t, original, window.Digest, reelRate, window.StartFrame, window.EndFrame)
			part := child.call(t, args...)
			assertLedgerSuccess(t, part, child.current)
			view := assertListenInterval(t, part, window.Digest, reelRate, window.StartFrame, window.EndFrame)
			if view.Label != window.Label {
				t.Errorf("copied window label = %q, want %q", view.Label, window.Label)
			}
			if !bytes.Equal(listenAudioURL(t, view.AudioURL), listenAudioURL(t, originalPart.AudioURL)) {
				t.Errorf("copied window %d of %q changed the frozen stereo WAV", j+1, got.Label)
			}
			args = view.NextArgs
		}
		if len(args) != 0 {
			t.Errorf("copy added playback after the final window of %q: %q", got.Label, args)
		}
	}
	return copied
}

func exportSavedAudition(t *testing.T, f *stagePerformanceFixture, ref string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "direct.wav")
	assertLedgerSuccess(t, f.call(t, "listen", ref, "--out", path), f.current)
	return mustReadSavedFile(t, path)
}

func assertSavedAudio(t *testing.T, f *stagePerformanceFixture, ref, digest string, want []int16) {
	t.Helper()
	result := f.call(t, "listen", ref, "--stereo")
	assertLedgerSuccess(t, result, f.current)
	audio := assertListenInterval(t, result, digest, reelRate, 0, len(want)/2)
	assertListenStereo(t, listenAudioURL(t, audio.AudioURL), want)
}

func withholdSavedEvidence(t *testing.T, path string) {
	t.Helper()
	held := filepath.Join(t.TempDir(), filepath.Base(path))
	requireOK(t, os.Rename(path, held))
	t.Cleanup(func() { requireOK(t, os.Rename(held, path)) })
}

func mustReadSavedFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	requireOK(t, err)
	return data
}

func savedMediaByDigest(t *testing.T, root, digest string) string {
	t.Helper()
	var match string
	requireOK(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		body, err := os.ReadFile(path)
		if err == nil && voiceSampleDigest(body) == digest {
			match = path
			return fs.SkipAll
		}
		return err
	}))
	if match == "" {
		t.Fatalf("no retained evidence with digest %s", digest)
	}
	return match
}

func assertCopyExcludes(t *testing.T, root string, excluded ...[]byte) {
	t.Helper()
	requireOK(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := os.ReadFile(path)
		for _, unwanted := range excluded {
			if bytes.Contains(body, unwanted) {
				t.Errorf("saved project included unrelated scratch material or credentials in %s", path)
			}
		}
		return err
	}))
}
