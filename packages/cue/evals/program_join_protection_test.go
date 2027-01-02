package evals_test

import (
	"encoding/json"
	"regexp"
	"strconv"
	"testing"
)

const overlapOpeningChapters = `program.overlap("07", "08", ms=100)`
const clearOpeningJoin = `program.clear_join("07", "08")`

func programJoinState(t *testing.T, root string) json.RawMessage {
	t.Helper()
	return evalAt[json.RawMessage](t, root, previewTime,
		`[project.revision, [s.id for s in project.scenes], [[c.id, c.state] for c in project.changes]]`)
}

func assertProgramJoinRejection(t *testing.T, root string, before json.RawMessage, result commandResult, first, second string) {
	t.Helper()
	assertEqualJSON(t, programJoinState(t, root), before)
	diagnostic := scriptFailure(t, result, "INVALID_PROGRAM")
	clearCall := regexp.MustCompile(`\bclear_join\(\s*(?:first\s*=\s*)?['"](?:scene:)?` + regexp.QuoteMeta(first) +
		`['"]\s*,\s*(?:second\s*=\s*)?['"](?:scene:)?` + regexp.QuoteMeta(second) + `['"]\s*\)`)
	if !clearCall.MatchString(diagnostic.Message) {
		t.Errorf("the diagnostic must give the clear_join call for scenes %s and %s, got %q", first, second, diagnostic.Message)
	}
}

func Test_CUE_670_RejectsInsertionAndAllowsClearAndInsertTogether(t *testing.T) {
	root := recordedProgram(t, 2)
	const insert = `project.add_scene("09", title="An interruption", source=project.source("story"), after=project.scene("07"))`
	t.Run("staged overlap", func(t *testing.T) {
		before := programJoinState(t, root)
		result := runRecordingScript(t, root, "", programScript+overlapOpeningChapters+"\n"+insert)
		assertProgramJoinRejection(t, root, before, result, "07", "08")
	})
	commitIntake(t, root, programScript+overlapOpeningChapters, "Overlap the first two scenes")
	t.Run("insertion", func(t *testing.T) {
		before := programJoinState(t, root)
		result := runRecordingScript(t, root, "", insert)
		assertProgramJoinRejection(t, root, before, result, "07", "08")
		assertProgramRange(t, root, "08", 300, 700)
	})
	t.Run("clear and insert", func(t *testing.T) {
		commitIntake(t, root, programScript+clearOpeningJoin+"\n"+insert, "Clear the overlap and insert the new scene in one change")
		assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:07", "scene:09", "scene:08")
		assertProgramRange(t, root, "08", 400, 800)
	})
}

func Test_CUE_670_RejectsRestorationBetweenOverlappedScenes(t *testing.T) {
	root := recordedProgram(t, 3)
	commitIntake(t, root, `project.scene("08").retire("Remove the middle scene")`, "Retire the middle scene")
	commitIntake(t, root, programScript+`program.overlap("07", "09", ms=85)`, "Overlap the new neighbors")
	before := programJoinState(t, root)
	result := runRecordingScript(t, root, "", `project.scene("08").restore("Return the middle scene")`)
	assertProgramJoinRejection(t, root, before, result, "07", "09")
	assertProgramRange(t, root, "09", 315, 715)
}

func Test_CUE_670_ApplyChecksOverlapCommittedAfterPreview(t *testing.T) {
	root := recordedProgram(t, 2)
	pending := saveRecordingScript(t, root, "", addProgramScene("09", "07"))
	commitIntake(t, root, programScript+overlapOpeningChapters, "Set an overlap after the insertion preview was saved")
	before := programJoinState(t, root)
	result := applyAt(t, root, previewTime, pending.ID, "Apply the saved insertion after the overlap")
	assertProgramJoinRejection(t, root, before, result, "07", "08")
	assertProgramRange(t, root, "08", 300, 700)
}

func Test_CUE_533_ReorderingCannotSplitAnOverlap(t *testing.T) {
	root := recordedProgram(t, 3)
	commitIntake(t, root, programScript+overlapOpeningChapters, "Overlap the first two scenes")
	const order = `program.set_order(["07", "09", "08"])`
	t.Run("move into overlap", func(t *testing.T) {
		before := programJoinState(t, root)
		result := runRecordingScript(t, root, "", programScript+order)
		assertProgramJoinRejection(t, root, before, result, "07", "08")
		assertProgramRange(t, root, "08", 300, 700)
	})
	t.Run("move after clearing", func(t *testing.T) {
		commitIntake(t, root, programScript+clearOpeningJoin+"\n"+order, "Clear the overlap and reorder the scenes")
		assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:07", "scene:09", "scene:08")
		assertProgramRange(t, root, "08", 800, 1200)
	})
}

func Test_CUE_670_ScreenplayKeepsAnExistingOverlap(t *testing.T) {
	root := recordedProgram(t, 2)
	commitIntake(t, root, programScript+overlapOpeningChapters, "Overlap the first two scenes")
	const newScene = "[scene 09] Closing scene\n@keeper #closing\nWe have made it through."
	const section = `def section(id):
    scene = project.scene(id)
    return "[scene " + id + "] " + scene.title + "\n" + scene.script.text
`
	commitIntake(t, root, section+`project.set_script(section("07") + "\n\n" + `+strconv.Quote(newScene)+
		` + "\n\n" + section("08"))`, "Add a scene from screenplay text that also names the overlapped scenes")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:07", "scene:08", "scene:09")
	assertProgramRange(t, root, "08", 300, 700)
}

func Test_CUE_671_ClearsOverlapWhileOneSceneIsRetired(t *testing.T) {
	root := recordedProgram(t, 2)
	commitIntake(t, root, programScript+overlapOpeningChapters, "Overlap the first two scenes")
	const retire = `project.scene("08").retire("Remove the second scene for now")`
	const restore = `project.scene("08").restore("Return the second scene")`
	commitIntake(t, root, retire, "Retire one of the overlapped scenes")
	commitIntake(t, root, restore, "Restore it with the stored overlap")
	assertProgramRange(t, root, "08", 300, 700)
	commitIntake(t, root, retire, "Retire the second scene again")
	commitIntake(t, root, programScript+clearOpeningJoin, "Clear the overlap while the second scene is retired")
	commitIntake(t, root, restore, "Restore the scene after clearing its overlap")
	assertProgramRange(t, root, "08", 400, 800)
}

func Test_CUE_671_ClearsGapAfterScenesBecomeNonneighbors(t *testing.T) {
	root := recordedProgram(t, 3)
	commitIntake(t, root, programScript+`program.set_gap(before="08", ms=80)
program.set_order(["07", "09", "08"])`, "Keep the gap with its incoming scene while reordering")
	assertProgramRange(t, root, "08", 880, 1280)
	commitIntake(t, root, programScript+clearOpeningJoin, "Clear the old join after its scenes have been separated")
	assertProgramRange(t, root, "08", 800, 1200)
}

func Test_CUE_671_ClearingAnAbsentJoinStagesNothing(t *testing.T) {
	root := recordedProgram(t, 3)
	commitIntake(t, root, programScript+overlapOpeningChapters, "Store a different join")
	for _, code := range []string{
		`program.clear_join("08", "09")`,
		`program.clear_join("07", "09")`,
	} {
		_, output := preview(t, root, previewTime, programScript+code)
		if len(output.Changes) != 0 {
			t.Errorf("%s staged a change for an absent join: %+v", code, output.Changes)
		}
	}
	assertProgramRange(t, root, "08", 300, 700)
}
