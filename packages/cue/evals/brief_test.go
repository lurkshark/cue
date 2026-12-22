package evals_test

import (
	"os"
	"strings"
	"testing"
)

func changed(t *testing.T, old, current result) {
	t.Helper()
	equal(t, field(t, current, "project"), field(t, old, "project"))
	if field(t, current, "revision") == field(t, old, "revision") {
		t.Fatal("unchanged revision")
	}
}

func contains(t *testing.T, s string, terms ...string) {
	t.Helper()
	for _, term := range terms {
		if !strings.Contains(s, term) {
			t.Fatalf("missing %q in %q", term, s)
		}
	}
}

func Test_CUE_012_Brief(t *testing.T) {
	source := importStory(t)
	first := run(t, "", "brief", "--audience", "adults", "--sound", "no score")
	changed(t, source, first)
	last := run(t, "", "brief", "--approach", "faithful", "--audience", "night shift", "--strategy", "layered")
	changed(t, first, last)
	got := run(t, "", "show", "brief")
	sameVersion(t, got, last)
	equal(t, got["brief"], map[string]any{"approach": "faithful", "audience": "night shift", "sound": "no score", "strategy": "layered"})
	equal(t, run(t, "", "show", "source:story")["text"], story)
}

func Test_CUE_013_Guidance(t *testing.T) {
	for _, first := range []string{"approach", "audience"} {
		importStory(t)
		second := "approach"
		if first == second {
			second = "audience"
		}
		receipt := run(t, "", "brief", "--"+first, "answer")
		ask := func(stage, flag string) string {
			got := run(t, "", "next")
			sameVersion(t, got, receipt)
			equal(t, got["stage"], stage)
			if flag != "" {
				args, ok := got["next_args"].([]any)
				if !ok || len(args) != 3 || args[0] != "brief" || args[1] != "--"+flag || args[2] == "" {
					t.Fatalf("expected brief --%s with a placeholder: %v", flag, got)
				}
			}
			return strings.ToLower(field(t, got, "guidance"))
		}
		ask("brief", second)
		receipt = run(t, "", "brief", "--"+second, "another")
		contains(t, ask("strategy", "strategy"), "integrated", "performance", "layered", "independent")
		receipt = run(t, "", "brief", "--strategy", "integrated")
		contains(t, ask("scene", ""), "voice", "script")
	}
}

func Test_CUE_014_Invalid(t *testing.T) {
	importStory(t)
	run(t, "", "brief", "--audience", "adults")
	before := run(t, "", "show", "brief")
	for _, args := range [][]string{{"--approach", " "}, {"--unknown", "x"}, {"--strategy", "other"}} {
		run(t, "INVALID_BRIEF", append([]string{"brief", "--audience", "teens"}, args...)...)
		equal(t, run(t, "", "show", "brief"), before)
	}
}

func Test_CUE_015_Export(t *testing.T) {
	importStory(t)
	receipt := run(t, "", "brief", "--audience", "adults", "--approach", "intimate", "--sound", "bells", "--strategy", "integrated")
	check(t, os.Mkdir("notes", 0700))
	t.Chdir("notes")
	run(t, "", "export", "brief", "bible.md")
	data, err := os.ReadFile("bible.md")
	check(t, err)
	contains(t, string(data), "#", field(t, receipt, "project"), field(t, receipt, "revision"), "source:story", "adults", "intimate", "bells", "integrated")
	check(t, os.WriteFile("bible.md", []byte("human edits"), 0600))
	run(t, "OUTPUT_EXISTS", "export", "brief", "bible.md")
	data, err = os.ReadFile("bible.md")
	check(t, err)
	equal(t, string(data), "human edits")
	sameVersion(t, run(t, "", "next"), receipt)
}
