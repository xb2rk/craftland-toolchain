package bind

import (
	"encoding/base64"
	"strconv"
	"strings"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/diag"
	"craftland/compiler2/internal/ir"
	"craftland/compiler2/internal/toolchain"
)

// graphBinder lowers one graph declaration to IR. A fresh binder per
// graph keeps scopes/slots/facts local; the registry and allocator
// (frozen) are shared read-only state.
type graphBinder struct {
	reg   *Registry
	coll  *diag.Collector
	file  *ast.File
	decl  *ast.Decl
	facts *ir.Facts

	scopes []scopeFrame
	// nextSlot allocates local slots within the current scope
	// chain; popping a scope restores the slot counter saved on
	// entry, so sibling blocks and loops reuse slots exactly like
	// stock. Fields are not slots — they address through
	// self-graph property access.
	nextSlot   int
	loopDepth  int
	returnType ir.TypeRef

	fieldTypes     map[string]ir.TypeRef
	fieldSpans     map[string]contract.Span
	readonlyFields map[string]bool
	funcDecls      map[string]*ast.Member
	eventDecls     map[string]*ast.Member
}

type localVar struct {
	typ  ir.TypeRef
	slot int
	span contract.Span // declaration name token span
}

func newGraphBinder(reg *Registry, file *ast.File, decl *ast.Decl) *graphBinder {
	return &graphBinder{
		reg:            reg,
		coll:           diag.New(),
		file:           file,
		decl:           decl,
		facts:          ir.NewFacts(),
		fieldTypes:     map[string]ir.TypeRef{},
		fieldSpans:     map[string]contract.Span{},
		readonlyFields: map[string]bool{},
		funcDecls:      map[string]*ast.Member{},
		eventDecls:     map[string]*ast.Member{},
	}
}

func (b *graphBinder) bind() *ir.GraphFile {
	gen := b.reg.gen
	g := &ir.GraphIR{
		Name:     b.decl.Name,
		File:     b.file.Path,
		Static:   b.decl.Static,
		Platform: b.decl.Platform(),
		ID:       blobID(gen, b.file.Path),
	}
	// Index members first so bodies can reference functions and
	// fields declared later in the same graph. Duplicate member
	// names are diagnoses (identical duplicate events collapse,
	// mirroring the top-level rule).
	seenMembers := map[string]*ast.Member{}
	for _, m := range b.decl.Members {
		key := m.Name
		if prev, dup := seenMembers[key]; dup {
			identicalEvent := prev.Kind == ast.MemberEvent && m.Kind == ast.MemberEvent &&
				paramSigKey(prev.Params) == paramSigKey(m.Params)
			if !identicalEvent {
				b.coll.Errorf("duplicate-declaration", b.file.Path, m.Span, "%s %s redeclared in graph %s", m.Kind, m.Name, b.decl.Name)
			}
			continue
		}
		seenMembers[key] = m
		switch m.Kind {
		case ast.MemberFunc:
			b.funcDecls[m.Name] = m
		case ast.MemberEvent:
			b.eventDecls[m.Name] = m
			b.eventDecls[lastSegment(m.Name)] = m
		}
	}
	// Fields: types first (so initializers can reference siblings),
	// then initializers in declaration order.
	type pendingField struct {
		member *ast.Member
		typ    ir.TypeRef
	}
	var pending []pendingField
	for _, m := range b.decl.Members {
		if m.Kind != ast.MemberField {
			continue
		}
		var typ ir.TypeRef
		if m.Type != nil {
			typ = b.reg.resolveType(m.Type, b.file.Path, b.reg.alloc, false, b.coll)
		}
		b.fieldTypes[m.Name] = typ
		b.fieldSpans[m.Name] = m.Span
		if memberReadonly(m) {
			b.readonlyFields[m.Name] = true
		}
		pending = append(pending, pendingField{member: m, typ: typ})
	}
	b.pushScope()
	for i, pf := range pending {
		f := ir.FieldIR{Name: pf.member.Name, Type: pf.typ, Slot: i, Span: pf.member.Span}
		if pf.member.Init != nil {
			f.Init = b.bindExpr(pf.member.Init)
			if pf.typ.IsZero() {
				f.Type = f.Init.Type
				b.fieldTypes[pf.member.Name] = f.Type
			}
		}
		g.Fields = append(g.Fields, f)
	}
	b.popScope()

	for _, m := range b.decl.Members {
		switch m.Kind {
		case ast.MemberFunc:
			g.Functions = append(g.Functions, b.bindFunc(m, false))
		case ast.MemberEvent:
			g.Listeners = append(g.Listeners, b.bindFunc(m, true))
		}
	}
	return &ir.GraphFile{Path: b.file.Path, Graph: g, Facts: b.facts}
}

func blobID(gen *toolchain.Generation, filePath string) string {
	if gen == nil || gen.Editor == nil {
		return ""
	}
	raw := append(append([]byte(nil), gen.Editor.Prefix...), displayPath(filePath)...)
	return base64.StdEncoding.EncodeToString(raw)
}

func displayPath(p string) string {
	if strings.HasPrefix(p, "Assets/") {
		return "./" + p
	}
	return "./Assets/" + p
}

// formatPos renders a token span the way stock embeds positions in
// wire string operands: "<display>:<line>:<col>", with the column
// 0-based as in stock's token stream (our lexer spans are 1-based).
func formatPos(display string, span contract.Span) string {
	col := span.Col - 1
	if col < 0 {
		col = 0
	}
	return display + ":" + uitoa(uint64(span.Line)) + ":" + uitoa(uint64(col))
}

func lastSegment(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return name
}

// --- scopes ---

// scopeFrame is one lexical scope plus the slot counter to
// restore when it closes (sibling scopes reuse slots, matching
// stock's frame allocation).
type scopeFrame struct {
	vars      map[string]localVar
	savedNext int
}

func (b *graphBinder) pushScope() {
	b.scopes = append(b.scopes, scopeFrame{vars: map[string]localVar{}, savedNext: b.nextSlot})
}

func (b *graphBinder) popScope() {
	if len(b.scopes) > 0 {
		top := b.scopes[len(b.scopes)-1]
		b.scopes = b.scopes[:len(b.scopes)-1]
		b.nextSlot = top.savedNext
	}
}

func (b *graphBinder) declare(name string, typ ir.TypeRef, span contract.Span) int {
	slot := b.nextSlot
	b.nextSlot++
	if len(b.scopes) == 0 {
		b.pushScope()
	}
	b.scopes[len(b.scopes)-1].vars[name] = localVar{typ: typ, slot: slot, span: span}
	return slot
}

func (b *graphBinder) lookupLocal(name string) (localVar, bool) {
	for i := len(b.scopes) - 1; i >= 0; i-- {
		if v, ok := b.scopes[i].vars[name]; ok {
			return v, true
		}
	}
	return localVar{}, false
}

func (b *graphBinder) bindBlock(stmts []ast.Stmt) []ir.Stmt {
	b.pushScope()
	var out []ir.Stmt
	for i := range stmts {
		if s := b.bindStmt(&stmts[i]); s != nil {
			out = append(out, *s)
		}
	}
	b.popScope()
	return out
}

