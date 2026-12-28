package sema_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
)

// sema-element-enum red tests. Semantics: V1 bind/enums.go
// bindEnum + bind/element_enums.go required/resolve (audit
// 15.23): member decode validity (single carrier class,
// duplicate names reject), element-backed requests collected
// deduped+sorted, reviewed values fail closed when missing.

func enumMember(name, text string, kind ast.LiteralKind) ast.EnumMember {
	return ast.EnumMember{Name: name, Value: &ast.LiteralExpr{Kind: kind, Text: text}}
}

func enumDecl(name string, element string, members ...ast.EnumMember) *ast.EnumDecl {
	d := &ast.EnumDecl{
		Name: ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: name}},
	}
	if element != "" {
		d.Decorators = []ast.Decorator{{
			Kind: ast.DecoratorElement,
			Type: &ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: element}},
		}}
	}
	d.Members = members
	return d
}

func enumRegistry(t *testing.T) (*sema.Registry, sema.Module) {
	t.Helper()
	project := &ast.File{Path: "project/E.fcc", Imports: []*ast.ImportDecl{
		{Lib: true, Path: `"Lib.fcc"`, Alias: "Lib"},
	}, HeaderDecls: []ast.Decl{
		enumDecl("Mood", "string",
			enumMember("Calm", `"calm"`, ast.LitString),
			enumMember("Bright", `"bright"`, ast.LitString)),
		enumDecl("PlainRank", "",
			enumMember("Bronze", "0", ast.LitInt),
			enumMember("Silver", "1", ast.LitInt)),
		enumDecl("Dup", "",
			enumMember("A", "0", ast.LitInt),
			enumMember("A", "1", ast.LitInt)),
		enumDecl("Mixed", "",
			enumMember("A", `"a"`, ast.LitString),
			enumMember("B", "1", ast.LitInt)),
	}}
	builtin := &ast.File{Path: "Lib.fcc", HeaderDecls: []ast.Decl{
		enumDecl("VFXType", "int",
			enumMember("FrozenGrenade", "7", ast.LitInt),
			enumMember("Sparkle", "9", ast.LitInt)),
		enumDecl("NoElement", "",
			enumMember("Plain", "0", ast.LitInt)),
	}}
	reg := sema.Build([]*ast.File{project}, []*ast.File{builtin}, nil)
	return reg, reg.SourceModule("project/E.fcc")
}

func TestResolveEnumItem(t *testing.T) {
	reg, from := enumRegistry(t)

	got, ok := reg.ResolveEnumItem(from, "Mood", "Calm", false)
	if !ok || got.Name != "Calm" || got.Enum.Name != "Mood" || got.Enum.Kind != sema.KindEnum {
		t.Fatalf("Mood.Calm = %+v/%v", got, ok)
	}
	if c, isSc := scalarCarrierOfT(got.Base); !isSc || c != dialect.BuiltinString {
		t.Errorf("Mood base carrier = %v, want string (element decorator)", c)
	}
	got, ok = reg.ResolveEnumItem(from, "PlainRank", "Silver", false)
	if !ok {
		t.Fatalf("PlainRank.Silver must resolve")
	}
	if c, isSc := scalarCarrierOfT(got.Base); !isSc || c != dialect.BuiltinInt {
		t.Errorf("PlainRank base = %v, want inferred int", c)
	}
	if _, ok := reg.ResolveEnumItem(from, "Mood", "Nope", false); ok {
		t.Errorf("unknown member must reject")
	}
	if _, ok := reg.ResolveEnumItem(from, "Nope", "Calm", false); ok {
		t.Errorf("unknown enum must reject")
	}
	if _, ok := reg.ResolveEnumItem(from, "Dup", "A", false); ok {
		t.Errorf("duplicate member names must reject")
	}
	if _, ok := reg.ResolveEnumItem(from, "Mixed", "A", false); ok {
		t.Errorf("mixed-carrier enum must reject decode")
	}
	// Shadowed head name rejects (V1 bindEnum local shadow).
	if _, ok := reg.ResolveEnumItem(from, "Mood", "Calm", true); ok {
		t.Errorf("shadowed enum head must reject")
	}
	// Builtin enum with prelude=false in bindEnum path: project
	// enum first; builtin resolves when visible via fallback in
	// ResolveEnumItem's builtin attempt (prelude=false there is
	// V1 bindEnum's External(...,false) after visibleDecl fails).
	got, ok = reg.ResolveEnumItem(from, "VFXType", "Sparkle", false)
	if !ok || got.ElementBacked != true {
		t.Errorf("builtin VFXType.Sparkle = %+v/%v, want element-backed", got, ok)
	}
}

