package evals_test

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func Test_CUE_068_SelectRefreshesCoverageApprovalsAndResume(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	var alternate recordingView
	f.current, alternate, _ = transcriptTake(t, f.current, "01", "second-reading", 1350, -4800)
	call := ledgerReopen(t, f)
	const script, voice = "script:01", "voice:dispatcher"
	for _, target := range []string{script, voice, f.take.Ref, f.take.Scene} {
		approveTarget(t, f.current, call, target)
	}
	report := func(take recordingView, end int) {
		t.Helper()
		assertLedgerSuccess(t, call(heardReviewArgs(take.Ref, take.Digest, "Heard this stretch of the reading.", 0, end)...), f.current)
	}
	report(f.take, f.take.DurationMS)
	const heardMS = 275
	report(alternate, heardMS)
	before := call("status", "01")
	assertReviewCoverageFields(t, before.body, f.take, "complete", f.take.Frames)
	document := showBookScene(t, f.current, f.take.Scene)
	observations := func() []reviewObservation {
		t.Helper()
		result := call("history", f.take.Ref)
		assertLedgerSuccess(t, result, f.current)
		var history struct{ Observations []reviewObservation }
		requireOK(t, json.Unmarshal(result.body, &history))
		return history.Observations
	}
	originalHistory := observations()
	if len(originalHistory) != 1 {
		t.Fatalf("expected the original take's heard report, got %+v", originalHistory)
	}
	decisions := readDecisions(t, f.current, call("history"))
	const reason = "The reply is clearer.\r\nKeep the pause before « light »."

	prior := f.current
	f.current = assertSceneWrite(t, prior, call(selectionArgs("01", alternate.Ref, prior.Revision, reason)...))
	reopened := call("status", "01")
	assertLedgerSuccess(t, reopened, f.current)
	assertReviewCoverageFields(t, reopened.body, alternate, "partial", heardMS*reviewRate/1000)
	var status struct{ Review []reviewCoverage }
	requireOK(t, json.Unmarshal(reopened.body, &status))
	if len(status.Review) != 1 {
		t.Errorf("scene review should contain only the active performance, got %+v", status.Review)
	}
	for _, target := range []string{script, voice} {
		want := readApproval(t, prior, before, target, "approved")
		if got := readApproval(t, f.current, reopened, target, "approved"); !reflect.DeepEqual(got, want) {
			t.Errorf("selecting another performance changed %s from %+v to %+v", target, want, got)
		}
	}
	readApproval(t, f.current, reopened, f.take.Scene, "stale")
	readApproval(t, f.current, reopened, alternate.Ref, "pending")
	assertDecisions(t, f.current, call("history"), decisions...)
	assertRecordingReport(t, f.current, "01", call("check", "01"), currentRecording("performance", alternate))
	assertBookDocument(t, f.current, f.take.Scene, document.sceneDocument, "--project", f.root)
	assertLedgerAudio(t, call("listen", f.take.Ref), f.take, f.pcm)
	if got := observations(); !slices.Equal(got, originalHistory) {
		t.Errorf("switching removed earlier listening evidence: %+v", got)
	}
	history := call("history", f.take.Scene)
	assertLedgerSuccess(t, history, f.current)
	assertWorkflowGuidance(t, history.body, "^"+regexp.QuoteMeta(reason)+"$")

	resume := call("next")
	assertLedgerSuccess(t, resume, f.current)
	var next struct {
		Uncovered reviewFrames `json:"uncovered"`
		NextArgs  []string     `json:"next_args"`
	}
	requireOK(t, json.Unmarshal(resume.body, &next))
	gap := reviewFrames{StartFrame: heardMS * reviewRate / 1000, EndFrame: alternate.Frames}
	if next.Uncovered != gap || !slices.Contains(next.NextArgs, "review") || !slices.Contains(next.NextArgs, alternate.Ref) {
		t.Fatalf("next must lead to the first uncovered interval %+v of %s, got %s", gap, alternate.Ref, resume.body)
	}
	page := readReviewPage(t, f.current, alternate, f.reopen(t, next.NextArgs...))
	if page.StartFrame > gap.StartFrame || page.EndFrame <= gap.StartFrame {
		t.Errorf("review page [%d, %d) misses the first uncovered frame %d", page.StartFrame, page.EndFrame, gap.StartFrame)
	}
}

