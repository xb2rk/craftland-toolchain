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

// fnCtx carries emit-time frame state. Local slots are recomputed
// here in walk order (params, then declarations; sibling blocks
// recycle) matching V1 bindBlockFrom numbering; IR slot fields from
// lower are informational and agree by construction.
type fnCtx struct {
	b         *builder
	graph     *ir.Graph
	module    string
	graphName string
	scope     *scope
	nextSlot  int
	baseSlot  int
	fields    map[string]string // own graph field name -> decl pos
}

type localSlot struct {
	Name  string
	Pos   string
	Type  ir.TypeRef
	Index int
}

type scope struct {
	parent *scope
	slots  map[string]localSlot
}

func newScope(parent *scope) *scope { return &scope{parent: parent, slots: map[string]localSlot{}} }

func (s *scope) lookup(name string) (localSlot, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if sl, ok := cur.slots[name]; ok {
			return sl, true
		}
	}
	return localSlot{}, false
}

func (f *fnCtx) declare(name, pos string, t ir.TypeRef) localSlot {
	sl := localSlot{Name: name, Pos: pos, Type: t, Index: f.nextSlot}
	f.scope.slots[name] = sl
	f.nextSlot++
	return sl
}

func (f *fnCtx) lookup(name string) (localSlot, bool) {
	return f.scope.lookup(name)
}

func (b *builder) emitStmts(fc *fnCtx, blk *ir.Block) []*wire.Msg {
	if blk == nil {
		return nil
	}
	out := make([]*wire.Msg, 0, len(blk.Stmts))
	for _, s := range blk.Stmts {
		out = append(out, b.emitStmt(fc, s)...)
	}
	return out
}

// emitScoped emits statements in a child scope with slot restore.
func (b *builder) emitScoped(fc *fnCtx, stmts []*ir.Stmt) []*wire.Msg {
	parent := fc.scope
	savedSlot, savedBase := fc.nextSlot, fc.baseSlot
	fc.scope = newScope(parent)
	fc.baseSlot = savedSlot
	out := make([]*wire.Msg, 0, len(stmts))
	for _, s := range stmts {
		out = append(out, b.emitStmt(fc, s)...)
	}
	fc.scope = parent
	fc.nextSlot = savedSlot
	fc.baseSlot = savedBase
	return out
}

func (b *builder) emitStmt(fc *fnCtx, s *ir.Stmt) []*wire.Msg {
	switch s.Kind {
	case ir.StmtReturn:
		p := s.Payload.(*ir.ReturnPayload)
		v := wire.NewMsg(map[int][]any{})
		if p.Value != nil {
			v = b.emitValueExpr(fc, p.Value)
		}
		return one(stmtCaller(s.Span, "Invoke ProcessCtlReturn", b.opcode(dialect.OpProcessCtlReturn), []*wire.Msg{v}, nil))
	case ir.StmtVarDecl:
		p := s.Payload.(*ir.VarDeclPayload)
		pos := posString(p.NameSpan)
		if pos == "" {
			pos = posString(s.Span)
		}
		slotType := ir.TypeRef{}
		if p.Declared != nil {
			slotType = *p.Declared
		} else if p.Init != nil {
			slotType = p.Init.Type
		}
		// V1 bindLocal order: bind initializer (committing its
		// out-vars) BEFORE declaring this variable's slot.
		init := b.zeroValue(slotType)
		if p.Init != nil {
			init = b.emitValueExpr(fc, p.Init)
		}
		fc.declare(p.Name, pos, slotType)
		typeInfo := wire.NewMsg(map[int][]any{wire.VarValueFieldIsInt64: wire.V64(1)})
		if tid, ok := b.storageTypeIDOK(slotType); ok {
			if tid != 0 {
				typeInfo.V[wire.VarValueFieldInt64Value] = wire.V64(tid)
			}
		} else if typePresent(slotType) {
			b.unsupported(p.NameSpan, "unsupported emit local decl %s (unresolved storage type ID)", p.Name)
		}
		// Stock DefLocalVar f1 keys on the name token, not the stmt span.
		callerSpan := p.NameSpan
		if posString(callerSpan) == "" {
			callerSpan = s.Span
		}
		return one(statementCaller(callerSpan, "Invoke DefLocalVar", b.opcode(dialect.OpDefLocalVar), []*wire.Msg{wire.VarValueString(pos), init, typeInfo}, nil))
	case ir.StmtAssign:
		p := s.Payload.(*ir.AssignPayload)
		return b.emitAssignOp(fc, s.Span, p.Target, p.Op, p.Value)
	case ir.StmtSelfModify:
		p := s.Payload.(*ir.SelfModifyPayload)
		op := ast.AssignOpAdd
		if !p.Inc {
			op = ast.AssignOpSub
		}
		oneLit := &ir.Expr{Kind: ir.ExprLiteral, Span: s.Span, Type: ir.TypeRef{Class: sema.ClassScalar, Carrier: dialect.BuiltinInt, Name: "int"}, HasType: true, Payload: &ir.LiteralPayload{Kind: ast.LitInt, Text: "1"}}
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
		return one(statementCaller(s.Span, "Invoke ProcessCtlWhile", b.opcode(dialect.OpProcessCtlWhile), params, subs))
	case ir.StmtFor:
		return one(b.emitFor(fc, s))
	case ir.StmtSwitch:
		return b.emitSwitch(fc, s)
	case ir.StmtBreak:
		return one(statementCaller(s.Span, "Invoke ProcessCtlBreak", b.opcode(dialect.OpProcessCtlBreak), nil, nil))
	case ir.StmtContinue:
		return one(statementCaller(s.Span, "Invoke ProcessCtlContinue", b.opcode(dialect.OpProcessCtlContinue), nil, nil))
	case ir.StmtBlock:
		p := s.Payload.(*ir.BlockPayload)
		return b.emitScoped(fc, p.Block.Stmts)
	case ir.StmtExpr:
		p := s.Payload.(*ir.ExprStmtPayload)
		if p.Expr != nil && p.Expr.Kind == ir.ExprCall {
			return one(b.emitCall(fc, s.Span, p.Expr, true))
		}
		b.unsupported(s.Span, "unsupported emit expr-stmt %s", exprKindName(p.Expr.Kind))
		return nil
	case ir.StmtCall:
		p := s.Payload.(*ir.CallStmtPayload)
		return one(b.emitCall(fc, s.Span, p.Call, true))
	default:
		b.unsupported(s.Span, "unsupported emit stmt kind %d", s.Kind)
		return nil
	}
}

