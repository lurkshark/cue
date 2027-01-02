package evals_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type resultPage struct {
	Items   []json.RawMessage
	Rows    []json.RawMessage
	Fields  []string
	Total   int
	Omitted int
	Next    string
}

func continuation(id string) string {
	return "page(" + strconv.Quote(id) + ")"
}

func Test_CUE_400_EvalPagesKeepSnapshotAndRejectForeignOrExpiredIDs(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	initProject(t, root)
	initProject(t, other)
	initial := applyAt(t, root, previewTime, previewTitle(t, root, previewTime, "Snapshot title").ID, "Set the initial title")
	receiptOf(t, initial)
	const expression = `[{"position": i, "title": project.title, "text": "καλημέρα" * 10} for i in range(45)]`
	all := evalAt[[]json.RawMessage](t, root, previewTime, expression)
	if len(all) != 45 {
		t.Fatalf("unbounded query should produce 45 values, got %d", len(all))
	}
	const limit = 1700
	const config = `{"result_bytes":1700}`
	firstResult := callScript(t, root, "", previewTime, config, "eval", expression)
	first := evalValue[resultPage](t, firstResult)
	if firstResult.projectIdentity != initial.projectIdentity || first.Next == "" || first.Omitted == 0 {
		t.Fatalf("oversized list must return a partial result and continuation for the snapshot: %s", firstResult.body)
	}
	applied := applyAt(t, root, previewTime, previewTitle(t, root, previewTime, "Later title").ID, "Advance the current revision")
	receiptOf(t, applied)
	if applied.Revision == initial.Revision {
		t.Fatalf("fixture failed to advance the content revision: %s", applied.body)
	}

	t.Run("same snapshot", func(t *testing.T) {
		result, page := firstResult, first
		for offset := 0; ; {
			if result.projectIdentity != initial.projectIdentity || len(result.body)+1 > limit {
				t.Fatalf("page must use the original project revision and fit the result limit: %s", result.body)
			}
			end := offset + len(page.Items)
			if end <= offset || end > len(all) || page.Total != len(all) ||
				page.Omitted != len(all)-end || (page.Next == "") != (end == len(all)) {
				t.Fatalf("page at offset %d did not account for the result: %s", offset, result.body)
			}
			for index, item := range page.Items {
				assertEqualJSON(t, item, all[offset+index])
			}
			if page.Next == "" {
				break
			}
			offset = end
			result = callScript(t, root, "", previewTime, config, "eval", continuation(page.Next))
			page = evalValue[resultPage](t, result)
		}
	})
	t.Run("new process", func(t *testing.T) {
		result := callInNewProcess(t, root, previewTime, "eval", continuation(first.Next))
		page := evalValue[resultPage](t, result)
		if result.projectIdentity != initial.projectIdentity || len(page.Items) == 0 ||
			len(first.Items)+len(page.Items) > len(all) {
			t.Fatalf("a new CLI process must retrieve the original snapshot's next page: %s", result.body)
		}
		assertEqualJSON(t, page.Items[0], all[len(first.Items)])
	})
	for _, check := range []struct {
		name string
		root string
		at   time.Time
	}{
		{"foreign project", other, previewTime},
		{"expired", root, previewTime.Add(15 * time.Minute)},
	} {
		t.Run(check.name, func(t *testing.T) {
			result := callScript(t, check.root, "", check.at, config, "eval", continuation(first.Next))
			failure := scriptFailure(t, result, "")
			hint := strings.ToLower(failure.Hint)
			if !(strings.Contains(hint, "query") && (strings.Contains(hint, "again") ||
				strings.Contains(hint, "rerun") || strings.Contains(hint, "re-run"))) {
				t.Errorf("unavailable pages must tell the caller to run the query again: %s", result.body)
			}
		})
	}
}

