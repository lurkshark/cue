package evals_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func Test_CUE_449_AudioTimesSupportWholeMillisecondsAndExactFrames(t *testing.T) {
	root := authoringProject(t)
	path, samples := recordingWAV(t, t.TempDir(), "odd-length.bin", 2, 241, 1100)
	const expressions = `
a = files["source"].audio
nested = a.clip(frames(1), frames(240)).clip(frames(49), frames(99))
direct = a.clip(frames(50), frames(100))
report([a.frames, a.duration_ms, a.clip(1, 3).frames, a.clip(frames(1), frames(240)).frames, nested.frames, direct.frames])
`
	result := decodePreview(t, runRecordingScript(t, root, "", expressions, "source="+path))
	assertScriptReports(t, result, `[241, 6, 96, 239, 50, 50]`)
	for _, name := range []string{"nested", "direct"} {
		t.Run(name, func(t *testing.T) {
			root := authoringProject(t)
			stage := saveRecordingScript(t, root, "", expressions+fmt.Sprintf(`project.add_sound(%q, %s)`, name, name), "source="+path)
			receiptOf(t, applyAt(t, root, previewTime, stage.ID, "Keep the exact cut"))
			assertRetainedStereoSamples(t, root, samples[44+50*4:44+100*4], 50)
		})
	}

	for _, test := range []struct {
		name, method string
		frames       int
	}{
		{"repeat", `a.repeat(2, crossfade_ms=frames(1))`, 481},
		{"remove", `a.remove(frames(50), frames(100), crossfade_ms=frames(1))`, 190},
		{"insert", `a.insert(frames(100), part, crossfade_ms=frames(1))`, 248},
		{"replace", `a.replace(frames(100), frames(110), part, crossfade_ms=frames(1))`, 238},
		{"mix", `a.mix(part, at_ms=frames(240))`, 249},
		{"fade", `a.fade(in_ms=frames(1), out_ms=frames(2))`, 241},
		{"envelope", `a.envelope(frames(1), frames(80), -6, fade_ms=frames(2))`, 241},
		{"reflections", `a.reflections([{"delay_ms":frames(3), "gain_db":-8, "pan":0, "lowpass_hz":2000}])`, 244},
		{"silence", `audio.silence(frames(7))`, 7},
		{"concat-gap", `audio.concat([part,part], gap_ms=frames(1))`, 19},
		{"concat-crossfade", `audio.concat([part,part], crossfade_ms=frames(1))`, 17},
		{"tone-and-space", `a.gain(-3).lowpass(800).highpass(120).width(0.5).pan(-0.5, end=0.5)`, 241},
	} {
		t.Run(test.name, func(t *testing.T) {
			code := `a = files["source"].audio` + "\n" + `part = a.clip(frames(1), frames(10))` + "\nreport((" + test.method + ").frames)"
			got := decodePreview(t, runRecordingScript(t, root, "", code, "source="+path))
			assertScriptReports(t, got, strconv.Itoa(test.frames))
			if len(got.Changes) != 0 {
				t.Errorf("describing an audio operation staged a change: %+v", got.Changes)
			}
		})
	}
	for _, expression := range []string{
		`a.clip(frames(12), frames(12))`, `a.clip(frames(-1), frames(12))`, `a.clip(frames(10), frames(242))`,
	} {
		t.Run(expression, func(t *testing.T) {
			code := `a = files["source"].audio` + "\nreport(" + expression + ")"
			diagnostic := scriptFailure(t, runRecordingScript(t, root, "", code, "source="+path), "")
			detail := diagnostic.Message + " " + diagnostic.Hint
			if !strings.Contains(strings.ToLower(detail), "range") || (!strings.Contains(detail, "241") && !strings.Contains(detail, "240")) {
				t.Errorf("range failure should include allowed bounds, got %+v", diagnostic)
			}
		})
	}
	for _, expression := range []string{
		`frames(1.5)`, `a.clip(0.5, 4)`, `a.clip(0, 1.5)`, `a.repeat(2, crossfade_ms=0.5)`,
		`a.remove(0.5, 4)`, `a.remove(1, 4.5)`, `a.remove(1, 4, crossfade_ms=0.5)`,
		`a.insert(0.5, part)`, `a.insert(1, part, crossfade_ms=0.5)`,
		`a.replace(0.5, 4, part)`, `a.replace(1, 4.5, part)`, `a.replace(1, 4, part, crossfade_ms=0.5)`,
		`a.mix(part, at_ms=0.5)`, `a.fade(in_ms=0.5)`, `a.fade(out_ms=0.5)`,
		`a.envelope(0.5, 4, -3)`, `a.envelope(1, 4.5, -3)`, `a.envelope(1, 4, -3, fade_ms=0.5)`,
		`a.reflections([{"delay_ms":0.5, "gain_db":-8, "pan":0, "lowpass_hz":2000}])`,
		`audio.silence(1.5)`, `audio.concat([part,part], gap_ms=0.5)`, `audio.concat([part,part], crossfade_ms=0.5)`,
	} {
		t.Run(expression, func(t *testing.T) {
			code := `a = files["source"].audio` + "\n" + `part = a.clip(0, 3)` + "\nreport(" + expression + ")"
			scriptFailure(t, runRecordingScript(t, root, "", code, "source="+path), "")
		})
	}
}