func (b *graphBinder) bindFunc(m *ast.Member, listener bool) *ir.FuncIR {
	fn := &ir.FuncIR{Name: m.Name, Async: m.Async, IsListener: listener, Span: m.Span}
	b.pushScope()
	savedSlot, savedReturn := b.nextSlot, b.returnType
	b.nextSlot = 0
	for _, p := range m.Params {
		typ := b.reg.resolveType(p.Type, b.file.Path, b.reg.alloc, false, b.coll)
		slot := b.declare(p.Name, typ, p.Span)
		pir := ir.ParamIR{Name: p.Name, Type: typ, Out: p.Out, Slot: slot, Span: p.Span}
		if p.Default != nil {
			pir.Default = b.bindExpr(p.Default)
		}
		fn.Params = append(fn.Params, pir)
	}
	if m.Result != nil {
		fn.Result = b.reg.resolveType(m.Result, b.file.Path, b.reg.alloc, false, b.coll)
	}
	b.returnType = fn.Result
	if listener {
		fn.EventName = lastSegment(m.Name)
		fn.EventID = b.listenerEventID(m)
	}
	// Body shares the parameter scope.
	for i := range m.Body {
		if s := b.bindStmt(&m.Body[i]); s != nil {
			fn.Body = append(fn.Body, *s)
		}
	}
	fn.SlotCount = b.nextSlot
	b.nextSlot, b.returnType = savedSlot, savedReturn
	b.popScope()
	return fn
}

func (b *graphBinder) listenerEventID(m *ast.Member) uint64 {
	// Qualified graph events implement an imported declaration.
	if strings.Contains(m.Name, ".") {
		alias, rest, _ := strings.Cut(m.Name, ".")
		if info := b.reg.lookupQualified(alias, rest, b.file.Path); info != nil {
			if id := b.reg.eventIDForDecl(info); id != 0 {
				return id
			}
		}
	}
	return b.reg.eventIDForEventDecl(lastSegment(m.Name), b.file.Path)
}

// sigTypeRef builds (lookup-only) the Func TypeRef for a signature.
func (b *graphBinder) sigTypeRef(params []ast.Param, result *ast.TypeExpr, async bool) ir.TypeRef {
	sig := &ir.FuncSig{Async: async}
	for _, p := range params {
		sig.Params = append(sig.Params, ir.ParamSig{
			Name: p.Name, Out: p.Out,
			Type: b.reg.resolveType(p.Type, b.file.Path, b.reg.alloc, false, b.coll),
		})
	}
	if result != nil {
		sig.Result = b.reg.resolveType(result, b.file.Path, b.reg.alloc, false, b.coll)
	}
	ref := ir.TypeRef{Kind: ir.TypeFunc, Func: sig}
	b.reg.registerDerived(&ref, b.reg.alloc, false, b.coll, b.file.Path, contract.Span{})
	return ref
}

// --- statements ---

func (b *graphBinder) bindStmt(s *ast.Stmt) *ir.Stmt {
	span := s.Span
	switch s.Kind {
	case ast.StmtLocal:
		out := &ir.Stmt{Kind: ir.StmtLocal, Span: span, Name: s.Name}
		var init *ir.Operand
		if s.Init != nil {
			init = b.bindExpr(s.Init)
			out.Expr = init
		}
		if s.Type != nil {
			out.Type = b.reg.resolveType(s.Type, b.file.Path, b.reg.alloc, false, b.coll)
		} else if init != nil {
			out.Type = init.Type
		} else {
			b.coll.Errorf("local-value", b.file.Path, span, "local %s has neither type nor initializer", s.Name)
			out.Type = ir.UnknownType()
		}
		out.Slot = b.declare(s.Name, out.Type, s.Span)
		return out
	case ast.StmtAssign:
		out := &ir.Stmt{Kind: ir.StmtAssign, Span: span, Op: s.Op}
		out.Target = b.bindExpr(s.Target)
		out.Expr = b.bindExpr(s.Expr)
		if out.Expr == nil {
			b.coll.Errorf("assignment-value", b.file.Path, span, "cannot bind assignment value")
		}
		if out.Target != nil {
			isReadonly := false
			if out.Target.Prop != nil && out.Target.Prop.ReadOnly {
				isReadonly = true
			}
			if out.Target.Kind == ir.OpName && out.Target.IsField && b.readonlyFields[out.Target.Name] {
				isReadonly = true
			}
			if isReadonly {
				b.coll.Errorf("readonly-assignment", b.file.Path, span, "cannot assign to read-only property %s", out.Target.Name)
			}
		}
		return out
	case ast.StmtExpr:
		op := b.bindCallContext(s.Expr, true)
		return &ir.Stmt{Kind: ir.StmtExpr, Span: span, Expr: op}
	case ast.StmtWait, ast.StmtStart:
		kind := ir.StmtWait
		mode := ir.CallWait
		if s.Kind == ast.StmtStart {
			kind, mode = ir.StmtStart, ir.CallStart
		}
		op := b.bindCallContext(s.Expr, true)
		if op != nil {
			op.Mode = mode
		}
		return &ir.Stmt{Kind: kind, Span: span, Expr: op}
	case ast.StmtReturn:
		out := &ir.Stmt{Kind: ir.StmtReturn, Span: span}
		if s.Expr != nil {
			out.Expr = b.bindExpr(s.Expr)
		}
		return out
	case ast.StmtBreak:
		if b.loopDepth == 0 {
			b.coll.Errorf("jump-outside-loop", b.file.Path, span, "break outside loop")
		}
		return &ir.Stmt{Kind: ir.StmtBreak, Span: span}
	case ast.StmtContinue:
		if b.loopDepth == 0 {
			b.coll.Errorf("jump-outside-loop", b.file.Path, span, "continue outside loop")
		}
		return &ir.Stmt{Kind: ir.StmtContinue, Span: span}
	case ast.StmtIf:
		out := &ir.Stmt{Kind: ir.StmtIf, Span: span, Expr: b.bindExpr(s.Expr), ElseSpan: s.ElseSpan}
		out.Body = b.bindBlock(s.Body)
		if s.ElseBody != nil {
			// else-if chains arrive as a single nested if statement.
			if len(s.ElseBody) == 1 && s.ElseBody[0].Kind == ast.StmtIf {
				if inner := b.bindStmt(&s.ElseBody[0]); inner != nil {
					out.ElseBody = []ir.Stmt{*inner}
				}
			} else {
				out.ElseBody = b.bindBlock(s.ElseBody)
			}
		}
		return out
	case ast.StmtWhile:
		out := &ir.Stmt{Kind: ir.StmtWhile, Span: span, Expr: b.bindExpr(s.Expr)}
		b.loopDepth++
		out.Body = b.bindBlock(s.Body)
		b.loopDepth--
		return out
	case ast.StmtFor:
		return b.bindFor(s, span)
	case ast.StmtBlock:
		return &ir.Stmt{Kind: ir.StmtBlock, Span: span, Body: b.bindBlock(s.Body)}
	}
	return &ir.Stmt{Kind: ir.StmtExpr, Span: span, Expr: b.bindExpr(s.Expr)}
}

