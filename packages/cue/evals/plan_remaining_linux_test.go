package evals_test

import "testing"

func Test_CUE_339_RemainingReleasesTheProjectWhileCheckingAudioAndKeepsItsRevision(t *testing.T) {
	f := newRemainingFixture(t)
	_, wav := f.retainOpening(t)
	start := f.current
	control := f.call(t)
	old := readRemainingPlan(t, start, control)
	assertRemainingScenes(t, old, "scene:01")
	assertRemainingCounts(t, old, map[string]int{"reuse": 1})

	statusBefore := f.host.call(t, "", "status")
	updatedScene := f.doc
	updatedScene.Cues = []sceneCue{spokenCue("reading", "pilot", "We moved the signal to the lighthouse.")}
	input := sceneInput(t, updatedScene)
	paused := pauseProgramAudio(t, f.root, f.host.playback.cache, "", storedRecording(t, f.root, wav), f.host.at,
		"estimate", "--remaining")
	read := startOfflineAudioCommand(f.root, f.host.playback.cache, f.host.at, "status")
	if status, waiting := awaitDuringProgramAudio(t, read, "status during retained recording verification"); !waiting {
		assertEquivalentWorkflowResults(t, statusBefore, status)
	}
	edit := startOfflineAudioCommand(f.root, f.host.playback.cache, f.host.at,
		"import", "scene", input, "--id", "01", "--base", start.Revision)
	result, waiting := awaitDuringProgramAudio(t, edit, "scene edit during retained recording verification")
	if !waiting {
		f.current = assertSceneWrite(t, start, result)
	}
	assertEquivalentWorkflowResults(t, paused.finish(t), control)
	if waiting {
		f.current = assertSceneWrite(t, start, (<-edit).decode(t))
	}
	fresh := readRemainingPlan(t, f.current, f.call(t))
	assertRemainingCounts(t, fresh, map[string]int{"record": 1})
}
