package evals_test

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const programFramesPerMS = 48

type programArtifact struct {
	Ref    string `json:"ref"`
	Digest string `json:"digest"`
}

type programChapter struct {
	Scene          string  `json:"scene"`
	SceneRevision  string  `json:"scene_revision"`
	DryDigest      string  `json:"dry_digest"`
	RenderedDigest string  `json:"rendered_digest"`
	StartFrame     int     `json:"start_frame"`
	EndFrame       int     `json:"end_frame"`
	Peak           float64 `json:"peak"`
}

type programManifest struct {
	Digest        string           `json:"digest"`
	InputRevision string           `json:"input_revision"`
	SampleRate    int              `json:"sample_rate"`
	Channels      int              `json:"channels"`
	Frames        int              `json:"frames"`
	DurationMS    int              `json:"duration_ms"`
	Peak          float64          `json:"peak"`
	Chapters      []programChapter `json:"chapters"`
}

type programRender struct {
	programArtifact
	Manifest         programManifest            `json:"manifest"`
	ChapterArtifacts map[string]programArtifact `json:"chapter_artifacts"`
}

func Test_CUE_128_ActiveSceneMixesResolveChapterOrderAndGaps(t *testing.T) {
	for _, strategy := range []string{"integrated-scene@1", "layered-scene@1"} {
		t.Run(strategy, func(t *testing.T) {
			f := newProgramFixture(t, strategy)
			// Materialize a competing preview of the first scene. Assembly should
			// still select the current scene mix, even if the preview is newer.
			first := f.scenes[0]
			var draft string
			if strategy == "integrated-scene@1" {
				draft = writeMixDraft(t, mixDraft{AudioSHA256: first.take.Digest, TailMS: 100,
					Cuts: []mixCut{{Name: "preview", GainDB: -6}}})
			} else {
				draft = writeLayeredDraft(t, layeredDraft{Version: 1, DialogueSHA256: first.take.Digest,
					LeadInMS: 100, Gaps: []layeredGap{}, Layers: map[string]layeredLayer{}})
			}
			assertLedgerSuccess(t, f.call(t, "render", first.id, draft), f.current)

			plain := f.check(t)
			assertProgramTimeline(t, plain, f.current, f.scenes, []int{0, 0, 0})

			plan := sceneInput(t, json.RawMessage(`{"gap_ms": 31, "gap_before_ms": {"01": 13, "z-middle": 0}}`))
			withGaps := f.check(t, plan)
			want := assertProgramTimeline(t, withGaps, f.current, f.scenes, []int{13, 0, 31})
			if plain.Digest == withGaps.Digest {
				t.Error("inserting program silence should change the assembled WAV digest")
			}
			if withGaps.DurationMS <= 3500 {
				t.Fatalf("fixture must exceed the stereo audition window, got %d ms", withGaps.DurationMS)
			}

			start := withGaps.Chapters[1].EndFrame - 3
			end := withGaps.Chapters[2].StartFrame + 3
			script := fmt.Sprintf(`
a = project.program.render(gap_ms=31, gap_before_ms={"z-middle": 0, "01": 13})
report(a)
listen(a.clip_frames(%d, %d), label="Chapter boundary")
`, start, end)
			preview := f.run(t, f.now, script)
			hosted := f.readRun(t, preview, "Chapter boundary")
			if len(hosted.Reports) != 1 {
				t.Fatalf("expected one hosted audio report, got %s", preview.body)
			}
			var audio struct {
				Digest string `json:"digest"`
				Frames int    `json:"frames"`
			}
			requireOK(t, json.Unmarshal(hosted.Reports[0], &audio))
			if audio.Digest != withGaps.Digest || audio.Frames != withGaps.Frames {
				t.Errorf("hosted render = %+v, want digest %s and %d frames", audio, withGaps.Digest, withGaps.Frames)
			}
			assertListenStereo(t, f.export(t, hosted.Audio[0].Handle), want[2*start:2*end])
		})
	}
}

