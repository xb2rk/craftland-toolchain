package emit_test

import (
	"encoding/binary"
	"math"
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

func spP(path string, line, col int) contract.Span {
	return contract.Span{Path: path, File: 1, StartLine: line, StartCol: col, StartByte: line * 10, EndByte: line*10 + 1}
}

var (
	otherGraphID = sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Other.fcg"}, Kind: sema.KindGraph, Name: "Other"}
	pingID       = sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Other.fcg"}, Kind: sema.KindFunc, Owner: "Other", Name: "Ping"}
	bumpID       = sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Main.fcg"}, Kind: sema.KindFunc, Owner: "Main", Name: "Bump"}
	viewCompID   = sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Types.fcc"}, Kind: sema.KindComponent, Name: "View"}
	moodEnumID   = sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Types.fcc"}, Kind: sema.KindEnum, Name: "Mood"}
)

// mirrorReg builds a bare registry carrying m as its mirror
// (emit resolves identity through Reg only).
func mirrorReg(m *toolchain.Mirror) *sema.Registry {
	r := sema.Build(nil, nil, nil, nil)
	r.AttachMirror(m)
	return r
}

// withMirror attaches m to an existing registry in place.
func withMirror(reg *sema.Registry, m *toolchain.Mirror) *sema.Registry {
	reg.AttachMirror(m)
	return reg
}

func testMirror() *toolchain.Mirror {
	return &toolchain.Mirror{
		TypesByName: map[string]dialect.ID{"List<object>": 4242, "FuncPoint": 4243},
		APIsByFile: map[string]map[string]dialect.ID{
			"Lib.fcc":        {"BuiltinAdd": 9001},
			"List.fcc":       {"ListGetElement": 9101},
			"Math.fcc":       {"GetX": 9301, "NewVector3": 9302},
			"StdLibrary.fcc": {"GetReplicationData": 9201},
		},
		ComponentsByFile: map[string]map[string]toolchain.MirrorComponent{
			"Lib.fcc": {"View": {Name: "View", ID: 6100, Props: []toolchain.MirrorProp{{Name: "Title", ID: 5555}}}},
		},
	}
}

func funcTypeOf(params []ir.TypeRef, result *ir.TypeRef) ir.TypeRef {
	ft := &ir.FuncTypeRef{}
	for _, p := range params {
		ft.Sig.Params = append(ft.Sig.Params, ir.Param{Type: p, Slot: -1})
	}
	ft.Sig.Result = result
	// Stamp as lower would: func storage is the FuncPoint
	// mirror carrier (4243 in testMirror).
	return ir.TypeRef{
		Class: ir.TypeFunc,
		IDs: ir.TypeIDs{
			Storage: 4243, HasStorage: true,
		},
		Payload: &ir.FuncPayload{Func: ft},
	}
}

// propRegistry builds the hermetic builtin registry whose View
// component carries Title, joined to testMirror's stock prop ID
// 5555 (property lookup lives in Registry).
func propRegistry() *sema.Registry {
	reg := sema.Build(nil, []*ast.File{{
		Path: "Lib.fcc",
		HeaderDecls: []ast.Decl{&ast.ComponentDecl{
			Name:   ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "View"}},
			Fields: []ast.FieldDecl{{Name: "Title"}},
		}},
	}}, nil, nil)
	reg.AttachMirror(testMirror())
	return reg
}

// emitFieldInit emits a one-field graph whose field initializer
// is expr, and returns the encoded VarDef value.
func emitFieldInit(t *testing.T, expr *ir.Expr, typ ir.TypeRef, deps emit.Deps, extraFiles ...*ir.File) (*wire.Msg, *contract.Bag) {
	t.Helper()
	fld := ir.Field{Name: "V", NameSpan: sp(2, 3), Type: &typ, Span: sp(2, 3), Init: expr}
	main := &ir.File{
		Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{
			Name: "Main", Static: true, Module: "Assets/Main.fcg", Span: sp(1, 1),
			Fields: []ir.Field{
				{Name: "Score", NameSpan: sp(2, 3), Type: func() *ir.TypeRef { et := intType(); return &et }()},
				fld,
			},
			Funcs: []ir.Func{{Name: "Bump", NameSpan: sp(8, 12), Span: sp(8, 1)}},
		},
	}
	files := append([]*ir.File{main}, extraFiles...)
	res := runEmit(t, files, deps)
	if len(res.Graphs) == 0 {
		t.Fatalf("no graphs (diags %v)", res.Diags.Items())
	}
	vars := res.Graphs[0].Msg.GetMessages(wire.Graph_Variables)
	// V is the second field (Score first).
	if len(vars) < 2 {
		t.Fatalf("vars = %d", len(vars))
	}
	return vars[1].GetMessage(wire.VarDef_Value), res.Diags
}

func otherGraphFile() *ir.File {
	intT := intType()
	return &ir.File{
		Path: "Assets/Other.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{
			Name: "Other", Static: true, Module: "Assets/Other.fcg", Span: spP("Assets/Other.fcg", 1, 1),
			Fields: []ir.Field{{Name: "Hits", NameSpan: spP("Assets/Other.fcg", 2, 3), Type: &intT, Span: spP("Assets/Other.fcg", 2, 3)}},
			Funcs:  []ir.Func{{Name: "Ping", NameSpan: spP("Assets/Other.fcg", 3, 12), Span: spP("Assets/Other.fcg", 3, 1)}},
		},
	}
}

func identE(name string, slot int, ref sema.Ref, typ ir.TypeRef, span contract.Span) *ir.Expr {
	e := &ir.Expr{
		Kind: ir.ExprIdent, Span: span, Type: typ, HasType: true,
		Payload: &ir.IdentPayload{Name: name, LocalSlot: slot},
	}
	if ref.Validate() {
		e.Ref = ref
	}
	return e
}

func callerOf(t *testing.T, v *wire.Msg) *wire.Msg {
	t.Helper()
	if v == nil {
		t.Fatal("nil value")
	}
	return v.GetMessage(wire.VarValue_FuncValue)
}

func callOp(t *testing.T, v *wire.Msg) uint64 {
	t.Helper()
	c := callerOf(t, v)
	code, ok := c.GetVar(wire.FuncCaller_Type)
	if !ok {
		t.Fatalf("caller without Type: %+v", c.V)
	}
	return code
}

