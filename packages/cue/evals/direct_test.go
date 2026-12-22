package evals_test

import (
	"strings"
	"testing"
)

const repair = "option('join', take(0,4), room(0,2), take(4,9))"

func directArgs(file, rev, key, reason string) []string {
	return []string{"run", "--apply", file, "--room", "bed", "--revision", rev, "--key", key, "--reason", reason}
}

func Test_CUE_050_Direct(t *testing.T) {
	raw, bed := wave(48000, 2, 9), wave(24000, 1, 5)
	p := citedTake(t, raw)
	rev := field(t, p, "revision")
	writeFile(t, "bed", string(bed))
	writeFile(t, "recipe", repair)
	preview := options(t, run(t, "", "run", "recipe", "--room", "bed", "--out", "out"), 1)[0]
	args := directArgs("-", rev, "K1", "keep pacing")
	receipt := recipeInput(t, repair, args...)
	changed(t, p, receipt)
	id := field(t, receipt, "id")
	for k, want := range map[string]any{"actor": "agent", "reason": "keep pacing", "approval": "pending", "verification": "pending", "sha256": preview["sha256"]} {
		equal(t, receipt[k], want)
	}
	next := run(t, "", "next")
	sameVersion(t, next, receipt)
	equal(t, next["active_id"], id)
	equal(t, next["proposal_ids"], nil)
	evidence := run(t, "", "show", id)
	equal(t, evidence["issue"], p["issue"])
	equal(t, evidence["base_revision"], rev)
	equal(t, evidence["take_sha256"], digest(raw))
	equal(t, evidence["room_sha256"], digest(bed))
	equal(t, evidence["script_sha256"], digest([]byte(repair)))
	equal(t, evidence["receipt"], map[string]any(receipt))
	equal(t, evidence["option"].(map[string]any)["clips"], preview["clips"])
	run(t, "", "review", "edit", "--out", "live")
	equal(t, bytesAt(t, "live"), bytesAt(t, field(t, preview, "path")))
	old := snapshot(t)
	equal(t, recipeInput(t, repair, args...), receipt)
	equal(t, snapshot(t), old)
	back := run(t, "", "undo", id, "--revision", field(t, receipt, "revision"), "--reason", "restore")
	changed(t, receipt, back)
	equal(t, run(t, "", "next")["active_id"], nil)
	old = snapshot(t)
	equal(t, recipeInput(t, repair, args...), receipt)
	equal(t, snapshot(t), old)
	for _, c := range [][]string{{repair + " ", string(bed), rev, "keep pacing"}, {repair, string(wave(24000, 1, 6)), rev, "keep pacing"}, {repair, string(bed), "other", "keep pacing"}, {repair, string(bed), rev, "different"}} {
		writeFile(t, "recipe", c[0])
		writeFile(t, "bed", c[1])
		old = snapshot(t)
		run(t, "KEY_CONFLICT", directArgs("recipe", c[2], "K1", c[3])...)
		equal(t, snapshot(t), old)
	}
}
func Test_CUE_051_DirectFailures(t *testing.T) {
	rev := field(t, citedTake(t, wave(48000, 2, 9)), "revision")
	writeFile(t, "bed", string(wave(24000, 1, 5)))
	for _, c := range [][]string{{"STALE_PROJECT", repair, "old", "key", "reason"}, {"INVALID_REASON", repair, rev, "k", " "}, {"INVALID_RECIPE", repair, rev, " ", "r"}, {"INVALID_RECIPE", loop, rev, "k", "r"}, {"INVALID_RECIPE", repair + "\noption(2,take(0,99))", rev, "k", "r"}, {"PRODUCER_REQUIRED", repair, rev, "k", "r"}} {
		if c[0] == "PRODUCER_REQUIRED" {
			policy(t, "consultative")
		}
		writeFile(t, "cuts", c[1])
		old := snapshot(t)
		run(t, c[0], directArgs("cuts", c[2], c[3], c[4])...)
		equal(t, snapshot(t), old)
	}
	policy(t, "delegated")
	run(t, "", directArgs("cuts", rev, "k", "r")...)
	contains(t, strings.ToLower(field(t, run(t, "", "help"), "guidance")), "--apply", "--key", "retry")
}
