package evals_test

import (
	"encoding/json"
	"math"
	"net/url"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func Test_CUE_533_ChangingGapOrOrderUnderOpenProgramIssueRequiresRemedy(t *testing.T) {
	root := recordedProgram(t, 3)
	layeredSound(t, root, "signal", 40, layeredStereo(2600, -1900))
	commitIntake(t, root, programScript+`program.place(project.sound("signal").audio, id="signal", at_ms=420)`, "Put a program signal under the second scene")
	const gap = `program.set_gap(before="08", ms=80)`
	pending := saveRecordingScript(t, root, "", programScript+gap)
	const issueID = "program-cut"
	commitIntake(t, root, `scene = project.scene("08")`+"\n"+
		fileIssueCode(issueID, programMix, 425, 448, ""), "File an issue on the affected part of the committed program")
	original := scriptEditWAV(t, root, programMix)
	failed := applyAt(t, root, previewTime.Add(time.Second), pending.ID, "Try to apply the gap saved before the issue was filed")
	requireIssueDiagnostic(t, failed, issueID)
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", programScript+gap), issueID)
	requireIssueDiagnostic(t, runRecordingScript(t, root, "", programScript+`program.set_order(["08", "07", "09"])`), issueID)
	assertSamples(t, scriptEditWAV(t, root, programMix).PCM, original.PCM)

	commitIntake(t, root, programScript+`program.set_gap(before="09", ms=60)`, "Change a gap farther along the program")
	afterOtherGap := scriptEditWAV(t, root, programMix)
	assertSamples(t, afterOtherGap.PCM[425*96:448*96], original.PCM[425*96:448*96])
	chooseIssue(t, root, issueID, "edit", "Delay the second scene until after the program signal")
	commitIntake(t, root, programScript+`program.set_gap(before="08", ms=80, issue="program-cut")`, "Apply the gap permitted by the chosen remedy")
	afterRemedy := scriptEditWAV(t, root, programMix)
	if slices.Equal(afterRemedy.PCM[425*96:448*96], original.PCM[425*96:448*96]) {
		t.Fatal("delaying the second scene must change the sound under the reported issue")
	}
	assertMixFrame(t, afterRemedy, 435, 2600, -1900)
}

func Test_CUE_532_DeliveredChapterIsASliceOfTheMasteredProgram(t *testing.T) {
	root := recordedProgram(t, 2)
	requireScriptHelp(t, root, "program.master", "check-and-render")
	layeredSound(t, root, "accent", 30, layeredStereo(1900, -2400))
	commitIntake(t, root, programScript+`program.overlap("07", "08", ms=100)
program.place(project.sound("accent").audio, id="bridge", at_ms=335)
program.set_delivery(gain_db=-6)`, "Master a transition with a program-level placement in it")
	master := scriptEditWAV(t, root, "project.program.master()")
	assertWAVShape(t, master, 48000, 2, 700*48)
	const chapterStart, chapterEnd = 300, 700
	assertProgramRange(t, root, "08", chapterStart, chapterEnd)
	want := master.PCM[chapterStart*96 : chapterEnd*96]
	gain := math.Pow(10, -6.0/20)
	assertMixFrame(t, master, 500, 2000*gain, 1200*gain)

	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "render", "program"))
	renders := evalAt[[]struct{ Ref string }](t, root, previewTime, "project.renders")
	if len(renders) != 1 || renders[0].Ref == "" {
		t.Fatalf("render must save one addressable master, got %+v", renders)
	}
	ref := renders[0].Ref
	page := listenAt(t, root, previewTime, ref, "--scene", "08", "--stereo")
	assertSamples(t, playbackWAV(t, page.Audio).PCM, want)

	t.Run("exported chapter", func(t *testing.T) {
		requireScriptHelp(t, root, "export", "deliver")
		takeForDelivery(t, root, "08", "alternate-chapter", 420, 6200)
		commitIntake(t, root, `project.scene("08").select_take("performance", project.take("alternate-chapter"))`, "Select a different take before exporting the saved chapter")
		path := filepath.Join(t.TempDir(), "chapter.wav")
		successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "export", ref, path, "--scene", "08"))
		local := url.URL{Scheme: "file", Path: path}
		wav := playbackWAV(t, listeningAudio{URL: local.String()})
		assertWAVShape(t, wav, 48000, 2, (chapterEnd-chapterStart)*48)
		assertSamples(t, wav.PCM, want)
	})
}