func Test_CUE_068_SelectRejectsStaleBaseWrongInputsAndDamagedAudio(t *testing.T) {
	f := newNamedPerformanceFixture(t, 660)
	oldBase := f.current.Revision
	f.current = writeBookScene(t, f.current, "closing", f.revisedScript)
	// Matching bytes and script cannot make a take from another scene eligible.
	wav := pcm16WAV(reelRate, 2, f.secondPCM)
	path := filepath.Join(t.TempDir(), "second reading.wav")
	requireOK(t, os.WriteFile(path, wav, 0o644))
	var other recordingView
	f.current, other = importRecording(t, f.current, path, "closing", "performance", "closing-reading")
	requireOK(t, os.Remove(path))
	status := f.call("status", "01")
	for _, tc := range []struct{ name, ref, base, reason, code, subject string }{
		{"stale base", f.second.Ref, oldBase, "The revised line is clear.", "STALE_SCENE_BASE", f.first.Scene},
		{"earlier script", f.first.Ref, f.current.Revision, "Use the original reading.", "", ""},
		{"another scene", other.Ref, f.current.Revision, "Use the repeated signal.", "", ""},
		{"blank reason", f.second.Ref, f.current.Revision, " \t\r\n", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := snapshotTree(t, f.root)
			rejected := f.call(selectionArgs("01", tc.ref, tc.base, tc.reason)...)
			assertSwitchRejection(t, rejected, tc.code, tc.subject)
			assertEquivalentWorkflowResults(t, status, f.call("status", "01"))
			assertTree(t, f.root, before)
		})
	}
	t.Run("damaged candidate", func(t *testing.T) {
		t.Cleanup(damageRetainedRecording(t, f.root, wav))
		before := snapshotTree(t, f.root)
		assertSwitchRejection(t, f.call(selectionArgs("01", f.second.Ref, f.current.Revision, "Try the alternate reading.")...),
			"STALE_AUDIO_SOURCE", f.second.Ref)
		assertRecordingReport(t, f.current, "01", f.call("check", "01"),
			currentRecording("performance", f.first), currentRecording("chime", f.sound))
		assertTree(t, f.root, before)
	})
	t.Run("removed sound job", func(t *testing.T) {
		noChime := f.revisedScript
		noChime.Cues = noChime.Cues[1:]
		f.current = writeBookScene(t, f.current, "01", noChime, "--base", f.current.Revision)
		before := snapshotTree(t, f.root)
		assertSwitchRejection(t, f.call(selectionArgs("01", f.sound.Ref, f.current.Revision, "Bring the chime forward.")...), "", "")
		assertRecordingReport(t, f.current, "01", f.call("check", "01"), currentRecording("performance", f.first))
		assertTree(t, f.root, before)
	})
}

func Test_CUE_068_SelectLayeredSoundWithinItsJob(t *testing.T) {
	f := newNamedPerformanceFixture(t, 660)
	alternate, _ := f.importTake(t, "chime", "alternate-chime", 90, -8900)
	second := f.call(selectionArgs("01", alternate.Ref, f.current.Revision, "Use the softer chime under the reply.")...)
	f.current = assertSceneWrite(t, f.current, second)
	assertRecordingReport(t, f.current, "01", f.call("check", "01"),
		currentRecording("performance", f.first), currentRecording("chime", alternate))
	listedTake(t, f.catalog(t).Sound, f.sound, true)
}

