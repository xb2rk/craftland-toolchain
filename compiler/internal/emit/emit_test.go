package emit_test

import (
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

func sp(line, col int) contract.Span {
	return contract.Span{Path: "Assets/Main.fcg", File: 1, StartLine: line, StartCol: col, StartByte: line * 10, EndByte: line*10 + 1}
}

func scalar(c dialect.BuiltinType) ir.TypeRef {
	row, _ := dialect.CarrierOf(c)
	out := ir.TypeRef{Class: ir.TypeScalar, Carrier: c, Scalar: row.Scalar}
	// Hand-built IR must carry the stamp lower would write:
	// scalar pin in all three projections (8R Inc2).
	if row.HasPin {
		pin := dialect.ID(row.Pin)
		out.IDs = ir.TypeIDs{
			Storage: pin, HasStorage: true,
			Declared: pin, HasDeclared: true,
			Return: pin, HasReturn: true,
		}
	}
	return out
}

// litExpr builds a hand IR literal through the same single
// parse production uses (frontend ast.ParseLiteralValue), so
// test fixtures carry exactly the typed values the parser
// would have produced for the spelling.
func litExpr(kind dialect.LiteralKind, text string, t ir.TypeRef, span contract.Span) *ir.Expr {
	neg := strings.HasPrefix(text, "-")
	return &ir.Expr{
		Kind: ir.ExprLiteral, Span: span,
		Type: t, HasType: true,
		Payload: &ir.LiteralPayload{Text: text, Value: ast.ParseLiteralValue(kind, strings.TrimPrefix(text, "-"), neg)},
	}
}

func intType() ir.TypeRef { return scalar(dialect.BuiltinInt) }

func runEmit(t *testing.T, files []*ir.File, deps emit.Deps) emit.Result {
	t.Helper()
	// Canonical spellings are assembly-owned; hermetic tests pin
	// the editor-less synthetic forms through the same seams
	// production uses.
	if deps.GraphID == nil {
		deps.GraphID = assembly.GraphIDFunc(nil)
	}
	if deps.DisplayPath == nil {
		deps.DisplayPath = assembly.DisplayPathFunc()
	}
	res := emit.EmitGraphs(files, deps, 0)
	return res
}

func hasEmitRule(bag *contract.Bag, rule contract.RuleID) bool {
	for _, d := range bag.Items() {
		if d.Rule == rule {
			return true
		}
	}
	return false
}

// TestEmitEnvelopeAndParams pins the graph envelope, VarDef
// shapes (zero default, literal init), func param infos
// (including the out-param string-type quirk), and return
// types (declared + RetVoid).
func TestEmitEnvelopeAndParams(t *testing.T) {
	intT := intType()
	strT := scalar(dialect.BuiltinString)
	files := []*ir.File{{
		Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{
			Name: "Main", Static: true, Module: "Assets/Main.fcg", Span: sp(1, 1),
			Fields: []ir.Field{
				{Name: "Score", NameSpan: sp(2, 3), Type: &intT, Span: sp(2, 3)},
				{Name: "Label", NameSpan: sp(3, 3), Type: &strT, Span: sp(3, 3),
					Init: litExpr(dialect.LitString, `"hi"`, strT, sp(3, 12))},
			},
			Funcs: []ir.Func{
				{
					Name: "Add", NameSpan: sp(5, 6), Span: sp(5, 1),
					Params: []ir.Param{
						{Name: "a", NameSpan: sp(5, 10), Type: intT, Slot: 0, Span: sp(5, 10)},
						{Name: "out", NameSpan: sp(5, 22), Type: intT, Out: true, Slot: 1, Span: sp(5, 16)},
					},
					Result: &intT,
				},
				{Name: "Ping", NameSpan: sp(8, 6), Span: sp(8, 1)},
			},
			Events: []ir.EventListener{
				{Name: "Pulse", Segments: []string{"Pulse"}, NameSpan: sp(10, 9), Span: sp(10, 3),
					EventID: 777, HasEventID: true},
			},
		},
	}}
	res := runEmit(t, files, emit.Deps{})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	if len(res.Graphs) != 1 {
		t.Fatalf("graphs = %d", len(res.Graphs))
	}
	g := res.Graphs[0].Msg
	if got := g.GetString(wire.Graph_Name); got != "Main" {
		t.Errorf("name = %q", got)
	}
	if got := g.GetString(wire.Graph_ID); got != "own://./Assets/Main.fcg" {
		t.Errorf("id = %q", got)
	}
	// static + server-default: 12 + 1 + 8 = 21.
	if v, ok := g.GetVar(wire.Graph_Declare); !ok || v != 21 {
		t.Errorf("declare = %d,%v want 21", v, ok)
	}
	vars := g.GetMessages(wire.Graph_Variables)
	if len(vars) != 2 {
		t.Fatalf("vars = %d", len(vars))
	}
	if v, _ := vars[0].GetVar(wire.VarDef_TypeID); v != 3 {
		t.Errorf("Score TypeID = %d, want int pin 3", v)
	}
	scoreVal := vars[0].GetMessage(wire.VarDef_Value)
	if scoreVal == nil {
		t.Fatal("Score zero value omitted")
	}
	if v, ok := scoreVal.GetVar(wire.VarValue_IntValue); !ok || v != 0 {
		t.Errorf("Score zero = %d,%v want VarValueInt 0", v, ok)
	}
	labelVal := vars[1].GetMessage(wire.VarDef_Value)
	if labelVal == nil || labelVal.GetString(wire.VarValue_StringValue) != "hi" {
		t.Errorf("Label init = %+v", labelVal)
	}
	fns := g.GetMessages(wire.Graph_Functions)
	if len(fns) != 2 {
		t.Fatalf("funcs = %d", len(fns))
	}
	add := fns[0]
	if add.GetString(wire.FuncCaller_Name) != "Add" {
		t.Errorf("func0 name = %q", add.GetString(wire.FuncCaller_Name))
	}
	if v, ok := add.GetVar(wire.FuncCaller_Type); !ok || v != 1011 {
		t.Errorf("func0 type = %d,%v want CodeBlock 1011", v, ok)
	}
	if v, _ := add.GetVar(wire.FuncCaller_ReturnType); v != 3 {
		t.Errorf("Add ReturnType = %d, want 3", v)
	}
	if v, _ := add.GetVar(wire.FuncCaller_UseUpvalue); v != 1 {
		t.Errorf("Add UseUpvalue = %d, want 1 (out param)", v)
	}
	defs := add.GetMessages(wire.FuncCaller_DefParamInfos)
	if len(defs) != 2 {
		t.Fatalf("defparams = %d", len(defs))
	}
	if v, _ := defs[1].GetVar(wire.FuncDefParam_Type); v != 5 {
		t.Errorf("out param Type = %d, want string pin 5 (V1 quirk)", v)
	}
	if v, _ := defs[1].GetVar(wire.FuncDefParam_OutType); v != 3 {
		t.Errorf("out param OutType = %d, want int pin 3", v)
	}
	ping := fns[1]
	if v, ok := ping.GetVar(wire.FuncCaller_ReturnType); !ok || v != dialect.RetVoid.Uint64() {
		t.Errorf("Ping ReturnType = %d,%v want RetVoid %d", v, ok, dialect.RetVoid)
	}
	rules := g.GetMessages(wire.Graph_Rules)
	if len(rules) != 1 {
		t.Fatalf("rules = %d", len(rules))
	}
	if v, _ := rules[0].GetVar(wire.Rule_EventType); v != 777 {
		t.Errorf("rule EventType = %d, want 777", v)
	}
	cd := rules[0].GetMessage(wire.Rule_CallerData)
	if cd == nil || cd.GetString(wire.FuncCaller_Name) != "Pulse" {
		t.Errorf("rule caller = %+v", cd)
	}
	if _, ok := cd.GetVar(wire.FuncCaller_ReturnType); ok {
		t.Error("rule callerdata must not carry ReturnType")
	}
}

// TestEmitCollectionZeroValues pins stock zero shapes for
// uninitialized collection fields: a Map field's VarDef
// value is IsMap with an empty MapValue (non-nil map at
// runtime), a List field's is IsList — never the empty
// VarValue (nil) the generic ZeroNone path produced.
func TestEmitCollectionZeroValues(t *testing.T) {
	intT := intType()
	strT := scalar(dialect.BuiltinString)
	mapT := ir.TypeRef{
		Class: ir.TypeGeneric,
		IDs:   ir.TypeIDs{Storage: dialect.ID(dialect.AssemblyFamilyMap), HasStorage: true},
		Payload: &ir.GenericPayload{Family: ir.FamilyMap,
			Args: []ir.TypeRef{strT, intT}},
	}
	listT := ir.TypeRef{
		Class: ir.TypeGeneric,
		IDs:   ir.TypeIDs{Storage: dialect.ID(dialect.AssemblyFamilyList), HasStorage: true},
		Payload: &ir.GenericPayload{Family: ir.FamilyList,
			Args: []ir.TypeRef{intT}},
	}
	files := []*ir.File{{
		Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{
			Name: "Main", Static: true, Module: "Assets/Main.fcg", Span: sp(1, 1),
			Fields: []ir.Field{
				{Name: "M", NameSpan: sp(2, 3), Type: &mapT, Span: sp(2, 3)},
				{Name: "L", NameSpan: sp(3, 3), Type: &listT, Span: sp(3, 3)},
			},
		},
	}}
	res := runEmit(t, files, emit.Deps{HasEditor: true})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	vars := res.Graphs[0].Msg.GetMessages(wire.Graph_Variables)
	if len(vars) != 2 {
		t.Fatalf("vars = %d", len(vars))
	}
	mv := vars[0].GetMessage(wire.VarDef_Value)
	if mv == nil {
		t.Fatal("map field zero value omitted (nil map at runtime)")
	}
	if v, _ := mv.GetVar(wire.VarValue_IsMap); v != 1 {
		t.Errorf("map zero IsMap = %d, want 1 (%+v)", v, mv)
	}
	if mv.GetMessage(wire.VarValue_MapValue) == nil {
		t.Errorf("map zero MapValue missing: %+v", mv)
	}
	lv := vars[1].GetMessage(wire.VarDef_Value)
	if lv == nil {
		t.Fatal("list field zero value omitted (nil list at runtime)")
	}
	if v, _ := lv.GetVar(wire.VarValue_IsList); v != 1 {
		t.Errorf("list zero IsList = %d, want 1 (%+v)", v, lv)
	}
}

// TestEmitLiteralForms pins literal encoding through VarDef
// initializers, including BigFloat promotion and boxed int64.
func TestEmitLiteralForms(t *testing.T) {
	intT := intType()
	floatT := scalar(dialect.BuiltinFloat)
	bigT := scalar(dialect.BuiltinBigFloat)
	i64T := scalar(dialect.BuiltinInt64)
	boolT := scalar(dialect.BuiltinBool)
	colorT := scalar(dialect.BuiltinColor)
	fields := []ir.Field{
		{Name: "I", NameSpan: sp(2, 3), Type: &intT, Init: litExpr(dialect.LitInt, "42", intT, sp(2, 8))},
		{Name: "F", NameSpan: sp(3, 3), Type: &floatT, Init: litExpr(dialect.LitFloat, "1.5", floatT, sp(3, 8))},
		{Name: "Big", NameSpan: sp(4, 3), Type: &bigT, Init: litExpr(dialect.LitFloat, "1.5", bigT, sp(4, 8))},
		{Name: "V64", NameSpan: sp(5, 3), Type: &i64T, Init: litExpr(dialect.LitInt, "7", i64T, sp(5, 8))},
		{Name: "B", NameSpan: sp(6, 3), Type: &boolT, Init: litExpr(dialect.LitBool, "true", boolT, sp(6, 8))},
		{Name: "C", NameSpan: sp(7, 3), Type: &colorT, Init: litExpr(dialect.LitColor, "#FF0000", colorT, sp(7, 8))},
	}
	files := []*ir.File{{
		Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{Name: "Main", Module: "Assets/Main.fcg", Span: sp(1, 1), Fields: fields},
	}}
	res := runEmit(t, files, emit.Deps{})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	vars := res.Graphs[0].Msg.GetMessages(wire.Graph_Variables)
	if len(vars) != 6 {
		t.Fatalf("vars = %d", len(vars))
	}
	valOf := func(i int) *wire.Msg { return vars[i].GetMessage(wire.VarDef_Value) }
	if v, ok := valOf(0).GetVar(wire.VarValue_IntValue); !ok || v != 42 {
		t.Errorf("I = %d,%v want 42", v, ok)
	}
	if valOf(1).GetBytes(wire.VarValue_FloatValue) == nil {
		t.Errorf("F float bytes missing")
	}
	big := valOf(2).GetMessage(wire.VarValue_BigFloatValue)
	if big == nil {
		t.Fatalf("Big value = %+v, want BigFloatValue", valOf(2))
	}
	if m, _ := big.GetVar(wire.BigFloatValue_Mantissa); m != 15 {
		t.Errorf("Big mantissa = %d, want 15", m)
	}
	if e, _ := big.GetVar(wire.BigFloatValue_Exponent); e != ^uint64(0) {
		t.Errorf("Big exponent = %d, want -1 (all bits)", e)
	}
	if v, ok := valOf(3).GetVar(wire.VarValue_Int64Value); !ok || v != 7 {
		t.Errorf("V64 = %d,%v want boxed 7", v, ok)
	}
	if v, ok := valOf(4).GetVar(wire.VarValue_BoolValue); !ok || v != 1 {
		t.Errorf("B = %d,%v want 1", v, ok)
	}
	// #RRGGBB -> hex + "ff" appended (V3 parseColorLiteral shape:
	// 0xFF0000FF), sign-extended through int32.
	colorBits := uint32(0xFF0000FF)
	wantColor := uint64(int64(int32(colorBits)))
	if v, ok := valOf(5).GetVar(wire.VarValue_IntValue); !ok || v != wantColor {
		t.Errorf("C = %d,%v want %d", v, ok, wantColor)
	}
}

// TestEmitStorageIDs pins the decision list stages that need
// the mirror (erased list) and the bare-entity pin (D8).
func TestEmitStorageIDs(t *testing.T) {
	intT := intType()
	listT := ir.TypeRef{
		Class: ir.TypeGeneric,
		Payload: &ir.GenericPayload{
			Family: ir.FamilyList,
			Args:   []ir.TypeRef{intT},
		},
	}
	entityT := ir.TypeRef{
		Class:   ir.TypeGeneric,
		Payload: &ir.GenericPayload{Family: ir.FamilyEntity},
	}
	mkFile := func(ret ir.TypeRef) []*ir.File {
		return []*ir.File{{
			Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
			Graph: &ir.Graph{
				Name: "Main", Module: "Assets/Main.fcg", Span: sp(1, 1),
				Funcs: []ir.Func{{Name: "F", NameSpan: sp(2, 6), Span: sp(2, 1), Result: &ret}},
			},
		}}
	}
	// Unstamped generic -> missing-id diag, fail-closed (emit
	// never falls back to name/mirror lookups; the erase
	// decision itself is pinned in sema's storage tests).
	res := runEmit(t, mkFile(listT), emit.Deps{})
	if !hasEmitRule(res.Diags, emit.RuleEmitMissingID) {
		t.Errorf("unstamped List result diags = %v, want missing_id", res.Diags.Items())
	}
	// Stamped erased ID (as lower writes from the mirror join)
	// flows through verbatim.
	listT.IDs = ir.TypeIDs{
		Storage: 4242, HasStorage: true,
		Return: 4242, HasReturn: true,
	}
	res = runEmit(t, mkFile(listT), emit.Deps{})
	if res.Diags.HasErrors() {
		t.Fatalf("stamped list diags: %v", res.Diags.Items())
	}
	fn := res.Graphs[0].Msg.GetMessages(wire.Graph_Functions)[0]
	if v, _ := fn.GetVar(wire.FuncCaller_ReturnType); v != 4242 {
		t.Errorf("List ReturnType = %d, want stamped erased 4242", v)
	}
	// Bare entity result -> dialect pin 240 stamped by lower.
	erow, _ := dialect.CarrierOf(dialect.BuiltinEntity)
	entityT.IDs = ir.TypeIDs{
		Storage: dialect.ID(erow.Pin), HasStorage: true,
		Declared: dialect.ID(erow.Pin), HasDeclared: true,
		Return: dialect.ID(erow.Pin), HasReturn: true,
	}
	res = runEmit(t, mkFile(entityT), emit.Deps{})
	if res.Diags.HasErrors() {
		t.Fatalf("entity diags: %v", res.Diags.Items())
	}
	fn = res.Graphs[0].Msg.GetMessages(wire.Graph_Functions)[0]
	if v, _ := fn.GetVar(wire.FuncCaller_ReturnType); v != 240 {
		t.Errorf("entity ReturnType = %d, want pin 240", v)
	}
}
