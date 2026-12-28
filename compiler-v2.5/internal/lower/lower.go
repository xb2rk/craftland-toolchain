package lower

import (
	"fmt"
	"strings"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/frontend/ast"
	"craftland/compiler-v2.5/internal/ir"
	"craftland/compiler-v2.5/internal/sema"
	"craftland/compiler-v2.5/internal/source"
)

// Result is the typed lowering output.
type Result struct {
	Program     ir.Program
	Diagnostics []contract.Diagnostic
}

type builder struct {
	res        *sema.CheckResult
	diags      []contract.Diagnostic
	curFileID  contract.FileID // registry-local ID of the module being lowered
	curOrigID  contract.FileID
}

// Lower lowers parsed+checked project files to IR.
// It consumes sema facts and does not read files or resolve names.
func Lower(res *sema.CheckResult, files []source.File) Result {
	b := &builder{res: res}
	out := Result{}
	for _, f := range files {
		var p *ast.File
		if res != nil && res.Index != nil {
			p, _ = res.Index.ParsedByOrig(f.ID)
		}
		if p == nil {
			continue
		}
		mod := ir.Module{FileID: f.ID, Path: f.Path}
		b.curOrigID = f.ID
		b.curFileID = 0
		if res != nil && res.Index != nil {
			if fi, ok := res.Index.FileByOrig(f.ID); ok {
				b.curFileID = fi.ID
				for _, imp := range fi.Imports {
					mod.Imports = append(mod.Imports, imp.Module)
				}
			}
		}
		switch p.Kind {
		case ast.GraphFileKind:
			mod.Kind = ir.ModuleGraph
			if p.Graph != nil {
				mod.Graph = b.lowerGraph(p.Graph)
			}
		case ast.HeaderFileKind:
			mod.Kind = ir.ModuleHeader
		}
		mod.Header = b.lowerHeaderDecls(p.HeaderDecls)
		out.Program.Modules = append(out.Program.Modules, mod)
	}
	out.Diagnostics = b.diags
	return out
}

func (b *builder) lowerGraph(g *ast.GraphDecl) *ir.Graph {
	out := &ir.Graph{Name: g.Name, Static: g.Static}
	for _, d := range g.Decorators {
		if d.Kind == ast.DecoratorCustom && d.Name == "platform_client" {
			out.PlatformClient = true
		}
	}
	for _, d := range g.Body {
		switch v := d.(type) {
		case *ast.FieldDecl:
			out.Vars = append(out.Vars, b.lowerField(v))
		case *ast.FuncDecl:
			out.Funcs = append(out.Funcs, b.lowerFunc(v))
		case *ast.EventListenerDecl:
			out.Events = append(out.Events, b.lowerEvent(v))
		default:
			b.diag(contract.RuleLowerUnsupported, d.Span(), "unsupported graph declaration %T", d)
		}
	}
	return out
}

func (b *builder) lowerField(f *ast.FieldDecl) ir.VarDecl {
	v := ir.VarDecl{Name: f.Name, NameSpan: f.NameSpan}
	if f.Type != nil {
		v.Type = b.classifyType(*f.Type)
	} else if f.Init != nil {
		// Inferred field type comes from the sema-resolved init type
		// (storage f3 needs it even though the source omits the type).
		v.Type = b.exprType(f.Init)
	}
	if f.Init != nil {
		ex := b.lowerExpr(f.Init)
		v.Init = &ex
	}
	return v
}

func (b *builder) lowerFunc(f *ast.FuncDecl) ir.Func {
	fn := ir.Func{Name: f.Name, NameSpan: f.NameSpan, Async: f.Async, Span: f.Span_}
	fn.Params = b.lowerSigParams(f.Sig.Params)
	if f.Sig.Result != nil {
		t := b.classifyType(*f.Sig.Result)
		fn.Result = &t
	}
	if f.Body != nil {
		fn.Body = b.lowerBlock(f.Body)
	}
	return fn
}

