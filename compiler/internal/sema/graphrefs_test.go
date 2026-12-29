package sema_test

import (
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
)

// sema-graph-refs red tests. Semantics: V1 bind/project_calls.go
// graphImport/graphProjection/bindGraphField +
// bind/editor_graphs.go (audit 15.1, 15.27).

func graphFile(path, gname string, static bool, body ...ast.Decl) *ast.File {
	return &ast.File{Path: path, Graph: &ast.GraphDecl{Name: gname, Static: static, Body: body}}
}

func graphRefsRegistry(t *testing.T, ed *toolchain.EditorSnapshot) (*sema.Registry, sema.Module) {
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
	editor := &ast.File{Path: "EditorLib.fcc"}
	reg := sema.Build([]*ast.File{main, libStatic, libInst, helper}, nil, []*ast.File{editor}, ed)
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
	// Part-import (Ident set) never resolves as graph import (V1).
	if _, ok := reg.ResolveGraphImport(from, "Main", "Helper", false, false); ok {
		t.Errorf("part-import qualifier must reject")
	}
	// Shadowed local wins over static resolution (V1 value check).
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
	if !ok || !sema.SameType(typ, sc(dialect.BuiltinScriptID)) {
		t.Fatalf("instance graph ref type = %+v/%v, want ScriptID", typ, ok)
	}
	_, typ, ok = reg.ResolveGraphRef(from, "Main", "LibStatic", false)
	if !ok || !sema.SameType(typ, sc(dialect.BuiltinStaticScriptID)) {
		t.Fatalf("static graph ref type = %+v/%v, want StaticScriptID", typ, ok)
	}
	_ = intH

	// Alias selector with receiver -> instance graph.
	entityRecv := sema.RuntimeValue(sema.GenericType("entity", nil))
	sel := sema.Selector{Qualifier: "LibInst", Receiver: entityRecv, HasReceiver: true}
	tgt, ok := reg.ResolveGraphProjection(from, "Main", sel, false)
	if !ok || tgt.Static {
		t.Fatalf("alias+receiver projection = %+v/%v", tgt, ok)
	}
	// globalEntity receiver falls back to static graph.
	sel = sema.Selector{Qualifier: "LibStatic", Receiver: entityRecv, HasReceiver: true, GlobalEntity: true}
	tgt, ok = reg.ResolveGraphProjection(from, "Main", sel, false)
	if !ok || !tgt.Static {
		t.Fatalf("globalEntity fallback = %+v/%v, want static", tgt, ok)
	}
	// Domain selector entity<LibInst> with entity receiver.
	dom := ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "LibInst"}}
	sel = sema.Selector{Domain: &dom, Receiver: entityRecv, HasReceiver: true}
	tgt, ok = reg.ResolveGraphProjection(from, "Main", sel, false)
	if !ok || tgt.Graph.Name != "LibI" {
		t.Fatalf("domain selector = %+v/%v", tgt, ok)
	}
	// Domain selector without entity receiver rejects.
	sel = sema.Selector{Domain: &dom, Receiver: rv(sc(dialect.BuiltinInt)), HasReceiver: true}
	if _, ok := reg.ResolveGraphProjection(from, "Main", sel, false); ok {
		t.Errorf("entity<Domain> without entity receiver must reject")
	}
}

