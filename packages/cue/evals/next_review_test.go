package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const nextEdit = editScene + `scene.add_envelope(id="check-gain", start_ms=111, end_ms=153, gain_db=-6)`
const nextUndo = editScene + `scene.envelope("check-gain").remove()`

func applyNextFixture(t *testing.T, root, code string, now time.Time) savedChange {
	t.Helper()
	_, staged := preview(t, root, now, code)
	change := onlyChange(t, staged)
	receiptOf(t, applyAt(t, root, now, change.ID, "Commit the test fixture"))
	return change
}

func nextPriorityProject(t *testing.T, count int) string {
	t.Helper()
	root := recordedProgram(t, count)
	commitIntake(t, root, nextBrief, "Complete intake")
	return root
}

func nextOutstandingOrder(t *testing.T, root string) (orderEstimate, submittedPart) {
	t.Helper()
	setOrderBudget(t, root, previewTime, 10000)
	order, part := submitChargeFixture(t, root, bellRequests, "synthetic-next-charge", "uncertain", 1000)
	lookedUp := viewOrder(t, root, previewTime, order.ID).Parts[0]
	if lookedUp.Charge != nil || lookedUp.State != "uncertain" || lookedUp.reference() != part.reference() {
		t.Fatalf("fixture must retain an unsettled part: %+v", lookedUp)
	}
	return order, part
}

func nextWaitingChange(t *testing.T, root, scene string) savedChange {
	t.Helper()
	setEditorialPolicy(t, root, "consultative")
	code := fmt.Sprintf(`project.scene(%q).add_envelope(id="needs-choice", start_ms=190, end_ms=215, gain_db=-3)`, scene)
	change := saveRecordingScript(t, root, "", code)
	requireProducerChoice(t, change)
	return change
}

func nextFlaggedPlacement(t *testing.T, root string) {
	t.Helper()
	layeredSound(t, root, "flag-bell", 25, layeredStereo(600, 950))
	change := saveRecordingScript(t, root, "", editScene+`scene.place(project.sound("flag-bell").audio, id="flag-anchor", after=scene.line("opening"))`)
	assertTimingImpact(t, change.Impact, "flag-anchor", true)
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Save an unresolved placement"))
	assertBlockedMixTiming(t, root, "flag-anchor", "anchor", "confirm")
}

func attestNextScene(t *testing.T, root, ref string) {
	t.Helper()
	entry := listenAt(t, root, previewTime, ref)
	attestHeard(t, root, previewTime, entry.Audio.ID, "Listened to this fixture passage")
}

func requireOtherWork(t *testing.T, next nextGuidance) {
	t.Helper()
	number := regexp.MustCompile(`(?:^|[\[{: ,])[1-9][0-9]*(?:$|[\]}, ])`)
	if !number.Match(next.Open) {
		t.Errorf("open must count the other work, got %s", next.Open)
	}
}

func requireOpenCount(t *testing.T, next nextGuidance, want int) {
	t.Helper()
	if len(next.Open) == 0 || bytes.Equal(next.Open, []byte("null")) {
		t.Errorf("open is missing, want %d other tasks", want)
		return
	}
	var got int
	if json.Unmarshal(next.Open, &got) != nil {
		var categories map[string]int
		requireOK(t, json.Unmarshal(next.Open, &categories))
		for kind, count := range categories {
			if count < 0 {
				t.Errorf("open count for %s is negative: %s", kind, next.Open)
			}
			got += count
		}
		if total, present := categories["total"]; present {
			got = total
		}
	}
	if got != want {
		t.Errorf("open = %s, want %d other tasks", next.Open, want)
	}
}

func assertNextIssueFixture(t *testing.T, root, id, scene, state string) {
	t.Helper()
	issue := evalAt[struct{ Scene, State string }](t, root, previewTime, issueExpr(id))
	if strings.TrimPrefix(issue.Scene, "scene:") != scene || issue.State != state {
		t.Fatalf("fixture issue %s = %+v, want scene %s and state %s", id, issue, scene, state)
	}
}

func Test_CUE_636_NextCountsExactlyThePassedOverTasks(t *testing.T) {
	// Within this scene, all material is recorded, heard, rendered and
	// approved. Only the waiting change and the issue choices can compete.
	for _, count := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("%d issues passed over", count), func(t *testing.T) {
			root := nextPriorityProject(t, 1)
			setEditorialPolicy(t, root, "consultative")
			targets := []string{decisionVoice, "script:07", "take:chapter-07", "scene:07"}
			for _, ref := range targets {
				successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, ref, "approve", "Approve this test fixture"))
			}
			attestNextScene(t, root, "take:chapter-07")
			attestNextScene(t, root, "scene:07")
			waiting := nextWaitingChange(t, root, "07")
			requireProducerChoice(t, evalAt[savedChange](t, root, previewTime, fmt.Sprintf("project.change(%q)", waiting.ID)))

			for i := range count {
				id := fmt.Sprintf("strike-%d", i+1)
				fileIssue(t, root, id, `project.take("chapter-07").audio`, 20*i, 20*i+10, "")
				assertNextIssueFixture(t, root, id, "07", "open")
			}
			if got := evalAt[int](t, root, previewTime, "len(project.issues)"); got != count {
				t.Fatalf("fixture has %d issues, want %d", got, count)
			}
			for _, ref := range targets {
				requireApprovalState(t, root, ref, "approved")
			}
			render := successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", "scene:07"))
			if !strings.HasPrefix(render.Ref, "render:") {
				t.Fatalf("fixture requires a retained scene render, got %+v", render)
			}
			attestNextScene(t, root, render.Ref)
			assertCoverage(t, root, "07", "take:chapter-07", "raw", "complete", 400*48, 400*48, nil)
			assertCoverage(t, root, "07", render.Ref, "rendered", "complete", 400*48, 400*48, nil)
			if got := evalAt[int](t, root, previewTime, "len(project.orders)"); got != 0 {
				t.Fatalf("fixture has %d orders, want none", got)
			}
			_, next := readNext(t, root, "scene:07")
			requireNextTask(t, next, regexp.QuoteMeta(waiting.ID))
			requireOpenCount(t, next, count)
		})
	}
}

