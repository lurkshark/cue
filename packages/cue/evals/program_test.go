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
	programScript = "program = project.program\n"
	programMix    = "project.program.render()"
)

func addProgramScene(id, after string) string {
	options := ""
	if after != "" {
		options = fmt.Sprintf(", after=project.scene(%q)", after)
	}
	return fmt.Sprintf(`scene = project.add_scene(%q, title=%q, source=project.source("story")%s)
scene.set_beat("A separate chapter of the same story.")
scene.say(project.voice("keeper"), "The signal is clear.", id="opening")
`, id, "Chapter "+id, options)
}

func programFixture(t *testing.T, sceneCount int) string {
	t.Helper()
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", "")
	var more strings.Builder
	for i := 1; i < sceneCount; i++ {
		more.WriteString(addProgramScene(fmt.Sprintf("%02d", 7+i), ""))
	}
	if more.Len() != 0 {
		commitIntake(t, root, more.String(), "Write the other program chapters")
	}
	return root
}

func programRecording(t *testing.T, root, scene string, ms int, sample func(int, int) int16) {
	t.Helper()
	path := writeListeningSignal(t, t.TempDir(), "chapter.wav", 48_000, 2, 48*ms, sample)
	commitRecording(t, root, scene, "performance", "chapter-"+scene, path)
}

func recordedProgram(t *testing.T, sceneCount int) string {
	t.Helper()
	root := programFixture(t, sceneCount)
	for i := range sceneCount {
		programRecording(t, root, fmt.Sprintf("%02d", 7+i), 400, layeredStereo(int16(1000*(i+1)), int16(600*(i+1))))
	}
	return root
}

func assertProgramRange(t *testing.T, root, id string, start, end int) {
	t.Helper()
	expression := fmt.Sprintf(`project.program.scene(%q)`, id)
	got := evalAt[[]int](t, root, previewTime, fmt.Sprintf("[%s.start_ms, %s.end_ms]", expression, expression))
	if !slices.Equal(got, []int{start, end}) {
		t.Errorf("scene %s covers %v ms in the program, want [%d, %d)", id, got, start, end)
	}
}

func assertProgramPlacement(t *testing.T, root, id string, start, end int) {
	t.Helper()
	expression := fmt.Sprintf(`project.program.placement(%q)`, id)
	got := evalAt[[]int](t, root, previewTime, fmt.Sprintf("[%s.start_ms, %s.end_ms]", expression, expression))
	if !slices.Equal(got, []int{start, end}) {
		t.Errorf("placement %s covers %v ms in the program, want [%d, %d)", id, got, start, end)
	}
}

func Test_CUE_532_OrderGapsRetirementAndHistoricalAudio(t *testing.T) {
	root := recordedProgram(t, 2)
	commitIntake(t, root, addProgramScene("09", "07"), "Insert a chapter after the opening")
	programRecording(t, root, "09", 400, layeredStereo(-3100, 4200))
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:07", "scene:09", "scene:08")
	commitIntake(t, root, programScript+`program.set_default_gap(50)`, "Set the usual chapter gap")
	assertProgramRange(t, root, "07", 0, 400)
	assertProgramRange(t, root, "09", 450, 850)
	assertProgramRange(t, root, "08", 900, 1300)
	inserted := scriptEditWAV(t, root, programMix)
	assertWAVShape(t, inserted, 48000, 2, 1300*48)
	assertMixFrame(t, inserted, 425, 0, 0)
	assertMixFrame(t, inserted, 500, -3100, 4200)
	assertMixFrame(t, inserted, 950, 2000, 1200)

	saved := commitIntake(t, root, programScript+`program.set_order(["08", "09", "07"])
program.set_gap(before="08", ms=25)
program.set_gap(before="09", ms=0)
program.set_gap(before="07", ms=90)`, "Play the second chapter first, then the inserted chapter")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:08", "scene:09", "scene:07")
	assertProgramRange(t, root, "08", 25, 425)
	assertProgramRange(t, root, "09", 425, 825)
	assertProgramRange(t, root, "07", 915, 1315)
	reordered := scriptEditWAV(t, root, programMix)
	assertWAVShape(t, reordered, 48000, 2, 1315*48)
	assertMixFrame(t, reordered, 0, 0, 0)
	assertMixFrame(t, reordered, 25, 2000, 1200)
	assertMixFrame(t, reordered, 425, -3100, 4200)
	assertMixFrame(t, reordered, 900, 0, 0)
	assertMixFrame(t, reordered, 915, 1000, 600)

	commitIntake(t, root, `project.scene("09").retire("Shorten the program")`, "Retire the middle chapter with its explicit zero gap")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:08", "scene:07")
	retired := scriptEditWAV(t, root, programMix)
	assertWAVShape(t, retired, 48000, 2, 915*48)
	assertSamples(t, retired.PCM[:425*96], reordered.PCM[:425*96])
	assertSamples(t, retired.PCM[425*96:], reordered.PCM[825*96:])
	old := scriptEditWAV(t, root, fmt.Sprintf("project.program.at(%q).render()", saved.Revision))
	assertSamples(t, old.PCM, reordered.PCM)

	commitIntake(t, root, `project.scene("09").restore("Keep the middle chapter")`, "Restore the chapter in its original slot")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:08", "scene:09", "scene:07")
	assertProgramRange(t, root, "07", 915, 1315)
	assertSamples(t, scriptEditWAV(t, root, programMix).PCM, reordered.PCM)
}

