package sema

import (
	"strings"
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

// sema-graph-refs tests. Semantics: bind/project_calls.go
// graphImport/graphProjection/bindGraphField +
// bind/editor_graphs.go.

func graphFile(path, gname string, static bool, body ...ast.Decl) *ast.File {
	return &ast.File{Path: path, Graph: &ast.GraphDecl{Name: gname, Static: static, Body: body}}
}

func graphRefsRegistry(t *testing.T, ed *toolchain.EditorSnapshot) (*Registry, Module) {
	t.Helper()
	main := graphFile("project/Main.fcg", "Main", true,
		&ast.FieldDecl{Name: "Counter", Type: &ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "int"}}},
		&ast.FuncDecl{Name: "Local", Sig: ast.Signature{Result: ptr(namedType("int"))}},
	)
	main.Imports = []*ast.ImportDecl{
		{Lib: true, Path: `"./LibStatic.fcg"`, Alias: "LibStatic"},
		{Lib: true, Path: `"./LibInst.fcg"`, Alias: "LibInst"},
		{Lib: false, Name: "Helper", Path: `"./Helper.fcg"`},
		{Lib: false, Name: "RuntimeGraph", Path: `"EditorLib.fcc"`},
	}
	libStatic := graphFile("project/LibStatic.fcg", "LibS", true,
		&ast.FieldDecl{Name: "Score", Type: &ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "int"}}},
		&ast.FuncDecl{Name: "Ping", Sig: ast.Signature{
			Params: []ast.ParamWithOut{{Name: "v", Type: namedType("int")}},
			Result: ptr(namedType("int")),
		}},
	)
	libInst := graphFile("project/LibInst.fcg", "LibI", false,
		&ast.FieldDecl{Name: "HP", Type: &ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "int"}}},
		&ast.FuncDecl{Name: "Touch"},
	)
	helper := graphFile("project/Helper.fcg", "HelperG", true)
	editor := &ast.File{Path: "EditorLib.fcc", HeaderDecls: []ast.Decl{
		&ast.DeclareGraphDecl{Name: "RuntimeGraph", Body: []ast.DeclareMember{
			&ast.DeclarePropDecl{Name: "Speed", Type: ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "int"}}},
		}},
	}}
	reg := Build([]*ast.File{main, libStatic, libInst, helper}, nil, []*ast.File{editor}, ed)
	return reg, reg.SourceModule("project/Main.fcg")
}

func TestResolveGraphImport(t *testing.T) {
	reg, from := graphRefsRegistry(t, nil)

	// Static graph via library import alias.
	tgt, ok := reg.ResolveGraphImport(from, "Main", "LibStatic", false, false)
	if !ok || !tgt.Static || tgt.Graph.Name != "LibS" || tgt.Module.Path != "project/LibStatic.fcg" || tgt.Self {
		t.Fatalf("static target = %+v/%v", tgt, ok)
	}
	// Instance graph needs instance=true.
	if _, ok := reg.ResolveGraphImport(from, "Main", "LibInst", false, false); ok {
		t.Errorf("instance graph must not resolve as static")
	}
	tgt, ok = reg.ResolveGraphImport(from, "Main", "LibInst", true, false)
	if !ok || tgt.Static || tgt.Graph.Name != "LibI" {
		t.Fatalf("instance target = %+v/%v", tgt, ok)
	}
	// Part-import (Ident set) never resolves as graph import.
	if _, ok := reg.ResolveGraphImport(from, "Main", "Helper", false, false); ok {
		t.Errorf("part-import qualifier must reject")
	}
	// Shadowed local wins over static resolution.
	if _, ok := reg.ResolveGraphImport(from, "Main", "LibStatic", false, true); ok {
		t.Errorf("shadowed qualifier must reject for static")
	}
	// Owner self-reference.
	tgt, ok = reg.ResolveGraphImport(from, "Main", "Main", false, false)
	if !ok || !tgt.Self || tgt.Graph.Name != "Main" {
		t.Fatalf("self target = %+v/%v", tgt, ok)
	}
	if _, ok := reg.ResolveGraphImport(from, "Main", "", false, false); ok {
		t.Errorf("empty qualifier must reject")
	}
	if _, ok := reg.ResolveGraphImport(from, "Main", "Nope", false, false); ok {
		t.Errorf("unknown qualifier must reject")
	}
}