func Test_CUE_636_NextChecksTheLastOfTwoUnheardSoundChanges(t *testing.T) {
	root := programFixture(t, 2)
	commitIntake(t, root, nextBrief, "Complete intake")
	programRecording(t, root, "07", 400, layeredStereo(1800, 1500))
	programRecording(t, root, "08", 400, layeredStereo(-2400, -2100))
	attestNextScene(t, root, "scene:07")
	attestNextScene(t, root, "scene:08")
	firstMix := scriptEditWAV(t, root, placementMix)
	const laterMix = `project.scene("08").mix.render()`
	secondMix := scriptEditWAV(t, root, laterMix)

	earlier := applyNextFixture(t, root, nextEdit, previewTime.Add(time.Second))
	later := applyNextFixture(t, root, `project.scene("08").add_envelope(id="check-later", start_ms=240, end_ms=295, gain_db=-4)`, previewTime.Add(2*time.Second))
	if earlier.ID == later.ID || slices.Equal(firstMix.PCM, scriptEditWAV(t, root, placementMix).PCM) ||
		slices.Equal(secondMix.PCM, scriptEditWAV(t, root, laterMix).PCM) {
		t.Fatal("the fixture must retain two distinct changes that affect the sound of different scenes")
	}

	result, next := nextAt(t, root, previewTime.Add(3*time.Second))
	requireNextTask(t, next, "check|listen|review")
	requireNextTask(t, next, regexp.QuoteMeta(later.ID)+"|scene:08|240|295")
	if !containsDeliveryRecord(result.body, func(entry map[string]any) bool {
		start, haveStart := entry["start_ms"].(float64)
		end, haveEnd := entry["end_ms"].(float64)
		return haveStart && haveEnd && start > 153 && start <= 240 && end >= 295
	}) {
		t.Errorf("selected check must identify the later passage at 240–295 ms: %s", result.body)
	}
	_, audio := nextAudio(t, root, next)
	if len(audio) != 1 {
		t.Fatalf("the selected check must play the second scene, got %+v", audio)
	}
	wav := listenInStereo(t, root, audio[0])
	if !slices.ContainsFunc(wav.PCM, func(sample int16) bool { return sample < -100 }) ||
		slices.ContainsFunc(wav.PCM, func(sample int16) bool { return sample > 100 }) {
		t.Errorf("the selected check must play the second scene's negative signal rather than the first scene's positive signal")
	}
}

func Test_CUE_636_NextRanksCompetingProductionWork(t *testing.T) {
	t.Run("uncertain recording before applied check", func(t *testing.T) {
		root := pricedOrderProject(t)
		listeningCache(t)
		commitIntake(t, root, nextBrief, "Complete intake")
		programRecording(t, root, "07", 400, layeredStereo(1700, 2200))
		applyNextFixture(t, root, nextEdit, previewTime.Add(time.Second))
		order, part := nextOutstandingOrder(t, root)
		_, next := nextAt(t, root, previewTime.Add(2*time.Second))
		requireNextTask(t, next, regexp.QuoteMeta(order.ID)+"|"+regexp.QuoteMeta(part.reference()))
		requireNextTask(t, next, "recover|sync|uncertain|settle|charge")
		requireOtherWork(t, next)
	})

	t.Run("applied check before waiting change", func(t *testing.T) {
		root := nextPriorityProject(t, 2)
		change := applyNextFixture(t, root, nextEdit, previewTime.Add(time.Second))
		nextWaitingChange(t, root, "08")
		result, next := nextAt(t, root, previewTime.Add(2*time.Second))
		requireNextTask(t, next, "check|listen|review")
		if !strings.Contains(string(result.body), change.ID) && !containsIssueRange(result.body, 111, 153) {
			t.Errorf("next should identify the applied change or its affected range: %s", result.body)
		}
		requireOtherWork(t, next)
	})

	t.Run("waiting change before issue choice", func(t *testing.T) {
		root := nextPriorityProject(t, 2)
		attestNextScene(t, root, "scene:07")
		attestNextScene(t, root, "scene:08")
		change := nextWaitingChange(t, root, "08")
		_, before := readNext(t, root)
		fileIssue(t, root, "choice-needed", `project.take("chapter-07").audio`, 10, 35, "")
		_, next := readNext(t, root)
		requireNextTask(t, next, regexp.QuoteMeta(change.ID))
		requireOtherWork(t, next)
		if bytes.Equal(before.Open, next.Open) {
			t.Errorf("adding a lower priority issue did not change the other-work counts: %s", next.Open)
		}
	})

	t.Run("issue choice before producer revise", func(t *testing.T) {
		root := nextPriorityProject(t, 2)
		attestNextScene(t, root, "scene:07")
		attestNextScene(t, root, "scene:08")
		successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "scene:08", "revise", "The producer wants a clearer signal"))
		fileIssue(t, root, "choice-needed", `project.take("chapter-07").audio`, 10, 35, "")
		_, next := readNext(t, root)
		requireNextTask(t, next, "choice-needed")
		requireOtherWork(t, next)
	})

	t.Run("issue check between waiting change and producer revise", func(t *testing.T) {
		root := nextPriorityProject(t, 3)
		const id = "check-needed"
		fileIssue(t, root, id, `project.take("chapter-07").audio`, 10, 35, `, remedies=["accept"], recommend="accept"`)
		change := nextWaitingChange(t, root, "08")
		successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "issue:"+id, "accept", "Keep the original strike and check it"))
		successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "scene:09", "revise", "The producer wants a clearer closing signal"))

		assertNextIssueFixture(t, root, id, "07", "verify")
		requireApprovalState(t, root, "scene:09", "revision_requested")
		_, next := nextInNewProcess(t, root)
		requireNextTask(t, next, regexp.QuoteMeta(change.ID))
		const reason = "The producer chose the saved level change"
		choice := runGuidanceInNewProcess(t, root, next, func(string) string { return reason })
		decision := successJSON[struct{ Decision editorialEvent }](t, choice)
		requireEvent(t, decision.Decision, previewTime, change.ID, "choose", "producer", reason)

		requireApprovalState(t, root, "scene:09", "revision_requested")
		_, next = nextInNewProcess(t, root)
		requireNextTask(t, next, id)
		audio := guidanceAudioInNewProcess(t, root, next)
		if len(audio) != 1 {
			t.Fatalf("the issue check should play its one pending passage, got %+v", audio)
		}
		want := listenAt(t, root, previewTime, "take:chapter-07", "--start", "10", "--end", "35", "--stereo")
		assertSamples(t, listenInStereo(t, root, audio[0]).PCM, playbackWAV(t, want.Audio).PCM)
	})

	t.Run("producer revise before flagged edit", func(t *testing.T) {
		root := nextPriorityProject(t, 2)
		attestNextScene(t, root, "scene:07")
		attestNextScene(t, root, "scene:08")
		nextFlaggedPlacement(t, root)
		successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "scene:08", "revise", "The producer wants the second scene shorter"))
		_, next := readNext(t, root)
		requireNextTask(t, next, "revise|shorter")
		requireNextTask(t, next, "08|second scene")
		requireOtherWork(t, next)
	})

	t.Run("flagged edit before missing recording", func(t *testing.T) {
		root := nextPriorityProject(t, 1)
		attestNextScene(t, root, "scene:07")
		nextFlaggedPlacement(t, root)
		commitIntake(t, root, addProgramScene("unrecorded", ""), "Stage an additional chapter without audio")
		_, next := readNext(t, root)
		requireNextTask(t, next, "flag-anchor|unresolved|anchor")
		requireOtherWork(t, next)
	})

	t.Run("missing recording before unheard passage", func(t *testing.T) {
		root := nextPriorityProject(t, 1)
		commitIntake(t, root, addProgramScene("unrecorded", ""), "Write a chapter without audio")
		_, next := readNext(t, root)
		requireNextTask(t, next, "unrecorded")
		requireNextTask(t, next, "record|take|order")
		requireOtherWork(t, next)
	})

	t.Run("unheard passage before render", func(t *testing.T) {
		root := nextPriorityProject(t, 2)
		attestNextScene(t, root, "scene:08")
		_, next := readNext(t, root)
		requireNextTask(t, next, "unheard|listen|hear|review")
		requireNextTask(t, next, "07|chapter-07")
		requireOtherWork(t, next)
	})

	t.Run("render before approvals", func(t *testing.T) {
		root := nextPriorityProject(t, 1)
		attestNextScene(t, root, "scene:07")
		_, next := readNext(t, root)
		requireNextTask(t, next, "render")
		requireOtherWork(t, next)
		render := programRenderRef(t, renderProgram(t, root))
		attestNextScene(t, root, render)
		_, next = readNext(t, root)
		requireNextTask(t, next, "approv|producer")
	})
}

