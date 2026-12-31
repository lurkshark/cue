package evals_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func requireScriptHelp(t *testing.T, root, topic, prerequisite string) {
	t.Helper()
	result := callScript(t, root, "", previewTime, "", "help", topic)
	if result.status != 0 && result.Error.Code == "USAGE" {
		t.Skipf("%s supplies help and behavior for %s", prerequisite, topic)
	}
	successJSON[json.RawMessage](t, result)
}

func Test_CUE_386_NamedFileAccessDoesNotReadItsSiblings(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	dir := t.TempDir()
	named, hidden := filepath.Join(dir, "named.txt"), filepath.Join(dir, "hidden.txt")
	contents := "report(\"The file is data\")\n"
	requireOK(t, os.WriteFile(named, []byte(contents), 0o600))
	requireOK(t, os.WriteFile(hidden, []byte("private sibling file text"), 0o600))
	result := callScript(t, root, "", previewTime, "", "eval", "--file", "story="+named, `files["story"].text`)
	if result.status != 0 && result.Error.Code == "USAGE" {
		t.Skip("script-inputs supplies --file")
	}
	if got := evalValue[string](t, result); got != contents {
		t.Errorf("the named file contents should be %q, got %q", contents, got)
	}
	for _, expr := range []string{`files["hidden"].text`, `files[` + strconv.Quote(hidden) + `].text`} {
		result := callScript(t, root, "", previewTime, "", "eval", "--file", "story="+named, expr)
		scriptFailure(t, result, "")
		if bytes.Contains(result.body, []byte("private sibling file text")) {
			t.Errorf("unnamed file contents were returned: %s", result.body)
		}
	}
}

func scriptAudioFixture(t *testing.T) string {
	t.Helper()
	samples, err := os.ReadFile("../../../testdata/radio/relay.wav")
	requireOK(t, err)
	path := filepath.Join(t.TempDir(), "synthetic.wav")
	requireOK(t, os.WriteFile(path, samples, 0o600))
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	return path
}

func playbackPreview(t *testing.T, root, path string) runPreview {
	t.Helper()
	result := callScript(t, root, "", previewTime, "", "run", "--file", "sample="+path,
		"-e", `listen(files["sample"].audio, label="Synthetic test recording")`)
	output := decodePreview(t, result)
	if len(output.Audio) != 1 || len(output.Changes) != 0 {
		t.Fatalf("preview must return exactly one audio entry, got %s", result.body)
	}
	return output
}

func Test_CUE_384_EvalRefusesAPlayableAudioOperation(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "listen", "listen")
	path := scriptAudioFixture(t)
	playbackPreview(t, root, path)
	result := callScript(t, root, "", previewTime, "", "eval", "--file", "sample="+path,
		`listen(files["sample"].audio, label="Synthetic test recording")`)
	scriptFailure(t, result, "")
	var output runPreview
	requireOK(t, json.Unmarshal(result.body, &output))
	if len(output.Audio) != 0 || len(output.Reports) != 0 || len(output.Changes) != 0 {
		t.Errorf("eval returned an effect along with its failure: %s", result.body)
	}
}

func createSceneFixture(t *testing.T, root string) {
	t.Helper()
	const setup = `source = project.add_source("story", "A synthetic story.")
project.add_scene("01", title="First scene", source=source)
project.add_scene("02", title="Second scene", source=source)`
	_, setupPreview := preview(t, root, previewTime, setup)
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, setupPreview).ID, "Establish two scenes"))
}

func Test_CUE_388_SceneLoopKeepsMembershipAtIterationStart(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "project.add_scene", "write-scenes")
	createSceneFixture(t, root)
	const code = `def visit():
    seen = []
    for scene in project.scenes:
        seen.append(scene.title)
        if len(seen) == 1:
            project.add_scene("03", title="Third scene", source=project.source("story"))
    report(seen)
    report([scene.title for scene in project.scenes])
    report([scene.title for scene in project.base.scenes])
visit()`
	_, output := preview(t, root, previewTime, code)
	onlyChange(t, output)
	if len(output.Reports) != 3 {
		t.Fatalf("expected three inspections of scene membership, got %+v", output.Reports)
	}
	assertEqualJSON(t, output.Reports[0], []byte(`["First scene","Second scene"]`))
	assertEqualJSON(t, output.Reports[1], []byte(`["First scene","Second scene","Third scene"]`))
	assertEqualJSON(t, output.Reports[2], []byte(`["First scene","Second scene"]`))
}

func Test_CUE_393_OtherSceneCommitAndNewProjectRevisionDoNotBlock(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "project.add_scene", "write-scenes")
	createSceneFixture(t, root)
	code := `report(project.revision)
report(project.scene("01").title)
project.scene("01").set_title("First scene updated")`
	observed, output := preview(t, root, previewTime, code)
	dependent := onlyChange(t, output)
	if len(output.Reports) != 2 {
		t.Fatalf("expected a revision and a scene report, got %+v", output.Reports)
	}
	assertEqualJSON(t, output.Reports[0], []byte(strconv.Quote(observed.Revision)))
	_, unrelated := preview(t, root, previewTime, `project.scene("02").set_title("Second scene updated")`)
	second := applyAt(t, root, previewTime, onlyChange(t, unrelated).ID, "Edit the second scene")
	receiptOf(t, second)
	if second.Revision == observed.Revision {
		t.Fatalf("the concurrent scene edit must advance the project revision, got %s", second.body)
	}
	first := applyAt(t, root, previewTime, dependent.ID, "Edit the first scene")
	receipt, _ := receiptOf(t, first)
	if receipt.PriorRevision != second.Revision {
		t.Errorf("receipt should start at the current revision %q, got %s", second.Revision, first.body)
	}
	result := callScript(t, root, "", previewTime, "", "eval", `[project.scene("01").title, project.scene("02").title]`)
	assertEqualJSON(t, evalValue[json.RawMessage](t, result), []byte(`["First scene updated","Second scene updated"]`))
}

