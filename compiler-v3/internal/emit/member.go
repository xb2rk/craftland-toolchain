package emit

import (
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/wire"
)

func (b *builder) emitMemberValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.MemberPayload)
	if e.HasRef {
		switch e.Ref.Kind {
		case sema.RefEnumValue:
			return b.emitEnumRefValue(e, e.Ref)
		case sema.RefPropertyValue:
			pid, ok := b.refPropID(e.Ref, p.Name)
			if !ok {
				b.unsupported(e.Span, "unsupported emit expr member %s.%s (property value ID unresolved)", e.Ref.Component, p.Name)
				return wire.NewMsg(map[int][]any{})
			}
			return wire.VarValueInt64(pid)
		case sema.RefPropertyRead:
			pid, ok := b.refPropID(e.Ref, p.Name)
			if !ok {
				b.unsupported(e.Span, "unsupported emit expr member %s.%s (property ID unresolved)", e.Ref.Component, p.Name)
				return wire.NewMsg(map[int][]any{})
			}
			id, ok := b.apiID("", "GetReplicationData")
			if !ok {
				b.unsupported(e.Span, "unsupported emit expr member %s.%s (property getter unresolved)", e.Ref.Component, p.Name)
				return wire.NewMsg(map[int][]any{})
			}
			host := b.emitValueExpr(fc, b.propertyHost(p.Object))
			return wire.FuncVal(stmtCaller(dotOrName(p), "Invoke GetReplicationData", id, []*wire.Msg{host, wire.VarValueInt64(pid)}, nil))
		case sema.RefEventValue:
			if e.Ref.HasID {
				return wire.VarValueInt64(e.Ref.ID)
			}
			if id, ok := b.allocEventID(p.Name); ok {
				return wire.VarValueInt64(id)
			}
			b.unsupported(e.Span, "unsupported emit expr member %s (event ID unresolved)", p.Name)
			return wire.NewMsg(map[int][]any{})
		case sema.RefTupleField:
			spec, ok := dialect.CollectionSpecOf(dialect.BuiltinList)
			if !ok {
				b.unsupported(e.Span, "unsupported emit expr member %s (tuple read spec missing)", p.Name)
				return wire.NewMsg(map[int][]any{})
			}
			id, ok := b.apiID(spec.Lib, spec.Read)
			if !ok {
				b.unsupported(e.Span, "unsupported emit expr member %s (tuple read API unresolved)", p.Name)
				return wire.NewMsg(map[int][]any{})
			}
			base := b.emitValueExpr(fc, p.Object)
			return wire.FuncVal(stmtCaller(dotOrName(p), "Invoke "+spec.Read, id, []*wire.Msg{base, wire.VarValueInt(int64(e.Ref.Slot))}, nil))
		case sema.RefGraphField:
			recv := b.graphFieldReceiver(fc, p.Object, dotOrName(p))
			fpos := b.graphFieldOperand(e.Ref, p.Name)
			if fpos == "" {
				b.unsupported(e.Span, "unsupported emit expr member %s (graph field pos unresolved)", p.Name)
				return wire.NewMsg(map[int][]any{})
			}
			// f1 position: postfix receivers key on the dot token,
			// static alias fields on the member name token.
			pos := p.NameSpan
			if _, isPostfix := p.Object.Payload.(*ir.GenericPostfixPayload); isPostfix {
				pos = dotOrName(p)
			}
			return wire.FuncVal(stmtCaller(pos, "Invoke GetGraphProperty", b.opcode(dialect.OpGetGraphField), []*wire.Msg{recv, wire.VarValueString(b.graphIDFor(e.Ref.Module, e.Ref.Graph)), wire.VarValueString(fpos)}, nil))
		case sema.RefVectorAxis:
			spec, ok := dialect.VectorABIOf(e.Ref.VectorHead)
			if !ok {
				b.unsupported(e.Span, "unsupported emit expr member %s (no vector ABI for %s)", p.Name, e.Ref.VectorHead.Name())
				return wire.NewMsg(map[int][]any{})
			}
			getter := spec.Read[e.Ref.Axis]
			id, ok := b.apiID("Math.fcc", getter)
			if !ok {
				b.unsupported(e.Span, "unsupported emit expr member %s (vector getter %s unresolved)", p.Name, getter)
				return wire.NewMsg(map[int][]any{})
			}
			base := b.emitValueExpr(fc, p.Object)
			m := stmtCaller(dotOrName(p), "Invoke "+getter, id, []*wire.Msg{base}, nil)
			if fid, ok := b.mirrorTypeID("float"); ok {
				m.V[wire.FuncCallerFieldReturnType] = wire.V64(fid)
			}
			return wire.FuncVal(m)
		case sema.RefFuncValue:
			if fi, ok := b.graphFuncs[e.Ref.Module][e.Ref.FuncName]; ok {
				var recv *wire.Msg
				if gp, isGP := p.Object.Payload.(*ir.GenericPostfixPayload); isGP {
					recv = b.emitValueExpr(fc, gp.Object)
				}
				return b.funcPointValueMsg(recv, fi.module, fi.slot)
			}
			b.unsupported(e.Span, "unsupported emit expr member %s (funcpoint slot unresolved)", p.Name)
			return wire.NewMsg(map[int][]any{})
		case sema.RefGraphRef:
			return wire.VarValueString(b.graphIDFor(e.Ref.Module, e.Ref.Graph))
		case sema.RefTypeName:
			return wire.BoxedInt64Value(b.typeLiteralID(e.Type))
		}
	}
	// Fallback (hand-built IR without refs): postfix property shape.
	if recvExpr, comp, ok := propertyTarget(p); ok {
		if pid, ok2 := b.propertyID(comp, p.Name); ok2 {
			if id, ok3 := b.apiID("", "GetReplicationData"); ok3 {
				host := b.emitValueExpr(fc, recvExpr)
				return wire.FuncVal(stmtCaller(dotOrName(p), "Invoke GetReplicationData", id, []*wire.Msg{host, wire.VarValueInt64(pid)}, nil))
			}
		}
	}
	b.unsupported(e.Span, "unsupported emit expr member %s", p.Name)
	return wire.NewMsg(map[int][]any{})
}

