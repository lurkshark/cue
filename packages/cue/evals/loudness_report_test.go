package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/audio"
)

type loudnessManifest struct {
	Digest   string              `json:"digest"`
	Peak     *float64            `json:"peak"`
	Loudness map[string]*float64 `json:"loudness"`
	Chapters []struct {
		Scene      string              `json:"scene"`
		StartFrame int                 `json:"start_frame"`
		EndFrame   int                 `json:"end_frame"`
		Peak       *float64            `json:"peak"`
		Loudness   map[string]*float64 `json:"loudness"`
	} `json:"chapters"`
}

type loudnessRender struct {
	programArtifact
	Manifest         loudnessManifest           `json:"manifest"`
	ChapterArtifacts map[string]programArtifact `json:"chapter_artifacts"`
}

func Test_CUE_237_LoudnessMeasuresTheFinishedMasterAndChapterSlices(t *testing.T) {
	f := newLoudnessProgram(t,
		loudnessTone(3400, 1000, 0.045),
		loudnessTone(3400, 1000, 0.19),
		loudnessTone(3200, 1000, 0.00024),
	)
	tail := loudnessTone(450, 1000, 0.41)
	f.current = assertSceneWrite(t, f.current, f.call(t, "sound", "tail", programWAV(t, tail)))
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	const tailStartMS = 11000
	host.commit(t, "meter-assembly", assemblyDraft+fmt.Sprintf(`
edit["dry_pins"] = %s
edit["transitions"] = [{"from": "01", "to": "02", "overlap_ms": 500}]
edit["gap_before_ms"] = {"03": 700}
edit["placements"] = [{"id": "tail", "sound_id": "tail", "at_ms": %d}]
p.set_edit(edit)
`, assemblyPins(t, f.scenes...), tailStartMS))
	f.current = host.current

	checks := []struct {
		name   string
		result commandResult
	}{
		{"check program", f.call(t, "check", "program")},
		{"program --check", f.call(t, "program", "--check")},
	}
	plain := readLoudnessRender(t, f, f.call(t, "render", "program"))
	_, _, plainPCM := readListenWAV(t, f.exportArtifact(t, plain.programArtifact))
	tailStart := tailStartMS * programFramesPerMS
	if len(plainPCM) <= 2*tailStart || plain.Manifest.Chapters[0].EndFrame <= plain.Manifest.Chapters[1].StartFrame ||
		plain.Manifest.Chapters[2].EndFrame >= tailStart || !slices.Equal(plainPCM[2*tailStart:], tail) {
		t.Fatal("expected overlapping chapters and a program-only sound after the final chapter")
	}
	assertProgramLoudness(t, f, plain.Manifest, plainPCM)

	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			assertLedgerSuccess(t, check.result, f.current)
			var manifest loudnessManifest
			requireOK(t, json.Unmarshal(check.result.body, &manifest))
			assertProgramLoudness(t, f, manifest, plainPCM)
			if !reflect.DeepEqual(manifest, plain.Manifest) {
				t.Error("check and render disagree for the same program and default settings")
			}
		})
	}

	gained := readLoudnessRender(t, f, f.call(t, "render", "program", "--gain-db", "-4.5"))
	_, _, gainedPCM := readListenWAV(t, f.exportArtifact(t, gained.programArtifact))
	assertScaledProgram(t, plainPCM, gainedPCM, math.Pow(10, -4.5/20))
	assertProgramLoudness(t, f, gained.Manifest, gainedPCM)
}

func Test_CUE_238_WarmAndBypassedRendersReportTheSameLoudnessAfterGainChanges(t *testing.T) {
	f := newLoudnessProgram(t, loudnessTone(3300, 1000, 0.08), loudnessTone(3700, 2000, 0.23))
	seed := reopenRenderCache(t, f, "render", "program", "--gain-db", "3")
	assertLedgerSuccess(t, seed, f.current)
	assertRenderCacheStats(t, seed, len(f.scenes), 0, false)

	args := []string{"render", "program", "--gain-db", "-7.25"}
	warmResult := reopenRenderCache(t, f, args...)
	assertRenderCacheStats(t, warmResult, 0, len(f.scenes), true)
	bypassResult := bypassRenderCache(t, f, args...)
	assertRenderCacheStats(t, bypassResult, len(f.scenes), 0, false)
	warm := readLoudnessRender(t, f, warmResult)
	bypass := readLoudnessRender(t, f, bypassResult)
	_, _, pcm := readListenWAV(t, f.exportArtifact(t, bypass.programArtifact))
	assertProgramLoudness(t, f, bypass.Manifest, pcm)
	if !reflect.DeepEqual(warm.Manifest, bypass.Manifest) {
		t.Errorf("warm and bypassed loudness reports disagree\nwarm: %s\nbypass: %s", warmResult.body, bypassResult.body)
	}
}

