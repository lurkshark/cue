package evals_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func assemblyScript(t *testing.T) discoveryExample {
	t.Helper()
	example := findDiscoveryExample(t, newClipPlayback(t), "assemble", "examples.assembly", "synthetic", "01", "02", "performance", "bell")
	symbols := editorialField[[]struct{ Examples []discoveryExample }](t, runStrategyCommand(t, "", "api", "examples.assembly").body, "symbols")
	if len(symbols) != 1 || len(symbols[0].Examples) != 1 {
		t.Fatal("expected one assembly script")
	}
	return example
}

func Test_CUE_302_AssemblyEditsAndAuditions(t *testing.T) {
	script := assemblyScript(t).Stdin
	for _, fragment := range []string{`scene("01")`, `scene("02")`, ".clip(", ".remove(", "audio.join(", "crossfade_ms=", ".gain(-", "program.set_edit(", "program.master(", "loudness_lufs", "true_peak_dbtp"} {
		if !strings.Contains(script, fragment) {
			t.Errorf("missing %s", fragment)
		}
	}
	if strings.Count(script, `"bell"`) != 2 || strings.Count(script, "listen(") < 3 {
		t.Error("expected two bells and three listening windows")
	}
}

func assemblyCommands(t *testing.T) [][]string {
	t.Helper()
	help := runStrategyCommand(t, "", "help", "assemble")
	if help.status != 0 {
		t.Fatalf("missing guide: %s", help.body)
	}
	examples := editorialField[[]string](t, help.body, "examples")
	var commands [][]string
	for _, example := range examples {
		args := discoveryExampleArgs(t, example)
		if args[0] != "api" {
			commands = append(commands, args)
		}
	}
	want := []string{"run", "run", "check", "render", "export", "check"}
	if len(commands) != len(want) {
		t.Fatal(commands)
	}
	for i, cmd := range commands {
		if cmd[0] != want[i] {
			t.Fatalf("out of order: %v", commands)
		}
	}
	if slices.Contains(commands[0], "--apply") || !slices.Contains(commands[1], "--apply") || !slices.Contains(commands[5], "--cold") || !slices.Contains(commands[5], "--audit") {
		t.Fatal(commands)
	}
	return commands
}

func Test_CUE_303_GuideFromPreviewToColdAudit(t *testing.T) {
	runAssemblyGuide(t, assemblyCommands(t), assemblyScript(t), 3000)
}
func Test_CUE_304_MatchingMastersAndStableInputs(t *testing.T) {
	runAssemblyGuide(t, assemblyCommands(t), assemblyScript(t), 3780)
}

