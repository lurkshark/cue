package evals_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func installed(t *testing.T) (result, string, string) {
	_, b := proposal(t)
	id := field(t, options(t, b, 3)[1], "id")
	r := choose(t, "", id)
	return r, id, field(t, r, "revision")
}
func verdict(t *testing.T, code, id, rev, start, end, outcome, text string) result {
	t.Helper()
	return run(t, code, "verify", id, "--revision", rev, "--heard", start, end, "--result", outcome, "--note", text)
}
func Test_CUE_048_Verdict(t *testing.T) {
	r, id, rev := installed(t)
	page := run(t, "", "review", "edit", "2", "14", "--out", "splice")
	equal(t, page["verify_args"], []any{"verify", id, "--revision", rev, "--heard", "2", "14", "--result", "RESULT", "--note", "TEXT"})
	check(t, os.Mkdir("nested", 0700))
	var history []any
	for i, res := range []string{"fail", "pass"} {
		text := []string{"possible click", "checked against original, natural transient"}[i]
		v := verdict(t, "", id, rev, "2", "14", res, text)
		sameVersion(t, v, r)
		c := v["check"].(map[string]any)
		for _, k := range []string{"id", "revision", "sha256"} {
			equal(t, c[k], field(t, r, k))
		}
		equal(t, c["start_frame"], float64(2))
		equal(t, c["end_frame"], float64(14))
		equal(t, c["result"], res)
		equal(t, c["text"], text)
		history = append(history, c)
		if i == 0 {
			t.Chdir("nested")
		}
		n := run(t, "", "next")
		sameVersion(t, n, r)
		equal(t, n["verification"], res)
		equal(t, n["approval"], "pending")
		contains(t, fmt.Sprint(n), "cue show", id)
		equal(t, run(t, "", "show", id)["checks"], history)
	}
}

func Test_CUE_049_CheckScope(t *testing.T) {
	_, id, rev := installed(t)
	heard(t, "", rev, "1", "5", "raw partial")
	verdict(t, "", id, rev, "0", "15", "pass", "clear")
	next := run(t, "", "next")
	equal(t, next["coverage"], "partial")
	equal(t, next["heard_frames"], float64(4))
	history := run(t, "", "show", id)["checks"]
	for _, v := range [][]string{{"STALE_PROJECT", "wrong", rev, "0", "4", "pass", "ok"}, {"STALE_PROJECT", id, "old", "0", "4", "pass", "ok"}, {"INVALID_RANGE", id, rev, "4", "4", "pass", "ok"}, {"INVALID_RANGE", id, rev, "0", "16", "pass", "ok"}, {"INVALID_RANGE", id, rev, "-1", "5", "pass", "ok"}, {"INVALID_VERIFICATION", id, rev, "0", "4", "maybe", "ok"}, {"INVALID_VERIFICATION", id, rev, "0", "4", "pass", " "}} {
		verdict(t, v[0], v[1], v[2], v[3], v[4], v[5], v[6])
		equal(t, run(t, "", "next"), next)
		equal(t, run(t, "", "show", id)["checks"], history)
	}
	run(t, "", "brief", "--sound", "rethink")
	equal(t, run(t, "", "next")["verification"], "pending")
	equal(t, run(t, "", "show", id)["checks"], history)
	contains(t, strings.ToLower(field(t, run(t, "", "help"), "guidance")), "listen", "verify", "approval")
}
