package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type loudnessTargetSettings struct {
	Target       *float64 `json:"loudness_lufs"`
	Ceiling      *float64 `json:"true_peak_dbtp"`
	Gain         *float64 `json:"gain_db"`
	MaxReduction *float64 `json:"max_reduction_db"`
}

func Test_CUE_240_TargetUsesOneProgramGainAndLimitsIntersamplePeaks(t *testing.T) {
	f := newLoudnessTargetProgram(t)
	plain := readLoudnessRender(t, f, f.call(t, "render", "program"))
	_, _, source := readListenWAV(t, f.exportArtifact(t, plain.programArtifact))
	for i, chapter := range plain.Manifest.Chapters {
		pcm := source[2*chapter.StartFrame : 2*chapter.EndFrame]
		if voiceSampleDigest(pcm16WAV(48000, 2, pcm)) != f.scenes[i].take.Digest {
			t.Fatalf("the untargeted program changed the audio of %s", chapter.Scene)
		}
	}
	for _, tc := range []struct {
		name   string
		args   []string
		target float64
		peak   float64
	}{
		{"default ceiling", []string{"--loudness", "-16"}, -16, -1},
		{"explicit ceiling", []string{"--loudness", "-18", "--true-peak", "-3"}, -18, -3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := f.call(t, append([]string{"render", "program"}, tc.args...)...)
			rendered := readLoudnessRender(t, f, result)
			settings := readLoudnessTargetSettings(t, result, "manifest", tc.target, tc.peak)
			if *settings.MaxReduction <= 0 {
				t.Error("the intersample peak needed attenuation")
			}
			if plain.Manifest.Peak == nil || plain.Manifest.Loudness["true_peak_dbtp"] == nil ||
				20*math.Log10(*plain.Manifest.Peak)+*settings.Gain >= tc.peak ||
				*plain.Manifest.Loudness["true_peak_dbtp"]+*settings.Gain <= tc.peak {
				t.Fatal("fixture must cross the true peak ceiling after gain while every sample remains below it")
			}
			wav := f.exportArtifact(t, rendered.programArtifact)
			rate, channels, pcm := readListenWAV(t, wav)
			if rate != 48000 || channels != 2 || len(pcm) != len(source) {
				t.Fatalf("master has %d Hz, %d channels and %d samples, want 48000 Hz, stereo and %d samples", rate, channels, len(pcm), len(source))
			}
			assertTargetLoudness(t, rendered.Manifest, tc.target, tc.peak)
			assertProgramLoudness(t, f, rendered.Manifest, pcm)

			// Measure steady audio well before the peak in each chapter.
			var shifts []float64
			for i, chapter := range rendered.Manifest.Chapters {
				prior := plain.Manifest.Chapters[i]
				if chapter.StartFrame != prior.StartFrame || chapter.EndFrame != prior.EndFrame {
					t.Fatalf("mastering moved chapter %s", chapter.Scene)
				}
				start := 2 * (chapter.StartFrame + 250*programFramesPerMS)
				end := start + 2*250*programFramesPerMS
				shift := 20 * math.Log10(programPeak(pcm[start:end])/programPeak(source[start:end]))
				if math.Abs(shift-*settings.Gain) > 0.11 {
					t.Errorf("chapter %s gained %.3f dB in a peak-free window, want reported gain %.3f dB", chapter.Scene, shift, *settings.Gain)
				}
				shifts = append(shifts, shift)
				assertListenStereo(t, f.exportArtifact(t, rendered.ChapterArtifacts[f.scenes[i].id]), pcm[2*chapter.StartFrame:2*chapter.EndFrame])
			}
			if math.Abs(shifts[0]-shifts[1]) > 0.02 {
				t.Errorf("mastering changed the balance between chapters outside the limited peak: gain shifts %v dB", shifts)
			}
		})
	}
}

