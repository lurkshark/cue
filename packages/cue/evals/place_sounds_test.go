package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

const (
	placementScene = "scene:07"
	placementMix   = authoringScene + ".mix.render()"
)

func placementFixture(t *testing.T, strategy string, dryLevel, soundLevel int16) string {
	t.Helper()
	listeningCache(t)
	root := recordingProject(t, strategy, `scene.effect("knock", description="A knock at the door", id="knock")`)
	dir := t.TempDir()
	dry := writeListeningSignal(t, dir, "performance.wav", 48000, 2, 48*400, func(_, _ int) int16 {
		return dryLevel
	})
	bell := writeListeningSignal(t, dir, "bell.wav", 48000, 2, 48*60, func(_, _ int) int16 {
		return soundLevel
	})
	tap := writeListeningSignal(t, dir, "tap.wav", 48000, 2, 48*30, func(_, _ int) int16 {
		return -soundLevel
	})
	commitRecording(t, root, "07", "performance", "keeper", dry)
	change := saveRecordingScript(t, root, "", `project.add_sound("bell", files["bell"].audio)
project.add_sound("tap", files["tap"].audio)`, "bell="+bell, "tap="+tap)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep two synthetic sounds for placement"))
	return root
}

func placementStart(t *testing.T, root, id string) int {
	t.Helper()
	return evalAt[int](t, root, previewTime, fmt.Sprintf(`%s.placement(%q).start_ms`, authoringScene, id))
}

func placementIDs(t *testing.T, root, collection string) []string {
	t.Helper()
	return evalAt[[]string](t, root, previewTime, "[item.id for item in "+authoringScene+"."+collection+"]")
}

func assertMixFrame(t *testing.T, wav listeningWAV, ms int, left, right float64) {
	t.Helper()
	for channel, want := range []float64{left, right} {
		frame := ms * 48
		if frame*2+channel >= len(wav.PCM) {
			t.Fatalf("mix must contain a stereo frame at %d ms, got %d frames", ms, len(wav.PCM)/2)
		}
		if got := wav.PCM[frame*2+channel]; math.Abs(float64(got)-want) > 3 {
			t.Errorf("mix at %d ms, channel %d = %d, want %.1f", ms, channel, got, want)
		}
	}
}

func requirePlacementError(t *testing.T, root, code, id string) {
	t.Helper()
	failure := scriptFailure(t, runRecordingScript(t, root, "", editScene+code), "")
	if failure.Subject != id && !strings.Contains(failure.Message, id) {
		t.Errorf("the error must name %q, got %+v", id, failure)
	}
}

func Test_CUE_491_ReusableSoundKeepsItsOwnLevelPanFadesAndTail(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	_, staged := preview(t, root, previewTime, editScene+`bell = project.sound("bell").audio
left = scene.place(bell, id="left", at_ms=20, pan=-1, fade_in_ms=20)
right = scene.place(bell, id="right", at_ms=40, pan=1, gain_db=-6, fade_out_ms=20)
tail = scene.place(bell, id="tail", at_ms=440)
report([left.start_ms, left.end_ms, right.start_ms, right.end_ms, tail.start_ms, tail.end_ms])
report([left.sound, right.sound, tail.sound])`)
	if got := passageReport[[]int](t, staged, 0); !slices.Equal(got, []int{20, 80, 40, 100, 440, 500}) {
		t.Errorf("the three placements must expose their resolved start and end times, got %v", got)
	}
	sounds := passageReport[[]json.RawMessage](t, staged, 1)
	if len(sounds) != 3 {
		t.Fatalf("each of the three placements must report its sound, got %s", sounds)
	}
	for _, got := range sounds {
		if !containsExactValue(got, "bell") && !containsExactValue(got, "sound:bell") {
			t.Errorf("the placement must identify its original library sound, got %s", got)
		}
	}
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, staged).ID, "Place the bell three times"))
	if got := placementIDs(t, root, "placements"); len(got) != 3 || !slices.Contains(got, "left") ||
		!slices.Contains(got, "right") || !slices.Contains(got, "tail") {
		t.Errorf("the scene must list all three occurrences, got %v", got)
	}
	if got := placementIDs(t, root, `placements("bell")`); len(got) != 3 || !slices.Contains(got, "left") ||
		!slices.Contains(got, "right") || !slices.Contains(got, "tail") {
		t.Errorf("filtering by the shared sound must find all three occurrences, got %v", got)
	}
	if got := placementIDs(t, root, `placements("tap")`); len(got) != 0 {
		t.Errorf("filtering by an unused sound must be empty, got %v", got)
	}

	wav := scriptEditWAV(t, root, placementMix)
	assertWAVShape(t, wav, 48000, 2, 500*48)
	assertMixFrame(t, wav, 19, 4000, 4000)
	assertMixFrame(t, wav, 20, 4000, 4000)
	if sample := wav.PCM[30*96]; sample <= 4000 || sample >= 6000 {
		t.Errorf("the left fade must ramp between dry and full signal, got %d", sample)
	}
	rightGain := 2000 * math.Pow(10, -6.0/20)
	assertMixFrame(t, wav, 60, 6000, 4000+rightGain)
	assertMixFrame(t, wav, 80, 4000, 4000+rightGain)
	if sample := float64(wav.PCM[90*96+1]); sample <= 4000 || sample >= 4000+rightGain {
		t.Errorf("the right fade must ramp between full signal and dry, got %.0f", sample)
	}
	assertMixFrame(t, wav, 100, 4000, 4000)
	assertMixFrame(t, wav, 430, 0, 0)
	assertMixFrame(t, wav, 499, 2000, 2000)
}

