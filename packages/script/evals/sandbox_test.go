package evals

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/script"
)

func request(name, source string) script.Request {
	return script.Request{Source: script.Source{Name: name, Text: source}}
}

func failure(t *testing.T, err error) *script.Error {
	t.Helper()
	var result *script.Error
	if !errors.As(err, &result) {
		t.Fatalf("wanted a script diagnostic, got %v", err)
	}
	if result.Source == "" || result.Line < 1 || result.Operation == "" || result.Message == "" {
		t.Fatalf("incomplete diagnostic: %+v", result)
	}
	return result
}

func value(t *testing.T, req script.Request, want any) {
	t.Helper()
	got, err := script.Eval(context.Background(), req)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("value = %#v, error = %v, want %#v", got, err, want)
	}
}

func requireLimit(t *testing.T, err error, limit script.Limit) {
	t.Helper()
	got := failure(t, err)
	if got.Limit != limit || !strings.Contains(got.Message, string(limit)) {
		t.Fatalf("limit = %q, message = %q, want %q", got.Limit, got.Message, limit)
	}
}

func Test_SCR_001_CallerBindingsAndLibraries(t *testing.T) {
	ctx := context.Background()
	object := &script.Object{Type: "Meter", Key: "main", Data: int64(40)}
	req := request("query.star", `{"reading": meter.measure(offset=2), "label": meter.label}`)
	req.Values = map[string]any{"meter": object, "label": "caller meter"}
	req.Types = map[string]script.ObjectType{
		"Meter": {Members: map[string]script.Operation{
			"label": {
				Property: true,
				Invoke: func(call *script.Call) (any, error) {
					if call.Receiver != object {
						return nil, errors.New("wrong receiver")
					}
					return req.Values["label"], nil
				},
			},
			"measure": {
				Signature:   "Meter.measure(offset: int)",
				Description: "Read the meter at the requested offset.",
				Returns:     "int",
				Units:       "milliseconds",
				ErrorCodes:  []string{"OFFSET_OUT_OF_RANGE"},
				Example:     "meter.measure(offset=2)",
				Parameters:  []script.Parameter{{Name: "offset", Types: []string{"int"}}},
				Invoke: func(call *script.Call) (any, error) {
					if call.Receiver != object {
						return nil, errors.New("wrong receiver")
					}
					return call.Receiver.Data.(int64) + call.Arguments["offset"].(int64), nil
				},
			},
		}},
	}
	value(t, req, map[string]any{"reading": int64(42), "label": "caller meter"})
	ops := script.Operations(req)
	if len(ops) != 2 {
		t.Fatalf("operations = %#v, want both declared members", ops)
	}
	var measure script.OperationInfo
	for _, operation := range ops {
		if operation.Name == "Meter.measure" {
			measure = operation
		}
	}
	if measure.Signature != "Meter.measure(offset: int)" ||
		measure.Description != "Read the meter at the requested offset." ||
		measure.Returns != "int" || measure.Units != "milliseconds" ||
		measure.Example != "meter.measure(offset=2)" || measure.Effect || measure.Property ||
		!reflect.DeepEqual(measure.ErrorCodes, []string{"OFFSET_OUT_OF_RANGE"}) {
		t.Fatalf("measure metadata = %#v", measure)
	}

	path := filepath.Join(t.TempDir(), "local.star")
	if err := os.WriteFile(path, []byte("secret = 999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCRIPT_EVAL_SECRET", "unavailable")
	for _, tc := range []struct{ name, source string }{
		{"file", fmt.Sprintf("open(%q)", path)},
		{"environment", `getenv("SCRIPT_EVAL_SECRET")`},
		{"clock", "now()"},
		{"network", `http_get("https://example.invalid/")`},
		{"private payload", "meter.Data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := req
			probe.Source.Text = tc.source
			_, err := script.Eval(ctx, probe)
			failure(t, err)
		})
	}
	denied := script.Source{Name: "loads.star", Text: fmt.Sprintf("load(%q, \"secret\")\n", path)}
	if err := script.Run(ctx, script.Request{Source: denied}); failure(t, err).Operation != "load" {
		t.Fatalf("loading a local file should fail as load, got %v", err)
	}

	var observed any
	var loaded []string
	req.Source.Text = "load(\"allowed.star\", \"double\")\ncapture(double(meter.measure(2)))"
	req.Operations = map[string]script.Operation{"capture": {
		Parameters: []script.Parameter{{Name: "value"}},
		Effect:     true,
		Invoke: func(call *script.Call) (any, error) {
			if call.LoadingLibrary {
				return nil, errors.New("should be running the entry program")
			}
			observed = call.Arguments["value"]
			return nil, nil
		},
	}}
	refused := errors.New("this library was not supplied")
	req.Load = func(call *script.Call, name string) (script.Source, error) {
		loaded = append(loaded, name)
		if name == "allowed.star" {
			return script.Source{Name: "catalog/allowed.star", Text: "def double(number):\n    return number * 2\n"}, nil
		}
		return script.Source{}, refused
	}
	if err := script.Run(ctx, req); err != nil || observed != int64(84) {
		t.Fatalf("supplied library result = %v, error = %v", observed, err)
	}
	req.Source = denied
	if err := script.Run(ctx, req); !errors.Is(err, refused) {
		t.Fatalf("loading an unsupplied library returned %v, want %v", err, refused)
	}
	if !reflect.DeepEqual(loaded, []string{"allowed.star", path}) {
		t.Fatalf("loader names = %q", loaded)
	}
}

