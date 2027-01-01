package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const layeredSamplesPerMS = 96

func layeredFixture(t *testing.T, extra string, ms int, sample func(int, int) int16) string {
	t.Helper()
	listeningCache(t)
	root := recordingProject(t, "layered-scene@2", extra)
	layeredTake(t, root, "performance", "chapter-dialogue", ms, sample)
	return root
}

func layeredSignal(t *testing.T, name string, ms int, sample func(int, int) int16) string {
	t.Helper()
	return writeListeningSignal(t, t.TempDir(), name+".wav", 48000, 2, 48*ms, sample)
}

func layeredTake(t *testing.T, root, job, id string, ms int, sample func(int, int) int16) {
	t.Helper()
	commitRecording(t, root, "07", job, id, layeredSignal(t, id, ms, sample))
}

func layeredSound(t *testing.T, root, id string, ms int, sample func(int, int) int16) {
	t.Helper()
	path := layeredSignal(t, id, ms, sample)
	change := saveRecordingScript(t, root, "", fmt.Sprintf(`project.add_sound(%q, files["clip"].audio)`, id), "clip="+path)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep the synthetic clip"))
}

func layeredStereo(left, right int16) func(int, int) int16 {
	return func(_ int, channel int) int16 {
		return [2]int16{left, right}[channel]
	}
}

func assertLayeredPositions(t *testing.T, root string, want map[string][2]int) {
	t.Helper()
	for id, bounds := range want {
		expression := fmt.Sprintf(`%s.placement(%q)`, authoringScene, id)
		got := evalAt[[]int](t, root, previewTime, "["+expression+".start_ms, "+expression+".end_ms]")
		if !slices.Equal(got, bounds[:]) {
			t.Errorf("%q has bounds %v, want %v", id, got, bounds)
		}
	}
}

func assertLayeredRejected(t *testing.T, root, code, subject string, reasons ...string) {
	t.Helper()
	result := runRecordingScript(t, root, "", editScene+code)
	if result.status == 0 {
		// Timing problems may still be saved for repair, but must block checking.
		applied := onlyChange(t, decodePreview(t, result))
		receiptOf(t, applyAt(t, root, previewTime, applied.ID, "Keep the invalid timing for checking"))
		result = callScript(t, root, "", previewTime, "", "check", placementScene)
	}
	failure := scriptFailure(t, result, "")
	detail := strings.ToLower(failure.Message + " " + failure.Hint + " " + string(result.body))
	if failure.Subject != subject && !strings.Contains(detail, strings.ToLower(subject)) {
		t.Errorf("diagnostic should name %q, got %s", subject, result.body)
	}
	if len(reasons) != 0 && !containsAnyTimingWord(detail, reasons) {
		t.Errorf("diagnostic should describe %v for %q, got %s", reasons, subject, result.body)
	}
}

func Test_CUE_500_GapsInsertSilenceAndKeepAllDialogueSamples(t *testing.T) {
	root := layeredFixture(t, `scene.say(voice, "The lamp went out.", id="closing")`, 380, func(frame, channel int) int16 {
		ms := frame / 48
		if 90 <= ms && ms < 130 || 235 <= ms && ms < 265 {
			return 0
		}
		return int16(900 + frame%127 + 330*channel)
	})
	dry := takeStereo(t, root, "chapter-dialogue")
	commitIntake(t, root, editScene+`take = scene.take("performance")
take.set_mark("opening", start_ms=35, end_ms=110)
take.set_mark("closing", start_ms=265, end_ms=350)`, "Confirm the two lines")
	commitIntake(t, root, editScene+`scene.add_gap("breath", after=scene.line("opening"), ms=40)
scene.add_gap("wait", at_ms=250, ms=29)`, "Open two pauses on the dialogue clock")

	mixed := scriptEditWAV(t, root, placementMix)
	assertWAVShape(t, mixed, 48000, 2, 449*48)
	want := slices.Concat(dry.PCM[:110*layeredSamplesPerMS], make([]int16, 40*layeredSamplesPerMS),
		dry.PCM[110*layeredSamplesPerMS:250*layeredSamplesPerMS], make([]int16, 29*layeredSamplesPerMS),
		dry.PCM[250*layeredSamplesPerMS:])
	assertSamples(t, mixed.PCM, want)
	assertSamples(t, scriptEditWAV(t, root, editExpression+".audio").PCM, dry.PCM)
}

