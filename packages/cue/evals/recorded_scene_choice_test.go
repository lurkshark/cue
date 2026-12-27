package evals_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func consultOnScenes(t *testing.T, current projectIdentity) projectIdentity {
	t.Helper()
	id, _ := answerInterview(t, current, "editorial_policy", "consultative", "--reason", "Let the producer choose all recorded changes.")
	return id
}

func requestRevision(t *testing.T, current projectIdentity, target, actor string) {
	t.Helper()
	state := readApproval(t, current, runCommand(t, "status"), target, "")
	assertLedgerSuccess(t, runCommand(t, decideArgs(state, "revise", actor, "Revise this material.")...), current)
}

func needsSceneChoice(t *testing.T, root, ref string, edit func() commandResult) {
	t.Helper()
	before := snapshotTree(t, root)
	r := edit()
	var failure struct {
		Error struct{ Code, Subject, Hint string }
	}
	requireOK(t, json.Unmarshal(r.body, &failure))
	if r.status == 0 || failure.Error.Code != "RUN_AUTHORITY_REQUIRED" || failure.Error.Subject != ref || !strings.Contains(failure.Error.Hint, "decide "+ref) {
		t.Fatalf("expected a producer decision on %s, got %.350s", ref, r.body)
	}
	assertTree(t, root, before)
}

func Test_CUE_260_ConsultativeBlocksRecordedEditsAtomically(t *testing.T) {
	for _, kind := range []string{"document", "voice", "reading", "selection", "retire", "strategy", "script", "script voice", "script retire"} {
		t.Run(kind, func(t *testing.T) {
			root, current, doc := workingProject(t)
			current, _, _ = transcriptTake(t, current, "01", "original", 1000, 4100)
			current, alt, _ := transcriptTake(t, current, "01", "other", 1300, -3000)
			current = consultOnScenes(t, current)
			var args []string
			var script string
			switch kind {
			case "document":
				doc.Notes = "Leave a pause."
				args = []string{"import", "scene", sceneInput(t, doc), "--id", "01", "--base", current.Revision}
			case "voice":
				card := dispatcherCard
				card.Name = "Radio dispatcher"
				args = []string{"import", "voice", sceneInput(t, card), "--id", "dispatcher", "--base", current.Revision}
			case "reading":
				args = []string{"terms", "--set", "harbor", "HAR-ber", "--apply", "--base", current.Revision}
			case "selection":
				args = selectionArgs("01", alt.Ref, current.Revision, "Other reading.")
			case "retire":
				args = []string{"retire", "scene:01", "--base", current.Revision, "--reason", "Cut the opening."}
			case "strategy":
				script = `project.set_strategy("layered-scene@1")`
			case "script":
				script = workingLineEdit + `project.brief.update(title="Do not leak this")`
			case "script voice":
				script = `project.voice("dispatcher").direction = "Hold back."`
			case "script retire":
				script = `project.retire_scene("01","Cut the opening.")`
			}
			edit := func() commandResult {
				if script != "" {
					return hostedCommand(t, script, workingApplyArgs("consult", workingReason, "-")...)
				}
				return runCommand(t, args...)
			}
			needsSceneChoice(t, root, "scene:01", edit)
			requestRevision(t, current, "scene:01", "producer")
			assertSceneWrite(t, current, edit())
		})
	}
}

func Test_CUE_261_SharedVoiceNeedsCompleteCoverage(t *testing.T) {
	root, current, doc := workingProject(t)
	current = writeBookScene(t, current, "02", doc)
	for _, id := range []string{"01", "02"} {
		current, _, _ = transcriptTake(t, current, id, "first-"+id, 1200, 1200)
	}
	current = consultOnScenes(t, current)
	edit := func() commandResult {
		return hostedCommand(t, `project.voice("dispatcher").direction = "With urgency"`, workingApplyArgs("shared", workingReason, "-")...)
	}
	requestRevision(t, current, "scene:01", "producer")
	requestRevision(t, current, "scene:02", "agent")
	requestRevision(t, current, "script:02", "producer")
	needsSceneChoice(t, root, "scene:02", edit)
	requestRevision(t, current, "voice:dispatcher", "producer")
	token := readApproval(t, current, runCommand(t, "status"), "voice:dispatcher", "revision_requested")
	assertLedgerSuccess(t, runCommand(t, decideArgs(token, "note", "agent", "Do not erase the request.")...), current)
	current = assertSceneWrite(t, current, edit())
	readApproval(t, current, runCommand(t, "status"), "voice:dispatcher", "stale")
}

