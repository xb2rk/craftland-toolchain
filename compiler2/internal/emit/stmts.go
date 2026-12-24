package emit

import (
	"fmt"
	"strings"

	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/ir"
)

// Statement lowering: locals, assignments, expression statements
// (calls, postfix ++/--), return — and, via control.go, if/while/
// for/start/wait/break/continue.

func (e *emitter) lowerStmt(st *ir.Stmt) ([]*compwire.Message, error) {
	switch st.Kind {
	case ir.StmtBlock:
		return e.lowerBlock(st.Body)
	case ir.StmtLocal:
		return e.lowerLocal(st)
	case ir.StmtAssign:
		c, err := e.lowerAssign(st.Target, st.Op, st.Expr, st.Span)
		if err != nil {
			return nil, err
		}
		return []*compwire.Message{c}, nil
	case ir.StmtExpr:
		return e.lowerExprStmt(st)
	case ir.StmtReturn:
		return e.lowerReturn(st)
	case ir.StmtIf:
		c, err := e.lowerIf(st)
		if err != nil {
			return nil, err
		}
		return []*compwire.Message{c}, nil
	case ir.StmtWhile:
		c, err := e.lowerWhile(st)
		if err != nil {
			return nil, err
		}
		return []*compwire.Message{c}, nil
	case ir.StmtFor:
		c, err := e.lowerFor(st)
		if err != nil {
			return nil, err
		}
		return []*compwire.Message{c}, nil
	case ir.StmtBreak:
		return e.lowerJump(st, "ProcessCtlBreak", "Invoke ProcessCtlBreak")
	case ir.StmtContinue:
		return e.lowerJump(st, "ProcessCtlContinue", "Invoke ProcessCtlContinue")
	case ir.StmtWait:
		c, err := e.lowerFlowCall(st, ir.CallWait)
		if err != nil {
			return nil, err
		}
		return []*compwire.Message{c}, nil
	case ir.StmtStart:
		c, err := e.lowerFlowCall(st, ir.CallStart)
		if err != nil {
			return nil, err
		}
		return []*compwire.Message{c}, nil
	}
	return nil, fmt.Errorf("emit: statement kind %s at %s", st.Kind, e.pos(st.Span))
}

func (e *emitter) lowerLocal(st *ir.Stmt) ([]*compwire.Message, error) {
	var value *compwire.Message
	var err error
	if st.Expr != nil {
		value, err = e.operandFor(st.Expr, st.Type)
		if err != nil {
			return nil, fmt.Errorf("emit: local %s initializer: %w", st.Name, err)
		}
	} else {
		value = e.localDefault(st.Type)
	}
	op, err := e.opcode("DefLocalVar")
	if err != nil {
		return nil, err
	}
	c := e.statementCaller(e.pos(st.Span), "Invoke DefLocalVar", op,
		[]*compwire.Message{strValue(e.pos(st.Span)), value, boxedTypeValue(storageID(st.Type))}, nil)
	return []*compwire.Message{c}, nil
}

// localDefault: no-init locals get their carrier zero, or an empty
// VarValue for reference types.
func (e *emitter) localDefault(t ir.TypeRef) *compwire.Message {
	if z := e.zeroWire(t); z != nil {
		return z
	}
	return compwire.NewMessage("VarValue")
}

func (e *emitter) lowerReturn(st *ir.Stmt) ([]*compwire.Message, error) {
	op, err := e.opcode("ProcessCtlReturn")
	if err != nil {
		return nil, err
	}
	var value *compwire.Message
	if st.Expr != nil {
		value, err = e.operand(st.Expr)
		if err != nil {
			return nil, err
		}
	} else {
		value = compwire.NewMessage("VarValue")
	}
	c := e.caller(e.pos(st.Span), "Invoke ProcessCtlReturn", op,
		[]*compwire.Message{value}, nil)
	return []*compwire.Message{c}, nil
}

func (e *emitter) lowerExprStmt(st *ir.Stmt) ([]*compwire.Message, error) {
	if st.Expr == nil {
		return nil, nil
	}
	// Postfix ++/-- statements are self-modifying assignments.
	if st.Expr.Kind == ir.OpUnary && st.Expr.Postfix {
		op := "+="
		if st.Expr.Op == "--" {
			op = "-="
		} else if st.Expr.Op != "++" {
			return nil, fmt.Errorf("emit: postfix %q statement at %s", st.Expr.Op, e.pos(st.Span))
		}
		one := &ir.Operand{Kind: ir.OpLit, Lit: ir.LitInt, Text: "1", Span: st.Expr.Span,
			Type: scalarRefInt(e)}
		c, err := e.lowerAssign(st.Expr.Operand, op, one, st.Span)
		if err != nil {
			return nil, err
		}
		return []*compwire.Message{c}, nil
	}
	if st.Expr.Kind != ir.OpCall {
		return nil, fmt.Errorf("emit: non-call expression statement at %s", e.pos(st.Span))
	}
	if e.omitReleaseCall(st.Expr) {
		return nil, nil
	}
	c, err := e.lowerCall(st.Expr)
	if err != nil {
		return nil, err
	}
	return []*compwire.Message{c}, nil
}

func (e *emitter) lowerJump(st *ir.Stmt, opcodeName, label string) ([]*compwire.Message, error) {
	op, err := e.opcode(opcodeName)
	if err != nil {
		return nil, err
	}
	return []*compwire.Message{e.statementCaller(e.pos(st.Span), label, op, nil, nil)}, nil
}

