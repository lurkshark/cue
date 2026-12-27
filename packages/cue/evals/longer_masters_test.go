package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
)

func Test_CUE_247_LoudnessMastersMatchOnA45SecondProgram(t *testing.T) {
	const chapterMS = 22500
	const frames = 2 * chapterMS * programFramesPerMS
	const peakMS = 44000
	first := loudnessTone(chapterMS, 1000, 0.068)
	second := loudnessTone(chapterMS, 1000, 0.103)
	// Place a brief intersample peak near the end so the audition exercises
	// limiting well past the first blocks of the program.
	for i := range 480 {
		envelope := float64(min(i, 479-i, 48)) / 48
		phase := math.Pi/2*float64(i%4) + math.Pi/4
		sample := 16384 * envelope * math.Sin(phase)
		frame := (peakMS-chapterMS)*programFramesPerMS + i
		second[2*frame], second[2*frame+1] = int16(math.Round(-sample/2)), int16(math.Round(sample))
	}
	f := newLoudnessProgram(t, first, second)

	t.Run("lowered scratch rolls back apply", func(t *testing.T) {
		// The 45-second stereo PCM16 result alone needs 8,640,000 bytes.
		call, now := newHostedBoundary(t, map[string]int{"scratch_bytes": 8 << 20})
		before := f.call(t, "show", "brief")
		script := fmt.Sprintf(`
project.brief.update(title="Uncommitted scratch-limit title")
report(%q)
report(project.program.master({"loudness_lufs": -16}))
`, discardedReport)
		args := append([]string{"--project", f.root}, workingApplyArgs("long-master-scratch", "Stage a title and master the program.", "-")...)
		result, _ := call(t, now, script, args...)
		assertHostedLimit(t, result)
		assertWorkflowGuidance(t, result.body, `scratch_bytes`)
		assertNoHostedReports(t, result)
		var rejected struct {
			Receipt json.RawMessage
			Audio   []hostedAudition
		}
		requireOK(t, json.Unmarshal(result.body, &rejected))
		if len(rejected.Receipt) != 0 || len(rejected.Audio) != 0 {
			t.Errorf("failed master exposed partial results: %s", result.body)
		}
		assertLedgerSuccess(t, f.call(t, "status"), f.current)
		assertEquivalentWorkflowResults(t, before, f.call(t, "show", "brief"))
		assertProgramRejection(t, f.call(t, "show", "program"), "RENDER_NOT_FOUND", "")
	})

	for _, tc := range []struct {
		name   string
		target int
		limit  bool
	}{
		{"gain only", -23, false},
		{"peak reduction", -16, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := []string{"--loudness", fmt.Sprint(tc.target), "--true-peak", "-1"}
			checked := f.call(t, append([]string{"check", "program"}, options...)...)
			assertLedgerSuccess(t, checked, f.current)
			result := f.call(t, append([]string{"render", "program"}, options...)...)
			rendered := readLoudnessRender(t, f, result)
			settings := readLoudnessTargetSettings(t, result, "manifest", float64(tc.target), -1)
			if (*settings.MaxReduction > 0) != tc.limit {
				t.Fatalf("fixture reduction = %g dB at %d LUFS, want positive reduction = %t", *settings.MaxReduction, tc.target, tc.limit)
			}
			assertTargetLoudness(t, rendered.Manifest, float64(tc.target), -1)

			manifest := editorialField[map[string]any](t, result.body, "manifest")
			if manifest["frames"] != float64(frames) {
				t.Fatalf("render has %v frames, want %d", manifest["frames"], frames)
			}
			var checkFields map[string]any
			requireOK(t, json.Unmarshal(checked.body, &checkFields))
			for field, value := range manifest {
				if !reflect.DeepEqual(checkFields[field], value) {
					t.Errorf("check and render disagree on %s: check %v, render %v", field, checkFields[field], value)
				}
			}

			script := fmt.Sprintf(`master = project.program.master({"loudness_lufs": %d, "true_peak_dbtp": -1})
report(master)
`, tc.target)
			const label = "Mastered peak near the end"
			const start = (peakMS - 20) * programFramesPerMS
			const end = (peakMS + 70) * programFramesPerMS
			var labels []string
			if tc.limit {
				script += fmt.Sprintf("listen(master.clip_frames(%d, %d), label=%q)\n", start, end, label)
				labels = append(labels, label)
			}
			preview := f.run(t, f.now, script)
			receipt := f.readRun(t, preview, labels...)
			reports := workingPreviewReports(t, preview, 1)
			var hosted programManifest
			requireOK(t, json.Unmarshal(reports[0], &hosted))
			if hosted.Digest != rendered.Digest || hosted.Frames != frames || hosted.SampleRate != 48000 || hosted.Channels != 2 {
				t.Errorf("hosted master differs from the 48 kHz stereo CLI master %s with %d frames: %s", rendered.Digest, frames, reports[0])
			}
			if tc.limit {
				_, _, pcm := readListenWAV(t, f.exportArtifact(t, rendered.programArtifact))
				assertListenStereo(t, f.export(t, receipt.Audio[0].Handle), pcm[2*start:2*end])
			}
		})
	}
}
