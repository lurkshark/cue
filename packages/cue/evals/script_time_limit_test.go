package evals_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func Test_CUE_074_TimeLimitInterruptsSingleOperations(t *testing.T) {
	root, base, document := workingProject(t)
	const timeLimitMS = 1000
	// Include time for project inspection, cancellation, and scheduling in CI.
	const responseDeadline = 2500 * time.Millisecond
	const earlierReport = `report("` + discardedReport + `")` + "\n"
	const staged = workingLineEdit + earlierReport
	const slowBuiltin = staged + `def find_peak():
    return max(range(300000000))
report(find_peak())
`
	// The repeated lists share storage within each operand, but equality
	// compares each pair of elements across the two independent operands.
	const slowOperator = earlierReport + `left = [[[0] * 200] * 2000] * 1000
right = [[[0] * 200] * 2000] * 1000
report(left == right)
`
	// Hashing follows both branches of each tuple, even when they share a value.
	key := "0"
	for range 29 {
		key = "(lambda t: (t, t))(" + key + ")"
	}
	slowExpression := "(\n    {" + key + ": 1}\n)"
	applyArgs := workingApplyArgs("time-limit-rollback", workingReason, "-")
	call, now := newHostedBoundary(t, map[string]int{"time_ms": timeLimitMS})

	for _, tc := range []struct {
		name, stdin string
		args        []string
		line        int
	}{
		{"built-in during apply", slowBuiltin, applyArgs, 4},
		{"list equality during preview", slowOperator, []string{"run", "-"}, 4},
		{"dictionary key in eval", "", []string{"eval", slowExpression}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"--project", root}, tc.args...)
			start := time.Now()
			result, _ := call(t, now, tc.stdin, args...)
			elapsed := time.Since(start)
			if elapsed < timeLimitMS*time.Millisecond || elapsed > responseDeadline {
				t.Errorf("time limit of %d ms returned after %s, want between the limit and %s", timeLimitMS, elapsed, responseDeadline)
			}
			assertHostedLimit(t, result)
			assertWorkingErrorLine(t, result, tc.line)
			assertNoHostedReports(t, result)
			var response struct {
				Error   struct{ Message string }
				Receipt json.RawMessage
			}
			requireOK(t, json.Unmarshal(result.body, &response))
			if !strings.Contains(response.Error.Message, "time_ms") {
				t.Errorf("expected the time_ms limit, got %s", result.body)
			}
			if len(response.Receipt) != 0 {
				t.Errorf("timed-out command returned an apply receipt: %s", result.body)
			}
		})
	}

	assertBookDocument(t, base, "scene:01", document)
	assertLedgerSuccess(t, runRecordingCommand(t, "--project", root, "status"), base)
	retry := hostedCommand(t, staged, append([]string{"--project", root}, applyArgs...)...)
	readWorkingCommit(t, retry, base, workingReason, true)
	document.Cues[1].Text = workingLine
	assertBookDocument(t, retry.projectIdentity, "scene:01", document)
}

func Test_CUE_268_DefaultScriptDeadline(t *testing.T) {
	root, current, document := workingProject(t)
	call, now := newHostedBoundary(t, nil)
	limits, _ := call(t, now, "", "api", "limits")
	if ms := readHostedLimits(t, limits)["time_ms"]; ms != 15_000 {
		t.Errorf("default time_ms = %d, want 15000", ms)
	}

	// Block the apply so the script reaches its deadline regardless of CPU speed.
	release := holdCatalogWriteLock(t, openDeliveryCatalog(t, root))
	args := append([]string{"--project", root}, workingApplyArgs("blocked-apply", workingReason, "-")...)
	start := time.Now()
	result, _ := call(t, now, workingLineEdit, args...)
	elapsed := time.Since(start)
	release()
	if elapsed < 15*time.Second || elapsed > 18*time.Second {
		t.Errorf("blocked script returned after %s, want 15s plus up to 3s for command overhead", elapsed)
	}
	assertHostedLimit(t, result)
	assertBookDocument(t, current, "scene:01", document)
}

func Test_CUE_269_BudgetWaitsPastScriptDeadline(t *testing.T) {
	root := t.TempDir()
	current := initProject(t, root)
	host := newQuoteHost(t, root)
	db := openDeliveryCatalog(t, root)
	var mode string
	requireOK(t, db.QueryRow("PRAGMA journal_mode = DELETE").Scan(&mode))
	if mode != "delete" {
		t.Fatalf("expected rollback-journal mode, got %q", mode)
	}
	reader, err := db.Begin()
	requireOK(t, err)
	defer reader.Rollback()
	var count int
	requireOK(t, reader.QueryRow("SELECT count(*) FROM sqlite_schema").Scan(&count))

	// Keep the writer from committing until just past the 15-second script limit.
	released := make(chan error, 1)
	timer := time.AfterFunc(16*time.Second, func() { released <- reader.Rollback() })
	defer timer.Stop()
	start := time.Now()
	result := host.call(t, "", "budget", "--set", "123")
	if elapsed := time.Since(start); elapsed <= 15*time.Second {
		t.Fatalf("budget returned after %s while the catalog was locked: %s", elapsed, result.body)
	}
	requireOK(t, <-released)
	want := spendBudget{limit: 123, available: 123}
	assertSpendBudget(t, result, current, want)
	assertSpendBudget(t, host.playback.reopen(t, root, host.at, "budget"), current, want)
}