func Test_CUE_400_ReportPagesPreserveTableColumnsAndRows(t *testing.T) {
	root := t.TempDir()
	initial := initProject(t, root)
	labels := make([]string, 36)
	for index := range labels {
		labels[index] = fmt.Sprintf("Choice %02d for the alternate production title", index)
	}
	saveLabeledTitles(t, root, labels)
	const config = `{"result_bytes":1200}`
	result := callScript(t, root, "", previewTime, config, "run", "-e", `report(project.changes, fields=["label", "state"])`)
	output := decodePreview(t, result)
	if len(output.Reports) != 1 || len(output.Changes) != 0 {
		t.Fatalf("query must return one report without creating a change: %s", result.body)
	}
	var page resultPage
	requireOK(t, json.Unmarshal(output.Reports[0], &page))
	if page.Next == "" || page.Omitted == 0 {
		t.Fatalf("oversized table did not include a continuation: %s", result.body)
	}
	for offset := 0; ; {
		end := offset + len(page.Rows)
		if result.projectIdentity != initial || len(result.body)+1 > 1200 ||
			!slices.Equal(page.Fields, []string{"label", "state"}) ||
			end <= offset || end > len(labels) || page.Total != len(labels) ||
			page.Omitted != len(labels)-end || (page.Next == "") != (end == len(labels)) {
			t.Fatalf("table page at offset %d changed its envelope, columns, or row accounting: %s", offset, result.body)
		}
		for index, row := range page.Rows {
			want, err := json.Marshal([]string{labels[offset+index], "pending"})
			requireOK(t, err)
			assertEqualJSON(t, row, want)
		}
		if page.Next == "" {
			break
		}
		offset = end
		result = callScript(t, root, "", previewTime, config, "eval", continuation(page.Next))
		page = evalValue[resultPage](t, result)
	}
}

func saveLabeledTitles(t *testing.T, root string, labels []string) []savedChange {
	t.Helper()
	var code strings.Builder
	for _, label := range labels {
		fmt.Fprintf(&code, "%s\nproject.candidate(%s)\n", titleEdit("Title for "+label), strconv.Quote(label))
	}
	_, output := preview(t, root, previewTime, code.String())
	if len(output.Changes) != len(labels) {
		t.Fatalf("expected %d saved candidates, got %d", len(labels), len(output.Changes))
	}
	return output.Changes
}

func Test_CUE_401_EvalAndReportEncodeIdentitiesSummariesAndSelectedFields(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	staged := previewTitle(t, root, previewTime, "A title applied to the project")
	applied := applyAt(t, root, previewTime, staged.ID, "Set the project title")
	receiptOf(t, applied)
	identity := applied.projectIdentity
	candidates := saveLabeledTitles(t, root, []string{"First alternate", "Second alternate"})
	const secret = "source text outside the result"
	const explicit = `{"script": "supplied script text", "prompt": "supplied prompt", "digest": "supplied digest", "samples": [1, -2, 3]}`
	code := "# " + secret + "\n" + `report(project)
report(project.changes)
report(project.changes, fields=["state", "label"])
report(` + explicit + `)`
	result, output := preview(t, root, previewTime, code)
	if len(output.Reports) != 4 || strings.Contains(string(result.body), secret) {
		t.Fatalf("expected four reports without the full source program: %s", result.body)
	}
	object := evalAt[json.RawMessage](t, root, previewTime, "project")
	assertEqualJSON(t, output.Reports[0], object)
	var summary struct{ Ref, Revision, Title string }
	requireOK(t, json.Unmarshal(object, &summary))
	if summary.Ref == "" || summary.Revision != identity.Revision || summary.Title != "A title applied to the project" {
		t.Errorf("project must include its ref, revision and title summary: %s", object)
	}
	collection := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	assertEqualJSON(t, output.Reports[1], collection)
	var entries []struct {
		Ref, Revision, ID, Label, State string
		ExpiresAtMS                     int64 `json:"expires_at_ms"`
	}
	requireOK(t, json.Unmarshal(collection, &entries))
	if len(entries) != 3 {
		t.Fatalf("expected all three changes in the collection: %s", collection)
	}
	refs := map[string]bool{}
	for index, want := range candidates {
		entry := entries[index+1]
		if entry.Ref == "" || refs[entry.Ref] || entry.Revision != identity.Revision ||
			entry.ID != want.ID || entry.Label != want.Label || entry.State != "pending" ||
			entry.ExpiresAtMS != want.ExpiresAt {
			t.Errorf("entry %d must include its own identity, summary and expiry in milliseconds: %+v", index, entry)
		}
		refs[entry.Ref] = true
		individual := evalAt[struct{ Ref, Revision, ID string }](t, root, previewTime, changeExpr(want.ID))
		if individual.Ref != entry.Ref || individual.Revision != entry.Revision || individual.ID != entry.ID {
			t.Errorf("change lookup disagrees with its collection entry: %+v and %+v", individual, entry)
		}
	}
	assertEqualJSON(t, output.Reports[2], []byte(`{"fields":["state","label"],"rows":[["applied",""],["pending","First alternate"],["pending","Second alternate"]]}`))
	assertEqualJSON(t, output.Reports[3], []byte(explicit))
}