func Test_CUE_261_ScriptChoiceCoversDocumentOrReadingOnce(t *testing.T) {
	root, current, _ := workingProject(t)
	current, _, _ = transcriptTake(t, current, "01", "first", 1200, 1200)
	current = consultOnScenes(t, current)
	apply := func() commandResult {
		return hostedCommand(t, workingLineEdit, workingApplyArgs("script", workingReason, "-")...)
	}
	requestRevision(t, current, "script:01", "agent")
	needsSceneChoice(t, root, "scene:01", apply)
	requestRevision(t, current, "script:01", "producer")
	current = assertSceneWrite(t, current, apply())
	reading := func() commandResult {
		return runCommand(t, "terms", "--set", "harbor", "HAR-bor", "--apply", "--base", current.Revision)
	}
	needsSceneChoice(t, root, "scene:01", reading)
	requestRevision(t, current, "script:01", "producer")
	current = assertSceneWrite(t, current, reading())
	needsSceneChoice(t, root, "scene:01", func() commandResult {
		return runCommand(t, "terms", "--remove", "harbor", "--apply", "--base", current.Revision)
	})
}

func Test_CUE_262_OnlyTheRegenerationPairCanSwitch(t *testing.T) {
	relay := openRouterRelay(t)
	f := newRetakeProduction(t, relay)
	f.current = consultOnScenes(t, f.current)
	f.issue = readEditorialIssue(t, f.current, f.reopen(t, "issues", f.issue.ID))
	choice := f.reopen(t, issueDecisionArgs(f.issue, "regenerate", "producer", retakeDecisionReason)...)
	f.issue = assertIssueResolution(t, f.current, choice, f.issue, "regenerate", "producer", retakeDecisionReason, "consultative")
	f.decisionVersion = f.issue.IssueVersion
	changed := f.doc
	changed.Notes = "Rehearse the warning."
	needsSceneChoice(t, f.root, "scene:01", func() commandResult {
		return f.reopen(t, "import", "scene", sceneInput(t, changed), "--id", "01", "--base", f.current.Revision)
	})
	needsSceneChoice(t, f.root, "scene:01", func() commandResult {
		return f.reopen(t, "import", "voice", sceneInput(t, dispatcherCard), "--id", "dispatcher", "--base", f.current.Revision)
	})
	requestRevision(t, f.current, "script:01", "producer")
	f.reviseDirection(t)
	_, _, replacement := f.deliverRetake(t, f.quote(t), retakeAudio(relay))
	f.current = assertSceneWrite(t, f.current, f.reopen(t, selectionArgs("01", replacement.Ref, f.current.Revision, "Listen to the replacement.")...))
	var other recordingView
	f.current, other, _ = transcriptTake(t, f.current, "01", "unrelated", 1400, -4000)
	needsSceneChoice(t, f.root, "scene:01", func() commandResult {
		return f.reopen(t, selectionArgs("01", other.Ref, f.current.Revision, "Another version.")...)
	})
	assertLedgerSuccess(t, f.reopen(t, "takes", "01", "--keep", "replacement", replacement.Ref, "--reason", "Keep the retake."), f.current)
	assertSceneWrite(t, f.current, f.reopen(t, "takes", "01", "--restore", retakePriorName, "--from", "replacement"))
}

func Test_CUE_263_UnrecordedAdditionsAndRestoration(t *testing.T) {
	_, current, doc := workingProject(t)
	current = consultOnScenes(t, current)
	doc.Notes = "Ready for a rehearsal."
	current = writeBookScene(t, current, "01", doc, "--base", current.Revision)
	result := hostedCommand(t, workingLineEdit+`
project.add_voice("extra",name="Extra",direction="Softly")
project.add_scene("new", title="Closing",source=project.source("pier"))
project.brief.update(title="Weather watch", bible="Keep the signal clear.")
`, workingApplyArgs("new", workingReason, "-")...)
	readWorkingCommit(t, result, current, workingReason, true)
	current, _, _ = transcriptTake(t, result.projectIdentity, "01", "first", 1200, 1200)
	current = assertSceneWrite(t, current, hostedCommand(t, `project.voice("extra").direction="Dry"
project.add_sound("call",project.scene("01").take("performance").audio.clip(0,100))`, workingApplyArgs("unused", workingReason, "-")...))
	requestRevision(t, current, "scene:01", "producer")
	current = assertSceneWrite(t, current, runCommand(t, "retire", "scene:01", "--base", current.Revision, "--reason", "Hold the opening."))
	assertSceneWrite(t, current, runCommand(t, "restore", "scene:01", "--base", current.Revision, "--reason", "Restore the opening."))
}

func Test_CUE_077_ConsultativeApplyRequiresOnlyMissingChoices(t *testing.T) {
	root, current, _ := workingProject(t)
	current, _, _ = transcriptTake(t, current, "01", "first", 1200, 1200)
	current = consultOnScenes(t, current)
	edit := func() commandResult {
		return hostedCommand(t, workingLineEdit+`project.brief.update(title="New tide")`, workingApplyArgs("permitted", workingReason, "-")...)
	}
	needsSceneChoice(t, root, "scene:01", edit)
	requestRevision(t, current, "scene:01", "producer")
	readWorkingCommit(t, edit(), current, workingReason, true)
}
