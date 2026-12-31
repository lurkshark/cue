package sandbox

import (
	"errors"
	"slices"
	"strings"

	"go.starlark.net/resolve"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

// locate keeps the innermost diagnostic while preserving the original Go
// error chain through libraries and native callbacks.
func locate(position scriptPosition, err error, request Request) *Error {
	result := &Error{Source: position.source, Line: position.line, Operation: position.op, Message: err.Error(), Cause: err}
	var evaluation *starlark.EvalError
	var parse syntax.Error
	var resolution resolve.ErrorList
	switch {
	case errors.As(err, &parse):
		result.Source, result.Line, result.Operation = parse.Pos.Filename(), int(parse.Pos.Line), "parse"
		result.Message = parse.Msg
	case errors.As(err, &resolution) && len(resolution) > 0:
		first := resolution[0]
		result.Source, result.Line, result.Operation = first.Pos.Filename(), int(first.Pos.Line), "resolve"
		result.Message = first.Msg
		if unknown, ok := strings.CutPrefix(first.Msg, "undefined: "); ok {
			name, hint, hasHint := strings.Cut(unknown, " (did you mean ")
			result.Operation = name
			names := make([]string, 0, len(request.Operations)+1)
			for candidate := range request.Operations {
				names = append(names, candidate)
			}
			if hasHint {
				names = append(names, strings.TrimSuffix(hint, "?)"))
			}
			result.Suggestions = closest(name, names)
			result.Message = "undefined: " + name
		}
	case errors.As(err, &evaluation):
		for depth := 0; depth < len(evaluation.CallStack); depth++ {
			frame := evaluation.CallStack.At(depth)
			if depth == 0 && !isCheckpoint(frame.Name) {
				result.Operation = frame.Name
			}
			if frame.Pos.Line > 0 {
				result.Source, result.Line = frame.Pos.Filename(), int(frame.Pos.Line)
				break
			}
		}
	}
	var declared *Error
	if errors.As(err, &declared) {
		if declared.Line > 0 {
			result.Line = declared.Line
		}
		if declared.Source != "" {
			result.Source = declared.Source
		}
		if declared.Operation != "" {
			result.Operation = declared.Operation
		}
		if declared.Message != "" {
			result.Message = declared.Message
		}
		result.Argument, result.Suggestions, result.Limit = declared.Argument, declared.Suggestions, declared.Limit
	}
	var limit Limit
	if errors.As(err, &limit) {
		result.Limit = limit
		if !strings.Contains(result.Message, string(limit)) {
			result.Message = limit.Error()
		}
	}
	result.Line = max(result.Line, 1)
	if len(result.Suggestions) > 0 && !strings.Contains(result.Message, "did you mean ") {
		result.Message += " (did you mean " + strings.Join(result.Suggestions, ", ") + "?)"
	}
	return result
}

// Upstream resolution rejects repeated explicit keywords before a callback
// can validate its arguments. Recover the call name from the original syntax.
func resolutionDiagnostic(err error, root syntax.Node, globals starlark.StringDict) error {
	var issues resolve.ErrorList
	if !errors.As(err, &issues) || len(issues) == 0 {
		return err
	}
	first := issues[0]
	argument, ok := strings.CutPrefix(first.Msg, "keyword argument ")
	if !ok || !strings.HasSuffix(argument, " is repeated") {
		return err
	}
	argument = strings.Trim(strings.TrimSuffix(argument, " is repeated"), `"`)
	var operation string
	syntax.Walk(root, func(node syntax.Node) bool {
		if operation != "" {
			return false
		}
		call, ok := node.(*syntax.CallExpr)
		if !ok {
			return true
		}
		for _, arg := range call.Args {
			keyword, ok := arg.(*syntax.BinaryExpr)
			if ok && keyword.Op == syntax.EQ && syntax.Start(keyword.X) == first.Pos {
				operation = callName(call.Fn, globals)
				return false
			}
		}
		return true
	})
	if operation == "" {
		return err
	}
	return &Error{Source: first.Pos.Filename(), Line: int(first.Pos.Line), Operation: operation, Argument: argument, Message: first.Msg, Cause: err}
}

func callName(expr syntax.Expr, globals starlark.StringDict) string {
	switch expr := expr.(type) {
	case *syntax.Ident:
		return expr.Name
	case *syntax.DotExpr:
		if receiver, ok := originalOperand(expr.X).(*syntax.Ident); ok {
			if object, ok := globals[receiver.Name].(*objectValue); ok {
				return object.typeName + "." + expr.Name.Name
			}
		}
		return expr.Name.Name
	case *syntax.ParenExpr:
		return callName(expr.X, globals)
	case *syntax.CallExpr:
		if original := originalOperand(expr); original != expr {
			return callName(original, globals)
		}
	}
	return "call"
}

func originalOperand(expr syntax.Expr) syntax.Expr {
	if call, ok := expr.(*syntax.CallExpr); ok && len(call.Args) == 1 {
		if name, ok := call.Fn.(*syntax.Ident); ok && (name.Name == memoryCall || name.Name == deadlineCheckpoint) {
			return call.Args[0]
		}
	}
	return expr
}

func stopped(failure *Error, cause error) *Error {
	var limit Limit
	if errors.As(cause, &limit) {
		failure.Limit = limit
	}
	if !errors.Is(failure, cause) {
		failure.Cause = errors.Join(cause, failure.Cause)
		failure.Message = cause.Error()
	}
	return failure
}

func isCheckpoint(name string) bool {
	switch name {
	case "checkpoint", "binary", "call", "expand", "slice":
		return true
	default:
		return false
	}
}

func closest(name string, names []string) []string {
	slices.Sort(names)
	names = slices.Compact(names)
	var matches []string
	best := int(^uint(0) >> 1)
	for _, candidate := range names {
		distance := editDistance(name, candidate)
		if distance < best {
			best, matches = distance, matches[:0]
		}
		if distance == best && len(matches) < 3 {
			matches = append(matches, candidate)
		}
	}
	return matches
}

func editDistance(left, right string) int {
	// Keep the work rows proportional to the shorter name.
	if len(right) > len(left) {
		left, right = right, left
	}
	prior, current := make([]int, len(right)+1), make([]int, len(right)+1)
	for i := range prior {
		prior[i] = i
	}
	for i := 0; i < len(left); i++ {
		current[0] = i + 1
		for j := 0; j < len(right); j++ {
			cost := 0
			if left[i] != right[j] {
				cost = 1
			}
			current[j+1] = min(prior[j+1]+1, current[j]+1, prior[j]+cost)
		}
		prior, current = current, prior
	}
	return prior[len(right)]
}
