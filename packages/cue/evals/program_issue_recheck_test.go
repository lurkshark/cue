package evals_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const (
	programIssueID       = "program-strike"
	programIssueStart    = 430
	programIssueEnd      = 450
	programIssueEvidence = "The strike is softer in the committed program"
	programStrikeGain    = programScript + `program.placement("strike").set_gain(-12)`
)

type programIssueRange struct {
	StartMS int `json:"start_ms"`
	EndMS   int `json:"end_ms"`
}

type programIssueStatus struct {
	State      string
	CheckRange *programIssueRange `json:"check_range"`
}

func (r programIssueRange) samples(wav listeningWAV) []int16 {
	return wav.PCM[r.StartMS*layeredSamplesPerMS : r.EndMS*layeredSamplesPerMS]
}

func verifiedProgramIssue(t *testing.T, position string) string {
	t.Helper()
	root := recordedProgram(t, 3)
	layeredSound(t, root, "strike", programIssueEnd-programIssueStart, layeredStereo(2600, -1900))
	commitIntake(t, root, programScript+`program.place(project.sound("strike").audio, id="strike", `+position+`)`, "Place a strike under the second chapter")
	commitIntake(t, root, `scene = project.scene("08")`+"\n"+fileIssueCode(programIssueID, programMix, programIssueStart, programIssueEnd, ""), "Report the strike as heard in the assembled program")
	chooseIssue(t, root, programIssueID, "edit", "Lower the strike under the dialogue")
	commitIntake(t, root, programScript+`program.placement("strike").set_gain(-6, issue="program-strike")`, "Apply the chosen edit to the program placement")
	commitIntake(t, root, verifyIssueCode(programIssueID, "pass", programIssueStart, programIssueEnd, programIssueEvidence), "Close the issue after checking the committed program")
	requireClosedProgramIssue(t, root)
	return root
}

func requireClosedProgramIssue(t *testing.T, root string) {
	t.Helper()
	issue := evalAt[json.RawMessage](t, root, previewTime, issueExpr(programIssueID))
	requireIssueText(t, issue, programIssueEvidence)
	var status programIssueStatus
	requireOK(t, json.Unmarshal(issue, &status))
	if status.State != "closed" || status.CheckRange != nil {
		t.Fatalf("the verified program passage should stay closed, got %s", issue)
	}
}

func requireProgramIssueRecheck(t *testing.T, root string, affected programIssueRange) programIssueRange {
	t.Helper()
	issue := evalAt[json.RawMessage](t, root, previewTime, issueExpr(programIssueID))
	var status programIssueStatus
	requireOK(t, json.Unmarshal(issue, &status))
	if status.State != "verify" || status.CheckRange == nil {
		t.Fatalf("changed program audio should require another check, got state %q and range %+v", status.State, status.CheckRange)
	}
	check := *status.CheckRange
	if check.StartMS > affected.StartMS || check.EndMS < affected.EndMS {
		t.Errorf("program check range %+v should cover the affected passage %+v", check, affected)
	}
	requireIssueText(t, issue, programIssueEvidence)
	result := callScript(t, root, "", previewTime, "", "next")
	next := successJSON[struct {
		Task     string
		NextArgs []string `json:"next_args"`
		Learn    []string
	}](t, result)
	if !strings.Contains(next.Task, programIssueID) || !slices.Contains(next.Learn, "cue help issue.verify") || len(next.NextArgs) == 0 {
		t.Errorf("next should guide the check of %s, got %+v", programIssueID, next)
	}
	if !containsIssueRange(result.body, float64(check.StartMS), float64(check.EndMS)) {
		t.Errorf("next should give the same program check range %+v, got %s", check, result.body)
	}
	return check
}

func Test_CUE_529_ClosedProgramIssueRechecksAudibleChanges(t *testing.T) {
	issueRange := programIssueRange{programIssueStart, programIssueEnd}
	for _, test := range []struct{ name, edit, audio string }{
		{"scene edit", `project.scene("08").add_envelope(id="quieter", start_ms=30, end_ms=50, gain_db=-6)`, programMix},
		{"gap", programScript + `program.set_gap(before="08", ms=80)`, programMix},
		{"overlap", programScript + `program.overlap("08", "09", ms=390)`, programMix},
		{"program sound", programStrikeGain, programMix},
		{"order", programScript + `program.set_order(["07", "09", "08"])`, programMix},
		{"delivery settings", programScript + `program.set_delivery(gain_db=-6)`, programMaster},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := verifiedProgramIssue(t, "at_ms=430")
			before := issueRange.samples(scriptEditWAV(t, root, test.audio))
			pending := saveRecordingScript(t, root, "", test.edit)
			requireClosedProgramIssue(t, root)
			receiptOf(t, applyAt(t, root, previewTime, pending.ID, "Commit a second edit affecting the verified passage"))
			after := issueRange.samples(scriptEditWAV(t, root, test.audio))
			if slices.Equal(before, after) {
				t.Fatal("fixture must change the audio in the verified program passage")
			}
			requireProgramIssueRecheck(t, root, issueRange)
		})
	}
}

