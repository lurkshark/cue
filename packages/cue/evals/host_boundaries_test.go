package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const (
	hostedEnvSecret  = "synthetic-host-credential"
	discardedReport  = "discard this earlier report"
	hostedLimitEnv   = "CUE_HOST_LIMITS"
	hostedPageBudget = 1024
)

func Test_CUE_073_RuntimeRejectsAmbientAccess(t *testing.T) {
	root, current, _ := sceneBookProject(t, "integrated-scene@1")
	caller := t.TempDir()
	t.Chdir(caller)
	const private = "a private local fixture"
	writeStory(t, "private.txt", private)
	const moduleOutput = "a module must never run on load"
	writeStory(t, "module.star", "print("+strconv.Quote(moduleOutput)+")\nvalue = 27\n")
	t.Setenv("CUE_EVAL_SECRET", hostedEnvSecret)
	beforeProject, beforeCaller := snapshotTree(t, root), snapshotTree(t, caller)
	call, now := newHostedBoundary(t, nil)

	for _, tc := range []struct{ name, statement string }{
		{"filesystem", `report(open("private.txt").read())`},
		{"process", `subprocess.run(["cue", "--help"])`},
		{"environment", `report(getenv("CUE_EVAL_SECRET"))`},
		{"credentials", `report(credentials.get("CUE_EVAL_SECRET"))`},
		{"network", `http.get("https://cue-eval.invalid/")`},
		{"database", `report(sqlite.connect("private.txt"))`},
		{"load", "load(" + strconv.Quote(filepath.Join(caller, "module.star")) + ", \"value\")\nreport(value)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, stderr := call(t, now, "report("+strconv.Quote(discardedReport)+")\n"+tc.statement+"\n",
				"--project", root, "run", "-")
			assertHostedRejection(t, result)
			for _, secret := range []string{private, hostedEnvSecret, moduleOutput} {
				if bytes.Contains(result.body, []byte(secret)) || strings.Contains(stderr, secret) {
					t.Errorf("runtime exposed private contents %q", secret)
				}
			}
		})
	}
	assertTree(t, root, beforeProject)
	assertTree(t, caller, beforeCaller)
	assertLedgerSuccess(t, runRecordingCommand(t, "--project", root, "status"), current)
}

func Test_CUE_073_OnlyExplicitInputIsExecutedAndEvalRejectsEffects(t *testing.T) {
	root, current, _ := sceneBookProject(t, "integrated-scene@1")
	const recipe = `report("explicit invocation")`
	writeStory(t, "recipe.star", recipe)
	source := importStory(t, current, "recipe.star", "recipe")
	current, _ = answerInterview(t, source.projectIdentity, "title", recipe)
	before := snapshotTree(t, root)
	assertStory(t, current, source.Ref, recipe)
	assertHostedValue(t, evalHosted(t, "project.title"), recipe)
	assertHostedValue(t, evalHosted(t, strconv.Quote(recipe)), recipe)
	literal := hostedCommand(t, "report(project.title)\n", "run", "-")
	assertLedgerSuccess(t, literal, current)
	var receipt struct{ Reports []string }
	requireOK(t, json.Unmarshal(literal.body, &receipt))
	if !slices.Equal(receipt.Reports, []string{recipe}) {
		t.Errorf("report must return the literal title, got %s", literal.body)
	}
	explicit := hostedCommand(t, "", "run", "recipe.star")
	assertLedgerSuccess(t, explicit, current)
	receipt.Reports = nil
	requireOK(t, json.Unmarshal(explicit.body, &receipt))
	if !slices.Equal(receipt.Reports, []string{"explicit invocation"}) {
		t.Errorf("explicit run must execute the recipe bytes, got %s", explicit.body)
	}

	call, now := newHostedBoundary(t, nil)
	for _, expr := range []string{
		`project.scenes.clear()`,
		`report("unexpected report")`,
		`print("unexpected output")`,
	} {
		t.Run(expr, func(t *testing.T) {
			result, stderr := call(t, now, "", "eval", expr)
			assertHostedRejection(t, result)
			if strings.Contains(stderr, "unexpected output") {
				t.Errorf("eval emitted print output on stderr: %q", stderr)
			}
		})
	}
	assertTree(t, root, before)
	assertLedgerSuccess(t, runRecordingCommand(t, "status"), current)
}

