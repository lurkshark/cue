package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

const programMaster = "project.program.master()"

func Test_CUE_546_CommittedSettingsGiveEveryRouteOneDeliveryLevel(t *testing.T) {
	root := programFixture(t, 1)
	programRecording(t, root, "07", 730, stereoTone(1000, 9600, 6400))
	unmastered := scriptEditWAV(t, root, programMix)
	initial := readDeliverySummary(t, checkProgram(t, root))
	initialRef := programRenderRef(t, renderProgram(t, root))
	original := playbackWAV(t, listenAt(t, root, previewTime, initialRef, "--stereo").Audio)
	assertSamples(t, original.PCM, unmastered.PCM)
	assertSamples(t, scriptEditWAV(t, root, programMaster).PCM, unmastered.PCM)

	const gainDB = -6.0
	change := saveRecordingScript(t, root, "", programScript+`program.set_delivery(gain_db=-6, peak=-3)`)
	if stagedOnly := readDeliverySummary(t, checkProgram(t, root)); stagedOnly.Digest != initial.Digest {
		t.Fatal("staging delivery settings changed the committed program")
	}
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Apply six decibels of delivery attenuation"))
	check := readDeliverySummary(t, callInNewProcess(t, root, previewTime, "check", "program"))
	result := renderProgram(t, root)
	ref := programRenderRef(t, result)
	render := readDeliverySummary(t, result)
	if check.Digest == initial.Digest || check.Digest != render.Digest {
		t.Errorf("the committed program gain must change the digest, and check and render must agree, got %s, %s and %s", initial.Digest, check.Digest, render.Digest)
	}
	got := playbackWAV(t, listenAt(t, root, previewTime, ref, "--stereo").Audio)
	assertWAVShape(t, got, 48000, 2, 730*48)
	multiplier := math.Pow(10, gainDB/20)
	for i, dry := range unmastered.PCM {
		if math.Abs(float64(got.PCM[i])-math.Round(float64(dry)*multiplier)) > 1 {
			t.Fatalf("sample %d = %d after attenuation of %d by %.1f dB", i, got.PCM[i], dry, gainDB)
		}
	}
	assertSamples(t, scriptEditWAV(t, root, programMaster).PCM, got.PCM)
}

func Test_CUE_546_OverloadAndPeakCeilingRefuseDeliveryWithGainToFit(t *testing.T) {
	for _, test := range []struct {
		name, arrangement string
		absolute, extra   float64
	}{
		{"default full scale", `program.place(project.sound("overlay").audio, id="overlay", at_ms=0)`, 20 * math.Log10(32768.0/40000), 20 * math.Log10(32768.0/40000)},
		{"explicit lower peak", `program.set_delivery(gain_db=-6, peak=-12)`, -12 - 20*math.Log10(20000.0/32768), -6 - 20*math.Log10(20000.0/32768)},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := programFixture(t, 1)
			signal := stereoTone(1000, 20000, 13000)
			programRecording(t, root, "07", 720, signal)
			layeredSound(t, root, "overlay", 720, signal)
			commitIntake(t, root, programScript+test.arrangement, "Set up an output which exceeds its peak ceiling")
			for _, result := range []commandResult{checkProgram(t, root), renderProgram(t, root), runRecordingScript(t, root, "", "listen("+programMaster+")")} {
				failure := scriptFailure(t, result, "")
				if failure.Code == "USAGE" {
					t.Fatalf("valid delivery must fail because of its level, got %s", result.body)
				}
				if !reportsGainToFit(result.body, test.absolute, test.extra) {
					t.Errorf("failure must give the gain to fit the ceiling, about %.2f dB total or %.2f dB of change, got %s", test.absolute, test.extra, result.body)
				}
			}
			if renders := evalAt[[]json.RawMessage](t, root, previewTime, "project.renders"); len(renders) != 0 {
				t.Errorf("a refused delivery must not be kept, got %s", renders)
			}
		})
	}
}

func reportsGainToFit(body []byte, total, change float64) bool {
	fields := regexp.MustCompile(`(?i)"[a-z_]*(?:gain_db|attenuat|reduc|db_to_fit)[a-z_]*"\s*:\s*(-?\d+(?:\.\d+)?)|(-?\d+(?:\.\d+)?)\s*dB\b`)
	for _, match := range fields.FindAllSubmatch(body, -1) {
		value, _ := strconv.ParseFloat(string(match[1])+string(match[2]), 64)
		if math.Abs(value-total) <= 0.2 || math.Abs(math.Abs(value)-math.Abs(change)) <= 0.2 {
			return true
		}
	}
	return false
}

