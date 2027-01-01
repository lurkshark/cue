package sandbox

import (
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

// The scanner cannot produce these identifiers. They do not take names out
// of the script's namespace and cannot be shadowed by project libraries.
const (
	memoryBinary     = "$cue_binary"
	memoryCall       = "$cue_call"
	memoryExpand     = "$cue_expand"
	memoryExpandArgs = "$cue_expand_args"
	memorySlice      = "$cue_slice"
)

func instrumentScript(root syntax.Node) {
	// Rewrite after visiting the original children, so the generated calls
	// themselves do not get instrumented.
	var parents []syntax.Node
	syntax.Walk(root, func(node syntax.Node) bool {
		if node != nil {
			parents = append(parents, node)
			return true
		}
		last := len(parents) - 1
		switch node := parents[last].(type) {
		case *syntax.BinaryExpr:
			switch node.Op {
			case syntax.STAR, syntax.PLUS, syntax.PERCENT:
				node.Y = memoryOperandCall(node.Op, node.OpPos, node.Y)
				node.Op = syntax.STAR
			case syntax.AND, syntax.OR:
			default:
				node.Y = memoryCheckCall(deadlineCheckpoint, node.OpPos, node.Y)
			}
		case *syntax.DictEntry:
			// The VM hashes the key after both expressions have run.
			node.Value = memoryCheckCall(deadlineCheckpoint, node.Colon, node.Value)
		case *syntax.IndexExpr:
			node.Y = memoryCheckCall(deadlineCheckpoint, node.Lbrack, node.Y)
		case *syntax.DotExpr:
			node.X = memoryCheckCall(deadlineCheckpoint, node.Name.NamePos, node.X)
		case *syntax.UnaryExpr:
			if node.Op != syntax.STAR && node.Op != syntax.STARSTAR {
				node.X = memoryCheckCall(deadlineCheckpoint, node.OpPos, node.X)
			}
		case *syntax.AssignStmt:
			switch node.Op {
			case syntax.STAR_EQ:
				node.RHS = memoryOperandCall(syntax.STAR, node.OpPos, node.RHS)
			case syntax.PERCENT_EQ:
				node.RHS = memoryOperandCall(syntax.PERCENT, node.OpPos, node.RHS)
				node.Op = syntax.STAR_EQ
			case syntax.PLUS_EQ:
				node.RHS = memoryCheckCall(memoryExpand, node.OpPos, node.RHS)
			}
		case *syntax.CallExpr:
			node.Fn = memoryCheckCall(memoryCall, syntax.Start(node.Fn), node.Fn)
			for _, arg := range node.Args {
				if spread, ok := arg.(*syntax.UnaryExpr); ok && (spread.Op == syntax.STAR || spread.Op == syntax.STARSTAR) {
					spread.X = memoryCheckCall(memoryExpandArgs, spread.OpPos, spread.X)
				}
			}
		case *syntax.SliceExpr:
			node.X = memoryCheckCall(memorySlice, node.Lbrack, node.X)
		}
		parents = parents[:last]
		return true
	})
}

func memoryCheckCall(name string, pos syntax.Position, operand syntax.Expr) *syntax.CallExpr {
	return &syntax.CallExpr{Fn: &syntax.Ident{NamePos: pos, Name: name}, Lparen: pos, Rparen: syntax.End(operand), Args: []syntax.Expr{operand}}
}

func memoryOperandCall(op syntax.Token, pos syntax.Position, operand syntax.Expr) *syntax.CallExpr {
	call := memoryCheckCall(memoryBinary, pos, operand)
	call.Args = append(call.Args, &syntax.Literal{Token: syntax.INT, TokenPos: pos, Raw: op.String(), Value: int64(op)})
	return call
}

func (m *memoryBudget) install(globals starlark.StringDict) {
	globals[deadlineCheckpoint] = starlark.NewBuiltin("checkpoint", func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		return args[0], trackOperation(thread, "")
	})
	globals[memoryBinary] = starlark.NewBuiltin("binary", func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		if err := trackOperation(thread, ""); err != nil {
			return nil, err
		}
		op, _ := starlark.AsInt32(args[1])
		return checkedOperand{Value: args[0], op: syntax.Token(op), memory: m}, nil
	})
	globals[memoryCall] = starlark.NewBuiltin("call", func(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		return m.guardBuiltin(args[0]), nil
	})
	globals[memoryExpand] = starlark.NewBuiltin("expand", func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		if err := trackOperation(thread, ""); err != nil {
			return nil, err
		}
		value := args[0]
		switch value.(type) {
		case starlark.String, starlark.Bytes:
			// Used only for +=. A string or bytes value isn't iterable.
			return checkedOperand{Value: value, op: syntax.PLUS, memory: m}, nil
		}
		return value, m.checkExpansion(value)
	})
	globals[memoryExpandArgs] = starlark.NewBuiltin("expand", func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		if err := trackOperation(thread, ""); err != nil {
			return nil, err
		}
		return args[0], m.checkExpansion(args[0])
	})
	globals[memorySlice] = starlark.NewBuiltin("slice", m.guardSlice)
}

