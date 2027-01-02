package evals_test

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func exportResult(t *testing.T, root, ref, path string, flags ...string) commandResult {
	t.Helper()
	return callScript(t, root, "", previewTime, "", append([]string{"export", ref, path}, flags...)...)
}

func exportedBytes(t *testing.T, result commandResult, path, format string, identity projectIdentity) []byte {
	t.Helper()
	info := successJSON[struct{ Path, Format, Digest string }](t, result)
	absolute, err := filepath.Abs(info.Path)
	requireOK(t, err)
	if info.Path == "" || absolute != path || info.Format == "" || (format != "" && !strings.EqualFold(info.Format, format)) {
		t.Errorf("export metadata should name %s and its %q format, got %+v", path, format, info)
	}
	data, err := os.ReadFile(path)
	requireOK(t, err)
	if info.Digest != bytesDigest(data) || result.projectIdentity != identity {
		t.Errorf("export should return the copied file's SHA-256 and current project revision, got %s", result.body)
	}
	return data
}

func exportedWAV(t *testing.T, result commandResult, path string, identity projectIdentity) listeningWAV {
	t.Helper()
	exportedBytes(t, result, path, "wav", identity)
	return playbackWAV(t, listeningAudio{URL: (&url.URL{Scheme: "file", Path: path}).String()})
}

func currentDeliveryIdentity(t *testing.T, root string) projectIdentity {
	t.Helper()
	result := callScript(t, root, "", previewTime, "", "next")
	return successJSON[projectIdentity](t, result)
}

func Test_CUE_560_ExportSelectsSceneMixAndRetainedAudio(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Clink", description="A dry signal", id="clink")`, 400, layeredStereo(1000, 1200))
	layeredTake(t, root, "clink", "clink-take", 50, layeredStereo(2400, -2000))
	layeredSound(t, root, "signal", 80, layeredStereo(-3100, 2100))
	commitIntake(t, root, editScene+`scene.place(scene.track("clink"), id="clink", at_ms=150)`, "Place an effect to distinguish the mix from its stem")

	oldScene := scriptEditWAV(t, root, `project.scene("07").mix.render()`)
	render := successJSON[struct {
		Ref   string
		Stems map[string]struct{ Ref string }
	}](t, callScript(t, root, "", previewTime, "", "render", "scene:07", "--stems"))
	stem := playbackWAV(t, listenAt(t, root, previewTime, render.Stems["effects"].Ref, "--stereo").Audio)
	assertMixFrame(t, stem, 0, 0, 0)
	assertMixFrame(t, stem, 155, 2400, -2000)

	commitIntake(t, root, editScene+`scene.place(project.sound("signal").audio, id="new", at_ms=30)`, "Make the live scene differ from the stored render")
	current := scriptEditWAV(t, root, `project.scene("07").mix.render()`)
	assertMixFrame(t, oldScene, 35, 1000, 1200)
	assertMixFrame(t, current, 35, -2100, 3300)
	identity := currentDeliveryIdentity(t, root)
	dir := t.TempDir()
	t.Chdir(dir)
	for _, test := range []struct {
		name, ref string
		flags     []string
		want      listeningWAV
	}{
		{"current scene", "scene:07", nil, current},
		{"historical render", render.Ref, nil, oldScene},
		{"historical stem", render.Ref, []string{"--stem", "effects"}, stem},
		{"sound", "sound:signal", nil, playbackWAV(t, listenAt(t, root, previewTime, "sound:signal", "--stereo").Audio)},
	} {
		t.Run(test.name, func(t *testing.T) {
			name := test.name + ".wav"
			got := exportedWAV(t, exportResult(t, root, test.ref, name, test.flags...), filepath.Join(dir, name), identity)
			assertWAVShape(t, got, 48000, 2, len(test.want.PCM)/2)
			assertSamples(t, got.PCM, test.want.PCM)
		})
	}
	if got := currentDeliveryIdentity(t, root); got != identity {
		t.Errorf("copying audio changed project identity from %+v to %+v", identity, got)
	}
}