func Test_CUE_548_DeliveryMeetsTheLoudnessTargetAndCeiling(t *testing.T) {
	root := programFixture(t, 1)
	programRecording(t, root, "07", 1250, func(frame, channel int) int16 {
		amplitude := 4300 - 300*channel
		if ms := frame / 48; ms >= 565 && ms < 580 {
			amplitude = 24300 - 2800*channel
		}
		return passageTone(frame, 1000, amplitude)
	})
	const target, ceiling = -16.0, -6.0
	dry := meterDeliveryPCM(t, scriptEditWAV(t, root, programMix).PCM)
	if *dry.TruePeakDBTP+target-*dry.IntegratedLUFS <= ceiling+0.5 {
		t.Fatalf("the fixture must need peak reduction at its loudness target, got %.2f LUFS and %.2f dBTP", *dry.IntegratedLUFS, *dry.TruePeakDBTP)
	}
	commitIntake(t, root, programScript+`program.set_delivery(loudness=-16, true_peak=-6)`, "Apply the loudness target and ceiling to the program")
	check := readDeliverySummary(t, checkProgram(t, root))
	rendered := renderProgram(t, root)
	ref := programRenderRef(t, rendered)
	render := readDeliverySummary(t, rendered)
	pcm := playbackWAV(t, listenAt(t, root, previewTime, ref, "--stereo").Audio)
	heard := meterDeliveryPCM(t, pcm.PCM)
	if math.Abs(*heard.IntegratedLUFS-target) > 0.5 || *heard.TruePeakDBTP > ceiling {
		t.Errorf("saved audio measures %.3f LUFS and %.3f dBTP, want %.1f LUFS within 0.5 and at most %.1f dBTP", *heard.IntegratedLUFS, *heard.TruePeakDBTP, target, ceiling)
	}
	for _, summary := range []deliverySummary{check, render} {
		assertDeliveryMeters(t, "delivered program", summary.Loudness, heard)
		if summary.Loudness.IntegratedLUFS != nil && math.Abs(*summary.Loudness.IntegratedLUFS-target) > 0.5 ||
			summary.Loudness.TruePeakDBTP != nil && *summary.Loudness.TruePeakDBTP > ceiling {
			t.Errorf("report describes a delivery outside the target or ceiling: %+v", summary.Loudness)
		}
	}
	assertSamples(t, scriptEditWAV(t, root, programMaster).PCM, pcm.PCM)
}

func Test_CUE_548_UnreachableTargetReportsAReachableMaximum(t *testing.T) {
	root := programFixture(t, 1)
	programRecording(t, root, "07", 950, stereoTone(1000, 9500, 9500))
	commitIntake(t, root, programScript+`program.set_delivery(loudness=-5, true_peak=-9)`, "Require more loudness than a steady tone can provide under the ceiling")
	var suggested *float64
	for _, result := range []commandResult{checkProgram(t, root), renderProgram(t, root), runRecordingScript(t, root, "", "listen("+programMaster+")")} {
		failure := scriptFailure(t, result, "LOUDNESS_UNREACHABLE")
		pattern := regexp.MustCompile(`(?i)(?:loudest|max(?:imum)?|attainable|reachable)[^\n.;]*?(-\d+(?:\.\d+)?)\s*LUFS`)
		match := pattern.FindStringSubmatch(failure.Message + " " + failure.Hint)
		if match == nil {
			t.Fatalf("unreachable loudness must identify the loudest achievable target in LUFS, got %s", result.body)
		}
		value, err := strconv.ParseFloat(match[1], 64)
		requireOK(t, err)
		// A stereo 1 kHz steady sine at a -9 dBTP ceiling has an attainable level near -9 LUFS.
		if value < -10 || value > -8.3 {
			t.Errorf("reported attainable loudness %g LUFS is inconsistent with the steady stereo tone at -9 dBTP", value)
		}
		if suggested != nil && math.Abs(*suggested-value) > 0.1 {
			t.Errorf("delivery routes disagree on the reachable maximum: %g and %g LUFS", *suggested, value)
		}
		suggested = &value
	}
	commitIntake(t, root, programScript+fmt.Sprintf("program.set_delivery(loudness=%g, true_peak=-9)", *suggested), "Use the reachable loudness reported by the failed delivery")
	ref := programRenderRef(t, renderProgram(t, root))
	actual := meterDeliveryPCM(t, playbackWAV(t, listenAt(t, root, previewTime, ref, "--stereo").Audio).PCM)
	if math.Abs(*actual.IntegratedLUFS-*suggested) > 0.5 || *actual.TruePeakDBTP > -9 {
		t.Errorf("reported maximum was %.2f LUFS but saved audio measures %.2f LUFS at %.2f dBTP", *suggested, *actual.IntegratedLUFS, *actual.TruePeakDBTP)
	}
}

