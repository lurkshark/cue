package sandbox

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"

	"go.starlark.net/starlark"
)

// A host value is converted structurally. Bound recursion also handles cyclic
// containers crossing the Go boundary without unbounded copying.
const maxValueDepth = 256

func (e *execution) fromGo(value any, depth int) (starlark.Value, error) {
	if depth > maxValueDepth {
		return nil, fmt.Errorf("value contains a cycle or exceeds %d levels of nesting", maxValueDepth)
	}
	switch value := value.(type) {
	case nil:
		return starlark.None, nil
	case bool:
		return starlark.Bool(value), nil
	case int:
		return starlark.MakeInt(value), nil
	case int8:
		return starlark.MakeInt64(int64(value)), nil
	case int16:
		return starlark.MakeInt64(int64(value)), nil
	case int32:
		return starlark.MakeInt64(int64(value)), nil
	case int64:
		return starlark.MakeInt64(value), nil
	case uint:
		return starlark.MakeUint64(uint64(value)), nil
	case uint8:
		return starlark.MakeUint64(uint64(value)), nil
	case uint16:
		return starlark.MakeUint64(uint64(value)), nil
	case uint32:
		return starlark.MakeUint64(uint64(value)), nil
	case uint64:
		return starlark.MakeUint64(value), nil
	case uintptr:
		return starlark.MakeUint64(uint64(value)), nil
	case *big.Int:
		if value == nil {
			return starlark.None, nil
		}
		if err := e.memory.reserve(uint64((value.BitLen() + 7) / 8)); err != nil {
			return nil, err
		}
		return starlark.MakeBigInt(value), nil
	case float64:
		return starlark.Float(value), nil
	case string:
		if err := e.memory.reserve(uint64(len(value))); err != nil {
			return nil, err
		}
		// Count the immutable storage held by the script even when the caller
		// already had the same text before the execution budget began.
		return starlark.String(strings.Clone(value)), nil
	case []byte:
		if err := e.memory.reserve(uint64(len(value))); err != nil {
			return nil, err
		}
		return starlark.Bytes(string(value)), nil
	case []any:
		items, err := e.fromSequence(value, depth)
		if err != nil {
			return nil, err
		}
		return starlark.NewList(items), nil
	case Tuple:
		return e.fromSequence(value, depth)
	case map[string]any:
		if err := e.memory.product(uint64(len(value)), 5*valueBytes); err != nil {
			return nil, err
		}
		dict := starlark.NewDict(len(value))
		for index, key := range slices.Sorted(maps.Keys(value)) {
			if err := e.checkTransfer(index); err != nil {
				return nil, err
			}
			if err := e.setEntry(dict, key, value[key], depth); err != nil {
				return nil, err
			}
		}
		return dict, nil
	case Dict:
		if err := e.memory.product(uint64(len(value)), 4*valueBytes); err != nil {
			return nil, err
		}
		dict := starlark.NewDict(len(value))
		for index, entry := range value {
			if err := e.checkTransfer(index); err != nil {
				return nil, err
			}
			if err := e.setEntry(dict, entry.Key, entry.Value, depth); err != nil {
				return nil, err
			}
		}
		return dict, nil
	case *Object:
		if value == nil {
			return starlark.None, nil
		}
		if _, ok := e.request.Types[value.Type]; !ok {
			return nil, fmt.Errorf("undeclared object type %q", value.Type)
		}
		return &objectValue{execution: e, object: value, typeName: value.Type, key: value.Key}, nil
	default:
		return nil, fmt.Errorf("unsupported Go value type %T", value)
	}
}

func (e *execution) fromSequence(values []any, depth int) (starlark.Tuple, error) {
	if err := e.memory.product(uint64(len(values)), valueBytes); err != nil {
		return nil, err
	}
	result := make(starlark.Tuple, len(values))
	for index, value := range values {
		if err := e.checkTransfer(index); err != nil {
			return nil, err
		}
		item, err := e.fromGo(value, depth+1)
		if err != nil {
			return nil, err
		}
		result[index] = item
	}
	return result, nil
}

func (e *execution) setEntry(dict *starlark.Dict, key, value any, depth int) error {
	convertedKey, err := e.fromGo(key, depth+1)
	if err != nil {
		return err
	}
	converted, err := e.fromGo(value, depth+1)
	if err != nil {
		return err
	}
	return dict.SetKey(convertedKey, converted)
}

func (e *execution) toGo(value starlark.Value, depth int) (any, error) {
	if depth > maxValueDepth {
		return nil, fmt.Errorf("value contains a cycle or exceeds %d levels of nesting", maxValueDepth)
	}
	switch value := value.(type) {
	case starlark.NoneType:
		return nil, nil
	case starlark.Bool:
		return bool(value), nil
	case starlark.Int:
		if small, ok := value.Int64(); ok {
			return small, nil
		}
		return value.BigInt(), e.check()
	case starlark.Float:
		return float64(value), nil
	case starlark.String:
		return string(value), nil
	case starlark.Bytes:
		if err := e.memory.reserve(uint64(len(value))); err != nil {
			return nil, err
		}
		return []byte(value), nil
	case *starlark.List:
		return e.toSequence(value, depth)
	case starlark.Tuple:
		converted, err := e.toSequence(value, depth)
		return Tuple(converted), err
	case *starlark.Dict:
		return e.toDict(value, depth)
	case *objectValue:
		return value.object, nil
	default:
		return nil, fmt.Errorf("script value of type %s cannot cross the Go boundary", value.Type())
	}
}

func (e *execution) toSequence(values starlark.Indexable, depth int) ([]any, error) {
	if err := e.memory.product(uint64(values.Len()), valueBytes); err != nil {
		return nil, err
	}
	result := make([]any, values.Len())
	for index := range result {
		if err := e.checkTransfer(index); err != nil {
			return nil, err
		}
		value, err := e.toGo(values.Index(index), depth+1)
		if err != nil {
			return nil, err
		}
		result[index] = value
	}
	return result, nil
}

func (e *execution) toDict(dict *starlark.Dict, depth int) (any, error) {
	if err := e.memory.product(uint64(dict.Len()), 3*valueBytes); err != nil {
		return nil, err
	}
	allText := true
	for key := range dict.Entries() {
		if _, ok := key.(starlark.String); !ok {
			allText = false
			break
		}
	}
	if allText {
		result := make(map[string]any, dict.Len())
		for key, value := range dict.Entries() {
			if err := e.checkTransfer(len(result)); err != nil {
				return nil, err
			}
			item, err := e.toGo(value, depth+1)
			if err != nil {
				return nil, err
			}
			result[string(key.(starlark.String))] = item
		}
		return result, nil
	}
	result := make(Dict, 0, dict.Len())
	for key, value := range dict.Entries() {
		if err := e.checkTransfer(len(result)); err != nil {
			return nil, err
		}
		convertedKey, err := e.toGo(key, depth+1)
		if err != nil {
			return nil, err
		}
		item, err := e.toGo(value, depth+1)
		if err != nil {
			return nil, err
		}
		result = append(result, Entry{Key: convertedKey, Value: item})
	}
	return result, nil
}

func (e *execution) checkTransfer(index int) error {
	if index%memoryCheckSteps == 0 {
		return e.check()
	}
	return nil
}
