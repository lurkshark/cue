package hosted

import (
	"runtime"
	"runtime/metrics"
	"unsafe"

	"go.starlark.net/starlark"
)

// memoryBudget measures heap growth over the host's starting heap. The same
// measurement includes Starlark values, Go-side working state, and audio buffers.
type memoryBudget struct {
	limit    uint64
	baseline uint64
	heap     [1]metrics.Sample
	exceeded bool
}

func newMemoryBudget(limit int) *memoryBudget {
	m := &memoryBudget{
		limit: uint64(limit),
		heap:  [1]metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}},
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
	return max(m.heapBytes(), m.baseline)-m.baseline <= m.limit-bytes
}

// reserve checks an upcoming allocation without accumulating charges for dead
// objects. Collect on pressure before deciding that an invocation is over budget.
func (m *memoryBudget) reserve(bytes uint64) error {
	if m.exceeded || bytes > m.limit {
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

func (m *memoryBudget) fail() error {
	m.exceeded = true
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
			thread.Cancel("too many steps")
		case m.reserve(0) != nil:
			thread.Cancel(MemoryLimit.Error())
		default:
			thread.SetMaxExecutionSteps(min(steps+memoryCheckSteps, limit))
		}
	}
}
