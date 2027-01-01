package sandbox

import (
	"context"
	"fmt"
	"time"
)

// Source is script text and the name used in diagnostics.
type Source struct {
	Name string
	Text string
}

// Request describes one isolated execution. Script values are nil, bool,
// signed or unsigned Go integers, *big.Int, float64, string, []byte, []any,
// Tuple, map[string]any, Dict, and *Object. Callback inputs and Eval results
// use int64 or *big.Int for integers and the documented collection types.
type Request struct {
	Source     Source
	Values     map[string]any
	Operations map[string]Operation
	Types      map[string]ObjectType
	Limits     Limits

	// Load supplies a library by its exact requested name. A nil loader denies
	// all loads. The Source name, when present, identifies library diagnostics.
	Load func(call *Call, name string) (Source, error)
}

// Limits specifies per-invocation resources. A zero field uses its default.
type Limits struct {
	SourceBytes int
	Steps       uint64
	Time        time.Duration
	MemoryBytes int64
}

// Limit identifies an exhausted resource.
type Limit string

const (
	SourceLimit Limit = "source_bytes"
	StepLimit   Limit = "steps"
	TimeLimit   Limit = "time"
	MemoryLimit Limit = "memory_bytes"
)

func (l Limit) Error() string { return fmt.Sprintf("%s limit exceeded", string(l)) }

// Error locates a failure. Argument is set for invalid arguments. Suggestions
// contains nearby declared names when the failure is for an unknown name.
type Error struct {
	Source      string
	Line        int
	Operation   string
	Message     string
	Argument    string
	Suggestions []string
	Limit       Limit
	Cause       error
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s:%d: %s: %s", e.Source, e.Line, e.Operation, e.Message)
}

func (e *Error) Unwrap() error { return e.Cause }

// Operation declares a callback. On an object, Property exposes a no-argument
// operation through attribute access. Effect also applies to properties.
type Operation struct {
	Signature   string
	Description string
	Returns     string
	Units       string
	ErrorCodes  []string
	Example     string
	Effect      bool
	Property    bool
	Parameters  []Parameter
	Invoke      func(*Call) (any, error)
}

// OperationInfo describes a declared global operation, property, or method.
type OperationInfo struct {
	Name        string
	Signature   string
	Description string
	Returns     string
	Units       string
	ErrorCodes  []string
	Example     string
	Effect      bool
	Property    bool
	Parameters  []Parameter
}

// Parameter binds positional arguments in declaration order and matches
// keyword arguments by name. Types are Starlark type names or declared object
// type names. An empty Types accepts any value. An omitted optional argument
// is absent from Call.Arguments.
type Parameter struct {
	Name     string
	Types    []string
	Optional bool
}

// Object keeps Data in Go. Only its declared members are exposed to the
// script. Two objects of the same Type with the same nonempty Key have the
// same identity. Objects without a key use pointer identity and are unhashable.
type Object struct {
	Type string
	Key  string
	Data any
}

// ObjectType lists the properties and methods shared by objects of one type.
type ObjectType struct {
	Members map[string]Operation
}

type Tuple []any
type Dict []Entry
type Entry struct {
	Key   any
	Value any
}

// Call is valid for the duration of a callback. Context is canceled when its
// execution stops. LoadingLibrary is true while initializing a library.
type Call struct {
	Context        context.Context
	Arguments      map[string]any
	Receiver       *Object
	LoadingLibrary bool

	pauseClock    func() func()
	reserveMemory func(int64) (func(), error)
	check         func() error
}

// PauseClock suspends time accounting until the returned function is called.
// The caller may defer that function. Cancellation still applies while paused.
func (c *Call) PauseClock() func() { return c.pauseClock() }

// ReserveMemory counts n additional caller-owned bytes until the returned
// release function is called or the invocation ends. Reserve before allocating.
func (c *Call) ReserveMemory(n int64) (release func(), err error) { return c.reserveMemory(n) }

// Check checks cancellation and resource limits during a callback.
func (c *Call) Check() error { return c.check() }
