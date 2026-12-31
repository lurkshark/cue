package sandbox

import (
	"context"
	"sync"
	"time"

	"go.starlark.net/starlark"
)

const (
	deadlineCheckpoint = "$cue_checkpoint"
	cancellationGrace  = 100 * time.Millisecond
)

type executionClock struct {
	mu        sync.Mutex
	cancel    context.CancelCauseFunc
	timer     *time.Timer
	remaining time.Duration
	started   time.Time
	paused    int
	closed    bool
}

func newExecutionClock(cancel context.CancelCauseFunc, limit time.Duration) *executionClock {
	clock := &executionClock{cancel: cancel, remaining: limit, started: time.Now()}
	clock.mu.Lock()
	clock.timer = time.AfterFunc(limit, clock.expire)
	clock.mu.Unlock()
	return clock
}

func (clock *executionClock) expire() {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	if clock.closed || clock.paused != 0 {
		return
	}
	remaining := clock.remaining - time.Since(clock.started)
	if remaining <= 0 {
		clock.cancel(TimeLimit)
	} else {
		clock.timer.Reset(remaining)
	}
}

func (clock *executionClock) pause() func() {
	clock.mu.Lock()
	if clock.closed {
		clock.mu.Unlock()
		return func() {}
	}
	if clock.paused == 0 {
		clock.remaining -= time.Since(clock.started)
		clock.timer.Stop()
		if clock.remaining <= 0 {
			clock.cancel(TimeLimit)
		}
	}
	clock.paused++
	clock.mu.Unlock()
	return sync.OnceFunc(func() {
		clock.mu.Lock()
		defer clock.mu.Unlock()
		clock.paused--
		if clock.paused == 0 && !clock.closed {
			clock.started = time.Now()
			clock.timer.Reset(clock.remaining)
		}
	})
}

func (clock *executionClock) close() {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	clock.closed = true
	clock.timer.Stop()
}

type scriptPosition struct {
	source string
	line   int
	op     string
}

type scriptWatch struct {
	ctx      context.Context
	mu       sync.Mutex
	position scriptPosition
}

func (watch *scriptWatch) currentPosition() scriptPosition {
	watch.mu.Lock()
	defer watch.mu.Unlock()
	return watch.position
}

func (watch *scriptWatch) setPosition(position scriptPosition) {
	watch.mu.Lock()
	defer watch.mu.Unlock()
	watch.position = position
}

// Read the interpreter's stack on its executing goroutine. The watchdog can
// use the last recorded position without touching a live interpreter frame.
func trackOperation(thread *starlark.Thread, operation string) error {
	watch := thread.Local(deadlineCheckpoint).(*scriptWatch)
	for depth := 0; depth < thread.CallStackDepth(); depth++ {
		frame := thread.CallFrame(depth)
		if frame.Pos.Line > 0 {
			if operation == "" {
				operation = frame.Name
			}
			watch.setPosition(scriptPosition{source: frame.Pos.Filename(), line: int(frame.Pos.Line), op: operation})
			break
		}
	}
	return context.Cause(watch.ctx)
}