func Test_CUE_637_NextKeepsTheLatestPlayableDeliveryAndHandlesDamage(t *testing.T) {
	root := nextPriorityProject(t, 2)
	approveDeliveryScenes(t, root, "07", "08")
	older := programRenderRef(t, callScript(t, root, "", previewTime.Add(-time.Second), "", "render", "program"))
	commitIntake(t, root, nextEdit, "Mix a quieter passage for delivery")
	approveDeliveryScenes(t, root, "07")
	renderResult := renderProgram(t, root)
	render := programRenderRef(t, renderResult)
	if older == render {
		t.Fatalf("fixture needs distinct retained renders, got %s", render)
	}
	delivery := applyPublication(t, root, render)
	fileIssue(t, root, "delivery-check", `project.take("chapter-07").audio`, 25, 65, "")
	assertNextIssueFixture(t, root, "delivery-check", "07", "open")
	listenAt(t, root, previewTime, older)
	listenAt(t, root, previewTime, delivery)
	result, next := readNext(t, root)
	if !containsExactValue(next.Delivery, delivery) && !containsExactValue(next.Delivery, render) {
		t.Errorf("next must lead with the latest playable delivery or render even with an open issue: %s", result.body)
	}
	requireDeliveryFirst(t, result, next, delivery, render)

	commitIntake(t, root, `project.scene("07").add_envelope(id="new-level", start_ms=190, end_ms=220, gain_db=-2)`, "Change the first scene after publication")
	result, next = readNext(t, root)
	if !containsExactValue(next.Delivery, delivery) && !containsExactValue(next.Delivery, render) {
		t.Errorf("changes must leave the previous delivery available: %s", result.body)
	}
	if !containsExactValue(next.Delivery, "scene:07") {
		t.Errorf("the last delivery must identify the changed scene: %s", next.Delivery)
	}
	deliveryChanged := containsDeliveryRecord(next.Delivery, func(row map[string]any) bool {
		return row["current"] == false || row["stale"] == true || row["changed"] == true
	})
	if !deliveryChanged && !hasGuidance(next.Delivery, regexp.MustCompile(`(?i)chang|stale|previous|outdated`)) {
		t.Errorf("the old delivery must be identified as out of date: %s", next.Delivery)
	}

	// Read the bytes through public export, then corrupt only matching stored
	// artifacts. Verify the last known good render remains playable.
	destination := fmt.Sprintf("%s/latest.wav", t.TempDir())
	successJSON[json.RawMessage](t, exportResult(t, root, render, destination))
	wav, err := os.ReadFile(destination)
	requireOK(t, err)
	for _, path := range findRetainedAudio(t, root, wav) {
		requireOK(t, os.Chmod(path, 0o600))
		requireOK(t, os.WriteFile(path, []byte("damaged synthetic render"), 0o600))
	}
	if bad := callScript(t, root, "", previewTime, "", "listen", render); bad.status == 0 {
		t.Fatalf("fixture did not damage the latest render: %s", bad.body)
	}
	listenAt(t, root, previewTime, older)
	result, next = readNext(t, root)
	if containsExactValue(next.Delivery, delivery) || containsExactValue(next.Delivery, render) {
		if !hasGuidance(next.Delivery, regexp.MustCompile(`(?i)damag|invalid|unavailable|corrupt`)) {
			t.Errorf("next must not offer damaged output as playable: %s", next.Delivery)
		}
	}
	if !containsExactValue(next.Delivery, older) && !slices.Contains(next.NextArgs, "render") &&
		!hasGuidance(next.Delivery, regexp.MustCompile(`(?i)(new|rebuild|re-) *render|render.*again`)) {
		t.Errorf("next should offer the intact earlier render or a replacement: %s", result.body)
	}
}

