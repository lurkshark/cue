package evals_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func Test_CUE_527_MovesNameEveryAffectedIssueAndApplyChecksNewReports(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 3000, 1500)
	commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="strike", at_ms=55)`, "Place the strike")
	const move = editScene + `scene.placement("strike").set_position(at_ms=200)`
	pending := saveRecordingScript(t, root, "", move)
	first := fileIssueCode("departing", "scene.mix.render()", 75, 95, "")
	second := fileIssueCode("arriving", "scene.mix.render()", 215, 235, "")
	commitIntake(t, root, editScene+first+"\n"+second, "Report both passages the move affects")

	failed := applyAt(t, root, previewTime.Add(time.Second), pending.ID, "Try to apply the move after both reports")
	requireIssueDiagnostic(t, failed, "departing", "arriving")
	if got := placementStart(t, root, "strike"); got != 55 {
		t.Errorf("blocked apply moved the strike to %d ms", got)
	}
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", move), "departing", "arriving")
	chooseIssue(t, root, "departing", "edit", "Move the strike away from this speech")
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", strings.TrimSuffix(move, ")")+`, issue="departing")`), "arriving")
	commitIntake(t, root, editScene+`scene.add_envelope(id="outside", start_ms=300, end_ms=320, gain_db=-5)`, "Treat an unaffected passage")
}

func Test_CUE_527_ApplyChecksWhenPolicyReopensAnAuthorizedIssue(t *testing.T) {
	root := shiftedIssueProject(t)
	edit := saveRecordingScript(t, root, "", shiftedIssueRepair)
	before := scriptEditWAV(t, root, placementMix)
	setEditorialPolicy(t, root, "autonomous")
	setEditorialPolicy(t, root, "delegated")
	requireIssueDiagnostic(t, applyAt(t, root, previewTime.Add(time.Second), edit.ID, "Try the edit under a superseded remedy"), "strike")
	assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, before.PCM)
	chooseIssue(t, root, "strike", "edit", "Choose the repair again under the current policy")
	commitIntake(t, root, shiftedIssueRepair, "Apply the newly chosen repair")
}

func Test_CUE_527_OpenRawIssueBlocksUnlinkedTakeSelection(t *testing.T) {
	root := policyRecordingProject(t)
	alternate, _ := recordingWAV(t, t.TempDir(), "unrelated.wav", 2, 48*150, 2100)
	commitRecording(t, root, "07", "performance", "unrelated", alternate)
	setEditorialPolicy(t, root, "consultative")
	fileIssue(t, root, "opening", issueEvidenceAudio, 10, 40, "")
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "issue:opening", "regenerate", "Compare a replacement from a new reading"))
	for _, code := range []string{
		`scene.select_take("performance", project.take("unrelated"))`,
		`scene.select_take("performance", project.take("unrelated"), issue="opening")`,
	} {
		requireIssueDiagnostic(t, runRecordingScript(t, root, "", editScene+code), "opening")
	}
}

func Test_CUE_527_LayeredSoundChangesAndApplicabilityNeedNoDecodedFrames(t *testing.T) {
	root := layeredFixture(t, `scene.effect("Switch", description="A sharp switch", id="switch")`, 400, func(frame, channel int) int16 {
		if frame/48 >= 90 && frame/48 < 135 {
			return 0
		}
		return int16(900 + frame%113 + channel*71)
	})
	layeredTake(t, root, "switch", "first-switch", 50, func(frame, channel int) int16 {
		return int16(1700 + frame%117 - channel*2900)
	})
	layeredTake(t, root, "switch", "second-switch", 55, layeredStereo(-2300, 2200))
	layeredSound(t, root, "pickup", 45, layeredStereo(650, -450))
	commitIntake(t, root, editScene+`
