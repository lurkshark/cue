package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

type incrementalSpan struct {
	Scene string `json:"scene"`
	Start int    `json:"start_frame"`
	End   int    `json:"end_frame"`
}

type incrementalCache struct {
	Reused     []incrementalSpan `json:"reused_ranges"`
	Recomputed []incrementalSpan `json:"recomputed_ranges"`
}

func Test_CUE_156_ChapterRangesFollowLevelProcessingAndTimingChanges(t *testing.T) {
	f := newIncrementalProgram(t, "integrated-scene@1", 1400, 18000, 1600)
	middle := f.scenes[1]
	middleRef := "scene:" + middle.id
	bell := programWAV(t, incrementalSignal(360, 7))
	f.current = assertSceneWrite(t, f.current, f.call(t, "sound", "bell", bell))
	const setup = `
scene = project.scene("02")
bell = project.sound("bell").audio
scene.place(bell, id="near", at_ms=3000, anchor="timeline")
scene.place(bell, id="far", at_ms=10000, anchor="timeline", fade_in_ms=12, fade_out_ms=21,
            acoustics={"reflections": [{"delay_ms": 240, "gain_db": -9, "pan": -0.2}]})
`
	f.commit(t, "recurring-bell", setup+incrementalEnvelope(middle.dryDigest,
		`[{"start_ms": 6000, "end_ms": 6300, "gain_db": -4, "fade_in_ms": 30, "fade_out_ms": 60}]`))
	baseline := f.check(t)
	frame := func(ms int) int { return ms * programFramesPerMS }
	check := func(expectLocalReuse bool, want ...incrementalSpan) programManifest {
		t.Helper()
		result := reopenRenderCache(t, f.programFixture, "program", "--check")
		got := readCachedProgramCheck(t, f.programFixture, result)
		if control := readCachedProgramCheck(t, f.programFixture, bypassRenderCache(t, f.programFixture, "program", "--check")); !reflect.DeepEqual(control, got) {
			t.Error("incremental check disagrees with the bypass manifest")
		}
		stats := readRenderCacheStats(t, result)
		if *stats.DryHits < 2 {
			t.Errorf("unrelated dry chapters were not reused: %s", result.body)
		}
		work, present := readIncrementalCache(t, result)
		if !present {
			return got
		}
		changed := got.Chapters[1]
		extent := changed.EndFrame - changed.StartFrame
		for _, spans := range [][]incrementalSpan{work.Reused, work.Recomputed} {
			for _, span := range spans {
				if span.Start < 0 || span.End <= span.Start || (span.Scene == middleRef && span.End > extent) {
					t.Errorf("invalid render span %+v in %s", span, result.body)
				}
			}
		}
		for _, dirty := range want {
			if count := incrementalCoverage(work.Recomputed, dirty); count != dirty.End-dirty.Start {
				t.Errorf("recomputed ranges cover %d of %d affected frames in %+v", count, dirty.End-dirty.Start, dirty)
			}
			if count := incrementalCoverage(work.Reused, dirty); count != 0 {
				t.Errorf("reported reuse of %d affected frames in %+v", count, dirty)
			}
		}
		if expectLocalReuse {
			if count := incrementalCoverage(work.Reused, incrementalSpan{middleRef, 0, extent}); count <= extent/2 {
				t.Errorf("reused %d of %d frames in the changed chapter", count, extent)
			}
		}
		return got
	}

	f.commit(t, "lower-bell", `project.scene("02").placement("far").set_gain(-8)`)
	quiet := check(true, incrementalSpan{middleRef, frame(10000), frame(10600)})
	if quiet.Digest == baseline.Digest || quiet.Chapters[1].RenderedDigest == baseline.Chapters[1].RenderedDigest ||
		quiet.Chapters[1].DryDigest != baseline.Chapters[1].DryDigest ||
		quiet.Chapters[0] != baseline.Chapters[0] || quiet.Chapters[2] != baseline.Chapters[2] {
		t.Fatalf("lowering one bell should only change the middle chapter mix: %+v", quiet.Chapters)
	}

	f.commit(t, "change-envelope-and-treatment", `
scene = project.scene("02")
scene.placement("far").remove()
scene.place(project.sound("bell").audio, id="far", at_ms=10000, anchor="timeline",
            fade_in_ms=27, fade_out_ms=36, gain_db=-8, pan=0.55,
            acoustics={"highpass_hz": 130, "lowpass_hz": 4100,
                       "reflections": [{"delay_ms": 310, "gain_db": -13, "pan": 0.6}]})
`+incrementalEnvelope(middle.dryDigest,
		`[{"start_ms": 6150, "end_ms": 6600, "gain_db": -9, "fade_in_ms": 95, "fade_out_ms": 40}]`))
	processed := check(false, incrementalSpan{middleRef, frame(6000), frame(6600)},
		incrementalSpan{middleRef, frame(10000), frame(10670)})
	warm := f.render(t, "render", "program")
	control, pcm := f.bypassControl(t)
	if !reflect.DeepEqual(warm.Manifest, processed) || !reflect.DeepEqual(warm.Manifest, control.Manifest) {
		t.Error("envelope and treatment changes rendered differently with and without the cache")
	}
	assertListenStereo(t, f.exportArtifact(t, warm.programArtifact), pcm)
	if processed.Chapters[1].RenderedDigest == quiet.Chapters[1].RenderedDigest {
		t.Error("the changed envelope and treatment produced the same chapter digest")
	}

	f.commit(t, "shorten-chapter", incrementalEnvelope(middle.dryDigest, "[]")+fmt.Sprintf(`
scene.set_edit(scene.edit.audio.clip_frames(%d, %d))
`, frame(25), middle.take.Frames))
	shorter := check(false, incrementalSpan{middleRef, 0, middle.take.Frames - frame(25)})
	if shorter.Chapters[1].EndFrame != processed.Chapters[1].EndFrame-frame(25) ||
		shorter.Chapters[2].StartFrame != processed.Chapters[2].StartFrame-frame(25) {
		t.Errorf("shortening the dry edit did not rebase the next chapter: %+v", shorter.Chapters)
	}
}

