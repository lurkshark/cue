package evals_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

var previewTime = time.Date(2025, 10, 27, 14, 23, 17, 511_000_000, time.UTC)

type runPreview struct {
	Reports []json.RawMessage
	Audio   []json.RawMessage
	Changes []savedChange
}

type savedChange struct {
	ID        string
	Label     string
	Impact    json.RawMessage
	Needs     []json.RawMessage
	Previews  []json.RawMessage
	ExpiresAt int64 `json:"expires_at"`
	State     string
	Receipt   json.RawMessage
}

type scriptDiagnostic struct {
	Code      string
	Message   string
	Hint      string
	Line      int
	Operation string
	Subject   string
	Limit     string
	Changed   []json.RawMessage
}

func callScript(t *testing.T, root, input string, now time.Time, limits string, args ...string) commandResult {
	t.Helper()
	return callScriptWithEnvironment(t, root, input, now, scriptEnvironment(limits), args...)
}

func callScriptWithEnvironment(t *testing.T, root, input string, now time.Time, getenv func(string) string, args ...string) commandResult {
	t.Helper()
	if root != "" {
		args = append([]string{"--project", root}, args...)
	}
	var out, errOut bytes.Buffer
	status := cue.RunWith(args, strings.NewReader(input), &out, &errOut, getenv,
		func() time.Time { return now },
		offlineTransport(func(req *http.Request) (*http.Response, error) {
			t.Errorf("cue %q contacted a provider at %s", args, req.URL.Redacted())
			return nil, errors.New("offline script eval")
		}))
	return decodeCommand(t, status, out.Bytes(), errOut.Bytes())
}

func scriptEnvironment(limits string) func(string) string {
	return func(name string) string {
		switch name {
		case "CUE_HOST_LIMITS":
			return limits
		case "OPENROUTER_API_KEY", "FAL_KEY":
			return "synthetic-provider-test-value"
		case "XDG_CACHE_HOME", "TMPDIR":
			return os.Getenv(name)
		default:
			return ""
		}
	}
}

func preview(t *testing.T, root string, now time.Time, code string) (commandResult, runPreview) {
	t.Helper()
	result := callScript(t, root, "", now, "", "run", "-e", code)
	return result, decodePreview(t, result)
}

func decodePreview(t *testing.T, result commandResult) runPreview {
	t.Helper()
	output := successJSON[runPreview](t, result)
	if output.Reports == nil || output.Audio == nil || output.Changes == nil {
		t.Fatalf("run must return reports, audio and changes arrays, got %s", result.body)
	}
	return output
}

func evalValue[T any](t *testing.T, result commandResult) T {
	t.Helper()
	output := successJSON[struct{ Value json.RawMessage }](t, result)
	var value T
	requireOK(t, json.Unmarshal(output.Value, &value))
	return value
}

func evalAt[T any](t *testing.T, root string, now time.Time, expr string) T {
	t.Helper()
	return evalValue[T](t, callScript(t, root, "", now, "", "eval", expr))
}

func successJSON[T any](t *testing.T, result commandResult) T {
	t.Helper()
	if result.status != 0 {
		t.Fatalf("command failed with status %d and %s", result.status, result.body)
	}
	var output T
	requireOK(t, json.Unmarshal(result.body, &output))
	return output
}

func scriptFailure(t *testing.T, result commandResult, code string) scriptDiagnostic {
	t.Helper()
	var output struct{ Error scriptDiagnostic }
	requireOK(t, json.Unmarshal(result.body, &output))
	if result.status == 0 || output.Error.Code == "" || (code != "" && output.Error.Code != code) ||
		strings.TrimSpace(output.Error.Message) == "" || strings.TrimSpace(output.Error.Hint) == "" {
		t.Fatalf("expected a script diagnostic with code %q, got status %d and %s", code, result.status, result.body)
	}
	return output.Error
}

func assertEqualJSON(t *testing.T, got, want []byte) {
	t.Helper()
	var actual, expected any
	requireOK(t, json.Unmarshal(got, &actual))
	requireOK(t, json.Unmarshal(want, &expected))
	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("got %s, want %s", got, want)
	}
}

