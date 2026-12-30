package emit

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

func (b *builder) emitStmts(fc *fnCtx, block *ir.Block) []*wire.Msg {
	if block == nil {
		return nil
	}
	out := make([]*wire.Msg, 0, len(block.Stmts))
	for _, s := range block.Stmts {
		out = append(out, b.emitStmt(fc, s)...)
	}
	return out
}

// emitScoped emits statements in a child decl scope with the
// slot tracker restored afterwards (sibling blocks reuse slot
// numbering, mirroring lower's frame recycling).
func (b *builder) emitScoped(fc *fnCtx, stmts []*ir.Stmt) []*wire.Msg {
	saved := fc.nextSlot
	fc.pushScope()
	out := make([]*wire.Msg, 0, len(stmts))
	for _, s := range stmts {
		out = append(out, b.emitStmt(fc, s)...)
	}
	fc.popScope()
	fc.nextSlot = saved
	return out
}

func (b *builder) emitStmt(fc *fnCtx, s *ir.Stmt) []*wire.Msg {
	if s == nil {
		return nil
	}
	switch s.Kind {
	case ir.StmtReturn:
		p := s.Payload.(*ir.ReturnPayload)
		v := wire.NewMsg(wire.MsgVarValue)
		if p.Value != nil {
			v = b.emitValueExpr(fc, p.Value)
		}
		return one(callerMsg(b.posString(s.Span), dialect.OpProcessCtlReturn.CallerName(), b.opcode(dialect.OpProcessCtlReturn, s.Span), []*wire.Msg{v}, nil))
	case ir.StmtVarDecl:
		return one(b.emitVarDecl(fc, s))
	case ir.StmtAssign:
		p := s.Payload.(*ir.AssignPayload)
		return b.emitAssignOp(fc, s.Span, p.Target, p.Op, p.Value)
	case ir.StmtSelfModify:
		p := s.Payload.(*ir.SelfModifyPayload)
		op := ir.AssignOpAdd
		if !p.Inc {
			op = ir.AssignOpSub
		}
		oneLit := &ir.Expr{
			Kind: ir.ExprLiteral, Span: s.Span, Type: scalarType(dialect.BuiltinInt), HasType: true,
			Payload: &ir.LiteralPayload{
				Text:  "1",
				Value: dialect.IntLiteralOf(1),
			},
		}
		return b.emitAssignOp(fc, s.Span, p.Target, op, oneLit)
	case ir.StmtFuncPointAssign:
		p := s.Payload.(*ir.FuncPointAssignPayload)
		if af, ok := p.Value.Payload.(*ir.AnonFuncPayload); ok && af.Func != nil {
			b.registerAnon(fc, af.Func)
		}
		return nil
	case ir.StmtIf:
		p := s.Payload.(*ir.IfPayload)
		return one(b.emitIf(fc, s.Span, p))
	case ir.StmtWhile:
		p := s.Payload.(*ir.WhilePayload)
		params := []*wire.Msg{b.emitValueExpr(fc, p.Cond)}
		subs := b.emitScoped(fc, p.Body.Stmts)
		return one(b.statementCallerByOp(s.Span, dialect.OpProcessCtlWhile, params, subs))
	case ir.StmtFor:
		return one(b.emitFor(fc, s))
	case ir.StmtSwitch:
		return b.emitSwitch(fc, s)
	case ir.StmtBreak:
		return one(b.statementCallerByOp(s.Span, dialect.OpProcessCtlBreak, nil, nil))
	case ir.StmtContinue:
		return one(b.statementCallerByOp(s.Span, dialect.OpProcessCtlContinue, nil, nil))
	case ir.StmtBlock:
		p := s.Payload.(*ir.BlockPayload)
		return b.emitScoped(fc, p.Block.Stmts)
	case ir.StmtExpr:
		p := s.Payload.(*ir.ExprStmtPayload)
		if p.Expr != nil && p.Expr.Kind == ir.ExprCall {
			return one(b.emitCall(fc, s.Span, p.Expr, true))
		}
		b.unsupported(s.Span, "expr-stmt kind %v unsupported", p.Expr.Kind)
		return nil
	case ir.StmtCall:
		p := s.Payload.(*ir.CallStmtPayload)
		return one(b.emitCall(fc, s.Span, p.Call, true))
	default:
		b.unsupported(s.Span, "stmt kind %v unsupported", s.Kind)
		return nil
	}
}

