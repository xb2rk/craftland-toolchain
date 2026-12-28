package emit

import (
	"strconv"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/wire"
)

// emitMemberAssign lowers member assignment targets by sema Ref.
func (b *builder) emitMemberAssign(fc *fnCtx, span contract.Span, target *ir.Expr, op ast.AssignOp, value *ir.Expr) []*wire.Msg {
	p := target.Payload.(*ir.MemberPayload)
	compound := op != ast.AssignOpEq
	if !target.HasRef {
		// Fallback shape: postfix property write.
		if recvExpr, comp, ok := propertyTarget(p); ok {
			pid, pidOK := b.propertyID(comp, p.Name)
			if !pidOK {
				pid, pidOK = b.allocPropID(comp, p.Name)
			}
			if pidOK {
				return b.emitPropertyAssign(fc, span, target, p, recvExpr, comp, pid, op, value, compound)
			}
		}
		b.unsupported(span, "unsupported assign target member %s", p.Name)
		return nil
	}
	switch target.Ref.Kind {
	case sema.RefVectorAxis:
		return b.emitVectorAxisAssign(fc, span, target, p, op, value, compound)
	case sema.RefTupleField:
		spec, _ := dialect.CollectionSpecOf(dialect.BuiltinList)
		id, ok := b.apiID(spec.Lib, spec.Write)
		if !ok {
			b.unsupported(span, "unsupported assign target member %s (tuple write API unresolved)", p.Name)
			return nil
		}
		if compound {
			slotLit := &ir.Expr{Kind: ir.ExprLiteral, Span: p.NameSpan, Type: ir.TypeRef{Class: sema.ClassScalar, Carrier: dialect.BuiltinInt, Name: "int"}, HasType: true, Payload: &ir.LiteralPayload{Kind: ast.LitInt, Text: strconv.Itoa(target.Ref.Slot)}}
			idxTarget := &ir.Expr{
				Kind: ir.ExprIndex, Span: target.Span, Type: target.Type, HasType: target.HasType,
				Payload: &ir.IndexPayload{Object: p.Object, Index: slotLit},
			}
			// Tuple field type is the element type (object Args are empty).
			return b.emitIndexCompound(fc, span, idxTarget, op, value, &target.Type)
		}
		base := b.emitValueExpr(fc, p.Object)
		rhs := b.emitValueExpr(fc, value)
		return one(statementCaller(span, "Invoke "+spec.Write, id, []*wire.Msg{base, wire.VarValueInt(int64(target.Ref.Slot)), rhs}, nil))
	case sema.RefGraphField:
		return b.emitGraphFieldAssign(fc, span, target, p, op, value, compound)
	case sema.RefPropertyRead:
		pid, pidOK := b.refPropID(target.Ref, p.Name)
		if !pidOK {
			b.unsupported(span, "unsupported assign target member %s.%s (property unresolved)", target.Ref.Component, p.Name)
			return nil
		}
		return b.emitPropertyAssign(fc, span, target, p, b.propertyHost(p.Object), target.Ref.Component, pid, op, value, compound)
	default:
		b.unsupported(span, "unsupported assign target member %s (ref %s)", p.Name, target.Ref.Kind)
		return nil
	}
}

func (b *builder) emitVectorAxisAssign(fc *fnCtx, span contract.Span, target *ir.Expr, p *ir.MemberPayload, op ast.AssignOp, value *ir.Expr, compound bool) []*wire.Msg {
	spec, ok := dialect.VectorABIOf(target.Ref.VectorHead)
	if !ok {
		b.unsupported(span, "unsupported assign target member %s (no vector ABI)", p.Name)
		return nil
	}
	setter := spec.Write[target.Ref.Axis]
	id, ok := b.apiID("Math.fcc", setter)
	if !ok {
		b.unsupported(span, "unsupported assign target member %s (setter %s unresolved)", p.Name, setter)
		return nil
	}
	base := b.emitValueExpr(fc, p.Object)
	rhs := b.emitValueExpr(fc, value)
	if compound {
		if _, allowed := assignmentMode(ir.TypeRef{Carrier: dialect.BuiltinFloat}, op); !allowed {
			b.unsupported(span, "unsupported assign compound %s on vector axis %s", assignOpToken(op), p.Name)
			return nil
		}
		getter := spec.Read[target.Ref.Axis]
		gid, gok := b.apiID("Math.fcc", getter)
		if !gok {
			b.unsupported(span, "unsupported assign compound %s on vector axis %s (getter %s unresolved)", assignOpToken(op), p.Name, getter)
			return nil
		}
		gm := stmtCaller(p.NameSpan, "Invoke "+getter, gid, []*wire.Msg{base}, nil)
		if fid, ok := b.mirrorTypeID("float"); ok {
			gm.V[wire.FuncCallerFieldReturnType] = wire.V64(fid)
		}
		current := wire.FuncVal(gm)
		baseOp, _ := assignBaseBinaryOp(op)
		rhs = b.emitBinaryValues(fc, span, p.NameSpan, baseOp, current, rhs,
			ir.TypeRef{Carrier: dialect.BuiltinFloat, Name: "float"}, value.Type,
			ir.TypeRef{Carrier: dialect.BuiltinFloat, Name: "float"})
	}
	return one(stmtCaller(span, "Invoke "+setter, id, []*wire.Msg{base, rhs}, nil))
}