func TestResolveGraphRefAndProjection(t *testing.T) {
	reg, from := graphRefsRegistry(t, nil)
	intH := sc(dialect.BuiltinInt)

	_, typ, ok := reg.ResolveGraphRef(from, "Main", "LibInst", false)
	if !ok || !SameType(typ, sc(dialect.BuiltinScriptID)) {
		t.Fatalf("instance graph ref type = %+v/%v, want ScriptID", typ, ok)
	}
	_, typ, ok = reg.ResolveGraphRef(from, "Main", "LibStatic", false)
	if !ok || !SameType(typ, sc(dialect.BuiltinStaticScriptID)) {
		t.Fatalf("static graph ref type = %+v/%v, want StaticScriptID", typ, ok)
	}
	_ = intH

	// Alias selector with receiver -> instance graph.
	entityRecv := RuntimeValue(GenericType(dialect.FamilyEntity, nil))
	sel := Selector{Qualifier: "LibInst", Receiver: entityRecv, HasReceiver: true}
	tgt, ok := reg.resolveGraphProjection(from, "Main", sel, false)
	if !ok || tgt.Static {
		t.Fatalf("alias+receiver projection = %+v/%v", tgt, ok)
	}
	// globalEntity receiver falls back to static graph.
	sel = Selector{Qualifier: "LibStatic", Receiver: entityRecv, HasReceiver: true, GlobalEntity: true}
	tgt, ok = reg.resolveGraphProjection(from, "Main", sel, false)
	if !ok || !tgt.Static {
		t.Fatalf("globalEntity fallback = %+v/%v, want static", tgt, ok)
	}
	// Domain selector entity<LibInst> with entity receiver.
	dom := ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "LibInst"}}
	sel = Selector{Domain: &dom, Receiver: entityRecv, HasReceiver: true}
	tgt, ok = reg.resolveGraphProjection(from, "Main", sel, false)
	if !ok || tgt.Graph.Name != "LibI" {
		t.Fatalf("domain selector = %+v/%v", tgt, ok)
	}
	// Domain selector without entity receiver rejects.
	sel = Selector{Domain: &dom, Receiver: rv(sc(dialect.BuiltinInt)), HasReceiver: true}
	if _, ok := reg.resolveGraphProjection(from, "Main", sel, false); ok {
		t.Errorf("entity<Domain> without entity receiver must reject")
	}
}

func TestGraphFieldTypeAndProjectCandidates(t *testing.T) {
	reg, from := graphRefsRegistry(t, nil)
	tgt, _ := reg.ResolveGraphImport(from, "Main", "LibStatic", false, false)
	typ, ok := reg.GraphFieldType(tgt, "Score")
	if !ok || !SameType(typ, sc(dialect.BuiltinInt)) {
		t.Fatalf("Score field = %+v/%v", typ, ok)
	}
	if _, ok := reg.GraphFieldType(tgt, "Nope"); ok {
		t.Errorf("unknown graph field must reject")
	}
	cands := reg.ProjectCandidates(tgt, "Ping")
	if len(cands) != 1 || len(cands[0].Params) != 1 || !cands[0].HasResult {
		t.Fatalf("Ping candidates = %+v", cands)
	}
	if cands[0].Module != "project/LibStatic.fcg" {
		t.Errorf("candidate module = %q", cands[0].Module)
	}
	if got := reg.ProjectCandidates(tgt, "Nope"); len(got) != 0 {
		t.Errorf("unknown func candidates = %+v", got)
	}
}

func TestEditorGraphFieldByTarget(t *testing.T) {
	ed := &toolchain.EditorSnapshot{Graphs: map[string]toolchain.EditorGraph{
		"EditorLib.fcc\x00RuntimeGraph": {ID: "g-rt", FieldIDs: map[string]string{"Speed": "f-speed"}},
	}}
	reg, _ := graphRefsRegistry(t, ed)
	ents := reg.Entries(KindGraph, "RuntimeGraph")
	if len(ents) != 1 {
		t.Fatalf("RuntimeGraph entries = %d, want 1", len(ents))
	}
	target := ents[0].Symbol.ID
	got, typ, ok := reg.EditorGraphFieldByTarget(target, "Speed")
	if !ok || got.FieldID != "f-speed" || got.GraphID != "g-rt" {
		t.Fatalf("editor field = %+v/%v", got, ok)
	}
	if !typ.Valid() || !SameType(typ, sc(dialect.BuiltinInt)) {
		t.Fatalf("editor field joined type = %+v, want int", typ)
	}
	if _, _, ok := reg.EditorGraphFieldByTarget(target, "Nope"); ok {
		t.Errorf("unknown editor field must reject")
	}
	regNil, _ := graphRefsRegistry(t, nil)
	if _, _, ok := regNil.EditorGraphFieldByTarget(target, "Speed"); ok {
		t.Errorf("registry built without snapshot must reject")
	}
}