func assertRetainedStereoSamples(t *testing.T, root string, want []byte, frames int) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		info, err := entry.Info()
		if err != nil || info.Size() < int64(44+frames*4) || info.Size() > int64(1024+frames*4) {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if samples, ok := waveStereoSamples(data); ok && bytes.Equal(samples, want) {
			found = append(found, path)
		}
		return nil
	})
	requireOK(t, err)
	if len(found) == 0 {
		t.Fatalf("project has no stereo 48 kHz PCM16 sound with the expected %d samples", frames*2)
	}
	return found
}

func waveStereoSamples(data []byte) ([]byte, bool) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, false
	}
	var samples []byte
	validFormat := false
	for offset := 12; offset+8 <= len(data); {
		size := int(binary.LittleEndian.Uint32(data[offset+4:]))
		first := offset + 8
		if size > len(data)-first {
			return nil, false
		}
		chunk := data[first : first+size]
		switch string(data[offset : offset+4]) {
		case "fmt ":
			validFormat = size >= 16 && binary.LittleEndian.Uint16(chunk) == 1 &&
				binary.LittleEndian.Uint16(chunk[2:]) == 2 && binary.LittleEndian.Uint32(chunk[4:]) == 48000 &&
				binary.LittleEndian.Uint16(chunk[14:]) == 16
		case "data":
			samples = chunk
		}
		offset = first + size + size%2
	}
	return samples, validFormat && samples != nil
}

func Test_CUE_450_SoundsKeepExactIndependentStereoAudioAndOrigin(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	dir := t.TempDir()
	path, mono := recordingWAV(t, dir, "mono.input", 1, 197, 1100)
	performance, performanceBytes := recordingWAV(t, dir, "take.input", 1, 299, 2100)
	replacement, _ := recordingWAV(t, dir, "new.input", 2, 343, 3100)
	commitRecording(t, root, "07", "performance", "first", performance)
	change := saveRecordingScript(t, root, "", `
a = `+selectedPerformance+`.audio
project.add_sound("from-file", files["source"].audio)
project.add_sound("from-take", a)
project.add_sound("from-edit", a.clip(frames(53), frames(124)))`, "source="+path)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep three independent reusable sounds"))
	requireOK(t, os.Remove(path))
	requireOK(t, os.Remove(performance))
	commitRecording(t, root, "07", "performance", "second", replacement)
	commitIntake(t, root, authoringScene+`.select_take("performance", project.take("second"))`, "Replace the original selection")
	for _, expect := range []struct {
		id, kind, origin string
		frames           int
	}{{"from-file", "file", path, 197}, {"from-take", "take", "take:first", 299}, {"from-edit", "edit", "", 71}} {
		expr := fmt.Sprintf(`project.sound(%q)`, expect.id)
		facts := evalAt[struct {
			Ref    string
			Origin struct{ Kind, Path, Take string }
		}](t, root, previewTime, expr)
		if facts.Ref != "sound:"+expect.id || facts.Origin.Kind != expect.kind || facts.Origin.Path+facts.Origin.Take != expect.origin {
			t.Errorf("origin for %s is %+v, want %s %q", expect.id, facts, expect.kind, expect.origin)
		}
		if got := evalAt[int](t, root, previewTime, expr+".audio.frames"); got != expect.frames {
			t.Errorf("%s has %d frames, want %d", expect.id, got, expect.frames)
		}
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, `[sound.ref for sound in project.sounds]`),
		[]byte(`["sound:from-file","sound:from-take","sound:from-edit"]`))
	stereo := stereoFromMono(performanceBytes[44:])
	assertRetainedStereoSamples(t, root, stereoFromMono(mono[44:]), 197)
	assertRetainedStereoSamples(t, root, stereo, 299)
	assertRetainedStereoSamples(t, root, stereo[53*4:124*4], 71)
	for _, stored := range findRetainedAudio(t, root, performanceBytes) {
		requireOK(t, os.Remove(stored))
	}
	independent := saveRecordingScript(t, root, "", `project.add_sound("from-stored-sound", project.sound("from-take").audio)`)
	receiptOf(t, applyAt(t, root, previewTime, independent.ID, "Reuse the sound after its original take becomes unavailable"))

	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	scriptFailure(t, runRecordingScript(t, root, "", `project.add_sound("silence", audio.silence(20))`), "")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
}

