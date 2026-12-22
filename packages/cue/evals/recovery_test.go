package evals_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func Test_CUE_025_History(t *testing.T) {
	receipt := take(t, wave(8000, 1, 200))
	rev := field(t, receipt, "revision")
	equal(t, run(t, "", "show", "notes")["notes"], []any{})
	heard(t, "", rev, "120", "199", "late signal")
	heard(t, "", rev, "0", "120", "room tone")
	before := run(t, "", "next")
	contains(t, fmt.Sprint(before), "cue show notes")
	if strings.Contains(fmt.Sprint(before), "late signal") {
		t.Fatal("earlier observation leaked into next")
	}
	got := run(t, "", "show", "notes")
	sameVersion(t, got, receipt)
	equal(t, got["ref"], takeRef)
	equal(t, got["sha256"], receipt["sha256"])
	reports, _ := got["notes"].([]any)
	equal(t, len(reports), 2)
	for i, want := range []struct {
		start, end float64
		text       string
	}{{120, 199, "late signal"}, {0, 120, "room tone"}} {
		report, _ := reports[i].(map[string]any)
		equal(t, report["start_frame"], want.start)
		equal(t, report["end_frame"], want.end)
		equal(t, report["text"], want.text)
	}
	equal(t, run(t, "", "next"), before)
	run(t, "", "brief", "--sound", "wind")
	equal(t, run(t, "", "show", "notes")["notes"], []any{})
}

func Test_CUE_026_Help(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, inside := range []bool{false, true} {
		if inside {
			run(t, "", "init", "play")
			t.Chdir("play")
			check(t, os.WriteFile(".cue/project.json", []byte("{"), 0600))
		}
		before := snapshot(t)
		for _, cmd := range []string{"help", "--help"} {
			guide := strings.ToLower(field(t, run(t, "", cmd), "guidance"))
			contains(t, guide, "init", "next", "--project", "next_args", "replace", "brief", "scene", "pcm", "wav", "import take", "review", "frame", "exclusive", "listen", "note_args", "show notes")
			equal(t, snapshot(t), before)
		}
	}
}
