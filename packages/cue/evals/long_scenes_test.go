package evals_test

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

const (
	threeMinuteSceneMS = 180_000
	fiveMinuteSceneMS  = 300_000
)

// The cases share a production, but each uses its own scene or draft and can
// exercise its commands even when an earlier subtest fails.
func Test_CUE_228_LongScenes(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	f := &stagePerformanceFixture{immutableClipFixture: immutableClipFixture{
		playbackFixture: newClipPlayback(t), root: root, current: current,
	}}
	seed := newLongLayeredScene(t, f, source, "01", threeMinuteSceneMS)
	t.Run("Test_CUE_231_ScratchLimitCountsRetainedAudio", func(t *testing.T) {
		checkLongMixScratch(t, f, seed)
	})
	t.Run("Test_CUE_229_ScriptCommitsThreeMinuteLayeredMix", func(t *testing.T) {
		commitLongLayeredScene(t, f, seed)
		master := readLongMaster(t, f, seed)
		// A fresh invocation renders the very same draft, independently of the commit.
		stems := readLongStems(t, f, seed)
		if master.Digest != stems.Stems["master"].Digest {
			t.Errorf("committed master digest = %s, explicit draft master stem = %s", master.Digest, stems.Stems["master"].Digest)
		}
	})
	retireLongScene(t, f, seed.id)

	long := newLongLayeredScene(t, f, source, "long", fiveMinuteSceneMS)
	t.Run("Test_CUE_228_FiveMinuteLayeredCommands", func(t *testing.T) {
		checkFiveMinuteCommands(t, f, long)
	})
	retireLongScene(t, f, long.id)

	t.Run("Test_CUE_230_DistantIntegratedPlacements", func(t *testing.T) {
		f.commit(t, "switch-to-integrated", strategySelectionScript("integrated-scene@1"))
		checkDistantPlacements(t, f, source)
	})
}

type longLayeredScene struct {
	id         string
	durationMS int
	take       recordingView
	draft      layeredDraft
}

func newLongLayeredScene(t *testing.T, f *stagePerformanceFixture, source, id string, durationMS int) longLayeredScene {
	t.Helper()
	doc := readyScene(source)
	doc.Cues = []sceneCue{layeredSoundCue("first", "sfx"), doc.Cues[1], layeredSoundCue("room", "ambience"), layeredSoundCue("last", "sfx")}
	f.current = writeBookScene(t, f.current, id, doc)
	const rate = 24000
	// One second of activity and one second of quiet give the bed time to
	// duck and recover throughout the chapter.
	period := make([]int16, 2*rate)
	for i := range rate {
		period[i] = 3500
	}
	dialogue := writeRepeatedSceneWAV(t, rate, 1, period, durationMS/2000)
	var take recordingView
	f.current, take = importRecording(t, f.current, dialogue, id, "performance", id+"-reading")
	requireOK(t, os.Remove(dialogue))

	room := programWAV(t, slices.Repeat([]int16{1200, -800}, 2*reelRate))
	hit := programWAV(t, slices.Repeat([]int16{6000, -2500}, reelRate))
	draft := layeredDraft{Version: 1, DialogueSHA256: take.Digest, Gaps: []layeredGap{}, Layers: map[string]layeredLayer{}}
	duck := -12.0
	for _, input := range []struct {
		job, path string
		layer     layeredLayer
	}{
		{"first", hit, layeredLayer{Anchor: "start", OffsetMS: 250}},
		{"room", room, layeredLayer{Anchor: "start", Until: &layeredEnd{Anchor: "finish"}, CrossfadeMS: 20, DuckDB: &duck}},
		{"last", hit, layeredLayer{Anchor: "finish", OffsetMS: -1250}},
	} {
		var sound recordingView
		f.current, sound = importRecording(t, f.current, input.path, id, input.job, id+"-"+input.job)
		input.layer.AudioSHA256 = sound.Digest
		draft.Layers[input.job] = input.layer
	}
	return longLayeredScene{id, durationMS, take, draft}
}