func Test_CUE_241_UnreachableTargetLeavesNoRenderAndExplainsWhy(t *testing.T) {
	t.Run("peak reduction budget", func(t *testing.T) {
		f := newLoudnessTargetProgram(t)
		result := f.call(t, "render", "program", "--loudness", "-5")
		assertProgramRejection(t, result, "LOUDNESS_UNREACHABLE", "")
		assertProgramRejection(t, f.call(t, "show", "program"), "RENDER_NOT_FOUND", "")
		assertDeliveryHistory(t, f)

		message := loudnessTargetErrorMessage(t, result)
		var suggested float64
		for _, number := range regexp.MustCompile(`[-−][0-9]+(?:\.[0-9]+)?`).FindAllString(message, -1) {
			value, err := strconv.ParseFloat(strings.ReplaceAll(number, "−", "-"), 64)
			requireOK(t, err)
			if value > -17 && value < -10 {
				suggested = value
				break
			}
		}
		if suggested == 0 {
			t.Fatalf("expected the message to give a reachable upper loudness target for this program, got %q", message)
		}
		// Allow for a rounded diagnostic when retrying either side of the reported limit.
		below := suggested - 0.75
		retry := f.call(t, "render", "program", "--loudness", fmt.Sprint(below))
		rendered := readLoudnessRender(t, f, retry)
		readLoudnessTargetSettings(t, retry, "manifest", below, -1)
		assertTargetLoudness(t, rendered.Manifest, below, -1)
		saved := f.call(t, "show", "program")
		above := f.call(t, "render", "program", "--loudness", fmt.Sprint(suggested+1))
		assertProgramRejection(t, above, "LOUDNESS_UNREACHABLE", "")
		assertEquivalentWorkflowResults(t, saved, f.call(t, "show", "program"))
	})
	for _, tc := range []struct {
		name      string
		duration  int
		amplitude float64
	}{
		{"too short", 200, 0.12},
		{"too quiet", 2000, 0.00006},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLoudnessProgram(t, loudnessTone(tc.duration, 1000, tc.amplitude))
			cli := f.call(t, "render", "program", "--loudness", "-23")
			hosted := f.run(t, f.now, `report(project.program.master({"loudness_lufs": -23}))`)
			for _, result := range []commandResult{cli, hosted} {
				assertProgramRejection(t, result, "LOUDNESS_UNREACHABLE", "")
				message := loudnessTargetErrorMessage(t, result)
				if !regexp.MustCompile(`(?i)too (?:short|quiet)|unmeasur|(?:cannot|can.t|could not) (?:be )?measur|no measurable|not measurable|loudness (?:is )?unavailable`).MatchString(message) {
					t.Errorf("expected the error message to explain why loudness cannot be measured, got %q", message)
				}
			}
			assertNoHostedReports(t, hosted)
			assertProgramRejection(t, f.call(t, "show", "program"), "RENDER_NOT_FOUND", "")
		})
	}
}

