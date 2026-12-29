package sema_test

import (
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
)

// sema-collections red tests. Semantics: V1 bind/collection_ir.go
// (audit 15.4) over handles: decompose, index read/write
// assignability, constructor fits, literal element checks,
// indexed compound updates (int64 allowed) + temp capture rule.

func TestCollectionDecompose(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	intH := sc(dialect.BuiltinInt)

	fam, key, elem, ok := reg.Decompose(listTypeOf(intH))
	if !ok || fam != sema.FamilyList || !sema.SameType(key, intH) || !sema.SameType(elem, intH) {
		t.Fatalf("List decompose = %v %v %v %v", fam, key, elem, ok)
	}
	fam, key, elem, ok = reg.Decompose(sema.MapType(sc(dialect.BuiltinString), byName("Mood")))
	if !ok || fam != sema.FamilyMap || !sema.SameType(key, sc(dialect.BuiltinString)) || !sema.SameType(elem, byName("Mood")) {
		t.Fatalf("Map decompose = %v %v %v %v", fam, key, elem, ok)
	}
	if _, _, _, ok := reg.Decompose(byName("Pair")); ok {
		t.Errorf("tuple must not decompose as collection")
	}
	if _, _, _, ok := reg.Decompose(sema.TypeHandle{}); ok {
		t.Errorf("invalid must not decompose")
	}
	if fam.String() != "map" || sema.FamilyKind(99).String() != "unknown" {
		t.Errorf("family spellings drifted: %q %q", fam.String(), sema.FamilyKind(99).String())
	}
	// ABI spec table (names only; wire IDs join later).
	spec, ok := sema.CollectionABISpec(sema.FamilyList)
	if !ok || spec.Library != "List.fcc" || spec.Read != "ListGetElement" || spec.Write != "ListSetElement" {
		t.Errorf("List spec = %+v/%v", spec, ok)
	}
	spec, ok = sema.CollectionABISpec(sema.FamilyMap)
	if !ok || spec.Library != "Map.fcc" || spec.Read != "MapGetValue" || spec.Write != "SetElement" {
		t.Errorf("Map spec = %+v/%v", spec, ok)
	}
}

func TestIndexReadWrite(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	i, s, f := sc(dialect.BuiltinInt), sc(dialect.BuiltinString), sc(dialect.BuiltinFloat)
	obj := sc(dialect.BuiltinObject)

	elem, ok := reg.IndexReadType(listTypeOf(i), rv(i))
	if !ok || !sema.SameType(elem, i) {
		t.Errorf("List<int>[int] = %+v/%v, want int", elem, ok)
	}
	if _, ok := reg.IndexReadType(listTypeOf(i), rv(s)); ok {
		t.Errorf("List<int>[string] must reject")
	}
	elem, ok = reg.IndexReadType(sema.MapType(s, byName("Mood")), rv(s))
	if !ok || !sema.SameType(elem, byName("Mood")) {
		t.Errorf("Map<string,Mood>[string] = %+v/%v", elem, ok)
	}
	// Int-backed enum key fits the int list index via Assignable.
	if _, ok := reg.IndexReadType(listTypeOf(i), rv(byName("PlainRank"))); !ok {
		t.Errorf("List<int>[PlainRank] must accept via enum carrier")
	}
	if _, ok := reg.IndexReadType(byName("Pair"), rv(i)); ok {
		t.Errorf("tuple index is not a collection read")
	}

	if !reg.IndexWriteOK(listTypeOf(i), rv(i), rv(i)) {
		t.Errorf("List<int>[int]=int must accept")
	}
	if reg.IndexWriteOK(listTypeOf(i), rv(i), rv(f)) {
		t.Errorf("List<int>[int]=float must reject")
	}
	if !reg.IndexWriteOK(listTypeOf(obj), rv(i), rv(s)) {
		t.Errorf("List<object>[int]=string must accept (object rule)")
	}
	if reg.IndexWriteOK(sema.MapType(i, i), rv(s), rv(i)) {
		t.Errorf("Map<int,int>[string] key must reject")
	}
	// V1 string-rule quirk: a string key type accepts any typed
	// key operand (assignmentCompatibleAt string branch).
	if !reg.IndexWriteOK(sema.MapType(s, i), rv(i), rv(i)) {
		t.Errorf("Map<string,int>[int] key accepted by V1 string rule, want accept")
	}
}