// TestEmitCallShapes pins the four call dispatch shapes and
// start-mode opcode selection.
func TestEmitCallShapes(t *testing.T) {
	intT := intType()
	ft := funcTypeOf(nil, &intT)
	mkCall := func(callee *ir.Expr, target sema.SymbolID, hasTarget bool, mode sema.CallMode) *ir.Expr {
		args := []*ir.Expr{litExpr(dialect.LitInt, "2", intT, sp(4, 10))}
		return &ir.Expr{
			Kind: ir.ExprCall, Span: sp(4, 3), Type: intT, HasType: true,
			Ref:     sema.NewCallRef(target, hasTarget, mode, sema.ScalarType(dialect.BuiltinInt), true),
			Payload: &ir.CallPayload{Callee: callee, Args: args},
		}
	}
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(testMirror()).APIID)}
	// Local same-module call -> 1014 + decl pos + list args.
	calleeLocal := identE("Bump", -1, sema.NewFuncValueRef(bumpID, 0), ft, sp(4, 3))
	v, bag := emitFieldInit(t, mkCall(calleeLocal, bumpID, true, sema.CallPlain), intT, deps)
	if bag.HasErrors() {
		t.Fatalf("local call diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 1014 {
		t.Errorf("local call opcode = %d, want 1014", code)
	}
	params := callerOf(t, v).GetMessages(wire.FuncCaller_Params)
	if len(params) != 2 || params[0].GetString(wire.VarValue_StringValue) != "./Assets/Main.fcg:8:11" {
		t.Errorf("local call params = %+v", params)
	}
	// Start mode -> 1015.
	calleeLocal2 := identE("Bump", -1, sema.NewFuncValueRef(bumpID, 0), ft, sp(4, 3))
	v, _ = emitFieldInit(t, mkCall(calleeLocal2, bumpID, true, sema.CallStart), intT, deps)
	if code := callOp(t, v); code != 1015 {
		t.Errorf("start local opcode = %d, want 1015", code)
	}
	// Cross-graph call -> 1012 with receiver/gid/declpos/list.
	calleeMember := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(4, 3), Type: ft, HasType: true,
		Ref: sema.NewFuncValueRef(pingID, 0),
		Payload: &ir.MemberPayload{
			Object: identE("Other", -1, sema.NewGraphRef(otherGraphID, true), scalar(dialect.BuiltinStaticScriptID), sp(4, 3)),
			Name:   "Ping", NameSpan: sp(4, 9),
			Receiver: &ir.ReceiverStamp{ReturnID: 424242},
		},
	}
	v, bag = emitFieldInit(t, mkCall(calleeMember, pingID, true, sema.CallPlain), intT, deps, otherGraphFile())
	if bag.HasErrors() {
		t.Fatalf("graph call diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 1012 {
		t.Errorf("graph call opcode = %d, want 1012", code)
	}
	gparams := callerOf(t, v).GetMessages(wire.FuncCaller_Params)
	if len(gparams) != 4 {
		t.Fatalf("graph call params = %d", len(gparams))
	}
	recv := callerOf(t, gparams[0])
	if code, _ := recv.GetVar(wire.FuncCaller_Type); code != 10002 {
		t.Errorf("graph receiver opcode = %d, want global entity 10002", code)
	}
	if gid := gparams[1].GetString(wire.VarValue_StringValue); gid != "own://./Assets/Other.fcg" {
		t.Errorf("graph gid = %q", gid)
	}
	if dp := gparams[2].GetString(wire.VarValue_StringValue); dp != "./Assets/Other.fcg:3:11" {
		t.Errorf("graph declpos = %q", dp)
	}
	// Builtin call -> mirror API id directly.
	builtinID := sema.SymbolID{Module: sema.Module{Origin: sema.OriginBuiltin, Path: "Lib.fcc"}, Kind: sema.KindFunc, Name: "BuiltinAdd"}
	calleeBuiltin := identE("BuiltinAdd", -1, sema.NewFuncValueRef(builtinID, -1), ft, sp(4, 3))
	builtinCall := mkCall(calleeBuiltin, builtinID, true, sema.CallPlain)
	builtinCall.Payload.(*ir.CallPayload).APIID, builtinCall.Payload.(*ir.CallPayload).HasAPIID = 9001, true
	v, bag = emitFieldInit(t, builtinCall, intT, deps)
	if bag.HasErrors() {
		t.Fatalf("builtin call diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 9001 {
		t.Errorf("builtin opcode = %d, want mirror 9001", code)
	}
	if name := callerOf(t, v).GetString(wire.FuncCaller_Name); name != "Invoke BuiltinAdd" {
		t.Errorf("builtin name = %q", name)
	}
	// Indirect func-value call -> 55 plain, 56 start.
	calleeIndirect := identE("inc", 0, sema.NewLocalRef(contract.Span{}), ft, sp(4, 3))
	v, bag = emitFieldInit(t, mkCall(calleeIndirect, sema.SymbolID{}, false, sema.CallPlain), intT, deps)
	if bag.HasErrors() {
		t.Fatalf("indirect diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 55 {
		t.Errorf("indirect opcode = %d, want 55", code)
	}
	if name := callerOf(t, v).GetString(wire.FuncCaller_Name); name != "Invoke Func()int" {
		t.Errorf("indirect name = %q", name)
	}
	calleeIndirect2 := identE("inc", 0, sema.NewLocalRef(contract.Span{}), ft, sp(4, 3))
	v, _ = emitFieldInit(t, mkCall(calleeIndirect2, sema.SymbolID{}, false, sema.CallStart), intT, deps)
	if code := callOp(t, v); code != 56 {
		t.Errorf("indirect start opcode = %d, want 56", code)
	}
}

// TestEmitMemberReads pins member emission per RefKind.
func TestEmitMemberReads(t *testing.T) {
	intT := intType()
	strT := scalar(dialect.BuiltinString)
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(withMirror(propRegistry(), testMirror()).APIID)}
	// Graph field via alias head.
	gfObj := identE("Other", -1, sema.NewGraphRef(otherGraphID, true), scalar(dialect.BuiltinStaticScriptID), sp(4, 3))
	gf := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(4, 3), Type: intT, HasType: true,
		Ref:     sema.NewGraphFieldRef(otherGraphID, "Hits", false),
		Payload: &ir.MemberPayload{Object: gfObj, Name: "Hits", NameSpan: sp(4, 9), DotSpan: sp(4, 8), Receiver: &ir.ReceiverStamp{ReturnID: 424242}},
	}
	v, bag := emitFieldInit(t, gf, intT, deps, otherGraphFile())
	if bag.HasErrors() {
		t.Fatalf("graphfield diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 2003 {
		t.Errorf("graphfield opcode = %d, want 2003", code)
	}
	params := callerOf(t, v).GetMessages(wire.FuncCaller_Params)
	if len(params) != 3 || params[2].GetString(wire.VarValue_StringValue) != "./Assets/Other.fcg:2:2" {
		t.Errorf("graphfield params = %+v", params)
	}
	// Property instance read via postfix host.
	subject := identE("subject", 0, sema.NewLocalRef(contract.Span{}), scalar(dialect.BuiltinEntity), sp(4, 3))
	postfix := &ir.Expr{
		Kind: ir.ExprGenericPostfix, Span: sp(4, 3), Type: intT, HasType: true,
		Payload: &ir.GenericPostfixPayload{Object: subject, Args: []ir.TypeRef{{Class: ir.TypeNamed, Payload: &ir.NamedTypePayload{Name: "View"}}}},
	}
	prop := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(4, 3), Type: strT, HasType: true,
		Ref:     sema.NewPropertyRef(viewCompID, "Title", false),
		Payload: &ir.MemberPayload{Object: postfix, Name: "Title", NameSpan: sp(4, 20), DotSpan: sp(4, 19), Prop: &ir.PropStamp{ID: 5555}},
	}
	v, bag = emitFieldInit(t, prop, strT, deps)
	if bag.HasErrors() {
		t.Fatalf("property diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 9201 {
		t.Errorf("property opcode = %d, want GetReplicationData 9201", code)
	}
	pparams := callerOf(t, v).GetMessages(wire.FuncCaller_Params)
	if len(pparams) != 2 {
		t.Fatalf("property params = %d", len(pparams))
	}
	if pv, ok := pparams[1].GetVar(wire.VarValue_Int64Value); !ok || pv != 5555 {
		t.Errorf("property id = %d,%v want mirror 5555", pv, ok)
	}
	// Static property value -> bare int64.
	staticProp := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(4, 3), Type: scalar(dialect.BuiltinProperty), HasType: true,
		Ref:     sema.NewPropertyRef(viewCompID, "Title", true),
		Payload: &ir.MemberPayload{Object: identE("View", -1, sema.Ref{}, scalar(dialect.BuiltinUnknown), sp(4, 3)), Name: "Title", NameSpan: sp(4, 8), Prop: &ir.PropStamp{ID: 5555}},
	}
	v, bag = emitFieldInit(t, staticProp, scalar(dialect.BuiltinProperty), deps)
	if bag.HasErrors() {
		t.Fatalf("static property diags: %v", bag.Items())
	}
	if pv, ok := v.GetVar(wire.VarValue_Int64Value); !ok || pv != 5555 {
		t.Errorf("static property = %d,%v want 5555", pv, ok)
	}
	// Tuple field read via List ABI at slot.
	base := identE("p", 0, sema.NewLocalRef(contract.Span{}), intT, sp(4, 3))
	tf := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(4, 3), Type: intT, HasType: true,
		Ref:     sema.NewTupleFieldRef(viewCompID, "Low", 2),
		Payload: &ir.MemberPayload{Object: base, Name: "Low", NameSpan: sp(4, 5), DotSpan: sp(4, 4)},
	}
	v, bag = emitFieldInit(t, tf, intT, deps)
	if bag.HasErrors() {
		t.Fatalf("tuplefield diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 9101 {
		t.Errorf("tuplefield opcode = %d, want ListGetElement 9101", code)
	}
	tparams := callerOf(t, v).GetMessages(wire.FuncCaller_Params)
	if len(tparams) != 2 {
		t.Fatalf("tuplefield params = %d", len(tparams))
	}
	if sv, _ := tparams[1].GetVar(wire.VarValue_IntValue); sv != 2 {
		t.Errorf("tuple slot = %d, want 2", sv)
	}
	// Vector axis read.
	vec := identE("v", 0, sema.NewLocalRef(contract.Span{}), scalar(dialect.BuiltinVector3), sp(4, 3))
	axis := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(4, 3), Type: scalar(dialect.BuiltinFloat), HasType: true,
		Ref:     sema.NewVectorAxisRef(dialect.BuiltinVector3, dialect.VectorAxisX),
		Payload: &ir.MemberPayload{Object: vec, Name: "X", NameSpan: sp(4, 5), DotSpan: sp(4, 4)},
	}
	v, bag = emitFieldInit(t, axis, scalar(dialect.BuiltinFloat), deps)
	if bag.HasErrors() {
		t.Fatalf("axis diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 9301 {
		t.Errorf("axis opcode = %d, want GetX 9301", code)
	}
	if rt, _ := callerOf(t, v).GetVar(wire.FuncCaller_ReturnType); rt != 4 {
		t.Errorf("axis ReturnType = %d, want float pin 4", rt)
	}
	// Enum member (string + implicit int).
	mood := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(4, 3), HasType: true,
		Type: ir.TypeRef{Class: ir.TypeNamed, ScalarCarrier: dialect.BuiltinString, Payload: &ir.NamedTypePayload{Name: "Mood"}},
		Ref:  sema.NewEnumValueRef(moodEnumID, "Calm", sema.ScalarType(dialect.BuiltinString), dialect.StringLiteralOf("calm"), false),
		Payload: &ir.MemberPayload{
			Object: identE("Mood", -1, sema.Ref{}, intT, sp(4, 3)),
			Name:   "Calm", NameSpan: sp(4, 8),
		},
	}
	v, bag = emitFieldInit(t, mood, strT, deps)
	if bag.HasErrors() {
		t.Fatalf("enum diags: %v", bag.Items())
	}
	if got := v.GetString(wire.VarValue_StringValue); got != "calm" {
		t.Errorf("enum string = %q, want calm", got)
	}
	rank := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(4, 3), Type: intT, HasType: true,
		Ref: sema.NewEnumValueRef(moodEnumID, "Silver", sema.ScalarType(dialect.BuiltinInt), dialect.IntLiteralOf(3), false),
		Payload: &ir.MemberPayload{
			Object: identE("Rank", -1, sema.Ref{}, intT, sp(4, 3)),
			Name:   "Silver", NameSpan: sp(4, 9),
		},
	}
	v, _ = emitFieldInit(t, rank, intT, deps)
	if iv, ok := v.GetVar(wire.VarValue_IntValue); !ok || iv != 3 {
		t.Errorf("enum int = %d,%v want 3", iv, ok)
	}
	// Entity-backed string enum (stock editor scene-node keys):
	// the quoted snapshot ID encodes as an entity reference,
	// not a plain string or int.
	sceneNode := &ir.Expr{
		Kind: ir.ExprMember, Span: sp(4, 3), HasType: true,
		Type: ir.TypeRef{Class: ir.TypeGeneric, Payload: &ir.GenericPayload{Family: ir.FamilyEntity}},
		Ref: sema.NewEnumValueRef(moodEnumID, "EmptyParentNode",
			sema.GenericType(dialect.FamilyEntity, nil), dialect.StringLiteralOf("/204/c5Sl1Tlu"), false),
		Payload: &ir.MemberPayload{
			Object: identE("EResSceneMainScene", -1, sema.Ref{}, intT, sp(4, 3)),
			Name:   "EmptyParentNode", NameSpan: sp(4, 8),
		},
	}
	v, bag = emitFieldInit(t, sceneNode, intT, deps)
	if bag.HasErrors() {
		t.Fatalf("entity enum diags: %v", bag.Items())
	}
	if got := v.GetString(wire.VarValue_EntityRefValue); got != "/204/c5Sl1Tlu" {
		t.Errorf("entity enum ref = %q, want /204/c5Sl1Tlu", got)
	}
}