func Test_CUE_393_SceneOrderReadMakesReorderedPreviewStale(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "program.set_order", "program")
	createSceneFixture(t, root)
	_, saved := preview(t, root, previewTime, `report([scene.title for scene in project.scenes])`+"\n"+titleEdit("Based on playback sequence"))
	dependent := onlyChange(t, saved)
	_, reordered := preview(t, root, previewTime, `project.program.set_order(["02", "01"])`)
	applied := applyAt(t, root, previewTime, onlyChange(t, reordered).ID, "Reverse existing scenes")
	receiptOf(t, applied)
	result := applyAt(t, root, previewTime, dependent.ID, "Use the earlier scene order")
	diagnostic := scriptFailure(t, result, "STALE_CHANGE")
	changed, err := json.Marshal(diagnostic.Changed)
	requireOK(t, err)
	if !hasGuidance(changed, commandMention("scenes")) {
		t.Errorf("expected the changed scene collection to be identified, got %s", result.body)
	}
	got := callScript(t, root, "", previewTime, "", "eval", `[scene.title for scene in project.scenes]`)
	assertEqualJSON(t, evalValue[json.RawMessage](t, got), []byte(`["Second scene","First scene"]`))
	if got.projectIdentity != applied.projectIdentity {
		t.Errorf("stale apply must leave the reordered revision unchanged, got %s", got.body)
	}
}

func Test_CUE_393_HeardReportReadDoesNotBlockApply(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "listen", "listen")
	audio := playbackPreview(t, root, scriptAudioFixture(t))
	var handle struct{ ID string }
	requireOK(t, json.Unmarshal(audio.Audio[0], &handle))
	if handle.ID == "" {
		t.Fatalf("playback needs an audio ID, got %s", audio.Audio[0])
	}
	_, saved := preview(t, root, previewTime, "report(project.reports)\n"+titleEdit("Chosen before listening"))
	dependent := onlyChange(t, saved)
	result := callScript(t, root, "", previewTime.Add(time.Second), "",
		"attest", "heard", handle.ID, "--note", "I heard the synthetic example")
	successJSON[json.RawMessage](t, result)
	reports := evalAt[json.RawMessage](t, root, previewTime.Add(time.Second), "project.reports")
	if !bytes.Contains(reports, []byte("I heard the synthetic example")) {
		t.Errorf("the new report must be visible in the collection read by the script, got %s", reports)
	}
	applied := applyAt(t, root, previewTime.Add(time.Second), dependent.ID, "Use the title after listening")
	receiptOf(t, applied)
	evalTitle(t, root, previewTime, "Chosen before listening", applied.projectIdentity)
}

func Test_CUE_393_NoteReadDoesNotBlockApply(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "project.decide", "policy-and-decisions")
	createSceneFixture(t, root)
	const code = `report(project.decisions)
project.scene("01").set_title("Chosen before the note")`
	_, saved := preview(t, root, previewTime, code)
	dependent := onlyChange(t, saved)
	_, note := preview(t, root, previewTime, `project.decide("scene:01", "note", "A later editorial note")`)
	receiptOf(t, applyAt(t, root, previewTime.Add(time.Second), onlyChange(t, note).ID, "Save a note about the scene"))
	decisions := evalAt[json.RawMessage](t, root, previewTime.Add(time.Second), "project.decisions")
	if !bytes.Contains(decisions, []byte("A later editorial note")) {
		t.Errorf("the new note must be visible in the collection read by the script, got %s", decisions)
	}
	applied := applyAt(t, root, previewTime.Add(time.Second), dependent.ID, "Apply the scene title after the note")
	receiptOf(t, applied)
	if got := evalAt[string](t, root, previewTime, `project.scene("01").title`); got != "Chosen before the note" {
		t.Errorf("scene title should come from the saved change, got %q", got)
	}
}

func Test_CUE_393_SpendingReadDoesNotBlockApply(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "sync", "sync-charges")
	_, saved := preview(t, root, previewTime, "report(project.budget())\n"+titleEdit("Chosen before the expense"))
	dependent := onlyChange(t, saved)
	const tag = "openrouter:cue-eval-external-charge"
	result := callScript(t, root, "", previewTime.Add(time.Second), "",
		"attest", "charge", tag, "1234", "--reason", "Synthetic outside charge")
	successJSON[json.RawMessage](t, result)
	budget := evalAt[json.RawMessage](t, root, previewTime.Add(time.Second), "project.budget()")
	if len(saved.Reports) != 1 || bytes.Equal(budget, saved.Reports[0]) || !strings.Contains(string(budget), "cue-eval-external-charge") {
		t.Errorf("budget read must reflect the new reported charge, got %s", budget)
	}
	applied := applyAt(t, root, previewTime.Add(time.Second), dependent.ID, "Apply the title after the expense")
	receiptOf(t, applied)
	evalTitle(t, root, previewTime, "Chosen before the expense", applied.projectIdentity)
}
