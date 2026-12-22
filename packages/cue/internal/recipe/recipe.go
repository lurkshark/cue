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

func clip(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var first, last int64
	if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 2, &first, &last); err != nil {
		return nil, err
	}
	return starlark.Tuple{starlark.String(b.Name()), args[0], args[1]}, nil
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
			// Only take and room can construct tuples in the allowed language.
			part, ok := v.(starlark.Tuple)
			if !ok || len(part) != 3 {
				return nil, fmt.Errorf("expected a take or room clip")
			}
			name, _ := starlark.AsString(part[0])
			start, _ := part[1].(starlark.Int).Int64()
			end, _ := part[2].(starlark.Int).Int64()
			cuts = append(cuts, wave.Clip{Source: name, Start: start, End: end})
		}
		frames, err := sources.Map(cuts)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		list = append(list, Option{label, cuts, frames})
		return starlark.None, nil
	}
	env := starlark.StringDict{"take": starlark.NewBuiltin("take", clip), "room": starlark.NewBuiltin("room", clip), "option": starlark.NewBuiltin("option", option)}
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
