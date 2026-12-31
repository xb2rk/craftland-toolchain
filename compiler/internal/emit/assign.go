package emit

import (
	"strconv"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/wire"
)

// statementCaller builds a statement-position caller carrying
// the RetSub (-2) return sentinel.
func statementCaller(pos, name string, op uint64, params, subs []*wire.Msg) *wire.Msg {
	m := callerMsg(pos, name, op, params, subs)
	m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(dialect.RetSub.Uint64()))
	return m
}

func (b *builder) statementCallerByOp(span contract.Span, op dialect.Opcode, params, subs []*wire.Msg) *wire.Msg {
	return statementCaller(b.posString(span), op.CallerName(), b.opcode(op, span), params, subs)
}

func (b *builder) emitAssignOp(fc *fnCtx, span contract.Span, target *ir.Expr, op ir.AssignOp, value *ir.Expr) []*wire.Msg {
	compound := isCompoundAssignOp(op)
	switch target.Kind {
	case ir.ExprIdent:
		return b.emitIdentAssign(fc, span, target, op, value, compound)
	case ir.ExprMember:
		return b.emitMemberAssign(fc, span, target, op, value, compound)
	case ir.ExprIndex:
		if compound {
			return b.emitIndexCompound(fc, span, target, op, value, nil)
		}
		p := target.Payload.(*ir.IndexPayload)
		gp, isGen := p.Object.Type.Payload.(*ir.GenericPayload)
		if !isGen || (gp.Family != dialect.FamilyList && gp.Family != dialect.FamilyMap) {
			b.unsupported(span, "assign target index on non-collection")
			return nil
		}
		spec, ok := dialect.CollectionABISpec(gp.Family)
		if !ok {
			b.unsupported(span, "no collection ABI")
			return nil
		}
		id, ok := b.apiID(spec.Library, spec.Write)
		if !ok {
			b.diag(RuleEmitMissingID, span, "collection write API %s unresolved", spec.Write)
			return nil
		}
		base := b.emitValueExpr(fc, p.Object)
		key := b.emitValueExpr(fc, p.Index)
		rhs := b.emitValueExpr(fc, value)
		return one(statementCaller(b.posString(span), "Invoke "+spec.Write, id, []*wire.Msg{base, key, rhs}, nil))
	default:
		b.unsupported(span, "assign target kind %v unsupported", target.Kind)
		return nil
	}
}

// setterRHS computes the setter mode and right-hand value for
// a local/field assignment, including the string += concat
// rewrite (mode resets to 0). ok=false after a diagnostic.
func (b *builder) setterRHS(fc *fnCtx, span contract.Span, target *ir.Expr, op ir.AssignOp, value *ir.Expr, compound bool) (*wire.Msg, int64, bool) {
	mode, allowed := assignmentMode(target.Type, op)
	if !allowed {
		b.unsupported(span, "assign compound %s on %s (setter mode not allowed)", assignOpToken(op), typeNameOf(target.Type))
		return nil, 0, false
	}
	rhs := b.emitValueExpr(fc, value)
	if compound && compoundIsStringAdd(target.Type, op) {
		concat := b.stringConcatValue(span, b.emitValueExpr(fc, target), rhs)
		if concat == nil {
			return nil, 0, false
		}
		rhs, mode = concat, 0
	}
	return rhs, mode, true
}

func (b *builder) emitIdentAssign(fc *fnCtx, span contract.Span, target *ir.Expr, op ir.AssignOp, value *ir.Expr, compound bool) []*wire.Msg {
	p := target.Payload.(*ir.IdentPayload)
	name := p.Name
	isField := false
	if target.Ref.Validate() && target.Ref.Kind == sema.RefSelfField {
		isField = true
	}
	if p.LocalSlot >= 0 && !isField {
		rhs, mode, ok := b.setterRHS(fc, span, target, op, value, compound)
		if !ok {
			return nil
		}
		declPos := b.posString(p.DeclSpan)
		return one(b.statementCallerByOp(span, dialect.OpSetLocalVarByIndex,
			[]*wire.Msg{wire.VarValueInt(int64(p.LocalSlot)), rhs, wire.VarValueInt(mode), wire.VarValueString(declPos)}, nil))
	}
	if fpos, ok := fc.fields[name]; ok {
		rhs, mode, ok2 := b.setterRHS(fc, span, target, op, value, compound)
		if !ok2 {
			return nil
		}
		return one(b.statementCallerByOp(span, dialect.OpSetSelfGraphProperty,
			[]*wire.Msg{wire.VarValueString(fpos), rhs, wire.VarValueInt(mode)}, nil))
	}
	b.unsupported(span, "assign target ident %s unresolved", name)
	return nil
}