func Test_CUE_401_DefaultProjectAndChangeResultsOmitUnrequestedFields(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	change := previewTitle(t, root, previewTime, "An alternate title")
	assertDefaultResultsOmit(t, root, []string{"project", "project.changes", changeExpr(change.ID)},
		[]string{"prompt", "digest", "samples"})
}

func Test_CUE_401_DefaultSceneResultsOmitFullScript(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "project.add_scene", "write-scenes")
	createDirectedSceneForResults(t, root)
	const scene = `project.scene("01")`
	script := evalAt[string](t, root, previewTime, scene+".script.text")
	if !strings.Contains(script, "The silver saucer is empty.") || !strings.Contains(script, "The moth flew east at dawn.") {
		t.Fatalf("expected both lines in the explicitly requested script, got %q", script)
	}
	assertDefaultResultsOmit(t, root, []string{"project", "project.scenes", scene, scene + ".script"}, nil, script)
}

func Test_CUE_401_DefaultRecordingRequestResultsOmitPromptAndDigest(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "production.compile", "plan-recordings")
	createDirectedSceneForResults(t, root)
	selectIntegratedStrategyForResults(t, root)
	const requests = `production.compile(project.scene("01"))`
	const request = requests + "[0]"
	prompt := evalAt[string](t, root, previewTime, request+".prompt")
	digest := evalAt[string](t, root, previewTime, request+".digest")
	if strings.TrimSpace(prompt) == "" || digest == "" {
		t.Fatalf("expected an explicitly requested prompt and digest, got %q and %q", prompt, digest)
	}
	assertDefaultResultsOmit(t, root, []string{request, requests}, []string{"prompt", "digest"}, prompt, digest)
}

func Test_CUE_401_DefaultTakeResultsOmitDigestAndSamples(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "scene.add_take", "takes-and-sounds")
	createDirectedSceneForResults(t, root)
	selectIntegratedStrategyForResults(t, root)
	path := scriptAudioFixture(t)
	result := callScript(t, root, "", previewTime, "", "run", "--file", "recording="+path,
		"-e", `project.scene("01").add_take("performance", files["recording"].audio, id="local-01")`)
	saved := onlyChange(t, decodePreview(t, result))
	receiptOf(t, applyAt(t, root, previewTime, saved.ID, "Save the synthetic recording"))
	const take = `project.take("local-01")`
	digest := evalAt[string](t, root, previewTime, take+".digest")
	if digest == "" || evalAt[int](t, root, previewTime, take+".audio.duration_ms") <= 0 {
		t.Fatal("expected a stored digest and nonempty audio for the synthetic take")
	}
	assertDefaultResultsOmit(t, root, []string{"project", "project.takes", take, take + ".audio"},
		[]string{"digest", "source_digest", "recipe_digest", "samples"}, digest)
}