func (b *builder) emitEnumRefValue(e *ir.Expr, ref sema.Ref) *wire.Msg {
	if ref.EnumString {
		text := unquoteString(ref.EnumText)
		// Entity-element enums encode string values as entity
		// references (V1 EnumWireValue), not plain strings.
		if b.enumElementIsEntity(e.Type) {
			return wire.NewMsg(map[int][]any{wire.VarValueFieldEntityRefValue: wire.S1(text)})
		}
		return wire.VarValueString(text)
	}
	if strings.HasPrefix(ref.EnumText, "#") {
		if v, ok := parseColorLiteral(ref.EnumText); ok {
			return wire.VarValueInt(v)
		}
	}
	n, ok := parseEnumIntText(ref.EnumText)
	if !ok {
		b.unsupported(e.Span, "unsupported emit expr member %s.%s (undecodable enum value)", ref.EnumType, ref.EnumText)
		return wire.NewMsg(map[int][]any{})
	}
	if ref.EnumBoxed {
		return wire.VarValueInt64(uint64(n))
	}
	return wire.VarValueInt(n)
}

func parseEnumIntText(text string) (int64, bool) {
	return parseIntLiteral(strings.TrimSpace(text), false)
}

func (b *builder) refPropID(ref sema.Ref, member string) (uint64, bool) {
	if ref.HasID {
		return ref.ID, true
	}
	return b.allocPropID(ref.Component, member)
}

func dotOrName(p *ir.MemberPayload) contract.Span {
	if posString(p.DotSpan) != "" {
		return p.DotSpan
	}
	return p.NameSpan
}

// propertyHost unwraps a generic-postfix object to its host operand.

func (b *builder) propertyHost(object *ir.Expr) *ir.Expr {
	if gp, ok := object.Payload.(*ir.GenericPostfixPayload); ok {
		return gp.Object
	}
	return object
}

// propertyTarget recognizes the postfix selector shape recv<Comp>.Prop
// returning host expr and component name (fallback for ref-less IR).

func propertyTarget(p *ir.MemberPayload) (*ir.Expr, string, bool) {
	gp, ok := p.Object.Payload.(*ir.GenericPostfixPayload)
	if !ok || len(gp.Args) == 0 {
		return nil, "", false
	}
	return gp.Object, typeNameOf(gp.Args[0]), true
}

// graphFieldReceiver evaluates the receiver for a RefGraphField
// access: postfix host when present, GlobalEntity for static form.

func (b *builder) graphFieldReceiver(fc *fnCtx, object *ir.Expr, span contract.Span) *wire.Msg {
	if gp, ok := object.Payload.(*ir.GenericPostfixPayload); ok {
		return b.emitValueExpr(fc, gp.Object)
	}
	m := stmtCaller(span, "Invoke GetGlobalEntity", b.opcode(dialect.OpGlobalEntity), nil, nil)
	gt := ir.TypeRef{Class: sema.ClassGeneric, Family: ast.FamilyEntity, Name: "entity", Args: []ir.TypeRef{{Name: "Global"}}}
	if id, ok := b.returnEntityID(gt); ok && id != 0 {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
	}
	return wire.FuncVal(m)
}