func Test_CUE_074_APIExposesEffectiveLimitsWithoutProject(t *testing.T) {
	t.Chdir(t.TempDir())
	call, now := newHostedBoundary(t, nil)
	result, _ := call(t, now, "", "api", "limits")
	defaults := readHostedLimits(t, result)
	for _, name := range []string{"program_bytes", "argument_bytes", "steps", "result_bytes", "time_ms"} {
		if defaults[name] <= 0 {
			t.Errorf("api limits needs a positive finite %s, got %s", name, result.body)
		}
	}

	call, now = newHostedBoundary(t, map[string]int{"steps": 64})
	result, _ = call(t, now, "", "api", "limits")
	effective := readHostedLimits(t, result)
	if effective["steps"] != 64 || effective["program_bytes"] != defaults["program_bytes"] {
		t.Errorf("expected the supplied step cap and the default program cap, got %s", result.body)
	}
}

func Test_CUE_074_ProgramAndArgumentLimitsCountBytes(t *testing.T) {
	root, current, _ := sceneBookProject(t, "integrated-scene@1")
	const programBytes = 96
	const argumentBytes = 48
	padding := func(prefix string) string {
		return prefix + strings.Repeat("é", (programBytes-len(prefix))/2) +
			strings.Repeat(" ", (programBytes-len(prefix))%2)
	}
	script := padding("report(\"ok\")\n# ")
	expr := padding("\"ok\" # ")
	writeStory(t, "fits.star", script)
	writeStory(t, "exceeds.star", script+"a")
	longPath := strings.Repeat("é", 24) + ".star"
	writeStory(t, longPath, script)
	before := snapshotTree(t, root)
	call, now := newHostedBoundary(t, map[string]int{"program_bytes": programBytes, "argument_bytes": argumentBytes})

	for _, tc := range []struct {
		name, stdin string
		args        []string
		wantLimit   bool
	}{
		{"stdin fits", script, []string{"run", "-"}, false},
		{"stdin exceeds", script + "a", []string{"run", "-"}, true},
		{"file fits", "", []string{"run", "fits.star"}, false},
		{"file exceeds", "", []string{"run", "exceeds.star"}, true},
		{"expression fits", "", []string{"eval", expr}, false},
		{"expression exceeds", "", []string{"eval", expr + "a"}, true},
		{"path exceeds", "", []string{"run", longPath}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, _ := call(t, now, tc.stdin, tc.args...)
			if tc.wantLimit {
				assertHostedLimit(t, result)
			} else if tc.args[0] == "eval" {
				if result.status != 0 {
					t.Fatalf("expression at the byte limit failed: %s", result.body)
				}
				assertHostedValue(t, result.body, "ok")
			} else {
				assertLedgerSuccess(t, result, current)
			}
		})
	}
	assertTree(t, root, before)
}

func Test_CUE_074_ExecutionAndResultExhaustionDiscardEarlierReports(t *testing.T) {
	root, current, _ := sceneBookProject(t, "integrated-scene@1")
	before := snapshotTree(t, root)
	for _, tc := range []struct {
		name, script string
		limit        map[string]int
	}{
		{"steps", "for i in range(250):\n    pass\n", map[string]int{"steps": 64}},
		{"elapsed time", "for i in range(10000):\n    project.scene(\"01\").id\n", map[string]int{"time_ms": 1}},
		{"result bytes", "for i in range(12):\n    report('\"' * 32)\n", map[string]int{"result_bytes": 768}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := "report(" + strconv.Quote(discardedReport) + ")\n" + tc.script
			baseline, now := newHostedBoundary(t, nil)
			ok, _ := baseline(t, now, script, "run", "-")
			assertLedgerSuccess(t, ok, current)

			limited, _ := newHostedBoundary(t, tc.limit)
			failure, _ := limited(t, now, script, "run", "-")
			assertHostedLimit(t, failure)
			assertNoHostedReports(t, failure)
		})
	}
	t.Run("oversized eval value", func(t *testing.T) {
		call, now := newHostedBoundary(t, map[string]int{"result_bytes": 768})
		result, _ := call(t, now, "", "eval", `"ordinary text" * 128`)
		assertHostedLimit(t, result)
	})
	assertTree(t, root, before)
	assertLedgerSuccess(t, runRecordingCommand(t, "status"), current)
}

