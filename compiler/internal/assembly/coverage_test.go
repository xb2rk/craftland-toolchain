package assembly_test

import (
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

// TestDeriveFactsWalksAllShapes drives the IR walker over every
// statement/expression payload kind (mechanical traversal: no
// panics, nil-safe) plus header payloads.
func TestDeriveFactsWalksAllShapes(t *testing.T) {
	lit := &ir.Expr{Kind: ir.ExprLiteral, Payload: &ir.LiteralPayload{Kind: ir.LitInt, Text: "1"}}
	ident := &ir.Expr{Kind: ir.ExprIdent, Payload: &ir.IdentPayload{Name: "x"}}
	intT := ir.TypeRef{Class: ir.TypeScalar}
	block := &ir.Block{Stmts: []*ir.Stmt{{Kind: ir.StmtReturn, Payload: &ir.ReturnPayload{Value: lit}}}}
	stmts := []*ir.Stmt{
		{Kind: ir.StmtBlock, Payload: &ir.BlockPayload{Block: block}},
		{Kind: ir.StmtExpr, Payload: &ir.ExprStmtPayload{Expr: ident}},
		{Kind: ir.StmtCall, Payload: &ir.CallStmtPayload{Call: ident}},
		{Kind: ir.StmtVarDecl, Payload: &ir.VarDeclPayload{Name: "v", Init: lit}},
		{Kind: ir.StmtAssign, Payload: &ir.AssignPayload{Target: ident, Value: lit}},
		{Kind: ir.StmtFuncPointAssign, Payload: &ir.FuncPointAssignPayload{Target: ident, Value: lit}},
		{Kind: ir.StmtSelfModify, Payload: &ir.SelfModifyPayload{Target: ident, Inc: true}},
		{Kind: ir.StmtIf, Payload: &ir.IfPayload{Cond: lit, Then: block, Else: &ir.Stmt{Kind: ir.StmtBlock, Payload: &ir.BlockPayload{Block: block}}}},
		{Kind: ir.StmtWhile, Payload: &ir.WhilePayload{Cond: lit, Body: block}},
		{Kind: ir.StmtFor, Payload: &ir.ForPayload{Range: &ir.RangeForIR{Collection: ident}, Clause: &ir.ForClauseIR{Start: lit, End: lit, Step: lit}, Body: block}},
		{Kind: ir.StmtSwitch, Payload: &ir.SwitchPayload{Subject: ident, Clauses: []ir.SwitchClauseIR{{Value: lit, Body: block}, {IsDefault: true, Body: block}}}},
		{Kind: ir.StmtBreak},
	}
	exprs := []*ir.Expr{
		{Kind: ir.ExprMember, Payload: &ir.MemberPayload{Object: ident, Name: "M"}},
		{Kind: ir.ExprCall, Payload: &ir.CallPayload{Callee: ident, Args: []*ir.Expr{lit}}},
		{Kind: ir.ExprUnary, Payload: &ir.UnaryPayload{Op: ir.OpNeg, Value: lit}},
		{Kind: ir.ExprBinary, Payload: &ir.BinaryPayload{Op: ir.OpAdd, Left: lit, Right: lit}},
		{Kind: ir.ExprCast, Payload: &ir.CastPayload{Value: lit, Target: intT}},
		{Kind: ir.ExprTypeof, Payload: &ir.TypeofPayload{Target: ir.TypeRef{SymbolID: 424242, HasSymbol: true, Payload: &ir.GenericPayload{Args: []ir.TypeRef{{SymbolID: 424243, HasSymbol: true}}}}}},
		{Kind: ir.ExprGenericPostfix, Payload: &ir.GenericPostfixPayload{Object: ident, Args: []ir.TypeRef{{SymbolID: 424244, HasSymbol: true}}}},
		{Kind: ir.ExprIndex, Payload: &ir.IndexPayload{Object: ident, Index: lit}},
		{Kind: ir.ExprListLit, Payload: &ir.ListPayload{Elems: []*ir.Expr{lit}}},
		{Kind: ir.ExprMapLit, Payload: &ir.MapPayload{Items: []ir.MapItemIR{{Key: lit, Value: lit}}}},
		{Kind: ir.ExprTupleLit, Payload: &ir.TuplePayload{Fields: []ir.NamedFieldIR{{Name: "F", Value: lit}}}},
		{Kind: ir.ExprVectorLit, Payload: &ir.VectorPayload{Elems: []*ir.Expr{lit}}},
		{Kind: ir.ExprLocString, Payload: &ir.LocStringPayload{Text: lit, Args: lit}},
		{Kind: ir.ExprAnonFunc, Payload: &ir.AnonFuncPayload{Func: &ir.Func{Body: block}}},
		{Kind: ir.ExprEntityRef},
		{Kind: ir.ExprIdentLiteral, Payload: &ir.IdentLiteralPayload{Name: "X"}},
		{Kind: ir.ExprOutVar, Payload: &ir.OutVarPayload{Name: "o"}},
	}
	for _, e := range exprs {
		stmts = append(stmts, &ir.Stmt{Kind: ir.StmtExpr, Payload: &ir.ExprStmtPayload{Expr: e}})
	}
	f := &ir.File{
		Path: "Assets/Walk.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{
			Name:   "Walk",
			Fields: []ir.Field{{Name: "F", Init: lit}},
			Funcs:  []ir.Func{{Name: "Fn", Params: []ir.Param{{Default: lit}}, Body: &ir.Block{Stmts: stmts}}},
			Events: []ir.EventListener{{Params: []ir.Param{{Default: lit}}, Body: block}},
		},
		Headers: []ir.HeaderDecl{
			{Kind: ir.HeaderTuple, Payload: &ir.TupleHeaderPayload{Fields: []ir.Field{{Init: lit}}}},
			{Kind: ir.HeaderComponent, Payload: &ir.ComponentHeaderPayload{Fields: []ir.Field{{Init: lit}}}},
			{Kind: ir.HeaderEvent, Payload: &ir.EventHeaderPayload{Params: []ir.Param{{Default: lit}}}},
			{Kind: ir.HeaderFunc, Payload: &ir.FuncHeaderPayload{Func: &ir.Func{Params: []ir.Param{{Default: lit}}}}},
		},
	}
	facts, bag := assembly.DeriveFacts([]*ir.File{f, nil}, nil, nil, nil, nil)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	got := facts["Assets/Walk.fcg"]
	if !got.Components[424242] || !got.Components[424243] || !got.Components[424244] {
		t.Errorf("Components = %v, want typeof+generic+postfix symbols", got.Components)
	}
}

