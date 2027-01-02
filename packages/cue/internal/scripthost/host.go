package scripthost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

type host struct {
	changeRun     *project.ChangeRun
	view          *project.Inspection
	id            project.Identity
	limits        Limits
	reports       []capturedResult
	pages         project.ResultPages
	captured      int64
	start         time.Time
	usedFiles     map[string][]byte
	usedFileBytes int64
	namedAudio    map[string]*script.Object
	audioWork     project.AudioWork
	decodedAudio  int64
	returnedAudio int64
	audioStats    bool
	versions      project.ProgramVersions
	playbackStore project.PlaybackStore
	captureAudio  func(string, []byte)
	audioEntries  []project.PlaybackEntry
	preparedAudio []project.PreparedPlayback
	rateAvailable func(provider, model string) bool
}

func newHost(view *project.Inspection, storage *project.Project, now time.Time, limits Limits) *host {
	h := &host{
		view: view, limits: limits, usedFiles: make(map[string][]byte), namedAudio: make(map[string]*script.Object),
		pages: project.ResultPages{Created: now}, start: time.Now(),
	}
	if view != nil {
		h.id = view.Identity
		h.changeRun = project.NewChangeRun(view, storage, now)
	}
	return h
}

func readInspection(p *project.Project, read func(*project.Inspection) error) error {
	if p == nil {
		return read(nil)
	}
	return p.ReadInspection(read)
}

