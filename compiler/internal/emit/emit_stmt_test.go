package emit_test

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

func stmtMirror() *toolchain.Mirror {
	m := testMirror()
	m.APIsByFile["StdLibrary.fcc"]["Connect"] = 9501
	m.APIsByFile["StdLibrary.fcc"]["SetReplicationData"] = 9202
	m.APIsByFile["List.fcc"]["ListSetElement"] = 9102
	m.APIsByFile["Map.fcc"] = map[string]dialect.ID{"MapGetValue": 9601, "SetElement": 9602}
	m.APIsByFile["Math.fcc"]["SetX"] = 9303
	m.APIsByFile["Math.fcc"]["Add"] = 9401
	m.APIsByFile["Math.fcc"]["Vector2Scale"] = 9402
	return m
}

// emitFuncBody emits a one-func graph and returns the func's
// sub-caller messages plus diagnostics.
func emitFuncBody(t *testing.T, fn ir.Func, deps emit.Deps, extraFiles ...*ir.File) ([]*wire.Msg, *contract.Bag) {
	t.Helper()
	g := &ir.Graph{
		Name: "Main", Static: true, Module: "Assets/Main.fcg", Span: sp(1, 1),
		Fields: []ir.Field{{Name: "Score", NameSpan: sp(2, 3), Type: func() *ir.TypeRef { et := intType(); return &et }()}},
		Funcs:  []ir.Func{fn},
	}
	files := append([]*ir.File{{Path: "Assets/Main.fcg", Kind: ir.GraphFileKind, Graph: g}}, extraFiles...)
	res := runEmit(t, files, deps)
	if len(res.Graphs) == 0 {
		t.Fatalf("no graphs: %v", res.Diags.Items())
	}
	fns := res.Graphs[0].Msg.GetMessages(wire.Graph_Functions)
	if len(fns) == 0 {
		t.Fatalf("no funcs: diags %v", res.Diags.Items())
	}
	// The test func is the last registered (anon may append).
	return fns[len(fns)-1].GetMessages(wire.FuncCaller_SubCallerData), res.Diags
}

func localIdent(name string, slot int, typ ir.TypeRef, span contract.Span) *ir.Expr {
	return identE(name, slot, sema.NewLocalRef(contract.Span{}), typ, span)
}

// localIdentDecl is localIdent with the stamped declaration
// anchor lower copies from the checker ref.
func localIdentDecl(name string, slot int, typ ir.TypeRef, span, declSpan contract.Span) *ir.Expr {
	e := localIdent(name, slot, typ, span)
	e.Payload.(*ir.IdentPayload).DeclSpan = declSpan
	return e
}

func retStmt(v *ir.Expr, span contract.Span) *ir.Stmt {
	return &ir.Stmt{Kind: ir.StmtReturn, Span: span, Payload: &ir.ReturnPayload{Value: v}}
}

