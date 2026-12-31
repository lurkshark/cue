package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func Test_CUE_364_ScriptRuntimeUsesPricedPerformanceDuration(t *testing.T) {
	f := newScriptForecast(t, forecastIntegrated)
	ready := f.directed
	ready.Draft = false
	f.current = writeBookScene(t, f.current, "01", ready, "--base", f.current.Revision)

	longerDraft := f.directed
	longerDraft.Cues = slices.Clone(longerDraft.Cues)
	lateBell := 6002
	longerDraft.Cues[2].StartMS = &lateBell
	f.current = writeBookScene(t, f.current, forecastSecond, longerDraft, "--base", f.current.Revision)

	// The first performance has five spoken words after pronunciation, two
	// turns, a 202 ms pause, and a 101 ms bell. The draft's late bell sets its end.
	before := estimateScriptRuntime(t, f.root, f.current)
	take, _ := importReuseTake(t, &f.current, "01", "performance", "short-reading", 4800)
	after := estimateScriptRuntime(t, f.root, f.current)

	for _, tc := range []struct {
		name               string
		result             commandResult
		recorded           *int
		current            int
		estimatedScenes    int
		recordedSceneCount int
	}{
		{"as written", before, nil, 10906, 2, 0},
		{"after recording", after, runtimeMS(take.DurationMS), take.DurationMS + 6103, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prices := scriptRuntimePrices(t, tc.result)
			assertForecastSceneOrder(t, prices)
			assertForecastJobs(t, prices.Scenes[0], 12008, durationForecastJob("performance", 4803, 12008, 18012))
			assertForecastJobs(t, prices.Scenes[1], 15258, durationForecastJob("performance", 6103, 15258, 22887))
			assertRuntimeTotals(t, tc.result, runtimeTotals{
				estimated: runtimeMS(10906), current: runtimeMS(tc.current),
				recordedScenes: tc.recordedSceneCount, estimatedScenes: tc.estimatedScenes, draftScenes: 1,
			})
			assertSceneRuntime(t, tc.result, "scene:01", runtimeMS(4803), tc.recorded)
			assertSceneRuntime(t, tc.result, "scene:"+forecastSecond, runtimeMS(6103), nil)
		})
	}
}