func Test_CUE_401_SavedIssueIdentifiesItselfAndKeepsItsEvidence(t *testing.T) {
	root, _ := performanceEditProject(t)
	const id, ref = "signal", "issue:signal"
	const source = "take:keeper"
	fileIssue(t, root, id, issueEvidenceAudio, 17, 46, `, remedies=["edit", "accept"], recommend="edit"`)
	lookup := issueExpr(id)
	detail := evalAt[json.RawMessage](t, root, previewTime, lookup)
	var issue struct{ ID, Ref, Revision, State, Recommendation string }
	requireOK(t, json.Unmarshal(detail, &issue))
	if issue.ID != id || issue.Ref != ref || issue.Revision == "" || issue.State != "open" || issue.Recommendation != "edit" {
		t.Errorf("issue must have its own identity and keep its state and recommendation: %s", detail)
	}
	requireIssueText(t, detail, source, "edit", "accept")
	if !containsIssueRange(detail, 17, 46) {
		t.Errorf("issue must retain its evidence range: %s", detail)
	}
	sourceDigest := evalAt[string](t, root, previewTime, `project.take("keeper").digest`)
	assertDefaultResultsOmit(t, root, []string{lookup, "project.issues", lookup + ".summary()"},
		[]string{"audio_sha256"}, sourceDigest)
	original := takeStereo(t, root, "keeper")
	assertSamples(t, scriptEditWAV(t, root, lookup+".audio").PCM, original.PCM[17*96:46*96])

	const choice = "Keep the earlier reading"
	const evidence = "The strike fits the timing"
	chooseIssue(t, root, id, "accept", choice)
	commitIntake(t, root, verifyIssueCode(id, "pass", 17, 46, evidence), "Close the verified issue")
	closed := evalAt[json.RawMessage](t, root, previewTime, lookup)
	requireIssueText(t, closed, "closed", choice, evidence)
	assertResultOmits(t, closed, []string{"audio_sha256"}, sourceDigest)
}

func Test_CUE_401_SavedOrderSummariesKeepPricesAndHideFrozenDigests(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	_, attachmentDigest := permittedPlanningReference(t, root)
	request := compiledKeeperRequest(t, root)
	if len(request.References) != 1 || !containsExactValue(request.References[0], attachmentDigest) {
		t.Fatalf("fixture must compile a request with its permitted attachment: %+v", request)
	}
	_, prepared := preview(t, root, previewTime, "report("+orderExpression(keeperRequests, "Record the lantern scene")+")")
	order := reportOrder(t, prepared)
	if order.ID == "" || len(order.Parts) != 1 || len(prepared.Changes) != 0 {
		t.Fatalf("expected a saved order with one part: %s", prepared.Reports[0])
	}
	lookup := orderLookup(order.ID)
	part := lookup + ".parts[0]"
	var orderIdentity, partIdentity struct{ ID, Ref, Revision, State string }
	detail := evalAt[json.RawMessage](t, root, previewTime, lookup)
	assertEqualJSON(t, detail, prepared.Reports[0])
	requireOK(t, json.Unmarshal(detail, &orderIdentity))
	if orderIdentity.ID != order.ID || orderIdentity.Ref != orderIdentity.ID || orderIdentity.Revision == "" || orderIdentity.State != "prepared" {
		t.Errorf("saved order must identify itself and keep its state: %s", detail)
	}
	partDetail := evalAt[json.RawMessage](t, root, previewTime, part)
	requireOK(t, json.Unmarshal(partDetail, &partIdentity))
	if partIdentity.ID != order.Parts[0].ID || partIdentity.Ref != partIdentity.ID || partIdentity.Revision == "" || partIdentity.State != "ready" {
		t.Errorf("saved part must identify itself and keep its state: %s", partDetail)
	}
	plan := evalAt[recordingPlan](t, root, previewTime, planAll)
	if plan.PurchaseEstimate == nil || plan.PurchaseReserve == nil {
		t.Fatalf("fixture must have one priced purchase: %+v", plan)
	}
	var saved orderEstimate
	requireOK(t, json.Unmarshal(detail, &saved))
	var nested struct{ Parts []json.RawMessage }
	requireOK(t, json.Unmarshal(detail, &nested))
	if len(nested.Parts) != 1 {
		t.Fatalf("saved order has wrong number of parts: %s", detail)
	}
	assertEqualJSON(t, nested.Parts[0], partDetail)
	requirePlanAmount(t, "saved order estimate", saved.Estimate, *plan.PurchaseEstimate)
	requirePlanAmount(t, "saved order reserve", saved.Reserve, *plan.PurchaseReserve)
	requirePlanAmount(t, "saved part estimate", saved.Parts[0].Estimate, *plan.PurchaseEstimate)
	requirePlanAmount(t, "saved part reserve", saved.Parts[0].Reserve, *plan.PurchaseReserve)
	ref := evalAt[voiceReferenceFact](t, root, previewTime, voiceReferenceFields(keeperReferenceExpr))
	if ref.Digest != attachmentDigest || ref.SourceDigest == "" {
		t.Fatalf("explicit generation reference must expose both digests: %+v", ref)
	}
	assertDefaultResultsOmit(t, root, []string{
		"project.orders", lookup, lookup + ".summary()", lookup + ".parts", part, part + ".request",
		keeperReferenceExpr, keeperReferenceExpr + ".summary()",
	}, []string{"request_digest", "digest", "source_digest"}, request.Digest, attachmentDigest, ref.SourceDigest)

	commitIntake(t, root, `project.scene("07").line("opening").set_text("The lantern went out.")`, "Change the live recording request")
	if current := compiledKeeperRequest(t, root); current.Digest == request.Digest {
		t.Fatal("fixture must change the live request without rewriting the saved order")
	}
	frozen := callInNewProcess(t, root, previewTime, "eval",
		fmt.Sprintf(`{"digest": %[1]s.request.digest, "references": %[1]s.request.references}`, part))
	got := evalValue[voiceCompiledRequest](t, frozen)
	if got.Digest != request.Digest || len(got.References) != 1 {
		t.Fatalf("expected the frozen digest and attachment after restart: %s", frozen.body)
	}
	assertEqualJSON(t, got.References[0], request.References[0])
}