func Test_CUE_157_WarmCandidatesMatchBypassWithDuckingAndStereoTransitions(t *testing.T) {
	f := newIncrementalProgram(t, "layered-scene@1", 1300, 1500, 1200)
	middle := f.scenes[1]
	duck := -8.0
	f.current, f.layer = importRecording(t, f.current, programWAV(t, incrementalSignal(500, 5)), middle.id, "room", "room-reading", "--project", f.root)
	var setup strings.Builder
	for _, scene := range f.scenes {
		draft := layeredDraft{Version: 1, DialogueSHA256: scene.take.Digest, Gaps: []layeredGap{}, Layers: map[string]layeredLayer{}}
		if scene.id == middle.id {
			draft.Layers["room"] = layeredLayer{AudioSHA256: f.layer.Digest, Anchor: "start", DuckDB: &duck}
		}
		body, err := json.Marshal(draft)
		requireOK(t, err)
		fmt.Fprintf(&setup, "project.scene(%q).mix.set_layers(%s)\n", scene.id, body)
	}
	f.commit(t, "layered-program", setup.String())
	mix := f.call(t, "mix-check", middle.id)
	assertLedgerSuccess(t, mix, f.current)
	var layered layeredReport
	requireOK(t, json.Unmarshal(mix.body, &layered))
	if len(layered.ActiveSpeechSpans) == 0 || layered.Layers["room"].EndFrame <= layered.ActiveSpeechSpans[0].StartFrame {
		t.Fatal("the review fixture must contain speech that ducks the room")
	}
	bell := programWAV(t, incrementalSignal(250, 7))
	f.current = assertSceneWrite(t, f.current, f.call(t, "sound", "bell", bell))
	plain := f.check(t)
	for i, chapter := range plain.Chapters {
		f.scenes[i].dryDigest = chapter.DryDigest
	}
	const leadMS = 37
	stage := func(lead int, gain, pan float64, cutoff, delay int) string {
		return assemblyDraft + fmt.Sprintf(`
edit["dry_pins"] = %s
edit["gap_before_ms"] = {"01": %d}
edit["transitions"] = [{"from": "01", "to": "02", "overlap_ms": 160}]
edit["placements"] = [
    {"id": "bridge-bell", "sound_id": "bell", "at_ms": 1010, "gain_db": %v, "pan": %v,
     "fade_in_ms": 9, "fade_out_ms": 38,
     "acoustics": {"highpass_hz": 110, "lowpass_hz": %d,
                   "reflections": [{"delay_ms": %d, "gain_db": -11, "pan": 0.65, "lowpass_hz": 970}]}},
    {"id": "last-return", "sound_id": "bell", "chapter": "03", "offset_ms": 1140,
     "gain_db": -7, "acoustics": {"reflections": [{"delay_ms": 199, "gain_db": -13, "pan": -0.4}]}},
]
p.set_edit(edit)
`, assemblyPins(t, f.scenes...), lead, gain, pan, cutoff, delay)
	}
	f.commit(t, "place-transition-bells", stage(0, -3, 0.2, 6200, 185))
	active := f.check(t)
	before := f.selection(t)
	windows := [][2]int{{1120 + leadMS, 1550 + leadMS}, {active.DurationMS + leadMS - 130, active.DurationMS + leadMS}}
	staged := stage(leadMS, -9, -0.5, 1900, 215)
	audition := staged + incrementalCandidate(windows)
	cold := f.invoke(t, audition, map[string]string{"CUE_NO_CACHE": "1"}, "run", "-")
	coldClips := f.readRun(t, cold, "Program comparison", "Program comparison")
	coldWAVs := f.windowWAVs(t, coldClips)
	f.assertSelection(t, before)
	if work, present := readIncrementalCache(t, cold); present && len(work.Reused) != 0 {
		t.Error("the bypass candidate reported reused ranges")
	}
	first := f.invoke(t, audition, nil, "run", "-")
	firstClips := f.readRun(t, first, "Program comparison", "Program comparison")
	firstWAVs := f.windowWAVs(t, firstClips)
	f.assertSelection(t, before)
	warm := f.invoke(t, audition+"option.propose()\n", nil, "run", "--propose", "-")
	warmClips := f.readRun(t, warm, "Program comparison", "Program comparison")
	warmWAVs := f.windowWAVs(t, warmClips)
	option := readFrozenRun(t, warm, f.current, f.now, 1)[0]
	f.assertSelection(t, before)
	if got := f.check(t); !reflect.DeepEqual(got, active) {
		t.Fatal("auditioning and saving a proposal changed the active render")
	}
	f.assertSelection(t, before)

	// Compare the frozen candidate before and after reopening from recorded evidence.
	for i, wav := range warmWAVs {
		path := filepath.Join(t.TempDir(), "proposal.wav")
		assertLedgerSuccess(t, f.call(t, "listen", option.ID, "--part", fmt.Sprint(i+1), "--out", path), f.current)
		if !bytes.Equal(mustReadSavedFile(t, path), wav) {
			t.Errorf("saved proposal window %d differs from its private audition", i+1)
		}
	}

	f.commit(t, "move-gap-and-treat-bell", staged)
	postEdit := f.selection(t)
	result := reopenRenderCache(t, f.programFixture, "program", "--check")
	changed := readCachedProgramCheck(t, f.programFixture, result)
	assertRenderCacheStats(t, result, 0, len(f.scenes), true)
	for i, chapter := range changed.Chapters {
		previous := active.Chapters[i]
		if chapter.DryDigest != previous.DryDigest || chapter.RenderedDigest != previous.RenderedDigest ||
			chapter.StartFrame != previous.StartFrame+leadMS*programFramesPerMS ||
			chapter.EndFrame != previous.EndFrame+leadMS*programFramesPerMS {
			t.Errorf("changing the program gap and bell treatment changed chapter inputs or failed to shift chapter %d", i+1)
		}
	}
	if changed.Digest == active.Digest {
		t.Error("the changed gap and treatment should produce different program audio")
	}
	warmRender := f.render(t, "render", "program")
	control, pcm := f.bypassControl(t)
	if !reflect.DeepEqual(warmRender.Manifest, control.Manifest) || !reflect.DeepEqual(changed, control.Manifest) ||
		len(warmRender.ChapterArtifacts) != len(f.scenes) || len(control.ChapterArtifacts) != len(f.scenes) {
		t.Error("warm check and full render disagree with the bypass program manifest")
	}
	for _, scene := range f.scenes {
		want := control.ChapterArtifacts[scene.id].Digest
		if !programWAVDigest(want) || warmRender.ChapterArtifacts[scene.id].Digest != want {
			t.Errorf("the warm and bypass WAV digests differ for chapter %s", scene.id)
		}
	}
	assertListenStereo(t, f.exportArtifact(t, warmRender.programArtifact), pcm)
	assertIncrementalWindows(t, coldClips, coldWAVs, windows, pcm)
	assertIncrementalWindows(t, firstClips, firstWAVs, windows, pcm)
	assertIncrementalWindows(t, warmClips, warmWAVs, windows, pcm)
	f.assertSelection(t, postEdit)
	if work, present := readIncrementalCache(t, warm); present && len(work.Reused) == 0 {
		t.Error("the warm candidate did not report any reused ranges")
	}
}

