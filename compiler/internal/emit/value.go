package emit

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/wire"
)

// emitValueExpr encodes one operand expression. Dispatch is
// on IR kind, then on the sema Ref the checker recorded —
// emit never re-derives which world a name came from.
func (b *builder) emitValueExpr(fc *fnCtx, e *ir.Expr) *wire.Msg {
	if e == nil {
		return wire.NewMsg(wire.MsgVarValue)
	}
	switch e.Kind {
	case ir.ExprLiteral:
		if lit, ok := e.Payload.(*ir.LiteralPayload); ok {
			return b.encodeLiteral(lit, e.Type, e.Span)
		}
		b.unsupported(e.Span, "literal without payload")
		return wire.NewMsg(wire.MsgVarValue)
	case ir.ExprIdent:
		return b.emitIdentValue(fc, e)
	case ir.ExprEntityRef:
		return funcVal(b.entityCaller(e))
	case ir.ExprCall:
		m := b.emitCall(fc, e.Span, e, false)
		if m == nil {
			return wire.NewMsg(wire.MsgVarValue)
		}
		return funcVal(m)
	case ir.ExprMember:
		return b.emitMemberValue(fc, e)
	case ir.ExprIndex:
		return b.emitIndexValue(fc, e)
	case ir.ExprListLit:
		p := e.Payload.(*ir.ListPayload)
		items := make([]*wire.Msg, 0, len(p.Elems))
		for _, el := range p.Elems {
			items = append(items, b.emitValueExpr(fc, el))
		}
		// Typed list literals encode identically (bare ListVal
		// shape): V3 emit kept this shape at stock parity; the
		// V1 constructor-call form is recorded as a drift
		// candidate for the Phase 6 comparator.
		return listVal(items)
	case ir.ExprMapLit:
		p := e.Payload.(*ir.MapPayload)
		m := wire.NewMsg(wire.MsgVarValue)
		m.Set(wire.VarValue_IsMap, wire.VarintValue(1))
		mv := wire.NewMsg(wire.MsgMapValue)
		for _, it := range p.Items {
			mv.Add(wire.MapValue_Keys, wire.MessageValue{Msg: b.emitValueExpr(fc, it.Key)})
		}
		for _, it := range p.Items {
			mv.Add(wire.MapValue_Values, wire.MessageValue{Msg: b.emitValueExpr(fc, it.Value)})
		}
		m.Set(wire.VarValue_MapValue, wire.MessageValue{Msg: mv})
		return m
	case ir.ExprTupleLit:
		return b.emitTupleValue(fc, e)
	case ir.ExprVectorLit:
		return b.emitVectorValue(fc, e)
	case ir.ExprLocString:
		p := e.Payload.(*ir.LocStringPayload)
		text := b.emitValueExpr(fc, p.Text)
		var argVals []*wire.Msg
		if p.Args != nil {
			if lp, ok := p.Args.Payload.(*ir.ListPayload); ok {
				for _, a := range lp.Elems {
					argVals = append(argVals, b.emitValueExpr(fc, a))
				}
			} else {
				argVals = append(argVals, b.emitValueExpr(fc, p.Args))
			}
		}
		m := wire.NewMsg(wire.MsgVarValue)
		m.Add(wire.VarValue_ListValue, wire.MessageValue{Msg: text})
		m.Add(wire.VarValue_ListValue, wire.MessageValue{Msg: listVal(argVals)})
		m.Set(wire.VarValue_LocStringValue, wire.StringValue(wire.LocStringMarker))
		return m
	case ir.ExprCast:
		return b.emitCastValue(fc, e)
	case ir.ExprTypeof:
		p := e.Payload.(*ir.TypeofPayload)
		return wire.BoxedInt64Value(b.typeLiteralID(p.Target))
	case ir.ExprGenericPostfix:
		p := e.Payload.(*ir.GenericPostfixPayload)
		return b.emitValueExpr(fc, p.Object)
	case ir.ExprAnonFunc:
		p := e.Payload.(*ir.AnonFuncPayload)
		if slot, ok := b.registerAnon(fc, p.Func); ok {
			return b.funcPointValueMsg(nil, fc.module, slot)
		}
		return wire.NewMsg(wire.MsgVarValue)
	case ir.ExprOutVar:
		return b.declareOutVar(fc, e)
	case ir.ExprIdentLiteral:
		if e.Ref.Validate() && e.Ref.Kind == sema.RefEnumValue {
			if pl, ok := e.Ref.Payload.(*sema.EnumValueRefPayload); ok {
				return b.emitEnumRefValue(e, pl)
			}
		}
		b.unsupported(e.Span, "ident literal without enum ref")
		return wire.NewMsg(wire.MsgVarValue)
	case ir.ExprUnary:
		p := e.Payload.(*ir.UnaryPayload)
		return b.emitUnary(fc, e.Span, p.Op, p.Value)
	case ir.ExprBinary:
		return b.emitBinary(fc, e)
	default:
		b.unsupported(e.Span, "expression kind %v emit lands in 4.4", e.Kind)
		return wire.NewMsg(wire.MsgVarValue)
	}
}

