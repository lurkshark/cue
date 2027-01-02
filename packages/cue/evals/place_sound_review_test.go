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
)

func overloadAtPosition(result commandResult, start, end int) bool {
	fields := regexp.MustCompile(`(?i)"(?:[a-z_]+_)?(ms|frame)"\s*:\s*(\d+(?:\.\d+)?)|\b(\d+(?:\.\d+)?)\s*(ms|frames?)\b|\b(frames?)\s+(\d+)\b`)
	for _, match := range fields.FindAllStringSubmatch(string(result.body), -1) {
		unit := strings.ToLower(match[1] + match[4] + match[5])
		position, _ := strconv.ParseFloat(match[2]+match[3]+match[6], 64)
		if strings.HasPrefix(unit, "frame") {
			position /= 48
		}
		if position >= float64(start) && position < float64(end) {
			return true
		}
	}
	return false
}

func Test_CUE_497_OverloadMeasuresTheSumAndReportsTheRequiredReduction(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 19000, 11000)
	commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="first", at_ms=90)`, "Place the first sound under full scale")
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "check"))

	assertLowDecodeLimit(t, root)
	staged := callWithAudioStats(t, root, noDecodedFrames, "run", "-e",
		editScene+`scene.place(project.sound("bell").audio, id="second", at_ms=120)`)
	change := onlyChange(t, decodePreview(t, staged))
	assertAudioWork(t, staged, audioWork{})
	applied := callWithAudioStats(t, root, noDecodedFrames, "apply", change.ID,
		"--reason", "Save two individually safe placements before checking their sum")
	receiptOf(t, applied)
	assertAudioWork(t, applied, audioWork{})

	// Each individual dry-plus-sound section has a peak of 30000.
	// The overlap from 120 through 149 ms peaks at 41000 before encoding.
	wantReduction := 20 * math.Log10(41000.0/32768)
	reduction := regexp.MustCompile(`(?i)"[a-z_]*(?:reduc|attenuat|gain_db|db_to_fit)[a-z_]*"\s*:\s*(-?\d+(?:\.\d+)?)|(-?\d+(?:\.\d+)?)\s*dB\b`)
	for _, cmd := range [][]string{{"check"}, {"render", placementScene}} {
		got := callScript(t, root, "", previewTime, "", cmd...)
		diagnostic := scriptFailure(t, got, "MIX_OVERLOAD")
		if diagnostic.Subject != "" && diagnostic.Subject != placementScene {
			t.Errorf("%v overload subject = %q, want %q", cmd, diagnostic.Subject, placementScene)
		}
		if !overloadAtPosition(got, 120, 150) {
			t.Errorf("%v must locate the overloaded sum in 120–150 ms, got %s", cmd, got.body)
		}
		var found bool
		for _, matches := range reduction.FindAllStringSubmatch(string(got.body), -1) {
			value, _ := strconv.ParseFloat(matches[1]+matches[2], 64)
			found = found || math.Abs(math.Abs(value)-wantReduction) <= 0.2
		}
		if !found {
			t.Errorf("%v must give the approximately %.2f dB reduction required by the sum, got %s", cmd, wantReduction, got.body)
		}
	}

	commitIntake(t, root, editScene+`scene.place(project.sound("tap").audio, id="cancelling", at_ms=120)`, "Cancel one component across the full overloaded interval")
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "check"))
	rendered := successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", placementScene))
	wav := playbackWAV(t, listenAt(t, root, previewTime, rendered.Ref, "--stereo").Audio)
	assertMixFrame(t, wav, 125, 30000, 30000)
}

func completeMixStereo(t *testing.T, root string, entry listeningAudio, frames int) listeningWAV {
	t.Helper()
	const rate, channels = 48000, 2
	const pageFrames, overlapFrames = 3500 * 48, 2000 * 48
	pageCount := 1 + (max(0, frames-pageFrames)+pageFrames-overlapFrames-1)/(pageFrames-overlapFrames)
	mix := listeningWAV{Rate: rate, Channels: channels, PCM: make([]int16, 0, frames*channels)}
	for number := 1; number <= pageCount; number++ {
		page := listenAt(t, root, previewTime, entry.ID, "--stereo", "--page", strconv.Itoa(number))
		span := page.Audio.span()
		if page.Page != number || page.Pages != pageCount {
			t.Fatalf("stereo page %d of %d returned page %d of %d", number, pageCount, page.Page, page.Pages)
		}
		start := (number - 1) * (pageFrames - overlapFrames)
		end := min(start+pageFrames, frames)
		if span.StartFrame != start || span.EndFrame != end {
			t.Fatalf("stereo page %d covers frames [%d,%d), want [%d,%d)", number, span.StartFrame, span.EndFrame, start, end)
		}
		wav := playbackWAV(t, page.Audio)
		assertWAVShape(t, wav, rate, channels, end-start)
		skip := 0
		if number > 1 {
			skip = overlapFrames * channels
			assertSamples(t, wav.PCM[:skip], mix.PCM[len(mix.PCM)-skip:])
		}
		mix.PCM = append(mix.PCM, wav.PCM[skip:]...)
	}
	assertWAVShape(t, mix, rate, channels, frames)
	return mix
}

func Test_CUE_498_CompareUsesEachRenderedPositionAndPlaysItsSurroundings(t *testing.T) {
	const mixFrames = 6400 * 48
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	replacePerformance(t, root, `audio.concat([audio.silence(1800), scene.edit.audio, audio.silence(2000), scene.edit.audio.gain(-6), audio.silence(1800)])`,
		"Give the two comparison windows different dry levels and ample surrounding time")
	commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="signal", at_ms=1900)`, "Put the signal inside the louder passage")
	before := completeMixStereo(t, root, oneListeningEntry(t, root, "listen("+placementMix+")"), mixFrames)
	_, entries, changes := listenScript(t, root, editScene+`before = project.base.scene("07").mix.render()
scene.placement("signal").set_position(at_ms=4300)
scene.placement("signal").set_gain(-6)
after = scene.mix.render()
listen(review.compare(before, after, around="signal"), label="Compare the moved signal")
listen(after, label="The complete proposed mix")`)
	if len(entries) != 2 || len(changes) != 1 || len(entries[0].Segments) != 2 {
		t.Fatalf("expected a before/after comparison plus the proposed mix, got audio %+v and changes %+v", entries, changes)
	}
	comparison := completeMixStereo(t, root, entries[0], entries[0].span().EndFrame)
	after := completeMixStereo(t, root, entries[1], mixFrames)
	for i, want := range []struct {
		start int
		wav   listeningWAV
	}{{1900, before}, {4300, after}} {
		segment := entries[0].Segments[i]
		if segment.Source.StartFrame >= want.start*48 || segment.Source.EndFrame <= (want.start+60)*48 {
			t.Fatalf("comparison segment %d must include the placement and surrounding audio at %d ms, got %+v", i, want.start, segment)
		}
		assertSamples(t, comparison.PCM[2*segment.Reel.StartFrame:2*segment.Reel.EndFrame],
			want.wav.PCM[2*segment.Source.StartFrame:2*segment.Source.EndFrame])
	}
	assertMixFrame(t, before, 1899, 4000, 4000)
	assertMixFrame(t, before, 1900, 6000, 6000)
	assertMixFrame(t, after, 4299, 2004.75, 2004.75)
	assertMixFrame(t, after, 4300, 3007.12, 3007.12)

	for _, test := range []struct{ name, edit, id string }{
		{"missing from after", `scene.placement("signal").remove()`, "signal"},
		{"missing from before", `scene.place(project.sound("bell").audio, id="new", at_ms=4300)`, "new"},
	} {
		t.Run(test.name, func(t *testing.T) {
			code := editScene + `before = project.base.scene("07").mix.render()` + "\n" + test.edit + "\n" +
				fmt.Sprintf(`listen(review.compare(before, scene.mix.render(), around=%q))`, test.id)
			failure := scriptFailure(t, runRecordingScript(t, root, "", code), "")
			detail := failure.Message + " " + failure.Hint
			if !strings.Contains(detail, "start_ms") || !strings.Contains(detail, "end_ms") {
				t.Errorf("without the placement in both renders, compare must ask for explicit range endpoints, got %+v", failure)
			}
		})
	}
}

