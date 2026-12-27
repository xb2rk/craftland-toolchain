package parser

import (
	"testing"

	"craftland/compiler-v2/ast"
)

// GRAMMAR §4.4 + FCGParser.g4:28: enum member values are basicLit, which
// includes vectorV (§10.2/V12). The parser must retain the value node;
// dropping it would silently reclassify the carrier.
func TestParseEnumKeepsVectorAndNegativeValues(t *testing.T) {
	src := "enum Offset { Ahead = Vector2{1.0, 2.0} }\nenum Err { UnknownError = -1 }\n"
	f, diags := Parse([]byte(src), 1)
	if len(diags) != 0 || len(f.Decls) != 2 {
		t.Fatalf("parse failed: diags=%+v decls=%d", diags, len(f.Decls))
	}
	offset, ok := f.Decls[0].(*ast.EnumDecl)
	if !ok || len(offset.Members) != 1 {
		t.Fatalf("first decl = %T, want EnumDecl with one member", f.Decls[0])
	}
	vec, isVec := any(offset.Members[0].Value).(*ast.VectorLitExpr)
	if !isVec || vec.Kind != "Vector2" || len(vec.Items) != 2 {
		t.Fatalf("vector enum member value = %#v, want VectorLitExpr Vector2 with 2 items", offset.Members[0].Value)
	}
	errEnum, ok := f.Decls[1].(*ast.EnumDecl)
	if !ok || len(errEnum.Members) != 1 {
		t.Fatalf("second decl = %T, want EnumDecl with one member", f.Decls[1])
	}
	lit, isLit := any(errEnum.Members[0].Value).(*ast.LitExpr)
	if !isLit || lit.Text != "-1" {
		t.Fatalf("negative enum member = %#v, want LitExpr -1", errEnum.Members[0].Value)
	}
}

// GRAMMAR §4.1/V13: [element T] is part of the enum declaration head and
// must land in a typed AST field, not a decorator-string scan in sema.
func TestParseEnumElementTypeTyped(t *testing.T) {
	src := "[element float] enum Weight { Half = 0.5  Full = 1.0 }\n"
	f, diags := Parse([]byte(src), 1)
	if len(diags) != 0 || len(f.Decls) != 1 {
		t.Fatalf("parse failed: diags=%+v decls=%d", diags, len(f.Decls))
	}
	decl, ok := f.Decls[0].(*ast.EnumDecl)
	if !ok {
		t.Fatalf("decl = %T, want EnumDecl", f.Decls[0])
	}
	if decl.ElementType == nil || decl.ElementType.Name != "float" {
		t.Fatalf("ElementType = %+v, want TypeRef float", decl.ElementType)
	}
}

// GRAMMAR §6.3/V9+V12: parameter defaults are basicLit, which includes
// vectorV; a vector default must not be dropped.
func TestParseParamVectorDefaultKept(t *testing.T) {
	src := "func F(p Vector2 = Vector2{1, 2})\n"
	f, diags := Parse([]byte(src), 1)
	if len(diags) != 0 || len(f.Decls) != 1 {
		t.Fatalf("parse failed: diags=%+v decls=%d", diags, len(f.Decls))
	}
	fn, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok || len(fn.Params) != 1 {
		t.Fatalf("decl = %T params=%d, want FuncDecl with one param", f.Decls[0], len(fn.Params))
	}
	vec, isVec := any(fn.Params[0].Default).(*ast.VectorLitExpr)
	if !isVec || vec.Kind != "Vector2" || len(vec.Items) != 2 {
		t.Fatalf("param default = %#v, want VectorLitExpr Vector2 with 2 items", fn.Params[0].Default)
	}
}
