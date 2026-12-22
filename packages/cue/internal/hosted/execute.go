package hosted

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	starlarkjson "go.starlark.net/lib/json"
	"go.starlark.net/resolve"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const MaxSourceBytes = 1 << 20

type Error struct {
	Operation string
	Line      int
	Subject   *string
	Err       error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

type execution struct {
	view    *project.Inspection
	reports []json.RawMessage
}

func Eval(view *project.Inspection, expression string) (json.RawMessage, error) {
	e := &execution{view: view}
	thread, done := scriptThread()
	defer done()
	value, err := starlark.EvalOptions(&syntax.FileOptions{}, thread, "<expr>", expression, e.globals())
	if err == nil {
		var result json.RawMessage
		result, err = encode(thread, value)
		if err == nil {
			return result, nil
		}
	}
	return nil, locate("eval", err)
}

func Run(view *project.Inspection, filename string, source []byte) ([]json.RawMessage, error) {
	e := &execution{view: view, reports: []json.RawMessage{}}
	thread, done := scriptThread()
	defer done()
	globals := e.globals()
	globals[reportSymbol.Name] = starlark.NewBuiltin(reportSymbol.Name, e.report)
	options := &syntax.FileOptions{TopLevelControl: true, GlobalReassign: true}
	if _, err := starlark.ExecFileOptions(options, thread, filename, source, globals); err != nil {
		return nil, locate("run", err)
	}
	return e.reports, nil
}

func (e *execution) globals() starlark.StringDict {
	return starlark.StringDict{
		"project": &object{host: e, family: "project", id: e.view.Project, revision: e.view.Revision},
	}
}

func scriptThread() (*starlark.Thread, func()) {
	thread := &starlark.Thread{
		Print: func(*starlark.Thread, string) {},
		Load: func(_ *starlark.Thread, module string) (starlark.StringDict, error) {
			return nil, &Error{Operation: "load", Subject: &module, Err: errors.New("module loading is unavailable")}
		},
	}
	thread.SetMaxExecutionSteps(1_000_000)
	timer := time.AfterFunc(5*time.Second, func() { thread.Cancel("execution time limit exceeded") })
	return thread, func() { timer.Stop() }
}

func locate(operation string, err error) *Error {
	result := &Error{Operation: operation, Line: 1, Err: err}
	var evaluation *starlark.EvalError
	var parse syntax.Error
	var resolution resolve.ErrorList
	switch {
	case errors.As(err, &evaluation):
		for depth := 0; depth < len(evaluation.CallStack); depth++ {
			frame := evaluation.CallStack.At(depth)
			if frame.Pos.Line > 0 {
				result.Line = int(frame.Pos.Line)
				break
			}
			if depth == 0 {
				result.Operation = frame.Name
			}
		}
	case errors.As(err, &parse):
		result.Operation, result.Line = "parse", int(parse.Pos.Line)
	case errors.As(err, &resolution) && len(resolution) > 0:
		result.Operation, result.Line = "resolve", int(resolution[0].Pos.Line)
	}
	var hostError *Error
	if errors.As(err, &hostError) {
		result.Subject = hostError.Subject
		if hostError.Operation != "" {
			result.Operation = hostError.Operation
		}
	}
	return result
}

func encode(thread *starlark.Thread, value starlark.Value) (json.RawMessage, error) {
	encoder := starlarkjson.Module.Members["encode"].(*starlark.Builtin)
	encoded, err := encoder.CallInternal(thread, starlark.Tuple{value}, nil)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(string(encoded.(starlark.String))), nil
}

func (e *execution) report(thread *starlark.Thread, builtin *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var value starlark.Value
	var fields starlark.Value = starlark.None
	if err := starlark.UnpackArgs(builtin.Name(), args, kwargs, "value", &value, "fields?", &fields); err != nil {
		return nil, err
	}
	if fields != starlark.None {
		var err error
		value, err = projectFields(value, fields)
		if err != nil {
			return nil, err
		}
	}
	result, err := encode(thread, value)
	if err != nil {
		return nil, err
	}
	// Encode at the call so subsequent mutations of script-local values do
	// not change already reported results.
	e.reports = append(e.reports, result)
	return starlark.None, nil
}

func projectFields(value, fields starlark.Value) (starlark.Value, error) {
	var columns starlark.Indexable
	switch fields := fields.(type) {
	case *starlark.List:
		columns = fields
	case starlark.Tuple:
		columns = fields
	default:
		return nil, errors.New("report fields must be a list or tuple of strings")
	}
	names := make(starlark.Tuple, columns.Len())
	for i := range names {
		name, ok := columns.Index(i).(starlark.String)
		if !ok || name == "" {
			return nil, errors.New("report fields must be nonempty strings")
		}
		names[i] = name
	}

	records, ok := value.(starlark.Iterable)
	if !ok {
		return nil, errors.New("report with fields requires a collection of objects or dictionaries")
	}
	iter := records.Iterate()
	defer iter.Done()
	rows := starlark.NewList(nil)
	var record starlark.Value
	for iter.Next(&record) {
		row := make(starlark.Tuple, len(names))
		for i, name := range names {
			item, err := reportField(record, name.(starlark.String))
			if err != nil {
				return nil, err
			}
			row[i] = item
		}
		if err := rows.Append(row); err != nil {
			return nil, err
		}
	}
	table := starlark.NewDict(2)
	if err := table.SetKey(starlark.String("fields"), names); err != nil {
		return nil, err
	}
	if err := table.SetKey(starlark.String("rows"), rows); err != nil {
		return nil, err
	}
	return table, nil
}

func reportField(record starlark.Value, name starlark.String) (starlark.Value, error) {
	var item starlark.Value
	var err error
	switch record := record.(type) {
	case starlark.Mapping:
		item, _, err = record.Get(name)
	case starlark.HasAttrs:
		item, err = record.Attr(string(name))
	}
	if err == nil && item == nil {
		err = fmt.Errorf("report: %s has no field %s", record.Type(), name)
	}
	return item, err
}
