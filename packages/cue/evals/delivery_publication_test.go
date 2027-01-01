package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func approveDeliveryScenes(t *testing.T, root string, scenes ...string) {
	t.Helper()
	inputs := []string{decisionVoice}
	var targets []string
	for _, scene := range scenes {
		take := evalAt[struct{ Ref string }](t, root, previewTime, fmt.Sprintf(`project.scene(%q).take("performance")`, scene))
		inputs = append(inputs, "script:"+scene, take.Ref)
		targets = append(targets, "scene:"+scene)
	}
	approveDecisionTargets(t, root, inputs...)
	approveDecisionTargets(t, root, targets...)
}

func publishCode(render string) string {
	return "project.publish(" + renderExpression(render) + ")"
}

type deliveryListItem struct{ Ref string }

func retainedDeliveries(t *testing.T, root string) []deliveryListItem {
	t.Helper()
	return evalAt[[]deliveryListItem](t, root, previewTime, "project.deliveries")
}

func applyPublication(t *testing.T, root, render string) string {
	t.Helper()
	_, staged := preview(t, root, previewTime, publishCode(render)+"\nreport(project.deliveries)")
	if len(staged.Reports) != 1 {
		t.Fatalf("expected one report of the staged delivery collection, got %v", staged.Reports)
	}
	var working []deliveryListItem
	requireOK(t, json.Unmarshal(staged.Reports[0], &working))
	base := retainedDeliveries(t, root)
	if len(working) != len(base)+1 {
		t.Fatalf("publication should stage one delivery, got %v over %v", working, base)
	}
	var newRef string
	for _, item := range working {
		if !slices.Contains(base, item) {
			newRef = item.Ref
		}
	}
	if id, ok := strings.CutPrefix(newRef, "delivery:"); !ok || id == "" {
		t.Fatalf("staged delivery needs a reference, got %v", working)
	}
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, staged).ID, "Publish the stored render"))
	after := evalValue[[]deliveryListItem](t, callInNewProcess(t, root, previewTime, "eval", "project.deliveries"))
	if len(after) != len(working) || !slices.Contains(after, deliveryListItem{newRef}) {
		t.Errorf("the staged delivery did not survive apply and restart: %v, want %v", after, working)
	}
	return newRef
}

func deliveryObject(ref string) string {
	return fmt.Sprintf("[d for d in project.deliveries if d.ref == %q][0]", ref)
}

func deliveryReport(ref string) string {
	return "project.delivery_report(" + deliveryObject(ref) + ")"
}

func requirePublicationRejection(t *testing.T, result commandResult, names ...string) {
	t.Helper()
	failure := scriptFailure(t, result, "")
	if failure.Code == "USAGE" || strings.Contains(failure.Message, `has no attribute "publish"`) {
		t.Fatalf("publishing was not evaluated: %s", result.body)
	}
	for _, name := range names {
		if !strings.Contains(string(result.body), name) {
			t.Errorf("publish refusal failed to name %q: %s", name, result.body)
		}
	}
	assertResultOmits(t, result.body, []string{"changes"})
}

func Test_CUE_561_PublicationRequiresCurrentIntactStoredRender(t *testing.T) {
	root := recordedProgram(t, 1)
	approveDeliveryScenes(t, root, "07")
	commitIntake(t, root, programScript+`program.set_delivery(gain_db=-6, peak=-3)`, "Give the program explicit delivery settings")

	requirePublicationRejection(t, runRecordingScript(t, root, "", "project.publish("+programMaster+")"))
	old := programRenderRef(t, renderProgram(t, root))
	commitIntake(t, root, `project.add_source("another", "This does not affect the audio.")`, "Advance the revision with identical audio")
	requirePublicationRejection(t, runRecordingScript(t, root, "", publishCode(old)))
	output := renderProgram(t, root)
	current := programRenderRef(t, output)
	digest := readDeliverySummary(t, output).Digest
	var files []string
	for path, entry := range snapshotTree(t, root) {
		if entry.mode.IsRegular() && bytesDigest([]byte(entry.data)) == digest {
			requireOK(t, os.Chmod(path, 0o600))
			files = append(files, path)
		}
	}
	if len(files) == 0 {
		t.Fatalf("no retained file matches the render digest %s", digest)
	}
	damageDeliveryOriginals(t, files, false)
	requirePublicationRejection(t, runRecordingScript(t, root, "", publishCode(current)))
	if got := retainedDeliveries(t, root); len(got) != 0 {
		t.Errorf("an unsaved, historical or damaged render created a delivery: %v", got)
	}
}

