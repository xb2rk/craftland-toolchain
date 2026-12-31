package sema

import (
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// sema-collections tests. Semantics: bind/collection_ir.go
// over handles: decompose, index read/write
// assignability, constructor fits, literal element checks,
// indexed compound updates (int64 allowed) + temp capture rule.

func TestCollectionDecompose(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	intH := sc(dialect.BuiltinInt)

	fam, key, elem, ok := reg.Decompose(listTypeOf(intH))
	if !ok || fam != FamilyList || !SameType(key, intH) || !SameType(elem, intH) {
		t.Fatalf("List decompose = %v %v %v %v", fam, key, elem, ok)
	}
	fam, key, elem, ok = reg.Decompose(MapType(sc(dialect.BuiltinString), byName("Mood")))
	if !ok || fam != FamilyMap || !SameType(key, sc(dialect.BuiltinString)) || !SameType(elem, byName("Mood")) {
		t.Fatalf("Map decompose = %v %v %v %v", fam, key, elem, ok)
	}
	if _, _, _, ok := reg.Decompose(byName("Pair")); ok {
		t.Errorf("tuple must not decompose as collection")
	}
	if _, _, _, ok := reg.Decompose(TypeHandle{}); ok {
		t.Errorf("invalid must not decompose")
	}
	if fam.String() != "map" || FamilyKind(99).String() != "unknown" {
		t.Errorf("family spellings drifted: %q %q", fam.String(), FamilyKind(99).String())
	}
	// ABI spec table (names only; wire IDs join later).
	spec, ok := CollectionABISpec(FamilyList)
	if !ok || spec.Library != "List.fcc" || spec.Read != "ListGetElement" || spec.Write != "ListSetElement" {
		t.Errorf("List spec = %+v/%v", spec, ok)
	}
	spec, ok = CollectionABISpec(FamilyMap)
	if !ok || spec.Library != "Map.fcc" || spec.Read != "MapGetValue" || spec.Write != "SetElement" {
		t.Errorf("Map spec = %+v/%v", spec, ok)
	}
}

func TestIndexReadWrite(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	i, s, f := sc(dialect.BuiltinInt), sc(dialect.BuiltinString), sc(dialect.BuiltinFloat)
	obj := sc(dialect.BuiltinObject)

	read := func(base TypeHandle, key CastValue) IndexVerdict {
		return reg.IndexVerdictOf(base, key)
	}
	v := read(listTypeOf(i), rv(i))
	if v.Fail != IndexOK || !SameType(v.Elem, i) {
		t.Errorf("List<int>[int] = %+v, want int elem OK", v)
	}
	if got := read(listTypeOf(i), rv(s)); got.Fail != IndexKeyNotFit {
		t.Errorf("List<int>[string] = %+v, want key-not-fit", got)
	}
	v = read(MapType(s, byName("Mood")), rv(s))
	if v.Fail != IndexOK || !SameType(v.Elem, byName("Mood")) {
		t.Errorf("Map<string,Mood>[string] = %+v", v)
	}
	// Int-backed enum key fits the int list index via Assignable.
	if got := read(listTypeOf(i), rv(byName("PlainRank"))); got.Fail != IndexOK {
		t.Errorf("List<int>[PlainRank] = %+v, want accept via enum carrier", got)
	}
	if got := read(byName("Pair"), rv(i)); got.Fail != IndexNotCollection {
		t.Errorf("tuple index = %+v, want not-a-collection", got)
	}

	if !reg.indexWriteOK(listTypeOf(i), rv(i), rv(i)) {
		t.Errorf("List<int>[int]=int must accept")
	}
	if reg.indexWriteOK(listTypeOf(i), rv(i), rv(f)) {
		t.Errorf("List<int>[int]=float must reject")
	}
	if !reg.indexWriteOK(listTypeOf(obj), rv(i), rv(s)) {
		t.Errorf("List<object>[int]=string must accept (object rule)")
	}
	if reg.indexWriteOK(MapType(i, i), rv(s), rv(i)) {
		t.Errorf("Map<int,int>[string] key must reject")
	}
	// string-rule quirk: a string key type accepts any typed
	// key operand (assignmentCompatibleAt string branch).
	if !reg.indexWriteOK(MapType(s, i), rv(i), rv(i)) {
		t.Errorf("Map<string,int>[int] key accepted by string rule, want accept")
	}
	// Nil keys bind per key assignability (stock probe
	// 2026-12-30): string keys accept nil, int keys reject.
	if got := reg.IndexVerdictOf(MapType(s, i), NilCastValue()); got.Fail != IndexOK {
		t.Errorf("Map<string,int>[nil] read = %+v, want accept", got)
	}
	if got := reg.IndexVerdictOf(MapType(i, s), NilCastValue()); got.Fail != IndexKeyNotFit {
		t.Errorf("Map<int,string>[nil] read = %+v, want key-not-fit", got)
	}
	if !reg.indexWriteOK(MapType(s, i), NilCastValue(), rv(i)) {
		t.Errorf("Map<string,int>[nil]=int must accept")
	}
	if reg.indexWriteOK(MapType(i, i), NilCastValue(), rv(i)) {
		t.Errorf("Map<int,int>[nil] write must reject")
	}
}

func TestConstructorFits(t *testing.T) {
	reg := typeFixtureRegistry(t)
	i := sc(dialect.BuiltinInt)
	newList := SymbolID{Origin: OriginBuiltin, Module: "List.fcc", Kind: KindFunc, Name: "New"}
	if !reg.ConstructorFits(listTypeOf(i), newList) {
		t.Errorf("List.New must fit List<int>")
	}
	if reg.ConstructorFits(MapType(i, i), newList) {
		t.Errorf("List.New must not fit Map")
	}
	notNew := newList
	notNew.Name = "Clone"
	if reg.ConstructorFits(listTypeOf(i), notNew) {
		t.Errorf("List.Clone must not fit constructor rule")
	}
	src := newList
	src.Origin = OriginProject
	if reg.ConstructorFits(listTypeOf(i), src) {
		t.Errorf("source candidate must not fit")
	}
	// CompatibleValue: a fresh List.New call (List<object>
	// result) fits any List<T> target; a plain List<object>
	// runtime value does not.
	o := sc(dialect.BuiltinObject)
	fresh := CastValue{Type: ListType(o),
		Form: ValueForm{Kind: FormRuntime, CtorTarget: newList, HasCtor: true}}
	if !reg.CompatibleValue(listTypeOf(i), fresh, AssignCompat(false)) {
		t.Errorf("fresh List.New call must fit List<int> target")
	}
	if reg.CompatibleValue(listTypeOf(i), rv(ListType(o)), AssignCompat(false)) {
		t.Errorf("plain List<object> value must not fit List<int> target")
	}
}

func TestCollectionLiterals(t *testing.T) {
	reg := typeFixtureRegistry(t)
	i, s, o := sc(dialect.BuiltinInt), sc(dialect.BuiltinString), sc(dialect.BuiltinObject)

	got, ok := reg.ListLiteralResult(listTypeOf(i), []CastValue{rv(i), rv(i)})
	if !ok || !SameType(got, listTypeOf(i)) {
		t.Errorf("List<int> literal = %+v/%v", got, ok)
	}
	if _, ok := reg.ListLiteralResult(listTypeOf(i), []CastValue{rv(s)}); ok {
		t.Errorf("string item in List<int> must reject")
	}
	// Nil items fit nullable element types (stock shape:
	// List<entity<Entity>> = {nil, nil}).
	bareEnt := GenericType(dialect.FamilyEntity, nil)
	got, ok = reg.ListLiteralResult(ListType(bareEnt),
		[]CastValue{NilCastValue(), NilCastValue()})
	if !ok {
		t.Errorf("nil items in List<entity> must accept, got %+v", got)
	}
	if _, ok := reg.ListLiteralResult(listTypeOf(i), []CastValue{NilCastValue()}); ok {
		t.Errorf("nil item in List<int> must reject")
	}
	// Expected object with no explicit type becomes List<object>.
	got, ok = reg.ListLiteralResult(o, []CastValue{rv(i), rv(s)})
	if !ok || !SameType(got, listTypeOf(o)) {
		t.Errorf("object-expected literal = %+v/%v, want List<object>", got, ok)
	}
	// Empty braces in Map context use the Map type.
	got, ok = reg.ListLiteralResult(MapType(s, i), nil)
	if !ok || !SameType(got, MapType(s, i)) {
		t.Errorf("empty braces in Map context = %+v/%v", got, ok)
	}
	if _, ok := reg.ListLiteralResult(TypeHandle{}, nil); ok {
		t.Errorf("empty braces without expected type must reject")
	}

	got, ok = reg.MapLiteralResult(MapType(s, i), [][2]CastValue{{rv(s), rv(i)}})
	if !ok || !SameType(got, MapType(s, i)) {
		t.Errorf("Map literal = %+v/%v", got, ok)
	}
	if _, ok := reg.MapLiteralResult(MapType(i, i), [][2]CastValue{{rv(s), rv(i)}}); ok {
		t.Errorf("string key in Map<int,int> must reject")
	}
	if _, ok := reg.MapLiteralResult(MapType(s, i), [][2]CastValue{{rv(s), rv(s)}}); ok {
		t.Errorf("string value in Map<string,int> must reject")
	}
	if _, ok := reg.MapLiteralResult(listTypeOf(i), nil); ok {
		t.Errorf("Map literal against List type must reject")
	}
}

func TestIndexedCompoundAndCapture(t *testing.T) {
	reg := typeFixtureRegistry(t)
	i, i64, s := sc(dialect.BuiltinInt), sc(dialect.BuiltinInt64), sc(dialect.BuiltinString)

	// Compound mode allows int64 arithmetic on indexed updates.
	indexedOK := func(base TypeHandle, key, value CastValue, op ast.BinaryOp) bool {
		_, _, elem, ok := reg.Decompose(base)
		if !ok {
			return false
		}
		v := reg.TypeCompound(CompoundInput{Op: op, Site: SiteIndexed, Target: RuntimeValue(elem), TargetType: elem, Value: value, Base: base, Key: key})
		return v.OK
	}
	if !indexedOK(listTypeOf(i64), rv(i), rv(i), ast.OpAdd) {
		t.Errorf("List<int64> += int must accept in compound mode")
	}
	if !indexedOK(listTypeOf(i64), rv(i), rv(i), ast.OpMod) {
		// % is arithmetic: compound allows it for int64/int.
		t.Errorf("compound %% must accept int64/int")
	}
	if indexedOK(listTypeOf(i), rv(i), rv(s), ast.OpAdd) {
		t.Errorf("List<int> += string must reject (concat result not assignable)")
	}
	if indexedOK(listTypeOf(i), rv(s), rv(i), ast.OpAdd) {
		t.Errorf("bad key type must reject compound update")
	}
	if indexedOK(listTypeOf(i), rv(i), rv(s), ast.OpSub) {
		t.Errorf("string operand must reject compound sub")
	}
	// Nil value in a string-element compound concat (stock
	// probe 2026-12-30: List<string>[0] += nil compiles).
	if !indexedOK(listTypeOf(s), rv(i), NilCastValue(), ast.OpAdd) {
		t.Errorf("List<string> += nil must accept (stock concat)")
	}
	if indexedOK(listTypeOf(i), rv(i), NilCastValue(), ast.OpAdd) {
		t.Errorf("List<int> += nil must reject")
	}

	// Temp capture: runtime base/key operands capture once;
	// literals, enum items, and nil do not (capture).
	if !needsTempCapture(rv(i)) {
		t.Errorf("runtime operand must capture")
	}
	if needsTempCapture(LiteralValue(i, ast.ParseLiteralValue(dialect.LitInt, "3", false))) {
		t.Errorf("literal must not capture")
	}
	if needsTempCapture(NilCastValue()) {
		t.Errorf("nil must not capture")
	}
	if needsTempCapture(EnumItemValue(i, 0, false, false, false)) {
		t.Errorf("enum item must not capture")
	}
}

// TestCheckerStockLibraryConstructorAlias pins the stock
// List.fcc/Map.fcc New constructor rule under arbitrary
// import alias spellings (collectionConstructorFits is
// identity-based on the resolved library file, never on the
// alias text): ListLib.New fits List<int>, MapLib.New fits
// Map<string,int>. A project-tier lookalike List.fcc New must
// not fit, and bare List.New without any import must not bind.
func TestCheckerStockLibraryConstructorAlias(t *testing.T) {
	builtinList := `
func New(length int, capacity int) List<object>
`
	builtinMap := `
func New() Map<object, object>
`
	parse := func(path, src string, id int) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s: %v", path, bag.Items())
		}
		return f
	}
	bl := parse("List.fcc", builtinList, 1)
	bm := parse("Map.fcc", builtinMap, 2)

	graph := parse("Assets/G.fcg", `
import "List.fcc" as ListLib
import "Map.fcc" as MapLib

static graph G {
  func MakeList() List<int> {
    var a List<int> = ListLib.New(0, 1)
    return a
  }
  func MakeMap() Map<string, int> {
    var m Map<string, int> = MapLib.New()
    return m
  }
}
`, 3)
	reg := Build([]*ast.File{graph}, []*ast.File{bl, bm}, nil, nil)
	res := CheckProgram(reg, []*ast.File{graph}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("alias-spelled stock New() must fit typed targets; diags=%v", res.Diags.Items())
	}

	// Bare List.New with no import of List.fcc: qualified
	// import is alias-only, so the head name is undefined
	// (stock reports exactly the undefined 'List', once).
	bare := parse("Assets/B.fcg", `
static graph B {
  func Make() List<int> {
    var a List<int> = List.New(0, 1)
    return a
  }
}
`, 4)
	regBare := Build([]*ast.File{bare}, []*ast.File{bl}, nil, nil)
	resBare := CheckProgram(regBare, []*ast.File{bare}, PlatformGate{})
	foundUnresolved := false
	for _, d := range resBare.Diags.Items() {
		if strings.Contains(d.Message, "unresolved name List") {
			foundUnresolved = true
		}
	}
	if !foundUnresolved {
		t.Fatalf("bare List.New without import must report unresolved List; diags=%v", resBare.Diags.Items())
	}

	// Project-tier impostor: a project List.fcc New must not
	// satisfy the constructor rule for List<int>.
	impostorLib := parse("List.fcc", builtinList, 5)
	imp := parse("Assets/I.fcg", `
import "List.fcc" as List

static graph I {
  func Make() List<int> {
    var a List<int> = List.New(0, 1)
    return a
  }
}
`, 6)
	// Impostor lib as project tier, no builtin List.fcc.
	regImp := Build([]*ast.File{imp, impostorLib}, nil, nil, nil)
	resImp := CheckProgram(regImp, []*ast.File{imp}, PlatformGate{})
	if !resImp.Diags.HasErrors() {
		t.Fatalf("project-tier List.New impostor must not fit List<int> (constructor rule is stock-tier only)")
	}
}