// TestEmitControlShapes pins If arms/CodeBlock wrapping, while,
// break/continue sentinels.
func TestEmitControlShapes(t *testing.T) {
	intT := intType()
	boolT := scalar(dialect.BuiltinBool)
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(stmtMirror()).APIID)}
	trueLit := func(span contract.Span) *ir.Expr {
		return litExpr(dialect.LitBool, "true", boolT, span)
	}
	body := &ir.Block{Span: sp(3, 14), Stmts: []*ir.Stmt{retStmt(litExpr(dialect.LitInt, "1", intT, sp(3, 20)), sp(3, 16))}}
	elseBody := &ir.Block{Span: sp(5, 9), Stmts: []*ir.Stmt{retStmt(litExpr(dialect.LitInt, "2", intT, sp(5, 15)), sp(5, 11))}}
	fn := ir.Func{
		Name: "F", NameSpan: sp(2, 6), Span: sp(2, 1),
		Body: &ir.Block{Span: sp(2, 12), Stmts: []*ir.Stmt{
			{Kind: ir.StmtIf, Span: sp(3, 3), Payload: &ir.IfPayload{
				Cond: trueLit(sp(3, 7)), Then: body, CondSpan: sp(3, 6),
				Else:     &ir.Stmt{Kind: ir.StmtBlock, Span: sp(5, 9), Payload: &ir.BlockPayload{Block: elseBody}},
				ElseSpan: sp(5, 3),
			}},
			{Kind: ir.StmtWhile, Span: sp(7, 3), Payload: &ir.WhilePayload{
				Cond: trueLit(sp(7, 9)),
				Body: &ir.Block{Span: sp(7, 16), Stmts: []*ir.Stmt{
					{Kind: ir.StmtBreak, Span: sp(8, 5), Payload: nil},
					{Kind: ir.StmtContinue, Span: sp(9, 5), Payload: nil},
				}},
			}},
		}},
	}
	subs, bag := emitFuncBody(t, fn, deps)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if len(subs) != 2 {
		t.Fatalf("subs = %d, want if+while", len(subs))
	}
	ifBody := subs[0]
	if name := ifBody.GetString(wire.FuncCaller_Name); name != "Invoke ProcessCtlIf" {
		t.Errorf("if name = %q", name)
	}
	if rt, _ := ifBody.GetVar(wire.FuncCaller_ReturnType); rt != dialect.RetSub.Uint64() {
		t.Errorf("if ReturnType = %d, want RetSub", rt)
	}
	params := ifBody.GetMessages(wire.FuncCaller_Params)
	if len(params) != 2 {
		t.Fatalf("if params = %d, want cond + else-true", len(params))
	}
	if bv, _ := params[1].GetVar(wire.VarValue_BoolValue); bv != 1 {
		t.Errorf("else arm param = %d, want bool true", bv)
	}
	arms := ifBody.GetMessages(wire.FuncCaller_SubCallerData)
	if len(arms) != 2 {
		t.Fatalf("if arms = %d", len(arms))
	}
	for i, arm := range arms {
		if name := arm.GetString(wire.FuncCaller_Name); name != "CodeBlock" {
			t.Errorf("arm %d name = %q", i, name)
		}
	}
	if id := arms[0].GetString(wire.FuncCaller_ID); id != "./Assets/Main.fcg:3:5" {
		t.Errorf("arm0 f1 = %q, want cond span pos", id)
	}
	if id := arms[1].GetString(wire.FuncCaller_ID); id != "./Assets/Main.fcg:5:2" {
		t.Errorf("arm1 f1 = %q, want else keyword pos", id)
	}
	while := subs[1]
	if name := while.GetString(wire.FuncCaller_Name); name != "Invoke ProcessCtlWhile" {
		t.Errorf("while name = %q", name)
	}
	wsubs := while.GetMessages(wire.FuncCaller_SubCallerData)
	if len(wsubs) != 2 {
		t.Fatalf("while subs = %d, want break+continue", len(wsubs))
	}
	if code, _ := wsubs[0].GetVar(wire.FuncCaller_Type); code != 1004 {
		t.Errorf("break opcode = %d, want 1004", code)
	}
	if code, _ := wsubs[1].GetVar(wire.FuncCaller_Type); code != 1005 {
		t.Errorf("continue opcode = %d, want 1005", code)
	}
}