func (b *builder) emitMemberAssign(fc *fnCtx, span contract.Span, target *ir.Expr, op ir.AssignOp, value *ir.Expr, compound bool) []*wire.Msg {
	p := target.Payload.(*ir.MemberPayload)
	if !target.Ref.Validate() {
		b.unsupported(span, "assign target member %s without Ref", p.Name)
		return nil
	}
	switch target.Ref.Kind {
	case sema.RefVectorAxis:
		pl, _ := target.Ref.Payload.(*sema.VectorAxisRefPayload)
		return b.emitVectorAxisAssign(fc, span, target, p, pl, op, value, compound)
	case sema.RefTupleField:
		pl, _ := target.Ref.Payload.(*sema.TupleFieldRefPayload)
		return b.emitTupleFieldAssign(fc, span, target, p, pl, op, value, compound)
	case sema.RefGraphField:
		pl, _ := target.Ref.Payload.(*sema.GraphFieldRefPayload)
		return b.emitGraphFieldAssign(fc, span, target, p, pl, op, value, compound)
	case sema.RefProperty:
		pl, _ := target.Ref.Payload.(*sema.PropertyRefPayload)
		return b.emitPropertyAssign(fc, span, target, p, pl, op, value, compound)
	case sema.RefSelfField:
		pl, _ := target.Ref.Payload.(*sema.SelfFieldRefPayload)
		return b.emitSelfFieldMemberAssign(fc, span, target, p, pl, op, value, compound)
	}
	b.unsupported(span, "assign target member %s RefKind %v unsupported", p.Name, target.Ref.Kind)
	return nil
}

func (b *builder) emitVectorAxisAssign(fc *fnCtx, span contract.Span, target *ir.Expr, p *ir.MemberPayload, pl *sema.VectorAxisRefPayload, op ir.AssignOp, value *ir.Expr, compound bool) []*wire.Msg {
	spec, ok := dialect.VectorABISpec(pl.Carrier)
	if !ok {
		b.unsupported(span, "assign target member %s no vector ABI", p.Name)
		return nil
	}
	setter := spec.Axes[pl.Axis].Write
	id, ok := b.apiID("Math.fcc", setter)
	if !ok {
		b.diag(RuleEmitMissingID, span, "vector setter %s unresolved", setter)
		return nil
	}
	base := b.emitValueExpr(fc, p.Object)
	rhs := b.emitValueExpr(fc, value)
	if compound {
		floatT := scalarType(dialect.BuiltinFloat)
		if _, allowed := assignmentMode(floatT, op); !allowed {
			b.unsupported(span, "assign compound %s on vector axis %s", assignOpToken(op), p.Name)
			return nil
		}
		getter := spec.Axes[pl.Axis].Read
		gid, gok := b.apiID("Math.fcc", getter)
		if !gok {
			b.diag(RuleEmitMissingID, span, "vector getter %s unresolved", getter)
			return nil
		}
		gm := callerMsg(b.posString(p.NameSpan), "Invoke "+getter, gid, []*wire.Msg{base}, nil)
		if fid, ok := pinOf(dialect.BuiltinFloat); ok {
			gm.Set(wire.FuncCaller_ReturnType, wire.VarintValue(fid))
		}
		current := funcVal(gm)
		baseOp, _ := op.Binary()
		rhs = b.emitBinaryValues(fc, span, p.NameSpan, baseOp, current, rhs, floatT, value.Type, floatT)
	}
	return one(callerMsg(b.posString(span), "Invoke "+setter, id, []*wire.Msg{base, rhs}, nil))
}

