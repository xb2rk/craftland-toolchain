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
