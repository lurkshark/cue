package evals_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type sceneMixDigests struct {
	scene, program string
}

func freshSceneMixDigests(t *testing.T, root string) sceneMixDigests {
	t.Helper()
	scene := successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", placementScene))
	program := readDeliverySummary(t, checkProgram(t, root))
	if scene.Digest == "" {
		t.Fatal("the reference scene did not render a digest")
	}
	return sceneMixDigests{scene.Digest, program.Digest}
}

func assertCurrentSceneMix(t *testing.T, root string, want sceneMixDigests) {
	t.Helper()
	for _, reader := range []struct {
		name string
		call func(...string) commandResult
	}{
		{"same process", func(args ...string) commandResult {
			return callScript(t, root, "", previewTime, "", args...)
		}},
		{"new process", func(args ...string) commandResult {
			return callInNewProcess(t, root, previewTime, args...)
		}},
	} {
		t.Run(reader.name, func(t *testing.T) {
			comparePlayback := func(label string, entry listeningAudio) {
				t.Helper()
				wav, err := os.ReadFile(playbackPath(t, entry))
				requireOK(t, err)
				if digest := bytesDigest(wav); digest != want.scene {
					t.Errorf("%s digest = %s, want the freshly built scene %s", label, digest, want.scene)
				}
			}
			if checked := reader.call("check", placementScene); checked.status != 0 {
				t.Errorf("check scene failed with current inputs: %s", checked.body)
			}
			if rendered := reader.call("render", placementScene); rendered.status != 0 {
				t.Errorf("render scene failed with current inputs: %s", rendered.body)
			} else {
				got := successJSON[struct {
					retainedSceneRender
					Stale bool
				}](t, rendered)
				if got.Stale || got.Digest != want.scene {
					t.Errorf("render must return the current digest %s, got %s (stale=%t)", want.scene, got.Digest, got.Stale)
				}
			}
			if played := reader.call("listen", placementScene, "--stereo"); played.status != 0 {
				t.Errorf("listen scene failed with current inputs: %s", played.body)
			} else {
				comparePlayback("listen scene", decodeListeningPage(t, played).Audio)
			}
			if played := reader.call("run", "-e", "listen("+placementMix+")"); played.status != 0 {
				t.Errorf("scene.mix failed with current inputs: %s", played.body)
			} else {
				output := decodePreview(t, played)
				if len(output.Audio) != 1 {
					t.Fatalf("scene.mix must produce one listening entry, got %s", played.body)
				}
				var entry listeningAudio
				requireOK(t, json.Unmarshal(output.Audio[0], &entry))
				comparePlayback("scene.mix", decodeListeningPage(t, reader.call("listen", entry.ID, "--stereo")).Audio)
			}
			if checked := reader.call("check", "program"); checked.status != 0 {
				t.Errorf("check program failed with current inputs: %s", checked.body)
			} else if digest := readDeliverySummary(t, checked).Digest; digest != want.program {
				t.Errorf("program digest = %s, want the freshly built program %s", digest, want.program)
			}
		})
	}
}

