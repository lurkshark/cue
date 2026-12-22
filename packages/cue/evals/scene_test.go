package evals_test

import (
	"encoding/json"
	"strings"
	"testing"
)

const script = `{"id":"dock","voice":{"id":"v","name":"Jo","character":"Keeper"},"cues":[{"id":"z","speaker":"v","text":"Wait.","direction":"quiet"},{"id":"b","sound":"bell"},{"id":"a","speaker":"v","text":"Now!"}]}`

func withBrief(t *testing.T) result {
	importStory(t)
	return run(t, "", "brief", "--strategy", "integrated", "--audience", "adults", "--approach", "faithful")
}

func Test_CUE_016_Scene(t *testing.T) {
	for _, input := range []string{script, strings.Replace(script, `,"character":"Keeper"`, "", 1)} {
		before := withBrief(t)
		receipt := run(t, "", "scene", input)
		changed(t, before, receipt)
		got := run(t, "", "show", "scene")
		sameVersion(t, got, receipt)
		var want map[string]any
		check(t, json.Unmarshal([]byte(input), &want))
		equal(t, got["scene"], want)
		equal(t, run(t, "", "show", "source:story")["text"], story)
	}
}

func Test_CUE_017_SceneGuide(t *testing.T) {
	withBrief(t)
	args, ok := run(t, "", "next")["next_args"].([]any)
	if !ok {
		t.Fatal("missing scene example in next_args")
	}
	equal(t, args[0], "scene")
	equal(t, len(args), 2)
	example, _ := args[1].(string)
	contains(t, example, `"speaker"`, `"text"`, `"sound"`)
	run(t, "", "scene", example)
	withBrief(t)
	receipt := run(t, "", "scene", script)
	got := run(t, "", "next")
	sameVersion(t, got, receipt)
	equal(t, got["stage"], "take")
	equal(t, got["scene_id"], "dock")
	equal(t, got["cue_ids"], []any{"z", "b", "a"})
	equal(t, got["next_args"], []any{"import", "take", "PATH"})
}

func Test_CUE_018_RejectScene(t *testing.T) {
	importStory(t)
	reject := func(code, input string) {
		before := run(t, "", "next")
		run(t, code, "scene", input)
		equal(t, run(t, "", "next"), before)
	}
	reject("BRIEF_REQUIRED", script)
	withBrief(t)
	for _, input := range []string{"{", strings.Replace(script, `"b"`, `"z"`, 1), strings.Replace(script, `"speaker":"v"`, `"speaker":"other"`, 1), strings.Replace(script, `"text"`, `"sound":"wind","text"`, 1), strings.Split(script, "[")[0] + "[]}", strings.Replace(script, "Wait.", " ", 1)} {
		reject("INVALID_SCENE", input)
	}
	run(t, "", "scene", script)
	before := run(t, "", "show", "scene")
	reject("SCENE_EXISTS", strings.Replace(script, "dock", "tower", 1))
	equal(t, run(t, "", "show", "scene"), before)
}
