package sandbox

import (
	"fmt"
	"maps"
	"slices"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

// objectValue exposes only declared attributes. Data stays with the caller.
type objectValue struct {
	execution *execution
	object    *Object
	typeName  string
	key       string
}

func (o *objectValue) String() string       { return "<" + o.typeName + ">" }
func (o *objectValue) Type() string         { return o.typeName }
func (o *objectValue) Truth() starlark.Bool { return starlark.True }
func (o *objectValue) Freeze()              {}

func (o *objectValue) Hash() (uint32, error) {
	if o.key == "" {
		return 0, fmt.Errorf("unhashable type: %s", o.typeName)
	}
	typeHash, _ := starlark.String(o.typeName).Hash()
	keyHash, _ := starlark.String(o.key).Hash()
	return 31*typeHash + keyHash, nil
}

func (o *objectValue) CompareSameType(op syntax.Token, value starlark.Value, _ int) (bool, error) {
	other, ok := value.(*objectValue)
	equal := ok && o.typeName == other.typeName && o.key == other.key && (o.key != "" || o.object == other.object)
	switch op {
	case syntax.EQL:
		return equal, nil
	case syntax.NEQ:
		return !equal, nil
	default:
		return false, fmt.Errorf("%s does not support ordering", o.typeName)
	}
}

func (o *objectValue) members() map[string]Operation {
	return o.execution.request.Types[o.typeName].Members
}

func (o *objectValue) Attr(name string) (starlark.Value, error) {
	operation, ok := o.members()[name]
	qualified := o.typeName + "." + name
	if !ok {
		return nil, &Error{Operation: qualified, Message: fmt.Sprintf("%s has no attribute %q", o.typeName, name), Suggestions: closest(name, o.AttrNames())}
	}
	if operation.Property {
		return o.execution.invoke(qualified, operation, o.object, nil, nil)
	}
	return o.execution.bind(qualified, operation, o.object), nil
}

func (o *objectValue) AttrNames() []string { return slices.Sorted(maps.Keys(o.members())) }
