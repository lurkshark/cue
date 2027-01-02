package evals_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	unfinishedBell = `scene.effect("Bell", description="One strike from the end of the pier", id="signal")`
	placeBell      = `scene.place(scene.track("signal"), id="bell-position", at_ms=150)`
)

var (
	unplacedReason = regexp.MustCompile(`(?i)unplaced|unused|missing.*placement|no.*placement|never.*(play|plac|includ)|not.*(play|plac|mix|includ)|place.*(sound|track|cue)`)
	outdatedReason = regexp.MustCompile(`(?i)outdat|chang|stale|differ|older|current.*script|script.*match`)
)

type unfinishedFinding struct {
	scene, job, take string
	cues             []string
	reason           *regexp.Regexp
}

func unplacedBell() unfinishedFinding {
	return unfinishedFinding{scene: decisionScene, job: "signal", take: "take:signal-take", reason: unplacedReason}
}

func outdatedPerformance(take string, cues ...string) unfinishedFinding {
	return unfinishedFinding{scene: decisionScene, job: "performance", take: take, cues: cues, reason: outdatedReason}
}

func requireUnfinishedFindings(t *testing.T, raw json.RawMessage, want ...unfinishedFinding) {
	t.Helper()
	var findings []map[string]json.RawMessage
	if len(raw) != 0 {
		requireOK(t, json.Unmarshal(raw, &findings))
	}
	if len(findings) != len(want) {
		t.Errorf("got %d unfinished entries, want %d: %s", len(findings), len(want), raw)
	}
	for _, expected := range want {
		found := false
		for _, finding := range findings {
			if !unfinishedRef(finding["scene"], "scene:", expected.scene) ||
				!unfinishedRef(finding["take"], "take:", expected.take) ||
				!unfinishedRef(finding["job"], "cue:", expected.job) && !unfinishedRef(finding["cue"], "cue:", expected.job) {
				continue
			}
			found = true
			var reason string
			if json.Unmarshal(finding["reason"], &reason) != nil || !expected.reason.MatchString(reason) {
				t.Errorf("unfinished %s in %s must explain %s: %s", expected.job, expected.scene, expected.reason, raw)
			}
			if len(expected.cues) != 0 {
				requireChangedCues(t, finding, expected.cues)
			}
		}
		if !found {
			t.Errorf("unfinished entries must associate scene %s, job or cue %s, and take %s: %s", expected.scene, expected.job, expected.take, raw)
		}
	}
}

func unfinishedRef(value json.RawMessage, prefix, want string) bool {
	var got string
	if json.Unmarshal(value, &got) != nil {
		return false
	}
	want = strings.TrimPrefix(want, prefix)
	return strings.TrimPrefix(got, prefix) == want || prefix == "cue:" && strings.HasSuffix(got, ":cue:"+want)
}

func requireChangedCues(t *testing.T, finding map[string]json.RawMessage, want []string) {
	t.Helper()
	for _, name := range []string{"cues", "changed_cues", "differing_cues"} {
		raw, ok := finding[name]
		if !ok {
			continue
		}
		var cues []json.RawMessage
		if json.Unmarshal(raw, &cues) != nil || len(cues) != len(want) {
			t.Errorf("changed cues = %s, want %q", raw, want)
			return
		}
		for _, id := range want {
			if !slices.ContainsFunc(cues, func(cue json.RawMessage) bool {
				if unfinishedRef(cue, "cue:", id) {
					return true
				}
				var record map[string]json.RawMessage
				return json.Unmarshal(cue, &record) == nil &&
					(unfinishedRef(record["cue"], "cue:", id) || unfinishedRef(record["id"], "cue:", id))
			}) {
				t.Errorf("changed cues omit %q: %s", id, raw)
			}
		}
		return
	}
	t.Errorf("unfinished recording omits the list of changed cues %q: %v", want, finding)
}

func checkUnfinished(t *testing.T, root, target string, want ...unfinishedFinding) commandResult {
	t.Helper()
	result := callScript(t, root, "", previewTime, "", "check", target)
	if len(want) != 0 {
		if result.status == 0 {
			t.Errorf("check %s succeeded with unfinished work: %s", target, result.body)
		} else {
			scriptFailure(t, result, "")
		}
	} else if result.status != 0 {
		t.Errorf("check %s failed after the work was settled: %s", target, result.body)
	}
	var response struct{ Unfinished json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &response))
	requireUnfinishedFindings(t, response.Unfinished, want...)
	return result
}