func Test_CUE_533_TargetedEditsRejectInvalidJoinsAndCrossfadeInStereo(t *testing.T) {
	root := recordedProgram(t, 4)
	layeredSound(t, root, "accent", 20, layeredStereo(1850, -1400))
	commitIntake(t, root, programScript+`program.set_default_gap(60)
program.set_gap(before="09", ms=100)
program.place(project.sound("accent").audio, id="fixed", at_ms=150)`, "Set one gap and a fixed accent")
	assertProgramRange(t, root, "08", 460, 860)
	assertProgramRange(t, root, "09", 960, 1360)
	assertProgramRange(t, root, "10", 1420, 1820)

	commitIntake(t, root, programScript+`program.overlap("07", "08", ms=100)`, "Crossfade two adjacent chapters")
	assertProgramRange(t, root, "07", 0, 400)
	assertProgramRange(t, root, "08", 300, 700)
	assertProgramRange(t, root, "09", 800, 1200)
	assertProgramRange(t, root, "10", 1260, 1660)
	assertProgramPlacement(t, root, "fixed", 150, 170)
	wav := scriptEditWAV(t, root, programMix)
	assertMixFrame(t, wav, 151, 2850, -800)
	assertMixFrame(t, wav, 299, 1000, 600)
	for _, ms := range []int{325, 350, 375} {
		angle := math.Pi / 2 * float64(ms-300) / 100
		assertMixFrame(t, wav, ms, 1000*math.Cos(angle)+2000*math.Sin(angle), 600*math.Cos(angle)+1200*math.Sin(angle))
	}
	assertMixFrame(t, wav, 400, 2000, 1200)

	commitIntake(t, root, programScript+`program.set_order(["07", "08", "10", "09"])`, "Swap chapters outside the transition")
	assertProgramRange(t, root, "08", 300, 700)
	assertProgramRange(t, root, "10", 760, 1160)
	assertProgramRange(t, root, "09", 1260, 1660)
	assertProgramPlacement(t, root, "fixed", 150, 170)
	before := scriptEditWAV(t, root, programMix)
	for _, test := range []struct{ name, code string }{
		{"gap after overlap", `program.set_gap(before="08", ms=10)`},
		{"overlap after gap", `program.overlap("10", "09", ms=10)`},
		{"non-neighbors", `program.overlap("07", "10", ms=10)`},
		{"missing neighbor", `program.overlap("07", "ghost", ms=10)`},
		{"omitted scene", `program.set_order(["07", "08", "10"])`},
		{"unknown scene", `program.set_order(["07", "08", "10", "ghost"])`},
		{"repeated scene", `program.set_order(["07", "08", "10", "08"])`},
		{"overlong overlap", `program.overlap("08", "10", ms=401)`},
	} {
		t.Run(test.name, func(t *testing.T) {
			scriptFailure(t, runRecordingScript(t, root, "", programScript+test.code), "")
		})
	}
	assertSamples(t, scriptEditWAV(t, root, programMix).PCM, before.PCM)

	commitIntake(t, root, programScript+`program.clear_join("07", "08")`, "Clear only the crossfade")
	assertProgramRange(t, root, "08", 460, 860)
	assertProgramRange(t, root, "10", 920, 1320)
	assertProgramRange(t, root, "09", 1420, 1820)
	assertProgramPlacement(t, root, "fixed", 150, 170)

	commitIntake(t, root, programScript+`program.set_gap(before="08", ms=0)
program.overlap("07", "08", ms=80)`, "Add a transition where the explicit gap is zero")
	assertProgramRange(t, root, "08", 320, 720)
	assertProgramRange(t, root, "10", 780, 1180)
	assertProgramRange(t, root, "09", 1280, 1680)
	assertProgramPlacement(t, root, "fixed", 150, 170)
}