gap = scene.add_gap("beat", at_ms=110, hold_ms=20)
scene.place(scene.track("switch"), id="switch-placement", at=gap)
scene.place(project.sound("pickup").audio, id="late", at_ms=275)`, "Commit an independently placed track and a late sound")
	fileIssue(t, root, "layer", "scene.mix.render()", 120, 150, "")
	assertLowDecodeLimit(t, root)
	for _, route := range []struct{ name, code string }{
		{"gain", `scene.placement("switch-placement").set_gain(-6)`},
		{"relative gain", `scene.placement("switch-placement").adjust_gain(-6)`},
		{"replacement", `scene.placement("switch-placement").set_audio(project.sound("pickup").audio)`},
		{"remove placement", `scene.placement("switch-placement").remove()`},
		{"track edit", `scene.track("switch").set_edit(scene.track("switch").edit.audio.gain(-3))`},
		{"track selection", `scene.select_take("switch", project.take("second-switch"))`},
		{"new placement", `scene.place(project.sound("pickup").audio, id="new", at_ms=115)`},
		{"move gap", `scene.gap("beat").move(at_ms=120)`},
	} {
		t.Run(route.name, func(t *testing.T) {
			failed := callWithAudioStats(t, root, noDecodedFrames, "run", "-e", editScene+route.code)
			if failure := requireIssueDiagnostic(t, failed, "layer"); failure.Code == "LIMIT_EXCEEDED" {
				t.Errorf("locating the issue exhausted the one-frame budget: %s", failed.body)
			}
		})
	}
	chooseIssue(t, root, "layer", "edit", "Turn down only the live switch layer")
	unrelated := callWithAudioStats(t, root, noDecodedFrames, "run", "-e", editScene+`scene.placement("late").set_gain(-3)`)
	assertAudioWork(t, unrelated, audioWork{})
	unrelatedApply := callWithAudioStats(t, root, noDecodedFrames, "apply", onlyChange(t, decodePreview(t, unrelated)).ID, "--reason", "Apply the gain outside the issue")
	receiptOf(t, unrelatedApply)
	assertAudioWork(t, unrelatedApply, audioWork{})
	before := scriptEditWAV(t, root, placementMix)
	result := callWithAudioStats(t, root, noDecodedFrames, "run", "-e", editScene+`scene.placement("switch-placement").set_gain(-6, issue="layer")`)
	assertAudioWork(t, result, audioWork{})
	applied := callWithAudioStats(t, root, noDecodedFrames, "apply", onlyChange(t, decodePreview(t, result)).ID, "--reason", "Apply the authorized layer treatment")
	receiptOf(t, applied)
	assertAudioWork(t, applied, audioWork{})
	after := scriptEditWAV(t, root, placementMix)
	if slices.Equal(before.PCM[120*96:150*96], after.PCM[120*96:150*96]) {
		t.Fatal("fixture must change samples within the verified layer range")
	}
	assertSamples(t, after.PCM[200*96:], before.PCM[200*96:])
}

func Test_CUE_527_CutFromOwnRecordingDoesNotConfuseSourceAndPlacementWithoutDecode(t *testing.T) {
	root, _ := performanceEditProject(t)
	commitIntake(t, root, editScene+`
