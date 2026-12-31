package emit_test

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/wire"
)

func sp(line, col int) contract.Span {
	return contract.Span{Path: "Assets/Main.fcg", File: 1, StartLine: line, StartCol: col, StartByte: line * 10, EndByte: line*10 + 1}
}

func scalar(c dialect.BuiltinType) ir.TypeRef {
	row, _ := dialect.CarrierOf(c)
	out := ir.TypeRef{Class: ir.TypeScalar, Carrier: c, Scalar: row.Scalar}
	// Hand-built IR must carry the stamp lower would write:
	// scalar pin in all three projections.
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
		t.Errorf("out param Type = %d, want string pin 5 (stock quirk)", v)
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

// TestEmitCollectionZeroValues pins stock zero shapes:
// uninitialized collection FIELDS omit VarDef.Value
// entirely (probe G6/G9/G16), and uninitialized collection
// LOCALS carry the empty VarValue in DefLocalVar (probe
// G16: stock VarValue{} for `var m Map<...>`). Explicit
// {} literals are a different path (ExprMapLit/ExprListLit
// IsMap/IsList shapes, pinned by lower tests).
// TestEmitOutParamDeclPosAnchor pins the declaration-side
// out-param anchor: the declPos recorded for reads/writes
// of an out param is the `out` keyword position (stock
// wire sample: PreparePlayerData result param keys and its
// SetLocalVarByIndex declPos both sit on `out`), not the
// name token. Call-site out-var args anchor on the name
// token instead (separate path, unchanged).
func TestEmitOutParamDeclPosAnchor(t *testing.T) {
	intT := intType()
	read := identE("v", 0, sema.Ref{}, intT, sp(5, 3))
	// IR contract: lower stamps the out-keyword anchor from
	// the checker ref (the param Span, sp(3,12)).
	read.Payload.(*ir.IdentPayload).DeclSpan = sp(3, 12)
	fn := ir.Func{
		Name: "F", NameSpan: sp(3, 6), Span: sp(3, 1),
		Params: []ir.Param{
			{Name: "v", NameSpan: sp(3, 20), Span: sp(3, 12), Type: intT, Out: true, Slot: 0},
		},
		Body: &ir.Block{Stmts: []*ir.Stmt{
			{Kind: ir.StmtReturn, Span: sp(5, 1),
				Payload: &ir.ReturnPayload{Value: read}},
		}},
	}
	files := []*ir.File{{
		Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{
			Name: "Main", Static: true, Module: "Assets/Main.fcg", Span: sp(1, 1),
			Funcs: []ir.Func{fn},
		},
	}}
	res := runEmit(t, files, emit.Deps{HasEditor: true})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	fns := res.Graphs[0].Msg.GetMessages(wire.Graph_Functions)
	if len(fns) != 1 {
		t.Fatalf("funcs = %d", len(fns))
	}
	subs := fns[0].GetMessages(wire.FuncCaller_SubCallerData)
	if len(subs) != 1 {
		t.Fatalf("subs = %d", len(subs))
	}
	params := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(params) != 1 {
		t.Fatalf("return params = %d", len(params))
	}
	getter := params[0].GetMessage(wire.VarValue_FuncValue)
	if getter == nil {
		t.Fatalf("return value not a func-value read: %+v", params[0])
	}
	gp := getter.GetMessages(wire.FuncCaller_Params)
	if len(gp) != 2 {
		t.Fatalf("getter params = %d (%+v)", len(gp), getter)
	}
	if got := gp[1].GetString(wire.VarValue_StringValue); got != "./Assets/Main.fcg:3:11" {
		t.Errorf("out param declPos = %q, want out-keyword anchor ./Assets/Main.fcg:3:11", got)
	}
}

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
			Funcs: []ir.Func{{
				Name: "Run", NameSpan: sp(5, 6), Span: sp(5, 1),
				Body: &ir.Block{Stmts: []*ir.Stmt{
					{Kind: ir.StmtVarDecl, Span: sp(6, 5),
						Payload: &ir.VarDeclPayload{Name: "m", NameSpan: sp(6, 9), Declared: &mapT, Slot: 0}},
					{Kind: ir.StmtVarDecl, Span: sp(7, 5),
						Payload: &ir.VarDeclPayload{Name: "l", NameSpan: sp(7, 9), Declared: &listT, Slot: 1}},
				}},
			}},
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
	for i, vn := range []string{"M", "L"} {
		if vars[i].GetMessage(wire.VarDef_Value) != nil {
			t.Errorf("field %s without init carries VarDef.Value %+v, want omitted (stock)", vn, vars[i].GetMessage(wire.VarDef_Value))
		}
	}
	fns := res.Graphs[0].Msg.GetMessages(wire.Graph_Functions)
	subs := fns[0].GetMessages(wire.FuncCaller_SubCallerData)
	if len(subs) != 2 {
		t.Fatalf("local decl subs = %d", len(subs))
	}
	mparams := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(mparams) != 3 {
		t.Fatalf("DefLocalVar params = %d", len(mparams))
	}
	mv := mparams[1]
	if len(mv.V) != 0 {
		t.Errorf("local map zero = %+v, want empty VarValue (stock probe G16)", mv)
	}
	lparams := subs[1].GetMessages(wire.FuncCaller_Params)
	lv := lparams[1]
	if len(lv.V) != 0 {
		t.Errorf("local list zero = %+v, want empty VarValue (stock probe G16)", lv)
	}
}