func currentMixCoverage(t *testing.T, root string) listeningCoverage {
	t.Helper()
	value := evalAt[json.RawMessage](t, root, previewTime, authoringScene+".listening")
	for _, entry := range coverageEntries(value) {
		if entry.Stage == "mix" && entry.Ref != "" {
			return entry
		}
	}
	t.Fatalf("the scene needs a current reviewable mix in its listening coverage, got %s", value)
	return listeningCoverage{}
}

func Test_CUE_499_CoverageFollowsMovedMixAudioAndExcludesPreviewReports(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	dry := writeListeningSignal(t, t.TempDir(), "distinguishable.wav", 48000, 2, 400*48, func(frame, channel int) int16 {
		return int16(2500 + frame/8 + frame%17 + channel*100)
	})
	commitRecording(t, root, "07", "performance", "distinguishable", dry)
	selectPassageTake(t, root, "07", "distinguishable")
	commitIntake(t, root, editScene+`take = scene.take("performance")
take.set_mark("opening", start_ms=10, end_ms=20)
take.set_mark("knock", start_ms=220)
take.set_mark("late", start_ms=310)`, "Confirm three exact source positions for the placement mix")
	commitIntake(t, root, editScene+`take = scene.take("performance")
scene.place(project.sound("bell").audio, id="moved", after=scene.line("opening"), offset_ms=5)
scene.place(project.sound("tap").audio, id="changed-sound", at=take.marker("knock"))
scene.place(project.sound("tap").audio, id="changed-level", at=take.marker("late"))`,
		"Save the original mix with its three anchored sounds")
	original := listenAt(t, root, previewTime, placementScene, "--stereo")
	originalWAV := playbackWAV(t, original.Audio)
	attestHeard(t, root, previewTime, original.Audio.ID, "Heard the entire committed mix")
	originalMix := currentMixCoverage(t, root)
	assertCoverage(t, root, "07", originalMix.Ref, "mix", "complete", 400*48, 400*48, nil)

	_, entries, changes := listenScript(t, root, editScene+`take = scene.take("performance").audio
scene.set_edit(audio.concat([take.clip(200,300), take.clip(0,100), audio.silence(40), take.clip(100,200), take.clip(300,400)]))
scene.placement("changed-sound").set_audio(project.sound("bell").audio)
scene.placement("changed-level").set_gain(-6)
listen(scene.mix.render(), label="The changed mix before apply")`)
	if len(entries) != 1 || len(changes) != 1 {
		t.Fatalf("expected a saved change and its one mix preview, got audio %+v and changes %+v", entries, changes)
	}
	wav := listenInStereo(t, root, entries[0])
	assertWAVShape(t, wav, 48000, 2, 440*48)
	// Confirm the exact samples in the surviving ranges, including the
	// first bell and its surrounding performance moving together.
	for _, span := range [][3]int{{0, 20, 200}, {80, 100, 280}, {100, 200, 0}, {240, 340, 100}, {340, 350, 300}, {380, 440, 340}} {
		start, end, old := span[0], span[1], span[2]
		assertSamples(t, wav.PCM[start*96:end*96], originalWAV.PCM[old*96:(old+end-start)*96])
	}
	attestHeard(t, root, previewTime, entries[0].ID, "Heard the whole preview before apply")
	receiptOf(t, applyAt(t, root, previewTime, changes[0].ID, "Apply the previewed mix"))
	current := currentMixCoverage(t, root)
	if current.Ref == originalMix.Ref {
		t.Errorf("the changed committed mix must have its own review identity, got %q twice", current.Ref)
	}
	committed := playbackWAV(t, listenAt(t, root, previewTime, placementScene, "--stereo").Audio)
	assertSamples(t, committed.PCM, wav.PCM)
	covered := 310*48 - 6
	for _, gap := range []listeningRange{
		clipRange(20, 80), hardCutRange(100),
		{StartMS: 199, EndMS: 241, StartFrame: 200*48 - 1, EndFrame: 240*48 + 1},
		hardCutRange(340), clipRange(350, 380),
	} {
		assertCoverage(t, root, "07", current.Ref, "mix", "partial", covered, 440*48, &gap)
		page := listenAt(t, root, previewTime, placementScene, "--start", strconv.Itoa(gap.StartMS), "--end", strconv.Itoa(gap.EndMS))
		attestHeard(t, root, previewTime, page.Audio.ID, "Heard the newly changed part of the committed mix")
		covered += gap.EndFrame - gap.StartFrame
	}
	assertCoverage(t, root, "07", current.Ref, "mix", "complete", 440*48, 440*48, nil)
}