func Test_CUE_560_ExportWritesVoiceAndTranscriptJSON(t *testing.T) {
	root := recordedProgram(t, 1)
	commitIntake(t, root, `project.take("chapter-07").set_transcript({"segments": [{"start_ms": 60, "end_ms": 100, "text": "Lantern"}]})`, "Save aligned words for the transcript export")
	identity := currentDeliveryIdentity(t, root)

	for _, test := range []struct {
		ref, field, expr string
	}{
		{"voice:keeper", "direction", `project.voice("keeper").direction`},
		{"transcript:chapter-07", "words", `project.take("chapter-07").transcript`},
	} {
		t.Run(test.ref, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "result.json")
			data := exportedBytes(t, exportResult(t, root, test.ref, path), path, "json", identity)
			var doc map[string]json.RawMessage
			requireOK(t, json.Unmarshal(data, &doc))
			want := evalAt[json.RawMessage](t, root, previewTime, test.expr)
			if test.field == "words" {
				var transcript map[string]json.RawMessage
				requireOK(t, json.Unmarshal(want, &transcript))
				want = transcript["words"]
			}
			assertEqualJSON(t, doc[test.field], want)
		})
	}
}

func Test_CUE_560_ExportFailuresLeaveDestinationAndProjectIntact(t *testing.T) {
	root := programFixture(t, 1)
	out := t.TempDir()
	existing := writeScriptInput(t, out, "brief.md", []byte("producer's working copy"))
	projectBefore := snapshotTree(t, root)
	destBefore := snapshotTree(t, out)
	for _, target := range []struct{ ref, path string }{
		{"brief", existing},
		{"brief", filepath.Join(root, ".cue", "extra.md")},
		{"take:missing", filepath.Join(out, "missing.wav")},
	} {
		result := exportResult(t, root, target.ref, target.path)
		requireExportFailure(t, result, "")
		assertTree(t, root, projectBefore)
		assertTree(t, out, destBefore)
	}
}

func requireExportFailure(t *testing.T, result commandResult, code string) {
	t.Helper()
	if failure := scriptFailure(t, result, code); failure.Code == "USAGE" && strings.Contains(failure.Message, "Unknown command") {
		t.Fatalf("valid export invocation reported usage instead of rejecting the input: %s", result.body)
	}
}

func Test_CUE_565_TakeExportRetainsOriginalBytesAndRejectsDamagedSources(t *testing.T) {
	root := programFixture(t, 1)
	dir := t.TempDir()
	mp3, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	first := writeScriptInput(t, dir, "original.mp3", mp3)
	second, wav := recordingWAV(t, dir, "alternate.wav", 1, 48*123+7, -1300)
	for _, take := range []struct{ id, path string }{{"older", first}, {"selected", second}} {
		commitRecording(t, root, "07", "performance", take.id, take.path)
		requireOK(t, os.Remove(take.path))
	}
	selectPassageTake(t, root, "07", "selected")

	dest := t.TempDir()
	identity := currentDeliveryIdentity(t, root)
	for i, take := range []struct {
		id, format string
		original   []byte
	}{{"older", "mp3", mp3}, {"selected", "wav", wav}} {
		t.Run(take.id, func(t *testing.T) {
			ref := "take:" + take.id
			path := filepath.Join(dest, take.id+"."+take.format)
			result := callInNewProcess(t, root, previewTime, "export", ref, path)
			if got := exportedBytes(t, result, path, take.format, identity); !bytes.Equal(got, take.original) {
				t.Errorf("export of %s changed the original bytes", ref)
			}
			retained := findRetainedAudio(t, root, take.original)
			if i != 0 {
				for _, path := range retained {
					requireOK(t, os.Chmod(path, 0o600))
				}
			}
			damageDeliveryOriginals(t, retained, i == 0)
			before := snapshotTree(t, dest)
			failed := exportResult(t, root, ref, filepath.Join(dest, "damaged."+take.format))
			requireExportFailure(t, failed, "STALE_AUDIO_SOURCE")
			assertTree(t, dest, before)
		})
	}
}

