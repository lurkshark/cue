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

const (
	decisionScene    = "scene:07"
	decisionScript   = "script:07"
	decisionVoice    = "voice:keeper"
	decisionTake     = "take:keeper"
	decisionsExpr    = "project.decisions"
	approvalsExpr    = "project.approvals"
	decisionLineEdit = authoringScene + `.line("opening").set_text("The lantern stopped moving.")`
)

func stageDecision(target, verdict, reason string) string {
	return fmt.Sprintf("project.decide(%q, %q, %q)", target, verdict, reason)
}

func attestDecisionArgs(target, verdict, reason string, options ...string) []string {
	return append([]string{"attest", "decision", target, verdict, "--reason", reason}, options...)
}

func attestDecision(t *testing.T, root string, now time.Time, target, verdict, reason string, options ...string) commandResult {
	t.Helper()
	return callScript(t, root, "", now, "", attestDecisionArgs(target, verdict, reason, options...)...)
}

func setEditorialPolicy(t *testing.T, root, mode string) {
	t.Helper()
	result := attestDecision(t, root, previewTime, "policy", mode, "The producer requested "+mode+" editorial policy")
	successJSON[json.RawMessage](t, result)
}

func requireEditorialPolicy(t *testing.T, root, want string) {
	t.Helper()
	result := callInNewProcess(t, root, previewTime, "next")
	next := successJSON[struct {
		Policy string `json:"policy"`
	}](t, result)
	if next.Policy != want {
		t.Errorf("cue next reported policy %q, want %q: %s", next.Policy, want, result.body)
	}
}

func decisionLedger(t *testing.T, root string, now time.Time) json.RawMessage {
	t.Helper()
	return evalAt[json.RawMessage](t, root, now, decisionsExpr)
}

func policyRecordingProject(t *testing.T) string {
	t.Helper()
	root := recordingProject(t, "integrated-scene@2", "")
	path, _ := recordingWAV(t, t.TempDir(), "performance.wav", 2, 48*150, 1300)
	commitRecording(t, root, "07", "performance", "keeper", path)
	return root
}

func approveDecisionTargets(t *testing.T, root string, targets ...string) {
	t.Helper()
	var decisions []string
	for _, target := range targets {
		decisions = append(decisions, stageDecision(target, "approve", "Approve "+target))
	}
	commitIntake(t, root, strings.Join(decisions, "\n"), "Record the agent's approvals")
}

func requireApprovalState(t *testing.T, root, target, want string) {
	t.Helper()
	approvals := evalAt[[]struct{ Target, State, Status string }](t, root, previewTime, approvalsExpr)
	for _, approval := range approvals {
		if approval.Target == target {
			state := approval.State
			if state == "" {
				state = approval.Status
			}
			if state != want {
				t.Errorf("approval for %s is %q, want %q", target, state, want)
			}
			return
		}
	}
	t.Errorf("the approval ledger has no entry for %s: %+v", target, approvals)
}

func requireDecisionDiagnostic(t *testing.T, result commandResult, code string, refs ...string) {
	t.Helper()
	failure := scriptFailure(t, result, code)
	if failure.Code == "USAGE" {
		t.Fatalf("valid decision syntax returned USAGE: %s", result.body)
	}
	detail := strings.ToLower(string(result.body))
	for _, ref := range refs {
		if !strings.Contains(detail, strings.ToLower(ref)) {
			t.Errorf("diagnostic must identify %q, got %s", ref, result.body)
		}
	}
}

func Test_CUE_509_NextReportsDelegatedPolicyForAFreshProject(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireEditorialPolicy(t, root, "delegated")
}

