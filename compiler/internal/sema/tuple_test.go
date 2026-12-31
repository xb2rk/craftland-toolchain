package sema

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// sema-tuple-fields tests. Semantics: field by declaration slot (List ABI),
// literal
// overrides with duplicate/unknown rejection, recursive default
// binding guarded per tuple declaration.

func tupleInlineRegistry(t *testing.T, decls ...ast.Decl) (*Registry, Module) {
	t.Helper()
	f := &ast.File{Path: "project/Tup.fcc", HeaderDecls: decls}
	reg := Build([]*ast.File{f}, nil, nil, nil)
	return reg, reg.SourceModule("project/Tup.fcc")
}

func field(name, typ string, init ast.Expr) ast.FieldDecl {
	fd := ast.FieldDecl{Name: name, Type: &ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: typ}}}
	fd.Init = init
	return fd
}

func tupleDecl(name string, fields ...ast.FieldDecl) *ast.TupleDecl {
	return &ast.TupleDecl{
		Name:   ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: name}},
		Fields: fields,
	}
}

func TestTupleFieldType(t *testing.T) {
	reg, from := derivedFixture(t)
	pair := resolveOK(t, reg, from, namedType("Pair"))

	typ, slot, ok := reg.tupleFieldType(pair, "Low")
	if !ok || slot != 0 || !SameType(typ, sc(dialect.BuiltinInt)) {
		t.Fatalf("Pair.Low = %+v slot=%d ok=%v", typ, slot, ok)
	}
	typ, slot, ok = reg.tupleFieldType(pair, "High")
	if !ok || slot != 1 || !SameType(typ, sc(dialect.BuiltinInt)) {
		t.Fatalf("Pair.High = %+v slot=%d ok=%v", typ, slot, ok)
	}
	if _, _, ok := reg.tupleFieldType(pair, "Nope"); ok {
		t.Errorf("unknown field must reject")
	}
	if _, _, ok := reg.tupleFieldType(sc(dialect.BuiltinInt), "Low"); ok {
		t.Errorf("non-tuple base must reject")
	}
	if _, _, ok := reg.tupleFieldType(resolveOK(t, reg, from, namedType("Mood")), "Low"); ok {
		t.Errorf("enum base must reject")
	}

	// Duplicate declared field name rejects.
	reg2, from2 := tupleInlineRegistry(t, tupleDecl("Dup",
		field("A", "int", nil), field("A", "string", nil)))
	dup := resolveOK(t, reg2, from2, namedType("Dup"))
	if _, _, ok := reg2.tupleFieldType(dup, "A"); ok {
		t.Errorf("duplicate field declaration must reject")
	}
	// Untyped field rejects.
	reg3, from3 := tupleInlineRegistry(t, tupleDecl("Loose",
		ast.FieldDecl{Name: "X"}))
	loose := resolveOK(t, reg3, from3, namedType("Loose"))
	if _, _, ok := reg3.tupleFieldType(loose, "X"); ok {
		t.Errorf("untyped field must reject")
	}
}