func stereoFromMono(samples []byte) []byte {
	stereo := make([]byte, 2*len(samples))
	for frame := range len(samples) / 2 {
		copy(stereo[frame*4:], samples[frame*2:frame*2+2])
		copy(stereo[frame*4+2:], samples[frame*2:frame*2+2])
	}
	return stereo
}

const noDecodedFrames = `{"audio_frames":1}`

type audioWork struct {
	DecodedFrames    int64 `json:"decoded_frames"`
	ValidationPasses int64 `json:"validation_passes"`
}

func callWithAudioStats(t *testing.T, root, limits string, args ...string) commandResult {
	t.Helper()
	environment := scriptEnvironment(limits)
	return callScriptWithEnvironment(t, root, "", previewTime, func(key string) string {
		if key == "CUE_AUDIO_STATS" {
			return "1"
		}
		return environment(key)
	}, args...)
}

func assertAudioWork(t *testing.T, result commandResult, want audioWork) {
	t.Helper()
	output := successJSON[struct {
		Work map[string]int64 `json:"audio_work"`
	}](t, result)
	frames, hasFrames := output.Work["decoded_frames"]
	passes, hasPasses := output.Work["validation_passes"]
	if !hasFrames || !hasPasses || frames != want.DecodedFrames || passes != want.ValidationPasses {
		t.Errorf("expected %d decoded frames and %d validation passes, got %s", want.DecodedFrames, want.ValidationPasses, result.body)
	}
}

func assertLowDecodeLimit(t *testing.T, root string) {
	t.Helper()
	if got := readHostLimits(t, root, noDecodedFrames)["audio_frames"]; got != 1 {
		t.Fatalf("test requires an effective one-frame audio budget, got %d", got)
	}
}

func Test_CUE_451_DescribeAndSaveEditUnderOneFrameBudget(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	path, _ := recordingWAV(t, t.TempDir(), "performance.wav", 2, 10241, 1100)
	commitRecording(t, root, "07", "performance", "source", path)
	assertLowDecodeLimit(t, root)
	const recipe = `
edit = ` + selectedPerformance + `.audio.repeat(100000).clip(frames(7), frames(900000001)).gain(-3)
report(edit.frames)
`
	result := callWithAudioStats(t, root, noDecodedFrames, recordingScriptArguments(recipe+titleEdit("An edit longer than five hours"), nil)...)
	assertAudioWork(t, result, audioWork{})
	output := decodePreview(t, result)
	assertScriptReports(t, output, `899999994`)
	change := onlyChange(t, output)
	applied := callWithAudioStats(t, root, noDecodedFrames, "apply", change.ID, "--reason", "Apply the saved edit metadata")
	receiptOf(t, applied)
	assertAudioWork(t, applied, audioWork{})
	if got := evalAt[string](t, root, previewTime, "project.title"); got != "An edit longer than five hours" {
		t.Errorf("the saved change was not applied, got title %q", got)
	}
}

func Test_CUE_451_SavedEditsAndApplyRejectMissingOrChangedStoredAudio(t *testing.T) {
	for _, missing := range []bool{true, false} {
		name := "wrong-digest"
		if missing {
			name = "missing"
		}
		t.Run(name, func(t *testing.T) {
			root := recordingProject(t, "integrated-scene@2", "")
			path, original := recordingWAV(t, t.TempDir(), "take.wav", 2, 997, 1100)
			commitRecording(t, root, "07", "performance", "source", path)
			assertLowDecodeLimit(t, root)
			const expression = `report(` + selectedPerformance + `.audio.clip(frames(1), frames(996)).frames)` + "\n"
			change := saveRecordingScript(t, root, noDecodedFrames, expression+titleEdit("Based on the retained recording"))
			stored := findRetainedAudio(t, root, original)
			for _, path := range stored {
				if missing {
					requireOK(t, os.Remove(path))
				} else {
					changed := slices.Clone(original)
					changed[len(changed)-1] ^= 1
					requireOK(t, os.WriteFile(path, changed, 0o600))
				}
			}
			title := evalAt[string](t, root, previewTime, "project.title")
			before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
			scriptFailure(t, runRecordingScript(t, root, noDecodedFrames, expression+titleEdit("A second saved edit")), "STALE_AUDIO_SOURCE")
			scriptFailure(t, callScript(t, root, "", previewTime, noDecodedFrames,
				"apply", change.ID, "--reason", "The original recording is no longer intact"), "STALE_AUDIO_SOURCE")
			if got := evalAt[string](t, root, previewTime, "project.title"); got != title {
				t.Errorf("failed audio validation committed title %q, want %q", got, title)
			}
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
			for _, path := range stored {
				requireOK(t, os.WriteFile(path, original, 0o600))
			}
			receiptOf(t, callScript(t, root, "", previewTime, noDecodedFrames,
				"apply", change.ID, "--reason", "The exact retained source is available again"))
		})
	}
}

