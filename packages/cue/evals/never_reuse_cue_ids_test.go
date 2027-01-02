package evals_test

import (
	"regexp"
	"strconv"
	"testing"
)

const cueIDTestDialogue = "@keeper #opening\nThe lantern is moving."

func Test_CUE_432_NewSoundDoesNotInheritRemovedSoundsTake(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", "")
	const setScript = authoringScene + ".set_script("
	const scriptText = authoringScene + ".script.text"
	commitIntake(t, root, setScript+strconv.Quote(cueIDTestDialogue+"\n\n[effect bell 400ms] One strike.")+")", "Write an unnamed bell cue")
	original := evalAt[string](t, root, previewTime, scriptText)
	assertScriptIncludes(t, original, "[effect bell #cue-1 400ms]")
	dir := t.TempDir()
	voice, _ := recordingWAV(t, dir, "voice.wav", 2, 4800, 1100)
	bell, _ := recordingWAV(t, dir, "bell.wav", 2, 19200, 2300)
	commitRecording(t, root, "07", "performance", "keeper", voice)
	commitRecording(t, root, "07", "cue-1", "bell", bell)
	commitIntake(t, root, editScene+`scene.place(scene.track("cue-1"), id="original-bell", at_ms=20)`, "Place the original bell")
	assertRecordingCheck(t, root, false, map[string]recordingJobState{
		"performance": {"usable", "take:keeper"},
		"cue-1":       {"usable", "take:bell"},
	})

	commitIntake(t, root, editScene+`scene.placement("original-bell").remove()
`+setScript+strconv.Quote(cueIDTestDialogue)+")", "Remove the bell and its placement")
	commitIntake(t, root, setScript+strconv.Quote(cueIDTestDialogue+"\n\n[effect footsteps 400ms] Two quick steps.")+")", "Add unnamed footsteps")
	changed := evalAt[string](t, root, previewTime, scriptText)
	assigned := regexp.MustCompile(`(?m)^\[effect footsteps #([a-zA-Z0-9_-]+) 400ms\]`).FindStringSubmatch(changed)
	if len(assigned) != 2 {
		t.Fatalf("the footsteps need an ID in the script, got %q", changed)
	}
	if assigned[1] != "cue-2" {
		t.Errorf("the footsteps got ID %q, want cue-2 after the removed bell", assigned[1])
	}
	assertRecordingCheck(t, root, true, map[string]recordingJobState{
		"performance": {"usable", "take:keeper"},
		assigned[1]:   {"missing", ""},
	})

	commitIntake(t, root, setScript+strconv.Quote(original)+")", "Restore the saved script with its explicit bell ID")
	if restored := evalAt[string](t, root, previewTime, scriptText); restored != original {
		t.Errorf("restored script = %q, want %q", restored, original)
	}
	commitIntake(t, root, editScene+`scene.place(scene.track("cue-1"), id="restored-bell", at_ms=20)`, "Place the restored bell")
	assertRecordingCheck(t, root, false, map[string]recordingJobState{
		"performance": {"usable", "take:keeper"},
		"cue-1":       {"usable", "take:bell"},
	})
}

func Test_CUE_432_NewLineDoesNotInheritRemovedLinesTiming(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", `scene.say(voice, "Wait at the pier.", id="cue-1")`)
	path, _ := recordingWAV(t, t.TempDir(), "recording.wav", 2, 19200, 1100)
	commitRecording(t, root, "07", "performance", "keeper", path)
	commitIntake(t, root, `project.take("keeper").set_mark("cue-1", start_ms=100, end_ms=200)`, "Confirm the second line on the performance")
	saved := saveRecordingScript(t, root, "", `scene = `+authoringScene+`
sound = project.add_sound("bell", files["recording"].audio)
scene.place(sound.audio, id="after-line", after=scene.line("cue-1"), offset_ms=25)`, "recording="+path)
	receiptOf(t, applyAt(t, root, previewTime, saved.ID, "Place the bell after the confirmed line"))

	const placement = authoringScene + `.placement("after-line")`
	type position struct {
		StartMS          int    `json:"start_ms"`
		UnresolvedReason string `json:"unresolved_reason"`
	}
	if before := evalAt[position](t, root, previewTime, placement); before.StartMS != 225 || before.UnresolvedReason != "" {
		t.Fatalf("the original placement should resolve at 225 ms, got %+v", before)
	}
	const setScript = authoringScene + ".set_script("
	commitIntake(t, root, setScript+strconv.Quote(cueIDTestDialogue)+")", "Remove the confirmed line")
	if removed := evalAt[position](t, root, previewTime, placement); removed.UnresolvedReason == "" {
		t.Fatal("the placement should be unresolved after removing its anchor")
	}
	commitIntake(t, root, setScript+strconv.Quote(cueIDTestDialogue+"\n\n@keeper\nCheck the door.")+")", "Add a different unnamed line")
	if after := evalAt[position](t, root, previewTime, placement); after.UnresolvedReason == "" {
		t.Errorf("the new line unexpectedly resolved the old placement at %d ms", after.StartMS)
	}
}