type ifArm struct {
	cond *ir.Expr // nil = else arm
	body *ir.Block
	pos  contract.Span // else-arm CodeBlock f1 (else keyword)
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
			posSpan = a.cond.Span
		}
		if posString(posSpan) == "" && a.body != nil {
			posSpan = a.body.Span
		}
		subs = append(subs, b.emitCodeBlock(fc, a.body, posSpan))
	}
	return statementCaller(span, "Invoke ProcessCtlIf", b.opcode(dialect.OpProcessCtlIf), params, subs)
}

func (b *builder) emitIf(fc *fnCtx, span contract.Span, p *ir.IfPayload) *wire.Msg {
	arms := []ifArm{{cond: p.Cond, body: p.Then}}
	els := p.Else
	elseSpan := p.ElseSpan
	for els != nil && els.Kind == ir.StmtIf {
		ep := els.Payload.(*ir.IfPayload)
		arms = append(arms, ifArm{cond: ep.Cond, body: ep.Then})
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

// emitSwitch desugars to an if-chain over equality arms (no stock
// switch opcode exists in the pinned table; V1 had no switch
// lowering — parity harness will confirm the shape).
func (b *builder) emitSwitch(fc *fnCtx, s *ir.Stmt) []*wire.Msg {
	p := s.Payload.(*ir.SwitchPayload)
	arms := []ifArm{}
	for _, c := range p.Clauses {
		if c.IsDefault || c.Value == nil {
			arms = append(arms, ifArm{cond: nil, body: c.Body})
			continue
		}
		eq := &ir.Expr{
			Kind: ir.ExprBinary, Span: s.Span,
			Type:    ir.TypeRef{Class: sema.ClassScalar, Carrier: dialect.BuiltinBool, Name: "bool"},
			HasType: true,
			Payload: &ir.BinaryPayload{Op: ast.OpEq, Left: p.Subject, Right: c.Value},
		}
		arms = append(arms, ifArm{cond: eq, body: c.Body})
	}
	if len(arms) == 0 {
		return nil
	}
	return one(b.emitIfArms(fc, s.Span, arms))
}

func (b *builder) emitCodeBlock(fc *fnCtx, blk *ir.Block, posSpan contract.Span) *wire.Msg {
	var body []*wire.Msg
	if blk != nil {
		body = b.emitScoped(fc, blk.Stmts)
	}
	m := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName:   wire.S1("CodeBlock"),
		wire.FuncCallerFieldType:   wire.V64(b.opcode(dialect.OpCodeBlock)),
		wire.FuncCallerFieldParams: wire.Sub(wire.ListVal(nil)),
	})
	// Stock CodeBlock f1 keys on the arm condition span (else-if
	// included); pure else arms fall back to the block span.
	if p := posString(posSpan); p != "" {
		m.V[wire.FuncCallerFieldID] = wire.S1(p)
	}
	if len(body) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = wire.MsgsToAny(body)
	}
	return m
}