func (b *graphBinder) bindFor(s *ast.Stmt, span contract.Span) *ir.Stmt {
	out := &ir.Stmt{Kind: ir.StmtFor, Span: span}
	b.pushScope()
	defer b.popScope()
	if s.Coll != nil {
		out.Coll = b.bindExpr(s.Coll)
		elemT, indexT := indexElemTypes(out.Coll.Type)
		if s.IndexName != "" {
			slot := b.declare(s.IndexName, indexT, s.IndexSpan)
			out.Vars = append(out.Vars, ir.LoopVarIR{Name: s.IndexName, Slot: slot, Span: s.IndexSpan})
		}
		slot := b.declare(s.ItemName, elemT, s.ItemSpan)
		out.Vars = append(out.Vars, ir.LoopVarIR{Name: s.ItemName, Slot: slot, Span: s.ItemSpan})
		out.IndexName, out.ItemName = s.IndexName, s.ItemName
	} else {
		out.Start = b.bindExpr(s.Start)
		out.End = b.bindExpr(s.End)
		if s.Step != nil {
			out.Step = b.bindExpr(s.Step)
		}
		if s.IndexName != "" {
			slot := b.declare(s.IndexName, b.scalarRef("int"), s.IndexSpan)
			out.Vars = append(out.Vars, ir.LoopVarIR{Name: s.IndexName, Slot: slot, Span: s.IndexSpan})
		}
		out.IndexName = s.IndexName
	}
	b.loopDepth++
	out.Body = b.bindStmtList(s.Body)
	b.loopDepth--
	return out
}

// bindStmtList binds statements without extra scope (the caller owns it).
func (b *graphBinder) bindStmtList(stmts []ast.Stmt) []ir.Stmt {
	var out []ir.Stmt
	for i := range stmts {
		if s := b.bindStmt(&stmts[i]); s != nil {
			out = append(out, *s)
		}
	}
	return out
}

func indexElemTypes(t ir.TypeRef) (elem ir.TypeRef, index ir.TypeRef) {
	// index type from the binder's scalar refs is filled by caller
	// contexts that need it precisely; default int here.
	elem = ir.UnknownType()
	index = ir.TypeRef{Kind: ir.TypeScalar, Head: "int", Text: "int", Carrier: "int"}
	if t.Kind == ir.TypeGeneric {
		if t.Head == "List" && len(t.Args) == 1 {
			elem = t.Args[0]
		}
		if t.Head == "Map" && len(t.Args) == 2 {
			index = t.Args[0]
			elem = t.Args[1]
		}
	}
	return elem, index
}

func (b *graphBinder) scalarRef(name string) ir.TypeRef {
	if comp, ok := b.reg.gen.Mirror.Components[name]; ok {
		return b.reg.mirrorRef(comp)
	}
	return ir.TypeRef{Kind: ir.TypeScalar, Head: name, Text: name, Carrier: name}
}

// --- expressions ---

func (b *graphBinder) bindCallContext(e *ast.Expr, stmtCall bool) *ir.Operand {
	return b.bindExprMode(e, stmtCall)
}

func (b *graphBinder) bindExpr(e *ast.Expr) *ir.Operand {
	return b.bindExprMode(e, false)
}

func (b *graphBinder) bindExprMode(e *ast.Expr, stmtCall bool) *ir.Operand {
	if e == nil {
		return nil
	}
	switch e.Kind {
	case ast.ExprLit:
		return b.bindLiteral(e)
	case ast.ExprIdent:
		return b.bindIdent(e, stmtCall)
	case ast.ExprMember:
		return b.bindMember(e)
	case ast.ExprGeneric:
		return b.bindGenericAccess(e)
	case ast.ExprCall:
		return b.bindCall(e, stmtCall)
	case ast.ExprIndex:
		target := b.bindExpr(e.Target)
		index := b.bindExpr(e.Index)
		typ := ir.UnknownType()
		if target != nil && target.Type.Kind == ir.TypeGeneric {
			if target.Type.Head == "List" && len(target.Type.Args) == 1 {
				typ = target.Type.Args[0]
			} else if target.Type.Head == "Map" && len(target.Type.Args) == 2 {
				typ = target.Type.Args[1]
			}
		}
		return &ir.Operand{Kind: ir.OpIndex, Span: e.Span, TokSpan: e.OpSpan, Target: target, Index: index, Type: typ}
	case ast.ExprComposite:
		return b.bindComposite(e)
	case ast.ExprUnary:
		operand := b.bindExpr(e.Operand)
		typ := ir.UnknownType()
		if e.Op == "!" {
			typ = b.scalarRef("bool")
		} else if operand != nil {
			typ = operand.Type
		}
		return &ir.Operand{Kind: ir.OpUnary, Span: e.Span, TokSpan: e.OpSpan, Op: e.Op, Operand: operand, Postfix: e.Postfix, Type: typ}
	case ast.ExprBinary:
		if e.Op == "as" {
			operand := b.bindExpr(e.Left)
			typ := b.reg.resolveType(e.Type, b.file.Path, b.reg.alloc, false, b.coll)
			return &ir.Operand{Kind: ir.OpCast, Span: e.Span, TokSpan: e.OpSpan, Operand: operand, RefType: &typ, Type: typ}
		}
		left := b.bindExpr(e.Left)
		right := b.bindExpr(e.Right)
		return &ir.Operand{Kind: ir.OpBinary, Span: e.Span, TokSpan: e.OpSpan, Op: e.Op, Left: left, Right: right, Type: binaryResultType(e.Op, left, right, b)}
	case ast.ExprTypeOf:
		typ := b.reg.resolveType(e.Type, b.file.Path, b.reg.alloc, false, b.coll)
		b.recordTypeOf(typ)
		return &ir.Operand{Kind: ir.OpTypeOf, Span: e.Span, RefType: &typ, Type: b.scalarRef("Type")}
	case ast.ExprFuncLit:
		return b.bindFuncLit(e)
	case ast.ExprOutVar:
		// Only valid inside call arguments (handled there); a stray
		// out-var here is diagnosed by the call binder normally.
		b.coll.Errorf("unresolved-name", b.file.Path, e.Span, "out variable %s outside a call", e.Name)
		return &ir.Operand{Kind: ir.OpOutVar, Span: e.Span, Name: e.Name, Type: ir.UnknownType()}
	}
	return &ir.Operand{Kind: ir.OpLit, Span: e.Span, Text: "0", Type: b.scalarRef("int")}
}

func (b *graphBinder) recordTypeOf(t ir.TypeRef) {
	if b.facts == nil {
		return
	}
	key := identityOf(t)
	for _, k := range b.facts.TypeOfKeys {
		if k == key {
			return
		}
	}
	b.facts.TypeOfKeys = append(b.facts.TypeOfKeys, key)
}

