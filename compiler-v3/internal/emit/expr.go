package emit

import (
	"strconv"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/wire"
)

// emitValueExpr lowers one IR expression in value position by its
// kind, dispatching members/calls by the sema Ref they carry.
func (b *builder) emitValueExpr(fc *fnCtx, e *ir.Expr) *wire.Msg {
	if e == nil {
		return wire.NewMsg(map[int][]any{})
	}
	switch e.Kind {
	case ir.ExprLiteral:
		return b.encodeLiteral(e.Payload.(*ir.LiteralPayload), e.Type, e.Span)
	case ir.ExprIdent:
		return b.emitIdentValue(fc, e)
	case ir.ExprEntityRef:
		if e.HasRef && e.Ref.Kind == sema.RefEntityRef && e.Ref.Global {
			return wire.FuncVal(b.entityCaller(e, "Invoke GetGlobalEntity", b.opcode(dialect.OpGlobalEntity)))
		}
		return wire.FuncVal(b.entityCaller(e, "Invoke ThisEntity", b.opcode(dialect.OpThisEntity)))
	case ir.ExprCall:
		m := b.emitCall(fc, e.Span, e, false)
		if m == nil {
			return wire.NewMsg(map[int][]any{})
		}
		return wire.FuncVal(m)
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
		return wire.ListVal(items)
	case ir.ExprMapLit:
		p := e.Payload.(*ir.MapPayload)
		var keys, vals []*wire.Msg
		for _, it := range p.Items {
			keys = append(keys, b.emitValueExpr(fc, it.Key))
			vals = append(vals, b.emitValueExpr(fc, it.Value))
		}
		return wire.NewMsg(map[int][]any{
			wire.VarValueFieldIsMap: wire.V64(1),
			wire.VarValueFieldMapValue: wire.Sub(wire.NewMsg(map[int][]any{
				wire.MapValueFieldKeys:   wire.MsgsToAny(keys),
				wire.MapValueFieldValues: wire.MsgsToAny(vals),
			})),
		})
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
		return wire.NewMsg(map[int][]any{
			wire.VarValueFieldListValue:      wire.MsgsToAny([]*wire.Msg{text, wire.ListVal(argVals)}),
			wire.VarValueFieldLocStringValue: wire.S1(wire.LocStringMarker),
		})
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
		return wire.NewMsg(map[int][]any{})
	case ir.ExprOutVar:
		return b.declareOutVar(fc, e)
	case ir.ExprIdentLiteral:
		return b.emitIdentLiteralValue(fc, e)
	case ir.ExprUnary:
		p := e.Payload.(*ir.UnaryPayload)
		return b.emitUnary(fc, e.Span, p.Op, p.Value)
	case ir.ExprBinary:
		return b.emitBinary(fc, e)
	default:
		b.unsupported(e.Span, "unsupported emit expr %s", exprKindName(e.Kind))
		return wire.NewMsg(map[int][]any{})
	}
}

// entityCaller builds a ThisEntity/GlobalEntity value caller with
// the entity ReturnType (stock carries f9 on entity singleton calls;
// V1 types them entity<Entity> / entity<Global>).
func (b *builder) entityCaller(e *ir.Expr, name string, op uint64) *wire.Msg {
	m := stmtCaller(e.Span, name, op, nil, nil)
	owner := "Entity"
	if e.HasRef && e.Ref.Kind == sema.RefEntityRef && e.Ref.Global {
		owner = "Global"
	}
	et := ir.TypeRef{Class: sema.ClassGeneric, Family: ast.FamilyEntity, Name: "entity", Args: []ir.TypeRef{{Name: owner}}}
	if id, ok := b.returnEntityID(et); ok && id != 0 {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
	}
	return m
}

func (b *builder) emitIdentValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.IdentPayload)
	name := p.Name
	if sl, ok := fc.lookup(name); ok {
		return wire.FuncVal(stmtCaller(e.Span, "Invoke GetLocalVarByIndex", b.opcode(dialect.OpGetLocalVarByIndex), []*wire.Msg{wire.VarValueInt(int64(sl.Index)), wire.VarValueString(sl.Pos)}, nil))
	}
	if fpos, ok := fc.fields[name]; ok {
		return wire.FuncVal(stmtCaller(e.Span, "Invoke GetSelfGraphProperty", b.opcode(dialect.OpGetSelfGraphProperty), []*wire.Msg{wire.VarValueString(fpos)}, nil))
	}
	if e.HasRef {
		switch e.Ref.Kind {
		case sema.RefEventValue:
			if e.Ref.HasID {
				return wire.VarValueInt64(e.Ref.ID)
			}
			if id, ok := b.allocEventID(name); ok {
				return wire.VarValueInt64(id)
			}
			b.unsupported(e.Span, "unsupported ident value %s (event ID unresolved)", name)
			return wire.VarValueInt64(0)
		case sema.RefGraphRef:
			return wire.VarValueString(b.graphIDFor(e.Ref.Module, e.Ref.Graph))
		case sema.RefFuncValue:
			if fi, ok := b.graphFuncs[e.Ref.Module][e.Ref.FuncName]; ok {
				return b.funcPointValueMsg(nil, fi.module, fi.slot)
			}
		case sema.RefTypeName:
			return wire.BoxedInt64Value(b.typeLiteralID(e.Type))
		}
	}
	if id, ok := b.allocEventID(name); ok {
		return wire.VarValueInt64(id)
	}
	b.unsupported(e.Span, "unsupported ident value %s (unresolved)", name)
	return wire.VarValueString(name)
}

