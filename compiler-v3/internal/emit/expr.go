package emit

import (
	"strconv"
	"strings"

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
	var sym *sema.Symbol
	if b.ix != nil && p.Type.HasSymbol {
		if s2, ok := b.ix.Lookup(p.Type.SymbolID); ok {
			sym = s2
		}
	}
	if text, isStr, boxed, ok := b.enumMemberValue(sym, tn, p.Name); ok {
		if isStr {
			s := unquoteString(text)
			if b.enumElementIsEntity(p.Type) {
				return wire.NewMsg(map[int][]any{wire.VarValueFieldEntityRefValue: wire.S1(s)})
			}
			return wire.VarValueString(s)
		}
		n, ok2 := parseIntLiteral(text, false)
		if !ok2 {
			b.unsupported(e.Span, "unsupported ident literal %s.%s (undecodable enum value)", tn, p.Name)
			return wire.NewMsg(map[int][]any{})
		}
		if boxed {
			return wire.VarValueInt64(uint64(n))
		}
		return wire.VarValueInt(n)
	}
	b.unsupported(e.Span, "unsupported ident literal %s.%s (enum value unresolved)", tn, p.Name)
	return wire.NewMsg(map[int][]any{})
}

// enumMemberValue resolves an enum member to its literal text in
// mirror -> editor -> header order (V1 qualifiedEnumValue order).
// Text keeps JSON quoting for string values; boxed follows the
// [element T] carrier rule shared with sema's recordEnumRef.
func (b *builder) enumMemberValue(sym *sema.Symbol, typeName, member string) (text string, isStr bool, boxed bool, ok bool) {
	if sym != nil && sym.ElementType != nil {
		if bt, ok2 := dialect.BuiltinByName(sym.ElementType.Type.Name); ok2 {
			switch bt {
			case dialect.BuiltinInt64, dialect.BuiltinTypeType, dialect.BuiltinEventID, dialect.BuiltinProperty:
				boxed = true
			}
		}
	}
	if b.gen != nil && b.gen.Mirror != nil {
		if items, ok2 := b.gen.Mirror.EnumItems[typeName]; ok2 {
			if raw, ok3 := items[member]; ok3 && raw != "" {
				return raw, strings.HasPrefix(raw, "\""), boxed, true
			}
		}
	}
	if b.gen != nil && b.gen.Editor != nil {
		if v, ok2 := b.gen.Editor.EnumMemberValue(typeName, member); ok2 {
			if v.IsString {
				return v.Str, true, boxed, true
			}
			return strconv.FormatInt(v.Integer, 10), false, boxed, true
		}
	}
	if sym == nil {
		return "", false, false, false
	}
	next := int64(0)
	for _, m := range sym.EnumMembers {
		text = ""
		isStr = false
		if lit, ok2 := m.Value.(*ast.LiteralExpr); ok2 && lit != nil {
			text = lit.Text
			isStr = lit.Kind == ast.LitString
			if lit.Kind == ast.LitInt {
				if n, ok3 := parseIntLiteral(lit.Text, lit.Neg); ok3 {
					next = n + 1
					if lit.Neg && !strings.HasPrefix(text, "-") {
						text = "-" + strings.TrimPrefix(text, "-")
					}
				}
			}
		} else {
			text = strconv.FormatInt(next, 10)
			next++
		}
		if m.Name == member && text != "" {
			return text, isStr, boxed, true
		}
	}
	return "", false, false, false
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