func Test_CUE_492_EditReplaceAndRemoveOnlyTheNamedPlacement(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	commitIntake(t, root, editScene+`bell = project.sound("bell").audio
scene.place(bell, id="editable", at_ms=40, gain_db=-9)
scene.place(bell, id="sibling", at_ms=140)`, "Commit a pair of placements of the same sound")
	const editable = editScene + `p = scene.placement("editable")` + "\n"
	commitIntake(t, root, editable+`p.adjust_gain(6)`, "Add six decibels to one occurrence")
	wav := scriptEditWAV(t, root, placementMix)
	assertMixFrame(t, wav, 50, 4000+2000*math.Pow(10, -3.0/20), 4000+2000*math.Pow(10, -3.0/20))
	assertMixFrame(t, wav, 150, 6000, 6000)

	commitIntake(t, root, editable+`p.set_gain(-12)
p.set_audio(project.sound("tap").audio)
p.set_position(at_ms=60)`, "Replace one gain, sound and position")
	wav = scriptEditWAV(t, root, placementMix)
	replaced := 4000 - 2000*math.Pow(10, -12.0/20)
	assertMixFrame(t, wav, 50, 4000, 4000)
	assertMixFrame(t, wav, 60, replaced, replaced)
	assertMixFrame(t, wav, 90, 4000, 4000)
	assertMixFrame(t, wav, 150, 6000, 6000)
	if got := placementIDs(t, root, `placements("tap")`); !slices.Equal(got, []string{"editable"}) {
		t.Errorf("the replacement must move only editable to the tap filter, got %v", got)
	}

	before := evalAt[json.RawMessage](t, root, previewTime, authoringScene+".placements")
	requirePlacementError(t, root, `scene.place(project.sound("bell").audio, id="sibling", at_ms=300)`, "sibling")
	requirePlacementError(t, root, `scene.place(project.sound("bell").audio, id="bad-pan", at_ms=300, pan=2)`, "bad-pan")
	requirePlacementError(t, root, `scene.placement("editable").set_position(at_ms=-1)`, "editable")
	requirePlacementError(t, root, `scene.place(project.sound("bell").audio, id="negative-result", at_ms=5, offset_ms=-6)`, "negative-result")
	requirePlacementError(t, root, `scene.placement("sibling").set_position(at_ms=1, after=scene.line("opening"))`, "sibling")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, authoringScene+".placements"), before)

	commitIntake(t, root, editable+`p.remove()`, "Remove only the edited occurrence")
	if got := placementIDs(t, root, "placements"); !slices.Equal(got, []string{"sibling"}) {
		t.Errorf("the sibling must be the only remaining placement, got %v", got)
	}
	wav = scriptEditWAV(t, root, placementMix)
	assertMixFrame(t, wav, 60, 4000, 4000)
	assertMixFrame(t, wav, 150, 6000, 6000)
}

