package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const recoveryScene = "scene:07"

func recoveryProject(t *testing.T, strategy, extra string) string {
	t.Helper()
	root := recordingProject(t, strategy, `voice.set_provider_voice("synthetic-keeper-voice")`+"\n"+extra)
	commitIntake(t, root, nextBrief, "Finish intake before recording")
	return root
}

func breakSelectedTake(t *testing.T, root string, remove bool) {
	t.Helper()
	path, original := recordingWAV(t, t.TempDir(), "original.wav", 2, 48*160, 1100)
	commitRecording(t, root, "07", "performance", "original", path)
	stored := findRetainedAudio(t, root, original)
	if remove {
		for _, path := range stored {
			requireOK(t, os.Remove(path))
		}
		return
	}
	// Leave a decodable WAV whose bytes no longer match the retained digest.
	original[len(original)-1] ^= 1
	for _, path := range stored {
		requireOK(t, os.WriteFile(path, original, 0o600))
	}
}

func assertRecoveredPlayback(t *testing.T, root, selected string, retained []string) {
	t.Helper()
	const expression = `[[take.ref for take in project.takes], ` + selectedPerformance + `.ref]`
	got := evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", expression))
	want, err := json.Marshal([]any{retained, selected})
	requireOK(t, err)
	assertEqualJSON(t, got, want)
	assertRecordingCheck(t, root, false, map[string]recordingJobState{"performance": {"usable", selected}})
	listen := func(ref string) listeningWAV {
		page := decodeListeningPage(t, callInNewProcess(t, root, previewTime, "listen", ref, "--stereo"))
		wav := playbackWAV(t, page.Audio)
		assertWAVShape(t, wav, 48000, 2, 48*160)
		return wav
	}
	assertSamples(t, listen(recoveryScene).PCM, listen(selected).PCM)
}

func previewRecoverySelection(t *testing.T, root string, next nextGuidance, replacement string) savedChange {
	t.Helper()
	if strings.Contains(next.Script, ".add_take(") {
		t.Fatalf("a retained replacement is already available, but next asks for another import: %s", next.Task)
	}
	result := runFilledNextStep(t, root, next, func(string) string { return replacement }, "")
	return onlyChange(t, decodePreview(t, result))
}

func Test_CUE_635_NextRecoversUnavailableSelectedTakes(t *testing.T) {
	listeningCache(t)
	t.Run("damaged bytes require a new recording", func(t *testing.T) {
		root := recoveryProject(t, "integrated-scene@2", "")
		breakSelectedTake(t, root, false)
		assertRecordingCheck(t, root, true, map[string]recordingJobState{"performance": {"damaged", "take:original"}})
		replacement, _ := recordingWAV(t, t.TempDir(), "new.wav", 2, 48*160, 2300)
		_, next := readNext(t, root, recoveryScene)
		answer := func(string) string { return "new-reading" }
		saveNextScript(t, root, next, runFilledNextStep(t, root, next, answer, replacement))
		assertTakeSelection(t, root, "original", `[["take:original", "take:new-reading"], "take:original"]`)

		_, next = readNext(t, root, recoveryScene)
		change := previewRecoverySelection(t, root, next, "new-reading")
		assertTakeSelection(t, root, "original", `[["take:original", "take:new-reading"], "take:original"]`)
		receiptOf(t, applyAt(t, root, previewTime, change.ID, "Choose the new reading for this job"))
		assertRecoveredPlayback(t, root, "take:new-reading", []string{"take:original", "take:new-reading"})
	})

	t.Run("missing bytes with a retained alternative", func(t *testing.T) {
		root := recoveryProject(t, "integrated-scene@2", "")
		breakSelectedTake(t, root, true)
		assertRecordingCheck(t, root, true, map[string]recordingJobState{"performance": {"damaged", "take:original"}})
		inputs := t.TempDir()
		first, _ := recordingWAV(t, inputs, "first-alternate.wav", 2, 48*160, 1900)
		second, _ := recordingWAV(t, inputs, "second-alternate.wav", 2, 48*160, 3100)
		commitRecording(t, root, "07", "performance", "first-alternate", first)
		commitRecording(t, root, "07", "performance", "second-alternate", second)
		const unchanged = `[["take:original", "take:first-alternate", "take:second-alternate"], "take:original"]`
		assertTakeSelection(t, root, "original", unchanged)
		setEditorialPolicy(t, root, "consultative")

		_, next := readNext(t, root, recoveryScene)
		change := previewRecoverySelection(t, root, next, "second-alternate")
		requireProducerChoice(t, change)
		scriptFailure(t, applyAt(t, root, previewTime, change.ID, "Try to replace the selection without a choice"), "RUN_AUTHORITY_REQUIRED")
		assertTakeSelection(t, root, "original", unchanged)
		chosen := previewTime.Add(time.Second)
		successJSON[json.RawMessage](t, attestDecision(t, root, chosen, change.ID, "choose", "The producer chooses the second alternate reading"))
		receiptOf(t, applyAt(t, root, chosen, change.ID, "Apply the producer's choice"))
		assertRecoveredPlayback(t, root, "take:second-alternate", []string{"take:original", "take:first-alternate", "take:second-alternate"})
	})

	t.Run("first import selects the recording", func(t *testing.T) {
		root := recoveryProject(t, "integrated-scene@2", "")
		assertRecordingCheck(t, root, true, map[string]recordingJobState{"performance": {"missing", ""}})
		first, _ := recordingWAV(t, t.TempDir(), "first.wav", 2, 48*160, 1900)
		_, next := readNext(t, root, recoveryScene)
		saveNextScript(t, root, next, runFilledNextStep(t, root, next, func(string) string { return "first-reading" }, first))
		assertRecoveredPlayback(t, root, "take:first-reading", []string{"take:first-reading"})
	})
}

