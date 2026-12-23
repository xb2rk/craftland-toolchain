package ast

import "testing"

func TestWalkVisitsEveryNodeKind(t *testing.T) {
	f := &File{Path: "A.fcg", Decls: []*Decl{{
		Kind: DeclGraph, Name: "G",
		Members: []*Member{{
			Kind: MemberFunc, Name: "F",
			Params: []Param{{Name: "x", Type: &TypeExpr{Kind: TypeNamed, Name: "int"}}},
			Body: []Stmt{{Kind: StmtReturn, Expr: &Expr{
				Kind: ExprBinary, Op: "+",
				Left:  &Expr{Kind: ExprIdent, Name: "x"},
				Right: &Expr{Kind: ExprLit, Lit: LitInt, Text: "1"},
			}}},
		}},
	}}}
	var decls, members, stmts, exprs, types int
	WalkFile(f, Visitor{
		Decl:   func(*Decl) { decls++ },
		Member: func(*Member) { members++ },
		Stmt:   func(*Stmt) { stmts++ },
		Expr:   func(*Expr) { exprs++ },
		Type:   func(*TypeExpr) { types++ },
	})
	if decls != 1 || members != 1 || stmts != 1 || exprs != 3 || types != 1 {
		t.Fatalf("walk counts decls=%d members=%d stmts=%d exprs=%d types=%d", decls, members, stmts, exprs, types)
	}
	// Nil-safety: walking nil nodes must not panic.
	WalkFile(nil, Visitor{})
	WalkExpr(nil, Visitor{})
}