func TestTupleLiteralPlan(t *testing.T) {
	reg, from := derivedFixture(t)
	pair := resolveOK(t, reg, from, namedType("Pair"))
	i, s := sc(dialect.BuiltinInt), sc(dialect.BuiltinString)

	plan, rej := reg.tupleLiteralPlan(pair, []NamedValue{
		{Name: "High", Value: rv(i)},
	})
	if rej.Kind != tuplePlanOK || len(plan) != 2 {
		t.Fatalf("plan = %+v/%v", plan, rej)
	}
	if plan[0].Name != "Low" || plan[0].Slot != 0 || plan[0].HasOverride {
		t.Errorf("field0 = %+v, want Low slot0 no-override (default path)", plan[0])
	}
	if plan[1].Name != "High" || plan[1].Slot != 1 || !plan[1].HasOverride {
		t.Errorf("field1 = %+v, want High slot1 override", plan[1])
	}
	if !plan[0].HasDefault {
		t.Errorf("Low has a declared default in fixture, want HasDefault")
	}

	if _, rej := reg.tupleLiteralPlan(pair, []NamedValue{{Name: "Nope", Value: rv(i)}}); rej.Kind == tuplePlanOK {
		t.Errorf("unknown override must reject")
	}
	if _, rej := reg.tupleLiteralPlan(pair, []NamedValue{
		{Name: "Low", Value: rv(i)}, {Name: "Low", Value: rv(i)},
	}); rej.Kind == tuplePlanOK {
		t.Errorf("duplicate override must reject")
	}
	if _, rej := reg.tupleLiteralPlan(pair, []NamedValue{{Name: "Low", Value: rv(s)}}); rej.Kind == tuplePlanOK {
		t.Errorf("wrong-typed override must reject")
	}
	if _, rej := reg.tupleLiteralPlan(pair, []NamedValue{{Name: "Low", Value: NilCastValue()}}); rej.Kind == tuplePlanOK {
		t.Errorf("nil override for int field must reject")
	}

	// nil override accepted for nullable (alias) field; field
	// without declared default has HasDefault=false. A plain
	// string field is NOT nullable.
	reg2, from2 := tupleInlineRegistry(t,
		&ast.AliasDecl{Name: "Text", Type: &ast.AliasTypeExpr{Type: namedType("string")}},
		tupleDecl("Wrap",
			field("S", "Text", nil),
			field("N", "int", &ast.LiteralExpr{Kind: ast.LitInt, Text: "7", Value: ast.ParseLiteralValue(dialect.LitInt, "7", false)}),
		))
	wrap := resolveOK(t, reg2, from2, namedType("Wrap"))
	plan, rej = reg2.tupleLiteralPlan(wrap, []NamedValue{{Name: "S", Value: NilCastValue()}})
	if rej.Kind != tuplePlanOK || len(plan) != 2 || !plan[0].HasOverride || plan[0].HasDefault {
		t.Errorf("nil string override plan = %+v/%v", plan, rej)
	}
	if !plan[1].HasDefault || plan[1].HasOverride {
		t.Errorf("N default flags = %+v", plan[1])
	}
	// Non-tuple target rejects.
	if _, rej := reg.tupleLiteralPlan(i, nil); rej.Kind == tuplePlanOK {
		t.Errorf("non-tuple literal target must reject")
	}
}

func TestDefaultGuard(t *testing.T) {
	g := newDefaultGuard()
	a := SymbolID{Module: Module{Origin: OriginProject, Path: "m.fcc"}, Kind: KindTuple, Name: "A"}
	b := SymbolID{Module: Module{Origin: OriginProject, Path: "m.fcc"}, Kind: KindTuple, Name: "B"}
	if !g.Enter(a) {
		t.Fatal("first enter must succeed")
	}
	if g.Enter(a) {
		t.Errorf("recursive default for same tuple must reject")
	}
	if !g.Enter(b) {
		t.Errorf("different tuple default must nest")
	}
	g.Leave(b)
	g.Leave(a)
	if !g.Enter(a) {
		t.Errorf("enter after leave must succeed")
	}
}