func hasRecoveryJob(production json.RawMessage, job, take string) bool {
	return containsDeliveryRecord(production, func(row map[string]any) bool {
		return row["job"] == job && identifiesDeliveryScene(row, "07") && (take == "" || containsValue(row, take))
	})
}

func Test_CUE_640_StatusDistinguishesUnavailableTakesFromMissingSelections(t *testing.T) {
	for _, unavailable := range []struct {
		name   string
		remove bool
	}{{"changed bytes", false}, {"missing bytes", true}} {
		t.Run(unavailable.name, func(t *testing.T) {
			root := recoveryProject(t, "layered-scene@2", `scene.effect("bell", description="One strike", id="bell")`)
			breakSelectedTake(t, root, unavailable.remove)
			alternative, _ := recordingWAV(t, t.TempDir(), "alternate.wav", 2, 48*160, 3100)
			commitRecording(t, root, "07", "performance", "retained-reading", alternative)
			for _, expression := range []string{"project.status()", fmt.Sprintf("project.status(ref=%q)", recoveryScene)} {
				status := decodeNextStatus(t, evalAt[json.RawMessage](t, root, previewTime, expression))
				if !hasRecoveryJob(status.Production, "performance", "take:original") || !hasRecoveryJob(status.Production, "bell", "") {
					t.Errorf("%s must associate the unavailable take with performance and identify bell as unselected: %s", expression, status.Production)
				}
				if hasRecoveryJob(status.Production, "bell", "take:original") {
					t.Errorf("%s associated the unavailable take with an unselected job: %s", expression, status.Production)
				}
			}
			_, staged := preview(t, root, previewTime, authoringScene+`.select_take("performance", project.take("retained-reading"))`+"\n"+
				fmt.Sprintf("report(project.status(ref=%q))", recoveryScene))
			requireAuthoringReports(t, staged, 1)
			status := decodeNextStatus(t, staged.Reports[0])
			if hasRecoveryJob(status.Production, "performance", "") || !hasRecoveryJob(status.Production, "bell", "") {
				t.Errorf("the staged selection should resolve the unavailable take while bell still needs a first selection: %s", status.Production)
			}
			assertTakeSelection(t, root, "original", `[["take:original", "take:retained-reading"], "take:original"]`)
		})
	}
}