// emitVarDecl encodes a local declaration (V1 lowerLocal):
// DefLocalVar(declaration pos, value-or-zero, boxed storage
// type ID) as a RetSub statement caller. The initializer
// encodes (committing out-vars) before the slot declares.
func (b *builder) emitVarDecl(fc *fnCtx, s *ir.Stmt) *wire.Msg {
	p := s.Payload.(*ir.VarDeclPayload)
	pos := b.posString(p.NameSpan)
	if pos == "" {
		pos = b.posString(s.Span)
	}
	slotType := ir.TypeRef{Class: ir.TypeUnknown}
	if p.Declared != nil {
		slotType = *p.Declared
	} else if p.Init != nil {
		slotType = p.Init.Type
		for {
			gp, ok := p.Init.Payload.(*ir.GenericPostfixPayload)
			if !ok || gp.Object == nil || !gp.Object.HasType {
				break
			}
			slotType = gp.Object.Type
			break
		}
	}
	// Locals always carry a value: carrier zero when no
	// initializer (tuple-typed locals zero to the empty
	// VarValue via zeroValue's unknown-carrier path —
	// declared defaults materialize only through tuple
	// literals, stock probe G16).
	init := b.zeroValue(slotType)
	// Init-first slot order (out-vars in the initializer
	// take earlier slots); pending marks this declaration
	// so anon funcs registered inside the initializer base
	// their params after it (registerAnon).
	fc.pending++
	if p.Init != nil {
		init = b.emitValueExpr(fc, p.Init)
	}
	fc.declareLocal(p.Name, pos, p.Slot, p.NameSpan)
	fc.pending--
	typeInfo := wire.BoxedInt64Value(0)
	if tid, ok := b.storageTypeIDOK(slotType); ok {
		if tid != 0 {
			typeInfo = wire.BoxedInt64Value(tid)
		}
	} else if typePresent(slotType) {
		b.diag(RuleEmitMissingID, p.NameSpan, "local decl %s unresolved storage type ID", p.Name)
	}
	callerSpan := p.NameSpan
	if b.posString(callerSpan) == "" {
		callerSpan = s.Span
	}
	return statementCaller(b.posString(callerSpan), dialect.OpDefLocalVar.CallerName(), b.opcode(dialect.OpDefLocalVar, s.Span),
		[]*wire.Msg{wire.VarValueString(pos), init, typeInfo}, nil)
}

type ifArm struct {
	cond     *ir.Expr // nil = else arm
	body     *ir.Block
	pos      contract.Span // else-arm CodeBlock f1 (else keyword)
	condSpan contract.Span // cond-arm CodeBlock f1 (full cond span incl. parens)
}

func (b *builder) emitIfArms(fc *fnCtx, span contract.Span, arms []ifArm) *wire.Msg {
	var params, subs []*wire.Msg
	for _, a := range arms {
		if a.cond != nil {
			params = append(params, b.emitValueExpr(fc, a.cond))
		} else {
			params = append(params, wire.VarValueBool(true))
		}
		posSpan := a.pos
		if a.cond != nil {
			posSpan = a.condSpan
			if b.posString(posSpan) == "" {
				posSpan = a.cond.Span
			}
		}
		if b.posString(posSpan) == "" && a.body != nil {
			posSpan = a.body.Span
		}
		subs = append(subs, b.emitCodeBlock(fc, a.body, posSpan))
	}
	return b.statementCallerByOp(span, dialect.OpProcessCtlIf, params, subs)
}

func (b *builder) emitIf(fc *fnCtx, span contract.Span, p *ir.IfPayload) *wire.Msg {
	arms := []ifArm{{cond: p.Cond, body: p.Then, condSpan: p.CondSpan}}
	els := p.Else
	elseSpan := p.ElseSpan
	for els != nil && els.Kind == ir.StmtIf {
		ep := els.Payload.(*ir.IfPayload)
		arms = append(arms, ifArm{cond: ep.Cond, body: ep.Then, condSpan: ep.CondSpan})
		elseSpan = ep.ElseSpan
		els = ep.Else
	}
	if els != nil {
		if bp, ok := els.Payload.(*ir.BlockPayload); ok {
			arms = append(arms, ifArm{cond: nil, body: bp.Block, pos: elseSpan})
		} else {
			arms = append(arms, ifArm{cond: nil, body: &ir.Block{Stmts: []*ir.Stmt{els}}, pos: elseSpan})
		}
	}
	return b.emitIfArms(fc, span, arms)
}