// TestBuildManifestCollisionForceExportElements pins manifest
// collision diag, force-export for static listener graphs, and
// the element-enum program merge.
func TestBuildManifestCollisionForceExportElements(t *testing.T) {
	files := []*ir.File{
		{Path: "A.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "A", Static: true, Events: []ir.EventListener{{Name: "Tick"}}}},
		{Path: "Assets/A.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "A2"}},
	}
	graphs := []emit.EmittedGraph{
		{Path: "A.fcg", Msg: wire.NewMsg(wire.MsgGraph)},
		{Path: "Assets/A.fcg", Msg: wire.NewMsg(wire.MsgGraph)},
	}
	facts := assembly.NewGraphFacts()
	facts.Elements["ELEMENT.None"] = map[any]bool{int64(7): true}
	manifest, bag := assembly.BuildManifest(files, graphs, nil, map[string]*assembly.GraphFacts{"A.fcg": facts}, nil)
	if !bag.HasErrors() {
		t.Fatalf("colliding synthetic graph IDs must diag: %v", bag.Items())
	}
	id := "own://./Assets/A.fcg"
	if _, ok := manifest.ForceExportScripts[id]; !ok {
		t.Errorf("static listener graph must force-export; got %v", manifest.ForceExportScripts)
	}
	if got := string(manifest.ElementEnumValueIDs["ELEMENT.None"]); got != "[7]" {
		// Key cut at first dot: type name is "ELEMENT".
		if got2 := string(manifest.ElementEnumValueIDs["ELEMENT"]); got2 != "[7]" {
			t.Errorf("ElementEnumValueIDs = %v, want ELEMENT:[7]", manifest.ElementEnumValueIDs)
		}
	}
	if got := manifest.GraphID2Path[id]; got != "./Assets/A.fcg" {
		t.Errorf("GraphID2Path = %q", got)
	}
	// Unrepresentable editor path fails closed in BuildManifest.
	_, bag2 := assembly.BuildManifest(files, []emit.EmittedGraph{{Path: "../bad.fcg", Msg: wire.NewMsg(wire.MsgGraph)}}, nil, nil, asmEditor())
	if !bag2.HasErrors() {
		t.Errorf("editor GraphID failure must diag")
	}
}

// TestBuildIndexEditorSeed pins editor-tier seeding: editor
// components/enums/events/props enter the index with empty
// paths, so facts referencing them validate without Scripts.
func TestBuildIndexEditorSeed(t *testing.T) {
	ed := &toolchain.EditorSnapshot{
		Components: map[string]uint64{"EdComp": 150001},
		EnumTypes:  map[uint64]string{150002: "EdEnum"},
		Events:     map[string]toolchain.EditorEvent{"site": {ID: 150003}},
		Props: map[uint64]toolchain.EditorProperty{
			160001: {OwnerID: 150001, ID: 160001, Component: "EdComp", Name: "Level"},
		},
	}
	idx, bag := assembly.BuildIndex(nil, ed, nil, nil)
	if bag.HasErrors() {
		t.Fatalf("BuildIndex: %v", bag.Items())
	}
	facts := assembly.NewGraphFacts()
	facts.Components[150001] = true
	facts.Enums[150002] = true
	facts.Events[150003] = true
	facts.Properties[assembly.BoundProperty{Owner: 150001, ID: 160001}] = true
	row, bag := idx.GraphRow(wire.NewMsg(wire.MsgGraph), facts, nil)
	if bag.HasErrors() {
		t.Fatalf("GraphRow editor facts: %v", bag.Items())
	}
	if len(row.Scripts) != 0 {
		t.Errorf("editor-tier deps carry no script path, got %v", row.Scripts)
	}
	if len(row.ComponentItems) != 1 || row.ComponentItems[0] != 150001 {
		t.Errorf("ComponentItems = %v", row.ComponentItems)
	}
}

// TestDeriveFactsMissingIDsFailClosed pins the missing-ID diag
// path: a property ref without registry/allocator cannot invent
// numbers, so derivation reports instead of guessing.
func TestDeriveFactsMissingIDsFailClosed(t *testing.T) {
	owner := sema.SymbolID{Origin: sema.OriginProject, Module: "Assets/Types.fcc", Kind: sema.KindComponent, Name: "View"}
	e := &ir.Expr{Kind: ir.ExprMember, Ref: sema.NewPropertyRef(owner, "Title", false), Payload: &ir.MemberPayload{Name: "Title"}}
	f := &ir.File{Path: "Assets/M.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "M", Funcs: []ir.Func{{Name: "F", Body: &ir.Block{Stmts: []*ir.Stmt{{Kind: ir.StmtExpr, Payload: &ir.ExprStmtPayload{Expr: e}}}}}}}}
	if _, bag := assembly.DeriveFacts([]*ir.File{f}, nil, nil, nil, nil); !bag.HasErrors() {
		t.Errorf("property without allocated IDs must diag")
	}
	ev := &ir.Expr{Kind: ir.ExprIdent, Ref: sema.NewEventValueRef(sema.SymbolID{Origin: sema.OriginProject, Module: "h.fcc", Kind: sema.KindEvent, Name: "Tick"}), Payload: &ir.IdentPayload{Name: "Tick"}}
	f2 := &ir.File{Path: "Assets/M.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "M", Funcs: []ir.Func{{Name: "F", Body: &ir.Block{Stmts: []*ir.Stmt{{Kind: ir.StmtExpr, Payload: &ir.ExprStmtPayload{Expr: ev}}}}}}}}
	if _, bag := assembly.DeriveFacts([]*ir.File{f2}, nil, nil, nil, nil); !bag.HasErrors() {
		t.Errorf("event without allocated ID must diag")
	}
	en := &ir.Expr{Kind: ir.ExprMember, Ref: sema.NewEnumValueRef(sema.SymbolID{Origin: sema.OriginProject, Module: "h.fcc", Kind: sema.KindEnum, Name: "Mood"}, "Calm", sema.TypeHandle{}, ""), Payload: &ir.MemberPayload{Name: "Calm"}}
	f3 := &ir.File{Path: "Assets/M.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "M", Funcs: []ir.Func{{Name: "F", Body: &ir.Block{Stmts: []*ir.Stmt{{Kind: ir.StmtExpr, Payload: &ir.ExprStmtPayload{Expr: en}}}}}}}}
	if _, bag := assembly.DeriveFacts([]*ir.File{f3}, nil, nil, nil, nil); !bag.HasErrors() {
		t.Errorf("enum without allocated ID must diag")
	}
}

// TestMaterializeMoreGuards pins assembly-name duplicates,
// graph-identity mismatch, and unrepresentable paths.
func TestMaterializeMoreGuards(t *testing.T) {
	ed := asmEditor()
	manifest := assembly.NewScriptManifest()
	graph := emit.EmittedGraph{Path: "Assets/Main.fcg", Msg: wire.NewMsg(wire.MsgGraph)}
	asm := emit.EmittedAssembly{Path: "Assets/Types.fcc", Msg: wire.NewMsg(wire.MsgAssembly)}

	if _, bag := assembly.Materialize(assembly.BundleInput{
		Graphs: []emit.EmittedGraph{graph}, Assemblies: []emit.EmittedAssembly{asm, asm},
		Manifest: manifest, Editor: ed,
	}, nil); !bag.HasErrors() {
		t.Errorf("duplicate assembly name must fail")
	}

	bad := wire.NewMsg(wire.MsgGraph)
	bad.Set(wire.Graph_ID, wire.StringValue("wrong-id"))
	if _, bag := assembly.Materialize(assembly.BundleInput{
		Graphs:   []emit.EmittedGraph{{Path: "Assets/Main.fcg", Msg: bad}},
		Manifest: manifest, Editor: ed,
	}, nil); !bag.HasErrors() {
		t.Errorf("graph identity mismatch must fail")
	}

	if _, bag := assembly.Materialize(assembly.BundleInput{
		Graphs:   []emit.EmittedGraph{{Path: "../escape.fcg", Msg: wire.NewMsg(wire.MsgGraph)}},
		Manifest: manifest, Editor: ed,
	}, nil); !bag.HasErrors() {
		t.Errorf("unrepresentable graph path must fail")
	}
	_ = contract.Bag{}
}
