package emit

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/wire"
)

// emitMemberValue lowers member reads by recorded RefKind
// (exhaustive over the kinds that resolve in value position).
func (b *builder) emitMemberValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.MemberPayload)
	if !e.Ref.Validate() {
		b.unsupported(e.Span, "member %s without a valid Ref", p.Name)
		return wire.NewMsg(wire.MsgVarValue)
	}
	switch e.Ref.Kind {
	case sema.RefEnumValue:
		if pl, ok := e.Ref.Payload.(*sema.EnumValueRefPayload); ok {
			return b.emitEnumRefValue(e, pl)
		}
	case sema.RefProperty:
		if pl, ok := e.Ref.Payload.(*sema.PropertyRefPayload); ok {
			return b.emitPropertyValue(fc, e, p, pl)
		}
	case sema.RefEventValue:
		if pl, ok := e.Ref.Payload.(*sema.EventValueRefPayload); ok {
			if id, ok2 := b.eventIDForSymbol(pl.Target); ok2 {
				return wire.VarValueInt64(id)
			}
		}
		b.diag(RuleEmitMissingID, e.Span, "event value %s unresolved", p.Name)
		return wire.VarValueInt64(0)
	case sema.RefTupleField:
		if pl, ok := e.Ref.Payload.(*sema.TupleFieldRefPayload); ok {
			return b.emitTupleFieldRead(fc, e, p, pl)
		}
	case sema.RefGraphField:
		if pl, ok := e.Ref.Payload.(*sema.GraphFieldRefPayload); ok {
			return b.emitGraphFieldRead(fc, e, p, pl)
		}
	case sema.RefSelfField:
		if pl, ok := e.Ref.Payload.(*sema.SelfFieldRefPayload); ok {
			fpos := fc.fields[pl.Field]
			m := callerMsg(b.posString(e.Span), dialect.OpGetSelfGraphProperty.CallerName(), b.opcode(dialect.OpGetSelfGraphProperty, e.Span),
				[]*wire.Msg{wire.VarValueString(fpos)}, nil)
			return funcVal(m)
		}
	case sema.RefVectorAxis:
		if pl, ok := e.Ref.Payload.(*sema.VectorAxisRefPayload); ok {
			return b.emitVectorAxisRead(fc, e, p, pl)
		}
	case sema.RefFuncValue:
		if pl, ok := e.Ref.Payload.(*sema.FuncValueRefPayload); ok {
			var recv *wire.Msg
			if gp, isGP := p.Object.Payload.(*ir.GenericPostfixPayload); isGP {
				recv = b.emitValueExpr(fc, gp.Object)
			}
			return b.funcPointValueMsg(recv, pl.Target.Module, b.funcSlotOf(pl.Target, pl.Slot))
		}
	case sema.RefGraphRef:
		if pl, ok := e.Ref.Payload.(*sema.GraphRefPayload); ok {
			return wire.VarValueString(b.graphID(pl.Target.Module))
		}
	case sema.RefTypeName:
		return wire.BoxedInt64Value(b.typeLiteralID(e.Type))
	}
	b.unsupported(e.Span, "member %s RefKind %v emit unsupported", p.Name, e.Ref.Kind)
	return wire.NewMsg(wire.MsgVarValue)
}

func dotOrName(p *ir.MemberPayload) contract.Span {
	return p.DotSpan
}

func (b *builder) emitPropertyValue(fc *fnCtx, e *ir.Expr, p *ir.MemberPayload, pl *sema.PropertyRefPayload) *wire.Msg {
	pid, ok := b.propID(pl.Owner, pl.Member)
	if !ok {
		b.diag(RuleEmitMissingID, e.Span, "property %s.%s ID unresolved", pl.Owner.Name, pl.Member)
		return wire.NewMsg(wire.MsgVarValue)
	}
	if pl.Static {
		return wire.VarValueInt64(pid)
	}
	id, ok := b.apiID("", "GetReplicationData")
	if !ok {
		b.diag(RuleEmitMissingID, e.Span, "GetReplicationData API unresolved")
		return wire.NewMsg(wire.MsgVarValue)
	}
	host := b.emitValueExpr(fc, propertyHost(p.Object))
	m := callerMsg(b.posString(dotOrName(p)), "Invoke GetReplicationData", id,
		[]*wire.Msg{host, wire.VarValueInt64(pid)}, nil)
	return funcVal(m)
}

// propertyHost unwraps an entity-view postfix to its receiver.
func propertyHost(obj *ir.Expr) *ir.Expr {
	if gp, ok := obj.Payload.(*ir.GenericPostfixPayload); ok {
		return gp.Object
	}
	return obj
}

