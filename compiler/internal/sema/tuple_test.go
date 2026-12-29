package sema_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
)

// sema-tuple-fields red tests. Semantics: V1 bind/tuple_fields.go
// (audit 15.20): field by declaration slot (List ABI), literal
// overrides with duplicate/unknown rejection, recursive default
// binding guarded per tuple declaration.

func tupleInlineRegistry(t *testing.T, decls ...ast.Decl) (*sema.Registry, sema.Module) {
	t.Helper()
	f := &ast.File{Path: "project/Tup.fcc", HeaderDecls: decls}
	reg := sema.Build([]*ast.File{f}, nil, nil, nil)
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

	typ, slot, ok := reg.TupleFieldType(pair, "Low")
	if !ok || slot != 0 || !sema.SameType(typ, sc(dialect.BuiltinInt)) {
		t.Fatalf("Pair.Low = %+v slot=%d ok=%v", typ, slot, ok)
	}
	typ, slot, ok = reg.TupleFieldType(pair, "High")
	if !ok || slot != 1 || !sema.SameType(typ, sc(dialect.BuiltinInt)) {
		t.Fatalf("Pair.High = %+v slot=%d ok=%v", typ, slot, ok)
	}
	if _, _, ok := reg.TupleFieldType(pair, "Nope"); ok {
		t.Errorf("unknown field must reject")
	}
	if _, _, ok := reg.TupleFieldType(sc(dialect.BuiltinInt), "Low"); ok {
		t.Errorf("non-tuple base must reject")
	}
	if _, _, ok := reg.TupleFieldType(resolveOK(t, reg, from, namedType("Mood")), "Low"); ok {
		t.Errorf("enum base must reject")
	}

	// Duplicate declared field name rejects (V1 ir.Typ already set).
	reg2, from2 := tupleInlineRegistry(t, tupleDecl("Dup",
		field("A", "int", nil), field("A", "string", nil)))
	dup := resolveOK(t, reg2, from2, namedType("Dup"))
	if _, _, ok := reg2.TupleFieldType(dup, "A"); ok {
		t.Errorf("duplicate field declaration must reject")
	}
	// Untyped field rejects (V1 m.TypeText == "").
	reg3, from3 := tupleInlineRegistry(t, tupleDecl("Loose",
		ast.FieldDecl{Name: "X"}))
	loose := resolveOK(t, reg3, from3, namedType("Loose"))
	if _, _, ok := reg3.TupleFieldType(loose, "X"); ok {
		t.Errorf("untyped field must reject")
	}
}

func TestTupleLiteralPlan(t *testing.T) {
	reg, from := derivedFixture(t)
	pair := resolveOK(t, reg, from, namedType("Pair"))
	i, s := sc(dialect.BuiltinInt), sc(dialect.BuiltinString)

	plan, ok := reg.TupleLiteralPlan(pair, []sema.NamedValue{
		{Name: "High", Value: rv(i)},
	})
	if !ok || len(plan) != 2 {
		t.Fatalf("plan = %+v/%v", plan, ok)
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

	if _, ok := reg.TupleLiteralPlan(pair, []sema.NamedValue{{Name: "Nope", Value: rv(i)}}); ok {
		t.Errorf("unknown override must reject")
	}
	if _, ok := reg.TupleLiteralPlan(pair, []sema.NamedValue{
		{Name: "Low", Value: rv(i)}, {Name: "Low", Value: rv(i)},
	}); ok {
		t.Errorf("duplicate override must reject")
	}
	if _, ok := reg.TupleLiteralPlan(pair, []sema.NamedValue{{Name: "Low", Value: rv(s)}}); ok {
		t.Errorf("wrong-typed override must reject")
	}
	if _, ok := reg.TupleLiteralPlan(pair, []sema.NamedValue{{Name: "Low", Value: sema.NilCastValue()}}); ok {
		t.Errorf("nil override for int field must reject")
	}

	// nil override accepted for nullable (alias) field; field
	// without declared default has HasDefault=false. A plain
	// string field is NOT nullable (V1 nullableDeclaration).
	reg2, from2 := tupleInlineRegistry(t,
		&ast.AliasDecl{Name: "Text", Type: &ast.AliasTypeExpr{Type: namedType("string")}},
		tupleDecl("Wrap",
			field("S", "Text", nil),
			field("N", "int", &ast.LiteralExpr{Kind: ast.LitInt, Text: "7", Value: ast.ParseLiteralValue(dialect.LitInt, "7", false)}),
		))
	wrap := resolveOK(t, reg2, from2, namedType("Wrap"))
	plan, ok = reg2.TupleLiteralPlan(wrap, []sema.NamedValue{{Name: "S", Value: sema.NilCastValue()}})
	if !ok || len(plan) != 2 || !plan[0].HasOverride || plan[0].HasDefault {
		t.Errorf("nil string override plan = %+v/%v", plan, ok)
	}
	if !plan[1].HasDefault || plan[1].HasOverride {
		t.Errorf("N default flags = %+v", plan[1])
	}
	// Non-tuple target rejects.
	if _, ok := reg.TupleLiteralPlan(i, nil); ok {
		t.Errorf("non-tuple literal target must reject")
	}
}

func TestDefaultGuard(t *testing.T) {
	g := sema.NewDefaultGuard()
	a := sema.SymbolID{Origin: sema.OriginProject, Module: "m.fcc", Kind: sema.KindTuple, Name: "A"}
	b := sema.SymbolID{Origin: sema.OriginProject, Module: "m.fcc", Kind: sema.KindTuple, Name: "B"}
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
	typ, slot, ok := reg.TupleFieldType(outer, "Owner")
	if !ok || slot != 1 || !sema.SameType(typ, sema.GenericType(dialect.FamilyEntity, nil)) {
		t.Fatalf("Outer.Owner = %+v slot=%d ok=%v, want bare entity slot 1", typ, slot, ok)
	}
	intH := sc(dialect.BuiltinInt)
	typ, slot, ok = reg.TupleFieldType(outer, "Items")
	if !ok || slot != 2 || !sema.SameType(typ, sema.ListType(intH)) {
		t.Fatalf("Outer.Items = %+v slot=%d ok=%v, want List<int> slot 2", typ, slot, ok)
	}
	pairH := resolveOK(t, reg, from, namedType("Pair"))
	plan, ok := reg.TupleLiteralPlan(outer, []sema.NamedValue{
		{Name: "Owner", Value: rv(sema.GenericType(dialect.FamilyEntity, nil))},
		{Name: "In", Value: rv(pairH)},
		{Name: "Items", Value: sema.NilCastValue()},
	})
	if !ok || len(plan) != 3 {
		t.Fatalf("carrier-grid plan = %+v/%v", plan, ok)
	}
}

func TestRefTupleFieldPayload(t *testing.T) {
	reg, from := derivedFixture(t)
	pair := resolveOK(t, reg, from, namedType("Pair"))
	target := pair.Payload.(*sema.NamedTypePayload).Target
	ref := sema.NewTupleFieldRef(target, "High", 1)
	if ref.Kind != sema.RefTupleField || !ref.Validate() {
		t.Fatalf("tuple ref = %+v", ref)
	}
	p, ok := ref.Payload.(*sema.TupleFieldRefPayload)
	if !ok || p.Tuple != target || p.Field != "High" || p.Slot != 1 {
		t.Fatalf("payload = %+v", ref.Payload)
	}
	if sema.RefTupleField.String() != "tuple_field" {
		t.Errorf("RefTupleField.String() = %q", sema.RefTupleField.String())
	}
}
