package scripthost

import (
	"context"
	"encoding/json"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

type host struct {
	changeRun *project.ChangeRun
	id        project.Identity
	reports   []json.RawMessage
	result    int64
}

func Eval(ctx context.Context, p *project.Project, src script.Source, now func() time.Time, limits Limits) (json.RawMessage, error) {
	var output json.RawMessage
	err := p.ReadInspection(func(view *project.Inspection) error {
		h := host{changeRun: project.NewChangeRun(view, now()), id: view.Identity}
		value, err := script.Eval(ctx, h.request(src, limits))
		if err != nil {
			return err
		}
		output, err = encodeValue(map[string]any{
			"project": view.Project, "revision": view.Revision, "value": value,
		}, limits.ResultBytes-1, ctx.Err) // Reserve the command's terminating newline.
		if err != nil {
			return &script.Error{Line: 1, Operation: "eval", Message: err.Error(), Cause: err}
		}
		return nil
	})
	return output, err
}

func Run(ctx context.Context, p *project.Project, src script.Source, now func() time.Time, limits Limits) (json.RawMessage, error) {
	var prepared project.PreparedChanges
	var output json.RawMessage
	err := p.ReadInspection(func(view *project.Inspection) error {
		h := host{changeRun: project.NewChangeRun(view, now()), id: view.Identity,
			reports: []json.RawMessage{}, result: limits.ResultBytes}
		if err := script.Run(ctx, h.request(src, limits)); err != nil {
			return err
		}
		var err error
		prepared, err = h.changeRun.Prepare()
		if err != nil {
			return &script.Error{Line: 1, Operation: "run", Message: err.Error(), Cause: err}
		}
		output, err = encodeValue(map[string]any{
			"project": view.Project, "revision": view.Revision, "reports": h.reports,
			"audio": []any{}, "changes": prepared.Previews(),
		}, limits.ResultBytes-1, ctx.Err)
		if err != nil {
			return &script.Error{Line: 1, Operation: "run", Message: err.Error(), Cause: err}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := prepared.Save(ctx); err != nil {
		return nil, err
	}
	return output, nil
}

func (h *host) request(src script.Source, limits Limits) script.Request {
	return script.Request{
		Source: src, Limits: limits.engine(),
		Values: map[string]any{"project": h.projectObject(false)},
		Operations: map[string]script.Operation{
			"report": {Effect: true, Parameters: []script.Parameter{{Name: "value"}}, Invoke: h.report},
		},
		Types: h.types(),
	}
}

func (h *host) report(call *script.Call) (any, error) {
	body, err := encodeValue(call.Arguments["value"], h.result-1, call.Check)
	if err != nil {
		return nil, err
	}
	if _, err := call.ReserveMemory(2*int64(len(body)) + 48); err != nil {
		return nil, err
	}
	h.result -= int64(len(body)) + 1
	h.reports = append(h.reports, body)
	return nil, nil
}