func Test_CUE_069_RestoreRoundTripsTheEntireSceneAndOriginalAudio(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	firstDoc := readyScene(source)
	current = writeBookScene(t, current, "01", firstDoc)
	current, first, firstPCM := transcriptTake(t, current, "01", "first-reading", 930, 3900)
	call := func(args ...string) commandResult {
		return runRecordingCommand(t, append([]string{"--project", root}, args...)...)
	}
	const firstName, secondName = "Pier rehearsal", "Wheelhouse rehearsal"
	keep := func(name, ref, reason string) {
		t.Helper()
		assertLedgerSuccess(t, call("takes", "01", "--keep", name, ref, "--reason", reason), current)
	}
	keep(firstName, "current", "Keep the measured dispatch from the pier.")
	storyPath := filepath.Join(t.TempDir(), "wheelhouse.txt")
	writeStory(t, storyPath, "A radio call interrupted the final check in the wheelhouse.")
	secondSource := importStory(t, current, storyPath, "wheelhouse")
	secondDoc := dialogueScene(secondSource.Ref, spokenCue("watch", "dispatcher", "Wait until the next signal."))
	secondDoc.Title, secondDoc.Beat = "The Next Signal", "The dispatcher pauses the departure"
	secondDoc.Notes, secondDoc.Location = "Hold the silence after the reply.", "wheelhouse"
	secondDoc.Cues = append(secondDoc.Cues, sceneCue{ID: "hold", Kind: "pause", DurationMS: 280, Description: "Wait for the call."})
	current = writeBookScene(t, secondSource.projectIdentity, "01", secondDoc, "--base", secondSource.Revision)
	current, second, secondPCM := transcriptTake(t, current, "01", "second-reading", 1270, -7300)
	// Short refs are stable in this fixture's import order.
	keep(secondName, "t2", "Keep the wheelhouse version for comparison.")
	current = assertSceneWrite(t, current, call(selectionArgs("01", second.Ref, current.Revision, "Try the wheelhouse wording.")...))
	assertLedgerSuccess(t, call(heardReviewArgs(first.Ref, first.Digest, "Heard the pier reading in full.", 0, first.DurationMS)...), current)

	caller := t.TempDir()
	t.Chdir(caller)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	callerBefore := snapshotTree(t, caller)
	reopen := voiceSampleReopen(t, caller)
	call = func(args ...string) commandResult { return reopen(append([]string{"--project", root}, args...)...) }
	for _, version := range []struct {
		name, from string
		doc        sceneDocument
		take       recordingView
		pcm        []int16
		coverage   string
		frames     int
	}{
		{firstName, secondName, firstDoc, first, firstPCM, "complete", first.Frames},
		{secondName, firstName, secondDoc, second, secondPCM, "unknown", 0},
	} {
		current = assertSceneWrite(t, current, call("takes", "01", "--restore", version.name, "--from", version.from))
		assertBookDocument(t, current, version.take.Scene, version.doc, "--project", root)
		assertRecordingReport(t, current, "01", call("check", "01"), currentRecording("performance", version.take))
		status := call("status", "01")
		assertLedgerSuccess(t, status, current)
		assertReviewCoverageFields(t, status.body, version.take, version.coverage, version.frames)
		assertLedgerAudio(t, call("listen", version.take.Ref), version.take, version.pcm)
	}
	assertDecisions(t, current, call("history"))
	assertTree(t, caller, callerBefore)
}

func Test_CUE_069_RestoreRequiresMatchingCurrentScriptAndSelection(t *testing.T) {
	f := newNamedPerformanceFixture(t, 660)
	second := listedTake(t, f.catalog(t).Matching, f.second, true)
	const secondName = "second-light"
	f.keep(t, keptName, "current", keepReason)
	f.keep(t, secondName, second.Ref, "Keep the different wording.")
	before := snapshotTree(t, f.root)
	catalog := f.call("takes", "01")
	// The current raw selection identifies the first name, and the current
	// script identifies the second name. Neither alone is a valid --from.
	for _, req := range []struct{ name, from string }{
		{keptName, secondName},
		{secondName, keptName},
	} {
		result := f.call("takes", "01", "--restore", req.name, "--from", req.from)
		assertSwitchRejection(t, result, "", "")
		assertEquivalentWorkflowResults(t, catalog, f.call("takes", "01"))
		assertBookDocument(t, f.current, f.first.Scene, f.revisedScript, "--project", f.root)
		assertRecordingReport(t, f.current, "01", f.call("check", "01"),
			currentRecording("performance", f.first), currentRecording("chime", f.sound))
		assertTree(t, f.root, before)
	}
}

func Test_CUE_069_RestoreRequiresSavedNames(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	call := ledgerReopen(t, f)
	assertLedgerSuccess(t, call("takes", "01", "--keep", keptName, "current", "--reason", keepReason), f.current)
	before := snapshotTree(t, f.root)
	catalog := call("takes", "01")
	const missing = "unkept-script"
	for _, req := range []struct{ name, from string }{
		{missing, keptName},
		{keptName, missing},
	} {
		assertSwitchRejection(t, call("takes", "01", "--restore", req.name, "--from", req.from), "PERFORMANCE_NOT_FOUND", missing)
		assertEquivalentWorkflowResults(t, catalog, call("takes", "01"))
		assertTree(t, f.root, before)
	}
}

