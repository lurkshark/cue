package sandbox

import (
	"runtime"
	"strings"

	"go.starlark.net/starlark"
)

func (m *memoryBudget) guardSlice(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
	switch value := args[0].(type) {
	case *starlark.List, starlark.Tuple, starlark.String, starlark.Bytes:
		return checkedSlice{Sliceable: value.(starlark.Sliceable), memory: m, thread: thread}, nil
	default:
		return value, nil
	}
}

// Starlark evaluates the bounds and normalizes them before calling Slice.
type checkedSlice struct {
	starlark.Sliceable
	memory *memoryBudget
	thread *starlark.Thread
}

func (s checkedSlice) Slice(start, end, step int) starlark.Value {
	if err := trackOperation(s.thread, ""); err != nil {
		s.thread.Cancel(err.Error())
		return starlark.None
	}
	switch s.Sliceable.(type) {
	case starlark.Tuple, starlark.String, starlark.Bytes:
		if step == 1 {
			return s.Sliceable.Slice(start, end, step)
		}
	}

	distance := end - start
	count := distance / step
	if distance%step != 0 {
		count++
	}

	result, err := s.copy(start, step, count)
	if err == nil {
		err = s.memory.reserve(0)
	}
	runtime.KeepAlive(s.Sliceable)
	if err != nil {
		// Sliceable has no error result. Cancel the VM and leave the
		// memory failure set for the execution boundary.
		s.thread.Cancel(err.Error())
		return starlark.None
	}
	return result
}

func (s checkedSlice) copy(start, step, count int) (starlark.Value, error) {
	switch value := s.Sliceable.(type) {
	case starlark.String:
		if err := s.memory.reserve(uint64(count)); err != nil {
			return nil, err
		}
		return starlark.String(copySliceText(string(value), start, step, count)), nil
	case starlark.Bytes:
		if err := s.memory.reserve(uint64(count)); err != nil {
			return nil, err
		}
		return starlark.Bytes(copySliceText(string(value), start, step, count)), nil
	default:
		if err := s.memory.product(uint64(count), valueBytes); err != nil {
			return nil, err
		}
		if step == 1 {
			return value.Slice(start, start+count, step), nil
		}
		items := make(starlark.Tuple, count)
		for i := range items {
			items[i] = s.Index(start)
			start += step
		}
		if _, ok := s.Sliceable.(*starlark.List); ok {
			return starlark.NewList(items), nil
		}
		return items, nil
	}
}

func copySliceText(text string, start, step, count int) string {
	var result strings.Builder
	result.Grow(count)
	for range count {
		result.WriteByte(text[start])
		start += step
	}
	return result.String()
}