// TestEmitValueKinds pins remaining operand shapes.
func TestEmitValueKinds(t *testing.T) {
	intT := intType()
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(testMirror()).APIID)}
	// Index read: pos keys on bracket span.
	base := identE("nums", 0, sema.NewLocalRef(contract.Span{}), ir.TypeRef{
		Class:   ir.TypeGeneric,
		Payload: &ir.GenericPayload{Family: ir.FamilyList, Args: []ir.TypeRef{intT}},
	}, sp(4, 3))
	idx := &ir.Expr{
		Kind: ir.ExprIndex, Span: sp(4, 3), Type: intT, HasType: true,
		Payload: &ir.IndexPayload{Object: base, Index: litExpr(dialect.LitInt, "0", intT, sp(4, 8)), BracketSpan: sp(4, 7)},
	}
	v, bag := emitFieldInit(t, idx, intT, deps)
	if bag.HasErrors() {
		t.Fatalf("index diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 9101 {
		t.Errorf("index opcode = %d, want ListGetElement 9101", code)
	}
	if id := callerOf(t, v).GetString(wire.FuncCaller_ID); id != "./Assets/Main.fcg:4:6" {
		t.Errorf("index f1 = %q, want bracket pos", id)
	}
	// Cast: float literal as int -> zero int.
	cast := &ir.Expr{
		Kind: ir.ExprCast, Span: sp(4, 3), Type: intT, HasType: true,
		Payload: &ir.CastPayload{Value: litExpr(dialect.LitFloat, "1.5", scalar(dialect.BuiltinFloat), sp(4, 3)), Target: intT, LitAction: dialect.CastLitZeroSlot, HasLitAction: true},
	}
	v, _ = emitFieldInit(t, cast, intT, deps)
	if iv, ok := v.GetVar(wire.VarValue_IntValue); !ok || iv != 0 {
		t.Errorf("cast float->int = %d,%v want zero", iv, ok)
	}
	// Cast: int literal as int64 -> boxed.
	cast64 := &ir.Expr{
		Kind: ir.ExprCast, Span: sp(4, 3), Type: scalar(dialect.BuiltinInt64), HasType: true,
		Payload: &ir.CastPayload{Value: litExpr(dialect.LitInt, "7", intT, sp(4, 3)), Target: scalar(dialect.BuiltinInt64), LitAction: dialect.CastLitKeepInt64, HasLitAction: true},
	}
	v, _ = emitFieldInit(t, cast64, scalar(dialect.BuiltinInt64), deps)
	if iv, ok := v.GetVar(wire.VarValue_Int64Value); !ok || iv != 7 {
		t.Errorf("cast int->int64 = %d,%v want boxed 7", iv, ok)
	}
	// Cast cells pinned by stock probes I5P*:
	// int->int keeps its value (S009); float->int64, int->string
	// and int->bool read the target zero slot (I5P3/I5P6/I5P14 —
	// emit previously fell through to the natural literal value
	// for the unmatched numeric targets).
	castInt := &ir.Expr{
		Kind: ir.ExprCast, Span: sp(4, 3), Type: intT, HasType: true,
		Payload: &ir.CastPayload{Value: litExpr(dialect.LitInt, "5", intT, sp(4, 3)), Target: intT, LitAction: dialect.CastLitKeepInt, HasLitAction: true},
	}
	v, _ = emitFieldInit(t, castInt, intT, deps)
	if iv, ok := v.GetVar(wire.VarValue_IntValue); !ok || iv != 5 {
		t.Errorf("cast int->int = %d,%v want 5", iv, ok)
	}
	castF64 := &ir.Expr{
		Kind: ir.ExprCast, Span: sp(4, 3), Type: scalar(dialect.BuiltinInt64), HasType: true,
		Payload: &ir.CastPayload{Value: litExpr(dialect.LitFloat, "1.5", scalar(dialect.BuiltinFloat), sp(4, 3)), Target: scalar(dialect.BuiltinInt64), LitAction: dialect.CastLitZeroSlot, HasLitAction: true},
	}
	v, _ = emitFieldInit(t, castF64, scalar(dialect.BuiltinInt64), deps)
	if iv, ok := v.GetVar(wire.VarValue_IsInt64); !ok || iv != 1 {
		t.Errorf("cast float->int64 IsInt64 = %d,%v want boxed zero", iv, ok)
	}
	if _, ok := v.GetVar(wire.VarValue_Int64Value); ok {
		t.Errorf("cast float->int64 carries a nonzero-or-present Int64Value, want omitted zero")
	}
	if _, ok := v.GetVar(wire.VarValue_FloatValue); ok {
		t.Errorf("cast float->int64 must not encode the float value")
	}
	castStr := &ir.Expr{
		Kind: ir.ExprCast, Span: sp(4, 3), Type: scalar(dialect.BuiltinString), HasType: true,
		Payload: &ir.CastPayload{Value: litExpr(dialect.LitInt, "5", intT, sp(4, 3)), Target: scalar(dialect.BuiltinString), LitAction: dialect.CastLitZeroSlot, HasLitAction: true},
	}
	v, _ = emitFieldInit(t, castStr, scalar(dialect.BuiltinString), deps)
	if _, present := v.V[wire.VarValue_StringValue]; !present || v.GetString(wire.VarValue_StringValue) != "" {
		t.Errorf("cast int->string = %q present=%v, want present zero string", v.GetString(wire.VarValue_StringValue), present)
	}
	castBool := &ir.Expr{
		Kind: ir.ExprCast, Span: sp(4, 3), Type: scalar(dialect.BuiltinBool), HasType: true,
		Payload: &ir.CastPayload{Value: litExpr(dialect.LitInt, "5", intT, sp(4, 3)), Target: scalar(dialect.BuiltinBool), LitAction: dialect.CastLitZeroSlot, HasLitAction: true},
	}
	v, _ = emitFieldInit(t, castBool, scalar(dialect.BuiltinBool), deps)
	if bv, ok := v.GetVar(wire.VarValue_BoolValue); !ok || bv != 0 {
		t.Errorf("cast int->bool = %d,%v want zero", bv, ok)
	}
	// Cast zero-slot into a define type reads the CARRIER
	// zero, not the define default empty (stock probe
	// 2026-12-30 via fishit GlobalSkybox: nil as MaterialID
	// encodes present StringValue "").
	defineStr := ir.TypeRef{
		Class: ir.TypeNamed, Scalar: dialect.ScalarString, ScalarCarrier: dialect.BuiltinString,
		Payload: &ir.NamedTypePayload{
			Symbol: sema.SymbolID{Module: sema.Module{Origin: sema.OriginBuiltin, Path: "StdLibrary.fcc"}, Kind: sema.KindType, Name: "MaterialID"},
			Name:   "MaterialID",
		},
	}
	castDef := &ir.Expr{
		Kind: ir.ExprCast, Span: sp(4, 3), Type: defineStr, HasType: true,
		Payload: &ir.CastPayload{Value: litExpr(dialect.LitInt, "5", intT, sp(4, 3)), Target: defineStr, LitAction: dialect.CastLitZeroSlot, HasLitAction: true},
	}
	v, _ = emitFieldInit(t, castDef, defineStr, deps)
	if _, present := v.V[wire.VarValue_StringValue]; !present {
		t.Errorf("cast int->define-string = %+v, want present carrier zero string", v.V)
	}
	// Cast: float literal as float keeps its value (probe I5P15;
	// emit previously read the zero slot for this cell).
	castFF := &ir.Expr{
		Kind: ir.ExprCast, Span: sp(4, 3), Type: scalar(dialect.BuiltinFloat), HasType: true,
		Payload: &ir.CastPayload{Value: litExpr(dialect.LitFloat, "1.5", scalar(dialect.BuiltinFloat), sp(4, 3)), Target: scalar(dialect.BuiltinFloat), LitAction: dialect.CastLitEncodeTarget, HasLitAction: true},
	}
	v, _ = emitFieldInit(t, castFF, scalar(dialect.BuiltinFloat), deps)
	fb := v.GetBytes(wire.VarValue_FloatValue)
	if len(fb) != 4 || math.Float32frombits(binary.LittleEndian.Uint32(fb)) != 1.5 {
		t.Errorf("cast float->float = %v, want float32 1.5 kept", fb)
	}
	// Typeof -> boxed type id.
	named := ir.TypeRef{Class: ir.TypeNamed, Payload: &ir.NamedTypePayload{Symbol: sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Score.fcc"}, Kind: sema.KindType, Name: "Score"}, Name: "Score"}, IDs: ir.TypeIDs{Declared: 777, HasDeclared: true}}
	typeofE := &ir.Expr{
		Kind: ir.ExprTypeof, Span: sp(4, 3), Type: scalar(dialect.BuiltinTypeType), HasType: true,
		Payload: &ir.TypeofPayload{Target: named},
	}
	v, bag = emitFieldInit(t, typeofE, scalar(dialect.BuiltinTypeType), deps)
	if bag.HasErrors() {
		t.Fatalf("typeof diags: %v", bag.Items())
	}
	if iv, ok := v.GetVar(wire.VarValue_Int64Value); !ok || iv != 777 {
		t.Errorf("typeof = %d,%v want boxed 777", iv, ok)
	}
	// Vector literal all-literal -> direct VarValue; mixed ->
	// constructor intrinsic.
	vecLit := &ir.Expr{
		Kind: ir.ExprVectorLit, Span: sp(4, 3), Type: scalar(dialect.BuiltinVector3), HasType: true,
		Payload: &ir.VectorPayload{Head: "Vector3", Carrier: dialect.BuiltinVector3, Elems: []*ir.Expr{
			litExpr(dialect.LitFloat, "1.0", scalar(dialect.BuiltinFloat), sp(4, 12)),
			litExpr(dialect.LitFloat, "2.0", scalar(dialect.BuiltinFloat), sp(4, 17)),
			litExpr(dialect.LitFloat, "3.0", scalar(dialect.BuiltinFloat), sp(4, 22)),
		}},
	}
	v, _ = emitFieldInit(t, vecLit, scalar(dialect.BuiltinVector3), deps)
	if v.GetBytes(wire.VarValue_Vector3Value) == nil {
		t.Errorf("vector3 literal value = %+v", v.V)
	}
	vecDyn := &ir.Expr{
		Kind: ir.ExprVectorLit, Span: sp(4, 3), Type: scalar(dialect.BuiltinVector3), HasType: true,
		Payload: &ir.VectorPayload{Head: "Vector3", Carrier: dialect.BuiltinVector3, Elems: []*ir.Expr{
			identE("x", 0, sema.NewLocalRef(contract.Span{}), scalar(dialect.BuiltinFloat), sp(4, 12)),
			litExpr(dialect.LitFloat, "2.0", scalar(dialect.BuiltinFloat), sp(4, 17)),
			litExpr(dialect.LitFloat, "3.0", scalar(dialect.BuiltinFloat), sp(4, 22)),
		}},
	}
	v, bag = emitFieldInit(t, vecDyn, scalar(dialect.BuiltinVector3), deps)
	if bag.HasErrors() {
		t.Fatalf("vector dyn diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 9302 {
		t.Errorf("vector ctor opcode = %d, want NewVector3 9302", code)
	}
	// LocString.
	loc := &ir.Expr{
		Kind: ir.ExprLocString, Span: sp(4, 3), Type: scalar(dialect.BuiltinLocString), HasType: true,
		Payload: &ir.LocStringPayload{
			Text: litExpr(dialect.LitString, `"hi"`, scalar(dialect.BuiltinString), sp(4, 12)),
			Args: &ir.Expr{Kind: ir.ExprListLit, Span: sp(4, 18), Type: intT, HasType: true,
				Payload: &ir.ListPayload{Elems: []*ir.Expr{litExpr(dialect.LitInt, "1", intT, sp(4, 19))}}},
		},
	}
	v, bag = emitFieldInit(t, loc, scalar(dialect.BuiltinLocString), deps)
	if bag.HasErrors() {
		t.Fatalf("locstring diags: %v", bag.Items())
	}
	if marker := v.GetString(wire.VarValue_LocStringValue); marker != wire.LocStringMarker {
		t.Errorf("locstring marker = %q", marker)
	}
	lv := v.GetMessages(wire.VarValue_ListValue)
	if len(lv) != 2 || lv[0].GetString(wire.VarValue_StringValue) != "hi" {
		t.Errorf("locstring list = %+v", lv)
	}
}

// TestEmitEntityAndFuncValues pins entity singletons, event
// values, func-point values and anon registration.
func TestEmitEntityAndFuncValues(t *testing.T) {
	intT := intType()
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(testMirror()).APIID)}
	// thisEntity / globalEntity.
	thisE := &ir.Expr{Kind: ir.ExprEntityRef, Span: sp(4, 3), Type: intT, HasType: true, Ref: sema.NewEntityRef(false)}
	v, _ := emitFieldInit(t, thisE, intT, deps)
	if code := callOp(t, v); code != 10000 {
		t.Errorf("thisEntity opcode = %d, want 10000", code)
	}
	if name := callerOf(t, v).GetString(wire.FuncCaller_Name); name != "Invoke ThisEntity" {
		t.Errorf("thisEntity name = %q", name)
	}
	globE := &ir.Expr{Kind: ir.ExprEntityRef, Span: sp(4, 3), Type: intT, HasType: true, Ref: sema.NewEntityRef(true)}
	v, _ = emitFieldInit(t, globE, intT, deps)
	if code := callOp(t, v); code != 10002 {
		t.Errorf("globalEntity opcode = %d, want 10002", code)
	}
	// Event value via allocated space.
	al := alloc.New(dialect.IDFloor, nil)
	eventID := sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Main.fcg"}, Kind: sema.KindEvent, Name: "Pulse"}
	allocID := al.Allocate(alloc.SpaceEvent, eventID.String())
	al.FreezeTypes()
	evReg := mirrorReg(testMirror())
	evReg.AttachAllocator(al)
	depsEv := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(evReg.APIID)}
	evE := identE("Pulse", -1, sema.NewEventValueRef(eventID), scalar(dialect.BuiltinEventID), sp(4, 3))
	evE.EventID, evE.HasEventID = allocID, true
	v, bag := emitFieldInit(t, evE, scalar(dialect.BuiltinEventID), depsEv)
	if bag.HasErrors() {
		t.Fatalf("event diags: %v", bag.Items())
	}
	if iv, ok := v.GetVar(wire.VarValue_Int64Value); !ok || iv != allocID.Uint64() {
		t.Errorf("event value = %d,%v want allocated %d", iv, ok, allocID)
	}
	// Editor event value via the joined wire ID (snapshot
	// EditorGen events carry stock IDs, never allocated).
	edReg := sema.Build(nil, nil, []*ast.File{{Path: "EditorGenLib.fcc",
		HeaderDecls: []ast.Decl{&ast.EventHeaderDecl{Name: "OnPlaySoundEffect"}}}},
		&toolchain.EditorSnapshot{Events: map[string]toolchain.EditorEvent{
			"EditorGenLib.fcc\x00OnPlaySoundEffect": {ID: 424242, Library: "EditorGenLib.fcc"},
		}})
	evEnts := edReg.Entries(sema.KindEvent, "OnPlaySoundEffect")
	if len(evEnts) != 1 {
		t.Fatalf("editor event entries = %d, want 1", len(evEnts))
	}
	depsEvEd := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(withMirror(edReg, testMirror()).APIID)}
	evEd := identE("OnPlaySoundEffect", -1, sema.NewEventValueRef(evEnts[0].Symbol.ID), scalar(dialect.BuiltinEventID), sp(4, 3))
	evEd.EventID, evEd.HasEventID = 424242, true
	v, bag = emitFieldInit(t, evEd, scalar(dialect.BuiltinEventID), depsEvEd)
	if bag.HasErrors() {
		t.Fatalf("editor event diags: %v", bag.Items())
	}
	if iv, ok := v.GetVar(wire.VarValue_Int64Value); !ok || iv != 424242 {
		t.Errorf("editor event value = %d,%v want joined wire ID 424242", iv, ok)
	}
	// Func value (ident) -> funcpoint shape.
	fvE := identE("Ping", -1, sema.NewFuncValueRef(pingID, 0), funcTypeOf(nil, &intT), sp(4, 3))
	v, bag = emitFieldInit(t, fvE, funcTypeOf(nil, &intT), deps, otherGraphFile())
	if bag.HasErrors() {
		t.Fatalf("funcvalue diags: %v", bag.Items())
	}
	if fp, _ := v.GetVar(wire.VarValue_IsFuncPoint); fp != 1 {
		t.Errorf("IsFuncPoint = %d", fp)
	}
	lv := v.GetMessages(wire.VarValue_ListValue)
	if len(lv) != 3 || lv[1].GetString(wire.VarValue_StringValue) != "own://./Assets/Other.fcg" {
		t.Errorf("funcpoint list = %+v", lv)
	}
	if sv, _ := lv[2].GetVar(wire.VarValue_IntValue); sv != 0 {
		t.Errorf("funcpoint slot = %d, want 0", sv)
	}
	// Anon func registers after named funcs (Bump = slot 0).
	anonE := &ir.Expr{
		Kind: ir.ExprAnonFunc, Span: sp(4, 3), Type: funcTypeOf(nil, &intT), HasType: true,
		Payload: &ir.AnonFuncPayload{Func: &ir.Func{NameSpan: sp(4, 12), Span: sp(4, 3)}},
	}
	v, bag = emitFieldInit(t, anonE, funcTypeOf(nil, &intT), deps)
	if bag.HasErrors() {
		t.Fatalf("anon diags: %v", bag.Items())
	}
	lv = v.GetMessages(wire.VarValue_ListValue)
	if len(lv) != 3 {
		t.Fatalf("anon list = %d", len(lv))
	}
	if sv, _ := lv[2].GetVar(wire.VarValue_IntValue); sv != 1 {
		t.Errorf("anon slot = %d, want 1 (after Bump)", sv)
	}
}