func evalTitle(t *testing.T, root string, now time.Time, want string, id projectIdentity) {
	t.Helper()
	result := callScript(t, root, "", now, "", "eval", "project.title")
	if title := evalValue[string](t, result); title != want || result.projectIdentity != id {
		t.Errorf("project.title and identity should be %q, %+v, got %s", want, id, result.body)
	}
}

func titleEdit(title string) string {
	return "project.brief.update(title=" + strconv.Quote(title) + ")"
}

func previewTitle(t *testing.T, root string, now time.Time, title string) savedChange {
	t.Helper()
	_, output := preview(t, root, now, titleEdit(title))
	return onlyChange(t, output)
}

func onlyChange(t *testing.T, output runPreview) savedChange {
	t.Helper()
	if len(output.Changes) != 1 || output.Changes[0].ID == "" {
		t.Fatalf("expected one saved change with an ID, got %+v", output.Changes)
	}
	return output.Changes[0]
}

func changeExpr(id string) string {
	return "project.change(" + strconv.Quote(id) + ")"
}

func applyAt(t *testing.T, root string, now time.Time, id, reason string) commandResult {
	t.Helper()
	return callScript(t, root, "", now, "", "apply", id, "--reason", reason)
}

type applyReceipt struct {
	Actor         string
	Reason        string
	PriorRevision string `json:"prior_revision"`
	Revision      string
}

func receiptOf(t *testing.T, result commandResult) (applyReceipt, json.RawMessage) {
	t.Helper()
	output := successJSON[struct{ Receipt json.RawMessage }](t, result)
	var receipt applyReceipt
	requireOK(t, json.Unmarshal(output.Receipt, &receipt))
	return receipt, output.Receipt
}

func assertScriptCommandListed(t *testing.T, command string) {
	t.Helper()
	t.Chdir(t.TempDir())
	help := successJSON[struct{ Usage []string }](t, runCommand(t, "help"))
	if !slices.ContainsFunc(help.Usage, func(line string) bool {
		fields := usageCommand.FindStringSubmatch(line)
		return len(fields) > 0 && fields[1] == command
	}) {
		t.Errorf("cue help must list %q, got %q", command, help.Usage)
	}
	unknown := assertFailure(t, "USAGE", "quux")
	if !commandMention(command).MatchString(unknown.Error.Hint) {
		t.Errorf("the unknown command hint must list %q, got %s", command, unknown.body)
	}
}

func Test_CUE_384_EvalIsListed(t *testing.T) {
	assertScriptCommandListed(t, "eval")
}

func Test_CUE_385_RunIsListed(t *testing.T) {
	assertScriptCommandListed(t, "run")
}

func Test_CUE_389_ApplyIsListed(t *testing.T) {
	assertScriptCommandListed(t, "apply")
}

func Test_CUE_384_EvalReturnsOneJSONValueAndRefusesEffects(t *testing.T) {
	root := t.TempDir()
	id := initProject(t, root)
	result := callScript(t, root, "", previewTime, "", "eval",
		`{"revision": project.revision, "value": [6 * 7, True, None, "café"]}`)
	value := evalValue[json.RawMessage](t, result)
	want, err := json.Marshal(map[string]any{"revision": id.Revision, "value": []any{42, true, nil, "café"}})
	requireOK(t, err)
	assertEqualJSON(t, value, want)
	if result.projectIdentity != id {
		t.Errorf("eval must identify %+v, got %s", id, result.body)
	}

	for _, expr := range []string{titleEdit("Cannot apply"), `project.candidate("Cannot save")`,
		`report("Cannot report")`, `listen("Cannot play")`, "1\n2"} {
		t.Run(expr, func(t *testing.T) {
			scriptFailure(t, callScript(t, root, "", previewTime, "", "eval", expr), "")
		})
	}
	if changes := evalAt[[]savedChange](t, root, previewTime, "project.changes"); len(changes) != 0 {
		t.Errorf("refused evaluations saved changes: %+v", changes)
	}
	assertIntake(t, runCommand(t, "--project", root, "next"), id)
}

