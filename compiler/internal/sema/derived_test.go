package sema_test

import (
	"slices"
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
)

// sema-derived-types red tests. Semantics: V1 bind/typid.go +
// bind/types.go FindTypeShape (audit 15.32, 15.33) over typed
// handles; allocator mechanics already landed in alloc
// (InternType/FreezeTypes fail-closed).

func derivedFixture(t *testing.T) (*sema.Registry, sema.Module) {
	t.Helper()
	reg := typeFixtureRegistry(t) // sema-type-assign fixture
	return reg, reg.SourceModule("project/Types.fcc")
}

func listTypeOf(elem sema.TypeHandle) sema.TypeHandle { return sema.ListType(elem) }

func funcHandle(t *testing.T, reg *sema.Registry, from sema.Module, async bool, params []ast.ParamWithOut, result string) sema.TypeHandle {
	t.Helper()
	dt := ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeFunc, Func: &ast.FuncTypeRef{
		Async: async,
		Sig: ast.Signature{
			Params: params,
			Result: ptr(namedType(result)),
		},
	}}}
	return resolveOK(t, reg, from, dt)
}

// TestReceiverReturnID pins the entity receiver return IDs
// (Phase 8 C3): one interned ID per kind per generation,
// gated on an editor snapshot (V1 runtimeEntity); without an
// editor the registry stamps nothing.
func TestReceiverReturnID(t *testing.T) {
	al := alloc.New(dialect.IDFloor, nil)
	noEd := sema.Build(nil, nil, nil, nil)
	noEd.AttachAllocator(al)
	if _, ok := noEd.ReceiverReturnID(false); ok {
		t.Fatalf("no-editor registry must not stamp receiver IDs")
	}
	reg := sema.Build(nil, nil, nil, &toolchain.EditorSnapshot{})
	reg.AttachAllocator(al)
	thisID, ok := reg.ReceiverReturnID(false)
	if !ok || thisID == 0 {
		t.Fatalf("thisEntity receiver ID = %d,%v", thisID, ok)
	}
	globID, ok := reg.ReceiverReturnID(true)
	if !ok || globID == 0 || globID == thisID {
		t.Fatalf("globalEntity receiver ID = %d,%v (this %d)", globID, ok, thisID)
	}
	again, _ := reg.ReceiverReturnID(false)
	if again != thisID {
		t.Fatalf("receiver ID not stable: %d != %d", again, thisID)
	}
	// The IDs must be pre-interned before FreezeTypes (lower
	// runs across the freeze and would miss otherwise).
	al2 := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al2)
	reg.InternDerivedTypes(&sema.CheckResult{})
	al2.FreezeTypes()
	if id, ok := reg.ReceiverReturnID(true); !ok || id == 0 {
		t.Fatalf("post-freeze globalEntity receiver ID = %d,%v, want pre-interned hit", id, ok)
	}
}

func TestDerivedKeyShapes(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	intH := sema.ScalarType(dialect.BuiltinInt)
	strH := sema.ScalarType(dialect.BuiltinString)

	cases := []struct {
		desc string
		h    sema.TypeHandle
		want string
	}{
		{"list int", listTypeOf(intH), `List["int"]`},
		{"map string,int", sema.MapType(strH, intH), `Map["string","int"]`},
		// V1-faithful: json.Marshal HTML-escapes <> in nested keys.
		{"nested list", listTypeOf(listTypeOf(intH)), `List["List\u003cint,int\u003e"]`},
		{"list of named enum", listTypeOf(byName("Mood")), `List["enum:project/Types.fcc:Mood"]`},
	}
	for _, tc := range cases {
		got, ok := reg.DerivedKey(tc.h)
		if !ok || got != tc.want {
			t.Errorf("%s: DerivedKey = %q/%v, want %q", tc.desc, got, ok, tc.want)
		}
	}
	// Scalars and named types are not derived shapes.
	if _, ok := reg.DerivedKey(intH); ok {
		t.Errorf("scalar must have no derived key")
	}
	if _, ok := reg.DerivedKey(byName("Mood")); ok {
		t.Errorf("named enum must have no derived key")
	}
	// Every named kind spells kind:module:name inside identities.
	for name, kind := range map[string]string{
		"Animal": "type", "Mood": "enum", "Pair": "tuple",
		"ScoreText": "alias", "View": "component", "ScoreFunc": "funcpoint",
	} {
		key, ok := reg.DerivedKey(listTypeOf(byName(name)))
		want := "List[\"" + kind + ":project/Types.fcc:" + name + "\"]"
		if !ok || key != want {
			t.Errorf("List<%s> key = %q/%v, want %q", name, key, ok, want)
		}
	}
}