// TestCheckerEditorPartImportMember pins the missing checker
// rule for part-import aliases to editor declare graphs
// (`import AnimResRegister as AnimRes from "EditorGenLib.fcc"`;
// RT.Speed in plantsvspet census): the alias head resolves to
// the editor graph symbol and the member mints a graph-field
// ref the emit editor-operand path consumes.
// bindEditorGraphField.
func TestCheckerEditorPartImportMember(t *testing.T) {
	ed := &toolchain.EditorSnapshot{Graphs: map[string]toolchain.EditorGraph{
		"EditorLib.fcc\x00RuntimeGraph": {ID: "g-rt", FieldIDs: map[string]string{"Speed": "f-speed"}},
	}}
	parse := func(path, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: 1, Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s failed: %v", path, bag.Items())
		}
		return f
	}
	main := parse("Assets/Main.fcg", `
import RuntimeGraph as RT from "EditorLib.fcc"
static graph Main {
  func Get() int { return RT.Speed }
  func Bad() int { return RT.Nope }
}
`)
	editor := parse("EditorLib.fcc", `
declare static graph RuntimeGraph {
  Speed int
}
`)
	reg := Build([]*ast.File{main}, nil, []*ast.File{editor}, ed)
	res := CheckProgram(reg, []*ast.File{main}, PlatformGate{})
	speedOK, nopeOK := false, false
	for _, d := range res.Diags.Items() {
		if strings.Contains(d.Message, "RT") || strings.Contains(d.Message, "Speed") || strings.Contains(d.Message, "Nope") {
			t.Logf("diag: %v", d.Message)
		}
		if strings.Contains(d.Message, "unresolved member Speed") {
			speedOK = true
		}
		if strings.Contains(d.Message, "has no member Nope") || strings.Contains(d.Message, "unresolved member Nope") {
			nopeOK = true
		}
	}
	if speedOK {
		t.Errorf("RT.Speed must resolve through the editor part-import alias")
	}
	if !nopeOK {
		t.Errorf("RT.Nope must diagnose as missing member (diags=%v)", res.Diags.Items())
	}
}

// TestCheckerEntityAliasGraphMember pins postfix member
// access through an import alias to an instance graph
// (plantsvspet census: thisEntity<Bag>.Bag_BottomList where
// Bag is the alias of Client_Bag): the entity<Alias> argument
// resolves through the graphImport alias loop and fields/
// funcs read on the target graph.
func TestCheckerEntityAliasGraphMember(t *testing.T) {
	parse := func(path, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: 1, Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s failed: %v", path, bag.Items())
		}
		return f
	}
	lib := parse("Assets/Lib.fcg", `
graph Client_Bag {
  Bag_BottomList List<List<object>> = {}
  func AddItem(TargetList List<List<object>>, ItemIndex int) {
  }
}
`)
	main := parse("Assets/Main.fcg", `
import "./Lib.fcg" as Bag
graph Main {
  func Get() List<List<object>> { return thisEntity<Bag>.Bag_BottomList }
  func Call() { thisEntity<Bag>.AddItem(thisEntity<Bag>.Bag_BottomList, 1) }
}
`)
	reg := Build([]*ast.File{main, lib}, nil, nil, nil)
	res := CheckProgram(reg, []*ast.File{main, lib}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("entity<alias-graph> member access must check clean, diags=%v", res.Diags.Items())
	}
}

// TestCheckerEntityAliasGraphPrecedence pins postfix
// precedence: an import-alias graph wins over a same-named
// prelude component in expr<Arg> position (stock probe P9;
// builtin component Bag has no Bag_BottomList yet stock reads
// the aliased graph's field through thisEntity<Bag>).
func TestCheckerEntityAliasGraphPrecedence(t *testing.T) {
	parse := func(path, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: 1, Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s failed: %v", path, bag.Items())
		}
		return f
	}
	builtin := parse("Collection.fcc", `
component Bag {
  Skin int
}
`)
	lib := parse("Assets/Lib.fcg", `
graph Client_Bag {
  Bag_BottomList List<List<object>> = {}
  func AddItem(TargetList List<List<object>>, ItemIndex int) {
  }
}
`)
	main := parse("Assets/Main.fcg", `
import "./Lib.fcg" as Bag
graph Main {
  func Get() List<List<object>> { return thisEntity<Bag>.Bag_BottomList }
  func Call() { thisEntity<Bag>.AddItem(thisEntity<Bag>.Bag_BottomList, 1) }
}
`)
	reg := Build([]*ast.File{main, lib}, []*ast.File{builtin}, nil, nil)
	res := CheckProgram(reg, []*ast.File{main, lib}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("alias graph must win over prelude component Bag in postfix position, diags=%v", res.Diags.Items())
	}
}

