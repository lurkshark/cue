package evals_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func choose(t *testing.T, code, id string) result {
	t.Helper()
	return run(t, code, "apply", id, "--reason", "keep the voice")
}

func Test_CUE_044_Choose(t *testing.T) {
	p, b := proposal(t)
	opts := options(t, b, 3)
	id := field(t, opts[1], "id")
	old := run(t, "", "next")
	choose(t, "UNKNOWN_OPTION", "unknown")
	run(t, "INVALID_REASON", "apply", id, "--reason", " ")
	equal(t, run(t, "", "next"), old)
	r := choose(t, "", id)
	changed(t, p, r)
	equal(t, r["id"], id)
	equal(t, r["sha256"], opts[1]["sha256"])
	equal(t, r["actor"], "agent")
	equal(t, r["reason"], "keep the voice")
	equal(t, r["verification"], "pending")
	equal(t, r["approval"], "pending")
	check(t, os.Mkdir("resume", 0700))
	t.Chdir("resume")
	n := run(t, "", "next")
	sameVersion(t, n, r)
	equal(t, n["active_id"], id)
	equal(t, n["reason"], r["reason"])
	contains(t, fmt.Sprint(n), "cue review edit")
	equal(t, run(t, "", "show", id)["receipt"], map[string]any(r))
	equal(t, choose(t, "", id), r)
	choose(t, "STALE_PROJECT", field(t, opts[0], "id"))
	equal(t, run(t, "", "next"), n)
	run(t, "", "undo", id, "--revision", field(t, r, "revision"), "--reason", "restore")
	after := run(t, "", "next")
	equal(t, choose(t, "", id), r)
	equal(t, run(t, "", "next"), after)
	_, b = proposal(t)
	run(t, "", "brief", "--sound", "new")
	old = run(t, "", "next")
	choose(t, "STALE_PROJECT", field(t, options(t, b, 3)[1], "id"))
	equal(t, run(t, "", "next"), old)
}

func policy(t *testing.T, mode string) {
	t.Helper()
	before := run(t, "", "next")
	sameVersion(t, run(t, "", "policy", mode, "--preference", "test instruction"), before)
	n := run(t, "", "next")
	sameVersion(t, n, before)
	equal(t, n["policy"], mode)
}
func Test_CUE_045_Consult(t *testing.T) {
	p, b := proposal(t)
	id := field(t, options(t, b, 3)[0], "id")
	equal(t, run(t, "", "next")["policy"], "delegated")
	policy(t, "consultative")
	heard(t, "", field(t, p, "revision"), "0", "9", "I like this one")
	before := snapshot(t)
	run(t, "INVALID_POLICY", "policy", "agent", "--preference", "test")
	run(t, "INVALID_POLICY", "policy", "delegated", "--preference", " ")
	choose(t, "PRODUCER_REQUIRED", id)
	run(t, "PRODUCER_REQUIRED", "apply", id, "--reason", "good", "--producer-choice", " ")
	equal(t, snapshot(t), before)
	r := run(t, "", "apply", id, "--reason", "good", "--producer-choice", "test producer picked first")
	equal(t, r["actor"], "producer-reported")
	equal(t, r["producer_choice"], "test producer picked first")
	equal(t, r["approval"], "pending")
	equal(t, run(t, "", "show", id)["receipt"], map[string]any(r))
	_, b = proposal(t)
	policy(t, "consultative")
	policy(t, "delegated")
	policy(t, "autonomous")
	equal(t, choose(t, "", field(t, options(t, b, 3)[0], "id"))["actor"], "agent")
}

func Test_CUE_046_ColdRender(t *testing.T) {
	for _, c := range [][]string{{"take_sha256", "DAMAGED_TAKE"}, {"room_sha256", "DAMAGED_ROOM"}, {"sha256", "DAMAGED_OPTION"}} {
		_, b := proposal(t)
		o := options(t, b, 3)[1]
		src := b
		if c[0] == "sha256" {
			src = o
		}
		before := run(t, "", "next")
		corruptFrozen(t, field(t, src, c[0]))
		choose(t, c[1], field(t, o, "id"))
		equal(t, run(t, "", "next"), before)
	}
	_, b := proposal(t)
	o := options(t, b, 3)[1]
	id := field(t, o, "id")
	check(t, os.Remove("tone"))
	check(t, os.Remove("in.wav"))
	run(t, "", "review", id, "--out", "heard")
	choose(t, "", id)
	before := run(t, "", "next")
	// The live render must not be a copy of the frozen listening file.
	corruptFrozen(t, field(t, o, "sha256"))
	for i, args := range [][]string{{"--out", "full"}, {"2", "12", "--out", "part"}} {
		got := run(t, "", append([]string{"review", "edit"}, args...)...)
		equal(t, got["stage"], "edit")
		equal(t, got["id"], id)
		equal(t, got["sha256"], o["sha256"])
		equal(t, got["start_frame"], []float64{0, 2}[i])
		equal(t, got["end_frame"], []float64{15, 12}[i])
	}
	equal(t, bytesAt(t, "full"), bytesAt(t, "heard"))
	checkAudio(t, "part", 2, 48000, bytesAt(t, "heard")[52:92])
	run(t, "INVALID_RANGE", "review", "edit", "1", "16", "--out", "absent")
	run(t, "", "review", takeRef, "0", "9", "--out", "raw")
	checkAudio(t, "raw", 2, 48000, wave(48000, 2, 9)[58:])
	equal(t, bytesAt(t, ".cue/"+field(t, b, "take_sha256")+".wav"), wave(48000, 2, 9))
	equal(t, run(t, "", "next"), before)
	equal(t, run(t, "", "show", id)["receipt"].(map[string]any)["verification"], "pending")
}

func Test_CUE_047_Restore(t *testing.T) {
	_, b := proposal(t)
	o := options(t, b, 3)[2]
	id := field(t, o, "id")
	r := choose(t, "", id)
	rev := field(t, r, "revision")
	old := snapshot(t)
	run(t, "STALE_PROJECT", "undo", id, "--revision", "older", "--reason", "retry")
	run(t, "STALE_PROJECT", "undo", "wrong", "--revision", rev, "--reason", "retry")
	equal(t, snapshot(t), old)
	back := run(t, "", "undo", id, "--revision", rev, "--reason", "bad seam")
	changed(t, r, back)
	n := run(t, "", "next")
	sameVersion(t, n, back)
	equal(t, n["active_id"], nil)
	equal(t, n["ref"], takeRef)
	run(t, "NO_EDIT", "review", "edit", "--out", "absent")
	run(t, "", "review", takeRef, "0", "9", "--out", "raw")
	checkAudio(t, "raw", 2, 48000, wave(48000, 2, 9)[58:])
	run(t, "", "review", id, "--out", "history")
	equal(t, digest(bytesAt(t, "history")), o["sha256"])
	contains(t, strings.ToLower(field(t, run(t, "", "help"), "guidance")), "policy", "apply", "undo")
}