func Test_CUE_432_ProjectScriptAdvancesPastOlderCueIDsAfterRestart(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+`scene.pause(150, id="cue-9")`, "Write the pier scene with a numbered pause")
	commitIntake(t, root, authoringScene+`.cue("cue-9").remove()`, "Remove the numbered pause")
	commitIntake(t, root, authoringScene+`.line("opening").set_text("The lantern has stopped.")`, "Revise the opening line")
	commitIntake(t, root, authoringScene+`.line("opening").set_direction("Quietly")`, "Revise the delivery")

	const replacement = "[scene 07] The pier\n" + cueIDTestDialogue + `

[pause 250ms]

[scene 08] The shed
@keeper #entry
The door is open.

[pause 300ms]`
	result := callInNewProcess(t, root, previewTime, "run", "-e", "project.set_script("+strconv.Quote(replacement)+")")
	change := onlyChange(t, decodePreview(t, result))
	receiptOf(t, callInNewProcess(t, root, previewTime, "apply", change.ID, "--reason", "Save the screenplay from a fresh process"))
	assertScriptIncludes(t, evalAt[string](t, root, previewTime, authoringScene+".script.text"), "[pause 250ms #cue-10]")
	assertScriptIncludes(t, evalAt[string](t, root, previewTime, `project.scene("08").script.text`), "[pause 300ms #cue-1]")
}

func Test_CUE_432_ScriptReplacementReservesCuesRemovedInSameRun(t *testing.T) {
	for _, removed := range []struct{ name, code string }{
		{"screenplay", `scene.set_script(` + strconv.Quote(cueIDTestDialogue+"\n\n[pause 150ms]") + `)
scene.set_script(` + strconv.Quote(cueIDTestDialogue) + `)`},
		{"typed-edit", `scene.pause(150, id="cue-1")
scene.cue("cue-1").remove()`},
	} {
		t.Run(removed.name, func(t *testing.T) {
			root := authoringProject(t)
			commitIntake(t, root, authoringSetup, "Write the pier scene")
			code := "scene = " + authoringScene + "\n" + removed.code + "\n" +
				"scene.set_script(" + strconv.Quote(cueIDTestDialogue+"\n\n[pause 250ms]") + ")\nreport(scene.script.text)"
			_, staged := preview(t, root, previewTime, code)
			requireAuthoringReports(t, staged, 1)
			assertScriptIncludes(t, passageReport[string](t, staged, 0), "[pause 250ms #cue-2]")
		})
	}
}

func Test_CUE_432_AssignedIDsFollowExplicitIDsAnywhereInReplacement(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup, "Write the pier scene")
	const replacement = cueIDTestDialogue + `

[pause 125ms]

[pause 250ms #cue-17]

[pause 375ms]`
	commitIntake(t, root, authoringScene+".set_script("+strconv.Quote(replacement)+")", "Assign two IDs around an explicit numbered pause")
	text := evalAt[string](t, root, previewTime, authoringScene+".script.text")
	assertScriptSequence(t, text, "[pause 125ms #cue-18]", "[pause 250ms #cue-17]", "[pause 375ms #cue-19]")
}
