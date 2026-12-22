package compiler

import (
	"strconv"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/syntax"
)

type controlKind uint8

const (
	branchControl controlKind = iota + 1
	whileControl
	indexControl
	rangeControl
)

type branchSyntax struct {
	condition, block *syntax.Node
	pos              string
}

type controlSyntax struct {
	kind  controlKind
	rule  string
	pos   string
	arms  []branchSyntax
	args  []*syntax.Node
	names []*syntax.Node
	body  *syntax.Node
}

type controlIR struct {
	kind   controlKind
	pos    string
	values []typedOperand
	vars   []valueSymbol
	body   blockIR
	arms   []branchIR
	valid  bool
}

type branchIR struct {
	condition typedOperand
	body      blockIR
	pos       string
	valid     bool
}

func (c *graphCtx) controlAST(n *syntax.Node) (controlSyntax, bool) {
	s := controlSyntax{pos: c.pos(tokAt(n)), rule: n.Kind.String()}
	switch n.Kind {
	case syntax.KindIfStmt:
		s.kind = branchControl
		for _, branch := range n.Children {
			switch branch.Kind {
			case syntax.KindElseIfBranchStmt:
				branch = findChild(branch, syntax.KindIfBranchStmt)
				fallthrough
			case syntax.KindIfBranchStmt:
				p := findChild(findChild(branch, syntax.KindExpressionStmt), syntax.KindExpression)
				s.arms = append(s.arms, branchSyntax{p, findChild(branch, syntax.KindCodeBlock), c.pos(tokAt(p))})
			case syntax.KindElseBranchStmt:
				s.arms = append(s.arms, branchSyntax{nil, findChild(branch, syntax.KindCodeBlock), c.pos(tokAt(branch))})
			}
		}
		return s, len(s.arms) != 0 && s.arms[0].condition != nil
	case syntax.KindWhileStmt:
		s.kind = whileControl
		s.args = findChildren(findChild(n, syntax.KindExpressionStmt), syntax.KindExpression)
	case syntax.KindForStmt:
		f := findChild(findChild(n, syntax.KindForExpressionStmt), syntax.KindForExpression)
		clause := findChild(f, syntax.KindForClause)
		if clause != nil {
			s.kind = indexControl
		} else {
			s.kind = rangeControl
			clause = findChild(f, syntax.KindRangeClause)
		}
		s.args = findChildren(clause, syntax.KindExpression)
		s.names = findChildren(clause, syntax.KindQualifiedIdent)
	}
	s.body = findChild(n, syntax.KindCodeBlock)
	return s, s.body != nil && len(s.args) > 0
}

func (c *graphCtx) bindControlStatement(s controlSyntax) *controlIR {
	if s.kind == branchControl {
		return c.bindBranches(s)
	}
	ir, ok := c.bindControl(s)
	ir.valid = ok
	if !ok {
		c.unres("control-binding:" + s.rule + ":" + s.pos)
	} else {
		c.commitOutputs(ir.values...)
	}
	ir.body = c.bindLoopBody(ir.vars, s.body)
	return &ir
}

func (c *graphCtx) bindControl(s controlSyntax) (controlIR, bool) {
	ir := controlIR{kind: s.kind, pos: s.pos}
	read := func(n *syntax.Node, index bool) bool {
		v, ok := c.bindAfter(ir.values, n, "")
		if !ok || (index && !loopIndexType(v.typ)) {
			return false
		}
		ir.values = append(ir.values, v)
		return true
	}
	addVar := func(q *syntax.Node, typ syntax.SourceType) {
		ir.vars = append(ir.vars, valueSymbol{kind: localSlot, name: identOf(q), source: typ, position: c.pos(tokAt(q))})
	}
	switch s.kind {
	case whileControl:
		if len(s.args) != 1 || !read(s.args[0], false) {
			return ir, false
		}
	case indexControl:
		if len(s.names) != 1 || (len(s.args) != 2 && len(s.args) != 3) {
			return ir, false
		}
		addVar(s.names[0], syntax.SourceType{Text: "int", File: c.file})
		for _, arg := range s.args {
			if !read(arg, true) {
				return ir, false
			}
		}
		if len(s.args) == 2 {
			a, ae := strconv.ParseInt(literalOnly(s.args[0]), 10, 64)
			b, be := strconv.ParseInt(literalOnly(s.args[1]), 10, 64)
			if ae != nil || be != nil {
				return ir, false
			}
			step := int64(1)
			if a > b {
				step = -1
			}
			ir.values = append(ir.values, typedOperand{literal: strconv.FormatInt(step, 10), typ: "int"})
		}
	case rangeControl:
		if len(s.names) != 2 || len(s.args) != 1 {
			return ir, false
		}
		bound := read(s.args[0], false)
		var typ syntax.SourceType
		if bound {
			typ = ir.values[0].source
			if typ.Text == "" {
				typ = syntax.SourceType{Text: ir.values[0].typ, File: c.file}
			}
		}
		_, key, element, iterable := typ.Collection()
		addVar(s.names[0], key)
		addVar(s.names[1], element)
		return ir, iterable
	default:
		return ir, false
	}
	return ir, true
}