func Test_CUE_385_RunSourcesAndOrderedReports(t *testing.T) {
	root := t.TempDir()
	id := initProject(t, root)
	code := "report(3)\nreport({\"a\": [2, 1]})\nreport(\"café\")"
	path := filepath.Join(t.TempDir(), "reports.star")
	requireOK(t, os.WriteFile(path, []byte(code), 0o600))
	file := callScript(t, root, "", previewTime, "", "run", path)
	output := decodePreview(t, file)
	if file.projectIdentity != id || len(output.Changes) != 0 || len(output.Audio) != 0 {
		t.Errorf("read-only reports must use the initial project and save nothing, got %s", file.body)
	}
	want := []string{`3`, `{"a":[2,1]}`, `"café"`}
	if len(output.Reports) != len(want) {
		t.Fatalf("expected %d reports, got %s", len(want), file.body)
	}
	for i, item := range output.Reports {
		assertEqualJSON(t, item, []byte(want[i]))
	}
	assertSameResult(t, file, callScript(t, root, code, previewTime, "", "run", "-"))
	assertSameResult(t, file, callScript(t, root, "report(\"wrong input\")", previewTime, "", "run", "-e", code))
}

func Test_CUE_385_FailingOperationSavesNoChange(t *testing.T) {
	root := t.TempDir()
	id := initProject(t, root)
	code := titleEdit("Before failure") + "\nproject.candidate(\"Before failure\")\nreport(len(1))\n"
	diagnostic := scriptFailure(t, callScript(t, root, code, previewTime, "", "run", "-"), "")
	if diagnostic.Line != 3 || !commandMention("len").MatchString(diagnostic.Operation) {
		t.Errorf("expected line 3 and the failing len operation, got %+v", diagnostic)
	}
	if changes := evalAt[[]savedChange](t, root, previewTime, "project.changes"); len(changes) != 0 {
		t.Errorf("failing run saved changes: %+v", changes)
	}
	assertIntake(t, runCommand(t, "--project", root, "next"), id)
}

func Test_CUE_386_ScriptHasNoAmbientAccessAndTitleIsData(t *testing.T) {
	root := t.TempDir()
	id := initProject(t, root)
	path := filepath.Join(t.TempDir(), "outside.star")
	requireOK(t, os.WriteFile(path, []byte("outside = \"ambient file content\"\nreport(outside)\n"), 0o600))
	pathLiteral := strconv.Quote(path)
	denial := regexp.MustCompile(`(?i)\b(?:undefined|unknown|unavailable|denied|disabled|forbidden|not allowed|not supplied|not supported|cannot load|no such)\b`)
	for _, test := range []struct{ name, source string }{
		{"open", "open(" + pathLiteral + ")"},
		{"load", "load(" + pathLiteral + ", \"outside\")"},
		{"exec", "exec(" + strconv.Quote(filepath.Join(t.TempDir(), "missing-executable")) + ")"},
		{"getenv", `getenv("CUE_EVAL_PRIVATE_ENV")`},
		{"environ", `environ["OPENROUTER_API_KEY"]`},
		{"http", `http.get("https://cue-test.invalid/")`},
		{"sqlite", "sqlite.connect(" + strconv.Quote(filepath.Join(root, catalogFile)) + ")"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("CUE_EVAL_PRIVATE_ENV", "synthetic-environment-test-value")
			result := callScript(t, root, "", previewTime, "", "run", "-e", test.source)
			diagnostic := scriptFailure(t, result, "")
			if !denial.MatchString(diagnostic.Message) ||
				!commandMention(test.name).MatchString(diagnostic.Message+" "+diagnostic.Operation) {
				t.Errorf("cue must explain why %s is inaccessible, got %s", test.name, result.body)
			}
			for _, private := range []string{"ambient file content", "synthetic-environment-test-value", "synthetic-provider-test-value"} {
				if bytes.Contains(result.body, []byte(private)) {
					t.Errorf("inaccessible data was returned: %s", result.body)
				}
			}
		})
	}
	allowed := decodePreview(t, callScript(t, root, "", previewTime, "", "run", path))
	if len(allowed.Reports) != 1 {
		t.Fatalf("explicit script must be executable, got %+v", allowed)
	}
	assertEqualJSON(t, allowed.Reports[0], []byte(`"ambient file content"`))
	title := `project.brief.update(title="injected")`
	change := previewTitle(t, root, previewTime, title)
	applied := applyAt(t, root, previewTime, change.ID, "Use the literal title")
	receipt, _ := receiptOf(t, applied)
	evalTitle(t, root, previewTime, title, projectIdentity{id.Project, receipt.Revision})
	_, read := preview(t, root, previewTime, "report(project.title)")
	if len(read.Reports) != 1 || len(read.Changes) != 0 {
		t.Fatalf("reading literal text must neither execute it nor stage an edit, got %+v", read)
	}
	literal, err := json.Marshal(title)
	requireOK(t, err)
	assertEqualJSON(t, read.Reports[0], literal)
}