func TestDerivedTypeIDFuncShapes(t *testing.T) {
	reg, from := derivedFixture(t)
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)

	intParam := ast.ParamWithOut{Name: "v", Type: namedType("int")}
	inline := funcHandle(t, reg, from, false, []ast.ParamWithOut{intParam}, "int")
	id, ok := reg.DerivedTypeID(inline)
	if !ok || id == 0 {
		t.Fatalf("inline func intern = %d/%v", id, ok)
	}
	key, _ := reg.FuncClassKey(inline)
	found := false
	for _, dt := range al.DerivedTypes() {
		if dt.Key == key && dt.Kind == "func" && len(dt.Parts) == 0 {
			found = true
		}
	}
	if !found {
		t.Errorf("derived table missing func entry %q: %+v", key, al.DerivedTypes())
	}

	scoreFunc := resolveOK(t, reg, from, namedType("ScoreFunc"))
	fid, ok := reg.DerivedTypeID(scoreFunc)
	if !ok || fid == 0 || fid == id {
		t.Errorf("named funcpoint intern = %d/%v (inline was %d)", fid, ok, id)
	}

	// Entity generics inside a signature identity expand the arg.
	entParam := ast.ParamWithOut{Name: "e", Type: ast.DomainType{Type: ast.TypeRef{
		Kind: ast.TypeGeneric, Name: "entity", Family: ast.FamilyEntity,
		Args: []ast.DomainType{namedType("View")},
	}}}
	entFunc := funcHandle(t, reg, from, false, []ast.ParamWithOut{entParam}, "int")
	fk, ok := reg.FuncClassKey(entFunc)
	wantFK := `runtime:func:{"Async":false,"Params":["entity\u003ccomponent:project/Types.fcc:View\u003e"],"Result":"int"}`
	if !ok || fk != wantFK {
		t.Errorf("entity-param func class = %q/%v, want %q", fk, ok, wantFK)
	}
}

func TestFuncClassKey(t *testing.T) {
	reg, from := derivedFixture(t)
	intParam := ast.ParamWithOut{Name: "v", Type: namedType("int")}

	inline := funcHandle(t, reg, from, false, []ast.ParamWithOut{intParam}, "int")
	got, ok := reg.FuncClassKey(inline)
	want := `runtime:func:{"Async":false,"Params":["int"],"Result":"int"}`
	if !ok || got != want {
		t.Fatalf("inline func class = %q/%v, want %q", got, ok, want)
	}
	// Parameter names are not identity.
	renamed := funcHandle(t, reg, from, false, []ast.ParamWithOut{{Name: "other", Type: namedType("int")}}, "int")
	got2, _ := reg.FuncClassKey(renamed)
	if got2 != want {
		t.Errorf("renamed param changed func class: %q vs %q", got2, want)
	}
	// Async is identity.
	asyncH := funcHandle(t, reg, from, true, []ast.ParamWithOut{intParam}, "int")
	got3, _ := reg.FuncClassKey(asyncH)
	if got3 == want {
		t.Errorf("async func must differ from sync func class")
	}
	// Named funcpoint keys by declaration site.
	scoreFunc := resolveOK(t, reg, from, namedType("ScoreFunc"))
	got4, ok := reg.FuncClassKey(scoreFunc)
	want4 := "runtime:func-declaration:project/Types.fcc:ScoreFunc"
	if !ok || got4 != want4 {
		t.Errorf("named funcpoint class = %q/%v, want %q", got4, ok, want4)
	}
}

