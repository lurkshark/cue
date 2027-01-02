package evals_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

const selectedPerformance = authoringScene + `.take("performance")`

func recordingProject(t *testing.T, strategy, extra string) string {
	t.Helper()
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+extra+"\n"+`project.set_strategy(`+strconv.Quote(strategy)+`)`, "Write a scene with recording jobs")
	return root
}

func runRecordingScript(t *testing.T, root, limits, code string, files ...string) commandResult {
	t.Helper()
	return callScript(t, root, "", previewTime, limits, recordingScriptArguments(code, files)...)
}

func recordingScriptArguments(code string, files []string) []string {
	args := []string{"run"}
	for _, file := range files {
		args = append(args, "--file", file)
	}
	return append(args, "-e", code)
}

func saveRecordingScript(t *testing.T, root, limits, code string, files ...string) savedChange {
	t.Helper()
	return onlyChange(t, decodePreview(t, runRecordingScript(t, root, limits, code, files...)))
}

func importRecording(t *testing.T, root, scene, job, id, path string) savedChange {
	t.Helper()
	code := fmt.Sprintf(`project.scene(%q).add_take(%q, files["recording"].audio, id=%q)`, scene, job, id)
	return saveRecordingScript(t, root, "", code, "recording="+path)
}

func commitRecording(t *testing.T, root, scene, job, id, path string) {
	t.Helper()
	saved := importRecording(t, root, scene, job, id, path)
	receiptOf(t, applyAt(t, root, previewTime, saved.ID, "Import the synthetic recording"))
}

func recordingWAVHeader(rate, channels, frames int) []byte {
	header := make([]byte, 44)
	copy(header, "RIFF")
	binary.LittleEndian.PutUint32(header[4:], uint32(36+2*channels*frames))
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], uint16(channels))
	binary.LittleEndian.PutUint32(header[24:], uint32(rate))
	binary.LittleEndian.PutUint32(header[28:], uint32(rate*channels*2))
	binary.LittleEndian.PutUint16(header[32:], uint16(channels*2))
	binary.LittleEndian.PutUint16(header[34:], 16)
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[40:], uint32(2*channels*frames))
	return header
}

func recordingWAV(t *testing.T, dir, name string, channels, frames, level int) (string, []byte) {
	t.Helper()
	data := make([]byte, 44+2*channels*frames)
	copy(data, recordingWAVHeader(48000, channels, frames))
	for i := range frames * channels {
		var sample int16
		if level != 0 {
			sample = int16(level + i%103)
		}
		binary.LittleEndian.PutUint16(data[44+2*i:], uint16(sample))
	}
	return writeScriptInput(t, dir, name, data), data
}

func bytesDigest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func Test_CUE_444_ImportRetainsOriginalMP3WithoutProviderEvidence(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	data, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	path := writeScriptInput(t, t.TempDir(), "performance.wav", data)
	saved := importRecording(t, root, "07", "performance", "keeper-first", path)
	requireOK(t, os.Remove(path))
	receiptOf(t, applyAt(t, root, previewTime, saved.ID, "Keep the performance after the caller file is gone"))
	const take = `project.take("keeper-first")`
	facts := evalAt[struct {
		Ref, Origin, Format string
		SourcePath          string `json:"source_path"`
	}](t, root, previewTime, take)
	if facts.Ref != "take:keeper-first" || facts.Origin != "imported" || facts.Format != "mp3" || facts.SourcePath != path {
		t.Errorf("imported take should preserve identity, provenance and actual format, got %+v", facts)
	}
	if got := evalAt[string](t, root, previewTime, take+".digest"); got != bytesDigest(data) {
		t.Errorf("imported take digest is %q, want %q for original bytes", got, bytesDigest(data))
	}
	if got := evalAt[int](t, root, previewTime, take+".audio.frames"); got <= 0 {
		t.Errorf("the retained MP3 should have playable frames, got %d", got)
	}
	summary := evalAt[map[string]json.RawMessage](t, root, previewTime, take)
	for _, field := range []string{"request", "request_digest", "receipt", "provider", "cost", "cost_micros"} {
		if value := summary[field]; len(value) != 0 && string(value) != "null" {
			t.Errorf("an imported take carries %s %s", field, value)
		}
	}
	assertRecordingCheck(t, root, false, map[string]recordingJobState{"performance": {"usable", "take:keeper-first"}})
	stored := findRetainedAudio(t, root, data)
	got, err := os.ReadFile(stored[0])
	requireOK(t, err)
	if !bytes.Equal(data, got) {
		t.Error("retained original does not match the supplied MP3 bytes")
	}
}