func Test_CUE_431_EditingAnExportPreservesDialogueStart(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+`scene.say(voice, "Close the gate.", id="gate", at_ms=680)`, "Add a line with a planned start")
	path := filepath.Join(t.TempDir(), "scene.txt")
	identity := currentDeliveryIdentity(t, root)
	data := exportedBytes(t, exportResult(t, root, "script:07", path), path, "", identity)
	assertScriptIncludes(t, string(data), "@keeper #gate at 680ms\nClose the gate.")
	edited := bytes.Replace(data, []byte("Close the gate."), []byte("Close the door."), 1)
	requireOK(t, os.WriteFile(path, edited, 0o600))
	const reimport = authoringScene + `.set_script(files["exported"].text)`
	change := saveRecordingScript(t, root, "", reimport, "exported="+path)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Apply the edited export"))
	const line = authoringScene + `.line("gate")`
	got := evalAt[json.RawMessage](t, root, previewTime, "["+line+".text, "+line+".at_ms]")
	assertEqualJSON(t, got, []byte(`["Close the door.", 680]`))
}

func Test_CUE_566_TextExportsRoundTripAndCheckTheirOwnObjects(t *testing.T) {
	for _, test := range []struct {
		name, ref, expression, setter, seed, old, new, later string
	}{
		{
			"brief", "brief", "project.brief.text", "project.brief.replace",
			"project.brief.replace(\"# A fog at the pier\\r\\n\\r\\nAda watches the light.\\r\\n\")",
			"Ada watches the light.", "Ada watches the tide.", "# A different evening\n",
		},
		{
			"script", "script:07", authoringScene + ".script.text", authoringScene + ".set_script",
			authoringScene + `.line("opening").set_text("The lantern shines.")`,
			"The lantern shines.", "The lantern fades.", "@keeper #opening\nThe lantern is gone.",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := programFixture(t, 1)
			commitIntake(t, root, test.seed, "Set the text to export")
			identity := currentDeliveryIdentity(t, root)
			stored := evalAt[string](t, root, previewTime, test.expression)
			path := filepath.Join(t.TempDir(), test.name+".txt")
			data := exportedBytes(t, exportResult(t, root, test.ref, path), path, "", identity)
			var revisionLine bool
			for _, line := range strings.Split(string(data), "\n") {
				if strings.Contains(line, identity.Revision) && !strings.Contains(stored, strings.TrimSpace(line)) {
					revisionLine = true
				}
			}
			if !revisionLine || !bytes.Contains(data, []byte(test.old)) {
				t.Fatalf("the exported text must include its source revision %q and the original content: %s", identity.Revision, data)
			}

			reimport := test.setter + `(files["exported"].text)`
			commitIntake(t, root, `project.add_source("unrelated", "A separate production note.")`, "Advance the project without changing the exported object")
			unchanged := decodePreview(t, runRecordingScript(t, root, "", reimport, "exported="+path))
			if len(unchanged.Changes) != 0 {
				t.Errorf("round-tripping untouched export should leave no change: %+v", unchanged.Changes)
			}
			edited := bytes.Replace(data, []byte(test.old), []byte(test.new), 1)
			requireOK(t, os.WriteFile(path, edited, 0o600))
			change := saveRecordingScript(t, root, "", reimport, "exported="+path)
			receiptOf(t, applyAt(t, root, previewTime, change.ID, "Apply the edited export"))
			want := strings.Replace(stored, test.old, test.new, 1)
			if got := evalAt[string](t, root, previewTime, test.expression); got != want {
				t.Errorf("revision line or other export formatting entered the stored text: got %q, want %q", got, want)
			}

			before := currentDeliveryIdentity(t, root)
			result := runRecordingScript(t, root, "", reimport, "exported="+path)
			scriptFailure(t, result, "STALE_EXPORT")
			assertResultOmits(t, result.body, []string{"changes"})
			if got := currentDeliveryIdentity(t, root); got != before {
				t.Errorf("rejected stale export advanced the project revision: %+v", got)
			}

			requireOK(t, os.WriteFile(path, []byte(test.later), 0o600))
			change = saveRecordingScript(t, root, "", reimport, "exported="+path)
			receiptOf(t, applyAt(t, root, previewTime, change.ID, "Apply plain text without a revision"))
			if got := evalAt[string](t, root, previewTime, test.expression); got != test.later {
				t.Errorf("plain text imported as %q, want %q", got, test.later)
			}
		})
	}
}