func TestGraphFieldTypeAndProjectCandidates(t *testing.T) {
	reg, from := graphRefsRegistry(t, nil)
	tgt, _ := reg.ResolveGraphImport(from, "Main", "LibStatic", false, false)
	typ, ok := reg.GraphFieldType(tgt, "Score")
	if !ok || !sema.SameType(typ, sc(dialect.BuiltinInt)) {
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

func TestEditorGraphField(t *testing.T) {
	ed := &toolchain.EditorSnapshot{Graphs: map[string]toolchain.EditorGraph{
		"EditorLib.fcc\x00RuntimeGraph": {ID: "g-rt", FieldIDs: map[string]string{"Speed": "f-speed"}},
	}}
	reg, from := graphRefsRegistry(t, ed)
	got, _, ok := reg.ResolveEditorGraphField(from, "RuntimeGraph", "Speed")
	if !ok || got.FieldID != "f-speed" || got.GraphID != "g-rt" {
		t.Fatalf("editor field = %+v/%v", got, ok)
	}
	if _, _, ok := reg.ResolveEditorGraphField(from, "RuntimeGraph", "Nope"); ok {
		t.Errorf("unknown editor field must reject")
	}
	if _, _, ok := reg.ResolveEditorGraphField(from, "LibStatic", "Speed"); ok {
		t.Errorf("non-editor part import must reject")
	}
	regNil, fromNil := graphRefsRegistry(t, nil)
	if _, _, ok := regNil.ResolveEditorGraphField(fromNil, "RuntimeGraph", "Speed"); ok {
		t.Errorf("registry built without snapshot must reject")
	}
}

func TestEditorGraphFieldJoinType(t *testing.T) {
	main := graphFile("project/Main.fcg", "Main", true)
	main.Imports = []*ast.ImportDecl{{Lib: false, Name: "RuntimeGraph", Path: `"EditorLib.fcc"`}}
	editor := &ast.File{Path: "EditorLib.fcc", HeaderDecls: []ast.Decl{
		&ast.DeclareGraphDecl{Name: "RuntimeGraph", Body: []ast.DeclareMember{
			&ast.DeclarePropDecl{Name: "Speed", Type: ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "int"}}},
		}},
	}}
	ed := &toolchain.EditorSnapshot{Graphs: map[string]toolchain.EditorGraph{
		"EditorLib.fcc\x00RuntimeGraph": {ID: "g-rt", FieldIDs: map[string]string{"Speed": "f-speed"}},
	}}
	reg := sema.Build([]*ast.File{main}, nil, []*ast.File{editor}, ed)
	from := reg.SourceModule("project/Main.fcg")
	got, typ, ok := reg.ResolveEditorGraphField(from, "RuntimeGraph", "Speed")
	if !ok || !typ.Valid() || !sema.SameType(typ, sc(dialect.BuiltinInt)) {
		t.Fatalf("editor field join = %+v type=%+v/%v", got, typ, ok)
	}
}

func TestGraphFieldWriteModes(t *testing.T) {
	reg := typeFixtureRegistry(t)
	i, i64, f, s := sc(dialect.BuiltinInt), sc(dialect.BuiltinInt64), sc(dialect.BuiltinFloat), sc(dialect.BuiltinString)
	write := func(fieldType sema.TypeHandle, value sema.CastValue, op ast.BinaryOp, compound, external bool) bool {
		return reg.CompatibleValue(fieldType, value, sema.GraphFieldCompat(op, compound, external))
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
	if write(s, rv(i), ast.OpAdd, true, false) {
		t.Errorf("string += int must reject (mode)")
	}
}

func TestGraphRefPayloads(t *testing.T) {
	reg, from := graphRefsRegistry(t, nil)
	tgt, _ := reg.ResolveGraphImport(from, "Main", "LibStatic", false, false)
	ref := sema.NewGraphRef(tgt.Graph, tgt.Static)
	if ref.Kind != sema.RefGraphRef || !ref.Validate() {
		t.Fatalf("graph ref = %+v", ref)
	}
	if p := ref.Payload.(*sema.GraphRefPayload); !p.Static || p.Target != tgt.Graph {
		t.Fatalf("graph ref payload = %+v", p)
	}
	fref := sema.NewGraphFieldRef(tgt.Graph, "Score", false)
	if fref.Kind != sema.RefGraphField || !fref.Validate() {
		t.Fatalf("graph field ref = %+v", fref)
	}
	if p := fref.Payload.(*sema.GraphFieldRefPayload); p.Field != "Score" || p.Editor {
		t.Fatalf("graph field payload = %+v", p)
	}
	eref := sema.NewEntityRef(true)
	if eref.Kind != sema.RefEntityRef || !eref.Validate() {
		t.Fatalf("entity ref = %+v", eref)
	}
	if sema.RefGraphRef.String() != "graph_ref" || sema.RefGraphField.String() != "graph_field" ||
		sema.RefEntityRef.String() != "entity_ref" {
		t.Errorf("graph ref spellings drifted")
	}
}

func TestDerivedEntityGraphArg(t *testing.T) {
	reg, from := graphRefsRegistry(t, nil)
	reg.AllocateNamedSymbols(alloc.New(uint64(dialect.IDFloor), nil)) // placeholder no-op guard
	al := alloc.New(uint64(dialect.IDFloor), nil)
	reg.AllocateNamedSymbols(al)
	ents := reg.Entries(sema.KindGraph, "LibI")
	if len(ents) != 1 {
		t.Fatalf("LibI entries = %d", len(ents))
	}
	graphH := sema.NamedType(ents[0].Symbol.ID)
	entH := sema.GenericType("entity", []sema.TypeHandle{graphH})
	id, ok := reg.DerivedTypeID(entH, al)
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
