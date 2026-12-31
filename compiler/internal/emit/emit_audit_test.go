package emit_test

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/wire"
)

// TestEmitZeroValues pins zero encodings for every carrier
// with a ZeroKind fact — including BigFloat, whose zero is
// spelled by the encoder (audit finding B1).
func TestEmitZeroValues(t *testing.T) {
	var fields []ir.Field
	var carriers []dialect.BuiltinType
	for _, row := range dialect.AllCarriers() {
		if row.ZeroKind == dialect.ZeroNone {
			continue
		}
		typ := scalar(row.Type)
		carriers = append(carriers, row.Type)
		fields = append(fields, ir.Field{
			Name: row.Name, NameSpan: sp(2+len(fields), 3), Type: &typ,
			Span: sp(2+len(fields), 3),
		})
	}
	files := []*ir.File{{
		Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{Name: "Main", Module: "Assets/Main.fcg", Span: sp(1, 1), Fields: fields},
	}}
	res := runEmit(t, files, emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(testMirror()).APIID)})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	vars := res.Graphs[0].Msg.GetMessages(wire.Graph_Variables)
	if len(vars) != len(carriers) {
		t.Fatalf("vars = %d, want %d", len(vars), len(carriers))
	}
	for i, car := range carriers {
		v := vars[i].GetMessage(wire.VarDef_Value)
		if v == nil || len(v.V) == 0 {
			t.Errorf("carrier %s zero value missing", car.Name())
			continue
		}
		switch car {
		case dialect.BuiltinBigFloat:
			if v.GetMessage(wire.VarValue_BigFloatValue) == nil {
				t.Errorf("BigFloat zero = %+v, want BigFloatValue submessage", v.V)
			}
		case dialect.BuiltinInt64:
			if iv, _ := v.GetVar(wire.VarValue_IsInt64); iv != 1 {
				t.Errorf("int64 zero IsInt64 = %d, want boxed", iv)
			}
		case dialect.BuiltinFloat:
			if len(v.Values(wire.VarValue_FloatValue)) == 0 {
				t.Errorf("float zero field missing")
			}
		case dialect.BuiltinVector3:
			// All-zero components omit their payload bytes; the
			// field itself must still be present.
			if len(v.Values(wire.VarValue_Vector3Value)) == 0 {
				t.Errorf("vector3 zero field missing")
			}
		}
	}
}

