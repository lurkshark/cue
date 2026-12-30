package evals_test

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func Test_CUE_300_StarlarkBeforeCommandList(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, arg := range []string{"help", "--help"} {
		result := runStrategyCommand(t, "", arg)
		index := bytes.Index(result.body, []byte(`"automation"`))
		if result.status != 0 || index < 0 || index > bytes.Index(result.body, []byte(`"usage"`)) || index > bytes.Index(result.body, []byte(`"topics"`)) {
			t.Errorf("missing early automation guidance in %s", arg)
			continue
		}
		block := editorialField[json.RawMessage](t, result.body, "automation")
		text := strings.ToLower(editorialField[string](t, block, "description"))
		for _, pattern := range []string{"built.in starlark", "before.*(program|script)", "(query|inspect)", "edit", "run.*preview.*default", "--apply.*commit", "(cannot|can't).*order.*grant.*spend.*permission.*approv"} {
			if !regexp.MustCompile(pattern).MatchString(text) {
				t.Errorf("missing %s in %s", pattern, text)
			}
		}
	}
}
func Test_CUE_301_RunAutomationExamples(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, arg := range []string{"help", "--help"} {
		t.Run(arg, func(t *testing.T) {
			result := runStrategyCommand(t, "", arg)
			block := editorialField[json.RawMessage](t, result.body, "automation")
			examples := editorialField[[]string](t, block, "examples")
			for _, cmd := range []string{"cue api", "cue api examples"} {
				status, _ := invokeHosted(t, "", discoveryExampleArgs(t, cmd)...)
				if !slices.Contains(examples, cmd) || status != 0 {
					t.Errorf("missing or invalid %s", cmd)
				}
			}
			var query, recipe []string
			for _, example := range examples {
				if strings.HasPrefix(example, "cue eval ") {
					query = discoveryExampleArgs(t, example)
				}
				if strings.HasPrefix(example, "cue run @builtin/") {
					recipe = discoveryExampleArgs(t, example)
				}
			}
			if len(query) != 2 || len(recipe) < 2 {
				t.Fatalf("incomplete examples: %v", examples)
			}
			root := t.TempDir()
			initProject(t, root)
			runQuery := func(root string, want []string) {
				status, body := invokeHosted(t, "", append([]string{"--project", root}, query...)...)
				if status != 0 {
					t.Fatalf("query failed: %s", body)
				}
				assertHostedValue(t, body, want)
			}
			runQuery(root, []string{})
			f := newProgramFixture(t, "integrated-scene@1")
			runQuery(f.root, []string{"01", "z-middle", "a-last"})
			assertLedgerSuccess(t, f.call(t, recipe...), f.current)
		})
	}
}