project.add_sound("sample", scene.edit.audio.clip(40, 130))
scene.place(project.sound("sample").audio, id="return", at_ms=260)`, "Reuse a cut from the selected take in a later passage")
	fileIssue(t, root, "source-passage", issueEvidenceAudio, 50, 75, "")
	fileIssue(t, root, "placed-passage", "scene.mix.render()", 270, 295, "")
	assertLowDecodeLimit(t, root)
	const move = editScene + `scene.placement("return").set_position(at_ms=310%s)`
	failed := callWithAudioStats(t, root, noDecodedFrames, "run", "-e", fmt.Sprintf(move, ""))
	if failure := requireIssueDiagnostic(t, failed, "placed-passage"); failure.Code == "LIMIT_EXCEEDED" {
		t.Errorf("locating the reused audio exhausted the one-frame budget: %s", failed.body)
	}
	if strings.Contains(string(failed.body), "source-passage") {
		t.Errorf("moving the cut at 260 ms must preserve its original source passage: %s", failed.body)
	}
	chooseIssue(t, root, "placed-passage", "edit", "Move only the reused sample")
	before := scriptEditWAV(t, root, placementMix)
	result := callWithAudioStats(t, root, noDecodedFrames, "run", "-e", fmt.Sprintf(move, `, issue="placed-passage"`))
	assertAudioWork(t, result, audioWork{})
	applied := callWithAudioStats(t, root, noDecodedFrames, "apply", onlyChange(t, decodePreview(t, result)).ID, "--reason", "Move the cut while retaining the original")
	receiptOf(t, applied)
	assertAudioWork(t, applied, audioWork{})
	after := scriptEditWAV(t, root, placementMix)
	assertSamples(t, after.PCM[50*96:75*96], before.PCM[50*96:75*96])
	if slices.Equal(after.PCM[270*96:295*96], before.PCM[270*96:295*96]) {
		t.Fatal("moving the cut must change the audible placement range")
	}
}

func Test_CUE_528_ProducerRemedyCoversItsRepairAndOnlyItsRepair(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 3000, 1300)
	commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="unrelated", at_ms=250)`, "Place another sound outside the issue")
	setEditorialPolicy(t, root, "consultative")
	fileIssue(t, root, "strike", issueEvidenceAudio, 20, 70, "")
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "issue:strike", "edit", "The producer chose to soften the first strike"))
	const repair = editScene + `scene.add_envelope(id="repair", start_ms=20, end_ms=70, gain_db=-6, issue="strike")`
	combined := saveRecordingScript(t, root, "", repair+"\n"+`scene.placement("unrelated").set_gain(-3)`)
	requireProducerChoice(t, combined)
	scriptFailure(t, applyAt(t, root, previewTime, combined.ID, "Try to apply an uncovered second edit"), "RUN_AUTHORITY_REQUIRED")

	only := saveRecordingScript(t, root, "", repair)
	if len(only.Needs) != 0 {
		t.Errorf("the producer's existing remedy should cover this change: %s", only.Needs)
	}
	receiptOf(t, applyAt(t, root, previewTime, only.ID, "Apply precisely the producer's remedy"))
	assertMixFrame(t, scriptEditWAV(t, root, placementMix), 270, 4300, 4300)
}

const repairChoiceDuration = 1000

func repairChoiceProject(t *testing.T) string {
	t.Helper()
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", "")
	path := writeListeningSignal(t, t.TempDir(), "performance.wav", 48000, 2, 48*repairChoiceDuration, func(frame, channel int) int16 {
		return int16(800 + frame/16 + frame%37 + 200*channel)
	})
	commitRecording(t, root, "07", "performance", "keeper", path)
	return root
}

func attestRepairChoice(t *testing.T, root, audio string, start, end int) {
	t.Helper()
	setEditorialPolicy(t, root, "consultative")
	fileIssue(t, root, "strike", audio, start, end, "")
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "issue:strike", "edit", "The producer chose to soften the reported strike"))
}

func Test_CUE_528_ProducerRemedyDoesNotCoverTrimmingTheSceneToFortyMilliseconds(t *testing.T) {
	const trim = editScene + `scene.set_edit(scene.edit.audio.clip(0, 40), issue="strike")`
	t.Run("consultative", func(t *testing.T) {
		root := repairChoiceProject(t)
		attestRepairChoice(t, root, issueEvidenceAudio, 30, 50)
		before := scriptEditWAV(t, root, placementMix)
		change := saveRecordingScript(t, root, "", trim)
		requireProducerChoice(t, change)
		if !containsIssueRange(change.Impact, 300, repairChoiceDuration) {
			t.Errorf("impact must identify the cut beyond the repair's 300 ms limit: %s", change.Impact)
		}
		scriptFailure(t, applyAt(t, root, previewTime, change.ID, "Try the trim with only the issue remedy"), "RUN_AUTHORITY_REQUIRED")
		assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, before.PCM)
	})
	t.Run("delegated", func(t *testing.T) {
		root := repairChoiceProject(t)
		fileIssue(t, root, "strike", issueEvidenceAudio, 30, 50, "")
		chooseIssue(t, root, "strike", "edit", "Keep the intact opening")
		change := saveRecordingScript(t, root, "", trim)
		if len(change.Needs) != 0 {
			t.Fatalf("delegated edit unexpectedly needs a producer choice: %s", change.Needs)
		}
		receiptOf(t, applyAt(t, root, previewTime, change.ID, "Apply the delegated trim"))
		assertWAVShape(t, scriptEditWAV(t, root, placementMix), 48000, 2, 48*40)
	})
}