func (b *builder) lowerEvent(e *ast.EventListenerDecl) ir.EventListener {
	ev := ir.EventListener{Segments: append([]string{}, e.Segments...), NameSpan: e.NameSpan}
	// Bake the header event's wire ID when it resolves through the
	// mirror/editor tables (project events go through the allocator).
	// The graph's own listener symbol (Owner set, no ID) must not win,
	// so scan for ownerless event declarations carrying an ID.
	if b.res != nil && b.res.Index != nil {
		joined := strings.Join(e.Segments, ".")
		last := e.Segments[len(e.Segments)-1]
		for _, s := range b.res.Index.Symbols() {
			if s.ID.Kind != sema.KindEvent || s.ID.Owner != "" {
				continue
			}
			if s.ID.Name != joined && s.ID.Name != last {
				continue
			}
			if s.HasWireID && s.WireID != 0 {
				ev.EventID, ev.HasEventID = uint64(s.WireID), true
				break
			}
			if s.EditorID != 0 {
				ev.EventID, ev.HasEventID = uint64(s.EditorID), true
				break
			}
		}
	}
	ev.Params = b.lowerEventParams(e.Params)
	if e.Body != nil {
		ev.Body = b.lowerBlock(e.Body)
	}
	return ev
}

func (b *builder) lowerSigParams(params []ast.ParamWithOut) []ir.Param {
	out := make([]ir.Param, 0, len(params))
	for _, p := range params {
		out = append(out, ir.Param{Name: p.Name, NameSpan: p.NameSpan, Type: b.classifyType(p.Type), Out: p.Out})
	}
	return out
}

func (b *builder) lowerEventParams(params []ast.Param) []ir.Param {
	out := make([]ir.Param, 0, len(params))
	for _, p := range params {
		out = append(out, ir.Param{Name: p.Name, NameSpan: p.NameSpan, Type: b.classifyType(p.Type)})
	}
	return out
}

// lowerHeaderDecls bakes header declarations into IR for assembly
// emission (TP-F). Types are classified in this module's context.
func (b *builder) lowerHeaderDecls(decls []ast.Decl) []ir.HeaderDecl {
	if len(decls) == 0 {
		return nil
	}
	var out []ir.HeaderDecl
	for _, d := range decls {
		switch v := d.(type) {
		case *ast.DefineTypeDecl:
			hd := ir.HeaderDecl{Kind: ir.HeaderType, Name: v.Name.Name, NameSpan: v.Name.Span_}
			if v.Domain != nil {
				t := b.classifyType(*v.Domain)
				hd.Target = &t
			}
			out = append(out, hd)
		case *ast.DefineFuncPointDecl:
			hd := ir.HeaderDecl{Kind: ir.HeaderFuncPoint, Name: v.Name.Name, NameSpan: v.Name.Span_}
			hd.Params = b.lowerSigParams(v.Sig.Params)
			if v.Sig.Result != nil {
				t := b.classifyType(*v.Sig.Result)
				hd.Target = &t
			}
			out = append(out, hd)
		case *ast.AliasDecl:
			hd := ir.HeaderDecl{Kind: ir.HeaderAlias, Name: v.Name, NameSpan: v.Span_}
			if leaf, ok := v.Type.(*ast.AliasTypeExpr); ok {
				t := b.classifyType(leaf.Type)
				hd.Target = &t
			}
			out = append(out, hd)
		case *ast.EnumDecl:
			hd := ir.HeaderDecl{Kind: ir.HeaderEnum, Name: v.Name.Type.Name, NameSpan: v.Name.Span_, Partial: v.Partial}
			for _, dec := range v.Decorators {
				if dec.Kind == ast.DecoratorElement && dec.Type != nil {
					t := b.classifyType(*dec.Type)
					hd.ElemType = &t
				}
			}
			for _, m := range v.Members {
				mem := ir.EnumMemberIR{Name: m.Name, NameSpan: m.Span_}
				if m.Value != nil {
					ex := b.lowerExpr(m.Value)
					mem.Value = &ex
				}
				hd.Members = append(hd.Members, mem)
			}
			out = append(out, hd)
		case *ast.TupleDecl:
			hd := ir.HeaderDecl{Kind: ir.HeaderTuple, Name: v.Name.Type.Name, NameSpan: v.Name.Span_}
			for _, f := range v.Fields {
				hd.Fields = append(hd.Fields, b.lowerHeaderField(f))
			}
			out = append(out, hd)
		case *ast.ComponentDecl:
			hd := ir.HeaderDecl{Kind: ir.HeaderComponent, Name: v.Name.Type.Name, NameSpan: v.Name.Span_, Abstract: v.Modifier == "abstract", Partial: v.Modifier == "partial"}
			for _, dec := range v.Decorators {
				if dec.Kind == ast.DecoratorCombine {
					for _, bt := range dec.Types {
						hd.Bases = append(hd.Bases, bt.Type.Name)
					}
				}
				if dec.Kind == ast.DecoratorBridging && dec.Type != nil {
					hd.Bases = append(hd.Bases, dec.Type.Type.Name)
				}
			}
			for _, f := range v.Fields {
				hd.Fields = append(hd.Fields, b.lowerHeaderField(f))
			}
			out = append(out, hd)
		case *ast.EventHeaderDecl:
			hd := ir.HeaderDecl{Kind: ir.HeaderEvent, Name: v.Name, NameSpan: v.Span_}
			hd.Params = b.lowerEventParams(v.Params)
			out = append(out, hd)
		default:
			b.diag(contract.RuleLowerUnsupported, d.Span(), "unsupported header declaration %T", d)
		}
	}
	return out
}