func TestDerivedTypeIDInterning(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	intH := sema.ScalarType(dialect.BuiltinInt)
	strH := sema.ScalarType(dialect.BuiltinString)

	// Scalars resolve to their dialect pin without interning.
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	if id, ok := reg.DerivedTypeID(intH); !ok || id != 3 {
		t.Fatalf("int ID = %d/%v, want pin 3", id, ok)
	}
	if len(al.DerivedTypes()) != 0 {
		t.Fatalf("scalar must not intern a derived entry")
	}

	// Named parts need symbol allocation first (no bare-name rescue).
	rankList := listTypeOf(byName("Mood"))
	if id, ok := reg.DerivedTypeID(rankList); ok || id != 0 {
		t.Fatalf("unallocated named part must fail closed, got %d/%v", id, ok)
	}
	reg.AllocateNamedSymbols(al)

	// List<int> interns once, parts = [pin int], stable on re-intern.
	listInt := listTypeOf(intH)
	id1, ok := reg.DerivedTypeID(listInt)
	if !ok || id1 == 0 {
		t.Fatalf("List<int> intern = %d/%v", id1, ok)
	}
	id2, _ := reg.DerivedTypeID(listInt)
	if id1 != id2 {
		t.Errorf("re-intern changed ID: %d vs %d", id1, id2)
	}
	found := false
	for _, dt := range al.DerivedTypes() {
		if dt.Key == `List["int"]` && dt.Kind == "List" &&
			len(dt.Parts) == 1 && dt.Parts[0] == 3 && dt.ID == id1 {
			found = true
		}
	}
	if !found {
		t.Errorf("derived table missing List<int> entry: %+v", al.DerivedTypes())
	}

	// Map parts resolve named IDs from the allocator.
	enumID, _ := al.TypeID(byName("Mood").Payload.(*sema.NamedTypePayload).Target.String())
	mapID, ok := reg.DerivedTypeID(sema.MapType(strH, byName("Mood")))
	if !ok || mapID == 0 {
		t.Fatalf("Map<string,Mood> intern = %d/%v", mapID, ok)
	}
	for _, dt := range al.DerivedTypes() {
		if dt.ID == mapID && (len(dt.Parts) != 2 || dt.Parts[0] != 5 || dt.Parts[1] != enumID) {
			t.Errorf("map parts = %v, want [5 %d]", dt.Parts, enumID)
		}
	}

	// Nested derived parts reference the inner derived ID.
	innerID, _ := reg.DerivedTypeID(listInt)
	outerID, ok := reg.DerivedTypeID(listTypeOf(listInt))
	if !ok || outerID == 0 {
		t.Fatalf("nested list intern = %d/%v", outerID, ok)
	}
	for _, dt := range al.DerivedTypes() {
		if dt.ID == outerID && (len(dt.Parts) != 1 || dt.Parts[0] != innerID) {
			t.Errorf("nested parts = %v, want [%d]", dt.Parts, innerID)
		}
	}

	// Tuple handles resolve to their named ID, never a derived entry.
	pairID := byName("Pair").Payload.(*sema.NamedTypePayload).Target
	wantPair, _ := al.TypeID(pairID.String())
	if id, ok := reg.DerivedTypeID(byName("Pair")); !ok || id != wantPair {
		t.Errorf("tuple ID = %d/%v, want named %d", id, ok, wantPair)
	}
}

