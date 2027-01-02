package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	editScene      = `scene = project.scene("07")` + "\n"
	editExpression = authoringScene + ".edit"
	editTarget     = "edit:07"
)

func performanceEditProject(t *testing.T) (root, path string) {
	t.Helper()
	listeningCache(t)
	root = recordingProject(t, "integrated-scene@2", "")
	path = writeListeningSignal(t, t.TempDir(), "performance.wav", 48000, 2, 48*500, func(frame, channel int) int16 {
		// Distinguish source windows in both channels, including their exact endpoints.
		return int16(600 + frame/4 + frame%13 + 108*channel)
	})
	commitRecording(t, root, "07", "performance", "keeper", path)
	return root, path
}

func currentEditWAV(t *testing.T, root string) listeningWAV {
	t.Helper()
	return playbackWAV(t, listenAt(t, root, previewTime, editTarget, "--stereo").Audio)
}

func scriptEditWAV(t *testing.T, root, expression string) listeningWAV {
	t.Helper()
	entry := oneListeningEntry(t, root, "listen("+expression+")")
	return listenInStereo(t, root, entry)
}

func takeStereo(t *testing.T, root, id string) listeningWAV {
	t.Helper()
	return playbackWAV(t, listenAt(t, root, previewTime, "take:"+id, "--stereo").Audio)
}

func Test_CUE_482_StageTakeSoundAndSilenceWithoutChangingAnEarlierAudioValue(t *testing.T) {
	root, _ := performanceEditProject(t)
	sound := writeListeningSignal(t, t.TempDir(), "bell.wav", 48000, 2, 48*30, func(frame, channel int) int16 {
		return int16(-2500 + frame%29 + 7*channel)
	})
	addSound := saveRecordingScript(t, root, "", `project.add_sound("bell", files["bell"].audio)`, "bell="+sound)
	receiptOf(t, applyAt(t, root, previewTime, addSound.ID, "Keep the bell available for edits"))
	requireOK(t, os.Remove(sound))

	original := takeStereo(t, root, "keeper")
	// Capture the fallback value before staging an edit, and read the same scene again afterward.
	result := passageReports(t, root, editScene+`
original = scene.edit.audio
report(original.duration_ms)
scene.set_edit(audio.concat([original.clip(25, 75), audio.silence(17), project.sound("bell").audio]))
report([original.duration_ms, scene.edit.audio.duration_ms, project.scene("07").edit.audio.duration_ms])
report(project.impact())
listen(original.clip(25, 75), label="Captured original")
listen(scene.edit.audio, label="Staged edit")
`)
	assertEqualJSON(t, result.Reports[0], []byte("500"))
	assertEqualJSON(t, result.Reports[1], []byte("[500,97,97]"))
	var impact struct {
		ChangedFields  []string `json:"changed_fields"`
		AffectedScenes []string `json:"affected_scenes"`
	}
	requireOK(t, json.Unmarshal(result.Reports[2], &impact))
	if !slices.Contains(impact.ChangedFields, "edit") || !slices.Contains(impact.AffectedScenes, "scene:07") {
		t.Errorf("staging must report an edit to scene:07 in its impact, got %s", result.Reports[2])
	}
	onlyChange(t, result)
	if len(result.Audio) != 2 {
		t.Fatalf("expected original and staged audio, got %s", result.Audio)
	}
	var before, after listeningAudio
	requireOK(t, json.Unmarshal(result.Audio[0], &before))
	requireOK(t, json.Unmarshal(result.Audio[1], &after))
	assertSamples(t, listenInStereo(t, root, before).PCM, original.PCM[25*96:75*96])
	bell := scriptEditWAV(t, root, `project.sound("bell").audio`)
	want := slices.Concat(original.PCM[25*96:75*96], make([]int16, 17*96), bell.PCM)
	assertSamples(t, listenInStereo(t, root, after).PCM, want)
	assertSamples(t, scriptEditWAV(t, root, editExpression+".audio").PCM, original.PCM)
}