// emitIdentValue encodes a bare identifier by its recorded
// Ref: local slot, self field, event/graph/func/type values.
func (b *builder) emitIdentValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.IdentPayload)
	name := p.Name
	if p.LocalSlot >= 0 {
		declPos, ok := fc.lookupDecl(name)
		if !ok {
			declPos = ""
		}
		m := callerMsg(b.posString(e.Span), dialect.OpGetLocalVarByIndex.CallerName(), b.opcode(dialect.OpGetLocalVarByIndex, e.Span),
			[]*wire.Msg{wire.VarValueInt(int64(p.LocalSlot)), wire.VarValueString(declPos)}, nil)
		return funcVal(m)
	}
	if e.Ref.Validate() {
		switch e.Ref.Kind {
		case sema.RefSelfField:
			fpos := fc.fields[name]
			if fpos == "" {
				if pl, ok := e.Ref.Payload.(*sema.SelfFieldRefPayload); ok {
					fpos = fc.fields[pl.Field]
				}
			}
			m := callerMsg(b.posString(e.Span), dialect.OpGetSelfGraphProperty.CallerName(), b.opcode(dialect.OpGetSelfGraphProperty, e.Span),
				[]*wire.Msg{wire.VarValueString(fpos)}, nil)
			return funcVal(m)
		case sema.RefEventValue:
			if e.HasEventID {
				return wire.VarValueInt64(e.EventID.Uint64())
			}
			b.diag(RuleEmitMissingID, e.Span, "event value %s unresolved", name)
			return wire.VarValueInt64(0)
		case sema.RefGraphRef:
			if pl, ok := e.Ref.Payload.(*sema.GraphRefPayload); ok {
				return wire.VarValueString(b.graphID(pl.Target.Module))
			}
		case sema.RefFuncValue:
			if pl, ok := e.Ref.Payload.(*sema.FuncValueRefPayload); ok {
				return b.funcPointValueMsg(nil, pl.Target.Module, b.funcSlotOf(pl.Target, pl.Slot))
			}
		case sema.RefTypeName:
			return wire.BoxedInt64Value(b.typeLiteralID(e.Type))
		case sema.RefLocal:
			// Hand-built IR refs without slot payloads: fall
			// through to the diagnostic below.
		}
	}
	b.unsupported(e.Span, "ident value %s unresolved", name)
	return wire.VarValueString(name)
}

// funcSlotOf prefers the recorded slot; the graph-func index
// is authoritative when present.
func (b *builder) funcSlotOf(target sema.SymbolID, recorded int) int {
	if fi, ok := b.graphFuncs[target.Module][target.Name]; ok {
		return fi.slot
	}
	return recorded
}