func (b *builder) emitTupleFieldAssign(fc *fnCtx, span contract.Span, target *ir.Expr, p *ir.MemberPayload, pl *sema.TupleFieldRefPayload, op ir.AssignOp, value *ir.Expr, compound bool) []*wire.Msg {
	spec, _ := dialect.CollectionABISpec(dialect.FamilyList)
	id, ok := b.apiID(spec.Library, spec.Write)
	if !ok {
		b.diag(RuleEmitMissingID, span, "tuple write API %s unresolved", spec.Write)
		return nil
	}
	if compound {
		slotLit := &ir.Expr{
			Kind: ir.ExprLiteral, Span: p.NameSpan, Type: scalarType(dialect.BuiltinInt), HasType: true,
			Payload: &ir.LiteralPayload{
				Text:  strconv.Itoa(pl.Slot),
				Value: dialect.IntLiteralOf(int64(pl.Slot)),
			},
		}
		idxTarget := &ir.Expr{
			Kind: ir.ExprIndex, Span: target.Span, Type: target.Type, HasType: target.HasType,
			Payload: &ir.IndexPayload{Object: p.Object, Index: slotLit, CaptureObject: p.CaptureObject},
		}
		return b.emitIndexCompound(fc, span, idxTarget, op, value, &target.Type)
	}
	base := b.emitValueExpr(fc, p.Object)
	rhs := b.emitValueExpr(fc, value)
	return one(statementCaller(b.posString(span), "Invoke "+spec.Write, id,
		[]*wire.Msg{base, wire.VarValueInt(int64(pl.Slot)), rhs}, nil))
}

func (b *builder) emitGraphFieldAssign(fc *fnCtx, span contract.Span, target *ir.Expr, p *ir.MemberPayload, pl *sema.GraphFieldRefPayload, op ir.AssignOp, value *ir.Expr, compound bool) []*wire.Msg {
	mode, allowed := assignmentMode(target.Type, op)
	if !allowed {
		b.unsupported(span, "assign compound %s on graph field %s (setter mode not allowed)", assignOpToken(op), p.Name)
		return nil
	}
	gid, fpos, ok := b.graphFieldOperand(fc, p, pl)
	if !ok {
		b.diag(RuleEmitMissingID, span, "graph field %s operand unresolved", p.Name)
		return nil
	}
	// Self-graph writes encode as SetSelfGraphProperty for
	// every receiver shape (type head, thisEntity<G> postfix,
	// e<G> postfix) — the discriminator is the target module,
	// not the receiver shape (stock probe 2026-12-30).
	if !pl.Editor && pl.Target.Module.Path == fc.module {
		rhs := b.emitValueExpr(fc, value)
		if compound && compoundIsStringAdd(target.Type, op) {
			concat := b.stringConcatValue(span, b.emitValueExpr(fc, target), rhs)
			if concat == nil {
				return nil
			}
			rhs, mode = concat, 0
		}
		return one(b.statementCallerByOp(span, dialect.OpSetSelfGraphProperty,
			[]*wire.Msg{wire.VarValueString(fpos), rhs, wire.VarValueInt(mode)}, nil))
	}
	recv := b.graphFieldReceiver(fc, p)
	rhs := b.emitValueExpr(fc, value)
	if compound && compoundIsStringAdd(target.Type, op) {
		// Every receiver shape (alias head, type head,
		// postfix) reads the current value through
		// GetGraphProperty and concatenates (stock probe
		// 2026-12-30); a plain RHS assign would silently
		// drop the concatenation.
		current := funcVal(callerMsg(b.posString(dotOrName(p)), dialect.OpGetGraphField.CallerName(), b.opcode(dialect.OpGetGraphField, span),
			[]*wire.Msg{recv, wire.VarValueString(gid), wire.VarValueString(fpos)}, nil))
		concat := b.stringConcatValue(span, current, rhs)
		if concat == nil {
			return nil
		}
		rhs, mode = concat, 0
	}
	return one(b.statementCallerByOp(span, dialect.OpSetGraphField,
		[]*wire.Msg{recv, wire.VarValueString(gid), wire.VarValueString(fpos), rhs, wire.VarValueInt(mode)}, nil))
}