func unfinishedStatusEntries(status json.RawMessage) json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(status, &fields) != nil {
		if strings.HasPrefix(string(status), "[") {
			return status
		}
		return nil
	}
	if raw, ok := fields["unfinished"]; ok {
		return raw
	}
	for _, section := range []string{"production", "editorial"} {
		var details map[string]json.RawMessage
		if json.Unmarshal(fields[section], &details) == nil && details["unfinished"] != nil {
			return details["unfinished"]
		}
	}
	return nil
}

func unfinishedBellScene(t *testing.T, extra string) string {
	t.Helper()
	root := layeredFixture(t, unfinishedBell+"\n"+extra, 360, func(frame, channel int) int16 {
		if 120 <= frame/48 && frame/48 < 200 {
			return 0
		}
		return [2]int16{900, -700}[channel]
	})
	layeredTake(t, root, "signal", "signal-take", 35, layeredStereo(1800, -2100))
	return root
}

func Test_CUE_676_UnplacedSoundsTrackTheirRecordingAndScriptCue(t *testing.T) {
	root := unfinishedBellScene(t, `scene.ambience("Air", description="Wind brushing the railing", id="room", duration_ms=60)
scene.music("End", description="A short original closing chord", id="closing-score", duration_ms=45)`)
	layeredTake(t, root, "room", "room-take", 60, layeredStereo(1400, 1000))
	layeredTake(t, root, "closing-score", "score-take", 45, layeredStereo(1800, 1000))
	room := unfinishedFinding{scene: decisionScene, job: "room", take: "take:room-take", reason: unplacedReason}
	score := unfinishedFinding{scene: decisionScene, job: "closing-score", take: "take:score-take", reason: unplacedReason}
	checkUnfinished(t, root, decisionScene, unplacedBell(), room, score)

	commitIntake(t, root, editScene+placeBell, "Place the selected bell track")
	checkUnfinished(t, root, decisionScene, room, score)
	commitIntake(t, root, editScene+`scene.place(scene.take("room").audio.clip(3, 55).gain(-3), id="treated-room", at_ms=30)`, "Place audio made from the selected room recording")
	checkUnfinished(t, root, decisionScene, score)
	commitIntake(t, root, editScene+`scene.cue("closing-score").remove()`, "Remove the unplayed score cue from the script")
	checkUnfinished(t, root, decisionScene)
}

func Test_CUE_676_IntegratedSoundsNeedNoSeparatePlacement(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", unfinishedBell)
	layeredTake(t, root, "performance", "integrated-performance", 300, layeredStereo(1000, 900))
	checkUnfinished(t, root, decisionScene)
	checkUnfinished(t, root, "program")
}

func Test_CUE_677_ImportedRecordingReportsOnlyItsChangedCuesUntilAccepted(t *testing.T) {
	root := unfinishedBellScene(t, `scene.say(voice, "The ferry is here.", id="closing", direction="Quietly")
voice.set_provider_voice("initial-offline-voice")`)
	commitIntake(t, root, editScene+placeBell, "Place the unchanged bell")
	const original = "take:chapter-dialogue"
	approveDecisionTargets(t, root, original)
	commitIntake(t, root, `project.voice("keeper").set_provider_voice("another-offline-voice")`, "Change the provider's voice without rewriting the recording job")
	checkUnfinished(t, root, decisionScene)

	commitIntake(t, root, decisionLineEdit+"\n"+authoringScene+`.line("closing").set_direction("With urgency")`, "Change one line and another line's direction")
	requireApprovalState(t, root, original, "stale")
	checkUnfinished(t, root, decisionScene, outdatedPerformance(original, "opening", "closing"))

	approveDecisionTargets(t, root, original)
	result := callInNewProcess(t, root, previewTime, "check", decisionScene)
	response := successJSON[struct{ Unfinished json.RawMessage }](t, result)
	requireUnfinishedFindings(t, response.Unfinished)
	if chosen := evalAt[string](t, root, previewTime, selectedPerformance+".ref"); chosen != original {
		t.Errorf("approving the difference changed the selection from %s to %s", original, chosen)
	}
	commitIntake(t, root, authoringScene+`.line("opening").set_text("The lantern is still.")`+"\n"+authoringScene+`.line("closing").set_direction("Quietly")`, "Change the dialogue again and restore the old direction")
	checkUnfinished(t, root, decisionScene, outdatedPerformance(original, "opening"))
}