func binaryResultType(op string, l, r *ir.Operand, b *graphBinder) ir.TypeRef {
	boolRef := b.scalarRef("bool")
	switch op {
	case "==", "!=", "<", "<=", ">", ">=", "&&", "||":
		return boolRef
	case "+":
		if l != nil && r != nil && l.Type.Carrier == "string" && r.Type.Carrier != "float" {
			// String concatenation absorbs any non-float operand in
			// stock semantics observed in corpus (prefix + count).
			return b.scalarRef("string")
		}
	}
	lt, rt := ir.UnknownType(), ir.UnknownType()
	if l != nil {
		lt = l.Type
	}
	if r != nil {
		rt = r.Type
	}
	if lt.Head == rt.Head && lt.Head != "" {
		return lt
	}
	// Numeric promotion: float/BigFloat dominate, then int64, then int.
	for _, name := range []string{"BigFloat", "float", "int64", "int"} {
		if lt.Carrier == name || rt.Carrier == name {
			return b.scalarRef(name)
		}
	}
	if lt.Carrier == "string" || rt.Carrier == "string" {
		return b.scalarRef("string")
	}
	return lt
}

func (b *graphBinder) bindLiteral(e *ast.Expr) *ir.Operand {
	o := &ir.Operand{Kind: ir.OpLit, Span: e.Span, Text: e.Text, Lit: ir.LitKind(e.Lit)}
	switch e.Lit {
	case ast.LitInt:
		o.Type = b.scalarRef("int")
	case ast.LitFloat:
		o.Type = b.scalarRef("float")
	case ast.LitString, ast.LitRawString:
		o.Lit = ir.LitString
		if e.Lit == ast.LitRawString {
			o.Lit = ir.LitRawString
		}
		o.Type = b.scalarRef("string")
	case ast.LitBool:
		o.Lit = ir.LitBool
		o.Type = b.scalarRef("bool")
	case ast.LitNil:
		o.Lit = ir.LitNil
		o.Type = b.scalarRef("object")
	case ast.LitColor:
		o.Lit = ir.LitColor
		o.Type = b.scalarRef("Color")
	}
	return o
}

func (b *graphBinder) bindIdent(e *ast.Expr, stmtCall bool) *ir.Operand {
	name := e.Name
	if strings.Contains(name, ".") {
		return b.bindQualifiedIdent(e, name)
	}
	if lv, ok := b.lookupLocal(name); ok {
		return &ir.Operand{Kind: ir.OpName, Span: e.Span, DeclSpan: lv.span, Name: name, IsLocal: true, Slot: lv.slot, Type: lv.typ}
	}
	if typ, ok := b.fieldTypes[name]; ok {
		return &ir.Operand{Kind: ir.OpName, Span: e.Span, DeclSpan: b.fieldSpans[name], Name: name, IsField: true, Type: typ}
	}
	if _, ok := b.funcDecls[name]; ok {
		m := b.funcDecls[name]
		return &ir.Operand{
			Kind: ir.OpName, Span: e.Span, Name: name,
			Type: b.sigTypeRef(m.Params, m.Result, m.Async),
			Call: &ir.CallTarget{Kind: ir.CallFunc, Name: name, Site: b.file.Path + "\x00" + name},
		}
	}
	if m, ok := b.eventDecls[name]; ok {
		_ = m
		op := &ir.Operand{Kind: ir.OpName, Span: e.Span, Name: name, Type: b.scalarRef("EventID")}
		op.EventID = b.reg.eventIDForEventDecl(name, b.file.Path)
		return op
	}
	if name == "thisEntity" || name == "globalEntity" {
		return &ir.Operand{Kind: ir.OpName, Span: e.Span, Name: name,
			Type: ir.TypeRef{Kind: ir.TypeEntity, Head: "entity", Text: "entity"}}
	}
	// Top-level functions and events visible from this file.
	if info := b.reg.lookupFuncDecl(name, b.file.Path); info != nil {
		d := info.decl
		op := &ir.Operand{Kind: ir.OpName, Span: e.Span, Name: name,
			Type: b.sigTypeRef(d.Params, d.Result, d.Async)}
		op.Call = b.reg.callTargetForFunc(info)
		return op
	}
	if id := b.reg.eventIDForEventDecl(name, b.file.Path); id != 0 {
		return &ir.Operand{Kind: ir.OpName, Span: e.Span, Name: name, EventID: id, Type: b.scalarRef("EventID")}
	}
	// Bare graph reference: an import alias (or the graph's own name)
	// used as a value, e.g. HasScript(target, Helper). Stock treats
	// this as a ScriptID/StaticScriptID operand.
	if name == b.decl.Name {
		return b.graphRefOperand(&declInfo{decl: b.decl, file: b.file.Path, origin: OriginProject})
	}
	if g := b.reg.graphImportDecl(name, b.file.Path, false); g != nil {
		return b.graphRefOperand(g)
	}
	if g := b.reg.graphImportDecl(name, b.file.Path, true); g != nil {
		return b.graphRefOperand(g)
	}
	// Enum type name used as a value is invalid; bare unresolved names diagnose.
	code := "unresolved-name"
	b.coll.Errorf(code, b.file.Path, e.Span, "cannot resolve name %s", name)
	return &ir.Operand{Kind: ir.OpName, Span: e.Span, Name: name, Type: ir.UnknownType()}
}

// bindQualifiedIdent handles dotted identifiers: alias-qualified
// declarations, enum members, and member chains on values.
func (b *graphBinder) bindQualifiedIdent(e *ast.Expr, name string) *ir.Operand {
	parts := strings.Split(name, ".")
	// Alias-qualified form: Alias.Rest...
	if info := b.reg.lookupQualified(parts[0], strings.Join(parts[1:], "."), b.file.Path); info != nil {
		d := info.decl
		// Enum member: Alias.Enum.Member
		if d.Kind == ast.DeclEnum && len(parts) >= 3 {
			return b.enumMemberOperand(e, info, parts[len(parts)-1], name)
		}
		switch d.Kind {
		case ast.DeclFunc:
			op := &ir.Operand{Kind: ir.OpName, Span: e.Span, Name: name,
				Type: b.reg.sigTypeForDecl(info)}
			op.Call = b.reg.callTargetForFunc(info)
			return op
		case ast.DeclEvent:
			op := &ir.Operand{Kind: ir.OpName, Span: e.Span, Name: name, Type: b.scalarRef("EventID")}
			op.EventID = b.reg.eventIDForDecl(info)
			return op
		}
		// Type names used as values fall through to chain handling.
	}
	// EditorGen graph members: `AssetGraph.Prefab` (selective import
	// alias for the Res graph) and `Res.UI` (bare graph name). The
	// member's registration ID is a string in the snapshot; emit
	// resolves the graph by ID.
	if op, ok := b.editorGraphMemberOperand(parts, e.Span); ok {
		return op
	}
	// Graph-import member: Alias.Field / Alias.Func used as a value.
	if len(parts) == 2 {
		if _, shadowed := b.lookupLocal(parts[0]); !shadowed {
			if ginfo, m := b.reg.lookupGraphMemberField(parts[0], parts[1], b.file.Path); ginfo != nil {
				typ := ir.UnknownType()
				if m.Type != nil {
					typ = b.reg.resolveType(m.Type, ginfo.file, b.reg.alloc, false, b.coll)
				}
				return &ir.Operand{
					Kind: ir.OpMember, Span: e.Span, Name: m.Name,
					Target: b.graphRefOperand(ginfo), Type: typ,
				}
			}
			if ginfo, m := b.reg.lookupGraphMemberFunc(parts[0], parts[1], b.file.Path); ginfo != nil {
				op := &ir.Operand{
					Kind: ir.OpName, Span: e.Span, Name: name,
					Text: blobID(b.reg.gen, ginfo.file),
					Type: b.sigTypeRef(m.Params, m.Result, m.Async),
				}
				op.Call = &ir.CallTarget{
					Kind: ir.CallFunc, Name: m.Name, Method: m.Name,
					Site: ginfo.file + "\x00" + ginfo.decl.Name + "\x00" + m.Name,
				}
				return op
			}
		}
	}
	// Unqualified enum member: Enum.Member where Enum is in scope.
	if len(parts) >= 2 {
		if info := b.reg.lookupTypeDecl(parts[0], b.file.Path); info != nil && info.decl.Kind == ast.DeclEnum {
			return b.enumMemberOperand(e, info, parts[1], name)
		}
	}
	// EditorGen symbol-only enum member: `EResUIGardenManageUI.Node`
	// — generated resource enums exist in the symbol table without
	// .fcc declarations.
	if len(parts) == 2 {
		if op, ok := b.editorEnumMemberOperand(parts[0], parts[1], e.Span); ok {
			return op
		}
	}
	// Type-qualified property reference: `Transform.Position`,
	// `UIWidget.AnchorPosition` — the root is a component type name,
	// not a value. Resolve the prop through that type.
	if len(parts) >= 2 {
		if op, ok := b.typePropReference(parts, e.Span); ok {
			return op
		}
	}
	// Member chain on a value: bind the root, wrap the rest.
	root := &ast.Expr{Kind: ast.ExprIdent, Name: parts[0], Span: e.Span}
	op := b.bindIdent(root, false)
	for _, seg := range parts[1:] {
		op = b.memberOn(op, seg, e.Span)
	}
	return op
}