func Test_CUE_483_EditRecipeAndSamplesSurviveApplyAndRestart(t *testing.T) {
	root, path := performanceEditProject(t)
	original := takeStereo(t, root, "keeper")
	digest := evalAt[string](t, root, previewTime, `project.take("keeper").digest`)
	requireOK(t, os.Remove(path))
	result := passageReports(t, root, editScene+`
take = scene.take("performance").audio
scene.set_edit(audio.concat([take.clip(225, 285), audio.silence(11), take.clip(15, 36)]))
report(scene.edit.audio.time_map)
listen(scene.edit.audio)
`)
	change := onlyChange(t, result)
	var preview listeningAudio
	if len(result.Audio) != 1 || len(result.Reports) != 1 {
		t.Fatalf("expected one preview and its recipe map, got %+v", result)
	}
	requireOK(t, json.Unmarshal(result.Audio[0], &preview))
	want := slices.Concat(original.PCM[225*96:285*96], make([]int16, 11*96), original.PCM[15*96:36*96])
	assertSamples(t, listenInStereo(t, root, preview).PCM, want)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep the reordered passages and their short pause"))

	reopened := decodeListeningPage(t, callInNewProcess(t, root, previewTime.Add(time.Second), "listen", editTarget, "--stereo"))
	assertSamples(t, playbackWAV(t, reopened.Audio).PCM, want)
	assertEqualJSON(t, evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", editExpression+".audio.time_map")), result.Reports[0])
	assertSamples(t, takeStereo(t, root, "keeper").PCM, original.PCM)
	if got := evalAt[string](t, root, previewTime, `project.take("keeper").digest`); got != digest {
		t.Errorf("applying the edit changed the take digest from %q to %q", digest, got)
	}
}

func Test_CUE_483_EditApplyRejectsMissingOrAlteredTakeBytes(t *testing.T) {
	for _, damage := range []string{"missing", "changed"} {
		t.Run(damage, func(t *testing.T) {
			root, path := performanceEditProject(t)
			original, err := os.ReadFile(path)
			requireOK(t, err)
			change := saveRecordingScript(t, root, "", editScene+`scene.set_edit(scene.edit.audio.clip(30, 90))`)
			before := evalAt[json.RawMessage](t, root, previewTime, editExpression+".history()")
			retained := findRetainedAudio(t, root, original)
			for _, path := range retained {
				if damage == "missing" {
					requireOK(t, os.Remove(path))
				} else {
					changed := slices.Clone(original)
					changed[len(changed)-1] ^= 1
					requireOK(t, os.WriteFile(path, changed, 0o600))
				}
			}
			failed := applyAt(t, root, previewTime, change.ID, "Trim the performance without replacing the take")
			scriptFailure(t, failed, "STALE_AUDIO_SOURCE")
			for _, path := range retained {
				requireOK(t, os.WriteFile(path, original, 0o600))
			}
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, editExpression+".history()"), before)
			if got := evalAt[savedChange](t, root, previewTime, changeExpr(change.ID)); got.State != "pending" {
				t.Errorf("failure changed the saved preview state to %q", got.State)
			}
			receiptOf(t, applyAt(t, root, previewTime, change.ID, "Retry with the exact original bytes restored"))
			assertWAVShape(t, currentEditWAV(t, root), 48000, 2, 60*48)
		})
	}
}

type performanceRevision struct {
	Revision string
	Reason   string
	Current  *bool
}

func performanceHistory(t *testing.T, root string) []performanceRevision {
	t.Helper()
	return evalAt[[]performanceRevision](t, root, previewTime, editExpression+".history()")
}

func historyItem(t *testing.T, history []performanceRevision, reason string, current bool) performanceRevision {
	t.Helper()
	for _, entry := range history {
		if entry.Reason == reason {
			if entry.Revision == "" || entry.Current == nil || *entry.Current != current {
				t.Fatalf("history entry for %q must record a revision and current=%v, got %+v", reason, current, entry)
			}
			return entry
		}
	}
	t.Fatalf("reason %q is absent from edit history: %+v", reason, history)
	return performanceRevision{}
}

func historicalEdit(revision string) string {
	return fmt.Sprintf("%s.at(%q).audio", editExpression, revision)
}

func replacePerformance(t *testing.T, root, audio, reason string) {
	t.Helper()
	commitIntake(t, root, editScene+"scene.set_edit("+audio+")", reason)
}

type performanceEditImpact struct {
	ChangedFields  []string `json:"changed_fields"`
	AffectedScenes []string `json:"affected_scenes"`
}

func Test_CUE_391_ReturningToActiveEditKeepsOnlyFrozenAlternative(t *testing.T) {
	root, _ := performanceEditProject(t)
	replacePerformance(t, root, `scene.edit.audio.clip(25, 125)`, "Keep the original cut")
	original := currentEditWAV(t, root)
	staged := callWithAudioStats(t, root, noDecodedFrames, "run", "-e", editScene+`
original = scene.edit.audio
scene.set_edit(original.gain(-2))
project.candidate("Quieter")
scene.set_edit(original)
report(project.impact())
`)
	output := decodePreview(t, staged)
	assertAudioWork(t, staged, audioWork{})
	if len(output.Changes) != 1 {
		t.Errorf("expected only the frozen quieter cut, got %s", staged.body)
	}
	impact := passageReport[performanceEditImpact](t, output, 0)
	if len(impact.ChangedFields) != 0 || len(impact.AffectedScenes) != 0 {
		t.Errorf("returning to the original cut should clear its impact, got %+v", impact)
	}
	assertSamples(t, currentEditWAV(t, root).PCM, original.PCM)
	index := slices.IndexFunc(output.Changes, func(change savedChange) bool { return change.Label == "Quieter" })
	if index < 0 {
		t.Fatalf("no frozen alternative labeled Quieter in %s", staged.body)
	}
	change := output.Changes[index]
	var frozenImpact performanceEditImpact
	requireOK(t, json.Unmarshal(change.Impact, &frozenImpact))
	if !slices.Contains(frozenImpact.ChangedFields, "edit") || !slices.Contains(frozenImpact.AffectedScenes, decisionScene) {
		t.Errorf("the frozen alternative should keep its edit impact, got %s", change.Impact)
	}
	const reason = "Use the independently saved quieter cut"
	applied := callWithAudioStats(t, root, noDecodedFrames, "apply", change.ID, "--reason", reason)
	receiptOf(t, applied)
	assertAudioWork(t, applied, audioWork{})
	historyItem(t, performanceHistory(t, root), reason, true)
	quieter := currentEditWAV(t, root)
	assertWAVShape(t, quieter, original.Rate, original.Channels, len(original.PCM)/original.Channels)
	factor := math.Pow(10, -2.0/20)
	for i, sample := range quieter.PCM {
		if math.Abs(float64(sample)-math.Round(float64(original.PCM[i])*factor)) > 1 {
			t.Fatalf("quieter sample %d = %d, want original %d reduced by 2 dB", i, sample, original.PCM[i])
		}
	}
}