// TestCheckerIndexedCompoundAtCheckerSite pins the checker
// wiring: the indexed compound verdict types against the
// decomposed element type, not the index-read result.
func TestCheckerIndexedCompoundAtCheckerSite(t *testing.T) {
	src := `
static graph G {
  counts Map<string, int>
  func Inc(key string, n int) {
    counts[key] += n
  }
}
`
	bag := &contract.Bag{}
	f := parser.ParseFile(source.File{ID: 1, Path: "Assets/G.fcg", Bytes: []byte(src)}, bag)
	if f == nil {
		t.Fatalf("parse failed")
	}
	reg := Build([]*ast.File{f}, nil, nil, nil)
	res := CheckProgram(reg, []*ast.File{f}, PlatformGate{})
	for _, d := range res.Diags.Items() {
		if strings.Contains(d.Message, "indexed compound") {
			t.Fatalf("indexed compound rejected at checker site: %v (all: %v)", d.Message, res.Diags.Items())
		}
	}
}

func TestAssignableObjectAndNumberRules(t *testing.T) {
	reg := typeFixtureRegistry(t)
	i, f, n, o := sc(dialect.BuiltinInt), sc(dialect.BuiltinFloat),
		sc(dialect.BuiltinNumber), sc(dialect.BuiltinObject)
	if !fitsType(reg, o, i, false) {
		t.Errorf("object must accept any valid type")
	}
	if !fitsType(reg, n, i, false) || !fitsType(reg, n, f, false) || !fitsType(reg, n, n, false) {
		t.Errorf("Number must accept int/float/Number")
	}
	if fitsType(reg, n, sc(dialect.BuiltinString), false) {
		t.Errorf("Number must reject string")
	}
	if fitsType(reg, i, TypeHandle{}, false) {
		t.Errorf("invalid actual must reject")
	}
}

