package compiler

import (
	"strconv"

	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/syntax"
)

type branchSyntax struct {
	condition, block *syntax.Node
	pos              string
}

type controlSyntax struct {
	kind  irpkg.ControlKind
	rule  string
	pos   string
	arms  []branchSyntax
	args  []*syntax.Node
	names []*syntax.Node
	body  *syntax.Node
}

func (c *graphCtx) controlAST(n *syntax.Node) (controlSyntax, bool) {
	s := controlSyntax{pos: c.pos(tokAt(n)), rule: n.Kind.String()}
	switch n.Kind {
	case syntax.KindIfStmt:
		s.kind = irpkg.BranchControl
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
		s.kind = irpkg.WhileControl
		s.args = findChildren(findChild(n, syntax.KindExpressionStmt), syntax.KindExpression)
	case syntax.KindForStmt:
		f := findChild(findChild(n, syntax.KindForExpressionStmt), syntax.KindForExpression)
		clause := findChild(f, syntax.KindForClause)
		if clause != nil {
			s.kind = irpkg.IndexControl
		} else {
			s.kind = irpkg.RangeControl
			clause = findChild(f, syntax.KindRangeClause)
		}
		s.args = findChildren(clause, syntax.KindExpression)
		s.names = findChildren(clause, syntax.KindQualifiedIdent)
	}
	s.body = findChild(n, syntax.KindCodeBlock)
	return s, s.body != nil && len(s.args) > 0
}

func (c *graphCtx) bindControlStatement(s controlSyntax) *irpkg.ControlIR {
	if s.kind == irpkg.BranchControl {
		return c.bindBranches(s)
	}
	ir, ok := c.bindControl(s)
	ir.Valid = ok
	if !ok {
		c.unres("control-binding:" + s.rule + ":" + s.pos)
	} else {
		c.commitOutputs(ir.Values...)
	}
	ir.Body = c.bindLoopBody(ir.Vars, s.body)
	return &ir
}

func (c *graphCtx) bindControl(s controlSyntax) (irpkg.ControlIR, bool) {
	ir := irpkg.ControlIR{Kind: s.kind, Pos: s.pos}
	read := func(n *syntax.Node, index bool) bool {
		v, ok := c.bindAfter(ir.Values, n, "")
		if !ok || (index && !loopIndexType(v.Typ)) {
			return false
		}
		ir.Values = append(ir.Values, v)
		return true
	}
	addVar := func(q *syntax.Node, typ syntax.SourceType) {
		ir.Vars = append(ir.Vars, irpkg.ValueSymbol{Kind: irpkg.LocalSlot, Name: identOf(q), Source: typ, Position: c.pos(tokAt(q))})
	}
	switch s.kind {
	case irpkg.WhileControl:
		if len(s.args) != 1 || !read(s.args[0], false) {
			return ir, false
		}
	case irpkg.IndexControl:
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
			ir.Values = append(ir.Values, irpkg.TypedOperand{Literal: strconv.FormatInt(step, 10), Typ: "int"})
		}
	case irpkg.RangeControl:
		if len(s.names) != 2 || len(s.args) != 1 {
			return ir, false
		}
		bound := read(s.args[0], false)
		var typ syntax.SourceType
		if bound {
			typ = ir.Values[0].Source
			if typ.Text == "" {
				typ = syntax.SourceType{Text: ir.Values[0].Typ, File: c.file}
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

func (c *graphCtx) bindBranches(s controlSyntax) *irpkg.ControlIR {
	ir := &irpkg.ControlIR{Kind: irpkg.BranchControl, Pos: s.pos, Valid: true}
	for _, arm := range s.arms {
		condition := irpkg.TypedOperand{Typ: "bool", Literal: "true"}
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
			ir.Valid = false
		}
		ir.Arms = append(ir.Arms, irpkg.BranchIR{Condition: condition, Body: c.bindBlock(arm.block), Pos: arm.pos, Valid: valid})
	}
	return ir
}

func (c *graphCtx) lowerBranches(ir irpkg.ControlIR) *wire.Msg {
	var values, bodies []*wire.Msg
	valid := ir.Valid
	for _, arm := range ir.Arms {
		body := c.lowerBlock(arm.Body)
		if !arm.Valid {
			continue
		}
		condition := c.lowerOperand(arm.Condition)
		if condition == nil {
			c.unres("control-operand:" + arm.Pos)
			valid = false
			continue
		}
		values = append(values, condition)
		bodies = append(bodies, caller(arm.Pos, "CodeBlock", opCodeBlock, []*wire.Msg{listVal(nil)}, body))
	}
	if !valid {
		return nil
	}
	return statementCaller(ir.Pos, "Invoke ProcessCtlIf", opProcessCtlIf, values, bodies)
}

func (c *graphCtx) lowerControl(ir irpkg.ControlIR) *wire.Msg {
	if ir.Kind == irpkg.BranchControl {
		return c.lowerBranches(ir)
	}
	body := c.lowerBlock(ir.Body)
	if !ir.Valid {
		return nil
	}
	var values []*wire.Msg
	for _, op := range ir.Values {
		v := c.lowerOperand(op)
		if v == nil {
			c.unres("control-operand:" + ir.Pos)
			return nil
		}
		values = append(values, v)
	}
	operands := make([]*wire.Msg, 0, len(ir.Vars)+len(values))
	for _, v := range ir.Vars {
		operands = append(operands, strVal(v.Position))
	}
	operands = append(operands, values...)
	switch ir.Kind {
	case irpkg.WhileControl:
		return statementCaller(ir.Pos, "Invoke ProcessCtlWhile", opProcessCtlWhile, operands, body)
	case irpkg.IndexControl:
		return statementCaller(ir.Pos, "Invoke ProcessCtlForIndex", opProcessCtlForIndex, operands, body)
	case irpkg.RangeControl:
		return statementCaller(ir.Pos, "Invoke ProcessCtlForLoopRange", opProcessCtlForRange, operands, body)
	}
	return nil
}

func (c *graphCtx) bindLoopBody(vars []irpkg.ValueSymbol, body *syntax.Node) irpkg.Block {
	parent, slot := c.scope, c.nextSlot
	c.scope = irpkg.NewScope(parent)
	c.loopDepth++
	defer func() {
		c.loopDepth--
		c.scope, c.nextSlot = parent, slot
	}()
	for _, v := range vars {
		c.declareTypedSlot(v.Name, v.Source, v.Position)
	}
	return c.bindBlockFrom(body, slot)
}

func statementCaller(pos, name string, op uint64, ops, body []*wire.Msg) *wire.Msg {
	m := caller(pos, name, op, ops, body)
	m.V[wire.FuncCallerFieldReturnType] = v64(retSub)
	return m
}

// Opcode constants live in opcodes.go.
