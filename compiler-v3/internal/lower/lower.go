// Package lower copies sema's resolutions into IR. It walks the
// parsed AST and the typed CheckResult (Refs, ExprTypes) only: it
// never resolves names (archguard forbids Resolve* calls here).
// Classify is used solely for declaration types (signatures, cast
// targets, header fields) — copying sema's own type model, not a
// second resolution pass over bodies.
package lower

import (
	"fmt"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
)

// LowerProject lowers every project file in the sema index to IR.
// Files are returned in index order. Diagnostics carry
// lower.unsupported for AST forms with no IR mapping (must be empty
// on stock-valid corpus).
func LowerProject(res *sema.CheckResult) ([]*ir.File, []contract.Diagnostic) {
	if res == nil || res.Index == nil {
		return nil, []contract.Diagnostic{{
			Rule: contract.RuleLowerInvariant, Severity: contract.SeverityError,
			Phase: contract.PhaseLower, Message: "lower: nil check result",
		}}
	}
	l := &lowerer{ix: res.Index, res: res}
	var out []*ir.File
	for _, info := range res.Index.Files() {
		if info.Tier != sema.TierProject || info.Parsed == nil {
			continue
		}
		l.fileID = info.ID
		l.info = info
		out = append(out, l.file(info))
	}
	return out, l.diags
}

type lowerer struct {
	ix     *sema.Index
	res    *sema.CheckResult
	diags  []contract.Diagnostic
	fileID contract.FileID
	info   *sema.FileInfo
	frame  *frame
}

// frame allocates local slots for one function activation. Slot
// numbering recycles on scope pop (V1 bindBlockFrom: sibling blocks
// reuse slot indices), matching the stock numbering emit expects.
type frame struct {
	scopes []map[string]int
	next   int
	saved  []int
}

func newFrame() *frame { return &frame{scopes: []map[string]int{{}}} }

func (f *frame) push() {
	f.saved = append(f.saved, f.next)
	f.scopes = append(f.scopes, map[string]int{})
}
func (f *frame) pop() {
	f.next = f.saved[len(f.saved)-1]
	f.saved = f.saved[:len(f.saved)-1]
	f.scopes = f.scopes[:len(f.scopes)-1]
}

// declare allocates a slot in the innermost scope (shadowing allowed).
func (f *frame) declare(name string) int {
	slot := f.next
	f.next++
	f.scopes[len(f.scopes)-1][name] = slot
	return slot
}

func (f *frame) lookup(name string) (int, bool) {
	for i := len(f.scopes) - 1; i >= 0; i-- {
		if s, ok := f.scopes[i][name]; ok {
			return s, true
		}
	}
	return 0, false
}

func (l *lowerer) diag(rule contract.RuleID, span contract.Span, format string, args ...any) {
	l.diags = append(l.diags, contract.Diagnostic{
		Rule: rule, Severity: contract.SeverityError, Phase: contract.PhaseLower,
		Span: span, Message: fmt.Sprintf(format, args...),
	})
}

func (l *lowerer) classify(dt ast.DomainType) ir.TypeRef {
	return ir.TypeRefFromInfo(l.ix.Classify(l.fileID, dt))
}

func (l *lowerer) classifyPtr(dt *ast.DomainType) *ir.TypeRef {
	if dt == nil {
		return nil
	}
	t := l.classify(*dt)
	return &t
}

// typeOf copies the sema-resolved type of e when recorded.
func (l *lowerer) typeOf(e ast.Expr) (ir.TypeRef, bool) {
	if l.res.ExprTypes == nil || e == nil {
		return ir.TypeRef{}, false
	}
	t, ok := l.res.ExprTypes[e]
	if !ok {
		return ir.TypeRef{}, false
	}
	return ir.TypeRefFromInfo(t), true
}