func Test_CUE_452_NamedAudioOutsideProjectIsRecognizedByContent(t *testing.T) {
	dir := t.TempDir()
	_, _ = recordingWAV(t, dir, "misnamed.mp3", 2, 97, 1300)
	mp3, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	writeScriptInput(t, dir, "misnamed.wav", mp3)
	t.Chdir(dir)
	for _, input := range []struct {
		file     string
		min, max int
	}{{"misnamed.mp3", 97, 97}, {"misnamed.wav", 140000, 150000}} {
		t.Run(input.file, func(t *testing.T) {
			value := runCommand(t, "eval", "--file", "named="+input.file, `files["named"].audio.frames`)
			if frames := evalValue[int](t, value); frames < input.min || frames > input.max || value.projectIdentity != (projectIdentity{}) {
				t.Errorf("expected %s to resolve by content outside a project, got %s", input.file, value.body)
			}
		})
	}
}

func Test_CUE_452_AudioDiagnosticsNameInputAndLeaveNoChange(t *testing.T) {
	root := authoringProject(t)
	dir := t.TempDir()
	_, wave := recordingWAV(t, dir, "valid.wav", 2, 97, 1300)
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	for _, test := range []struct {
		name, code string
		data       []byte
	}{
		{"damaged", "DAMAGED_AUDIO", wave[:len(wave)-1]},
		{"unsupported", "UNSUPPORTED_AUDIO", []byte("This is plain text under an audio extension.")},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := writeScriptInput(t, dir, test.name+".wav", test.data)
			result := runRecordingScript(t, root, "", titleEdit("An edit that must not be saved")+"\n"+
				`report(files["named-input"].audio.frames)`, "named-input="+path)
			diagnostic := scriptFailure(t, result, test.code)
			detail := diagnostic.Subject + " " + diagnostic.Message
			if !strings.Contains(detail, "named-input") && !strings.Contains(detail, filepath.Base(path)) {
				t.Errorf("audio diagnostic should name the failed input, got %s", result.body)
			}
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
		})
	}
}

func sparseValidationWAV(t *testing.T, rate, channels, frames int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "long.wav")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0o600)
	requireOK(t, err)
	_, err = file.Write(recordingWAVHeader(rate, channels, frames))
	requireOK(t, err)
	// The recording is sparse, with an audible sample only in its last frame.
	// An existence or short initial-range check would classify it incorrectly.
	_, err = file.WriteAt([]byte{0x00, 0x40}, int64(44+2*(channels*frames-1)))
	requireOK(t, err)
	requireOK(t, file.Close())
	return path
}

func Test_CUE_453_HourLongRecordingBypassesScriptAudioAndTimeBudgets(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	assertLowDecodeLimit(t, root)
	const rate, seconds = 8000, 60 * 60
	path := sparseValidationWAV(t, rate, 1, rate*seconds)
	const limits = `{"audio_frames":1,"time_ms":100}`
	const code = authoringScene + `.add_take("performance", files["hour"].audio, id="hour")`
	result := callWithAudioStats(t, root, limits, recordingScriptArguments(code, []string{"hour=" + path})...)
	assertAudioWork(t, result, audioWork{DecodedFrames: rate * seconds, ValidationPasses: 1})
	change := onlyChange(t, decodePreview(t, result))
	requireOK(t, os.Remove(path))
	applied := callWithAudioStats(t, root, limits, "apply", change.ID, "--reason", "Commit the stored hour-long original")
	receiptOf(t, applied)
	assertAudioWork(t, applied, audioWork{})
	if got := evalAt[int64](t, root, previewTime, selectedPerformance+".audio.frames"); got != int64(seconds)*48000 {
		t.Errorf("the retained recording has %d working frames, want %d", got, int64(seconds)*48000)
	}
}