func Test_CUE_128_RetirementKeepsPriorRendersAndRestoreRechecksLayerInputs(t *testing.T) {
	f := newProgramFixture(t, "layered-scene@1")
	middle := f.scenes[1]
	call := func(args ...string) commandResult { return f.call(t, args...) }
	for _, target := range []string{"script:" + middle.id, "voice:dispatcher", middle.take.Ref, f.layer.Ref, middle.take.Scene} {
		approveTarget(t, f.current, call, target)
	}
	decisions := readDecisions(t, f.current, call("history", middle.take.Scene))
	prior := f.render(t, "program")
	priorPCM := assertProgramTimeline(t, prior.Manifest, f.current, f.scenes, []int{0, 0, 0})

	f.membership(t, "retire", middle.id)
	restoreBytes := damageRetainedRecording(t, f.root, pcm16WAV(48000, 2, f.effect))
	short := f.render(t, "render", "program")
	assertProgramTimeline(t, short.Manifest, f.current, []programScene{f.scenes[0], f.scenes[2]}, []int{0, 0})
	assertListenStereo(t, f.exportArtifact(t, prior.programArtifact), priorPCM)
	assertListenStereo(t, f.exportArtifact(t, prior.ChapterArtifacts[middle.id]), middle.mix)
	assertShownRecording(t, call("show", middle.take.Ref), middle.take)
	assertShownRecording(t, call("show", f.layer.Ref), f.layer)
	assertDecisions(t, f.current, call("history", middle.take.Scene), decisions...)

	f.membership(t, "restore", middle.id)
	before := snapshotTree(t, f.root)
	for _, args := range [][]string{{"program", "--check"}, {"render", "program"}} {
		assertProgramRejection(t, call(args...), "STALE_AUDIO_SOURCE", "chime")
	}
	assertTree(t, f.root, before)
	if shown := f.render(t, "show", "program"); !reflect.DeepEqual(shown, short) {
		t.Errorf("failed assembly changed the last saved program: %+v", shown)
	}

	restoreBytes()
	restored := f.render(t, "program")
	assertProgramTimeline(t, restored.Manifest, f.current, f.scenes, []int{0, 0, 0})
	assertListenStereo(t, f.exportArtifact(t, restored.programArtifact), priorPCM)
	if restored.Digest != prior.Digest {
		t.Errorf("restored WAV digest = %s, want %s", restored.Digest, prior.Digest)
	}
	for _, scene := range f.scenes {
		f.membership(t, "retire", scene.id)
	}
	assertProgramRejection(t, call("program"), "PROGRAM_EMPTY", "program")
}

func Test_CUE_128_ProgramCanRenderPastTheHostedAuditionCeiling(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	const gapMS = 60001
	path := sceneInput(t, map[string]int{"gap_ms": gapMS})
	result := f.render(t, "program", path)
	want := 2 * gapMS * programFramesPerMS
	for _, scene := range f.scenes {
		want += len(scene.mix) / 2
	}
	if result.Manifest.Frames != want || result.Manifest.DurationMS <= 120000 {
		t.Fatalf("long program has %d frames and %d ms, want %d frames beyond 120 seconds",
			result.Manifest.Frames, result.Manifest.DurationMS, want)
	}
	path = filepath.Join(t.TempDir(), "long-program.wav")
	assertLedgerSuccess(t, f.call(t, "export", result.Ref, path), f.current)
	probe := f.call(t, "probe", path)
	facts := readRecording(t, probe)
	if probe.status != 0 || facts.Frames != want || facts.Digest != result.Digest || facts.SampleRate != 48000 || facts.Channels != 2 {
		t.Fatalf("long WAV does not match the assembly manifest, got %s", probe.body)
	}
}