// TestTupleFieldCarrierGrid pins tuple fields over the carrier
// kinds the stock probe exercised: bare entity, a collection,
// and a nested tuple type resolve from the declaration module,
// and overrides check element-wise (nil into a collection field
// per the stock nil probe).
func TestTupleFieldCarrierGrid(t *testing.T) {
	listIntField := ast.FieldDecl{Name: "Items", Type: &ast.DomainType{Type: ast.TypeRef{
		Kind: ast.TypeGeneric, Name: "List", Family: ast.FamilyList,
		Args: []ast.DomainType{namedType("int")}}}}
	reg, from := tupleInlineRegistry(t,
		tupleDecl("Pair", field("Low", "int", nil), field("High", "int", nil)),
		tupleDecl("Outer",
			field("In", "Pair", nil),
			field("Owner", "entity", nil),
			listIntField,
		))
	outer := resolveOK(t, reg, from, namedType("Outer"))
	typ, slot, ok := reg.tupleFieldType(outer, "Owner")
	if !ok || slot != 1 || !SameType(typ, GenericType(dialect.FamilyEntity, nil)) {
		t.Fatalf("Outer.Owner = %+v slot=%d ok=%v, want bare entity slot 1", typ, slot, ok)
	}
	intH := sc(dialect.BuiltinInt)
	typ, slot, ok = reg.tupleFieldType(outer, "Items")
	if !ok || slot != 2 || !SameType(typ, ListType(intH)) {
		t.Fatalf("Outer.Items = %+v slot=%d ok=%v, want List<int> slot 2", typ, slot, ok)
	}
	pairH := resolveOK(t, reg, from, namedType("Pair"))
	plan, rej := reg.tupleLiteralPlan(outer, []NamedValue{
		{Name: "Owner", Value: rv(GenericType(dialect.FamilyEntity, nil))},
		{Name: "In", Value: rv(pairH)},
		{Name: "Items", Value: NilCastValue()},
	})
	if rej.Kind != tuplePlanOK || len(plan) != 3 {
		t.Fatalf("carrier-grid plan = %+v/%v", plan, rej)
	}
}

func TestRefTupleFieldPayload(t *testing.T) {
	reg, from := derivedFixture(t)
	pair := resolveOK(t, reg, from, namedType("Pair"))
	target := pair.Payload.(*NamedTypePayload).Target
	ref := NewTupleFieldRef(target, "High", 1)
	if ref.Kind != RefTupleField || !ref.Validate() {
		t.Fatalf("tuple ref = %+v", ref)
	}
	p, ok := ref.Payload.(*TupleFieldRefPayload)
	if !ok || p.Tuple != target || p.Field != "High" || p.Slot != 1 {
		t.Fatalf("payload = %+v", ref.Payload)
	}
	if RefTupleField.String() != "tuple_field" {
		t.Errorf("RefTupleField.String() = %q", RefTupleField.String())
	}
}

// TestTupleRecursiveDefaultRejected pins stock behavior
// (probe 2026-12-30): a tuple whose field default constructs
// the tuple itself — directly or through a mutual cycle — is
// rejected at the declaration (stock Error_NotSupportFeature
// at the default site), even when the tuple is never used.
// Non-recursive nested defaults stay valid. Before the fix
// the emit-stage default expansion recursed until stack
// overflow.
func TestTupleRecursiveDefaultRejected(t *testing.T) {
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
		header     string
		graph      string
		wantReject bool
	}{
		{"self-used", `
tuple Node {
  Next Node = Node{}
}
`, `
import "./Lib.fcc" as Lib
[platform_server]
graph Main {
  V Node = Node{}
}
`, true},
		{"self-decl-only", `
tuple Node {
  Next Node = Node{}
}
`, `
import "./Lib.fcc" as Lib
[platform_server]
graph Main {
}
`, true},
		{"mutual", `
tuple A {
  Other B = B{}
}
tuple B {
  Other A = A{}
}
`, `
import "./Lib.fcc" as Lib
[platform_server]
graph Main {
  V A = A{}
}
`, true},
		{"nested-ok", `
tuple Inner {
  X int = 1
}
tuple Outer {
  In Inner = Inner{}
}
`, `
import "./Lib.fcc" as Lib
[platform_server]
graph Main {
  V Outer = Outer{}
}
`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hf := parse(1, "Assets/Lib.fcc", tc.header)
			gf := parse(2, "Assets/Main.fcg", tc.graph)
			reg := Build([]*ast.File{gf, hf}, nil, nil, nil)
			res := CheckProgram(reg, []*ast.File{gf, hf}, PlatformGate{})
			rejected := false
			for _, d := range res.Diags.Items() {
				if d.Rule == RuleSemaTupleRecursiveDefault {
					rejected = true
				}
			}
			if tc.wantReject && !rejected {
				t.Errorf("diags = %v, want tuple_recursive_default rejection", res.Diags.Items())
			}
			if !tc.wantReject && res.Diags.HasErrors() {
				t.Errorf("diags = %v, want clean compile", res.Diags.Items())
			}
		})
	}
}