func Test_CUE_365_CurrentRuntimePrefersCommittedMixThenEditThenSelectedTake(t *testing.T) {
	f := newScriptForecast(t, forecastIntegrated)
	f.current = writeBookScene(t, f.current, forecastSecond, f.directed, "--base", f.current.Revision)
	f.directed.Draft = false
	f.current = writeBookScene(t, f.current, "01", f.directed, "--base", f.current.Revision)

	// Odd frame counts test millisecond rounding. The selected take's native
	// sample rate differs from the committed edit and mix sample rate.
	rawPath := filepath.Join(t.TempDir(), "raw.wav")
	requireOK(t, os.WriteFile(rawPath, pcm16WAV(24000, 1, slices.Repeat([]int16{6500}, 24001)), 0o600))
	current, take := importRecording(t, f.current, rawPath, "01", "performance", "chosen")
	f.current = current
	if take.SampleRate != 24000 || take.DurationMS != 1001 {
		t.Fatalf("fixture needs a 1001 ms take on a 24 kHz clock, got %+v", take)
	}
	f.current, _ = importRecording(t, f.current, programWAV(t, slices.Repeat([]int16{3000, 9000}, 1550*48)),
		"01", "performance", "long-alternate")
	assertRecordingCheck(t, f.current, "01", currentRecording("performance", take))
	raw := estimateScriptRuntime(t, f.root, f.current)

	host := stagePerformanceFixture{immutableClipFixture: immutableClipFixture{root: f.root, current: f.current, playbackFixture: newClipPlayback(t)}}
	const editFrames = 900*48 + 1
	host.commit(t, "runtime-edit", stagedScene+fmt.Sprintf("scene.set_edit(scene.take(\"performance\").audio.clip_frames(0, %d))", editFrames))
	edit := readMixArtifact(t, host.immutableClipFixture, host.call(t, "master", "01"), "master")
	if edit.Manifest.Frames != editFrames {
		t.Fatalf("fixture edit has %d frames, want %d", edit.Manifest.Frames, editFrames)
	}
	edited := estimateScriptRuntime(t, f.root, host.current)

	coda := programWAV(t, slices.Repeat([]int16{3000, 2000}, 21*48+1))
	host.current = assertSceneWrite(t, host.current, host.call(t, "sound", "runtime-coda", coda))
	host.commit(t, "runtime-mix", stagedScene+`scene.place(project.sound("runtime-coda").audio, id="coda", at_ms=1200, anchor="timeline")`)
	const mixFrames = (1200+21)*48 + 1
	mix := readPlacementMixReview(t, &host, "01")
	if mix.TotalFrames != mixFrames {
		t.Fatalf("fixture mix has %d frames, want %d", mix.TotalFrames, mixFrames)
	}
	preview := writeMixDraft(t, mixDraft{AudioSHA256: take.Digest, TailMS: 500,
		Cuts: []mixCut{{Name: "preview", GainDB: -6}}})
	uncommitted := readMixArtifact(t, host.immutableClipFixture, host.call(t, "render", "01", preview), "preview")
	if uncommitted.Manifest.Frames == mixFrames {
		t.Fatal("preview must have a different duration from the committed mix")
	}
	mixed := estimateScriptRuntime(t, f.root, host.current)

	for _, tc := range []struct {
		name string
		got  commandResult
		ms   int
	}{
		{"selected take", raw, 1001},
		{"committed edit", edited, 901},
		{"committed mix despite newer preview", mixed, 1222},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertRuntimeTotals(t, tc.got, runtimeTotals{
				estimated: runtimeMS(9606), current: runtimeMS(4803 + tc.ms),
				recordedScenes: 1, estimatedScenes: 1, draftScenes: 1,
			})
			assertSceneRuntime(t, tc.got, "scene:01", runtimeMS(4803), runtimeMS(tc.ms))
			assertSceneRuntime(t, tc.got, "scene:"+forecastSecond, runtimeMS(4803), nil)
		})
	}
}

func Test_CUE_366_MissingDirectionWithholdsIncompleteRuntimeTotals(t *testing.T) {
	f := newScriptForecast(t, forecastIntegrated)
	before := estimateScriptRuntime(t, f.root, f.current)
	f.current = writeBookScene(t, f.current, forecastSecond, f.directed, "--base", f.current.Revision)
	after := estimateScriptRuntime(t, f.root, f.current)

	t.Run("missing direction", func(t *testing.T) {
		assertRuntimeTotals(t, before, runtimeTotals{estimatedScenes: 1, draftScenes: 2, unknownScenes: 1})
		assertSceneRuntime(t, before, "scene:01", runtimeMS(4803), nil)
		assertSceneRuntime(t, before, "scene:"+forecastSecond, nil, nil)
	})
	t.Run("completed direction", func(t *testing.T) {
		assertRuntimeTotals(t, after, runtimeTotals{
			estimated: runtimeMS(9606), current: runtimeMS(9606), estimatedScenes: 2, draftScenes: 2,
		})
		assertSceneRuntime(t, after, "scene:"+forecastSecond, runtimeMS(4803), nil)
	})
}

