package sandbox

import (
	"context"
	"fmt"
	"runtime"
	"time"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

type execution struct {
	request      Request
	expression   bool
	remaining    int
	thread       *starlark.Thread
	watch        *scriptWatch
	clock        *executionClock
	memory       *memoryBudget
	libraryDepth int
}

func Run(ctx context.Context, request Request) error {
	_, err := execute(ctx, request, false)
	return err
}

func Eval(ctx context.Context, request Request) (any, error) {
	return execute(ctx, request, true)
}

func execute(parent context.Context, request Request, expression bool) (any, error) {
	mode, defaultName := "run", "<script>"
	if expression {
		mode, defaultName = "eval", "<expr>"
	}
	if request.Source.Name == "" {
		request.Source.Name = defaultName
	}
	position := scriptPosition{source: request.Source.Name, line: 1, op: mode}
	if err := context.Cause(parent); err != nil {
		return nil, locate(position, err, request)
	}
	limits := request.Limits.withDefaults()
	if len(request.Source.Text) > limits.SourceBytes {
		return nil, locate(position, SourceLimit, request)
	}
	if limits.MemoryBytes < 0 {
		return nil, locate(position, MemoryLimit, request)
	}
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	clock := newExecutionClock(cancel, limits.Time)
	defer clock.close()
	watch := &scriptWatch{ctx: ctx, position: position}
	thread := &starlark.Thread{Print: func(*starlark.Thread, string) {}}
	thread.SetLocal(deadlineCheckpoint, watch)
	stopCancellation := context.AfterFunc(ctx, func() { thread.Cancel(context.Cause(ctx).Error()) })
	defer stopCancellation()

	type outcome struct {
		value any
		err   error
	}
	result := make(chan outcome, 1)
	go func() {
		var output outcome
		defer func() {
			if failure := recover(); failure != nil {
				output = outcome{err: locate(watch.currentPosition(), fmt.Errorf("script execution failed: %v", failure), request)}
			}
			result <- output
		}()
		memory := newMemoryBudget(limits.MemoryBytes, cancel)
		memory.watchSteps(thread, limits.Steps)
		run := execution{request: request, expression: expression, remaining: limits.SourceBytes, thread: thread, watch: watch, clock: clock, memory: memory}
		value, err := run.run()
		clock.expire()
		if err == nil {
			err = context.Cause(ctx)
		}
		if err != nil {
			failure := locate(watch.currentPosition(), err, request)
			if cause := context.Cause(ctx); cause != nil {
				failure = stopped(failure, cause)
			}
			output.err = failure
			return
		}
		output.value = value
	}()
	select {
	case output := <-result:
		return output.value, output.err
	case <-ctx.Done():
		// Give the interpreter time to unwind so the error includes its exact
		// stack position and any matching error returned by a native callback.
		timer := time.NewTimer(cancellationGrace)
		defer timer.Stop()
		select {
		case output := <-result:
			return output.value, output.err
		case <-timer.C:
			return nil, locate(watch.currentPosition(), context.Cause(ctx), request)
		}
	}
}

func (e *execution) run() (any, error) {
	if err := e.check(); err != nil {
		return nil, err
	}
	globals, err := e.globals()
	if err != nil {
		return nil, err
	}
	source := e.request.Source
	if e.expression {
		if err := e.debitSource(source); err != nil {
			return nil, err
		}
		expr, err := syntax.ParseExpr(source.Name, source.Text, 0)
		if err != nil {
			return nil, err
		}
		if err := e.check(); err != nil {
			return nil, err
		}
		instrumentScript(expr)
		value, err := starlark.EvalExprOptions(&syntax.FileOptions{}, e.thread, expr, globals)
		if err != nil {
			return nil, resolutionDiagnostic(err, expr, globals)
		}
		if err := e.check(); err != nil {
			return nil, err
		}
		return e.toGo(value, 0)
	}
	e.thread.Load = e.loadLibraries(globals)
	values, err := e.initSource(source, globals)
	if err == nil {
		err = e.check()
	}
	runtime.KeepAlive(values)
	return nil, err
}

func (e *execution) check() error {
	if err := context.Cause(e.watch.ctx); err != nil {
		return err
	}
	return e.memory.reserve(0)
}

func (e *execution) call(receiver *Object, arguments map[string]any) *Call {
	return &Call{
		Context:        e.watch.ctx,
		Arguments:      arguments,
		Receiver:       receiver,
		LoadingLibrary: e.libraryDepth > 0,
		pauseClock:     e.clock.pause,
		reserveMemory:  e.memory.reserveCaller,
		check:          e.check,
	}
}
