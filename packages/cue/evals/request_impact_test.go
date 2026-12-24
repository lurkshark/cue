package evals_test

import (
	"encoding/base64"
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type requestImpactView struct {
	impactView
	AffectedVoices []string                 `json:"affected_voices"`
	Recordings     []requestImpactRecording `json:"recordings"`
}

type requestImpactRecording struct {
	impactRecording
	BeforeRequestDigest string `json:"before_request_digest"`
	AfterRequestDigest  string `json:"after_request_digest"`
}

func Test_CUE_172_ListeningSampleAndLocalEditPreserveCompiledRequests(t *testing.T) {
	f := newSeedScene(t)
	f.permit(t, "pilot")
	f.permit(t, "dispatcher")
	f.writeScene(t)
	call := func(args ...string) commandResult { return runStrategyCommand(t, "", args...) }
	take, _ := importReuseTake(t, &f.current, "01", "performance", "local-performance", 3800)
	before := readPlannedRequestDigests(t, f.current, call("plan", "01"))
	f.listening(t, "pilot")
	if after := readPlannedRequestDigests(t, f.current, call("plan", "01")); !maps.Equal(before, after) {
		t.Errorf("listening attachment changed request digests from %v to %v", before, after)
	}

	const edit = `scene = project.scene("01")
scene.set_edit(scene.edit.audio.remove(4, 8))
report(project.impact().summary())
report([request.summary() for request in production.compile(scene)])`
	preview := runStrategyCommand(t, edit, "run", "-")
	assertProjectResult(t, preview, f.current)
	reports := authoringReports(t, preview, 2)
	var staged requestImpactView
	var compiled []layeredJob
	requireOK(t, json.Unmarshal(reports[0], &staged))
	requireOK(t, json.Unmarshal(reports[1], &compiled))
	assertImpactSet(t, "edit impact scenes", staged.AffectedScenes, take.Scene)
	if len(compiled) != len(before) {
		t.Errorf("edit preview compiled %d jobs, want %d", len(compiled), len(before))
	}
	for id, row := range indexLayeredJobs(t, compiled) {
		if row.RequestDigest != before[id] {
			t.Errorf("edit preview changed %s request from %q to %q", id, before[id], row.RequestDigest)
		}
	}
	for _, row := range staged.Recordings {
		if row.BeforeRequestDigest != row.AfterRequestDigest {
			t.Errorf("local edit reported a request change: %+v", row)
		}
	}
	f.current = assertSceneWrite(t, f.current, runStrategyCommand(t, edit,
		workingApplyArgs("shorten-pause", "Shorten a pause in the local reading.", "-")...))
	if after := readPlannedRequestDigests(t, f.current, call("plan", "01")); !maps.Equal(before, after) {
		t.Errorf("committed edit changed request digests from %v to %v", before, after)
	}
	assertReusePlayback(t, f.current, take)
}

func Test_CUE_172_GenerationAttachmentImpactAndWithdrawalFollowSpeakingRoles(t *testing.T) {
	f := newSeedScene(t)
	f.permit(t, "pilot")
	f.permit(t, "dispatcher")
	f.permit(t, "reader")
	f.writeScene(t)
	f.current = writeBookScene(t, f.current, "return", dialogueScene(f.doc.Source,
		spokenCue("return", "pilot", "Carry the light back to the pier.")))
	f.current = writeBookScene(t, f.current, "interlude", dialogueScene(f.doc.Source,
		spokenCue("interlude", "reader", "The tide is turning.")))
	call := func(args ...string) commandResult { return runStrategyCommand(t, "", args...) }
	scenes := []string{"01", "return", "interlude"}
	takes := make(map[string]recordingView, len(scenes))
	before := make(map[string]string, len(scenes))
	for i, scene := range scenes {
		take, _ := importReuseTake(t, &f.current, scene, "performance", scene+"-reading", int16(2100+i*1700))
		takes[scene] = take
		before[scene] = f.job(t, "plan", scene).RequestDigest
	}
	for _, voice := range []string{"pilot", "dispatcher", "reader"} {
		approveTarget(t, f.current, call, "voice:"+voice)
	}
	for _, scene := range scenes {
		take := takes[scene]
		assertLedgerSuccess(t, call(heardReviewArgs(take.Ref, take.Digest, "Heard the entire reading.", 0, take.DurationMS)...), f.current)
		for _, target := range []string{"script:" + scene, take.Ref, take.Scene} {
			approveTarget(t, f.current, call, target)
		}
	}
	priorStatus := call("status")
	prior := f.current
	// An alternate recording on disk is permitted specifically for the pilot.
	f.inputs["pilot"] = filepath.Join(t.TempDir(), "alternate-pilot.wav")
	writeSeedWAV(t, f.inputs["pilot"], 6200)
	replace := call("reference", f.inputs["pilot"], "--voice", "pilot", "--purpose", "generation", "--permit-generation")
	f.current = assertSceneWrite(t, f.current, replace)
	impact := readRequestImpact(t, f.current, replace)
	assertImpactSet(t, "attachment impact voices", impact.AffectedVoices, "voice:pilot")
	assertImpactSet(t, "attachment impact scenes", impact.AffectedScenes, "scene:01", "scene:return")
	assertImpactSet(t, "attachment listening", impact.Listening, impactJob{"scene:01", "performance"}, impactJob{"scene:return", "performance"})
	if len(impact.Recordings) != 2 {
		t.Errorf("pilot attachment must affect exactly the two dependent recordings, got %+v", impact.Recordings)
	}
	stale := []string{"voice:pilot", "scene:01", "scene:return"}
	// The imported takes have no receipt linking them to the old attachment.
	otherTargets := slices.DeleteFunc(slices.Clone(impact.StaleDecisions), func(target string) bool {
		return target == takes["01"].Ref || target == takes["return"].Ref
	})
	assertImpactSet(t, "attachment stale voice and scene decisions", otherTargets, stale...)
	afterStatus := call("status")
	assertRequestApprovalChanges(t, prior, f.current, priorStatus, afterStatus, stale,
		[]string{"voice:dispatcher", "voice:reader", "script:01", "script:return", "script:interlude", takes["interlude"].Ref, "scene:interlude"})
	after := make(map[string]string, len(scenes))
	for _, scene := range scenes {
		after[scene] = f.job(t, "plan", scene).RequestDigest
		if (after[scene] == before[scene]) != (scene == "interlude") {
			t.Errorf("attachment changes only dependent requests, %s had %q and now has %q", scene, before[scene], after[scene])
		}
		if scene != "interlude" {
			assertRequestDelta(t, impact, "scene:"+scene, takes[scene].Ref, "performance", before[scene], after[scene])
		}
	}

	request := exportReuseRequests(t, f.current, "01")["performance"]
	// Keep the advertised attachment digest but change the supplied WAV data.
	var compiled seedJob
	requireOK(t, json.Unmarshal(request, &compiled))
	if len(compiled.References) < 2 {
		t.Fatal("fixture needs the two exported generation attachments")
	}
	ref := &compiled.References[0]
	ref.Data = base64.StdEncoding.EncodeToString(pcm16WAV(48000, 1, []int16{3000, -3000}))
	take := takes["01"]
	receipt := receiptForRequest(t, request, take)
	invalid := receipt
	invalid.Request = replaceReceiptField(t, request, "references", compiled.References)
	assertReuseReceiptRejected(t, bindReuseReceipt(t, take, invalid), take)
	f.current = requireReuseReceipt(t, f.current, take, receipt)
	matched := readReuseJobs(t, f.current, call("plan", "01"))["performance"]
	assertReuseJob(t, matched, "matched", take.Ref)
	assertHistoricalReuseReceipt(t, f.current, take, matched.RequestDigest, receipt)

	withdraw := call("reference", "--voice", "pilot", "--withdraw-generation", "--base", f.current.Revision,
		"--reason", "Permission for new generation has ended.")
	f.current = assertSceneWrite(t, f.current, withdraw)
	withdrawal := readRequestImpact(t, f.current, withdraw)
	assertImpactSet(t, "withdrawal impact scenes", withdrawal.AffectedScenes, "scene:01", "scene:return")
	assertImpactSet(t, "withdrawal impact voices", withdrawal.AffectedVoices, "voice:pilot")
	for _, scene := range []string{"01", "return"} {
		assertRequestDelta(t, withdrawal, "scene:"+scene, takes[scene].Ref, "performance", after[scene], "")
		blocked := call("plan", scene)
		assertPlaybackFailure(t, blocked, "GENERATION_REFERENCE_REQUIRED")
		assertSceneErrorSubject(t, blocked, "pilot")
		checked := call("check", scene)
		assertRecordingReport(t, f.current, scene, checked, currentRecording("performance", takes[scene]))
		row := readReuseJobs(t, f.current, checked)["performance"]
		if row.RequestStatus == "matched" || row.RequestTake != "" {
			t.Errorf("withdrawn attachment still authorizes a request for %s: %+v", scene, row)
		}
	}
	if got := f.job(t, "plan", "interlude").RequestDigest; got != before["interlude"] {
		t.Errorf("withdrawal changed unrelated interlude request: %s", got)
	}
	assertHistoricalReuseReceipt(t, f.current, take, matched.RequestDigest, receipt)
	for _, take := range takes {
		assertReusePlayback(t, f.current, take)
	}
}

func Test_CUE_173_PronunciationPreviewPredictsOneChangedRequestAndFourReusableJobs(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	// Four independent generated sound jobs. No imported score in this scene.
	f.doc.Cues[6] = sceneCue{ID: "hull", Kind: "sfx", Description: "A hull knocks against the glass harbor pier", DurationMS: 550}
	f.writeScene(t)
	call := func(args ...string) commandResult { return runStrategyCommand(t, "", args...) }
	jobIDs := []string{"performance", "tide", "ring", "door", "hull"}
	takes := make(map[string]recordingView, len(jobIDs))
	for i, job := range jobIDs {
		take, _ := importReuseTake(t, &f.current, "01", job, "selected-"+job, int16(1700+i*1300))
		takes[job] = take
		assertLedgerSuccess(t, call(heardReviewArgs(take.Ref, take.Digest, "Heard the selected recording.", 0, take.DurationMS)...), f.current)
	}
	for _, target := range []string{"voice:pilot", "voice:dispatcher", "script:01"} {
		approveTarget(t, f.current, call, target)
	}
	for _, job := range jobIDs {
		approveTarget(t, f.current, call, takes[job].Ref)
	}
	approveTarget(t, f.current, call, "scene:01")

	before, beforeResult := readPlannedRequestDigests(t, f.current, call("plan", "01")), call("status", "01")
	prior := f.current
	tree := snapshotTree(t, f.root)
	set := []string{"terms", "--set", dramaTerm, dramaReading}
	preview := call(set...)
	impact := readRequestImpact(t, f.current, preview)
	previewLines := readGlossaryPreview(t, preview)
	if len(previewLines.Changes) != 1 || previewLines.Changes[0].glossaryLine != (glossaryLine{"scene:01", "open", "pilot"}) ||
		dramaSpokenText(previewLines.Changes[0].After) != strings.ReplaceAll(dramaOpening, dramaTerm, dramaReading) {
		t.Errorf("expected the changed place name in the opening reading, got %+v", previewLines)
	}
	stale := []string{"script:01", takes["performance"].Ref, "scene:01"}
	retained := []string{"voice:pilot", "voice:dispatcher", takes["tide"].Ref, takes["ring"].Ref, takes["door"].Ref, takes["hull"].Ref}
	assertImpactSet(t, "pronunciation stale decisions", impact.StaleDecisions, stale...)
	assertImpactSet(t, "retained sound and voice approvals", impact.RetainedApprovals, retained...)
	assertImpactSet(t, "pronunciation listening", impact.Listening, impactJob{"scene:01", "performance"})
	assertEquivalentWorkflowResults(t, beforeResult, call("status", "01"))
	assertTree(t, f.root, tree)

	f.current = assertSceneWrite(t, f.current, call(append(set, "--apply", "--base", prior.Revision)...))
	after := readPlannedRequestDigests(t, f.current, call("plan", "01"))
	assertPronunciationRequestDeltas(t, impact, takes, jobIDs, before, after)
	assertRequestApprovalChanges(t, prior, f.current, beforeResult, call("status", "01"), stale, retained)
	assertBookDocument(t, f.current, "scene:01", f.doc)

	tree = snapshotTree(t, f.root)
	remove := call("terms", "--remove", dramaTerm)
	removal := readRequestImpact(t, f.current, remove)
	assertPronunciationRequestDeltas(t, removal, takes, jobIDs, after, before)
	assertImpactSet(t, "removal retains sound and voice approvals", removal.RetainedApprovals, retained...)
	assertImpactSet(t, "removal listening", removal.Listening, impactJob{"scene:01", "performance"})
	assertTree(t, f.root, tree)

	// All four unchanged requests resolve to retained takes when receipts exist.
	requests := exportReuseRequests(t, f.current, "01")
	for _, job := range jobIDs[1:] {
		f.current = requireReuseReceipt(t, f.current, takes[job], receiptForRequest(t, requests[job], takes[job]))
	}
	checked := readReuseJobs(t, f.current, call("check", "01"))
	for _, job := range jobIDs[1:] {
		assertReuseJob(t, checked[job], "matched", takes[job].Ref)
		if checked[job].RequestDigest != before[job] || checked[job].Take != takes[job].Ref || checked[job].Status != "usable" {
			t.Errorf("expected the original reusable and selected sound job, got %+v", checked[job])
		}
	}
}

func Test_CUE_173_IdenticalSpokenResultPreservesRequestsAndApprovals(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.writeScene(t)
	call := func(args ...string) commandResult { return runStrategyCommand(t, "", args...) }
	approveTarget(t, f.current, call, "script:01")
	before := f.plan(t)
	status := call("status", "01")
	prior := f.current
	tree := snapshotTree(t, f.root)
	set := []string{"terms", "--set", dramaTerm, dramaTerm}
	preview := call(set...)
	impact := readRequestImpact(t, f.current, preview)
	assertImpactSet(t, "no affected scenes", impact.AffectedScenes)
	assertImpactSet(t, "no stale decisions", impact.StaleDecisions)
	assertImpactSet(t, "no listening work", impact.Listening)
	if len(readGlossaryPreview(t, preview).Changes) != 0 {
		t.Errorf("identity reading unexpectedly changes spoken text: %s", preview.body)
	}
	assertTree(t, f.root, tree)
	f.current = assertSceneWrite(t, f.current, call(append(set, "--apply", "--base", prior.Revision)...))
	assertLayeredDigestChanges(t, before, f.plan(t))
	assertRequestApprovalChanges(t, prior, f.current, status, call("status", "01"), nil, []string{"script:01"})
}

func Test_CUE_173_SplitActingTagBlocksPronunciationBeforeApplying(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.writeScene(t)
	other := dialogueScene(f.doc.Source, spokenCue("cross", "pilot", "Cross the glass harbor."))
	other.Turns[0].Delivery = "Cross the glass [whisper] harbor."
	f.current = writeBookScene(t, f.current, "crossing", other)
	call := func(args ...string) commandResult { return runStrategyCommand(t, "", args...) }
	before := readPlannedRequestDigests(t, f.current, call("plan", "crossing"))
	tree := snapshotTree(t, f.root)
	set := []string{"terms", "--set", dramaTerm, dramaReading}
	preview := call(set...)
	impact := readRequestImpact(t, f.current, preview)
	lines := readGlossaryPreview(t, preview)
	blocked := glossaryLine{"scene:crossing", "cross", "pilot"}
	if len(lines.Blocked) != 1 || lines.Blocked[0].glossaryLine != blocked || strings.TrimSpace(lines.Blocked[0].Reason) == "" {
		t.Errorf("the preview must identify the turn with the split phrase, got %+v", lines)
	}
	for _, row := range impact.Recordings {
		if row.Scene == blocked.Scene && row.Job == "performance" && row.AfterRequestDigest != "" {
			t.Errorf("blocked turn cannot have a proposed compiled request: %+v", row)
		}
	}
	assertPlaybackFailure(t, call(append(set, "--apply", "--base", f.current.Revision)...), "READING_BLOCKED")
	if after := readPlannedRequestDigests(t, f.current, call("plan", "crossing")); !maps.Equal(after, before) {
		t.Errorf("blocked reading changed compiled requests from %v to %v", before, after)
	}
	assertTree(t, f.root, tree)
}

func readRequestImpact(t *testing.T, current projectIdentity, result commandResult) requestImpactView {
	t.Helper()
	assertProjectResult(t, result, current)
	var body struct{ Impact *requestImpactView }
	requireOK(t, json.Unmarshal(result.body, &body))
	if body.Impact == nil {
		t.Errorf("expected request and review impact, got %s", result.body)
		return requestImpactView{}
	}
	return *body.Impact
}

func readPlannedRequestDigests(t *testing.T, current projectIdentity, result commandResult) map[string]string {
	t.Helper()
	assertProjectResult(t, result, current)
	digests := map[string]string{}
	for id, row := range readReuseJobs(t, current, result) {
		if row.RequestDigest == "" {
			t.Errorf("compiled job %s is missing a request digest", id)
		}
		digests[id] = row.RequestDigest
	}
	return digests
}

func assertRequestDelta(t *testing.T, impact requestImpactView, scene, take, job, before, after string) {
	t.Helper()
	var found []requestImpactRecording
	for _, row := range impact.Recordings {
		if row.impactJob == (impactJob{scene, job}) {
			found = append(found, row)
		}
	}
	if len(found) != 1 || found[0].Take != take || found[0].BeforeRequestDigest != before || found[0].AfterRequestDigest != after {
		t.Errorf("%s %s should identify %s and request digests %q → %q, got %+v", scene, job, take, before, after, found)
	}
}

func assertPronunciationRequestDeltas(t *testing.T, impact requestImpactView, takes map[string]recordingView, jobs []string, before, after map[string]string) {
	t.Helper()
	assertImpactSet(t, "affected pronunciation scene", impact.AffectedScenes, "scene:01")
	if len(impact.Recordings) != len(jobs) || len(before) != len(jobs) || len(after) != len(jobs) {
		t.Errorf("expected one performance and four isolated sound requests, got impact=%+v, before=%v, after=%v", impact.Recordings, before, after)
	}
	for _, job := range jobs {
		if (before[job] != after[job]) != (job == "performance") {
			t.Errorf("only the performance request should change, %s had %q and now has %q", job, before[job], after[job])
		}
		assertRequestDelta(t, impact, "scene:01", takes[job].Ref, job, before[job], after[job])
	}
}

func assertRequestApprovalChanges(t *testing.T, prior, current projectIdentity, before, after commandResult, stale, retained []string) {
	t.Helper()
	for _, target := range stale {
		was := readApproval(t, prior, before, target, "approved")
		now := readApproval(t, current, after, target, "stale")
		if was.Token == now.Token {
			t.Errorf("changed target %s retained the prior approval token", target)
		}
	}
	for _, target := range retained {
		was := readApproval(t, prior, before, target, "approved")
		now := readApproval(t, current, after, target, "approved")
		if was.Token != now.Token {
			t.Errorf("unchanged target %s lost its approval token", target)
		}
	}
}

func assertHistoricalReuseReceipt(t *testing.T, current projectIdentity, take recordingView, requestDigest string, receipt reuseReceipt) {
	t.Helper()
	result := runStrategyCommand(t, "", "history", take.Ref)
	assertProjectResult(t, result, current)
	var history struct {
		Receipts []struct {
			RequestDigest string `json:"request_digest"`
			Provider      string `json:"provider"`
			AudioDigest   string `json:"audio_sha256"`
		} `json:"receipts"`
	}
	requireOK(t, json.Unmarshal(result.body, &history))
	if len(history.Receipts) != 1 || history.Receipts[0].RequestDigest != requestDigest || history.Receipts[0].Provider != receipt.Provider ||
		history.Receipts[0].AudioDigest != take.Digest {
		t.Errorf("history must retain the validated receipt for %s, got %s", take.Ref, result.body)
	}
}