func Test_CUE_129_CheckRenderShowAndChapterExportsAgree(t *testing.T) {
	f := newProgramFixture(t, "layered-scene@1")
	checkPlan := sceneInput(t, json.RawMessage(`{"gap_ms":41,"gap_before_ms":{"z-middle":7,"01":2}}`))
	renderPlan := sceneInput(t, json.RawMessage(`{"gap_before_ms":{"01":2,"z-middle":7},"gap_ms":41}`))
	t.Chdir(filepath.Dir(renderPlan))
	renderPlan = filepath.Base(renderPlan)
	history := f.call(t, "history")
	next := f.call(t, "next")
	shownBefore := f.call(t, "show", "program")
	checked := f.check(t, checkPlan)
	want := assertProgramTimeline(t, checked, f.current, f.scenes, []int{2, 7, 41})
	if repeated := f.check(t, renderPlan); !reflect.DeepEqual(repeated, checked) {
		t.Errorf("equivalent gap settings changed the check manifest: %+v versus %+v", checked, repeated)
	}
	assertEquivalentWorkflowResults(t, history, f.call(t, "history"))
	assertEquivalentWorkflowResults(t, next, f.call(t, "next"))
	shownAfter := f.call(t, "show", "program")
	if shownBefore.status == 0 || shownAfter.status == 0 || shownBefore.Error.Code != shownAfter.Error.Code {
		t.Errorf("check should leave the program unrendered, got %s before and %s after", shownBefore.body, shownAfter.body)
	}

	rendered := f.render(t, "program", renderPlan)
	if !reflect.DeepEqual(rendered.Manifest, checked) {
		t.Fatalf("render differs from check: %+v versus %+v", rendered.Manifest, checked)
	}
	if shown := f.render(t, "show", "program"); !reflect.DeepEqual(shown, rendered) {
		t.Fatalf("show differs from the saved render: %+v versus %+v", shown, rendered)
	}
	master := f.exportArtifact(t, rendered.programArtifact)
	assertListenStereo(t, master, want)
	_, _, masterPCM := readListenWAV(t, master)
	if len(rendered.ChapterArtifacts) != len(f.scenes) {
		t.Fatalf("chapter exports = %+v, want one for each scene", rendered.ChapterArtifacts)
	}
	for i, chapter := range checked.Chapters {
		artifact := rendered.ChapterArtifacts[f.scenes[i].id]
		if artifact.Digest != chapter.RenderedDigest {
			t.Errorf("%s chapter WAV digest = %s, manifest says %s", chapter.Scene, artifact.Digest, chapter.RenderedDigest)
		}
		assertListenStereo(t, f.exportArtifact(t, artifact), masterPCM[2*chapter.StartFrame:2*chapter.EndFrame])
	}
	assertEquivalentWorkflowResults(t, history, f.call(t, "history"))
}

func Test_CUE_129_InvalidTransitionsAndRIFFOverflowLeavePriorOutputIntact(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	prior := f.render(t, "program")
	for _, tc := range []struct{ name, plan, code, subject string }{
		{"unknown chapter", `{"gap_before_ms":{"unknown":0}}`, "SCENE_NOT_FOUND", "unknown"},
		// Each gap fits by itself, and their sum exceeds the classic RIFF limit.
		{"combined extent", `{"gap_ms":12000000}`, "PROGRAM_TOO_LARGE", "program"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := sceneInput(t, json.RawMessage(tc.plan))
			before := snapshotTree(t, f.root)
			assertProgramRejection(t, f.call(t, "program", "--check", plan), tc.code, tc.subject)
			assertProgramRejection(t, f.call(t, "render", "program", plan), tc.code, tc.subject)
			assertTree(t, f.root, before)
			if shown := f.render(t, "show", "program"); !reflect.DeepEqual(shown, prior) {
				t.Errorf("rejected plan changed the saved program: %+v", shown)
			}
		})
	}
}

type programScene struct {
	id, revision, dryDigest string
	take                    recordingView
	mix                     []int16
}

