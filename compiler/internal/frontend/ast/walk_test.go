package ast_test

import (
	"testing"

	"craftland/compiler/internal/frontend/ast"
)

// TestWalkExprVisitsAllKindsAndPrunesAnon pins the closed
// kind set: every Expr kind walks without panicking, and
// anon-func bodies are never entered.
func TestWalkExprVisitsAllKindsAndPrunesAnon(t *testing.T) {
	id := &ast.IdentExpr{Name: "x"}
	inner := &ast.TupleLitExpr{Name: "T", Fields: []ast.NamedField{{Name: "F", Value: id}}}
	anon := &ast.AnonFuncExpr{Body: &ast.BlockStmt{Stmts: []ast.Stmt{
		&ast.ReturnStmt{Value: inner},
	}}}
	root := &ast.CallExpr{
		Callee: &ast.MemberExpr{Object: &ast.IndexExpr{
			Object: &ast.GenericPostfixExpr{Object: &ast.ParenExpr{Value: &ast.CastExpr{Value: &ast.UnaryExpr{Op: ast.OpNeg, Value: &ast.BinaryExpr{Left: inner, Right: id}}}}},
			Index:  &ast.LiteralExpr{},
		}},
		Args: []ast.Expr{
			anon,
			&ast.VectorLitExpr{Elems: []ast.Expr{id}},
			&ast.ListLitExpr{Elems: []ast.Expr{inner}},
			&ast.MapLitExpr{Items: []ast.MapItem{{Key: id, Value: inner}}},
			&ast.LocStringLitExpr{Text: id, Args: &ast.ListLitExpr{Elems: []ast.Expr{id}}},
			&ast.EntityRefExpr{},
			&ast.TypeofExpr{},
			&ast.IdentLiteralExpr{},
			&ast.OutVarArgExpr{},
		},
	}
	var tuples int
	var anonSeen bool
	ast.WalkExpr(root, func(e ast.Expr) bool {
		switch e.(type) {
		case *ast.TupleLitExpr:
			tuples++
		case *ast.AnonFuncExpr:
			anonSeen = true
			return false
		}
		return true
	})
	// inner appears 3 times outside the anon body and must
	// not be reached from inside it.
	if !anonSeen {
		t.Errorf("anon func node itself was not visited")
	}
	if tuples != 3 {
		t.Errorf("tuple visits = %d, want 3 (anon body pruned)", tuples)
	}
}
