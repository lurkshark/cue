package sandbox

import (
	"fmt"

	"go.starlark.net/starlark"
)

func unavailableEffect(name string) error {
	return &Error{Operation: name, Message: "operations with effects are unavailable in eval"}
}

// Keep errors from a declared property visible even when getattr has a
// fallback. The fallback applies only when the member is absent.
func declaredGetattr(thread *starlark.Thread, builtin *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var value, fallback starlark.Value
	var name string
	if err := starlark.UnpackPositionalArgs(builtin.Name(), args, kwargs, 2, &value, &name, &fallback); err != nil {
		return nil, err
	}
	if receiver, ok := value.(*objectValue); ok {
		if _, exists := receiver.members()[name]; !exists && fallback != nil {
			return fallback, nil
		}
		return receiver.Attr(name)
	}
	result, err := starlark.Universe["getattr"].(*starlark.Builtin).CallInternal(thread, args, kwargs)
	if err != nil {
		if attrs, ok := value.(starlark.HasAttrs); ok {
			return nil, &Error{Operation: name, Message: fmt.Sprintf("%s has no attribute %q", value.Type(), name), Suggestions: closest(name, attrs.AttrNames())}
		}
	}
	return result, err
}

func declaredHasattr(thread *starlark.Thread, builtin *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var value starlark.Value
	var name string
	if err := starlark.UnpackPositionalArgs(builtin.Name(), args, kwargs, 2, &value, &name); err != nil {
		return nil, err
	}
	if receiver, ok := value.(*objectValue); ok {
		_, exists := receiver.members()[name]
		return starlark.Bool(exists), nil
	}
	return starlark.Universe["hasattr"].(*starlark.Builtin).CallInternal(thread, args, kwargs)
}
