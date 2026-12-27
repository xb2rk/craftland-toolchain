package sema_test

import (
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/sema"
)

func litMember(kind ast.LitKind, text string) ast.EnumMember {
	return ast.EnumMember{Name: "M", Value: &ast.LitExpr{Kind: kind, Text: text}}
}

// EnumCarrierOf is the single carrier-inference rule shared by sema and
// assembly (GRAMMAR §4.4, FCGParser.g4:28; V1 carrier.EnumCarrierKind):
// explicit members must agree, implicit members are only valid on the
// auto-increment int path, and no explicit value means int.
func TestEnumCarrierOfAgreement(t *testing.T) {
	vec2 := ast.EnumMember{Name: "V", Value: &ast.VectorLitExpr{Kind: "Vector2", Items: []ast.Expr{
		&ast.LitExpr{Kind: ast.LitFloat, Text: "1.0"},
		&ast.LitExpr{Kind: ast.LitFloat, Text: "2.0"},
	}}}
	vec3 := ast.EnumMember{Name: "W", Value: &ast.VectorLitExpr{Kind: "Vector3", Items: []ast.Expr{
		&ast.LitExpr{Kind: ast.LitFloat, Text: "1.0"},
	}}}
	cases := []struct {
		name    string
		members []ast.EnumMember
		carrier string
		valid   bool
	}{
		{"int explicit and implicit", []ast.EnumMember{litMember(ast.LitInt, "0"), {Name: "B"}}, "int", true},
		{"negative int", []ast.EnumMember{litMember(ast.LitInt, "-1")}, "int", true},
		{"all implicit", []ast.EnumMember{{Name: "A"}, {Name: "B"}}, "int", true},
		{"string", []ast.EnumMember{litMember(ast.LitString, `"a"`), litMember(ast.LitString, `"b"`)}, "string", true},
		{"string with implicit", []ast.EnumMember{litMember(ast.LitString, `"a"`), {Name: "B"}}, "", false},
		{"float", []ast.EnumMember{litMember(ast.LitFloat, "0.5"), litMember(ast.LitFloat, "1.0")}, "float", true},
		{"bool", []ast.EnumMember{litMember(ast.LitBool, "true"), litMember(ast.LitBool, "false")}, "bool", true},
		{"color", []ast.EnumMember{litMember(ast.LitColor, "#FF0000")}, "Color", true},
		{"vector2", []ast.EnumMember{vec2}, "Vector2", true},
		{"mixed int and string", []ast.EnumMember{litMember(ast.LitInt, "0"), litMember(ast.LitString, `"a"`)}, "", false},
		{"mixed vector arity kinds", []ast.EnumMember{vec2, vec3}, "", false},
		{"mixed vector and int", []ast.EnumMember{vec2, litMember(ast.LitInt, "0")}, "", false},
	}
	for _, tc := range cases {
		carrier, valid := sema.EnumCarrierOf(&ast.EnumDecl{Name: "E", Members: tc.members})
		if carrier != tc.carrier || valid != tc.valid {
			t.Errorf("%s: EnumCarrierOf = (%q, %v), want (%q, %v)", tc.name, carrier, valid, tc.carrier, tc.valid)
		}
	}
}

// A vector-carried enum member must survive registry decoding as a typed
// literal value, not vanish into the int auto-increment path.
func TestRegistryDecodesVectorEnumMember(t *testing.T) {
	src := []byte("enum Offset { Ahead = Vector2{1.0, 2.0} }\n")
	ix, err := sema.BuildRegistry(nil, nil, nil, nil, []sema.Input{{Path: "Types.fcc", Bytes: src}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ev, ok := ix.EnumItems["Offset"]["Ahead"]
	if !ok {
		t.Fatalf("Offset.Ahead missing from EnumItems: %+v", ix.EnumItems["Offset"])
	}
	if ev.Kind != sema.ElementLiteral || ev.Carrier != "Vector2" {
		t.Fatalf("Offset.Ahead = %+v, want ElementLiteral carrier Vector2", ev)
	}
	if ix.EnumBases["Offset"] != "Vector2" {
		t.Fatalf("EnumBases[Offset] = %q, want Vector2", ix.EnumBases["Offset"])
	}
}