func Test_CUE_534_AnchorsKeepSignedOffsetsAcrossArrangementAndLengthChanges(t *testing.T) {
	root := recordedProgram(t, 3)
	layeredSound(t, root, "accent", 20, layeredStereo(1200, -1100))
	commitIntake(t, root, programScript+`program.set_default_gap(75)
sound = project.sound("accent").audio
program.place(sound, id="after", after=project.scene("08"), offset_ms=35)
program.place(sound, id="before", before=project.scene("08"), offset_ms=-25)
program.place(sound, id="inside-end", after=project.scene("08"), offset_ms=-20)`, "Set placements against both ends of the middle chapter")
	check := func(start, end int) {
		t.Helper()
		assertProgramRange(t, root, "08", start, end)
		assertProgramPlacement(t, root, "before", start-25, start-5)
		assertProgramPlacement(t, root, "after", end+35, end+55)
		assertProgramPlacement(t, root, "inside-end", end-20, end)
	}
	check(475, 875)
	wav := scriptEditWAV(t, root, programMix)
	assertMixFrame(t, wav, 450, 1200, -1100)
	assertMixFrame(t, wav, 855, 3200, 100)
	assertMixFrame(t, wav, 910, 1200, -1100)
	commitIntake(t, root, programScript+`program.set_gap(before="07", ms=60)`, "Add an opening gap without changing any offset")
	check(535, 935)
	commitIntake(t, root, programScript+`program.overlap("07", "08", ms=100)`, "Bring the middle chapter forward through a transition")
	check(360, 760)
	commitIntake(t, root, programScript+`program.set_order(["09", "07", "08"])`, "Move the other chapter ahead of the anchored transition")
	check(760, 1160)
	commitIntake(t, root, `scene = project.scene("08")
scene.set_edit(scene.edit.audio.clip(0, 250))`, "Shorten the anchored chapter")
	check(760, 1010)
}

func Test_CUE_535_TailExtendsProgramAndChangingAnchorAudioFlagsTiming(t *testing.T) {
	root := recordedProgram(t, 2)
	layeredSound(t, root, "coda", 50, layeredStereo(2100, -1850))
	commitIntake(t, root, programScript+`program.place(project.sound("coda").audio, id="coda", after=project.scene("08"), offset_ms=25)`, "Add a coda after the last chapter")
	assertProgramPlacement(t, root, "coda", 825, 875)
	wav := scriptEditWAV(t, root, programMix)
	assertWAVShape(t, wav, 48000, 2, 875*48)
	assertMixFrame(t, wav, 815, 0, 0)
	assertMixFrame(t, wav, 874, 2100, -1850)

	for _, code := range []string{
		`program.place(project.sound("coda").audio, id="negative", at_ms=-1)`,
		`program.place(project.sound("coda").audio, id="negative", before=project.scene("07"), offset_ms=-1)`,
	} {
		scriptFailure(t, runRecordingScript(t, root, "", programScript+code), "")
	}
	assertSamples(t, scriptEditWAV(t, root, programMix).PCM, wav.PCM)
	change := saveRecordingScript(t, root, "", `scene = project.scene("08")
scene.set_edit(scene.edit.audio.gain(-3))`)
	assertTimingImpact(t, change.Impact, "coda", true)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Change the audio without changing the chapter length"))
	fixed := saveRecordingScript(t, root, "", programScript+`program.placement("coda").confirm_timing()`)
	assertTimingImpact(t, fixed.Impact, "coda", false)
	receiptOf(t, applyAt(t, root, previewTime, fixed.ID, "Confirm the same coda timing after the change"))
	assertProgramPlacement(t, root, "coda", 825, 875)
}