func findRetainedAudio(t *testing.T, root string, original []byte) []string {
	t.Helper()
	want := bytesDigest(original)
	var found []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		info, err := entry.Info()
		if err != nil || info.Size() != int64(len(original)) {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, copyErr := io.Copy(hash, file)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if fmt.Sprintf("%x", hash.Sum(nil)) == want {
			found = append(found, path)
		}
		return nil
	})
	requireOK(t, err)
	if len(found) == 0 {
		t.Fatalf("no independently retained file has digest %s", want)
	}
	return found
}

func Test_CUE_445_FirstTakeStaysSelectedAndBadImportsAreAtomic(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	inputs := t.TempDir()
	first, firstBytes := recordingWAV(t, inputs, "first.bin", 2, 1441, 1200)
	later, _ := recordingWAV(t, inputs, "later.bin", 2, 1231, 3100)
	quiet, _ := recordingWAV(t, inputs, "quiet.bin", 2, 99, 0)
	broken := writeScriptInput(t, inputs, "broken.wav", firstBytes[:len(firstBytes)-1])
	selectRef := `report(` + selectedPerformance + `.ref)`
	firstStage := decodePreview(t, runRecordingScript(t, root, "", authoringScene+`.add_take("performance", files["recording"].audio, id="first")`+"\n"+selectRef, "recording="+first))
	assertScriptReports(t, firstStage, `"take:first"`)
	if committed := evalAt[[]json.RawMessage](t, root, previewTime, "project.takes"); len(committed) != 0 {
		t.Errorf("a preview installed a take before apply, got %s", committed)
	}
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, firstStage).ID, "Install the first take"))
	commitRecording(t, root, "07", "performance", "later", later)
	assertTakeSelection(t, root, "first", `[["take:first", "take:later"], "take:first"]`)

	duplicate := writeScriptInput(t, inputs, "duplicate.wav", firstBytes)
	retry := decodePreview(t, runRecordingScript(t, root, "", `report(`+authoringScene+`.add_take("performance", files["recording"].audio, id="first").ref)`, "recording="+duplicate))
	assertScriptReports(t, retry, `"take:first"`)
	if len(retry.Changes) != 0 {
		t.Errorf("retry should reuse the first take, got %+v", retry.Changes)
	}
	if got := evalAt[string](t, root, previewTime, `project.take("first").source_path`); got != first {
		t.Errorf("the identical retry changed first provenance to %q, want %q", got, first)
	}

	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	for _, test := range []struct{ name, path, job, id string }{
		{"silent", quiet, "performance", "bad-quiet"},
		{"damaged", broken, "performance", "bad-truncated"},
		{"unknown-job", first, "lantern", "bad-job"},
		{"conflicting-id", later, "performance", "first"},
	} {
		t.Run(test.name, func(t *testing.T) {
			code := titleEdit("This must never be staged") + "\n" + fmt.Sprintf(`%s.add_take(%q, files["recording"].audio, id=%q)`, authoringScene, test.job, test.id)
			scriptFailure(t, runRecordingScript(t, root, "", code, "recording="+test.path), "")
			assertTakeSelection(t, root, "first", `[["take:first", "take:later"], "take:first"]`)
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
		})
	}
}

func assertTakeSelection(t *testing.T, root, selectedID, want string) {
	t.Helper()
	const expression = `[[take.ref for take in project.takes], ` + selectedPerformance + `.ref]`
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, expression), []byte(want))
	if selection := evalAt[string](t, root, previewTime, selectedPerformance+".digest"); selection == "" || selection != authoringTakeDigest(t, root, fmt.Sprintf("project.take(%q).digest", selectedID)) {
		t.Errorf("the selected take does not match retained take %s", selectedID)
	}
}

func Test_CUE_446_CheckIsListed(t *testing.T) {
	assertScriptCommandListed(t, "check")
}

type recordingJobState struct{ Status, Take string }

func assertRecordingCheck(t *testing.T, root string, fails bool, want map[string]recordingJobState) {
	t.Helper()
	result := callScript(t, root, "", previewTime, "", "check", "scene:07")
	if (result.status != 0) != fails || (fails && result.Error.Code == "") {
		t.Errorf("cue check has status %d and error code %q, expected failure %t, got %s", result.status, result.Error.Code, fails, result.body)
	}
	var report struct {
		Scene string
		Jobs  []struct {
			Job string
			recordingJobState
		}
	}
	requireOK(t, json.Unmarshal(result.body, &report))
	if report.Scene != "scene:07" || len(report.Jobs) != len(want) {
		t.Fatalf("expected a report for scene:07 and %d jobs, got %s", len(want), result.body)
	}
	seen := make(map[string]bool)
	for _, job := range report.Jobs {
		if seen[job.Job] || job.recordingJobState != want[job.Job] {
			t.Errorf("job %s is %+v, want %+v, report %s", job.Job, job.recordingJobState, want[job.Job], result.body)
		}
		seen[job.Job] = true
	}
}

