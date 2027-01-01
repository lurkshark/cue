package evals_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func Test_CUE_424_InsertingSceneKeepsOtherSceneRecording(t *testing.T) {
	root := authoringProject(t)
	requireScriptHelp(t, root, "scene.add_take", "takes-and-sounds")
	authoringSceneWithTake(t, root, "")
	const take = authoringScene + `.take("performance").digest`
	before := authoringTakeDigest(t, root, take)
	insertAroundRecordedScene(t, root)
	if after := authoringTakeDigest(t, root, take); after != before {
		t.Errorf("inserting scenes changed the selected recording from %q to %q", before, after)
	}
}

func Test_CUE_424_InsertingSceneKeepsOtherSceneEdit(t *testing.T) {
	root := authoringProject(t)
	requireScriptHelp(t, root, "scene.set_edit", "edit-performances")
	requireScriptHelp(t, root, "scene.add_take", "takes-and-sounds")
	authoringSceneWithTake(t, root, "")
	const scene = `project.scene("07")`
	const audio = scene + ".edit.audio"
	commitIntake(t, root, `scene = project.scene("07")
scene.set_edit(scene.take("performance").audio.clip(0, 425))`, "Keep the first 425 milliseconds of the selected take")
	if before := evalAt[int](t, root, previewTime, audio+".duration_ms"); before != 425 {
		t.Fatalf("the selected edit should be 425 ms long, got %d", before)
	}
	history := evalAt[json.RawMessage](t, root, previewTime, scene+".edit.history()")
	insertAroundRecordedScene(t, root)
	if after := evalAt[int](t, root, previewTime, audio+".duration_ms"); after != 425 {
		t.Errorf("inserting scenes changed the selected edit to %d ms", after)
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, scene+".edit.history()"), history)
}

func Test_CUE_427_RetiringSceneKeepsItsRecording(t *testing.T) {
	root := authoringProject(t)
	requireScriptHelp(t, root, "scene.add_take", "takes-and-sounds")
	authoringSceneWithTake(t, root, "")
	const selected = authoringScene + `.take("performance").digest`
	const retained = `project.take("local-pier").digest`
	before := authoringTakeDigest(t, root, selected)
	commitIntake(t, root, authoringScene+`.retire("Postpone the pier scene")`, "Retire the recorded scene")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"))
	if retired := authoringTakeDigest(t, root, retained); retired != before {
		t.Errorf("retiring the scene changed its recording from %q to %q", before, retired)
	}
	commitIntake(t, root, authoringScene+`.restore("Return to the pier scene")`, "Restore the recorded scene")
	if restored := authoringTakeDigest(t, root, selected); restored != before {
		t.Errorf("restoration selected a different recording: %q, want %q", restored, before)
	}
}

func Test_CUE_427_RetiringSceneKeepsEarlierHistory(t *testing.T) {
	root := authoringProject(t)
	requireScriptHelp(t, root, "scene.history", "policy-and-decisions")
	commitIntake(t, root, authoringSetup, "Write the pier scene")
	commitIntake(t, root, authoringScene+`.line("opening").set_text("The lantern is unlit.")`, "Revise the opening line")
	const history = authoringScene + ".history()"
	before := evalAt[[]json.RawMessage](t, root, previewTime, history)
	if len(before) < 2 {
		t.Fatalf("scene history should include creation and revision, got %s", before)
	}
	commitIntake(t, root, authoringScene+`.retire("Postpone the pier scene")`, "Retire the scene")
	commitIntake(t, root, authoringScene+`.restore("Return to the pier scene")`, "Restore the scene")
	result := callInNewProcess(t, root, previewTime, "eval", history)
	after := evalValue[[]json.RawMessage](t, result)
	if len(after) < len(before)+2 {
		t.Fatalf("history should retain earlier work plus retirement and restoration, got %s", result.body)
	}
	for i, entry := range before {
		assertEqualJSON(t, after[i], entry)
	}
}