func TestGraphFieldWriteModes(t *testing.T) {
	reg := typeFixtureRegistry(t)
	i, i64, f, s := sc(dialect.BuiltinInt), sc(dialect.BuiltinInt64), sc(dialect.BuiltinFloat), sc(dialect.BuiltinString)
	write := func(fieldType TypeHandle, value CastValue, op ast.BinaryOp, compound, external bool) bool {
		if compound {
			site := SiteValue
			if external {
				site = SiteEditorExternal
			}
			return reg.TypeCompound(CompoundInput{Op: op, Site: site, Target: RuntimeValue(fieldType), TargetType: fieldType, Value: value}).OK
		}
		return reg.CompatibleValue(fieldType, value, GraphFieldCompat(external))
	}

	if !write(i, rv(i), ast.OpAdd, false, false) {
		t.Errorf("plain write int=int must accept")
	}
	if write(i, rv(s), ast.OpAdd, false, false) {
		t.Errorf("plain write int=string must reject")
	}
	if !write(i, rv(i), ast.OpAdd, true, false) {
		t.Errorf("int += int must accept")
	}
	if !write(i64, rv(i), ast.OpAdd, true, false) {
		t.Errorf("int64 += int must accept (property mode)")
	}
	if !write(f, rv(i), ast.OpMul, true, false) {
		t.Errorf("float *= int must accept")
	}
	if !write(i, rv(i), ast.OpShl, true, false) {
		t.Errorf("int <<= int must accept (bitwise on int)")
	}
	if write(sc(dialect.BuiltinBool), rv(i), ast.OpBitAnd, true, false) {
		t.Errorf("bool &= int must reject (bitwise mode requires int field)")
	}
	if !write(i, rv(i), ast.OpBitAnd, true, false) {
		t.Errorf("int &= int must accept")
	}
	if write(i, rv(i), ast.OpAdd, true, true) {
		t.Errorf("external editor field write must reject")
	}
	if !write(s, rv(i), ast.OpAdd, true, false) {
		t.Errorf("string += int must accept (stock concat, probe 2026-12-30)")
	}
}

func TestGraphRefPayloads(t *testing.T) {
	reg, from := graphRefsRegistry(t, nil)
	tgt, _ := reg.ResolveGraphImport(from, "Main", "LibStatic", false, false)
	ref := NewGraphRef(tgt.Graph, tgt.Static)
	if ref.Kind != RefGraphRef || !ref.Validate() {
		t.Fatalf("graph ref = %+v", ref)
	}
	if p := ref.Payload.(*GraphRefPayload); !p.Static || p.Target != tgt.Graph {
		t.Fatalf("graph ref payload = %+v", p)
	}
	fref := NewGraphFieldRef(tgt.Graph, "Score", false)
	if fref.Kind != RefGraphField || !fref.Validate() {
		t.Fatalf("graph field ref = %+v", fref)
	}
	if p := fref.Payload.(*GraphFieldRefPayload); p.Field != "Score" || p.Editor {
		t.Fatalf("graph field payload = %+v", p)
	}
	eref := NewEntityRef(true)
	if eref.Kind != RefEntityRef || !eref.Validate() {
		t.Fatalf("entity ref = %+v", eref)
	}
	if RefGraphRef.String() != "graph_ref" || RefGraphField.String() != "graph_field" ||
		RefEntityRef.String() != "entity_ref" {
		t.Errorf("graph ref spellings drifted")
	}
}