func Test_CUE_069_RestoreRejectsMissingDestinationScript(t *testing.T) {
	f := newNamedPerformanceFixture(t, 660)
	second := listedTake(t, f.catalog(t).Matching, f.second, true)
	const secondName = "second-light"
	const secondReason = "Keep the alternate wording."
	f.keep(t, keptName, "current", keepReason)
	f.keep(t, secondName, second.Ref, secondReason)
	f.current = assertSceneWrite(t, f.current,
		f.call(selectionArgs(namedScene, f.second.Ref, f.current.Revision, "Try the alternate in context.")...))
	assertRecordingReport(t, f.current, namedScene, f.call("check", namedScene),
		currentRecording("performance", f.second), currentRecording("chime", f.sound))

	// Remove only the historical script body. Both names and all recordings still exist.
	recoverScript := removeRetainedSceneScript(t, f.root, namedScene, f.firstScript)
	catalog := f.call("takes", namedScene)
	assertLedgerSuccess(t, catalog, f.current)
	var listed performanceCatalog
	requireOK(t, json.Unmarshal(catalog.body, &listed))
	destination := listedTake(t, listed.Earlier, f.first, true)
	current := listedTake(t, listed.Matching, f.second, true)
	if listed.Current != current.Ref ||
		!slices.Contains(destination.Names, performanceName{keptName, keepReason}) ||
		!slices.Contains(current.Names, performanceName{secondName, secondReason}) {
		t.Fatalf("fixture needs both saved names and the selected current performance, got %+v", listed)
	}
	status := f.call("status", namedScene)
	before := snapshotTree(t, f.root)
	args := []string{"takes", namedScene, "--restore", keptName, "--from", secondName}
	assertSwitchRejection(t, f.call(args...), "", "")
	assertEquivalentWorkflowResults(t, catalog, f.call("takes", namedScene))
	assertEquivalentWorkflowResults(t, status, f.call("status", namedScene))
	assertBookDocument(t, f.current, f.first.Scene, f.revisedScript, "--project", f.root)
	assertTree(t, f.root, before)

	// With the script restored, the exact same request can switch both inputs.
	recoverScript()
	f.current = assertSceneWrite(t, f.current, f.call(args...))
	assertBookDocument(t, f.current, f.first.Scene, f.originalScript, "--project", f.root)
	assertRecordingReport(t, f.current, namedScene, f.call("check", namedScene),
		currentRecording("performance", f.first), currentRecording("chime", f.sound))
}

// Use the catalog only for fault injection, targeting a revision observed through Cue.
func removeRetainedSceneScript(t *testing.T, root, scene, revision string) func() {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(root, ".cue", "catalog.sqlite"))
	requireOK(t, err)
	t.Cleanup(func() { requireOK(t, db.Close()) })

	var original string
	requireOK(t, db.QueryRow(`SELECT script FROM scene_documents WHERE scene_id = ? AND revision = ?`, scene, revision).Scan(&original))
	const update = `UPDATE scene_documents SET script = ? WHERE scene_id = ? AND revision = ?`
	_, err = db.Exec(update, nil, scene, revision)
	requireOK(t, err)
	return func() {
		t.Helper()
		_, err := db.Exec(update, original, scene, revision)
		requireOK(t, err)
	}
}

func Test_CUE_069_RestoreRejectsUnavailableDestinationAndAttachedSound(t *testing.T) {
	for _, name := range []string{"destination recording", "attached sound job"} {
		t.Run(name, func(t *testing.T) {
			f := newNamedPerformanceFixture(t, 660)
			second := listedTake(t, f.catalog(t).Matching, f.second, true)
			const secondName = "second-light"
			f.keep(t, keptName, "current", keepReason)
			f.keep(t, secondName, second.Ref, "Keep the alternate wording.")
			f.current = assertSceneWrite(t, f.current,
				f.call(selectionArgs("01", f.second.Ref, f.current.Revision, "Try the alternate in context.")...))
			restore := []string{"takes", "01", "--restore", keptName, "--from", secondName}
			ref := f.first.Ref
			var recoverAudio func()
			if name == "destination recording" {
				recoverAudio = damageRetainedRecording(t, f.root, pcm16WAV(reelRate, 2, f.firstPCM))
			} else {
				wav := retainedVoiceWAV(t, f.root, f.sound.Digest)
				recoverAudio = damageRetainedRecording(t, f.root, wav)
				ref = f.sound.Ref
			}
			before := snapshotTree(t, f.root)
			catalog := f.call("takes", "01")
			assertSwitchRejection(t, f.call(restore...), "STALE_AUDIO_SOURCE", ref)
			assertEquivalentWorkflowResults(t, catalog, f.call("takes", "01"))
			assertBookDocument(t, f.current, f.first.Scene, f.revisedScript, "--project", f.root)
			assertTree(t, f.root, before)
			recoverAudio()
			f.current = assertSceneWrite(t, f.current, f.call(restore...))
			assertRecordingReport(t, f.current, "01", f.call("check", "01"),
				currentRecording("performance", f.first), currentRecording("chime", f.sound))
		})
	}
}