func Test_SCR_001_CollectionIterationMembership(t *testing.T) {
	ctx := context.Background()
	req := request("iteration.star", `[item for item in items]`)
	req.Values = map[string]any{"items": []any{int64(1), int64(2)}}
	value(t, req, []any{int64(1), int64(2)})
	req.Source.Text = "items = [1, 2]\nfor item in items:\n    items.append(3)\n"
	if got := failure(t, script.Run(ctx, req)); got.Line != 3 {
		t.Fatalf("mutation while iterating reported line %d, want 3", got.Line)
	}
}

func Test_SCR_002_DiagnosticsPreserveLocationAndCause(t *testing.T) {
	ctx := context.Background()
	refused := errors.New("meter is unavailable")
	req := request("main.star", "\n\nread()")
	req.Operations = map[string]script.Operation{"read": {
		Invoke: func(*script.Call) (any, error) {
			return nil, fmt.Errorf("measurement refused: %w", refused)
		},
	}}
	_, err := script.Eval(ctx, req)
	got := failure(t, err)
	if got.Source != "main.star" || got.Line != 3 || got.Operation != "read" ||
		!strings.Contains(got.Message, refused.Error()) || !errors.Is(err, refused) {
		t.Fatalf("direct diagnostic = %+v, want read at main.star:3 wrapping %v", got, refused)
	}

	for _, tc := range []struct {
		name, text string
	}{
		{"initialization", "marker = 1\nread()\ndef entry():\n    return None\n"},
		{"function", "def entry():\n    read()\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			libraryRequest := req
			libraryRequest.Source.Text = "load(\"lib\", \"entry\")\n\nentry()\n"
			libraryRequest.Load = func(*script.Call, string) (script.Source, error) {
				return script.Source{Name: "provided-library.star", Text: tc.text}, nil
			}
			err := script.Run(ctx, libraryRequest)
			got := failure(t, err)
			if got.Source != "provided-library.star" || got.Line != 2 || got.Operation != "read" ||
				!strings.Contains(got.Message, refused.Error()) || !errors.Is(err, refused) {
				t.Fatalf("library diagnostic = %+v, want read at provided-library.star:2 wrapping %v", got, refused)
			}
		})
	}
	req.Source.Text = "before = 1\nafter =\n"
	got = failure(t, script.Run(ctx, req))
	if got.Source != "main.star" || got.Line != 2 {
		t.Fatalf("syntax diagnostic = %+v, want main.star:2", got)
	}
}

func Test_SCR_003_LimitsAndCancellationLeaveTheNextRunClean(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, source string
		limits       script.Limits
		limit        script.Limit
	}{
		{"source", strings.Repeat("# padding\n", 30), script.Limits{SourceBytes: 64}, script.SourceLimit},
		{"steps", "for i in range(1000000):\n    a = i + 1\n", script.Limits{Steps: 300}, script.StepLimit},
		{"time", "wait()", script.Limits{Time: 50 * time.Millisecond}, script.TimeLimit},
		{"memory", "xs = [0] * 500000\n", script.Limits{MemoryBytes: 2 << 20}, script.MemoryLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request(tc.name+".star", tc.source)
			req.Limits = tc.limits
			req.Operations = map[string]script.Operation{"wait": {
				Invoke: func(call *script.Call) (any, error) {
					select {
					case <-call.Context.Done():
						return nil, call.Context.Err()
					case <-time.After(2 * time.Second):
						return nil, errors.New("callback did not observe time limit")
					}
				},
			}}
			requireLimit(t, script.Run(ctx, req), tc.limit)
			value(t, request("next.star", "21 * 2"), int64(42))
		})
	}

	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	_, err := script.Eval(cancelCtx, request("canceled.star", "1"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled run = %v, want context.Canceled", err)
	}
	cancelCtx, cancel = context.WithCancel(ctx)
	defer cancel()
	started := make(chan struct{})
	req := request("canceled.star", "wait()")
	req.Operations = map[string]script.Operation{"wait": {Invoke: func(call *script.Call) (any, error) {
		close(started)
		select {
		case <-call.Context.Done():
			return nil, call.Context.Err()
		case <-time.After(2 * time.Second):
			return nil, errors.New("callback did not observe cancellation")
		}
	}}}
	done := make(chan error, 1)
	go func() { done <- script.Run(cancelCtx, req) }()
	select {
	case <-started:
		cancel()
	case err := <-done:
		t.Fatalf("run finished before the callback started: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("callback never started")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled run = %v, want context.Canceled", err)
		}
		failure(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("canceled run did not stop")
	}
	value(t, request("next.star", "21 * 2"), int64(42))
}