// Stream repetitions from a small PCM16 WAV so the fixture itself never holds
// a scene-sized sample slice.
func writeRepeatedSceneWAV(t *testing.T, rate, channels int, period []int16, repeats int) string {
	t.Helper()
	const headerBytes = 44
	wav := pcm16WAV(uint32(rate), uint16(channels), period)
	pcm := wav[headerBytes:]
	dataBytes := uint32(len(pcm) * repeats)
	binary.LittleEndian.PutUint32(wav[4:8], dataBytes+headerBytes-8)
	binary.LittleEndian.PutUint32(wav[40:44], dataBytes)
	path := filepath.Join(t.TempDir(), "repeated signal.wav")
	file, err := os.Create(path)
	requireOK(t, err)
	t.Cleanup(func() { _ = file.Close() })
	_, err = file.Write(wav[:headerBytes])
	requireOK(t, err)
	for range repeats {
		_, err = file.Write(pcm)
		requireOK(t, err)
	}
	requireOK(t, file.Close())
	return path
}

func (s longLayeredScene) script(t *testing.T) string {
	t.Helper()
	body, err := json.Marshal(s.draft)
	requireOK(t, err)
	return fmt.Sprintf("project.scene(%q).mix.set_layers(%s)\n", s.id, body)
}

func commitLongLayeredScene(t *testing.T, f *stagePerformanceFixture, s longLayeredScene) {
	t.Helper()
	f.commit(t, "set-layers-"+s.id, s.script(t))
}

func retireLongScene(t *testing.T, f *stagePerformanceFixture, id string) {
	t.Helper()
	f.current = assertSceneWrite(t, f.current, f.call(t, "retire", "scene:"+id, "--base", f.current.Revision,
		"--reason", "Keep the rehearsal separate from the next chapter."))
}

func checkFiveMinuteCommands(t *testing.T, f *stagePerformanceFixture, s longLayeredScene) {
	t.Helper()
	path := writeLayeredDraft(t, s.draft)
	t.Run("mix-check", func(t *testing.T) {
		result := f.call(t, "mix-check", s.id, path)
		assertLedgerSuccess(t, result, f.current)
		var report layeredReport
		requireOK(t, json.Unmarshal(result.body, &report))
		assertLongLayeredReport(t, report, s)
	})
	t.Run("render", func(t *testing.T) {
		result := f.call(t, "render", s.id, path)
		assertLedgerSuccess(t, result, f.current)
		var artifact stemReceipt
		requireOK(t, json.Unmarshal(result.body, &artifact))
		assertLongArtifact(t, artifact.stemArtifact)
		assertLongLayeredReport(t, artifact.Manifest.layeredReport, s)
	})
	t.Run("stems", func(t *testing.T) { readLongStems(t, f, s) })
	t.Run("active-mix", func(t *testing.T) {
		// Master and program read the active layered draft. set_layers is the
		// public operation that supplies that state.
		commitLongLayeredScene(t, f, s)
		master := readLongMaster(t, f, s)
		program := readLongProgram(t, f, s.id, s.durationMS, master.Digest)
		out := filepath.Join(t.TempDir(), "five-minute program.wav")
		assertLedgerSuccess(t, f.call(t, "export", program.Ref, out), f.current)
		probe := runRecordingCommand(t, "probe", out)
		if probe.status != 0 {
			t.Fatalf("probe of the exported program failed: %s", probe.body)
		}
		var media struct {
			programArtifact
			SampleRate int `json:"sample_rate"`
			Channels   int `json:"channels"`
			Frames     int `json:"frames"`
		}
		requireOK(t, json.Unmarshal(probe.body, &media))
		if media.Digest != program.Digest || media.SampleRate != reelRate || media.Channels != 2 || media.Frames != layeredFrame(s.durationMS) {
			t.Errorf("exported program WAV does not match its receipt: %s", probe.body)
		}
	})
}

func assertLongLayeredReport(t *testing.T, report layeredReport, s longLayeredScene) {
	t.Helper()
	assertMixSource(t, report.mixReport, s.take)
	if report.Clock != "chapter" || report.SampleRate != reelRate || report.Channels != 2 || report.Frames != layeredFrame(s.durationMS) {
		t.Errorf("expected a %d ms stereo chapter, got %q at %d Hz, %d channels and %d frames",
			s.durationMS, report.Clock, report.SampleRate, report.Channels, report.Frames)
	}
	if len(s.draft.Layers) == 0 {
		return
	}
	for _, want := range []struct {
		id         string
		start, end int
	}{{"first", 250, 1250}, {"room", 0, s.durationMS}, {"last", s.durationMS - 1250, s.durationMS - 250}} {
		layer := report.Layers[want.id]
		if layer.Digest != s.draft.Layers[want.id].AudioSHA256 || layer.StartFrame != layeredFrame(want.start) || layer.EndFrame != layeredFrame(want.end) {
			t.Errorf("%s layer = %+v, want selected input at [%d, %d) ms", want.id, layer, want.start, want.end)
		}
	}
	spans := report.ActiveSpeechSpans
	if len(spans) < 2 || spans[0].StartFrame != 0 || spans[len(spans)-1].StartFrame != layeredFrame(s.durationMS-2000) ||
		spans[len(spans)-1].EndFrame >= report.Frames {
		t.Error("expected activity for the ducking bed at both ends with a quiet tail")
	}
}