func Test_CUE_388_WorkingReadsTrackEditsAndBaseStaysFixed(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	start := previewTitle(t, root, previewTime, "Opening")
	base := applyAt(t, root, previewTime, start.ID, "Establish the working title")
	receiptOf(t, base)
	code := strings.Join([]string{
		"report(project.impact())",
		"before = project.base",
		titleEdit("Draft"),
		"report([project.title, before.title, project.base.revision])",
		titleEdit("Final"),
		"report([project.title, before.title, project.base.revision])",
		"report(project.impact())",
	}, "\n")
	_, output := preview(t, root, previewTime, code)
	change := onlyChange(t, output)
	if len(output.Reports) != 4 {
		t.Fatalf("want the before and after observations, got %+v", output.Reports)
	}
	for i, title := range []string{"Draft", "Final"} {
		want, err := json.Marshal([]string{title, "Opening", base.Revision})
		requireOK(t, err)
		assertEqualJSON(t, output.Reports[i+1], want)
	}
	if bytes.Equal(output.Reports[0], output.Reports[3]) ||
		!hasGuidance(output.Reports[3], commandMention("title")) {
		t.Errorf("impact should change to identify the title edit, got %s then %s", output.Reports[0], output.Reports[3])
	}
	assertEqualJSON(t, change.Impact, output.Reports[3])
	evalTitle(t, root, previewTime, "Opening", base.projectIdentity)
}

func Test_CUE_388_CollectionIterationVisitsStartingMembers(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	first := previewTitle(t, root, previewTime, "First saved")
	second := previewTitle(t, root, previewTime.Add(time.Second), "Second saved")
	code := strings.Join([]string{
		"def visit():",
		"    for item in project.changes:",
		"        report(item)",
		"        " + titleEdit("Candidate during iteration"),
		"        project.candidate(\"during iteration\")",
		"visit()",
	}, "\n")
	_, output := preview(t, root, previewTime.Add(2*time.Second), code)
	if len(output.Reports) != 2 {
		t.Fatalf("want only the two starting members, got %+v", output.Reports)
	}
	for i, id := range []string{first.ID, second.ID} {
		var reported savedChange
		requireOK(t, json.Unmarshal(output.Reports[i], &reported))
		if reported.ID != id {
			t.Errorf("iteration member %d = %q, want %q", i, reported.ID, id)
		}
	}
}