func Eval(ctx context.Context, p *project.Project, input Input, now func() time.Time, limits Limits) (json.RawMessage, error) {
	var output json.RawMessage
	var pages project.ResultPages
	err := readInspection(p, func(view *project.Inspection) error {
		h := newHost(view, p, now(), limits)
		h.audioStats = input.AudioStats
		request, err := h.request(ctx, input, true)
		if err != nil {
			return executionError("eval", err)
		}
		value, err := script.Eval(ctx, request)
		if err != nil {
			return h.scopeError(err)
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
	if p != nil {
		if err := p.SaveResultPages(ctx, pages); err != nil {
			return nil, err
		}
	}
	return output, nil
}

func Run(ctx context.Context, p *project.Project, input Input, now func() time.Time, limits Limits) (json.RawMessage, error) {
	startedAt := now()
	getenv := input.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	playback := project.NewPlaybackStore(getenv, startedAt)
	var prepared project.PreparedChanges
	var active *project.ChangeRun
	defer func() {
		if active != nil {
			active.RemoveAudioStages()
		}
	}()
	var inputs project.SavedRunInputs
	var output json.RawMessage
	var envelope map[string]any
	var restorationPaths []string
	var pages project.ResultPages
	err := readInspection(p, func(view *project.Inspection) error {
		h := newHost(view, p, startedAt, limits)
		h.playbackStore = playback
		h.captureAudio = input.CaptureAudio
		h.rateAvailable = input.RateAvailable
		active = h.changeRun
		h.audioStats = input.AudioStats
		request, err := h.request(ctx, input, false)
		if err != nil {
			return executionError("run", err)
		}
		if err := script.Run(ctx, request); err != nil {
			return h.scopeError(err)
		}
		if h.changeRun != nil {
			prepared, err = h.changeRun.Prepare()
			if err != nil {
				return executionError("run", err)
			}
			inputs = project.SavedRunInputs{Files: h.usedFiles, Versions: h.versions}
		}
		prepared.AddPlayback(h.preparedAudio)
		restorationPaths = prepared.RestorationPaths()
		envelope, err = h.finishRun(ctx, prepared.Previews(), restorationPaths)
		if err == nil {
			output, err = h.encodeEnvelope(envelope, h.check(ctx))
		}
		if err != nil {
			return executionError("run", err)
		}
		pages = h.pages
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := prepared.Save(ctx, pages, inputs, playback); err != nil {
		return nil, err
	}
	// A concurrent run can repair a path after preview and before Save.
	if !slices.Equal(restorationPaths, prepared.Restored) {
		if len(prepared.Restored) == 0 {
			delete(envelope, "restored")
		} else {
			envelope["restored"] = prepared.Restored
		}
		return encodeValue(envelope, limits.ResultBytes-1, func() error { return nil })
	}
	return output, nil
}

func (h *host) finishRun(ctx context.Context, previews []project.ChangePreview, restored []string) (map[string]any, error) {
	check := h.check(ctx)
	reports := make([]json.RawMessage, len(h.reports))
	audio := h.audioEntries
	if audio == nil {
		audio = []project.PlaybackEntry{}
	}
	envelope := map[string]any{
		"project": h.id.Project, "revision": h.id.Revision, "reports": noRows,
		"audio": audio, "changes": previews,
	}
	if len(restored) != 0 {
		envelope["restored"] = restored
	}
	if h.audioStats {
		envelope["audio_work"] = h.audioWork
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
	return envelope, nil
}

func (h *host) evalEnvelope() map[string]any {
	// The empty raw value is a size placeholder and is replaced before writing.
	envelope := map[string]any{"project": h.id.Project, "revision": h.id.Revision, "value": json.RawMessage(nil)}
	if h.audioStats {
		envelope["audio_work"] = h.audioWork
	}
	return envelope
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

// The language's normal name resolution distinguishes project from a local
// variable of the same name, including references that do not select a member.
func (h *host) scopeError(err error) error {
	var failure *script.Error
	if h.view == nil && errors.As(err, &failure) && failure.Operation == "project" &&
		strings.HasPrefix(failure.Message, "undefined: project") {
		return &script.Error{Source: failure.Source, Line: failure.Line, Operation: "project", Message: ErrNoProject.Error(), Cause: ErrNoProject}
	}
	return err
}

func executionError(operation string, err error) error {
	var located *script.Error
	if errors.As(err, &located) {
		return err
	}
	return &script.Error{Line: 1, Operation: operation, Message: err.Error(), Cause: err}
}

func (h *host) reserveCaptured(bytes int64) error {
	if bytes > h.limits.MemoryBytes-h.captured {
		return script.MemoryLimit
	}
	h.captured += bytes
	return nil
}

func (h *host) request(ctx context.Context, input Input, expression bool) (script.Request, error) {
	request := script.Request{
		Source: input.Source, Limits: h.limits.engine(),
		Values: map[string]any{
			"files": h.fileValues(input), "audio": &script.Object{Type: "audio", Key: "audio"},
			"review": &script.Object{Type: "review", Key: "review"},
		},
		Operations: h.operations(), Types: h.types(),
	}
	// Native effects and access to project state remain disabled while any
	// library initializes, including calls through a transitive library.
	for _, kind := range []string{"project", "brief", "glossary", "change", "recipe", "source", "file", "production"} {
		for name, op := range request.Types[kind].Members {
			request.Types[kind].Members[name] = afterLibraryInit(kind+"."+name, op)
		}
	}
	for _, name := range []string{"page", "report", "listen"} {
		request.Operations[name] = afterLibraryInit(name, request.Operations[name])
	}
	if h.view != nil {
		request.Values["project"] = h.projectObject(false)
		request.Values["production"] = &script.Object{Type: "production", Key: "production"}
	}
	var inputBytes int64
	for name, file := range input.Files {
		inputBytes += int64(len(file.Path) + len(name) + 128)
	}
	request.Limits.MemoryBytes -= inputBytes
	if request.Limits.MemoryBytes <= 0 {
		return script.Request{}, script.MemoryLimit
	}
	if err := h.configureProgram(ctx, &request, input, expression); err != nil {
		return script.Request{}, err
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

func afterLibraryInit(name string, op script.Operation) script.Operation {
	invoke := op.Invoke
	op.Invoke = func(call *script.Call) (any, error) {
		if call.LoadingLibrary {
			return nil, fmt.Errorf("%s is unavailable during library initialization", name)
		}
		return invoke(call)
	}
	return op
}

func (h *host) operations() map[string]script.Operation {
	return map[string]script.Operation{
		"frames": framesOperation(),
		"listen": h.listenOperation(),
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

func (h *host) pauseAudioClock(call *script.Call) func() {
	resume := call.PauseClock()
	started := time.Now()
	return func() {
		h.start = h.start.Add(time.Since(started))
		resume()
	}
}