func (b *builder) emitFor(fc *fnCtx, s *ir.Stmt) *wire.Msg {
	p := s.Payload.(*ir.ForPayload)
	if p.Range != nil {
		r := p.Range
		iter := b.emitValueExpr(fc, r.Collection)
		parent := fc.scope
		savedSlot, savedBase := fc.nextSlot, fc.baseSlot
		fc.scope = newScope(parent)
		fc.baseSlot = savedSlot
		defer func() { fc.scope = parent; fc.nextSlot = savedSlot; fc.baseSlot = savedBase }()
		keyTyp, valTyp := rangeVarTypes(r.Collection.Type)
		kPos := posString(r.KeySpan)
		if kPos == "" {
			kPos = posString(s.Span)
		}
		vPos := posString(r.ValSpan)
		if vPos == "" {
			vPos = posString(s.Span)
		}
		if r.Key != "" {
			fc.declare(r.Key, kPos, keyTyp)
		}
		if r.Value != "" {
			fc.declare(r.Value, vPos, valTyp)
		}
		body := b.emitStmts(fc, p.Body)
		return statementCaller(s.Span, "Invoke ProcessCtlForLoopRange", b.opcode(dialect.OpProcessCtlForRange), []*wire.Msg{wire.VarValueString(kPos), wire.VarValueString(vPos), iter}, body)
	}
	if p.Clause == nil {
		b.unsupported(s.Span, "unsupported emit for (missing clause)")
		return nil
	}
	cl := p.Clause
	parent := fc.scope
	savedSlot, savedBase := fc.nextSlot, fc.baseSlot
	fc.scope = newScope(parent)
	fc.baseSlot = savedSlot
	defer func() { fc.scope = parent; fc.nextSlot = savedSlot; fc.baseSlot = savedBase }()
	iPos := posString(cl.VarSpan)
	if iPos == "" {
		iPos = posString(s.Span)
	}
	fc.declare(cl.Var, iPos, ir.TypeRef{Class: sema.ClassScalar, Carrier: dialect.BuiltinInt, Name: "int"})
	start := b.emitValueExpr(fc, cl.Start)
	end := b.emitValueExpr(fc, cl.End)
	var step *wire.Msg
	if cl.Step != nil {
		step = b.emitValueExpr(fc, cl.Step)
	} else {
		sv, ok1 := literalIntExpr(cl.Start)
		ev, ok2 := literalIntExpr(cl.End)
		if !ok1 || !ok2 {
			b.unsupported(s.Span, "unsupported emit numeric-for (implicit step needs literal bounds)")
			return nil
		}
		st := int64(1)
		if sv > ev {
			st = -1
		}
		step = wire.VarValueInt(st)
	}
	body := b.emitStmts(fc, p.Body)
	return statementCaller(s.Span, "Invoke ProcessCtlForIndex", b.opcode(dialect.OpProcessCtlForIndex), []*wire.Msg{wire.VarValueString(iPos), start, end, step}, body)
}

func rangeVarTypes(coll ir.TypeRef) (key, val ir.TypeRef) {
	key = ir.TypeRef{Class: sema.ClassScalar, Carrier: dialect.BuiltinInt, Name: "int"}
	if coll.Family == ast.FamilyMap {
		if len(coll.Args) > 0 {
			key = coll.Args[0]
		}
		if len(coll.Args) > 1 {
			val = coll.Args[1]
		}
		return key, val
	}
	if len(coll.Args) > 0 {
		val = coll.Args[0]
	}
	return key, val
}

func literalIntExpr(e *ir.Expr) (int64, bool) {
	if e == nil || e.Kind != ir.ExprLiteral {
		return 0, false
	}
	lit, ok := e.Payload.(*ir.LiteralPayload)
	if !ok || lit.Kind != ast.LitInt {
		return 0, false
	}
	return parseIntLiteral(lit.Text, lit.Neg)
}

// emitAssignOp lowers plain/compound/++-- assignment by target shape,
// dispatching members by their sema Ref.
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
	// Define types over string carry ScalarString (sema carrier), so
	// the scalar domain decides, not just the builtin carrier tag.
	return carrierOf(t) == dialect.BuiltinString || t.Scalar == dialect.ScalarString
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

func exprKindName(k ir.ExprKind) string {
	switch k {
	case ir.ExprLiteral:
		return "literal"
	case ir.ExprIdent:
		return "ident"
	case ir.ExprEntityRef:
		return "entity_ref"
	case ir.ExprMember:
		return "member"
	case ir.ExprIndex:
		return "index"
	case ir.ExprCall:
		return "call"
	case ir.ExprUnary:
		return "unary"
	case ir.ExprBinary:
		return "binary"
	case ir.ExprCast:
		return "cast"
	case ir.ExprTypeof:
		return "typeof"
	case ir.ExprListLit:
		return "list"
	case ir.ExprMapLit:
		return "map"
	case ir.ExprTupleLit:
		return "tuple"
	case ir.ExprVectorLit:
		return "vector"
	case ir.ExprOutVar:
		return "outvar"
	case ir.ExprGenericPostfix:
		return "generic_postfix"
	case ir.ExprIdentLiteral:
		return "ident_literal"
	case ir.ExprAnonFunc:
		return "anon_func"
	case ir.ExprLocString:
		return "locstring"
	default:
		return "expr"
	}
}
