package emit

import (
	"fmt"

	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/ir"
)

// Call lowering: the wire shape depends on how bind resolved the
// callee (mirror API, same-graph func, cross-graph func, function
// value). Arguments arrive already bound (defaults filled, out
// vars declared); emit only wraps them into the argument list.

func (e *emitter) lowerCall(op *ir.Operand, asStatement bool) (*compwire.Message, error) {
	if op.Call == nil {
		return nil, fmt.Errorf("emit: call operand without target at %s", e.pos(op.Span))
	}
	args := make([]*compwire.Message, 0, len(op.Args))
	for _, arg := range op.Args {
		v, err := e.operand(arg)
		if err != nil {
			return nil, err
		}
		args = append(args, v)
	}
	t := op.Call
	var c *compwire.Message
	switch t.Kind {
	case ir.CallAPI:
		c = e.caller(e.opPos(op), "Invoke "+t.Name, t.APIID, args, nil)
	case ir.CallFunc:
		if t.Method == "" {
			// Same-graph (or top-level) function: the operand is
			// the declaration position; args ride in a list.
			typ, err := e.opcode("InvokeLocalFunc")
			if err != nil {
				return nil, err
			}
			if t.DeclPos == "" {
				return nil, fmt.Errorf("emit: local func call %s without DeclPos at %s", t.Name, e.pos(op.Span))
			}
			c = e.caller(e.opPos(op), "Invoke "+t.Name, typ,
				[]*compwire.Message{strValue(t.DeclPos), listValue(args)}, nil)
		} else {
			// Cross-graph function: receiver + graph registration
			// ID + declaration position + argument list.
			typ, err := e.opcode("InvokeGraphFunc")
			if err != nil {
				return nil, err
			}
			if op.Func == nil || op.Func.Text == "" {
				return nil, fmt.Errorf("emit: cross-graph call %s without graph ID at %s", t.Name, e.pos(op.Span))
			}
			recvSpan := op.Span
			if op.TokSpan.Line != 0 {
				recvSpan = op.TokSpan
			}
			recv, err := e.runtimeEntity("globalEntity", recvSpan)
			if err != nil {
				return nil, err
			}
			c = e.caller(e.opPos(op), "Invoke "+t.Name, typ,
				[]*compwire.Message{funcValue(recv), strValue(op.Func.Text), strValue(t.DeclPos), listValue(args)}, nil)
		}
	case ir.CallVariable:
		typ, err := e.opcode("InvokeFunctionValue")
		if err != nil {
			return nil, err
		}
		if op.Func == nil {
			return nil, fmt.Errorf("emit: variable call without callee at %s", e.pos(op.Span))
		}
		recv, err := e.operand(op.Func)
		if err != nil {
			return nil, err
		}
		c = e.caller(e.opPos(op), "Invoke "+t.Name, typ,
			[]*compwire.Message{recv, listValue(args)}, nil)
	case ir.CallMethod:
		return nil, fmt.Errorf("emit: method call %s at %s (V4.4)", t.Name, e.pos(op.Span))
	default:
		return nil, fmt.Errorf("emit: unresolved call target %s at %s", t.Name, e.pos(op.Span))
	}
	// ReturnType: the result's storage projection, or the RetSub
	// marker for void calls (stock stamps both).
	if op.Type.IsZero() {
		c.SetVar(compwire.FuncCallerFieldReturnType, retSub)
	} else if rt := storageID(op.Type); rt != 0 || op.Type.HasStorage {
		c.SetVar(compwire.FuncCallerFieldReturnType, rt)
	} else {
		c.SetVar(compwire.FuncCallerFieldReturnType, retSub)
	}
	return c, nil
}

// omitReleaseCall mirrors stock's slot rule: Log*/Assert builtin
// statement calls vanish in non-debug builds.
func (e *emitter) omitReleaseCall(op *ir.Operand) bool {
	if e.in.Debug || op.Call == nil || op.Call.Kind != ir.CallAPI {
		return false
	}
	switch op.Call.Name {
	case "LogInfo", "LogWarning", "LogError", "Assert":
	default:
		return false
	}
	std := e.in.LibraryAPIs["StdLibrary.fcc"]
	id, ok := std[op.Call.Name]
	return ok && id != 0 && id == op.Call.APIID
}
