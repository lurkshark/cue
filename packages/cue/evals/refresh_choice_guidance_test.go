package evals_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"
)

const choiceVoiceRename = `project.voice("keeper").set_name("Signal keeper")`

func nextChoiceInProcess(t *testing.T, root string, now time.Time, scope string) nextGuidance {
	t.Helper()
	args := []string{"next"}
	if scope != "" {
		args = append(args, scope)
	}
	return successJSON[nextGuidance](t, callInNewProcess(t, root, now, args...))
}

func choiceStatusInProcess(t *testing.T, root string, now time.Time, scope string) nextStatus {
	t.Helper()
	expression := "project.status()"
	if scope != "" {
		expression = fmt.Sprintf("project.status(ref=%q)", scope)
	}
	result := callInNewProcess(t, root, now, "eval", expression)
	return decodeNextStatus(t, evalValue[json.RawMessage](t, result))
}

func waitingChoiceItems(t *testing.T, editorial json.RawMessage) map[string][]string {
	t.Helper()
	var work struct {
		Items []struct {
			Kind, Ref string
			Needs     []string
		}
	}
	requireOK(t, json.Unmarshal(editorial, &work))
	waiting := make(map[string][]string)
	for _, item := range work.Items {
		if item.Kind == "waiting_change" {
			waiting[item.Ref] = item.Needs
		}
	}
	return waiting
}

func attestGuidedChoice(t *testing.T, root string, now time.Time, next nextGuidance, change, revision, reason string) {
	t.Helper()
	args := fillProducerDecision(t, generationNextArgs(next), change, "choose", revision, "<reason>", reason)
	result := callInNewProcess(t, root, now, args...)
	output := successJSON[struct{ Decision editorialEvent }](t, result)
	requireEvent(t, output.Decision, now, change, "choose", "producer", reason)
}

func applyGuidedChoice(t *testing.T, root string, now time.Time, next nextGuidance, change, reason string) applyReceipt {
	t.Helper()
	args := slices.Clone(generationNextArgs(next))
	if len(args) < 2 || !slices.Equal(args[:2], []string{"apply", change}) {
		t.Fatalf("the chosen change should lead to apply, got %q", next.NextArgs)
	}
	pos := slices.Index(args, "--reason")
	if pos < 0 || pos+1 >= len(args) {
		t.Fatalf("apply guidance must include a reason to fill, got %q", next.NextArgs)
	}
	args[pos+1] = reason
	receipt, _ := receiptOf(t, callInNewProcess(t, root, now, args...))
	if receipt.Reason != reason {
		t.Errorf("apply receipt reason = %q, want %q", receipt.Reason, reason)
	}
	return receipt
}

func Test_CUE_636_NextRefreshesPriorityAndOffersApplyAfterChoice(t *testing.T) {
	root := nextPriorityProject(t, 1)
	setEditorialPolicy(t, root, "consultative")
	fileIssue(t, root, "choice-needed", `project.take("chapter-07").audio`, 20, 55, "")
	baseline := nextChoiceInProcess(t, root, previewTime, decisionScene)
	requireNextTask(t, baseline, "choice-needed")

	reviewed, output := preview(t, root, previewTime, choiceVoiceRename)
	change := onlyChange(t, output)
	requireProducerChoice(t, change)
	before := nextChoiceInProcess(t, root, previewTime, decisionScene)
	const choiceReason = "The producer chose this name for the speaking voice"
	now := previewTime.Add(time.Second)
	attestGuidedChoice(t, root, now, before, change.ID, reviewed.Revision, choiceReason)

	after := nextChoiceInProcess(t, root, now, decisionScene)
	requireNextTask(t, after, "choice-needed")
	assertEqualJSON(t, after.Open, baseline.Open)

	ready := nextChoiceInProcess(t, root, now, change.ID)
	requireOpenCount(t, ready, 0)
	receipt := applyGuidedChoice(t, root, now, ready, change.ID, "Apply the reviewed voice rename")
	if receipt.PriorRevision != reviewed.Revision {
		t.Errorf("apply receipt prior revision = %q, want %q", receipt.PriorRevision, reviewed.Revision)
	}
	if got := evalValue[string](t, callInNewProcess(t, root, now, "eval", `project.voice("keeper").name`)); got != "Signal keeper" {
		t.Errorf("applying the reviewed rename produced %q", got)
	}
}