func (b *builder) emitSelfFieldMemberAssign(fc *fnCtx, span contract.Span, target *ir.Expr, p *ir.MemberPayload, pl *sema.SelfFieldRefPayload, op ir.AssignOp, value *ir.Expr, compound bool) []*wire.Msg {
	mode, allowed := assignmentMode(target.Type, op)
	if !allowed {
		b.unsupported(span, "assign compound %s on self field %s", assignOpToken(op), pl.Field)
		return nil
	}
	rhs := b.emitValueExpr(fc, value)
	if compound && compoundIsStringAdd(target.Type, op) {
		concat := b.stringConcatValue(span, b.emitValueExpr(fc, target), rhs)
		if concat == nil {
			return nil
		}
		rhs, mode = concat, 0
	}
	return one(b.statementCallerByOp(span, dialect.OpSetSelfGraphProperty,
		[]*wire.Msg{wire.VarValueString(fc.fields[pl.Field]), rhs, wire.VarValueInt(mode)}, nil))
}

func (b *builder) emitPropertyAssign(fc *fnCtx, span contract.Span, target *ir.Expr, p *ir.MemberPayload, pl *sema.PropertyRefPayload, op ir.AssignOp, value *ir.Expr, compound bool) []*wire.Msg {
	if p.Prop == nil {
		b.diag(RuleEmitMissingID, span, "property %s.%s ID unresolved", pl.Owner.Name, pl.Member)
		return nil
	}
	pid := p.Prop.ID.Uint64()
	setID, ok := b.apiID("", "SetReplicationData")
	if !ok {
		b.diag(RuleEmitMissingID, span, "SetReplicationData API unresolved")
		return nil
	}
	mode, allowed := assignmentMode(target.Type, op)
	if !allowed {
		b.unsupported(span, "assign compound %s on property %s.%s (setter mode not allowed)", assignOpToken(op), pl.Owner.Name, pl.Member)
		return nil
	}
	host := b.emitValueExpr(fc, propertyHost(p.Object))
	rhs := b.emitValueExpr(fc, value)
	if compound && compoundIsStringAdd(target.Type, op) {
		getID, gok := b.apiID("", "GetReplicationData")
		if !gok {
			b.diag(RuleEmitMissingID, span, "GetReplicationData API unresolved")
			return nil
		}
		current := funcVal(callerMsg(b.posString(dotOrName(p)), "Invoke GetReplicationData", getID,
			[]*wire.Msg{host, wire.VarValueInt64(pid)}, nil))
		concat := b.stringConcatValue(span, current, rhs)
		if concat == nil {
			return nil
		}
		rhs, mode = concat, 0
	}
	return one(statementCaller(b.posString(span), "Invoke SetReplicationData", setID,
		[]*wire.Msg{host, wire.VarValueInt64(pid), rhs, wire.VarValueInt(mode)}, nil))
}

// graphFieldOperand resolves (graphID, fieldPos) for a graph
// field ref: editor registration strings or index positions.
func (b *builder) graphFieldOperand(fc *fnCtx, p *ir.MemberPayload, pl *sema.GraphFieldRefPayload) (string, string, bool) {
	if pl.Editor {
		gid, fpos := b.editorGraphFieldIDs(fc, p, pl)
		return gid, fpos, gid != ""
	}
	gid := b.graphID(pl.Target.Module.Path)
	fpos := ""
	if fm, ok := b.graphFields[pl.Target.Module.Path]; ok {
		fpos = fm[pl.Field].pos
	}
	if fpos == "" {
		if fm, ok := b.graphFields[fc.module]; ok {
			fpos = fm[pl.Field].pos
		}
	}
	return gid, fpos, fpos != ""
}

