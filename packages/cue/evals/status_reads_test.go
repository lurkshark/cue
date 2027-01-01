package evals_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

const openingStatus = `project.status(ref="scene:01")`
const reviseOpeningTitle = `project.scene("01").set_title("Revised opening")`
const reviseSecondTitle = `project.scene("02").set_title("Revised second scene")`
const twoSceneTitles = `[project.scene("01").title, project.scene("02").title]`

func Test_CUE_393_SceneStatusIgnoresAnUnrelatedSavedChange(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	createSceneFixture(t, root)
	_, staged := preview(t, root, previewTime, "report("+openingStatus+")\n"+reviseOpeningTitle)
	opening := onlyChange(t, staged)
	requireAuthoringReports(t, staged, 1)

	now := previewTime.Add(time.Second)
	second := onlyChange(t, decodePreview(t, callInNewProcess(t, root, now, "run", "-e", reviseSecondTitle)))
	changes := evalAt[[]savedChange](t, root, now, "project.changes")
	if !slices.ContainsFunc(changes, func(change savedChange) bool {
		return change.ID == second.ID && change.State == "pending"
	}) {
		t.Fatalf("the unrelated edit must be pending, got %+v", changes)
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, now, openingStatus), staged.Reports[0])
	receiptOf(t, applyAt(t, root, now, opening.ID, "Apply the title while the second edit is pending"))
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, now, twoSceneTitles), []byte(`["Revised opening","Second scene"]`))
}

func Test_CUE_435_SceneStatusTitleEditsSurviveEitherCommitOrder(t *testing.T) {
	for _, order := range []struct {
		name    string
		indices [2]int
	}{
		{"opening first", [2]int{0, 1}},
		{"second scene first", [2]int{1, 0}},
	} {
		t.Run(order.name, func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			createSceneFixture(t, root)
			initial, staged := preview(t, root, previewTime, "report("+openingStatus+")\n"+reviseOpeningTitle)
			requireAuthoringReports(t, staged, 1)
			now := previewTime.Add(time.Second)
			second := callInNewProcess(t, root, now, "run", "-e", reviseSecondTitle)
			changes := [2]savedChange{onlyChange(t, staged), onlyChange(t, decodePreview(t, second))}
			first := callInNewProcess(t, root, now, "apply", changes[order.indices[0]].ID, "--reason", "Commit the first title in this order")
			firstReceipt, _ := receiptOf(t, first)
			if firstReceipt.PriorRevision != initial.Revision || firstReceipt.Revision == initial.Revision {
				t.Errorf("first apply must advance the original revision %q, got %s", initial.Revision, first.body)
			}
			if order.indices[0] == 1 {
				assertEqualJSON(t, evalAt[json.RawMessage](t, root, now, openingStatus), staged.Reports[0])
			}
			last := applyAt(t, root, now, changes[order.indices[1]].ID, "Commit the remaining title")
			lastReceipt, _ := receiptOf(t, last)
			if lastReceipt.PriorRevision != firstReceipt.Revision || lastReceipt.Revision == firstReceipt.Revision {
				t.Errorf("second apply must advance revision %q, got %s", firstReceipt.Revision, last.body)
			}
			read := callInNewProcess(t, root, now, "eval", twoSceneTitles)
			assertEqualJSON(t, evalValue[json.RawMessage](t, read), []byte(`["Revised opening","Revised second scene"]`))
			if read.Revision != lastReceipt.Revision {
				t.Errorf("both titles should be visible at revision %q, got %s", lastReceipt.Revision, read.body)
			}
		})
	}
}

func Test_CUE_393_SceneStatusTracksTheInspectedScene(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	createSceneFixture(t, root)
	_, staged := preview(t, root, previewTime, "report("+openingStatus+")\n"+reviseSecondTitle)
	dependent := onlyChange(t, staged)
	now := previewTime.Add(time.Second)
	_, newer := preview(t, root, now, reviseOpeningTitle)
	intervening := applyAt(t, root, now, onlyChange(t, newer).ID, "Commit an edit to the inspected scene")
	receiptOf(t, intervening)

	result := applyAt(t, root, now, dependent.ID, "Try the title based on the earlier opening")
	diagnostic := scriptFailure(t, result, "STALE_CHANGE")
	if !slices.ContainsFunc(diagnostic.Changed, func(ref json.RawMessage) bool { return string(ref) == `"scene:01"` }) {
		t.Errorf("stale apply must identify the inspected scene, got %s", result.body)
	}
	read := callScript(t, root, "", now, "", "eval", twoSceneTitles)
	assertEqualJSON(t, evalValue[json.RawMessage](t, read), []byte(`["Revised opening","Second scene"]`))
	if read.projectIdentity != intervening.projectIdentity {
		t.Errorf("stale apply must leave the intervening revision unchanged, got %s", read.body)
	}
}

func Test_CUE_393_SceneStatusPreservesExplicitChangesCollectionRead(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	createSceneFixture(t, root)
	initial, staged := preview(t, root, previewTime, "report(project.changes)\nreport("+openingStatus+")\n"+reviseOpeningTitle)
	dependent := onlyChange(t, staged)
	now := previewTime.Add(time.Second)
	_, unrelated := preview(t, root, now, reviseSecondTitle)
	onlyChange(t, unrelated)

	result := applyAt(t, root, now, dependent.ID, "Try the title based on the earlier changes collection")
	diagnostic := scriptFailure(t, result, "STALE_CHANGE")
	changed, err := json.Marshal(diagnostic.Changed)
	requireOK(t, err)
	assertEqualJSON(t, changed, []byte(`["changes"]`))
	read := callScript(t, root, "", now, "", "eval", twoSceneTitles)
	assertEqualJSON(t, evalValue[json.RawMessage](t, read), []byte(`["First scene","Second scene"]`))
	if read.projectIdentity != initial.projectIdentity {
		t.Errorf("stale apply must leave the initial scene revision unchanged, got %s", read.body)
	}
}

