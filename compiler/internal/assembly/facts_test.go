package assembly_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/lower"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

const asmFixtureRoot = "../../testdata/corpus_v1/sema-checker-walker"

func parseAsmFixture(t *testing.T, rels ...string) []*ast.File {
	t.Helper()
	var files []*ast.File
	for i, rel := range rels {
		data, err := os.ReadFile(filepath.Join(asmFixtureRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(i + 1), Path: rel, Bytes: data}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("fixture %s parse: %d diags", rel, len(bag.Items()))
		}
		files = append(files, f)
	}
	return files
}

type asmPipeline struct {
	reg   *sema.Registry
	al    *alloc.Allocator
	res   sema.CheckResult
	files []*ir.File
}

// runAssemblyPipeline mirrors the emit assembly tests: parse the
// checker fixture, check, freeze, lower.
func runAssemblyPipeline(t *testing.T) asmPipeline {
	t.Helper()
	project := parseAsmFixture(t,
		"project/Assets/Types.fcc",
		"project/Assets/Other.fcg",
		"project/Assets/Main.fcg",
	)
	builtin := parseAsmFixture(t, "builtin/Lib.fcc")
	reg := sema.Build(project, builtin, nil, nil)
	reg.AttachMirror(asmMirror())
	res := sema.CheckProgram(reg, project, sema.PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("checker diags: %v", res.Diags.Items())
	}
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	reg.InternDerivedTypes(&res)
	al.FreezeTypes()
	irFiles, bag := lower.LowerProject(project, &res, reg, al, 0)
	if bag.HasErrors() {
		t.Fatalf("lower diags: %v", bag.Items())
	}
	return asmPipeline{reg: reg, al: al, res: res, files: irFiles}
}

func asmMirror() *toolchain.Mirror {
	m := &toolchain.Mirror{
		TypesByName: map[string]dialect.ID{"List<object>": 4242, "FuncPoint": 4243, "Counter": 6101},
		APIsByFile: map[string]map[string]dialect.ID{
			"Lib.fcc":        {"BuiltinAdd": 9001},
			"List.fcc":       {"ListGetElement": 9101, "ListSetElement": 9102},
			"Math.fcc":       {"GetX": 9301, "NewVector3": 9302, "SetX": 9303, "Add": 9401, "Vector2Scale": 9402},
			"StdLibrary.fcc": {"GetReplicationData": 9201, "Connect": 9501, "SetReplicationData": 9202},
			"Map.fcc":        {"MapGetValue": 9601, "SetElement": 9602},
		},
		ComponentsByFile: map[string]map[string]toolchain.MirrorComponent{
			"Lib.fcc": {"Counter": {Name: "Counter", ID: 6101}},
		},
	}
	return m
}

func asmEditor() *toolchain.EditorSnapshot {
	return &toolchain.EditorSnapshot{Prefix: []byte("FC"), Contract: toolchain.DefaultEditorContract()}
}

func symbolNum(t *testing.T, p asmPipeline, kind sema.Kind, name string) dialect.ID {
	t.Helper()
	entries := p.reg.Entries(kind, name)
	if len(entries) != 1 {
		t.Fatalf("Entries(%v,%q) = %d, want 1", kind, name, len(entries))
	}
	id := entries[0].Symbol.ID
	space, ok := sema.SpaceForKind(kind)
	if !ok {
		t.Fatalf("no alloc space for %v", kind)
	}
	num, ok := p.al.IDFor(space, id.String())
	if !ok {
		t.Fatalf("symbol %s has no allocated ID", id)
	}
	return num
}

// TestDeriveFactsFromIR pins approach A: Main.fcg facts derived
// from IR after lower — View.Title bound property (instance and
// static), View component view, Mood enum; the unused Tick event
// and the undeclared Pulse listener produce no event fact.
func TestDeriveFactsFromIR(t *testing.T) {
	p := runAssemblyPipeline(t)
	factsByFile, bag := assembly.DeriveFacts(p.files, assembly.BuildSymbolTables(p.reg, p.al), p.res.Elements, nil)
	if bag.HasErrors() {
		t.Fatalf("DeriveFacts diags: %v", bag.Items())
	}
	main := factsByFile["project/Assets/Main.fcg"]
	if main == nil {
		t.Fatal("no facts for Main.fcg")
	}
	viewNum := symbolNum(t, p, sema.KindComponent, "View")
	moodNum := symbolNum(t, p, sema.KindEnum, "Mood")
	tickNum := symbolNum(t, p, sema.KindEvent, "Tick")

	foundProp := false
	for bp := range main.Properties {
		if bp.Owner == viewNum {
			foundProp = true
		}
	}
	if !foundProp {
		t.Errorf("Properties = %v, want a View-owned property", main.Properties)
	}
	if !main.Components[viewNum] {
		t.Errorf("Components = %v, want View (%d)", main.Components, viewNum)
	}
	if !main.Enums[moodNum] {
		t.Errorf("Enums = %v, want Mood (%d)", main.Enums, moodNum)
	}
	if main.Events[tickNum] {
		t.Errorf("unused Tick event must not be recorded: %v", main.Events)
	}
	if len(main.Events) != 0 {
		t.Errorf("Events = %v, want empty (listener's own event is not a value fact)", main.Events)
	}
}

