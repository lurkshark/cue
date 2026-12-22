package evals_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func proposal(t *testing.T) (result, result) {
	p := citedTake(t, wave(48000, 2, 9))
	writeFile(t, "tone", string(wave(24000, 1, 6)))
	writeFile(t, "loop.star", loop)
	return p, run(t, "", "run", "--propose", "loop.star", "--room", "tone")
}

func Test_CUE_041_Freeze(t *testing.T) {
	p, b := proposal(t)
	sameVersion(t, b, p)
	equal(t, b["issue_id"], p["issue"].(map[string]any)["id"])
	equal(t, b["script_sha256"], digest([]byte(loop)))
	equal(t, b["take_sha256"], digest(wave(48000, 2, 9)))
	equal(t, b["room_sha256"], digest(wave(24000, 1, 6)))
	preview := run(t, "", "run", "loop.star", "--room", "tone", "--out", "listen")
	var ids []any
	seen := map[string]bool{}
	for i, o := range options(t, b, 3) {
		id := field(t, o, "id")
		if seen[id] {
			t.Fatal("reused ID")
		}
		seen[id] = true
		ids = append(ids, id)
		want := options(t, preview, 3)[i]
		for _, key := range []string{"label", "frames", "sha256", "clips"} {
			equal(t, o[key], want[key])
		}
	}
	check(t, os.Mkdir("desk", 0700))
	t.Chdir("desk")
	next := run(t, "", "next")
	sameVersion(t, next, p)
	equal(t, next["proposal_ids"], ids)
	contains(t, fmt.Sprint(next), "show issue")
	equal(t, run(t, "", "show", "issue")["options"], b["options"])
	writeFile(t, "bad", loop+"option(9,take(3,99))")
	before := snapshot(t)
	run(t, "INVALID_RECIPE", "run", "--propose", "bad", "--room", "../tone")
	equal(t, snapshot(t), before)
	equal(t, run(t, "", "next"), next)
	equal(t, run(t, "", "show", "issue")["options"], b["options"])
}

func bytesAt(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	check(t, err)
	return b
}
func corruptFrozen(t *testing.T, sha string) {
	t.Helper()
	files, err := filepath.Glob(".cue/*.wav")
	check(t, err)
	for _, path := range files {
		if digest(bytesAt(t, path)) == sha {
			writeFile(t, path, string(wave(48000, 2, 5)))
			return
		}
	}
	t.Fatal("missing frozen WAV")
}

func Test_CUE_042_Replay(t *testing.T) {
	_, b := proposal(t)
	o := options(t, b, 3)[1]
	id, sha := field(t, o, "id"), field(t, o, "sha256")
	for _, file := range []string{"tone", "loop.star", "in.wav"} {
		check(t, os.Remove(file))
	}
	run(t, "", "brief", "--sound", "changed")
	before := run(t, "", "next")
	notes := run(t, "", "show", "notes")

	full := run(t, "", "review", id, "--out", "full")
	equal(t, digest(bytesAt(t, "full")), sha)
	part := run(t, "", "review", id, "2", "13", "--out", "clip")
	for i, page := range []result{full, part} {
		equal(t, page["id"], id)
		equal(t, page["sha256"], sha)
		equal(t, page["stage"], "audition")
		equal(t, page["start_frame"], []float64{0, 2}[i])
		equal(t, page["end_frame"], []float64{15, 13}[i])
	}
	checkAudio(t, "clip", 2, 48000, bytesAt(t, "full")[44+8:44+52])
	for _, tc := range [][]string{{"INVALID_RANGE", id, "1", "16"}, {"INVALID_RANGE", id, "4", "4"}, {"OUTPUT_EXISTS", id}, {"UNKNOWN_OPTION", "missing"}, {"DAMAGED_OPTION", id}} {
		if tc[0] == "DAMAGED_OPTION" {
			corruptFrozen(t, sha)
		}
		dest := "absent"
		if tc[0] == "OUTPUT_EXISTS" {
			dest = "clip"
		}
		old := snapshot(t)
		run(t, tc[0], append(append([]string{"review"}, tc[1:]...), "--out", dest)...)
		equal(t, snapshot(t), old)
	}
	equal(t, run(t, "", "next"), before)
	equal(t, run(t, "", "show", "notes"), notes)
	citedTake(t, wave(48000, 2, 480001))
	long := recipeInput(t, "option(1,take(0,480001))", "run", "--propose", "-")
	old := snapshot(t)
	run(t, "INVALID_RANGE", "review", field(t, options(t, long, 1)[0], "id"), "0", "480001", "--out", "long")
	equal(t, snapshot(t), old)
}

func Test_CUE_043_FrozenEvidence(t *testing.T) {
	p, b := proposal(t)
	o := options(t, b, 3)[2]
	id := field(t, o, "id")
	before := run(t, "", "next")
	notes := run(t, "", "show", "notes")
	run(t, "", "review", id, "--out", "listen")
	equal(t, run(t, "", "next"), before)
	equal(t, run(t, "", "show", "notes"), notes)
	run(t, "", "brief", "--sound", "different")
	equal(t, run(t, "", "next")["proposal_ids"], nil)
	r := run(t, "", "show", id)
	for _, k := range []string{"project", "take_sha256", "room_sha256", "script_sha256"} {
		equal(t, r[k], field(t, b, k))
	}
	equal(t, r["base_revision"], p["revision"])
	equal(t, r["issue"], p["issue"])
	equal(t, r["option"], b["options"].([]any)[2])
	equal(t, r["approval"], "pending")
	contains(t, strings.ToLower(field(t, run(t, "", "help"), "guidance")), "--propose", "show issue", "review id")
}
