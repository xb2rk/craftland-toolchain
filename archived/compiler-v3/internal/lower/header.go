package lower

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
)

func (l *lowerer) header(d ast.Decl) (ir.HeaderDecl, bool) {
	out := ir.HeaderDecl{Span: d.Span()}
	mark := func(kind ir.HeaderKind, name string) {
		out.Kind = kind
		out.Name = name
	}
	switch v := d.(type) {
	case *ast.TupleDecl:
		mark(ir.HeaderTuple, v.Name.Type.Name)
		for i := range v.Fields {
			out.Fields = append(out.Fields, l.field(&v.Fields[i]))
		}
	case *ast.ComponentDecl:
		mark(ir.HeaderComponent, v.Name.Type.Name)
		out.Modifier = v.Modifier
		for i := range v.Fields {
			out.Fields = append(out.Fields, l.field(&v.Fields[i]))
		}
	case *ast.EnumDecl:
		mark(ir.HeaderEnum, v.Name.Type.Name)
		for _, m := range v.Members {
			em := ir.EnumMemberIR{Name: m.Name, Span: m.Span_}
			if m.Value != nil {
				em.Value = l.expr(m.Value)
			}
			out.Members = append(out.Members, em)
		}
	case *ast.DefineTypeDecl:
		mark(ir.HeaderDefine, v.Name.Name)
		out.Domain = l.classifyPtr(v.Domain)
	case *ast.DefineFuncPointDecl:
		mark(ir.HeaderFuncPoint, v.Name.Name)
		out.Async = v.Async
		params, result := l.sigParams(v.Sig, nil)
		out.Funcs = []ir.Func{{Name: v.Name.Name, Async: v.Async, Params: params, Result: result, Span: v.Span_}}
	case *ast.AliasDecl:
		mark(ir.HeaderAlias, v.Name)
		if leaf, ok := v.Type.(*ast.AliasTypeExpr); ok {
			out.Domain = l.classifyPtr(&leaf.Type)
		}
	case *ast.FuncHeaderDecl:
		mark(ir.HeaderFunc, v.Name)
		out.Async = v.Async
		params, result := l.sigParams(v.Sig, nil)
		out.Funcs = []ir.Func{{Name: v.Name, NameSpan: v.NameSpan, Async: v.Async, Params: params, Result: result, Span: v.Span_}}
	case *ast.EventHeaderDecl:
		mark(ir.HeaderEvent, v.Name)
		for _, p := range v.Params {
			out.Params = append(out.Params, ir.Param{
				Name: p.Name, NameSpan: p.NameSpan, Type: l.classify(p.Type), Slot: -1, Span: p.Span_,
			})
		}
	case *ast.DeclareGraphDecl:
		mark(ir.HeaderDeclareGraph, v.Name)
		out.Static = v.Static
		g := &ir.Graph{Name: v.Name, Static: v.Static, Span: v.Span_}
		for _, m := range v.Body {
			switch mm := m.(type) {
			case *ast.DeclarePropDecl:
				fd := &ast.FieldDecl{Name: mm.Name, NameSpan: mm.NameSpan, Type: &mm.Type, Span_: mm.Span_}
				g.Fields = append(g.Fields, l.field(fd))
			case *ast.DeclareFuncDecl:
				params, result := l.sigParams(mm.Sig, nil)
				g.Funcs = append(g.Funcs, ir.Func{Name: mm.Name, NameSpan: mm.NameSpan, Async: mm.Async, Params: params, Result: result, Span: mm.Span_})
			default:
				l.diag(contract.RuleLowerUnsupported, m.Span(), "unsupported declare member %T", m)
			}
		}
		out.Graph = g
	default:
		l.diag(contract.RuleLowerUnsupported, d.Span(), "unsupported header decl %T", d)
		return out, false
	}
	out.Module = l.info.Module
	// Attach the registry identity so emit can index decls (tuple
	// fields etc.) by the same SymbolID sema put on TypeRefs.
	kindByHeader := map[ir.HeaderKind]sema.Kind{
		ir.HeaderTuple: sema.KindTuple, ir.HeaderComponent: sema.KindComponent,
		ir.HeaderEnum: sema.KindEnum, ir.HeaderDefine: sema.KindType,
		ir.HeaderFuncPoint: sema.KindType, ir.HeaderFunc: sema.KindFunc,
		ir.HeaderEvent: sema.KindEvent, ir.HeaderAlias: sema.KindAlias,
	}
	if k, ok := kindByHeader[out.Kind]; ok {
		if sym, ok2 := l.ix.Lookup(sema.SymbolID{
			Tier: sema.TierProject, Module: l.info.Module, Kind: k, Name: out.Name,
		}); ok2 && sym != nil {
			out.SymbolID = sym.ID
			out.HasSymbol = true
		}
	}
	return out, true
}
