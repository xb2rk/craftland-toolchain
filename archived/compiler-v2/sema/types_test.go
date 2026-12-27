package sema_test

import (
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/sema"
)

func matrixRegistry() *sema.Registry {
	types := map[string]sema.TypeInfo{}
	for _, n := range []string{"int", "float", "string", "bool", "int64", "Number", "BigFloat", "object"} {
		types[n] = sema.TypeInfo{Name: n, Storage: n, Kind: sema.DeclComponent}
	}
	types["EResWidget"] = sema.TypeInfo{Name: "EResWidget", Kind: sema.DeclEnum, Storage: "int"}
	define := func(name, parent string, notNull bool) sema.DeclRef {
		return sema.DeclRef{Kind: sema.DeclDefine, Name: name, Type: ast.TypeRef{Name: parent}, NotNull: notNull}
	}
	return &sema.Registry{
		Types: types,
		Decls: map[string][]sema.DeclRef{
			"AssetConfigID":    {define("AssetConfigID", "int", false)},
			"ItemID":           {define("ItemID", "AssetConfigID", false)},
			"LevelObjectID":    {define("LevelObjectID", "AssetConfigID", false)},
			"CustomUIWidgetID": {define("CustomUIWidgetID", "AssetConfigID", true)},
			"AssetID":          {define("AssetID", "string", false)},
			"AudioID":          {define("AudioID", "AssetID", false)},
		},
		EnumBases: map[string]string{"EResWidget": "int"},
	}
}

func ti(name string) sema.TypeInfo { return sema.TypeInfo{Name: name} }

func TestAssignableNominalAndStrict(t *testing.T) {
	ts := sema.NewTypeSystem(matrixRegistry(), nil)
	cases := []struct {
		dst, src string
		ctx      sema.AssignContext
		want     bool
	}{
		{"AssetConfigID", "ItemID", sema.AssignLocal, true},       // nominal upcast
		{"int", "ItemID", sema.AssignLocal, true},                 // transitive parent
		{"ItemID", "AssetConfigID", sema.AssignLocal, false},      // no downcast
		{"LevelObjectID", "ItemID", sema.AssignLocal, false},      // siblings
		{"int64", "int", sema.AssignLocal, true},                  // strict pair / widening
		{"float", "int", sema.AssignArgument, true},               // strict pair
		{"BigFloat", "int", sema.AssignLocal, true},               // strict pair scalar
		{"BigFloat", "int", sema.AssignElement, false},            // blocked in container
		{"int", "EResWidget", sema.AssignLocal, true},             // enum -> carrier
		{"ItemID", "EResWidget", sema.AssignLocal, false},         // enum -> nominal ID
		{"int64", "EResWidget", sema.AssignLocal, false},          // enum -> wider scalar
		{"int64", "EResWidget", sema.AssignElement, false},        // enum in container
		{"CustomUIWidgetID", "ItemID", sema.AssignElement, false}, // sibling notnull nominal
	}
	for _, c := range cases {
		if got := ts.Assignable(ti(c.dst), ti(c.src), c.ctx); got != c.want {
			t.Fatalf("Assignable(%s <- %s, ctx %d) = %v, want %v", c.dst, c.src, c.ctx, got, c.want)
		}
	}
	// Integer literal into int-carried enum.
	if !ts.Assignable(ti("EResWidget"), sema.TypeInfo{Name: "int", Storage: "int", LiteralInt: true}, sema.AssignLocal) {
		t.Fatal("int literal should assign to int enum")
	}
}

func TestAssignableNilNullability(t *testing.T) {
	ts := sema.NewTypeSystem(matrixRegistry(), nil)
	nilLit := sema.TypeInfo{}
	cases := []struct {
		dst  string
		want bool
	}{
		{"int", false},
		{"string", true},            // stock accepts nil assigned to string (Display = nil)
		{"CustomUIWidgetID", false}, // [notnull]
		{"ItemID", true},            // define without [notnull]
		{"AssetConfigID", true},
	}
	for _, c := range cases {
		if got := ts.Assignable(ti(c.dst), nilLit, sema.AssignLocal); got != c.want {
			t.Fatalf("nil -> %s = %v, want %v", c.dst, got, c.want)
		}
	}
	ix := matrixRegistry()
	ts2 := sema.NewTypeSystem(ix, nil)
	if !ts2.Assignable(listTI(ix, "int"), nilLit, sema.AssignLocal) {
		t.Fatal("nil -> List<int> must be assignable (nullable collection)")
	}
	entityRef := ix.ParseTypeRef(ast.TypeRef{Name: "entity", Args: []ast.TypeRef{{Name: "Player"}}}, nil)
	if !ts2.Assignable(entityRef.TypeInfoFromRef(), nilLit, sema.AssignLocal) {
		t.Fatal("nil -> entity<Player> must be assignable")
	}
}

func listTI(ix *sema.Registry, elem string) sema.TypeInfo {
	ref := ix.ParseTypeRef(ast.TypeRef{Name: "List", Args: []ast.TypeRef{{Name: elem}}}, nil)
	return ref.TypeInfoFromRef()
}

func TestAssignableCollectionsRecursive(t *testing.T) {
	ix := matrixRegistry()
	ts := sema.NewTypeSystem(ix, nil)
	if ts.Assignable(listTI(ix, "LevelObjectID"), listTI(ix, "ItemID"), sema.AssignLocal) {
		t.Fatal("List<ItemID> must not assign to List<LevelObjectID>")
	}
	if !ts.Assignable(listTI(ix, "ItemID"), listTI(ix, "ItemID"), sema.AssignLocal) {
		t.Fatal("identical collections must assign")
	}
	if !ts.Assignable(listTI(ix, "ItemID"), listTI(ix, "object"), sema.AssignLocal) {
		t.Fatal("erased List<object> must widen to List<ItemID>")
	}
	if ts.Assignable(listTI(ix, "int64"), listTI(ix, "EResWidget"), sema.AssignLocal) {
		t.Fatal("enum element must not widen to int64 element")
	}
}

// Structured refs only: a composite spelling without Args must not be
// silently split (B2 lock-in; production carries Args or TypeInfo.Ref).
func TestParseTypeRefRejectsCompositeSpelling(t *testing.T) {
	ix := matrixRegistry()
	ref := ix.ParseTypeRef(ast.TypeRef{Name: "List<int>"}, nil)
	if !ref.Unknown {
		t.Fatalf("ParseTypeRef(List<int> without Args) = %+v, want Unknown", ref)
	}
	ok := ix.ParseTypeRef(ast.TypeRef{Name: "List", Args: []ast.TypeRef{{Name: "int"}}}, nil)
	if ok.Unknown || ok.Family != "List" || len(ok.Args) != 1 {
		t.Fatalf("structured List<int> = %+v", ok)
	}
}

func TestAssignableFuncTypes(t *testing.T) {
	ts := sema.NewTypeSystem(matrixRegistry(), nil)
	mkFunc := func(param string) sema.TypeInfo {
		return sema.TypeInfo{Name: "func", Func: &sema.FuncSig{
			Params: []sema.FuncParam{{Name: "v", Type: sema.TypeRef{Name: param}}},
			Result: sema.TypeRef{Name: "int"},
		}}
	}
	if ts.Assignable(mkFunc("ItemID"), mkFunc("CustomUIWidgetID"), sema.AssignLocal) {
		t.Fatal("func(CustomUIWidgetID) must not assign to func(ItemID)")
	}
	if !ts.Assignable(mkFunc("ItemID"), mkFunc("ItemID"), sema.AssignLocal) {
		t.Fatal("identical func types must assign")
	}
}