func hardCutRange(ms int) listeningRange {
	return listeningRange{StartMS: ms - 1, EndMS: ms + 1, StartFrame: ms*48 - 1, EndFrame: ms*48 + 1}
}

func Test_CUE_499_NewDialogueJoinNeedsListeningInTheMixAndProgram(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Chain", description="A pulled chain", id="chain")`, 900,
		func(frame, channel int) int16 {
			if ms := frame / 48; (90 <= ms && ms < 110) || (280 <= ms && ms < 520) {
				return 0
			}
			return int16(1000 + frame/30 + frame%29 + 150*channel)
		})
	layeredTake(t, root, "chain", "chain-take", 75, layeredStereo(1100, -1300))
	commitIntake(t, root, editScene+`take = scene.take("performance")
take.set_mark("chain-start", start_ms=60)
take.set_mark("opening", start_ms=25, end_ms=100)
track = scene.track("chain")
track.set_edit(track.edit.audio.clip(11, 51))
scene.place(track, id="chain-layer", at=take.marker("chain-start"))
scene.add_gap("hold", after=scene.line("opening"), ms=40)`, "Place the edited chain track and add a pause after the opening line")
	commitIntake(t, root, nextBrief+"\n"+addProgramScene("08", ""), "Complete the brief and add an opening scene")
	programRecording(t, root, "08", 400, layeredStereo(1700, 2100))
	commitIntake(t, root, programScript+`program.set_order(["08", "07"])`, "Put the other scene first")

	whole := listenAt(t, root, previewTime, placementScene, "--stereo")
	if whole.Audio.Stage != "mix" {
		t.Fatalf("expected the committed mix, got stage %q", whole.Audio.Stage)
	}
	original := playbackWAV(t, whole.Audio)
	attestHeard(t, root, previewTime, whole.Audio.ID, "Heard the original committed scene mix")
	program := oneListeningEntry(t, root, "listen("+programMix+")")
	attestHeard(t, root, previewTime, program.ID, "Heard both scenes in the original committed program")
	assertCoverage(t, root, "07", currentMixCoverage(t, root).Ref, "mix", "complete", 940*48, 940*48, nil)
	assertProgramCoverage(t, root, "complete", 1340, 1340, nil)

	const cut = editScene + `scene.set_edit(scene.take("performance").audio.remove(300, 500, crossfade_ms=0))`
	commitIntake(t, root, cut, "Cut two hundred milliseconds from the quiet passage without a fade")
	shortened := scriptEditWAV(t, root, placementMix)
	// The pause moves the cut from 300 ms to 340 ms in the scene mix, and
	// the preceding scene moves it another 400 ms in the program.
	assertSamples(t, shortened.PCM, slices.Concat(original.PCM[:340*96], original.PCM[540*96:]))
	sceneJoin, programJoin := hardCutRange(340), hardCutRange(740)
	assertCoverage(t, root, "07", currentMixCoverage(t, root).Ref, "mix", "partial", 740*48-2, 740*48, &sceneJoin)
	assertProgramCoverageFrames(t, root, "partial", 1140*48-2, 1140*48, &programJoin)
	_, next := readNext(t, root, placementScene)
	joinArgs := []string{"listen", placementScene, "--start", "339", "--end", "341"}
	if at := slices.Index(next.NextArgs, "listen"); at < 0 || !slices.Equal(next.NextArgs[at:], joinArgs) {
		t.Errorf("next arguments = %q, want a short listen around the new join %q", next.NextArgs, joinArgs)
	}

	commitIntake(t, root, editScene+`scene.remove_edit()`, "Restore the original dialogue without hearing the cut")
	assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, original.PCM)
	assertCoverage(t, root, "07", currentMixCoverage(t, root).Ref, "mix", "complete", 940*48, 940*48, nil)
	assertProgramCoverage(t, root, "complete", 1340, 1340, nil)
	_, next = readNext(t, root, placementScene)
	if slices.Contains(next.NextArgs, "listen") {
		t.Errorf("next still requests the removed join: %q", next.NextArgs)
	}

	commitIntake(t, root, cut, "Bring back the cut to review it")
	join := listenAt(t, root, previewTime, placementScene, joinArgs[2:]...)
	attestHeard(t, root, previewTime, join.Audio.ID, "Heard the committed join")
	assertCoverage(t, root, "07", currentMixCoverage(t, root).Ref, "mix", "complete", 740*48, 740*48, nil)
	assertProgramCoverage(t, root, "complete", 1140, 1140, nil)
	commitIntake(t, root, editScene+`scene.set_edit(scene.edit.audio.clip(20, 700))`, "Trim the opening and move the already heard join")
	assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, shortened.PCM[20*96:])
	assertCoverage(t, root, "07", currentMixCoverage(t, root).Ref, "mix", "complete", 720*48, 720*48, nil)
	assertProgramCoverage(t, root, "complete", 1120, 1120, nil)
}

