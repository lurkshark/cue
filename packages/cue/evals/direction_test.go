package evals_test

import (
	"strings"
	"testing"
)

func Test_CUE_031_AmbiguousScene(t *testing.T) {
	withBrief(t)
	before := run(t, "", "next")
	for _, change := range [][2]string{
		{`"id":"dock"`, `"id":"port","id":"dock"`},
		{`"name":"Jo"`, `"name":"Jo","name":"Ali"`},
		{`"text":"Wait."`, `"text":"Wait.","text":"Go."`},
		{`"text":"Wait."`, `"text":"Wait.","te\u0078t":"Go."`},
		{`"text"`, `"Text"`},
	} {
		input := strings.Replace(script, change[0], change[1], 1)
		run(t, "INVALID_SCENE", "scene", input)
		equal(t, run(t, "", "next"), before)
	}
	run(t, "", "scene", script)
}

func Test_CUE_032_RepeatedAnswer(t *testing.T) {
	receipt := withBrief(t)
	before := run(t, "", "show", "brief")
	next := run(t, "", "next")
	run(t, "INVALID_BRIEF", "brief", "--audience", "kids", "--approach", "comic", "--audience", "families")
	equal(t, run(t, "", "show", "brief"), before)
	equal(t, run(t, "", "next"), next)
	changed(t, receipt, run(t, "", "brief", "--audience", "families"))
	updated := run(t, "", "show", "brief")["brief"].(map[string]any)
	equal(t, updated["audience"], "families")
}