func Test_CUE_528_ProducerRemedyCoversLocalCutThatShiftsTheTail(t *testing.T) {
	root := repairChoiceProject(t)
	attestRepairChoice(t, root, issueEvidenceAudio, 400, 420)
	before := scriptEditWAV(t, root, placementMix)
	change := saveRecordingScript(t, root, "", editScene+`
a = scene.edit.audio
scene.set_edit(audio.concat([a.clip(0, 400), a.clip(420, a.duration_ms)]), issue="strike")`)
	if len(change.Needs) != 0 {
		t.Fatalf("cutting the reported passage should be covered even when later audio moves: %s", change.Needs)
	}
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Remove the reported strike"))
	const samplesPerMS = 48 * 2
	want := slices.Concat(before.PCM[:400*samplesPerMS], before.PCM[420*samplesPerMS:])
	assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, want)
}

func Test_CUE_528_ProducerRemedyCoversFadesThroughTheBoundary(t *testing.T) {
	for _, end := range []int{669, 670, 671} {
		t.Run(fmt.Sprintf("fade ends at %d ms", end), func(t *testing.T) {
			root := repairChoiceProject(t)
			attestRepairChoice(t, root, issueEvidenceAudio, 400, 420)
			code := fmt.Sprintf(editScene+`
a = scene.edit.audio
fade = a.clip(400, %[1]d).fade(in_ms=%[2]d)
scene.set_edit(audio.concat([a.clip(0, 400), fade, a.clip(%[1]d, a.duration_ms)]), issue="strike")`, end, end-400)
			change := saveRecordingScript(t, root, "", code)
			if end > 670 {
				requireProducerChoice(t, change)
				if !containsIssueRange(change.Impact, 670, float64(end)) {
					t.Errorf("impact must identify the fade after 670 ms: %s", change.Impact)
				}
				scriptFailure(t, applyAt(t, root, previewTime, change.ID, "Try the fade past the repair boundary"), "RUN_AUTHORITY_REQUIRED")
				return
			}
			if len(change.Needs) != 0 {
				t.Fatalf("fade ending at %d ms should be covered: %s", end, change.Needs)
			}
			receiptOf(t, applyAt(t, root, previewTime, change.ID, "Apply the covered fade"))
			assertMixFrame(t, scriptEditWAV(t, root, placementMix), 400, 0, 0)
		})
	}
}

func Test_CUE_528_ProducerRemedyCoversFadesBeginningBeforeTheIssue(t *testing.T) {
	for _, start := range []int{151, 150, 149} {
		t.Run(fmt.Sprintf("fade starts at %d ms", start), func(t *testing.T) {
			root := repairChoiceProject(t)
			attestRepairChoice(t, root, issueEvidenceAudio, 400, 420)
			before := scriptEditWAV(t, root, placementMix)
			code := fmt.Sprintf(editScene+`
a = scene.edit.audio
fade = a.clip(%[1]d, 420).fade(in_ms=%[2]d)
scene.set_edit(audio.concat([a.clip(0, %[1]d), fade, a.clip(420, a.duration_ms)]), issue="strike")`, start, 420-start)
			change := saveRecordingScript(t, root, "", code)
			if start < 150 {
				requireProducerChoice(t, change)
				if !containsIssueRange(change.Impact, float64(start), 150) {
					t.Errorf("impact must identify the fade before 150 ms: %s", change.Impact)
				}
				scriptFailure(t, applyAt(t, root, previewTime, change.ID, "Try the fade past the repair boundary"), "RUN_AUTHORITY_REQUIRED")
				assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, before.PCM)
				return
			}
			if len(change.Needs) != 0 {
				t.Fatalf("fade beginning at %d ms should be covered: %s", start, change.Needs)
			}
			receiptOf(t, applyAt(t, root, previewTime, change.ID, "Apply the covered fade before the strike"))
			after := scriptEditWAV(t, root, placementMix)
			assertMixFrame(t, after, start, 0, 0)
			const samplesPerMS = 48 * 2
			assertSamples(t, after.PCM[:start*samplesPerMS], before.PCM[:start*samplesPerMS])
			assertSamples(t, after.PCM[420*samplesPerMS:], before.PCM[420*samplesPerMS:])
		})
	}
}