func Test_CUE_677_GeneratedRecordingReportsChangesToItsIntegratedSound(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", unfinishedBell)
	permittedPlanningReference(t, root)
	order := createOrder(t, root, previewTime, keeperRequests, "Record the original dialogue and bell")
	setOrderBudget(t, root, previewTime, 20000)
	authorizeSubmit(t, root, order, 20000)
	result := submitAt(t, root, order, previewTime, checkedSpeech(t, 200, "audio/mpeg", fixtureSpeech(t)))
	orderSubmittedParts(t, result, true)
	part := assertSubmitState(t, result, order.Parts[0], "recorded")
	if selected := evalAt[string](t, root, previewTime, selectedPerformance+".ref"); selected != part.Take || part.Take == "" {
		t.Fatalf("the generated take must be selected before rewriting, got %q for %q", selected, part.Take)
	}
	checkUnfinished(t, root, decisionScene)

	commitIntake(t, root, editScene+`scene.set_script(scene.script.text.replace("One strike from the end of the pier", "Two quick chimes across the harbor"))`, "Change the sound described in the integrated performance")
	checkUnfinished(t, root, decisionScene, outdatedPerformance(part.Take, "signal"))
}

func Test_CUE_677_RewritingALayeredSoundOnlyOutdatesItsOwnRecording(t *testing.T) {
	root := unfinishedBellScene(t, "")
	commitIntake(t, root, editScene+placeBell, "Place the original bell recording")
	commitIntake(t, root, editScene+`scene.set_script(scene.script.text.replace("One strike from the end of the pier", "Two quick chimes across the harbor"))`, "Rewrite only the bell cue")
	checkUnfinished(t, root, decisionScene, unfinishedFinding{
		scene: decisionScene, job: "signal", take: "take:signal-take", cues: []string{"signal"}, reason: outdatedReason,
	})
}

func Test_CUE_678_UnfinishedScenesBlockCheckApprovalAndReleaseGuidance(t *testing.T) {
	for _, name := range []string{"unplaced sound", "outdated recording"} {
		t.Run(name, func(t *testing.T) {
			var root string
			var finding unfinishedFinding
			if name == "unplaced sound" {
				root, finding = unfinishedBellScene(t, ""), unplacedBell()
				approveDecisionTargets(t, root, decisionVoice, decisionScript, "take:chapter-dialogue", finding.take)
			} else {
				root, finding = policyRecordingProject(t), outdatedPerformance(decisionTake, "opening")
				listeningCache(t)
				commitIntake(t, root, decisionLineEdit, "Rewrite the recorded line")
				approveDecisionTargets(t, root, decisionVoice, decisionScript)
			}
			commitIntake(t, root, nextBrief, "Complete the production brief")
			for _, ref := range []string{decisionScene, "program"} {
				checkUnfinished(t, root, ref, finding)
			}
			approval := attestDecision(t, root, previewTime, decisionScene, "approve", "Review the scene with intact recordings")
			if approval.status == 0 {
				t.Errorf("unfinished scene could be approved: %s", approval.body)
			} else {
				requireDecisionDiagnostic(t, approval, "", decisionScene)
			}
			attestNextScene(t, root, decisionScene)
			attestNextScene(t, root, finding.take)
			if name == "unplaced sound" {
				attestNextScene(t, root, "take:chapter-dialogue")
			}
			for _, refs := range [][]string{nil, {decisionScene}} {
				_, next := readNext(t, root, refs...)
				requireNoReleaseGuidance(t, next)
			}
			successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "render", decisionScene))
			render := programRenderRef(t, renderProgram(t, root))
			attestNextScene(t, root, render)
			_, next := readNext(t, root)
			requireNoReleaseGuidance(t, next)
		})
	}
}

func Test_CUE_678_CheckLimitsUnfinishedWorkToActiveScenesInTheTarget(t *testing.T) {
	root := unfinishedBellScene(t, "")
	commitIntake(t, root, addProgramScene("08", ""), "Add a second scene")
	otherAudio := layeredSignal(t, "other-performance", 230, layeredStereo(1200, -700))
	commitRecording(t, root, "08", "performance", "other-performance", otherAudio)
	checkUnfinished(t, root, "scene:08")
	checkUnfinished(t, root, "program", unplacedBell())

	commitIntake(t, root, authoringScene+`.retire("Hold this scene for another cut")`, "Retire the unfinished scene")
	checkUnfinished(t, root, "program")
}