func removeLastScenePlacement(t *testing.T, root string) {
	t.Helper()
	commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="bell", at_ms=20)`, "Place one sound over the performance")
	commitIntake(t, root, editScene+`scene.placement("bell").remove()`, "Remove the last placement")
}

func Test_CUE_489_SelectionRefreshesSceneAfterLastPlacementIsRemoved(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	alternate := layeredSignal(t, "alternate", 240, layeredStereo(-3000, 2000))
	commitRecording(t, root, "07", "performance", "alternate", alternate)
	replacePerformance(t, root, `scene.edit.audio.clip(25, 125)`, "Keep a shorter edit of the original reading")
	removeLastScenePlacement(t, root)
	before := freshSceneMixDigests(t, root)

	change := saveRecordingScript(t, root, "", editScene+`scene.select_take("performance", project.take("alternate"))`)
	var impact struct {
		UnusedEdits []struct{ Scene string } `json:"unused_edits"`
	}
	requireOK(t, json.Unmarshal(change.Impact, &impact))
	if len(impact.UnusedEdits) != 1 || impact.UnusedEdits[0].Scene != placementScene {
		t.Errorf("selecting the alternate must list the scene's unused edit, got %s", change.Impact)
	}
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Select a different reading after clearing the placements"))

	fresh := recordingProject(t, "integrated-scene@2", "")
	commitRecording(t, fresh, "07", "performance", "alternate", alternate)
	want := freshSceneMixDigests(t, fresh)
	if before.scene == want.scene {
		t.Fatal("the alternate must sound different from the old edit")
	}
	assertCurrentSceneMix(t, root, want)
}

func Test_CUE_490_EditRefreshesSceneAfterLastPlacementIsRemoved(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	removeLastScenePlacement(t, root)
	before := freshSceneMixDigests(t, root)
	const edit = `scene.edit.audio.clip(40, 180).gain(-6)`
	replacePerformance(t, root, edit, "Shorten and lower the performance after clearing the placements")

	fresh := placementFixture(t, "integrated-scene@2", 4000, 2000)
	replacePerformance(t, fresh, edit, "Build the same edit with no placement history")
	want := freshSceneMixDigests(t, fresh)
	if before.scene == want.scene {
		t.Fatal("the new edit must sound different from the old performance")
	}
	assertCurrentSceneMix(t, root, want)
}

func Test_CUE_490_StrategyChangeUsesTheCurrentSceneLayout(t *testing.T) {
	const envelope = editScene + `scene.add_envelope(id="dip", start_ms=30, end_ms=70, gain_db=-6)`
	dry := layeredSignal(t, "strategy-reading", 180, stereoTone(800, 2300, 1900))
	withEnvelope := func(strategy string) string {
		t.Helper()
		root := recordingProject(t, strategy, "")
		commitRecording(t, root, "07", "performance", "keeper", dry)
		commitIntake(t, root, envelope, "Keep a level envelope supported by either strategy")
		return root
	}
	listeningCache(t)
	root := withEnvelope("layered-scene@2")
	args := []string{"render", placementScene, "--stems"}
	layered := successJSON[struct {
		Stems map[string]retainedSceneRender
	}](t, callScript(t, root, "", previewTime, "", args...))
	if layered.Stems["dialogue"].Digest == "" {
		t.Fatal("the original layered scene must produce a dialogue stem")
	}
	commitIntake(t, root, `project.set_strategy("integrated-scene@2")`, "Finish the recorded scene with the integrated strategy")

	fresh := withEnvelope("integrated-scene@2")
	refusal := scriptFailure(t, callScript(t, fresh, "", previewTime, "", args...), "")
	for _, result := range []commandResult{
		callScript(t, root, "", previewTime, "", args...),
		callInNewProcess(t, root, previewTime, args...),
	} {
		if result.status == 0 {
			t.Error("render still produced layered stems after the switch to the integrated strategy")
			continue
		}
		scriptFailure(t, result, refusal.Code)
	}
	assertCurrentSceneMix(t, root, freshSceneMixDigests(t, fresh))
}

func Test_CUE_490_UnrelatedSceneEditKeepsMixAndListeningCoverage(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	commitIntake(t, root, addProgramScene("08", ""), "Write another scene")
	programRecording(t, root, "08", 160, layeredStereo(1500, -1200))
	commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="bell", at_ms=20)`, "Keep a mix to review in the first scene")
	entry := listenAt(t, root, previewTime, placementScene, "--stereo").Audio
	attestHeard(t, root, previewTime, entry.ID, "Heard every frame of the first scene mix")
	coverage := currentMixCoverage(t, root)
	assertCoverage(t, root, "07", coverage.Ref, "mix", "complete", 400*48, 400*48, nil)
	before := successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", placementScene))

	assertLowDecodeLimit(t, root)
	staged := callWithAudioStats(t, root, noDecodedFrames, "run", "-e", `s = project.scene("08")
s.set_edit(s.edit.audio.clip(10, 130))`)
	assertAudioWork(t, staged, audioWork{})
	applied := callWithAudioStats(t, root, noDecodedFrames, "apply", onlyChange(t, decodePreview(t, staged)).ID,
		"--reason", "Shorten the second scene")
	assertAudioWork(t, applied, audioWork{})
	result := callInNewProcess(t, root, previewTime, "render", placementScene)
	if after := successJSON[retainedSceneRender](t, result); after != before {
		t.Errorf("an unrelated edit changed the retained scene render from %+v to %+v", before, after)
	}
	assertDeliveryReuse(t, result)
	if got := currentMixCoverage(t, root); got.Ref != coverage.Ref {
		t.Errorf("editing another scene replaced the current mix from %q to %q", coverage.Ref, got.Ref)
	}
	assertCoverage(t, root, "07", coverage.Ref, "mix", "complete", 400*48, 400*48, nil)
}

func Test_CUE_501_FirstProviderRecordingRefreshesAnExistingTrackPlacement(t *testing.T) {
	const setup = `scene.effect("bell", description="A copper bell with a clear ring", id="bell", duration_ms=400)`
	const place = editScene + `scene.place(scene.track("bell"), id="bell-on-cue", at_ms=40)`
	listeningCache(t)
	dry := layeredSignal(t, "dry-dialogue", 180, stereoTone(800, 1100, 900))
	newScene := func() string {
		t.Helper()
		root := recordingProject(t, "layered-scene@2", setup)
		commitRecording(t, root, "07", "performance", "keeper", dry)
		return root
	}
	root := newScene()
	commitIntake(t, root, place, "Place the bell track before it has a recording")
	missing := callScript(t, root, "", previewTime, "", "check", placementScene)
	scriptFailure(t, missing, "RECORDING_CHECK_FAILED")
	if !containsExactValue(missing.body, "bell") {
		t.Errorf("check must name the unrecorded bell cue, got %s", missing.body)
	}

	order := createOrder(t, root, previewTime, bellRequests, "Record the placed bell")
	setOrderBudget(t, root, previewTime, 10000)
	authorizeSubmit(t, root, order, 9000)
	result := offlineOrderSubmit(t, root, order.ID, previewTime, "A copper bell with a clear ring")
	orderSubmittedParts(t, result, true)
	part := assertSubmitState(t, result, orderPartForJob(t, order, "bell"), "recorded")
	if !strings.HasPrefix(part.Take, "take:") || evalAt[string](t, root, previewTime, authoringScene+`.take("bell").ref`) != part.Take {
		t.Fatalf("the delivered bell must become the selected recording, got %s", result.body)
	}

	fresh := newScene()
	path := writeScriptInput(t, t.TempDir(), "bell.mp3", fixtureSpeech(t))
	commitRecording(t, fresh, "07", "bell", "imported-bell", path)
	commitIntake(t, fresh, place, "Build the placement with the same recording already available")
	assertCurrentSceneMix(t, root, freshSceneMixDigests(t, fresh))
}