const (
	reviseRenderedDialogue = `project.scene("07").line("opening").set_text("The lantern has gone out.")`
	reviseOtherDialogue    = `project.scene("08").line("opening").set_text("The signal has failed.")`
	retireRenderedScene    = `project.scene("07").retire("Hold the first chapter")`
)

type renderDelivery struct {
	Ref           string
	Current       *bool
	ChangedScenes []string `json:"changed_scenes"`
	PlayArgs      []string `json:"play_args"`
}

func requireRenderDelivery(t *testing.T, raw json.RawMessage, ref string, current bool, changed ...string) []string {
	t.Helper()
	var delivery renderDelivery
	requireOK(t, json.Unmarshal(raw, &delivery))
	if delivery.Ref != ref || delivery.Current == nil || *delivery.Current != current || !slices.Equal(delivery.ChangedScenes, changed) {
		t.Errorf("delivery = %s, want ref %s, current %t, changed_scenes %v", raw, ref, current, changed)
	}
	if len(delivery.PlayArgs) == 0 {
		t.Fatalf("delivery did not provide playback arguments: %s", raw)
	}
	return delivery.PlayArgs
}

func renderFirstChapter(t *testing.T, root string) retainedSceneRender {
	t.Helper()
	result := callScript(t, root, "", previewTime, "", "render", "scene:07")
	render := successJSON[retainedSceneRender](t, result)
	if !strings.HasPrefix(render.Ref, "render:") || render.Digest == "" {
		t.Fatalf("fixture requires a retained scene render with a digest: %s", result.body)
	}
	return render
}

func Test_CUE_637_NextTracksSceneRenderRevisions(t *testing.T) {
	root := nextPriorityProject(t, 2)
	program := programRenderRef(t, renderProgram(t, root))
	_, next := readNext(t, root)
	requireRenderDelivery(t, next.Delivery, program, true)

	render := renderFirstChapter(t, root)
	original := playbackWAV(t, listenAt(t, root, previewTime, render.Ref).Audio)
	selected := evalAt[string](t, root, previewTime, selectedPerformance+".digest")
	_, next = readNext(t, root)
	requireRenderDelivery(t, next.Delivery, render.Ref, true)
	commitIntake(t, root, reviseOtherDialogue, "Revise the other chapter")
	for _, scope := range [][]string{nil, {"scene:07"}} {
		_, next = readNext(t, root, scope...)
		requireRenderDelivery(t, next.Delivery, render.Ref, true)
	}

	commitIntake(t, root, reviseRenderedDialogue, "Revise the recorded dialogue")
	if got := evalAt[string](t, root, previewTime, selectedPerformance+".digest"); got != selected || got == "" {
		t.Fatalf("the script edit changed the selected recording digest from %q to %q", selected, got)
	}
	for _, scope := range [][]string{nil, {"scene:07"}} {
		_, next = readNext(t, root, scope...)
		play := requireRenderDelivery(t, next.Delivery, render.Ref, false, "scene:07")
		page := decodeListeningPage(t, callInNewProcess(t, "", previewTime, play...))
		assertSamples(t, playbackWAV(t, page.Audio).PCM, original.PCM)
	}

	fresh := renderFirstChapter(t, root)
	if fresh.Digest != render.Digest {
		t.Fatalf("re-rendering the script-only edit changed the audio digest from %q to %q", render.Digest, fresh.Digest)
	}
	_, next = readNext(t, root)
	requireRenderDelivery(t, next.Delivery, fresh.Ref, true)
	if !containsExactValue(next.Review, "scene:07") {
		t.Fatalf("fixture needs outstanding listening work for scene:07, got %s", next.Review)
	}

	commitIntake(t, root, retireRenderedScene, "Retire the first chapter")
	result, next := readNext(t, root)
	play := requireRenderDelivery(t, next.Delivery, fresh.Ref, false, "scene:07")
	page := decodeListeningPage(t, callInNewProcess(t, "", previewTime, play...))
	assertSamples(t, playbackWAV(t, page.Audio).PCM, original.PCM)
	if containsExactValue(next.Review, "scene:07") || containsExactValue(next.Editorial, "scene:07") ||
		containsExactValue(next.Approvals, "scene:07") || slices.Contains(next.NextArgs, "scene:07") {
		t.Errorf("retired scene still has work in next: %s", result.body)
	}
}

func statusRenderDelivery(t *testing.T, raw json.RawMessage) json.RawMessage {
	t.Helper()
	var production struct{ Delivery json.RawMessage }
	requireOK(t, json.Unmarshal(decodeNextStatus(t, raw).Production, &production))
	return production.Delivery
}

