package sandbox

import (
	"context"
	"errors"
)

var errUnimplemented = errors.New("script sandbox is not implemented")

func DefaultLimits() Limits { return Limits{} }

func Run(_ context.Context, _ Request) error { return errUnimplemented }

func Eval(_ context.Context, _ Request) (any, error) { return nil, errUnimplemented }

func Operations(_ Request) []OperationInfo { return nil }