func Test_CUE_392_IdenticalPerformanceRecipeSavesNothing(t *testing.T) {
	const recipe = `scene.take("performance").audio.clip(25, 125)`
	for _, test := range []struct{ name, mode, code string }{
		{"reconstructed round trip", "delegated", `scene.set_edit(scene.edit.audio.gain(-2))
scene.set_edit(` + recipe + `)`},
		{"direct assignment", "consultative", `scene.set_edit(scene.edit.audio)`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, _ := performanceEditProject(t)
			replacePerformance(t, root, recipe, "Keep a specific take window")
			setEditorialPolicy(t, root, test.mode)
			const expr = "project.changes"
			before := callScript(t, root, "", previewTime, "", "eval", expr)
			history := evalAt[json.RawMessage](t, root, previewTime, editExpression+".history()")
			staged := callWithAudioStats(t, root, noDecodedFrames, "run", "-e", editScene+test.code+"\nreport(project.impact())")
			output := decodePreview(t, staged)
			assertAudioWork(t, staged, audioWork{})
			if len(output.Changes) != 0 {
				t.Errorf("an identical edit must save no changes or require producer choice, got %s", staged.body)
			}
			impact := passageReport[performanceEditImpact](t, output, 0)
			if len(impact.ChangedFields) != 0 || len(impact.AffectedScenes) != 0 {
				t.Errorf("an identical edit must have no impact, got %+v", impact)
			}
			after := callInNewProcess(t, root, previewTime, "eval", expr)
			assertEqualJSON(t, evalValue[json.RawMessage](t, after), evalValue[json.RawMessage](t, before))
			if after.projectIdentity != before.projectIdentity {
				t.Errorf("project identity after identical assignment = %+v, want %+v", after.projectIdentity, before.projectIdentity)
			}
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, editExpression+".history()"), history)
		})
	}
}

func Test_CUE_392_EqualSamplesAtDifferentSourceTimesStillMakeAnEdit(t *testing.T) {
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", "")
	path := writeListeningSignal(t, t.TempDir(), "constant.wav", 48000, 2, 48*250, func(frame, channel int) int16 {
		return int16(1300 + 170*channel)
	})
	commitRecording(t, root, "07", "performance", "keeper", path)
	replacePerformance(t, root, `scene.edit.audio.clip(25, 125)`, "Use the earlier window")
	before := currentEditWAV(t, root)
	const reason = "Use the later window of the same take"
	stage := callWithAudioStats(t, root, noDecodedFrames, "run", "-e", editScene+
		`scene.set_edit(scene.take("performance").audio.clip(125, 225))`)
	change := onlyChange(t, decodePreview(t, stage))
	assertAudioWork(t, stage, audioWork{})
	applied := callWithAudioStats(t, root, noDecodedFrames, "apply", change.ID, "--reason", reason)
	receiptOf(t, applied)
	assertAudioWork(t, applied, audioWork{})
	assertSamples(t, currentEditWAV(t, root).PCM, before.PCM)
	history := performanceHistory(t, root)
	historyItem(t, history, reason, true)
	mapping := evalAt[struct{ Spans []editMapSpan }](t, root, previewTime, editExpression+".audio.time_map")
	if len(mapping.Spans) != 1 || mapping.Spans[0].SourceStart != 125*48 || mapping.Spans[0].SourceEnd != 225*48 {
		t.Errorf("the active edit must map to the later source window, got %+v", mapping.Spans)
	}
}

func Test_CUE_392_SameRecipeOnDifferentSelectedTakeStillMakesAnEdit(t *testing.T) {
	root, _ := performanceEditProject(t)
	alternate, _ := recordingWAV(t, t.TempDir(), "alternate.wav", 2, 48*210, -3000)
	commitRecording(t, root, "07", "performance", "alternate", alternate)
	const recipe = `audio.silence(75)`
	replacePerformance(t, root, recipe, "Keep silence on the original selected take")
	const reason = "Keep silence on the new selected take"
	commitIntake(t, root, editScene+`scene.select_take("performance", project.take("alternate"))
scene.set_edit(`+recipe+`)`, reason)
	history := performanceHistory(t, root)
	historyItem(t, history, reason, true)
	assertSamples(t, currentEditWAV(t, root).PCM, make([]int16, 75*96))
}

func Test_CUE_512_ApplyingAnIndependentTitleEditPreservesTheSceneApproval(t *testing.T) {
	root, _ := performanceEditProject(t)
	replacePerformance(t, root, `scene.edit.audio.clip(25, 125)`, "Keep the cut approved for the scene")
	approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake)
	approveDecisionTargets(t, root, decisionScene)
	requireApprovalState(t, root, decisionScene, "approved")
	requireSceneStale(t, root, false)
	history := evalAt[json.RawMessage](t, root, previewTime, editExpression+".history()")
	digest := readDeliverySummary(t, checkProgram(t, root)).Digest
	const title = "A title for the approved recording"
	staged := callWithAudioStats(t, root, noDecodedFrames, "run", "-e", editScene+`
original = scene.edit.audio
scene.set_edit(original.gain(-2))
`+titleEdit(title)+`
scene.set_edit(original)
report(project.impact())
`)
	output := decodePreview(t, staged)
	assertAudioWork(t, staged, audioWork{})
	change := onlyChange(t, output)
	var savedImpact performanceEditImpact
	requireOK(t, json.Unmarshal(change.Impact, &savedImpact))
	for _, impact := range []performanceEditImpact{passageReport[performanceEditImpact](t, output, 0), savedImpact} {
		if !slices.Equal(impact.ChangedFields, []string{"title"}) || len(impact.AffectedScenes) != 0 {
			t.Errorf("the title change must omit the unchanged performance, got %+v", impact)
		}
	}
	applied := callWithAudioStats(t, root, noDecodedFrames, "apply", change.ID, "--reason", "Apply the independent title change")
	receiptOf(t, applied)
	assertAudioWork(t, applied, audioWork{})
	evalTitle(t, root, previewTime, title, applied.projectIdentity)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, editExpression+".history()"), history)
	requireApprovalState(t, root, decisionScene, "approved")
	requireSceneStale(t, root, false)
	if after := readDeliverySummary(t, checkProgram(t, root)).Digest; after != digest {
		t.Errorf("the title change changed the program audio digest from %q to %q", digest, after)
	}
}