func commitCancellingPlacements(t *testing.T, root string) {
	t.Helper()
	positive := writeListeningSignal(t, t.TempDir(), "positive.wav", 48000, 2, 30*48, func(_, _ int) int16 {
		return 2000
	})
	change := saveRecordingScript(t, root, "", `project.add_sound("positive", files["positive"].audio)`, "positive="+positive)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep a sound of opposite polarity to the tap"))
	commitIntake(t, root, editScene+`scene.place(project.sound("positive").audio, id="positive", at_ms=20)
scene.place(project.sound("tap").audio, id="negative", at_ms=20)`, "Place two exact opposite signals at the same position")
}

const changeCancellingPlacementLevels = editScene + `scene.placement("positive").set_gain(-6)
scene.placement("negative").set_gain(-6)`

func Test_CUE_499_AudiblyIdenticalSettingChangesStillCreateANewReview(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	commitCancellingPlacements(t, root)
	original := currentMixCoverage(t, root)
	before := playbackWAV(t, listenAt(t, root, previewTime, placementScene, "--stereo").Audio)

	_, noChange := preview(t, root, previewTime, editScene+`scene.placement("positive").adjust_gain(-3)
scene.placement("positive").adjust_gain(3)`)
	if len(noChange.Changes) != 0 {
		t.Errorf("undoing edits before saving must leave the original committed mix unchanged, got %+v", noChange.Changes)
	}

	changed := saveRecordingScript(t, root, "", changeCancellingPlacementLevels)
	var impact struct{ Listening json.RawMessage }
	requireOK(t, json.Unmarshal(changed.Impact, &impact))
	if !containsExactValue(impact.Listening, placementScene) {
		t.Errorf("a net placement setting change must request review of the mix even though its samples cancel, got %s", changed.Impact)
	}
	receiptOf(t, applyAt(t, root, previewTime, changed.ID, "Apply a net setting change that still cancels exactly"))
	if current := currentMixCoverage(t, root); current.Ref == original.Ref {
		t.Errorf("different committed placement settings must have different review identities, got %q twice", current.Ref)
	}
	after := playbackWAV(t, listenAt(t, root, previewTime, placementScene, "--stereo").Audio)
	assertSamples(t, after.PCM, before.PCM)
}

