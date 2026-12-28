package hosted

import (
	"errors"
	"runtime"
	"sync"
	"time"

	"go.starlark.net/resolve"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type Error struct {
	Operation string
	Line      int
	Subject   *string
	Err       error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

type execution struct {
	view              *project.Inspection
	header            *project.RecipeHeader
	caller            Capabilities
	moduleDepth       int
	editorial         EditorialContext
	working           *project.WorkingCopy
	reports           []Report
	quotes            []project.RecordingQuote
	remaining         int
	deadline          time.Time
	memory            *memoryBudget
	audio             audioExecution
	directApply       bool
	candidateCount    int
	candidateMu       sync.Mutex
	programCandidates []*project.Candidate
	programCache      project.ProgramCacheOptions
	programAudition   bool
	nominations       []*candidateState
	placementRenders  map[string]placementRender
}

func Eval(view *project.Inspection, expression string, caller Capabilities, limits Limits, deadline time.Time, editorial EditorialContext) (Report, error) {
	e := &execution{view: view, caller: caller, editorial: editorial, remaining: SnapshotBytes, deadline: deadline, memory: newMemoryBudget(limits.MemoryBytes), audio: audioExecution{budget: limits}}
	return awaitScript(e, "eval", limits, func(thread *starlark.Thread) (Report, error) {
		return e.eval(thread, expression, limits)
	})
}

func (e *execution) eval(thread *starlark.Thread, expression string, limits Limits) (Report, error) {
	globals := e.globals()
	globals["print"] = starlark.NewBuiltin("print", rejectOutput)
	globals["getattr"] = starlark.NewBuiltin("getattr", evalGetattr)
	expr, err := syntax.ParseExpr("<expr>", expression, 0)
	if err == nil {
		err = checkEvalExpression(expr)
	}
	if err == nil {
		var value starlark.Value
		instrumentScript(expr)
		value, err = starlark.EvalExprOptions(&syntax.FileOptions{}, thread, expr, globals)
		if err == nil {
			err = e.memory.reserve(0)
		}
		if err == nil {
			var result Report
			result, err = e.capture(value, starlark.None)
			if err == nil {
				err = e.memory.reserve(0)
			}
			if err == nil && e.checkTime() == nil {
				return result, nil
			}
		}
	}
	return Report{}, e.executionError("eval", err, thread, limits)
}

type RunOutput struct {
	Reports           []Report
	Auditions         []Audition
	Nominations       []Nomination
	Quotes            []project.RecordingQuote
	Program           ProgramUsage
	programCandidates []*project.Candidate
}

type ProgramUsage struct {
	Cache                  *project.ProgramCacheStats `json:"cache,omitempty"`
	PeakRetainedAudioBytes int64                      `json:"peak_retained_audio_bytes,omitempty"`
}

func (o RunOutput) Close() {
	for _, candidate := range o.programCandidates {
		candidate.Close()
	}
}

func Run(view *project.Inspection, working *project.WorkingCopy, script *Script, header *project.RecipeHeader, arguments map[string]any, caller Capabilities, directApply bool, limits Limits, deadline time.Time, editorial EditorialContext, cache project.ProgramCacheOptions) (RunOutput, error) {
	e := &execution{view: view, header: header, caller: caller, editorial: editorial, working: working, remaining: SnapshotBytes, deadline: deadline, memory: script.memory, audio: audioExecution{budget: limits}, directApply: directApply, programCache: cache}
	return awaitScript(e, "run", limits, func(thread *starlark.Thread) (RunOutput, error) {
		return e.run(thread, script, arguments, limits)
	})
}

func (e *execution) run(thread *starlark.Thread, script *Script, arguments map[string]any, limits Limits) (_ RunOutput, err error) {
	if err := e.memory.reserve(0); err != nil {
		return RunOutput{}, err
	}
	e.working.SetImpactCompileOptions(project.CompileOptions{Check: e.checkTime, DebitFrames: e.debitDecodedFrames})
	defer func() {
		if err != nil {
			e.closeProgramCandidates()
		}
	}()
	globals := e.globals()
	globals[reportSymbol.Name] = starlark.NewBuiltin(reportSymbol.Name, e.report)
	globals[listenSymbol.Name] = starlark.NewBuiltin(listenSymbol.Name, e.listen)
	globals["args"] = recipeArgs(arguments)
	globals["print"] = starlark.Universe["print"]
	thread.Load = e.loadLibraries(script, globals)
	values, err := script.program.Init(thread, globals)
	if err == nil {
		err = e.memory.reserve(0)
	}
	runtime.KeepAlive(values)
	if err != nil || e.checkTime() != nil {
		return RunOutput{}, e.executionError("run", err, thread, limits)
	}
	if e.directApply {
		if err := e.stagePlacementMixes(); err != nil {
			return RunOutput{}, err
		}
		if err := e.working.StageProgramRepair(e.loadAudio, e.debitScratch, e.checkTime); err != nil {
			return RunOutput{}, err
		}
	}
	output := RunOutput{Reports: e.reports, Auditions: e.audio.auditions, Quotes: e.quotes, programCandidates: e.programCandidates}
	for _, c := range e.programCandidates {
		if output.Program.Cache == nil {
			output.Program.Cache = new(project.ProgramCacheStats)
		}
		output.Program.Cache.Add(*c.Cache())
	}
	if e.programAudition {
		output.Program.PeakRetainedAudioBytes = e.audio.peak
	}
	for _, c := range e.nominations {
		if len(c.Windows) == 0 {
			label := c.Candidate.Label()
			return RunOutput{}, &Error{Operation: "Candidate.propose", Line: c.nominationLine, Subject: &label,
				Err: errors.New("a nominated candidate needs evidence from candidate.listen")}
		}
		output.Nominations = append(output.Nominations, c.Nomination)
	}
	if err := e.memory.reserve(0); err != nil {
		return RunOutput{}, err
	}
	return output, nil
}

func (e *execution) executionError(mode string, err error, thread *starlark.Thread, limits Limits) *Error {
	cause := err
	if e.memory.exceeded {
		cause = MemoryLimit
	} else if e.checkTime() != nil {
		cause = TimeLimit
		var evaluation *starlark.EvalError
		if !errors.As(err, &evaluation) {
			return thread.Local(deadlineCheckpoint).(*scriptWatch).failure()
		}
	} else if thread.ExecutionSteps() >= uint64(limits.Steps) {
		cause = LimitError("steps")
	}
	if err == nil {
		err = cause
	}
	failure := locate(mode, err)
	failure.Err = cause
	return failure
}

func (e *execution) globals() starlark.StringDict {
	globals := starlark.StringDict{
		"project":    &object{host: e, family: "project", id: e.view.Project, revision: e.view.Revision},
		"audio":      &object{host: e, family: "audio"},
		"review":     &object{host: e, family: "review"},
		"production": &object{host: e, family: "production"},
	}
	e.memory.install(globals)
	return globals
}

func scriptThread(limits Limits, watch *scriptWatch, memory *memoryBudget) (*starlark.Thread, func()) {
	thread := &starlark.Thread{
		Print: func(*starlark.Thread, string) {},
		Load: func(_ *starlark.Thread, module string) (starlark.StringDict, error) {
			return nil, &Error{Operation: "load", Subject: &module, Err: errors.New("module loading is unavailable")}
		},
	}
	thread.SetLocal(deadlineCheckpoint, watch)
	memory.watchSteps(thread, uint64(limits.Steps))
	timer := time.AfterFunc(time.Until(watch.deadline), func() { thread.Cancel(TimeLimit.Error()) })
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
		if hostError.Line > 0 {
			result.Line = hostError.Line
		}
		if hostError.Operation != "" {
			result.Operation = hostError.Operation
		}
	}
	return result
}

func (e *execution) capture(value, fields starlark.Value) (Report, error) {
	encoder := reportEncoder{deadline: e.deadline, maxBytes: e.remaining}
	projected := fields != starlark.None
	var err error
	if projected {
		err = encoder.project(value, fields)
	} else {
		err = encoder.value(value, 0)
	}
	if err != nil {
		return Report{}, err
	}
	e.remaining -= encoder.buf.Len() + 1 // Include a separator between captures.
	return Report{JSON: encoder.buf.Bytes(), Projected: projected}, nil
}

func (e *execution) report(_ *starlark.Thread, builtin *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	if err := e.checkModuleEffect(); err != nil {
		return nil, err
	}
	var value starlark.Value
	var fields starlark.Value = starlark.None
	if err := starlark.UnpackArgs(builtin.Name(), args, kwargs, "value", &value, "fields?", &fields); err != nil {
		return nil, err
	}
	result, err := e.capture(value, fields)
	if err != nil {
		return nil, err
	}
	e.reports = append(e.reports, result)
	return starlark.None, nil
}