func Test_CUE_435_SceneStatusPreservesExplicitSceneOrderRead(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	createSceneFixture(t, root)
	const code = `for scene in project.scenes:
    report(scene.title)
report(project.status(ref="scene:01"))
` + reviseOpeningTitle
	_, staged := preview(t, root, previewTime, code)
	dependent := onlyChange(t, staged)
	requireAuthoringReports(t, staged, 3)
	assertEqualJSON(t, staged.Reports[0], []byte(`"First scene"`))
	assertEqualJSON(t, staged.Reports[1], []byte(`"Second scene"`))

	now := previewTime.Add(time.Second)
	_, reordered := preview(t, root, now, `project.program.set_order(["02", "01"])`)
	intervening := applyAt(t, root, now, onlyChange(t, reordered).ID, "Reverse the scene order")
	receiptOf(t, intervening)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, now, openingStatus), staged.Reports[2])

	result := applyAt(t, root, now, dependent.ID, "Try the title based on the earlier scene order")
	diagnostic := scriptFailure(t, result, "STALE_CHANGE")
	if !slices.ContainsFunc(diagnostic.Changed, func(ref json.RawMessage) bool { return string(ref) == `"scenes"` }) {
		t.Errorf("stale apply must identify the scene collection, got %s", result.body)
	}
	read := callScript(t, root, "", now, "", "eval", `[scene.title for scene in project.scenes]`)
	assertEqualJSON(t, evalValue[json.RawMessage](t, read), []byte(`["Second scene","First scene"]`))
	if read.projectIdentity != intervening.projectIdentity {
		t.Errorf("stale apply must leave the reordered revision unchanged, got %s", read.body)
	}
}

func Test_CUE_435_SceneStatusIgnoresUnrelatedSceneMembershipAndOrder(t *testing.T) {
	for _, change := range []struct{ name, code string }{
		{"addition", `project.add_scene("03", title="Third scene", source=project.source("story"))`},
		{"retirement", `project.scene("02").retire("The second scene is no longer needed")`},
		{"reordering", `project.program.set_order(["02", "01"])`},
	} {
		t.Run(change.name, func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			createSceneFixture(t, root)
			_, staged := preview(t, root, previewTime, "report("+openingStatus+")\n"+reviseOpeningTitle)
			dependent := onlyChange(t, staged)
			requireAuthoringReports(t, staged, 1)

			now := previewTime.Add(time.Second)
			_, membership := preview(t, root, now, change.code)
			intervening := applyAt(t, root, now, onlyChange(t, membership).ID, "Commit the other scene work")
			receiptOf(t, intervening)
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, now, openingStatus), staged.Reports[0])

			result := applyAt(t, root, now, dependent.ID, "Apply the title based on the unchanged scene status")
			receipt, _ := receiptOf(t, result)
			if receipt.PriorRevision != intervening.Revision {
				t.Errorf("title apply must start at revision %q, got %s", intervening.Revision, result.body)
			}
			if title := evalAt[string](t, root, now, `project.scene("01").title`); title != "Revised opening" {
				t.Errorf("opening title = %q, want Revised opening", title)
			}
		})
	}
}

func Test_CUE_393_SceneStatusTracksNewWaitingWorkInScope(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup, "Save the opening scene")
	const status = `project.status(ref="scene:07")`
	initial, staged := preview(t, root, previewTime, "report("+status+")\n"+titleEdit("Title chosen before recording work"))
	dependent := onlyChange(t, staged)
	requireAuthoringReports(t, staged, 1)
	before := decodeNextStatus(t, staged.Reports[0])
	originalTitle := evalAt[string](t, root, previewTime, "project.title")

	path, _ := recordingWAV(t, t.TempDir(), "keeper.wav", 2, 48*2000, 2200)
	newWork := saveRecordingScript(t, root, "", `project.voice("keeper").set_reference(files["keeper"].audio)`, "keeper="+path)
	if _, listed := waitingChoiceItems(t, before.Editorial)[newWork.ID]; listed {
		t.Fatalf("status already listed the unsaved reference change %q", newWork.ID)
	}
	now := previewTime.Add(time.Second)
	read := callScript(t, root, "", now, "", "eval", status)
	current := decodeNextStatus(t, evalValue[json.RawMessage](t, read))
	waitingGenerationNeeds(t, current.Editorial, newWork.ID)
	if read.projectIdentity != initial.projectIdentity {
		t.Errorf("saving the waiting work must leave the original revision unchanged, got %s", read.body)
	}

	result := applyAt(t, root, now, dependent.ID, "Try to apply the title before reviewing the new work")
	if diagnostic := scriptFailure(t, result, "STALE_CHANGE"); len(diagnostic.Changed) == 0 {
		t.Errorf("stale apply must identify the changed dependency, got %s", result.body)
	}
	evalTitle(t, root, now, originalTitle, initial.projectIdentity)
}
