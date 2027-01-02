package evals_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const (
	echoScene = `project.scene("08")`
	echoTake  = echoScene + `.take("echo")`
	bellTake  = authoringScene + `.take("bell")`
)

func matchingTakeProject(t *testing.T, description string) string {
	t.Helper()
	root := recoveryProject(t, "layered-scene@2", `
scene.effect("bell", description="A copper bell with a clear ring", id="bell", duration_ms=400)
`+addProgramScene("08", "")+fmt.Sprintf(`scene.effect("echo", description=%q, id="echo", duration_ms=400)`, description))
	dialogue, _ := recordingWAV(t, t.TempDir(), "dialogue.wav", 2, 48*450, 1600)
	commitRecording(t, root, "08", "performance", "echo-dialogue", dialogue)
	setOrderBudget(t, root, previewTime, 1000)
	return root
}

func matchingBellProject(t *testing.T) string {
	t.Helper()
	return matchingTakeProject(t, "A copper bell with a clear ring")
}

func reuseBellScript(source, id string) string {
	return fmt.Sprintf(`%s.reuse_take("echo", %s, id=%q)`, echoScene, takeExpression(source), id)
}

func matchingTakeState(t *testing.T, root string) json.RawMessage {
	t.Helper()
	const expr = `[project.revision, [take.ref for take in project.takes], ` + echoScene + `.selected_takes]`
	return evalAt[json.RawMessage](t, root, previewTime, expr)
}

func retainedRequest(take string) string {
	return `[` + take + `.request.digest, ` + take + `.request.job, ` + take + `.request.prompt]`
}

func Test_CUE_665_ReuseStagesLocalTakeWithOriginalVerifiedRecording(t *testing.T) {
	root := matchingBellProject(t)
	source := submitReusableRecording(t, root, bellRequests, "Record the original bell")
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "attest", "charge", source.reference(), "1000",
		"--reason", "Report the settled synthetic bell charge"))
	job := plannedReuseJob(t, root, "08", "echo")
	requireRecordingMatch(t, job, source.Take, "recorded", "matched")
	if job.Action != "reuse" {
		t.Fatalf("fixture must offer the verified bell before reusing it: %+v", job)
	}
	const historyExpr = `[order.summary() for order in project.orders]`
	orders := evalAt[json.RawMessage](t, root, previewTime, historyExpr)
	before := matchingTakeState(t, root)
	request := evalAt[json.RawMessage](t, root, previewTime, retainedRequest(takeExpression(source.Take)))
	destinationScript := evalAt[string](t, root, previewTime, echoScene+".script.text")
	audio := fixtureSpeech(t)
	wantDigest := bytesDigest(audio)
	wantTake, err := json.Marshal([]string{"take:reused-bell", "scene:08", "echo", destinationScript, wantDigest})
	requireOK(t, err)
	const facts = `[take.ref, take.scene, take.job, take.script, take.digest]`
	code := "take = " + reuseBellScript(source.Take, "reused-bell") + "\nreport(" + facts + ")\nreport(" + retainedRequest("take") + ")"
	_, output := preview(t, root, previewTime, code)
	assertScriptReports(t, output, string(wantTake), string(request))
	assertEqualJSON(t, matchingTakeState(t, root), before)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, historyExpr), orders)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 1000, 1000, 0, 0, 0)

	change := onlyChange(t, output)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep the matching bell in the second scene"))
	local := takeExpression("take:reused-bell")
	savedFacts := strings.ReplaceAll(facts, "take.", local+".")
	assertEqualJSON(t, evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", savedFacts)), wantTake)
	assertEqualJSON(t, evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", retainedRequest(local))), request)
	checkProviderTake(t, root, submittedPart{Take: "take:reused-bell"}, audio)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, historyExpr), orders)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 1000, 1000, 0, 0, 0)
}