func readHostedLimits(t *testing.T, result commandResult) map[string]int {
	t.Helper()
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("api limits failed: %s", result.body)
	}
	var receipt struct{ Limits map[string]int }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	return receipt.Limits
}

func assertHostedRejection(t *testing.T, result commandResult) {
	t.Helper()
	if result.status == 0 {
		t.Fatalf("expected rejection, got success with %.500s", result.body)
	}
	assertInterviewRejection(t, result)
	var receipt struct {
		Error struct {
			Line      int
			Operation string
		}
	}
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if result.Error.Code == "USAGE" || receipt.Error.Line < 1 || receipt.Error.Operation == "" {
		t.Errorf("expected a located script diagnostic, got %s", result.body)
	}
	assertNoHostedReports(t, result)
}

func assertHostedLimit(t *testing.T, result commandResult) {
	t.Helper()
	if result.status == 0 || result.Error.Code != "LIMIT_EXCEEDED" {
		t.Fatalf("expected LIMIT_EXCEEDED, got status %d and %.500s", result.status, result.body)
	}
	assertInterviewRejection(t, result)
}

func assertNoHostedReports(t *testing.T, result commandResult) {
	t.Helper()
	var receipt struct{ Reports []json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if len(receipt.Reports) != 0 || bytes.Contains(result.body, []byte(discardedReport)) {
		t.Errorf("failed invocation published a report: %.500s", result.body)
	}
}

func newHostedBoundary(t *testing.T, limits map[string]int) (func(*testing.T, time.Time, string, ...string) (commandResult, string), time.Time) {
	t.Helper()
	cache := t.TempDir()
	var limitJSON []byte
	if len(limits) > 0 {
		var err error
		limitJSON, err = json.Marshal(limits)
		requireOK(t, err)
	}
	getenv := func(key string) string {
		switch key {
		case hostedLimitEnv:
			return string(limitJSON)
		case "XDG_CACHE_HOME":
			return cache
		case "CUE_EVAL_SECRET":
			return hostedEnvSecret
		default:
			return ""
		}
	}
	return func(t *testing.T, at time.Time, stdin string, args ...string) (commandResult, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		status := cue.RunWith(args, strings.NewReader(stdin), &stdout, &stderr,
			getenv, func() time.Time { return at }, recordingOfflineTransport{t})
		body := bytes.TrimSpace(stdout.Bytes())
		var result commandResult
		if len(body) > 0 && body[0] == '{' {
			requireOK(t, json.Unmarshal(body, &result))
		} else if !json.Valid(body) || status != 0 {
			t.Fatalf("cue must emit one JSON value, got status %d and stdout %.500q, stderr %q", status, body, stderr.String())
		}
		result.status, result.body, result.stdoutBytes = status, body, stdout.Len()
		return result, stderr.String()
	}, time.UnixMilli(1900000000000)
}

func Test_CUE_075_ProjectedPagesPreserveSnapshotAndProjectScope(t *testing.T) {
	root, current, document, want := hostedPageProject(t)
	snapshot := current
	call, now := newHostedBoundary(t, map[string]int{"result_bytes": hostedPageBudget})
	const script = `report(project.scenes, fields=["title", "id"])`
	start, _ := call(t, now, script, "run", "-")
	assertLedgerSuccess(t, start, snapshot)
	assertHostedPageTransport(t, start)
	var receipt struct{ Reports []hostedReportPage }
	requireOK(t, json.Unmarshal(start.body, &receipt))
	if len(receipt.Reports) != 1 {
		t.Fatalf("expected one projected report, got %.500s", start.body)
	}
	first := receipt.Reports[0]
	assertHostedContinuation(t, first, now)

	last := want[len(want)-1][1]
	document.Title = "A title committed after the query"
	current = writeBookScene(t, current, last, document, "--base", current.Revision)
	otherRoot := filepath.Join(t.TempDir(), "other")
	other := initProject(t, otherRoot)
	t.Chdir(otherRoot)
	assertIntake(t, runRecordingCommand(t, "next"), other)
	for _, args := range [][]string{{"show", first.Next}, {"--project", otherRoot, "show", first.Next}} {
		result, _ := call(t, now, "", args...)
		assertInterviewRejection(t, result)
		if bytes.Contains(result.body, []byte(want[1][0])) || bytes.Contains(result.body, []byte(`"rows"`)) {
			t.Errorf("another project obtained report data: %.500s", result.body)
		}
	}

	var rows [][]string
	for page := first; ; {
		if !slices.Equal(page.Fields, []string{"title", "id"}) || page.Total != len(want) || len(page.Rows) == 0 {
			t.Fatalf("page must preserve fields and total and contain rows: %+v", page)
		}
		rows = append(rows, page.Rows...)
		if remaining := len(want) - len(rows); remaining < 0 || page.Omitted != remaining || (page.Next != "") != (remaining > 0) {
			t.Fatalf("read %d/%d rows, got omitted %d and next %q", len(rows), len(want), page.Omitted, page.Next)
		}
		if page.Next == "" {
			break
		}
		result, _ := call(t, time.UnixMilli(first.ExpiresAt-1), "", "--project", root, "show", page.Next)
		assertLedgerSuccess(t, result, snapshot)
		assertHostedPageTransport(t, result)
		page = hostedReportPage{}
		requireOK(t, json.Unmarshal(result.body, &page))
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("pages must reconstruct the projected rows in snapshot order, got %q, want %q", rows, want)
	}

	expired, _ := call(t, time.UnixMilli(first.ExpiresAt), "", "--project", root, "show", first.Next)
	assertPlaybackFailure(t, expired, "REPORT_PAGE_EXPIRED", `(?i)\b(re[- ]?run|repeat)\b|\brun\b.*\b(original|same|query)\b`)
	if bytes.Contains(expired.body, []byte(`"rows"`)) {
		t.Errorf("expired reference exposed report rows: %s", expired.body)
	}
	assertLedgerSuccess(t, runRecordingCommand(t, "--project", root, "status"), current)
}

func Test_CUE_075_LargeEvalReturnsOnlyBoundedObjectSummaries(t *testing.T) {
	root, current, _, want := hostedPageProject(t)
	current, take := importRecording(t, current,
		writeRecordingWAV(t, t.TempDir(), "reading.wav", 4200), "z-opening", "performance", "opening:reading")
	call, now := newHostedBoundary(t, map[string]int{"result_bytes": hostedPageBudget})
	result, _ := call(t, now, "", "eval", "project.scenes")
	if result.status != 0 || !bytes.HasPrefix(result.body, []byte("{")) {
		t.Fatalf("large eval needs a page of object summaries, got status %d and %.500s", result.status, result.body)
	}
	assertHostedPageTransport(t, result)
	var page hostedReportPage
	requireOK(t, json.Unmarshal(result.body, &page))
	assertHostedContinuation(t, page, now)
	var ids []string
	for {
		for _, item := range page.Items {
			ids = append(ids, assertHostedObjectSummary(t, item))
		}
		if remaining := len(want) - len(ids); len(page.Items) == 0 || page.Total != len(want) ||
			remaining < 0 || page.Omitted != remaining || (page.Next != "") != (remaining > 0) {
			t.Fatalf("read %d/%d summaries, got total %d, omitted %d and next %q", len(ids), len(want), page.Total, page.Omitted, page.Next)
		}
		if page.Next == "" {
			break
		}
		result, _ = call(t, now, "", "show", page.Next)
		assertLedgerSuccess(t, result, current)
		assertHostedPageTransport(t, result)
		page = hostedReportPage{}
		requireOK(t, json.Unmarshal(result.body, &page))
	}
	for i, id := range ids {
		if id != want[i][1] {
			t.Errorf("summary %d identifies %q, want %q", i, id, want[i][1])
		}
	}
	result, _ = call(t, now, "", "--project", root, "eval", `project.scene("z-opening").take("performance")`)
	if result.status != 0 || assertHostedObjectSummary(t, result.body) != strings.TrimPrefix(take.Ref, "take:") {
		t.Errorf("retained recording needs a plain identity summary, got %s", result.body)
	}
	assertHostedPageTransport(t, result)
}

type hostedReportPage struct {
	Fields    []string
	Rows      [][]string
	Items     []json.RawMessage
	Total     int
	Omitted   int
	Next      string
	ExpiresAt int64 `json:"expires_at"`
}

func hostedPageProject(t *testing.T) (string, projectIdentity, sceneDocument, [][]string) {
	t.Helper()
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	doc := readyScene(source)
	want := [][]string{{"", "01"}}
	for i := range 20 {
		id := fmt.Sprintf("a-window-%02d", 20-i)
		if i == 0 {
			id = "z-opening"
		}
		doc.Title = fmt.Sprintf("Harbor scene %02d — %s", i, strings.Repeat("海", 16))
		current = writeBookScene(t, current, id, doc)
		want = append(want, []string{doc.Title, id})
	}
	return root, current, doc, want
}

func assertHostedPageTransport(t *testing.T, result commandResult) {
	t.Helper()
	if result.stdoutBytes > hostedPageBudget {
		t.Errorf("encoded response is %d bytes, cap is %d", result.stdoutBytes, hostedPageBudget)
	}
	for _, media := range []string{`"audio_url"`, `"samples"`, `"pcm"`, "data:audio/"} {
		if bytes.Contains(result.body, []byte(media)) {
			t.Errorf("response contains implicit media %q", media)
		}
	}
}

func assertHostedContinuation(t *testing.T, page hostedReportPage, now time.Time) {
	t.Helper()
	if page.Omitted <= 0 || page.Next == "" || page.ExpiresAt <= now.UnixMilli() {
		t.Fatalf("large report needs omitted rows and a retrievable, expiring continuation, got total %d, omitted %d, next %q and expiry %d",
			page.Total, page.Omitted, page.Next, page.ExpiresAt)
	}
}

func assertHostedObjectSummary(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var item map[string]string
	requireOK(t, json.Unmarshal(raw, &item))
	if len(item) != 3 || item["id"] == "" || item["type"] == "" || item["revision"] == "" {
		t.Errorf("expected only object identity, type and revision, got %s", raw)
	}
	return item["id"]
}

func Test_CUE_074_DecodedFrameBudget(t *testing.T) {
	const frames = 481
	f := newImmutableClipFixture(t, 48000, 2, listenStereoSamples(frames))
	const script = "report(\"" + discardedReport + "\")\nreport(" + clipTakeAudio + ")"
	run := func(limit int) commandResult {
		call, now := newHostedBoundary(t, map[string]int{"decoded_frames": limit})
		result, _ := call(t, now, script, "--project", f.root, "run", "-")
		return result
	}
	assertLedgerSuccess(t, run(frames), f.current)
	before := snapshotTree(t, f.root)
	result := run(frames - 1)
	assertHostedLimit(t, result)
	assertWorkflowGuidance(t, result.body, "decoded_frames")
	assertNoHostedReports(t, result)
	assertTree(t, f.root, before)
}

func Test_CUE_267_DefaultStepBudgetAllowsFiftyThousandPasses(t *testing.T) {
	root, current, _ := sceneBookProject(t, "integrated-scene@1")
	call, now := newHostedBoundary(t, nil)
	limits, _ := call(t, now, "", "api", "limits")
	if steps := readHostedLimits(t, limits)["steps"]; steps != 4_000_000 {
		t.Errorf("default step limit = %d, want 4000000", steps)
	}

	const script = `def count():
    d = {"k": 49999}
    for i in range(50000):
        last = d["k"] == i
        n = i + 1
    return n if last else 0
report(count())
`
	result, _ := call(t, now, script, "--project", root, "run", "-")
	assertLedgerSuccess(t, result, current)
	var receipt struct{ Reports []int }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if !slices.Equal(receipt.Reports, []int{50_000}) {
		t.Errorf("expected the last iteration to report 50000, got %s", result.body)
	}
}