func Test_CUE_432_ReplacingOnlyWordsKeepsSelectedTake(t *testing.T) {
	root := authoringProject(t)
	requireScriptHelp(t, root, "scene.add_take", "takes-and-sounds")
	authoringSceneWithTake(t, root, "")
	const selected = authoringScene + `.take("performance")`
	before := authoringTakeDigest(t, root, selected+".digest")
	snapshot := evalAt[string](t, root, previewTime, selected+".script")
	if !strings.Contains(snapshot, "The lantern is moving.") {
		t.Fatalf("take script should contain its recorded wording, got %q", snapshot)
	}
	replaceAuthoringWords(t, root)
	if after := authoringTakeDigest(t, root, selected+".digest"); after != before {
		t.Errorf("changing words replaced the recording: %q, want %q", after, before)
	}
	if recorded := evalAt[string](t, root, previewTime, selected+".script"); recorded != snapshot {
		t.Errorf("changing words changed the recorded script from %q to %q", snapshot, recorded)
	}
}

func Test_CUE_432_ReplacingOnlyWordsKeepsLinePlacementAnchor(t *testing.T) {
	root := authoringProject(t)
	requireScriptHelp(t, root, "scene.place", "place-sounds")
	requireScriptHelp(t, root, "take.set_mark", "find-passages")
	requireScriptHelp(t, root, "scene.add_take", "takes-and-sounds")
	authoringSceneWithTake(t, root, `
project.add_sound("bell", files["recording"].audio)`)
	commitIntake(t, root, `scene = project.scene("07")
scene.take("performance").set_mark("opening", start_ms=110, end_ms=210)`, "Confirm the opening line on the selected take")
	commitIntake(t, root, `scene = project.scene("07")
scene.place(project.sound("bell").audio, id="after-opening", after=scene.line("opening"), offset_ms=25)`, "Anchor the bell after the opening line")
	const position = authoringScene + `.placement("after-opening").start_ms`
	const expected = 235
	if before := evalAt[int](t, root, previewTime, position); before != expected {
		t.Fatalf("expected a resolved start of %d ms, got %d", expected, before)
	}
	replaceAuthoringWords(t, root)
	if after := evalAt[int](t, root, previewTime, position); after != expected {
		t.Errorf("rewording the anchor changed the resolved start to %d ms, want %d", after, expected)
	}
}

func authoringSceneWithTake(t *testing.T, root, additional string) {
	t.Helper()
	commitIntake(t, root, authoringSetup+`project.set_strategy("integrated-scene@2")`, "Write a scene for a synthetic recording")
	path := scriptAudioFixture(t)
	result := callScript(t, root, "", previewTime, "", "run", "--file", "recording="+path, "-e",
		authoringScene+`.add_take("performance", files["recording"].audio, id="local-pier")`+additional)
	saved := onlyChange(t, decodePreview(t, result))
	receiptOf(t, applyAt(t, root, previewTime, saved.ID, "Import the synthetic recording"))
}

func authoringTakeDigest(t *testing.T, root, expression string) string {
	t.Helper()
	digest := evalAt[string](t, root, previewTime, expression)
	if digest == "" {
		t.Fatal("expected a nonempty recording digest")
	}
	return digest
}

func insertAroundRecordedScene(t *testing.T, root string) {
	t.Helper()
	commitIntake(t, root, `story = project.source("story")
project.add_scene("02", title="The shed", source=story)
project.add_scene("03", title="The gate", source=story, after=project.scene("07"))`, "Insert a scene between the pier and the shed")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:07", "scene:03", "scene:02")
}

func replaceAuthoringWords(t *testing.T, root string) {
	t.Helper()
	commitIntake(t, root, `scene = project.scene("07")
scene.set_script(scene.script.text.replace("The lantern is moving.", "The lantern has gone out."))`, "Only change the opening words")
	if changed := evalAt[string](t, root, previewTime, authoringScene+`.line("opening").text`); changed != "The lantern has gone out." {
		t.Errorf("the words in the original cue were not replaced: %q", changed)
	}
}
