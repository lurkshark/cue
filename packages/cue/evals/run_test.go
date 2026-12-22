package evals_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/lurkshark/cue/packages/cue"
)

type result map[string]any

// An empty error code expects success.
func run(t *testing.T, code string, args ...string) result {
	t.Helper()
	var out, diagnostics bytes.Buffer
	exit := cue.Run(args, bytes.NewReader(nil), &out, &diagnostics)
	if (exit == 0) != (code == "") {
		t.Fatalf("cue %q: exit %d, expected error %q; stdout %q stderr %q", args, exit, code, out.String(), diagnostics.String())
	}
	var got result
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got == nil {
		t.Fatalf("cue %q: want one JSON object, got %q (%v), stderr %q", args, out.String(), err, diagnostics.String())
	}
	if code != "" {
		problem, _ := got["error"].(map[string]any)
		equal(t, problem["code"], code)
	}
	return got
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func field(t *testing.T, obj result, key string) string {
	t.Helper()
	value, _ := obj[key].(string)
	if value == "" {
		t.Fatalf("want nonempty string %s in %v", key, obj)
	}
	return value
}

func sameVersion(t *testing.T, got, want result) {
	t.Helper()
	for _, key := range []string{"project", "revision"} {
		equal(t, field(t, got, key), field(t, want, key))
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