func Test_CUE_158_LongColdAndWarmAuditionsStayWithinHostLimits(t *testing.T) {
	f := newIncrementalProgram(t, "integrated-scene@1", 31000, 31000, 31000, 31000, 31000, 31000)
	control, pcm := f.bypassControl(t)
	manifest := control.Manifest
	if manifest.DurationMS <= 180000 || manifest.Frames != 186000*programFramesPerMS+1 {
		t.Fatalf("expected an actual program longer than three minutes with a fractional final millisecond: %+v", manifest)
	}
	boundary := manifest.Chapters[len(manifest.Chapters)-1].StartFrame / programFramesPerMS
	windows := [][2]int{{boundary - 90, boundary + 110}, {manifest.DurationMS - 103, manifest.DurationMS}}
	script := incrementalCandidate(windows)
	const budget = 16 << 20
	if budget >= len(pcm)*2 {
		t.Fatal("scratch budget must be smaller than the complete PCM16 program")
	}
	audioLimit := (200 + 103) * programFramesPerMS
	env := map[string]string{"CUE_HOST_LIMITS": fmt.Sprintf(`{"scratch_bytes":%d,"audio_frames":%d}`, budget, audioLimit)}
	limits := f.invoke(t, "", env, "api", "limits")
	var documented struct {
		Limits struct {
			ScratchBytes int `json:"scratch_bytes"`
			AudioFrames  int `json:"audio_frames"`
		}
	}
	requireOK(t, json.Unmarshal(limits.body, &documented))
	if limits.status != 0 || documented.Limits.ScratchBytes != budget || documented.Limits.AudioFrames != audioLimit {
		t.Fatalf("api limits did not report the effective audio ceilings: %s", limits.body)
	}

	before := f.selection(t)
	beforeOptions := f.call(t, "proposals")
	for _, cold := range []bool{true, false} {
		t.Run(fmt.Sprintf("cold=%t", cold), func(t *testing.T) {
			t.Cleanup(func() { assertNoIncrementalTempFiles(t, f.tmp) })
			overrides := map[string]string{"CUE_HOST_LIMITS": env["CUE_HOST_LIMITS"]}
			if cold {
				overrides["CUE_NO_CACHE"] = "1"
			}
			result := f.invoke(t, script, overrides, "run", "-")
			clips := f.readRun(t, result, "Program comparison", "Program comparison")
			var usage struct {
				Peak int `json:"peak_retained_audio_bytes"`
			}
			requireOK(t, json.Unmarshal(result.body, &usage))
			if usage.Peak <= 0 || usage.Peak > budget {
				t.Errorf("peak retained audio bytes = %d, want a positive value within %d", usage.Peak, budget)
			}
			assertIncrementalWindows(t, clips, f.windowWAVs(t, clips), windows, pcm)
		})
		if cold {
			f.check(t) // Populate the replaceable cache before the warm run.
		}
	}

	for _, tc := range []struct {
		name, exhausted string
		scratch, audio  int
	}{
		{"scratch exhaustion", "scratch_bytes", 64, audioLimit},
		{"audition exhaustion after first window", "audio_frames", budget, 200 * programFramesPerMS},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolatedCache := t.TempDir()
			overrides := map[string]string{
				"XDG_CACHE_HOME":  isolatedCache,
				"CUE_HOST_LIMITS": fmt.Sprintf(`{"scratch_bytes":%d,"audio_frames":%d}`, tc.scratch, tc.audio),
			}
			result := f.invoke(t, script+"option.propose()\n", overrides, "run", "--propose", "-")
			assertProgramRejection(t, result, "LIMIT_EXCEEDED", "")
			assertNoHostedReports(t, result)
			var receipt struct {
				Audio      []hostedAudition
				Candidates []frozenSummary
				Error      struct{ Message string }
			}
			requireOK(t, json.Unmarshal(result.body, &receipt))
			if !strings.Contains(receipt.Error.Message, tc.exhausted) {
				t.Errorf("expected the %s ceiling to reject the run: %s", tc.exhausted, result.body)
			}
			if len(receipt.Audio) != 0 || len(receipt.Candidates) != 0 {
				t.Errorf("rejected run exposed partial auditions or proposals: %s", result.body)
			}
			assertNoIncrementalTempFiles(t, f.tmp)
			assertNoIncrementalTempFiles(t, isolatedCache)
		})
	}
	f.assertSelection(t, before)
	assertEquivalentWorkflowResults(t, beforeOptions, f.call(t, "proposals"))
}