func Test_CUE_484_HistoricalEditAndComparisonKeepTheirOriginalAudio(t *testing.T) {
	root, _ := performanceEditProject(t)
	replacePerformance(t, root, `scene.edit.audio.clip(25, 125)`, "Keep the first reading")
	original := currentEditWAV(t, root)
	earlier := historyItem(t, performanceHistory(t, root), "Keep the first reading", true)
	comparison := `review.compare(%s, project.take("keeper").audio, start_ms=10, end_ms=40)`
	code := fmt.Sprintf(`listen(%s, label="Original comparison")`, fmt.Sprintf(comparison, editExpression+".audio"))
	before := oneListeningEntry(t, root, code)
	want := listenInStereo(t, root, before)
	if len(before.Segments) != 2 {
		t.Fatalf("expected the earlier edit and its take in the comparison, got %+v", before.Segments)
	}
	for i, source := range [][]int16{original.PCM, takeStereo(t, root, "keeper").PCM} {
		span := before.Segments[i].Reel
		assertSamples(t, want.PCM[2*span.StartFrame:2*span.EndFrame], source[10*96:40*96])
	}
	replacePerformance(t, root, `scene.take("performance").audio.clip(195, 295)`, "Keep the second reading instead")
	if slices.Equal(currentEditWAV(t, root).PCM, original.PCM) {
		t.Fatal("fixture replacements must have audibly different samples")
	}
	assertSamples(t, scriptEditWAV(t, root, historicalEdit(earlier.Revision)).PCM, original.PCM)
	code = fmt.Sprintf(`listen(%s, label="Historical comparison")`, fmt.Sprintf(comparison, historicalEdit(earlier.Revision)))
	after := oneListeningEntry(t, root, code)
	assertSamples(t, listenInStereo(t, root, after).PCM, want.PCM)
	replayed := decodeListeningPage(t, callInNewProcess(t, root, previewTime.Add(time.Second), "listen", before.ID, "--stereo"))
	assertSamples(t, playbackWAV(t, replayed.Audio).PCM, want.PCM)
}

func Test_CUE_484_IssueCanStillPlayAnEarlierEditItCites(t *testing.T) {
	root, _ := performanceEditProject(t)
	requireScriptHelp(t, root, "scene.add_issue", "issues")
	replacePerformance(t, root, `scene.edit.audio.clip(25, 125)`, "Keep the version with the unsteady entrance")
	first := historyItem(t, performanceHistory(t, root), "Keep the version with the unsteady entrance", true)
	original := currentEditWAV(t, root)
	replacePerformance(t, root, `scene.take("performance").audio.clip(195, 295)`, "Keep a different version")
	commitIntake(t, root, fmt.Sprintf(`%s.add_issue(id="tone", audio=%s, start_ms=13, end_ms=35, expected="A quiet entrance", observed="An unsteady entrance")`,
		authoringScene, historicalEdit(first.Revision)), "File evidence from the earlier edit")
	assertSamples(t, scriptEditWAV(t, root, `project.issue("tone").audio`).PCM, original.PCM[13*96:35*96])
}

func Test_CUE_484_DecisionKeepsAnEarlierEditPreviewPlayable(t *testing.T) {
	root, _ := performanceEditProject(t)
	requireScriptHelp(t, root, "project.decide", "policy-and-decisions")
	replacePerformance(t, root, `scene.edit.audio.clip(25, 125)`, "Keep the auditioned reading")
	result, audio, changes := listenScript(t, root, editScene+`
project.brief.update(title="A decision with audio evidence")
listen(scene.edit.audio.clip(13, 35), label="Earlier edit reviewed for the decision")
`)
	if len(audio) != 1 || len(changes) != 1 {
		t.Fatalf("expected a saved change with one audio preview, got %s", result.body)
	}
	assertChangePreviewRef(t, root, changes[0], audio[0])
	want := listenInStereo(t, root, audio[0])
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime.Add(time.Second), "", "attest", "decision",
		changes[0].ID, "approve", "--reason", "I heard the preview and approve the change"))
	replacePerformance(t, root, `scene.take("performance").audio.clip(195, 295)`, "Keep the later reading")
	replayed := decodeListeningPage(t, callInNewProcess(t, root, previewTime.Add(8*24*time.Hour), "listen", audio[0].ID, "--stereo"))
	assertSamples(t, playbackWAV(t, replayed.Audio).PCM, want.PCM)
}