// TestEmitDefineZeroValues pins stock zero shapes for
// define-typed slots (probe 2026-12-30, digapet
// HudOnlineReward._ButtonSprite SpriteID): a no-initializer
// field of a named define type omits VarDef.Value entirely
// (like enum/List/Map fields), and a no-initializer local of
// a define type carries the empty VarValue — never the
// carrier zero its scalar base would produce. Plain scalar
// fields/locals keep carrier zeros.
func TestEmitDefineZeroValues(t *testing.T) {
	intT := intType()
	strT := scalar(dialect.BuiltinString)
	namedRef := func(name string, carrier dialect.BuiltinType, id dialect.ID, kind sema.Kind) ir.TypeRef {
		scalar := dialect.ScalarInt
		if carrier == dialect.BuiltinString {
			scalar = dialect.ScalarString
		}
		return ir.TypeRef{
			Class:         ir.TypeNamed,
			Scalar:        scalar,
			ScalarCarrier: carrier,
			Payload: &ir.NamedTypePayload{
				Symbol: sema.SymbolID{Module: sema.Module{Origin: sema.OriginBuiltin, Path: "StdLibrary.fcc"}, Kind: kind, Name: name},
				Name:   name,
			},
			IDs: ir.TypeIDs{Storage: id, HasStorage: true},
		}
	}
	defineRef := func(name string, carrier dialect.BuiltinType, id dialect.ID) ir.TypeRef {
		return namedRef(name, carrier, id, sema.KindType)
	}
	spriteT := defineRef("SpriteID", dialect.BuiltinString, 214)
	configT := defineRef("AssetConfigID", dialect.BuiltinInt, 282)
	enumStrT := namedRef("RarityEnum", dialect.BuiltinString, 9100, sema.KindEnum)
	aliasIntT := namedRef("ScoreAlias", dialect.BuiltinInt, 9200, sema.KindAlias)
	files := []*ir.File{{
		Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{
			Name: "Main", Static: true, Module: "Assets/Main.fcg", Span: sp(1, 1),
			Fields: []ir.Field{
				{Name: "BSprite", NameSpan: sp(2, 3), Type: &spriteT, Span: sp(2, 3)},
				{Name: "BConfig", NameSpan: sp(3, 3), Type: &configT, Span: sp(3, 3)},
				{Name: "PlainStr", NameSpan: sp(4, 3), Type: &strT, Span: sp(4, 3)},
			},
			Funcs: []ir.Func{{
				Name: "Run", NameSpan: sp(6, 6), Span: sp(6, 1),
				Body: &ir.Block{Stmts: []*ir.Stmt{
					{Kind: ir.StmtVarDecl, Span: sp(7, 5),
						Payload: &ir.VarDeclPayload{Name: "a", NameSpan: sp(7, 9), Declared: &spriteT, Slot: 0}},
					{Kind: ir.StmtVarDecl, Span: sp(8, 5),
						Payload: &ir.VarDeclPayload{Name: "b", NameSpan: sp(8, 9), Declared: &intT, Slot: 1}},
					{Kind: ir.StmtVarDecl, Span: sp(9, 5),
						Payload: &ir.VarDeclPayload{Name: "c", NameSpan: sp(9, 9), Declared: &enumStrT, Slot: 2}},
					{Kind: ir.StmtVarDecl, Span: sp(10, 5),
						Payload: &ir.VarDeclPayload{Name: "d", NameSpan: sp(10, 9), Declared: &aliasIntT, Slot: 3}},
				}},
			}},
		},
	}}
	res := runEmit(t, files, emit.Deps{HasEditor: true})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	vars := res.Graphs[0].Msg.GetMessages(wire.Graph_Variables)
	if len(vars) != 3 {
		t.Fatalf("vars = %d", len(vars))
	}
	for i, vn := range []string{"BSprite", "BConfig"} {
		if vars[i].GetMessage(wire.VarDef_Value) != nil {
			t.Errorf("define field %s carries VarDef.Value %+v, want omitted (stock probe 2026-12-30)", vn, vars[i].GetMessage(wire.VarDef_Value))
		}
	}
	if pv := vars[2].GetMessage(wire.VarDef_Value); pv == nil {
		t.Errorf("plain string field VarDef.Value missing, want carrier zero")
	}
	fns := res.Graphs[0].Msg.GetMessages(wire.Graph_Functions)
	subs := fns[0].GetMessages(wire.FuncCaller_SubCallerData)
	if len(subs) != 4 {
		t.Fatalf("local decl subs = %d", len(subs))
	}
	ap := subs[0].GetMessages(wire.FuncCaller_Params)
	if len(ap) != 3 {
		t.Fatalf("DefLocalVar(a) params = %d", len(ap))
	}
	if len(ap[1].V) != 0 {
		t.Errorf("define local zero = %+v, want empty VarValue (stock probe 2026-12-30)", ap[1])
	}
	bp := subs[1].GetMessages(wire.FuncCaller_Params)
	if len(bp) != 3 {
		t.Fatalf("DefLocalVar(b) params = %d", len(bp))
	}
	if iv, ok := bp[1].GetVar(wire.VarValue_IntValue); !ok || iv != 0 {
		t.Errorf("plain int local zero = %+v, want IntValue 0", bp[1])
	}
	// Enum- and alias-typed locals also zero to the empty
	// VarValue (stock samples 2026-12-30: StealAPet ItemType
	// int-enum local and RarityEnum string-enum local both carry
	// VarValue{}; the zero resolves by carrier NAME, and named
	// types have no carrier-name entry).
	for i, name := range []string{"c", "d"} {
		p := subs[2+i].GetMessages(wire.FuncCaller_Params)
		if len(p) != 3 {
			t.Fatalf("DefLocalVar(%s) params = %d", name, len(p))
		}
		if len(p[1].V) != 0 {
			t.Errorf("named local %s zero = %+v, want empty VarValue", name, p[1])
		}
	}
}