func Test_CUE_529_ClosedProgramIssueStaysClosedWhenItsAudioIsUnchanged(t *testing.T) {
	root := verifiedProgramIssue(t, "at_ms=430")
	originalRange := programIssueRange{programIssueStart, programIssueEnd}
	before := scriptEditWAV(t, root, programMaster)
	commitIntake(t, root, `project.scene("09").add_envelope(id="later", start_ms=60, end_ms=100, gain_db=-6)`, "Lower a passage in the third chapter")
	after := scriptEditWAV(t, root, programMaster)
	if slices.Equal(before.PCM, after.PCM) {
		t.Fatal("fixture must change the program outside the verified passage")
	}
	assertSamples(t, originalRange.samples(after), originalRange.samples(before))
	requireClosedProgramIssue(t, root)

	commitIntake(t, root, programScript+`program.set_delivery(gain_db=0, peak=-6)`, "Give the quiet master a ceiling above its peak")
	assertSamples(t, scriptEditWAV(t, root, programMaster).PCM, after.PCM)
	requireClosedProgramIssue(t, root)
}

func Test_CUE_529_ClosedProgramIssueFollowsAMovedPassage(t *testing.T) {
	root := verifiedProgramIssue(t, `before=project.scene("08"), offset_ms=30`)
	originalRange := programIssueRange{programIssueStart, programIssueEnd}
	before := scriptEditWAV(t, root, programMaster)
	const insertedDuration = 260
	commitIntake(t, root, addProgramScene("10", "07"), "Insert a chapter before the verified passage")
	programRecording(t, root, "10", insertedDuration, layeredStereo(-3100, 4200))
	movedRange := programIssueRange{programIssueStart + insertedDuration, programIssueEnd + insertedDuration}
	moved := scriptEditWAV(t, root, programMaster)
	assertSamples(t, movedRange.samples(moved), originalRange.samples(before))
	if slices.Equal(originalRange.samples(moved), originalRange.samples(before)) {
		t.Fatal("fixture must move the verified passage to a different part of the program")
	}
	requireClosedProgramIssue(t, root)

	commitIntake(t, root, programStrikeGain, "Lower the same strike at its new position")
	if slices.Equal(movedRange.samples(scriptEditWAV(t, root, programMaster)), movedRange.samples(moved)) {
		t.Fatal("fixture must change the moved passage")
	}
	check := requireProgramIssueRecheck(t, root, movedRange)
	if check.StartMS < 400+insertedDuration {
		t.Errorf("check range %+v should use the second chapter's new position", check)
	}
}

func Test_CUE_561_ProgramPublicationWaitsForTheReopenedCheck(t *testing.T) {
	root := verifiedProgramIssue(t, "at_ms=430")
	approveDeliveryScenes(t, root, "07", "08", "09")
	commitIntake(t, root, programStrikeGain, "Change the strike after the first check")
	for _, scene := range []string{"scene:07", "scene:08", "scene:09"} {
		requireApprovalState(t, root, scene, "approved")
	}
	render := programRenderRef(t, renderProgram(t, root))
	blocked := runRecordingScript(t, root, "", publishCode(render))
	scriptFailure(t, blocked, "PUBLICATION_BLOCKED")
	requirePublicationRejection(t, blocked, "issue:"+programIssueID)
	if got := retainedDeliveries(t, root); len(got) != 0 {
		t.Fatalf("the reopened issue should block creating a delivery, got %v", got)
	}

	check := requireProgramIssueRecheck(t, root, programIssueRange{programIssueStart, programIssueEnd})
	const secondEvidence = "The strike still reads clearly at the newer level"
	commitIntake(t, root, verifyIssueCode(programIssueID, "pass", check.StartMS, check.EndMS, secondEvidence), "Verify the newly committed program audio")
	requireClosedProgramIssue(t, root)
	requireIssueText(t, evalAt[json.RawMessage](t, root, previewTime, issueExpr(programIssueID)), secondEvidence)
	applyPublication(t, root, programRenderRef(t, renderProgram(t, root)))
}