func Test_CUE_549_InvalidDeliveryFailsInsideTheScriptWithItsAllowedRange(t *testing.T) {
	root := recordedProgram(t, 1)
	number := regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)
	finiteMultiplier := regexp.MustCompile(`\b(?:finite|representable)\b[^.!?]*\b(?:multiplier|factor|linear gain)\b|\b(?:multiplier|factor|linear gain)\b[^.!?]*\b(?:finite|representable)\b`)
	for _, test := range []struct {
		args        string
		rangeBounds []float64
		gainRange   bool
	}{
		{"loudness=-16, gain_db=0", []float64{-40, -5}, true},
		{"loudness=-40.1, true_peak=-1", []float64{-40, -5}, false},
		{"loudness=-4.9, true_peak=-1", []float64{-40, -5}, false},
		{"loudness=-16, true_peak=-9.1", []float64{-9, 0}, false},
		{"loudness=-16, true_peak=0.1", []float64{-9, 0}, false},
		{"gain_db=-6, peak=0.1", []float64{0}, false},
		{"gain_db=10000, peak=0", nil, true},
	} {
		t.Run(test.args, func(t *testing.T) {
			result := runRecordingScript(t, root, "", titleEdit("A failed delivery script cannot keep this title")+"\n"+
				programScript+"program.set_delivery("+test.args+")")
			diagnostic := scriptFailure(t, result, "INVALID_DELIVERY")
			detail := strings.ToLower(diagnostic.Message + " " + diagnostic.Hint)
			if test.gainRange && (!strings.Contains(detail, "gain") || !finiteMultiplier.MatchString(detail)) {
				t.Errorf("diagnostic must explain that the allowed gain produces a finite linear multiplier, got %s", result.body)
			}
			if test.gainRange && len(test.rangeBounds) != 0 && !strings.Contains(detail, "loudness") {
				t.Errorf("diagnostic must name loudness along with gain for the conflicting settings, got %s", result.body)
			}
			for _, bound := range test.rangeBounds {
				found := false
				for _, token := range number.FindAllString(detail, -1) {
					value, err := strconv.ParseFloat(token, 64)
					found = found || err == nil && value == bound
				}
				if !found {
					t.Errorf("diagnostic must give the allowed bound %g, got %s", bound, result.body)
				}
			}
			assertResultOmits(t, result.body, []string{"changes"})
		})
	}
}

