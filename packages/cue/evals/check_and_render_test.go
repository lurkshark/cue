package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/audio"
)

type deliveryMeters struct {
	IntegratedLUFS *float64 `json:"integrated_lufs"`
	TruePeakDBTP   *float64 `json:"true_peak_dbtp"`
}

type deliverySceneSummary struct {
	Scene      string
	StartFrame int `json:"start_frame"`
	EndFrame   int `json:"end_frame"`
	Loudness   deliveryMeters
}

type deliverySummary struct {
	Digest     string
	Frames     int
	DurationMS int `json:"duration_ms"`
	Peak       *float64
	Loudness   deliveryMeters
	Scenes     []deliverySceneSummary
	Chapters   []deliverySceneSummary
}

func readDeliverySummary(t *testing.T, result commandResult) deliverySummary {
	t.Helper()
	response := successJSON[struct {
		deliverySummary
		Manifest *deliverySummary
		Program  *deliverySummary
	}](t, result)
	for _, section := range []*deliverySummary{response.Program, response.Manifest} {
		if section != nil {
			response.deliverySummary = *section
			break
		}
	}
	summary := response.deliverySummary
	if summary.Scenes == nil {
		summary.Scenes = summary.Chapters
	}
	summary.Chapters = nil
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(summary.Digest) ||
		summary.Frames <= 0 || summary.DurationMS <= 0 || summary.Peak == nil {
		t.Fatalf("expected program length, digest and peak, got %s", result.body)
	}
	return summary
}

func checkProgram(t *testing.T, root string) commandResult {
	t.Helper()
	return callScript(t, root, "", previewTime, "", "check", "program")
}

func renderProgram(t *testing.T, root string) commandResult {
	t.Helper()
	return callScript(t, root, "", previewTime, "", "render", "program")
}

func programRenderRef(t *testing.T, result commandResult) string {
	t.Helper()
	output := successJSON[struct {
		Ref     string
		Renders []struct{ Ref string }
	}](t, result)
	ref := output.Ref
	if ref == "" && len(output.Renders) == 1 {
		ref = output.Renders[0].Ref
	}
	if id, ok := strings.CutPrefix(ref, "render:"); !ok || id == "" {
		t.Fatalf("render program must return an addressable render, got %s", result.body)
	}
	return ref
}

func renderExpression(ref string) string {
	return fmt.Sprintf("[r for r in project.renders if r.ref == %q][0]", ref)
}

func containsDeliveryRecord(body []byte, match func(map[string]any) bool) bool {
	var value any
	if json.Unmarshal(body, &value) != nil {
		return false
	}
	var visit func(any) bool
	visit = func(value any) bool {
		switch entry := value.(type) {
		case map[string]any:
			if match(entry) {
				return true
			}
			for _, child := range entry {
				if visit(child) {
					return true
				}
			}
		case []any:
			return slices.ContainsFunc(entry, visit)
		}
		return false
	}
	return visit(value)
}

func identifiesDeliveryScene(entry map[string]any, id string) bool {
	for _, field := range []string{"scene", "ref", "id", "target"} {
		if containsValue(entry[field], id) || containsValue(entry[field], "scene:"+id) {
			return true
		}
	}
	return false
}

func samplePeak(pcm []int16) float64 {
	var peak float64
	for _, sample := range pcm {
		peak = max(peak, math.Abs(float64(sample))/32768)
	}
	return peak
}

func stereoTone(hz, left, right int) func(int, int) int16 {
	return func(frame, channel int) int16 {
		return passageTone(frame, hz, [2]int{left, right}[channel])
	}
}