func Test_SCR_004_LiveMemoryAndCallerReservations(t *testing.T) {
	ctx := context.Background()
	const budget = 2 << 20
	for _, tc := range []struct{ name, source string }{
		{"retained lists", "a = [1] * 90000\nb = [2] * 90000\n"},
		{"temporary slice", "a = [1] * 90000\nb = len(a[:])\n"},
		{"temporary concatenation", "n = len(([1] * 50000) + ([2] * 50000))\n"},
		{"comprehension", "n = len([i for i in range(200000)])\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request("memory.star", tc.source)
			req.Limits.MemoryBytes = budget
			requireLimit(t, script.Run(ctx, req), script.MemoryLimit)
		})
	}
	t.Run("dropped values", func(t *testing.T) {
		req := request("memory.star", "def work():\n    for i in range(16):\n        xs = [i] * 70000\n        if xs[-1] != i:\n            fail(\"wrong value\")\n        xs = None\nwork()\n")
		req.Limits.MemoryBytes = budget
		if err := script.Run(ctx, req); err != nil {
			t.Fatalf("dropped values counted against the limit: %v", err)
		}
	})
	t.Run("caller reservations share budget", func(t *testing.T) {
		var release func()
		req := request("memory.star", "borrow()\nxs = [0] * 90000\n")
		req.Limits.MemoryBytes = budget
		req.Operations = map[string]script.Operation{
			"borrow": {Invoke: func(call *script.Call) (any, error) {
				var err error
				release, err = call.ReserveMemory(1 << 20)
				return nil, err
			}},
			"return_memory": {Invoke: func(*script.Call) (any, error) {
				release()
				return nil, nil
			}},
		}
		requireLimit(t, script.Run(ctx, req), script.MemoryLimit)
		req.Source.Text = "borrow()\nreturn_memory()\nxs = [0] * 90000\n"
		if err := script.Run(ctx, req); err != nil {
			t.Fatalf("released memory counted against the budget: %v", err)
		}
	})
}