func Test_CUE_239_IntersamplePeaksAndUnavailableMetricsAreAdvisory(t *testing.T) {
	// At 12 kHz and 45 degrees, every sample is below the -1 dBFS
	// ceiling even though the reconstructed peaks exceed full scale.
	pcm := loudnessTone(200, 12000, 1.19)
	f := newLoudnessProgram(t, pcm)
	call := func(args ...string) commandResult { return f.call(t, args...) }
	for _, target := range []string{"voice:dispatcher", "script:01", f.scenes[0].take.Ref, "scene:01"} {
		approveTarget(t, f.current, call, target)
	}

	checked := call("program", "--check")
	assertLedgerSuccess(t, checked, f.current)
	var checkManifest loudnessManifest
	requireOK(t, json.Unmarshal(checked.body, &checkManifest))
	assertProgramLoudness(t, f, checkManifest, pcm)

	rendered := readLoudnessRender(t, f, call("render", "program", "--peak-limit", "-1"))
	assertProgramLoudness(t, f, rendered.Manifest, pcm)
	if peak := rendered.Manifest.Loudness["true_peak_dbtp"]; peak != nil && *peak <= 0 {
		t.Errorf("expected an advisory true peak above 0 dBTP, got %.1f", *peak)
	}
	if rendered.Digest != f.scenes[0].take.Digest || checkManifest.Digest != rendered.Digest {
		t.Error("check and render must preserve the original WAV digest at unity gain")
	}
	assertListenStereo(t, f.exportArtifact(t, rendered.programArtifact), pcm)
	assertListenStereo(t, f.exportArtifact(t, rendered.ChapterArtifacts["01"]), pcm)

	delivery := publishDelivery(t, f, rendered.Ref)
	assertDeliveryMatchesRender(t, f, delivery, 0, -1)
	if delivery.Digest != rendered.Digest {
		t.Errorf("published digest %s differs from the rendered digest %s", delivery.Digest, rendered.Digest)
	}
}

func newLoudnessProgram(t *testing.T, chapters ...[]int16) programFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	f := programFixture{immutableClipFixture: immutableClipFixture{root: root, current: current, playbackFixture: newClipPlayback(t)}}
	for i, pcm := range chapters {
		id := fmt.Sprintf("%02d", i+1)
		doc := readyScene(source)
		doc.Cues = doc.Cues[1:]
		f.current = writeBookScene(t, f.current, id, doc)
		var take recordingView
		f.current, take = importRecording(t, f.current, programWAV(t, pcm), id, "performance", id+"-reading")
		f.scenes = append(f.scenes, programScene{id: id, take: take, dryDigest: take.Digest})
	}
	return f
}

func loudnessTone(durationMS, frequency int, amplitude float64) []int16 {
	frames := durationMS * programFramesPerMS
	const rate = 48000
	const fade = 10 * programFramesPerMS
	pcm := make([]int16, 2*frames)
	for i := range frames {
		envelope := float64(min(i, frames-1-i, fade)) / fade
		phase := 2*math.Pi*float64(i*frequency%rate)/rate + math.Pi/4
		sample := 32768 * amplitude * envelope * math.Sin(phase)
		pcm[2*i], pcm[2*i+1] = int16(math.Round(-sample/2)), int16(math.Round(sample))
	}
	return pcm
}

func readLoudnessRender(t *testing.T, f programFixture, result commandResult) loudnessRender {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	var rendered loudnessRender
	requireOK(t, json.Unmarshal(result.body, &rendered))
	if rendered.Ref == "" || rendered.Digest == "" || rendered.Digest != rendered.Manifest.Digest {
		t.Fatalf("expected an exportable render matching its manifest digest, got %s", result.body)
	}
	if len(rendered.Manifest.Chapters) != len(f.scenes) {
		t.Fatalf("render has %d chapters, want %d", len(rendered.Manifest.Chapters), len(f.scenes))
	}
	return rendered
}

func assertProgramLoudness(t *testing.T, f programFixture, manifest loudnessManifest, pcm []int16) {
	t.Helper()
	if manifest.Peak == nil {
		t.Error("master sample peak is missing")
	}
	assertLoudnessReport(t, "master", manifest.Loudness, pcm)
	if len(manifest.Chapters) != len(f.scenes) {
		t.Fatalf("manifest has %d chapters, want %d", len(manifest.Chapters), len(f.scenes))
	}
	for i, chapter := range manifest.Chapters {
		if chapter.Scene != f.scenes[i].take.Scene || chapter.StartFrame < 0 || chapter.EndFrame <= chapter.StartFrame || chapter.EndFrame > len(pcm)/2 {
			t.Fatalf("invalid chapter identity or frame bounds: %+v", chapter)
		}
		if chapter.Peak == nil {
			t.Errorf("%s sample peak is missing", chapter.Scene)
		}
		assertLoudnessReport(t, chapter.Scene, chapter.Loudness, pcm[2*chapter.StartFrame:2*chapter.EndFrame])
	}
}

func assertLoudnessReport(t *testing.T, subject string, got map[string]*float64, pcm []int16) {
	t.Helper()
	if got == nil {
		t.Errorf("%s is missing its loudness object", subject)
		return
	}
	want := measureProgramPCM(pcm)
	for _, metric := range []struct {
		key   string
		value *float64
	}{
		{"integrated_lufs", want.IntegratedLUFS},
		{"max_momentary_lufs", want.MaxMomentaryLUFS},
		{"max_short_term_lufs", want.MaxShortTermLUFS},
		{"range_lu", want.RangeLU},
		{"true_peak_dbtp", want.TruePeakDBTP},
	} {
		value, present := got[metric.key]
		switch {
		case !present:
			t.Errorf("%s loudness is missing %s", subject, metric.key)
		case metric.value == nil:
			if value != nil {
				t.Errorf("%s %s = %v, want null", subject, metric.key, *value)
			}
		default:
			rounded := math.Round(*metric.value*10) / 10
			if value == nil {
				t.Errorf("%s %s is null, want %.1f", subject, metric.key, rounded)
			} else if *value != rounded {
				t.Errorf("%s %s = %v, want %.1f from the PCM", subject, metric.key, *value, rounded)
			}
		}
	}
}

func measureProgramPCM(pcm []int16) audio.LoudnessResult {
	var meter audio.LoudnessMeter
	var block [1024][2]float64
	for len(pcm) != 0 {
		frames := min(len(pcm)/2, len(block))
		for i := range frames {
			block[i] = [2]float64{float64(pcm[2*i]) / 32768, float64(pcm[2*i+1]) / 32768}
		}
		meter.Add(block[:frames])
		pcm = pcm[2*frames:]
	}
	return meter.Result()
}
