package evals_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func requireProducerChoice(t *testing.T, change savedChange) {
	t.Helper()
	encoded, err := json.Marshal(change.Needs)
	requireOK(t, err)
	detail := strings.ToLower(string(encoded))
	if len(change.Needs) == 0 || (!strings.Contains(detail, "producer") && !strings.Contains(detail, "choice") && !strings.Contains(detail, "authority")) {
		t.Errorf("change %s must identify the missing producer choice in needs, got %s", change.ID, encoded)
	}
}

func Test_CUE_514_ConsultativeChoiceCoversEachRouteToRecordedSceneContent(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 1000)
	alternate, _ := recordingWAV(t, t.TempDir(), "alternate.wav", 2, 48*410, 2150)
	commitRecording(t, root, "07", "performance", "alternate", alternate)
	setEditorialPolicy(t, root, "consultative")
	for _, edit := range []struct{ name, code string }{
		{"script", decisionLineEdit},
		{"edit", editScene + `scene.set_edit(scene.edit.audio.clip(5, 210))`},
		{"mix", editScene + `scene.add_envelope(id="level", start_ms=90, end_ms=130, gain_db=-6)`},
		{"placement", editScene + `scene.place(project.sound("bell").audio, id="pickup", at_ms=80)`},
		{"selection", editScene + `scene.select_take("performance", project.take("alternate"))`},
		{"retirement", editScene + `scene.retire("Hold the recorded scene")`},
		{"voice", `project.voice("keeper").set_direction("Speak with greater urgency")`},
		{"reading", `project.glossary.set("lantern", "lan-tern")`},
		{"strategy", `project.set_strategy("layered-scene@2")`},
	} {
		t.Run(edit.name, func(t *testing.T) {
			base, output := preview(t, root, previewTime, edit.code)
			change := onlyChange(t, output)
			requireProducerChoice(t, change)
			stored := evalAt[savedChange](t, root, previewTime, changeExpr(change.ID))
			requireProducerChoice(t, stored)
			result := applyAt(t, root, previewTime.Add(time.Second), change.ID, "Try to apply before consulting")
			scriptFailure(t, result, "RUN_AUTHORITY_REQUIRED")
			current := callScript(t, root, "", previewTime.Add(time.Second), "", "eval", "project.revision")
			if current.projectIdentity != base.projectIdentity {
				t.Errorf("rejected apply changed the project revision from %s to %s", base.Revision, current.Revision)
			}
		})
	}
}

func Test_CUE_514_ConsultativeChoiceCoversEditsInTheRestoringChange(t *testing.T) {
	const restore = `scene.restore("Return to the pier scene")` + "\n"
	for _, edit := range []struct{ name, code string }{
		{"script", `scene.line("opening").set_text("The lantern stopped moving.")`},
		{"edit", `scene.set_edit(scene.edit.audio.clip(5, 210))`},
		{"mix", `scene.add_envelope(id="level", start_ms=90, end_ms=130, gain_db=-6)`},
		{"placement", `scene.place(project.sound("bell").audio, id="pickup", at_ms=80)`},
		{"selection", `scene.select_take("performance", project.take("alternate"))`},
		{"reading", `project.glossary.set("lantern", "lan-tern")`},
		{"voice", `project.voice("keeper").set_direction("Speak with greater urgency")`},
		{"strategy", `project.set_strategy("layered-scene@2")`},
	} {
		t.Run(edit.name, func(t *testing.T) {
			root := placementFixture(t, "integrated-scene@2", 4000, 1000)
			if edit.name == "selection" {
				alternate, _ := recordingWAV(t, t.TempDir(), "alternate.wav", 2, 48*410, 2150)
				commitRecording(t, root, "07", "performance", "alternate", alternate)
			}
			commitIntake(t, root, editScene+`scene.retire("Hold the recorded scene")`, "Retire the pier scene while delegated")
			setEditorialPolicy(t, root, "consultative")

			base, output := preview(t, root, previewTime, editScene+restore+edit.code)
			change := onlyChange(t, output)
			requireProducerChoice(t, change)
			requireProducerChoice(t, evalAt[savedChange](t, root, previewTime, changeExpr(change.ID)))

			applyTime := previewTime.Add(time.Second)
			result := applyAt(t, root, applyTime, change.ID, "Try the restoration and edit before consulting")
			diagnostic := scriptFailure(t, result, "RUN_AUTHORITY_REQUIRED")
			if diagnostic.Subject != decisionScene {
				t.Errorf("authority diagnostic names %q, want %q", diagnostic.Subject, decisionScene)
			}
			current := callScript(t, root, "", applyTime, "", "eval", "project.scenes")
			assertAuthoringSceneOrder(t, evalValue[json.RawMessage](t, current))
			if current.projectIdentity != base.projectIdentity {
				t.Errorf("rejected apply changed the project revision from %s to %s", base.Revision, current.Revision)
			}

			successJSON[json.RawMessage](t, attestDecision(t, root, applyTime, change.ID, "choose", "The producer chose the restoration with this edit"))
			receiptOf(t, applyAt(t, root, applyTime, change.ID, "Apply the chosen restoration and edit"))
			assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, applyTime, "project.scenes"), decisionScene)
		})
	}
}