func (m *memoryBudget) checkExpansion(value starlark.Value) error {
	if iterable, ok := value.(starlark.Iterable); ok {
		unit := valueBytes
		if _, ok := value.(starlark.IterableMapping); ok {
			unit *= 3
		}
		return m.checkMaterialize(iterable, unit)
	}
	return nil
}

// Use the VM's multiplication dispatch to reach the preflight even for an
// augmented assignment. The VM still evaluates each operand and target once.
type checkedOperand struct {
	starlark.Value
	op     syntax.Token
	memory *memoryBudget
}

func (r checkedOperand) Binary(_ syntax.Token, left starlark.Value, _ starlark.Side) (starlark.Value, error) {
	if err := r.check(left); err != nil {
		return nil, err
	}
	return starlark.Binary(r.op, left, r.Value)
}

func (r checkedOperand) check(left starlark.Value) error {
	switch r.op {
	case syntax.STAR:
		return r.memory.checkRepeat(left, r.Value)
	case syntax.PLUS:
		switch left := left.(type) {
		case starlark.String:
			if right, ok := r.Value.(starlark.String); ok {
				return r.memory.checkTextConcat(len(left), len(right))
			}
		case starlark.Bytes:
			if right, ok := r.Value.(starlark.Bytes); ok {
				return r.memory.checkTextConcat(len(left), len(right))
			}
		case starlark.Tuple:
			if right, ok := r.Value.(starlark.Tuple); ok {
				return r.memory.product(uint64(len(left))+uint64(len(right)), valueBytes)
			}
		case *starlark.List:
			if right, ok := r.Value.(*starlark.List); ok {
				return r.memory.product(uint64(left.Len())+uint64(right.Len()), valueBytes)
			}
		}
	case syntax.PERCENT:
		if format, ok := starlark.AsString(left); ok {
			return r.memory.checkInterpolation(format, r.Value)
		}
	}
	return nil
}

func (m *memoryBudget) checkTextConcat(left, right int) error {
	// Starlark uses Go string concatenation for both strings and bytes.
	if left == 0 || right == 0 {
		return m.reserve(0)
	}
	return m.reserve(uint64(left) + uint64(right))
}

func (m *memoryBudget) checkRepeat(seq, count starlark.Value) error {
	if x, ok := seq.(starlark.Int); ok {
		if y, integer := count.(starlark.Int); integer {
			return m.checkIntegerProduct(x, y)
		}
		seq, count = count, seq
	}
	n, ok := count.(starlark.Int)
	if !ok || n.Sign() <= 0 {
		return nil
	}
	repeats, fitsUint64 := n.Uint64()
	var unit uint64
	switch seq.(type) {
	case starlark.String, starlark.Bytes:
		// strings.Repeat shares the input storage when the count is one.
		if fitsUint64 && repeats == 1 {
			return m.reserve(0)
		}
		unit = 1
	case starlark.Tuple, *starlark.List:
		unit = valueBytes
	default:
		return nil
	}
	length := uint64(starlark.Len(seq))
	if length == 0 {
		return nil
	}
	if !fitsUint64 || length > m.limit/unit {
		return m.fail()
	}
	return m.product(repeats, length*unit)
}

func (m *memoryBudget) checkIntegerProduct(x, y starlark.Int) error {
	_, smallX := x.Int64()
	_, smallY := y.Int64()
	if (smallX && smallY) || x.Sign() == 0 || y.Sign() == 0 {
		return nil
	}
	resultBytes := uint64((x.BigInt().BitLen() + y.BigInt().BitLen() + 7) / 8)
	// Starlark copies the product into its immutable integer representation.
	return m.product(2, resultBytes)
}
