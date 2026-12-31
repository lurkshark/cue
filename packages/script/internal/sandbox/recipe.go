package sandbox

import (
	"fmt"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

func (e *execution) debitSource(source Source) error {
	if len(source.Text) > e.remaining {
		return SourceLimit
	}
	e.remaining -= len(source.Text)
	return nil
}

func (e *execution) initSource(source Source, globals starlark.StringDict) (starlark.StringDict, error) {
	mode := "run"
	if e.libraryDepth > 0 {
		mode = "load"
	}
	position := scriptPosition{source: source.Name, line: 1, op: mode}
	e.watch.setPosition(position)
	fail := func(err error) (starlark.StringDict, error) {
		return nil, locate(position, err, e.request)
	}
	if err := e.debitSource(source); err != nil {
		return fail(err)
	}
	if err := e.check(); err != nil {
		return fail(err)
	}
	options := &syntax.FileOptions{TopLevelControl: true, GlobalReassign: true}
	file, err := options.Parse(source.Name, source.Text, 0)
	if err != nil {
		return fail(err)
	}
	instrumentScript(file)
	program, err := starlark.FileProgram(file, globals.Has)
	if err != nil {
		return fail(resolutionDiagnostic(err, file, globals))
	}
	if err := e.check(); err != nil {
		return fail(err)
	}
	values, err := program.Init(e.thread, globals)
	if err != nil {
		return fail(err)
	}
	return values, nil
}

func (e *execution) loadLibraries(globals starlark.StringDict) func(*starlark.Thread, string) (starlark.StringDict, error) {
	cache := make(map[string]starlark.StringDict)
	active := make(map[string]bool)
	return func(thread *starlark.Thread, module string) (starlark.StringDict, error) {
		if err := trackOperation(thread, "load"); err != nil {
			return nil, err
		}
		position := e.watch.currentPosition()
		defer e.watch.setPosition(position)
		fail := func(err error) (starlark.StringDict, error) {
			return nil, &Error{Source: position.source, Line: position.line, Operation: "load", Message: err.Error(), Cause: err}
		}
		if values, ok := cache[module]; ok {
			return values, nil
		}
		if e.request.Load == nil {
			return fail(fmt.Errorf("library %q was not supplied", module))
		}
		if active[module] {
			return fail(fmt.Errorf("cyclic library import %q", module))
		}
		active[module] = true
		defer delete(active, module)
		e.libraryDepth++
		defer func() { e.libraryDepth-- }()
		source, err := e.request.Load(e.call(nil, nil), module)
		if err != nil {
			return fail(err)
		}
		if source.Name == "" {
			source.Name = module
		}
		if source.Name == "" {
			source.Name = "<library>"
		}
		values, err := e.initSource(source, globals)
		if err != nil {
			return nil, err
		}
		values.Freeze()
		cache[module] = values
		return values, e.check()
	}
}
