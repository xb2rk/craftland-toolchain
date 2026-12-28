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

func (b *builder) emitAssignOp(fc *fnCtx, span contract.Span, target *ir.Expr, op ast.AssignOp, value *ir.Expr) []*wire.Msg {
	compound := op != ast.AssignOpEq
	switch target.Kind {
	case ir.ExprIdent:
		p := target.Payload.(*ir.IdentPayload)
		name := p.Name
		if sl, ok := fc.lookup(name); ok {
			mode, allowed := assignmentMode(sl.Type, op)
			if !allowed {
				b.unsupported(span, "unsupported assign compound %s on %s %s (setter mode not allowed)", assignOpToken(op), typeNameOf(sl.Type), name)
				return nil
			}
			rhs := b.emitValueExpr(fc, value)
			if compound && op == ast.AssignOpAdd && isStringType(sl.Type) {
				concat := b.stringConcatValue(span, b.emitValueExpr(fc, target), rhs)
				if concat == nil {
					return nil
				}
				rhs, mode = concat, 0
			}
			return one(statementCaller(span, "Invoke SetLocalVarByIndex", b.opcode(dialect.OpSetLocalVarByIndex), []*wire.Msg{wire.VarValueInt(int64(sl.Index)), rhs, wire.VarValueInt(mode), wire.VarValueString(sl.Pos)}, nil))
		}
		if fpos, ok := fc.fields[name]; ok {
			ftyp := ir.TypeRef{}
			if fi, ok2 := b.graphFields[fc.module][name]; ok2 {
				ftyp = fi.typ
			}
			mode, allowed := assignmentMode(ftyp, op)
			if !allowed {
				b.unsupported(span, "unsupported assign compound %s on field %s %s (setter mode not allowed)", assignOpToken(op), typeNameOf(ftyp), name)
				return nil
			}
			rhs := b.emitValueExpr(fc, value)
			if compound && op == ast.AssignOpAdd && isStringType(ftyp) {
				concat := b.stringConcatValue(span, b.emitValueExpr(fc, target), rhs)
				if concat == nil {
					return nil
				}
				rhs, mode = concat, 0
			}
			return one(statementCaller(span, "Invoke SetSelfGraphProperty", b.opcode(dialect.OpSetSelfGraphProperty), []*wire.Msg{wire.VarValueString(fpos), rhs, wire.VarValueInt(mode)}, nil))
		}
		b.unsupported(span, "unsupported assign target ident %s (unresolved slot/field)", name)
		return nil
	case ir.ExprMember:
		return b.emitMemberAssign(fc, span, target, op, value)
	case ir.ExprIndex:
		if compound {
			return b.emitIndexCompound(fc, span, target, op, value, nil)
		}
		p := target.Payload.(*ir.IndexPayload)
		spec, ok := collectionSpecFor(p.Object.Type)
		if !ok {
			b.unsupported(span, "unsupported assign target index on %s", typeNameOf(p.Object.Type))
			return nil
		}
		id, ok := b.apiID(spec.Lib, spec.Write)
		if !ok {
			b.unsupported(span, "unsupported assign target index (collection API %s unresolved)", spec.Write)
			return nil
		}
		base := b.emitValueExpr(fc, p.Object)
		key := b.emitValueExpr(fc, p.Index)
		rhs := b.emitValueExpr(fc, value)
		return one(statementCaller(span, "Invoke "+spec.Write, id, []*wire.Msg{base, key, rhs}, nil))
	default:
		b.unsupported(span, "unsupported assign target %s", exprKindName(target.Kind))
		return nil
	}
}

func isStringType(t ir.TypeRef) bool {
	return t.IsString()
}

// collectionSpecFor maps an object type to its collection ABI spec:
// family/carrier List/Map select the dialect table row.

func collectionSpecFor(t ir.TypeRef) (dialect.CollectionSpec, bool) {
	carrier := carrierOf(t)
	if carrier == dialect.BuiltinUnknown {
		switch t.Family {
		case ast.FamilyList:
			carrier = dialect.BuiltinList
		case ast.FamilyMap:
			carrier = dialect.BuiltinMap
		}
	}
	return dialect.CollectionSpecOf(carrier)
}

// emitIndexCompound lowers `coll[key] op= rhs` via $modify capture:
// non-literal base/key take temp slots once, current element is
// read, combined, written back plain.