func Test_CUE_509_DefaultPolicyAndTransitionsPreserveWorkAndDecisions(t *testing.T) {
	root := policyRecordingProject(t)
	requireEditorialPolicy(t, root, "delegated")
	change := saveRecordingScript(t, root, "", decisionLineEdit)
	if len(change.Needs) != 0 {
		t.Fatalf("default delegated policy should allow edits to recorded scenes, got %s", change.Needs)
	}
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Edit under the initial policy"))
	const reason = "Keep the daughter's timing in the first reading"
	commitIntake(t, root, stageDecision(decisionTake, "note", reason), "Save production notes")
	const work = "[" + authoringScene + ".script.text, " + selectedPerformance + ".digest]"
	before := evalAt[json.RawMessage](t, root, previewTime, work)

	for _, mode := range []string{"consultative", "autonomous", "delegated"} {
		setEditorialPolicy(t, root, mode)
		requireEditorialPolicy(t, root, mode)
		assertEqualJSON(t, evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", work)), before)
		ledger := decisionLedger(t, root, previewTime)
		if !containsExactValue(ledger, reason) {
			t.Errorf("changing policy to %s lost the earlier note: %s", mode, ledger)
		}
		edited := saveRecordingScript(t, root, "", authoringScene+`.line("opening").set_text("Walk toward the light.")`)
		if (len(edited.Needs) > 0) != (mode == "consultative") {
			t.Errorf("recorded scene under %s has needs %s", mode, edited.Needs)
		}
	}
	for _, result := range []commandResult{
		attestDecision(t, root, previewTime, "policy", "consultative", "Try an actor override", "--actor", "agent"),
		attestDecision(t, root, previewTime, "policy", "consultative", "   "),
		attestDecision(t, root, previewTime, "policy", "unrecognized", "An unsupported mode"),
		callScript(t, root, "", previewTime, "", "answer", "editorial_policy=consultative", "--reason", "An obsolete route"),
	} {
		scriptFailure(t, result, "")
	}
	requireEditorialPolicy(t, root, "delegated")
	after := saveRecordingScript(t, root, "", authoringScene+`.line("opening").set_text("Signal after the rain.")`)
	if len(after.Needs) != 0 {
		t.Errorf("a rejected policy request changed the delegated mode: %s", after.Needs)
	}
}

func Test_CUE_510_ApprovalRequiresOneUsableTargetAndItsUpstreamApprovals(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", `
draft = project.add_scene("08", title="An incomplete scene", source=story)
draft.say(voice, "Wait for me.", id="entrance")`)
	requireDecisionDiagnostic(t, attestDecision(t, root, previewTime, "script:08", "approve", "Try the draft"), "", "script:08", "beat")
	path, original := recordingWAV(t, t.TempDir(), "needed.wav", 2, 48*140, 2000)
	requireDecisionDiagnostic(t, attestDecision(t, root, previewTime, decisionScene, "approve", "Try without the script approval"), "", decisionScene, decisionScript)
	approveDecisionTargets(t, root, decisionScript)
	requireDecisionDiagnostic(t, attestDecision(t, root, previewTime, decisionScene, "approve", "Try without the voice approval"), "", decisionScene, decisionVoice)
	approveDecisionTargets(t, root, decisionVoice)
	requireDecisionDiagnostic(t, attestDecision(t, root, previewTime, decisionScene, "approve", "Try without audio"), "", decisionScene, "performance")
	commitRecording(t, root, "07", "performance", "keeper", path)
	requireDecisionDiagnostic(t, attestDecision(t, root, previewTime, decisionScene, "approve", "Try without take approval"), "", decisionScene, decisionTake)
	approveDecisionTargets(t, root, decisionTake)
	requireApprovalState(t, root, decisionTake, "approved")
	for _, approval := range evalAt[[]struct{ Target, State, Status string }](t, root, previewTime, approvalsExpr) {
		if approval.Target == decisionScene && (approval.State == "approved" || approval.Status == "approved") {
			t.Errorf("approving a required take must leave its scene unapproved: %+v", approval)
		}
	}
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, decisionScene, "approve", "The producer approves this scene"))
	requireApprovalState(t, root, decisionScene, "approved")

	before := decisionLedger(t, root, previewTime)
	for _, retained := range findRetainedAudio(t, root, original) {
		damaged := slices.Clone(original)
		damaged[len(damaged)-1] ^= 1
		requireOK(t, os.WriteFile(retained, damaged, 0o600))
	}
	requireDecisionDiagnostic(t, attestDecision(t, root, previewTime, decisionTake, "approve", "Try damaged audio"), "", decisionTake)
	requireDecisionDiagnostic(t, attestDecision(t, root, previewTime, decisionScene, "approve", "Try a scene with damaged audio"), "", decisionScene, decisionTake)
	assertEqualJSON(t, decisionLedger(t, root, previewTime), before)
}

type editorialEvent struct {
	Reported                                                        bool
	Target, Version, Revision, Verdict, Action, Actor, Reason, Kind string
	AttributionSource                                               string          `json:"attribution_source"`
	RecordedAt                                                      json.RawMessage `json:"recorded_at"`
	Time                                                            json.RawMessage
}

func eventVersion(event editorialEvent) string {
	if event.Version != "" {
		return event.Version
	}
	return event.Revision
}

func requireEvent(t *testing.T, event editorialEvent, now time.Time, target, verdict, actor, reason string) {
	t.Helper()
	actualVerdict := event.Verdict
	if actualVerdict == "" {
		actualVerdict = event.Action
	}
	if event.Target != target || actualVerdict != verdict || event.Actor != actor || event.Reason != reason || eventVersion(event) == "" {
		t.Errorf("decision should identify %s, %s, %s, its version and reason %q, got %+v", target, verdict, actor, reason, event)
	}
	recorded := event.RecordedAt
	if len(recorded) == 0 {
		recorded = event.Time
	}
	var millis int64
	var instant time.Time
	numericTime := json.Unmarshal(recorded, &millis) == nil && millis == now.UnixMilli()
	textTime := json.Unmarshal(recorded, &instant) == nil && instant.Equal(now)
	if !numericTime && !textTime {
		t.Errorf("decision for %s should record %s, got %s", target, now, recorded)
	}
	if actor == "producer" && !event.Reported && !strings.Contains(strings.ToLower(event.AttributionSource), "reported") {
		t.Errorf("producer decision attribution must identify it as reported: %+v", event)
	}
}

func Test_CUE_511_DecisionsKeepAttributionTimeVersionAndSeparateReasons(t *testing.T) {
	root := policyRecordingProject(t)
	const agentReason = "Keep the clear delivery of the keeper's first reading"
	const producerReason = "Producer heard the entrance and noted the restrained delivery"
	_, staged := preview(t, root, previewTime, stageDecision(decisionTake, "approve", agentReason))
	change := onlyChange(t, staged)
	if before := decisionLedger(t, root, previewTime); containsExactValue(before, agentReason) {
		t.Fatalf("a saved preview recorded its decision before apply: %s", before)
	}
	appliedAt := previewTime.Add(time.Second)
	receiptOf(t, applyAt(t, root, appliedAt, change.ID, "Commit the previewed approval"))
	reportedAt := appliedAt.Add(time.Second)
	result := attestDecision(t, root, reportedAt, decisionTake, "note", producerReason)
	successJSON[json.RawMessage](t, result)
	if strings.Contains(strings.ToLower(string(result.body)), "authenticated") {
		t.Errorf("a reported decision was described as authenticated: %s", result.body)
	}
	ledger := callInNewProcess(t, root, reportedAt, "eval", decisionsExpr)
	events := evalValue[[]editorialEvent](t, ledger)
	if len(events) != 2 {
		t.Fatalf("one approval and one note should be durable, got %s", ledger.body)
	}
	requireEvent(t, events[0], appliedAt, decisionTake, "approve", "agent", agentReason)
	requireEvent(t, events[1], reportedAt, decisionTake, "note", "producer", producerReason)
	if !containsExactValue(result.body, eventVersion(events[1])) {
		t.Errorf("attest should return the version in its recorded event, got %s", result.body)
	}
	requireApprovalState(t, root, decisionTake, "approved")
}

func Test_CUE_512_OnlyApprovalsOfChangedInputsBecomeStale(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", `
scene.effect("bell", description="One distant strike", id="signal")
caller = project.add_voice("caller", name="Caller", direction="Clear")
other = project.add_scene("08", title="At the gate", source=story)
other.set_beat("The caller waits.")
other.say(caller, "The gate is shut.", id="line")
`)
	dir := t.TempDir()
	performance, _ := recordingWAV(t, dir, "performance.wav", 2, 48*150, 700)
	bell, _ := recordingWAV(t, dir, "bell.wav", 2, 48*40, 2100)
	caller, _ := recordingWAV(t, dir, "caller.wav", 2, 48*150, 900)
	commitRecording(t, root, "07", "performance", "keeper", performance)
	commitRecording(t, root, "07", "signal", "bell", bell)
	commitRecording(t, root, "08", "performance", "caller", caller)
	commitIntake(t, root, editScene+`scene.place(scene.track("signal"), id="placed-bell", at_ms=55)`, "Place the recorded bell before approving the scene")
	approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake, "take:bell", "voice:caller", "script:08", "take:caller")
	approveDecisionTargets(t, root, decisionScene, "scene:08")
	const historyExpr = `project.take("keeper").history()`
	historyBefore := evalAt[json.RawMessage](t, root, previewTime, historyExpr)

	commitIntake(t, root, decisionLineEdit, "Change only the keeper's dialogue")
	for _, target := range []string{decisionScript, decisionTake, decisionScene} {
		requireApprovalState(t, root, target, "stale")
	}
	for _, target := range []string{decisionVoice, "take:bell", "voice:caller", "script:08", "take:caller", "scene:08"} {
		requireApprovalState(t, root, target, "approved")
	}
	after := evalAt[json.RawMessage](t, root, previewTime, historyExpr)
	for _, history := range []json.RawMessage{historyBefore, after} {
		if !containsExactValue(history, "Approve "+decisionTake) || !containsExactValue(history, "approve") {
			t.Errorf("take history should retain the original approval, got %s", history)
		}
	}
}

func Test_CUE_513_ScriptDecisionsHaveOneTargetAndCannotClaimAuthorityOrDecideAnEdit(t *testing.T) {
	root := policyRecordingProject(t)
	commitIntake(t, root, stageDecision(decisionTake, "note", "A separate target has its own reason"), "Record a valid agent decision")
	const state = "[" + decisionsExpr + ", project.changes, " + authoringScene + ".script.text]"
	before := evalAt[json.RawMessage](t, root, previewTime, state)
	for _, code := range []string{
		`project.decide(["voice:keeper", "take:keeper"], "approve", "All at once")`,
		`project.decide("voice:keeper", "approve")`,
		stageDecision(decisionVoice, "approve", " "),
		`project.decide("voice:keeper", "approve", "Claim a producer decision", actor="producer")`,
		stageDecision("policy", "consultative", "Change the editorial policy"),
		`project.set_policy("consultative")`,
		stageDecision(decisionVoice, "permit", "Permit paid generation"),
		stageDecision("purchase:synthetic", "approve", "Permit paid generation"),
		decisionLineEdit + "\n" + stageDecision(decisionScript, "note", "Decide after editing this script"),
		stageDecision(decisionScript, "approve", "Decide before editing this script") + "\n" + decisionLineEdit,
	} {
		t.Run(code, func(t *testing.T) {
			scriptFailure(t, runRecordingScript(t, root, "", code), "")
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, state), before)
		})
	}
}
