package evals

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/script"
)

func Test_SCR_003_NestedTextLimitLeavesProcessUsable(t *testing.T) {
	const childEnv = "CUE_EVAL_NESTED_TEXT_CHILD"
	if os.Getenv(childEnv) == "1" {
		// Reproduce the fatal recursion with a small stack in this child only.
		previousStackLimit := debug.SetMaxStack(2 << 20)
		defer debug.SetMaxStack(previousStackLimit)
		req := request("overflow.star", `x = []
for i in range(4000):
    x = [[[[x]]]]
y = str(x)
`)
		requireNestedTextError(t, script.Run(t.Context(), req), req.Source.Name, 4, "str")
		value(t, request("next.star", `str([42])`), "[42]")
		return
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, exe, "-test.run=^"+t.Name()+"$")
	child.Dir = t.TempDir()
	child.Env = append(child.Environ(), childEnv+"=1")
	if output, err := child.CombinedOutput(); err != nil {
		diagnostic, _, _ := strings.Cut(string(output), "\n\nruntime stack:")
		t.Fatalf("nested text subprocess failed: %v\n%s", err, diagnostic)
	}
}

func Test_SCR_010_TextConversionsEnforceNestingLimit(t *testing.T) {
	const leaf = "nested text leaf"
	const limit = 256
	for _, tc := range []struct {
		name, wrap, line, operation string
		outerCollections            int
	}{
		{name: "str_list", wrap: `[x]`, line: `str(x)`, operation: "str"},
		{name: "repr_tuple", wrap: `(x,)`, line: `repr(x)`, operation: "repr"},
		{name: "percent_list", wrap: `[x]`, line: `"%s" % x`, operation: "%"},
		{name: "format_dict_value", wrap: `{"key": x}`, line: `"{}".format(x)`, operation: "format"},
		{name: "format_dict_key", wrap: `(x,)`, line: `"{}".format({x: None})`, operation: "format", outerCollections: 1},
		{name: "print_list", wrap: `[x]`, line: `print("value", x)`, operation: "print"},
		{name: "fail_list", wrap: `[x]`, line: `fail(x)`, operation: "fail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, depth := range []int{limit, limit + 1} {
				req := request("nested.star", fmt.Sprintf("x = %q\nfor i in range(%d):\n    x = %s\n%s\n",
					leaf, depth-tc.outerCollections, tc.wrap, tc.line))
				err := script.Run(t.Context(), req)
				if depth > limit {
					requireNestedTextError(t, err, req.Source.Name, 4, tc.operation)
				} else if tc.operation == "fail" {
					got := failure(t, err)
					if got.Operation != "fail" || !strings.Contains(got.Message, leaf) {
						t.Errorf("fail at depth %d returned %v, want the rendered argument", depth, got)
					}
				} else if err != nil {
					t.Errorf("conversion at depth %d failed: %v", depth, err)
				}
			}
		})
	}
}

func Test_SCR_010_CyclicCollectionsStillConvertToText(t *testing.T) {
	for _, tc := range []struct {
		name, setup, expression, marker string
	}{
		{"list", "x = [\"list marker\"]\nx.append(x)", `str(x)`, "list marker"},
		{"dict", "x = {}\nx[\"dict marker\"] = x", `repr(x)`, "dict marker"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rendered string
			req := request("cycle.star", tc.setup+"\ncapture("+tc.expression+")\n")
			req.Operations = map[string]script.Operation{"capture": {
				Parameters: []script.Parameter{{Name: "text", Types: []string{"string"}}},
				Invoke: func(call *script.Call) (any, error) {
					rendered = call.Arguments["text"].(string)
					return nil, nil
				},
			}}
			if err := script.Run(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(rendered, tc.marker) {
				t.Fatalf("cycle rendered as %q, want marker %q", rendered, tc.marker)
			}
		})
	}
}

func requireNestedTextError(t *testing.T, err error, source string, line int, operation string) {
	t.Helper()
	if err == nil {
		t.Fatal("nested text conversion succeeded beyond 256 collection levels")
	}
	got := failure(t, err)
	if got.Source != source || got.Line != line || got.Operation != operation ||
		!strings.Contains(got.Message, "256") || !strings.Contains(strings.ToLower(got.Message), "nest") {
		message := got.Message
		if len(message) > 100 {
			message = message[:100] + "..."
		}
		t.Fatalf("got %s:%d %s %q, want %s:%d %s naming the 256-level nesting limit",
			got.Source, got.Line, got.Operation, message, source, line, operation)
	}
}