func Test_CUE_446_CheckUsesOnlySelectedTakeForEachLayeredJob(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", `
scene.effect("bell", description="One strike", id="signal")
scene.ambience("rain", description="Rain on tin", id="rain", duration_ms=3000)
scene.music("chord", description="A closing chord", id="score", duration_ms=1200)
`)
	inputs := t.TempDir()
	first, original := recordingWAV(t, inputs, "first.wav", 2, 1001, 1000)
	later, _ := recordingWAV(t, inputs, "later.wav", 2, 1167, 2000)
	signal, _ := recordingWAV(t, inputs, "signal.wav", 2, 1299, 3000)
	commitRecording(t, root, "07", "performance", "first", first)
	commitRecording(t, root, "07", "performance", "later", later)
	commitRecording(t, root, "07", "signal", "bell", signal)
	commitRecording(t, root, "07", "rain", "rain", signal)
	want := map[string]recordingJobState{
		"performance": {"usable", "take:first"}, "signal": {"usable", "take:bell"},
		"rain": {"usable", "take:rain"}, "score": {"missing", ""},
	}
	assertRecordingCheck(t, root, true, want)
	commitRecording(t, root, "07", "score", "music", signal)
	commitIntake(t, root, editScene+`scene.place(scene.track("signal"), id="placed-bell", at_ms=0)
scene.place(scene.track("rain"), id="placed-rain", at_ms=0)
scene.place(scene.track("score"), id="placed-score", at_ms=0)`, "Place the three recorded sound tracks")
	want["score"] = recordingJobState{"usable", "take:music"}
	assertRecordingCheck(t, root, false, want)

	stored := findRetainedAudio(t, root, original)
	damaged := slices.Clone(original)
	damaged[len(damaged)-1] ^= 1
	for _, path := range stored {
		requireOK(t, os.WriteFile(path, damaged, 0o600))
	}
	want["performance"] = recordingJobState{"damaged", "take:first"}
	assertRecordingCheck(t, root, true, want)
	if got := evalAt[string](t, root, previewTime, selectedPerformance+".ref"); got != "take:first" {
		t.Errorf("the check changed selection to %q even though the first take is still selected", got)
	}
}

func Test_CUE_447_TakeScriptRestoresEarlierPerformanceAndWords(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	first, _ := recordingWAV(t, t.TempDir(), "before.wav", 2, 133, 1000)
	later, _ := recordingWAV(t, t.TempDir(), "after.wav", 2, 157, 2300)
	original := evalAt[string](t, root, previewTime, authoringScene+".script.text")
	commitRecording(t, root, "07", "performance", "earlier", first)
	replaceAuthoringWords(t, root)
	changed := evalAt[string](t, root, previewTime, authoringScene+".script.text")
	commitRecording(t, root, "07", "performance", "later", later)
	if got := evalAt[[]string](t, root, previewTime, `[project.take("earlier").script, project.take("later").script]`); !slices.Equal(got, []string{original, changed}) {
		t.Errorf("takes must hold the whole script effective when recorded, got %q", got)
	}
	commitIntake(t, root, authoringScene+`.select_take("performance", project.take("later"))`, "Use the revised reading")
	commitIntake(t, root, `scene = `+authoringScene+`
previous = project.take("earlier")
scene.set_script(previous.script)
scene.select_take("performance", previous)`, "Restore earlier words and performance")
	got := evalAt[[]string](t, root, previewTime, "["+authoringScene+".script.text, "+selectedPerformance+".ref]")
	if !slices.Equal(got, []string{original, "take:earlier"}) {
		t.Errorf("restored script and take are %q, want original script with earlier take", got)
	}
}

func Test_CUE_447_TakeScriptRestoresEarlierDialogueStart(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", `
scene.say(voice, "Close the gate.", id="gate", at_ms=620, direction="Firmly")`)
	first, _ := recordingWAV(t, t.TempDir(), "earlier.wav", 2, 48000, 1000)
	later, _ := recordingWAV(t, t.TempDir(), "later.wav", 2, 48000, 2300)
	commitRecording(t, root, "07", "performance", "earlier", first)
	commitIntake(t, root, `scene = project.scene("07")
scene.line("gate").remove()
scene.say("keeper", "Close the door.", id="gate", at_ms=340, direction="Firmly")`, "Revise the words and start time")
	commitRecording(t, root, "07", "performance", "later", later)
	commitIntake(t, root, authoringScene+`.select_take("performance", project.take("later"))`, "Use the revised reading")

	earlier := evalAt[string](t, root, previewTime, `project.take("earlier").script`)
	assertScriptIncludes(t, earlier, "@keeper #gate at 620ms (Firmly)\nClose the gate.")
	commitIntake(t, root, `scene = project.scene("07")
previous = project.take("earlier")
scene.set_script(previous.script)
scene.select_take("performance", previous)`, "Restore the earlier performance and its planned start")
	const line = authoringScene + `.line("gate")`
	got := evalAt[json.RawMessage](t, root, previewTime, "["+line+".text, "+line+".at_ms, "+selectedPerformance+".ref]")
	assertEqualJSON(t, got, []byte(`["Close the gate.", 620, "take:earlier"]`))
}

func Test_CUE_448_SelectTakeKeepsAlternativesAndReportsScriptMatch(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", `
scene.effect("bell", description="One strike", id="signal")
other = project.add_scene("08", title="At the gate", source=story)
other.set_beat("The keeper reaches the gate.")
other.say(voice, "The gate is shut.", id="line")
`)
	dir := t.TempDir()
	old, _ := recordingWAV(t, dir, "old.wav", 2, 371, 1100)
	current, _ := recordingWAV(t, dir, "current.wav", 2, 403, 2100)
	commitRecording(t, root, "07", "performance", "old", old)
	replaceAuthoringWords(t, root)
	commitRecording(t, root, "07", "performance", "current", current)
	commitRecording(t, root, "07", "signal", "bell", old)
	commitRecording(t, root, "08", "performance", "other", current)
	const selectTake = authoringScene + `.select_take("performance", project.take(%q))`
	for _, step := range []struct {
		id      string
		matches bool
	}{{"current", true}, {"old", false}} {
		change := saveRecordingScript(t, root, "", fmt.Sprintf(selectTake, step.id))
		var impact struct {
			TakeSelections []struct {
				Scene, Job, Take string
				ScriptMatches    *bool `json:"script_matches"`
			} `json:"take_selections"`
		}
		requireOK(t, json.Unmarshal(change.Impact, &impact))
		if len(impact.TakeSelections) != 1 {
			t.Fatalf("expected a selection in impact, got %s", change.Impact)
		}
		selection := impact.TakeSelections[0]
		if selection.Scene != "scene:07" || selection.Job != "performance" || selection.Take != "take:"+step.id || selection.ScriptMatches == nil || *selection.ScriptMatches != step.matches {
			t.Errorf("selection %q should have script_matches %t and name its scene and job, got %s", step.id, step.matches, change.Impact)
		}
		receiptOf(t, applyAt(t, root, previewTime, change.ID, "Select the retained "+step.id+" performance"))
		got := evalAt[string](t, root, previewTime, selectedPerformance+".ref")
		if got != "take:"+step.id {
			t.Errorf("selected take is %q, want %q", got, step.id)
		}
	}
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	for _, invalid := range []string{"bell", "other"} {
		scriptFailure(t, runRecordingScript(t, root, "", fmt.Sprintf(selectTake, invalid)), "")
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
	assertTakeSelection(t, root, "old", `[["take:old", "take:current", "take:bell", "take:other"], "take:old"]`)

	commitIntake(t, root, `project.set_strategy("integrated-scene@2")`, "Use integrated recordings while keeping existing takes")
	if got := evalAt[string](t, root, previewTime, `project.take("bell").ref`); got != "take:bell" {
		t.Errorf("strategy change dropped the selected layered take, got %q", got)
	}
	commitIntake(t, root, `project.set_strategy("layered-scene@2")`, "Restore layered recording jobs")
	if got := evalAt[string](t, root, previewTime, authoringScene+`.take("signal").ref`); got != "take:bell" {
		t.Errorf("restoring the job did not restore the selection, got %q", got)
	}
}

func Test_CUE_445_LayeredPerformanceIsReservedForDialogue(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", "")
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	bad := runRecordingScript(t, root, "", authoringScene+`.effect("bell", description="One strike", id="performance")`)
	scriptFailure(t, bad, "INVALID_RECORDING_JOB")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
}