func Test_CUE_401_UnsavedOrderEstimateHasNoAddressableRefs(t *testing.T) {
	root := pricedOrderProject(t)
	const edit = `project.scene("07").line("opening").set_text("The lantern went out.")`
	_, output := preview(t, root, previewTime, edit+"\nreport("+orderExpression(performanceRequests, "Estimate for changed dialogue")+")")
	estimate := reportOrder(t, output)
	if len(estimate.Parts) != 1 || estimate.Estimate == nil || *estimate.Estimate <= 0 {
		t.Fatalf("expected a priced estimate with one part: %s", output.Reports[0])
	}
	var identity struct {
		ID, Ref string
		Parts   []struct{ ID, Ref string }
	}
	requireOK(t, json.Unmarshal(output.Reports[0], &identity))
	if identity.ID != "" || identity.Ref != "" || identity.Parts[0].ID != "" || identity.Parts[0].Ref != "" {
		t.Errorf("estimate and its part must remain unaddressable: %s", output.Reports[0])
	}
	if orders := evalAt[[]json.RawMessage](t, root, previewTime, "project.orders"); len(orders) != 0 {
		t.Errorf("estimate must not create an order: %s", orders)
	}
}

func createDirectedSceneForResults(t *testing.T, root string) {
	t.Helper()
	const setup = `source = project.add_source("story", "A synthetic story about a moth.")
voice = project.add_voice("narrator", name="Narrator", direction="Warm and deliberate")
scene = project.add_scene("01", title="An empty saucer", source=source)
scene.set_beat("Notice what disappeared")
scene.say(voice, "The silver saucer is empty.", id="opening")
scene.say(voice, "The moth flew east at dawn.", id="closing")`
	_, saved := preview(t, root, previewTime, setup)
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, saved).ID, "Save the directed scene"))
}

func selectIntegratedStrategyForResults(t *testing.T, root string) {
	t.Helper()
	_, saved := preview(t, root, previewTime, `project.set_strategy("integrated-scene@2")`)
	if len(saved.Changes) > 0 {
		receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, saved).ID, "Select the integrated scene strategy"))
	}
}

func assertDefaultResultsOmit(t *testing.T, root string, expressions, fields []string, contents ...string) {
	t.Helper()
	var code strings.Builder
	for _, expr := range expressions {
		fmt.Fprintf(&code, "report(%s)\n", expr)
	}
	result, output := preview(t, root, previewTime, code.String())
	if len(output.Reports) != len(expressions) {
		t.Fatalf("expected %d reports, got %s", len(expressions), result.body)
	}
	assertResultOmits(t, result.body, fields, contents...)
	for index, expr := range expressions {
		t.Run(expr, func(t *testing.T) {
			result := callScript(t, root, "", previewTime, "", "eval", expr)
			direct := evalValue[json.RawMessage](t, result)
			assertResultOmits(t, result.body, fields, contents...)
			assertEqualJSON(t, direct, output.Reports[index])
		})
	}
}