func Test_CUE_536_ProjectAndSceneCandidatesFreezeDifferentPlaybackScopes(t *testing.T) {
	root := recordedProgram(t, 2)
	base := scriptEditWAV(t, root, programMix)
	output := passageReports(t, root, programScript+`scene = project.scene("08")
original = scene.edit.audio
program.set_order(["08", "07"])
scene.set_edit(original.gain(-6))
reversed = project.candidate("Quiet chapter first")
program.set_order(["07", "08"])
program.set_gap(before="08", ms=40)
scene.set_edit(original.gain(3))
separated = project.candidate("Loud chapter after a gap")
local = scene.candidate("Scene only", edit=original.gain(-3))
program.set_gap(before="08", ms=120)
reversed.listen(0, 800)
separated.listen(0, 840)
local.listen(0, 400)`)
	changes := make(map[string]savedChange)
	for _, change := range output.Changes {
		changes[change.Label] = change
	}
	wave := func(label string, ms int) listeningWAV {
		t.Helper()
		change := changes[label]
		if change.ID == "" || len(change.Previews) != 1 {
			t.Fatalf("candidate %q must identify its one saved preview, got %+v", label, change)
		}
		var id string
		requireOK(t, json.Unmarshal(change.Previews[0], &id))
		assertChangePreviewRef(t, root, change, listeningAudio{ID: id})
		wav := playbackWAV(t, listenAt(t, root, previewTime, id, "--stereo").Audio)
		assertWAVShape(t, wav, 48000, 2, 48*ms)
		return wav
	}
	quiet := wave("Quiet chapter first", 800)
	loud := wave("Loud chapter after a gap", 840)
	local := wave("Scene only", 400)
	assertMixFrame(t, quiet, 30, 2000*math.Pow(10, -6.0/20), 1200*math.Pow(10, -6.0/20))
	assertMixFrame(t, quiet, 450, 1000, 600)
	assertMixFrame(t, loud, 30, 1000, 600)
	assertMixFrame(t, loud, 425, 0, 0)
	assertMixFrame(t, loud, 470, 2000*math.Pow(10, 3.0/20), 1200*math.Pow(10, 3.0/20))
	assertMixFrame(t, local, 30, 2000*math.Pow(10, -3.0/20), 1200*math.Pow(10, -3.0/20))
	assertSamples(t, scriptEditWAV(t, root, programMix).PCM, base.PCM)

	receiptOf(t, applyAt(t, root, previewTime, changes["Quiet chapter first"].ID, "Apply the first auditioned arrangement"))
	assertSamples(t, scriptEditWAV(t, root, programMix).PCM, quiet.PCM)
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:08", "scene:07")
}

