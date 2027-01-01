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
	older := programRenderRef(t, renderProgram(t, root))
	commitIntake(t, root, nextEdit, "Mix a quieter passage for delivery")
	approveDeliveryScenes(t, root, "07")
	renderResult := renderProgram(t, root)
	render := programRenderRef(t, renderResult)
	if older == render {
		t.Fatalf("fixture needs distinct retained renders, got %s", render)
	}
	delivery := applyPublication(t, root, render)
	fileIssue(t, root, "delivery-check", `project.take("chapter-07").audio`, 25, 65, "")
	result, next := readNext(t, root)
	if !containsExactValue(next.Delivery, delivery) && !containsExactValue(next.Delivery, render) {
		t.Errorf("next must lead with the latest playable delivery or render even with an open issue: %s", result.body)
	}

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
		ids[i] = fmt.Sprintf("passage-%03d-reference-with-a-long-label", i)
		script.WriteString(fileIssueCode(ids[i], `project.take("chapter-07").audio`, i+10, i+20, ""))
		script.WriteByte('\n')
	}
	commitIntake(t, root, script.String(), "File many independent listening issues")
	if got := evalAt[int](t, root, previewTime, "len(project.issues)"); got != issueCount {
		t.Fatalf("fixture only exposed %d issues, want %d", got, issueCount)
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
	if slices.Contains(next.NextArgs, "listen") {
		return result, []listeningAudio{decodeListeningPage(t, result).Audio}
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
	return result, entries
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
	_, next := readNext(t, root)
	requireNextTask(t, next, "retake-signal")
	if next.Script == "" {
		t.Fatalf("next must include a comparison script for the original and replacement takes: %+v", next)
	}
	_, audio := nextAudio(t, root, next)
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

	for _, take := range []string{takeID, "keeper"} {
		code := editScene + fmt.Sprintf(`scene.select_take("performance", project.take(%q), issue="retake-signal")`, take)
		commitIntake(t, root, code, "Choose a reading after the comparison")
		selected = evalAt[struct{ Ref string }](t, root, previewTime, selectedPerformance)
		if selected.Ref != "take:"+take {
			t.Errorf("selection did not switch to %s: %+v", take, selected)
		}
		retained := evalAt[json.RawMessage](t, root, previewTime, "project.takes")
		requireIssueText(t, retained, "take:keeper", "take:"+takeID)
	}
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