// TestEmitMemberAssigns pins every member-assign shape
// (audit: this family was at 0% coverage).
func TestEmitMemberAssigns(t *testing.T) {
	intT := intType()
	strT := scalar(dialect.BuiltinString)
	floatT := scalar(dialect.BuiltinFloat)
	vec3T := scalar(dialect.BuiltinVector3)
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(withMirror(propRegistry(), stmtMirror()).APIID)}
	mainGraphID := sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Main.fcg"}, Kind: sema.KindGraph, Name: "Main"}

	mk := func(target *ir.Expr, op ir.AssignOp, value *ir.Expr) ir.Func {
		return ir.Func{
			Name: "F", NameSpan: sp(2, 6), Span: sp(2, 1),
			Params: []ir.Param{
				{Name: "subject", NameSpan: sp(2, 10), Type: scalar(dialect.BuiltinEntity), Slot: 0, Span: sp(2, 10)},
				{Name: "p", NameSpan: sp(2, 20), Type: intT, Slot: 1, Span: sp(2, 20)},
				{Name: "v", NameSpan: sp(2, 26), Type: vec3T, Slot: 2, Span: sp(2, 26)},
			},
			Body: &ir.Block{Span: sp(2, 32), Stmts: []*ir.Stmt{
				{Kind: ir.StmtAssign, Span: sp(3, 3), Payload: &ir.AssignPayload{Op: op, Target: target, Value: value}},
			}},
		}
	}
	postfix := func(host *ir.Expr, argName string) *ir.Expr {
		return &ir.Expr{
			Kind: ir.ExprGenericPostfix, Span: host.Span, Type: host.Type, HasType: true,
			Payload: &ir.GenericPostfixPayload{Object: host, Args: []ir.TypeRef{{Class: ir.TypeNamed, Payload: &ir.NamedTypePayload{Name: argName}}}},
		}
	}
	subject := func() *ir.Expr {
		return localIdent("subject", 0, scalar(dialect.BuiltinEntity), sp(3, 3))
	}

	// Property plain write -> SetReplicationData.
	propTarget := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(3, 3), Type: strT, HasType: true,
		Ref: sema.NewPropertyRef(viewCompID, "Title", false),
		Payload: &ir.MemberPayload{
			Object: postfix(subject(), "View"), Name: "Title",
			NameSpan: sp(3, 22), DotSpan: sp(3, 21),
			Prop: &ir.PropStamp{ID: 5555},
		},
	}
	subs, bag := emitFuncBody(t, mk(propTarget, ir.AssignOpEq, litExpr(dialect.LitString, `"x"`, strT, sp(3, 30))), deps)
	if bag.HasErrors() || len(subs) != 1 {
		t.Fatalf("property assign subs=%d diags=%v", len(subs), bag.Items())
	}
	if name := subs[0].GetString(wire.FuncCaller_Name); name != "Invoke SetReplicationData" {
		t.Errorf("property assign name = %q", name)
	}
	pp := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(pp) != 4 {
		t.Fatalf("property params = %d", len(pp))
	}
	if pid, _ := pp[1].GetVar(wire.VarValue_Int64Value); pid != 5555 {
		t.Errorf("property pid = %d, want 5555", pid)
	}
	if mv, _ := pp[3].GetVar(wire.VarValue_IntValue); mv != 0 {
		t.Errorf("property plain mode = %d", mv)
	}
	if rt, _ := subs[0].GetVar(wire.FuncCaller_ReturnType); rt != dialect.RetSub.Uint64() {
		t.Errorf("property assign ReturnType = %d, want RetSub", rt)
	}

	// Property string compound -> Get + Connect + Set(mode 0).
	subs, bag = emitFuncBody(t, mk(propTarget, ir.AssignOpAdd, litExpr(dialect.LitString, `"y"`, strT, sp(3, 30))), deps)
	if bag.HasErrors() || len(subs) != 1 {
		t.Fatalf("property compound subs=%d diags=%v", len(subs), bag.Items())
	}
	pp = subs[0].GetMessages(wire.FuncCaller_Params)
	concat := callerOf(t, pp[2])
	if name := concat.GetString(wire.FuncCaller_Name); name != "Invoke Connect" {
		t.Errorf("property compound rhs = %q, want Connect", name)
	}
	if mv, _ := pp[3].GetVar(wire.VarValue_IntValue); mv != 0 {
		t.Errorf("property compound mode = %d, want 0", mv)
	}

	// Graph field cross-graph write -> SetGraphProperty.
	gfTarget := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(3, 3), Type: intT, HasType: true,
		Ref: sema.NewGraphFieldRef(otherGraphID, "Hits", false),
		Payload: &ir.MemberPayload{
			Object: identE("Other", -1, sema.NewGraphRef(otherGraphID, true), scalar(dialect.BuiltinStaticScriptID), sp(3, 3)),
			Name:   "Hits", NameSpan: sp(3, 9), DotSpan: sp(3, 8),
			Receiver: &ir.ReceiverStamp{ReturnID: 424242},
		},
	}
	subs, bag = emitFuncBody(t, mk(gfTarget, ir.AssignOpEq, litExpr(dialect.LitInt, "1", intT, sp(3, 16))), deps, otherGraphFile())
	if bag.HasErrors() || len(subs) != 1 {
		t.Fatalf("graphfield assign subs=%d diags=%v", len(subs), bag.Items())
	}
	if code, _ := subs[0].GetVar(wire.FuncCaller_Type); code != 2002 {
		t.Errorf("graphfield opcode = %d, want SetGraphProperty 2002", code)
	}
	gp := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(gp) != 5 {
		t.Fatalf("graphfield params = %d", len(gp))
	}
	if gid := gp[1].GetString(wire.VarValue_StringValue); gid != "own://./Assets/Other.fcg" {
		t.Errorf("graphfield gid = %q", gid)
	}

	// Self graph field write via type head -> SetSelfGraphProperty.
	selfTarget := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(3, 3), Type: intT, HasType: true,
		Ref: sema.NewGraphFieldRef(mainGraphID, "Score", false),
		Payload: &ir.MemberPayload{
			Object: identE("Main", -1, sema.NewGraphRef(mainGraphID, false), scalar(dialect.BuiltinScriptID), sp(3, 3)),
			Name:   "Score", NameSpan: sp(3, 8), DotSpan: sp(3, 7),
		},
	}
	subs, bag = emitFuncBody(t, mk(selfTarget, ir.AssignOpEq, litExpr(dialect.LitInt, "1", intT, sp(3, 16))), deps)
	if bag.HasErrors() || len(subs) != 1 {
		t.Fatalf("self graphfield subs=%d diags=%v", len(subs), bag.Items())
	}
	if code, _ := subs[0].GetVar(wire.FuncCaller_Type); code != 2013 {
		t.Errorf("self graphfield opcode = %d, want SetSelfGraphProperty 2013", code)
	}

	// Self graph field write via postfix receiver ->
	// SetSelfGraphProperty too (stock probe 2026-12-30:
	// thisEntity<Main>.Score and e<Main>.Score both encode
	// self; the discriminator is the target module, not the
	// receiver shape).
	selfPostfixTarget := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(3, 3), Type: intT, HasType: true,
		Ref: sema.NewGraphFieldRef(mainGraphID, "Score", false),
		Payload: &ir.MemberPayload{
			Object: postfix(localIdent("subject", 0, scalar(dialect.BuiltinEntity), sp(3, 3)), "Main"),
			Name:   "Score", NameSpan: sp(3, 24), DotSpan: sp(3, 23),
		},
	}
	subs, bag = emitFuncBody(t, mk(selfPostfixTarget, ir.AssignOpEq, litExpr(dialect.LitInt, "1", intT, sp(3, 31))), deps)
	if bag.HasErrors() || len(subs) != 1 {
		t.Fatalf("self postfix subs=%d diags=%v", len(subs), bag.Items())
	}
	if code, _ := subs[0].GetVar(wire.FuncCaller_Type); code != 2013 {
		t.Errorf("self postfix opcode = %d, want SetSelfGraphProperty 2013", code)
	}

	// Cross-graph string compound via alias head ->
	// GetGraphProperty + Connect + SetGraphProperty(mode 0),
	// never a plain assign of the RHS (stock probe
	// 2026-12-30).
	strTarget := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(3, 3), Type: strT, HasType: true,
		Ref: sema.NewGraphFieldRef(otherGraphID, "Hits", false),
		Payload: &ir.MemberPayload{
			Object: identE("Other", -1, sema.NewGraphRef(otherGraphID, true), scalar(dialect.BuiltinStaticScriptID), sp(3, 3)),
			Name:   "Hits", NameSpan: sp(3, 9), DotSpan: sp(3, 8),
			Receiver: &ir.ReceiverStamp{ReturnID: 424242},
		},
	}
	subs, bag = emitFuncBody(t, mk(strTarget, ir.AssignOpAdd, litExpr(dialect.LitString, `"y"`, strT, sp(3, 16))), deps, otherGraphFile())
	if bag.HasErrors() || len(subs) != 1 {
		t.Fatalf("alias string compound subs=%d diags=%v", len(subs), bag.Items())
	}
	if code, _ := subs[0].GetVar(wire.FuncCaller_Type); code != 2002 {
		t.Errorf("alias string compound opcode = %d, want SetGraphProperty 2002", code)
	}
	gp = subs[0].GetMessages(wire.FuncCaller_Params)
	if len(gp) != 5 {
		t.Fatalf("alias string compound params = %d", len(gp))
	}
	if name := callerOf(t, gp[3]).GetString(wire.FuncCaller_Name); name != "Invoke Connect" {
		t.Errorf("alias string compound rhs = %q, want Connect", name)
	}
	if mv, _ := gp[4].GetVar(wire.VarValue_IntValue); mv != 0 {
		t.Errorf("alias string compound mode = %d, want 0", mv)
	}

	// Vector axis plain write -> setter intrinsic, no RetSub.
	axisTarget := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(3, 3), Type: floatT, HasType: true,
		Ref: sema.NewVectorAxisRef(dialect.BuiltinVector3, dialect.VectorAxisX),
		Payload: &ir.MemberPayload{
			Object: localIdent("v", 2, vec3T, sp(3, 3)), Name: "X",
			NameSpan: sp(3, 5), DotSpan: sp(3, 4),
		},
	}
	subs, bag = emitFuncBody(t, mk(axisTarget, ir.AssignOpEq, litExpr(dialect.LitFloat, "1.5", floatT, sp(3, 10))), deps)
	if bag.HasErrors() || len(subs) != 1 {
		t.Fatalf("axis assign subs=%d diags=%v", len(subs), bag.Items())
	}
	if name := subs[0].GetString(wire.FuncCaller_Name); name != "Invoke SetX" {
		t.Errorf("axis setter name = %q", name)
	}
	if _, ok := subs[0].GetVar(wire.FuncCaller_ReturnType); ok {
		t.Error("axis setter must not carry RetSub (plain caller)")
	}
	// Vector axis compound: getter + arithmetic + setter.
	subs, bag = emitFuncBody(t, mk(axisTarget, ir.AssignOpAdd, litExpr(dialect.LitFloat, "1.5", floatT, sp(3, 10))), deps)
	if bag.HasErrors() || len(subs) != 1 {
		t.Fatalf("axis compound subs=%d diags=%v", len(subs), bag.Items())
	}
	ap := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(ap) != 2 {
		t.Fatalf("axis compound params = %d", len(ap))
	}
	bin := callerOf(t, ap[1])
	if code, _ := bin.GetVar(wire.FuncCaller_Type); code != 1061 {
		t.Errorf("axis compound bin opcode = %d, want Arithmetic 1061", code)
	}

	// Tuple field plain write -> ListSetElement.
	tfTarget := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(3, 3), Type: intT, HasType: true,
		Ref: sema.NewTupleFieldRef(viewCompID, "Low", 2),
		Payload: &ir.MemberPayload{
			Object: localIdent("p", 1, intT, sp(3, 3)), Name: "Low",
			NameSpan: sp(3, 5), DotSpan: sp(3, 4),
		},
	}
	subs, bag = emitFuncBody(t, mk(tfTarget, ir.AssignOpEq, litExpr(dialect.LitInt, "9", intT, sp(3, 12))), deps)
	if bag.HasErrors() || len(subs) != 1 {
		t.Fatalf("tuple assign subs=%d diags=%v", len(subs), bag.Items())
	}
	if name := subs[0].GetString(wire.FuncCaller_Name); name != "Invoke ListSetElement" {
		t.Errorf("tuple assign name = %q", name)
	}
	tp := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(tp) != 3 {
		t.Fatalf("tuple assign params = %d", len(tp))
	}
	if sv, _ := tp[1].GetVar(wire.VarValue_IntValue); sv != 2 {
		t.Errorf("tuple assign slot = %d, want 2", sv)
	}
	// Tuple field compound -> $modify temp + write. The base
	// operand carries the tuple type; the tuple header file in
	// the file set registers its layout.
	pairSym := sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Types.fcc"}, Kind: sema.KindTuple, Name: "Pair"}
	tfTarget.Payload.(*ir.MemberPayload).Object = localIdent("p", 1,
		ir.TypeRef{Class: ir.TypeNamed, Payload: &ir.NamedTypePayload{Symbol: pairSym, Name: "Pair"}, IDs: ir.TypeIDs{Declared: 888, HasDeclared: true}}, sp(3, 3))
	// IR contract: lower stamps the receiver capture from
	// the checker fact for compound tuple writes.
	tfTarget.Payload.(*ir.MemberPayload).CaptureObject = true
	tupleFile := &ir.File{
		Path: "Assets/Types.fcc", Kind: ir.HeaderFileKind,
		Headers: []ir.HeaderDecl{{
			Kind: ir.HeaderTuple, Name: "Pair", SymbolID: 888, HasSymbol: true, Symbol: pairSym,
			Payload: &ir.TupleHeaderPayload{Fields: []ir.Field{{Name: "Low", Type: &intT}, {Name: "High", Type: &intT}}},
		}},
	}
	subs, bag = emitFuncBody(t, mk(tfTarget, ir.AssignOpAdd, litExpr(dialect.LitInt, "1", intT, sp(3, 12))), deps, tupleFile)
	if bag.HasErrors() || len(subs) != 2 {
		t.Fatalf("tuple compound subs=%d diags=%v", len(subs), bag.Items())
	}
	if code, _ := subs[0].GetVar(wire.FuncCaller_Type); code != 2004 {
		t.Errorf("tuple compound temp opcode = %d, want DefLocalVar 2004", code)
	}
	if name := subs[1].GetString(wire.FuncCaller_Name); name != "Invoke ListSetElement" {
		t.Errorf("tuple compound write name = %q", name)
	}

	// Self-field member target (hand-shaped RefSelfField on
	// Member): SetSelfGraphProperty by field name.
	sfTarget := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(3, 3), Type: intT, HasType: true,
		Ref: sema.NewSelfFieldRef(mainGraphID, "Score"),
		Payload: &ir.MemberPayload{
			Object: localIdent("p", 1, intT, sp(3, 3)), Name: "Score",
			NameSpan: sp(3, 5), DotSpan: sp(3, 4),
		},
	}
	subs, bag = emitFuncBody(t, mk(sfTarget, ir.AssignOpEq, litExpr(dialect.LitInt, "1", intT, sp(3, 12))), deps)
	if bag.HasErrors() || len(subs) != 1 {
		t.Fatalf("selffield member subs=%d diags=%v", len(subs), bag.Items())
	}
	if code, _ := subs[0].GetVar(wire.FuncCaller_Type); code != 2013 {
		t.Errorf("selffield member opcode = %d, want 2013", code)
	}
}

