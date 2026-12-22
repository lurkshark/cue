// Package recipe compiles a small Starlark vocabulary to pure cut lists.
// No script receives a path, project writer or audio buffer.
package recipe

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/wave"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

const MaxBytes = 8192

type Option struct {
	Label  string      `json:"label"`
	Clips  []wave.Clip `json:"clips"`
	Frames int64       `json:"frames"`
}

// Reject ambient builtins, imports, attribute access, unbounded expressions
// and container arithmetic before execution. Bound steps separately for loops.
func allowed(file *syntax.File, env starlark.StringDict) error {
	var problem error
	syntax.Walk(file, func(n syntax.Node) bool {
		if problem != nil {
			return false
		}
		switch v := n.(type) {
		case nil, *syntax.File, *syntax.ExprStmt, *syntax.Ident, *syntax.Literal, *syntax.ListExpr:
			return true
		case *syntax.ForStmt:
			id, ok := v.Vars.(*syntax.Ident)
			_, list := v.X.(*syntax.ListExpr)
			if ok && list && !env.Has(id.Name) {
				return true
			}
		case *syntax.CallExpr:
			if fn, ok := v.Fn.(*syntax.Ident); ok && env.Has(fn.Name) {
				return true
			}
		}
		pos, _ := n.Span()
		problem = fmt.Errorf("%s: use only for loops, lists, literals, option, take and room", pos)
		return false
	})
	return problem
}

// A clip is an immutable, validated source range, never a script-supplied tuple.
type clipValue struct{ clip wave.Clip }

func (v clipValue) String() string {
	return fmt.Sprintf("%s(%d, %d)", v.clip.Source, v.clip.Start, v.clip.End)
}
func (clipValue) Type() string          { return "clip" }
func (clipValue) Truth() starlark.Bool  { return starlark.True }
func (clipValue) Freeze()               {}
func (clipValue) Hash() (uint32, error) { return 0, fmt.Errorf("unhashable clip") }

func clipBuiltin(name string, sources wave.Sources) *starlark.Builtin {
	return starlark.NewBuiltin(name, func(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var start, end int64
		if err := starlark.UnpackPositionalArgs(name, args, kwargs, 2, &start, &end); err != nil {
			return nil, err
		}
		cuts := []wave.Clip{{Source: name, Start: start, End: end}}
		if _, err := sources.Map(cuts); err != nil {
			return nil, err
		}
		return clipValue{cuts[0]}, nil
	})
}

func Compile(src []byte, sources wave.Sources) ([]Option, error) {
	if len(src) > MaxBytes || !utf8.Valid(src) {
		return nil, fmt.Errorf("provide up to %d UTF-8 bytes", MaxBytes)
	}
	opts := syntax.FileOptions{TopLevelControl: true}
	file, err := opts.Parse("recipe", src, 0)
	if err != nil {
		return nil, err
	}
	var list []Option
	labels := map[string]bool{}
	option := func(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if len(kwargs) != 0 || len(args) < 2 || len(args) > 17 || len(list) >= 6 {
			return nil, fmt.Errorf("use up to six options with a label and 1 to 16 clips each")
		}
		label, ok := starlark.AsString(args[0])
		if _, integer := args[0].(starlark.Int); integer {
			label = args[0].String()
			ok = true
		}
		if !ok || !utf8.ValidString(label) || strings.TrimSpace(label) == "" || len(label) > 128 || labels[label] {
			return nil, fmt.Errorf("use distinct text or integer labels up to 128 bytes")
		}
		labels[label] = true
		var cuts []wave.Clip
		for _, v := range args[1:] {
			part, ok := v.(clipValue)
			if !ok {
				return nil, fmt.Errorf("expected a take or room clip")
			}
			cuts = append(cuts, part.clip)
		}
		frames, err := sources.Map(cuts)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		list = append(list, Option{label, cuts, frames})
		return starlark.None, nil
	}
	env := starlark.StringDict{"take": clipBuiltin("take", sources), "room": clipBuiltin("room", sources), "option": starlark.NewBuiltin("option", option)}
	if err := allowed(file, env); err != nil {
		return nil, err
	}
	program, err := starlark.FileProgram(file, env.Has)
	if err != nil {
		return nil, err
	}
	thread := &starlark.Thread{Name: "cue"}
	thread.SetMaxExecutionSteps(20000)
	if _, err = program.Init(thread, env); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("provide at least one option")
	}
	return list, nil
}