// TestEmitForShapes pins index/range loops incl. slot tracking.
func TestEmitForShapes(t *testing.T) {
	intT := intType()
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(stmtMirror()).APIID)}
	listOfInt := ir.TypeRef{
		Class:   ir.TypeGeneric,
		IDs:     ir.TypeIDs{Storage: 4242, HasStorage: true, Return: 4242, HasReturn: true},
		Payload: &ir.GenericPayload{Family: ir.FamilyList, Args: []ir.TypeRef{intT}},
	}
	fn := ir.Func{
		Name: "F", NameSpan: sp(2, 6), Span: sp(2, 1),
		Params: []ir.Param{{Name: "nums", NameSpan: sp(2, 10), Type: listOfInt, Slot: 0, Span: sp(2, 10)}},
		Body: &ir.Block{Span: sp(2, 18), Stmts: []*ir.Stmt{
			{Kind: ir.StmtFor, Span: sp(3, 3), Payload: &ir.ForPayload{
				Clause: &ir.ForClauseIR{
					Var: "i", VarSpan: sp(3, 7), IterSlot: 1,
					Start: litExpr(dialect.LitInt, "1", intT, sp(3, 11)),
					End:   litExpr(dialect.LitInt, "3", intT, sp(3, 14)),
					Step:  litExpr(dialect.LitInt, "1", intT, sp(3, 17)),
				},
				Body: &ir.Block{Span: sp(3, 20), Stmts: []*ir.Stmt{
					retStmt(localIdent("i", 1, intT, sp(3, 22)), sp(3, 21)),
				}},
			}},
			{Kind: ir.StmtFor, Span: sp(5, 3), Payload: &ir.ForPayload{
				Range: &ir.RangeForIR{
					Key: "k", KeySpan: sp(5, 7), KeySlot: 1,
					Value: "v", ValSpan: sp(5, 10), ValueSlot: 2,
					Collection: localIdent("nums", 0, listOfInt, sp(5, 15)),
				},
				Body: &ir.Block{Span: sp(5, 20), Stmts: []*ir.Stmt{
					retStmt(localIdent("v", 2, intT, sp(5, 22)), sp(5, 21)),
				}},
			}},
		}},
	}
	subs, bag := emitFuncBody(t, fn, deps)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if len(subs) != 2 {
		t.Fatalf("subs = %d", len(subs))
	}
	if code, _ := subs[0].GetVar(wire.FuncCaller_Type); code != 1002 {
		t.Errorf("for-index opcode = %d, want 1002", code)
	}
	p0 := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(p0) != 4 || p0[0].GetString(wire.VarValue_StringValue) != "./Assets/Main.fcg:3:6" {
		t.Errorf("for-index params = %+v", p0)
	}
	if code, _ := subs[1].GetVar(wire.FuncCaller_Type); code != 1020 {
		t.Errorf("for-range opcode = %d, want 1020", code)
	}
	p1 := subs[1].GetMessages(wire.FuncCaller_Params)
	if len(p1) != 3 || p1[0].GetString(wire.VarValue_StringValue) != "./Assets/Main.fcg:5:6" || p1[1].GetString(wire.VarValue_StringValue) != "./Assets/Main.fcg:5:9" {
		t.Errorf("for-range params = %+v", p1)
	}
}

// TestEmitAssignShapes pins setter shapes per target kind.
func TestEmitAssignShapes(t *testing.T) {
	intT := intType()
	strT := scalar(dialect.BuiltinString)
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(stmtMirror()).APIID)}
	fn := ir.Func{
		Name: "F", NameSpan: sp(2, 6), Span: sp(2, 1),
		Params: []ir.Param{
			{Name: "x", NameSpan: sp(2, 10), Type: intT, Slot: 0, Span: sp(2, 10)},
			{Name: "s", NameSpan: sp(2, 16), Type: strT, Slot: 1, Span: sp(2, 16)},
		},
		Body: &ir.Block{Span: sp(2, 22), Stmts: []*ir.Stmt{
			{Kind: ir.StmtAssign, Span: sp(3, 3), Payload: &ir.AssignPayload{
				Op: ir.AssignOpEq, Target: localIdentDecl("x", 0, intT, sp(3, 3), sp(2, 10)),
				Value: litExpr(dialect.LitInt, "5", intT, sp(3, 8))}},
			{Kind: ir.StmtAssign, Span: sp(4, 3), Payload: &ir.AssignPayload{
				Op: ir.AssignOpAdd, Target: localIdentDecl("x", 0, intT, sp(4, 3), sp(2, 10)),
				Value: litExpr(dialect.LitInt, "2", intT, sp(4, 8))}},
			{Kind: ir.StmtAssign, Span: sp(5, 3), Payload: &ir.AssignPayload{
				Op: ir.AssignOpAdd, Target: localIdent("s", 1, strT, sp(5, 3)),
				Value: litExpr(dialect.LitString, `"y"`, strT, sp(5, 8))}},
			{Kind: ir.StmtSelfModify, Span: sp(6, 3), Payload: &ir.SelfModifyPayload{
				Target: localIdentDecl("x", 0, intT, sp(6, 3), sp(2, 10)), Inc: true}},
		}},
	}
	subs, bag := emitFuncBody(t, fn, deps)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if len(subs) != 4 {
		t.Fatalf("subs = %d", len(subs))
	}
	// Plain local set: [slot, rhs, mode0, declPos], RetSub.
	if code, _ := subs[0].GetVar(wire.FuncCaller_Type); code != 94 {
		t.Errorf("setlocal opcode = %d, want 94", code)
	}
	if rt, _ := subs[0].GetVar(wire.FuncCaller_ReturnType); rt != dialect.RetSub.Uint64() {
		t.Errorf("setlocal ReturnType = %d, want RetSub", rt)
	}
	prm := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(prm) != 4 {
		t.Fatalf("setlocal params = %d", len(prm))
	}
	if sv, _ := prm[0].GetVar(wire.VarValue_IntValue); sv != 0 {
		t.Errorf("setlocal slot = %d", sv)
	}
	if mv, _ := prm[2].GetVar(wire.VarValue_IntValue); mv != 0 {
		t.Errorf("plain mode = %d, want 0", mv)
	}
	if dp := prm[3].GetString(wire.VarValue_StringValue); dp != "./Assets/Main.fcg:2:9" {
		t.Errorf("setlocal declPos = %q", dp)
	}
	// Compound add: mode = Add selector 1.
	prm = subs[1].GetMessages(wire.FuncCaller_Params)
	if mv, _ := prm[2].GetVar(wire.VarValue_IntValue); mv != 1 {
		t.Errorf("compound mode = %d, want Add selector 1", mv)
	}
	// String += : Connect intrinsic as rhs, mode 0.
	prm = subs[2].GetMessages(wire.FuncCaller_Params)
	if len(prm) != 4 {
		t.Fatalf("str+= params = %d", len(prm))
	}
	concat := callerOf(t, prm[1])
	if name := concat.GetString(wire.FuncCaller_Name); name != "Invoke Connect" {
		t.Errorf("string+= rhs name = %q, want Connect", name)
	}
	if mv, _ := prm[2].GetVar(wire.VarValue_IntValue); mv != 0 {
		t.Errorf("string+= mode = %d, want 0", mv)
	}
	// Self-modify ++ : SetLocal mode 1 with literal 1.
	prm = subs[3].GetMessages(wire.FuncCaller_Params)
	if mv, _ := prm[2].GetVar(wire.VarValue_IntValue); mv != 1 {
		t.Errorf("selfmodify mode = %d, want 1", mv)
	}
	if iv, _ := prm[1].GetVar(wire.VarValue_IntValue); iv != 1 {
		t.Errorf("selfmodify rhs = %d, want literal 1", iv)
	}
}