// TestEmitEntityCallerReturnType pins the entity singleton
// callers carrying the result type's return projection
// (stock sets ReturnType on ThisEntity/GetGlobalEntity to
// the derived entity type ID).
func TestEmitEntityCallerReturnType(t *testing.T) {
	entT := ir.TypeRef{
		Class: ir.TypeGeneric,
		IDs:   ir.TypeIDs{Storage: 424242, HasStorage: true, Return: 424242, HasReturn: true},
	}
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(testMirror()).APIID)}
	for _, tc := range []struct {
		global bool
		name   string
		opcode uint64
	}{{false, "Invoke ThisEntity", 10000}, {true, "Invoke GetGlobalEntity", 10002}} {
		e := &ir.Expr{Kind: ir.ExprEntityRef, Span: sp(4, 3), Type: entT, HasType: true, Ref: sema.NewEntityRef(tc.global)}
		v, bag := emitFieldInit(t, e, entT, deps)
		if bag.HasErrors() {
			t.Fatalf("%s diags: %v", tc.name, bag.Items())
		}
		if code := callOp(t, v); code != tc.opcode {
			t.Errorf("%s opcode = %d, want %d", tc.name, code, tc.opcode)
		}
		if rt, ok := callerOf(t, v).GetVar(wire.FuncCaller_ReturnType); !ok || rt != 424242 {
			t.Errorf("%s ReturnType = %d,%v want 424242,true", tc.name, rt, ok)
		}
	}
}