type programFixture struct {
	immutableClipFixture
	scenes []programScene
	layer  recordingView
	effect []int16
}

func newProgramFixture(t *testing.T, strategy string) programFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, strategy)
	f := programFixture{immutableClipFixture: immutableClipFixture{root: root, current: current, playbackFixture: newClipPlayback(t)}}
	layered := strategy == "layered-scene@1"
	f.effect = slices.Repeat([]int16{21001, -19703}, 9*programFramesPerMS+3)
	var script strings.Builder
	for i, id := range []string{"01", "z-middle", "a-last"} {
		middle := i == 1
		doc := readyScene(source)
		if !layered || !middle {
			doc.Cues = doc.Cues[1:]
		}
		doc.Title = "Chapter " + id
		f.current = writeBookScene(t, f.current, id, doc)
		revision := f.current.Revision
		pcm := slices.Repeat([]int16{int16(2400 + i*3200), int16(-12000 + i*2600)}, 1300*programFramesPerMS+i+1)
		pcm[len(pcm)-2] = -23 - int16(i)
		var take recordingView
		f.current, take = importRecording(t, f.current, programWAV(t, pcm), id, "performance", id+"-reading")
		scene := programScene{id: id, revision: revision, dryDigest: take.Digest, take: take, mix: pcm}
		if layered {
			draft := layeredDraft{Version: 1, DialogueSHA256: take.Digest, Gaps: []layeredGap{}, Layers: map[string]layeredLayer{}}
			if middle {
				f.current, f.layer = importRecording(t, f.current, programWAV(t, f.effect), id, "chime", id+"-chime")
				draft.Layers["chime"] = layeredLayer{AudioSHA256: f.layer.Digest, Anchor: "finish"}
				scene.mix = append(slices.Clone(pcm), f.effect...)
			}
			body, err := json.Marshal(draft)
			requireOK(t, err)
			fmt.Fprintf(&script, "project.scene(%q).mix.set_layers(%s)\n", id, body)
		} else if middle {
			result := f.call(t, "sound", "coda", programWAV(t, f.effect))
			f.current = assertSceneWrite(t, f.current, result)
			const placementMS = 1305
			const trimFrames = 11
			fmt.Fprintf(&script, `
scene = project.scene(%q)
take = scene.take("performance").audio
scene.set_edit(take.clip_frames(%d, %d))
scene.place(project.sound("coda").audio, id="coda", at_ms=%d, anchor="timeline")
`, id, trimFrames, take.Frames, placementMS)
			scene.mix = make([]int16, 2*placementMS*programFramesPerMS, 2*placementMS*programFramesPerMS+len(f.effect))
			copy(scene.mix, pcm[2*trimFrames:])
			scene.mix = append(scene.mix, f.effect...)
		}
		f.scenes = append(f.scenes, scene)
	}
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	host.commit(t, "set-chapter-mixes", script.String())
	f.current = host.current
	if !layered {
		middle := &f.scenes[1]
		dry := readMixArtifact(t, f.immutableClipFixture, f.call(t, "master", middle.id), "master")
		if dry.Digest == middle.take.Digest {
			t.Fatal("fixture must distinguish the edited dry master from the original recording")
		}
		middle.dryDigest = dry.Digest
	}
	t.Chdir(t.TempDir())
	return f
}

func programWAV(t *testing.T, pcm []int16) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(48000, 2, pcm), 0o600))
	return path
}

func (f programFixture) call(t *testing.T, args ...string) commandResult {
	t.Helper()
	return runRecordingCommand(t, append([]string{"--project", f.root}, args...)...)
}

func (f programFixture) check(t *testing.T, plan ...string) programManifest {
	t.Helper()
	result := f.call(t, append([]string{"program", "--check"}, plan...)...)
	assertLedgerSuccess(t, result, f.current)
	var manifest programManifest
	requireOK(t, json.Unmarshal(result.body, &manifest))
	return manifest
}