func TestRequiredElementEnums(t *testing.T) {
	reg, from := enumRegistry(t)
	reqs := reg.RequiredElementEnums(from, []string{
		"VFXType.FrozenGrenade",
		"VFXType.Sparkle",
		"VFXType.FrozenGrenade", // dup dedupes
		"NoElement.Plain",       // no element decorator: skip
		"VFXType.Missing",       // not a declared member: skip
		"NotAnEnum.X",
		"nodot",
		"VFXType.bad-ident",
	})
	if len(reqs) != 2 {
		t.Fatalf("requests = %+v, want 2", reqs)
	}
	if reqs[0].Key() != "VFXType.FrozenGrenade" || reqs[1].Key() != "VFXType.Sparkle" {
		t.Errorf("sorted keys = %q %q", reqs[0].Key(), reqs[1].Key())
	}
	if reqs[0].Library != "Lib.fcc" {
		t.Errorf("library = %q, want Lib.fcc", reqs[0].Library)
	}
}

func TestResolveElementEnumValues(t *testing.T) {
	reg, from := enumRegistry(t)
	reqs := reg.RequiredElementEnums(from, []string{"VFXType.FrozenGrenade", "VFXType.Sparkle"})
	vals := map[string]sema.ElementEnumValue{
		"VFXType.FrozenGrenade": {Integer: 42},
	}
	out, missing := sema.ResolveElementEnumValues(reqs, vals)
	if len(missing) != 1 || missing[0] != "VFXType.Sparkle" {
		t.Fatalf("missing = %v, want [VFXType.Sparkle]", missing)
	}
	if out["VFXType.FrozenGrenade"].Integer != 42 || out["VFXType.FrozenGrenade"].Name != "FrozenGrenade" {
		t.Errorf("resolved = %+v", out["VFXType.FrozenGrenade"])
	}
	// Zero-value entries count as missing (V1 rule).
	out2, missing2 := sema.ResolveElementEnumValues(reqs, map[string]sema.ElementEnumValue{
		"VFXType.FrozenGrenade": {},
		"VFXType.Sparkle":       {Str: "s", IsString: true},
	})
	if len(missing2) != 1 || missing2[0] != "VFXType.FrozenGrenade" {
		t.Errorf("zero-value missing = %v out=%+v", missing2, out2)
	}
}

func TestElementEnumRecorder(t *testing.T) {
	reg, from := enumRegistry(t)
	rec := sema.NewElementEnumRecorder()
	got, ok := reg.ElementEnumItem(rec, from, "VFXType", "Sparkle", false)
	if !ok || !got.ElementBacked {
		t.Fatalf("recorded item = %+v/%v", got, ok)
	}
	// Non-element enum does not record.
	if _, ok := reg.ElementEnumItem(rec, from, "Mood", "Calm", false); !ok {
		t.Fatalf("Mood.Calm must resolve")
	}
	reqs := rec.Requests()
	if len(reqs) != 1 || reqs[0].Key() != "VFXType.Sparkle" {
		t.Fatalf("recorded requests = %+v, want only VFXType.Sparkle", reqs)
	}
}

func TestRefEnumValuePayload(t *testing.T) {
	reg, from := enumRegistry(t)
	got, _ := reg.ResolveEnumItem(from, "Mood", "Calm", false)
	ref := sema.NewEnumValueRef(got.Enum, got.Name, got.Base, got.Text)
	if ref.Kind != sema.RefEnumValue || !ref.Validate() {
		t.Fatalf("enum ref = %+v", ref)
	}
	p := ref.Payload.(*sema.EnumValueRefPayload)
	if p.Member != "Calm" || p.Enum != got.Enum {
		t.Fatalf("payload = %+v", p)
	}
	if sema.RefEnumValue.String() != "enum_value" {
		t.Errorf("RefEnumValue.String() = %q", sema.RefEnumValue.String())
	}
}