// TestEmitIndexCompound pins $modify capture: temp DefLocalVar
// precedes the plain write, read-compute-write in between.
func TestEmitIndexCompound(t *testing.T) {
	intT := intType()
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(stmtMirror()).APIID)}
	listOfInt := ir.TypeRef{
		Class:   ir.TypeGeneric,
		IDs:     ir.TypeIDs{Storage: 4242, HasStorage: true, Return: 4242, HasReturn: true},
		Payload: &ir.GenericPayload{Family: ir.FamilyList, Args: []ir.TypeRef{intT}},
	}
	target := &ir.Expr{
		Kind: ir.ExprIndex, Span: sp(3, 3), Type: intT, HasType: true,
		Payload: &ir.IndexPayload{
			Object:      localIdent("nums", 0, listOfInt, sp(3, 3)),
			Index:       litExpr(dialect.LitInt, "0", intT, sp(3, 8)),
			BracketSpan: sp(3, 7),
			// IR contract: lower stamps capture from the
			// checker fact; the ident base captures, the
			// literal key does not.
			CaptureObject: true,
		},
	}
	fn := ir.Func{
		Name: "F", NameSpan: sp(2, 6), Span: sp(2, 1),
		Params: []ir.Param{{Name: "nums", NameSpan: sp(2, 10), Type: listOfInt, Slot: 0, Span: sp(2, 10)}},
		Body: &ir.Block{Span: sp(2, 18), Stmts: []*ir.Stmt{
			{Kind: ir.StmtAssign, Span: sp(3, 3), Payload: &ir.AssignPayload{
				Op: ir.AssignOpAdd, Target: target,
				Value: litExpr(dialect.LitInt, "5", intT, sp(3, 13))}},
		}},
	}
	subs, bag := emitFuncBody(t, fn, deps)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if len(subs) != 2 {
		t.Fatalf("subs = %d, want temp def + write", len(subs))
	}
	if code, _ := subs[0].GetVar(wire.FuncCaller_Type); code != 2004 {
		t.Errorf("temp opcode = %d, want DefLocalVar 2004", code)
	}
	tparams := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(tparams) != 3 || tparams[0].GetString(wire.VarValue_StringValue) == "" {
		t.Fatalf("temp params = %+v", tparams)
	}
	if dp := tparams[0].GetString(wire.VarValue_StringValue); dp != "./Assets/Main.fcg:3:2:$modify:0" {
		t.Errorf("temp decl = %q, want $modify:0 at stmt pos", dp)
	}
	write := subs[1]
	if name := write.GetString(wire.FuncCaller_Name); name != "Invoke ListSetElement" {
		t.Errorf("write name = %q", name)
	}
	wparams := write.GetMessages(wire.FuncCaller_Params)
	if len(wparams) != 3 {
		t.Fatalf("write params = %d", len(wparams))
	}
	// newVal is the Arithmetic(Add) caller over (capture, 5).
	bin := callerOf(t, wparams[2])
	if code, _ := bin.GetVar(wire.FuncCaller_Type); code != 1061 {
		t.Errorf("compound bin opcode = %d, want Arithmetic 1061", code)
	}
	bparams := bin.GetMessages(wire.FuncCaller_Params)
	if len(bparams) != 3 {
		t.Fatalf("binary params = %d", len(bparams))
	}
	if sv, _ := bparams[1].GetVar(wire.VarValue_IntValue); sv != 1 {
		t.Errorf("binary selector = %d, want Add 1", sv)
	}
}