func Test_CUE_366_TextPricedSceneNeedsCommittedMixForCurrentRuntime(t *testing.T) {
	root, current, source := sceneBookProject(t, forecastLayered)
	doc := readyScene(source)
	doc.Cues = doc.Cues[1:]
	current = writeBookScene(t, current, "01", doc)
	path := programWAV(t, slices.Repeat([]int16{4200, 3100}, 400*48+1))
	current, take := importRecording(t, current, path, "01", "performance", "dialogue")
	assertRecordingCheck(t, current, "01", currentRecording("performance", take))

	draft := layeredDraft{Version: 1, DialogueSHA256: take.Digest, LeadInMS: 17, TailMS: 9,
		Gaps: []layeredGap{}, Layers: map[string]layeredLayer{}}
	host := stagePerformanceFixture{immutableClipFixture: immutableClipFixture{root: root, current: current, playbackFixture: newClipPlayback(t)}}
	preview := readMixArtifact(t, host.immutableClipFixture, host.call(t, "render", "01", writeLayeredDraft(t, draft)), "preview")
	const mixFrames = 426*48 + 1
	if preview.Manifest.Frames != mixFrames {
		t.Fatalf("fixture layered preview has %d frames, want %d", preview.Manifest.Frames, mixFrames)
	}
	uncommitted := estimateScriptRuntime(t, root, current)
	body, err := json.Marshal(draft)
	requireOK(t, err)
	host.commit(t, "runtime-layered-mix", fmt.Sprintf("project.scene(\"01\").mix.set_layers(%s)", body))
	mix := readPlacementMixReview(t, &host, "01")
	if mix.TotalFrames != mixFrames {
		t.Fatalf("fixture committed layered mix has %d frames, want %d", mix.TotalFrames, mixFrames)
	}
	committed := estimateScriptRuntime(t, root, host.current)

	for _, tc := range []struct {
		name string
		got  commandResult
		want runtimeTotals
	}{
		{"dialogue and preview only", uncommitted, runtimeTotals{unknownScenes: 1}},
		{"committed mix", committed, runtimeTotals{current: runtimeMS(427), recordedScenes: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prices := scriptRuntimePrices(t, tc.got)
			jobs := prices.scene(t, "scene:01").Jobs
			if len(jobs) != 1 || jobs[0].Job != "performance" || jobs[0].Basis != "utf8_bytes" ||
				jobs[0].EstimateMicros <= 0 || prices.TotalMicros == nil {
				t.Fatalf("fixture requires a fully priced text job, got %+v", prices)
			}
			assertRuntimeTotals(t, tc.got, tc.want)
			assertSceneRuntime(t, tc.got, "scene:01", nil, tc.want.current)
		})
	}
}

func Test_CUE_367_RuntimeCountsDraftsAndReportsSavedGapsSeparately(t *testing.T) {
	t.Run("active drafts", func(t *testing.T) {
		f := newScriptForecast(t, forecastIntegrated)
		result := estimateScriptRuntime(t, f.root, f.current)
		assertRuntimeTotals(t, result, runtimeTotals{estimatedScenes: 1, draftScenes: 2, unknownScenes: 1})
	})
	t.Run("saved program timing", func(t *testing.T) {
		f := newProgramFixture(t, forecastIntegrated)
		host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
		f.current = assertSceneWrite(t, f.current, f.call(t, "sound", "runtime-tail", programWAV(t, f.effect)))
		host.current = f.current
		host.commit(t, "runtime-program", assemblyDraft+fmt.Sprintf(`
edit["gap_ms"] = 31
edit["gap_before_ms"] = {"01": 13}
edit["dry_pins"] = %s
edit["transitions"] = [{"from": "01", "to": "z-middle", "overlap_ms": 11}]
edit["placements"] = [{"id": "tail", "sound_id": "runtime-tail", "at_ms": 4000}]
p.set_edit(edit)
`, assemblyPins(t, f.scenes...)))
		f.current = host.current

		checked := f.call(t, "check", "program")
		assertLedgerSuccess(t, checked, f.current)
		var manifest assemblyManifest
		requireOK(t, json.Unmarshal(checked.body, &manifest))
		if len(manifest.Chapters) != 3 || len(manifest.Transitions) != 1 ||
			manifest.Chapters[0].StartFrame != 13*48 ||
			manifest.Chapters[0].EndFrame-manifest.Chapters[1].StartFrame != 11*48 ||
			manifest.Chapters[2].StartFrame-manifest.Chapters[1].EndFrame != 31*48 || manifest.DurationMS != 4010 {
			t.Fatalf("fixture needs a lead-in, overlap, default gap, and extending tail, got %+v", manifest)
		}
		result := estimateScriptRuntime(t, f.root, f.current)
		assertRuntimeTotals(t, result, runtimeTotals{
			estimated: runtimeMS(12000), current: runtimeMS(3917), recordedScenes: 3, gaps: 44,
		})
	})
}

