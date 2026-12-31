package ast

import "fmt"

// WalkExpr visits e and, transitively, every child
// expression. visit reports whether to descend into the
// node's children; returning false prunes them (the node
// itself was still visited). Anonymous-function nodes are
// visited but never entered: their bodies are statements
// and their signatures carry defaults, both outside
// expression-tree queries — callers that need bodies search
// statements themselves.
//
// The switch is exhaustive over the closed Expr kind set;
// an unhandled kind panics so a new node kind fails loudly
// in tests instead of silently skipping a subtree.
func WalkExpr(e Expr, visit func(e Expr) bool) {
	if e == nil {
		return
	}
	if !visit(e) {
		return
	}
	switch v := e.(type) {
	case *IdentExpr, *EntityRefExpr, *LiteralExpr, *OutVarArgExpr,
		*TypeofExpr, *IdentLiteralExpr, *AnonFuncExpr:
		// Leaves (anon funcs prune by contract above).
	case *VectorLitExpr:
		for _, el := range v.Elems {
			WalkExpr(el, visit)
		}
	case *ListLitExpr:
		for _, el := range v.Elems {
			WalkExpr(el, visit)
		}
	case *MapLitExpr:
		for _, it := range v.Items {
			WalkExpr(it.Key, visit)
			WalkExpr(it.Value, visit)
		}
	case *TupleLitExpr:
		for i := range v.Fields {
			WalkExpr(v.Fields[i].Value, visit)
		}
	case *LocStringLitExpr:
		WalkExpr(v.Text, visit)
		if v.Args != nil {
			WalkExpr(v.Args, visit)
		}
	case *CallExpr:
		WalkExpr(v.Callee, visit)
		for _, a := range v.Args {
			WalkExpr(a, visit)
		}
	case *MemberExpr:
		WalkExpr(v.Object, visit)
	case *IndexExpr:
		WalkExpr(v.Object, visit)
		WalkExpr(v.Index, visit)
	case *GenericPostfixExpr:
		WalkExpr(v.Object, visit)
	case *ParenExpr:
		WalkExpr(v.Value, visit)
	case *UnaryExpr:
		WalkExpr(v.Value, visit)
	case *BinaryExpr:
		WalkExpr(v.Left, visit)
		WalkExpr(v.Right, visit)
	case *CastExpr:
		WalkExpr(v.Value, visit)
	default:
		panic(fmt.Sprintf("ast.WalkExpr: unhandled expr kind %T", e))
	}
}
