package sandbox

import (
	"context"
	"math"
	"slices"
	"strings"
	"unicode"

	"go.starlark.net/starlark"
)

func (m *memoryBudget) guardBuiltin(value starlark.Value) starlark.Value {
	builtin, ok := value.(*starlark.Builtin)
	if !ok {
		return value
	}
	guarded := starlark.NewBuiltin(builtin.Name(), func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := trackOperation(thread, builtin.Name()); err != nil {
			return nil, err
		}
		if err := m.reserve(0); err != nil {
			return nil, err
		}
		if err := m.checkBuiltin(builtin, args, kwargs); err != nil {
			return nil, err
		}
		watch := thread.Local(deadlineCheckpoint).(*scriptWatch)
		if err := context.Cause(watch.ctx); err != nil {
			return nil, err
		}
		args = guardBuiltinIteration(watch.ctx, builtin, args)
		args, kwargs = m.guardKey(builtin.Name(), args, kwargs)
		result, err := builtin.CallInternal(thread, args, kwargs)
		if err == nil {
			err = context.Cause(watch.ctx)
		}
		if err == nil {
			err = m.reserve(0)
		}
		return result, err
	})
	if receiver := builtin.Receiver(); receiver != nil {
		guarded = guarded.BindReceiver(receiver)
	}
	return guarded
}

// Some builtins consume a range without allocating a result proportional to
// its length and without reentering the VM. Stop those loops on cancellation.
func guardBuiltinIteration(ctx context.Context, builtin *starlark.Builtin, args starlark.Tuple) starlark.Tuple {
	if len(args) != 1 || builtin.Receiver() != nil {
		return args
	}
	switch builtin.Name() {
	case "all", "any", "min", "max":
		if iterable, ok := args[0].(starlark.Iterable); ok {
			return starlark.Tuple{cancellableIterable{Iterable: iterable, ctx: ctx}}
		}
	}
	return args
}

type cancellableIterable struct {
	starlark.Iterable
	ctx context.Context
}

func (v cancellableIterable) Iterate() starlark.Iterator {
	return &cancellableIterator{Iterator: v.Iterable.Iterate(), ctx: v.ctx}
}

type cancellableIterator struct {
	starlark.Iterator
	ctx   context.Context
	steps uint64
}

func (iter *cancellableIterator) Next(value *starlark.Value) bool {
	if iter.steps%memoryCheckSteps == 0 && iter.ctx.Err() != nil {
		return false
	}
	iter.steps++
	return iter.Iterator.Next(value)
}

// Sorting and extrema call their keys from Go, outside the script's normal
// call instructions.
func (m *memoryBudget) guardKey(name string, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Tuple, []starlark.Tuple) {
	switch name {
	case "sorted":
		if len(args) > 1 {
			if key := m.guardKeyCallback(args[1]); key != nil {
				args = slices.Clone(args)
				args[1] = key
			}
		}
	case "min", "max":
	default:
		return args, kwargs
	}
	for i, kv := range kwargs {
		if kv[0] == starlark.String("key") {
			if key := m.guardKeyCallback(kv[1]); key != nil {
				kwargs = slices.Clone(kwargs)
				kwargs[i] = starlark.Tuple{kv[0], key}
			}
		}
	}
	return args, kwargs
}

func (m *memoryBudget) guardKeyCallback(value starlark.Value) *starlark.Builtin {
	key, ok := m.guardBuiltin(value).(starlark.Callable)
	if !ok {
		return nil
	}
	return starlark.NewBuiltin(key.Name(), func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		watch := thread.Local(deadlineCheckpoint).(*scriptWatch)
		if err := context.Cause(watch.ctx); err != nil {
			return nil, err
		}
		caller := watch.currentPosition()
		result, err := starlark.Call(thread, key, args, kwargs)
		if err == nil && context.Cause(watch.ctx) == nil {
			// Comparisons after the key returns belong to the outer built-in.
			watch.setPosition(caller)
		}
		return result, err
	})
}