func Test_CUE_367_EstimateHelpExplainsRuntimeScopeAndExactCheck(t *testing.T) {
	assertProgramMixText(t, programMixHelp(t, "estimate"),
		`(?i)\b(?:run ?time|totals?)\b[^.!?]{0,95}\b(?:written so far|currently written|already written|written to date)\b|\b(?:written so far|currently written|already written|written to date)\b[^.!?]{0,95}\b(?:run ?time|totals?)\b`,
		`(?i)\bgaps?\b[^.!?]{0,45}\bseparate\w*\b|\bseparate\w*\b[^.!?]{0,45}\bgaps?\b`,
		`(?i)\b(?:exclud\w*|omit\w*|does not include)\b[^.!?]{0,80}\boverlaps?\b|\boverlaps?\b[^.!?]{0,80}\b(?:exclud\w*|omit\w*|not included)\b`,
		`(?i)\b(?:exclud\w*|omit\w*|does not include)\b[^.!?]{0,80}\bprogram sounds?\b|\bprogram sounds?\b[^.!?]{0,80}\b(?:exclud\w*|omit\w*|not included)\b`,
		`(?i)\bcue check program\b[^.!?]{0,90}\bexact\b|\bexact\b[^.!?]{0,90}\bcue check program\b`,
		`(?i)\b(?:all scenes|every scene|each scene)\b[^.!?]{0,45}\brecorded\b`,
	)
}

func Test_CUE_368_OfflineForecastKeepsPricesAndUsesCatalogDuration(t *testing.T) {
	f := newScriptForecast(t, forecastIntegrated)
	f.directed.Draft = false
	f.current = writeBookScene(t, f.current, "01", f.directed, "--base", f.current.Revision)
	take, original := importReuseTake(t, &f.current, "01", "performance", "offline-reading", 7100)
	assertRecordingCheck(t, f.current, "01", currentRecording("performance", take))
	healthy := estimateScriptRuntime(t, f.root, f.current)

	// Preserve catalog metadata and truncate the saved PCM, as an unavailable
	// decoder input. The public check must observe the damaged recording.
	asset := storedRecording(t, f.root, original)
	info, err := os.Stat(asset)
	requireOK(t, err)
	mode := info.Mode().Perm()
	requireOK(t, os.Chmod(asset, mode|0o200))
	requireOK(t, os.WriteFile(asset, original[:len(original)-4], mode))
	requireOK(t, os.Chmod(asset, mode))
	damagedJob := currentRecording("performance", take)
	damagedJob.Status = "failed_decode"
	assertRecordingCheck(t, f.current, "01", damagedJob)
	damaged := estimateScriptRuntime(t, f.root, f.current)

	priceView := scriptRuntimePrices(t, healthy)
	if got := scriptRuntimePrices(t, damaged); !reflect.DeepEqual(got, priceView) {
		t.Errorf("damaged media changed the price forecast from %+v to %+v", priceView, got)
	}
	assertForecastSceneOrder(t, priceView)
	assertForecastJobs(t, priceView.Scenes[0], 12008, durationForecastJob("performance", 4803, 12008, 18012))
	assertForecastJobs(t, priceView.Scenes[1], 0)
	if priceView.KnownMicros != 12008 || priceView.TotalMicros != nil || priceView.UnknownJobs == nil || *priceView.UnknownJobs != 1 {
		t.Errorf("incomplete price forecast should retain its known subtotal and one unpriced job: %+v", priceView)
	}
	blocked := priceView.BlockedScenes
	if len(blocked) != 1 || blocked[0].Scene != "scene:"+forecastSecond || blocked[0].Job != "performance" ||
		blocked[0].Subject != "reply" || blocked[0].Reason == "" {
		t.Errorf("expected a missing-direction blocker for the reply in scene:%s, got %+v", forecastSecond, blocked)
	}

	f.directed.Draft = true
	f.current = writeBookScene(t, f.current, forecastSecond, f.directed, "--base", f.current.Revision)
	resolved := estimateScriptRuntime(t, f.root, f.current)
	complete := scriptRuntimePrices(t, resolved)
	if complete.KnownMicros != 24016 || complete.TotalMicros == nil || *complete.TotalMicros != 24016 ||
		complete.UnknownJobs == nil || *complete.UnknownJobs != 0 || len(complete.BlockedScenes) != 0 {
		t.Errorf("completed price forecast should total 24016 micros with no blocked jobs: %+v", complete)
	}
	assertSceneRuntime(t, damaged, "scene:01", runtimeMS(4803), runtimeMS(take.DurationMS))
	assertRuntimeTotals(t, resolved, runtimeTotals{
		estimated: runtimeMS(9606), current: runtimeMS(4803 + take.DurationMS),
		recordedScenes: 1, estimatedScenes: 1, draftScenes: 1,
	})
}