func Test_CUE_514_ConsultativeRestorationExemptions(t *testing.T) {
	for _, test := range []struct {
		name, edit, wantText string
		fixture              func(*testing.T) string
	}{
		{"restore a recorded scene alone", "", "The lantern is moving.", policyRecordingProject},
		{"restore and edit an unrecorded scene", "\n" + decisionLineEdit, "The lantern stopped moving.", func(t *testing.T) string {
			return recordingProject(t, "integrated-scene@2", "")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := test.fixture(t)
			commitIntake(t, root, authoringScene+`.retire("Hold the pier scene")`, "Retire the pier scene while delegated")
			setEditorialPolicy(t, root, "consultative")
			change := saveRecordingScript(t, root, "", authoringScene+`.restore("Return to the pier scene")`+test.edit)
			if len(change.Needs) != 0 {
				t.Errorf("restoration should need no producer choice, got %s", change.Needs)
			}
			receiptOf(t, applyAt(t, root, previewTime, change.ID, "Apply the exempt restoration"))
			assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), decisionScene)
			if got := evalAt[string](t, root, previewTime, authoringScene+`.line("opening").text`); got != test.wantText {
				t.Errorf("restored opening reads %q, want %q", got, test.wantText)
			}
		})
	}
}

func Test_CUE_514_ApplyChecksPolicyNowInBothDirections(t *testing.T) {
	root := policyRecordingProject(t)
	delegated := saveRecordingScript(t, root, "", decisionLineEdit)
	if len(delegated.Needs) != 0 {
		t.Fatalf("delegated preview unexpectedly needs prior authority: %s", delegated.Needs)
	}
	setEditorialPolicy(t, root, "consultative")
	scriptFailure(t, applyAt(t, root, previewTime.Add(time.Second), delegated.ID, "Try an old delegated preview"), "RUN_AUTHORITY_REQUIRED")

	consultative := saveRecordingScript(t, root, "", decisionLineEdit)
	requireProducerChoice(t, consultative)
	setEditorialPolicy(t, root, "autonomous")
	receiptOf(t, applyAt(t, root, previewTime.Add(2*time.Second), consultative.ID, "Apply after the producer changes the policy"))
	if got := evalAt[string](t, root, previewTime, authoringScene+`.line("opening").text`); got != "The lantern stopped moving." {
		t.Errorf("the saved edit should apply under the autonomous policy, got %q", got)
	}
}