// entityCaller builds a ThisEntity/GlobalEntity value caller.
// ReturnType carries the return projection stamped by lower:
// in an editor-backed generation that is the per-kind
// receiver ID (sema ReceiverReturnID, Phase 8 C3; stock
// interns one per kind and declares it in no assembly).
func (b *builder) entityCaller(e *ir.Expr) *wire.Msg {
	op := dialect.OpThisEntity
	if e.Ref.Validate() && e.Ref.Kind == sema.RefEntityRef {
		if pl, ok := e.Ref.Payload.(*sema.EntityRefPayload); ok && pl.Global {
			op = dialect.OpGlobalEntity
		}
	}
	m := callerMsg(b.posString(e.Span), op.CallerName(), b.opcode(op, e.Span), nil, nil)
	var retID uint64
	var haveRet bool
	if e.HasType {
		retID, haveRet = b.returnTypeIDOf(e.Type)
	}
	// Receiver return IDs are stamped by lower (real entity
	// refs via TypeIDs, alias-head graph receivers via the
	// member payload stamp constructed by graphFieldReceiver /
	// graphCallReceiver); emit never re-resolves them (D3).
	if haveRet && retID != 0 {
		m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(retID))
	}
	return m
}

// defaultTupleList materializes a tuple type's declared
// field defaults as the stock list representation (each
// unwritten field takes its declared Init, else carrier
// zero). Used for tuple-typed slots with no initializer
// (VarDef/local decl) — stock never leaves those empty:
// the runtime reads field defaults out of this list.
func (b *builder) defaultTupleList(t ir.TypeRef, fc *fnCtx) (*wire.Msg, bool) {
	sym, ok := t.NamedSymbol()
	if !ok {
		return nil, false
	}
	declFields := b.tupleFields[sym]
	if len(declFields) == 0 {
		return nil, false
	}
	items := make([]*wire.Msg, 0, len(declFields))
	for i := range declFields {
		df := &declFields[i]
		if df.Init != nil {
			items = append(items, b.emitValueExpr(fc, df.Init))
		} else {
			items = append(items, b.zeroValue(fieldTypeOf(df)))
		}
	}
	return listVal(items), true
}

func (b *builder) emitTupleValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.TuplePayload)
	var declFields []ir.Field
	if e.HasType {
		if sym, ok := e.Type.NamedSymbol(); ok {
			declFields = b.tupleFields[sym]
		}
	}
	if len(declFields) == 0 {
		items := make([]*wire.Msg, 0, len(p.Fields))
		for _, f := range p.Fields {
			items = append(items, b.emitValueExpr(fc, f.Value))
		}
		return listVal(items)
	}
	written := map[string]*ir.Expr{}
	for _, f := range p.Fields {
		written[f.Name] = f.Value
	}
	items := make([]*wire.Msg, 0, len(declFields))
	for i := range declFields {
		df := &declFields[i]
		if v, ok := written[df.Name]; ok {
			items = append(items, b.emitValueExpr(fc, v))
		} else if df.Init != nil {
			// Unwritten fields take their DECLARED default
			// (stock materializes tuple defaults verbatim,
			// e.g. Size float = 1.0, MergeTier int = -1);
			// zeroValue is only the no-default fallback.
			items = append(items, b.emitValueExpr(fc, df.Init))
		} else {
			items = append(items, b.zeroValue(fieldTypeOf(df)))
		}
	}
	return listVal(items)
}

func (b *builder) emitIndexValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.IndexPayload)
	fam, ok := familyOf(p.Object.Type)
	if !ok {
		b.unsupported(e.Span, "index on non-collection type")
		return wire.NewMsg(wire.MsgVarValue)
	}
	spec, ok := sema.CollectionABISpec(fam)
	if !ok {
		b.unsupported(e.Span, "no collection ABI")
		return wire.NewMsg(wire.MsgVarValue)
	}
	id, ok := b.apiID(spec.Library, spec.Read)
	if !ok {
		b.diag(RuleEmitMissingID, e.Span, "collection API %s unresolved", spec.Read)
		return wire.NewMsg(wire.MsgVarValue)
	}
	pos := p.BracketSpan
	if b.posString(pos) == "" {
		pos = e.Span
	}
	m := callerMsg(b.posString(pos), "Invoke "+spec.Read, id,
		[]*wire.Msg{b.emitValueExpr(fc, p.Object), b.emitValueExpr(fc, p.Index)}, nil)
	return funcVal(m)
}

