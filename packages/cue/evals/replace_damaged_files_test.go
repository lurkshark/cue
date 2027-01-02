package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func repairStoredFile(t *testing.T, root string, data []byte, except ...string) string {
	t.Helper()
	paths := slices.DeleteFunc(findRetainedAudio(t, root, data), func(path string) bool {
		return filepath.Dir(path) != filepath.Join(root, ".cue") || slices.Contains(except, path)
	})
	if len(paths) != 1 {
		t.Fatalf("expected one retained file with digest %s, got %v", bytesDigest(data), paths)
	}
	return paths[0]
}

func requireRestoredFile(t *testing.T, result commandResult, root, path, ref string) {
	t.Helper()
	restored := successJSON[struct{ Restored []json.RawMessage }](t, result).Restored
	relative, err := filepath.Rel(root, path)
	requireOK(t, err)
	if !slices.ContainsFunc(restored, func(entry json.RawMessage) bool {
		return containsExactValue(entry, relative) || containsExactValue(entry, filepath.ToSlash(relative)) ||
			containsExactValue(entry, path) || containsExactValue(entry, filepath.Base(path)) ||
			(ref != "" && containsExactValue(entry, ref))
	}) {
		t.Errorf("restored must identify %s (%s), got %s", relative, ref, result.body)
	}
}

func requireNoRestoredFiles(t *testing.T, result commandResult) {
	t.Helper()
	if output := successJSON[struct{ Restored []json.RawMessage }](t, result); len(output.Restored) != 0 {
		t.Errorf("no file needed repair, got %s", result.body)
	}
}

func requireRepairBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	requireOK(t, err)
	if !bytes.Equal(got, want) {
		t.Errorf("%s has digest %s, want %s", path, bytesDigest(got), bytesDigest(want))
	}
}

func repairExport(t *testing.T, root, ref string, identity projectIdentity, flags ...string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "retained.wav")
	return exportedBytes(t, exportResult(t, root, ref, path, flags...), path, "wav", identity)
}

func Test_CUE_637_NextOffersAWorkingRerenderWhenItsOnlyOutputIsDamaged(t *testing.T) {
	root := nextPriorityProject(t, 2)
	attestNextScene(t, root, "scene:07")
	attestNextScene(t, root, "scene:08")
	render := renderProgram(t, root)
	ref := programRenderRef(t, render)
	want := repairExport(t, root, ref, render.projectIdentity)
	path := repairStoredFile(t, root, want)
	damageDeliveryOriginals(t, []string{path}, false)
	scriptFailure(t, callInNewProcess(t, root, previewTime, "listen", ref), "")

	result, next := readNext(t, root)
	if !slices.Contains(next.NextArgs, "render") && !hasGuidance(next.Delivery, regexp.MustCompile(`(?i)render.*again|new render|re-render`)) {
		t.Fatalf("next must offer a replacement when no retained output can play: %s", result.body)
	}
	args := next.NextArgs
	if !slices.Contains(args, "render") {
		args = []string{"--project", root, "render", "program"}
	}
	fresh := programRenderRef(t, callScript(t, "", "", previewTime, "", args...))
	_, next = readNext(t, root)
	play := requireRenderDelivery(t, next.Delivery, fresh, true)
	decodeListeningPage(t, callInNewProcess(t, "", previewTime, play...))
	if got := repairExport(t, root, ref, render.projectIdentity); !bytes.Equal(got, want) {
		t.Error("export of the repaired render differs from its original")
	}
}