func Test_CUE_528_ProducerRemedyNamesUncoveredRangesOfALevelChange(t *testing.T) {
	root := repairChoiceProject(t)
	sound, _ := recordingWAV(t, t.TempDir(), "sustain.wav", 2, 48*800, 1800)
	change := saveRecordingScript(t, root, "", editScene+`
project.add_sound("sustain", files["sound"].audio)
scene.place(project.sound("sustain").audio, id="sustain", at_ms=100)`, "sound="+sound)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Place the sustained sound from 100 to 900 ms"))
	attestRepairChoice(t, root, "scene.mix.render()", 400, 420)
	before := scriptEditWAV(t, root, placementMix)
	change = saveRecordingScript(t, root, "", editScene+`scene.placement("sustain").set_gain(-6, issue="strike")`)
	requireProducerChoice(t, change)
	for _, span := range [][2]float64{{100, 150}, {670, 900}} {
		if !containsIssueRange(change.Impact, span[0], span[1]) {
			t.Errorf("impact must identify the gain change from %g to %g ms: %s", span[0], span[1], change.Impact)
		}
	}
	scriptFailure(t, applyAt(t, root, previewTime, change.ID, "Try to lower the whole sound based on the local choice"), "RUN_AUTHORITY_REQUIRED")
	assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, before.PCM)
}

func Test_CUE_528_ProducerRemedyCoversAnIssueSpanningTheWholeScene(t *testing.T) {
	root := repairChoiceProject(t)
	attestRepairChoice(t, root, "scene.mix.render()", 0, repairChoiceDuration)
	before := scriptEditWAV(t, root, placementMix)
	change := saveRecordingScript(t, root, "", editScene+`scene.set_edit(scene.edit.audio.gain(-6), issue="strike")`)
	if len(change.Needs) != 0 {
		t.Fatalf("the issue covering the whole scene should cover its level change: %s", change.Needs)
	}
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Lower the entire reported scene"))
	after := scriptEditWAV(t, root, placementMix)
	assertWAVShape(t, after, 48000, 2, 48*repairChoiceDuration)
	if slices.Equal(after.PCM, before.PCM) {
		t.Fatal("the applied repair must change the scene's audio")
	}
}

func Test_CUE_528_RegenerateChoiceCoversReplacementAndReturnToEarlierTake(t *testing.T) {
	root, _ := performanceEditProject(t)
	prior := takeStereo(t, root, "keeper")
	setEditorialPolicy(t, root, "consultative")
	fileIssue(t, root, "strike", issueEvidenceAudio, 30, 65, "")
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "issue:strike", "regenerate", "Compare a replacement against the preserved original"))
	path, _ := recordingWAV(t, t.TempDir(), "retake.wav", 2, 48*540, -2400)
	replacement := saveRecordingScript(t, root, "", editScene+`scene.add_take("performance", files["retake"].audio, id="retake", issue="strike")`, "retake="+path)
	receiptOf(t, applyAt(t, root, previewTime, replacement.ID, "Retain a replacement recording for the named issue"))
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", verifyIssueCode("strike", "pass", 30, 65, "The replacement has not been selected")), "strike")

	for _, take := range []string{"retake", "keeper"} {
		code := editScene + fmt.Sprintf(`scene.select_take("performance", project.take(%q), issue="strike")`, take)
		change := saveRecordingScript(t, root, "", code)
		if len(change.Needs) != 0 {
			t.Errorf("the producer remedy must cover selecting %s: %s", take, change.Needs)
		}
		receiptOf(t, applyAt(t, root, previewTime, change.ID, "Choose the reading for comparison"))
		assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, takeStereo(t, root, take).PCM)
	}

	const reason = "Keep the earlier take because its delivery is more continuous"
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "issue:strike", "accept", reason))
	const evidence = "The earlier delivery reads intentionally at the strike"
	commitIntake(t, root, verifyIssueCode("strike", "pass", 30, 65, evidence), "Check the producer's acceptance using the earlier source clock")
	requireIssueText(t, evalAt[json.RawMessage](t, root, previewTime, issueExpr("strike")), "regenerate", "accept", reason, evidence)
	assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, prior.PCM)
}

