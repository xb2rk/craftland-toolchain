package emit

import (
	"fmt"
	"strconv"

	"craftland/compiler2/internal/cliteral"
	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/ir"
)

// Control-flow lowering (V4.3). Shapes are stock's, proven by the
// control fixture parity gate:
//   - if/else-if/else flatten to one ProcessCtlIf: params are the
//     arm conditions (literal true for the final else), subs are
//     CodeBlock callers keyed by each arm's position token.
//   - while/for bodies are statement-caller sublists directly
//     (no CodeBlock wrapper); loop variables ride as leading
//     position-string operands.
//   - numeric for with two bounds synthesizes the step literal
//     (+1/-1 by bound order) exactly as stock's binder does.

type condArm struct {
	cond *ir.Operand // nil for the final else arm
	pos  contract.Span
	body []ir.Stmt
}

// flattenIf collects the arms of an if statement, unwrapping
// else-if chains (bound as nested StmtIf in ElseBody).
func flattenIf(st *ir.Stmt) []condArm {
	var arms []condArm
	cur := st
	for {
		arms = append(arms, condArm{cond: cur.Expr, pos: cur.Expr.Span, body: cur.Body})
		if cur.ElseBody == nil {
			return arms
		}
		if len(cur.ElseBody) == 1 && cur.ElseBody[0].Kind == ir.StmtIf {
			cur = &cur.ElseBody[0]
			continue
		}
		arms = append(arms, condArm{cond: nil, pos: cur.ElseSpan, body: cur.ElseBody})
		return arms
	}
}

func (e *emitter) lowerIf(st *ir.Stmt) (*compwire.Message, error) {
	op, err := e.opcode("ProcessCtlIf")
	if err != nil {
		return nil, err
	}
	blockOp, err := e.opcode("CodeBlock")
	if err != nil {
		return nil, err
	}
	var params, subs []*compwire.Message
	for _, arm := range flattenIf(st) {
		var cond *compwire.Message
		if arm.cond != nil {
			cond, err = e.operand(arm.cond)
			if err != nil {
				return nil, err
			}
		} else {
			cond = boolTrueValue()
		}
		body, err := e.lowerBlock(arm.body)
		if err != nil {
			return nil, err
		}
		params = append(params, cond)
		subs = append(subs, e.caller(e.pos(arm.pos), "CodeBlock", blockOp,
			[]*compwire.Message{listValue(nil)}, body))
	}
	return e.statementCaller(e.pos(st.Span), "Invoke ProcessCtlIf", op, params, subs), nil
}

func boolTrueValue() *compwire.Message {
	m := compwire.NewMessage("VarValue")
	m.SetVar(compwire.VarValueFieldBoolValue, 1)
	return m
}

func (e *emitter) lowerWhile(st *ir.Stmt) (*compwire.Message, error) {
	op, err := e.opcode("ProcessCtlWhile")
	if err != nil {
		return nil, err
	}
	cond, err := e.operand(st.Expr)
	if err != nil {
		return nil, err
	}
	body, err := e.lowerBlock(st.Body)
	if err != nil {
		return nil, err
	}
	return e.statementCaller(e.pos(st.Span), "Invoke ProcessCtlWhile", op,
		[]*compwire.Message{cond}, body), nil
}

func (e *emitter) lowerFor(st *ir.Stmt) (*compwire.Message, error) {
	body, err := e.lowerBlock(st.Body)
	if err != nil {
		return nil, err
	}
	var operands []*compwire.Message
	for _, v := range st.Vars {
		operands = append(operands, strValue(e.pos(v.Span)))
	}
	if st.Coll != nil {
		// Foreach lowers to ProcessCtlForLoopRange (the
		// descriptor's ProcessCtlForRange opcode).
		op, err := e.opcode("ProcessCtlForRange")
		if err != nil {
			return nil, err
		}
		coll, err := e.operand(st.Coll)
		if err != nil {
			return nil, err
		}
		operands = append(operands, coll)
		return e.statementCaller(e.pos(st.Span), "Invoke ProcessCtlForLoopRange", op, operands, body), nil
	}
	// Numeric range: start, end, step (synthesized when absent),
	// lowered to ProcessCtlForIndex.
	op, err := e.opcode("ProcessCtlForIndex")
	if err != nil {
		return nil, err
	}
	step := st.Step
	if step == nil {
		step, err = synthesizedStep(st.Start, st.End)
		if err != nil {
			return nil, fmt.Errorf("emit: for range at %s: %w", e.pos(st.Span), err)
		}
	}
	for _, v := range []*ir.Operand{st.Start, st.End, step} {
		encoded, err := e.operand(v)
		if err != nil {
			return nil, err
		}
		operands = append(operands, encoded)
	}
	return e.statementCaller(e.pos(st.Span), "Invoke ProcessCtlForIndex", op, operands, body), nil
}

// synthesizedStep mirrors stock's binder: a two-bound range gets
// step +1 (or -1 when start > end), requiring literal int bounds.
func synthesizedStep(start, end *ir.Operand) (*ir.Operand, error) {
	lit := func(op *ir.Operand) (int64, error) {
		if op == nil || op.Kind != ir.OpLit || op.Lit != ir.LitInt {
			return 0, fmt.Errorf("two-bound range needs integer literal bounds")
		}
		return cliteral.Int(op.Text)
	}
	a, err := lit(start)
	if err != nil {
		return nil, err
	}
	b, err := lit(end)
	if err != nil {
		return nil, err
	}
	step := int64(1)
	if a > b {
		step = -1
	}
	return &ir.Operand{Kind: ir.OpLit, Lit: ir.LitInt, Text: strconv.FormatInt(step, 10),
		Span: start.Span, Type: start.Type}, nil
}

// lowerFlowCall emits a start/wait statement call. The caller ID
// position follows stock: callee name for local/graph targets,
// the start/wait keyword for builtin and indirect targets.
func (e *emitter) lowerFlowCall(st *ir.Stmt, mode ir.CallMode) (*compwire.Message, error) {
	if st.Expr == nil || st.Expr.Kind != ir.OpCall {
		return nil, fmt.Errorf("emit: %s statement without a call at %s", mode, e.pos(st.Span))
	}
	return e.lowerCallMode(st.Expr, mode, st.Span)
}
