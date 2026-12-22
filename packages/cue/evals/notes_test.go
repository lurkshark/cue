package evals_test

import (
	"os"
	"strings"
	"testing"
)

func heard(t *testing.T, code, rev, start, end, text string) result {
	t.Helper()
	return run(t, code, "review", takeRef, "--heard", start, end, "--note", text, "--revision", rev)
}

func Test_CUE_022_Note(t *testing.T) {
	receipt := take(t, wave(8000, 1, 80))
	rev := field(t, receipt, "revision")
	page := run(t, "", "review", takeRef, "4", "32", "--out", "a.wav")
	equal(t, page["note_args"], []any{"review", takeRef, "--heard", "4", "32", "--note", "NOTE", "--revision", rev})
	heard(t, "", rev, "0", "4", "Room tone")
	saved := heard(t, "", rev, "4", "32", "Two taps — too close")
	check(t, os.Mkdir("notes", 0700))
	t.Chdir("notes")
	next := run(t, "", "next")
	for _, got := range []result{saved, next} {
		sameVersion(t, got, receipt)
		equal(t, got["sha256"], receipt["sha256"])
	}
	last, _ := next["last_note"].(map[string]any)
	equal(t, last["start_frame"], float64(4))
	equal(t, last["end_frame"], float64(32))
	equal(t, last["text"], "Two taps — too close")
	changed(t, receipt, run(t, "", "brief", "--sound", "take out bells"))
	next = run(t, "", "next")
	equal(t, next["coverage"], "unknown")
	equal(t, next["next_args"], reviewArgs(0, 80))
}

func Test_CUE_023_Unheard(t *testing.T) {
	rev := field(t, take(t, wave(8000, 2, 100000)), "revision")
	for _, tc := range []struct {
		from, to          string
		total, start, end int
	}{
		{"90000", "91000", 1000, 0, 80000},
		{"200", "400", 1200, 0, 200},
		{"100", "300", 1300, 0, 100},
		{"100", "300", 1300, 0, 100},
		{"0", "100", 1400, 400, 80400},
		{"300", "90000", 91000, 91000, 100000},
	} {
		heard(t, "", rev, tc.from, tc.to, "Signal")
		got := run(t, "", "next")
		equal(t, got["coverage"], "partial")
		equal(t, got["heard_frames"], float64(tc.total))
		equal(t, got["next_args"], reviewArgs(tc.start, tc.end))
	}
	before := run(t, "", "next")
	run(t, "", "review", takeRef, "91000", "100000", "--out", "tail.wav")
	equal(t, run(t, "", "next"), before)
	heard(t, "", rev, "91000", "100000", "Tail")
	got := run(t, "", "next")
	equal(t, got["coverage"], "complete")
	equal(t, got["heard_frames"], float64(100000))
	if _, ok := got["next_args"]; ok {
		t.Fatal("unexpected page after full coverage")
	}
	contains(t, strings.ToLower(field(t, got, "guidance")), "approval")
}

func Test_CUE_024_InvalidNote(t *testing.T) {
	rev := field(t, take(t, wave(8000, 1, 80)), "revision")
	heard(t, "", rev, "10", "20", "existing")
	before := run(t, "", "next")
	for _, pair := range [][2]string{{"-1", "2"}, {"0", "x"}, {"3", "1"}, {"2", "2"}, {"1", "81"}} {
		heard(t, "INVALID_RANGE", rev, pair[0], pair[1], "test")
		equal(t, run(t, "", "next"), before)
	}
	heard(t, "STALE_PROJECT", "old", "0", "10", "test")
	equal(t, run(t, "", "next"), before)
	heard(t, "INVALID_NOTE", rev, "0", "10", " \t")
	equal(t, run(t, "", "next"), before)
}