func (b *builder) lowerHeaderField(f ast.FieldDecl) ir.HeaderField {
	hf := ir.HeaderField{Name: f.Name, NameSpan: f.NameSpan}
	if f.Type != nil {
		hf.Type = b.classifyType(*f.Type)
	}
	if f.Init != nil {
		ex := b.lowerExpr(f.Init)
		hf.Init = &ex
	}
	for _, dec := range f.Decorators {
		if dec.Kind == ast.DecoratorReadOnly {
			hf.ReadOnly = true
		}
	}
	return hf
}

func (b *builder) lowerBlock(block *ast.BlockStmt) []ir.Stmt {
	if block == nil {
		return nil
	}
	out := make([]ir.Stmt, 0, len(block.Stmts))
	for _, s := range block.Stmts {
		out = append(out, b.lowerStmt(s))
	}
	return out
}

func (b *builder) lowerStmt(s ast.Stmt) ir.Stmt {
	switch v := s.(type) {
	case *ast.VarDeclStmt:
		return b.lowerVarDeclStmt(v)
	case *ast.AssignStmt:
		if v.Op == ast.AssignOpEq {
			return ir.Stmt{Kind: ir.StmtAssign, Span: v.Span_, Assign: &ir.AssignStmt{Target: b.lowerExpr(v.Target), Value: b.lowerExpr(v.Value)}}
		}
		return ir.Stmt{Kind: ir.StmtCompoundAssign, Span: v.Span_, Compound: &ir.CompoundAssignStmt{Op: v.Op, Target: b.lowerExpr(v.Target), Value: b.lowerExpr(v.Value)}}
	case *ast.SelfModifyStmt:
		return ir.Stmt{Kind: ir.StmtIncDec, Span: v.Span_, IncDec: &ir.IncDecStmt{Inc: v.Inc, Target: b.lowerExpr(v.Target)}}
	case *ast.FuncPointAssignStmt:
		return ir.Stmt{Kind: ir.StmtFuncPointAssign, Span: v.Span_, FuncAssign: &ir.FuncPointAssignStmt{Target: b.lowerExpr(v.Target), Value: b.lowerAnonFunc(v.Value)}}
	case *ast.ReturnStmt:
		rs := &ir.ReturnStmt{}
		if v.Value != nil {
			ex := b.lowerExpr(v.Value)
			rs.Value = &ex
		}
		return ir.Stmt{Kind: ir.StmtReturn, Span: v.Span_, Return: rs}
	case *ast.IfStmt:
		return b.lowerIf(v)
	case *ast.ForStmt:
		return b.lowerFor(v)
	case *ast.WhileStmt:
		return ir.Stmt{Kind: ir.StmtWhile, Span: v.Span_, While: &ir.WhileStmt{Cond: b.lowerExpr(v.Cond), Body: b.lowerBlock(v.Body)}}
	case *ast.SwitchStmt:
		return b.lowerSwitch(v)
	case *ast.BlockStmt:
		return ir.Stmt{Kind: ir.StmtBlock, Span: v.Span_, Block: b.lowerBlock(v)}
	case *ast.ExprStmt:
		ex := b.lowerExpr(v.Expr)
		return ir.Stmt{Kind: ir.StmtExpr, Span: v.Span_, Expr: &ex}
	case *ast.CallStmt:
		ce := b.lowerCallParts(v, v.Callee, v.Args, lowerCallMode(v.Kind))
		return ir.Stmt{Kind: ir.StmtCall, Span: v.Span_, Call: &ce}
	case *ast.BreakStmt:
		return ir.Stmt{Kind: ir.StmtBreak, Span: v.Span_}
	case *ast.ContinueStmt:
		return ir.Stmt{Kind: ir.StmtContinue, Span: v.Span_}
	default:
		b.diag(contract.RuleLowerUnsupported, s.Span(), "unsupported statement %T", s)
		return ir.Stmt{Kind: ir.StmtInvalid, Span: s.Span()}
	}
}