func runAssemblyGuide(t *testing.T, commands [][]string, example discoveryExample, durationMS int) {
	t.Helper()
	f := newAuditProduction(t, "integrated-scene@2")
	var takes []recordingView
	for i, id := range []string{"01", "02"} {
		f.addScene(t, id, "Harbor "+id, "Pier", "I can hear it.", false)
		takes = append(takes, f.takeIn(t, id, "original-"+id, pcm16WAV(48000, 2, recurringSignal(int64(i+3), durationMS))))
	}
	f.write(t, "sound", "bell", programWAV(t, recurringSignal(19, 320)))
	writeStory(t, filepath.Join(f.caller, "assembly.star"), example.Stdin)
	preview := f.read(t, commands[0]...)
	if editorialField[string](t, preview.body, "mode") != "preview" {
		t.Fatal("not a preview")
	}
	var result auditionRun
	requireOK(t, json.Unmarshal(preview.body, &result))
	if len(result.Audio) != 3 || len(result.Reports) == 0 {
		t.Fatal("missing auditions or master report")
	}
	master := editorialField[programManifest](t, result.Reports[0], "master")
	f.write(t, commands[1]...)
	checked := f.read(t, commands[2]...)
	rendered := f.read(t, commands[3]...)
	readLoudnessTargetSettings(t, rendered, "manifest", -16, -1)
	var settings loudnessTargetSettings
	requireOK(t, json.Unmarshal(checked.body, &settings))
	if settings.Target == nil || *settings.Target != -16 || settings.Ceiling == nil || *settings.Ceiling != -1 {
		t.Fatal("different mastering settings")
	}
	chapters := editorialField[[]programChapter](t, checked.body, "chapters")
	if len(chapters) != 2 || chapters[0].Scene != "scene:01" || chapters[0].EndFrame != (durationMS-210)*48 || chapters[1].Scene != "scene:02" || chapters[1].DryDigest == takes[1].Digest {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	change := chapters[1].StartFrame
	type strike struct {
		Sound string `json:"sound_id"`
		Start int    `json:"start_frame"`
		End   int    `json:"end_frame"`
	}
	placements := editorialField[[]strike](t, checked.body, "placements")
	if len(placements) != 2 || placements[0].Sound != "bell" || placements[1].Sound != "bell" || !slices.ContainsFunc(placements, func(p strike) bool { return p.Start < change && p.End > change }) {
		t.Fatal(placements)
	}
	if result.Audio[0].Digest != takes[0].Digest || result.Audio[1].Digest != chapters[0].DryDigest || result.Audio[2].Digest != master.Digest || result.Audio[2].StartFrame >= change || result.Audio[2].EndFrame <= change {
		t.Errorf("wrong audition windows: %+v", result.Audio)
	}
	ref := editorialField[string](t, rendered.body, "ref")
	export := commands[4]
	if len(export) != 3 {
		t.Fatal(export)
	}
	export[1], export[2] = ref, "master.wav"
	f.read(t, export...)
	data, err := os.ReadFile(filepath.Join(f.caller, export[2]))
	requireOK(t, err)
	audit := readDeliveryAudit(t, f.current, f.read(t, commands[5]...))
	if audit.Cold == nil || audit.Cold.Digest != master.Digest || voiceSampleDigest(data) != master.Digest || editorialField[string](t, checked.body, "digest") != master.Digest || editorialField[string](t, rendered.body, "digest") != master.Digest {
		t.Error("master digest mismatch")
	}
	repeat := slices.Clone(commands[1])
	key := slices.Index(repeat, "--key")
	if key < 0 {
		t.Fatal("no apply key")
	}
	repeat[key+1] = "repeat-assembly"
	f.read(t, repeat...)
	for i, id := range []string{"01", "02"} {
		assertShownRecording(t, f.read(t, "show", takes[i].Ref), takes[i])
		after := f.read(t, "export", takes[i].Ref, "original-"+id+".wav")
		if editorialField[string](t, after.body, "digest") != takes[i].Digest {
			t.Error("original changed")
		}
	}
	after := readDeliveryAudit(t, f.current, f.read(t, commands[5]...))
	if len(after.Chapters) != 2 || after.Cold == nil || after.Cold.Digest != master.Digest {
		t.Fatal("second application changed the master")
	}
	for i, c := range after.Chapters {
		if len(c.SelectedTakes) != 1 || c.SelectedTakes[0].Ref != takes[i].Ref || c.SelectedTakes[0].Digest != takes[i].Digest {
			t.Fatal("selection changed")
		}
	}
	assertNoSpendJobs(t, f.read(t, "jobs"), f.current)
}
func Test_CUE_305_SeparateDecisions(t *testing.T) {
	result := runStrategyCommand(t, "", "help", "assemble")
	text := strings.ToLower(editorialField[string](t, result.body, "description"))
	for _, word := range []string{"publish", "producer", "accept", "separate", "does not", "speech", "music", "layered", "integrated", "single mix"} {
		if !strings.Contains(text, word) {
			t.Errorf("missing %s", word)
		}
	}
}
func Test_CUE_306_AssemblyDiscovery(t *testing.T) {
	for _, args := range [][]string{{"help", "workflows"}, {"help", "program"}, {"api", "Program"}} {
		r := runStrategyCommand(t, "", args...)
		if r.status != 0 || !bytes.Contains(r.body, []byte("cue help assemble")) && !bytes.Contains(r.body, []byte("cue api examples.assembly")) {
			t.Errorf("missing link from %v", args)
		}
	}
	count := 0
	for _, s := range readHostedAPI(t, runStrategyCommand(t, "", "api", "all")) {
		if s.Name == "examples.assembly" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("indexed %d times", count)
	}
}