func Test_CUE_485_RestoringAnEditAddsHistoryAndRemovingItUsesTheTake(t *testing.T) {
	root, _ := performanceEditProject(t)
	replacePerformance(t, root, `scene.edit.audio.clip(25, 125)`, "First cut")
	initial := performanceHistory(t, root)
	first := historyItem(t, initial, "First cut", true)
	if len(initial) != 1 {
		t.Fatalf("expected exactly the first cut in history, got %+v", initial)
	}
	original := currentEditWAV(t, root)

	replacePerformance(t, root, `scene.take("performance").audio.clip(152, 229)`, "Second cut")
	secondPCM := currentEditWAV(t, root).PCM
	second := historyItem(t, performanceHistory(t, root), "Second cut", true)
	replacePerformance(t, root, historicalEdit(first.Revision), "Restore the first cut")

	history := performanceHistory(t, root)
	restored := historyItem(t, history, "Restore the first cut", true)
	if len(history) != 3 || historyItem(t, history, "First cut", false).Revision != first.Revision ||
		historyItem(t, history, "Second cut", false).Revision != second.Revision ||
		restored.Revision == first.Revision || restored.Revision == second.Revision {
		t.Fatalf("restoration must retain both old revisions and append a third, got %+v", history)
	}
	assertSamples(t, currentEditWAV(t, root).PCM, original.PCM)
	assertSamples(t, scriptEditWAV(t, root, historicalEdit(second.Revision)).PCM, secondPCM)

	commitIntake(t, root, editScene+`scene.edit.remove()`, "Return to the uncut selected take")
	assertSamples(t, scriptEditWAV(t, root, editExpression+".audio").PCM, takeStereo(t, root, "keeper").PCM)
	afterRemoval := performanceHistory(t, root)
	if len(afterRemoval) != 3 {
		t.Fatalf("removing the active edit lost a saved revision: %+v", afterRemoval)
	}
	historyItem(t, afterRemoval, "First cut", false)
	historyItem(t, afterRemoval, "Second cut", false)
	historyItem(t, afterRemoval, "Restore the first cut", false)
	assertSamples(t, scriptEditWAV(t, root, historicalEdit(restored.Revision)).PCM, original.PCM)
}

type editMapSpan struct {
	Kind        string
	Source      string
	ResultStart int `json:"result_start_frame"`
	ResultEnd   int `json:"result_end_frame"`
	SourceStart int `json:"source_start_frame"`
	SourceEnd   int `json:"source_end_frame"`
}

func Test_CUE_486_EditMapReportsBothCrossfadeContributorsAndSilence(t *testing.T) {
	root, _ := performanceEditProject(t)
	sound, _ := recordingWAV(t, t.TempDir(), "bell.wav", 2, 48*80, 4300)
	change := saveRecordingScript(t, root, "", `project.add_sound("bell", files["bell"].audio)`, "bell="+sound)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep the alternate source"))
	replacePerformance(t, root, `audio.concat([
		audio.concat([scene.edit.audio.clip(frames(2401), 150), project.sound("bell").audio.clip(5, 55)], crossfade_ms=20),
		audio.silence(13),
		scene.take("performance").audio.clip(220, 240)
	])`, "Cut and crossfade two sources before a new pause")

	mapping := evalValue[struct{ Spans []editMapSpan }](t, callInNewProcess(t, root, previewTime, "eval", editExpression+".audio.time_map"))
	want := []editMapSpan{
		{Kind: "source", Source: "take:keeper", ResultStart: 0, ResultEnd: 4799, SourceStart: 2401, SourceEnd: 7200},
		{Kind: "source", Source: "sound:bell", ResultStart: 3839, ResultEnd: 6239, SourceStart: 240, SourceEnd: 2640},
		{Kind: "gap", ResultStart: 6239, ResultEnd: 6863},
		{Kind: "source", Source: "take:keeper", ResultStart: 6863, ResultEnd: 7823, SourceStart: 10560, SourceEnd: 11520},
	}
	if len(mapping.Spans) != len(want) {
		t.Fatalf("expected two overlapping contributors, a silence range and the later take range, got %+v", mapping.Spans)
	}
	for _, span := range want {
		if !slices.Contains(mapping.Spans, span) {
			t.Errorf("missing mapping %+v in %+v", span, mapping.Spans)
		}
	}
}

type performanceCutWarning struct {
	CutFrame int `json:"cut_frame"`
}

type performanceCheck struct {
	Edit struct {
		Frames     int
		DurationMS int `json:"duration_ms"`
		Peak       float64
		Overloads  int
		Warnings   []performanceCutWarning
	}
}

func Test_CUE_487_CheckMeasuresTheEditAndFailsOnOverload(t *testing.T) {
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", "")
	take := writeListeningSignal(t, t.TempDir(), "two-levels.wav", 48000, 2, 48*500, func(frame, channel int) int16 {
		value := int16(26000 - channel*700)
		if frame < 200*48 {
			return value
		}
		return -value
	})
	commitRecording(t, root, "07", "performance", "keeper", take)
	replacePerformance(t, root, `audio.concat([scene.edit.audio.clip(50, 100), scene.edit.audio.clip(260, 330)])`, "Keep two passages with a hard cut")
	check := callScript(t, root, "", previewTime, "", "check", "scene:07")
	got := successJSON[performanceCheck](t, check).Edit
	if got.Frames != 120*48 || got.DurationMS != 120 || math.Abs(got.Peak-26000.0/32768) > 0.0001 || got.Overloads != 0 ||
		!slices.Contains(got.Warnings, performanceCutWarning{CutFrame: 50 * 48}) {
		t.Errorf("check must measure the 120 ms edit and warn at its 50 ms cut, got %s", check.body)
	}

	replacePerformance(t, root, `scene.take("performance").audio.clip(40, 100).gain(6)`, "Keep a version with a level problem to check")
	overloaded := callScript(t, root, "", previewTime, "", "check", "scene:07")
	if overloaded.status == 0 || overloaded.Error.Code != "MIX_OVERLOAD" {
		t.Errorf("an overloaded edit must fail check with MIX_OVERLOAD, got %s", overloaded.body)
	}
	var report performanceCheck
	requireOK(t, json.Unmarshal(overloaded.body, &report))
	if report.Edit.Frames != 60*48 || report.Edit.DurationMS != 60 || report.Edit.Overloads != 60*96 ||
		math.Abs(report.Edit.Peak-(26000.0/32768)*math.Pow(10, 6.0/20)) > 0.0001 {
		t.Errorf("check must report the unclamped peak and exact overload count on failure, got %s", overloaded.body)
	}
}