func Test_CUE_068_ActiveEditBlocksSelectingAndRestoring(t *testing.T) {
	help := runRecordingCommand(t, "help", "review")
	if help.status == 0 && !hasGuidance(help.body, regexp.MustCompile(`\bedit:`)) {
		t.Skip("committed performance editing is a later change")
	}
	if help.status != 0 {
		t.Fatalf("review help failed: %s", help.body)
	}
	f := newReviewFixture(t, reviewRate+1)
	call := ledgerReopen(t, f)
	assertLedgerSuccess(t, call("takes", "01", "--keep", keptName, "current", "--reason", keepReason), f.current)
	doc := showBookScene(t, f.current, f.take.Scene).sceneDocument
	doc.Cues[1].Text = "Can you see the light beyond the breakwater?"
	f.current = writeBookScene(t, f.current, "01", doc, "--base", f.current.Revision)
	var selected, alternate recordingView
	f.current, selected, _ = transcriptTake(t, f.current, "01", "current-script-reading", 1000, 6300)
	f.current, alternate, _ = transcriptTake(t, f.current, "01", "current-script-alternate", 1000, -7400)
	f.current = assertSceneWrite(t, f.current, call(selectionArgs("01", selected.Ref, f.current.Revision, "Use the revised line.")...))
	const currentName = "breakwater-reading"
	assertLedgerSuccess(t, call("takes", "01", "--keep", currentName, "current", "--reason", "Save the untrimmed reading."), f.current)

	script := filepath.Join(t.TempDir(), "trim.star")
	writeStory(t, script, `scene = project.scene("01")
scene.set_edit(scene.edit.audio.clip(200, 800))
`)
	f.current = assertSceneWrite(t, f.current, call("run", "--apply", "--key", "trim-reading", "--reason", "Keep the middle of the reading.", script))
	status := call("status", "01")
	assertLedgerSuccess(t, status, f.current)
	var scene struct{ Review []reviewCoverage }
	requireOK(t, json.Unmarshal(status.body, &scene))
	if !slices.ContainsFunc(scene.Review, func(entry reviewCoverage) bool { return strings.HasPrefix(entry.Ref, "edit:") }) {
		t.Fatalf("fixture needs a committed active edit, got %s", status.body)
	}
	before := snapshotTree(t, f.root)
	catalog := call("takes", "01")
	for _, args := range [][]string{
		selectionArgs("01", alternate.Ref, f.current.Revision, "Try the untrimmed alternate."),
		{"takes", "01", "--restore", keptName, "--from", currentName},
	} {
		assertSwitchRejection(t, call(args...), "", "")
		assertEquivalentWorkflowResults(t, status, call("status", "01"))
		assertEquivalentWorkflowResults(t, catalog, call("takes", "01"))
		assertTree(t, f.root, before)
	}
}

func Test_CUE_068_SwitchHelpBypassesBrokenProject(t *testing.T) {
	t.Chdir(t.TempDir())
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, ".")
	help := runRecordingCommand(t, "help", "takes")
	assertEquivalentWorkflowResults(t, help, runRecordingCommand(t, "takes", "--help"))
	for _, result := range []commandResult{help, runRecordingCommand(t, "help")} {
		assertWorkflowGuidance(t, result.body, `\btakes\s+<?SCENE>?\s+--select\s+<?(?:TAKE|REF)>?\s+--base\s+<?REV>?\s+--reason\s+<?TEXT\b`)
		assertWorkflowGuidance(t, result.body, `\btakes\s+<?SCENE>?\s+--restore\s+<?NAME>?\s+--from\s+<?(?:CURRENT_NAME|NAME)\b`)
	}
	assertTree(t, ".", before)
}

func selectionArgs(scene, take, base, reason string) []string {
	return []string{"takes", scene, "--select", take, "--base", base, "--reason", reason}
}

func assertSwitchRejection(t *testing.T, result commandResult, code, subject string) {
	t.Helper()
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" || code != "" && result.Error.Code != code {
		t.Errorf("expected a switching diagnostic (code %q if specified), got %s", code, result.body)
	}
	if subject != "" {
		assertSceneErrorSubject(t, result, subject)
	}
}

// Replace the exact retained PCM while leaving its path and WAV structure intact.
func damageRetainedRecording(t *testing.T, root string, original []byte) func() {
	t.Helper()
	asset := storedRecording(t, root, original)
	info, err := os.Stat(asset)
	requireOK(t, err)
	mode := info.Mode().Perm()
	replace := func(body []byte) {
		t.Helper()
		requireOK(t, os.Chmod(asset, mode|0o200))
		requireOK(t, os.WriteFile(asset, body, mode))
		requireOK(t, os.Chmod(asset, mode))
	}
	damaged := slices.Clone(original)
	damaged[len(damaged)-1] ^= 1
	replace(damaged)
	return func() { replace(original) }
}