func Test_CUE_515_ChoiceIsSpecificToTheChangeAndAgentDecisionsGiveNoAuthority(t *testing.T) {
	root := policyRecordingProject(t)
	setEditorialPolicy(t, root, "consultative")
	commitIntake(t, root, stageDecision(decisionScene, "revise", "The agent proposes improving this scene"), "Save the agent's request")
	chosen := saveRecordingScript(t, root, "", decisionLineEdit)
	other := saveRecordingScript(t, root, "", authoringScene+`.line("opening").set_text("The light went out.")`)
	requireProducerChoice(t, chosen)
	requireProducerChoice(t, other)
	scriptFailure(t, applyAt(t, root, previewTime, chosen.ID, "Try the agent's request as permission"), "RUN_AUTHORITY_REQUIRED")
	scriptFailure(t, runRecordingScript(t, root, "", stageDecision(chosen.ID, "choose", "The agent cannot supply the choice")), "")
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime.Add(time.Second), chosen.ID, "choose", "The producer chose this exact preview"))
	scriptFailure(t, applyAt(t, root, previewTime.Add(2*time.Second), other.ID, "Try to reuse a choice for a different preview"), "RUN_AUTHORITY_REQUIRED")
	receiptOf(t, applyAt(t, root, previewTime.Add(2*time.Second), chosen.ID, "Apply the producer's chosen version"))
}

func Test_CUE_515_ProducerReviseCoversLaterEditsOnceAndOnlyItsTarget(t *testing.T) {
	for _, route := range []struct{ target, code, second string }{
		{decisionScene, decisionLineEdit, authoringScene + `.line("opening").set_text("The signal went out.")`},
		{decisionScript, decisionLineEdit, authoringScene + `.line("opening").set_text("The signal went out.")`},
		{decisionVoice, `project.voice("keeper").set_direction("Urgent and quiet")`, `project.voice("keeper").set_direction("Steady and clear")`},
	} {
		t.Run(route.target, func(t *testing.T) {
			root := policyRecordingProject(t)
			setEditorialPolicy(t, root, "consultative")
			const future = time.Second
			successJSON[json.RawMessage](t, attestDecision(t, root, previewTime.Add(future), route.target, "revise", "The producer requests a revision to this target"))
			successJSON[json.RawMessage](t, attestDecision(t, root, previewTime.Add(future+time.Millisecond), route.target, "note", "The producer adds context to the same revision request"))
			_, first := preview(t, root, previewTime.Add(2*future), route.code)
			_, second := preview(t, root, previewTime.Add(2*future), route.second)
			onlyChange(t, second)
			if route.target != decisionScene {
				retire := saveRecordingScript(t, root, "", authoringScene+`.retire("Try an edit outside that decision's target")`)
				scriptFailure(t, applyAt(t, root, previewTime.Add(2*future), retire.ID, "Try to apply an uncovered retirement"), "RUN_AUTHORITY_REQUIRED")
			}
			// Previewing twice does not spend the earlier request. The first
			// committed edit spends it, so a fresh preview needs a new choice.
			receiptOf(t, applyAt(t, root, previewTime.Add(3*future), onlyChange(t, first).ID, "Apply one revision requested by the producer"))
			_, next := preview(t, root, previewTime.Add(4*future), route.second)
			requireProducerChoice(t, onlyChange(t, next))
			scriptFailure(t, applyAt(t, root, previewTime.Add(5*future), onlyChange(t, next).ID, "Try the consumed producer request"), "RUN_AUTHORITY_REQUIRED")
		})
	}
}