func Test_CUE_492_ReplacementSilencesOnlyItsBoundedDryInterval(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	change := saveRecordingScript(t, root, "", editScene+`scene.place(project.sound("bell").audio, id="replace-line", at_ms=350, offset_ms=10, replace_ms=30)`)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Replace thirty milliseconds of the dry performance"))
	check := callScript(t, root, "", previewTime, "", "check")
	successJSON[json.RawMessage](t, check)
	warnings := strings.ToLower(string(check.body) + string(change.Impact))
	if !strings.Contains(warnings, "dialogue") || !strings.Contains(warnings, "replace-line") {
		t.Errorf("the warning must identify the placement and its possible effect on dialogue, got impact %s and check %s", change.Impact, check.body)
	}
	wav := scriptEditWAV(t, root, placementMix)
	assertWAVShape(t, wav, 48000, 2, 420*48)
	assertMixFrame(t, wav, 359, 4000, 4000)
	assertMixFrame(t, wav, 360, 2000, 2000)
	assertMixFrame(t, wav, 389, 2000, 2000)
	assertMixFrame(t, wav, 390, 6000, 6000)
	assertMixFrame(t, wav, 400, 2000, 2000)

	requirePlacementError(t, root, `scene.place(project.sound("bell").audio, id="longer-than-sound", at_ms=0, replace_ms=61)`, "longer-than-sound")
	requirePlacementError(t, root, `scene.place(project.sound("bell").audio, id="longer-than-scene", at_ms=380, replace_ms=21)`, "longer-than-scene")
}

func Test_CUE_494_EnvelopesTreatOnlyDryAudioAndStayIndependentlyEditable(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	commitIntake(t, root, editScene+`scene.add_envelope(id="dip", start_ms=90, end_ms=130, gain_db=-6, fade_ms=5)
scene.add_envelope(id="lift", start_ms=170, end_ms=190, gain_db=3)`, "Add two independently named envelopes")
	commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="bell", at_ms=80)`, "Keep a bell across the first envelope")
	if got := placementIDs(t, root, "envelopes"); len(got) != 2 || !slices.Contains(got, "dip") || !slices.Contains(got, "lift") {
		t.Errorf("the scene must list both envelopes, got %v", got)
	}
	wav := scriptEditWAV(t, root, placementMix)
	assertMixFrame(t, wav, 89, 6000, 6000)
	assertMixFrame(t, wav, 90, 6000, 6000)
	dipped := 2000 + 4000*math.Pow(10, -6.0/20)
	assertMixFrame(t, wav, 100, dipped, dipped)
	for _, ms := range []int{92, 127} {
		if sample := float64(wav.PCM[ms*96]); sample <= dipped || sample >= 6000 {
			t.Errorf("the envelope fade at %d ms must ramp only the dry audio, got %.0f", ms, sample)
		}
	}
	assertMixFrame(t, wav, 130, 6000, 6000)
	lifted := 4000 * math.Pow(10, 3.0/20)
	assertMixFrame(t, wav, 180, lifted, lifted)
	requirePlacementError(t, root, `scene.add_envelope(id="dip", start_ms=270, end_ms=300, gain_db=-4)`, "dip")
	requirePlacementError(t, root, `scene.add_envelope(id="overlap", start_ms=125, end_ms=140, gain_db=-4)`, "overlap")

	commitIntake(t, root, editScene+`dip = scene.envelope("dip")
dip.set(start_ms=100, end_ms=160, gain_db=-12, fade_ms=0)
dip.confirm_timing()`, "Move, lower and confirm the dip")
	wav = scriptEditWAV(t, root, placementMix)
	assertMixFrame(t, wav, 95, 6000, 6000)
	newDry := 4000 * math.Pow(10, -12.0/20)
	assertMixFrame(t, wav, 120, 2000+newDry, 2000+newDry)
	assertMixFrame(t, wav, 145, newDry, newDry)
	assertMixFrame(t, wav, 180, lifted, lifted)
	commitIntake(t, root, editScene+`scene.envelope("dip").remove()`, "Remove the dip and keep the lift")
	if got := placementIDs(t, root, "envelopes"); !slices.Equal(got, []string{"lift"}) {
		t.Errorf("removing the dip must keep the lift, got %v", got)
	}
	wav = scriptEditWAV(t, root, placementMix)
	assertMixFrame(t, wav, 120, 6000, 6000)
	assertMixFrame(t, wav, 180, lifted, lifted)
}