func Test_CUE_666_ReusedTakesKeepSelectionsEditsAndApprovalsIndependent(t *testing.T) {
	root := matchingBellProject(t)
	source := submitReusableRecording(t, root, bellRequests, "Record the source bell")
	approveDecisionTargets(t, root, source.Take)
	requireDecisionDiagnostic(t, runRecordingScript(t, root, "", fmt.Sprintf(
		`%s.select_take("echo", %s)`, echoScene, takeExpression(source.Take))), "INVALID_RECORDING_JOB")

	commitIntake(t, root, reuseBellScript(source.Take, "first-echo"), "Use the first take for the echo")
	commitIntake(t, root, reuseBellScript(source.Take, "second-echo"), "Keep a distinct alternative for the echo")
	const selections = `[` + bellTake + `.ref, ` + echoTake + `.ref]`
	if got := evalAt[[]string](t, root, previewTime, selections); !slices.Equal(got, []string{source.Take, "take:first-echo"}) {
		t.Errorf("the first reuse must fill the empty selection and the second must preserve it, got %q", got)
	}
	if ledger := decisionLedger(t, root, previewTime); containsExactValue(ledger, "take:first-echo") {
		t.Errorf("source approval was carried into the destination take: %s", ledger)
	}
	approveDecisionTargets(t, root, "take:first-echo")

	const sourceEdit = authoringScene + `.track("bell").edit.audio.frames`
	sourceFrames := evalAt[int](t, root, previewTime, sourceEdit)
	commitIntake(t, root, "track = "+echoScene+`.track("echo")
track.set_edit(track.edit.audio.clip(0, 10))`, "Shorten only the echo track")
	editFrames := evalAt[[]int](t, root, previewTime, `[`+sourceEdit+`, `+echoScene+`.track("echo").edit.audio.frames]`)
	if !slices.Equal(editFrames, []int{sourceFrames, 480}) {
		t.Errorf("the echo edit changed the wrong track, got source and destination frames %v", editFrames)
	}
	commitIntake(t, root, echoScene+`.select_take("echo", project.take("second-echo"))`, "Switch only the echo selection")
	if got := evalAt[[]string](t, root, previewTime, selections); !slices.Equal(got, []string{source.Take, "take:second-echo"}) {
		t.Errorf("switching the echo must preserve the source selection, got %q", got)
	}
	requireApprovalState(t, root, source.Take, "approved")
	requireApprovalState(t, root, "take:first-echo", "approved")
	if ledger := decisionLedger(t, root, previewTime); containsExactValue(ledger, "take:second-echo") {
		t.Errorf("the new selection must not inherit the earlier take's approval: %s", ledger)
	}
}

func Test_CUE_667_ReuseRefusesInvalidSourcesAndDetectsStalePreviews(t *testing.T) {
	t.Run("mismatched request", func(t *testing.T) {
		root := matchingTakeProject(t, "A low thud against a wooden door")
		source := submitReusableRecording(t, root, bellRequests, "Record a different sound")
		rejectMatchingTake(t, root, source.Take)
	})

	t.Run("unverified import", func(t *testing.T) {
		root := matchingBellProject(t)
		source, _ := recordingWAV(t, t.TempDir(), "imported.wav", 2, 48*400, 1300)
		commitRecording(t, root, "07", "bell", "unverified-bell", source)
		rejectMatchingTake(t, root, "take:unverified-bell")
	})

	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprintf("source missing=%t", missing), func(t *testing.T) {
			root := matchingBellProject(t)
			source := submitReusableRecording(t, root, bellRequests, "Record audio for the stale preview")
			change := saveRecordingScript(t, root, "", reuseBellScript(source.Take, "saved-before-damage"))
			damageDeliveryOriginals(t, findRetainedAudio(t, root, fixtureSpeech(t)), missing)
			rejectMatchingTake(t, root, source.Take)
			before := matchingTakeState(t, root)
			scriptFailure(t, applyAt(t, root, previewTime, change.ID, "Try to apply with unavailable audio"), "STALE_AUDIO_SOURCE")
			assertEqualJSON(t, matchingTakeState(t, root), before)
		})
	}

	t.Run("destination request changed", func(t *testing.T) {
		root := matchingBellProject(t)
		source := submitReusableRecording(t, root, bellRequests, "Record the bell before redirection")
		change := saveRecordingScript(t, root, "", reuseBellScript(source.Take, "saved-before-redirection"))
		oldRequest := plannedReuseJob(t, root, "08", "echo").Digest
		commitIntake(t, root, "scene = "+echoScene+`
scene.set_script(scene.script.text.replace("A copper bell with a clear ring", "A muffled clang through a closed door"))`, "Redirect the echo sound")
		if current := plannedReuseJob(t, root, "08", "echo"); current.Digest == "" || current.Digest == oldRequest {
			t.Fatalf("the destination edit must change the request, got %+v", current)
		}
		before := matchingTakeState(t, root)
		scriptFailure(t, applyAt(t, root, previewTime, change.ID, "Try to apply the earlier request"), "STALE_CHANGE")
		assertEqualJSON(t, matchingTakeState(t, root), before)
	})
}