func (b *builder) emitGraphFieldAssign(fc *fnCtx, span contract.Span, target *ir.Expr, p *ir.MemberPayload, op ast.AssignOp, value *ir.Expr, compound bool) []*wire.Msg {
	mode, allowed := assignmentMode(target.Type, op)
	if !allowed {
		b.unsupported(span, "unsupported assign compound %s on graph field %s.%s (setter mode not allowed)", assignOpToken(op), target.Ref.Graph, p.Name)
		return nil
	}
	fpos := b.graphFieldOperand(target.Ref, p.Name)
	if fpos == "" {
		b.unsupported(span, "unsupported assign target member %s (graph field pos unresolved)", p.Name)
		return nil
	}
	_, isPostfix := p.Object.Payload.(*ir.GenericPostfixPayload)
	recv := b.graphFieldReceiver(fc, p.Object, dotOrName(p))
	rhs := b.emitValueExpr(fc, value)
	// String += through entity receiver reads current via GetGraphProperty.
	if compound && op == ast.AssignOpAdd && isPostfix && isStringType(target.Type) {
		pos := p.NameSpan
		if isPostfix {
			pos = dotOrName(p)
		}
		current := wire.FuncVal(stmtCaller(pos, "Invoke GetGraphProperty", b.opcode(dialect.OpGetGraphField), []*wire.Msg{recv, wire.VarValueString(b.graphIDFor(target.Ref.Module, target.Ref.Graph)), wire.VarValueString(fpos)}, nil))
		concat := b.stringConcatValue(span, current, rhs)
		if concat == nil {
			return nil
		}
		rhs, mode = concat, 0
	}
	return one(statementCaller(span, "Invoke SetGraphProperty", b.opcode(dialect.OpSetGraphField), []*wire.Msg{recv, wire.VarValueString(b.graphIDFor(target.Ref.Module, target.Ref.Graph)), wire.VarValueString(fpos), rhs, wire.VarValueInt(mode)}, nil))
}

func (b *builder) emitPropertyAssign(fc *fnCtx, span contract.Span, target *ir.Expr, p *ir.MemberPayload, hostExpr *ir.Expr, comp string, pid uint64, op ast.AssignOp, value *ir.Expr, compound bool) []*wire.Msg {
	setID, ok := b.apiID("", "SetReplicationData")
	if !ok {
		b.unsupported(span, "unsupported assign target member %s.%s (setter API unresolved)", comp, p.Name)
		return nil
	}
	targetType := target.Type
	mode, allowed := assignmentMode(targetType, op)
	if !allowed {
		b.unsupported(span, "unsupported assign compound %s on property %s.%s (setter mode not allowed)", assignOpToken(op), comp, p.Name)
		return nil
	}
	host := b.emitValueExpr(fc, hostExpr)
	rhs := b.emitValueExpr(fc, value)
	if compound && op == ast.AssignOpAdd && isStringType(targetType) {
		getID, gok := b.apiID("", "GetReplicationData")
		if !gok {
			b.unsupported(span, "unsupported assign compound %s on property %s.%s (getter unresolved)", assignOpToken(op), comp, p.Name)
			return nil
		}
		current := wire.FuncVal(stmtCaller(dotOrName(p), "Invoke GetReplicationData", getID, []*wire.Msg{host, wire.VarValueInt64(pid)}, nil))
		concat := b.stringConcatValue(span, current, rhs)
		if concat == nil {
			return nil
		}
		rhs, mode = concat, 0
	}
	return one(statementCaller(span, "Invoke SetReplicationData", setID, []*wire.Msg{host, wire.VarValueInt64(pid), rhs, wire.VarValueInt(mode)}, nil))
}