func (l *lowerer) file(info *sema.FileInfo) *ir.File {
	f := info.Parsed
	out := &ir.File{
		Path:   info.Path,
		FileID: info.ID,
		Kind:   f.Kind,
		Span:   f.Span_,
	}
	if out.Path == "" {
		out.Path = f.Path
	}
	l.frame = newFrame()
	if f.Kind == ast.GraphFileKind && f.Graph != nil {
		out.Graph = l.graph(f.Graph, info)
		return out
	}
	for _, d := range f.HeaderDecls {
		if h, ok := l.header(d); ok {
			out.Headers = append(out.Headers, h)
		}
	}
	l.frame = nil
	return out
}

func (l *lowerer) graph(g *ast.GraphDecl, info *sema.FileInfo) *ir.Graph {
	out := &ir.Graph{
		Name:           g.Name,
		Static:         g.Static,
		Module:         info.Module,
		Span:           g.Span_,
		PlatformClient: graphPlatformClient(g),
	}
	if sym, ok := l.ix.Lookup(sema.SymbolID{
		Tier: sema.TierProject, Module: info.Module, Kind: sema.KindGraph, Name: g.Name,
	}); ok && sym != nil {
		out.SymbolID = sym.ID
		out.HasSymbol = true
	}
	for _, elem := range g.Body {
		switch m := elem.(type) {
		case *ast.FieldDecl:
			out.Fields = append(out.Fields, l.field(m))
		case *ast.FuncDecl:
			out.Funcs = append(out.Funcs, l.funcDecl(m))
		case *ast.EventListenerDecl:
			out.Events = append(out.Events, l.eventListener(m, g.Name, info.Module))
		default:
			l.diag(contract.RuleLowerUnsupported, elem.Span(), "unsupported graph element %T", elem)
		}
	}
	return out
}

func (l *lowerer) field(fd *ast.FieldDecl) ir.Field {
	f := ir.Field{Name: fd.Name, NameSpan: fd.NameSpan, Span: fd.Span_}
	f.Type = l.classifyPtr(fd.Type)
	if fd.Init != nil {
		f.Init = l.expr(fd.Init)
	}
	return f
}

// sigParams converts signature params; when frame is non-nil it
// declares slots in order and lowers defaults inside that frame.
func (l *lowerer) sigParams(sig ast.Signature, fr *frame) ([]ir.Param, *ir.TypeRef) {
	var params []ir.Param
	saved := l.frame
	if fr != nil {
		l.frame = fr
	}
	for _, p := range sig.Params {
		ip := ir.Param{
			Name:     p.Name,
			NameSpan: p.NameSpan,
			Type:     l.classify(p.Type),
			Out:      p.Out,
			Slot:     -1,
			Span:     p.Span_,
		}
		if fr != nil {
			ip.Slot = fr.declare(p.Name)
		}
		if p.Default != nil {
			ip.Default = l.expr(p.Default)
		}
		params = append(params, ip)
	}
	l.frame = saved
	return params, l.classifyPtr(sig.Result)
}

func (l *lowerer) funcDecl(fd *ast.FuncDecl) ir.Func {
	fr := newFrame()
	params, result := l.sigParams(fd.Sig, fr)
	out := ir.Func{
		Name: fd.Name, NameSpan: fd.NameSpan, Async: fd.Async,
		Params: params, Result: result, Span: fd.Span_,
	}
	if fd.Body != nil {
		out.Body = l.block(fd.Body, fr, false)
	}
	return out
}

// graphPlatformClient reports the [platform_client] decorator
// (single boundary where this decorator spelling is read).
func graphPlatformClient(g *ast.GraphDecl) bool {
	for _, d := range g.Decorators {
		if d.Kind == ast.DecoratorCustom && d.Name == "platform_client" {
			return true
		}
	}
	return false
}

