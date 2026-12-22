package evals_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lurkshark/cue/packages/cue"
)

func citedTake(t *testing.T, data []byte) result {
	r := take(t, data)
	rev := field(t, r, "revision")
	heard(t, "", rev, "0", "4", "early")
	return pin(t, rev)
}
func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	check(t, os.WriteFile(path, []byte(contents), 0600))
}
func recipeInput(t *testing.T, src string, args ...string) result {
	t.Helper()
	var out, diag bytes.Buffer
	if cue.Run(args, strings.NewReader(src), &out, &diag) != 0 {
		t.Fatalf("recipe failed %s %s", out.String(), diag.String())
	}
	var got result
	check(t, json.Unmarshal(out.Bytes(), &got))
	return got
}
func options(t *testing.T, r result, count int) []result {
	t.Helper()
	list, ok := r["options"].([]any)
	if !ok || len(list) != count {
		t.Fatalf("wanted %d options in %v", count, r)
	}
	var out []result
	for _, item := range list {
		out = append(out, item.(map[string]any))
	}
	return out
}
func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

const loop = "for n in [2, 3, 5]:\n    option(n, take(0, 3), room(0, n), take(3, 9))\n"

func Test_CUE_038_Preview(t *testing.T) {
	raw, bed := wave(48000, 2, 9), wave(24000, 1, 6)
	p := citedTake(t, raw)
	writeFile(t, "room.wav", "bad competing input")
	writeFile(t, "in.wav", "changed")
	check(t, os.Mkdir("desk", 0700))
	t.Chdir("desk")
	writeFile(t, "room.wav", string(bed))
	writeFile(t, "mix.star", loop)
	for i, file := range []string{"mix.star", "-"} {
		dir := fmt.Sprint(i)
		t.Chdir("..")
		before := snapshot(t)
		t.Chdir("desk")
		stdin := loop
		if file != "-" {
			stdin = "invalid("
		}
		got := recipeInput(t, stdin, "--project", "..", "run", file, "--room", "room.wav", "--out", dir)
		sameVersion(t, got, p)
		equal(t, got["issue_id"], p["issue"].(map[string]any)["id"])
		equal(t, got["take_sha256"], digest(raw))
		equal(t, got["room_sha256"], digest(bed))
		for j, o := range options(t, got, 3) {
			n := []int{2, 3, 5}[j]
			equal(t, o["label"], fmt.Sprint(n))
			equal(t, o["frames"], float64(9+2*n))
			path := field(t, o, "path")
			abs, err := filepath.Abs(dir)
			check(t, err)
			parent, err := filepath.Abs(filepath.Dir(path))
			check(t, err)
			equal(t, parent, abs)
			b, err := os.ReadFile(path)
			check(t, err)
			equal(t, o["sha256"], digest(b))
			want := bytes.Clone(raw[58:70])
			for k := 0; k < n; k++ {
				for _, v := range []int{k * 137, (k + min(k+1, n-1)) * 137 / 2} {
					want = binary.LittleEndian.AppendUint32(want, uint32(v)*65537)
				}
			}
			checkAudio(t, path, 2, 48000, append(want, raw[70:]...))
			equal(t, len(o["clips"].([]any)), 3)
		}
		check(t, os.Rename(dir, t.TempDir()+"/auditions"))
		t.Chdir("..")
		equal(t, snapshot(t), before)
		t.Chdir("desk")
	}
}

func Test_CUE_039_Clock(t *testing.T) {
	raw := wave(24000, 2, 10)
	samples := []int16{-5, 100, 2, -1, 9, 35}
	for i, s := range samples {
		binary.LittleEndian.PutUint16(raw[62+2*i:], uint16(s))
	}
	citedTake(t, raw)
	writeFile(t, "room", string(wave(48000, 1, 8)))
	writeFile(t, "cuts", "option('splice', take(1,4), room(2,4), take(1,2))")
	o := options(t, run(t, "", "run", "cuts", "--room", "room", "--out", "mix"), 1)[0]
	equal(t, o["label"], "splice")
	var pcm bytes.Buffer
	check(t, binary.Write(&pcm, binary.LittleEndian, []int16{-5, 100, -1, 49, 2, -1, 5, 17, 9, 35, 9, 35, 274, 274, 411, 411, -5, 100, -5, 100}))
	checkAudio(t, field(t, o, "path"), 2, 48000, pcm.Bytes())
	clips := o["clips"].([]any)
	equal(t, len(clips), 3)
	for i, c := range clips {
		m := c.(map[string]any)
		equal(t, m["source"], []string{"take", "room", "take"}[i])
		for j, k := range []string{"start", "end", "out_start", "out_end"} {
			equal(t, m[k], float64([][4]int{{1, 4, 0, 6}, {2, 4, 6, 8}, {1, 2, 8, 10}}[i][j]))
		}
	}
}

func Test_CUE_040_Atomic(t *testing.T) {
	rev := field(t, take(t, wave(24000, 1, 100000)), "revision")
	const good = "option('A', take(0, 4))\n"
	writeFile(t, "recipe", good)
	before := snapshot(t)
	run(t, "NO_ISSUE", "run", "recipe", "--out", "aud")
	equal(t, snapshot(t), before)
	heard(t, "", rev, "0", "4", "dry")
	pin(t, rev)
	for _, bad := range []string{"(", "load('x','foo')", "open('in.wav')", "option(2,take(1,1))", "option(2,take(1,100001))", "option(2,room(0,1))", good, strings.Repeat("#", 8192), "for n in [1,2,3,4,5,6]:\n    option(n,take(0,2))", "option(2" + strings.Repeat(",take(0,1)", 17) + ")", "option(2" + strings.Repeat(",take(0,100000)", 15) + ")"} {
		writeFile(t, "recipe", good+bad)
		before := snapshot(t)
		run(t, "INVALID_RECIPE", "run", "recipe", "--out", "aud")
		equal(t, snapshot(t), before)
	}
	writeFile(t, "recipe", good)
	check(t, os.Mkdir("aud", 0700))
	before = snapshot(t)
	run(t, "OUTPUT_EXISTS", "run", "recipe", "--out", "aud")
	equal(t, snapshot(t), before)
	contains(t, strings.ToLower(field(t, run(t, "", "help"), "guidance")), "preview", "for ", "option(", "--room", "source frames")
}

func Test_CUE_040_LooseClip(t *testing.T) {
	p := citedTake(t, wave(48000, 2, 31))
	writeFile(t, "bed", string(wave(24000, 1, 8)))
	for _, bad := range []string{"take(2,32)", "room(8,8)", "room(0,9)", "take(2,2)"} {
		writeFile(t, "test.star", "option('first',take(0,2))\n"+bad+"\n")
		old := snapshot(t)
		run(t, "INVALID_RECIPE", "run", "test.star", "--room", "bed", "--out", "aud")
		run(t, "INVALID_RECIPE", "run", "--propose", "test.star", "--room", "bed")
		run(t, "INVALID_RECIPE", "run", "--apply", "test.star", "--room", "bed", "--revision", field(t, p, "revision"), "--key", "test", "--reason", "check clip")
		equal(t, snapshot(t), old)
	}
	writeFile(t, "test.star", "option(1,take(1,2))\nroom(0,1)")
	old := snapshot(t)
	run(t, "INVALID_RECIPE", "run", "test.star", "--out", "aud")
	equal(t, snapshot(t), old)
}