func TestDerivedTypeIDFailClosed(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)

	// Builtin named parts have no allocator ID yet (wire-ID join
	// deferred): fail closed instead of bare-name rescue.
	if id, ok := reg.DerivedTypeID(listTypeOf(byName("BuiltinEnum"))); ok || id != 0 {
		t.Errorf("builtin named part must fail closed for now, got %d/%v", id, ok)
	}
	// Entity generics (graph-refs increment): a graph argument
	// interns runtime:entity:… (covered in graphrefs_test.go);
	// any other argument falls back to its own ID (V1 rule).
	ent := sema.GenericType(dialect.FamilyEntity, []sema.TypeHandle{byName("View")})
	viewID := byName("View").Payload.(*sema.NamedTypePayload).Target
	wantView, _ := al.TypeID(viewID.String())
	if id, ok := reg.DerivedTypeID(ent); !ok || id != wantView {
		t.Errorf("entity<View> = %d/%v, want inner View ID %d", id, ok, wantView)
	}
	if _, ok := reg.DerivedKey(ent); ok {
		t.Errorf("entity generic must have no derived key")
	}
	// After freeze, new shapes fail closed and record the miss.
	al.FreezeTypes()
	key := `List["string"]`
	if id, ok := reg.DerivedTypeID(listTypeOf(sema.ScalarType(dialect.BuiltinString))); ok || id != 0 {
		t.Errorf("post-freeze intern = %d/%v, want fail", id, ok)
	}
	if !slices.Contains(al.MissingTypes(), key) {
		t.Errorf("MissingTypes must record %q, got %v", key, al.MissingTypes())
	}
	// Already-interned shapes still resolve after freeze.
	reg2, from2 := derivedFixture(t)
	al2 := alloc.New(dialect.IDFloor, nil)
	reg2.AttachAllocator(al2)
	reg2.AllocateNamedSymbols(al2)
	idBefore, _ := reg2.DerivedTypeID(listTypeOf(sema.ScalarType(dialect.BuiltinInt)))
	al2.FreezeTypes()
	_ = from2
	if id, ok := reg2.DerivedTypeID(listTypeOf(sema.ScalarType(dialect.BuiltinInt))); !ok || id != idBefore {
		t.Errorf("frozen hit = %d/%v, want %d", id, ok, idBefore)
	}
}

// TestDerivedBareEntityNumeric pins #38 item 1 by stock probe:
// bare entity carries dialect pin 240 (carrier row), so
// DerivedTypeID resolves it without interning, and collections
// over it intern with part 240 under identity "entity".
func TestDerivedBareEntityNumeric(t *testing.T) {
	reg, from := derivedFixture(t)
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	bare := sema.GenericType(dialect.FamilyEntity, nil)
	row, _ := dialect.CarrierOf(dialect.BuiltinEntity)
	if id, ok := reg.DerivedTypeID(bare); !ok || id != dialect.ID(row.Pin) {
		t.Fatalf("bare entity ID = %d/%v, want dialect pin %d", id, ok, row.Pin)
	}
	if len(al.DerivedTypes()) != 0 {
		t.Fatalf("bare entity must not intern a derived entry")
	}
	listBare := sema.ListType(bare)
	if key, ok := reg.DerivedKey(listBare); !ok || key != `List["entity"]` {
		t.Fatalf("List<entity> key = %q/%v, want List[\"entity\"]", key, ok)
	}
	id, ok := reg.DerivedTypeID(listBare)
	if !ok || id == 0 {
		t.Fatalf("List<entity> intern = %d/%v", id, ok)
	}
	found := false
	for _, dt := range al.DerivedTypes() {
		if dt.ID == id && len(dt.Parts) == 1 && dt.Parts[0] == dialect.ID(row.Pin) {
			found = true
		}
	}
	if !found {
		t.Errorf("List<entity> parts must be [%d]: %+v", row.Pin, al.DerivedTypes())
	}
	// Map<entity,int> likewise; resolve through ResolveType too
	// (the pre-intern walk keys off checker handles).
	intH := sema.ScalarType(dialect.BuiltinInt)
	mapH := sema.MapType(bare, intH)
	if key, ok := reg.DerivedKey(mapH); !ok || key != `Map["entity","int"]` {
		t.Errorf("Map<entity,int> key = %q/%v", key, ok)
	}
	resolved := resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric,
		Name: "List", Family: ast.FamilyList, Args: []ast.DomainType{namedType("entity")}}})
	if !sema.SameType(resolved, listBare) {
		t.Errorf("resolved List<entity> = %+v, want %+v", resolved, listBare)
	}
}