type incrementalProgram struct {
	programFixture
	tmp string
}

func newIncrementalProgram(t *testing.T, strategy string, durationsMS ...int) incrementalProgram {
	t.Helper()
	root, current, source := sceneBookProject(t, strategy)
	f := incrementalProgram{
		programFixture: programFixture{immutableClipFixture: immutableClipFixture{root: root, current: current, playbackFixture: newClipPlayback(t)}},
		tmp:            t.TempDir(),
	}
	for i, ms := range durationsMS {
		id := fmt.Sprintf("%02d", i+1)
		doc := readyScene(source)
		doc.Title = "Chapter " + id
		doc.Cues = doc.Cues[1:]
		if strategy == "layered-scene@1" && i == 1 {
			doc.Cues = append(doc.Cues, layeredSoundCue("room", "ambience"))
		}
		f.current = writeBookScene(t, f.current, id, doc)
		pcm := incrementalSignal(ms, i+1)
		if strategy == "layered-scene@1" && i == 1 {
			clear(pcm[:2*40*programFramesPerMS])
			clear(pcm[2*195*programFramesPerMS : 2*900*programFramesPerMS])
		}
		if i == len(durationsMS)-1 {
			pcm = append(pcm, 1701, -2937)
		}
		path := programWAV(t, pcm)
		var take recordingView
		f.current, take = importRecording(t, f.current, path, id, "performance", id+"-reading", "--project", root)
		requireOK(t, os.Remove(path))
		f.scenes = append(f.scenes, programScene{id: id, take: take, dryDigest: take.Digest})
	}
	return f
}