func Test_CUE_561_EachPublicationBlockerIsSufficient(t *testing.T) {
	t.Run("open issue with current approval", func(t *testing.T) {
		root := recordedProgram(t, 1)
		approveDeliveryScenes(t, root, "07")
		fileIssue(t, root, "opening-hiss", `project.take("chapter-07").audio`, 20, 45, "")
		requireApprovalState(t, root, "scene:07", "approved")
		issue := evalAt[struct{ Scene, State string }](t, root, previewTime, issueExpr("opening-hiss"))
		if (issue.Scene != "07" && issue.Scene != "scene:07") || issue.State != "open" {
			t.Fatalf("fixture must have an open issue on the approved scene, got %+v", issue)
		}

		render := programRenderRef(t, renderProgram(t, root))
		requirePublicationRejection(t, runRecordingScript(t, root, "", publishCode(render)), "opening-hiss")
		if got := retainedDeliveries(t, root); len(got) != 0 {
			t.Errorf("publication with only an open issue changed the collection: %v", got)
		}
	})
	t.Run("missing current approval without issues", func(t *testing.T) {
		root := recordedProgram(t, 1)
		approveDecisionTargets(t, root, decisionVoice, "script:07", "take:chapter-07")
		for _, approval := range evalAt[[]struct{ Target, State, Status string }](t, root, previewTime, approvalsExpr) {
			if approval.Target == "scene:07" && (approval.State == "approved" || approval.Status == "approved") {
				t.Fatalf("fixture must have no current approval on scene:07, got %+v", approval)
			}
		}
		if issues := evalAt[[]json.RawMessage](t, root, previewTime, "project.issues"); len(issues) != 0 {
			t.Fatalf("fixture must have no issues, got %s", issues)
		}

		render := programRenderRef(t, renderProgram(t, root))
		requirePublicationRejection(t, runRecordingScript(t, root, "", publishCode(render)), "07")
		if got := retainedDeliveries(t, root); len(got) != 0 {
			t.Errorf("publication with only a missing scene approval changed the collection: %v", got)
		}
	})
}

func Test_CUE_561_PublicationListsEveryBlockerAndReusesEqualSettings(t *testing.T) {
	root := recordedProgram(t, 3)
	approveDeliveryScenes(t, root, "07", "09")
	fileIssue(t, root, "opening-hiss", `project.take("chapter-07").audio`, 20, 45, "")
	commitIntake(t, root, `project.scene("09").line("opening").set_text("The crossing is clear.")`, "Make the third chapter's approval stale")
	commitIntake(t, root, programScript+`program.set_delivery(gain_db=-6, peak=-3)`, "Set the producer's first ceiling")
	blocked := programRenderRef(t, renderProgram(t, root))
	requirePublicationRejection(t, runRecordingScript(t, root, "", publishCode(blocked)), "opening-hiss", "08", "09")
	if got := retainedDeliveries(t, root); len(got) != 0 {
		t.Fatalf("the refused publication changed the collection: %v", got)
	}

	chooseIssue(t, root, "opening-hiss", "accept", "Keep the performance as heard")
	commitIntake(t, root, verifyIssueCode("opening-hiss", "pass", 20, 45, "Confirmed the accepted range"), "Resolve the issue without marking the remaining passages heard")
	approveDeliveryScenes(t, root, "08", "09")
	firstResult := renderProgram(t, root)
	firstRender := programRenderRef(t, firstResult)
	firstDigest := readDeliverySummary(t, firstResult).Digest
	first := applyPublication(t, root, firstRender)
	_, repeated := preview(t, root, previewTime, publishCode(firstRender))
	if len(repeated.Changes) != 0 {
		t.Errorf("repeating publication of the same render staged %v", repeated.Changes)
	}

	commitIntake(t, root, programScript+`program.set_delivery(gain_db=-6, peak=-12)`, "Set a second ceiling above this quiet master")
	secondResult := renderProgram(t, root)
	secondRender := programRenderRef(t, secondResult)
	secondDigest := readDeliverySummary(t, secondResult).Digest
	if firstDigest != secondDigest {
		t.Fatalf("changing a ceiling above the signal peak should leave both renders byte-identical, got %s and %s", firstDigest, secondDigest)
	}
	second := applyPublication(t, root, secondRender)
	if first == second {
		t.Errorf("distinct peak ceilings with the same bytes reused delivery %s", first)
	}
	for _, info := range []struct {
		ref  string
		peak float64
	}{{first, -3}, {second, -12}} {
		expr := deliveryObject(info.ref)
		metadata := evalAt[json.RawMessage](t, root, previewTime, fmt.Sprintf(
			`[getattr(%s, "digest", None), getattr(%s, "settings", None), %s]`, expr, expr, deliveryReport(info.ref)))
		if !containsExactValue(metadata, firstDigest) {
			t.Errorf("delivery %s did not record the exact render digest %s: %s", info.ref, firstDigest, metadata)
		}
		if !containsDeliveryRecord(metadata, func(record map[string]any) bool {
			var gain, ceiling bool
			for field, value := range record {
				number, ok := value.(float64)
				gain = gain || ok && strings.Contains(field, "gain") && math.Abs(number-(-6)) < 1e-6
				ceiling = ceiling || ok && (strings.Contains(field, "peak") || strings.Contains(field, "ceiling")) && math.Abs(number-info.peak) < 1e-6
			}
			return gain && ceiling
		}) {
			t.Errorf("delivery %s did not retain -6 dB of gain and its %g dB ceiling: %s", info.ref, info.peak, metadata)
		}
	}
}