func Test_CUE_500_UnsafeCutsNameTheirGapAndSuggestAQuietPoint(t *testing.T) {
	for _, name := range []string{"loud-right", "confirmed-line", "duplicate-cut"} {
		t.Run(name, func(t *testing.T) {
			root := layeredFixture(t, "", 220, func(frame, channel int) int16 {
				ms := frame / 48
				if channel == 0 || 105 <= ms && ms < 140 {
					return 70
				}
				return 200
			})
			switch name {
			case "loud-right":
				result := runRecordingScript(t, root, "", editScene+`scene.add_gap("loud-right", at_ms=100, ms=20)`)
				if result.status == 0 {
					receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, decodePreview(t, result)).ID, "Keep the reported cut"))
					result = callScript(t, root, "", previewTime, "", "check", placementScene)
				}
				failure := scriptFailure(t, result, "")
				detail := strings.ToLower(failure.Message + " " + failure.Hint)
				if !strings.Contains(detail, "quiet") || failure.Subject != name && !strings.Contains(detail, name) {
					t.Errorf("the failure should distinguish a nonquiet cut in one channel, got %s", result.body)
				}
				nearby := false
				for _, token := range regexp.MustCompile(`\b[0-9]+\b`).FindAllString(string(result.body), -1) {
					candidate, err := strconv.Atoi(token)
					if err == nil && (105 <= candidate && candidate < 140 || 105*48 <= candidate && candidate < 140*48) {
						nearby = true
						break
					}
				}
				if !nearby {
					t.Errorf("expected a suggested point in the only quiet interval 105–140 ms, got %s", result.body)
				}
			case "confirmed-line":
				commitIntake(t, root, editScene+`scene.take("performance").set_mark("opening", start_ms=106, end_ms=139)
scene.set_edit(scene.edit.audio.envelope(110, 134, gain_db=-6, fade_ms=3))`, "Confirm words across a quiet, faded range")
				assertLayeredRejected(t, root, `scene.add_gap("confirmed-line", at_ms=120, ms=20)`, name, "line", "speech")
			case "duplicate-cut":
				assertLayeredRejected(t, root, `scene.add_gap("first", at_ms=120, ms=20)
scene.add_gap("duplicate-cut", at_ms=120, ms=20)`, name, "cut", "position", "increas")
			}
		})
	}
}

func Test_CUE_501_TrackPlacementFollowsSelectionAndEditWhileAudioStaysFixed(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Signal", description="A dry signal", id="signal")`, 240, func(frame, channel int) int16 {
		if 75 <= frame/48 && frame/48 < 125 {
			return 0
		}
		return [2]int16{600, -900}[channel]
	})
	layeredTake(t, root, "signal", "first-signal", 50, layeredStereo(1300, -1700))
	layeredTake(t, root, "signal", "second-signal", 65, layeredStereo(-2300, 2600))
	layeredSound(t, root, "frozen", 30, layeredStereo(420, 780))
	commitIntake(t, root, editScene+`gap = scene.add_gap("signal-gap", at_ms=100, ms=90)
scene.place(scene.track("signal"), id="live", at=gap, offset_ms=4)
scene.place(project.sound("frozen").audio, id="fixed-audio", at_ms=20)`, "Place a live recording and a fixed clip")

	assertMix := func(end int, left, right float64) {
		t.Helper()
		assertLayeredPositions(t, root, map[string][2]int{"live": {104, end}, "fixed-audio": {20, 50}})
		wav := scriptEditWAV(t, root, placementMix)
		assertMixFrame(t, wav, 25, 1020, -120)
		assertMixFrame(t, wav, 103, 0, 0)
		assertMixFrame(t, wav, end-1, left, right)
		assertMixFrame(t, wav, end, 0, 0)
	}
	assertMix(154, 1300, -1700)
	commitIntake(t, root, editScene+`scene.select_take("signal", project.take("second-signal"))`, "Select the alternate signal")
	assertMix(169, -2300, 2600)
	commitIntake(t, root, editScene+`track = scene.track("signal")
track.set_edit(track.edit.audio.clip(12, 33).gain(-6))`, "Shorten and lower the currently placed recording")
	assertMix(125, -2300*math.Pow(10, -6.0/20), 2600*math.Pow(10, -6.0/20))
}

func Test_CUE_501_CheckNamesTheCueWhosePlacedTrackHasNoRecording(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Flare", description="A missing flare", id="flare")`, 150, layeredStereo(500, -800))
	commitIntake(t, root, editScene+`scene.place(scene.track("flare"), id="flare-placement", at_ms=20)`, "Keep the intended position of the unrecorded cue")
	result := callScript(t, root, "", previewTime, "", "check", placementScene)
	failure := scriptFailure(t, result, "RECORDING_CHECK_FAILED")
	if failure.Subject != "flare" && !containsExactValue(result.body, "flare") &&
		!strings.Contains(failure.Message+" "+failure.Hint, "flare") {
		t.Errorf("check must name the missing cue, got %s", result.body)
	}
	var check struct {
		Jobs []struct{ Job, Status string }
	}
	requireOK(t, json.Unmarshal(result.body, &check))
	if !slices.ContainsFunc(check.Jobs, func(job struct{ Job, Status string }) bool {
		return job.Job == "flare" && job.Status == "missing"
	}) {
		t.Errorf("check must report the flare recording as missing, got %s", result.body)
	}
}