func Test_CUE_674_SceneRerenderRestoresHistoricalMasterAndStem(t *testing.T) {
	for _, fault := range []string{"missing", "damaged"} {
		t.Run(fault, func(t *testing.T) {
			root := recordingProject(t, "layered-scene@2", "")
			input, original := recordingWAV(t, t.TempDir(), "dialogue.wav", 2, 48*420, 2600)
			commitRecording(t, root, "07", "performance", "dialogue", input)
			takePath := repairStoredFile(t, root, original)
			const target = "scene:07"
			first := callScript(t, root, "", previewTime, "", "render", target, "--stems")
			saved := successJSON[struct {
				Ref, Digest string
				Stems       map[string]struct{ Ref, Digest string }
			}](t, first)
			stem := saved.Stems["dialogue"]
			if stem.Ref == "" || saved.Digest != stem.Digest || stem.Digest != bytesDigest(original) {
				t.Fatalf("fixture needs a take, master and stem with the same digest: %s", first.body)
			}
			path := repairStoredFile(t, root, original, takePath)
			commitIntake(t, root, reviseRenderedDialogue, "Revise the line without changing the recording")
			if fault == "damaged" {
				requireOK(t, os.Chmod(path, 0o600))
			}
			damageDeliveryOriginals(t, []string{path}, fault == "missing")
			assertStorageProblem(t, storageAt(t, root, previewTime, "--verify"), root, path, fault, saved.Ref, stem.Ref)
			if fault == "damaged" {
				commitIntake(t, root, nextEdit, "Render a distinct level adjustment")
				different := callScript(t, root, "", previewTime, "", "render", target)
				requireNoRestoredFiles(t, different)
				if got := successJSON[retainedSceneRender](t, different); got.Digest == saved.Digest {
					t.Fatalf("fixture needs different rendered bytes: %s", different.body)
				}
				assertStorageProblem(t, storageAt(t, root, previewTime, "--verify"), root, path, fault, saved.Ref, stem.Ref)
				commitIntake(t, root, nextUndo, "Return to the level of the earlier render")
			}

			repaired := callScript(t, root, "", previewTime, "", "render", target, "--stems")
			fresh := successJSON[retainedSceneRender](t, repaired)
			if fresh.Ref == "" || fresh.Ref == saved.Ref || fresh.Digest != saved.Digest {
				t.Errorf("the newer scene revision should render the same bytes under a new ref: %s", repaired.body)
			}
			requireRestoredFile(t, repaired, root, path, saved.Ref)
			requireRepairBytes(t, path, original)
			requireRepairBytes(t, takePath, original)
			want := takeStereo(t, root, "dialogue").PCM
			for _, ref := range []string{saved.Ref, stem.Ref} {
				page := decodeListeningPage(t, callInNewProcess(t, root, previewTime, "listen", ref, "--stereo"))
				assertSamples(t, playbackWAV(t, page.Audio).PCM, want)
			}
			for _, flags := range [][]string{nil, {"--stem", "dialogue"}} {
				if got := repairExport(t, root, saved.Ref, repaired.projectIdentity, flags...); !bytes.Equal(got, original) {
					t.Errorf("historical export %v differs from the original", flags)
				}
			}
			requireNoRestoredFiles(t, callScript(t, root, "", previewTime, "", "render", target, "--stems"))
		})
	}
}

func Test_CUE_674_ConcurrentProgramRepairsLeaveTheExactMaster(t *testing.T) {
	root := recordedProgram(t, 2)
	first := renderProgram(t, root)
	ref := programRenderRef(t, first)
	want := repairExport(t, root, ref, first.projectIdentity)
	path := repairStoredFile(t, root, want)
	damageDeliveryOriginals(t, []string{path}, false)

	readEnd, writeEnd, err := os.Pipe()
	requireOK(t, err)
	defer readEnd.Close()
	defer writeEnd.Close()
	processes := []*longDeliveryProcess{newLongDelivery(t, root, "render", "program"), newLongDelivery(t, root, "render", "program")}
	for _, process := range processes {
		process.command.Stdin = readEnd
		process.start(t)
	}
	requireOK(t, writeEnd.Close())
	var reported bool
	for _, process := range processes {
		result := process.wait(t).result
		if got := readDeliverySummary(t, result).Digest; got != bytesDigest(want) {
			t.Errorf("rerender returned digest %s, want %s", got, bytesDigest(want))
		}
		if output := successJSON[struct{ Restored []json.RawMessage }](t, result); len(output.Restored) != 0 {
			requireRestoredFile(t, result, root, path, ref)
			reported = true
		}
	}
	if !reported {
		t.Error("neither successful process reported the restored master")
	}
	requireRepairBytes(t, path, want)
	requireNoRestoredFiles(t, renderProgram(t, root))
}

