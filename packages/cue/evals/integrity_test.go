package evals_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func Test_CUE_027_LinkedMetadata(t *testing.T) {
	t.Chdir(t.TempDir())
	outer := run(t, "", "init", "outer")
	other := run(t, "", "init", "other")
	check(t, os.WriteFile("story", []byte("do not redirect"), 0600))
	if err := os.Symlink("other", "alias"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	sameVersion(t, run(t, "", "--project", "alias", "next"), other)
	for _, target := range []string{"../../other/.cue", "../../missing"} {
		check(t, os.MkdirAll("outer/inner/notes", 0700))
		link := "outer/inner/.cue"
		check(t, os.Symlink(target, link))
		run(t, "INVALID_PROJECT", "--project", "outer/inner", "next")
		run(t, "INVALID_PROJECT", "--project", "outer/inner", "import", "source", "story", "--id", "story")
		t.Chdir("outer/inner/notes")
		run(t, "INVALID_PROJECT", "next")
		run(t, "INVALID_PROJECT", "import", "source", "../../../story", "--id", "story")
		t.Chdir("../../..")
		sameVersion(t, run(t, "", "--project", "outer", "next"), outer)
		sameVersion(t, run(t, "", "--project", "other", "next"), other)
		got, err := os.Readlink(link)
		check(t, err)
		equal(t, got, target)
		check(t, os.Remove(link))
	}
}

func Test_CUE_028_DamagedState(t *testing.T) {
	outer := importStory(t)
	run(t, "", "init", "inner")
	t.Chdir("inner")
	check(t, os.WriteFile("words", []byte(story), 0600))
	run(t, "", "import", "source", "words", "--id", "story")
	run(t, "", "brief", "--audience", "adults", "--approach", "faithful", "--strategy", "integrated")
	run(t, "", "scene", script)
	check(t, os.WriteFile("in.wav", wave(8000, 1, 20), 0600))
	receipt := run(t, "", "import", "take", "in.wav")
	heard(t, "", field(t, receipt, "revision"), "0", "20", "quiet")
	const marker = ".cue/project.json"
	valid, err := os.ReadFile(marker)
	check(t, err)
	for _, damage := range []func(result, result, result){
		func(p, w, n result) { delete(p, "story") },
		func(p, w, n result) { delete(p, "brief") },
		func(p, w, n result) { delete(p, "scene") },
		func(p, w, n result) { w["sha256"] = "bad"; n["sha256"] = "bad" },
		func(p, w, n result) { n["sha256"] = strings.Repeat("a", 64) },
		func(p, w, n result) { n["text"] = " " },
		func(p, w, n result) { n["start_frame"] = -1 },
		func(p, w, n result) { n["end_frame"] = 21 },
	} {
		var obj result
		check(t, json.Unmarshal(valid, &obj))
		damage(obj, obj["take"].(map[string]any), obj["notes"].([]any)[0].(map[string]any))
		broken, err := json.Marshal(obj)
		check(t, err)
		check(t, os.WriteFile(marker, broken, 0600))
		run(t, "INVALID_PROJECT", "next")
		run(t, "INVALID_PROJECT", "brief", "--sound", "change")
		got, err := os.ReadFile(marker)
		check(t, err)
		equal(t, got, broken)
		sameVersion(t, run(t, "", "--project", "..", "next"), outer)
	}
}