func Test_CUE_562_DeliveryDecisionIsExactAndIndependentOfTheSceneDecisions(t *testing.T) {
	root := recordedProgram(t, 1)
	approveDeliveryScenes(t, root, "07")
	firstRender := programRenderRef(t, renderProgram(t, root))
	first := applyPublication(t, root, firstRender)
	before := evalAt[[]editorialEvent](t, root, previewTime, decisionsExpr)
	for _, decision := range before {
		if decision.Target == first {
			t.Fatalf("the scene, script, voice and take approvals must not decide the delivery: %+v", decision)
		}
	}
	review := playbackWAV(t, listenAt(t, root, previewTime, firstRender, "--stereo").Audio)
	playedDelivery := playbackWAV(t, listenAt(t, root, previewTime, first, "--stereo").Audio)
	assertSamples(t, playedDelivery.PCM, review.PCM)
	identity := currentDeliveryIdentity(t, root)
	path := filepath.Join(t.TempDir(), "delivery.wav")
	assertSamples(t, exportedWAV(t, exportResult(t, root, first, path), path, identity).PCM, review.PCM)

	const reason = "The producer accepts this exact master"
	approvalTime := previewTime.Add(time.Second)
	approved := recordProducerDeliveryDecision(t, root, approvalTime, first, "approve", reason)
	otherDecisions := slices.DeleteFunc(evalAt[[]editorialEvent](t, root, approvalTime, decisionsExpr), func(event editorialEvent) bool { return event.Target == first })
	if !reflect.DeepEqual(otherDecisions, before) {
		t.Errorf("approving the delivery changed decisions on other targets: before %+v, after %+v", before, otherDecisions)
	}

	commitIntake(t, root, programScript+`program.set_delivery(gain_db=-6)`, "Make a later program with audibly different samples")
	secondRender := programRenderRef(t, renderProgram(t, root))
	second := applyPublication(t, root, secondRender)
	if second == first {
		t.Fatalf("a changed program reused the accepted delivery %s", first)
	}
	secondPlayback := playbackWAV(t, listenAt(t, root, previewTime, second, "--stereo").Audio)
	assertMixFrame(t, secondPlayback, 100, 1000*math.Pow(10, -6.0/20), 600*math.Pow(10, -6.0/20))
	assertSamples(t, playbackWAV(t, listenAt(t, root, previewTime, first, "--stereo").Audio).PCM, review.PCM)
	for _, decision := range evalAt[[]editorialEvent](t, root, previewTime, decisionsExpr) {
		if decision.Target == second {
			t.Errorf("the new delivery inherited a decision before the producer made one: %+v", decision)
		}
	}
	revisionTime := previewTime.Add(2 * time.Second)
	const reviseReason = "The producer requests a stronger level on the later master"
	revised := recordProducerDeliveryDecision(t, root, revisionTime, second, "revise", reviseReason)
	if eventVersion(revised) == eventVersion(approved) {
		t.Error("the decisions on different program audio must name different reviewed versions")
	}
	requireApprovalState(t, root, first, "approved")
}

