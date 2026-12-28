package lower

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
)

func (l *lowerer) expr(e ast.Expr) *ir.Expr {
	if e == nil {
		return nil
	}
	out := &ir.Expr{Span: e.Span()}
	if t, ok := l.typeOf(e); ok {
		out.Type = t
		out.HasType = true
	}
	if ref, ok := l.res.Refs[e]; ok {
		out.Ref = ref
		out.HasRef = true
	}
	switch v := e.(type) {
	case *ast.LiteralExpr:
		out.Kind = ir.ExprLiteral
		out.Payload = &ir.LiteralPayload{Kind: v.Kind, Text: v.Text, Neg: v.Neg}
	case *ast.IdentExpr:
		out.Kind = ir.ExprIdent
		slot := -1
		if l.frame != nil {
			if s, ok := l.frame.lookup(v.Name); ok {
				slot = s
			}
		}
		out.Payload = &ir.IdentPayload{Name: v.Name, LocalSlot: slot}
	case *ast.EntityRefExpr:
		out.Kind = ir.ExprEntityRef
	case *ast.MemberExpr:
		out.Kind = ir.ExprMember
		out.Payload = &ir.MemberPayload{Object: l.expr(v.Object), Name: v.Name, NameSpan: v.NameSpan, DotSpan: v.DotSpan}
	case *ast.CallExpr:
		c := l.callExpr(e, v.Callee, v.Args)
		out.Kind = ir.ExprCall
		out.Payload = c.Payload
		if c.HasRef {
			out.Ref, out.HasRef = c.Ref, true
		}
		if c.HasType {
			out.Type, out.HasType = c.Type, true
		}
	case *ast.OutVarArgExpr:
		out.Kind = ir.ExprOutVar
		slot := -1
		if l.frame != nil {
			slot = l.frame.declare(v.Name)
		}
		out.Payload = &ir.OutVarPayload{Name: v.Name, NameSpan: v.NameSpan, Slot: slot}
	case *ast.UnaryExpr:
		out.Kind = ir.ExprUnary
		out.Payload = &ir.UnaryPayload{Op: v.Op, Value: l.expr(v.Value)}
	case *ast.BinaryExpr:
		out.Kind = ir.ExprBinary
		out.Payload = &ir.BinaryPayload{Op: v.Op, Left: l.expr(v.Left), Right: l.expr(v.Right), OpSpan: v.OpSpan}
	case *ast.CastExpr:
		out.Kind = ir.ExprCast
		out.Payload = &ir.CastPayload{Value: l.expr(v.Value), Target: l.classify(v.Type)}
	case *ast.TypeofExpr:
		out.Kind = ir.ExprTypeof
		out.Payload = &ir.TypeofPayload{Target: l.classify(v.Type)}
	case *ast.IdentLiteralExpr:
		out.Kind = ir.ExprIdentLiteral
		out.Payload = &ir.IdentLiteralPayload{Type: l.classify(v.Type), Name: v.Name}
	case *ast.GenericPostfixExpr:
		out.Kind = ir.ExprGenericPostfix
		p := &ir.GenericPostfixPayload{Object: l.expr(v.Object)}
		for _, a := range v.Args {
			p.Args = append(p.Args, l.classify(a))
		}
		out.Payload = p
	case *ast.IndexExpr:
		out.Kind = ir.ExprIndex
		out.Payload = &ir.IndexPayload{Object: l.expr(v.Object), Index: l.expr(v.Index), BracketSpan: v.BracketSpan}
	case *ast.ListLitExpr:
		out.Kind = ir.ExprListLit
		p := &ir.ListPayload{ElemType: l.classifyPtr(v.Type)}
		for _, el := range v.Elems {
			p.Elems = append(p.Elems, l.expr(el))
		}
		out.Payload = p
	case *ast.MapLitExpr:
		out.Kind = ir.ExprMapLit
		p := &ir.MapPayload{ElemType: l.classifyPtr(v.Type)}
		for _, it := range v.Items {
			p.Items = append(p.Items, ir.MapItemIR{Key: l.expr(it.Key), Value: l.expr(it.Value), Span: it.Span_})
		}
		out.Payload = p
	case *ast.TupleLitExpr:
		out.Kind = ir.ExprTupleLit
		p := &ir.TuplePayload{Qualifier: v.Qualifier, Name: v.Name}
		for _, f := range v.Fields {
			p.Fields = append(p.Fields, ir.NamedFieldIR{Name: f.Name, Value: l.expr(f.Value), Span: f.Span_})
		}
		out.Payload = p
	case *ast.VectorLitExpr:
		out.Kind = ir.ExprVectorLit
		bt, _ := dialect.BuiltinByName(v.Head)
		if out.HasType && out.Type.Carrier != dialect.BuiltinUnknown {
			bt = out.Type.Carrier
		}
		p := &ir.VectorPayload{Head: v.Head, Carrier: bt}
		for _, el := range v.Elems {
			p.Elems = append(p.Elems, l.expr(el))
		}
		out.Payload = p
	case *ast.LocStringLitExpr:
		out.Kind = ir.ExprLocString
		p := &ir.LocStringPayload{Text: l.expr(v.Text)}
		if v.Args != nil {
			p.Args = l.expr(v.Args)
		}
		out.Payload = p
	case *ast.AnonFuncExpr:
		out.Kind = ir.ExprAnonFunc
		out.Payload = &ir.AnonFuncPayload{Func: l.anonFunc(v)}
	case *ast.ParenExpr:
		return l.expr(v.Value)
	default:
		l.diag(contract.RuleLowerUnsupported, e.Span(), "unsupported expression %T", e)
		out.Kind = ir.ExprLiteral
		out.Payload = &ir.LiteralPayload{}
	}
	return out
}