func assertLongArtifact(t *testing.T, artifact stemArtifact) {
	t.Helper()
	if artifact.Ref == "" || !programWAVDigest(artifact.Digest) {
		t.Fatalf("expected an exportable WAV and digest, got %+v", artifact)
	}
}

func readLongStems(t *testing.T, f *stagePerformanceFixture, s longLayeredScene) stemReceipt {
	t.Helper()
	result := f.call(t, "render", s.id, writeLayeredDraft(t, s.draft), "--stems")
	assertLedgerSuccess(t, result, f.current)
	var receipt stemReceipt
	requireOK(t, json.Unmarshal(result.body, &receipt))
	assertLongLayeredReport(t, receipt.Manifest.layeredReport, s)
	for _, name := range alignedStemNames {
		assertLongArtifact(t, receipt.Stems[name])
	}
	if receipt.stemArtifact != receipt.Stems["master"] {
		t.Error("render receipt does not identify its master stem")
	}
	if len(s.draft.Layers) != 0 && (receipt.Manifest.Peaks["effects"] != 6000.0/32768 ||
		receipt.Manifest.Peaks["ambience"] <= 0 || receipt.Manifest.Peaks["dialogue"] <= 0) {
		t.Errorf("expected audible dialogue, both effects, and the looped bed, got stem peaks %v", receipt.Manifest.Peaks)
	}
	return receipt
}

func readLongMaster(t *testing.T, f *stagePerformanceFixture, s longLayeredScene) stemReceipt {
	t.Helper()
	result := f.call(t, "master", s.id)
	assertLedgerSuccess(t, result, f.current)
	var receipt stemReceipt
	requireOK(t, json.Unmarshal(result.body, &receipt))
	assertLongArtifact(t, receipt.stemArtifact)
	assertLongLayeredReport(t, receipt.Manifest.layeredReport, s)
	return receipt
}

func readLongProgram(t *testing.T, f *stagePerformanceFixture, id string, durationMS int, digest string) programRender {
	t.Helper()
	result := f.call(t, "render", "program")
	assertLedgerSuccess(t, result, f.current)
	var receipt programRender
	requireOK(t, json.Unmarshal(result.body, &receipt))
	assertLongArtifact(t, stemArtifact(receipt.programArtifact))
	m := receipt.Manifest
	if m.Frames != layeredFrame(durationMS) || m.DurationMS != durationMS || m.SampleRate != reelRate || m.Channels != 2 ||
		len(m.Chapters) != 1 || m.Chapters[0].Scene != "scene:"+id || m.Chapters[0].StartFrame != 0 || m.Chapters[0].EndFrame != m.Frames ||
		m.Chapters[0].RenderedDigest != digest || m.Digest != digest || receipt.Digest != digest || receipt.ChapterArtifacts[id].Digest != digest {
		t.Errorf("one-chapter program should preserve the exact scene mix %s, got %s", digest, result.body)
	}
	return receipt
}