func Test_CUE_640_StatusTracksSceneRenderRevisionsInTheRequestedView(t *testing.T) {
	for _, test := range []struct {
		name, edit, args string
		changed          []string
	}{
		{"dialogue in project status", reviseRenderedDialogue, "", []string{"scene:07"}},
		{"dialogue in scene status", reviseRenderedDialogue, `ref="scene:07"`, []string{"scene:07"}},
		{"unrelated dialogue in scene status", reviseOtherDialogue, `ref="scene:07"`, nil},
		{"retirement in project status", retireRenderedScene, "", []string{"scene:07"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := nextPriorityProject(t, 2)
			programRenderRef(t, renderProgram(t, root))
			render := renderFirstChapter(t, root)
			status := "project.status(" + test.args + ")"
			code := test.edit + "\nreport(" + status + ")\nreport(project.base.status(" + test.args + "))"
			_, staged := preview(t, root, previewTime, code)
			onlyChange(t, staged)
			requireAuthoringReports(t, staged, 2)
			requireRenderDelivery(t, statusRenderDelivery(t, staged.Reports[0]), render.Ref, len(test.changed) == 0, test.changed...)
			requireRenderDelivery(t, statusRenderDelivery(t, staged.Reports[1]), render.Ref, true)
			committed := evalAt[json.RawMessage](t, root, previewTime, status)
			requireRenderDelivery(t, statusRenderDelivery(t, committed), render.Ref, true)
		})
	}
}

func requireDeliveryFirst(t *testing.T, result commandResult, next nextGuidance, delivery, render string) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(result.body))
	_, err := decoder.Token()
	requireOK(t, err)
	for decoder.More() {
		key, err := decoder.Token()
		requireOK(t, err)
		switch key {
		case "delivery":
			first := next.Delivery
			var alternatives []json.RawMessage
			if json.Unmarshal(first, &alternatives) == nil && len(alternatives) > 0 {
				first = alternatives[0]
			}
			if !containsExactValue(first, delivery) && !containsExactValue(first, render) {
				t.Errorf("the first delivery entry must identify the latest playable output: %s", next.Delivery)
			}
			return
		case "review", "editorial", "approvals", "task", "reason", "actor", "policy", "learn", "open", "next_args", "script", "fill":
			t.Errorf("delivery must precede %s in next output: %s", key, result.body)
			return
		}
		var ignored json.RawMessage
		requireOK(t, decoder.Decode(&ignored))
	}
	t.Errorf("next output did not lead with a delivery: %s", result.body)
}

func Test_CUE_638_NextLimitsAllSupportedRefsAndKeepsRetiredCharges(t *testing.T) {
	root := pricedOrderProject(t)
	listeningCache(t)
	commitIntake(t, root, nextBrief+`
other = project.add_voice("caller", name="Caller", direction="Steady")
remote = project.add_scene("remote", title="Remote bridge", source=project.source("story"))
remote.set_beat("The caller overhears a signal.")
remote.say(other, "The light is out.", id="opening")
`, "Write another scene with its own voice")
	programRecording(t, root, "07", 400, layeredStereo(1400, 2000))
	programRecording(t, root, "remote", 400, layeredStereo(-1700, 1000))
	order, part := nextOutstandingOrder(t, root)
	otherOrder := createOrder(t, root, previewTime, `[r for r in production.compile(project.scene("07")) if r.job == "steps"]`, "An unrelated order")
	commitIntake(t, root, `scene = project.scene("remote")`+"\n"+fileIssueCode("remote-noise", `project.take("chapter-remote").audio`, 20, 60, ""), "File evidence from the remote scene")
	fileIssue(t, root, "pier-noise", `project.take("chapter-07").audio`, 30, 60, "")
	change := nextWaitingChange(t, root, "remote")
	for _, tc := range []struct {
		ref, names string
		exclude    []string
	}{
		{"scene:remote", "remote", []string{"pier-noise", order.ID}},
		{"issue:remote-noise", "remote-noise", []string{"pier-noise", order.ID}},
		{"voice:caller", "caller|remote-noise|scene:remote", []string{"pier-noise", order.ID}},
		{order.ID, regexp.QuoteMeta(order.ID) + "|" + regexp.QuoteMeta(part.reference()), []string{otherOrder.ID, "remote-noise"}},
		{change.ID, regexp.QuoteMeta(change.ID), []string{"pier-noise", order.ID}},
	} {
		t.Run(tc.ref, func(t *testing.T) {
			result, next := readNext(t, root, tc.ref)
			requireNextTask(t, next, tc.names)
			for _, unrelated := range tc.exclude {
				if bytes.Contains(result.body, []byte(unrelated)) {
					t.Errorf("guidance for %s exposed unrelated %s: %s", tc.ref, unrelated, result.body)
				}
			}
		})
	}

	setEditorialPolicy(t, root, "delegated")
	commitIntake(t, root, authoringScene+`.retire("Hold the pier scene")`, "Retire a scene with an unsettled charge")
	result, next := readNext(t, root, "scene:07")
	requireNextTask(t, next, regexp.QuoteMeta(order.ID)+"|"+regexp.QuoteMeta(part.reference()))
	if bytes.Contains(result.body, []byte("pier-noise")) || bytes.Contains(result.body, []byte("remote-noise")) {
		t.Errorf("retired scope should expose its unsettled charge without scene editorial work: %s", result.body)
	}
}