func scalarRefInt(e *emitter) ir.TypeRef {
	return ir.TypeRef{Kind: ir.TypeScalar, Head: "int", Text: "int", Carrier: "int", MirrorID: e.pin("int")}
}

// lowerAssign emits the write for one assignment target. Compound
// operators ride as the mode parameter on scalar writes; string
// "+=" rewrites to an explicit Connect (stock shape).
func (e *emitter) lowerAssign(target *ir.Operand, op string, value *ir.Operand, span contract.Span) (*compwire.Message, error) {
	if target == nil || value == nil {
		return nil, fmt.Errorf("emit: assignment without target/value at %s", e.pos(span))
	}
	mode, ok := e.assignmentMode(op)
	if !ok {
		return nil, fmt.Errorf("emit: assignment operator %q at %s", op, e.pos(span))
	}
	rhs, err := e.operand(value)
	if err != nil {
		return nil, err
	}
	// String += recomputes through the concat intrinsic with mode reset to 0.
	if op == "+=" && target.Type.Carrier == "string" {
		current, err := e.operand(target)
		if err != nil {
			return nil, err
		}
		apiName, err := e.intrinsic("string.concat")
		if err != nil {
			return nil, err
		}
		id, ok := e.uniqueAPI(apiName)
		if !ok {
			return nil, fmt.Errorf("emit: %s API not in mirror at %s", apiName, e.pos(span))
		}
		conn := e.caller(e.pos(span), "Invoke "+apiName, id,
			[]*compwire.Message{current, rhs}, nil)
		conn.SetVar(compwire.FuncCallerFieldReturnType, e.pin("string"))
		rhs, mode = funcValue(conn), 0
	}

	switch {
	case target.Kind == ir.OpMember && target.GraphField != nil:
		gf := target.GraphField
		if gf.Self {
			typ, err := e.opcode("SetSelfGraphProperty")
			if err != nil {
				return nil, err
			}
			return e.statementCaller(e.pos(span), "Invoke SetSelfGraphProperty", typ,
				[]*compwire.Message{strValue(gf.FieldPos), rhs, intValue(mode)}, nil), nil
		}
		// Writes key the synthesized receiver by the qualifier
		// start (stock's QualifierPosition), unlike reads.
		addr, err := e.graphFieldAddress(gf, target.Span)
		if err != nil {
			return nil, err
		}
		typ, err := e.opcode("SetGraphField")
		if err != nil {
			return nil, err
		}
		addr = append(addr, rhs, intValue(mode))
		return e.statementCaller(e.pos(span), "Invoke SetGraphProperty", typ, addr, nil), nil
	case target.Kind == ir.OpName && target.IsLocal:
		typ, err := e.opcode("SetLocalVarByIndex")
		if err != nil {
			return nil, err
		}
		return e.statementCaller(e.pos(span), "Invoke SetLocalVarByIndex", typ,
			[]*compwire.Message{intValue(int64(target.Slot)), rhs, intValue(mode), strValue(e.pos(target.DeclSpan))}, nil), nil
	case target.Kind == ir.OpName && target.IsField:
		typ, err := e.opcode("SetSelfGraphProperty")
		if err != nil {
			return nil, err
		}
		return e.statementCaller(e.pos(span), "Invoke SetSelfGraphProperty", typ,
			[]*compwire.Message{strValue(e.pos(target.DeclSpan)), rhs, intValue(mode)}, nil), nil
	case target.Kind == ir.OpMember && target.Prop != nil:
		host, err := e.operand(target.Target)
		if err != nil {
			return nil, err
		}
		apiName, err := e.intrinsic("replication.set")
		if err != nil {
			return nil, err
		}
		id, ok := e.uniqueAPI(apiName)
		if !ok {
			return nil, fmt.Errorf("emit: %s API not in mirror", apiName)
		}
		return e.statementCaller(e.pos(span), "Invoke "+apiName, id,
			[]*compwire.Message{host, int64Value(uint64(target.Prop.ID)), rhs, intValue(mode)}, nil), nil
	case target.Kind == ir.OpIndex:
		if op != "=" {
			return nil, fmt.Errorf("emit: compound indexed assignment at %s (indexed update is V4.4)", e.pos(span))
		}
		return e.lowerCollectionWrite(target, rhs, span)
	}
	return nil, fmt.Errorf("emit: assignment target kind %s at %s (V4.3/V4.4)", target.Kind, e.pos(span))
}

func (e *emitter) lowerCollectionWrite(target *ir.Operand, rhs *compwire.Message, span contract.Span) (*compwire.Message, error) {
	family, _, err := e.collectionReadSpec(target)
	if err != nil {
		return nil, err
	}
	writeName, err := e.intrinsic("collection." + strings.ToLower(family) + ".write")
	if err != nil {
		return nil, err
	}
	id := e.collectionAPIID(family, writeName)
	if id == 0 {
		return nil, fmt.Errorf("emit: collection write API %s missing at %s", writeName, e.pos(span))
	}
	base, err := e.operand(target.Target)
	if err != nil {
		return nil, err
	}
	key, err := e.operand(target.Index)
	if err != nil {
		return nil, err
	}
	return e.statementCaller(e.pos(span), "Invoke "+writeName, id,
		[]*compwire.Message{base, key, rhs}, nil), nil
}