func familyOf(t ir.TypeRef) (sema.FamilyKind, bool) {
	if gp, ok := t.Payload.(*ir.GenericPayload); ok {
		switch gp.Family {
		case ir.FamilyList:
			return sema.FamilyList, true
		case ir.FamilyMap:
			return sema.FamilyMap, true
		}
	}
	return sema.FamilyNone, false
}

func (b *builder) emitVectorValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.VectorPayload)
	vals := make([]float64, 0, len(p.Elems))
	allLiteral := true
	for _, el := range p.Elems {
		f, ok := literalNumber(el)
		if !ok {
			allLiteral = false
			break
		}
		vals = append(vals, f)
	}
	if allLiteral {
		switch p.Carrier {
		case dialect.BuiltinVector2:
			if len(vals) >= 2 {
				return wire.VarValueVector2(vals[0], vals[1])
			}
		case dialect.BuiltinVector3:
			if len(vals) >= 3 {
				return wire.VarValueVector3(vals[0], vals[1], vals[2])
			}
		case dialect.BuiltinQuaternion:
			return wire.VarValueQuaternion(vals)
		}
		b.unsupported(e.Span, "vector literal %s unknown carrier", p.Head)
		return wire.NewMsg(wire.MsgVarValue)
	}
	spec, ok := sema.VectorABISpec(sema.ScalarType(p.Carrier))
	if !ok || spec.Constructor == "" {
		b.unsupported(e.Span, "vector literal %s needs constructor intrinsic", p.Head)
		return wire.NewMsg(wire.MsgVarValue)
	}
	id, ok := b.apiID("Math.fcc", spec.Constructor)
	if !ok {
		b.diag(RuleEmitMissingID, e.Span, "vector constructor %s unresolved", spec.Constructor)
		return wire.NewMsg(wire.MsgVarValue)
	}
	args := make([]*wire.Msg, 0, len(p.Elems))
	for _, el := range p.Elems {
		args = append(args, b.emitValueExpr(fc, el))
	}
	m := callerMsg(b.posString(e.Span), "Invoke "+spec.Constructor, id, args, nil)
	if pid, ok := pinOf(p.Carrier); ok {
		m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(pid))
	}
	return funcVal(m)
}

// literalNumber reads a literal element's typed numeric value
// for the all-literal vector fast path. Representability is
// the frontend's verdict (I64OK/F64OK), exactly where the old
// re-parse reported failure.
func literalNumber(e *ir.Expr) (float64, bool) {
	if e == nil {
		return 0, false
	}
	if e.Kind == ir.ExprUnary {
		if p, ok := e.Payload.(*ir.UnaryPayload); ok && p.Value != nil {
			if v, ok2 := literalNumber(p.Value); ok2 {
				if shape, ok3 := unaryShapeOf(p.Op); ok3 {
					switch shape {
					case unaryNegMul:
						return -v, true
					case unaryPassthrough:
						return v, true
					}
				}
			}
		}
		return 0, false
	}
	if e.Kind != ir.ExprLiteral {
		return 0, false
	}
	lit, ok := e.Payload.(*ir.LiteralPayload)
	if !ok {
		return 0, false
	}
	switch lit.Value.Kind {
	case dialect.LitInt:
		if n, ok := lit.Value.Int64(); ok {
			return float64(n), true
		}
	case dialect.LitFloat, dialect.LitImag:
		if f, ok := lit.Value.Float64(); ok {
			return f, true
		}
	}
	return 0, false
}

// emitCastValue executes the sema-stamped literal-cast
// action: the verdict matrix lives in
// sema (cast_literal.go litCastAction) and arrives stamped
// on the payload; emit never re-derives it. Non-literal
// operands keep their wire shape. An unstamped literal is
// a lower omission and fails closed, never guessed.
func (b *builder) emitCastValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.CastPayload)
	target := p.Target
	if e.HasType {
		target = e.Type
	}
	v := p.Value
	if v.Kind == ir.ExprLiteral {
		if lit, ok := v.Payload.(*ir.LiteralPayload); ok {
			if !p.HasLitAction {
				b.unsupported(v.Span, "literal cast has no stamped action")
				return wire.NewMsg(wire.MsgVarValue)
			}
			switch p.LitAction {
			case dialect.CastLitKeepInt64:
				n, _ := lit.Value.Int64()
				return wire.VarValueInt64(uint64(n))
			case dialect.CastLitKeepInt:
				n, _ := lit.Value.Int64()
				return wire.VarValueInt(n)
			case dialect.CastLitZeroSlot:
				return b.zeroValue(target)
			default: // CastLitEncodeTarget
				return b.encodeLiteral(lit, target, v.Span)
			}
		}
	}
	return b.emitValueExpr(fc, v)
}

