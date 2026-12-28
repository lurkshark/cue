package hosted

import (
	"errors"
	"sync"
	"time"

	"go.starlark.net/starlark"
)

const (
	deadlineCheckpoint = "$cue_checkpoint"
	cancellationGrace  = 100 * time.Millisecond
)

type scriptWatch struct {
	deadline time.Time
	mode     string
	mu       sync.Mutex
	position scriptPosition
}

type scriptPosition struct {
	line int
	op   string
}

func (w *scriptWatch) currentPosition() scriptPosition {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.position
}

func (w *scriptWatch) setPosition(position scriptPosition) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.position = position
}

// Record source positions on the interpreter goroutine. Its stack and program
// counter cannot be read by a watchdog while execution is in progress.
func trackOperation(thread *starlark.Thread, operation string) error {
	watch := thread.Local(deadlineCheckpoint).(*scriptWatch)
	if CheckDeadline(watch.deadline) != nil {
		return watch.failure()
	}
	for depth := 0; depth < thread.CallStackDepth(); depth++ {
		if line := thread.CallFrame(depth).Pos.Line; line > 0 {
			watch.setPosition(scriptPosition{line: int(line), op: operation})
			break
		}
	}
	return nil
}

func (w *scriptWatch) failure() *Error {
	position := w.currentPosition()
	operation := position.op
	if operation == "" {
		operation = w.mode
	}
	return &Error{Operation: operation, Line: max(position.line, 1), Err: TimeLimit}
}

type scriptTimeout struct {
	failure *Error
	stopped <-chan struct{}
}

func (e *scriptTimeout) Error() string { return e.failure.Error() }
func (e *scriptTimeout) Unwrap() error { return e.failure }

// CloseWhenIdle keeps the inspection and project alive if the interpreter is
// still unwinding. The catalog's own context expires at the original deadline.
func CloseWhenIdle(err error, release func()) {
	var timeout *scriptTimeout
	if errors.As(err, &timeout) {
		go func() {
			<-timeout.stopped
			release()
		}()
		return
	}
	release()
}

func awaitScript[T any](e *execution, mode string, limits Limits, run func(*starlark.Thread) (T, error)) (T, error) {
	watch := &scriptWatch{deadline: e.deadline, mode: mode}
	thread, stopCancel := scriptThread(limits, watch, e.memory)
	defer stopCancel()
	timer := time.NewTimer(time.Until(e.deadline.Add(cancellationGrace)))
	defer timer.Stop()
	type result struct {
		value T
		err   error
	}
	results := make(chan result)
	abandoned := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		value, err := run(thread)
		if err == nil && e.checkTime() != nil {
			e.closeProgramCandidates()
			var zero T
			value, err = zero, watch.failure()
		}
		select {
		case results <- result{value, err}:
		case <-abandoned:
		}
	}()
	select {
	case result := <-results:
		return result.value, result.err
	case <-timer.C:
		thread.Cancel(TimeLimit.Error())
		close(abandoned)
		e.closeProgramCandidates()
		var zero T
		return zero, &scriptTimeout{failure: watch.failure(), stopped: stopped}
	}
}