func (b *builder) emitTupleValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.TuplePayload)
	declFields := []ir.Field(nil)
	if e.HasType && e.Type.HasSymbol {
		declFields = b.tupleFields[e.Type.SymbolID]
	}
	if len(declFields) == 0 {
		items := make([]*wire.Msg, 0, len(p.Fields))
		for _, f := range p.Fields {
			items = append(items, b.emitValueExpr(fc, f.Value))
		}
		return wire.ListVal(items)
	}
	written := map[string]*ir.Expr{}
	for _, f := range p.Fields {
		written[f.Name] = f.Value
	}
	items := make([]*wire.Msg, 0, len(declFields))
	for _, df := range declFields {
		if v, ok := written[df.Name]; ok {
			items = append(items, b.emitValueExpr(fc, v))
		} else {
			items = append(items, b.zeroValue(fieldTypeOf(&df)))
		}
	}
	return wire.ListVal(items)
}

func (b *builder) emitIndexValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.IndexPayload)
	spec, ok := collectionSpecFor(p.Object.Type)
	if !ok {
		b.unsupported(e.Span, "unsupported emit expr index on %s", typeNameOf(p.Object.Type))
		return wire.NewMsg(map[int][]any{})
	}
	id, ok := b.apiID(spec.Lib, spec.Read)
	if !ok {
		b.unsupported(e.Span, "unsupported emit expr index (collection API %s unresolved)", spec.Read)
		return wire.NewMsg(map[int][]any{})
	}
	base := b.emitValueExpr(fc, p.Object)
	key := b.emitValueExpr(fc, p.Index)
	// Stock collection-read f1 keys on the `[` token.
	pos := p.BracketSpan
	if posString(pos) == "" {
		pos = e.Span
	}
	return wire.FuncVal(stmtCaller(pos, "Invoke "+spec.Read, id, []*wire.Msg{base, key}, nil))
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
		b.unsupported(e.Span, "unsupported emit expr vector %s (unknown carrier)", p.Head)
		return wire.NewMsg(map[int][]any{})
	}
	spec, ok := dialect.VectorABIOf(p.Carrier)
	if !ok || spec.Constructor == "" {
		b.unsupported(e.Span, "unsupported emit expr vector %s (needs constructor intrinsic)", p.Head)
		return wire.NewMsg(map[int][]any{})
	}
	id, ok2 := b.apiID("Math.fcc", spec.Constructor)
	if !ok2 {
		b.unsupported(e.Span, "unsupported emit expr vector %s (constructor %s unresolved)", p.Head, spec.Constructor)
		return wire.NewMsg(map[int][]any{})
	}
	args := make([]*wire.Msg, 0, len(p.Elems))
	for _, el := range p.Elems {
		args = append(args, b.emitValueExpr(fc, el))
	}
	m := stmtCaller(e.Span, "Invoke "+spec.Constructor, id, args, nil)
	if tid := b.storageTypeID(ir.TypeRef{Carrier: p.Carrier, Name: p.Head}); tid != 0 {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(tid)
	}
	return wire.FuncVal(m)
}

func literalNumber(e *ir.Expr) (float64, bool) {
	if e == nil || e.Kind != ir.ExprLiteral {
		return 0, false
	}
	lit, ok := e.Payload.(*ir.LiteralPayload)
	if !ok {
		return 0, false
	}
	switch lit.Kind {
	case ast.LitInt:
		n, ok := parseIntLiteral(lit.Text, lit.Neg)
		return float64(n), ok
	case ast.LitFloat:
		return parseFloatLiteral(lit.Text, lit.Neg)
	}
	return 0, false
}

// emitCastValue (V1 bind-time cast semantics): literal operands
// re-encode through the target carrier (reading target zero on
// carrier mismatch); non-literals keep their wire shape (retag).
func (b *builder) emitCastValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.CastPayload)
	target := p.Target
	if e.HasType {
		target = e.Type
	}
	v := p.Value
	if v.Kind == ir.ExprLiteral {
		if lit, ok := v.Payload.(*ir.LiteralPayload); ok {
			tc := carrierOf(target)
			switch lit.Kind {
			case ast.LitNil:
				return b.zeroValue(target)
			case ast.LitInt:
				n, _ := parseIntLiteral(lit.Text, lit.Neg)
				switch {
				case tc == dialect.BuiltinInt64:
					return wire.VarValueInt64(uint64(n))
				case tc == dialect.BuiltinInt:
					return wire.VarValueInt(n)
				case tc == dialect.BuiltinFloat || tc == dialect.BuiltinBigFloat:
					return b.zeroValue(target)
				}
			case ast.LitFloat:
				if tc == dialect.BuiltinInt || tc == dialect.BuiltinFloat {
					return b.zeroValue(target)
				}
			default:
				if litCarrier(lit.Kind) == tc {
					return b.encodeLiteral(lit, target, v.Span)
				}
				if dialect.CarrierOf(tc).Scalar != dialect.ScalarUnknown || tc.IsVectorCarrier() {
					return b.zeroValue(target)
				}
			}
		}
	}
	return b.emitValueExpr(fc, v)
}