func Test_CUE_636_NextStopsCountingChosenChangesWhileAnotherStillWaits(t *testing.T) {
	root := nextPriorityProject(t, 1)
	setEditorialPolicy(t, root, "consultative")
	first := saveRecordingScript(t, root, "", choiceVoiceRename)
	baseline := nextChoiceInProcess(t, root, previewTime, "")
	requireNextTask(t, baseline, first.ID)

	now := previewTime.Add(time.Second)
	reviewed, output := preview(t, root, now, decisionLineEdit)
	second := onlyChange(t, output)
	before := nextChoiceInProcess(t, root, now, "")
	if string(before.Open) == string(baseline.Open) {
		t.Errorf("adding the second waiting change did not increase open work: %s", before.Open)
	}
	secondNext := nextChoiceInProcess(t, root, now, second.ID)
	now = now.Add(time.Second)
	attestGuidedChoice(t, root, now, secondNext, second.ID, reviewed.Revision, "The producer chose the second preview")

	after := nextChoiceInProcess(t, root, now, "")
	requireNextTask(t, after, first.ID)
	assertEqualJSON(t, after.Open, baseline.Open)
}

func Test_CUE_640_StatusAndNextRefreshChoiceForCurrentPolicy(t *testing.T) {
	root := policyRecordingProject(t)
	reviewed, output := preview(t, root, previewTime, choiceVoiceRename)
	change := onlyChange(t, output)
	if len(change.Needs) != 0 {
		t.Fatalf("delegated preview should have no needs, got %s", change.Needs)
	}
	setEditorialPolicy(t, root, "consultative")
	now := previewTime.Add(time.Second)
	scriptFailure(t, callInNewProcess(t, root, now, "apply", change.ID, "--reason", "Try the delegated preview under consultative policy"), "RUN_AUTHORITY_REQUIRED")
	for _, scope := range []string{"", decisionScene, change.ID} {
		next := nextChoiceInProcess(t, root, now, scope)
		status := choiceStatusInProcess(t, root, now, scope)
		nextNeeds := waitingChoiceItems(t, next.Editorial)[change.ID]
		statusNeeds := waitingChoiceItems(t, status.Editorial)[change.ID]
		if len(nextNeeds) != 1 || !slices.Equal(nextNeeds, statusNeeds) {
			t.Errorf("scope %q should report the new choice in both views, got next %q and status %q", scope, nextNeeds, statusNeeds)
		}
	}
	next := nextChoiceInProcess(t, root, now, change.ID)
	attestGuidedChoice(t, root, now, next, change.ID, reviewed.Revision, "Choose the preview under the current policy")
	stored := evalValue[savedChange](t, callInNewProcess(t, root, now, "eval", changeExpr(change.ID)))
	if len(stored.Needs) != 0 || stored.State != "pending" {
		t.Errorf("the original delegated preview should remain pending with no stored needs, got %+v", stored)
	}
}