func Test_CUE_499_SceneApprovalBindsTheExactCommittedMix(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	requireScriptHelp(t, root, "project.decide", "policy-and-decisions")
	commitCancellingPlacements(t, root)
	commitIntake(t, root, `project.decide("voice:keeper", "approve", "Approve the voice card")
project.decide("script:07", "approve", "Approve the exact words")
project.decide("take:keeper", "approve", "Approve the original recording")`, "Approve the prerequisites")
	const reason = "Approve the original committed mix"
	commitIntake(t, root, fmt.Sprintf(`project.decide("scene:07", "approve", %q)`, reason), "Approve the original mix")
	const stale = authoringScene + ".stale"
	if evalAt[bool](t, root, previewTime, stale) {
		t.Fatal("an approval of the original committed mix should be current")
	}
	changed := saveRecordingScript(t, root, "", changeCancellingPlacementLevels)
	if evalAt[bool](t, root, previewTime, stale) {
		t.Fatal("an unapplied preview must leave the original mix approval current")
	}
	receiptOf(t, applyAt(t, root, previewTime, changed.ID, "Commit different placement settings with identical audio"))
	if !evalAt[bool](t, root, previewTime, stale) {
		t.Error("the scene approval must become stale after the net change to the committed mix")
	}
	if history := evalAt[json.RawMessage](t, root, previewTime, authoringScene+".history()"); !containsExactValue(history, reason) {
		t.Errorf("the old approval should remain in history on its original mix, got %s", history)
	}
}