func Test_CUE_537_HistoryKeepsEveryCommittedArrangementAndItsAudio(t *testing.T) {
	root := recordedProgram(t, 3)
	type arrangement struct {
		revision, reason, scene string
		audio                   listeningWAV
	}
	var saved []arrangement
	commitArrangement := func(code, reason, scene string) {
		t.Helper()
		applied := commitIntake(t, root, programScript+code, reason)
		saved = append(saved, arrangement{applied.Revision, reason, scene, scriptEditWAV(t, root, programMix)})
	}
	commitArrangement(`program.set_gap(before="08", ms=28)`, "Hold before the middle chapter", "08")
	commitArrangement(`program.set_gap(before="09", ms=65)`, "Hold before the closing chapter", "09")
	commitArrangement(`s = project.scene("07")
s.set_edit(s.edit.audio.gain(-4))`, "Soften the opening scene", "07")
	history := evalAt[[]struct {
		Revision, Reason string
		ChangedScenes    []json.RawMessage `json:"changed_scenes"`
	}](t, root, previewTime, "project.program.history()")
	for _, want := range saved {
		var count int
		for _, row := range history {
			if row.Revision != want.revision {
				continue
			}
			count++
			if row.Reason != want.reason || len(row.ChangedScenes) != 1 ||
				!containsExactValue(row.ChangedScenes[0], want.scene) && !containsExactValue(row.ChangedScenes[0], "scene:"+want.scene) {
				t.Errorf("revision %s has reason %q and changed scenes %s, want %q and scene %s", row.Revision, row.Reason, row.ChangedScenes, want.reason, want.scene)
			}
		}
		if count != 1 {
			t.Errorf("revision %s must appear exactly once in history, got %d entries in %+v", want.revision, count, history)
		}
		old := scriptEditWAV(t, root, fmt.Sprintf("project.program.at(%q).render()", want.revision))
		assertSamples(t, old.PCM, want.audio.PCM)
	}
	beforeStaging := evalAt[json.RawMessage](t, root, previewTime, "project.program.history()")
	_, staged := preview(t, root, previewTime, programScript+`program.set_gap(before="08", ms=150)`)
	onlyChange(t, staged)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.program.history()"), beforeStaging)
}

func Test_CUE_538_RestoreOneSceneRecoversOnlyItsGapJoinsAndPlacements(t *testing.T) {
	root := recordedProgram(t, 5)
	layeredSound(t, root, "mark", 20, layeredStereo(1500, -1250))
	old := commitIntake(t, root, programScript+`sound = project.sound("mark").audio
program.set_default_gap(60)
program.set_gap(before="08", ms=35)
program.overlap("08", "09", ms=50)
program.place(sound, id="recovered", before=project.scene("08"), offset_ms=-20, gain_db=-6)
program.place(sound, id="reset", after=project.scene("08"), offset_ms=15)
program.place(sound, id="unrelated", after=project.scene("10"), offset_ms=3)`, "Save the earlier arrangement")
	commitIntake(t, root, programScript+`sound = project.sound("mark").audio
program.set_default_gap(90)
program.set_gap(before="08", ms=80)
program.set_gap(before="10", ms=30)
program.overlap("08", "09", ms=25)
program.placement("recovered").remove()
program.placement("reset").set_position(after=project.scene("08"), offset_ms=45)
program.place(sound, id="discarded", before=project.scene("08"), offset_ms=-10)
program.placement("unrelated").set_position(after=project.scene("10"), offset_ms=9)
program.place(sound, id="absolute", at_ms=65)
project.scene("09").set_title("Keep the revised title")`, "Change the middle chapter and other parts of the program")
	commitIntake(t, root, programScript+fmt.Sprintf(`program.restore(project.scene("08"), %q)`, old.Revision), "Recover the middle chapter arrangement")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:07", "scene:08", "scene:09", "scene:10", "scene:11")
	assertProgramRange(t, root, "08", 435, 835)
	assertProgramRange(t, root, "09", 785, 1185)
	assertProgramRange(t, root, "10", 1215, 1615)
	assertProgramRange(t, root, "11", 1705, 2105)
	assertProgramPlacement(t, root, "recovered", 415, 435)
	assertProgramPlacement(t, root, "reset", 850, 870)
	assertProgramPlacement(t, root, "unrelated", 1624, 1644)
	assertProgramPlacement(t, root, "absolute", 65, 85)
	ids := evalAt[[]string](t, root, previewTime, "[p.id for p in project.program.placements]")
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"absolute", "recovered", "reset", "unrelated"}) {
		t.Errorf("restored placements = %v, want exactly the restored and unrelated placements", ids)
	}
	if title := evalAt[string](t, root, previewTime, `project.scene("09").title`); title != "Keep the revised title" {
		t.Errorf("restoring the program chapter erased a later scene edit, title = %q", title)
	}
	wav := scriptEditWAV(t, root, programMix)
	assertMixFrame(t, wav, 65, 2500, -650)
	assertMixFrame(t, wav, 420, 1500*math.Pow(10, -6.0/20), -1250*math.Pow(10, -6.0/20))
}