// emitSwitch emits the stock switch shape (probe
// 2026-12-30): the subject evaluates once into a DefLocalVar
// capture slot named for the switch statement span, then one
// ProcessCtlIf carries a Compare (selector 5) per case plus
// the default Bool arm, with one CodeBlock per clause in
// source order. An empty switch emits only the capture.
func (b *builder) emitSwitch(fc *fnCtx, s *ir.Stmt) []*wire.Msg {
	p := s.Payload.(*ir.SwitchPayload)
	pos := b.posString(s.Span)
	slot := p.SubjectSlot
	if slot < 0 {
		slot = fc.nextSlot
	}
	fc.declareLocal("$switch", pos, slot, s.Span)
	typeInfo := wire.BoxedInt64Value(0)
	if tid, ok := b.storageTypeIDOK(p.Subject.Type); ok && tid != 0 {
		typeInfo = wire.BoxedInt64Value(tid)
	} else if typePresent(p.Subject.Type) {
		b.diag(RuleEmitMissingID, s.Span, "switch subject %s unresolved storage type ID", pos)
	}
	capture := b.statementCallerByOp(s.Span, dialect.OpDefLocalVar,
		[]*wire.Msg{wire.VarValueString(pos), b.emitValueExpr(fc, p.Subject), typeInfo}, nil)
	if len(p.Clauses) == 0 {
		return one(capture)
	}
	arms := []ifArm{}
	for _, c := range p.Clauses {
		if c.IsDefault || c.Value == nil {
			arms = append(arms, ifArm{cond: nil, body: c.Body, pos: c.Span})
			continue
		}
		left := &ir.Expr{
			Kind: ir.ExprIdent, Span: c.Span,
			Type: p.Subject.Type, HasType: p.Subject.HasType,
			Payload: &ir.IdentPayload{Name: "$switch", LocalSlot: slot},
		}
		eq := &ir.Expr{
			Kind: ir.ExprBinary, Span: c.Value.Span,
			Type: scalarType(dialect.BuiltinBool), HasType: true,
			Payload: &ir.BinaryPayload{Op: ir.OpEq, Left: left, Right: c.Value, OpSpan: c.Value.Span},
		}
		arms = append(arms, ifArm{cond: eq, body: c.Body, condSpan: c.Span})
	}
	return []*wire.Msg{capture, b.emitIfArms(fc, s.Span, arms)}
}

func (b *builder) emitCodeBlock(fc *fnCtx, blk *ir.Block, posSpan contract.Span) *wire.Msg {
	var body []*wire.Msg
	if blk != nil {
		body = b.emitScoped(fc, blk.Stmts)
	}
	params := []*wire.Msg{listVal(nil)}
	m := callerMsg(b.posString(posSpan), dialect.OpCodeBlock.CallerName(), b.opcode(dialect.OpCodeBlock, posSpan), params, body)
	return m
}

func (b *builder) emitFor(fc *fnCtx, s *ir.Stmt) *wire.Msg {
	p := s.Payload.(*ir.ForPayload)
	if p.Range != nil {
		r := p.Range
		iter := b.emitValueExpr(fc, r.Collection)
		saved := fc.nextSlot
		fc.pushScope()
		kPos := b.posString(r.KeySpan)
		if kPos == "" {
			kPos = b.posString(s.Span)
		}
		vPos := b.posString(r.ValSpan)
		if vPos == "" {
			vPos = b.posString(s.Span)
		}
		if r.Key != "" {
			fc.declareLocal(r.Key, kPos, r.KeySlot, r.KeySpan)
		}
		if r.Value != "" {
			fc.declareLocal(r.Value, vPos, r.ValueSlot, r.ValSpan)
		}
		body := b.emitStmts(fc, p.Body)
		fc.popScope()
		fc.nextSlot = saved
		return b.statementCallerByOp(s.Span, dialect.OpProcessCtlForRange,
			[]*wire.Msg{wire.VarValueString(kPos), wire.VarValueString(vPos), iter}, body)
	}
	if p.Clause == nil {
		b.unsupported(s.Span, "for without clause")
		return nil
	}
	cl := p.Clause
	// Header operands emit first (their out-var slots come
	// before the loop variable's, mirroring lower), then the
	// iter slot is declared for the body; the tracker
	// restores to the post-header position so header out
	// vars keep their slots after the loop (stock probe
	// 2026-12-30).
	start := b.emitValueExpr(fc, cl.Start)
	end := b.emitValueExpr(fc, cl.End)
	var step *wire.Msg
	if cl.Step != nil {
		step = b.emitValueExpr(fc, cl.Step)
	}
	saved := fc.nextSlot
	fc.pushScope()
	iPos := b.posString(cl.VarSpan)
	if iPos == "" {
		iPos = b.posString(s.Span)
	}
	fc.declareLocal(cl.Var, iPos, cl.IterSlot, cl.VarSpan)
	if cl.Step == nil {
		b.unsupported(s.Span, "numeric-for implicit step needs lower synthesis")
		fc.popScope()
		fc.nextSlot = saved
		return nil
	}
	body := b.emitStmts(fc, p.Body)
	fc.popScope()
	fc.nextSlot = saved
	return b.statementCallerByOp(s.Span, dialect.OpProcessCtlForIndex,
		[]*wire.Msg{wire.VarValueString(iPos), start, end, step}, body)
}

func one(m *wire.Msg) []*wire.Msg {
	if m == nil {
		return nil
	}
	return []*wire.Msg{m}
}