func Test_CUE_545_CheckAndRenderAgreeAndKeepOnlyTheRender(t *testing.T) {
	const duration = 1630
	root := programFixture(t, 2)
	programRecording(t, root, "07", 700, stereoTone(900, 3600, 4100))
	programRecording(t, root, "08", 850, stereoTone(1000, 8000, 6500))
	commitIntake(t, root, programScript+`program.set_gap(before="08", ms=80)`, "Separate the finished scenes")

	check := checkProgram(t, root)
	checked := readDeliverySummary(t, check)
	if checked.Frames != duration*48 || checked.DurationMS != duration {
		t.Errorf("program length = %d frames and %d ms, want %d frames and %d ms",
			checked.Frames, checked.DurationMS, duration*48, duration)
	}
	if len(checked.Scenes) != 2 {
		t.Fatalf("check must report both scenes, got %s", check.body)
	}
	for i, want := range []struct {
		id         string
		start, end int
	}{{"07", 0, 700}, {"08", 780, duration}} {
		got := checked.Scenes[i]
		if strings.TrimPrefix(got.Scene, "scene:") != want.id || got.StartFrame != want.start*48 || got.EndFrame != want.end*48 {
			t.Errorf("scene %s must cover [%d,%d) ms, got %+v", want.id, want.start, want.end, got)
		}
	}
	if renders := evalAt[[]json.RawMessage](t, root, previewTime, "project.renders"); len(renders) != 0 {
		t.Fatalf("check must keep no render, got %s", renders)
	}

	render := renderProgram(t, root)
	ref := programRenderRef(t, render)
	if rendered := readDeliverySummary(t, render); !reflect.DeepEqual(rendered, checked) || render.projectIdentity != check.projectIdentity {
		t.Errorf("check and render must agree for the same project, got %s and %s", check.body, render.body)
	}
	master := listenAt(t, root, previewTime, ref, "--stereo").Audio
	raw, err := os.ReadFile(playbackPath(t, master))
	requireOK(t, err)
	if digest := bytesDigest(raw); digest != checked.Digest {
		t.Errorf("reported digest %s differs from the saved stereo master %s", checked.Digest, digest)
	}
	pcm := playbackWAV(t, master)
	assertWAVShape(t, pcm, 48000, 2, duration*48)
	if math.Abs(samplePeak(pcm.PCM)-*checked.Peak) > 0.001 {
		t.Errorf("program sample peak %v differs from the saved master peak %v", *checked.Peak, samplePeak(pcm.PCM))
	}
	scenes := evalAt[json.RawMessage](t, root, previewTime, renderExpression(ref)+".scenes")
	for _, scene := range checked.Scenes {
		id := strings.TrimPrefix(scene.Scene, "scene:")
		if !containsDeliveryRecord(scenes, func(entry map[string]any) bool {
			return identifiesDeliveryScene(entry, id) || entry[id] != nil || entry["scene:"+id] != nil
		}) {
			t.Errorf("saved render must expose scene %s through render.scenes, got %s", id, scenes)
		}
		chapter := listenAt(t, root, previewTime, ref, "--scene", id, "--stereo")
		assertSamples(t, playbackWAV(t, chapter.Audio).PCM, pcm.PCM[scene.StartFrame*2:scene.EndFrame*2])
	}
}

func Test_CUE_545_WholeProjectAndSeveralReferences(t *testing.T) {
	root := recordedProgram(t, 2)
	legacySecond := successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", "scene:08"))
	explicit := checkProgram(t, root)
	for _, command := range []string{"check", "render"} {
		t.Run(command+" defaults to the whole project", func(t *testing.T) {
			result := callScript(t, root, "", previewTime, "", command)
			body := successJSON[json.RawMessage](t, result)
			explicitProgram := readDeliverySummary(t, explicit)
			if !containsExactValue(body, explicitProgram.Digest) {
				t.Errorf("default %s must include the whole program's digest %s, got %s", command, explicitProgram.Digest, body)
			}
		})
		t.Run(command+" accepts several named references", func(t *testing.T) {
			result := callScript(t, root, "", previewTime, "", command, "scene:08", "program")
			body := successJSON[json.RawMessage](t, result)
			explicitProgram := readDeliverySummary(t, explicit)
			if !containsExactValue(body, explicitProgram.Digest) {
				t.Errorf("%s must include the requested program, got %s", command, body)
			}
			if command == "render" && !containsExactValue(body, legacySecond.Ref) {
				t.Errorf("render must return the requested scene render as well as the program, got %s", body)
			}
			if command == "check" && !containsDeliveryRecord(body, func(entry map[string]any) bool {
				return identifiesDeliveryScene(entry, "08") && (containsValue(entry["jobs"], "take:chapter-08") || entry["digest"] == legacySecond.Digest)
			}) {
				t.Errorf("check must report the requested scene as well as the program, got %s", body)
			}
		})
	}
}

func takeForDelivery(t *testing.T, root, scene, id string, length, amplitude int) []string {
	t.Helper()
	path := writeListeningSignal(t, t.TempDir(), id+".wav", 48000, 2, 48*length, stereoTone(1000, amplitude, amplitude/2))
	commitRecording(t, root, scene, "performance", id, path)
	original, err := os.ReadFile(path)
	requireOK(t, err)
	return findRetainedAudio(t, root, original)
}

func damageDeliveryOriginals(t *testing.T, paths []string, remove bool) {
	t.Helper()
	for _, path := range paths {
		if remove {
			requireOK(t, os.Remove(path))
			continue
		}
		changed, err := os.ReadFile(path)
		requireOK(t, err)
		changed[len(changed)-1] ^= 1
		requireOK(t, os.WriteFile(path, changed, 0o600))
	}
}