func Test_CUE_674_DamagedRenderWithASecondHardLinkReportsItsPath(t *testing.T) {
	root := recordedProgram(t, 2)
	first := renderProgram(t, root)
	ref := programRenderRef(t, first)
	want := repairExport(t, root, ref, first.projectIdentity)
	path := repairStoredFile(t, root, want)
	damageDeliveryOriginals(t, []string{path}, false)
	damaged, err := os.ReadFile(path)
	requireOK(t, err)
	alias := filepath.Join(t.TempDir(), "other-name.wav")
	requireOK(t, os.Link(path, alias))
	result := renderProgram(t, root)
	failure := scriptFailure(t, result, "")
	relative, err := filepath.Rel(root, path)
	requireOK(t, err)
	detail := failure.Subject + " " + failure.Message + " " + failure.Hint
	if !strings.Contains(detail, filepath.ToSlash(relative)) && !strings.Contains(detail, relative) && !containsExactValue(result.body, relative) {
		t.Errorf("repair refusal must identify the damaged path %s: %s", relative, result.body)
	}
	requireRepairBytes(t, path, damaged)
	requireRepairBytes(t, alias, damaged)
}

func Test_CUE_675_TakeRepairWithoutApplyKeepsSelectionEditAndDecisions(t *testing.T) {
	root, input := performanceEditProject(t)
	original, err := os.ReadFile(input)
	requireOK(t, err)
	path := repairStoredFile(t, root, original)
	commitIntake(t, root, editScene+`scene.set_edit(scene.edit.audio.clip(33, 199))`, "Choose the precise reading range")
	approveDecisionTargets(t, root, decisionTake)
	wantEdit := currentEditWAV(t, root).PCM
	wantLedger := decisionLedger(t, root, previewTime)
	damageDeliveryOriginals(t, []string{path}, false)

	different, otherBytes := recordingWAV(t, t.TempDir(), "alternate.wav", 2, 48*190, 3400)
	alternate := runRecordingScript(t, root, "", authoringScene+`.add_take("performance", files["recording"].audio, id="alternate")`, "recording="+different)
	requireNoRestoredFiles(t, alternate)
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, decodePreview(t, alternate)).ID, "Retain a different reading"))
	assertStorageProblem(t, storageAt(t, root, previewTime, "--verify"), root, path, "damaged", decisionTake)
	requireRepairBytes(t, repairStoredFile(t, root, otherBytes), otherBytes)

	identity := currentDeliveryIdentity(t, root)
	const retry = `report(` + authoringScene + `.add_take("performance", files["recording"].audio, id="keeper").ref)`
	repaired := callInNewProcess(t, root, previewTime, recordingScriptArguments(retry, []string{"recording=" + input})...)
	output := decodePreview(t, repaired)
	assertScriptReports(t, output, `"take:keeper"`)
	if len(output.Changes) != 0 || repaired.projectIdentity != identity {
		t.Errorf("repair of the same take must finish without an edit to apply: %s", repaired.body)
	}
	requireRestoredFile(t, repaired, root, path, decisionTake)
	requireRepairBytes(t, path, original)
	assertTakeSelection(t, root, "keeper", `[["take:keeper", "take:alternate"], "take:keeper"]`)
	assertSamples(t, currentEditWAV(t, root).PCM, wantEdit)
	assertEqualJSON(t, decisionLedger(t, root, previewTime), wantLedger)
	requireApprovalState(t, root, decisionTake, "approved")
}