func (f *incrementalProgram) commit(t *testing.T, key, script string) {
	t.Helper()
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	host.commit(t, key, script)
	f.current = host.current
}

func (f incrementalProgram) invoke(t *testing.T, script string, env map[string]string, args ...string) commandResult {
	t.Helper()
	original, set := os.LookupEnv("TMPDIR")
	requireOK(t, os.Setenv("TMPDIR", f.tmp))
	defer func() {
		if set {
			requireOK(t, os.Setenv("TMPDIR", original))
		} else {
			requireOK(t, os.Unsetenv("TMPDIR"))
		}
	}()
	var stdout, stderr bytes.Buffer
	status := cue.RunWith(append([]string{"--project", f.root}, args...), strings.NewReader(script), &stdout, &stderr, func(key string) string {
		if value, ok := env[key]; ok {
			return value
		}
		return playbackEnv(f.cache)(key)
	}, func() time.Time { return f.now }, recordingOfflineTransport{t})
	return decodePlaybackResult(t, status, stdout.Bytes(), stderr.Bytes())
}

func (f incrementalProgram) bypassControl(t *testing.T) (programRender, []int16) {
	t.Helper()
	result := bypassRenderCache(t, f.programFixture, "render", "program")
	assertLedgerSuccess(t, result, f.current)
	var render programRender
	requireOK(t, json.Unmarshal(result.body, &render))
	rate, channels, pcm := readListenWAV(t, f.exportArtifact(t, render.programArtifact))
	if rate != 48000 || channels != 2 || len(pcm) != 2*render.Manifest.Frames {
		t.Fatalf("control WAV does not match the manifest: %d Hz, %d channels, %d samples", rate, channels, len(pcm))
	}
	return render, pcm
}