func (c *graphCtx) bindBranches(s controlSyntax) *controlIR {
	ir := &controlIR{kind: branchControl, pos: s.pos, valid: true}
	for _, arm := range s.arms {
		condition := typedOperand{typ: "bool", literal: "true"}
		valid := arm.block != nil
		if arm.condition != nil {
			guard, ok := c.bindOperand(arm.condition)
			if ok {
				condition = guard
				c.commitOutputs(guard)
			} else {
				valid = false
			}
		}
		if !valid {
			c.unres("control-binding:ifStmt:" + arm.pos)
			ir.valid = false
		}
		ir.arms = append(ir.arms, branchIR{condition, c.bindBlock(arm.block), arm.pos, valid})
	}
	return ir
}

func (c *graphCtx) lowerBranches(ir controlIR) *wire.Msg {
	var values, bodies []*wire.Msg
	valid := ir.valid
	for _, arm := range ir.arms {
		body := c.lowerBlock(arm.body)
		if !arm.valid {
			continue
		}
		condition := c.lowerOperand(arm.condition)
		if condition == nil {
			c.unres("control-operand:" + arm.pos)
			valid = false
			continue
		}
		values = append(values, condition)
		bodies = append(bodies, caller(arm.pos, "CodeBlock", opCodeBlock, []*wire.Msg{listVal(nil)}, body))
	}
	if !valid {
		return nil
	}
	return statementCaller(ir.pos, "Invoke ProcessCtlIf", opProcessCtlIf, values, bodies)
}

func (c *graphCtx) lowerControl(ir controlIR) *wire.Msg {
	if ir.kind == branchControl {
		return c.lowerBranches(ir)
	}
	body := c.lowerBlock(ir.body)
	if !ir.valid {
		return nil
	}
	var values []*wire.Msg
	for _, op := range ir.values {
		v := c.lowerOperand(op)
		if v == nil {
			c.unres("control-operand:" + ir.pos)
			return nil
		}
		values = append(values, v)
	}
	operands := make([]*wire.Msg, 0, len(ir.vars)+len(values))
	for _, v := range ir.vars {
		operands = append(operands, strVal(v.position))
	}
	operands = append(operands, values...)
	switch ir.kind {
	case whileControl:
		return statementCaller(ir.pos, "Invoke ProcessCtlWhile", opProcessCtlWhile, operands, body)
	case indexControl:
		return statementCaller(ir.pos, "Invoke ProcessCtlForIndex", opProcessCtlForIndex, operands, body)
	case rangeControl:
		return statementCaller(ir.pos, "Invoke ProcessCtlForLoopRange", opProcessCtlForRange, operands, body)
	}
	return nil
}

func (c *graphCtx) bindLoopBody(vars []valueSymbol, body *syntax.Node) blockIR {
	parent, slot := c.scope, c.nextSlot
	c.scope = newValueScope(parent)
	c.loopDepth++
	defer func() {
		c.loopDepth--
		c.scope, c.nextSlot = parent, slot
	}()
	for _, v := range vars {
		c.declareTypedSlot(v.name, v.source, v.position)
	}
	return c.bindBlockFrom(body, slot)
}

func statementCaller(pos, name string, op uint64, ops, body []*wire.Msg) *wire.Msg {
	m := caller(pos, name, op, ops, body)
	m.V[wire.FuncCallerFieldReturnType] = v64(retSub)
	return m
}

// Opcode constants live in opcodes.go.