func Test_CUE_545_IntactSelectedAudioSurvivesStaleApprovalAndUnusedDamage(t *testing.T) {
	root := programFixture(t, 2)
	takeForDelivery(t, root, "07", "selected", 650, 4000)
	takeForDelivery(t, root, "08", "closing", 700, 5000)
	lost := takeForDelivery(t, root, "07", "unused-lost", 660, 6000)
	altered := takeForDelivery(t, root, "08", "unused-altered", 710, 7000)
	before := checkProgram(t, root)
	approveDecisionTargets(t, root, decisionVoice)
	commitIntake(t, root, `project.voice("keeper").set_direction("Speak steadily.")`, "Revise the voice direction without changing the recorded audio")
	requireApprovalState(t, root, decisionVoice, "stale")
	damageDeliveryOriginals(t, lost, true)
	damageDeliveryOriginals(t, altered, false)
	checked := readDeliverySummary(t, checkProgram(t, root))
	baseline := readDeliverySummary(t, before)
	if !reflect.DeepEqual(checked, baseline) {
		t.Errorf("stale approval and unavailable unused takes changed the delivered audio: %+v and %+v", baseline, checked)
	}
	programRenderRef(t, renderProgram(t, root))
}

func Test_CUE_545_AFailedCheckReportsAllAffectedInputs(t *testing.T) {
	root := programFixture(t, 3)
	lost := takeForDelivery(t, root, "07", "required-opening", 650, 4000)
	altered := takeForDelivery(t, root, "08", "required-middle", 690, 5000)
	takeForDelivery(t, root, "09", "still-intact", 750, 6000)
	damageDeliveryOriginals(t, lost, true)
	damageDeliveryOriginals(t, altered, false)
	for _, command := range []string{"check", "render"} {
		t.Run(command, func(t *testing.T) {
			result := callScript(t, root, "", previewTime, "", command, "program")
			failure := scriptFailure(t, result, "")
			if failure.Code == "USAGE" {
				t.Fatalf("%s program is valid even with unusable inputs, got %s", command, result.body)
			}
			detail := strings.ToLower(string(result.body))
			if !containsExactValue(result.body, "take:required-opening") || !containsExactValue(result.body, "take:required-middle") ||
				!strings.Contains(detail, "missing") || !strings.Contains(detail, "damaged") && !strings.Contains(detail, "altered") {
				t.Errorf("one %s must identify both the missing and altered takes, got %s", command, result.body)
			}
			if command == "check" && !containsExactValue(result.body, "scene:09") && !containsExactValue(result.body, "take:still-intact") {
				t.Errorf("the failed check must also report the intact scene it found, got %s", result.body)
			}
		})
	}
	if renders := evalAt[[]json.RawMessage](t, root, previewTime, "project.renders"); len(renders) != 0 {
		t.Errorf("a failed delivery stored renders: %s", renders)
	}
}

func Test_CUE_545_StoredRenderKeepsTheOriginalChapterSelection(t *testing.T) {
	root := programFixture(t, 2)
	takeForDelivery(t, root, "07", "opening-first", 680, 4800)
	takeForDelivery(t, root, "07", "opening-alternate", 710, 6500)
	takeForDelivery(t, root, "08", "closing-first", 750, 7300)
	first := programRenderRef(t, renderProgram(t, root))
	want := playbackWAV(t, listenAt(t, root, previewTime, first, "--stereo").Audio)
	commitIntake(t, root, editScene+`scene.select_take("performance", project.take("opening-alternate"))`, "Use a different reading for the opening")
	second := programRenderRef(t, renderProgram(t, root))
	if second == first {
		t.Fatalf("selecting different audio must produce a different render ID, got %s", second)
	}
	for _, test := range []struct {
		ref, selected, other string
		stale                bool
	}{{first, "opening-first", "opening-alternate", true}, {second, "opening-alternate", "opening-first", false}} {
		expr := renderExpression(test.ref)
		now := previewTime.Add(time.Second)
		got := evalValue[struct {
			Stale  bool
			Scenes json.RawMessage
		}](t, callInNewProcess(t, root, now, "eval", fmt.Sprintf(`{"stale": %s.stale, "scenes": %s.scenes}`, expr, expr)))
		if got.Stale != test.stale || containsExactValue(got.Scenes, "take:"+test.other) {
			t.Errorf("%s must preserve the selected take of each chapter with stale=%t, got %+v (%s)", test.ref, test.stale, got, got.Scenes)
		}
		for _, pair := range [][2]string{{"07", test.selected}, {"08", "closing-first"}} {
			id, take := pair[0], "take:"+pair[1]
			if !containsDeliveryRecord(got.Scenes, func(entry map[string]any) bool {
				return identifiesDeliveryScene(entry, id) && containsValue(entry, take) ||
					containsValue(entry[id], take) || containsValue(entry["scene:"+id], take)
			}) {
				t.Errorf("%s must record %s as a take of scene %s, got %s", test.ref, take, id, got.Scenes)
			}
		}
	}
	listeningCache(t)
	page := decodeListeningPage(t, callInNewProcess(t, root, previewTime.Add(time.Second), "listen", first, "--stereo"))
	assertSamples(t, playbackWAV(t, page.Audio).PCM, want.PCM)
	current := playbackWAV(t, listenAt(t, root, previewTime, second, "--stereo").Audio)
	if slices.Equal(current.PCM, want.PCM) {
		t.Fatal("the alternate take should change the current master samples")
	}
}