func Test_CUE_529_OnlyAnAudibleChangeInTheVerifiedRangeRequiresRecheck(t *testing.T) {
	root := shiftedIssueProject(t)
	commitIntake(t, root, shiftedIssueRepair, "Apply the local edit")
	const first = "The first committed repair sounds clean"
	commitIntake(t, root, verifyIssueCode("strike", "pass", 130, 170, first), "Verify the first repair")
	approved := evalAt[json.RawMessage](t, root, previewTime, approvalsExpr)
	before := scriptEditWAV(t, root, placementMix)
	commitIntake(t, root, editScene+`scene.add_envelope(id="outside", start_ms=250, end_ms=285, gain_db=-5)`, "Change an unrelated passage")
	assertSamples(t, scriptEditWAV(t, root, placementMix).PCM[130*96:170*96], before.PCM[130*96:170*96])
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", verifyIssueCode("strike", "pass", 130, 170, "No new check is due")), "strike")

	commitIntake(t, root, editScene+`scene.add_envelope(id="inside", start_ms=140, end_ms=165, gain_db=-3)`, "Change the already verified passage")
	requireNextIssue(t, root, "strike")
	next := callScript(t, root, "", previewTime, "", "next")
	successJSON[json.RawMessage](t, next)
	if !containsIssueRange(next.body, 140, 165) && !containsIssueRange(next.body, 130, 170) {
		t.Errorf("next must show the affected range requiring a new check: %s", next.body)
	}
	const second = "The further change still sounds clean"
	commitIntake(t, root, verifyIssueCode("strike", "pass", 130, 170, second), "Verify the new committed sound")
	requireIssueText(t, evalAt[json.RawMessage](t, root, previewTime, issueExpr("strike")), first, second)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, approvalsExpr), approved)
}

func Test_CUE_531_CandidatePreviewUsesFrozenMixAndMatchesAppliedStereoFrames(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 3000, 1200)
	commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="accent", at_ms=45)`, "Place an accent inside the audition")
	fileIssue(t, root, "strike", issueEvidenceAudio, 50, 90, "")
	chooseIssue(t, root, "strike", "edit", "Compare local changes while preserving the accent")
	before := scriptEditWAV(t, root, placementMix)
	output := passageReports(t, root, editScene+`
base = scene.edit.audio
first = scene.candidate("Lower dialogue", edit=base.gain(-6), issue="strike")
second = scene.candidate("Higher dialogue", edit=base.gain(3), issue="strike")
scene.placement("accent").set_position(at_ms=220, issue="strike")
first.listen(50, 90)
second.listen(50, 90)
`)
	byLabel := make(map[string]savedChange)
	for _, change := range output.Changes {
		byLabel[change.Label] = change
	}
	if len(byLabel) != 3 {
		t.Fatalf("expected two named alternatives and the later working edit, got %+v", output.Changes)
	}
	waves := make(map[string]listeningWAV)
	for _, label := range []string{"Lower dialogue", "Higher dialogue"} {
		change := byLabel[label]
		if change.ID == "" || len(change.Previews) != 1 {
			t.Fatalf("candidate %q must have exactly one bound audio ID: %+v", label, change)
		}
		var id string
		requireOK(t, json.Unmarshal(change.Previews[0], &id))
		if id == "" {
			t.Fatalf("candidate %q preview has an empty audio ID", label)
		}
		assertChangePreviewRef(t, root, change, listeningAudio{ID: id})
		waves[label] = playbackWAV(t, listenAt(t, root, previewTime, id, "--stereo").Audio)
		assertWAVShape(t, waves[label], 48000, 2, 40*48)
	}
	lower, higher := waves["Lower dialogue"], waves["Higher dialogue"]
	assertMixFrame(t, lower, 0, 2704, 2704)
	assertMixFrame(t, higher, 0, 5438, 5438)
	assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, before.PCM)
	receiptOf(t, applyAt(t, root, previewTime, byLabel["Lower dialogue"].ID, "Apply exactly the quieter candidate"))
	final := scriptEditWAV(t, root, placementMix)
	assertSamples(t, final.PCM[50*96:90*96], lower.PCM)
	if slices.Equal(final.PCM[50*96:90*96], higher.PCM) {
		t.Fatal("alternatives must have different preview samples")
	}
}