func Test_CUE_502_GapUsesPlacementOrderOffsetsDirectLengthsAndFinalHold(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Zulu", description="First click", id="zulu")
scene.effect("Alpha", description="Second click", id="alpha")`, 250, func(frame, channel int) int16 {
		ms := frame / 48
		if 75 <= ms && ms < 113 {
			return 0
		}
		return [2]int16{1800, 1300}[channel]
	})
	layeredTake(t, root, "zulu", "zulu-take", 28, layeredStereo(700, -800))
	layeredTake(t, root, "alpha", "alpha-take", 17, layeredStereo(-1000, 1250))
	commitIntake(t, root, editScene+`gap = scene.add_gap("sequence", at_ms=100, hold_ms=8)
scene.place(scene.track("zulu"), id="zulu-first", at=gap, offset_ms=3)
scene.place(scene.track("alpha"), id="alpha-second", at=gap, offset_ms=5)`, "Insert sounds in recorded order")
	assertMix := func(firstEnd, secondStart, secondEnd, pause int) {
		t.Helper()
		assertLayeredPositions(t, root, map[string][2]int{"zulu-first": {103, firstEnd}, "alpha-second": {secondStart, secondEnd}})
		wav := scriptEditWAV(t, root, placementMix)
		assertWAVShape(t, wav, 48000, 2, (250+pause)*48)
		for _, ms := range []int{100, 102, firstEnd, secondStart - 1, secondEnd, secondEnd + 7, 112 + pause} {
			assertMixFrame(t, wav, ms, 0, 0)
		}
		assertMixFrame(t, wav, 103, 700, -800)
		assertMixFrame(t, wav, firstEnd-1, 700, -800)
		assertMixFrame(t, wav, secondStart, -1000, 1250)
		assertMixFrame(t, wav, secondEnd-1, -1000, 1250)
		assertMixFrame(t, wav, 113+pause, 1800, 1300)
	}
	assertMix(131, 136, 153, 61)
	commitIntake(t, root, editScene+`track = scene.track("zulu")
track.set_edit(track.edit.audio.clip(8, 19))`, "Shorten the first direct sound by seventeen milliseconds")
	assertMix(114, 119, 136, 44)
}

func Test_CUE_502_FixedGapKeepsItsLengthAndAllowsReflectionsUnderSpeech(t *testing.T) {
	root := layeredFixture(t, "", 220, func(frame, channel int) int16 {
		if 78 <= frame/48 && frame/48 < 115 {
			return 0
		}
		return [2]int16{1700, 900}[channel]
	})
	layeredSound(t, root, "return", 22, layeredStereo(3000, 1000))
	commitIntake(t, root, editScene+`gap = scene.add_gap("fixed", at_ms=100, ms=34)
signal = project.sound("return").audio.reflections([{"delay_ms":56, "gain_db":-6, "pan":0}])
scene.place(signal, id="returning", at=gap, offset_ms=6)`, "Keep a direct sound inside the gap with a late reflection")
	wav := scriptEditWAV(t, root, placementMix)
	assertWAVShape(t, wav, 48000, 2, (220+34)*48)
	assertMixFrame(t, wav, 105, 0, 0)
	assertMixFrame(t, wav, 106, 3000, 1000)
	assertMixFrame(t, wav, 127, 3000, 1000)
	assertMixFrame(t, wav, 128, 0, 0)
	assertMixFrame(t, wav, 148, 0, 0)
	assertMixFrame(t, wav, 149, 1700, 900)
	for channel, dry := range []int16{1700, 900} {
		if got := wav.PCM[165*layeredSamplesPerMS+channel]; got < dry+100 {
			t.Errorf("channel %d must include returned sound beneath the resumed dialogue, got %d", channel, got)
		}
	}
	assertMixFrame(t, wav, 184, 1700, 900)
	assertLayeredRejected(t, root, `short = scene.add_gap("overflow-gap", at_ms=110, ms=20)
scene.place(project.sound("return").audio, id="too-long", at=short)`, "overflow-gap", "fit", "length", "duration", "long")
}

func Test_CUE_503_LoopsRepeatExactlyToLineGapAndSceneEnd(t *testing.T) {
	for _, test := range []struct {
		anchor     string
		start, end int
	}{
		{`scene.line("closing")`, 15, 275},
		{"gap", 15, 85},
		{`"end"`, 15, 415},
	} {
		t.Run(test.anchor, func(t *testing.T) {
			root := layeredFixture(t, `scene.say(voice, "The signal is clear.", id="closing")`, 380, func(frame, channel int) int16 {
				ms := frame / 48
				if 65 <= ms && ms < 126 {
					return 0
				}
				return [2]int16{800, 1200}[channel]
			})
			layeredSound(t, root, "cycle", 32, func(frame, channel int) int16 {
				return [2]int16{int16(1700 + 37*(frame/48)), int16(-1100 - 19*(frame/48))}[channel]
			})
			commitIntake(t, root, editScene+`scene.take("performance").set_mark("closing", start_ms=240, end_ms=300)`, "Confirm the loop's line endpoint")
			commitIntake(t, root, editScene+fmt.Sprintf(`gap = scene.add_gap("point", at_ms=85, ms=35)
scene.place(project.sound("cycle").audio, id="loop", at_ms=%d, until=%s, crossfade_ms=5)`, test.start, test.anchor),
				"Repeat a stereo clip to the chosen endpoint")
			assertLayeredPositions(t, root, map[string][2]int{"loop": {test.start, test.end}})
			wav := scriptEditWAV(t, root, placementMix)
			assertWAVShape(t, wav, 48000, 2, 415*48)
			// Outside the crossfades, the same source sample recurs on the 27 ms loop stride.
			for _, ms := range []int{test.start + 10, test.start + 27 + 10} {
				baseLeft, baseRight := 800.0, 1200.0
				if 65 <= ms && ms < 161 {
					baseLeft, baseRight = 0, 0
				}
				assertMixFrame(t, wav, ms, baseLeft+2070, baseRight-1290)
			}
			overlapped := float64(wav.PCM[(test.start+29)*layeredSamplesPerMS]) - 800
			if math.Abs(overlapped-(1700+37*29)) <= 3 || math.Abs(overlapped-(1700+37*2)) <= 3 {
				t.Errorf("the requested crossfade should blend outgoing and incoming audio, got %.0f", overlapped)
			}
			if sample := wav.PCM[(test.end-1)*layeredSamplesPerMS]; sample < 1400 {
				t.Errorf("the loop should reach frame %d before its half-open endpoint, sample %d", (test.end-1)*48, sample)
			}
			if test.end < 415 {
				if test.anchor == "gap" {
					assertMixFrame(t, wav, test.end, 0, 0)
				} else {
					assertMixFrame(t, wav, test.end, 800, 1200)
				}
			}
		})
	}
}

func Test_CUE_503_LoopFollowsAChangedGapAndRejectsImpossibleBounds(t *testing.T) {
	root := layeredFixture(t, `scene.say(voice, "It stopped.", id="closing")`, 315, func(frame, channel int) int16 {
		ms := frame / 48
		if 55 <= ms && ms < 160 {
			return 0
		}
		return [2]int16{900, 1300}[channel]
	})
	layeredSound(t, root, "three-beats", 30, layeredStereo(1400, -1800))
	commitIntake(t, root, editScene+`scene.take("performance").set_mark("closing", start_ms=215, end_ms=280)`, "Mark the closing line")
	_, staged := preview(t, root, previewTime, editScene+`g = scene.add_gap("moving", at_ms=80, ms=30)
sound = project.sound("three-beats").audio
to_gap = scene.place(sound, id="to-gap", at_ms=10, until=g)
to_line = scene.place(sound, id="to-line", at_ms=10, until=scene.line("closing"))
to_end = scene.place(sound, id="to-end", at_ms=10, until="end")
report([to_gap.end_ms, to_line.end_ms, to_end.end_ms])
g.move(at_ms=125)
g.set_ms(45)
report([to_gap.end_ms, to_line.end_ms, to_end.end_ms])`)
	for i, want := range [][]int{{80, 245, 345}, {125, 260, 360}} {
		if got := passageReport[[]int](t, staged, i); !slices.Equal(got, want) {
			t.Errorf("loop endpoints at stage %d = %v, want %v", i, got, want)
		}
	}
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, staged).ID, "Keep the moved endpoints"))
	assertLayeredPositions(t, root, map[string][2]int{"to-gap": {10, 125}, "to-line": {10, 260}, "to-end": {10, 360}})
	wav := scriptEditWAV(t, root, placementMix)
	assertMixFrame(t, wav, 124, 4200, -5400)
	assertMixFrame(t, wav, 125, 2800, -3600)
	assertMixFrame(t, wav, 259, 3700, -2300)
	assertMixFrame(t, wav, 260, 2300, -500)
	t.Run("crossfade longer than source", func(t *testing.T) {
		assertLayeredRejected(t, root, `scene.place(project.sound("three-beats").audio, id="bad-crossfade", at_ms=0, until="end", crossfade_ms=31)`,
			"bad-crossfade", "crossfade", "overlap", "material")
	})
	t.Run("endpoint before start", func(t *testing.T) {
		assertLayeredRejected(t, root, `scene.place(project.sound("three-beats").audio, id="backward-loop", at_ms=280, until=scene.line("closing"))`,
			"backward-loop", "before", "end", "duration")
	})
}

func Test_CUE_503_LayerStartsAreBoundedByDryDialogueButTailsCanExtendPastIt(t *testing.T) {
	root := layeredFixture(t, "", 175, layeredStereo(1000, -1300))
	layeredSound(t, root, "tail", 36, layeredStereo(1800, 2500))
	commitIntake(t, root, editScene+`sound = project.sound("tail").audio
scene.place(sound, id="first-frame", at_ms=0)
scene.place(sound, id="dry-end", at_ms=175)`, "Exercise both inclusive bounds of the dry chapter")
	assertLayeredPositions(t, root, map[string][2]int{"first-frame": {0, 36}, "dry-end": {175, 211}})
	wav := scriptEditWAV(t, root, placementMix)
	assertWAVShape(t, wav, 48000, 2, 211*48)
	assertMixFrame(t, wav, 0, 2800, 1200)
	assertMixFrame(t, wav, 174, 1000, -1300)
	assertMixFrame(t, wav, 175, 1800, 2500)
	assertMixFrame(t, wav, 210, 1800, 2500)
	t.Run("before chapter zero", func(t *testing.T) {
		assertLayeredRejected(t, root, `scene.place(project.sound("tail").audio, id="before-zero", at_ms=2, offset_ms=-3)`,
			"before-zero", "start", "range", "within")
	})
	t.Run("past dry dialogue", func(t *testing.T) {
		assertLayeredRejected(t, root, `scene.place(project.sound("tail").audio, id="after-dialogue", at_ms=176)`,
			"after-dialogue", "dialogue", "start", "within")
	})
}

func Test_CUE_504_DuckingUsesFinishedStereoDialogueAndReportsDetectedWindows(t *testing.T) {
	root := layeredFixture(t, "", 2400, func(frame, channel int) int16 {
		ms := frame / 48
		switch {
		case 220 <= ms && ms < 460:
			return [2]int16{3600, 2700}[channel]
		case 1170 <= ms && ms < 1460:
			return [2]int16{0, 4000}[channel]
		default:
			return 0
		}
	})
	layeredSound(t, root, "ducked", 150, layeredStereo(2500, 0))
	layeredSound(t, root, "dry-layer", 150, layeredStereo(0, 1800))
	commitIntake(t, root, editScene+`scene.take("performance").set_mark("opening", start_ms=720, end_ms=760)`, "Set a confirmed line range apart from the audible speech")
	_, staged := preview(t, root, previewTime, editScene+`scene.add_gap("pause", at_ms=800, ms=35)
p = scene.place(project.sound("ducked").audio, id="ducked", at_ms=0, until="end", duck_db=-12)
scene.place(project.sound("dry-layer").audio, id="independent", at_ms=0, until="end")
report(p.summary())`)
	summary := passageReport[map[string]json.RawMessage](t, staged, 0)
	for _, want := range [][2]int{{220, 460}, {1200, 1500}} {
		if !hasLayeredInterval(summary, want[0], want[1]) {
			t.Errorf("placement should report detected chapter-aligned speech %v ms, got %s", want, staged.Reports[0])
		}
	}
	if hasLayeredInterval(summary, 720, 760) {
		t.Errorf("placement reports a confirmed line range in place of detected speech: %s", staged.Reports[0])
	}
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, staged).ID, "Duck just the left-channel layer"))
	wav := scriptEditWAV(t, root, placementMix)
	const full = 2500.0
	low := full * math.Pow(10, -12.0/20)
	for _, ms := range []int{30, 960, 2080} {
		assertMixFrame(t, wav, ms, full, 1800)
	}
	assertMixFrame(t, wav, 330, 3600+low, 4500)
	assertMixFrame(t, wav, 1310, low, 5800)
}

// Read intervals without requiring an undocumented name for the placement field.
func hasLayeredInterval(summary map[string]json.RawMessage, start, end int) bool {
	type interval struct {
		StartMS    *int `json:"start_ms"`
		EndMS      *int `json:"end_ms"`
		StartFrame *int `json:"start_frame"`
		EndFrame   *int `json:"end_frame"`
	}
	for _, field := range summary {
		var ranges []interval
		if json.Unmarshal(field, &ranges) == nil && slices.ContainsFunc(ranges, func(r interval) bool {
			return r.StartMS != nil && r.EndMS != nil && *r.StartMS == start && *r.EndMS == end ||
				r.StartFrame != nil && r.EndFrame != nil && *r.StartFrame == start*48 && *r.EndFrame == end*48
		}) {
			return true
		}
	}
	return false
}

func Test_CUE_505_RetainedStemsAreStereoAlignedAndAddExactly(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Clink", description="A sharp clink", id="clink")
scene.ambience("Wash", description="The water below", id="wash", duration_ms=1000)
scene.music("Score", description="A low held chord", id="score", duration_ms=45)`, 3700, func(frame, channel int) int16 {
		return [2]int16{int16(690 + frame%41), int16(-890 - frame%23)}[channel]
	})
	layeredTake(t, root, "clink", "clink-take", 40, layeredStereo(1300, -2600))
	layeredTake(t, root, "wash", "wash-take", 96, layeredStereo(200, 760))
	layeredTake(t, root, "score", "score-take", 45, layeredStereo(-580, 330))
	commitIntake(t, root, editScene+`scene.place(scene.track("clink"), id="clink", at_ms=3700, normalize_peak=0.125, gain_db=-6)
scene.place(scene.track("wash"), id="wash", at_ms=0, until="end")
scene.place(scene.track("score"), id="score", at_ms=2200)`, "Separate dialogue, effects, ambience and score")
	result := successJSON[struct {
		Stems map[string]struct{ Ref, Digest string }
	}](t, callScript(t, root, "", previewTime, "", "render", "scene:07", "--stems"))
	names := []string{"dialogue", "effects", "ambience", "music", "unscored", "master"}
	if len(result.Stems) != len(names) {
		t.Fatalf("render must keep %v, got %+v", names, result.Stems)
	}

	pcm := make(map[string][]int16, len(names))
	for _, name := range names {
		ref, ok := result.Stems[name]
		if !ok || !strings.HasPrefix(ref.Ref, "render:") || ref.Digest == "" {
			t.Fatalf("missing retained render identity for %q: %+v", name, ref)
		}
		// Stereo pages cap at 3500 ms and overlap by 2000 ms.
		for page, bounds := range [][2]int{{0, 3500}, {1500, 3740}} {
			reply := decodeListeningPage(t, callInNewProcess(t, root, previewTime.Add(time.Second),
				"listen", ref.Ref, "--stereo", "--page", strconv.Itoa(page+1)))
			if got, want := reply.Audio.span(), clipRange(bounds[0], bounds[1]); got != want {
				t.Fatalf("%s page %d covers %+v, want %+v", name, page+1, got, want)
			}
			wav := playbackWAV(t, reply.Audio)
			assertWAVShape(t, wav, 48000, 2, 48*(bounds[1]-bounds[0]))
			if page == 0 {
				pcm[name] = wav.PCM
				continue
			}
			overlap := pcm[name][bounds[0]*layeredSamplesPerMS:]
			assertSamples(t, wav.PCM[:len(overlap)], overlap)
			pcm[name] = append(pcm[name], wav.PCM[len(overlap):]...)
		}
	}

	for i, sample := range pcm["unscored"] {
		if want := int(pcm["dialogue"][i]) + int(pcm["effects"][i]) + int(pcm["ambience"][i]); int(sample) != want {
			t.Fatalf("unscored sample %d is %d, want the exact integer sum %d", i, sample, want)
		}
		if want := int(sample) + int(pcm["music"][i]); int(pcm["master"][i]) != want {
			t.Fatalf("master sample %d is %d, want the exact integer sum %d", i, pcm["master"][i], want)
		}
	}
	for _, probe := range []struct {
		name string
		ms   int
		l, r int16
	}{
		{"dialogue", 0, 690, -890}, {"dialogue", 3700, 0, 0},
		{"effects", 3699, 0, 0}, {"effects", 3700, 1026, -2053},
		{"ambience", 3699, 200, 760}, {"ambience", 3700, 0, 0},
		{"music", 2199, 0, 0}, {"music", 2200, -580, 330}, {"music", 2245, 0, 0},
	} {
		offset := probe.ms * layeredSamplesPerMS
		assertSamples(t, pcm[probe.name][offset:offset+2], []int16{probe.l, probe.r})
	}
}