func (b *builder) lowerVarDeclStmt(s *ast.VarDeclStmt) ir.Stmt {
	decl := ir.VarDecl{Name: s.Decl.Name, NameSpan: s.Decl.NameSpan}
	if s.Decl.Type != nil {
		decl.Type = b.classifyType(*s.Decl.Type)
	} else if s.Decl.Init != nil {
		// Inferred local type (DefLocalVar storage operand needs it).
		decl.Type = b.exprType(s.Decl.Init)
	}
	if s.Decl.Init != nil {
		ex := b.lowerExpr(s.Decl.Init)
		decl.Init = &ex
	}
	return ir.Stmt{Kind: ir.StmtVar, Span: s.Span_, Var: &decl}
}

func (b *builder) lowerIf(s *ast.IfStmt) ir.Stmt {
	out := &ir.IfStmt{Cond: b.lowerExpr(s.Cond), Then: b.lowerBlock(s.Then)}
	if s.Else != nil {
		out.Else = b.lowerElse(s.Else)
	}
	return ir.Stmt{Kind: ir.StmtIf, Span: s.Span_, If: out}
}

func (b *builder) lowerElse(s ast.Stmt) []ir.Stmt {
	switch v := s.(type) {
	case *ast.BlockStmt:
		return b.lowerBlock(v)
	case *ast.IfStmt:
		return []ir.Stmt{b.lowerIf(v)}
	default:
		return []ir.Stmt{b.lowerStmt(s)}
	}
}

func (b *builder) lowerFor(s *ast.ForStmt) ir.Stmt {
	out := &ir.ForStmt{Body: b.lowerBlock(s.Body)}
	if s.Range != nil {
		out.Range = &ir.RangeFor{Key: s.Range.Key, KeySpan: s.Range.KeySpan, Value: s.Range.Value, ValSpan: s.Range.ValSpan, Expr: b.lowerExpr(s.Range.Expr)}
	}
	if s.Clause != nil {
		cl := &ir.NumericFor{Var: s.Clause.Var, VarSpan: s.Clause.VarSpan, Start: b.lowerExpr(s.Clause.Start), End: b.lowerExpr(s.Clause.End)}
		if s.Clause.Step != nil {
			st := b.lowerExpr(s.Clause.Step)
			cl.Step = &st
		}
		out.Clause = cl
	}
	return ir.Stmt{Kind: ir.StmtFor, Span: s.Span_, For: out}
}

func (b *builder) lowerSwitch(s *ast.SwitchStmt) ir.Stmt {
	out := &ir.SwitchStmt{Subject: b.lowerExpr(s.Subject)}
	for _, c := range s.Clauses {
		cc := ir.SwitchCase{}
		if c.Value != nil {
			v := b.lowerExpr(c.Value)
			cc.Value = &v
		}
		for _, st := range c.Body {
			cc.Body = append(cc.Body, b.lowerStmt(st))
		}
		out.Cases = append(out.Cases, cc)
	}
	return ir.Stmt{Kind: ir.StmtSwitch, Span: s.Span_, Switch: out}
}

func (b *builder) lowerAnonFunc(fn *ast.AnonFuncExpr) ir.FuncPointValue {
	if fn == nil {
		return ir.FuncPointValue{}
	}
	out := ir.FuncPointValue{Async: fn.Async, Params: b.lowerSigParams(fn.Sig.Params), Span: fn.Span_}
	if fn.Sig.Result != nil {
		t := b.classifyType(*fn.Sig.Result)
		out.Result = &t
	}
	if fn.Body != nil {
		out.Body = b.lowerBlock(fn.Body)
	}
	return out
}