// TestEmitOperators pins selector/return shapes incl. bitwise
// operand order+position, vector intrinsics, unary forms.
func TestEmitOperators(t *testing.T) {
	intT := intType()
	boolT := scalar(dialect.BuiltinBool)
	vec3T := scalar(dialect.BuiltinVector3)
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(stmtMirror()).APIID)}
	bin := func(op ir.BinaryOp, l, r *ir.Expr, result ir.TypeRef, opSpan contract.Span) *ir.Expr {
		return &ir.Expr{
			Kind: ir.ExprBinary, Span: opSpan, Type: result, HasType: true,
			Payload: &ir.BinaryPayload{Op: op, Left: l, Right: r, OpSpan: opSpan},
		}
	}
	x := func(span contract.Span) *ir.Expr { return localIdent("x", 0, intT, span) }
	// Compare: [l, sel, r], bool pin.
	e := bin(ir.OpLt, x(sp(3, 3)), x(sp(3, 9)), boolT, sp(3, 6))
	v, bag := emitFieldInit(t, e, boolT, deps)
	if bag.HasErrors() {
		t.Fatalf("lt diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 1060 {
		t.Errorf("lt opcode = %d, want Compare 1060", code)
	}
	bp := callerOf(t, v).GetMessages(wire.FuncCaller_Params)
	if len(bp) != 3 {
		t.Fatalf("lt params = %d", len(bp))
	}
	if sv, _ := bp[1].GetVar(wire.VarValue_IntValue); sv != 1 {
		t.Errorf("lt selector = %d, want 1", sv)
	}
	if rt, _ := callerOf(t, v).GetVar(wire.FuncCaller_ReturnType); rt != 2 {
		t.Errorf("lt ReturnType = %d, want bool pin 2", rt)
	}
	// Arithmetic: Number pin 7.
	e = bin(ir.OpAdd, x(sp(3, 3)), x(sp(3, 9)), intT, sp(3, 6))
	v, _ = emitFieldInit(t, e, intT, deps)
	if code := callOp(t, v); code != 1061 {
		t.Errorf("add opcode = %d, want Arithmetic 1061", code)
	}
	if rt, _ := callerOf(t, v).GetVar(wire.FuncCaller_ReturnType); rt != 7 {
		t.Errorf("add ReturnType = %d, want Number pin 7", rt)
	}
	// Bitwise: [l, r, sel], f1 at left operand, int pin.
	e = bin(ir.OpBitAnd, x(sp(3, 3)), x(sp(3, 9)), intT, sp(3, 6))
	v, _ = emitFieldInit(t, e, intT, deps)
	bp = callerOf(t, v).GetMessages(wire.FuncCaller_Params)
	if len(bp) != 3 {
		t.Fatalf("bitwise params = %d", len(bp))
	}
	if sv, _ := bp[2].GetVar(wire.VarValue_IntValue); sv != 6 {
		t.Errorf("bitwise selector pos2 = %d, want 6", sv)
	}
	if id := callerOf(t, v).GetString(wire.FuncCaller_ID); id != "./Assets/Main.fcg:3:2" {
		t.Errorf("bitwise f1 = %q, want left operand pos", id)
	}
	if rt, _ := callerOf(t, v).GetVar(wire.FuncCaller_ReturnType); rt != 3 {
		t.Errorf("bitwise ReturnType = %d, want int pin 3", rt)
	}
	// Unary not / neg / pos.
	notE := &ir.Expr{Kind: ir.ExprUnary, Span: sp(3, 2), Type: boolT, HasType: true,
		Payload: &ir.UnaryPayload{Op: ir.OpNot, Value: localIdent("b", 0, boolT, sp(3, 3))}}
	v, bag = emitFieldInit(t, notE, boolT, deps)
	if bag.HasErrors() {
		t.Fatalf("not diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 1065 {
		t.Errorf("not opcode = %d, want Not 1065", code)
	}
	// BitwiseNot: stock S005 shape — 118, one param, int pin.
	bitnotE := &ir.Expr{Kind: ir.ExprUnary, Span: sp(3, 2), Type: intT, HasType: true,
		Payload: &ir.UnaryPayload{Op: ir.OpBitNot, Value: x(sp(3, 3))}}
	v, bag = emitFieldInit(t, bitnotE, intT, deps)
	if bag.HasErrors() {
		t.Fatalf("bitnot diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 118 {
		t.Errorf("bitnot opcode = %d, want BitwiseNot 118", code)
	}
	if bp := callerOf(t, v).GetMessages(wire.FuncCaller_Params); len(bp) != 1 {
		t.Errorf("bitnot params = %d, want 1", len(bp))
	}
	if rt, _ := callerOf(t, v).GetVar(wire.FuncCaller_ReturnType); rt != 3 {
		t.Errorf("bitnot ReturnType = %d, want int pin 3", rt)
	}
	negE := &ir.Expr{Kind: ir.ExprUnary, Span: sp(3, 2), Type: intT, HasType: true,
		Payload: &ir.UnaryPayload{Op: ir.OpNeg, Value: x(sp(3, 3))}}
	v, _ = emitFieldInit(t, negE, intT, deps)
	if code := callOp(t, v); code != 1061 {
		t.Errorf("neg opcode = %d, want Arithmetic 1061", code)
	}
	np := callerOf(t, v).GetMessages(wire.FuncCaller_Params)
	if len(np) != 3 {
		t.Fatalf("neg params = %d", len(np))
	}
	if iv, _ := np[0].GetVar(wire.VarValue_IntValue); iv != ^uint64(0) {
		t.Errorf("neg first param = %d, want -1 (all bits)", iv)
	}
	if rt, _ := callerOf(t, v).GetVar(wire.FuncCaller_ReturnType); rt != 7 {
		t.Errorf("neg ReturnType = %d, want Number pin 7", rt)
	}
	posE := &ir.Expr{Kind: ir.ExprUnary, Span: sp(3, 2), Type: intT, HasType: true,
		Payload: &ir.UnaryPayload{Op: ir.OpPos, Value: x(sp(3, 3))}}
	v, _ = emitFieldInit(t, posE, intT, deps)
	if v.GetMessage(wire.VarValue_FuncValue) == nil {
		t.Errorf("unary + should pass operand through, got %+v", v.V)
	}
	// Vector add intrinsic + scale.
	va := localIdent("a", 0, vec3T, sp(3, 3))
	vb := localIdent("b", 1, vec3T, sp(3, 9))
	e = bin(ir.OpAdd, va, vb, vec3T, sp(3, 6))
	v, bag = emitFieldInit(t, e, vec3T, deps)
	if bag.HasErrors() {
		t.Fatalf("vecadd diags: %v", bag.Items())
	}
	if code := callOp(t, v); code != 9401 {
		t.Errorf("vecadd opcode = %d, want Add 9401", code)
	}
	if name := callerOf(t, v).GetString(wire.FuncCaller_Name); name != "Invoke Add" {
		t.Errorf("vecadd name = %q", name)
	}
	// String concat via Connect.
	ls := localIdent("s", 0, scalar(dialect.BuiltinString), sp(3, 3))
	e = bin(ir.OpAdd, ls, ls, scalar(dialect.BuiltinString), sp(3, 6))
	v, _ = emitFieldInit(t, e, scalar(dialect.BuiltinString), deps)
	if name := callerOf(t, v).GetString(wire.FuncCaller_Name); name != "Invoke Connect" {
		t.Errorf("concat name = %q", name)
	}
}

// TestEmitSwitchDesugar pins the stock switch shape
// (probe 2026-12-30): the subject is captured once into a
// DefLocalVar slot, then one ProcessCtlIf carries a Compare
// per case (selector 5) plus the default Bool arm, with a
// CodeBlock per clause in source order.
func TestEmitSwitchDesugar(t *testing.T) {
	intT := intType()
	deps := emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(mirrorReg(stmtMirror()).APIID)}
	subject := localIdent("x", 0, intT, sp(3, 9))
	fn := ir.Func{
		Name: "F", NameSpan: sp(2, 6), Span: sp(2, 1),
		Params: []ir.Param{{Name: "x", NameSpan: sp(2, 10), Type: intT, Slot: 0, Span: sp(2, 10)}},
		Body: &ir.Block{Span: sp(2, 14), Stmts: []*ir.Stmt{
			{Kind: ir.StmtSwitch, Span: sp(3, 3), Payload: &ir.SwitchPayload{
				Subject:     subject,
				SubjectSlot: 1,
				Clauses: []ir.SwitchClauseIR{
					{Value: litExpr(dialect.LitInt, "1", intT, sp(3, 18)), Span: sp(3, 16),
						Body: &ir.Block{Stmts: []*ir.Stmt{retStmt(litExpr(dialect.LitInt, "10", intT, sp(3, 24)), sp(3, 22))}}},
					{IsDefault: true, Span: sp(4, 16),
						Body: &ir.Block{Stmts: []*ir.Stmt{retStmt(litExpr(dialect.LitInt, "20", intT, sp(4, 24)), sp(4, 22))}}},
				},
			}},
		}},
	}
	subs, bag := emitFuncBody(t, fn, deps)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if len(subs) != 2 {
		t.Fatalf("subs = %d, want DefLocalVar + ProcessCtlIf", len(subs))
	}
	if name := subs[0].GetString(wire.FuncCaller_Name); name != "Invoke DefLocalVar" {
		t.Errorf("capture name = %q, want DefLocalVar", name)
	}
	dparams := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(dparams) != 3 {
		t.Fatalf("DefLocalVar params = %d", len(dparams))
	}
	if tv, ok := dparams[2].GetVar(wire.VarValue_Int64Value); !ok || tv != 3 {
		t.Errorf("capture typeInfo = %d,%v want boxed int pin 3", tv, ok)
	}
	if name := subs[1].GetString(wire.FuncCaller_Name); name != "Invoke ProcessCtlIf" {
		t.Errorf("switch name = %q", name)
	}
	params := subs[1].GetMessages(wire.FuncCaller_Params)
	if len(params) != 2 {
		t.Fatalf("switch params = %d", len(params))
	}
	eq := callerOf(t, params[0])
	if code, _ := eq.GetVar(wire.FuncCaller_Type); code != 1060 {
		t.Errorf("case eq opcode = %d, want Compare 1060", code)
	}
	if bp := eq.GetMessages(wire.FuncCaller_Params); len(bp) != 3 {
		t.Fatalf("eq params = %d", len(bp))
	} else {
		// Left operand reads the captured subject slot, not
		// the original subject expression.
		inner := callerOf(t, bp[0])
		if code, _ := inner.GetVar(wire.FuncCaller_Type); code != 95 {
			t.Errorf("eq left opcode = %d, want GetLocalVarByIndex 95", code)
		}
		ip := inner.GetMessages(wire.FuncCaller_Params)
		if len(ip) != 2 {
			t.Fatalf("eq left params = %d", len(ip))
		}
		if sv, _ := ip[0].GetVar(wire.VarValue_IntValue); sv != 1 {
			t.Errorf("eq left slot = %d, want captured slot 1", sv)
		}
		if sel, _ := bp[1].GetVar(wire.VarValue_IntValue); sel != 5 {
			t.Errorf("eq selector = %d, want 5 (Eq)", sel)
		}
	}
	if bv, _ := params[1].GetVar(wire.VarValue_BoolValue); bv != 1 {
		t.Errorf("default arm param = %d, want true", bv)
	}
}