func litCarrier(k ast.LiteralKind) dialect.BuiltinType {
	switch k {
	case ast.LitInt:
		return dialect.BuiltinInt
	case ast.LitFloat:
		return dialect.BuiltinFloat
	case ast.LitString:
		return dialect.BuiltinString
	case ast.LitBool:
		return dialect.BuiltinBool
	case ast.LitColor:
		return dialect.BuiltinColor
	}
	return dialect.BuiltinUnknown
}

func (b *builder) emitIdentLiteralValue(fc *fnCtx, e *ir.Expr) *wire.Msg {
	_ = fc
	p := e.Payload.(*ir.IdentLiteralPayload)
	tn := typeNameOf(p.Type)
	if v, ok := b.qualifiedEnumValue(tn, p.Name); ok {
		return v
	}
	// Project enum fallback: decode from the sema symbol's members
	// (same auto-increment rule sema uses for RefEnumValue).
	if b.ix != nil && p.Type.HasSymbol {
		if sym, ok := b.ix.Lookup(p.Type.SymbolID); ok && sym != nil {
			if v, ok2 := decodeEnumMember(sym, p.Name); ok2 {
				return v
			}
		}
	}
	b.unsupported(e.Span, "unsupported ident literal %s.%s (enum value unresolved)", tn, p.Name)
	return wire.NewMsg(map[int][]any{})
}

func decodeEnumMember(sym *sema.Symbol, member string) (*wire.Msg, bool) {
	next := int64(0)
	for _, m := range sym.EnumMembers {
		text := ""
		isStr := false
		if lit, ok := m.Value.(*ast.LiteralExpr); ok && lit != nil {
			text = lit.Text
			isStr = lit.Kind == ast.LitString
			if lit.Kind == ast.LitInt {
				if n, ok2 := parseIntLiteral(lit.Text, lit.Neg); ok2 {
					next = n + 1
				}
			}
		} else {
			text = strconv.FormatInt(next, 10)
			next++
		}
		if m.Name == member {
			if isStr {
				return wire.VarValueString(unquoteString(text)), true
			}
			n, ok := parseIntLiteral(strings.TrimSuffix(strings.TrimPrefix(text, "\""), "\""), false)
			if !ok {
				return nil, false
			}
			if sym.ElementType != nil {
				if bt, ok2 := dialect.BuiltinByName(sym.ElementType.Type.Name); ok2 && bt == dialect.BuiltinInt64 {
					return wire.VarValueInt64(uint64(n)), true
				}
			}
			return wire.VarValueInt(n), true
		}
	}
	return nil, false
}

// qualifiedEnumValue encodes an enum member from mirror/editor enum
// tables (mirror/editor values only; project enums use the symbol
// fallback above).
func (b *builder) qualifiedEnumValue(typeName, member string) (*wire.Msg, bool) {
	if b.gen == nil || typeName == "" {
		return nil, false
	}
	if b.gen.Mirror != nil {
		if items, ok := b.gen.Mirror.EnumItems[typeName]; ok {
			if raw, ok2 := items[member]; ok2 {
				if strings.HasPrefix(raw, "\"") && strings.HasSuffix(raw, "\"") && len(raw) >= 2 {
					return wire.VarValueString(raw[1 : len(raw)-1]), true
				}
				if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
					return wire.VarValueInt(n), true
				}
				return nil, false
			}
		}
	}
	if snap := b.gen.Editor; snap != nil {
		if v, ok := snap.EnumMemberValue(typeName, member); ok {
			if v.IsString {
				return wire.VarValueString(v.Str), true
			}
			return wire.VarValueInt(v.Integer), true
		}
	}
	return nil, false
}

// funcPointValueMsg builds {ListValue:[receiver, graphID, slot], IsFuncPoint=1}.
func (b *builder) funcPointValueMsg(receiver *wire.Msg, module string, slot int) *wire.Msg {
	if receiver == nil {
		receiver = wire.NewMsg(map[int][]any{})
	}
	return wire.NewMsg(map[int][]any{
		wire.VarValueFieldListValue:   wire.MsgsToAny([]*wire.Msg{receiver, wire.VarValueString(b.graphID(module)), wire.VarValueInt(int64(slot))}),
		wire.VarValueFieldIsFuncPoint: wire.V64(1),
	})
}

// emitMemberValue lowers member reads by sema Ref (exhaustive over
// RefKinds that resolve in value position).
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