func (b *builder) lowerExpr(e ast.Expr) ir.Expr {
	if e == nil {
		return ir.Expr{Kind: ir.ExprInvalid}
	}
	out := ir.Expr{Span: e.Span(), Type: b.exprType(e)}
	switch v := e.(type) {
	case *ast.LiteralExpr:
		out.Kind = ir.ExprLiteral
		out.Literal = &ir.LiteralExpr{Kind: lowerLiteralKind(v.Kind), Text: v.Text, Neg: v.Neg}
	case *ast.IdentExpr:
		out.Kind = ir.ExprIdent
		out.Ident = &ir.IdentExpr{Name: v.Name}
		if f := b.memberFactOf(v); f != nil {
			out.Ident.Fact = f
		}
	case *ast.EntityRefExpr:
		out.Kind = ir.ExprEntityRef
		out.Entity = &ir.EntityRefExpr{Global: v.Global}
	case *ast.MemberExpr:
		out.Kind = ir.ExprMember
		out.Member = &ir.MemberExpr{Object: b.lowerExpr(v.Object), Name: v.Name, NameSpan: v.NameSpan, DotSpan: v.DotSpan}
		out.Member.Fact = b.memberFactOf(v)
	case *ast.IndexExpr:
		out.Kind = ir.ExprIndex
		out.Index = &ir.IndexExpr{Object: b.lowerExpr(v.Object), Index: b.lowerExpr(v.Index)}
	case *ast.CallExpr:
		out.Kind = ir.ExprCall
		c := b.lowerCallParts(v, v.Callee, v.Args, ir.CallPlain)
		out.Call = &c
	case *ast.UnaryExpr:
		out.Kind = ir.ExprUnary
		out.Unary = &ir.UnaryExpr{Op: v.Op, Expr: b.lowerExpr(v.Value)}
	case *ast.BinaryExpr:
		out.Kind = ir.ExprBinary
		out.Binary = &ir.BinaryExpr{Op: v.Op, Left: b.lowerExpr(v.Left), Right: b.lowerExpr(v.Right)}
	case *ast.CastExpr:
		out.Kind = ir.ExprCast
		out.Cast = &ir.CastExpr{Type: b.classifyType(v.Type), Value: b.lowerExpr(v.Value)}
	case *ast.TypeofExpr:
		out.Kind = ir.ExprTypeof
		out.Typeof = &ir.TypeofExpr{Type: b.classifyType(v.Type)}
	case *ast.ListLitExpr:
		out.Kind = ir.ExprList
		le := &ir.ListExpr{}
		if v.Type != nil {
			t := b.classifyType(*v.Type)
			le.ElemType = &t
		}
		for _, el := range v.Elems {
			le.Elems = append(le.Elems, b.lowerExpr(el))
		}
		out.List = le
	case *ast.MapLitExpr:
		out.Kind = ir.ExprMap
		me := &ir.MapExpr{}
		if v.Type != nil {
			t := b.classifyType(*v.Type)
			if len(t.Args) > 0 {
				k := t.Args[0]
				me.KeyType = &k
			}
			if len(t.Args) > 1 {
				vt := t.Args[1]
				me.ValType = &vt
			}
		}
		for _, it := range v.Items {
			me.Items = append(me.Items, ir.MapEntry{Key: b.lowerExpr(it.Key), Value: b.lowerExpr(it.Value)})
		}
		out.Map = me
	case *ast.TupleLitExpr:
		out.Kind = ir.ExprTuple
		te := &ir.TupleExpr{Qualifier: v.Qualifier, TypeName: v.Name}
		// Order fields by tuple declaration and bake defaults
		// (V1 bindTupleLiteral, tuple_fields.go:57-104).
		overrides := map[string]ir.Expr{}
		for _, f := range v.Fields {
			overrides[f.Name] = b.lowerExpr(f.Value)
		}
		var declFields []sema.TupleFieldInfo
		if b.res != nil && b.res.Index != nil && b.res.ExprTypes != nil {
			if ti, ok := b.res.ExprTypes[v]; ok && ti.Symbol != nil {
				declFields = b.res.Index.TupleFields(ti.Symbol)
			}
		}
		if len(declFields) > 0 {
			for _, df := range declFields {
				tf := ir.TupleField{Name: df.Name, Type: lowerSemaType(df.Type)}
				if val, ok := overrides[df.Name]; ok {
					tf.Value, tf.HasValue = val, true
					delete(overrides, df.Name)
				} else if df.Default != nil {
					tf.Value, tf.HasValue = b.lowerExpr(df.Default), true
				}
				te.Fields = append(te.Fields, tf)
			}
			// Unknown names were already diagnosed by sema; keep any
			// leftovers in source order rather than dropping silently.
			for _, f := range v.Fields {
				if val, ok := overrides[f.Name]; ok {
					te.Fields = append(te.Fields, ir.TupleField{Name: f.Name, Value: val, HasValue: true})
				}
			}
		} else {
			for _, f := range v.Fields {
				te.Fields = append(te.Fields, ir.TupleField{Name: f.Name, Value: overrides[f.Name], HasValue: true})
			}
		}
		out.Tuple = te
	case *ast.VectorLitExpr:
		out.Kind = ir.ExprVector
		ve := &ir.VectorExpr{Head: v.Head}
		for _, el := range v.Elems {
			ve.Elems = append(ve.Elems, b.lowerExpr(el))
		}
		out.Vector = ve
	case *ast.ParenExpr:
		out.Kind = ir.ExprParen
		inner := b.lowerExpr(v.Value)
		out.Inner = &inner
	case *ast.OutVarArgExpr:
		out.Kind = ir.ExprOutVar
		out.OutVar = &ir.OutVarExpr{Name: v.Name, NameSpan: v.NameSpan}
	case *ast.GenericPostfixExpr:
		out.Kind = ir.ExprGenericPostfix
		gp := &ir.GenericPostfixExpr{Object: b.lowerExpr(v.Object)}
		for _, a := range v.Args {
			gp.Args = append(gp.Args, b.classifyType(a))
		}
		out.Generic = gp
	case *ast.IdentLiteralExpr:
		out.Kind = ir.ExprIdentLiteral
		out.IdentLit = &ir.IdentLiteralExpr{Type: b.classifyType(v.Type), Name: v.Name}
		if b.res != nil && b.res.MemberFacts != nil {
			if f, ok := b.res.MemberFacts[v]; ok && f.Kind == sema.MemberFactEnum {
				out.IdentLit.Value = f.EnumText
				out.IdentLit.IsString = f.EnumString
				out.IdentLit.Boxed = f.EnumBoxed
				out.IdentLit.HasValue = true
			}
		}
	case *ast.LocStringLitExpr:
		out.Kind = ir.ExprLocString
		ls := &ir.LocStringExpr{Text: b.lowerExpr(v.Text)}
		if v.Args != nil {
			for _, a := range v.Args.Elems {
				ls.Args = append(ls.Args, b.lowerExpr(a))
			}
		}
		out.LocString = ls
	case *ast.AnonFuncExpr:
		out.Kind = ir.ExprAnonFunc
		fn := b.lowerAnonFunc(v)
		out.AnonFunc = &fn
	default:
		b.diag(contract.RuleLowerUnsupported, e.Span(), "unsupported expression %T", e)
	}
	return out
}