func TestDerivedEntityGraphArg(t *testing.T) {
	reg, from := graphRefsRegistry(t, nil)
	reg.AllocateNamedSymbols(alloc.New(dialect.IDFloor, nil)) // placeholder no-op guard
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	ents := reg.Entries(KindGraph, "LibI")
	if len(ents) != 1 {
		t.Fatalf("LibI entries = %d", len(ents))
	}
	graphH := NamedType(ents[0].Symbol.ID)
	entH := GenericType(dialect.FamilyEntity, []TypeHandle{graphH})
	id, ok := reg.DerivedTypeID(entH)
	if !ok || id == 0 {
		t.Fatalf("entity<graph> intern = %d/%v", id, ok)
	}
	key := "runtime:entity:project/LibInst.fcg#LibI"
	found := false
	for _, dt := range al.DerivedTypes() {
		if dt.Key == key && dt.Kind == "entity" {
			found = true
		}
	}
	if !found {
		t.Errorf("derived table missing %q: %+v", key, al.DerivedTypes())
	}
	_ = from
}

// TestAliasHeadInstanceCallAndShadow pins stock alias-head
// semantics (probe 2026-12-30): field reads through an
// instance-graph alias bind (global receiver), but DIRECT
// calls into an instance graph are rejected even when no
// local shadows the alias; a shadowed alias head never
// resolves as a graph (read or call).
func TestAliasHeadInstanceCallAndShadow(t *testing.T) {
	parse := func(id int, path, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s: %v", path, bag.Items())
		}
		return f
	}
	libI := parse(1, "Assets/LibI.fcg", `
graph LibI {
  HP int = 3
  func Ping() int { return HP }
}
`)
	libS := parse(2, "Assets/LibS.fcg", `
static graph LibS {
  HP int = 3
  func Ping() int { return HP }
}
`)
	cases := []struct {
		name       string
		importLine string
		body       string
		wantReject bool
	}{
		{"instance-read", `import "./LibI.fcg" as LibI`, `
  func F() int { return LibI.HP }
`, false},
		{"instance-call", `import "./LibI.fcg" as LibI`, `
  func F() int { return LibI.Ping() }
`, true},
		{"static-call", `import "./LibS.fcg" as LibS`, `
  func F() int { return LibS.Ping() }
`, false},
		{"shadow-read", `import "./LibI.fcg" as LibI`, `
  func F() int {
    var LibI int = 5
    return LibI.HP
  }
`, true},
		{"shadow-call", `import "./LibI.fcg" as LibI`, `
  func F() int {
    var LibI int = 5
    return LibI.Ping()
  }
`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			main := parse(3, "Assets/Main.fcg", `
`+tc.importLine+`

[platform_server]
graph Main {
`+tc.body+`
}
`)
			files := []*ast.File{main, libI, libS}
			reg := Build(files, nil, nil, nil)
			res := CheckProgram(reg, files, PlatformGate{})
			if tc.wantReject && !res.Diags.HasErrors() {
				t.Errorf("diags = %v, want rejection", res.Diags.Items())
			}
			if !tc.wantReject && res.Diags.HasErrors() {
				t.Errorf("diags = %v, want clean", res.Diags.Items())
			}
		})
	}
}

// TestCrossGraphUntypedFieldChain pins stock untyped-field
// inference (probe 2026-12-30): a chain A = B, B = 1 resolves
// cross-graph and own-graph in BOTH declaration orders;
// failures are not memoized into false negatives.
func TestCrossGraphUntypedFieldChain(t *testing.T) {
	parse := func(id int, path, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s: %v", path, bag.Items())
		}
		return f
	}
	mkLib := func(order string) string {
		if order == "fwd" {
			return `
static graph Lib {
  B = 1
  A = B
  func Get() int { return A }
}
`
		}
		return `
static graph Lib {
  A = B
  B = 1
  func Get() int { return A }
}
`
	}
	for _, tc := range []struct {
		name  string
		order string
		read  string
	}{
		{"cross-fwd", "fwd", "Lib.A"},
		{"cross-rev", "rev", "Lib.A"},
		{"own-rev", "rev", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lib := parse(1, "Assets/Lib.fcg", mkLib(tc.order))
			read := tc.read
			if read == "" {
				read = "Lib.Get()"
			}
			main := parse(2, "Assets/Main.fcg", `
import "./Lib.fcg" as Lib

[platform_server]
graph Main {
  func F() int { return `+read+` }
}
`)
			files := []*ast.File{main, lib}
			reg := Build(files, nil, nil, nil)
			res := CheckProgram(reg, files, PlatformGate{})
			if res.Diags.HasErrors() {
				t.Errorf("diags = %v, want clean", res.Diags.Items())
			}
		})
	}
}