func Test_CUE_506_SuggestionsUseExistingEvidenceAndLeaveUncertainCuesUnresolved(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Marked", description="A clack at the marked point", id="marked")
scene.say(voice, "The weather changed.", id="answer")
scene.effect("Inferred", description="A single latch sound", id="inferred")
scene.say(voice, "Check the door again.", id="next-line")
scene.effect("Ambiguous", description="Two possible places for a scrape", id="ambiguous")
scene.say(voice, "That is the wind.", id="closing")
scene.effect("Late", description="A kettle click too far from the line", id="late")
scene.say(voice, "It has died down.", id="last-line")
scene.ambience("Ambience", description="Air by the pier", id="air", duration_ms=110)
scene.music("Music", description="A low chord", id="music", duration_ms=45)`, 1850, func(frame, channel int) int16 {
		ms := frame / 48
		for _, quiet := range [][2]int{{120, 190}, {270, 425}, {505, 590}, {650, 780}, {1640, 1700}} {
			if quiet[0] <= ms && ms < quiet[1] {
				return 0
			}
		}
		return [2]int16{1000, -1300}[channel]
	})
	recordedCues := []string{"marked", "inferred", "ambiguous", "late", "air", "music"}
	for i, cue := range recordedCues {
		level := int16(710 + 100*i)
		layeredTake(t, root, cue, cue+"-take", 23, layeredStereo(level, -level))
	}
	commitIntake(t, root, editScene+`take = scene.take("performance")
take.set_mark("opening", start_ms=40, end_ms=120)
take.set_mark("marked", start_ms=155)
take.set_mark("answer", start_ms=190, end_ms=270)
take.set_transcript({"segments":[
    {"start_ms":40, "end_ms":120, "text":"The lantern is moving."},
    {"start_ms":190, "end_ms":270, "text":"The weather changed."},
    {"start_ms":425, "end_ms":505, "text":"Check the door again."},
    {"start_ms":780, "end_ms":860, "text":"That is the wind."},
    {"start_ms":1700, "end_ms":1780, "text":"It has died down."}
]})`, "Keep a marked point and a partial set of confirmed lines beside the transcript")

	marks := evalAt[json.RawMessage](t, root, previewTime, selectedPerformance+".marks")
	_, suggested := preview(t, root, previewTime, editScene+`report(scene.suggest_mix())
report(scene.placements)
report(scene.take("performance").marks)`)
	assertEqualJSON(t, suggested.Reports[2], marks)
	if got := placementIDs(t, root, "placements"); len(got) != 0 {
		t.Errorf("a suggestion changed the committed scene before apply: %v", got)
	}

	uncertain := passageReport[map[string]json.RawMessage](t, suggested, 0)["uncertain"]
	for _, cue := range []string{"ambiguous", "late"} {
		if !strings.Contains(string(uncertain), cue) {
			t.Errorf("the suggestion must name %q as uncertain, got %s", cue, suggested.Reports[0])
		}
	}
	for _, cue := range []string{"marked", "inferred"} {
		if strings.Contains(string(uncertain), cue) {
			t.Errorf("the suggestion should settle %q from the given evidence, got %s", cue, suggested.Reports[0])
		}
	}

	type suggestedPlacement struct {
		ID               string
		Sound            string `json:"sound"`
		StartMS          *int   `json:"start_ms"`
		EndMS            *int   `json:"end_ms"`
		UnresolvedReason string `json:"unresolved_reason"`
	}
	placements := passageReport[[]suggestedPlacement](t, suggested, 1)
	if len(placements) != len(recordedCues) {
		t.Fatalf("suggestion should stage a placement for each of the six recorded cues, got %s", suggested.Reports[1])
	}
	stagedBySound := make(map[string]suggestedPlacement, len(placements))
	for _, p := range placements {
		stagedBySound[p.Sound] = p
	}
	for _, cue := range recordedCues {
		if _, found := stagedBySound["sound:"+cue]; !found {
			t.Errorf("suggestion must stage a placement for recorded cue %q, got %s", cue, suggested.Reports[1])
		}
	}
	for _, cue := range []string{"ambiguous", "late"} {
		p, found := stagedBySound["sound:"+cue]
		if !found || p.UnresolvedReason == "" || p.StartMS != nil {
			t.Errorf("%q must remain unplaced in time, got %s", cue, suggested.Reports[1])
		}
	}
	for _, want := range []struct {
		cue      string
		min, max int
	}{{"marked", 155, 155}, {"inferred", 270 + 23, 424 + 23}} {
		p, found := stagedBySound["sound:"+want.cue]
		if !found || p.StartMS == nil || p.EndMS == nil || *p.StartMS < want.min || *p.StartMS > want.max ||
			*p.EndMS-*p.StartMS != 23 || p.UnresolvedReason != "" {
			t.Errorf("%q should be placed in [%d,%d] with its recorded duration, got %s", want.cue, want.min, want.max, suggested.Reports[1])
		}
	}

	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, suggested).ID, "Keep the suggested mix for further editing"))
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, selectedPerformance+".marks"), marks)
	for _, cue := range []string{"ambiguous", "late"} {
		id := stagedBySound["sound:"+cue].ID
		if id == "" {
			continue
		}
		p := evalAt[suggestedPlacement](t, root, previewTime, fmt.Sprintf(`%s.placement(%q)`, authoringScene, id))
		if p.StartMS != nil || p.UnresolvedReason == "" {
			t.Errorf("committing the suggestion resolved %q: %+v", cue, p)
		}
	}
	existing := evalAt[json.RawMessage](t, root, previewTime, authoringScene+".placements")
	// A manual level change makes a second suggestion observably different if it overwrites.
	id := stagedBySound["sound:marked"].ID
	commitIntake(t, root, editScene+fmt.Sprintf(`scene.placement(%q).set_gain(-8)`, id), "Set a manual level on the marked sound")
	manuallyEdited := evalAt[json.RawMessage](t, root, previewTime, authoringScene+".placements")
	if string(existing) == string(manuallyEdited) {
		t.Fatal("the manual level change should distinguish this mix from the initial suggestion")
	}
	again := runRecordingScript(t, root, "", editScene+`report(scene.suggest_mix())
report(scene.placements)`)
	if again.status == 0 {
		copy := decodePreview(t, again)
		if len(copy.Changes) != 0 {
			t.Errorf("suggest_mix staged a replacement for an existing mix: %s", again.body)
		}
		assertEqualJSON(t, copy.Reports[1], manuallyEdited)
	} else {
		failure := scriptFailure(t, again, "")
		detail := strings.ToLower(failure.Message + " " + failure.Hint)
		if !strings.Contains(detail, "mix") || !containsAnyTimingWord(detail, []string{"already", "existing", "replace"}) {
			t.Errorf("if refusing the suggestion, name the existing mix, got %s", again.body)
		}
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, authoringScene+".placements"), manuallyEdited)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, selectedPerformance+".marks"), marks)
}

func Test_CUE_506_SuggestedGapMakesRoomInTheRenderedDialogue(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Switch", description="One clean switch sound", id="switch")
scene.say(voice, "The switch is off.", id="reply")`, 310, func(frame, channel int) int16 {
		ms := frame / 48
		if 110 <= ms && ms < 190 {
			return 0
		}
		return int16(610 + frame%111 + 160*channel)
	})
	layeredTake(t, root, "switch", "switch-take", 21, layeredStereo(3700, -4300))
	commitIntake(t, root, editScene+`take = scene.take("performance")
take.set_mark("opening", start_ms=30, end_ms=110)
take.set_transcript({"segments":[
    {"start_ms":30, "end_ms":110, "text":"The lantern is moving."},
    {"start_ms":190, "end_ms":265, "text":"The switch is off."}
]})`, "Give the suggestion one quiet interval between known lines")
	commitIntake(t, root, editScene+`scene.suggest_mix()`, "Keep the suggested switch gap")
	dry := takeStereo(t, root, "chapter-dialogue")
	mixed := scriptEditWAV(t, root, placementMix)
	inserted := len(mixed.PCM) - len(dry.PCM)
	if inserted < 21*layeredSamplesPerMS {
		t.Fatalf("a 21 ms switch sound should open a gap in dialogue, got an increase of %d samples", inserted)
	}
	assertSamples(t, mixed.PCM[:110*layeredSamplesPerMS], dry.PCM[:110*layeredSamplesPerMS])
	assertSamples(t, mixed.PCM[190*layeredSamplesPerMS+inserted:], dry.PCM[190*layeredSamplesPerMS:])
	if signal := slices.IndexFunc(mixed.PCM, func(sample int16) bool { return sample < -100 }); signal < 110*layeredSamplesPerMS || signal >= 190*layeredSamplesPerMS+inserted {
		t.Errorf("the recorded switch sound must play inside the widened quiet interval, sample index %d", signal)
	}
}