// emitIndexCompound lowers `coll[key] op= rhs` via $modify
// capture: non-literal base/key take temp slots once, the
// current element is read, combined, written back plain.
func (b *builder) emitIndexCompound(fc *fnCtx, span contract.Span, target *ir.Expr, op ir.AssignOp, value *ir.Expr, elemOverride *ir.TypeRef) []*wire.Msg {
	p := target.Payload.(*ir.IndexPayload)
	var fam dialect.GenericFamily
	famOK := false
	if gp, isGen := p.Object.Type.Payload.(*ir.GenericPayload); isGen &&
		(gp.Family == dialect.FamilyList || gp.Family == dialect.FamilyMap) {
		fam, famOK = gp.Family, true
	}
	if !famOK {
		if sym, symOK := p.Object.Type.NamedSymbol(); symOK && sym.Kind == sema.KindTuple {
			fam = dialect.FamilyList
		} else if sym, symOK := p.Object.Type.NamedSymbol(); symOK {
			if _, isTuple := b.tupleFields[sym]; isTuple {
				fam = dialect.FamilyList
			} else {
				b.unsupported(span, "assign compound index on non-collection")
				return nil
			}
		} else {
			b.unsupported(span, "assign compound index on non-collection")
			return nil
		}
	}
	spec, ok := dialect.CollectionABISpec(fam)
	if !ok {
		b.unsupported(span, "no collection ABI")
		return nil
	}
	readID, ok1 := b.apiID(spec.Library, spec.Read)
	writeID, ok2 := b.apiID(spec.Library, spec.Write)
	if !ok1 || !ok2 {
		b.diag(RuleEmitMissingID, span, "collection API %s/%s unresolved", spec.Read, spec.Write)
		return nil
	}
	objType := p.Object.Type
	elemType := scalarType(dialect.BuiltinObject)
	if elemOverride != nil {
		elemType = *elemOverride
	}
	keyType := scalarType(dialect.BuiltinInt)
	if elemOverride == nil {
		if gp, ok := objType.Payload.(*ir.GenericPayload); ok {
			if gp.Family == ir.FamilyMap && len(gp.Args) > 1 {
				keyType = gp.Args[0]
				elemType = gp.Args[1]
			} else if len(gp.Args) > 0 {
				elemType = gp.Args[0]
			}
		}
	}
	var temps []*wire.Msg
	capture := func(e *ir.Expr, typ ir.TypeRef, temp bool) *wire.Msg {
		if !temp {
			return b.emitValueExpr(fc, e)
		}
		init := b.emitValueExpr(fc, e)
		slot := fc.nextSlot
		pos := b.posString(span) + ":$modify:" + strconv.Itoa(slot-fc.slotBase)
		fc.declareChecked("$modify", -1, span)
		typeInfo := wire.BoxedInt64Value(0)
		if tid, tok := b.storageTypeIDOK(typ); tok && tid != 0 {
			typeInfo = wire.BoxedInt64Value(tid)
		}
		temps = append(temps, statementCaller(b.posString(span), dialect.OpDefLocalVar.CallerName(), b.opcode(dialect.OpDefLocalVar, span),
			[]*wire.Msg{wire.VarValueString(pos), init, typeInfo}, nil))
		return funcVal(callerMsg(b.posString(span), dialect.OpGetLocalVarByIndex.CallerName(), b.opcode(dialect.OpGetLocalVarByIndex, span),
			[]*wire.Msg{wire.VarValueInt(int64(slot)), wire.VarValueString(pos)}, nil))
	}
	base := capture(p.Object, objType, p.CaptureObject)
	key := capture(p.Index, keyType, p.CaptureIndex)
	readPos := p.BracketSpan
	if b.posString(readPos) == "" {
		readPos = target.Span
	}
	current := funcVal(callerMsg(b.posString(readPos), "Invoke "+spec.Read, readID, []*wire.Msg{base, key}, nil))
	rhs := b.emitValueExpr(fc, value)
	baseOp, _ := op.Binary()
	newVal := b.emitBinaryValues(fc, span, target.Span, baseOp, current, rhs, elemType, value.Type, elemType)
	write := statementCaller(b.posString(span), "Invoke "+spec.Write, writeID, []*wire.Msg{base, key, newVal}, nil)
	return append(temps, write)
}