// TestEmitEntityCallerStampedReturnType pins the stamped
// receiver path (D3): entityCaller reads the return ID lower
// stamped on the expr Type; the pre-D3 synthesized-receiver
// oracle fallback is deleted (alias-head receivers now carry
// the member payload stamp, covered by the call/member-shape
// tests above).
func TestEmitEntityCallerStampedReturnType(t *testing.T) {
	al := alloc.New(dialect.IDFloor, nil)
	reg := sema.Build(nil, nil, nil, &toolchain.EditorSnapshot{})
	reg.AttachAllocator(al)
	want, ok := reg.ReceiverReturnID(true)
	if !ok || want == 0 {
		t.Fatalf("receiver ID unavailable: %d,%v", want, ok)
	}
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(reg.APIID)}
	e := &ir.Expr{Kind: ir.ExprEntityRef, Span: sp(4, 3), HasType: true, Ref: sema.NewEntityRef(true),
		Type: ir.TypeRef{IDs: ir.TypeIDs{Return: want, HasReturn: true}}}
	v, bag := emitFieldInit(t, e, intType(), deps)
	if bag.HasErrors() {
		t.Fatalf("synthesized globalEntity diags: %v", bag.Items())
	}
	if rt, ok := callerOf(t, v).GetVar(wire.FuncCaller_ReturnType); !ok || rt != want.Uint64() {
		t.Errorf("stamped ReturnType = %d,%v want %d,true", rt, ok, want.Uint64())
	}
}