func Test_CUE_242_LoudnessProfileRejectsConflictsAndOutOfRangeValues(t *testing.T) {
	f := newLoudnessProgram(t, loudnessTone(1400, 1000, 0.22))
	for _, tc := range []struct {
		name    string
		args    []string
		profile string
	}{
		{"gain at explicit unity", []string{"--loudness", "-23", "--gain-db", "0"}, `{"loudness_lufs": -23, "gain_db": 0}`},
		{"sample peak limit at explicit full scale", []string{"--peak-limit", "0", "--loudness", "-23"}, `{"peak_limit_dbfs": 0, "loudness_lufs": -23}`},
		{"true peak alone", []string{"--true-peak", "0"}, `{"true_peak_dbtp": 0}`},
		{"target below range", []string{"--loudness", "-40.1"}, `{"loudness_lufs": -40.1}`},
		{"target above range", []string{"--loudness", "-4.9"}, `{"loudness_lufs": -4.9}`},
		{"ceiling below range", []string{"--loudness", "-23", "--true-peak", "-9.1"}, `{"loudness_lufs": -23, "true_peak_dbtp": -9.1}`},
		{"ceiling above range", []string{"--true-peak", "0.1", "--loudness", "-23"}, `{"true_peak_dbtp": 0.1, "loudness_lufs": -23}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := f.call(t, append([]string{"render", "program"}, tc.args...)...)
			assertProgramRejection(t, result, "INVALID_MASTER_PROFILE", "program")
			hosted := f.run(t, f.now, `report(project.program.master(`+tc.profile+`))`)
			assertProgramRejection(t, hosted, "INVALID_MASTER_PROFILE", "program")
			assertNoHostedReports(t, hosted)
			assertProgramRejection(t, f.call(t, "show", "program"), "RENDER_NOT_FOUND", "")
		})
	}
	for _, bounds := range []struct{ target, ceiling float64 }{{-40, -9}, {-5, 0}} {
		t.Run(fmt.Sprintf("target %g and ceiling %g", bounds.target, bounds.ceiling), func(t *testing.T) {
			result := f.call(t, "render", "program", "--loudness", fmt.Sprint(bounds.target), "--true-peak", fmt.Sprint(bounds.ceiling))
			rendered := readLoudnessRender(t, f, result)
			readLoudnessTargetSettings(t, result, "manifest", bounds.target, bounds.ceiling)
			assertTargetLoudness(t, rendered.Manifest, bounds.target, bounds.ceiling)
		})
	}
}

func Test_CUE_243_TargetReopensInProcessAndScriptAndSurvivesPublication(t *testing.T) {
	f := newLoudnessTargetProgram(t)
	call := func(args ...string) commandResult { return f.call(t, args...) }
	approveTarget(t, f.current, call, "voice:dispatcher")
	for _, scene := range f.scenes {
		for _, target := range []string{"script:" + scene.id, scene.take.Ref, scene.take.Scene} {
			approveTarget(t, f.current, call, target)
		}
	}

	args := []string{"render", "program", "--loudness", "-16"}
	result := call(args...)
	first := readMasteredProgram(t, f, result)
	settings := readLoudnessTargetSettings(t, result, "manifest", -16, -1)
	wav := f.exportArtifact(t, first.programArtifact)
	reopened := readMasteredProgram(t, f, reopenRenderCache(t, f, args...))
	if reopened.Digest != first.Digest || !bytes.Equal(wav, f.exportArtifact(t, reopened.programArtifact)) {
		t.Error("the same target in a fresh process produced different master bytes")
	}

	const start, end = 950 * programFramesPerMS, 1070 * programFramesPerMS
	preview := f.run(t, f.now, fmt.Sprintf(`
master = project.program.master({"loudness_lufs": -16, "true_peak_dbtp": -1})
report(master)
listen(master.clip_frames(%d, %d), label="Peak in the mastered program")
`, start, end))
	receipt := f.readRun(t, preview, "Peak in the mastered program")
	reports := workingPreviewReports(t, preview, 1)
	var hosted programManifest
	requireOK(t, json.Unmarshal(reports[0], &hosted))
	if hosted.Digest != first.Digest || hosted.Frames != first.Manifest.Frames {
		t.Errorf("the script produced a different master: %s", reports[0])
	}
	_, _, pcm := readListenWAV(t, wav)
	assertListenStereo(t, f.export(t, receipt.Audio[0].Handle), pcm[2*start:2*end])

	publication := call("publish", reopened.Ref)
	firstDelivery := readDelivery(t, f, publication)
	if published := readLoudnessTargetSettings(t, publication, "settings", -16, -1); !reflect.DeepEqual(published, settings) {
		t.Errorf("published settings differ from the rendered mastering settings: %s", publication.body)
	}
	if again := publishDelivery(t, f, first.Ref); again.Ref != firstDelivery.Ref {
		t.Errorf("publishing the same target again created %s instead of %s", again.Ref, firstDelivery.Ref)
	}
	assertLedgerSuccess(t, call("cache", "--clear"), f.current)
	audit := reopenRenderCache(t, f, "check", "program", "--audit", "--cold")
	assertLedgerSuccess(t, audit, f.current)
	assertAuditMaster(t, readDeliveryAudit(t, f.current, audit), first, firstDelivery, true)

	changed := readMasteredProgram(t, f, call("render", "program", "--loudness", "-21"))
	publication = call("publish", changed.Ref)
	secondDelivery := readDelivery(t, f, publication)
	readLoudnessTargetSettings(t, publication, "settings", -21, -1)
	if secondDelivery.Ref == firstDelivery.Ref {
		t.Error("a different loudness target reused the first delivery identity")
	}
	assertDeliveryHistory(t, f, firstDelivery.Ref, secondDelivery.Ref)
	prior := reopenRenderCache(t, f, "show", firstDelivery.Ref)
	assertLedgerSuccess(t, prior, f.current)
	readLoudnessTargetSettings(t, prior, "settings", -16, -1)
}

func newLoudnessTargetProgram(t *testing.T) programFixture {
	t.Helper()
	first := loudnessTone(2000, 1000, 0.068)
	second := loudnessTone(2000, 1000, 0.103)
	// At 12 kHz and 45 degrees, the waveform peaks between PCM frames.
	for i := range 480 {
		envelope := float64(min(i, 479-i, 48)) / 48
		phase := math.Pi/2*float64(i%4) + math.Pi/4
		sample := 16384 * envelope * math.Sin(phase)
		frame := 48000 + i
		first[2*frame], first[2*frame+1] = int16(math.Round(-sample/2)), int16(math.Round(sample))
	}
	return newLoudnessProgram(t, first, second)
}

func readLoudnessTargetSettings(t *testing.T, result commandResult, field string, target, ceiling float64) loudnessTargetSettings {
	t.Helper()
	settings := editorialField[loudnessTargetSettings](t, result.body, field)
	if settings.Target == nil || *settings.Target != target || settings.Ceiling == nil || *settings.Ceiling != ceiling ||
		settings.Gain == nil || settings.MaxReduction == nil || *settings.MaxReduction < 0 || *settings.MaxReduction > 6 {
		t.Fatalf("expected %s to record %g LUFS, %g dBTP, the applied gain and 0–6 dB of reduction, got %s", field, target, ceiling, result.body)
	}
	return settings
}

func assertTargetLoudness(t *testing.T, manifest loudnessManifest, target, ceiling float64) {
	t.Helper()
	integrated := manifest.Loudness["integrated_lufs"]
	peak := manifest.Loudness["true_peak_dbtp"]
	if integrated == nil || math.Abs(*integrated-target) > 0.5+1e-9 || peak == nil || *peak > ceiling {
		measured, err := json.Marshal(manifest.Loudness)
		requireOK(t, err)
		t.Errorf("expected loudness within 0.5 LU of %g LUFS at or below %g dBTP, got %s", target, ceiling, measured)
	}
}

func loudnessTargetErrorMessage(t *testing.T, result commandResult) string {
	t.Helper()
	var diagnostic struct{ Error struct{ Message string } }
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	return diagnostic.Error.Message
}
