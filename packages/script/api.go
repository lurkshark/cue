// Package script executes a caller-supplied Starlark program or expression.
package script

import (
	"context"

	"github.com/lurkshark/cue/packages/script/internal/sandbox"
)

type (
	// Source is script text and its diagnostic name.
	Source = sandbox.Source
	// Request describes one isolated invocation.
	Request = sandbox.Request
	// Limits specifies per-invocation resource limits. A zero field uses its default.
	Limits = sandbox.Limits
	// Limit identifies an exhausted resource.
	Limit = sandbox.Limit
	// Error locates a script failure and preserves its underlying cause.
	Error = sandbox.Error
	// Operation declares a native callback and its metadata.
	Operation = sandbox.Operation
	// OperationInfo describes an operation without its executable callback.
	OperationInfo = sandbox.OperationInfo
	// Parameter declares one named argument and its accepted types.
	Parameter = sandbox.Parameter
	// Object is an opaque caller-owned value with a declared script type.
	Object = sandbox.Object
	// ObjectType declares the methods and properties on an Object.
	ObjectType = sandbox.ObjectType
	// Call describes a callback invocation and gives it access to its resource budget.
	Call = sandbox.Call
	// Tuple represents a script tuple.
	Tuple = sandbox.Tuple
	// Dict represents a script dictionary that has a non-string key.
	Dict = sandbox.Dict
	// Entry is a key and value in a Dict.
	Entry = sandbox.Entry
)

const (
	SourceLimit = sandbox.SourceLimit
	StepLimit   = sandbox.StepLimit
	TimeLimit   = sandbox.TimeLimit
	MemoryLimit = sandbox.MemoryLimit
)

// DefaultLimits returns the limits used by a request with no overrides.
func DefaultLimits() Limits { return sandbox.DefaultLimits() }

// Run executes source as a program. Host callbacks can retain results.
func Run(ctx context.Context, request Request) error { return sandbox.Run(ctx, request) }

// Eval evaluates a single expression. Operations with effects are unavailable.
func Eval(ctx context.Context, request Request) (any, error) { return sandbox.Eval(ctx, request) }

// Operations lists declarations by qualified name without invoking callbacks.
func Operations(request Request) []OperationInfo { return sandbox.Operations(request) }