func Test_CUE_678_CheckFindsUnplacedSoundAgainAfterExplicitCueRestoration(t *testing.T) {
	root := layeredFixture(t, `scene.effect("bell", description="One strike.", id="cue-1", duration_ms=400)`, 100, layeredStereo(1100, 1100))
	layeredTake(t, root, "cue-1", "bell", 400, layeredStereo(2300, 2300))
	original := evalAt[string](t, root, previewTime, authoringScene+".script.text")
	bell := unfinishedFinding{scene: decisionScene, job: "cue-1", take: "take:bell", reason: unplacedReason}
	checkUnfinished(t, root, decisionScene, bell)

	commitIntake(t, root, authoringScene+`.cue("cue-1").remove()`, "Remove the unplaced bell from the script")
	checkUnfinished(t, root, decisionScene)

	commitIntake(t, root, authoringScene+".set_script("+strconv.Quote(original)+")", "Restore the script with the explicit bell ID")
	checkUnfinished(t, root, decisionScene, bell)
}

func Test_CUE_678_ReusedRecordingIsUsableWhileItsCueIsUnplaced(t *testing.T) {
	root := matchingBellProject(t)
	source := submitReusableRecording(t, root, bellRequests, "Record the source bell for reuse")
	const localID = "unplaced-echo"
	commitIntake(t, root, reuseBellScript(source.Take, localID), "Reuse the bell as the echo")

	const target = "scene:08"
	const selected = "take:" + localID
	result := checkUnfinished(t, root, target, unfinishedFinding{
		scene: target, job: "echo", take: selected, reason: unplacedReason,
	})
	var report struct {
		Jobs []struct {
			Job string
			recordingJobState
		}
	}
	requireOK(t, json.Unmarshal(result.body, &report))
	var echo recordingJobState
	for _, job := range report.Jobs {
		if job.Job == "echo" {
			echo = job.recordingJobState
			break
		}
	}
	if echo.Status != "usable" || echo.Take != selected {
		t.Errorf("the unplaced echo must still report the reused recording %s as usable: %s", selected, result.body)
	}
}

func requireNoReleaseGuidance(t *testing.T, next nextGuidance) {
	t.Helper()
	if slices.Contains(next.NextArgs, "render") || strings.Contains(next.Script, ".publish(") {
		t.Errorf("unfinished work must prevent render and publish guidance: %q, %q", next.NextArgs, next.Script)
	}
}

func Test_CUE_679_NextScriptsPlaceUnmixedAndPartlyMixedSounds(t *testing.T) {
	for _, partlyMixed := range []bool{false, true} {
		name := "first mix"
		if partlyMixed {
			name = "existing mix"
		}
		t.Run(name, func(t *testing.T) {
			root := unfinishedBellScene(t, "")
			commitIntake(t, root, nextBrief+"\n"+editScene+`take = scene.take("performance")
take.set_mark("opening", start_ms=35, end_ms=105)
take.set_mark("signal", start_ms=150)`, "Finish intake and mark a clear position for the bell")
			if partlyMixed {
				layeredSound(t, root, "special-intro", 30, layeredStereo(600, 800))
				commitIntake(t, root, editScene+`scene.place(project.sound("special-intro").audio, id="existing-intro", at_ms=15)`, "Keep an unrelated layer in the existing mix")
				attestNextScene(t, root, decisionScene)
			}
			_, next := readNext(t, root, decisionScene)
			if !partlyMixed && !strings.Contains(next.Script, ".suggest_mix(") {
				t.Fatalf("unmixed scene should get a runnable suggest_mix script, got %q: %q", next.Task, next.Script)
			}
			if partlyMixed && strings.Contains(next.Script, ".suggest_mix(") {
				t.Errorf("a scene with a mix needs a placement script: %q", next.Script)
			}
			saveNextScript(t, root, next, runFilledNextStep(t, root, next, placementAnswer, ""))
			checkUnfinished(t, root, decisionScene)
			mix := scriptEditWAV(t, root, placementMix)
			// Only the recorded bell goes below the dialogue's floor of -700.
			if !slices.ContainsFunc(mix.PCM, func(sample int16) bool { return sample < -900 }) {
				t.Error("the resulting mix does not play the recorded bell")
			}
			if cue := evalAt[string](t, root, previewTime, authoringScene+`.cue("signal").id`); cue != "signal" {
				t.Errorf("the placement must preserve the bell cue, got %q", cue)
			}
			if partlyMixed && placementStart(t, root, "existing-intro") != 15 {
				t.Error("the existing layer moved while placing the missing bell")
			}
			_, after := readNext(t, root, decisionScene)
			if after.Task == next.Task || after.Script == next.Script {
				t.Errorf("next did not move on after applying the placement script: %q", after.Task)
			}
		})
	}
}