// TestEmitGraphDeclarePlatformFlags pins stock Graph.declare
// platform bits (probe 2026-12-30): base 12, undecorated and
// server graphs carry the +8 server flags (20), client-only
// graphs carry neither (12), and a graph with both platform
// decorators carries both sets (28).
func TestEmitGraphDeclarePlatformFlags(t *testing.T) {
	cases := []struct {
		name   string
		client bool
		both   bool
		want   uint64
	}{
		{"undecorated-server-default", false, false, 20},
		{"client-only", true, false, 12},
		{"both", true, true, 28},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := []*ir.File{{
				Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
				Graph: &ir.Graph{
					Name: "Main", Module: "Assets/Main.fcg", Span: sp(1, 1),
					PlatformClient: tc.client, PlatformBoth: tc.both,
				},
			}}
			res := runEmit(t, files, emit.Deps{HasEditor: true})
			if res.Diags.HasErrors() {
				t.Fatalf("diags: %v", res.Diags.Items())
			}
			got, ok := res.Graphs[0].Msg.GetVar(wire.Graph_Declare)
			if !ok || got != tc.want {
				t.Errorf("Graph.declare = %d,%v want %d", got, ok, tc.want)
			}
		})
	}
}

// TestEmitTupleDeclaredDefaults pins tuple-literal filling:
// fields the literal does not write take their DECLARED
// defaults (stock materializes e.g. Size float = 1.0,
// MergeTier int = -1), not the carrier zero. Regression:
// PVZ PlantMetadata{} defaults were emitted as all-zero,
// corrupting storage-template defaults built from them.
func TestEmitTupleDeclaredDefaults(t *testing.T) {
	intT := intType()
	floatT := scalar(dialect.BuiltinFloat)
	strT := scalar(dialect.BuiltinString)
	sym := sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Types.fcc"}, Kind: sema.KindTuple, Name: "Meta"}
	hdr := &ir.File{
		Path: "Assets/Types.fcc", Kind: ir.HeaderFileKind,
		Headers: []ir.HeaderDecl{{
			Kind: ir.HeaderTuple, Name: "Meta", Symbol: sym,
			Payload: &ir.TupleHeaderPayload{Fields: []ir.Field{
				{Name: "Size", NameSpan: sp(2, 3), Type: &floatT,
					Init: litExpr(dialect.LitFloat, "1.0", floatT, sp(2, 15)), Span: sp(2, 3)},
				{Name: "Level", NameSpan: sp(3, 3), Type: &intT,
					Init: litExpr(dialect.LitInt, "1", intT, sp(3, 15)), Span: sp(3, 3)},
				{Name: "MergeTier", NameSpan: sp(4, 3), Type: &intT,
					Init: litExpr(dialect.LitInt, "-1", intT, sp(4, 15)), Span: sp(4, 3)},
				{Name: "Note", NameSpan: sp(5, 3), Type: &strT, Span: sp(5, 3)},
			}},
		}},
	}
	metaT := ir.TypeRef{
		Class:   ir.TypeNamed,
		Payload: &ir.NamedTypePayload{Symbol: sym, Name: "Meta"},
		IDs:     ir.TypeIDs{Storage: 424242, HasStorage: true},
	}
	tupleLit := &ir.Expr{
		Kind: ir.ExprTupleLit, Span: sp(7, 10), Type: metaT, HasType: true,
		Payload: &ir.TuplePayload{},
	}
	files := []*ir.File{hdr, {
		Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{
			Name: "Main", Static: true, Module: "Assets/Main.fcg", Span: sp(1, 1),
			Fields: []ir.Field{
				{Name: "P", NameSpan: sp(7, 3), Type: &metaT, Init: tupleLit, Span: sp(7, 3)},
				{Name: "Q", NameSpan: sp(8, 3), Type: &metaT, Span: sp(8, 3)},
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
	// Q has no initializer at all: stock omits VarDef.Value
	// for initializer-less fields of every type, tuples
	// included (probe G16); declared defaults materialize
	// only through tuple literals (P below) and locals.
	if qval := vars[1].GetMessage(wire.VarDef_Value); qval != nil {
		t.Errorf("tuple field without init carries VarDef.Value %+v, want omitted (stock)", qval)
	}
	val := vars[0].GetMessage(wire.VarDef_Value)
	if val == nil {
		t.Fatal("tuple field value omitted")
	}
	elems := val.GetMessages(wire.VarValue_ListValue)
	if len(elems) != 4 {
		t.Fatalf("tuple defaults elems = %d, want 4 (%+v)", len(elems), val)
	}
	if fb := elems[0].GetBytes(wire.VarValue_FloatValue); len(fb) != 4 || math.Float32frombits(binary.LittleEndian.Uint32(fb)) != 1.0 {
		t.Errorf("Size default bytes = %v, want float32 1.0", fb)
	}
	if v, ok := elems[1].GetVar(wire.VarValue_IntValue); !ok || int64(v) != 1 {
		t.Errorf("Level default = %d/%v, want 1", v, ok)
	}
	if v, ok := elems[2].GetVar(wire.VarValue_IntValue); !ok || int64(v) != -1 {
		t.Errorf("MergeTier default = %d/%v, want -1 (uint64 wrap)", v, ok)
	}
	if s := elems[3].GetString(wire.VarValue_StringValue); s != "" {
		t.Errorf("Note (no declared default) = %q, want empty string zero", s)
	}
}

// TestEmitVectorLiteralUnaryFold pins the all-literal vector
// fast path through unary +/- elements: Vector3{0,-1000,0}
// folds to the dirty Vector3Value bytes (stock shape), not
// a NewVector3 constructor call.
func TestEmitVectorLiteralUnaryFold(t *testing.T) {
	intT := intType()
	neg := &ir.Expr{
		Kind: ir.ExprUnary, Span: sp(3, 15), Type: intT, HasType: true,
		Payload: &ir.UnaryPayload{Op: ir.OpNeg, Value: litExpr(dialect.LitInt, "1000", intT, sp(3, 16))},
	}
	vec := &ir.Expr{
		Kind: ir.ExprVectorLit, Span: sp(3, 10), Type: scalar(dialect.BuiltinVector3), HasType: true,
		Payload: &ir.VectorPayload{Head: "Vector3", Carrier: dialect.BuiltinVector3,
			Elems: []*ir.Expr{litExpr(dialect.LitInt, "0", intT, sp(3, 11)), neg, litExpr(dialect.LitInt, "0", intT, sp(3, 23))}},
	}
	files := []*ir.File{{
		Path: "Assets/Main.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{
			Name: "Main", Static: true, Module: "Assets/Main.fcg", Span: sp(1, 1),
			Fields: []ir.Field{
				{Name: "P", NameSpan: sp(3, 3), Init: vec, Span: sp(3, 3)},
			},
		},
	}}
	res := runEmit(t, files, emit.Deps{HasEditor: true})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	vars := res.Graphs[0].Msg.GetMessages(wire.Graph_Variables)
	val := vars[0].GetMessage(wire.VarDef_Value)
	if val == nil {
		t.Fatal("vector field value omitted")
	}
	raw := val.GetBytes(wire.VarValue_Vector3Value)
	want := wire.VectorPayload([]float64{0, -1000, 0})
	if string(raw) != string(want) {
		t.Errorf("Vector3Value = %x, want folded dirty bytes %x (constructor call emitted instead?)", raw, want)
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
	// #RRGGBB -> hex + "ff" appended (0xFF0000FF),
	// sign-extended through int32.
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