// editorGraphMemberOperand resolves `Alias.Member` / `Graph.Member`
// against EditorGen graph registrations. The returned operand
// carries the graph ID in Text and the member registration ID in
// MemberID; field types are paired from .fcc graph declarations by
// later stages (the snapshot alone has no types).
func (b *graphBinder) editorGraphMemberOperand(parts []string, span contract.Span) (*ir.Operand, bool) {
	if len(parts) < 2 {
		return nil, false
	}
	var graph *toolchain.EditorGraph
	// Selective alias form: import Res as AssetGraph from "..."
	for _, imp := range b.reg.importsOf(b.file.Path) {
		if imp.Alias == parts[0] && imp.Member != "" {
			if g, ok := b.reg.gen.Editor.Graphs[toolchain.Site{File: imp.Resolved, Name: imp.Member}]; ok {
				gg := g
				graph = &gg
			}
			break
		}
	}
	// Bare graph-name form: Res.UI
	if graph == nil {
		for _, site := range sortedSites(b.reg.gen.Editor.Graphs) {
			if site.Name == parts[0] {
				g := b.reg.gen.Editor.Graphs[site]
				graph = &g
				break
			}
		}
	}
	if graph == nil {
		return nil, false
	}
	name := parts[1]
	var memberID string
	found := false
	for _, m := range graph.Props {
		if m.Name == name {
			memberID, found = m.ID, true
			break
		}
	}
	if !found {
		for _, m := range graph.Funcs {
			if m.Name == name {
				memberID, found = m.ID, true
				break
			}
		}
	}
	if !found {
		return nil, false
	}
	op := &ir.Operand{Kind: ir.OpMember, Span: span, Name: name, Text: graph.ID, MemberID: memberID, Type: ir.UnknownType()}
	// Longer chains (Graph.Member.Sub) wrap as ordinary members.
	for _, seg := range parts[2:] {
		op = b.memberOn(op, seg, span)
	}
	return op, true
}

// typePropReference resolves `TypeName.Prop` chains where the root
// is a component type (declared, imported, or mirror-only). The
// returned operand's Target is the type-name operand; Prop carries
// the resolved property identity for emit.
func (b *graphBinder) typePropReference(parts []string, span contract.Span) (*ir.Operand, bool) {
	rootName := parts[0]
	var ref ir.TypeRef
	if info := b.reg.lookupTypeDecl(rootName, b.file.Path); info != nil &&
		(info.decl.Kind == ast.DeclComponent || info.decl.Kind == ast.DeclGraph) {
		ref = b.reg.refForDecl(info, &ast.TypeExpr{Kind: ast.TypeNamed, Name: rootName, Span: span}, b.reg.alloc, false, b.coll, map[string]bool{})
	} else if comp, ok := b.reg.gen.Mirror.Components[rootName]; ok {
		ref = b.reg.mirrorRef(comp)
	} else {
		return nil, false
	}
	target := &ir.Operand{Kind: ir.OpName, Span: span, Name: rootName, Type: ref}
	op, ok := func() (*ir.Operand, bool) {
		prop, ptyp, ok := b.reg.resolveProp(target, parts[1], b.file.Path)
		if !ok {
			return nil, false
		}
		return &ir.Operand{Kind: ir.OpMember, Span: span, Target: target, Name: parts[1], Prop: prop, Type: ptyp}, true
	}()
	if !ok {
		return nil, false
	}
	for _, seg := range parts[2:] {
		op = b.memberOn(op, seg, span)
	}
	return op, true
}

// graphRefOperand is the operand denoting an imported graph itself
// (static reference). Text carries its blob ID for emit.
func (b *graphBinder) graphRefOperand(info *declInfo) *ir.Operand {
	return &ir.Operand{
		Kind: ir.OpName, Span: info.decl.Span, Name: info.decl.Name,
		Text: blobID(b.reg.gen, info.file),
		Type: ir.TypeRef{
			Kind: ir.TypeComponent, Head: info.decl.Name, Text: info.decl.Name,
			DeclSite: info.file + "\x00" + info.decl.Name,
		},
	}
}

// editorEnumMemberOperand resolves `EnumName.Member` against
// EditorGen symbol-only enums (generated ERes* resource enums).
func (b *graphBinder) editorEnumMemberOperand(enumName, memberName string, span contract.Span) (*ir.Operand, bool) {
	en, ok := b.reg.editorEnumByName(enumName)
	if !ok {
		return nil, false
	}
	for _, it := range en.Items {
		if it.Name != memberName {
			continue
		}
		ref := ir.TypeRef{
			Kind: ir.TypeEnum, Head: enumName, Text: enumName,
			EditorID: en.ID, Carrier: carrierFromEnumItems(en.Items),
			DeclSite: en.Site.File + "\x00" + en.Site.Name,
		}
		if b.facts != nil && ref.ID() != 0 {
			b.facts.Enums[ref.ID()] = true
			if key, ok := elemKeyFromJSONToken(it.Value); ok {
				if b.facts.Elements[ref.ID()] == nil {
					b.facts.Elements[ref.ID()] = map[ir.EnumElemKey]bool{}
				}
				b.facts.Elements[ref.ID()][key] = true
			}
		}
		// Materialize the member value as a literal operand typed
		// by the enum: emit encodes values, never names.
		lit, ok := enumItemLitOperand(span, ref, it.Value)
		if !ok {
			return nil, false
		}
		return lit, true
	}
	return nil, false
}