func (f incrementalProgram) windowWAVs(t *testing.T, clips auditionRun) [][]byte {
	t.Helper()
	wavs := make([][]byte, len(clips.Audio))
	for i, clip := range clips.Audio {
		wavs[i] = f.export(t, clip.Handle)
	}
	return wavs
}

func assertIncrementalWindows(t *testing.T, clips auditionRun, wavs [][]byte, windows [][2]int, pcm []int16) {
	t.Helper()
	for i, bounds := range windows {
		start := bounds[0] * programFramesPerMS
		end := min(bounds[1]*programFramesPerMS, len(pcm)/2)
		clip := clips.Audio[i]
		if clip.StartFrame != start || clip.EndFrame != end {
			t.Errorf("window %d coordinates = [%d,%d), want [%d,%d) on the program clock", i+1, clip.StartFrame, clip.EndFrame, start, end)
		}
		assertListenStereo(t, wavs[i], pcm[2*start:2*end])
	}
}

func incrementalCandidate(windows [][2]int) string {
	var script strings.Builder
	script.WriteString("option = project.candidate(label=\"Program comparison\")\n")
	for _, window := range windows {
		fmt.Fprintf(&script, "option.listen(%d, %d)\n", window[0], window[1])
	}
	return script.String()
}

func incrementalSignal(ms, seed int) []int16 {
	pcm := make([]int16, 2*ms*programFramesPerMS)
	for frame := range len(pcm) / 2 {
		// Different periods and signed levels make channel swaps and shifted frames observable.
		pcm[2*frame] = int16((frame%(71+seed)-35)*17 + seed*230)
		pcm[2*frame+1] = int16((frame%(113+seed)-56)*11 - seed*320)
	}
	return pcm
}

func (f incrementalProgram) selection(t *testing.T) []commandResult {
	t.Helper()
	results := []commandResult{f.call(t, "history", "program"), f.call(t, "history")}
	for _, scene := range f.scenes {
		results = append(results, f.call(t, "takes", scene.id))
	}
	return results
}

func (f incrementalProgram) assertSelection(t *testing.T, before []commandResult) {
	t.Helper()
	after := f.selection(t)
	for i := range before {
		assertEquivalentWorkflowResults(t, before[i], after[i])
	}
}

func incrementalEnvelope(digest, intervals string) string {
	return fmt.Sprintf("\nscene = project.scene(\"02\")\nscene.set_envelopes(%q, %s)\n", digest, intervals)
}

func readIncrementalCache(t *testing.T, result commandResult) (incrementalCache, bool) {
	t.Helper()
	var receipt struct{ Cache json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	var work incrementalCache
	if len(receipt.Cache) != 0 {
		requireOK(t, json.Unmarshal(receipt.Cache, &work))
	}
	if work.Reused == nil || work.Recomputed == nil {
		t.Errorf("expected reused_ranges and recomputed_ranges in the cache receipt, got %s", receipt.Cache)
		return work, false
	}
	return work, true
}

func incrementalCoverage(spans []incrementalSpan, target incrementalSpan) int {
	spans = slices.Clone(spans)
	slices.SortFunc(spans, func(a, b incrementalSpan) int { return a.Start - b.Start })
	covered, cursor := 0, target.Start
	for _, span := range spans {
		if span.Scene == target.Scene {
			start, end := max(cursor, span.Start), min(target.End, span.End)
			if end > start {
				covered += end - start
				cursor = end
			}
		}
	}
	return covered
}

func assertNoIncrementalTempFiles(t *testing.T, root string) {
	t.Helper()
	requireOK(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			t.Errorf("temporary file survived the command: %s", path)
		}
		return err
	}))
}
