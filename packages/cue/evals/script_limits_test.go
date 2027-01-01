package evals_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func readHostLimits(t *testing.T, root, config string) map[string]int64 {
	t.Helper()
	result := callScript(t, root, "", previewTime, config, "help", "limits")
	return successJSON[struct{ Limits map[string]int64 }](t, result).Limits
}

func Test_CUE_387_HostLimitsAreEnforcedAndReported(t *testing.T) {
	root := t.TempDir()
	id := initProject(t, root)
	defaults := readHostLimits(t, root, "")
	if defaults["program_bytes"] != 1<<20 || defaults["steps"] != 4_000_000 {
		t.Errorf("expected a 1 MiB program limit and four million steps, got %v", defaults)
	}
	code := titleEdit("Must not escape the failed preview") + "\nproject.candidate(\"Before limit\")\n"
	path := filepath.Join(t.TempDir(), "large-argument.star")
	requireOK(t, os.WriteFile(path, []byte(code), 0o600))
	for _, test := range []struct {
		name  string
		limit int64
		args  []string
		input string
	}{
		{"program_bytes", 256, []string{"run", "-"}, code + strings.Repeat("# padding\n", 40)},
		{"argument_bytes", 8, []string{"run", path}, ""},
		{"steps", 120, []string{"run", "-e", code + "def loop():\n    for i in range(10000):\n        item = i + 1\nloop()"}, ""},
		{"result_bytes", 1024, []string{"run", "-e", code + "report(\"result\" * 1000)"}, ""},
		{"time_ms", 10, []string{"run", "-e", code + "report(max(range(100000000)))"}, ""},
		{"memory_bytes", 2 << 20, []string{"run", "-e", code + "values = [0] * 500000"}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := "{\"" + test.name + "\":" + strconv.FormatInt(test.limit, 10) + "}"
			if defaults[test.name] <= test.limit {
				t.Errorf("default %s must be finite and higher than %d, got %v", test.name, test.limit, defaults)
			}
			effective := readHostLimits(t, root, config)
			for key, limit := range defaults {
				want := limit
				if key == test.name {
					want = test.limit
				}
				if effective[key] != want {
					t.Errorf("effective %s is %d, want %d", key, effective[key], want)
				}
			}
			result := callScript(t, root, test.input, previewTime, config, test.args...)
			diagnostic := scriptFailure(t, result, "LIMIT_EXCEEDED")
			if diagnostic.Limit != test.name {
				t.Errorf("expected failure on %s, got %s", test.name, result.body)
			}
			if changes := evalAt[[]savedChange](t, root, previewTime, "project.changes"); len(changes) != 0 {
				t.Errorf("limit exhaustion saved partial changes: %+v", changes)
			}
			assertIntake(t, runCommand(t, "--project", root, "next"), id)
		})
	}

	for _, args := range [][]string{{"eval", strings.Repeat(" ", 300) + "1"}, {"run", "-e", strings.Repeat("# padding\n", 40)}, {"run", path}} {
		result := callScript(t, root, "", previewTime, `{"program_bytes":64}`, args...)
		diagnostic := scriptFailure(t, result, "LIMIT_EXCEEDED")
		if diagnostic.Limit != "program_bytes" {
			t.Errorf("expected every source route to enforce program_bytes, got %s", result.body)
		}
	}
}

func Test_CUE_395_DefaultScriptTimeAndCatalogWaitAreIndependent(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	if limits := readHostLimits(t, root, ""); limits["time_ms"] != 15_000 {
		t.Errorf("default script time must be 15 seconds, got %v", limits)
	}
	db := openCatalogFixture(t, root)
	connection := lockCatalog(t, db)
	const hold = 450 * time.Millisecond
	released := make(chan error, 1)
	timer := time.AfterFunc(hold, func() {
		_, err := connection.ExecContext(context.Background(), "ROLLBACK")
		released <- err
	})
	defer timer.Stop()
	start := time.Now()
	result := callScript(t, root, "", previewTime, `{"time_ms":100}`, "run", "-e", "report(42)")
	elapsed := time.Since(start)
	requireOK(t, <-released)
	if elapsed < hold-60*time.Millisecond {
		t.Errorf("run returned after %v while the catalog was locked", elapsed)
	}
	output := decodePreview(t, result)
	if len(output.Reports) != 1 || !bytes.Equal(output.Reports[0], []byte("42")) {
		t.Errorf("script must finish after the catalog wait, got %s", result.body)
	}
}

func Test_CUE_395_DefaultExecutionDeadline(t *testing.T) {
	root := t.TempDir()
	initial := initProject(t, root)
	// all consumes a lazy range of positive values, with few script steps and
	// no large result. Repeating it keeps work available until the deadline.
	code := titleEdit("Must not escape the timed-out preview") + "\nproject.candidate(\"Before timeout\")\n" +
		"for i in range(100):\n    all(range(1, 2147483647))"
	process := newScriptProcess(t, root, previewTime, "run", "-e", code)
	start := time.Now()
	requireOK(t, process.command.Start())
	const deadline = 15 * time.Second
	watchdog := time.AfterFunc(deadline+10*time.Second, func() { _ = process.command.Process.Kill() })
	defer watchdog.Stop()
	result := process.result(t)
	elapsed := time.Since(start)
	diagnostic := scriptFailure(t, result, "LIMIT_EXCEEDED")
	if diagnostic.Limit != "time_ms" {
		t.Errorf("expected the default time limit, got %s", result.body)
	}
	if elapsed < deadline-100*time.Millisecond || elapsed > deadline+time.Second {
		t.Errorf("default time limit ended the run after %v, want about %v", elapsed, deadline)
	}
	if changes := evalAt[[]savedChange](t, root, previewTime, "project.changes"); len(changes) != 0 {
		t.Errorf("time limit saved partial changes: %+v", changes)
	}
	assertIntake(t, runCommand(t, "--project", root, "next"), initial)
}