func (l *lowerer) callExpr(refNode ast.Node, callee ast.Expr, args []ast.Expr) *ir.Expr {
	e := &ir.Expr{Kind: ir.ExprCall, Span: refNode.Span()}
	if ref, ok := l.res.Refs[refNode]; ok {
		e.Ref = ref
		e.HasRef = true
		if ref.Kind == sema.RefCall && ref.HasResult {
			e.Type = ir.TypeRefFromInfo(ref.Result)
			e.HasType = true
		}
	}
	if t, ok := l.typeOf(asExpr(refNode)); ok {
		e.Type = t
		e.HasType = true
	}
	p := &ir.CallPayload{Callee: l.expr(callee)}
	for _, a := range args {
		p.Args = append(p.Args, l.expr(a))
	}
	// Pad omitted trailing parameters with their declared defaults
	// (V1 binding_calls candidate building): stock callers always
	// carry the full parameter list.
	if ref, ok := l.res.Refs[refNode]; ok && ref.Kind == sema.RefCall && ref.Sig != nil && len(p.Args) < len(ref.Sig.Params) {
		for _, prm := range ref.Sig.Params[len(p.Args):] {
			if prm.Out || prm.Default == nil {
				break
			}
			def := l.expr(prm.Default)
			if def != nil && !def.HasType {
				def.Type = l.classify(prm.Type)
				def.HasType = true
			}
			p.Args = append(p.Args, def)
		}
	}
	e.Payload = p
	return e
}

func asExpr(n ast.Node) ast.Expr {
	if e, ok := n.(ast.Expr); ok {
		return e
	}
	return nil
}

func (l *lowerer) anonFunc(v *ast.AnonFuncExpr) *ir.Func {
	fr := newFrame()
	params, result := l.sigParams(v.Sig, fr)
	out := &ir.Func{Name: "", Async: v.Async, Params: params, Result: result, Span: v.Span_}
	if v.Body != nil {
		out.Body = l.block(v.Body, fr, false)
	}
	return out
}
