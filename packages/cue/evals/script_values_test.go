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
			fields := "[" + strconv.Quote(test.field) + "]"
			summary := evalAt[json.RawMessage](t, root, previewTime, test.value+".summary(fields=None)")
			direct := evalAt[json.RawMessage](t, root, previewTime, test.value)
			projected := evalAt[json.RawMessage](t, root, previewTime, test.value+".summary(fields="+fields+")")
			code := fmt.Sprintf("value = %s\nreport(value)\nreport(value, fields=%s)\nreport(value.summary())", test.value, fields)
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
			if !slices.Equal(table.Fields, []string{test.field}) || len(table.Rows) != 1 || len(table.Rows[0]) != 1 {
				t.Fatalf("projection should contain one selected cell: %s", projected)
			}
			if test.expected != "" {
				assertEqualJSON(t, table.Rows[0][0], []byte(test.expected))
			}
		})
	}
}