func TestConstructorFits(t *testing.T) {
	reg := typeFixtureRegistry(t)
	i := sc(dialect.BuiltinInt)
	newList := sema.SymbolID{Origin: sema.OriginBuiltin, Module: "List.fcc", Kind: sema.KindFunc, Name: "New"}
	if !reg.ConstructorFits(listTypeOf(i), newList) {
		t.Errorf("List.New must fit List<int>")
	}
	if reg.ConstructorFits(sema.MapType(i, i), newList) {
		t.Errorf("List.New must not fit Map")
	}
	notNew := newList
	notNew.Name = "Clone"
	if reg.ConstructorFits(listTypeOf(i), notNew) {
		t.Errorf("List.Clone must not fit constructor rule")
	}
	src := newList
	src.Origin = sema.OriginProject
	if reg.ConstructorFits(listTypeOf(i), src) {
		t.Errorf("source candidate must not fit")
	}
	// CompatibleValue: a fresh List.New() call (List<object>
	// result) fits any List<T> target; a plain List<object>
	// runtime value does not (V1 collectionConstructorFits).
	o := sc(dialect.BuiltinObject)
	fresh := sema.CastValue{Type: sema.ListType(o),
		Form: sema.ValueForm{Kind: sema.FormRuntime, CtorTarget: newList, HasCtor: true}}
	if !reg.CompatibleValue(listTypeOf(i), fresh, sema.AssignCompat(false)) {
		t.Errorf("fresh List.New call must fit List<int> target")
	}
	if reg.CompatibleValue(listTypeOf(i), rv(sema.ListType(o)), sema.AssignCompat(false)) {
		t.Errorf("plain List<object> value must not fit List<int> target")
	}
}