// TestEmitLocalReadAndOutVar pins local reads in a func body
// and out-var declaration during call arg lowering.
func TestEmitLocalReadAndOutVar(t *testing.T) {
	intT := intType()
	ft := funcTypeOf(nil, &intT)
	subject := identE("x", 0, sema.NewLocalRef(contract.Span{}), intT, sp(3, 12))
	// IR contract: lower stamps the declaration anchor from
	// the checker ref (here the param name token sp(2,10)).
	subject.Payload.(*ir.IdentPayload).DeclSpan = sp(2, 10)
	files := []*ir.File{{
		Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{
			Name: "Main", Static: true, Module: "Assets/Main.fcg", Span: sp(1, 1),
			Funcs: []ir.Func{
				{Name: "Bump", NameSpan: sp(8, 12), Span: sp(8, 1)},
				{
					Name: "Run", NameSpan: sp(2, 6), Span: sp(2, 1),
					Params: []ir.Param{{Name: "x", NameSpan: sp(2, 10), Type: intT, Slot: 0, Span: sp(2, 10)}},
					Body: &ir.Block{Span: sp(2, 14), Stmts: []*ir.Stmt{
						{Kind: ir.StmtReturn, Span: sp(3, 3), Payload: &ir.ReturnPayload{Value: subject}},
						{Kind: ir.StmtVarDecl, Span: sp(4, 3), Payload: &ir.VarDeclPayload{
							Name: "r", NameSpan: sp(4, 7), Declared: &intT, Slot: 2,
							Init: &ir.Expr{
								Kind: ir.ExprCall, Span: sp(4, 11), Type: intT, HasType: true,
								Ref: sema.NewCallRef(bumpID, true, sema.CallPlain, sema.ScalarType(dialect.BuiltinInt), true),
								Payload: &ir.CallPayload{
									Callee: identE("Bump", -1, sema.NewFuncValueRef(bumpID, 0), ft, sp(4, 11)),
									Args: []*ir.Expr{
										{Kind: ir.ExprOutVar, Span: sp(4, 16), Type: intT, HasType: true,
											Payload: &ir.OutVarPayload{Name: "fresh", NameSpan: sp(4, 20), Slot: 1}},
									},
								},
							},
						}},
					}},
				},
			},
		}}}
	res := runEmit(t, files, emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(testMirror()).APIID)})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	fns := res.Graphs[0].Msg.GetMessages(wire.Graph_Functions)
	var run *wire.Msg
	for _, f := range fns {
		if f.GetString(wire.FuncCaller_Name) == "Run" {
			run = f
		}
	}
	if run == nil {
		t.Fatal("Run func not emitted")
	}
	subs := run.GetMessages(wire.FuncCaller_SubCallerData)
	if len(subs) != 2 {
		t.Fatalf("subs = %d, want return + vardecl", len(subs))
	}
	// Return: ProcessCtlReturn(GetLocalVarByIndex(0, declPos)).
	if name := subs[0].GetString(wire.FuncCaller_Name); name != "Invoke ProcessCtlReturn" {
		t.Errorf("sub0 name = %q", name)
	}
	retParams := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(retParams) != 1 {
		t.Fatalf("return params = %d", len(retParams))
	}
	rd := callerOf(t, retParams[0])
	if code, _ := rd.GetVar(wire.FuncCaller_Type); code != 95 {
		t.Errorf("local read opcode = %d, want GetLocalVarByIndex 95", code)
	}
	rp := rd.GetMessages(wire.FuncCaller_Params)
	if len(rp) != 2 {
		t.Fatalf("local read params = %d", len(rp))
	}
	if sv, _ := rp[0].GetVar(wire.VarValue_IntValue); sv != 0 {
		t.Errorf("local slot = %d, want 0", sv)
	}
	if dp := rp[1].GetString(wire.VarValue_StringValue); dp != "./Assets/Main.fcg:2:9" {
		t.Errorf("local declPos = %q", dp)
	}
	// VarDecl: DefLocalVar(pos, callValue, boxedType) + RetSub.
	vd := subs[1]
	if code, _ := vd.GetVar(wire.FuncCaller_Type); code != 2004 {
		t.Errorf("vardecl opcode = %d, want DefLocalVar 2004", code)
	}
	if rt, _ := vd.GetVar(wire.FuncCaller_ReturnType); rt != dialect.RetSub.Uint64() {
		t.Errorf("vardecl ReturnType = %d, want RetSub %d", rt, dialect.RetSub)
	}
	vparams := vd.GetMessages(wire.FuncCaller_Params)
	if len(vparams) != 3 {
		t.Fatalf("vardecl params = %d", len(vparams))
	}
	call := callerOf(t, vparams[1])
	if code, _ := call.GetVar(wire.FuncCaller_Type); code != 1014 {
		t.Errorf("init call opcode = %d, want 1014", code)
	}
	cparams := call.GetMessages(wire.FuncCaller_Params)
	if len(cparams) != 2 {
		t.Fatalf("call params = %d", len(cparams))
	}
	argList := cparams[1].GetMessages(wire.VarValue_ListValue)
	if len(argList) != 1 {
		t.Fatalf("call arg list = %d", len(argList))
	}
	if got := argList[0].GetString(wire.VarValue_StringValue); got != "./Assets/Main.fcg:4:19" {
		t.Errorf("outvar operand = %q, want its declaration pos", got)
	}
}