func elemKeyFromJSONToken(v string) (ir.EnumElemKey, bool) {
	if len(v) >= 2 && v[0] == '"' {
		s, err := strconv.Unquote(v)
		if err != nil {
			return ir.EnumElemKey{}, false
		}
		return ir.EnumElemKey{IsString: true, Str: s}, true
	}
	if n, err := parseIntLiteral(v); err == nil {
		return ir.EnumElemKey{Int: n}, true
	}
	return ir.EnumElemKey{}, false
}

// enumItemLitOperand materializes one enum member's value (a JSON
// token from a mirror/editor enum item) as a literal operand
// typed by the enum.
func enumItemLitOperand(span contract.Span, enumRef ir.TypeRef, token string) (*ir.Operand, bool) {
	key, ok := elemKeyFromJSONToken(token)
	if !ok {
		return nil, false
	}
	op := &ir.Operand{Kind: ir.OpLit, Span: span, Type: enumRef}
	if key.IsString {
		op.Lit = ir.LitString
		op.Text = strconv.Quote(key.Str)
	} else {
		op.Lit = ir.LitInt
		op.Text = strconv.FormatInt(key.Int, 10)
	}
	return op, true
}

// enumDeclMemberValue computes one AST enum member's literal
// value, applying stock auto-increment from the previous explicit
// value. key is the element fact key; isString selects encoding.
func enumDeclMemberValue(d *ast.Decl, memberName string) (key ir.EnumElemKey, isString bool, ok bool) {
	var next int64
	for _, m := range d.Members {
		if m.Kind != ast.MemberEnumValue {
			continue
		}
		var cur ir.EnumElemKey
		curIsStr := false
		if m.Init != nil {
			k, kok := literalElemKey(m.Init)
			if !kok {
				return ir.EnumElemKey{}, false, false
			}
			cur, curIsStr = k, k.IsString
			if !curIsStr {
				next = cur.Int + 1
			}
		} else {
			if m.Name != memberName {
				next++
				continue
			}
			return ir.EnumElemKey{Int: next}, false, true
		}
		if m.Name == memberName {
			return cur, curIsStr, true
		}
	}
	return ir.EnumElemKey{}, false, false
}

func (b *graphBinder) enumMemberOperand(e *ast.Expr, info *declInfo, memberName, fullName string) *ir.Operand {
	enumRef := b.reg.refForDecl(info, &ast.TypeExpr{Kind: ast.TypeNamed, Name: info.decl.Name, Span: e.Span}, b.reg.alloc, false, b.coll, map[string]bool{})
	if b.facts != nil && enumRef.ID() != 0 {
		b.facts.Enums[enumRef.ID()] = true
	}
	// Materialize the member value as a literal operand typed by
	// the enum (auto-increment resolved here, in bind).
	var op *ir.Operand
	if key, isStr, ok := enumDeclMemberValue(info.decl, memberName); ok {
		op = &ir.Operand{Kind: ir.OpLit, Span: e.Span, Type: enumRef}
		if isStr {
			op.Lit = ir.LitString
			op.Text = strconv.Quote(key.Str)
		} else {
			op.Lit = ir.LitInt
			op.Text = strconv.FormatInt(key.Int, 10)
		}
	} else {
		op = &ir.Operand{Kind: ir.OpName, Span: e.Span, Name: fullName, Text: memberName, Type: enumRef}
		b.coll.Errorf("unresolved-name", b.file.Path, e.Span, "enum member %s.%s has no literal value", info.decl.Name, memberName)
	}
	// Element fact: find the member's literal init in the enum decl.
	for _, m := range info.decl.Members {
		if m.Name == memberName && m.Init != nil {
			if key, ok := literalElemKey(m.Init); ok && b.facts != nil {
				storageID := enumRef.ID()
				if b.facts.Elements[storageID] == nil {
					b.facts.Elements[storageID] = map[ir.EnumElemKey]bool{}
				}
				b.facts.Elements[storageID][key] = true
			}
			break
		}
	}
	return op
}

// parseColorLiteral parses #RGB/#RGBA/#RRGGBB/#RRGGBBAA into the
// signed int32 stock color carrier (RGB forms get opaque alpha).
func parseColorLiteral(text string) (int64, bool) {
	hexStr, ok := strings.CutPrefix(text, "#")
	if !ok {
		return 0, false
	}
	switch len(hexStr) {
	case 3:
		hexStr = string([]byte{hexStr[0], hexStr[0], hexStr[1], hexStr[1], hexStr[2], hexStr[2]}) + "ff"
	case 4:
		hexStr = string([]byte{hexStr[0], hexStr[0], hexStr[1], hexStr[1], hexStr[2], hexStr[2], hexStr[3], hexStr[3]})
	case 6:
		hexStr += "ff"
	case 8:
	default:
		return 0, false
	}
	v, err := strconv.ParseUint(hexStr, 16, 32)
	return int64(int32(v)), err == nil
}

func parseIntLiteral(text string) (int64, error) {
	clean := strings.ReplaceAll(text, "_", "")
	if strings.HasPrefix(clean, "0x") || strings.HasPrefix(clean, "0X") {
		return strconv.ParseInt(clean[2:], 16, 64)
	}
	return strconv.ParseInt(clean, 10, 64)
}