func TestCollectionLiterals(t *testing.T) {
	reg := typeFixtureRegistry(t)
	i, s, o := sc(dialect.BuiltinInt), sc(dialect.BuiltinString), sc(dialect.BuiltinObject)

	got, ok := reg.ListLiteralResult(listTypeOf(i), []sema.CastValue{rv(i), rv(i)})
	if !ok || !sema.SameType(got, listTypeOf(i)) {
		t.Errorf("List<int> literal = %+v/%v", got, ok)
	}
	if _, ok := reg.ListLiteralResult(listTypeOf(i), []sema.CastValue{rv(s)}); ok {
		t.Errorf("string item in List<int> must reject")
	}
	// Nil items fit nullable element types (stock shape:
	// List<entity<Entity>> = {nil, nil}).
	bareEnt := sema.GenericType(dialect.FamilyEntity, nil)
	got, ok = reg.ListLiteralResult(sema.ListType(bareEnt),
		[]sema.CastValue{sema.NilCastValue(), sema.NilCastValue()})
	if !ok {
		t.Errorf("nil items in List<entity> must accept, got %+v", got)
	}
	if _, ok := reg.ListLiteralResult(listTypeOf(i), []sema.CastValue{sema.NilCastValue()}); ok {
		t.Errorf("nil item in List<int> must reject")
	}
	// Expected object with no explicit type becomes List<object>.
	got, ok = reg.ListLiteralResult(o, []sema.CastValue{rv(i), rv(s)})
	if !ok || !sema.SameType(got, listTypeOf(o)) {
		t.Errorf("object-expected literal = %+v/%v, want List<object>", got, ok)
	}
	// Empty braces in Map context use the Map type (V1 quirk).
	got, ok = reg.ListLiteralResult(sema.MapType(s, i), nil)
	if !ok || !sema.SameType(got, sema.MapType(s, i)) {
		t.Errorf("empty braces in Map context = %+v/%v", got, ok)
	}
	if _, ok := reg.ListLiteralResult(sema.TypeHandle{}, nil); ok {
		t.Errorf("empty braces without expected type must reject")
	}

	got, ok = reg.MapLiteralResult(sema.MapType(s, i), [][2]sema.CastValue{{rv(s), rv(i)}})
	if !ok || !sema.SameType(got, sema.MapType(s, i)) {
		t.Errorf("Map literal = %+v/%v", got, ok)
	}
	if _, ok := reg.MapLiteralResult(sema.MapType(i, i), [][2]sema.CastValue{{rv(s), rv(i)}}); ok {
		t.Errorf("string key in Map<int,int> must reject")
	}
	if _, ok := reg.MapLiteralResult(sema.MapType(s, i), [][2]sema.CastValue{{rv(s), rv(s)}}); ok {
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
	if !reg.IndexedCompoundOK(listTypeOf(i64), rv(i), rv(i), ast.OpAdd) {
		t.Errorf("List<int64> += int must accept in compound mode")
	}
	if !reg.IndexedCompoundOK(listTypeOf(i64), rv(i), rv(i), ast.OpMod) {
		// % is arithmetic: compound allows it for int64/int.
		t.Errorf("compound %% must accept int64/int")
	}
	if reg.IndexedCompoundOK(listTypeOf(i), rv(i), rv(s), ast.OpAdd) {
		t.Errorf("List<int> += string must reject (concat result not assignable)")
	}
	if reg.IndexedCompoundOK(listTypeOf(i), rv(s), rv(i), ast.OpAdd) {
		t.Errorf("bad key type must reject compound update")
	}
	if reg.IndexedCompoundOK(listTypeOf(i), rv(i), rv(s), ast.OpSub) {
		t.Errorf("string operand must reject compound sub")
	}

	// Temp capture: runtime base/key operands capture once;
	// literals, enum items, and nil do not (V1 capture()).
	if !sema.NeedsTempCapture(rv(i)) {
		t.Errorf("runtime operand must capture")
	}
	if sema.NeedsTempCapture(sema.LiteralValue(i, ast.ParseLiteralValue(dialect.LitInt, "3", false))) {
		t.Errorf("literal must not capture")
	}
	if sema.NeedsTempCapture(sema.NilCastValue()) {
		t.Errorf("nil must not capture")
	}
	if sema.NeedsTempCapture(sema.EnumItemValue(i, 0, false, false)) {
		t.Errorf("enum item must not capture")
	}
}

// TestCheckerStockLibraryConstructorAlias pins the stock
// List.fcc/Map.fcc New() constructor rule under arbitrary
// import alias spellings (V1 collectionConstructorFits is
// identity-based on the resolved library file, never on the
// alias text): ListLib.New fits List<int>, MapLib.New fits
// Map<string,int>. A project-tier lookalike List.fcc New must
// not fit, and bare List.New without any import must not bind
// (V1 qualifiedImport is alias-only).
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
	reg := sema.Build([]*ast.File{graph}, []*ast.File{bl, bm}, nil, nil)
	res := sema.CheckProgram(reg, []*ast.File{graph}, sema.PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("alias-spelled stock New() must fit typed targets; diags=%v", res.Diags.Items())
	}

	// Bare List.New with no import of List.fcc: V1 qualified
	// import is alias-only, so the call must not bind.
	bare := parse("Assets/B.fcg", `
static graph B {
  func Make() List<int> {
    var a List<int> = List.New(0, 1)
    return a
  }
}
`, 4)
	regBare := sema.Build([]*ast.File{bare}, []*ast.File{bl}, nil, nil)
	resBare := sema.CheckProgram(regBare, []*ast.File{bare}, sema.PlatformGate{})
	foundBind := false
	for _, d := range resBare.Diags.Items() {
		if strings.Contains(d.Message, "does not bind") {
			foundBind = true
		}
	}
	if !foundBind {
		t.Fatalf("bare List.New without import must not bind (V1 parity); diags=%v", resBare.Diags.Items())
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
	regImp := sema.Build([]*ast.File{imp, impostorLib}, nil, nil, nil)
	resImp := sema.CheckProgram(regImp, []*ast.File{imp}, sema.PlatformGate{})
	if !resImp.Diags.HasErrors() {
		t.Fatalf("project-tier List.New impostor must not fit List<int> (constructor rule is stock-tier only)")
	}
}

// TestCheckerIndexedCompoundAtCheckerSite pins the checker
// wiring: IndexedCompoundOK takes the base collection type,
// not the index-read element type.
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
	reg := sema.Build([]*ast.File{f}, nil, nil, nil)
	res := sema.CheckProgram(reg, []*ast.File{f}, sema.PlatformGate{})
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
		t.Errorf("object must accept any valid type (V1 canAssign)")
	}
	if !fitsType(reg, n, i, false) || !fitsType(reg, n, f, false) || !fitsType(reg, n, n, false) {
		t.Errorf("Number must accept int/float/Number (V1 canAssign)")
	}
	if fitsType(reg, n, sc(dialect.BuiltinString), false) {
		t.Errorf("Number must reject string")
	}
	if fitsType(reg, i, sema.TypeHandle{}, false) {
		t.Errorf("invalid actual must reject")
	}
}