func Test_CUE_675_ReaddingOriginalRepairsSoundSampleAndReference(t *testing.T) {
	for _, kind := range []string{"sound", "sample", "reference"} {
		t.Run(kind, func(t *testing.T) {
			root := recordingProject(t, "integrated-scene@2", "")
			channels := 2
			if kind == "reference" {
				// Distinguish the retained original from the stereo WAV prepared for generation.
				channels = 1
			}
			input, original := recordingWAV(t, t.TempDir(), "original.wav", channels, 48*2100, 2000)
			var code, ref, expression string
			switch kind {
			case "sound":
				code = `project.add_sound("bell", files["reference"].audio)`
				ref, expression = "sound:bell", `project.sound("bell").audio.frames`
			case "sample":
				code = keeperVoice + `.add_sample(files["reference"].audio, label="Original sample")`
				ref, expression = "voice:keeper", keeperVoice+`.samples[0].audio.frames`
			case "reference":
				code = setKeeperReference
				ref, expression = "voice:keeper", "["+voiceReferenceFields(keeperReferenceExpr)+", "+keeperRequests+"]"
			}
			binding := "reference=" + input
			created := saveRecordingScript(t, root, "", code, binding)
			if kind == "reference" {
				receiptOf(t, applyGenerationPermissions(t, root, created.ID, "Allow this original recording", "keeper"))
			} else {
				receiptOf(t, applyAt(t, root, previewTime, created.ID, "Keep the original recording"))
			}
			before := evalAt[json.RawMessage](t, root, previewTime, expression)
			path := repairStoredFile(t, root, original)
			damageDeliveryOriginals(t, []string{path}, true)
			assertStorageProblem(t, storageAt(t, root, previewTime, "--verify"), root, path, "missing", ref)

			repaired := runRecordingScript(t, root, "", code, binding)
			requireRestoredFile(t, repaired, root, path, ref)
			requireRepairBytes(t, path, original)
			assertEqualJSON(t, evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", expression)), before)
		})
	}
}

func Test_CUE_675_PaidRecordingRepairPreservesTheReceiptAndPurchase(t *testing.T) {
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, chargeBudgetLimit)
	const generationID = "offline-paid-restoration"
	order, part := submitChargeFixture(t, root, performanceRequests, generationID, "recorded", 460)
	synced, _ := runChargeSync(t, root, submitFixtureKey, falPricingKey, syncPriceCatalog(), syncFalCatalog(), func(id string, _ int) chargeReply {
		return bill(id, "0.00028")
	})
	syncBudget(t, synced)
	requirePlanAmount(t, "confirmed charge", viewOrder(t, root, previewTime, order.ID).Parts[0].Charge, 280)
	wantBudget := readOrderBudget(t, root, previewTime)
	expression := orderLookup(order.ID) + ".parts[0]"
	wantPart := evalAt[json.RawMessage](t, root, previewTime, expression)
	secondOrder := createOrder(t, root, previewTime, performanceRequests, "Reuse the paid recording")
	audio := fixtureSpeech(t)
	path := repairStoredFile(t, root, audio)
	damageDeliveryOriginals(t, []string{path}, false)
	input := writeScriptInput(t, t.TempDir(), "recovered.mp3", audio)
	code := fmt.Sprintf(`report(%s.add_take("performance", files["recording"].audio, id=%q).ref)`, authoringScene, strings.TrimPrefix(part.Take, "take:"))
	repaired := runRecordingScript(t, root, "", code, "recording="+input)
	requireRestoredFile(t, repaired, root, path, part.Take)
	assertScriptReports(t, decodePreview(t, repaired), fmt.Sprintf("%q", part.Take))
	checkProviderTake(t, root, part, audio)
	assertEqualJSON(t, evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", expression)), wantPart)
	replayed := submitAt(t, root, order, previewTime.Add(time.Minute), rejectSubmitTraffic(t))
	orderSubmittedParts(t, replayed, true)
	resubmitted := assertSubmitState(t, replayed, order.Parts[0], "recorded")
	if resubmitted.Take != part.Take {
		t.Errorf("recorded part changed from %s to %s", part.Take, resubmitted.Take)
	}
	reuse := submitAt(t, root, secondOrder, previewTime.Add(time.Minute), rejectSubmitTraffic(t))
	orderSubmittedParts(t, reuse, true)
	reused := assertSubmitState(t, reuse, secondOrder.Parts[0], "reused")
	if reused.Take != part.Take {
		t.Errorf("the new order reused %s, want the repaired paid take %s", reused.Take, part.Take)
	}
	assertEqualJSON(t, marshalCopyEval(t, readOrderBudget(t, root, previewTime)), marshalCopyEval(t, wantBudget))
}