func recordProducerDeliveryDecision(t *testing.T, root string, now time.Time, ref, verdict, reason string) editorialEvent {
	t.Helper()
	result := attestDecision(t, root, now, ref, verdict, reason)
	successJSON[json.RawMessage](t, result)
	for _, event := range evalValue[[]editorialEvent](t, callInNewProcess(t, root, now, "eval", decisionsExpr)) {
		if event.Target == ref && event.Reason == reason {
			requireEvent(t, event, now, ref, verdict, "producer", reason)
			if !containsExactValue(result.body, eventVersion(event)) {
				t.Errorf("attest did not return the version stored for the decision: %s", result.body)
			}
			return event
		}
	}
	t.Fatalf("the decision on %s was absent after restarting", ref)
	return editorialEvent{}
}

func Test_CUE_563_DeliveryReportConnectsScenesToTheirEvidenceAndIsReadOnly(t *testing.T) {
	root := recordedProgram(t, 2)
	approveDeliveryScenes(t, root, "07", "08")
	render := programRenderRef(t, renderProgram(t, root))
	delivery := applyPublication(t, root, render)
	heard := listenAt(t, root, previewTime, render, "--scene", "07", "--start", "0", "--end", "90")
	attestHeard(t, root, previewTime, heard.Audio.ID, "Heard the first ninety milliseconds of the opening chapter")
	listenAt(t, root, previewTime, render, "--scene", "07", "--start", "90", "--end", "400")
	fileIssue(t, root, "opening-noise", `project.take("chapter-07").audio`, 110, 160, "")
	firstDigest := evalAt[string](t, root, previewTime, `project.take("chapter-07").digest`)
	secondDigest := evalAt[string](t, root, previewTime, `project.take("chapter-08").digest`)
	project := snapshotTree(t, root)
	query := deliveryReport(delivery)

	first := callScript(t, root, "", previewTime, "", "eval", query)
	report := evalValue[json.RawMessage](t, first)
	for _, want := range []struct {
		scene, take, digest      string
		unheardStart, unheardEnd int
	}{
		{"07", "take:chapter-07", firstDigest, 90, 400},
		{"08", "take:chapter-08", secondDigest, 0, 400},
	} {
		if !containsDeliveryRecord(report, func(record map[string]any) bool {
			return identifiesDeliveryScene(record, want.scene) &&
				containsValue(record, want.take) && containsValue(record, want.digest)
		}) {
			t.Errorf("report does not tie scene %s to its exact take %s and digest %s: %s", want.scene, want.take, want.digest, report)
		}
		if !hasDeliveryFinding(report, []string{"scene:" + want.scene}, "approv") {
			t.Errorf("report does not identify approval information for scene %s: %s", want.scene, report)
		}
		if !reportIncludesUnheardRange(report, want.scene, want.unheardStart, want.unheardEnd) {
			t.Errorf("report does not list the unheard range [%d, %d) of scene %s: %s", want.unheardStart, want.unheardEnd, want.scene, report)
		}
	}
	issueTargets := []string{"opening-noise", "issue:opening-noise"}
	if !hasDeliveryFindingForScene(report, "07", issueTargets, "open") {
		t.Errorf("report does not associate the open issue opening-noise with scene 07: %s", report)
	}
	if hasDeliveryFindingForScene(report, "08", issueTargets, "open") {
		t.Errorf("report associates the open issue opening-noise with scene 08: %s", report)
	}

	restarted := callInNewProcess(t, root, previewTime.Add(time.Minute), "eval", query)
	assertSameResult(t, first, restarted)
	assertTree(t, root, project)
}

func reportIncludesUnheardRange(report json.RawMessage, scene string, start, end int) bool {
	return containsDeliveryRecord(report, func(record map[string]any) bool {
		if !identifiesDeliveryScene(record, scene) {
			return false
		}
		for label, value := range record {
			label = strings.ToLower(label)
			if strings.Contains(label, "unheard") || strings.Contains(label, "not_heard") || strings.Contains(label, "coverage") || strings.Contains(label, "listening") {
				data, err := json.Marshal(value)
				if err == nil && containsDeliveryRecord(data, func(r map[string]any) bool {
					return matchesDeliveryRange(r, start, end) ||
						scene == "08" && matchesDeliveryRange(r, start+400, end+400)
				}) {
					return true
				}
			}
		}
		return false
	})
}

func matchesDeliveryRange(record map[string]any, start, end int) bool {
	return record["start_ms"] == float64(start) && record["end_ms"] == float64(end) ||
		record["start_frame"] == float64(start*48) && record["end_frame"] == float64(end*48)
}