type runtimeTotals struct {
	estimated, current                                                *int
	recordedScenes, estimatedScenes, draftScenes, unknownScenes, gaps int
}

func runtimeMS(value int) *int { return &value }

func estimateScriptRuntime(t *testing.T, root string, current projectIdentity) commandResult {
	t.Helper()
	before := snapshotTree(t, root)
	result := runRecordingCommand(t, "--project", root, "estimate", "--script")
	assertProjectResult(t, result, current)
	assertTree(t, root, before)
	return result
}

func scriptRuntimePrices(t *testing.T, result commandResult) scriptForecast {
	t.Helper()
	var forecast scriptForecast
	requireOK(t, json.Unmarshal(result.body, &forecast))
	return forecast
}

func assertRuntimeTotals(t *testing.T, result commandResult, want runtimeTotals) {
	t.Helper()
	fields := editorialField[map[string]json.RawMessage](t, result.body, "runtime")
	assertRuntimeNumber(t, fields, "estimated_ms", want.estimated)
	assertRuntimeNumber(t, fields, "current_ms", want.current)
	assertRuntimeNumber(t, fields, "recorded_scenes", runtimeMS(want.recordedScenes))
	assertRuntimeNumber(t, fields, "estimated_scenes", runtimeMS(want.estimatedScenes))
	assertRuntimeNumber(t, fields, "draft_scenes", runtimeMS(want.draftScenes))
	assertRuntimeNumber(t, fields, "unknown_scenes", runtimeMS(want.unknownScenes))
	assertRuntimeNumber(t, fields, "gaps_ms", runtimeMS(want.gaps))
}

func assertSceneRuntime(t *testing.T, result commandResult, ref string, estimated, recorded *int) {
	t.Helper()
	scenes := editorialField[[]map[string]json.RawMessage](t, result.body, "scenes")
	for _, scene := range scenes {
		var id string
		requireOK(t, json.Unmarshal(scene["scene"], &id))
		if id == ref {
			assertRuntimeNumber(t, scene, "estimated_ms", estimated)
			assertRuntimeNumber(t, scene, "recorded_ms", recorded)
			return
		}
	}
	t.Fatalf("estimate omitted scene %q", ref)
}