// TestDeriveFactsElementsMerge pins the recorder merge: a
// recorded element-enum request with a resolved value lands in
// every graph file's facts keyed by request key (the recorder
// carries no per-file attribution — recorded drift vs V1).
func TestDeriveFactsElementsMerge(t *testing.T) {
	p := runAssemblyPipeline(t)
	rec := sema.NewElementEnumRecorder()
	rec.Record(sema.ElementEnumRequest{Type: "ELEMENT", Member: "None"})
	resolved := map[string]sema.ElementEnumValue{
		"ELEMENT.None": {Name: "None", Integer: 7},
	}
	factsByFile, bag := assembly.DeriveFacts(p.files, assembly.BuildSymbolTables(p.reg, p.al), rec, resolved)
	if bag.HasErrors() {
		t.Fatalf("DeriveFacts diags: %v", bag.Items())
	}
	main := factsByFile["project/Assets/Main.fcg"]
	if main == nil {
		t.Fatal("no facts for Main.fcg")
	}
	vals := main.Elements["ELEMENT.None"]
	if len(vals) != 1 || !vals[int64(7)] {
		t.Errorf("Elements[ELEMENT.None] = %v, want {7}", vals)
	}
	// Unresolved request fails closed instead of silently dropping
	// (a non-nil resolved table means resolution was attempted).
	rec2 := sema.NewElementEnumRecorder()
	rec2.Record(sema.ElementEnumRequest{Type: "ELEMENT", Member: "None"})
	empty := map[string]sema.ElementEnumValue{}
	if _, bag2 := assembly.DeriveFacts(p.files, assembly.BuildSymbolTables(p.reg, p.al), rec2, empty); !bag2.HasErrors() {
		t.Errorf("unresolved element request must fail closed")
	}
}

// TestDeriveFactsWalksAllShapes drives the IR walker over every
// statement/expression payload kind (mechanical traversal: no
// panics, nil-safe) plus header payloads.
func TestDeriveFactsWalksAllShapes(t *testing.T) {
	lit := &ir.Expr{Kind: ir.ExprLiteral, Payload: &ir.LiteralPayload{Text: "1", Value: dialect.IntLiteralOf(1)}}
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
		{Kind: ir.ExprTypeof, Payload: &ir.TypeofPayload{Target: ir.TypeRef{IDs: ir.TypeIDs{Declared: 424242, HasDeclared: true}, Payload: &ir.GenericPayload{Args: []ir.TypeRef{{IDs: ir.TypeIDs{Declared: 424243, HasDeclared: true}}}}}}},
		{Kind: ir.ExprGenericPostfix, Payload: &ir.GenericPostfixPayload{Object: ident, Args: []ir.TypeRef{{IDs: ir.TypeIDs{Declared: 424244, HasDeclared: true}}}}},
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
	facts, bag := assembly.DeriveFacts([]*ir.File{f, nil}, assembly.SymbolTables{}, nil, nil)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	got := facts["Assets/Walk.fcg"]
	if !got.Components[424242] || !got.Components[424243] || !got.Components[424244] {
		t.Errorf("Components = %v, want typeof+generic+postfix symbols", got.Components)
	}
}