func Test_CUE_550_ProgramAndStoredRenderPlayTheirPagesAndExposeOccurrences(t *testing.T) {
	root := programFixture(t, 1)
	const length = 8200
	signal := func(frame, channel int) int16 {
		return int16(800 + frame/103 + frame%83 + channel*178)
	}
	path := writeListeningSignal(t, t.TempDir(), "long-chapter.wav", 48000, 2, length*48, signal)
	commitRecording(t, root, "07", "performance", "long-reading", path)
	original, err := os.ReadFile(path)
	requireOK(t, err)
	stored := findRetainedAudio(t, root, original)
	layeredSound(t, root, "chime", 60, layeredStereo(1100, -1600))
	commitIntake(t, root, programScript+`program.place(project.sound("chime").audio, id="late", at_ms=7200)`, "Place an occurrence beyond the first listening page")
	fresh := listenAt(t, root, previewTime, "program", "--stereo")
	if fresh.Page != 1 || fresh.Pages != 5 || fresh.Audio.span() != clipRange(0, 3500) {
		t.Fatalf("long current program must begin at its first stereo page, got %+v", fresh)
	}
	wantFirst := scriptEditWAV(t, root, programMix+".clip(0, 3500)")
	assertSamples(t, playbackWAV(t, fresh.Audio).PCM, wantFirst.PCM)
	wantLast := scriptEditWAV(t, root, programMix+".clip(6000, 8200)")

	ref := programRenderRef(t, renderProgram(t, root))
	reports := passageReports(t, root, fmt.Sprintf(`a = %s.audio
hits = review.occurrences(a, project.sound("chime"))
`, renderExpression(ref))+reportProgramOccurrences)
	hits := passageReport[[]programOccurrence](t, reports, 0)
	if len(hits) != 1 || hits[0].Method != "placement" || hits[0].Approximate || hits[0].AtMS != 7200 ||
		hits[0].SceneMS != 7200 || strings.TrimPrefix(hits[0].Scene, "scene:") != "07" {
		t.Errorf("review.occurrences must find the exact stored placement at 7200 ms, got %+v", hits)
	}
	damageDeliveryOriginals(t, stored, true)
	listeningCache(t)
	for _, flags := range [][]string{nil, {"--scene", "07"}} {
		args := append([]string{"listen", ref, "--stereo", "--page", "5"}, flags...)
		page := decodeListeningPage(t, callInNewProcess(t, root, previewTime.Add(time.Second), args...))
		if page.Page != 5 || page.Pages != 5 || page.Audio.span() != clipRange(6000, length) {
			t.Fatalf("late stored page %v has wrong position after original removal, got %+v", flags, page)
		}
		wav := playbackWAV(t, page.Audio)
		assertWAVShape(t, wav, 48000, 2, (length-6000)*48)
		assertSamples(t, wav.PCM, wantLast.PCM)
	}
}

func Test_CUE_550_ListenSelectsTheNamedStemFromARetainedRender(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Clink", description="A dry signal", id="clink")`, 600, layeredStereo(1000, 1200))
	layeredTake(t, root, "clink", "clink-take", 50, layeredStereo(2400, -2000))
	commitIntake(t, root, editScene+`scene.place(scene.track("clink"), id="clink", at_ms=150)`, "Retain a distinct effects stem")
	render := successJSON[struct {
		Ref   string
		Stems map[string]struct{ Ref string }
	}](t, callScript(t, root, "", previewTime, "", "render", "scene:07", "--stems"))
	effects := render.Stems["effects"].Ref
	if effects == "" || render.Ref == "" {
		t.Fatalf("fixture must retain a master and an effects stem, got %+v", render)
	}
	want := playbackWAV(t, listenAt(t, root, previewTime, effects, "--stereo").Audio)
	assertWAVShape(t, want, 48000, 2, 600*48)
	assertMixFrame(t, want, 0, 0, 0)
	assertMixFrame(t, want, 155, 2400, -2000)
	selected := listenAt(t, root, previewTime, render.Ref, "--stereo", "--stem", "effects")
	assertSamples(t, playbackWAV(t, selected.Audio).PCM, want.PCM)
}

func Test_CUE_551_ScriptMasterSharesTheRenderedSamples(t *testing.T) {
	root := recordedProgram(t, 2)
	commitIntake(t, root, programScript+`program.set_delivery(gain_db=-3)
program.overlap("07", "08", ms=80)`, "Mix and attenuate two overlapping scenes")
	master := scriptEditWAV(t, root, programMaster)
	assertWAVShape(t, master, 48000, 2, 720*48)
	factor := math.Pow(10, -3.0/20)
	assertMixFrame(t, master, 500, 2000*factor, 1200*factor)
	ref := programRenderRef(t, renderProgram(t, root))
	retained := playbackWAV(t, listenAt(t, root, previewTime, ref, "--stereo").Audio)
	assertSamples(t, retained.PCM, master.PCM)
}

func Test_CUE_551_ScriptMasterOverBudgetNamesRender(t *testing.T) {
	root := recordedProgram(t, 2)
	assertLowDecodeLimit(t, root)
	result := runRecordingScript(t, root, noDecodedFrames, titleEdit("Must never escape a failed master")+"\nlisten("+programMaster+")")
	diagnostic := scriptFailure(t, result, "LIMIT_EXCEEDED")
	if !strings.Contains(diagnostic.Message+" "+diagnostic.Hint, "cue render") {
		t.Errorf("the limit must direct the user to cue render, got %s", result.body)
	}
	assertResultOmits(t, result.body, []string{"audio", "changes"})
	// The command is the whole-program alternative to the limited script.
	programRenderRef(t, renderProgram(t, root))
}