func Test_CUE_640_StatusAndNextRetainGenerationPermissionAfterProducerRevise(t *testing.T) {
	root := policyRecordingProject(t)
	setEditorialPolicy(t, root, "consultative")
	path, original := recordingWAV(t, t.TempDir(), "reference.wav", 2, 48*2000, 2200)
	change := saveRecordingScript(t, root, "", choiceVoiceRename+"\n"+`project.voice("keeper").set_reference(files["reference"].audio)`, "reference="+path)
	requireProducerChoice(t, change)
	before := nextChoiceInProcess(t, root, previewTime, change.ID)
	beforeNeeds := waitingChoiceItems(t, before.Editorial)[change.ID]
	if len(beforeNeeds) != 2 || !slices.Contains(beforeNeeds, decisionVoice) {
		t.Fatalf("fixture should need both the producer's choice and the voice permission, got %q", beforeNeeds)
	}
	const reason = "The producer requests edits to the keeper's voice card"
	now := previewTime.Add(time.Second)
	result := callInNewProcess(t, root, now, attestDecisionArgs(decisionVoice, "revise", reason)...)
	successJSON[json.RawMessage](t, result)

	for _, scope := range []string{"", decisionVoice, change.ID} {
		next := nextChoiceInProcess(t, root, now, scope)
		status := choiceStatusInProcess(t, root, now, scope)
		nextNeeds := waitingChoiceItems(t, next.Editorial)[change.ID]
		statusNeeds := waitingChoiceItems(t, status.Editorial)[change.ID]
		if want := []string{decisionVoice}; !slices.Equal(nextNeeds, want) || !slices.Equal(statusNeeds, want) {
			t.Errorf("scope %q should retain only generation permission, got next %q and status %q", scope, nextNeeds, statusNeeds)
		}
	}
	ready := nextChoiceInProcess(t, root, now, change.ID)
	applyGuidedChoice(t, root, now, ready, change.ID, "Permit use of the synthetic recording for generation")
	ref := callInNewProcess(t, root, now, "eval", `project.voice("keeper").generation_ref.source_digest`)
	if got, want := evalValue[string](t, ref), bytesDigest(original); got != want {
		t.Errorf("applied generation reference source digest = %q, want %q", got, want)
	}
}

func Test_CUE_641_StatusDropsOnlyTheChosenWaitingChangeAndPreservesHistory(t *testing.T) {
	root := nextPriorityProject(t, 1)
	setEditorialPolicy(t, root, "consultative")
	fileIssue(t, root, "unresolved-listen", `project.take("chapter-07").audio`, 20, 55, "")
	reviewed, output := preview(t, root, previewTime, choiceVoiceRename)
	chosen := onlyChange(t, output)
	other := saveRecordingScript(t, root, "", decisionLineEdit)
	before := choiceStatusInProcess(t, root, previewTime, "")
	if waiting := waitingChoiceItems(t, before.Editorial); len(waiting[chosen.ID]) == 0 || len(waiting[other.ID]) == 0 {
		t.Fatalf("both unchosen previews should start in the waiting list, got %v", waiting)
	}
	expression := changeExpr(chosen.ID)
	stored := evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", expression))
	ledger := evalValue[[]json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", decisionsExpr))

	const reason = "Choose the renamed keeper and leave the other preview open"
	now := previewTime.Add(time.Second)
	next := nextChoiceInProcess(t, root, now, chosen.ID)
	attestGuidedChoice(t, root, now, next, chosen.ID, reviewed.Revision, reason)
	for _, scope := range []string{"", decisionScene} {
		status := choiceStatusInProcess(t, root, now, scope)
		waiting := waitingChoiceItems(t, status.Editorial)
		if _, stillWaiting := waiting[chosen.ID]; stillWaiting || len(waiting[other.ID]) == 0 || !containsExactValue(status.Editorial, "issue:unresolved-listen") {
			t.Errorf("scope %q should keep the other waiting change and open issue after removing %s: %s", scope, chosen.ID, status.Editorial)
		}
	}
	assertEqualJSON(t, evalValue[json.RawMessage](t, callInNewProcess(t, root, now, "eval", expression)), stored)
	after := evalValue[[]json.RawMessage](t, callInNewProcess(t, root, now, "eval", decisionsExpr))
	if len(after) != len(ledger)+1 {
		t.Fatalf("choosing the change should add exactly one decision, got %s before and %s after", ledger, after)
	}
	for i, event := range ledger {
		assertEqualJSON(t, after[i], event)
	}
	var choice editorialEvent
	requireOK(t, json.Unmarshal(after[len(ledger)], &choice))
	requireEvent(t, choice, now, chosen.ID, "choose", "producer", reason)
}