// TestBareCollectionLiteralNeedsType pins stock generic
// constraint rules (probe 2026-12-30): a bare-brace list/map
// literal with no declared/expected type rejects (field and
// local positions, empty included); typed fields and
// explicit List<int>{...} forms accept.
func TestBareCollectionLiteralNeedsType(t *testing.T) {
	parse := func(id int, path, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s: %v", path, bag.Items())
		}
		return f
	}
	cases := []struct {
		name       string
		src        string
		wantReject bool
	}{
		{"field-bare-list", `
static graph Lib {
  L = {1, 2}
}
`, true},
		{"field-bare-map", `
static graph Lib {
  M = {"a": 1}
}
`, true},
		{"field-bare-empty", `
static graph Lib {
  L = {}
}
`, true},
		{"field-typed", `
static graph Lib {
  L List<int> = {1, 2}
}
`, false},
		{"field-explicit", `
static graph Lib {
  L = List<int>{1, 2}
}
`, false},
		{"local-bare", `
graph Main {
  func F() int {
    var l = {1, 2}
    return l[0]
  }
}
`, true},
		{"local-typed", `
graph Main {
  func F() int {
    var l List<int> = {1, 2}
    return l[0]
  }
}
`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isLib := tc.name != "local-bare" && tc.name != "local-typed"
			path := "Assets/Main.fcg"
			files := []*ast.File{}
			if isLib {
				path = "Assets/Lib.fcg"
				files = append(files, parse(2, "Assets/Main.fcg", `
[platform_server]
graph Main {
}
`))
			}
			files = append(files, parse(1, path, tc.src))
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

// TestCheckerVarDeclInitializerSeesOuterShadowing pins
// bindLocal order (bind initializer first, declare the slot
// after): a typed local whose name shadows an OUTER
// collection reads the OUTER variable in its own initializer
// (pre-declaring made the base the scalar being declared and
// the index read invalid). Stock accepts a local shadowing
// a graph FIELD (probe 2026-12-30) and a param shadowed
// inside a nested for body (shadow warning), but rejects a
// body-top local redeclaring a parameter — see
// testdata/corpus_v1/sema-duplicate-identifiers.
func TestCheckerVarDeclInitializerSeesOuterShadowing(t *testing.T) {
	bag := &contract.Bag{}
	parse := func(id int, path, src string) *ast.File {
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse failed: %v", bag.Items())
		}
		return f
	}
	f := parse(1, "Assets/G.fcg", `
static graph G {
  Items List<int>
  func F() int {
    var item int = Items[0]
    var Items int = Items[item]
    return Items
  }
  func R(widgets List<string>, types List<int>) int {
    for key, w in widgets {
      var types int = types[key]
      if w == "" {
        return types
      }
    }
    return 0
  }
}
`)
	reg := Build([]*ast.File{f}, nil, nil, nil)
	res := CheckProgram(reg, []*ast.File{f}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("shadowed-name initializer must read the outer variable; diags=%v", res.Diags.Items())
	}
}