// TestEmitStrippedLogAPIDebugGate pins the release-strip
// contract: StdLibrary log/assert calls are stripped only in
// non-debug compiles with an editor generation; a debug
// compile (-d) keeps them verbatim.
func TestEmitStrippedLogAPIDebugGate(t *testing.T) {
	intT := intType()
	logID := sema.SymbolID{Module: sema.Module{Origin: sema.OriginBuiltin, Path: "StdLibrary.fcc"}, Kind: sema.KindFunc, Name: "LogWarning"}
	mkCall := func() *ir.Expr {
		callee := identE("LogWarning", -1, sema.Ref{}, intT, sp(4, 3))
		return &ir.Expr{
			Kind: ir.ExprCall, Span: sp(4, 3), Type: intT, HasType: true,
			Ref: sema.NewCallRef(logID, true, sema.CallPlain, sema.ScalarType(dialect.BuiltinInt), true),
			Payload: &ir.CallPayload{
				Callee: callee, Args: []*ir.Expr{litExpr(dialect.LitInt, "2", intT, sp(4, 15))},
				APIID: 9201, HasAPIID: true,
			},
		}
	}
	// Non-debug with editor: stripped (nil value).
	v, bag := emitFieldInit(t, mkCall(), intT, emit.Deps{HasEditor: true})
	if bag.HasErrors() {
		t.Fatalf("stripped diags: %v", bag.Items())
	}
	if v != nil {
		t.Fatalf("non-debug log call kept: %+v, want stripped nil", v)
	}
	// Debug with editor: kept, builtin opcode path.
	v, bag = emitFieldInit(t, mkCall(), intT, emit.Deps{HasEditor: true, Debug: true})
	if bag.HasErrors() {
		t.Fatalf("debug diags: %v", bag.Items())
	}
	if v == nil {
		t.Fatal("debug log call stripped, want kept")
	}
	if code := callOp(t, v); code != 9201 {
		t.Errorf("debug log call opcode = %d, want builtin API ID 9201", code)
	}
}