// emitEnumRefValue encodes a resolved enum item from its
// recorded typed value (checker-owned, Phase 8R Increment 4).
func (b *builder) emitEnumRefValue(e *ir.Expr, pl *sema.EnumValueRefPayload) *wire.Msg {
	v := pl.Value
	if v.Kind == 0 {
		b.unsupported(e.Span, "enum item %s.%s has no recorded value", pl.Enum.Name, pl.Member)
		return wire.NewMsg(wire.MsgVarValue)
	}
	// Entity-backed string enums (stock editor scene-node keys,
	// [element entity]): the snapshot ID string is an entity
	// reference operand, not a plain string (V1
	// EnumWireValue isEntity arm).
	if isEntityEnumBase(e, pl) && v.Kind == dialect.LitString {
		m := wire.NewMsg(wire.MsgVarValue)
		m.Set(wire.VarValue_EntityRefValue, wire.StringValue(v.StrVal()))
		return m
	}
	// Decode dispatch is table-only (carrier_behavior.go): a
	// carrier with its own decode family uses that family's
	// rows (missing row = undecodable); other carriers use the
	// per-kind defaults.
	carrier := enumBaseCarrier(e, pl)
	return b.runEnumDecode(carrier, v, e.Span)
}

// isEntityEnumBase reports whether an enum storage base is
// the entity carrier or an entity generic view (bare or
// entity<Comp>): by checker-recorded base shape, stamped IR
// payload shape, or resolved scalar carrier (D3) — payload
// inspection only, never oracle resolution.
func isEntityEnumBase(e *ir.Expr, pl *sema.EnumValueRefPayload) bool {
	if gp, ok := pl.Base.Payload.(*sema.GenericTypePayload); ok && pl.Base.Class == sema.TypeGeneric && gp.Family == dialect.FamilyEntity {
		return true
	}
	if gp, ok := e.Type.Payload.(*ir.GenericPayload); ok && e.Type.Class == ir.TypeGeneric && gp.Family == ir.FamilyEntity {
		return true
	}
	return scalarCarrierOf(e.Type) == dialect.BuiltinEntity
}

func enumBaseCarrier(e *ir.Expr, pl *sema.EnumValueRefPayload) dialect.BuiltinType {
	if car := scalarCarrierOf(e.Type); car != dialect.BuiltinUnknown {
		return car
	}
	// Checker-recorded scalar base (editor element enums whose
	// named type carries no resolved carrier stamp).
	if sp, ok := pl.Base.Payload.(*sema.ScalarTypePayload); ok {
		return sp.Carrier
	}
	return dialect.BuiltinUnknown
}

// funcPointValueMsg builds {ListValue:[receiver, graphID,
// slot], IsFuncPoint=1} without the IsList flag (V1 shape).
func (b *builder) funcPointValueMsg(receiver *wire.Msg, module string, slot int) *wire.Msg {
	if receiver == nil {
		receiver = wire.NewMsg(wire.MsgVarValue)
	}
	m := wire.NewMsg(wire.MsgVarValue)
	m.Add(wire.VarValue_ListValue, wire.MessageValue{Msg: receiver})
	m.Add(wire.VarValue_ListValue, wire.MessageValue{Msg: wire.VarValueString(b.graphID(module))})
	m.Add(wire.VarValue_ListValue, wire.MessageValue{Msg: wire.VarValueInt(int64(slot))})
	m.Set(wire.VarValue_IsFuncPoint, wire.VarintValue(1))
	return m
}

var _ = contract.Span{}