// TestDeriveFactsMissingIDsFailClosed pins the missing-ID diag
// path: a property ref without registry/allocator cannot invent
// numbers, so derivation reports instead of guessing.
func TestDeriveFactsMissingIDsFailClosed(t *testing.T) {
	owner := sema.SymbolID{Origin: sema.OriginProject, Module: "Assets/Types.fcc", Kind: sema.KindComponent, Name: "View"}
	e := &ir.Expr{Kind: ir.ExprMember, Ref: sema.NewPropertyRef(owner, "Title", false), Payload: &ir.MemberPayload{Name: "Title"}}
	f := &ir.File{Path: "Assets/M.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "M", Funcs: []ir.Func{{Name: "F", Body: &ir.Block{Stmts: []*ir.Stmt{{Kind: ir.StmtExpr, Payload: &ir.ExprStmtPayload{Expr: e}}}}}}}}
	if _, bag := assembly.DeriveFacts([]*ir.File{f}, assembly.SymbolTables{}, nil, nil); !bag.HasErrors() {
		t.Errorf("property without allocated IDs must diag")
	}
	ev := &ir.Expr{Kind: ir.ExprIdent, Ref: sema.NewEventValueRef(sema.SymbolID{Origin: sema.OriginProject, Module: "h.fcc", Kind: sema.KindEvent, Name: "Tick"}), Payload: &ir.IdentPayload{Name: "Tick"}}
	f2 := &ir.File{Path: "Assets/M.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "M", Funcs: []ir.Func{{Name: "F", Body: &ir.Block{Stmts: []*ir.Stmt{{Kind: ir.StmtExpr, Payload: &ir.ExprStmtPayload{Expr: ev}}}}}}}}
	if _, bag := assembly.DeriveFacts([]*ir.File{f2}, assembly.SymbolTables{}, nil, nil); !bag.HasErrors() {
		t.Errorf("event without allocated ID must diag")
	}
	en := &ir.Expr{Kind: ir.ExprMember, Ref: sema.NewEnumValueRef(sema.SymbolID{Origin: sema.OriginProject, Module: "h.fcc", Kind: sema.KindEnum, Name: "Mood"}, "Calm", sema.TypeHandle{}, dialect.LiteralValue{}), Payload: &ir.MemberPayload{Name: "Calm"}}
	f3 := &ir.File{Path: "Assets/M.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "M", Funcs: []ir.Func{{Name: "F", Body: &ir.Block{Stmts: []*ir.Stmt{{Kind: ir.StmtExpr, Payload: &ir.ExprStmtPayload{Expr: en}}}}}}}}
	if _, bag := assembly.DeriveFacts([]*ir.File{f3}, assembly.SymbolTables{}, nil, nil); !bag.HasErrors() {
		t.Errorf("enum without allocated ID must diag")
	}
}

// TestDeriveFactsLeafPayloadsQuiet pins the Phase 6 walker
// classification: known leaf payloads (literal/ident/out-var
// exprs, enum headers) walk without diagnostics, while the
// switches' defaults reserve diagnostics for payload kinds
// added to ir later (sealed interfaces make those
// unconstructable here, so the default is future-proofing).
func TestDeriveFactsLeafPayloadsQuiet(t *testing.T) {
	leaf := func(p ir.ExprPayload) *ir.Stmt {
		e := &ir.Expr{Kind: ir.ExprLiteral, Payload: p}
		return &ir.Stmt{Kind: ir.StmtExpr, Payload: &ir.ExprStmtPayload{Expr: e}}
	}
	stmts := []*ir.Stmt{
		leaf(&ir.LiteralPayload{}),
		leaf(&ir.IdentPayload{Name: "x"}),
		leaf(&ir.OutVarPayload{Name: "y"}),
	}
	f := &ir.File{Path: "Assets/M.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "M", Funcs: []ir.Func{{Name: "F", Body: &ir.Block{Stmts: stmts}}}}}
	_, bag := assembly.DeriveFacts([]*ir.File{f}, assembly.SymbolTables{}, nil, nil)
	for _, d := range bag.Items() {
		if strings.Contains(d.Message, "unsupported IR") {
			t.Fatalf("known leaf payload diagged: %v", d.Message)
		}
	}
	hdr := &ir.File{Path: "Assets/H.fcc", Kind: ir.HeaderFileKind, Headers: []ir.HeaderDecl{{Payload: &ir.EnumHeaderPayload{}}}}
	_, bag = assembly.DeriveFacts([]*ir.File{hdr}, assembly.SymbolTables{}, nil, nil)
	for _, d := range bag.Items() {
		if strings.Contains(d.Message, "unsupported IR") {
			t.Fatalf("known header leaf diagged: %v", d.Message)
		}
	}
}

// TestSymbolNumbersWireJoin pins the stock wire-ID join at the
// assembly boundary: builtin component symbols (mirror ID 10
// for Entity) and their property members resolve through
// Registry.WireID when the allocator never issued them, so
// BindingNames/generics and facts see stock parts.
func TestSymbolNumbersWireJoin(t *testing.T) {
	builtin := &ast.File{Path: "Lib.fcc", HeaderDecls: []ast.Decl{
		&ast.ComponentDecl{
			Name:   ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "Entity"}},
			Fields: []ast.FieldDecl{{Name: "Title", Type: &ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "string"}}}},
		},
	}}
	reg := sema.Build(nil, []*ast.File{builtin}, nil, nil)
	reg.AttachMirror(&toolchain.Mirror{
		ComponentsByFile: map[string]map[string]toolchain.MirrorComponent{
			"Lib.fcc": {"Entity": {Name: "Entity", ID: 10, Props: []toolchain.MirrorProp{{Name: "Title", ID: 5555}}}},
		},
	})
	nums := assembly.BuildSymbolTables(reg, alloc.New(dialect.IDFloor, nil)).ByNumber
	compID := sema.SymbolID{Origin: sema.OriginBuiltin, Module: "Lib.fcc", Kind: sema.KindComponent, Name: "Entity"}
	if got, ok := nums[10]; !ok || got != compID {
		t.Errorf("SymbolNumbers[10] = %+v/%v, want Entity component", got, ok)
	}
	propID := sema.SymbolID{Origin: sema.OriginBuiltin, Module: "Lib.fcc", Kind: sema.KindField, Owner: "Entity", Name: "Title"}
	if got, ok := nums[5555]; !ok || got != propID {
		t.Errorf("SymbolNumbers[5555] = %+v/%v, want Entity.Title prop", got, ok)
	}
}