func rejectMatchingTake(t *testing.T, root, source string) {
	t.Helper()
	before := matchingTakeState(t, root)
	changes := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	result := runRecordingScript(t, root, "", reuseBellScript(source, "refused-reuse"))
	diagnostic := scriptFailure(t, result, "")
	detail := diagnostic.Subject + " " + diagnostic.Message + " " + diagnostic.Hint
	if !strings.Contains(detail, strings.TrimPrefix(source, "take:")) || !strings.Contains(detail, "echo") {
		t.Errorf("reuse refusal must identify source %s and job echo, got %s", source, result.body)
	}
	assertEqualJSON(t, matchingTakeState(t, root), before)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), changes)
}

func Test_CUE_668_NextOffersRunnableReuseBeforeRequestingAnExternalFile(t *testing.T) {
	root := matchingBellProject(t)
	source := submitReusableRecording(t, root, bellRequests, "Record the verified bell for next")
	setEditorialPolicy(t, root, "consultative")
	before := matchingTakeState(t, root)
	result, next := readNext(t, root, "scene:08")
	input := next.Script + " " + strings.Join(next.NextArgs, " ")
	if !strings.Contains(input, strings.TrimPrefix(source.Take, "take:")) {
		t.Fatalf("next must supply the verified source take %s to the script: %s", source.Take, result.body)
	}
	change := onlyChange(t, decodePreview(t, runFilledNextStep(t, root, next, func(string) string { return "guided-echo" }, "")))
	assertEqualJSON(t, matchingTakeState(t, root), before)
	if len(change.Needs) != 0 {
		scriptFailure(t, applyAt(t, root, previewTime, change.ID, "Try without the reported choice"), "RUN_AUTHORITY_REQUIRED")
		assertEqualJSON(t, matchingTakeState(t, root), before)
		successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, change.ID, "choose", "The producer chooses the guided reuse"))
	}
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep the guided reuse after review"))
	selected := evalValue[string](t, callInNewProcess(t, root, previewTime, "eval", echoTake+".ref"))
	if selected == "" || selected == source.Take {
		t.Fatalf("the guided reuse must select a new local take, got %q", selected)
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, retainedRequest(echoTake)),
		evalAt[json.RawMessage](t, root, previewTime, retainedRequest(takeExpression(source.Take))))
	placement := saveRecordingScript(t, root, "", "scene = "+echoScene+`
scene.place(scene.track("echo"), id="echo-position", at_ms=150)`)
	if len(placement.Needs) != 0 {
		successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, placement.ID, "choose", "The producer chooses the echo position"))
	}
	receiptOf(t, applyAt(t, root, previewTime, placement.ID, "Place the selected echo after reuse"))
	report := successJSON[struct {
		Scene string
		Jobs  []struct {
			Job string
			recordingJobState
		}
	}](t, callInNewProcess(t, root, previewTime, "check", "scene:08"))
	if report.Scene != "scene:08" || !slices.ContainsFunc(report.Jobs, func(job struct {
		Job string
		recordingJobState
	}) bool {
		return job.Job == "echo" && job.Status == "usable" && job.Take == selected
	}) {
		t.Errorf("checking the second scene must report its reused recording as usable, got %+v", report)
	}
}

func Test_CUE_668_NextDoesNotUsePendingRequestsAsRecordings(t *testing.T) {
	root := matchingBellProject(t)
	order := createOrder(t, root, previewTime, bellRequests, "Send the bell request without receiving audio")
	authorizeSubmit(t, root, order, 1000)
	result := submitAt(t, root, order, previewTime, func(req *http.Request) (*http.Response, error) {
		if _, err := speechRequest(req); err != nil {
			t.Error(err)
			return nil, err
		}
		return nil, io.ErrUnexpectedEOF
	})
	orderSubmittedParts(t, result, false)
	job := plannedReuseJob(t, root, "08", "echo")
	if job.Action != "pending" || job.RequestTake != "" {
		t.Fatalf("fixture must have an unsettled matching request with no take: %+v", job)
	}
	response, next := readNext(t, root, "scene:08")
	if strings.Contains(next.Script, "reuse_take") {
		t.Errorf("next offered an unavailable recording from a pending request: %s", response.body)
	}
}