// memberFactOf converts a sema MemberFact for node into IR form.
func (b *builder) memberFactOf(node ast.Node) *ir.MemberFact {
	if b.res == nil || b.res.MemberFacts == nil {
		return nil
	}
	f, ok := b.res.MemberFacts[node]
	if !ok {
		return nil
	}
	return &ir.MemberFact{
		Kind:        ir.MemberFactKind(f.Kind),
		EnumType:    f.EnumType,
		EnumText:    f.EnumText,
		EnumString:  f.EnumString,
		EnumBoxed:   f.EnumBoxed,
		Component:   f.Component,
		ID:          f.ID,
		HasID:       f.HasID,
		Graph:       f.Graph,
		GraphModule: f.GraphModule,
		FieldSpan:   f.FieldSpan,
		Slot:        f.Slot,
	}
}

func (b *builder) lowerCallParts(node ast.Node, callee ast.Expr, args []ast.Expr, mode ir.CallMode) ir.CallExpr {
	ce := ir.CallExpr{Callee: b.lowerExpr(callee), Mode: mode}
	for _, a := range args {
		ce.Args = append(ce.Args, b.lowerExpr(a))
	}
	if b.res != nil && b.res.Calls != nil {
		if fact, ok := b.res.Calls[node]; ok {
			if fact.HasTarget {
				ce.HasTarget = true
				ce.Target = ir.SymbolID{Module: fact.Target.Module, Owner: fact.Target.Owner, Name: fact.Target.Name, Kind: uint8(fact.Target.Kind), Tier: uint8(fact.Target.Tier)}
				if b.res.Index != nil {
					if sym, ok := b.res.Index.Lookup(fact.Target); ok {
						ce.TargetSpan = sema.NameSpanOf(sym)
					}
				}
			}
			if fact.Sig != nil && fact.Sig.Result != nil {
				rt := b.classifyType(*fact.Sig.Result)
				ce.Result = &rt
			}
		}
	}
	return ce
}