func Test_CUE_487_ReviewJoinsPlaysEveryCutAndCrossfadeFromTheCurrentEdit(t *testing.T) {
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", "")
	take := writeListeningSignal(t, t.TempDir(), "longer-performance.wav", 48000, 2, 48*3100, func(frame, channel int) int16 {
		return int16(4400 + frame%790 + frame/75 + 72*channel)
	})
	commitRecording(t, root, "07", "performance", "keeper", take)
	recipe := func() runPreview {
		t.Helper()
		return decodePreview(t, callScript(t, root, "", previewTime, "", "run", "@builtin/review-joins", "--arg", "scene=07"))
	}
	replacePerformance(t, root, `scene.edit.audio.clip(70, 650)`, "Keep one unjoined passage")
	if got := recipe(); len(got.Audio) != 0 || len(got.Changes) != 0 {
		t.Errorf("an edit with no joins should produce no audio or saved changes, got %+v", got)
	}
	replacePerformance(t, root, `audio.concat([
		scene.take("performance").audio.clip(100, 700),
		audio.concat([scene.take("performance").audio.clip(1000, 1900), scene.take("performance").audio.clip(2050, 2780)], crossfade_ms=24)
	])`, "Join the first and second passages with a cut and overlap the second and third")
	edited := currentEditWAV(t, root)
	got := recipe()
	if len(got.Audio) != 2 || len(got.Changes) != 0 {
		t.Fatalf("expected two audio entries, one per join, and no saved changes, got %+v", got)
	}
	for i, join := range [][2]int{{600 * 48, 600 * 48}, {1476 * 48, 1500 * 48}} {
		var entry listeningAudio
		requireOK(t, json.Unmarshal(got.Audio[i], &entry))
		span := entry.span()
		if entry.Label == "" || span.StartFrame < 0 || span.StartFrame >= join[0] ||
			span.EndFrame <= join[1] || span.EndFrame*2 > len(edited.PCM) {
			t.Fatalf("entry %d must have a label and play across join %v on the edit clock, got %+v", i, join, entry)
		}
		assertSamples(t, listenInStereo(t, root, entry).PCM, edited.PCM[2*span.StartFrame:2*span.EndFrame])
	}
}

func Test_CUE_488_CoverageFollowsMovedAudioAndAnUnchangedJoinButRequiresNewListening(t *testing.T) {
	root, _ := performanceEditProject(t)
	const clips = `
take = scene.take("performance").audio
a = take.clip(0, 100)
b = take.clip(150, 250)
c = take.clip(300, 400)
`
	commitIntake(t, root, editScene+clips+`scene.set_edit(audio.concat([a, b, c], crossfade_ms=20))`, "Save the original edit with two overlaps")
	whole := listenAt(t, root, previewTime, editTarget)
	_, originalReport := attestHeard(t, root, previewTime, whole.Audio.ID, "Heard the whole original edit")
	assertCoverage(t, root, "07", editTarget, whole.Audio.Stage, "complete", 260*48, 260*48, nil)

	commitIntake(t, root, editScene+clips+`scene.set_edit(audio.concat([b, c, a], crossfade_ms=20).envelope(205, 215, -6))`,
		"Move the second and third passages and treat a short range of the moved first passage")
	// B/C's original overlap now lies at 80–100 ms. The newly exposed edges,
	// the new C/A overlap, and A's level change still need listening.
	covered := 190 * 48
	unheard := [][2]int{{0, 20}, {160, 180}, {205, 215}, {240, 260}}
	for _, window := range unheard {
		gap := clipRange(window[0], window[1])
		assertCoverage(t, root, "07", editTarget, whole.Audio.Stage, "partial", covered, 260*48, &gap)
		page := listenAt(t, root, previewTime, editTarget, "--start", fmt.Sprint(window[0]), "--end", fmt.Sprint(window[1]))
		attestHeard(t, root, previewTime, page.Audio.ID, "Heard this newly changed part of the current edit")
		covered += gap.EndFrame - gap.StartFrame
	}
	assertCoverage(t, root, "07", editTarget, whole.Audio.Stage, "complete", 260*48, 260*48, nil)
	withdrawHeard(t, root, previewTime.Add(time.Second), originalReport.ID, "Remove the original listening claim")
	firstNewGap := clipRange(20, 160)
	assertCoverage(t, root, "07", editTarget, whole.Audio.Stage, "partial", 70*48, 260*48, &firstNewGap)
}