// Findings may be grouped under a category or carry one on each entry. In
// either case the category and the reported target must belong to one record.
func hasDeliveryFinding(report json.RawMessage, targets []string, words ...string) bool {
	return hasDeliveryFindingForScene(report, "", targets, words...)
}

// An issue can be listed in a scene's record or carry its scene on a finding.
func hasDeliveryFindingForScene(report json.RawMessage, scene string, targets []string, words ...string) bool {
	var parsed any
	if json.Unmarshal(report, &parsed) != nil {
		return false
	}
	matches := func(category string) bool {
		category = strings.ToLower(category)
		for _, word := range words {
			if !strings.Contains(category, word) {
				return false
			}
		}
		return true
	}
	isTarget := func(text string) bool { return slices.Contains(targets, text) }
	var walk func(any, string, bool) bool
	walk = func(value any, category string, sceneMatched bool) bool {
		switch entry := value.(type) {
		case string:
			return sceneMatched && isTarget(entry) && matches(category)
		case []any:
			for _, child := range entry {
				if walk(child, category, sceneMatched) {
					return true
				}
			}
		case map[string]any:
			sceneMatched = sceneMatched || identifiesDeliveryScene(entry, scene)
			var direct []string
			var target bool
			for label, child := range entry {
				if text, ok := child.(string); ok {
					direct = append(direct, label)
					if isTarget(text) {
						target = true
					} else {
						direct = append(direct, text)
					}
				}
				if related, ok := child.([]any); ok && len(related) != 0 {
					direct = append(direct, label)
				}
				if walk(child, category+" "+label, sceneMatched || label == "scene:"+scene) {
					return true
				}
				if sceneMatched && isTarget(label) && matches(category) {
					return true
				}
			}
			return sceneMatched && target && matches(category+" "+strings.Join(direct, " "))
		}
		return false
	}
	return walk(parsed, "", scene == "")
}

func Test_CUE_564_DeliveryReportDistinguishesDamageRemovalSelectionAndApproval(t *testing.T) {
	root := recordedProgram(t, 4)
	takeForDelivery(t, root, "09", "replacement", 410, 3700)
	approveDeliveryScenes(t, root, "07", "08", "09", "10")
	delivery := applyPublication(t, root, programRenderRef(t, renderProgram(t, root)))
	query := deliveryReport(delivery)
	intact := evalAt[json.RawMessage](t, root, previewTime, query)
	if hasDeliveryFinding(intact, []string{delivery}, "approved") {
		t.Errorf("an intact published file with no producer decision was described as approved: %s", intact)
	}

	commitIntake(t, root, `project.scene("08").retire("Set the chapter aside")`, "Remove an approved chapter from the active program")
	selectPassageTake(t, root, "09", "replacement")
	commitIntake(t, root, `project.scene("10").line("opening").set_text("No signal tonight.")`, "Invalidate a script approval while keeping the same take")
	requireApprovalState(t, root, "script:10", "stale")
	source := layeredSignal(t, "damaged-source", 400, layeredStereo(1000, 600))
	data, err := os.ReadFile(source)
	requireOK(t, err)
	retained := findRetainedAudio(t, root, data)
	for _, path := range retained {
		requireOK(t, os.Chmod(path, 0o600))
	}
	damageDeliveryOriginals(t, retained, false)

	changed := evalAt[json.RawMessage](t, root, previewTime, query)
	for _, want := range []struct {
		name    string
		targets []string
		codes   [][]string
	}{
		{"damaged file", []string{"scene:07", "take:chapter-07"}, [][]string{{"damag"}, {"corrupt"}, {"stale_audio_source"}, {"digest", "mismatch"}}},
		{"missing scene", []string{"scene:08", "08"}, [][]string{{"missing"}, {"retir"}, {"removed"}}},
		{"old selection", []string{"scene:09", "take:chapter-09", "take:replacement"}, [][]string{{"selection"}, {"take", "replaced"}, {"take", "changed"}}},
		{"stale approval", []string{"scene:10", "script:10"}, [][]string{{"stale", "approv"}, {"outdated", "approv"}}},
	} {
		if !slices.ContainsFunc(want.codes, func(words []string) bool {
			return hasDeliveryFinding(changed, want.targets, words...)
		}) {
			t.Errorf("report does not distinguish %s at %v: %s", want.name, want.targets, changed)
		}
	}
	if hasDeliveryFinding(changed, []string{delivery}, "approved") {
		t.Errorf("report inferred delivery approval from the retained audio: %s", changed)
	}
}