func placementAnswer(name string) string {
	switch {
	case strings.Contains(name, "cue"), strings.Contains(name, "track"), strings.Contains(name, "job"):
		return "signal"
	case strings.Contains(name, "id"):
		return "new-bell-placement"
	case strings.Contains(name, "offset"), strings.Contains(name, "gain"), strings.Contains(name, "pan"):
		return "0"
	default:
		return "150"
	}
}

func Test_CUE_679_NextRecordingScriptReplacesTheOutdatedSelection(t *testing.T) {
	root := policyRecordingProject(t)
	listeningCache(t)
	commitIntake(t, root, nextBrief+"\n"+decisionLineEdit, "Rewrite the old line after recording")
	_, next := readNext(t, root)
	explanation := strings.ToLower(next.Task + " " + next.Reason)
	if !strings.Contains(explanation, "approv") ||
		!regexp.MustCompile(`keep|accept|retain|use|stick with`).MatchString(explanation) {
		t.Errorf("the recording guidance should explain approving %s to keep it: %s", decisionTake, next.Reason)
	}

	const replacement = "rewritten-performance"
	path := layeredSignal(t, replacement, 230, layeredStereo(4300, -2600))
	result := runFilledNextStep(t, root, next, func(string) string { return replacement }, path)
	saveNextScript(t, root, next, result)
	if selected := evalAt[string](t, root, previewTime, selectedPerformance+".ref"); selected == decisionTake {
		// Adding an alternate does not necessarily select it. Follow the next
		// offered script to finish the change in that case.
		_, choose := readNext(t, root, decisionScene)
		saveNextScript(t, root, choose, runFilledNextStep(t, root, choose, func(string) string { return replacement }, ""))
	}
	if selected := evalAt[string](t, root, previewTime, selectedPerformance+".ref"); selected != "take:"+replacement {
		t.Errorf("following the recording guidance selected %q, want take:%s", selected, replacement)
	}
	checkUnfinished(t, root, decisionScene)
	_, after := readNext(t, root)
	if after.Task == next.Task {
		t.Errorf("next repeated the outdated recording task after replacement: %q", after.Task)
	}
}

func Test_CUE_635_NextPlacesRecordedSoundsBeforeAskingForMissingRecordings(t *testing.T) {
	root := unfinishedBellScene(t, "")
	commitIntake(t, root, nextBrief+"\n"+decisionLineEdit+"\n"+addProgramScene("08", ""), "Rewrite the first scene and write an unrecorded second scene")
	_, next := readNext(t, root)
	if !strings.Contains(next.Script, ".suggest_mix(") {
		t.Errorf("placing the recorded bell should come before recording scene:08, got %q with %q", next.Task, next.Script)
	}
}

func Test_CUE_641_StatusReportsTheSameUnfinishedWorkAsCheck(t *testing.T) {
	root := unfinishedBellScene(t, "")
	commitIntake(t, root, decisionLineEdit+"\n"+addProgramScene("08", ""), "Rewrite the opening and add another scene")
	otherAudio := layeredSignal(t, "other-performance", 230, layeredStereo(1200, -700))
	commitRecording(t, root, "08", "performance", "other-performance", otherAudio)
	want := []unfinishedFinding{unplacedBell(), outdatedPerformance("take:chapter-dialogue", "opening")}
	checkUnfinished(t, root, "program", want...)
	t.Run("project", func(t *testing.T) {
		status := evalAt[json.RawMessage](t, root, previewTime, "project.status()")
		requireUnfinishedFindings(t, unfinishedStatusEntries(status), want...)
	})
	t.Run("project scoped to a scene", func(t *testing.T) {
		status := evalAt[json.RawMessage](t, root, previewTime, `project.status(ref="scene:07")`)
		requireUnfinishedFindings(t, unfinishedStatusEntries(status), want...)
		other := evalAt[json.RawMessage](t, root, previewTime, `project.status(ref="scene:08")`)
		requireUnfinishedFindings(t, unfinishedStatusEntries(other))
	})
	t.Run("scene property", func(t *testing.T) {
		status := evalAt[json.RawMessage](t, root, previewTime, authoringScene+".status")
		requireUnfinishedFindings(t, unfinishedStatusEntries(status), want...)
		if got := evalAt[string](t, root, previewTime, `project.scene("08").status`); got != "ready" {
			t.Errorf("scene with no unfinished entries lost its readiness status: %q", got)
		}
	})
}