func decodeFCString(raw string) string {
	if len(raw) >= 2 && raw[0] == '`' && raw[len(raw)-1] == '`' {
		return raw[1 : len(raw)-1]
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		return unq
	}
	s := strings.Trim(raw, `"`)
	repl := strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\r`, "\r", `\"`, `"`, `\\`, `\`)
	return repl.Replace(s)
}

func literalElemKey(e *ast.Expr) (ir.EnumElemKey, bool) {
	if e == nil {
		return ir.EnumElemKey{}, false
	}
	switch e.Kind {
	case ast.ExprLit:
		switch e.Lit {
		case ast.LitInt:
			if v, err := parseIntLiteral(e.Text); err == nil {
				return ir.EnumElemKey{Int: v}, true
			}
		case ast.LitColor:
			if v, ok := parseColorLiteral(e.Text); ok {
				return ir.EnumElemKey{Int: v}, true
			}
		case ast.LitString, ast.LitRawString:
			return ir.EnumElemKey{IsString: true, Str: decodeFCString(e.Text)}, true
		}
	case ast.ExprUnary:
		if e.Op == "-" {
			if e.Operand != nil && e.Operand.Kind == ast.ExprLit && e.Operand.Lit == ast.LitInt {
				if v, err := parseIntLiteral(e.Operand.Text); err == nil {
					return ir.EnumElemKey{Int: -v}, true
				}
			}
		}
	}
	return ir.EnumElemKey{}, false
}

func (b *graphBinder) bindMember(e *ast.Expr) *ir.Operand {
	// Alias-rooted member: `AssetGraph.Prefab` (parser collapses
	// dotted idents, so this is for parenthesized/call targets).
	target := b.bindExpr(e.Target)
	op := b.memberOn(target, e.Name, e.Span)
	op.TokSpan = e.OpSpan // dot token: stock's property caller position
	return op
}

func (b *graphBinder) memberOn(target *ir.Operand, name string, span contract.Span) *ir.Operand {
	if target == nil {
		return &ir.Operand{Kind: ir.OpMember, Span: span, Name: name, Type: ir.UnknownType()}
	}
	op := &ir.Operand{Kind: ir.OpMember, Span: span, Target: target, Name: name, Type: ir.UnknownType()}
	if prop, ptyp, ok := b.reg.resolveProp(target, name, b.file.Path); ok {
		op.Prop = prop
		op.Type = ptyp
		if b.facts != nil && prop != nil {
			b.facts.Props[ir.PropKey{Owner: prop.OwnerID, ID: prop.ID}] = true
			if prop.OwnerID != 0 {
				b.facts.Components[prop.OwnerID] = true
			}
		}
		return op
	}
	// Graph member via EditorGen registration (Res graph props):
	// the target is an alias-qualified graph reference handled by
	// the qualified-ident path; record the member name for emit.
	return op
}

func (b *graphBinder) bindGenericAccess(e *ast.Expr) *ir.Operand {
	target := b.bindExpr(e.Target)
	var args []ir.TypeRef
	for _, at := range e.GenArgs {
		args = append(args, b.reg.resolveType(at, b.file.Path, b.reg.alloc, false, b.coll))
	}
	typ := ir.UnknownType()
	if target != nil && target.Type.Kind == ir.TypeEntity && len(args) > 0 {
		typ = args[0]
	} else if len(args) > 0 {
		typ = args[0]
	}
	return &ir.Operand{Kind: ir.OpGenericAccess, Span: e.Span, Target: target, GenArgs: args, Type: typ}
}

func (b *graphBinder) bindComposite(e *ast.Expr) *ir.Operand {
	var typ ir.TypeRef
	if e.Type != nil {
		typ = b.reg.resolveType(e.Type, b.file.Path, b.reg.alloc, false, b.coll)
	}
	out := &ir.Operand{Kind: ir.OpComposite, Span: e.Span, Type: typ}
	for _, el := range e.Elems {
		entry := ir.Elem{}
		if el.Named && el.Key != nil && el.Key.Kind == ast.ExprIdent {
			// Named tuple field: the key is a field name, not a
			// value — binding it as an expression would invent
			// unresolved-name diagnostics for every named field.
			entry.Key = &ir.Operand{Kind: ir.OpName, Span: el.Key.Span, Name: el.Key.Name, Type: ir.UnknownType()}
		} else if el.Key != nil {
			entry.Key = b.bindExpr(el.Key)
		}
		entry.Value = b.bindExpr(el.Value)
		out.Elems = append(out.Elems, entry)
	}
	if typ.IsZero() && len(out.Elems) > 0 && out.Elems[0].Value != nil {
		out.Type = out.Elems[0].Value.Type
	}
	return out
}

func (b *graphBinder) bindFuncLit(e *ast.Expr) *ir.Operand {
	// Anonymous functions get a fresh slot space (their own FuncIR
	// at emit); save/restore the enclosing function's slot counter
	// and scopes so numbering stays independent.
	savedScopes, savedSlot := b.scopes, b.nextSlot
	b.scopes = []scopeFrame{}
	b.nextSlot = 0
	b.pushScope()
	lit := &ir.FuncLitIR{}
	for _, p := range e.Params {
		typ := b.reg.resolveType(p.Type, b.file.Path, b.reg.alloc, false, b.coll)
		slot := b.declare(p.Name, typ, p.Span)
		lit.Params = append(lit.Params, ir.ParamIR{Name: p.Name, Type: typ, Out: p.Out, Slot: slot, Span: p.Span})
	}
	if e.Result != nil {
		lit.Result = b.reg.resolveType(e.Result, b.file.Path, b.reg.alloc, false, b.coll)
	}
	for i := range e.Body {
		if s := b.bindStmt(&e.Body[i]); s != nil {
			lit.Body = append(lit.Body, *s)
		}
	}
	b.scopes, b.nextSlot = savedScopes, savedSlot
	typ := b.sigTypeRef(e.Params, e.Result, false)
	return &ir.Operand{Kind: ir.OpFuncLit, Span: e.Span, FuncLit: lit, Type: typ}
}

// --- calls ---

// calleeNameSpan returns the callee name token span stock uses as
// the call caller ID.
func calleeNameSpan(e *ast.Expr) contract.Span {
	if e == nil {
		return contract.Span{}
	}
	switch e.Kind {
	case ast.ExprIdent:
		if e.TailSpan.Line != 0 {
			return e.TailSpan
		}
		return e.Span
	case ast.ExprMember:
		if e.NameSpan.Line != 0 {
			return e.NameSpan
		}
	}
	return e.Span
}

func (b *graphBinder) bindCall(e *ast.Expr, stmtCall bool) *ir.Operand {
	callee := e.Func
	out := &ir.Operand{Kind: ir.OpCall, Span: e.Span, TokSpan: calleeNameSpan(callee)}

	// Resolve the callee shape first (without generic bindExpr
	// diagnostics for the callee root where a dedicated lookup
	// exists).
	var decl *ast.Decl
	var declFile string
	var target *ir.CallTarget
	var funcOp *ir.Operand

	switch {
	case callee.Kind == ast.ExprIdent && !strings.Contains(callee.Name, "."):
		name := callee.Name
		if lv, ok := b.lookupLocal(name); ok {
			funcOp = &ir.Operand{Kind: ir.OpName, Span: callee.Span, DeclSpan: lv.span, Name: name, IsLocal: true, Slot: lv.slot, Type: lv.typ}
			target = &ir.CallTarget{Kind: ir.CallVariable, Name: name}
		} else if ft, ok := b.fieldTypes[name]; ok && ft.Kind == ir.TypeFunc {
			funcOp = &ir.Operand{Kind: ir.OpName, Span: callee.Span, DeclSpan: b.fieldSpans[name], Name: name, IsField: true, Type: ft}
			target = &ir.CallTarget{Kind: ir.CallVariable, Name: name}
		} else if m, ok := b.funcDecls[name]; ok {
			funcOp = &ir.Operand{Kind: ir.OpName, Span: callee.Span, Name: name, Type: b.sigTypeRef(m.Params, m.Result, m.Async)}
			target = &ir.CallTarget{Kind: ir.CallFunc, Name: name, Site: b.file.Path + "\x00" + name,
				DeclPos: formatPos(displayPath(b.file.Path), m.Span)}
			decl, declFile = memberAsDecl(m), b.file.Path
		} else if info := b.reg.lookupFuncDecl(name, b.file.Path); info != nil {
			decl, declFile = info.decl, info.file
			target = b.reg.callTargetForFunc(info)
			funcOp = &ir.Operand{Kind: ir.OpName, Span: callee.Span, Name: name, Type: b.reg.sigTypeForDecl(info)}
		} else if id, ok := b.reg.gen.Mirror.UniqueAPI(name); ok && b.reg.apiVisible(name, b.file.Path) {
			target = &ir.CallTarget{Kind: ir.CallAPI, Name: name, APIID: id}
			funcOp = &ir.Operand{Kind: ir.OpName, Span: callee.Span, Name: name}
		}
	case callee.Kind == ast.ExprIdent && strings.Contains(callee.Name, "."):
		// Qualified/module call or method chain rooted at a value.
		parts := strings.Split(callee.Name, ".")
		handled := false
		if len(parts) == 2 {
			if _, shadowed := b.lookupLocal(parts[0]); !shadowed {
				if ginfo, m := b.reg.lookupGraphMemberFunc(parts[0], parts[1], b.file.Path); ginfo != nil {
					funcOp = &ir.Operand{
						Kind: ir.OpName, Span: callee.Span, Name: callee.Name,
						Text: blobID(b.reg.gen, ginfo.file),
						Type: b.sigTypeRef(m.Params, m.Result, m.Async),
					}
					target = &ir.CallTarget{
						Kind: ir.CallFunc, Name: m.Name, Method: m.Name,
						Site:    ginfo.file + "\x00" + ginfo.decl.Name + "\x00" + m.Name,
						DeclPos: formatPos(displayPath(ginfo.file), m.Span),
					}
					decl, declFile = memberAsDecl(m), ginfo.file
					handled = true
				}
			}
		}
		if !handled {
			op := b.bindQualifiedIdent(callee, callee.Name)
			funcOp = op
			if op.Call != nil {
				target = op.Call
			}
			if info := b.reg.lookupQualifiedFunc(callee.Name, b.file.Path); info != nil {
				decl, declFile = info.decl, info.file
				target = b.reg.callTargetForFunc(info)
				funcOp.Type = b.reg.sigTypeForDecl(info)
			}
		}
	case callee.Kind == ast.ExprMember:
		funcOp = b.bindMember(callee)
		if funcOp.Call != nil {
			target = funcOp.Call
		} else if funcOp.Target != nil {
			if mt, sigAst := b.reg.resolveMethod(funcOp.Target.Type, callee.Name, b.file.Path); mt != nil {
				target = mt
				_ = sigAst
			} else {
				target = &ir.CallTarget{Kind: ir.CallMethod, Name: callee.Name, Method: callee.Name}
			}
		}
	default:
		funcOp = b.bindExpr(callee)
		if funcOp != nil && funcOp.Call != nil {
			target = funcOp.Call
		}
	}

	if target == nil {
		code := "unresolved-name"
		if stmtCall {
			code = "unbound-call-statement"
		}
		b.coll.Errorf(code, b.file.Path, e.Span, "cannot resolve call target")
		target = &ir.CallTarget{Kind: ir.CallUnresolved, Name: calleeName(callee)}
	}
	out.Call = target
	out.Func = funcOp
	// Module-qualified builtin calls key their caller ID by the
	// qualifier token (stock's builtinPosition rule); cross-graph
	// and local calls keep the callee name token.
	if target.Kind == ir.CallAPI && callee.Kind == ast.ExprIdent && strings.Contains(callee.Name, ".") {
		out.TokSpan = callee.Span
	}
	if funcOp != nil {
		out.Type = callResultType(funcOp.Type, decl, b)
	}
	// Arity and platform checks when the callee declaration is known.
	// Mirror-only APIs (no AST decl) skip both: their signatures live
	// in the mirror, not in a form this binder should guess at.
	if decl != nil {
		required := 0
		for _, prm := range decl.Params {
			if prm.Default == nil {
				required++
			}
		}
		if len(e.Args) < required || len(e.Args) > len(decl.Params) {
			b.coll.Errorf("call-arity", b.file.Path, e.Span,
				"call to %s expects %d..%d arguments, got %d", decl.Name, required, len(decl.Params), len(e.Args))
		}
		if b.reg.gen.Descriptor.Features.EnforcePlatform {
			if dp, gp := decl.Platform(), b.decl.Platform(); dp != "" && gp != "" && dp != gp {
				b.coll.Errorf("platform-mismatch", b.file.Path, e.Span,
					"call to %s-only %s from %s graph", dp, decl.Name, gp)
			}
		}
	}
	// Arguments with out-var declarations and default filling.
	out.Args = b.bindCallArgs(e.Args, decl, declFile)
	return out
}

func callResultType(fnType ir.TypeRef, decl *ast.Decl, b *graphBinder) ir.TypeRef {
	if fnType.Kind == ir.TypeFunc && fnType.Func != nil {
		return fnType.Func.Result
	}
	if decl != nil && decl.Result != nil {
		return b.reg.resolveType(decl.Result, b.file.Path, b.reg.alloc, false, nil)
	}
	return ir.UnknownType()
}

func calleeName(e *ast.Expr) string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case ast.ExprIdent, ast.ExprMember:
		return e.Name
	case ast.ExprGeneric:
		return calleeName(e.Target)
	}
	return ""
}

func memberAsDecl(m *ast.Member) *ast.Decl {
	return &ast.Decl{Kind: ast.DeclFunc, Name: m.Name, Params: m.Params, Result: m.Result, Decorators: m.Decorators}
}

func (b *graphBinder) bindCallArgs(argExprs []*ast.Expr, decl *ast.Decl, declFile string) []*ir.Operand {
	var params []ast.Param
	if decl != nil {
		params = decl.Params
	}
	var args []*ir.Operand
	for i, ae := range argExprs {
		var expected ir.TypeRef
		hasExpected := false
		if i < len(params) && params[i].Type != nil {
			expected = b.reg.resolveType(params[i].Type, declFileOr(declFile, b.file.Path), b.reg.alloc, false, nil)
			hasExpected = true
		}
		args = append(args, b.bindCallArg(ae, expected, hasExpected))
	}
	// Fill defaults for omitted trailing parameters.
	for i := len(argExprs); i < len(params); i++ {
		if params[i].Default == nil {
			continue
		}
		args = append(args, b.bindDefault(declFileOr(declFile, b.file.Path), params[i].Default))
	}
	return args
}

func declFileOr(declFile, fallback string) string {
	if declFile != "" {
		return declFile
	}
	return fallback
}

func (b *graphBinder) bindCallArg(e *ast.Expr, expected ir.TypeRef, hasExpected bool) *ir.Operand {
	if e.Kind == ast.ExprOutVar {
		typ := expected
		if !hasExpected {
			typ = ir.UnknownType()
		}
		slot := b.declare(e.Name, typ, e.Span)
		return &ir.Operand{Kind: ir.OpOutVar, Span: e.Span, DeclSpan: e.Span, Name: e.Name, Slot: slot, Type: typ}
	}
	return b.bindExpr(e)
}

func (b *graphBinder) bindDefault(file string, e *ast.Expr) *ir.Operand {
	// Defaults are bound in their declaring file's scope (no locals
	// visible); literals dominate in practice.
	savedFile, savedScopes, savedFacts := b.file, b.scopes, b.facts
	if f := b.reg.fileOf(file); f != nil {
		b.file = f
	}
	b.scopes = nil
	b.facts = nil
	b.pushScope()
	op := b.bindExpr(e)
	b.scopes, b.facts, b.file = savedScopes, savedFacts, savedFile
	return op
}
