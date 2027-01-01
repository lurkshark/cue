package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

type passageMark struct {
	Name string
	passageRange
}

type gapPosition struct {
	Timing  string
	Start   *int `json:"start_ms"`
	Planned *int `json:"planned_start_ms"`
}

type passageGap struct {
	Planned      *int `json:"planned_ms"`
	Actual       *int `json:"actual_ms"`
	Effect, Line gapPosition
}

func intPassageEqual(got *int, want int) bool { return got != nil && *got == want }

func Test_CUE_471_GapUsesSignedDistancesAndDistinguishesEvidence(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", `
scene.effect("bell", description="A cue with two equally near attacks", id="bell", at_ms=700)
scene.effect("latch", description="A cue with no nearby attack", id="latch", at_ms=3300)
`)
	path := writeListeningSignal(t, t.TempDir(), "attacks.wav", 48000, 2, 48*4500, func(frame, channel int) int16 {
		ms := frame / 48
		if ms >= 500 && ms < 570 || ms >= 900 && ms < 980 || ms >= 2210 && ms < 2270 {
			return passageTone(frame, 470, 9000)
		}
		return 0
	})
	commitRecording(t, root, "07", "performance", "gaps", path)
	const gap = `review.gap(project.scene("07"), %q, "opening")`
	before := evalAt[passageGap](t, root, previewTime, fmt.Sprintf(gap, "bell"))
	if before.Planned != nil || before.Actual != nil ||
		before.Line.Planned != nil || before.Line.Start != nil || before.Line.Timing != "unknown" ||
		!intPassageEqual(before.Effect.Planned, 700) || !intPassageEqual(before.Effect.Start, 500) || before.Effect.Timing != "estimated" {
		t.Errorf("gap must choose the earlier equally near attack and keep the unevidenced line unknown, got %+v", before)
	}
	far := evalAt[passageGap](t, root, previewTime, fmt.Sprintf(gap, "latch"))
	if !intPassageEqual(far.Effect.Planned, 3300) || far.Effect.Start != nil || far.Effect.Timing != "unknown" || far.Actual != nil {
		t.Errorf("an attack farther than 1000 ms cannot be evidence, got %+v", far)
	}
	commitIntake(t, root, `project.take("gaps").set_mark("opening", start_ms=910, end_ms=960)`, "Confirm the line on this take")
	confirmedLine := evalAt[passageGap](t, root, previewTime, fmt.Sprintf(gap, "bell"))
	if !intPassageEqual(confirmedLine.Actual, 410) || !intPassageEqual(confirmedLine.Line.Start, 910) || confirmedLine.Line.Timing != "confirmed" || confirmedLine.Effect.Timing != "estimated" {
		t.Errorf("an estimated effect starting before the confirmed line should give +410 ms, got %+v", confirmedLine)
	}
	commitIntake(t, root, `project.take("gaps").set_mark("bell", start_ms=985)`, "Confirm the sound on this take")
	confirmedBoth := evalAt[passageGap](t, root, previewTime, fmt.Sprintf(gap, "bell"))
	if !intPassageEqual(confirmedBoth.Actual, -75) || !intPassageEqual(confirmedBoth.Effect.Start, 985) || confirmedBoth.Effect.Timing != "confirmed" {
		t.Errorf("a confirmed effect starting after the line should give -75 ms, got %+v", confirmedBoth)
	}

	for _, invalid := range []string{
		`review.gap(project.scene("07"), "opening", "bell")`,
		`review.gap(project.scene("07"), "missing-effect", "opening")`,
	} {
		scriptFailure(t, callScript(t, root, "", previewTime, "", "eval", invalid), "")
	}
}

func Test_CUE_471_PlannedGapKeepsItsSignAndIsIndependentOfEvidence(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", `
scene.say(voice, "The boat has left.", id="timed", at_ms=600)
scene.effect("boom", description="After the timed line", id="after", at_ms=850)
scene.effect("tap", description="Before the timed line", id="before", at_ms=100)
`)
	for _, want := range []struct {
		effect  string
		planned int
	}{{"before", 500}, {"after", -250}} {
		code := fmt.Sprintf(`review.gap(project.scene("07"), %q, "timed")`, want.effect)
		got := evalAt[passageGap](t, root, previewTime, code)
		if !intPassageEqual(got.Planned, want.planned) || got.Actual != nil ||
			got.Effect.Start != nil || got.Line.Start != nil || got.Effect.Timing != "unknown" || got.Line.Timing != "unknown" {
			t.Errorf("the planned distance for %s is %d ms and has no actual evidence: %+v", want.effect, want.planned, got)
		}
	}
}

func Test_CUE_472_MarksStayOnTheExactTakeAndRejectOutsidePositions(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	inputs := t.TempDir()
	first, _ := recordingWAV(t, inputs, "first.wav", 2, 48*1200, 8000)
	second, _ := recordingWAV(t, inputs, "second.wav", 2, 48*720, 11000)
	commitRecording(t, root, "07", "performance", "first", first)
	commitRecording(t, root, "07", "performance", "second", second)
	result := passageReports(t, root, `take = project.take("first")
take.set_mark("opening", start_ms=220, end_ms=580)
take.set_mark("knock", start_ms=1140)
report(take.marker("opening"))
report(take.marker("knock"))
report(project.take("second").marks)`)
	marks := []passageMark{{"opening", passageRange{220, 580}}, {"knock", passageRange{1140, 1140}}}
	for i, want := range marks {
		if got := passageReport[passageMark](t, result, i); got != want {
			t.Errorf("staged marker %d = %+v, want %+v", i, got, want)
		}
	}
	if other := passageReport[[]passageMark](t, result, 2); len(other) != 0 {
		t.Errorf("another take shared the staged marks: %+v", other)
	}
	if got := evalAt[[]passageMark](t, root, previewTime, `project.take("first").marks`); len(got) != 0 {
		t.Fatalf("marks were committed before apply: %+v", got)
	}
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, result).ID, "Save the line and the named event on the first take"))
	for _, expr := range []string{
		`project.take("first").marks`,
		`[project.take("first").marker("opening"), project.take("first").marker("knock")]`,
	} {
		reopened := evalValue[[]passageMark](t, callInNewProcess(t, root, previewTime, "eval", expr))
		if len(reopened) != len(marks) || !slices.Contains(reopened, marks[0]) || !slices.Contains(reopened, marks[1]) {
			t.Errorf("marks after restarting = %+v, want %+v", reopened, marks)
		}
	}
	selectPassageTake(t, root, "07", "second")
	if got := evalAt[[]passageMark](t, root, previewTime, selectedPerformance+".marks"); len(got) != 0 {
		t.Errorf("selecting another take carried over marks: %+v", got)
	}
	commitIntake(t, root, selectedPerformance+`.set_mark("opening", start_ms=18, end_ms=80)`, "Confirm the alternative's different line timing")
	if got := evalAt[passageMark](t, root, previewTime, `project.take("first").marker("opening")`); got != marks[0] {
		t.Errorf("marking the alternative changed the first take: %+v", got)
	}
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	for _, args := range []string{`"opening", start_ms=600, end_ms=721`, `"knock", start_ms=-1`, `"knock", start_ms=720`, `"opening", start_ms=200, end_ms=190`} {
		scriptFailure(t, runRecordingScript(t, root, "", selectedPerformance+".set_mark("+args+")"), "")
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
}

func selectPassageTake(t *testing.T, root, scene, take string) {
	t.Helper()
	commitIntake(t, root, fmt.Sprintf(`project.scene(%q).select_take("performance", project.take(%q))`, scene, take), "Select the comparison recording")
}

type finalPauseReport struct {
	Cue, Status, Evidence string
	Requested             int      `json:"requested_ms"`
	Available             *int     `json:"available_ms"`
	ListenArgs            []string `json:"listen_args"`
}

func finalPauseIn(t *testing.T, result commandResult, take string) *finalPauseReport {
	t.Helper()
	var report struct {
		Jobs []struct {
			Job, Take string
			Pause     *finalPauseReport `json:"final_pause"`
		}
	}
	requireOK(t, json.Unmarshal(result.body, &report))
	for _, entry := range report.Jobs {
		if entry.Job == "performance" {
			if entry.Take != take {
				t.Errorf("check used %q instead of selected take %q", entry.Take, take)
			}
			return entry.Pause
		}
	}
	t.Fatalf("missing performance job in %s", result.body)
	return nil
}

func checkPassage(t *testing.T, root string) commandResult {
	t.Helper()
	return callScript(t, root, "", previewTime, "", "check", "scene:07")
}

func pauseRecording(t *testing.T, name string, lengthMS, lastSoundEndMS int) string {
	t.Helper()
	return writeListeningSignal(t, t.TempDir(), name, 48000, 2, 48*lengthMS, func(frame, channel int) int16 {
		ms := frame / 48
		if ms >= 230 && ms < 620 || ms >= 1000 && ms < lastSoundEndMS {
			return passageTone(frame, 540, 9000-3000*channel)
		}
		return 0
	})
}

const closingPauseSetup = `
scene.pause(600, id="breath")
scene.music("chord", description="Music lies between the two pauses", id="middle-score", duration_ms=300)
scene.pause(1000, id="hold")
scene.music("notes", description="Music follows the last pause", id="last-score", duration_ms=300)
`

func Test_CUE_473_FinalPauseUsesTheSelectedTakeAndConsecutivePauses(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", closingPauseSetup)
	path := pauseRecording(t, "selected.wav", 2500, 1400)
	other := pauseRecording(t, "other.wav", 2500, 2080)
	commitRecording(t, root, "07", "performance", "selected", path)
	commitRecording(t, root, "07", "performance", "other", other)
	for _, fixture := range []struct {
		take      string
		available int
	}{{"selected", 1100}, {"other", 420}} {
		if fixture.take == "other" {
			selectPassageTake(t, root, "07", fixture.take)
		}
		result := checkPassage(t, root)
		successJSON[json.RawMessage](t, result)
		pause := finalPauseIn(t, result, "take:"+fixture.take)
		if pause == nil || pause.Cue != "breath" || pause.Requested != 1600 || pause.Available == nil || absPassageMS(*pause.Available-fixture.available) > 10 {
			t.Errorf("expected 1600 ms requested across music and %d ms recorded quiet on %s, got %s", fixture.available, fixture.take, result.body)
		}
	}
}

func Test_CUE_473_FinalPauseOmittedForLayeredDamagedAndNonterminalScenes(t *testing.T) {
	for _, tc := range []struct{ name, strategy, cues string }{
		{"layered", "layered-scene@2", `scene.pause(1500, id="hold")`},
		{"damaged", "integrated-scene@2", closingPauseSetup},
		{"following ambience", "integrated-scene@2", closingPauseSetup + `scene.ambience("wind", description="Wind at the end", id="wind", duration_ms=300)`},
		{"following dialogue", "integrated-scene@2", closingPauseSetup + `scene.say(voice, "I am still here.", id="after-hold")`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := recordingProject(t, tc.strategy, "\n"+tc.cues+"\n")
			path := pauseRecording(t, "local.wav", 2500, 1400)
			commitRecording(t, root, "07", "performance", "performance", path)
			if tc.name == "damaged" {
				data, err := os.ReadFile(path)
				requireOK(t, err)
				for _, retained := range findRetainedAudio(t, root, data) {
					requireOK(t, os.WriteFile(retained, []byte("damaged"), 0o600))
				}
			}
			result := checkPassage(t, root)
			if tc.name == "damaged" {
				scriptFailure(t, result, "RECORDING_CHECK_FAILED")
			} else {
				successJSON[json.RawMessage](t, result)
			}
			if pause := finalPauseIn(t, result, "take:performance"); pause != nil {
				t.Errorf("unexpected final pause for %s: %s", tc.name, result.body)
			}
		})
	}
}

func Test_CUE_474_FinalPauseUsesThresholdAndPrefersAMarkOverMeasuredOrTranscriptTiming(t *testing.T) {
	for _, tc := range []struct {
		name      string
		lastSound int
		status    string
		available int
	}{
		{"below half", 1720, "short", 780},
		{"at half", 1700, "met", 800},
		{"no final quiet", 2500, "unclear", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := recordingProject(t, "integrated-scene@2", closingPauseSetup)
			path := pauseRecording(t, "closing.wav", 2500, tc.lastSound)
			commitRecording(t, root, "07", "performance", "ending", path)
			result := checkPassage(t, root)
			pause := finalPauseIn(t, result, "take:ending")
			if pause == nil || pause.Status != tc.status || tc.available > 0 && !intPassageEqual(pause.Available, tc.available) ||
				tc.available == 0 && pause.Available != nil {
				t.Errorf("wanted status %s with %d ms measurable quiet, got %s", tc.status, tc.available, result.body)
			}
		})
	}

	root := recordingProject(t, "integrated-scene@2", closingPauseSetup)
	path := pauseRecording(t, "closing.wav", 2500, 1400)
	commitRecording(t, root, "07", "performance", "ending", path)
	commitIntake(t, root, selectedPerformance+`.set_transcript({"segments": [{"start_ms": 1000, "end_ms": 2290, "text": "The lantern is moving."}]})`, "Attach imprecise transcript timing before listening")
	report := checkPassage(t, root)
	if p := finalPauseIn(t, report, "take:ending"); p == nil || p.Status != "met" || !intPassageEqual(p.Available, 1100) {
		t.Errorf("transcript estimates affected the pause calculation: %s", report.body)
	}
	commitIntake(t, root, selectedPerformance+`.set_mark("opening", start_ms=1000, end_ms=1820)`, "Confirm the ending line including its last sound")
	report = checkPassage(t, root)
	if p := finalPauseIn(t, report, "take:ending"); p == nil || p.Evidence != "mark" || p.Status != "short" || !intPassageEqual(p.Available, 680) {
		t.Errorf("a confirmed line must override waveform measurements: %s", report.body)
	}
}

func Test_CUE_475_PauseReportsIncludeTheRealEndingAndPreserveWorkflow(t *testing.T) {
	listeningCache(t)
	for _, tc := range []struct {
		status    string
		lastSound int
	}{{"short", 1990}, {"unclear", 2500}} {
		t.Run(tc.status, func(t *testing.T) {
			root := recordingProject(t, "integrated-scene@2", closingPauseSetup)
			path := pauseRecording(t, "closing.wav", 2500, tc.lastSound)
			commitRecording(t, root, "07", "performance", "ending", path)
			const state = `[project.scene("07").status, project.reports, project.changes]`
			before := evalAt[json.RawMessage](t, root, previewTime, state)
			nextBefore := callScript(t, root, "", previewTime, "", "next")
			// Approvals and issues have separate public ledgers once their authoring steps land.
			for _, ledger := range []string{"project.decisions", "project.issues"} {
				help := callScript(t, root, "", previewTime, "", "help", ledger)
				if help.status == 0 {
					snapshot := evalAt[json.RawMessage](t, root, previewTime, ledger)
					t.Cleanup(func() {
						assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, ledger), snapshot)
					})
				}
			}
			result := checkPassage(t, root)
			successJSON[json.RawMessage](t, result)
			pause := finalPauseIn(t, result, "take:ending")
			if pause == nil || pause.Status != tc.status || len(pause.ListenArgs) < 2 || pause.ListenArgs[0] != "listen" {
				t.Fatalf("a %s advisory must provide a playable range, got %s", tc.status, result.body)
			}
			page := decodeListeningPage(t, callScript(t, root, "", previewTime, "", pause.ListenArgs...))
			span := page.Audio.span()
			if span.EndMS != 2500 || span.EndFrame != 2500*48 || span.StartMS >= 1000 {
				t.Errorf("the excerpt must start before the last event and reach the end of the take, got %+v", span)
			}
			direct := listenAt(t, root, previewTime, "take:ending", "--start", fmt.Sprint(span.StartMS), "--end", "2500")
			assertSamples(t, playbackWAV(t, page.Audio).PCM, playbackWAV(t, direct.Audio).PCM)
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, state), before)
			nextAfter := callScript(t, root, "", previewTime, "", "next")
			if nextAfter.status != nextBefore.status || nextAfter.projectIdentity != nextBefore.projectIdentity ||
				!strings.Contains(string(result.body), "usable") {
				t.Errorf("pause advisory changed readiness or revision: %s -> %s", nextBefore.body, nextAfter.body)
			}
			assertEqualJSON(t, nextAfter.body, nextBefore.body)
		})
	}
}