func Test_SCR_005_RejectsOversizedOperationsBeforeAllocation(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct{ name, source string }{
		{"repeat list", "[1] * 10000000"},
		{"expand range", "list(range(10000000))"},
		{"replace text", `("x" * 4096).replace("x", "y" * 32768)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request("allocate.star", tc.source)
			req.Limits.MemoryBytes = 2 << 20
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, err := script.Eval(ctx, req)
			runtime.ReadMemStats(&after)
			requireLimit(t, err, script.MemoryLimit)
			// Each attempted allocation exceeds 128 MiB (or equals it).
			if allocated := after.TotalAlloc - before.TotalAlloc; allocated >= 64<<20 {
				t.Fatalf("sandbox allocated %d bytes while refusing a single oversized operation", allocated)
			}
		})
	}
	t.Run("empty joins and repeat once", func(t *testing.T) {
		req := request("allocate.star", `(lambda text: [len(text + ""), len("" + text), len(text * 1)])("x" * 1400000)`)
		req.Limits.MemoryBytes = 2 << 20
		value(t, req, []any{int64(1400000), int64(1400000), int64(1400000)})
	})
}

func Test_SCR_006_PausedCallbackTimeIsExcluded(t *testing.T) {
	req := request("paused.star", "pause() + 2")
	req.Limits.Time = 160 * time.Millisecond
	req.Operations = map[string]script.Operation{"pause": {Invoke: func(call *script.Call) (any, error) {
		resume := call.PauseClock()
		select {
		case <-time.After(300 * time.Millisecond):
		case <-call.Context.Done():
			resume()
			return nil, call.Context.Err()
		}
		check := call.Check()
		resume()
		return int64(40), check
	}}}
	value(t, req, int64(42))
}

func Test_SCR_007_FiftyThousandLookupPasses(t *testing.T) {
	req := request("loop.star", `def tally():
    row = {"value": 25000}
    total = 0
    for i in range(50000):
        if row["value"] <= i:
            total = total + 3
        else:
            total = total + 2
    capture(total)

tally()
`)
	var captured any
	req.Operations = map[string]script.Operation{"capture": {
		Parameters: []script.Parameter{{Name: "value"}},
		Effect:     true,
		Invoke: func(call *script.Call) (any, error) {
			captured = call.Arguments["value"]
			return nil, nil
		},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	start := time.Now()
	err := script.Run(ctx, req)
	if elapsed := time.Since(start); err != nil || captured != int64(125000) || elapsed > 15*time.Second {
		t.Fatalf("loop captured %v in %v with error %v", captured, elapsed, err)
	}
}

func Test_SCR_008_EffectsAreRefusedBeforeCall(t *testing.T) {
	ctx := context.Background()
	calls := 0
	effect := script.Operation{Effect: true, Invoke: func(*script.Call) (any, error) {
		calls++
		return "done", nil
	}}
	req := request("preview.star", "")
	req.Values = map[string]any{"meter": &script.Object{Type: "Meter"}}
	req.Operations = map[string]script.Operation{"publish": effect}
	req.Types = map[string]script.ObjectType{"Meter": {Members: map[string]script.Operation{"publish": effect}}}
	for _, tc := range []struct{ source, operation string }{
		{"publish()", "publish"},
		{"(lambda: publish())()", "publish"},
		{"meter.publish()", "Meter.publish"},
		{"(lambda f: f())(meter.publish)", "Meter.publish"},
	} {
		req.Source.Text = tc.source
		_, err := script.Eval(ctx, req)
		if got := failure(t, err); got.Operation != tc.operation || calls != 0 {
			t.Fatalf("%s: error = %v, calls = %d, want refusal of %s before callback", tc.source, err, calls, tc.operation)
		}
	}
	req.Source.Text = "publish()\nmeter.publish()"
	if err := script.Run(ctx, req); err != nil || calls != 2 {
		t.Fatalf("program effects: calls = %d, error = %v", calls, err)
	}
	var listed int
	for _, op := range script.Operations(req) {
		if (op.Name == "publish" || op.Name == "Meter.publish") && op.Effect {
			listed++
		}
	}
	if listed != 2 {
		t.Fatalf("expected effect metadata for both declarations; found %d", listed)
	}
}

func Test_SCR_009_DiagnosticNamesAndArgumentValidation(t *testing.T) {
	ctx := context.Background()
	calls := 0
	read := script.Operation{
		Parameters: []script.Parameter{
			{Name: "offset", Types: []string{"int"}},
			{Name: "label", Types: []string{"string"}, Optional: true},
		},
		Invoke: func(call *script.Call) (any, error) {
			calls++
			return call.Arguments["offset"], nil
		},
	}
	req := request("names.star", "")
	req.Values = map[string]any{"meter": &script.Object{Type: "Meter"}}
	req.Operations = map[string]script.Operation{"read": read, "open_window": read}
	req.Types = map[string]script.ObjectType{"Meter": {Members: map[string]script.Operation{"read": read, "calibrate": read}}}

	for _, tc := range []struct{ name, source, unknown, suggestion string }{
		{"operation", "open_windw(2)", "open_windw", "open_window"},
		{"attribute", "meter.calibrte", "calibrte", "calibrate"},
		{"keyword", "meter.read(ofset=2)", "ofset", "offset"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := req
			probe.Source.Text = tc.source
			_, err := script.Eval(ctx, probe)
			got := failure(t, err)
			if len(got.Suggestions) == 0 || got.Suggestions[0] != tc.suggestion ||
				!strings.Contains(got.Message, tc.unknown) || calls != 0 {
				t.Fatalf("diagnostic = %+v, calls = %d, want suggestion %q for %q", got, calls, tc.suggestion, tc.unknown)
			}
			if tc.name == "keyword" && (got.Operation != "Meter.read" || got.Argument != "ofset") {
				t.Fatalf("keyword diagnostic = %+v", got)
			}
		})
	}

	for _, tc := range []struct{ name, source, operation, argument string }{
		{"missing", "read()", "read", "offset"},
		{"repeated", "meter.read(2, offset=3)", "Meter.read", "offset"},
		{"wrong position type", `read("two")`, "read", "offset"},
		{"wrong keyword type", "meter.read(offset=2, label=3)", "Meter.read", "label"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := req
			probe.Source.Text = tc.source
			_, err := script.Eval(ctx, probe)
			got := failure(t, err)
			if got.Operation != tc.operation || got.Argument != tc.argument ||
				!strings.Contains(got.Message, tc.argument) || calls != 0 {
				t.Fatalf("diagnostic = %+v, calls = %d, want %s argument %s", got, calls, tc.operation, tc.argument)
			}
		})
	}
	req.Source.Text = `[meter.read(2, "two"), read(offset=4)]`
	value(t, req, []any{int64(2), int64(4)})
}