func (f programFixture) render(t *testing.T, args ...string) programRender {
	t.Helper()
	result := f.call(t, args...)
	assertLedgerSuccess(t, result, f.current)
	var render programRender
	requireOK(t, json.Unmarshal(result.body, &render))
	if render.Ref == "" || render.Digest == "" || render.Digest != render.Manifest.Digest {
		t.Fatalf("expected an exportable program master and matching manifest digest, got %s", result.body)
	}
	return render
}

func (f programFixture) exportArtifact(t *testing.T, artifact programArtifact) []byte {
	t.Helper()
	if artifact.Ref == "" {
		t.Fatalf("expected an exportable WAV reference, got %+v", artifact)
	}
	path := filepath.Join(t.TempDir(), "artifact.wav")
	assertLedgerSuccess(t, f.call(t, "export", artifact.Ref, path), f.current)
	return assertMixWAVDigest(t, mixArtifact{Digest: artifact.Digest}, path)
}

func (f *programFixture) membership(t *testing.T, action, scene string) {
	t.Helper()
	result := f.call(t, action, "scene:"+scene, "--base", f.current.Revision, "--reason", "Adjust the rehearsal roster.")
	f.current = assertSceneWrite(t, f.current, result)
}

func assertProgramRejection(t *testing.T, result commandResult, code, subject string) {
	t.Helper()
	assertSceneRejection(t, result, code)
	if subject != "" {
		assertSceneErrorSubject(t, result, subject)
	}
	var rejected programRender
	requireOK(t, json.Unmarshal(result.body, &rejected))
	if rejected.Ref != "" || len(rejected.ChapterArtifacts) != 0 {
		t.Errorf("rejected program exposed a render: %s", result.body)
	}
}

func assertProgramTimeline(t *testing.T, got programManifest, current projectIdentity, scenes []programScene, gaps []int) []int16 {
	t.Helper()
	if len(got.Chapters) != len(scenes) {
		t.Fatalf("program has %d chapters, want %d: %+v", len(got.Chapters), len(scenes), got.Chapters)
	}
	var expected []int16
	for i, scene := range scenes {
		expected = append(expected, make([]int16, 2*gaps[i]*programFramesPerMS)...)
		start := len(expected) / 2
		expected = append(expected, scene.mix...)
		chapter := got.Chapters[i]
		mixChanged := scene.id == "z-middle"
		if chapter.Scene != scene.take.Scene || chapter.SceneRevision != scene.revision ||
			chapter.DryDigest != scene.dryDigest || !programWAVDigest(chapter.RenderedDigest) ||
			(chapter.RenderedDigest != chapter.DryDigest) != mixChanged ||
			chapter.StartFrame != start || chapter.EndFrame != len(expected)/2 || chapter.Peak != programPeak(scene.mix) {
			t.Fatalf("chapter %d = %+v, want %s at scene revision %s, dry %s, mix changed %t, frames [%d,%d), peak %.8f",
				i, chapter, scene.take.Scene, scene.revision, scene.dryDigest, mixChanged, start, len(expected)/2, programPeak(scene.mix))
		}
	}
	frames := len(expected) / 2
	duration := (frames + programFramesPerMS - 1) / programFramesPerMS
	if got.InputRevision != current.Revision || got.SampleRate != 48000 || got.Channels != 2 ||
		got.Frames != frames || got.DurationMS != duration || got.Peak != programPeak(expected) ||
		!programWAVDigest(got.Digest) {
		t.Errorf("program manifest disagrees with the expected PCM and input revision %s: %+v", current.Revision, got)
	}
	return expected
}

func programWAVDigest(value string) bool {
	digest, err := hex.DecodeString(value)
	return err == nil && len(digest) == 32 && value == strings.ToLower(value)
}

func programPeak(samples []int16) float64 {
	var peak float64
	for _, sample := range samples {
		peak = max(peak, math.Abs(float64(sample))/32768)
	}
	return peak
}
