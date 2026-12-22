package compiler

import (
	"fmt"

	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// Stock appends anonymous functions after the named graph functions.
type anonymousTable struct {
	graph string
	base  int
	funcs []*irpkg.FunctionIR
}

func (c *graphCtx) bindAnonymous(header, body *syntax.Node) irpkg.FunctionValue {
	table := c.anonymous
	slot := table.base + len(table.funcs)
	index := len(table.funcs)
	table.funcs = append(table.funcs, nil)
	child := *c
	token := tokAt(header)
	name := fmt.Sprintf("AnonFunc:%d:%d", token.Line, token.Col)
	table.funcs[index] = child.bindFunction(header, name, c.pos(token), body, c.nextSlot)
	return irpkg.FunctionValue{Graph: table.graph, Slot: slot}
}

func (c *graphCtx) commitOutputs(operands ...irpkg.TypedOperand) {
	for _, op := range operands {
		for out := range op.OutputDeclarations() {
			c.declareTypedSlot(out.OutName, out.Source, out.Position)
		}
	}
}

func (c *graphCtx) bindBlock(cb *syntax.Node) irpkg.Block {
	return c.bindBlockFrom(cb, c.nextSlot)
}

// Native debug temporaries count declarations made by the frame prefix,
// including function parameters and iterator slots installed before a body.
func (c *graphCtx) bindBlockFrom(cb *syntax.Node, frameBase int) irpkg.Block {
	sl := findChild(cb, syntax.KindStatementList)
	if sl == nil {
		return nil
	}
	parent, slot := c.scope, c.nextSlot
	c.scope = irpkg.NewScope(parent)
	c.scope.BaseSlot = frameBase
	defer func() { c.scope, c.nextSlot = parent, slot }()
	var block irpkg.Block
	for _, st := range findChildren(sl, syntax.KindStatement) {
		block = append(block, c.bindStatement(st))
	}
	return block
}

func (c *graphCtx) lowerBlock(block irpkg.Block) []*wire.Msg {
	var out []*wire.Msg
	for _, stmt := range block {
		if stmt.Assignment != nil {
			for _, local := range stmt.Assignment.Locals {
				if lowered := c.lowerLocal(local); lowered != nil {
					out = append(out, lowered)
				}
			}
		}
		if lowered := c.lowerStatement(stmt); lowered != nil {
			out = append(out, lowered)
		}
	}
	return out
}

func (c *graphCtx) bindStatement(st *syntax.Node) irpkg.StatementIR {
	for _, ch := range st.Children {
		switch ch.Kind {
		case syntax.KindLocalVarDecl:
			return irpkg.StatementIR{Local: c.bindLocal(ch)}
		case syntax.KindVarModify:
			return irpkg.StatementIR{Assignment: c.bindAssignmentStatement(ch)}
		case syntax.KindVarSelfModify:
			return irpkg.StatementIR{Assignment: c.bindSelfModify(ch)}
		case syntax.KindReturnStmt:
			return irpkg.StatementIR{Result: c.bindReturn(ch), Pos: c.pos(tokAt(ch))}
		case syntax.KindFuncCallStatement:
			call := c.bindStatementCall(ch)
			if call != nil {
				c.commitOutputs(irpkg.TypedOperand{Call: call})
			}
			return irpkg.StatementIR{Call: call}
		case syntax.KindIfStmt, syntax.KindForStmt, syntax.KindWhileStmt:
			control, ok := c.controlAST(ch)
			if ok {
				return irpkg.StatementIR{Control: c.bindControlStatement(control)}
			}
			c.unres("control-syntax:" + ch.Kind.String())
		case syntax.KindBreakStmt, syntax.KindContinueStmt:
			if c.loopDepth != 0 {
				return irpkg.StatementIR{Jump: ch.Kind.String(), Pos: c.pos(tokAt(ch))}
			}
			c.unres("jump-outside-loop:" + ch.Kind.String())
		case syntax.KindFuncPointModify:
			c.bindAnonymousModification(ch)
		case syntax.KindEos, syntax.KindNone:
			continue
		default:
			c.unres("unsupported-statement:" + ch.Kind.String() + ":" + c.pos(tokAt(ch)))
		}
		return irpkg.StatementIR{}
	}
	return irpkg.StatementIR{}
}

// Stock registers the literal body at this site without an assignment caller.
func (c *graphCtx) bindAnonymousModification(n *syntax.Node) {
	target := findChild(n, syntax.KindExpression)
	anon := findChild(n, syntax.KindAnonFuncDecl)
	header, body := findChild(anon, syntax.KindAnonFuncHeaderDecl), findChild(anon, syntax.KindCodeBlock)
	value, ok := c.bindOperand(target)
	_, isFunc := c.functionSignature(value.Source)
	if c.anonymous == nil || header == nil || body == nil || !ok || !isFunc {
		c.unres("anonymous-assignment:" + c.pos(tokAt(n)))
		return
	}
	c.bindAnonymous(header, body)
}
func (c *graphCtx) lowerStatement(stmt irpkg.StatementIR) *wire.Msg {
	switch {
	case stmt.Local != nil:
		return c.lowerLocal(*stmt.Local)
	case stmt.Assignment != nil:
		return c.lowerAssignment(*stmt.Assignment)
	case stmt.Call != nil:
		if c.omitReleaseCall(stmt.Call.Target) {
			return nil
		}
		return c.lowerCall(*stmt.Call)
	case stmt.Result != nil:
		value := c.lowerOperand(*stmt.Result)
		if value == nil {
			c.unres("return-value")
			return nil
		}
		return caller(stmt.Pos, "Invoke ProcessCtlReturn", opProcessCtlReturn, []*wire.Msg{value}, nil)
	case stmt.Control != nil:
		return c.lowerControl(*stmt.Control)
	case stmt.Jump == "breakStmt":
		return statementCaller(stmt.Pos, "Invoke ProcessCtlBreak", opProcessCtlBreak, nil, nil)
	case stmt.Jump == "continueStmt":
		return statementCaller(stmt.Pos, "Invoke ProcessCtlContinue", opProcessCtlContinue, nil, nil)
	}
	return nil
}

// The reviewed CallStack.Filter uses builtin IDs, so aliases share the same
// rule for optimized compilation.
func (c *graphCtx) omitReleaseCall(target loader.Callable) bool {
	if c.alloc.Debug || !target.Builtin || c.editor == nil || target.APIID == 0 {
		return false
	}
	std := c.bs.APIsByFile["StdLibrary.fcc"]
	return target.APIID == std["LogInfo"] || target.APIID == std["LogWarning"] ||
		target.APIID == std["LogError"] || target.APIID == std["Assert"]
}
func (c *graphCtx) lowerAssignment(ir irpkg.AssignmentIR) *wire.Msg {
	switch {
	case ir.Call != nil:
		return c.lowerCall(*ir.Call)
	case ir.Index != nil:
		return c.lowerCollectionWrite(*ir.Index, ir.Pos, ir.Value)
	case ir.Field != nil:
		return c.lowerGraphFieldWrite(*ir.Field, ir.Value, ir.Assignment)
	case ir.Property != nil:
		return c.lowerPropertyWrite(*ir.Property, ir.Value, ir.PropertyMode, ir.Pos)
	case ir.Symbol != nil:
		return c.lowerValueWrite(*ir.Symbol, ir.Pos, ir.Value, ir.Assignment)
	}
	return nil
}