func (b *builder) emitIndexCompound(fc *fnCtx, span contract.Span, target *ir.Expr, op ast.AssignOp, value *ir.Expr, elemOverride *ir.TypeRef) []*wire.Msg {
	if b.gen != nil && !b.gen.Features().IndexedUpdate {
		b.unsupported(span, "unsupported assign target index compound (IndexedUpdate contract off)")
		return nil
	}
	p := target.Payload.(*ir.IndexPayload)
	spec, ok := collectionSpecFor(p.Object.Type)
	if !ok {
		// Synthetic tuple-field index (entry.Field++): the object is
		// the tuple value itself, whose ABI is the List table.
		isTuple := false
		if b.ix != nil && p.Object.Type.HasSymbol {
			if sym, ok2 := b.ix.Lookup(p.Object.Type.SymbolID); ok2 && sym != nil && sym.ID.Kind == sema.KindTuple {
				isTuple = true
			}
		}
		if !isTuple {
			b.unsupported(span, "unsupported assign target index compound on %s", typeNameOf(p.Object.Type))
			return nil
		}
		spec, _ = dialect.CollectionSpecOf(dialect.BuiltinList)
	}
	readID, ok1 := b.apiID(spec.Lib, spec.Read)
	writeID, ok2 := b.apiID(spec.Lib, spec.Write)
	if !ok1 || !ok2 {
		b.unsupported(span, "unsupported assign target index compound (collection API unresolved)")
		return nil
	}
	objType := p.Object.Type
	elemType := ir.TypeRef{Carrier: dialect.BuiltinObject, Class: sema.ClassScalar, Name: "object"}
	if elemOverride != nil {
		elemType = *elemOverride
	}
	keyType := ir.TypeRef{Class: sema.ClassScalar, Carrier: dialect.BuiltinInt, Name: "int"}
	if elemOverride == nil && objType.Family == ast.FamilyMap {
		if len(objType.Args) > 0 {
			keyType = objType.Args[0]
		}
		if len(objType.Args) > 1 {
			elemType = objType.Args[1]
		}
	} else if elemOverride == nil && len(objType.Args) > 0 {
		elemType = objType.Args[0]
	}
	var temps []*wire.Msg
	capture := func(e *ir.Expr, typ ir.TypeRef) *wire.Msg {
		if isCaptureFree(e) {
			return b.emitValueExpr(fc, e)
		}
		init := b.emitValueExpr(fc, e)
		slot := fc.nextSlot
		pos := posString(span) + ":$modify:" + strconv.Itoa(slot-fc.baseSlot)
		fc.declare("$modify", pos, typ)
		typeInfo := wire.NewMsg(map[int][]any{wire.VarValueFieldIsInt64: wire.V64(1)})
		if tid, ok := b.storageTypeIDOK(typ); ok && tid != 0 {
			typeInfo.V[wire.VarValueFieldInt64Value] = wire.V64(tid)
		}
		temps = append(temps, statementCaller(span, "Invoke DefLocalVar", b.opcode(dialect.OpDefLocalVar), []*wire.Msg{wire.VarValueString(pos), init, typeInfo}, nil))
		return wire.FuncVal(stmtCaller(span, "Invoke GetLocalVarByIndex", b.opcode(dialect.OpGetLocalVarByIndex), []*wire.Msg{wire.VarValueInt(int64(slot)), wire.VarValueString(pos)}, nil))
	}
	base := capture(p.Object, objType)
	key := capture(p.Index, keyType)
	readPos := p.BracketSpan
	if posString(readPos) == "" {
		readPos = target.Span
	}
	current := wire.FuncVal(stmtCaller(readPos, "Invoke "+spec.Read, readID, []*wire.Msg{base, key}, nil))
	rhs := b.emitValueExpr(fc, value)
	baseOp, _ := assignBaseBinaryOp(op)
	newVal := b.emitBinaryValues(fc, span, target.Span, baseOp, current, rhs, elemType, value.Type, elemType)
	write := statementCaller(span, "Invoke "+spec.Write, writeID, []*wire.Msg{base, key, newVal}, nil)
	return append(temps, write)
}

func isCaptureFree(e *ir.Expr) bool {
	if e == nil {
		return true
	}
	return e.Kind == ir.ExprLiteral || e.Kind == ir.ExprIdentLiteral
}