// TestDerivedAllObjectCollapse pins the erased-family collapse
// (V1 typid.go AssemblyGenericFamily): List<object> and
// Map<object,object> resolve to the pinned family IDs and are
// never interned, even before the freeze.
func TestDerivedAllObjectCollapse(t *testing.T) {
	reg, _ := derivedFixture(t)
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	obj := sema.ScalarType(dialect.BuiltinObject)
	if id, ok := reg.DerivedTypeID(sema.ListType(obj)); !ok || id != dialect.ID(dialect.AssemblyFamilyList) {
		t.Errorf("List<object> = %d/%v, want family %d", id, ok, dialect.AssemblyFamilyList)
	}
	if id, ok := reg.DerivedTypeID(sema.MapType(obj, obj)); !ok || id != dialect.ID(dialect.AssemblyFamilyMap) {
		t.Errorf("Map<object,object> = %d/%v, want family %d", id, ok, dialect.AssemblyFamilyMap)
	}
	for _, dt := range al.DerivedTypes() {
		if dt.Kind == "List" || dt.Kind == "Map" {
			t.Errorf("all-object shape must not intern, found %q", dt.Key)
		}
	}
	// Mixed shapes still intern.
	if id, ok := reg.DerivedTypeID(sema.ListType(sema.ScalarType(dialect.BuiltinInt))); !ok || id == 0 || id == dialect.ID(dialect.AssemblyFamilyList) {
		t.Errorf("List<int> = %d/%v, want interned derived ID", id, ok)
	}
	if id, ok := reg.DerivedTypeID(sema.MapType(obj, sema.ScalarType(dialect.BuiltinInt))); !ok || id == 0 || id == dialect.ID(dialect.AssemblyFamilyMap) {
		t.Errorf("Map<object,int> = %d/%v, want interned derived ID", id, ok)
	}
}

// TestDerivedTypeIDMirrorJoin pins the builtin wire-ID join:
// builtin named parts resolve through the mirror tables
// (AttachMirror) instead of failing closed, including inside
// derived generic shapes (List<BuiltinEnum>, entity views over
// stock components in real projects).
func TestDerivedTypeIDMirrorJoin(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)

	base := byName("BuiltinBase")
	if _, ok := reg.DerivedTypeID(base); ok {
		t.Fatalf("builtin define must not resolve before mirror join")
	}
	reg.AttachMirror(&toolchain.Mirror{
		TypesByName: map[string]dialect.ID{"BuiltinBase": 777},
		EnumsByName: map[string]dialect.ID{"BuiltinEnum": 888},
		ComponentsByFile: map[string]map[string]toolchain.MirrorComponent{
			"Lib.fcc": {"Entity": {Name: "Entity", ID: 999}},
		},
	})
	if id, ok := reg.DerivedTypeID(base); !ok || id != 777 {
		t.Errorf("BuiltinBase after join = %d/%v, want 777", id, ok)
	}
	if id, ok := reg.DerivedTypeID(sema.ListType(byName("BuiltinEnum"))); !ok || id == 0 {
		t.Errorf("List<BuiltinEnum> after join = %d/%v, want interned ID over mirror enum 888", id, ok)
	}
	// Nil mirror is a no-op (fresh registry stays unresolved).
	reg2, from2 := derivedFixture(t)
	reg2.AttachMirror(nil)
	if _, ok := reg2.DerivedTypeID(resolveOK(t, reg2, from2, namedType("BuiltinBase"))); ok {
		t.Errorf("nil mirror must not join anything")
	}
}