func meterDeliveryPCM(t *testing.T, pcm []int16) audio.LoudnessResult {
	t.Helper()
	var meter audio.LoudnessMeter
	stereo := make([][2]float64, len(pcm)/2)
	for i := range stereo {
		stereo[i] = [2]float64{float64(pcm[2*i]) / 32768, float64(pcm[2*i+1]) / 32768}
	}
	meter.Add(stereo)
	result := meter.Result()
	if result.IntegratedLUFS == nil || result.TruePeakDBTP == nil {
		t.Fatal("the test signal must support integrated loudness and true peak measurement")
	}
	return result
}

func assertDeliveryMeters(t *testing.T, label string, got deliveryMeters, want audio.LoudnessResult) {
	t.Helper()
	if got.IntegratedLUFS == nil || got.TruePeakDBTP == nil ||
		math.Abs(*got.IntegratedLUFS-*want.IntegratedLUFS) > 0.11 ||
		math.Abs(*got.TruePeakDBTP-*want.TruePeakDBTP) > 0.11 {
		t.Errorf("%s loudness and true peak = %+v, want %.2f LUFS and %.2f dBTP", label, got, *want.IntegratedLUFS, *want.TruePeakDBTP)
	}
}

func Test_CUE_547_MetersDescribeTheFinishedProgramSlicesAndNeverBlockQuietAudio(t *testing.T) {
	root := programFixture(t, 3)
	programRecording(t, root, "07", 900, stereoTone(1000, 2600, 2700))
	programRecording(t, root, "08", 800, stereoTone(750, 5200, 4600))
	programRecording(t, root, "09", 220, stereoTone(900, 700, 900))
	layeredSound(t, root, "signal", 500, stereoTone(1300, 3300, 4400))
	commitIntake(t, root, programScript+`program.overlap("07", "08", ms=160)
program.place(project.sound("signal").audio, id="bridge", at_ms=690)
project.scene("09").set_edit(audio.silence(220))`, "Meter the program transition and keep a short silent ending")
	// Check the public command before rendering can save any measured audio.
	checked := readDeliverySummary(t, checkProgram(t, root))
	render := renderProgram(t, root)
	ref := programRenderRef(t, render)
	finished := playbackWAV(t, listenAt(t, root, previewTime, ref, "--stereo").Audio)
	assertWAVShape(t, finished, 48000, 2, 1760*48)
	for _, summary := range []deliverySummary{checked, readDeliverySummary(t, render)} {
		if len(summary.Scenes) != 3 {
			t.Fatalf("each scene, including silence, needs a report, got %+v", summary.Scenes)
		}
		assertDeliveryMeters(t, "program", summary.Loudness, meterDeliveryPCM(t, finished.PCM))
		for i, bounds := range [][2]int{{0, 900}, {740, 1540}} {
			want := meterDeliveryPCM(t, finished.PCM[bounds[0]*96:bounds[1]*96])
			assertDeliveryMeters(t, fmt.Sprintf("scene %02d", 7+i), summary.Scenes[i].Loudness, want)
		}
		if silent := summary.Scenes[2].Loudness; silent.IntegratedLUFS != nil || silent.TruePeakDBTP != nil {
			t.Errorf("silence cannot produce finite loudness or true peak, got %+v", silent)
		}
	}
}

func Test_CUE_547_AProgramWithoutIntegratedLoudnessStillChecksAndRenders(t *testing.T) {
	root := programFixture(t, 1)
	programRecording(t, root, "07", 210, stereoTone(1000, 11000, 8700))
	check := readDeliverySummary(t, checkProgram(t, root))
	render := readDeliverySummary(t, renderProgram(t, root))
	for _, summary := range []deliverySummary{check, render} {
		if len(summary.Scenes) != 1 {
			t.Fatalf("expected the one short chapter, got %+v", summary.Scenes)
		}
		for _, meters := range []deliveryMeters{summary.Loudness, summary.Scenes[0].Loudness} {
			if meters.IntegratedLUFS != nil || meters.TruePeakDBTP == nil ||
				math.Abs(*meters.TruePeakDBTP-20*math.Log10(11000.0/32768)) > 0.15 {
				t.Errorf("the short tone has a measurable true peak but no integrated loudness, got %+v", meters)
			}
		}
	}
}