func lowerCallMode(k ast.CallKind) ir.CallMode {
	switch k {
	case ast.CallStart:
		return ir.CallStart
	case ast.CallWait:
		return ir.CallWait
	default:
		return ir.CallPlain
	}
}

func (b *builder) exprType(e ast.Expr) ir.TypeRef {
	if b.res == nil || b.res.ExprTypes == nil {
		return ir.TypeRef{}
	}
	t, ok := b.res.ExprTypes[e]
	if !ok {
		return ir.TypeRef{}
	}
	return lowerSemaType(t)
}

func lowerSemaType(t sema.TypeInfo) ir.TypeRef {
	out := ir.TypeRef{Name: t.Name, Builtin: t.Builtin, Family: t.Family}
	out.Kind = lowerTypeClass(t.Class)
	if t.Symbol != nil {
		out.Origin = ir.OriginKind(t.Symbol.ID.Kind)
	}
	for _, a := range t.Args {
		out.Args = append(out.Args, lowerSemaType(a))
	}
	return out
}

// classifyType resolves a domain type through sema in the current
// module's file context (facts frozen into IR); falls back to the
// syntactic shape only for hermetic inputs without an index.
func (b *builder) classifyType(dt ast.DomainType) ir.TypeRef {
	if b.res != nil && b.res.Index != nil && b.curFileID != 0 {
		out := lowerSemaType(b.res.Index.Classify(b.curFileID, dt))
		// classifyAlias unwraps single-leaf aliases and loses the
		// origin kind; storage rules key on alias-ness, so restore it
		// from direct resolution for named types.
		if dt.Type.Kind == ast.TypeNamed {
			if res := b.res.Index.ResolveType(b.curFileID, dt.Qualifier, dt.Type.Name); res.Found && res.Symbol != nil {
				out.Origin = ir.OriginKind(res.Symbol.ID.Kind)
			}
		}
		return out
	}
	return lowerDomainType(dt)
}

func lowerTypeClass(c sema.TypeClass) ast.TypeKind {
	switch c {
	case sema.ClassScalar:
		return ast.TypeReserved
	case sema.ClassGeneric:
		return ast.TypeGeneric
	case sema.ClassFunc:
		return ast.TypeFunc
	default:
		return ast.TypeNamed
	}
}

func lowerDomainType(dt ast.DomainType) ir.TypeRef {
	return lowerTypeRef(dt.Type)
}

func lowerTypeRef(t ast.TypeRef) ir.TypeRef {
	out := ir.TypeRef{Kind: t.Kind, Name: t.Name, Family: t.Family}
	// Builtin is not on ast.TypeRef; keep zero. Sema expr types carry Builtin.
	for _, a := range t.Args {
		out.Args = append(out.Args, lowerDomainType(a))
	}
	// Func type refs: keep name/kind; detailed signature lowering not needed for P6 skeleton.
	return out
}

func lowerLiteralKind(k ast.LiteralKind) ir.LiteralKind {
	switch k {
	case ast.LitInt:
		return ir.LitInt
	case ast.LitFloat:
		return ir.LitFloat
	case ast.LitString:
		return ir.LitString
	case ast.LitBool:
		return ir.LitBool
	case ast.LitNil:
		return ir.LitNil
	case ast.LitColor:
		return ir.LitColor
	default:
		return ir.LitInvalid
	}
}

func (b *builder) diag(rule contract.RuleID, span contract.Span, format string, args ...any) {
	b.diags = append(b.diags, contract.Diagnostic{Rule: rule, Severity: contract.SeverityError, Phase: contract.PhaseLower, Span: span, Message: fmt.Sprintf(format, args...)})
}