func Test_CUE_507_GapOffsetAndLevelEditsOnlyMoveOrChangeAffectedAudio(t *testing.T) {
	root := layeredFixture(t, `scene.say(voice, "There is another boat.", id="closing")`, 330, func(frame, channel int) int16 {
		ms := frame / 48
		if 75 <= ms && ms < 130 || 200 <= ms && ms < 230 {
			return 0
		}
		return int16(1400 + frame%101 + 60*channel)
	})
	layeredSound(t, root, "near", 20, layeredStereo(1700, -2100))
	layeredSound(t, root, "next", 15, layeredStereo(2400, -2200))
	commitIntake(t, root, editScene+`scene.take("performance").set_mark("closing", start_ms=240, end_ms=270)`, "Confirm the later speech")
	_, staged := preview(t, root, previewTime, editScene+`gap = scene.add_gap("first-gap", at_ms=100, hold_ms=7)
later = scene.add_gap("second-gap", at_ms=215, ms=20)
a = project.sound("near").audio
b = project.sound("next").audio
early = scene.place(a, id="early", at_ms=12)
first = scene.place(a, id="first", at=gap, offset_ms=5)
next = scene.place(b, id="next", at=gap, offset_ms=3)
following = scene.place(a, id="following", after=scene.line("closing"), offset_ms=4)
fixed = scene.place(b, id="fixed", at_ms=220)
def observe():
    report([[p.start_ms, p.end_ms] for p in [early, first, next, following, fixed]])
    listen(scene.mix.render())
observe()
gap.set_hold(17)
observe()
first.set_position(at=gap, offset_ms=8)
observe()
first.set_gain(-6)
observe()
later.remove()
observe()`)
	want := [][][2]int{
		{{12, 32}, {105, 125}, {128, 143}, {344, 364}, {220, 235}},
		{{12, 32}, {105, 125}, {128, 143}, {354, 374}, {220, 235}},
		{{12, 32}, {108, 128}, {131, 146}, {357, 377}, {220, 235}},
		{{12, 32}, {108, 128}, {131, 146}, {357, 377}, {220, 235}},
		{{12, 32}, {108, 128}, {131, 146}, {337, 357}, {220, 235}},
	}
	wav := make([]listeningWAV, len(want))
	if len(staged.Audio) != len(want) {
		t.Fatalf("expected an audition at each of the five edit stages, got %d", len(staged.Audio))
	}
	for i, positions := range want {
		if got := passageReport[[][2]int](t, staged, i); !slices.Equal(got, positions) {
			t.Errorf("stage %d positions = %v, want %v", i, got, positions)
		}
		var clip listeningAudio
		requireOK(t, json.Unmarshal(staged.Audio[i], &clip))
		wav[i] = listenInStereo(t, root, clip)
		assertWAVShape(t, wav[i], 48000, 2, 48*[]int{400, 410, 413, 413, 393}[i])
	}
	samples := func(stage, start, end int) []int16 {
		return wav[stage].PCM[start*layeredSamplesPerMS : end*layeredSamplesPerMS]
	}
	for i := 1; i < len(wav); i++ {
		assertSamples(t, samples(i, 0, 100), samples(0, 0, 100))
	}
	// Adding hold leaves both inserts untouched. Their following dialogue and
	// the sound tied to it move once, including across the second gap.
	assertSamples(t, samples(1, 100, 143), samples(0, 100, 143))
	assertSamples(t, samples(1, 160, 220), samples(0, 150, 210))
	assertSamples(t, samples(1, 245, 410), samples(0, 235, 400))
	// The changed offset moves the sequence and following dialogue by 3 ms.
	assertSamples(t, samples(2, 108, 220), samples(1, 105, 217))
	assertSamples(t, samples(2, 238, 413), samples(1, 235, 410))
	for i, shift := range []int{50, 60, 63, 63, 63} {
		dry := float64(1400 + (220-shift)*48%101)
		assertMixFrame(t, wav[i], 220, dry+2400, dry+60-2200)
	}
	assertMixFrame(t, wav[2], 107, 0, 0)
	assertMixFrame(t, wav[2], 108, 1700, -2100)
	// Changing gain leaves every sample outside its direct interval unchanged.
	assertSamples(t, samples(3, 0, 108), samples(2, 0, 108))
	assertSamples(t, samples(3, 128, 413), samples(2, 128, 413))
	gain := math.Pow(10, -6.0/20)
	assertMixFrame(t, wav[3], 117, 1700*gain, -2100*gain)
	// Removing the empty second gap removes only those 20 ms.
	assertSamples(t, wav[4].PCM, slices.Concat(samples(3, 0, 278), samples(3, 298, 413)))
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, staged).ID, "Keep the independent changes to the mix"))
	assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, wav[4].PCM)
}