func Test_CUE_541_ArrangeUnrecordedScenesAndNameMissingAnchorOrNeighbor(t *testing.T) {
	root := programFixture(t, 2)
	programRecording(t, root, "07", 400, layeredStereo(1000, 600))
	layeredSound(t, root, "accent", 20, layeredStereo(900, 1800))
	commitIntake(t, root, programScript+`program.set_order(["08", "07"])
program.set_default_gap(65)
program.place(project.sound("accent").audio, id="fixed", at_ms=425)`, "Set the order, normal gap, and fixed placement before chapter two is recorded")
	assertAuthoringSceneOrder(t, evalAt[json.RawMessage](t, root, previewTime, "project.scenes"), "scene:08", "scene:07")
	assertProgramPlacement(t, root, "fixed", 425, 445)
	for _, code := range []string{
		`program.overlap("08", "07", ms=15)`,
		`program.place(project.sound("accent").audio, id="late", after=project.scene("08"), offset_ms=5)`,
		`program.place(project.sound("accent").audio, id="early", before=project.scene("08"))`,
	} {
		result := runRecordingScript(t, root, "", programScript+code)
		failure := scriptFailure(t, result, "")
		if !strings.Contains(failure.Subject+" "+failure.Message+" "+failure.Hint, "08") {
			t.Errorf("operation needing an unrecorded scene must name chapter 08, got %s", result.body)
		}
	}

	programRecording(t, root, "08", 400, layeredStereo(3100, -2000))
	assertProgramRange(t, root, "08", 0, 400)
	assertProgramRange(t, root, "07", 465, 865)
	wav := scriptEditWAV(t, root, programMix)
	assertMixFrame(t, wav, 50, 3100, -2000)
	assertMixFrame(t, wav, 430, 900, 1800)
	assertMixFrame(t, wav, 500, 1000, 600)
}

func Test_CUE_543_RetiredAnchorIsUnresolvedUntilMovedOrRemoved(t *testing.T) {
	root := recordedProgram(t, 2)
	layeredSound(t, root, "accent", 30, layeredStereo(900, 1800))
	commitIntake(t, root, programScript+`sound = project.sound("accent").audio
program.place(sound, id="move-this", after=project.scene("08"), offset_ms=20)
program.place(sound, id="remove-this", before=project.scene("08"), offset_ms=-30)`, "Anchor two sounds to the second chapter")
	commitIntake(t, root, `project.scene("08").retire("Postpone the second chapter")`, "Retire the anchor scene")
	assertUnresolved := func(unresolved ...string) {
		t.Helper()
		list := evalAt[json.RawMessage](t, root, previewTime, "project.program.placements")
		for _, id := range []string{"move-this", "remove-this"} {
			if got := len(mixTimingReasons(t, list, id)) > 0; got != slices.Contains(unresolved, id) {
				t.Errorf("unresolved placement %q status = %v, want %v, from %s", id, got, !got, list)
			}
		}
	}
	assertUnresolved("move-this", "remove-this")
	scriptFailure(t, runRecordingScript(t, root, "", "listen("+programMix+")"), "")
	commitIntake(t, root, programScript+`program.placement("move-this").set_position(at_ms=120)`, "Move the first placement to a fixed position")
	assertUnresolved("remove-this")
	scriptFailure(t, runRecordingScript(t, root, "", "listen("+programMix+")"), "")
	commitIntake(t, root, programScript+`program.placement("remove-this").remove()`, "Remove the last unresolved placement")
	assertUnresolved()
	ids := evalAt[[]string](t, root, previewTime, "[p.id for p in project.program.placements]")
	if !slices.Equal(ids, []string{"move-this"}) {
		t.Errorf("only the fixed placement should remain, got %v", ids)
	}
	assertProgramPlacement(t, root, "move-this", 120, 150)
	wav := scriptEditWAV(t, root, programMix)
	assertWAVShape(t, wav, 48000, 2, 400*48)
	assertMixFrame(t, wav, 125, 1900, 2400)
}