func checkLongMixScratch(t *testing.T, f *stagePerformanceFixture, s longLayeredScene) {
	t.Helper()
	t.Run("simultaneous-audio-exceeds-budget", func(t *testing.T) {
		limits := f.call(t, "api", "limits")
		if got := readHostedLimits(t, limits)["scratch_bytes"]; got != 128<<20 {
			t.Fatalf("default scratch_bytes = %d, want 128 MiB", got)
		}
		// The same valid draft used by CUE-229 is much larger than this
		// lowered limit. The draft and its report fit, the working audio doesn't.
		call, now := newHostedBoundary(t, map[string]int{"scratch_bytes": 1 << 20})
		before := snapshotTree(t, f.root)
		work := "report(\"" + discardedReport + "\")\n" + s.script(t)
		args := append([]string{"--project", f.root}, workingApplyArgs("scratch-refusal", stagedReason, "-")...)
		result, _ := call(t, now, work, args...)
		assertHostedLimit(t, result)
		assertWorkflowGuidance(t, result.body, `scratch_bytes`)
		assertNoHostedReports(t, result)
		var rejected struct {
			Receipt json.RawMessage
			Audio   []hostedAudition
		}
		requireOK(t, json.Unmarshal(result.body, &rejected))
		if len(rejected.Receipt) != 0 || len(rejected.Audio) != 0 {
			t.Errorf("failed mix published output: %s", result.body)
		}
		assertTree(t, f.root, before)
		assertLedgerSuccess(t, f.call(t, "status"), f.current)
	})
	t.Run("sequential-stems-fit", func(t *testing.T) {
		// Six aligned PCM outputs total more than 128 MiB even without any
		// layers. Finishing one stem must free its working space for the next.
		s.draft.Layers = map[string]layeredLayer{}
		stems := readLongStems(t, f, s)
		if stems.Stems["dialogue"].Digest != stems.Stems["master"].Digest {
			t.Error("dialogue-only master differs from the aligned dialogue stem")
		}
	})
}

func checkDistantPlacements(t *testing.T, f *stagePerformanceFixture, source string) {
	t.Helper()
	const id = "integrated"
	f.current = writeBookScene(t, f.current, id, readyScene(source))
	period := slices.Repeat([]int16{2000, -3000}, reelRate)
	path := writeRepeatedSceneWAV(t, reelRate, 2, period, threeMinuteSceneMS/1000)
	var take recordingView
	f.current, take = importRecording(t, f.current, path, id, "performance", "integrated-reading")
	requireOK(t, os.Remove(path))
	importPlacementSound(t, f, "bell", slices.Repeat([]int16{8000, 4000}, reelRate))

	for _, tc := range []struct {
		name string
		last int
	}{{"side-by-side", 3000}, {"opposite-ends", threeMinuteSceneMS - 2000}} {
		t.Run(tc.name, func(t *testing.T) {
			const first = 1000
			work := fmt.Sprintf(`scene = project.scene(%q)
%s
for p in scene.placements("bell"):
    p.remove()
scene.place(bell, id="first", at_ms=%d, anchor="timeline")
scene.place(bell, id="last", at_ms=%d, anchor="timeline")
scene.set_envelopes(%q, [{"start_ms": 500, "end_ms": 501, "mute": True}])
report(scene.mix.render())
`, id, placementSound, first, tc.last, take.Digest)
			result := f.apply(t, tc.name, work)
			readWorkingCommitAt(t, result, f.current, stagedReason, true, f.now.UnixMilli())
			f.current = result.projectIdentity
			var run auditionRun
			requireOK(t, json.Unmarshal(result.body, &run))
			if len(run.Reports) != 1 {
				t.Fatalf("script did not return the rendered mix: %s", result.body)
			}
			var mix struct {
				Digest string
				Frames int
			}
			requireOK(t, json.Unmarshal(run.Reports[0], &mix))
			if mix.Frames != layeredFrame(threeMinuteSceneMS) || !programWAVDigest(mix.Digest) {
				t.Fatalf("script returned an incomplete mix: %s", run.Reports[0])
			}
			active := readPlacementMixReview(t, f, id)
			if active.Digest != mix.Digest {
				t.Errorf("script rendered %s but committed %s", mix.Digest, active.Digest)
			}

			checked := f.call(t, "mix-check", id)
			assertLedgerSuccess(t, checked, f.current)
			var report mixReport
			requireOK(t, json.Unmarshal(checked.body, &report))
			assertMixSource(t, report, take)
			assertMixLevels(t, report, layeredFrame(threeMinuteSceneMS), 10000.0/32768, false)
			readLongProgram(t, f, id, threeMinuteSceneMS, mix.Digest)

			for _, window := range []struct {
				atMS        int
				left, right int16
			}{{first, 10000, 1000}, {tc.last, 10000, 1000}, {first + 1500, 2000, -3000}, {threeMinuteSceneMS - 1, 2000, -3000}} {
				out := filepath.Join(t.TempDir(), "mix window.wav")
				assertLedgerSuccess(t, f.call(t, "listen", active.Ref, strconv.Itoa(window.atMS), strconv.Itoa(window.atMS+1), "--stereo", "--out", out), f.current)
				wav, err := os.ReadFile(out)
				requireOK(t, err)
				assertListenStereo(t, wav, slices.Repeat([]int16{window.left, window.right}, layeredFrame(1)))
			}
		})
	}
}