// TestEmitTupleValueDeclOrder pins tuple literal encoding in
// declaration order with zero-fill for unwritten fields.
func TestEmitTupleValueDeclOrder(t *testing.T) {
	intT := intType()
	pairSym := sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Types.fcc"}, Kind: sema.KindTuple, Name: "Pair"}
	pairType := ir.TypeRef{
		Class:   ir.TypeNamed,
		Payload: &ir.NamedTypePayload{Symbol: pairSym, Name: "Pair"},
		IDs: ir.TypeIDs{
			Storage: 4242, HasStorage: true,
			Declared: 888, HasDeclared: true,
		},
	}
	tupleFile := &ir.File{
		Path: "Assets/Types.fcc", Kind: ir.HeaderFileKind,
		Headers: []ir.HeaderDecl{{
			Kind: ir.HeaderTuple, Name: "Pair", SymbolID: 888, HasSymbol: true, Symbol: pairSym,
			Payload: &ir.TupleHeaderPayload{Fields: []ir.Field{
				{Name: "Low", Type: &intT}, {Name: "High", Type: &intT},
			}},
		}},
	}
	lit := &ir.Expr{
		Kind: ir.ExprTupleLit, Span: sp(4, 3), Type: pairType, HasType: true,
		Payload: &ir.TuplePayload{Name: "Pair", Fields: []ir.NamedFieldIR{
			{Name: "High", Value: litExpr(dialect.LitInt, "4", intT, sp(4, 15)), Span: sp(4, 10)},
		}},
	}
	v, bag := emitFieldInit(t, lit, pairType, emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(stmtMirror()).APIID)}, tupleFile)
	if bag.HasErrors() {
		t.Fatalf("tuple diags: %v", bag.Items())
	}
	items := v.GetMessages(wire.VarValue_ListValue)
	if len(items) != 2 {
		t.Fatalf("tuple items = %d, want decl-order 2", len(items))
	}
	if iv, _ := items[0].GetVar(wire.VarValue_IntValue); iv != 0 {
		t.Errorf("Low (unwritten) = %d, want zero-fill 0", iv)
	}
	if iv, _ := items[1].GetVar(wire.VarValue_IntValue); iv != 4 {
		t.Errorf("High = %d, want written 4", iv)
	}
}

var _ = contract.Span{}
