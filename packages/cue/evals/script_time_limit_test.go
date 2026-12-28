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