func (l *lowerer) eventListener(ev *ast.EventListenerDecl, graphName, module string) ir.EventListener {
	fr := newFrame()
	var params []ir.Param
	for _, p := range ev.Params {
		params = append(params, ir.Param{
			Name: p.Name, NameSpan: p.NameSpan, Type: l.classify(p.Type),
			Slot: fr.declare(p.Name), Span: p.Span_,
		})
	}
	out := ir.EventListener{
		Name: ev.Segments[len(ev.Segments)-1], Segments: ev.Segments,
		NameSpan: ev.NameSpan, Params: params, Span: ev.Span_,
	}
	// Attach the registry event identity (wire/editor ID when baked);
	// allocation of project events is emit's allocator adapter.
	if sym, ok := l.ix.Lookup(sema.SymbolID{
		Tier: sema.TierProject, Module: module, Kind: sema.KindEvent,
		Owner: graphName, Name: strings.Join(ev.Segments, "."),
	}); ok && sym != nil {
		if sym.HasWireID && sym.WireID != 0 {
			out.EventID, out.HasEventID = uint64(sym.WireID), true
		} else if sym.EditorID != 0 {
			out.EventID, out.HasEventID = uint64(sym.EditorID), true
		}
	}
	if ev.Body != nil {
		out.Body = l.block(ev.Body, fr, false)
	}
	return out
}

func (l *lowerer) block(b *ast.BlockStmt, fr *frame, newScope bool) *ir.Block {
	if b == nil {
		return nil
	}
	saved := l.frame
	l.frame = fr
	if newScope {
		fr.push()
	}
	out := &ir.Block{Span: b.Span_}
	for _, s := range b.Stmts {
		out.Stmts = append(out.Stmts, l.stmt(s))
	}
	if newScope {
		fr.pop()
	}
	l.frame = saved
	return out
}

func (l *lowerer) stmt(s ast.Stmt) *ir.Stmt {
	if s == nil {
		return nil
	}
	mk := func(kind ir.StmtKind, payload ir.StmtPayload) *ir.Stmt {
		return &ir.Stmt{Kind: kind, Span: s.Span(), Payload: payload}
	}
	switch v := s.(type) {
	case *ast.BlockStmt:
		return mk(ir.StmtBlock, &ir.BlockPayload{Block: l.block(v, l.frame, true)})
	case *ast.ExprStmt:
		return mk(ir.StmtExpr, &ir.ExprStmtPayload{Expr: l.expr(v.Expr)})
	case *ast.CallStmt:
		return mk(ir.StmtCall, &ir.CallStmtPayload{Call: l.callExpr(s, v.Callee, v.Args)})
	case *ast.VarDeclStmt:
		return l.varDecl(v)
	case *ast.AssignStmt:
		return mk(ir.StmtAssign, &ir.AssignPayload{Op: v.Op, Target: l.expr(v.Target), Value: l.expr(v.Value)})
	case *ast.FuncPointAssignStmt:
		return mk(ir.StmtFuncPointAssign, &ir.FuncPointAssignPayload{Target: l.expr(v.Target), Value: l.expr(v.Value)})
	case *ast.SelfModifyStmt:
		return mk(ir.StmtSelfModify, &ir.SelfModifyPayload{Target: l.expr(v.Target), Inc: v.Inc})
	case *ast.ReturnStmt:
		var val *ir.Expr
		if v.Value != nil {
			val = l.expr(v.Value)
		}
		return mk(ir.StmtReturn, &ir.ReturnPayload{Value: val})
	case *ast.IfStmt:
		p := &ir.IfPayload{Cond: l.expr(v.Cond), Then: l.block(v.Then, l.frame, true), ElseSpan: v.ElseSpan}
		if v.Else != nil {
			if eb, ok := v.Else.(*ast.BlockStmt); ok {
				p.Else = mk(ir.StmtBlock, &ir.BlockPayload{Block: l.block(eb, l.frame, true)})
				p.Else.Span = eb.Span_
			} else {
				p.Else = l.stmt(v.Else)
			}
		}
		return mk(ir.StmtIf, p)
	case *ast.WhileStmt:
		return mk(ir.StmtWhile, &ir.WhilePayload{Cond: l.expr(v.Cond), Body: l.block(v.Body, l.frame, true)})
	case *ast.ForStmt:
		return l.forStmt(v, mk)
	case *ast.SwitchStmt:
		p := &ir.SwitchPayload{Subject: l.expr(v.Subject)}
		for _, c := range v.Clauses {
			cl := ir.SwitchClauseIR{Span: c.Span_, IsDefault: c.IsDefault()}
			if c.Value != nil {
				cl.Value = l.expr(c.Value)
			}
			cl.Body = l.stmtList(c.Body)
			p.Clauses = append(p.Clauses, cl)
		}
		return mk(ir.StmtSwitch, p)
	case *ast.BreakStmt:
		return mk(ir.StmtBreak, nil)
	case *ast.ContinueStmt:
		return mk(ir.StmtContinue, nil)
	default:
		l.diag(contract.RuleLowerUnsupported, s.Span(), "unsupported statement %T", s)
		return mk(ir.StmtExpr, &ir.ExprStmtPayload{})
	}
}