func Test_CUE_639_LargeNextStaysBelow8KBAndRetrievesOmittedWork(t *testing.T) {
	root := nextPriorityProject(t, 1)
	const issueCount = 96
	ids := make([]string, issueCount)
	var script strings.Builder
	script.WriteString(editScene)
	for i := range ids {
		// Filing order, lexical order and passage order would give different
		// results. Every entry is waiting for the same kind of decision.
		ids[i] = fmt.Sprintf("passage-%03d-reference-with-a-long-label", issueCount-i)
		script.WriteString(fileIssueCode(ids[i], `project.take("chapter-07").audio`, issueCount-i+10, issueCount-i+20, ""))
		script.WriteByte('\n')
	}
	commitIntake(t, root, script.String(), "File many independent listening issues")
	if got := evalAt[int](t, root, previewTime, "len(project.issues)"); got != issueCount {
		t.Fatalf("fixture only exposed %d issues, want %d", got, issueCount)
	}
	type filedIssue struct{ ID, Ref, State string }
	filed := evalAt[[]filedIssue](t, root, previewTime, "project.issues")
	for i, issue := range filed {
		if (issue.ID != ids[i] && issue.Ref != "issue:"+ids[i]) || issue.State != "open" {
			t.Fatalf("fixture issue %d = %+v, want %s waiting for a choice in filing order", i, issue, ids[i])
		}
	}
	result, next := readNext(t, root)
	// decodeCommand trims the newline written by the public JSON encoder.
	if size := len(result.body) + 1; size >= 8000 {
		t.Errorf("next response is %d bytes, want fewer than 8000", size)
	}
	requireNextTask(t, next, ids[0])
	var missing []string
	for _, id := range ids {
		if !bytes.Contains(result.body, []byte(id)) {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		t.Fatal("the fixture must exercise truncation")
	}
	var editorial any
	if err := json.Unmarshal(next.Editorial, &editorial); err != nil {
		t.Errorf("next must provide an editorial list of retained issues: %s", next.Editorial)
	} else {
		firstOmitted := ""
		retained := 0
		for _, id := range ids {
			if !issueInNextList(editorial, id) {
				if firstOmitted == "" {
					firstOmitted = id
				}
				continue
			}
			retained++
			if firstOmitted != "" {
				t.Errorf("editorial retained later-filed %s while omitting earlier %s at the same urgency", id, firstOmitted)
			}
		}
		if retained == 0 || retained == issueCount {
			t.Errorf("editorial must retain a proper prefix of %d waiting issues, got %d: %s", issueCount, retained, next.Editorial)
		}
	}
	requireOtherWork(t, next)
	var value any
	requireOK(t, json.Unmarshal(result.body, &value))
	queries, counts := nextOmissions(value)
	if !slices.Contains(counts, len(missing)) {
		t.Errorf("next must count the %d omitted issues, available omitted counts were %v", len(missing), counts)
	}
	if len(queries) == 0 {
		t.Fatal("next must supply an expression to retrieve omitted entries")
	}

	var pages [][]byte
	for attempts := 0; len(queries) != 0 && attempts < issueCount; attempts++ {
		query := queries[0]
		queries = queries[1:]
		page := evalAt[json.RawMessage](t, root, previewTime, query)
		pages = append(pages, page)
		var decoded any
		requireOK(t, json.Unmarshal(page, &decoded))
		followups, _ := nextOmissions(decoded)
		queries = append(queries, followups...)
	}
	allPages := bytes.Join(pages, nil)
	for _, id := range missing {
		if !bytes.Contains(allPages, []byte(id)) {
			t.Errorf("retrieval omitted %s", id)
			break
		}
	}
}

func Test_CUE_639_TruncatedEditorialRetainsWaitingChangesBeforeIssueChoices(t *testing.T) {
	root := nextPriorityProject(t, 1)
	var script strings.Builder
	script.WriteString(editScene)
	issues := make([]string, 96)
	for i := range issues {
		issues[i] = fmt.Sprintf("pier-%03d-with-a-long-editorial-reference", i)
		script.WriteString(fileIssueCode(issues[i], `project.take("chapter-07").audio`, i+10, i+20, ""))
		script.WriteByte('\n')
	}
	commitIntake(t, root, script.String(), "File lower-priority requests for issue choices")
	if count := evalAt[int](t, root, previewTime, "len(project.issues)"); count != len(issues) {
		t.Fatalf("fixture has %d issues, want %d", count, len(issues))
	}
	assertNextIssueFixture(t, root, issues[0], "07", "open")
	assertNextIssueFixture(t, root, issues[len(issues)-1], "07", "open")
	first := nextWaitingChange(t, root, "07")
	second := saveRecordingScript(t, root, "", editScene+`scene.add_envelope(id="needs-another-choice", start_ms=230, end_ms=255, gain_db=-2)`)
	for _, change := range []savedChange{first, second} {
		requireProducerChoice(t, evalAt[savedChange](t, root, previewTime, fmt.Sprintf("project.change(%q)", change.ID)))
	}

	result, next := readNext(t, root)
	requireNextTask(t, next, regexp.QuoteMeta(first.ID)+"|"+regexp.QuoteMeta(second.ID))
	for _, change := range []savedChange{first, second} {
		if !containsExactValue(next.Editorial, change.ID) {
			t.Errorf("truncated editorial must retain the higher-priority waiting change %s: %s", change.ID, next.Editorial)
		}
	}
	omitted := 0
	for _, id := range issues {
		if !bytes.Contains(result.body, []byte(id)) {
			omitted++
		}
	}
	if omitted == 0 || len(result.body)+1 >= 8000 {
		t.Errorf("the bounded response must omit lower-priority issue choices, got %d bytes and %d omissions", len(result.body)+1, omitted)
	}
}

func issueInNextList(value any, id string) bool {
	switch node := value.(type) {
	case []any:
		for _, entry := range node {
			switch row := entry.(type) {
			case string:
				if row == id || row == "issue:"+id {
					return true
				}
			case map[string]any:
				if row["id"] == id || row["ref"] == "issue:"+id || row["issue"] == id || row["issue"] == "issue:"+id {
					return true
				}
			}
			if issueInNextList(entry, id) {
				return true
			}
		}
	case map[string]any:
		for _, child := range node {
			if issueInNextList(child, id) {
				return true
			}
		}
	}
	return false
}

func nextOmissions(value any) (queries []string, counts []int) {
	switch node := value.(type) {
	case []any:
		if len(node) >= 2 && node[0] == "eval" {
			if query, ok := node[1].(string); ok {
				queries = append(queries, query)
			}
			return queries, nil
		}
		for _, child := range node {
			nestedQueries, nestedCounts := nextOmissions(child)
			queries = append(queries, nestedQueries...)
			counts = append(counts, nestedCounts...)
		}
	case map[string]any:
		for key, child := range node {
			if count, ok := child.(float64); ok && strings.Contains(key, "omitted") {
				counts = append(counts, int(count))
			}
			if query, ok := child.(string); ok {
				switch {
				case key == "next" && strings.HasPrefix(query, "page_"):
					queries = append(queries, continuation(query))
				case strings.Contains(key, "expr") || key == "query" || strings.HasPrefix(query, "page("):
					queries = append(queries, query)
				}
			}
			if key != "next_args" {
				nestedQueries, nestedCounts := nextOmissions(child)
				queries = append(queries, nestedQueries...)
				counts = append(counts, nestedCounts...)
			}
		}
	}
	return queries, counts
}

func Test_CUE_641_StatusListsEveryKindOfOpenWork(t *testing.T) {
	t.Run("missing recording and unsettled charge", func(t *testing.T) {
		root := pricedOrderProject(t)
		commitIntake(t, root, nextBrief+"\n"+addProgramScene("empty-chapter", ""), "Write a chapter whose recording is missing")
		order, part := nextOutstandingOrder(t, root)
		status := evalAt[json.RawMessage](t, root, previewTime, "project.status()")
		parts := decodeNextStatus(t, status)
		if !containsExactValue(parts.Production, "scene:empty-chapter") {
			t.Errorf("status production omitted the scene without a recording: %s", parts.Production)
		}
		if !containsExactValue(status, part.reference()) && !containsExactValue(status, order.ID) {
			t.Errorf("status omitted the unsettled part: %s", status)
		}
	})

	t.Run("issue and waiting change", func(t *testing.T) {
		root := nextPriorityProject(t, 2)
		change := nextWaitingChange(t, root, "08")
		fileIssue(t, root, "unresolved-listen", `project.take("chapter-07").audio`, 20, 55, "")
		status := evalAt[json.RawMessage](t, root, previewTime, "project.status()")
		parts := decodeNextStatus(t, status)
		if !bytes.Contains(parts.Editorial, []byte("unresolved-listen")) || !containsExactValue(status, change.ID) {
			t.Errorf("status omitted the issue or the change waiting for authority: %s", status)
		}
	})

	t.Run("flagged edit and remaining ranges", func(t *testing.T) {
		root := nextPriorityProject(t, 2)
		nextFlaggedPlacement(t, root)
		page := listenAt(t, root, previewTime, "scene:08", "--start", "0", "--end", "100")
		attestHeard(t, root, previewTime, page.Audio.ID, "Heard the first 100 ms of the second scene")
		status := evalAt[json.RawMessage](t, root, previewTime, "project.status()")
		parts := decodeNextStatus(t, status)
		if !containsExactValue(status, "flag-anchor") {
			t.Errorf("status omitted the unresolved placement: %s", status)
		}
		if !containsIssueRange(parts.Listening, 100, 400) {
			t.Errorf("status omitted the remaining 100–400 ms: %s", parts.Listening)
		}
	})
}

func nextAudio(t *testing.T, root string, next nextGuidance) (commandResult, []listeningAudio) {
	t.Helper()
	result := runNextStep(t, root, next, nil, "")
	return result, decodeNextAudio(t, next, result)
}

func decodeNextAudio(t *testing.T, next nextGuidance, result commandResult) []listeningAudio {
	t.Helper()
	if slices.Contains(next.NextArgs, "listen") {
		return []listeningAudio{decodeListeningPage(t, result).Audio}
	}
	output := decodePreview(t, result)
	var entries []listeningAudio
	for _, raw := range output.Audio {
		var entry listeningAudio
		requireOK(t, json.Unmarshal(raw, &entry))
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		t.Fatalf("guidance should play the relevant audio: %s", result.body)
	}
	return entries
}

func Test_CUE_642_NextComparesAnIssueRetakeAndKeepsBothSelectable(t *testing.T) {
	root, _ := performanceEditProject(t)
	commitIntake(t, root, nextBrief, "Complete intake")
	fileIssue(t, root, "retake-signal", issueEvidenceAudio, 31, 67, "")
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, "issue:retake-signal", "regenerate", "Compare a new reading with the selected performance"))
	const takeID = "replacement-signal"
	path, _ := recordingWAV(t, t.TempDir(), "replacement.wav", 2, 48*540, -2400)
	replacement := saveRecordingScript(t, root, "", editScene+`scene.add_take("performance", files["retake"].audio, id="replacement-signal", issue="retake-signal")`, "retake="+path)
	receiptOf(t, applyAt(t, root, previewTime, replacement.ID, "Retain the new reading"))
	before := evalAt[json.RawMessage](t, root, previewTime, "project.takes")
	requireIssueText(t, before, "take:keeper", "take:"+takeID)
	_, next := nextInNewProcess(t, root)
	requireNextTask(t, next, "retake-signal")
	if next.Script == "" {
		t.Fatalf("next must include a comparison script for the original and replacement takes: %+v", next)
	}
	audio := guidanceAudioInNewProcess(t, root, next)
	original, changed := false, false
	for _, entry := range audio {
		wav := listenInStereo(t, root, entry)
		if len(entry.Segments) == 0 {
			for _, sample := range wav.PCM {
				original = original || sample > 100
				changed = changed || sample < -100
			}
		} else {
			for _, segment := range entry.Segments {
				if segment.Label == "" {
					t.Errorf("comparison should identify each take: %+v", segment)
				}
				if segment.Source.StartMS > 31 || segment.Source.EndMS < 67 {
					t.Errorf("comparison does not cover the reported passage: %+v", segment)
				}
				for _, sample := range wav.PCM[segment.Reel.StartFrame*2 : segment.Reel.EndFrame*2] {
					original = original || sample > 100
					changed = changed || sample < -100
				}
			}
		}
	}
	if !original || !changed {
		t.Errorf("comparison must play both the positive original signal and the negative synthetic replacement")
	}
	selected := evalAt[struct{ Ref string }](t, root, previewTime, selectedPerformance)
	if selected.Ref != "take:keeper" {
		t.Errorf("comparison implicitly selected %s", selected.Ref)
	}

	// Once the original is heard, only the replacement still needs listening.
	const issueRef = "issue:retake-signal"
	prior := decodeListeningPage(t, callInNewProcess(t, root, previewTime, "listen", "take:keeper", "--start", "31", "--end", "67"))
	hearInNewProcess(t, root, prior.Audio)
	_, next = nextInNewProcess(t, root, issueRef)
	remaining := guidanceAudioInNewProcess(t, root, next)
	var heardReplacement bool
	for _, entry := range remaining {
		wav := listenInStereo(t, root, entry)
		if slices.ContainsFunc(wav.PCM, func(sample int16) bool { return sample > 100 }) {
			t.Error("after hearing the original, the suggested audio must exclude its positive signal")
		}
		heardReplacement = heardReplacement || slices.ContainsFunc(wav.PCM, func(sample int16) bool { return sample < -100 })
		hearInNewProcess(t, root, entry)
	}
	if !heardReplacement {
		t.Fatal("after hearing the original, the suggested audio must include the replacement")
	}
	result, next := nextInNewProcess(t, root, issueRef)
	if !strings.Contains(next.Script, ".select_take(") || !regexp.MustCompile(`\bissue\s*=`).MatchString(next.Script) {
		t.Fatalf("after hearing both takes, next must lead to selection for the issue: %s", result.body)
	}
	requireNextTask(t, next, "keeper")
	requireNextTask(t, next, takeID)
	applyGuidanceInNewProcess(t, root, next, func(name string) string {
		if name == "reason" {
			return "Choose the replacement after hearing both readings"
		}
		return takeID
	})
	if selected = evalAt[struct{ Ref string }](t, root, previewTime, selectedPerformance); selected.Ref != "take:"+takeID {
		t.Errorf("selection did not switch to %s: %+v", takeID, selected)
	}
	retained := evalAt[json.RawMessage](t, root, previewTime, "project.takes")
	requireIssueText(t, retained, "take:keeper", "take:"+takeID)

	commitIntake(t, root, editScene+`scene.select_take("performance", project.take("keeper"), issue="retake-signal")`, "Select the original reading again after the comparison")
	if selected = evalAt[struct{ Ref string }](t, root, previewTime, selectedPerformance); selected.Ref != "take:keeper" {
		t.Errorf("selection did not switch back to the original: %+v", selected)
	}
	retained = evalAt[json.RawMessage](t, root, previewTime, "project.takes")
	requireIssueText(t, retained, "take:keeper", "take:"+takeID)
}