func Test_CUE_516_ConsultativeExemptionsAndNetNoOpNeedNoChoice(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", `
scene.effect("bell", description="A single strike by the gate", id="signal")
draft = project.add_scene("08", title="The gate", source=story)
draft.set_beat("Listen at the gate.")
draft.say(voice, "Can you hear me?", id="query")
retired = project.add_scene("09", title="The cottage", source=story)
retired.set_beat("Find the cottage.")
retired.say(voice, "The windows are dark.", id="opening")
`)
	dir := t.TempDir()
	recording, _ := recordingWAV(t, dir, "first.wav", 2, 48*150, 1100)
	bell, _ := recordingWAV(t, dir, "bell.wav", 2, 48*40, 2000)
	commitRecording(t, root, "07", "performance", "keeper", recording)
	commitRecording(t, root, "09", "performance", "cottage", recording)
	commitIntake(t, root, `project.scene("09").retire("Hold the cottage scene")`, "Retire the scene while delegated")
	setEditorialPolicy(t, root, "consultative")

	for _, edit := range []struct {
		name, code string
		files      []string
	}{
		{"unrecorded scene", `project.scene("08").line("query").set_text("Is anyone there?")`, nil},
		{"first take in an unrecorded scene", `project.scene("08").add_take("performance", files["performance"].audio, id="first-gate")`, []string{"performance=" + recording}},
		{"new scene", `project.add_scene("10", title="The shore", source=project.source("story"))`, nil},
		{"new voice", `project.add_voice("caller", name="Caller", direction="Clear")`, nil},
		{"new sound", `project.add_sound("bell", files["sound"].audio)`, []string{"sound=" + bell}},
		{"brief", titleEdit("A new working title"), nil},
		{"first take of another job on a recorded scene", authoringScene + `.add_take("signal", files["sound"].audio, id="first-bell")`, []string{"sound=" + bell}},
		{"restore the recorded scene", `project.scene("09").restore("Bring the cottage back")`, nil},
		{"net no-op with decision", editScene + `line = scene.line("opening")
original = line.text
line.set_text("An intermediate edit.")
line.set_text(original)
` + stageDecision(decisionScene, "note", "Document the unchanged wording"), nil},
	} {
		t.Run(edit.name, func(t *testing.T) {
			change := saveRecordingScript(t, root, "", edit.code, edit.files...)
			if len(change.Needs) != 0 {
				t.Errorf("%s should need no producer choice, got %s", edit.name, change.Needs)
			}
			receiptOf(t, applyAt(t, root, previewTime.Add(time.Second), change.ID, "Apply "+edit.name))
		})
	}
	if got := evalAt[string](t, root, previewTime, `project.scene("09").take("performance").ref`); got != "take:cottage" {
		t.Errorf("restored scene should retain its selected recording, got %q", got)
	}
}

func requireStaleDecisionChange(t *testing.T, result commandResult, target string) {
	t.Helper()
	failure := scriptFailure(t, result, "STALE_CHANGE")
	if failure.Subject != target && !slices.ContainsFunc(failure.Changed, func(raw json.RawMessage) bool {
		return containsExactValue(raw, target)
	}) && !strings.Contains(failure.Message, target) {
		t.Errorf("STALE_CHANGE must identify %s, got %s", target, result.body)
	}
}

func Test_CUE_517_ApprovalOrRevisionRecordedAfterPreviewMakesEditsAndDecisionsStale(t *testing.T) {
	for _, test := range []struct{ name, code, target, verdict string }{
		{"approval before edit", decisionLineEdit, decisionScript, "approve"},
		{"revise before edit", `project.voice("keeper").set_direction("Quieter")`, decisionVoice, "revise"},
		{"approval before decision", stageDecision(decisionTake, "revise", "The agent requests another reading"), decisionTake, "approve"},
		{"revise before decision", stageDecision(decisionScript, "approve", "The agent approves the wording"), decisionScript, "revise"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := policyRecordingProject(t)
			base, staged := preview(t, root, previewTime, test.code)
			after := previewTime.Add(time.Second)
			successJSON[json.RawMessage](t, attestDecision(t, root, after, test.target, test.verdict, "Producer decision before apply"))
			ledger := decisionLedger(t, root, after)
			requireStaleDecisionChange(t, applyAt(t, root, after.Add(time.Second), onlyChange(t, staged).ID, "Try to apply older work"), test.target)
			assertEqualJSON(t, decisionLedger(t, root, after), ledger)
			current := callScript(t, root, "", after, "", "eval", authoringScene+`.line("opening").text`)
			if current.Project != base.Project || evalValue[string](t, current) != "The lantern is moving." {
				t.Errorf("the rejected change must preserve existing content, got %s", current.body)
			}
		})
	}
}

func Test_CUE_517_AfterRunNotesAndRequiredProducerChoicesLetApplyProceed(t *testing.T) {
	for _, test := range []struct{ mode, target, verdict string }{
		{"delegated", decisionScript, "note"},
		{"consultative", "", "choose"},
		{"consultative", decisionScript, "revise"},
	} {
		t.Run(test.verdict, func(t *testing.T) {
			root := policyRecordingProject(t)
			setEditorialPolicy(t, root, test.mode)
			change := saveRecordingScript(t, root, "", decisionLineEdit)
			target := test.target
			if target == "" {
				target = change.ID
			}
			now := previewTime.Add(time.Second)
			successJSON[json.RawMessage](t, attestDecision(t, root, now, target, test.verdict, "Producer response after the run"))
			receiptOf(t, applyAt(t, root, now.Add(time.Second), change.ID, "Apply with the recorded response"))
		})
	}
}

func Test_CUE_517_RealIssueRemedyRecordedAfterRunMakesTheAffectedChangeStale(t *testing.T) {
	root := policyRecordingProject(t)
	requireScriptHelp(t, root, "scene.add_issue", "issues")
	commitIntake(t, root, editScene+`scene.add_issue(id="opening", audio=project.take("keeper").audio, start_ms=10, end_ms=40, expected="A softer opening", observed="A sharp opening")`, "Record a defect at the opening")
	change := saveRecordingScript(t, root, "", stageDecision(decisionScene, "note", "Judge the opening before a remedy is chosen"))
	now := previewTime.Add(time.Second)
	successJSON[json.RawMessage](t, attestDecision(t, root, now, "issue:opening", "regenerate", "The producer requests a new performance"))
	requireStaleDecisionChange(t, applyAt(t, root, now.Add(time.Second), change.ID, "Try the decision made before the remedy"), "issue:opening")
}

func Test_CUE_518_ApprovalAuthorityFollowsPolicyWhileAgentNotesAndReviseRemainAvailable(t *testing.T) {
	for _, mode := range []string{"delegated", "autonomous", "consultative"} {
		t.Run(mode, func(t *testing.T) {
			root := policyRecordingProject(t)
			if mode != "delegated" {
				setEditorialPolicy(t, root, mode)
			}
			for _, target := range []string{decisionVoice, decisionScript, decisionTake, decisionScene} {
				code := stageDecision(target, "approve", "Agent approves "+target)
				if mode == "consultative" {
					scriptFailure(t, runRecordingScript(t, root, "", code), "")
					successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, target, "approve", "Producer approves "+target))
				} else {
					commitIntake(t, root, code, "Save the agent's approval")
				}
				requireApprovalState(t, root, target, "approved")
			}
			commitIntake(t, root, stageDecision(decisionTake, "note", "Agent compares alternate readings")+"\n"+
				stageDecision(decisionVoice, "revise", "Agent suggests a new voice direction"), "Save the agent's note and request")
			ledger := decisionLedger(t, root, previewTime)
			for _, reason := range []string{"Agent compares alternate readings", "Agent suggests a new voice direction"} {
				if !containsExactValue(ledger, reason) {
					t.Errorf("policy %s should allow %q in the ledger, got %s", mode, reason, ledger)
				}
			}
		})
	}
}

func Test_CUE_518_ConsultativePolicyPreservesEarlierAgentDecisionsWithoutCountingApprovals(t *testing.T) {
	root := policyRecordingProject(t)
	approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake)
	approveDecisionTargets(t, root, decisionScene)
	setEditorialPolicy(t, root, "consultative")
	for _, target := range []string{decisionVoice, decisionScript, decisionTake, decisionScene} {
		ledger := evalAt[[]struct{ Target, State, Status string }](t, root, previewTime, approvalsExpr)
		for _, approval := range ledger {
			if approval.Target == target && (approval.State == "approved" || approval.Status == "approved") {
				t.Errorf("earlier agent approval for %s counted under consultative policy: %+v", target, approval)
			}
		}
		if got := decisionLedger(t, root, previewTime); !containsExactValue(got, "Approve "+target) {
			t.Errorf("policy transition lost the agent's decision about %s: %s", target, got)
		}
	}
}

func Test_CUE_518_DeliveryDecisionsAlwaysBelongToTheProducer(t *testing.T) {
	root := policyRecordingProject(t)
	requireScriptHelp(t, root, "project.publish", "deliver")
	approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake)
	approveDecisionTargets(t, root, decisionScene)
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "render", "program"))
	commitIntake(t, root, `project.publish(project.renders[0])`, "Publish the rendered delivery")
	deliveries := evalAt[[]struct{ Ref string }](t, root, previewTime, "project.deliveries")
	if len(deliveries) != 1 || !strings.HasPrefix(deliveries[0].Ref, "delivery:") {
		t.Fatalf("expected one published delivery, got %+v", deliveries)
	}
	target := deliveries[0].Ref
	for _, mode := range []string{"delegated", "autonomous", "consultative"} {
		setEditorialPolicy(t, root, mode)
		for _, verdict := range []string{"approve", "note", "revise"} {
			scriptFailure(t, runRecordingScript(t, root, "", stageDecision(target, verdict, "Try to decide about a delivery")), "")
		}
	}
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, target, "approve", "The producer accepts the final delivery"))
}

func approvalVersion(t *testing.T, root, target string) string {
	t.Helper()
	for _, approval := range evalAt[[]struct{ Target, Version string }](t, root, previewTime, approvalsExpr) {
		if approval.Target == target && approval.Version != "" {
			return approval.Version
		}
	}
	t.Fatalf("project.approvals must report the version of %s", target)
	return ""
}

func requireProducerRevisionBlock(t *testing.T, root string, now time.Time, target, reason string) {
	t.Helper()
	before := decisionLedger(t, root, now)
	result := callScript(t, root, "", now, "", "run", "-e", stageDecision(target, "approve", "Try to approve the requested version"))
	if result.status == 0 {
		t.Errorf("agent approval of %s succeeded despite the producer's revision request: %s", target, result.body)
	} else {
		diagnostic := scriptFailure(t, result, "APPROVAL_BLOCKED")
		detail := strings.ToLower(diagnostic.Message)
		namesRequest := strings.Contains(diagnostic.Message, reason) ||
			(strings.Contains(detail, "producer") && (strings.Contains(detail, "revis") || strings.Contains(detail, "request")))
		if diagnostic.Subject != target || !namesRequest {
			t.Errorf("approval diagnostic must name the producer's revision request on %s, got %s", target, result.body)
		}
	}
	assertEqualJSON(t, decisionLedger(t, root, now), before)
	requireApprovalState(t, root, target, "revision_requested")
}

func Test_CUE_518_ProducerRevisionBlocksAgentApprovalOfTheSameVersion(t *testing.T) {
	const changeReading = `project.glossary.set("lantern", "lan-tern")`
	const restoreReading = `project.glossary.remove("lantern")`
	const producerRequest = "Rework the opening before approval"
	const latestRequest = "Adjust the emphasis in the revised opening"
	for _, mode := range []string{"delegated", "autonomous"} {
		t.Run(mode, func(t *testing.T) {
			for _, test := range []struct{ target, edit, restore string }{
				{decisionVoice, `project.voice("keeper").set_direction("Speak with greater urgency")`, ""},
				{decisionScript, changeReading, restoreReading},
				{decisionTake, changeReading, restoreReading},
				{decisionScene, changeReading, restoreReading},
			} {
				t.Run(test.target, func(t *testing.T) {
					root := policyRecordingProject(t)
					if mode != "delegated" {
						setEditorialPolicy(t, root, mode)
					}
					approveSceneInputs := func() {
						if test.target == decisionScene {
							approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake)
						}
					}
					approveSceneInputs()
					commitIntake(t, root, stageDecision(test.target, "revise", "The agent proposes a revision"), "Record the agent's request")
					approveDecisionTargets(t, root, test.target)
					requireApprovalState(t, root, test.target, "approved")
					original := approvalVersion(t, root, test.target)

					staged := saveRecordingScript(t, root, "", stageDecision(test.target, "approve", "Approve before the producer's request"))
					now := previewTime.Add(time.Second)
					successJSON[json.RawMessage](t, attestDecision(t, root, now, test.target, "revise", producerRequest))
					beforeApply := decisionLedger(t, root, now)
					requireStaleDecisionChange(t, applyAt(t, root, now, staged.ID, "Apply the earlier approval"), test.target)
					assertEqualJSON(t, decisionLedger(t, root, now), beforeApply)
					now = now.Add(time.Second)
					applyNextFixture(t, root, titleEdit("The keeper at the pier"), now)
					commitIntake(t, root, stageDecision(test.target, "note", "Discuss the producer's request"), "Record the agent's note")
					requireProducerRevisionBlock(t, root, now, test.target, producerRequest)
					successJSON[json.RawMessage](t, attestDecision(t, root, now, test.target, "approve", "The producer approves this same version"))
					requireApprovalState(t, root, test.target, "approved")
					if got := approvalVersion(t, root, test.target); got != original {
						t.Fatalf("decisions changed the version of %s from %s to %s", test.target, original, got)
					}

					successJSON[json.RawMessage](t, attestDecision(t, root, now, test.target, "revise", producerRequest))
					commitIntake(t, root, test.edit, "Revise what the producer reviewed")
					approveSceneInputs()
					approveDecisionTargets(t, root, test.target)
					requireApprovalState(t, root, test.target, "approved")
					revised := approvalVersion(t, root, test.target)
					if revised == original {
						t.Fatalf("the edit left %s at its earlier version %s", test.target, revised)
					}

					if test.restore != "" {
						commitIntake(t, root, test.restore, "Return to the inputs the producer reviewed")
						if got := approvalVersion(t, root, test.target); got != original {
							t.Fatalf("restored %s has version %s, want %s", test.target, got, original)
						}
						approveSceneInputs()
						requireProducerRevisionBlock(t, root, now, test.target, producerRequest)

						commitIntake(t, root, test.edit, "Return to the revised version for the producer's second review")
						if got := approvalVersion(t, root, test.target); got != revised {
							t.Fatalf("revised %s has version %s, want %s", test.target, got, revised)
						}
						approveSceneInputs()
						now = now.Add(time.Second)
						successJSON[json.RawMessage](t, attestDecision(t, root, now, test.target, "revise", latestRequest))
						requireProducerRevisionBlock(t, root, now, test.target, latestRequest)

						commitIntake(t, root, test.restore, "Restore the version from the producer's first review")
						if got := approvalVersion(t, root, test.target); got != original {
							t.Fatalf("restored %s has version %s, want %s", test.target, got, original)
						}
						approveSceneInputs()
						approve := stageDecision(test.target, "approve", "Approve the restored version after the second review")
						now = now.Add(time.Second)
						_, output := preview(t, root, now, approve)
						receiptOf(t, applyAt(t, root, now, onlyChange(t, output).ID, "Record approval of the earlier version"))
						requireApprovalState(t, root, test.target, "approved")

						commitIntake(t, root, test.edit, "Restore the version from the producer's second review")
						if got := approvalVersion(t, root, test.target); got != revised {
							t.Fatalf("restored %s has version %s, want %s", test.target, got, revised)
						}
						approveSceneInputs()
						requireProducerRevisionBlock(t, root, now, test.target, latestRequest)
					}
				})
			}
		})
	}
}

func Test_CUE_518_ProducerScriptRevisionBlocksApprovalOfItsScene(t *testing.T) {
	for _, mode := range []string{"delegated", "autonomous"} {
		t.Run(mode, func(t *testing.T) {
			root := policyRecordingProject(t)
			if mode != "delegated" {
				setEditorialPolicy(t, root, mode)
			}
			approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake)
			sceneCode := stageDecision(decisionScene, "approve", "Approve the scene after reviewing its inputs")
			scene := saveRecordingScript(t, root, "", sceneCode)

			now := previewTime.Add(time.Second)
			const producerRequest = "Rethink the wording of the opening"
			successJSON[json.RawMessage](t, attestDecision(t, root, now, decisionScript, "revise", producerRequest))
			before := decisionLedger(t, root, now)
			requireDecisionDiagnostic(t, applyAt(t, root, now, scene.ID, "Apply the earlier scene approval"), "", decisionScript)
			assertEqualJSON(t, decisionLedger(t, root, now), before)
			requireDecisionDiagnostic(t, callScript(t, root, "", now, "", "run", "-e", sceneCode), "APPROVAL_BLOCKED", decisionScene, decisionScript)

			successJSON[json.RawMessage](t, attestDecision(t, root, now, decisionScript, "approve", "The producer approves the opening"))
			approveDecisionTargets(t, root, decisionScene)
			requireApprovalState(t, root, decisionScene, "approved")
		})
	}
}

func concurrentEditorialCommands(t *testing.T, root string, now time.Time, leftArgs, rightArgs []string) (commandResult, commandResult) {
	t.Helper()
	readEnd, writeEnd, err := os.Pipe()
	requireOK(t, err)
	defer readEnd.Close()
	defer writeEnd.Close()
	left := newScriptProcess(t, root, now, leftArgs...)
	right := newScriptProcess(t, root, now, rightArgs...)
	left.command.Stdin, right.command.Stdin = readEnd, readEnd
	requireOK(t, left.command.Start())
	requireOK(t, right.command.Start())
	requireOK(t, writeEnd.Close())
	return left.result(t), right.result(t)
}

func Test_CUE_515_RetakeRemedyGivesNoAuthorityToReplaceTheScriptOrSelectAnUnrelatedTake(t *testing.T) {
	root := policyRecordingProject(t)
	requireScriptHelp(t, root, "scene.add_issue", "issues")
	alternate, _ := recordingWAV(t, t.TempDir(), "unrelated.wav", 2, 48*150, 2100)
	commitRecording(t, root, "07", "performance", "unrelated", alternate)
	reviewed, _ := recordingWAV(t, t.TempDir(), "retained.wav", 2, 48*150, -1800)
	commitRecording(t, root, "07", "performance", "reviewed", reviewed)
	setEditorialPolicy(t, root, "consultative")
	// The issue cites a retained recording. Switching between the other readings
	// leaves that evidence untouched, so this exercises the normal authority check.
	commitIntake(t, root, editScene+`scene.add_issue(id="opening", audio=project.take("reviewed").audio, start_ms=10, end_ms=40, expected="A softer opening", observed="A sharp opening")`, "Record the defect in a retained reading")
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "issue:opening", "regenerate", "The producer requests a retake of this reading"))
	for _, code := range []string{
		decisionLineEdit,
		editScene + `scene.select_take("performance", project.take("unrelated"))`,
	} {
		change := saveRecordingScript(t, root, "", code)
		requireProducerChoice(t, change)
		scriptFailure(t, applyAt(t, root, previewTime.Add(time.Second), change.ID, "Try to use the specific retake decision for another input"), "RUN_AUTHORITY_REQUIRED")
	}
}