func (l *lowerer) stmtList(stmts []ast.Stmt) *ir.Block {
	l.frame.push()
	out := &ir.Block{}
	for _, s := range stmts {
		out.Stmts = append(out.Stmts, l.stmt(s))
	}
	l.frame.pop()
	return out
}

func (l *lowerer) varDecl(v *ast.VarDeclStmt) *ir.Stmt {
	d := v.Decl
	fr := l.frame
	p := &ir.VarDeclPayload{Name: d.Name, NameSpan: d.NameSpan, Slot: -1}
	p.Declared = l.classifyPtr(d.Type)
	// V1 bindLocal order: initializer (and its out-vars) bind before
	// this variable's slot is declared.
	if d.Init != nil {
		p.Init = l.expr(d.Init)
	}
	if fr != nil {
		p.Slot = fr.declare(d.Name)
	}
	return &ir.Stmt{Kind: ir.StmtVarDecl, Span: v.Span_, Payload: p}
}

func (l *lowerer) forStmt(v *ast.ForStmt, mk func(ir.StmtKind, ir.StmtPayload) *ir.Stmt) *ir.Stmt {
	p := &ir.ForPayload{}
	fr := l.frame
	if v.Range != nil {
		r := v.Range
		rf := &ir.RangeForIR{Key: r.Key, KeySpan: r.KeySpan, KeySlot: -1, Value: r.Value, ValSpan: r.ValSpan, ValueSlot: -1}
		rf.Collection = l.expr(r.Expr)
		p.Range = rf
		fr.push()
		if rf.Key != "" {
			rf.KeySlot = fr.declare(rf.Key)
		}
		if rf.Value != "" {
			rf.ValueSlot = fr.declare(rf.Value)
		}
		p.Body = l.block(v.Body, fr, false)
		fr.pop()
	} else if v.Clause != nil {
		c := v.Clause
		fc := &ir.ForClauseIR{Var: c.Var, VarSpan: c.VarSpan, IterSlot: -1}
		fc.Start = l.expr(c.Start)
		fc.End = l.expr(c.End)
		if c.Step != nil {
			fc.Step = l.expr(c.Step)
		}
		p.Clause = fc
		fr.push()
		fc.IterSlot = fr.declare(c.Var)
		p.Body = l.block(v.Body, fr, false)
		fr.pop()
	} else {
		l.diag(contract.RuleLowerInvariant, v.Span(), "for statement with neither range nor clause")
	}
	return mk(ir.StmtFor, p)
}

// callExpr builds an ExprCall node shared by CallExpr and CallStmt.
// refNode carries the sema RefCall (the stmt node for statements,
// the expr node for expressions; identical map key type ast.Node).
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

func (l *lowerer) anonFunc(v *ast.AnonFuncExpr) *ir.Func {
	fr := newFrame()
	params, result := l.sigParams(v.Sig, fr)
	out := &ir.Func{Name: "", Async: v.Async, Params: params, Result: result, Span: v.Span_}
	if v.Body != nil {
		out.Body = l.block(v.Body, fr, false)
	}
	return out
}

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