func assertResultOmits(t *testing.T, result []byte, fields []string, contents ...string) {
	t.Helper()
	var value any
	requireOK(t, json.Unmarshal(result, &value))
	assertValueOmits(t, value, fields, contents)
}

func assertValueOmits(t *testing.T, value any, fields, contents []string) {
	t.Helper()
	switch value := value.(type) {
	case map[string]any:
		for field, child := range value {
			if slices.Contains(fields, field) {
				t.Errorf("default result includes unrequested field %q", field)
			}
			assertValueOmits(t, child, fields, contents)
		}
	case []any:
		for _, child := range value {
			assertValueOmits(t, child, fields, contents)
		}
	case string:
		for _, content := range contents {
			if strings.Contains(value, content) {
				t.Errorf("default result includes unrequested content %q", content)
			}
		}
	}
}

func Test_CUE_405_SummaryMatchesReportForEveryAvailableValueKind(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	change := saveLabeledTitles(t, root, []string{"Example title"})[0]
	for _, test := range []struct{ name, value, field, expected string }{
		{"project", "project", "ref", ""},
		{"base", "project.base", "revision", ""},
		{"brief", "project.brief", "title", ""},
		{"saved change", changeExpr(change.ID), "label", `"Example title"`},
		{"changes", "project.changes", "label", `"Example title"`},
		{"base changes", "project.base.changes", "id", strconv.Quote(change.ID)},
		{"impact", "project.impact()", "changed_fields", `[]`},
		{"saved impact", changeExpr(change.ID) + ".impact", "changed_fields", `["title"]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertSummaryMatchesReport(t, root, test.value, test.field, test.expected)
		})
	}
}

func Test_CUE_405_SceneAndSceneCollectionSummariesMatchReports(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "project.add_scene", "write-scenes")
	createSceneFixture(t, root)
	t.Run("scene", func(t *testing.T) {
		assertSummaryMatchesReport(t, root, `project.scene("01")`, "title", `"First scene"`)
	})
	t.Run("scene collection", func(t *testing.T) {
		assertSummaryMatchesReport(t, root, "project.scenes", "title", `"First scene"`, `"Second scene"`)
	})
}

func Test_CUE_405_IssueSummaryRefsRoundTripThroughNextAfterRestart(t *testing.T) {
	root, _ := performanceEditProject(t)
	fileIssue(t, root, "signal", issueEvidenceAudio, 17, 46, "")
	fileIssue(t, root, "strike", issueEvidenceAudio, 20, 24, "")
	const signal = "issue:signal"
	const strike = "issue:strike"
	projected := assertSavedIdentitySummary(t, root, "project.issues", []string{signal, strike})
	single := assertSavedIdentitySummary(t, root, issueExpr("signal"), []string{signal})
	assertEqualJSON(t, single[0], projected[0])

	var row []string
	requireOK(t, json.Unmarshal(projected[0], &row))
	if row[0] == signal {
		result := callInNewProcess(t, root, previewTime, "next", row[0])
		next := successJSON[nextGuidance](t, result)
		requireNextTask(t, next, "signal")
		if containsExactValue(result.body, strike) {
			t.Errorf("guidance for %s exposed the other issue: %s", signal, result.body)
		}
	}
}

func Test_CUE_405_OrderAndPartSummaryRefsRoundTripThroughLookupAndCharge(t *testing.T) {
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, 10000)
	order, _ := submitChargeFixture(t, root, bellRequests, "", "recorded", 1000)
	partID := order.Parts[0].ID
	orderRows := assertSavedIdentitySummary(t, root, "project.orders", []string{order.ID})
	lookup := orderLookup(order.ID)
	assertEqualJSON(t, assertSavedIdentitySummary(t, root, lookup, []string{order.ID})[0], orderRows[0])
	parts := lookup + ".parts"
	partRows := assertSavedIdentitySummary(t, root, parts, []string{partID})
	assertEqualJSON(t, assertSavedIdentitySummary(t, root, parts+"[0]", []string{partID})[0], partRows[0])

	var orderRow, partRow []string
	requireOK(t, json.Unmarshal(orderRows[0], &orderRow))
	requireOK(t, json.Unmarshal(partRows[0], &partRow))
	if orderRow[0] == order.ID && partRow[0] == partID {
		const charged = 821
		result := attestCharge(t, root, partRow[0], charged, "Report the final synthetic recording charge")
		successJSON[json.RawMessage](t, result)
		reopened := evalValue[orderEstimate](t, callInNewProcess(t, root, previewTime, "eval", orderLookup(orderRow[0])))
		if len(reopened.Parts) != 1 || reopened.Parts[0].ID != partID {
			t.Fatalf("lookup using the projected order ref must return the charged part: %+v", reopened)
		}
		requirePlanAmount(t, "reconciled part charge", reopened.Parts[0].Charge, charged)
	}
}

func assertSavedIdentitySummary(t *testing.T, root, value string, refs []string) []json.RawMessage {
	t.Helper()
	const fields = `["ref", "revision"]`
	code := fmt.Sprintf("value = %s\nreport(value)\nreport(value, fields=%s)", value, fields)
	_, reports := preview(t, root, previewTime, code)
	if len(reports.Reports) != 2 {
		t.Fatalf("expected two reports for %s, got %s", value, reports.Reports)
	}
	summary := evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", value+".summary(fields=None)"))
	assertEqualJSON(t, summary, reports.Reports[0])
	direct := evalAt[json.RawMessage](t, root, previewTime, value)
	assertEqualJSON(t, direct, summary)
	projected := evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", value+".summary(fields="+fields+")"))
	assertEqualJSON(t, projected, reports.Reports[1])
	type identity struct{ Ref, Revision string }
	var summaries []identity
	if len(summary) > 0 && summary[0] == '[' {
		requireOK(t, json.Unmarshal(summary, &summaries))
	} else {
		summaries = make([]identity, 1)
		requireOK(t, json.Unmarshal(summary, &summaries[0]))
	}
	var table resultPage
	requireOK(t, json.Unmarshal(projected, &table))
	if !slices.Equal(table.Fields, []string{"ref", "revision"}) || len(table.Rows) != len(refs) || len(summaries) != len(refs) {
		t.Fatalf("%s projection should select identity for %d saved values: %s", value, len(refs), projected)
	}
	for i, raw := range table.Rows {
		var cells []string
		requireOK(t, json.Unmarshal(raw, &cells))
		if len(cells) != 2 {
			t.Fatalf("%s row must contain two identity fields: %s", value, raw)
		}
		if cells[0] != refs[i] || cells[1] == "" {
			t.Errorf("%s row must identify %q and its revision: %s", value, refs[i], raw)
		}
		if cells[0] != summaries[i].Ref || cells[1] != summaries[i].Revision {
			t.Errorf("%s row %s disagrees with unprojected identity %+v", value, raw, summaries[i])
		}
	}
	return table.Rows
}

func assertSummaryMatchesReport(t *testing.T, root, value, field string, expected ...string) {
	t.Helper()
	fields := "[" + strconv.Quote(field) + "]"
	summary := evalAt[json.RawMessage](t, root, previewTime, value+".summary(fields=None)")
	direct := evalAt[json.RawMessage](t, root, previewTime, value)
	projected := evalAt[json.RawMessage](t, root, previewTime, value+".summary(fields="+fields+")")
	code := fmt.Sprintf("value = %s\nreport(value)\nreport(value, fields=%s)\nreport(value.summary())", value, fields)
	_, reports := preview(t, root, previewTime, code)
	if len(reports.Reports) != 3 {
		t.Fatalf("expected plain, projected and summarized reports, got %+v", reports)
	}
	assertEqualJSON(t, direct, reports.Reports[0])
	assertEqualJSON(t, summary, direct)
	assertEqualJSON(t, reports.Reports[2], direct)
	assertEqualJSON(t, projected, reports.Reports[1])
	var table struct {
		Fields []string
		Rows   [][]json.RawMessage
	}
	requireOK(t, json.Unmarshal(projected, &table))
	if !slices.Equal(table.Fields, []string{field}) || len(table.Rows) != len(expected) {
		t.Fatalf("projection should contain %d rows for %q: %s", len(expected), field, projected)
	}
	for index, row := range table.Rows {
		if len(row) != 1 {
			t.Fatalf("projection should contain one cell per row: %s", projected)
		}
		if expected[index] != "" {
			assertEqualJSON(t, row[0], []byte(expected[index]))
		}
	}
}
