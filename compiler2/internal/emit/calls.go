package emit

import (
	"fmt"

	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/ir"
)

// Call lowering: the wire shape depends on how bind resolved the
// callee (mirror API, same-graph func, cross-graph func, function
// value). Arguments arrive already bound (defaults filled, out
// vars declared); emit only wraps them into the argument list.

func (e *emitter) lowerCall(op *ir.Operand) (*compwire.Message, error) {
	return e.lowerCallMode(op, op.Mode, contract.Span{})
}

// lowerCallMode lowers one call. mode/stmtSpan describe an
// enclosing start/wait statement (zero for plain calls): start
// swaps in the async opcodes for local/graph/variable targets,
// and builtin/indirect targets key their caller ID by the
// start/wait keyword span.
func (e *emitter) lowerCallMode(op *ir.Operand, mode ir.CallMode, stmtSpan contract.Span) (*compwire.Message, error) {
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
	idPos := e.opPos(op)
	if mode != ir.CallNormal && stmtSpan.Line != 0 &&
		(t.Kind == ir.CallAPI || t.Kind == ir.CallVariable) {
		idPos = e.pos(stmtSpan)
	}
	var c *compwire.Message
	switch t.Kind {
	case ir.CallAPI:
		c = e.caller(idPos, "Invoke "+t.Name, t.APIID, args, nil)
	case ir.CallFunc:
		if t.Method == "" {
			// Same-graph (or top-level) function: the operand is
			// the declaration position; args ride in a list.
			opName := "InvokeLocalFunc"
			if mode == ir.CallStart {
				opName = "InvokeLocalFuncAsync"
			}
			typ, err := e.opcode(opName)
			if err != nil {
				return nil, err
			}
			if t.DeclPos == "" {
				return nil, fmt.Errorf("emit: local func call %s without DeclPos at %s", t.Name, e.pos(op.Span))
			}
			c = e.caller(idPos, "Invoke "+t.Name, typ,
				[]*compwire.Message{strValue(t.DeclPos), listValue(args)}, nil)
		} else {
			// Cross-graph function: receiver + graph registration
			// ID + declaration position + argument list. Instance
			// calls carry their entity receiver; static calls ride
			// the global entity keyed by the callee name token.
			opName := "InvokeGraphFunc"
			if mode == ir.CallStart {
				opName = "StartGraphFunc"
			}
			typ, err := e.opcode(opName)
			if err != nil {
				return nil, err
			}
			graphID := t.GraphID
			if graphID == "" && op.Func != nil {
				graphID = op.Func.Text
			}
			if graphID == "" {
				return nil, fmt.Errorf("emit: cross-graph call %s without graph ID at %s", t.Name, e.pos(op.Span))
			}
			var recv *compwire.Message
			if t.Receiver != nil {
				recv, err = e.operand(t.Receiver)
				if err != nil {
					return nil, err
				}
			} else {
				recvSpan := op.Span
				if op.TokSpan.Line != 0 {
					recvSpan = op.TokSpan
				}
				recvCaller, err := e.runtimeEntity("globalEntity", recvSpan)
				if err != nil {
					return nil, err
				}
				recv = funcValue(recvCaller)
			}
			c = e.caller(idPos, "Invoke "+t.Name, typ,
				[]*compwire.Message{recv, strValue(graphID), strValue(t.DeclPos), listValue(args)}, nil)
		}
	case ir.CallVariable:
		opName := "InvokeFunctionValue"
		if mode == ir.CallStart {
			opName = "StartFunctionValue"
		}
		typ, err := e.opcode(opName)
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
		c = e.caller(idPos, "Invoke "+t.Name, typ,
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
