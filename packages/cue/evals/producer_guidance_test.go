package evals_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

// Replace only the marked reason so the command uses Cue's target, project,
// and review revision when executed.
func fillProducerDecision(t *testing.T, args []string, target, verdict, revision, placeholder, reason string) []string {
	t.Helper()
	argv := slices.Clone(args)
	start := slices.Index(argv, "attest")
	if start < 0 || len(argv)-start < 4 || !slices.Equal(argv[start:start+4], []string{"attest", "decision", target, verdict}) {
		t.Fatalf("expected a suggested %s decision for %s, got %q", verdict, target, argv)
	}
	flags := argv[start+4:]
	if index := slices.Index(flags, "--revision"); revision == "" || index < 0 || index+1 >= len(flags) || flags[index+1] != revision {
		t.Errorf("suggested decision for %s should pin reviewed revision %q, got %q", target, revision, argv)
	}
	index := slices.Index(flags, "--reason")
	if index < 0 || index+1 >= len(flags) || flags[index+1] != placeholder {
		t.Fatalf("suggested decision for %s should keep reason placeholder %q, got %q", target, placeholder, argv)
	}
	flags[index+1] = reason
	return argv
}

func requireSuggestedProducerDecision(t *testing.T, result commandResult, project, target, verdict, reason string, now time.Time) {
	t.Helper()
	output := successJSON[struct{ Decision editorialEvent }](t, result)
	if result.Project != project {
		t.Errorf("decision used project %q, want reviewed project %q", result.Project, project)
	}
	requireEvent(t, output.Decision, now, target, verdict, "producer", reason)
}

func Test_CUE_520_NextVoiceApprovalRejectsConflictsButAllowsUnrelatedEdit(t *testing.T) {
	const voice = `project.voice("bob")`
	const target = "voice:bob"
	const reason = "The producer approved the reviewed role"
	for _, scenario := range []string{"voice edit", "voice decision", "unrelated edit"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			project := initProject(t, root)
			setEditorialPolicy(t, root, "consultative")
			commitIntake(t, root, `project.add_voice("bob", name="Bob", direction="Quiet and steady")`, "Add an uncast voice")
			other := t.TempDir()
			initProject(t, other)
			t.Chdir(other)
			otherDecisions := decisionLedger(t, other, previewTime)

			reviewed, next := readNext(t, root, target)
			if reviewed.Project != project.Project {
				t.Fatalf("next used project %q, want explicitly selected project %q", reviewed.Project, project.Project)
			}
			argv := fillProducerDecision(t, next.NextArgs, target, "approve", reviewed.Revision, "<reason>", reason)

			now := previewTime.Add(time.Second)
			switch scenario {
			case "voice edit":
				commitIntake(t, root, voice+`.set_name("Changed role")`, "Rename the role after producer review")
			case "voice decision":
				successJSON[json.RawMessage](t, attestDecision(t, root, now, target, "note", "The producer added a note after review"))
			case "unrelated edit":
				commitIntake(t, root, titleEdit("A new brief title"), "Change the brief without touching the voice")
			}
			before := decisionLedger(t, root, now)
			now = now.Add(time.Second)
			result := callScript(t, "", "", now, "", argv...)
			assertEqualJSON(t, decisionLedger(t, other, now), otherDecisions)
			if scenario == "unrelated edit" {
				requireSuggestedProducerDecision(t, result, reviewed.Project, target, "approve", reason, now)
				requireApprovalState(t, root, target, "approved")
				return
			}
			assertEqualJSON(t, decisionLedger(t, root, now), before)
			requireDecisionDiagnostic(t, result, "STALE_DECISION", target)
		})
	}
}

func Test_CUE_520_IssueRemedyGuidancePinsTheReviewedRevision(t *testing.T) {
	root, _ := performanceEditProject(t)
	setEditorialPolicy(t, root, "consultative")
	const id, target = "signal", "issue:signal"
	fileIssue(t, root, id, issueEvidenceAudio, 20, 65, `, remedies=["edit", "regenerate", "accept"], recommend="accept"`)
	t.Chdir(root)
	const reason = "The producer accepts the passage after listening"
	nextResult, next := readNext(t, "", target)
	staleArgs := fillProducerDecision(t, next.NextArgs, target, "accept", nextResult.Revision, "<reason>", reason)

	expression := issueExpr(id)
	report := callScript(t, "", "", previewTime, "", "eval", expression)
	value := evalValue[struct {
		Choices []struct {
			Remedy, Actor string
			Args          []string
		}
	}](t, report)
	seen := make(map[string]bool)
	var accept []string
	for _, choice := range value.Choices {
		if choice.Actor != "producer" {
			t.Errorf("expected a producer choice for %s, got %q", choice.Remedy, choice.Actor)
		}
		args := fillProducerDecision(t, choice.Args, target, choice.Remedy, report.Revision, "TEXT", reason)
		if choice.Remedy == "accept" {
			accept = args
		}
		seen[choice.Remedy] = true
	}
	if len(value.Choices) != 3 || !seen["edit"] || !seen["regenerate"] || !seen["accept"] {
		t.Fatalf("expected one choice for each offered remedy, got %+v", value.Choices)
	}
	result := callScript(t, "", "", previewTime, "", accept...)
	requireSuggestedProducerDecision(t, result, report.Project, target, "accept", reason, previewTime)
	commitIntake(t, root, verifyIssueCode(id, "fail", 20, 65, "New listening evidence shows the strike still intrudes"), "Reopen the issue with new evidence")

	before := evalAt[json.RawMessage](t, root, previewTime, expression+".history")
	now := previewTime.Add(time.Second)
	result = callScript(t, "", "", now, "", staleArgs...)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, now, expression+".history"), before)
	requireDecisionDiagnostic(t, result, "STALE_DECISION", target)
}

func Test_CUE_520_NextDeliveryApprovalPinsTheReviewedRevision(t *testing.T) {
	root := nextPriorityProject(t, 1)
	approveDeliveryScenes(t, root, "07")
	attestNextScene(t, root, "take:chapter-07")
	attestNextScene(t, root, "scene:07")
	render := programRenderRef(t, renderProgram(t, root))
	delivery := applyPublication(t, root, render)
	attestNextScene(t, root, delivery)

	reviewed, next := readNext(t, root)
	const reason = "The producer approved this exact delivery"
	argv := fillProducerDecision(t, next.NextArgs, delivery, "approve", reviewed.Revision, "<reason>", reason)
	now := previewTime.Add(time.Second)
	result := callScript(t, "", "", now, "", argv...)
	requireSuggestedProducerDecision(t, result, reviewed.Project, delivery, "approve", reason, now)
}

func Test_CUE_520_NextSavedChangeChoiceKeepsTheChangeBaseRevision(t *testing.T) {
	root := policyRecordingProject(t)
	setEditorialPolicy(t, root, "consultative")
	previewed, staged := preview(t, root, previewTime, decisionLineEdit)
	change := onlyChange(t, staged)
	requireProducerChoice(t, change)
	commitIntake(t, root, titleEdit("A separate brief edit"), "Advance the project after the preview")

	reviewed, next := readNext(t, root, change.ID)
	if reviewed.Revision == previewed.Revision {
		t.Fatal("the next response must cover a different revision from the change's preview")
	}
	const reason = "The producer chose the saved script change"
	argv := fillProducerDecision(t, next.NextArgs, change.ID, "choose", previewed.Revision, "<reason>", reason)
	now := previewTime.Add(time.Second)
	result := callScript(t, "", "", now, "", argv...)
	requireSuggestedProducerDecision(t, result, reviewed.Project, change.ID, "choose", reason, now)
}