func Test_CUE_389_ApplyUsesSavedEditsAndRecordsReceipt(t *testing.T) {
	for _, mode := range []string{"rewrite", "delete"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			initial := initProject(t, root)
			path := filepath.Join(t.TempDir(), "edit.star")
			const title = "The previewed title"
			requireOK(t, os.WriteFile(path, []byte(titleEdit(title)+"\nreport(project.title)"), 0o600))
			before := callScript(t, root, "", previewTime, "", "run", path)
			output := decodePreview(t, before)
			change := onlyChange(t, output)
			if before.projectIdentity != initial || len(output.Reports) != 1 {
				t.Fatalf("run must preview against the initial revision, got %s", before.body)
			}
			assertEqualJSON(t, output.Reports[0], []byte(strconv.Quote(title)))
			if mode == "rewrite" {
				requireOK(t, os.WriteFile(path, []byte(titleEdit("Changed on disk")), 0o600))
			} else {
				requireOK(t, os.Remove(path))
			}
			const reason = "The producer chose this title"
			result := applyAt(t, root, previewTime.Add(time.Second), change.ID, reason)
			receipt, _ := receiptOf(t, result)
			if strings.TrimSpace(receipt.Actor) == "" || receipt.Reason != reason ||
				receipt.PriorRevision != initial.Revision || receipt.Revision == "" ||
				receipt.Revision == initial.Revision || result.projectIdentity != (projectIdentity{initial.Project, receipt.Revision}) {
				t.Errorf("receipt must identify actor, reason and both revisions, got %s", result.body)
			}
			evalTitle(t, root, previewTime, title, result.projectIdentity)
		})
	}
}

func Test_CUE_391_CandidatesCaptureTheirOwnStateAndOrder(t *testing.T) {
	code := strings.Join([]string{
		titleEdit("The first title"),
		`project.candidate("First option")`,
		titleEdit("The second title"),
		`project.candidate("Second option")`,
		titleEdit("The final title"),
	}, "\n")
	labels := []string{"First option", "Second option", ""}
	for i, title := range []string{"The first title", "The second title", "The final title"} {
		t.Run(fmt.Sprintf("choice %d", i+1), func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			_, output := preview(t, root, previewTime, code)
			if len(output.Changes) != len(labels) {
				t.Fatalf("got %+v, want two labeled snapshots and one final change", output.Changes)
			}
			seen := make(map[string]bool)
			for j, change := range output.Changes {
				if change.ID == "" || seen[change.ID] || change.Label != labels[j] {
					t.Errorf("change %d must have a distinct ID and label %q, got %+v", j, labels[j], change)
				}
				seen[change.ID] = true
			}
			applied := applyAt(t, root, previewTime, output.Changes[i].ID, "Select one alternative")
			receiptOf(t, applied)
			evalTitle(t, root, previewTime, title, applied.projectIdentity)
		})
	}
}

func Test_CUE_391_NoUnlabeledChangeWhenFinalMatchesBaseOrAnyCandidate(t *testing.T) {
	for _, title := range []string{"Base title", "First title", "Second title"} {
		t.Run(title, func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			base := previewTitle(t, root, previewTime, "Base title")
			receiptOf(t, applyAt(t, root, previewTime, base.ID, "Establish initial title"))
			code := strings.Join([]string{titleEdit("First title"), `project.candidate("First")`,
				titleEdit("Second title"), `project.candidate("Second")`, titleEdit(title)}, "\n")
			_, output := preview(t, root, previewTime, code)
			if len(output.Changes) != 2 || output.Changes[0].Label != "First" || output.Changes[1].Label != "Second" {
				t.Errorf("final state matches an existing snapshot, got %+v", output.Changes)
			}
		})
	}
}

func Test_CUE_392_PreviewLeavesContentAndRevisionAndOmitsNoOps(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	base := previewTitle(t, root, previewTime, "Original title")
	applied := applyAt(t, root, previewTime, base.ID, "Set original title")
	receiptOf(t, applied)
	result, output := preview(t, root, previewTime, titleEdit("Edited title"))
	change := onlyChange(t, output)
	if result.projectIdentity != applied.projectIdentity || change.Label != "" || change.Needs == nil ||
		len(change.Needs) != 0 || change.Previews == nil || len(change.Previews) != 0 || len(change.Impact) == 0 {
		t.Errorf("unexpected preview of a title-only edit: %s", result.body)
	}
	evalTitle(t, root, previewTime, "Original title", applied.projectIdentity)
	for _, code := range []string{titleEdit("Original title"), titleEdit("Temporary title") + "\n" + titleEdit("Original title")} {
		result, output := preview(t, root, previewTime, code)
		if result.projectIdentity != applied.projectIdentity || len(output.Changes) != 0 {
			t.Errorf("no-op edit changed revision or saved a change: %s", result.body)
		}
	}
	evalTitle(t, root, previewTime, "Original title", applied.projectIdentity)
}

