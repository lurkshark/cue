package evals_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func pin(t *testing.T, rev string) result {
	t.Helper()
	return run(t, "", "issue", "1", "--revision", rev, "--expect", "late", "--compare", "edit to keep voice over retake or acceptance")
}

func Test_CUE_035_Citation(t *testing.T) {
	r := take(t, wave(24000, 1, 200))
	rev := field(t, r, "revision")
	heard(t, "", rev, "50", "100", "early")
	heard(t, "", rev, "100", "180", "tail")
	cited := run(t, "", "show", "notes")["notes"].([]any)[0]
	got := pin(t, rev)
	sameVersion(t, got, r)
	issue := got["issue"].(map[string]any)
	id := field(t, issue, "id")
	obs := issue["observation"].(map[string]any)
	equal(t, obs["sha256"], field(t, r, "sha256"))
	equal(t, obs["revision"], rev)
	equal(t, obs["start_frame"], float64(50))
	equal(t, obs["end_frame"], float64(100))
	equal(t, obs["text"], "early")
	equal(t, issue["scene_id"], "dock")
	equal(t, issue["observation"], cited)
	equal(t, issue["expectation"], "late")
	equal(t, issue["comparison"], "edit to keep voice over retake or acceptance")
	heard(t, "", rev, "0", "10", "quiet")
	check(t, os.Mkdir("notes", 0700))
	t.Chdir("notes")
	reopened := run(t, "", "show", "issue")
	sameVersion(t, reopened, r)
	equal(t, reopened["issue"], got["issue"])
	n := run(t, "", "next")
	equal(t, n["issue_id"], id)
	contains(t, fmt.Sprint(n), "cue show issue")
	equal(t, n["next_args"], reviewArgs(10, 50))
	equal(t, n["heard_frames"], float64(140))
	run(t, "", "brief", "--sound", "dry")
	equal(t, run(t, "", "next")["issue_id"], nil)
	run(t, "NO_ISSUE", "show", "issue")
}

func Test_CUE_036_IssueErrors(t *testing.T) {
	rev := field(t, take(t, wave(24000, 1, 100)), "revision")
	heard(t, "", rev, "0", "100", "late ring")
	run(t, "NO_ISSUE", "show", "issue")
	for _, a := range [][]string{{"help"}, {"next"}} {
		contains(t, strings.ToLower(field(t, run(t, "", a...), "guidance")), "issue", "--revision", "--expect", "--compare", "edit", "retake", "accept", "number", "no purchase")
	}
	for _, c := range [][]string{{"STALE_PROJECT", "1", "old", "a", "b"}, {"INVALID_NOTE", "0", rev, "a", "b"}, {"INVALID_NOTE", "2", rev, "a", "b"}, {"INVALID_NOTE", "x", rev, "a", "b"}, {"INVALID_ISSUE", "1", rev, " ", "b"}, {"INVALID_ISSUE", "1", rev, "a", "\n"}, {"ISSUE_EXISTS", "1", rev, "a", "b"}} {
		if c[0] == "ISSUE_EXISTS" {
			pin(t, rev)
		}
		before := snapshot(t)
		run(t, c[0], "issue", c[1], "--revision", c[2], "--expect", c[3], "--compare", c[4])
		equal(t, snapshot(t), before)
	}
}

func Test_CUE_037_TopicHelp(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, saved := range []bool{false, true} {
		if saved {
			ready(t)
		}
		for _, topic := range []string{"scene", "repair"} {
			before := snapshot(t)
			guide := field(t, run(t, "", topic, "--help"), "guidance")
			contains(t, strings.ToLower(guide), "script", "fixed", "note", "shorter", "frame", "wav", "too large")
			equal(t, snapshot(t), before)
		}
	}
}