// TestEmitEnumBoolFloatVectorDecode pins stock enum operand
// shapes for bool/float/vector-carried enums (probe
// 2026-12-30): Toggle.On encodes BoolValue, Weight.Full
// FloatValue, Offset.Ahead Vector2Value — never undecodable.
func TestEmitEnumBoolFloatVectorDecode(t *testing.T) {
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(testMirror()).APIID)}
	member := func(enumName, memberName string, carrier dialect.BuiltinType, val dialect.LiteralValue) *ir.Expr {
		return &ir.Expr{
			Kind: ir.ExprMember, Span: sp(4, 3), HasType: true,
			Type: ir.TypeRef{Class: ir.TypeNamed, ScalarCarrier: carrier,
				Payload: &ir.NamedTypePayload{Name: enumName}},
			Ref: sema.NewEnumValueRef(moodEnumID, memberName, sema.ScalarType(carrier), val, false),
			Payload: &ir.MemberPayload{
				Object: identE(enumName, -1, sema.Ref{}, scalar(carrier), sp(4, 3)),
				Name:   memberName, NameSpan: sp(4, 8),
			},
		}
	}
	// Bool.
	v, bag := emitFieldInit(t,
		member("Toggle", "On", dialect.BuiltinBool,
			dialect.LiteralValue{Kind: dialect.LitBool, Lit: &dialect.BoolLit{Bool: true}}),
		scalar(dialect.BuiltinBool), deps)
	if bag.HasErrors() {
		t.Fatalf("bool enum diags: %v", bag.Items())
	}
	if bv, ok := v.GetVar(wire.VarValue_BoolValue); !ok || bv != 1 {
		t.Errorf("Toggle.On = %d,%v want BoolValue 1", bv, ok)
	}
	// Float.
	v, bag = emitFieldInit(t,
		member("Weight", "Full", dialect.BuiltinFloat,
			ast.ParseLiteralValue(dialect.LitFloat, "1.0", false)),
		scalar(dialect.BuiltinFloat), deps)
	if bag.HasErrors() {
		t.Fatalf("float enum diags: %v", bag.Items())
	}
	fb := v.GetBytes(wire.VarValue_FloatValue)
	if len(fb) != 4 || math.Float32frombits(binary.LittleEndian.Uint32(fb)) != 1.0 {
		t.Errorf("Weight.Full float bytes = %x, want 1.0", fb)
	}
	// Type-carrier element enum: boxed int64 (stock probe
	// 2026-12-30: BuiltInUIType operands are IsInt64=1).
	v, bag = emitFieldInit(t,
		member("BuiltInUIType", "CountdownHud", dialect.BuiltinTypeType,
			dialect.IntLiteralOf(1010)),
		scalar(dialect.BuiltinTypeType), deps)
	if bag.HasErrors() {
		t.Fatalf("Type-carrier enum diags: %v", bag.Items())
	}
	if iv, ok := v.GetVar(wire.VarValue_Int64Value); !ok || iv != 1010 {
		t.Errorf("BuiltInUIType.CountdownHud = %d,%v want boxed Int64Value 1010", iv, ok)
	}
	// Vector2.
	v, bag = emitFieldInit(t,
		member("Offset", "Ahead", dialect.BuiltinVector2,
			dialect.Vector2LiteralOf([2]float64{1, 2})),
		scalar(dialect.BuiltinVector2), deps)
	if bag.HasErrors() {
		t.Fatalf("vector enum diags: %v", bag.Items())
	}
	wantVec := wire.VarValueVector2(1, 2).GetBytes(wire.VarValue_Vector2Value)
	if got := v.GetBytes(wire.VarValue_Vector2Value); string(got) != string(wantVec) {
		t.Errorf("Offset.Ahead vector bytes = %x, want %x", got, wantVec)
	}
}
