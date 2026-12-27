package evals_test

import (
	"strings"
	"testing"
)

const documentRead = `project.scene("01").script.document()`

func Test_CUE_264_CurrentDetachedImportDocument(t *testing.T) {
	root, current, doc := workingProject(t)
	before := snapshotTree(t, root)
	raw := evalHosted(t, documentRead)
	assertHostedValue(t, raw, doc)
	assertLedgerSuccess(t, runCommand(t, "import", "scene", sceneInput(t, raw), "--id", "01", "--base", current.Revision), current)
	preview := hostedCommand(t, workingLineEdit+`
scene = project.scene("01")
d = scene.script.document()
report(d)
d["beat"] = "Discard this"
d["cues"][1]["text"] = "Discard this too"
report(scene.script.document())
`, "run", "-")
	doc.Cues[1].Text = workingLine
	for _, report := range workingPreviewReports(t, preview, 2) {
		assertHostedValue(t, report, doc)
	}
	assertTree(t, root, before)
}

const replaceScene = `
scene = project.scene("01")
d = scene.script.document()
d["beat"] = "The signal dies."
d.pop("location")
d["notes"] = "Fade to silence"
d["cues"] = [{"id":"wind","kind":"ambience","description":"Low wind","duration_ms":12000,"start_ms":0},d["cues"][1]]
d["turns"][0]["delivery"] = "Barely audible"
scene.set_document(d)
`

func Test_CUE_265_ReplacePreviewApplyAndReimport(t *testing.T) {
	root, current, doc := workingProject(t)
	before := snapshotTree(t, root)
	zero := 0
	doc.Beat, doc.Notes = "The signal dies.", "Fade to silence"
	doc.Location = ""
	doc.Cues[0] = sceneCue{ID: "wind", Kind: "ambience", Description: "Low wind", DurationMS: 12000, StartMS: &zero}
	doc.Turns[0].Delivery = "Barely audible"
	preview := hostedCommand(t, replaceScene+`report(scene.script.document())`, "run", "-")
	assertHostedValue(t, workingPreviewReports(t, preview, 1)[0], doc)
	assertImpactSet(t, "replaced scene", readImpact(t, current, preview).AffectedScenes, "scene:01")
	assertTree(t, root, before)
	applied := hostedCommand(t, replaceScene+workingLineEdit, workingApplyArgs("replace", workingReason, "-")...)
	readWorkingCommit(t, applied, current, workingReason, true)
	doc.Cues[1].Text = workingLine
	current = applied.projectIdentity
	assertBookDocument(t, current, "scene:01", doc)
	assertLedgerSuccess(t, runCommand(t, "import", "scene", sceneInput(t, doc), "--id", "01", "--base", current.Revision), current)
	const same = `scene = project.scene("01")
scene.set_document(scene.script.document())`
	assertEmptyImpact(t, readImpact(t, current, hostedCommand(t, same, "run", "-")))
	readWorkingCommit(t, hostedCommand(t, same, workingApplyArgs("same", workingReason, "-")...), current, workingReason, false)
}

func Test_CUE_265_RecordedDocumentNeedsChoice(t *testing.T) {
	root, current, _ := workingProject(t)
	current, _, _ = transcriptTake(t, current, "01", "original", 1000, 3200)
	current = consultOnScenes(t, current)
	edit := func() commandResult {
		return hostedCommand(t, replaceScene, workingApplyArgs("recorded", workingReason, "-")...)
	}
	needsSceneChoice(t, root, "scene:01", edit)
	requestRevision(t, current, "script:01", "producer")
	assertSceneWrite(t, current, edit())
}

func Test_CUE_265_DocumentExamples(t *testing.T) {
	workingProject(t)
	for _, name := range []string{"Script.document", "Scene.set_document"} {
		symbol := findHostedSymbol(t, readHostedAPI(t, runCommand(t, "api", name)), name)
		for _, example := range symbol.Examples {
			if status, raw := invokeHosted(t, example.Stdin, example.Args...); status != 0 {
				t.Errorf("%s example failed: %s", name, raw)
			}
		}
	}
}

func Test_CUE_266_StagedVoiceAndLayeredJobName(t *testing.T) {
	_, current, doc := workingProject(t)
	script := `project.set_strategy("layered-scene@1")
project.add_voice("pilot",name="Pilot",direction="Calm")
scene=project.scene("01")
d=scene.script.document()
d["cues"][1]["voice"]="pilot"
d["cues"][0]["id"]="performance"
scene.set_document(d)`
	got := hostedCommand(t, script, workingApplyArgs("cast", workingReason, "-")...)
	readWorkingCommit(t, got, current, workingReason, true)
	doc.Cues[1].Voice = "pilot"
	doc.Cues[0].ID = "performance"
	assertBookDocument(t, got.projectIdentity, "scene:01", doc)
	assertLedgerSuccess(t, runCommand(t, "import", "scene", sceneInput(t, doc), "--id", "01", "--base", got.Revision), got.projectIdentity)
}

func Test_CUE_266_DocumentRejectionMatchesImportAndRollsBack(t *testing.T) {
	root, current, doc := workingProject(t)
	before := snapshotTree(t, root)
	doc.Cues[0].DurationMS = -1
	invalid := runCommand(t, "import", "scene", sceneInput(t, doc), "--id", "01", "--base", current.Revision)
	assertSceneRejection(t, invalid, "")
	const start = `project.brief.update(title="Discard this")
scene=project.scene("01")
d=scene.script.document()
`
	refused := hostedCommand(t, start+`d["cues"][0]["duration_ms"]=-1
scene.set_document(d)`, workingApplyArgs("bad", workingReason, "-")...)
	assertSceneRejection(t, refused, invalid.Error.Code)
	assertSceneErrorSubject(t, refused, "chime")
	unknown := map[string]any{"bogus_field": true}
	invalid = runCommand(t, "import", "scene", sceneInput(t, unknown), "--id", "01", "--base", current.Revision)
	assertSceneRejection(t, invalid, "")
	refused = hostedCommand(t, start+`scene.set_document({"bogus_field":True})`, workingApplyArgs("field", workingReason, "-")...)
	assertSceneRejection(t, refused, invalid.Error.Code)
	if !strings.Contains(string(refused.body), "bogus_field") {
		t.Errorf("missing bad field in %s", refused.body)
	}
	assertTree(t, root, before)
	assertSceneWrite(t, current, runCommand(t, "retire", "scene:01", "--base", current.Revision, "--reason", "Cut it."))
	before = snapshotTree(t, root)
	refused = hostedCommand(t, start+`d["beat"]="Return to the harbor."
scene.set_document(d)`, workingApplyArgs("retired", workingReason, "-")...)
	assertPlaybackFailure(t, refused, "SCENE_RETIRED")
	assertTree(t, root, before)
}
