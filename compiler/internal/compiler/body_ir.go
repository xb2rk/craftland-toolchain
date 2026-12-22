package compiler

import (
	"fmt"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// A bound block carries resolved operands and lexical slot identities.
// Wire lowering never needs to walk its syntax or modify a value scope.
type blockIR []statementIR

type statementIR struct {
	local      *localIR
	assignment *assignmentIR
	call       *callIR
	result     *typedOperand
	control    *controlIR
	pos        string
	jump       string
}

type localIR struct {
	pos         string
	typ         syntax.SourceType
	value       typedOperand
	declaration string
	storageID   uint64
}

// Stock appends anonymous functions after the named graph functions.
type anonymousTable struct {
	graph string
	base  int
	funcs []*functionIR
}

func (c *graphCtx) bindAnonymous(header, body *syntax.Node) functionValue {
	table := c.anonymous
	slot := table.base + len(table.funcs)
	index := len(table.funcs)
	table.funcs = append(table.funcs, nil)
	child := *c
	token := tokAt(header)
	name := fmt.Sprintf("AnonFunc:%d:%d", token.Line, token.Col)
	table.funcs[index] = child.bindFunction(header, name, c.pos(token), body, c.nextSlot)
	return functionValue{graph: table.graph, slot: slot}
}

type functionIR struct {
	name, pos string
	result    syntax.SourceType
	params    []syntax.Param
	body      blockIR
	eventID   *uint64
	paramIDs  []uint64
	resultID  uint64
}

type assignmentIR struct {
	pos, assignment string
	value           typedOperand
	index           *collectionReadIR
	field           *graphFieldIR
	property        *propertyIR
	propertyMode    int64
	symbol          *valueSymbol
	call            *callIR
	locals          []localIR
}

func (c *graphCtx) commitOutputs(operands ...typedOperand) {
	for _, op := range operands {
		for out := range op.outputDeclarations() {
			c.declareTypedSlot(out.outName, out.source, out.position)
		}
	}
}

func (c *graphCtx) bindBlock(cb *syntax.Node) blockIR {
	return c.bindBlockFrom(cb, c.nextSlot)
}

// Native debug temporaries count declarations made by the frame prefix,
// including function parameters and iterator slots installed before a body.
func (c *graphCtx) bindBlockFrom(cb *syntax.Node, frameBase int) blockIR {
	sl := findChild(cb, syntax.KindStatementList)
	if sl == nil {
		return nil
	}
	parent, slot := c.scope, c.nextSlot
	c.scope = newValueScope(parent)
	c.scope.baseSlot = frameBase
	defer func() { c.scope, c.nextSlot = parent, slot }()
	var block blockIR
	for _, st := range findChildren(sl, syntax.KindStatement) {
		block = append(block, c.bindStatement(st))
	}
	return block
}

func (c *graphCtx) lowerBlock(block blockIR) []*wire.Msg {
	var out []*wire.Msg
	for _, stmt := range block {
		if stmt.assignment != nil {
			for _, local := range stmt.assignment.locals {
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

func (c *graphCtx) bindStatement(st *syntax.Node) statementIR {
	for _, ch := range st.Children {
		switch ch.Kind {
		case syntax.KindLocalVarDecl:
			return statementIR{local: c.bindLocal(ch)}
		case syntax.KindVarModify:
			return statementIR{assignment: c.bindAssignmentStatement(ch)}
		case syntax.KindVarSelfModify:
			return statementIR{assignment: c.bindSelfModify(ch)}
		case syntax.KindReturnStmt:
			return statementIR{result: c.bindReturn(ch), pos: c.pos(tokAt(ch))}
		case syntax.KindFuncCallStatement:
			call := c.bindStatementCall(ch)
			if call != nil {
				c.commitOutputs(typedOperand{call: call})
			}
			return statementIR{call: call}
		case syntax.KindIfStmt, syntax.KindForStmt, syntax.KindWhileStmt:
			control, ok := c.controlAST(ch)
			if ok {
				return statementIR{control: c.bindControlStatement(control)}
			}
			c.unres("control-syntax:" + ch.Kind.String())
		case syntax.KindBreakStmt, syntax.KindContinueStmt:
			if c.loopDepth != 0 {
				return statementIR{jump: ch.Kind.String(), pos: c.pos(tokAt(ch))}
			}
			c.unres("jump-outside-loop:" + ch.Kind.String())
		case syntax.KindFuncPointModify:
			c.bindAnonymousModification(ch)
		case syntax.KindEos, syntax.KindNone:
			continue
		default:
			c.unres("unsupported-statement:" + ch.Kind.String() + ":" + c.pos(tokAt(ch)))
		}
		return statementIR{}
	}
	return statementIR{}
}

// Stock registers the literal body at this site without an assignment caller.
func (c *graphCtx) bindAnonymousModification(n *syntax.Node) {
	target := findChild(n, syntax.KindExpression)
	anon := findChild(n, syntax.KindAnonFuncDecl)
	header, body := findChild(anon, syntax.KindAnonFuncHeaderDecl), findChild(anon, syntax.KindCodeBlock)
	value, ok := c.bindOperand(target)
	_, isFunc := c.functionSignature(value.source)
	if c.anonymous == nil || header == nil || body == nil || !ok || !isFunc {
		c.unres("anonymous-assignment:" + c.pos(tokAt(n)))
		return
	}
	c.bindAnonymous(header, body)
}
func (c *graphCtx) lowerStatement(stmt statementIR) *wire.Msg {
	switch {
	case stmt.local != nil:
		return c.lowerLocal(*stmt.local)
	case stmt.assignment != nil:
		return c.lowerAssignment(*stmt.assignment)
	case stmt.call != nil:
		if c.omitReleaseCall(stmt.call.target) {
			return nil
		}
		return c.lowerCall(*stmt.call)
	case stmt.result != nil:
		value := c.lowerOperand(*stmt.result)
		if value == nil {
			c.unres("return-value")
			return nil
		}
		return caller(stmt.pos, "Invoke ProcessCtlReturn", opProcessCtlReturn, []*wire.Msg{value}, nil)
	case stmt.control != nil:
		return c.lowerControl(*stmt.control)
	case stmt.jump == "breakStmt":
		return statementCaller(stmt.pos, "Invoke ProcessCtlBreak", opProcessCtlBreak, nil, nil)
	case stmt.jump == "continueStmt":
		return statementCaller(stmt.pos, "Invoke ProcessCtlContinue", opProcessCtlContinue, nil, nil)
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
func (c *graphCtx) lowerAssignment(ir assignmentIR) *wire.Msg {
	switch {
	case ir.call != nil:
		return c.lowerCall(*ir.call)
	case ir.index != nil:
		return c.lowerCollectionWrite(*ir.index, ir.pos, ir.value)
	case ir.field != nil:
		return c.lowerGraphFieldWrite(*ir.field, ir.value, ir.assignment)
	case ir.property != nil:
		return c.lowerPropertyWrite(*ir.property, ir.value, ir.propertyMode, ir.pos)
	case ir.symbol != nil:
		return c.lowerValueWrite(*ir.symbol, ir.pos, ir.value, ir.assignment)
	}
	return nil
}