func nextCheckHasRange(result commandResult) bool {
	return containsDeliveryRecord(result.body, func(entry map[string]any) bool {
		start, haveStart := entry["start_ms"].(float64)
		end, haveEnd := entry["end_ms"].(float64)
		return haveStart && haveEnd && start > 0 && start <= 111 && end >= 153 && end < 400
	})
}

func Test_CUE_643_NextRemembersTheAffectedCheckUntilHeardOrUndone(t *testing.T) {
	for _, resolution := range []string{"heard", "undone"} {
		t.Run(resolution, func(t *testing.T) {
			root := nextPriorityProject(t, 2)
			attestNextScene(t, root, "scene:07")
			attestNextScene(t, root, "scene:08")
			before := scriptEditWAV(t, root, placementMix)
			when := previewTime.Add(time.Second)
			change := applyNextFixture(t, root, nextEdit, when)
			after := scriptEditWAV(t, root, placementMix)
			if slices.Equal(before.PCM, after.PCM) {
				t.Fatal("the applied fixture must change the committed scene samples")
			}
			// Reopen the project after applying. Merely running the suggested
			// listen action or hearing half the range cannot clear the check.
			result := callInNewProcess(t, root, when, "next")
			next := successJSON[nextGuidance](t, result)
			requireNextTask(t, next, "check|listen|review")
			if !nextCheckHasRange(result) {
				t.Errorf("next must identify a bounded listening range covering 111–153 ms: %s", result.body)
			}
			_, audio := nextAudio(t, root, next)
			if len(audio) != 1 {
				t.Fatalf("the suggested check should play the changed scene passage: %+v", audio)
			}
			listenInStereo(t, root, audio[0])
			again, _ := nextAt(t, root, when)
			if !nextCheckHasRange(again) {
				t.Errorf("playing without attesting cleared the check: %s", again.body)
			}

			half := listenAt(t, root, when, "scene:07", "--start", "111", "--end", "133")
			attestHeard(t, root, when, half.Audio.ID, "Heard the first part of the edit")
			again, _ = nextAt(t, root, when)
			if !containsDeliveryRecord(again.body, func(entry map[string]any) bool {
				start, okStart := entry["start_ms"].(float64)
				end, okEnd := entry["end_ms"].(float64)
				return okStart && okEnd && start <= 133 && end >= 153 && end < 400
			}) {
				t.Errorf("partially hearing the change cleared the rest of its check: %s", again.body)
			}

			if resolution == "heard" {
				attestHeard(t, root, when, audio[0].ID, "Heard the complete change")
			} else {
				applyNextFixture(t, root, nextUndo, when.Add(time.Second))
				assertSamples(t, scriptEditWAV(t, root, placementMix).PCM, before.PCM)
			}
			resolved, guidance := nextAt(t, root, when.Add(2*time.Second))
			action := guidance.Task + " " + guidance.Reason + " " + strings.Join(guidance.NextArgs, " ")
			checkTask := regexp.MustCompile(`(?i)check|listen|review`).MatchString(guidance.Task)
			if checkTask && (nextCheckHasRange(resolved) || strings.Contains(action, change.ID)) {
				t.Errorf("the %s check still asks about the previously applied change: %s", resolution, resolved.body)
			}
		})
	}
}