func (m *memoryBudget) checkBuiltin(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) error {
	name := b.Name()
	if text, ok := starlark.AsString(b.Receiver()); ok {
		switch name {
		case "replace":
			return m.checkReplace(text, args, kwargs)
		case "join":
			return m.checkJoin(text, args, kwargs)
		case "format":
			return m.checkFormat(text, args, kwargs)
		case "split", "rsplit", "splitlines":
			return m.checkSplit(name, text, args, kwargs)
		}
		return nil
	}
	if _, ok := b.Receiver().(*starlark.Set); ok {
		switch name {
		case "update", "union", "symmetric_difference":
			for _, arg := range args {
				if arg.Type() == "range" && starlark.Len(arg) > 0 {
					if err := m.product(uint64(starlark.Len(arg)), 4*valueBytes); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if dict, ok := b.Receiver().(*starlark.Dict); ok {
		switch name {
		case "keys":
			return m.product(uint64(dict.Len()), valueBytes)
		case "items", "values":
			return m.product(uint64(dict.Len()), 5*valueBytes)
		case "update":
			return m.checkDict(args, kwargs)
		}
	}
	if b.Receiver() != nil && name != "extend" {
		return nil
	}
	switch name {
	case "dict":
		return m.checkDict(args, kwargs)
	case "repr", "str", "print", "fail":
		if name == "print" && b != starlark.Universe["print"] {
			// Eval and library initialization reject print before formatting.
			return nil
		}
		return m.checkTextBuiltin(name, args, kwargs)
	}
	if name == "zip" {
		if len(args) == 0 || len(kwargs) != 0 {
			return nil
		}
		unit := valueBytes * uint64(len(args)+1)
		rows := m.countCeiling(unit)
		for _, arg := range args {
			if _, ok := arg.(starlark.Iterable); !ok {
				return nil
			}
			if n := starlark.Len(arg); n >= 0 {
				rows = min(rows, n)
			}
		}
		for _, arg := range args {
			if starlark.Len(arg) < 0 {
				rows = iterableCount(arg.(starlark.Iterable), rows)
			}
		}
		return m.product(uint64(rows), unit)
	}

	var iterable starlark.Value
	unit := valueBytes
	switch name {
	case "sorted":
		var key starlark.Callable
		var reverse bool
		if starlark.UnpackArgs(name, args, kwargs, "iterable", &iterable, "key?", &key, "reverse?", &reverse) != nil {
			return nil
		}
		if key != nil {
			unit *= 2
		}
	case "enumerate":
		unit *= 3
	case "set":
		// Each range member is distinct and requires a hash table entry.
		unit *= 4
	case "bytes":
		if len(args) == 1 && len(kwargs) == 0 {
			if text, ok := starlark.AsString(args[0]); ok {
				return m.checkTranscode(text)
			}
		}
		unit = 1
	case "list", "tuple", "reversed", "extend":
	default:
		return nil
	}
	if iterable == nil && len(args) > 0 {
		iterable = args[0]
	}
	if iterable == nil || (name == "set" && iterable.Type() != "range") {
		return nil
	}
	if values, ok := iterable.(starlark.Iterable); ok {
		return m.checkMaterialize(values, unit)
	}
	return nil
}

func (m *memoryBudget) checkMaterialize(values starlark.Iterable, unit uint64) error {
	n := iterableCount(values, m.countCeiling(unit))
	if n == 0 {
		return nil
	}
	return m.product(uint64(n), unit)
}

func (m *memoryBudget) countCeiling(unit uint64) int {
	return int(min(m.limit/unit+1, uint64(math.MaxInt)))
}

func (m *memoryBudget) checkDict(args starlark.Tuple, kwargs []starlark.Tuple) error {
	count := uint64(len(kwargs))
	if len(args) == 1 {
		if input, ok := args[0].(starlark.IterableMapping); ok {
			// The builtin copies the mapping's items before populating the dict.
			count += uint64(starlark.Len(input))
			return m.product(count, 8*valueBytes)
		}
	}
	return m.product(count, 4*valueBytes)
}

func iterableCount(values starlark.Iterable, ceiling int) int {
	if n := starlark.Len(values); n >= 0 {
		return min(n, ceiling)
	}
	n := 0
	for range starlark.Elements(values) {
		n++
		if n >= ceiling {
			break
		}
	}
	return min(n, ceiling)
}

func (m *memoryBudget) checkReplace(text string, args starlark.Tuple, kwargs []starlark.Tuple) error {
	var old, replacement string
	count := -1
	if starlark.UnpackPositionalArgs("replace", args, kwargs, 2, &old, &replacement, &count) != nil || count == 0 || old == replacement {
		return nil
	}
	matches := strings.Count(text, old)
	if count > 0 {
		matches = min(matches, count)
	}
	if matches == 0 {
		return nil
	}
	if len(replacement) > len(old) {
		growth := uint64(len(replacement) - len(old))
		if uint64(len(text)) > m.limit || uint64(matches) > (m.limit-uint64(len(text)))/growth {
			return m.fail()
		}
	}
	return m.reserve(uint64(len(text) + matches*(len(replacement)-len(old))))
}

func (m *memoryBudget) checkJoin(text string, args starlark.Tuple, kwargs []starlark.Tuple) error {
	var iterable starlark.Iterable
	if starlark.UnpackPositionalArgs("join", args, kwargs, 1, &iterable) != nil {
		return nil
	}
	iter := iterable.Iterate()
	defer iter.Done()
	var value starlark.Value
	var size uint64
	for i := 0; iter.Next(&value); i++ {
		part, ok := starlark.AsString(value)
		if !ok {
			return nil
		}
		if i > 0 {
			size += uint64(len(text))
		}
		size += uint64(len(part))
		if size > m.limit {
			return m.fail()
		}
	}
	return m.reserve(size)
}

func (m *memoryBudget) checkSplit(name, text string, args starlark.Tuple, kwargs []starlark.Tuple) error {
	if name == "splitlines" {
		return m.product(uint64(strings.Count(text, "\n")+1), 2*valueBytes)
	}
	var sep starlark.Value = starlark.None
	count := -1
	if starlark.UnpackPositionalArgs(name, args, kwargs, 0, &sep, &count) != nil {
		return nil
	}
	if sep == starlark.None {
		if name == "rsplit" && count >= 0 {
			// Right splitting preallocates using maxsplit even if the string is empty.
			if err := m.product(uint64(count)+1, valueBytes); err != nil {
				return err
			}
		}
		fields, inField := 0, false
		for _, r := range text {
			space := unicode.IsSpace(r)
			if !space && !inField {
				fields++
			}
			inField = !space
		}
		if count >= 0 && count < fields-1 {
			fields = count + 1
		}
		return m.product(uint64(fields), 2*valueBytes)
	}
	if s, ok := starlark.AsString(sep); ok && s != "" {
		n := strings.Count(text, s)
		if name == "split" && count >= 0 {
			n = min(n, count)
		}
		return m.product(uint64(n)+1, 2*valueBytes)
	}
	return nil
}