func assertRuntimeNumber(t *testing.T, fields map[string]json.RawMessage, key string, want *int) {
	t.Helper()
	raw, present := fields[key]
	if want == nil {
		if present {
			t.Errorf("%s = %s, want field omitted", key, raw)
		}
		return
	}
	if !present {
		t.Errorf("%s was omitted, want %d", key, *want)
		return
	}
	var got *int
	requireOK(t, json.Unmarshal(raw, &got))
	if got == nil || *got != *want {
		t.Errorf("%s = %s, want %d", key, raw, *want)
	}
}

func runtimeWithBell(t *testing.T) *stagePerformanceFixture {
	t.Helper()
	f := newScriptForecast(t, forecastIntegrated)
	f.current = writeBookScene(t, f.current, forecastSecond, f.directed, "--base", f.current.Revision)
	f.directed.Draft = false
	f.current = writeBookScene(t, f.current, "01", f.directed, "--base", f.current.Revision)
	host := &stagePerformanceFixture{immutableClipFixture: immutableClipFixture{root: f.root, current: f.current, playbackFixture: newClipPlayback(t)}}
	importPlacementSound(t, host, "bell", slices.Repeat([]int16{3000, 2000}, 200*48))
	return host
}

func assertRuntimeWithBell(t *testing.T, f *stagePerformanceFixture, recorded *int) {
	t.Helper()
	result := estimateScriptRuntime(t, f.root, f.current)
	want := runtimeTotals{estimated: runtimeMS(9606), current: runtimeMS(9606), estimatedScenes: 2, draftScenes: 1}
	if recorded != nil {
		want.current = runtimeMS(4803 + *recorded)
		want.recordedScenes, want.estimatedScenes = 1, 1
	}
	assertRuntimeTotals(t, result, want)
	assertSceneRuntime(t, result, "scene:01", runtimeMS(4803), recorded)
}

func importRuntimeTake(t *testing.T, f *stagePerformanceFixture, name string, ms int) recordingView {
	t.Helper()
	path := programWAV(t, slices.Repeat([]int16{4100, 3100}, ms*48))
	current, take := importRecording(t, f.current, path, "01", "performance", name)
	f.current = current
	return take
}

func Test_CUE_378_SoundAloneIsNotARecording(t *testing.T) {
	f := runtimeWithBell(t)
	f.commit(t, "place-first", stagedScene+placementSound+fixedHit)
	assertRuntimeWithBell(t, f, nil)
}

func Test_CUE_365_TakeExtendsEarlierSoundMix(t *testing.T) {
	f := runtimeWithBell(t)
	f.commit(t, "place-first", stagedScene+placementSound+fixedHit)
	importRuntimeTake(t, f, "first", 2000)
	assertRuntimeWithBell(t, f, runtimeMS(2000))
}

func Test_CUE_379_RuntimeResolvesPlacementsAgainstSelectedTake(t *testing.T) {
	f := runtimeWithBell(t)
	first := importRuntimeTake(t, f, "first", 2000)
	markAnchor(t, f, first, "reply", 1400, 1800)
	const hit = `scene.place(bell, id="hit", after=scene.line("reply"), offset_ms=1000)`
	f.commit(t, "place-bells", stagedScene+placementSound+fixedHit+hit)
	assertRuntimeWithBell(t, f, runtimeMS(3000))
	next := importRuntimeTake(t, f, "next", 600)
	f.current = assertSceneWrite(t, f.current, f.call(t, selectionArgs("01", next.Ref, f.current.Revision, "Prefer the quicker reading.")...))
	// The timeline bell still extends the take. The old line anchor cannot.
	assertRuntimeWithBell(t, f, runtimeMS(1000))
	markAnchor(t, f, next, "reply", 300, 500)
	f.commit(t, "replace-hit", stagedScene+placementSound+"scene.placement(\"hit\").remove()\n"+hit)
	assertRuntimeWithBell(t, f, runtimeMS(1700))
}