func Test_CUE_393_ConcurrentTitleCommitMakesPreviewStale(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	_, output := preview(t, root, previewTime, "report(project.title)\n"+titleEdit("Unapplied title"))
	stale := onlyChange(t, output)
	newer := previewTitle(t, root, previewTime.Add(time.Second), "Current title")
	applied := applyAt(t, root, previewTime.Add(2*time.Second), newer.ID, "Publish a concurrent title")
	receiptOf(t, applied)
	assertStaleTitle(t, applyAt(t, root, previewTime.Add(3*time.Second), stale.ID, "Try a stale title"))
	evalTitle(t, root, previewTime, "Current title", applied.projectIdentity)
}

func Test_CUE_393_InterveningEditMakesWriteOnlyPreviewStale(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	stale := previewTitle(t, root, previewTime, "Write-only title")
	newer := previewTitle(t, root, previewTime.Add(time.Second), "Intervening title")
	applied := applyAt(t, root, previewTime.Add(2*time.Second), newer.ID, "Commit an intervening title")
	receiptOf(t, applied)
	now := previewTime.Add(3 * time.Second)
	before := evalAt[[]savedChange](t, root, now, "project.changes")
	assertStaleTitle(t, applyAt(t, root, now, stale.ID, "Try a write-only preview"))
	evalTitle(t, root, now, "Intervening title", applied.projectIdentity)
	if after := evalAt[[]savedChange](t, root, now, "project.changes"); !reflect.DeepEqual(after, before) {
		t.Errorf("stale apply changed saved changes, before %+v, after %+v", before, after)
	}
}

func assertStaleTitle(t *testing.T, result commandResult) {
	t.Helper()
	diagnostic := scriptFailure(t, result, "STALE_CHANGE")
	titleRef := regexp.MustCompile(`(?i)\b(?:title|brief)\b`)
	if !slices.ContainsFunc(diagnostic.Changed, func(ref json.RawMessage) bool {
		return titleRef.Match(ref)
	}) {
		t.Errorf("stale failure must name the changed title or brief reference, got %s", result.body)
	}
}

func Test_CUE_397_InvalidEditUsesDomainDiagnosticAndSavesNothing(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	base := previewTitle(t, root, previewTime, "Valid opening title")
	applied := applyAt(t, root, previewTime, base.ID, "Establish a valid project")
	receiptOf(t, applied)
	before := evalAt[[]savedChange](t, root, previewTime, "project.changes")
	for _, invalid := range []string{"", " \t "} {
		code := titleEdit("Would otherwise be valid") + "\nproject.candidate(\"cannot be saved\")\n" + titleEdit(invalid)
		result := callScript(t, root, "", previewTime, "", "run", "-e", code)
		diagnostic := scriptFailure(t, result, "INVALID_TITLE")
		if diagnostic.Subject != "title" {
			t.Errorf("invalid title must name the title subject, got %s", result.body)
		}
	}
	after := evalAt[[]savedChange](t, root, previewTime, "project.changes")
	if !reflect.DeepEqual(before, after) {
		t.Errorf("failed validation saved a change, before %+v, after %+v", before, after)
	}
	evalTitle(t, root, previewTime, "Valid opening title", applied.projectIdentity)
	valid := previewTitle(t, root, previewTime, "Valid replacement title")
	if len(valid.Needs) != 0 {
		t.Fatalf("ordinary title edit unexpectedly requires prerequisites: %+v", valid.Needs)
	}
	result := applyAt(t, root, previewTime, valid.ID, "Accept the valid preview")
	receiptOf(t, result)
	evalTitle(t, root, previewTime, "Valid replacement title", result.projectIdentity)
}
