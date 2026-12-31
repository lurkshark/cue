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
	view      *project.Inspection
	id        project.Identity
	limits    Limits
	reports   []capturedResult
	pages     project.ResultPages
	captured  int64
	start     time.Time
}

func newHost(view *project.Inspection, now time.Time, limits Limits) *host {
	return &host{
		changeRun: project.NewChangeRun(view, now), view: view, id: view.Identity, limits: limits,
		pages: project.ResultPages{Created: now}, start: time.Now(),
	}
}

func Eval(ctx context.Context, p *project.Project, src script.Source, now func() time.Time, limits Limits) (json.RawMessage, error) {
	var output json.RawMessage
	var pages project.ResultPages
	err := p.ReadInspection(func(view *project.Inspection) error {
		h := newHost(view, now(), limits)
		request, err := h.request(ctx, src, true)
		if err != nil {
			return executionError("eval", err)
		}
		value, err := script.Eval(ctx, request)
		if err != nil {
			return err
		}

		if object, ok := value.(*script.Object); ok {
			if page, ok := object.Data.(pageView); ok {
				h.id.Revision = page.Revision
			}
		}
		check := h.check(ctx)
		envelope := h.evalEnvelope()
		budget, err := h.available(envelope, check)
		if err == nil {
			var captured capturedResult
			captured, err = captureResult(value, budget, h.reserveCaptured, check)
			if err == nil {
				var body json.RawMessage
				body, err = captured.render(budget, budget, h, check)
				envelope["value"] = body
			}
		}
		if err == nil {
			output, err = h.encodeEnvelope(envelope, check)
		}
		if err != nil {
			return executionError("eval", err)
		}
		pages = h.pages
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := p.SaveResultPages(ctx, pages); err != nil {
		return nil, err
	}
	return output, nil
}

func Run(ctx context.Context, p *project.Project, src script.Source, now func() time.Time, limits Limits) (json.RawMessage, error) {
	var prepared project.PreparedChanges
	var output json.RawMessage
	var pages project.ResultPages
	err := p.ReadInspection(func(view *project.Inspection) error {
		h := newHost(view, now(), limits)
		request, err := h.request(ctx, src, false)
		if err != nil {
			return executionError("run", err)
		}
		if err := script.Run(ctx, request); err != nil {
			return err
		}
		prepared, err = h.changeRun.Prepare()
		if err != nil {
			return executionError("run", err)
		}
		output, err = h.finishRun(ctx, prepared.Previews())
		if err != nil {
			return executionError("run", err)
		}
		pages = h.pages
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := prepared.Save(ctx, pages); err != nil {
		return nil, err
	}
	return output, nil
}

func (h *host) finishRun(ctx context.Context, previews []project.ChangePreview) (json.RawMessage, error) {
	for i := range previews {
		previews[i].Impact = impactResult(previews[i].Impact)
	}
	check := h.check(ctx)
	reports := make([]json.RawMessage, len(h.reports))
	envelope := map[string]any{
		"project": h.id.Project, "revision": h.id.Revision, "reports": noRows,
		"audio": []any{}, "changes": previews,
	}
	budget, err := h.available(envelope, check)
	if err != nil {
		return nil, err
	}
	// The report array already has its brackets. Reserve item separators.
	budget -= int64(max(0, len(reports)-1))
	continuationLimit, err := h.available(h.evalEnvelope(), check)
	if err != nil {
		return nil, err
	}

	minimum := make([]int64, len(reports))
	var reserved int64
	for i, report := range h.reports {
		minimum[i], err = report.minimumSize(h.limits.ResultBytes, check)
		if err != nil {
			return nil, err
		}
		reserved += minimum[i]
	}
	if reserved > budget {
		return nil, ResultLimit
	}
	for i, report := range h.reports {
		reserved -= minimum[i]
		reports[i], err = report.render(budget-reserved, continuationLimit, h, check)
		if err != nil {
			return nil, err
		}
		budget -= int64(len(reports[i]))
	}
	envelope["reports"] = reports
	return h.encodeEnvelope(envelope, check)
}

func (h *host) evalEnvelope() map[string]any {
	// The empty raw value is a size placeholder and is replaced before writing.
	return map[string]any{"project": h.id.Project, "revision": h.id.Revision, "value": json.RawMessage(nil)}
}

func (h *host) available(envelope map[string]any, check func() error) (int64, error) {
	body, err := h.encodeEnvelope(envelope, check)
	return h.limits.ResultBytes - 1 - int64(len(body)), err
}

func (h *host) encodeEnvelope(envelope map[string]any, check func() error) (json.RawMessage, error) {
	return encodeValue(envelope, h.limits.ResultBytes-1, check) // The command adds a newline.
}

func (h *host) check(ctx context.Context) func() error {
	return func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Since(h.start) >= time.Duration(h.limits.TimeMS)*time.Millisecond {
			return script.TimeLimit
		}
		return nil
	}
}

func executionError(operation string, err error) error {
	return &script.Error{Line: 1, Operation: operation, Message: err.Error(), Cause: err}
}

func (h *host) reserveCaptured(bytes int64) error {
	if bytes > h.limits.MemoryBytes-h.captured {
		return script.MemoryLimit
	}
	h.captured += bytes
	return nil
}

func (h *host) request(ctx context.Context, src script.Source, expression bool) (script.Request, error) {
	request := script.Request{
		Source: src, Limits: h.limits.engine(),
		Values:     map[string]any{"project": h.projectObject(false)},
		Operations: h.operations(), Types: h.types(),
	}
	if err := bindSummarySelectors(&request, expression, h.check(ctx)); err != nil {
		return script.Request{}, err
	}
	request.Limits.Time -= time.Since(h.start)
	if request.Limits.Time <= 0 {
		return script.Request{}, script.TimeLimit
	}
	return request, nil
}

func (h *host) operations() map[string]script.Operation {
	return map[string]script.Operation{
		"report": document(script.Operation{
			Effect: true, Parameters: []script.Parameter{{Name: "value"}, fieldsParameter}, Invoke: h.report,
		}, "report(value, fields=None)", "Return a value or select fields for a table in the preview.", "None",
			"Times in milliseconds and exact positions in frames where present", `report(project, fields=["title"])`),
		"page": document(stringMethod("id", false, h.readPage), "page(id)", "Read the continuation of a paged result from its original revision.",
			"page with items or rows", "Times in milliseconds and exact positions in frames where present",
			requiring(`report(page("PAGE_ID"))`, "Run a paged query and replace PAGE_ID with the next ID. For eval, use page directly."), "PAGE_UNAVAILABLE"),
	}
}

func (h *host) report(call *script.Call) (any, error) {
	reserve := func(bytes int64) error {
		if _, err := call.ReserveMemory(bytes); err != nil {
			return err
		}
		return h.reserveCaptured(bytes)
	}
	value := call.Arguments["value"]
	if fields := call.Arguments["fields"]; fields != nil {
		var err error
		value, err = projectFields(value, fields, call.ReserveMemory, call.Check)
		if err != nil {
			return nil, err
		}
	}
	report, err := captureResult(value, h.limits.ResultBytes-1, reserve, call.Check)
	if err != nil {
		return nil, err
	}
	h.reports = append(h.reports, report)
	return nil, nil
}