func Test_CUE_489_ChangingSelectionLeavesOldEditUnusedUntilExplicitlySet(t *testing.T) {
	root, _ := performanceEditProject(t)
	alternate, _ := recordingWAV(t, t.TempDir(), "different.wav", 2, 48*210, -3000)
	commitRecording(t, root, "07", "performance", "alternate", alternate)
	replacePerformance(t, root, `scene.edit.audio.clip(25, 125)`, "Keep the first take's shorter edit")
	old := historyItem(t, performanceHistory(t, root), "Keep the first take's shorter edit", true)
	oldPCM := currentEditWAV(t, root).PCM

	result := passageReports(t, root, editScene+`scene.select_take("performance", project.take("alternate"))
report(project.impact())
report(scene.edit.audio.duration_ms)
`)
	impact := passageReport[struct {
		UnusedEdits []struct{ Scene, Revision string } `json:"unused_edits"`
	}](t, result, 0)
	if len(impact.UnusedEdits) != 1 || impact.UnusedEdits[0].Scene != "scene:07" || impact.UnusedEdits[0].Revision != old.Revision {
		t.Errorf("selection impact must identify the unused edit revision and scene, got %s", result.Reports[0])
	}
	if got := passageReport[int](t, result, 1); got != 210 {
		t.Errorf("staged selection should expose the new 210 ms take, got %d", got)
	}
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, result).ID, "Use the alternate performance"))
	historyItem(t, performanceHistory(t, root), "Keep the first take's shorter edit", false)
	assertSamples(t, scriptEditWAV(t, root, historicalEdit(old.Revision)).PCM, oldPCM)
	altPCM := takeStereo(t, root, "alternate").PCM
	assertSamples(t, scriptEditWAV(t, root, editExpression+".audio").PCM, altPCM)
	assertSamples(t, playbackWAV(t, listenAt(t, root, previewTime, "scene:07", "--stereo").Audio).PCM, altPCM)

	replacePerformance(t, root, `scene.edit.audio.clip(31, 97)`, "Set a new edit of the alternate")
	assertSamples(t, currentEditWAV(t, root).PCM, altPCM[31*96:97*96])
}

type retainedSceneRender struct {
	Ref, Digest string
	Frames      int
	DurationMS  int `json:"duration_ms"`
	Peak        float64
}

func Test_CUE_490_RenderKeepsExactFinishedAudioWithStableIdentity(t *testing.T) {
	root, _ := performanceEditProject(t)
	replacePerformance(t, root, `audio.concat([scene.edit.audio.clip(290, 333), audio.silence(9), scene.edit.audio.clip(20, 60)])`, "Keep the finished edit")
	finished := currentEditWAV(t, root)
	first := successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", "scene:07"))
	commitIntake(t, root, `project.brief.update(title="The finished title")`, "Change the brief without changing the scene")
	second := successJSON[retainedSceneRender](t, callInNewProcess(t, root, previewTime.Add(time.Second), "render", "scene:07"))
	if !strings.HasPrefix(first.Ref, "render:") || first.Ref == "render:" || first.Digest == "" ||
		first.Frames != 92*48 || first.DurationMS != 92 || first != second {
		t.Fatalf("expected the same addressed render of 92 ms with a digest from both processes, got %+v and %+v", first, second)
	}
	var peak float64
	for _, sample := range finished.PCM {
		peak = max(peak, math.Abs(float64(sample))/32768)
	}
	if math.Abs(first.Peak-peak) > 0.0001 {
		t.Errorf("render peak = %f, want %f", first.Peak, peak)
	}
	// A retained render is still the finished audio it named after the current edit changes.
	replacePerformance(t, root, `scene.take("performance").audio.clip(10, 60)`, "Save another edit after rendering")
	third := successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", "scene:07"))
	if third.Ref == first.Ref || third.Digest == first.Digest {
		t.Errorf("rendering a different edit reused the earlier audio identity: %+v then %+v", first, third)
	}
	reopened := decodeListeningPage(t, callInNewProcess(t, root, previewTime.Add(8*24*time.Hour), "listen", first.Ref, "--stereo"))
	assertSamples(t, playbackWAV(t, reopened.Audio).PCM, finished.PCM)
}

func Test_CUE_490_RenderRejectsMissingDamagedAndOverloadedScenesWithoutStoringAudio(t *testing.T) {
	for _, problem := range []string{"missing", "damaged", "overload"} {
		t.Run(problem, func(t *testing.T) {
			listeningCache(t)
			root := recordingProject(t, "integrated-scene@2", "")
			if problem != "missing" {
				path, original := recordingWAV(t, t.TempDir(), "needed.wav", 2, 48*140, 20000)
				commitRecording(t, root, "07", "performance", "keeper", path)
				if problem == "overload" {
					replacePerformance(t, root, `scene.edit.audio.gain(12)`, "Make an overloaded edit")
				} else {
					for _, stored := range findRetainedAudio(t, root, original) {
						damaged := slices.Clone(original)
						damaged[len(damaged)-1] ^= 1
						requireOK(t, os.WriteFile(stored, damaged, 0o600))
					}
				}
			}

			before := snapshotTree(t, root)
			result := callScript(t, root, "", previewTime, "", "render", "scene:07")
			var failure struct {
				Error scriptDiagnostic
				Ref   string
			}
			requireOK(t, json.Unmarshal(result.body, &failure))
			detail := strings.ToLower(failure.Error.Message + " " + failure.Error.Hint)
			if result.status == 0 || failure.Ref != "" || failure.Error.Code == "" || failure.Error.Code == "USAGE" ||
				(!strings.Contains(detail, problem) && !strings.Contains(strings.ToLower(failure.Error.Code), problem)) ||
				(problem == "overload" && failure.Error.Code != "MIX_OVERLOAD") {
				t.Errorf("render must fail with a specific %s reason and no render ref, got %s", problem, result.body)
			}
			assertTree(t, root, before)
		})
	}
}

