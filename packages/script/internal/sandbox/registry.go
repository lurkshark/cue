package sandbox

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.starlark.net/starlark"
)

func Operations(request Request) []OperationInfo {
	var operations []OperationInfo
	appendOperation := func(name string, operation Operation) {
		parameters := slices.Clone(operation.Parameters)
		for i := range parameters {
			parameters[i].Types = slices.Clone(parameters[i].Types)
		}
		operations = append(operations, OperationInfo{
			Name: name, Signature: operation.Signature, Description: operation.Description,
			Returns: operation.Returns, Units: operation.Units, ErrorCodes: slices.Clone(operation.ErrorCodes),
			Example: operation.Example, Effect: operation.Effect, Property: operation.Property, Parameters: parameters,
		})
	}
	for name, operation := range request.Operations {
		appendOperation(name, operation)
	}
	for typeName, objectType := range request.Types {
		for name, operation := range objectType.Members {
			appendOperation(typeName+"."+name, operation)
		}
	}
	slices.SortFunc(operations, func(left, right OperationInfo) int { return strings.Compare(left.Name, right.Name) })
	return operations
}

func (e *execution) globals() (starlark.StringDict, error) {
	if err := e.memory.product(uint64(len(e.request.Values))+uint64(len(e.request.Operations)), 4*valueBytes); err != nil {
		return nil, err
	}
	globals := make(starlark.StringDict, len(e.request.Values)+len(e.request.Operations)+8)
	globals["getattr"] = starlark.NewBuiltin("getattr", declaredGetattr)
	globals["hasattr"] = starlark.NewBuiltin("hasattr", declaredHasattr)
	for _, name := range slices.Sorted(maps.Keys(e.request.Values)) {
		value, err := e.fromGo(e.request.Values[name], 0)
		if err != nil {
			return nil, &Error{Operation: name, Message: err.Error(), Cause: err}
		}
		globals[name] = value
	}
	for name, declaration := range e.request.Operations {
		if _, exists := e.request.Values[name]; exists {
			return nil, &Error{Operation: name, Message: "name is declared as both a value and an operation"}
		}
		globals[name] = e.bind(name, declaration, nil)
	}
	e.memory.install(globals)
	return globals, nil
}

// Mark native callbacks so the inherited Starlark builtin guards do not
// assign semantics based on a caller-supplied name such as print or sorted.
type nativeOperation struct{ *starlark.Builtin }

func (e *execution) bind(name string, operation Operation, receiver *Object) starlark.Value {
	return &nativeOperation{starlark.NewBuiltin(name, func(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		return e.invoke(name, operation, receiver, args, kwargs)
	})}
}

func (e *execution) invoke(name string, operation Operation, receiver *Object, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	wrap := func(err error) error { return &Error{Operation: name, Message: err.Error(), Cause: err} }
	if err := trackOperation(e.thread, name); err != nil {
		return nil, wrap(err)
	}
	if e.expression && operation.Effect {
		return nil, unavailableEffect(name)
	}
	if operation.Invoke == nil {
		return nil, &Error{Operation: name, Message: "operation has no callback"}
	}
	arguments, err := e.bindArguments(name, operation.Parameters, args, kwargs)
	if err != nil {
		return nil, err
	}
	if err := e.check(); err != nil {
		return nil, wrap(err)
	}
	result, err := operation.Invoke(e.call(receiver, arguments))
	if err != nil {
		return nil, wrap(err)
	}
	if err := e.check(); err != nil {
		return nil, wrap(err)
	}
	value, err := e.fromGo(result, 0)
	if err != nil {
		return nil, wrap(err)
	}
	return value, nil
}

func (e *execution) bindArguments(name string, parameters []Parameter, positional starlark.Tuple, keywords []starlark.Tuple) (map[string]any, error) {
	failure := func(argument, message string, cause error) *Error {
		return &Error{Operation: name, Argument: argument, Message: message, Cause: cause}
	}
	if len(positional) > len(parameters) {
		argument := fmt.Sprintf("#%d", len(parameters)+1)
		return nil, failure(argument, fmt.Sprintf("unexpected positional argument %s", argument), nil)
	}
	bound := make(map[string]starlark.Value, len(parameters))
	for index, value := range positional {
		bound[parameters[index].Name] = value
	}
	for _, entry := range keywords {
		argument := string(entry[0].(starlark.String))
		if _, exists := bound[argument]; exists {
			return nil, failure(argument, fmt.Sprintf("argument %q was provided more than once", argument), nil)
		}
		match := slices.ContainsFunc(parameters, func(parameter Parameter) bool { return parameter.Name == argument })
		if !match {
			names := make([]string, 0, len(parameters))
			for _, parameter := range parameters {
				names = append(names, parameter.Name)
			}
			err := failure(argument, fmt.Sprintf("unknown argument %q", argument), nil)
			err.Suggestions = closest(argument, names)
			return nil, err
		}
		bound[argument] = entry[1]
	}
	arguments := make(map[string]any, len(bound))
	for _, parameter := range parameters {
		value, exists := bound[parameter.Name]
		if !exists {
			if parameter.Optional {
				continue
			}
			return nil, failure(parameter.Name, fmt.Sprintf("missing argument %q", parameter.Name), nil)
		}
		if len(parameter.Types) > 0 && !slices.Contains(parameter.Types, value.Type()) {
			return nil, failure(parameter.Name, fmt.Sprintf("argument %q requires %s, got %s", parameter.Name, strings.Join(parameter.Types, " or "), value.Type()), nil)
		}
		converted, err := e.toGo(value, 0)
		if err != nil {
			return nil, failure(parameter.Name, fmt.Sprintf("argument %q: %s", parameter.Name, err), err)
		}
		arguments[parameter.Name] = converted
	}
	return arguments, nil
}