func Test_CUE_453_RunWritesDerivedAudioAndApplyNeedsNoDecode(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	path, original := recordingWAV(t, t.TempDir(), "source.wav", 2, 3967, 2500)
	const setup = `a = files["source"].audio
project.add_sound("plain", a)
project.add_sound("derived", a.clip(frames(39), frames(1039)))
` + authoringScene + `.add_take("performance", a.clip(frames(79), frames(179)), id="derived-take")`
	change := saveRecordingScript(t, root, "", setup, "source="+path)
	assertLowDecodeLimit(t, root)
	outputs := assertRetainedStereoSamples(t, root, original[44+39*4:44+1039*4], 1000)
	assertRetainedStereoSamples(t, root, original[44+79*4:44+179*4], 100)
	requireOK(t, os.Remove(path))
	unchanged := make(map[string][]byte, len(outputs))
	for _, output := range outputs {
		data, err := os.ReadFile(output)
		requireOK(t, err)
		unchanged[output] = data
		changed := slices.Clone(data)
		changed[len(changed)-1] ^= 1
		requireOK(t, os.WriteFile(output, changed, 0o600))
	}
	scriptFailure(t, callScript(t, root, "", previewTime, noDecodedFrames,
		"apply", change.ID, "--reason", "Reject the changed materialized file"), "STALE_AUDIO_SOURCE")
	for output, data := range unchanged {
		requireOK(t, os.WriteFile(output, data, 0o600))
	}
	applied := callWithAudioStats(t, root, noDecodedFrames, "apply", change.ID, "--reason", "Use the exact files materialized during run")
	receiptOf(t, applied)
	assertAudioWork(t, applied, audioWork{})
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime,
		`[project.sound("plain").audio.frames, project.sound("derived").audio.frames, `+selectedPerformance+`.audio.frames]`),
		[]byte(`[3967, 1000, 100]`))
}

func Test_CUE_453_SoundChecksBypassAudioBudget(t *testing.T) {
	root := authoringProject(t)
	assertLowDecodeLimit(t, root)
	path, _ := recordingWAV(t, t.TempDir(), "source.wav", 2, 153600, 1700)
	for _, sound := range []struct {
		id, expression string
		frames         int64
	}{{"whole", `files["source"].audio`, 153600}, {"cut", `files["source"].audio.clip(frames(20), frames(153420))`, 153400}} {
		t.Run(sound.id, func(t *testing.T) {
			code := fmt.Sprintf(`project.add_sound(%q, %s)`, sound.id, sound.expression)
			result := callWithAudioStats(t, root, noDecodedFrames, recordingScriptArguments(code, []string{"source=" + path})...)
			assertAudioWork(t, result, audioWork{DecodedFrames: sound.frames, ValidationPasses: 1})
			change := onlyChange(t, decodePreview(t, result))
			applied := callWithAudioStats(t, root, noDecodedFrames, "apply", change.ID, "--reason", "Commit the checked sound")
			receiptOf(t, applied)
			assertAudioWork(t, applied, audioWork{})
		})
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime,
		`[project.sound("whole").audio.frames, project.sound("cut").audio.frames]`), []byte(`[153600, 153400]`))
}

func Test_CUE_453_LongSoundValidationBypassesScriptTimeBudget(t *testing.T) {
	root := authoringProject(t)
	const rate = 48000
	const frames = rate * 10 * 60
	path := sparseValidationWAV(t, rate, 2, frames)
	const limits = `{"time_ms":100}`
	if got := readHostLimits(t, root, limits)["time_ms"]; got != 100 {
		t.Fatalf("test requires a 100 ms script time budget, got %d ms", got)
	}
	const code = `project.add_sound("long", files["source"].audio)
report("sound staged")`
	result := callWithAudioStats(t, root, limits, recordingScriptArguments(code, []string{"source=" + path})...)
	assertAudioWork(t, result, audioWork{DecodedFrames: frames, ValidationPasses: 1})
	output := decodePreview(t, result)
	assertScriptReports(t, output, `"sound staged"`)
	change := onlyChange(t, output)
	requireOK(t, os.Remove(path))
	applied := callWithAudioStats(t, root, limits, "apply", change.ID, "--reason", "Commit the validated long sound")
	receiptOf(t, applied)
	assertAudioWork(t, applied, audioWork{})
	if got := evalAt[int64](t, root, previewTime, `project.sound("long").audio.frames`); got != frames {
		t.Errorf("the retained sound has %d frames, want %d", got, frames)
	}
}