func Test_CUE_508_DialogueAndTrackEditsReadWriteAndRemoveIndependently(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Chain", description="A pulled chain", id="chain")
scene.effect("Latch", description="One latch", id="latch")`, 160, func(frame, channel int) int16 {
		return int16(800 + frame/20 + 181*channel)
	})
	layeredTake(t, root, "chain", "chain-take", 81, func(frame, channel int) int16 {
		return int16(-800 - frame/10 - 155*channel)
	})
	layeredTake(t, root, "latch", "latch-take", 67, func(frame, channel int) int16 {
		return int16(2400 - frame/6 + 103*channel)
	})
	originalDialogue := takeStereo(t, root, "chapter-dialogue").PCM
	originalChain := takeStereo(t, root, "chain-take").PCM
	originalLatch := takeStereo(t, root, "latch-take").PCM
	const chain = authoringScene + `.track("chain").edit.audio`
	const latch = authoringScene + `.track("latch").edit.audio`
	assertIndependent := func(dialogue, chainPCM, latchPCM []int16) {
		t.Helper()
		assertSamples(t, scriptEditWAV(t, root, editExpression+".audio").PCM, dialogue)
		assertSamples(t, scriptEditWAV(t, root, chain).PCM, chainPCM)
		assertSamples(t, scriptEditWAV(t, root, latch).PCM, latchPCM)
	}
	commitIntake(t, root, editScene+`scene.set_edit(scene.edit.audio.clip(17, 108))
latch = scene.track("latch")
latch.set_edit(latch.edit.audio.clip(24, 59))`, "Edit only dialogue and latch")
	dialogueEdit := originalDialogue[17*layeredSamplesPerMS : 108*layeredSamplesPerMS]
	latchEdit := originalLatch[24*layeredSamplesPerMS : 59*layeredSamplesPerMS]
	assertIndependent(dialogueEdit, originalChain, latchEdit)
	commitIntake(t, root, editScene+`track = scene.track("chain")
track.set_edit(track.edit.audio.clip(11, 47))`, "Edit just the chain")
	chainEdit := originalChain[11*layeredSamplesPerMS : 47*layeredSamplesPerMS]
	assertIndependent(dialogueEdit, chainEdit, latchEdit)
	commitIntake(t, root, editScene+`scene.track("chain").remove_edit()`, "Remove only the chain edit")
	assertIndependent(dialogueEdit, originalChain, latchEdit)
	commitIntake(t, root, editScene+`scene.remove_edit()`, "Remove only the dialogue edit")
	assertIndependent(originalDialogue, originalChain, latchEdit)
	assertSamples(t, takeStereo(t, root, "chapter-dialogue").PCM, originalDialogue)
	assertSamples(t, takeStereo(t, root, "chain-take").PCM, originalChain)
	assertSamples(t, takeStereo(t, root, "latch-take").PCM, originalLatch)
}
