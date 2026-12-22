package evals_test

import (
	"os"
	"strings"
	"testing"
)

func Test_CUE_052_Alternatives(t *testing.T) {
	_, b := proposal(t)
	recipeInput(t, "option('another',take(0,3))", "run", "--propose", "-")
	list := options(t, b, 3)
	id := field(t, list[1], "id")
	receipt := choose(t, "", id)
	verdict(t, "", id, field(t, receipt, "revision"), "2", "12", "pass", "heard cleanly")
	check(t, os.Mkdir("nested", 0700))
	t.Chdir("nested")
	n := run(t, "", "next")
	r := run(t, "", "show", field(t, n, "active_id"))
	equal(t, r["active"], true)
	equal(t, r["verification"], n["verification"])
	equal(t, r["verification"], "pass")
	equal(t, r["receipt"], map[string]any(receipt))
	rows, ok := r["comparison"].([]any)
	if !ok || len(rows) != 3 {
		t.Fatalf("expected only the three alternatives, got %v", r["comparison"])
	}
	for i, row := range rows {
		item := row.(map[string]any)
		for _, k := range []string{"id", "label", "frames", "sha256"} {
			equal(t, item[k], list[i][k])
		}
		if i == 1 {
			continue
		}
		sibling := field(t, item, "id")
		equal(t, run(t, "", "show", sibling)["active"], false)
		name := field(t, item, "label")
		run(t, "", "review", sibling, "--out", name)
		equal(t, digest(bytesAt(t, name)), item["sha256"])
	}
	equal(t, run(t, "", "next"), n)
}

func Test_CUE_053_ReversedChoice(t *testing.T) {
	r, id, rev := installed(t)
	v := verdict(t, "", id, rev, "1", "10", "fail", "noisy")
	prior := run(t, "", "show", id)
	back := run(t, "", "undo", id, "--revision", rev, "--reason", "noise")
	next := run(t, "", "next")
	undo, ok := next["last_undo"].(map[string]any)
	if !ok {
		t.Fatalf("missing reversal in %v", next)
	}
	equal(t, undo["id"], id)
	equal(t, undo["revision"], back["revision"])
	equal(t, undo["reason"], "noise")
	got := run(t, "", "show", field(t, undo, "id"))
	equal(t, got["active"], false)
	equal(t, got["receipt"], map[string]any(r))
	equal(t, got["checks"], []any{v["check"]})
	equal(t, got["comparison"], prior["comparison"])
	equal(t, len(got["comparison"].([]any)), 3)
	equal(t, run(t, "", "next"), next)
	contains(t, strings.ToLower(field(t, run(t, "", "help"), "guidance")), "comparison", "show id")
}
