package emit

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// emitStmts lowers a block's statements to caller messages.
// Kinds are registered incrementally; unregistered kinds
// diagnose instead of silently dropping (4.4 completes the
// set).
func (b *builder) emitStmts(fc *fnCtx, block *ir.Block) []*wire.Msg {
	if block == nil {
		return nil
	}
	var out []*wire.Msg
	for _, s := range block.Stmts {
		out = append(out, b.emitStmt(fc, s)...)
	}
	return out
}

func (b *builder) emitStmt(fc *fnCtx, s *ir.Stmt) []*wire.Msg {
	if s == nil {
		return nil
	}
	switch s.Kind {
	case ir.StmtBlock:
		p := s.Payload.(*ir.BlockPayload)
		fc.pushScope()
		out := b.emitStmts(fc, p.Block)
		fc.popScope()
		return out
	case ir.StmtExpr:
		p := s.Payload.(*ir.ExprStmtPayload)
		return one(b.emitValueExpr(fc, p.Expr))
	case ir.StmtReturn:
		p := s.Payload.(*ir.ReturnPayload)
		if p.Value == nil {
			return one(stmtCaller(b.posString(s.Span), dialect.OpProcessCtlReturn.CallerName(), b.opcode(dialect.OpProcessCtlReturn, s.Span), nil, nil))
		}
		return one(stmtCaller(b.posString(s.Span), dialect.OpProcessCtlReturn.CallerName(), b.opcode(dialect.OpProcessCtlReturn, s.Span),
			[]*wire.Msg{b.emitValueExpr(fc, p.Value)}, nil))
	case ir.StmtVarDecl:
		return one(b.emitVarDecl(fc, s))
	}
	b.unsupported(s.Span, "statement kind %v emit lands in 4.4", s.Kind)
	return nil
}

// emitVarDecl encodes a local declaration (V1 lowerLocal):
// DefLocalVar(declaration pos, value-or-zero, boxed storage
// type ID) as a RetSub statement caller. The slot is declared
// after the initializer encodes (V1 bindLocal order, mirrored
// by lower's numbering).
func (b *builder) emitVarDecl(fc *fnCtx, s *ir.Stmt) *wire.Msg {
	p := s.Payload.(*ir.VarDeclPayload)
	declPos := b.posString(p.NameSpan)
	var value *wire.Msg
	typ := ir.TypeRef{Class: ir.TypeUnknown}
	if p.Declared != nil {
		typ = *p.Declared
	}
	if p.Init != nil {
		value = b.emitValueExpr(fc, p.Init)
		if p.Declared == nil && p.Init.HasType {
			typ = p.Init.Type
		}
	} else {
		value = b.zeroValue(typ)
	}
	fc.declareLocal(p.Name, declPos, p.Slot, p.NameSpan)
	tid := b.storageTypeID(typ)
	m := stmtCaller(b.posString(s.Span), dialect.OpDefLocalVar.CallerName(), b.opcode(dialect.OpDefLocalVar, s.Span),
		[]*wire.Msg{wire.VarValueString(declPos), value, wire.BoxedInt64Value(tid)}, nil)
	m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(dialect.RetSub))
	return m
}

func one(m *wire.Msg) []*wire.Msg {
	if m == nil {
		return nil
	}
	return []*wire.Msg{m}
}