func Test_CUE_490_FinishedSceneIncludesPlacementsAndEditPlaybackIsDry(t *testing.T) {
	root, _ := performanceEditProject(t)
	requireScriptHelp(t, root, "scene.place", "place-sounds")
	replacePerformance(t, root, `scene.edit.audio.clip(20, 90)`, "Keep the seventy-millisecond reading")
	dry := currentEditWAV(t, root).PCM
	sound, _ := recordingWAV(t, t.TempDir(), "effect.wav", 2, 48*30, 4300)
	change := saveRecordingScript(t, root, "", `project.add_sound("effect", files["effect"].audio)`, "effect="+sound)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep an effect for the scene"))
	commitIntake(t, root, editScene+`scene.place(project.sound("effect").audio, id="after", at_ms=90)`, "Place the effect after the reading")
	assertSamples(t, currentEditWAV(t, root).PCM, dry)
	render := successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", "scene:07"))
	played := playbackWAV(t, listenAt(t, root, previewTime, render.Ref, "--stereo").Audio)
	want := slices.Concat(dry, make([]int16, 20*96), scriptEditWAV(t, root, `project.sound("effect").audio`).PCM)
	assertSamples(t, played.PCM, want)
}

func Test_CUE_486_SplitShortenedAndRepeatedLineRemainsOneOccurrenceWithAllParts(t *testing.T) {
	root, _ := performanceEditProject(t)
	commitIntake(t, root, `project.take("keeper").set_transcript({"segments": [
		{"start_ms":60,"end_ms":260,"text":"The lantern is moving."}
	]})`, "Attach the estimated source range for the only line")
	const term = `review.term("The lantern is moving")`
	baseline := evalAt[termPassageResult](t, root, previewTime, term)
	if len(baseline.Matches) != 1 || baseline.Matches[0].passageRange != (passageRange{60, 260}) {
		t.Fatalf("fixture needs one estimated occurrence spanning the original line, got %+v", baseline.Matches)
	}
	replacePerformance(t, root, `audio.concat([
		scene.edit.audio.clip(40, 105),
		audio.silence(20),
		scene.edit.audio.clip(155, 255),
		audio.silence(20),
		scene.edit.audio.clip(175, 220)
	])`, "Split and shorten the line, then repeat a surviving part")
	got := evalAt[struct {
		Matches []struct {
			Scene, Cue string
			Parts      []passageRange
		}
	}](t, root, previewTime, term)
	want := []passageRange{{20, 65}, {85, 185}, {205, 250}}
	if len(got.Matches) != 1 || got.Matches[0].Scene != "scene:07" || got.Matches[0].Cue != "opening" ||
		!slices.Equal(got.Matches[0].Parts, want) {
		t.Errorf("the one written occurrence must list its three surviving parts in edit order, got %+v, want %+v", got, want)
	}
}

func Test_CUE_486_ConfirmedLineOffsetsRequireTheWholeLineToSurvive(t *testing.T) {
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", `scene.effect("knock", description="A knock on the door", id="knock")`)
	recording, _ := recordingWAV(t, t.TempDir(), "marked.wav", 2, 48*500, 4600)
	commitRecording(t, root, "07", "performance", "keeper", recording)
	commitIntake(t, root, `take = project.take("keeper")
take.set_mark("opening", start_ms=90, end_ms=120)
take.set_mark("knock", start_ms=220)`, "Confirm the line and the effect on the source recording")

	const gap = `review.gap(project.scene("07"), "knock", "opening")`
	const voice = `review.voice("keeper")`
	replacePerformance(t, root, `audio.concat([audio.silence(10), scene.edit.audio.clip(60, 290)])`, "Move the marked line and effect without cutting them")
	mapped := evalAt[passageGap](t, root, previewTime, gap)
	if mapped.Line.Timing != "confirmed" || !intPassageEqual(mapped.Line.Start, 40) ||
		mapped.Effect.Timing != "confirmed" || !intPassageEqual(mapped.Effect.Start, 170) || !intPassageEqual(mapped.Actual, -130) {
		t.Errorf("whole confirmed ranges must follow their edit positions, got %+v", mapped)
	}
	intact := evalAt[voicePassageResult](t, root, previewTime, voice)
	if len(intact.Excerpts) != 1 || intact.Excerpts[0].Timing != "confirmed" || intact.Excerpts[0].passageRange != (passageRange{40, 70}) {
		t.Errorf("voice review must use the whole mapped range, got %+v", intact)
	}

	replacePerformance(t, root, `scene.take("performance").audio.clip(105, 290)`, "Remove the beginning of the confirmed line")
	partial := evalAt[passageGap](t, root, previewTime, gap)
	if partial.Line.Timing != "unknown" || partial.Line.Start != nil || partial.Actual != nil ||
		partial.Effect.Timing != "confirmed" || !intPassageEqual(partial.Effect.Start, 115) {
		t.Errorf("cutting part of the line must clear its confirmed offset while preserving the effect offset, got %+v", partial)
	}
	unusable := evalAt[voicePassageResult](t, root, previewTime, voice)
	if len(unusable.Excerpts) != 0 || len(unusable.Skipped) != 1 || unusable.Skipped[0].Scene != "scene:07" ||
		strings.TrimSpace(unusable.Skipped[0].Reason) == "" {
		t.Errorf("the partly removed line needs new offsets before playback, got %+v", unusable)
	}
}
