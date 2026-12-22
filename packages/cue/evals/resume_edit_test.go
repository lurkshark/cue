package evals_test

import (
	"strings"
	"testing"
)

func Test_CUE_019_EditFocus(t *testing.T) {
	r, _, _ := installed(t)
	n := run(t, "", "next")
	sameVersion(t, n, r)
	equal(t, n["stage"], "edit")
	equal(t, n["edit_frames"], float64(15))
	equal(t, n["frames"], float64(9))
	equal(t, n["coverage"], "unknown")
	equal(t, n["raw_next_args"], reviewArgs(0, 9))
}

func Test_CUE_023_RawGap(t *testing.T) {
	_, _, rev := installed(t)
	heard(t, "", rev, "4", "9", "end")
	n := run(t, "", "next")
	equal(t, n["coverage"], "partial")
	equal(t, n["heard_frames"], float64(5))
	equal(t, n["raw_next_args"], reviewArgs(0, 4))
	equal(t, n["next_args"], []any{"review", "edit", "--out", "PATH"})
	run(t, "", "review", "edit", "--out", "current")
	equal(t, run(t, "", "next"), n)
	heard(t, "", rev, "0", "4", "beginning")
	n = run(t, "", "next")
	equal(t, n["coverage"], "complete")
	equal(t, n["raw_next_args"], nil)
	equal(t, n["next_args"], []any{"review", "edit", "--out", "PATH"})
	contains(t, strings.ToLower(field(t, n, "guidance")), "approval")
}

func Test_CUE_049_ResumeDecision(t *testing.T) {
	_, id, rev := installed(t)
	for _, status := range []string{"pending", "fail", "pass"} {
		want := []any{"review", "edit", "--out", "PATH"}
		if status != "pending" {
			verdict(t, "", id, rev, "1", "10", status, "timing check")
			want = []any{"show", id}
		}
		n := run(t, "", "next")
		equal(t, n["verification"], status)
		equal(t, n["next_args"], want)
		contains(t, strings.ToLower(field(t, n, "guidance")), "edit")
	}
	run(t, "", "brief", "--sound", "new direction")
	equal(t, run(t, "", "next")["next_args"], []any{"review", "edit", "--out", "PATH"})
}