func (b *builder) emitTupleFieldRead(fc *fnCtx, e *ir.Expr, p *ir.MemberPayload, pl *sema.TupleFieldRefPayload) *wire.Msg {
	spec, ok := sema.CollectionABISpec(sema.FamilyList)
	if !ok {
		b.unsupported(e.Span, "tuple read spec missing")
		return wire.NewMsg(wire.MsgVarValue)
	}
	id, ok := b.apiID(spec.Library, spec.Read)
	if !ok {
		b.diag(RuleEmitMissingID, e.Span, "tuple read API %s unresolved", spec.Read)
		return wire.NewMsg(wire.MsgVarValue)
	}
	base := b.emitValueExpr(fc, p.Object)
	m := callerMsg(b.posString(dotOrName(p)), "Invoke "+spec.Read, id,
		[]*wire.Msg{base, wire.VarValueInt(int64(pl.Slot))}, nil)
	return funcVal(m)
}

func (b *builder) emitGraphFieldRead(fc *fnCtx, e *ir.Expr, p *ir.MemberPayload, pl *sema.GraphFieldRefPayload) *wire.Msg {
	recv := b.graphFieldReceiver(fc, p.Object)
	var gid, fpos string
	if pl.Editor {
		gid, fpos = b.editorGraphFieldIDs(fc, p, pl)
		if gid == "" {
			b.diag(RuleEmitMissingID, e.Span, "editor graph field %s unresolved", pl.Field)
			return wire.NewMsg(wire.MsgVarValue)
		}
	} else {
		gid = b.graphID(pl.Target.Module)
		if fm, ok := b.graphFields[pl.Target.Module]; ok {
			fpos = fm[pl.Field].pos
		}
		// Self-graph fields reached by type head carry the
		// current module as target; the index is keyed by it.
		if fpos == "" {
			if fm, ok := b.graphFields[fc.module]; ok {
				fpos = fm[pl.Field].pos
			}
		}
	}
	if fpos == "" {
		b.diag(RuleEmitMissingID, e.Span, "graph field %s position unresolved", pl.Field)
		return wire.NewMsg(wire.MsgVarValue)
	}
	pos := p.NameSpan
	if _, isPostfix := p.Object.Payload.(*ir.GenericPostfixPayload); isPostfix {
		pos = dotOrName(p)
	}
	m := callerMsg(b.posString(pos), dialect.OpGetGraphField.CallerName(), b.opcode(dialect.OpGetGraphField, e.Span),
		[]*wire.Msg{recv, wire.VarValueString(gid), wire.VarValueString(fpos)}, nil)
	return funcVal(m)
}

// editorGraphFieldIDs re-derives the stock registration IDs
// for an editor graph field (checker recorded resolution, not
// the strings — see GraphFieldRefPayload doc).
func (b *builder) editorGraphFieldIDs(fc *fnCtx, p *ir.MemberPayload, pl *sema.GraphFieldRefPayload) (string, string) {
	if b.deps.Editor == nil || b.deps.Reg == nil {
		return "", ""
	}
	local := ""
	if id, ok := p.Object.Payload.(*ir.IdentPayload); ok {
		local = id.Name
	}
	from := b.deps.Reg.SourceModule(fc.module)
	if ef, ok := b.deps.Reg.ResolveEditorGraphField(b.deps.Editor, from, local, pl.Field); ok {
		return ef.GraphID, ef.FieldID
	}
	return "", ""
}

// graphFieldReceiver: postfix hosts evaluate their receiver,
// alias/type heads read through the global entity (V1
// graphReceiver), everything else evaluates the object.
func (b *builder) graphFieldReceiver(fc *fnCtx, obj *ir.Expr) *wire.Msg {
	if gp, ok := obj.Payload.(*ir.GenericPostfixPayload); ok {
		return b.emitValueExpr(fc, gp.Object)
	}
	if obj.Kind == ir.ExprIdent {
		return funcVal(b.entityCaller(&ir.Expr{
			Kind: ir.ExprEntityRef, Span: obj.Span,
			Ref: sema.NewEntityRef(true),
		}))
	}
	return b.emitValueExpr(fc, obj)
}

func (b *builder) emitVectorAxisRead(fc *fnCtx, e *ir.Expr, p *ir.MemberPayload, pl *sema.VectorAxisRefPayload) *wire.Msg {
	spec, ok := sema.VectorABISpec(sema.ScalarType(pl.Carrier))
	if !ok {
		b.unsupported(e.Span, "no vector ABI for %s", pl.Carrier.Name())
		return wire.NewMsg(wire.MsgVarValue)
	}
	getter, ok := spec.AxisRead(pl.Axis)
	if !ok {
		b.unsupported(e.Span, "no axis getter for %s", pl.Axis)
		return wire.NewMsg(wire.MsgVarValue)
	}
	id, ok := b.apiID("Math.fcc", getter)
	if !ok {
		b.diag(RuleEmitMissingID, e.Span, "vector getter %s unresolved", getter)
		return wire.NewMsg(wire.MsgVarValue)
	}
	base := b.emitValueExpr(fc, p.Object)
	m := callerMsg(b.posString(dotOrName(p)), "Invoke "+getter, id, []*wire.Msg{base}, nil)
	if fid, ok := pinOf(dialect.BuiltinFloat); ok {
		m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(fid))
	}
	return funcVal(m)
}
