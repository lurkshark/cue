package hosted

import (
	"errors"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

func rejectOutput(_ *starlark.Thread, _ *starlark.Builtin, _ starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
	return nil, errors.New("print is unavailable in eval")
}

func mutationMethod(name string) bool {
	switch name {
	case "add", "append", "clear", "discard", "extend", "insert", "pop", "popitem", "remove", "setdefault", "set_text", "update":
		return true
	}
	return false
}

// Eval has no assignment statements. Guard the remaining routes to list,
// dictionary, and set mutation, including dynamically computed attributes.
func checkEvalExpression(expr syntax.Expr) error {
	var failure *Error
	syntax.Walk(expr, func(node syntax.Node) bool {
		if dot, ok := node.(*syntax.DotExpr); failure == nil && ok && mutationMethod(dot.Name.Name) {
			failure = &Error{Line: int(dot.Name.NamePos.Line), Operation: dot.Name.Name,
				Err: errors.New("mutation methods are unavailable in eval")}
		}
		return failure == nil
	})
	if failure != nil {
		return failure
	}
	return nil
}

func evalGetattr(thread *starlark.Thread, builtin *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var value, fallback starlark.Value
	var name string
	if err := starlark.UnpackPositionalArgs(builtin.Name(), args, kwargs, 2, &value, &name, &fallback); err != nil {
		return nil, err
	}
	if mutationMethod(name) {
		return nil, &Error{Operation: name, Err: errors.New("mutation methods are unavailable in eval")}
	}
	return starlark.Universe["getattr"].(*starlark.Builtin).CallInternal(thread, args, kwargs)
}
