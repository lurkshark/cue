package sandbox

import (
	"context"
	"fmt"
	"runtime"
	"runtime/metrics"
	"sync"
	"unsafe"

	"go.starlark.net/starlark"
)

// The heap checkpoint catches live allocations made inside the interpreter.
// Preflights supplement it at operations that can allocate large values in
// one step, and caller reservations add bytes outside the interpreter's heap.
type memoryBudget struct {
	limit    uint64
	baseline uint64
	cancel   context.CancelCauseFunc
	mu       sync.Mutex
	reserved uint64
	heap     [1]metrics.Sample
}

func newMemoryBudget(limit int64, cancel context.CancelCauseFunc) *memoryBudget {
	m := &memoryBudget{
		limit:  uint64(limit),
		cancel: cancel,
		heap:   [1]metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}},
	}
	runtime.GC()
	m.baseline = m.heapBytes()
	return m
}

func (m *memoryBudget) heapBytes() uint64 {
	metrics.Read(m.heap[:])
	return m.heap[0].Value.Uint64()
}

func (m *memoryBudget) fits(bytes uint64) bool {
	return max(m.heapBytes(), m.baseline)-m.baseline <= m.limit-m.reserved-bytes
}

// Check the upcoming allocation against retained memory rather than counting
// every allocation over the whole run. Collect before refusing on pressure.
func (m *memoryBudget) reserve(bytes uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reserveLocked(bytes)
}

func (m *memoryBudget) reserveLocked(bytes uint64) error {
	if bytes > m.limit-m.reserved {
		return m.fail()
	}
	if !m.fits(bytes) {
		runtime.GC()
		if !m.fits(bytes) {
			return m.fail()
		}
	}
	return nil
}

func (m *memoryBudget) reserveCaller(bytes int64) (func(), error) {
	if bytes < 0 {
		return nil, fmt.Errorf("memory reservation must be nonnegative")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.reserveLocked(uint64(bytes)); err != nil {
		return nil, err
	}
	m.reserved += uint64(bytes)
	return sync.OnceFunc(func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.reserved -= uint64(bytes)
	}), nil
}

func (m *memoryBudget) fail() error {
	m.cancel(MemoryLimit)
	return MemoryLimit
}

func (m *memoryBudget) product(count, unit uint64) error {
	if unit != 0 && count > m.limit/unit {
		return m.fail()
	}
	return m.reserve(count * unit)
}

const memoryCheckSteps = 4096
const valueBytes = uint64(unsafe.Sizeof(*new(starlark.Value)))

func (m *memoryBudget) watchSteps(thread *starlark.Thread, limit uint64) {
	thread.SetMaxExecutionSteps(min(memoryCheckSteps, limit))
	thread.OnMaxSteps = func(thread *starlark.Thread) {
		steps := thread.ExecutionSteps()
		switch {
		case steps >= limit:
			m.cancel(StepLimit)
			thread.Cancel(StepLimit.Error())
		case m.reserve(0) != nil:
			thread.Cancel(MemoryLimit.Error())
		default:
			thread.SetMaxExecutionSteps(steps + min(memoryCheckSteps, limit-steps))
		}
	}
}
