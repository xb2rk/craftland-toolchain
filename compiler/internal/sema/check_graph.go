package sema

import (
	"sort"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
)

func (c *checker) checkFile(f *ast.File) {
	c.file = f
	c.mod = c.reg.SourceModule(f.Path)
	c.graph = nil
	c.hasGraph = false
	c.fields = nil
	c.partialSeen = map[string]bool{}
	c.remotePlatform = nil
	seenAliases := map[string]bool{}
	for _, im := range c.reg.ImportsOf(c.mod) {
		if im.Import == nil {
			continue
		}
		if im.Module.Path == "" {
			c.diag(RuleSemaImport, im.Import.Span(), "unresolved import %s", im.Import.Path)
			continue
		}
		if im.Import.Alias != "" {
			if seenAliases[im.Import.Alias] {
				c.diagk(RuleSemaImport, DiagKindPackageAliasDuplicate, im.Import.Span(),
					"The package import has a duplicate name, please modify the import alias: %s", im.Module.Path)
			}
			seenAliases[im.Import.Alias] = true
		}
		// Header files may not reference graph files
		// (stock Error_RefFcgInFcc + Error_PackageNotExist).
		if strings.HasSuffix(c.mod.Path, ".fcc") && strings.HasSuffix(im.Module.Path, ".fcg") {
			c.diagk(RuleSemaImport, DiagKindRefFcgInFcc, im.Import.Span(),
				"Reference to fcg files (%s) in fcc files (%s) is not allowed.", im.Module.Path, c.mod.Path)
			c.diagk(RuleSemaImport, DiagKindPackageNotExist, im.Import.Span(),
				"The referenced package does not exist: %s", im.Module.Path)
		}
		// Opposite-platform graph imports are themselves
		// the error (stock Error_ClientAndServerScriptRef
		// at the import, probes 2026-12-31 cs1-cs3):
		// client<->server only; platform-Any pairs pass.
		if f.Graph != nil && strings.HasSuffix(im.Module.Path, ".fcg") {
			mine := PlatformFromDecorators(f.Graph.Decorators)
			if mine != PlatformAny {
				if theirs := c.reg.graphPlatformOf(im.Module); theirs != PlatformAny && theirs != mine {
					c.diagk(RuleSemaImport, DiagKindClientServerRef, im.Import.Span(),
						"Client scripts and server scripts cannot call each other.")
					if c.remotePlatform == nil {
						c.remotePlatform = map[Module]bool{}
					}
					c.remotePlatform[im.Module] = true
				}
			}
		}
	}
	if f.Graph != nil {
		c.checkGraph(f.Graph)
	}
	c.checkDuplicateDecls(f)
	for _, d := range f.HeaderDecls {
		c.checkHeaderDecl(d)
	}
}

// graphPlatformOf returns the platform of the first
// graph declared in module (graph files declare one),
// PlatformAny when none exists.
func (r *Registry) graphPlatformOf(module Module) Platform {
	for i := range r.symbols {
		s := &r.symbols[i]
		if s.ID.Module == module && s.ID.Kind == KindGraph {
			if gd, ok := s.Decl.(*ast.GraphDecl); ok {
				return PlatformFromDecorators(gd.Decorators)
			}
			return PlatformAny
		}
	}
	return PlatformAny
}

// checkDuplicateDecls reports stock's IdentifierRedefinition
// for two top-level declarations sharing a name in one
// header file (probes 2026-12-31: duplicate enum/alias
// decls). Partial/abstract component parts legitimately
// share a name and are exempt.
func (c *checker) checkDuplicateDecls(f *ast.File) {
	seen := map[string]bool{}
	c.dupDeclNames = map[string]bool{}
	note := func(name string, span contract.Span) {
		if name == "" {
			return
		}
		if seen[name] {
			c.dupDeclNames[name] = true
			c.diag(RuleSemaDuplicate, span, "Identifier redefinition:%s", name)
		}
		seen[name] = true
	}
	for _, d := range f.HeaderDecls {
		switch h := d.(type) {
		case *ast.EnumDecl:
			// Stock anchors duplicate-enum redefinition
			// at the declaration keyword, unlike component
			// duplicates which anchor at the name
			// (REA probe 2027-01-02).
			span := h.Span()
			if span.StartLine == 0 {
				span = h.Name.Span()
			}
			note(h.Name.Type.Name, span)
		case *ast.AliasDecl:
			note(h.Name, h.Span())
		case *ast.DefineTypeDecl:
			note(h.Name.Name, h.Name.Span())
		case *ast.ComponentDecl:
			if h.Modifier == "" {
				note(h.Name.Type.Name, h.Name.Span())
			}
		case *ast.TupleDecl:
			note(h.Name.Type.Name, h.Name.Span())
		case *ast.FuncHeaderDecl:
			// Func headers are not redefinitions: stock
			// reports each project header as
			// Error_UserAPIInFCC only (REA probe
			// 2027-01-02, duplicate headers included).
		case *ast.EventHeaderDecl:
			// Duplicate event headers are not redefinitions:
			// identical signatures dedupe silently and
			// conflicting ones diagnose at the listener
			// binding (findEventHeader conflict).
		case *ast.DefineFuncPointDecl:
			note(h.Name.Name, h.Name.Span())
		}
	}
}

// isHeaderModule reports whether m is a project header
// (.fcc) module: the only modules stock's circular-import
// rule applies to.
func isHeaderModule(m Module) bool {
	return m.Origin == OriginProject && m.Path != "" &&
		strings.HasSuffix(strings.ToLower(m.Path), ".fcc")
}

// checkImportCycles reports stock's PackageCircularRef
// for each import edge that closes a cycle in the project
// HEADER (.fcc) import graph (deterministic module
// order). Graph (.fcg) import cycles are legal in stock
// (mutual, self, and longer cycles all compile; probes
// 2026-12-31 + real projects), and header->graph imports
// diagnose as RefFcgInFcc instead.
func (c *checker) checkImportCycles() {
	var mods []Module
	for m := range c.reg.modules {
		if isHeaderModule(m) {
			mods = append(mods, m)
		}
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].Path < mods[j].Path })
	const (
		white = 0
		gray  = 1
		black = 2
	)
	state := map[Module]int{}
	reported := map[[2]Module]bool{}
	var visit func(m Module)
	visit = func(m Module) {
		state[m] = gray
		for _, im := range c.reg.ImportsOf(m) {
			to := im.Module
			if !isHeaderModule(to) {
				continue
			}
			if state[to] == gray {
				key := [2]Module{m, to}
				if !reported[key] && im.Import != nil {
					reported[key] = true
					c.diagk(RuleSemaImport, DiagKindPackageCircularRef, im.Import.Span(),
						"There is a circular reference between %s and %s in the Import file", m.Path, to.Path)
				}
				continue
			}
			if state[to] == white {
				visit(to)
			}
		}
		state[m] = black
	}
	for _, m := range mods {
		if state[m] == white {
			visit(m)
		}
	}
}

// graphSymbol finds the registry identity of a graph decl in
// the current module (index order is deterministic).
func (c *checker) graphSymbol(name string) (SymbolID, bool) {
	res := c.reg.resolve(c.mod, c.mod.Origin, KindGraph, name, false)
	if res.Status == LookupFound {
		return res.Symbol.ID, true
	}
	return SymbolID{}, false
}

func (c *checker) checkGraph(g *ast.GraphDecl) {
	// [element] decorates enums only in stock's grammar
	// (probe 2026-12-30: on a graph it is a parse error).
	if dec, bad := hasElementDecorator(g.Decorators); bad {
		c.diag(RuleSemaUnhandled, dec.Span(), "[element] is only valid on enum declarations")
	}
	c.graph = g
	c.litErrSeen = false
	c.unresolvedSeen = false
	c.fields = map[string]fieldInfo{}
	// Platform context is the enclosing graph's decorator
	// platform: call/property points
	// inside check against it. Restored on exit (graphs nest
	// only via on-demand field inference, which mirrors this).
	savedGate := c.gate
	c.gate.Context = GraphPlatform(g.Decorators)
	defer func() { c.gate = savedGate }()
	if id, ok := c.graphSymbol(g.Name); ok {
		c.graphID = id
		c.hasGraph = true
	}
	c.checkGraphMemberDuplicates(g)
	c.pushScope()
	// Field pre-pass in source order: later fields may infer
	// from earlier ones, funcs see the complete field set.
	for _, d := range g.Body {
		if fd, ok := d.(*ast.FieldDecl); ok {
			c.checkFieldDecl(fd, true)
		}
	}
	c.popScope()
	for _, d := range g.Body {
		switch m := d.(type) {
		case *ast.FuncDecl:
			c.checkFuncDecl(m)
		case *ast.EventListenerDecl:
			c.checkEventListener(m)
		case *ast.FieldDecl:
			// done in pre-pass
		default:
			c.diag(RuleSemaUnhandled, d.Span(), "unhandled %s", humanConstruct(d))
		}
	}
}

// graphFieldType resolves a cross-graph field read through
// the GraphResolver (declared types first, then memoized
// on-demand inference; the main pass re-checks in source
// order, and Bag dedupe makes any repeated initializer
// diagnostic identical).
func (c *checker) graphFieldType(tgt GraphTarget, name string) (TypeHandle, bool) {
	return c.graphs.FieldType(tgt, name)
}

// inferGraphField is the GraphResolver's inference hook: it
// checks the owning graph's untyped field declaration in that
// graph's context and returns the inferred type. Memoization
// and cycle guards live in the resolver, not here.
func (c *checker) inferGraphField(tgt GraphTarget, name string) (TypeHandle, bool) {
	d, ok := c.reg.declOf(tgt.Graph).(*ast.GraphDecl)
	if !ok {
		return TypeHandle{}, false
	}
	var fd *ast.FieldDecl
	for i := range d.Body {
		if f, ok := d.Body[i].(*ast.FieldDecl); ok && f.Name == name {
			fd = f
			break
		}
	}
	if fd == nil {
		return TypeHandle{}, false
	}
	saveMod, saveGraph, saveID, saveHas, saveFields := c.mod, c.graph, c.graphID, c.hasGraph, c.fields
	saveGate := c.gate
	c.gate.Context = GraphPlatform(d.Decorators)
	c.mod, c.graph, c.graphID, c.hasGraph = tgt.Module, d, tgt.Graph, true
	c.fields = map[string]fieldInfo{}
	for i := range d.Body {
		f, ok := d.Body[i].(*ast.FieldDecl)
		if !ok || f == fd || f.Type == nil {
			continue
		}
		if h, ok := c.reg.resolveTypeFull(tgt.Module, *f.Type); ok {
			c.fields[f.Name] = fieldInfo{typ: h, hasType: true}
		}
	}
	c.pushScope()
	c.checkFieldDecl(fd, false)
	c.popScope()
	c.mod, c.graph, c.graphID, c.hasGraph, c.fields = saveMod, saveGraph, saveID, saveHas, saveFields
	c.gate = saveGate
	res := c.res.Fields[fd]
	return res.Type, res.HasType
}

// checkFieldDecl resolves one field's type (declared or
// inferred from its initializer) and records it in Fields and,
// for graph fields, the enclosing graph's field table.
func (c *checker) checkFieldDecl(fd *ast.FieldDecl, graphField bool) {
	var declared TypeHandle
	hasDeclared := false
	if fd.Type != nil {
		h, ok := c.resolveType(*fd.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, fd.Type.Span(), "unknown field type %s", fd.Type.Type.Name)
		} else {
			declared, hasDeclared = h, true
		}
	}
	var initT TypeHandle
	var initVal CastValue
	unresolvedBefore := c.unresolvedSeen
	if fd.Init != nil {
		// A field cannot initialize from itself (stock
		// Error_PropInitNotConst, probe 2026-12-30);
		// references to OTHER fields are legal.
		if id, isIdent := fd.Init.(*ast.IdentExpr); isIdent && id.Name == fd.Name {
			c.diagk(RuleSemaOperandInvalid, DiagKindFieldSelfInit, fd.NameSpan, "field %s cannot initialize from itself", fd.Name)
		}
		if hasDeclared {
			initVal = c.checkExprExpectedFull(fd.Init, declared)
		} else {
			initVal = c.checkExprFull(fd.Init)
		}
		initT = initVal.Type
		// Qualified cross-graph field references are not
		// constant initializers (stock
		// Error_PropInitNotConst at the field name,
		// probes 2026-12-31 p2/p8); bare own-field
		// references stay legal.
		if _, isMember := fd.Init.(*ast.MemberExpr); isMember {
			if r, ok := c.res.ByNode[fd.Init]; ok && r.HasRef &&
				(r.Ref.Kind == RefGraphField || r.Ref.Kind == RefSelfField) {
				c.diagk(RuleSemaOperandInvalid, DiagKindPropInitNotConst, fd.NameSpan, "field %s cannot initialize from a non-constant", fd.Name)
			}
		}
		if il, isIdentLit := fd.Init.(*ast.IdentLiteralExpr); isIdentLit {
			// `Graph.Field` in field-init position parses
			// as an ident literal over the graph type:
			// same non-constant rule, and the field's
			// declared type feeds the fit check (the
			// ident-literal value itself carries the
			// graph handle).
			if t, ok := c.resolveType(il.Type); ok {
				if id, isNamed := namedTarget(t); isNamed && id.Kind == KindGraph {
					c.diagk(RuleSemaOperandInvalid, DiagKindPropInitNotConst, fd.NameSpan, "field %s cannot initialize from a non-constant", fd.Name)
					if ft, ok2 := c.graphFieldType(GraphTarget{Graph: id}, il.Name); ok2 {
						initVal = RuntimeValue(ft)
						initT = ft
					}
				}
			}
		}
	}
	if hasDeclared && fd.Init != nil {
		// Fit diags anchor at the field name (stock
		// probes p7/p8/p9); an invalid-typed initializer
		// cascades as Nil like decl-init (p9), gated by
		// the per-function unresolved abort.
		fitValue := initVal
		if !initVal.Type.Valid() && initVal.Form.Kind != FormNil {
			fitValue = NilCastValue()
		}
		if vv := fitValue; !unresolvedBefore && !initVal.Form.BitwiseFailed &&
			!c.reg.compatibleValue(declared, vv, AssignCompat(false)) {
			actual := c.typeNameOf(initVal)
			if !initVal.Type.Valid() && initVal.Form.Kind != FormNil {
				actual = "Nil"
			}
			c.diagk(RuleSemaAssignMismatch, DiagKindInitializer, fd.NameSpan, "field %s initializer type mismatch: expected %s, actual %s", fd.Name, c.typeName(declared), actual)
		}
	}
	final := declared
	if !hasDeclared {
		final = initT
	}
	c.res.Fields[fd] = ResolvedField{Type: final, HasType: final.Valid()}
	if graphField && c.fields != nil {
		c.fields[fd.Name] = fieldInfo{typ: final, hasType: final.Valid()}
	}
}

// checkGraphMemberDuplicates rejects a second graph member
// under a name already used in the same graph: fields, funcs
// and event listeners share one member namespace in stock
// (Error_IdentifierRedefinition / Error_DuplicateIdentifier,
// probes 2026-12-30 — func/func, field/field, field/func and
// listener/listener duplicates all reject). Checking
// continues with the later declaration winning lookups.
//
// REA probes 2027-01-02 refine the presentation: same-kind
// field/func duplicates carry BOTH codes at the second
// declaration (redefinition from the checker pass,
// duplicate-identifier from the precompiler pass), while a
// field/func cross-kind collision carries only the
// redefinition. Listener duplicates carry only
// Error_DuplicateIdentifier at the listener keyword span,
// and only when the event header resolves (an undefined
// event reports CallUndefEvent per listener instead).
func (c *checker) checkGraphMemberDuplicates(g *ast.GraphDecl) {
	type memberKind int
	const (
		memberField memberKind = iota
		memberFunc
		memberListener
	)
	seen := map[string]memberKind{}
	mark := func(name string, kind memberKind, span contract.Span, listener *ast.EventListenerDecl) {
		if name == "" {
			return
		}
		prev, dup := seen[name]
		if !dup {
			seen[name] = kind
			return
		}
		if kind == memberListener || prev == memberListener {
			// Listener-involved collisions present as
			// duplicate-identifier only (stock
			// ExitEventDecl site), gated on the header
			// resolving for listener/listener pairs.
			if kind == memberListener && prev == memberListener {
				if _, ok := c.findEventHeader(listener); ok {
					c.diagk(RuleSemaDuplicate, DiagKindDuplicateIdentifier, listener.Span(),
						"There is a duplicate identifier defined: %s", name)
				}
				return
			}
			c.diag(RuleSemaDuplicate, span, "duplicate graph member %s", name)
			seen[name] = kind
			return
		}
		c.diag(RuleSemaDuplicate, span, "duplicate graph member %s", name)
		if prev == kind {
			c.diagk(RuleSemaDuplicate, DiagKindDuplicateIdentifier, span,
				"There is a duplicate identifier defined: %s", name)
		}
		seen[name] = kind
	}
	for _, d := range g.Body {
		switch m := d.(type) {
		case *ast.FieldDecl:
			mark(m.Name, memberField, m.NameSpan, nil)
		case *ast.FuncDecl:
			mark(m.Name, memberFunc, m.NameSpan, nil)
		case *ast.EventListenerDecl:
			if len(m.Segments) > 0 {
				mark(m.Segments[len(m.Segments)-1], memberListener, m.NameSpan, m)
			}
		}
	}
}

func (c *checker) checkFuncDecl(fn *ast.FuncDecl) {
	c.litErrSeen = false
	c.unresolvedSeen = false
	savedFnName, savedFnSpan := c.fnName, c.fnSpan
	c.fnName, c.fnSpan = fn.Name, fn.Span()
	defer func() { c.fnName, c.fnSpan = savedFnName, savedFnSpan }()
	sig := c.resolveSignature(fn.Sig, fn.Async, true)
	c.res.Sigs[fn] = sig
	c.pushScope()
	for _, p := range sig.Params {
		c.defineLocalChecked(p.Name, p.Type, p.HasType, p.NameSpan, p.DeclSpan)
	}
	// bindFunctionBody: async context follows function signature.
	c.rets = append(c.rets, retCtx{result: sig.Result, hasResult: sig.HasResult, async: sig.Async})
	savedLoops := c.loops
	c.loops = &LoopState{}
	if fn.Body != nil {
		c.checkBlockShared(fn.Body)
		// Stock Error_MissingReturn (probe 2026-12-30): a
		// result-declared named func needs at least one
		// syntactic return in its body (nested anon returns
		// count; a bare return satisfies this check and is
		// diagnosed separately as Error_MustReturnValue).
		if sig.HasResult && !bodyHasAnyReturn(fn.Body) {
			c.diagk(RuleSemaReturnMismatch, DiagKindMissingReturn, fn.Span(), "missing return statement in function %s", fn.Name)
		}
		c.checkOutParamsAssigned(sig, fn.Body)
	}
	c.loops = savedLoops
	c.rets = c.rets[:len(c.rets)-1]
	c.popScope()
}

func (c *checker) checkEventListener(ev *ast.EventListenerDecl) {
	// Params come from the listener's own declaration; the
	// matching event header (when present) supplies platform.
	platform := PlatformAny
	if c.graph != nil {
		platform = PlatformFromDecorators(c.graph.Decorators)
	}
	if hdr, ok := c.findEventHeader(ev); ok {
		platform = hdr.platform
		// Stock binds the listener against its header:
		// parameter count must match (Error_ArgsCountMissMatch)
		// and each parameter type must agree
		// (Error_AssignmentTypeNotMatch); parameter NAMES are
		// free (probes 2026-12-30).
		if hdr.hasDecl {
			if hdr.conflict {
				// Multiple distinct headers share this
				// event name: stock binds the listener
				// against none of them (ArgsCountMissMatch
				// at the listener name, probe
				// v1invalid_invalid-event-conflict).
				c.diagk(RuleSemaCallMode, DiagKindListenerArity, ev.NameSpan, "event listener parameter count does not match its header: expected %d, actual %d", len(hdr.params), len(ev.Params))
			} else if len(ev.Params) != len(hdr.params) {
				c.diagk(RuleSemaCallMode, DiagKindListenerArity, ev.NameSpan, "event listener parameter count does not match its header: expected %d, actual %d", len(hdr.params), len(ev.Params))
			} else {
				for i := range ev.Params {
					lh, lok := c.resolveType(ev.Params[i].Type)
					hh, hok := c.resolveType(hdr.params[i].Type)
					if lok && hok && !SameType(lh, hh) {
						c.diagk(RuleSemaAssignMismatch, DiagKindValueNotFit, ev.Params[i].Type.Span(), "event listener parameter %s type does not match its header: expected %s, actual %s", ev.Params[i].Name, c.typeName(hh), c.typeName(lh))
					}
				}
			}
		}
		if hdr.hasTarget {
			// Listener→header binding verdict for lower: lower copies the
			// target and
			// joins its allocated/mirror ID, never resolving
			// the header itself.
			c.record(ev, Resolved{Ref: NewEventValueRef(hdr.target), HasRef: true})
		}
	} else {
		// No header declares this event name: stock
		// diagnoses the listener binding itself
		// (Error_CallUndefEvent at the event name,
		// probes 2026-12-31 c2/c3).
		evName := ""
		if len(ev.Segments) > 0 {
			evName = ev.Segments[len(ev.Segments)-1]
		}
		c.diagk(RuleSemaCallMode, DiagKindCallUndefEvent, ev.NameSpan, "Cannot call undefined Event:%s", evName)
	}
	listenerName := ""
	if len(ev.Segments) > 0 {
		listenerName = ev.Segments[len(ev.Segments)-1]
	}
	if v := c.gate.Check(platform, PointListener, listenerName); v != nil {
		msg, kind := platformMessage(v)
		// Stock anchors listener platform errors at the
		// event keyword, not the listener name
		// (probe v1invalid_invalid-declaration-platform).
		c.diagk(RuleSemaPlatform, kind, ev.Span(), "%s", msg)
	}
	c.pushScope()
	for _, p := range ev.Params {
		h, ok := c.resolveType(p.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, p.Type.Span(), "unknown event param type %s", p.Type.Type.Name)
		}
		c.defineLocalChecked(p.Name, h, ok, p.NameSpan, p.NameSpan)
	}
	// bindFunctionBody(listener): event handler body is async context.
	c.rets = append(c.rets, retCtx{async: true, event: true})
	savedLoops := c.loops
	c.loops = &LoopState{}
	if ev.Body != nil {
		c.checkBlockShared(ev.Body)
	}
	c.loops = savedLoops
	c.rets = c.rets[:len(c.rets)-1]
	c.popScope()
}

type eventHeaderInfo struct {
	platform  Platform
	params    []ast.Param
	target    SymbolID
	hasTarget bool
	hasDecl   bool // an AST EventHeaderDecl was found (params authoritative)
	// conflict marks multiple distinct signatures under
	// one event name (identical duplicates dedupe silently).
	conflict bool
}

// findEventHeader looks up the header declaring this listener's
// event (own module first, then builtin) for platform facts.
// Duplicate headers with identical signatures dedupe to the
// first; distinct signatures under one name mark conflict
// (the listener diag, not a redefinition at the decls).
func (c *checker) findEventHeader(ev *ast.EventListenerDecl) (eventHeaderInfo, bool) {
	name := ""
	if len(ev.Segments) > 0 {
		name = ev.Segments[len(ev.Segments)-1]
	}
	qualifier := ""
	if len(ev.Segments) > 1 {
		qualifier = ev.Segments[0]
	}
	qualified := name
	if qualifier != "" {
		qualified = qualifier + "." + name
	}
	for _, origin := range [3]Origin{OriginProject, OriginBuiltin, OriginEditor} {
		res := c.reg.resolve(c.mod, origin, KindEvent, qualified, origin != OriginProject)
		if res.Status == LookupFound {
			if hd, ok := res.Symbol.Decl.(*ast.EventHeaderDecl); ok {
				return eventHeaderInfo{
					platform: PlatformFromDecorators(hd.Decorators), params: hd.Params,
					target: res.Symbol.ID, hasTarget: true, hasDecl: true,
				}, true
			}
			return eventHeaderInfo{target: res.Symbol.ID, hasTarget: true}, true
		}
		if res.Status == LookupAmbiguous {
			var distinct []eventHeaderInfo
			seenSig := map[string]bool{}
			for _, cand := range res.Candidates {
				hd, isDecl := cand.Decl.(*ast.EventHeaderDecl)
				var info eventHeaderInfo
				var key string
				if isDecl {
					info = eventHeaderInfo{
						platform: PlatformFromDecorators(hd.Decorators), params: hd.Params,
						target: cand.ID, hasTarget: true, hasDecl: true,
					}
					key = c.eventSigKey(hd)
				} else {
					info = eventHeaderInfo{target: cand.ID, hasTarget: true}
					key = "decl:" + cand.ID.String()
				}
				if !seenSig[key] {
					seenSig[key] = true
					distinct = append(distinct, info)
				}
			}
			if len(distinct) == 0 {
				continue
			}
			distinct[0].conflict = len(distinct) > 1
			return distinct[0], true
		}
	}
	return eventHeaderInfo{}, false
}

// eventSigKey renders a header signature identity for
// duplicate-header dedupe (parameter type identities in
// order; names excluded like func-class identity).
func (c *checker) eventSigKey(hd *ast.EventHeaderDecl) string {
	parts := make([]string, len(hd.Params))
	for i, p := range hd.Params {
		if h, ok := c.reg.resolveTypeFull(c.mod, p.Type); ok {
			parts[i] = c.reg.typeIdentity(h)
		} else {
			parts[i] = p.Type.Qualifier + "." + p.Type.Type.Name
		}
	}
	return strings.Join(parts, ",")
}

// paramDeclSpan is the wire declPos anchor for a parameter:
// out params sit on the `out` keyword (the param node's span
// starts there), everything else on the name token.
func paramDeclSpan(p ast.ParamWithOut) contract.Span {
	if p.Out {
		if sp := p.Span(); sp.Path != "" && sp.StartLine > 0 {
			return sp
		}
	}
	return p.NameSpan
}

// resolveSignature resolves every type position of a signature
// and checks default values. Defaults are checked with no
// frame (they are basic literals by grammar). allowDefaults
// is false for anonymous funcs and funcpoint types, where
// stock rejects defaulted parameters outright
// (Error_NotSupportFeature, probes 2026-12-31); a required
// parameter after a defaulted one rejects in every context
// (Error_RequiredParamAfterDefault).
func (c *checker) resolveSignature(sig ast.Signature, async bool, allowDefaults bool) ResolvedSig {
	out := ResolvedSig{Async: async}
	// GRAMMAR §4.7 + stock Error_NoReturnInAsyncFunc (lab
	// S017): an async func must not declare a result type;
	// results travel via out params instead.
	if async && sig.Result != nil {
		c.diagk(RuleSemaReturnMismatch, DiagKindAsyncReturn, sig.Result.Span(), "async func must not declare a result type")
	}
	seenDefault := false
	for _, p := range sig.Params {
		rp := ResolvedParam{Name: p.Name, NameSpan: p.NameSpan, DeclSpan: paramDeclSpan(p), Out: p.Out}
		h, ok := c.resolveType(p.Type)
		if !ok {
			// Stock anchors unknown parameter types at
			// the parameter name, not the type token
			// (probes 2026-12-31: I0P1 Graph 4:12).
			// Generic arguments report first (arg-token
			// diag paired with the whole-type diag), and
			// the first bad parameter aborts the rest of
			// the signature (probe f5: second bad param
			// stays silent in stock).
			c.diagGenericArgFailures(p.Type)
			span := p.NameSpan
			if span.StartLine == 0 {
				span = p.Type.Span()
			}
			c.diag(RuleSemaTypeUnknown, span, "unknown parameter type %s", p.Type.Type.Name)
			// A signature resolution failure aborts the
			// function body like an unresolved name
			// (stock u5f: body member diags stay silent).
			c.unresolvedSeen = true
			out.Params = append(out.Params, rp)
			// The result type still resolves silently so
			// the body keeps its return context (stock
			// aborts the remaining signature diags, not
			// the result shape).
			if sig.Result != nil {
				if h, ok := c.resolveType(*sig.Result); ok {
					out.Result, out.HasResult = h, true
				}
			}
			return out
		} else {
			rp.Type, rp.HasType = h, true
		}
		if p.Default == nil && seenDefault {
			c.diagk(RuleSemaCallMode, DiagKindRequiredAfterDefault, p.NameSpan, "Required parameter '%s' cannot follow a parameter with a default value", p.Name)
		}
		if p.Default != nil {
			seenDefault = true
			if !allowDefaults {
				c.diagk(RuleSemaCallMode, DiagKindDefaultNotSupported, p.NameSpan, "Features not yet supported by the compiler:default parameters in anonymous functions or func point types")
			}
			rp.HasDefault = true
			// Stock: out params cannot carry defaults
			// (Error_DefaultValueOnOutParam, probe
			// 2026-12-30), and a literal default must fit
			// the parameter type under the plain assign
			// context (Error_AssignmentTypeNotMatch:
			// float-lit/nil for int reject; int for float
			// and string for object accept).
			if p.Out {
				c.diagk(RuleSemaCallMode, DiagKindOutParam, p.Default.Span(), "out parameter %s cannot have a default value", p.Name)
			}
			dv := c.checkExprFull(p.Default)
			if rp.HasType {
				if vv := dv; (vv.Type.Valid() || vv.Form.Kind == FormNil) &&
					!c.reg.compatibleValue(rp.Type, vv, AssignCompat(false)) {
					c.diagk(RuleSemaAssignMismatch, DiagKindValueNotFit, p.Default.Span(), "default value does not fit parameter %s type %s: actual %s", p.Name, c.typeName(rp.Type), c.typeNameOf(vv))
				}
			}
			if r, ok2 := c.res.ByNode[p.Default]; ok2 {
				rr := r
				rp.Default = &rr
			}
		}
		out.Params = append(out.Params, rp)
	}
	if sig.Result != nil {
		h, ok := c.resolveType(*sig.Result)
		if !ok {
			c.diagGenericArgFailures(*sig.Result)
			c.diag(RuleSemaTypeUnknown, sig.Result.Span(), "unknown result type %s", sig.Result.Type.Name)
			c.unresolvedSeen = true
			// A declared-but-unresolvable result type
			// still gives the body a value-return context
			// (stock f3: no void-return diag follows).
			out.HasResult = true
		} else {
			out.Result, out.HasResult = h, true
		}
	}
	return out
}

func funcHandleFromSig(sig ResolvedSig) TypeHandle {
	return FuncType(sig.Async, func() []ParamType {
		var ps []ParamType
		for _, prm := range sig.Params {
			ps = append(ps, ParamType{Type: prm.Type, Out: prm.Out})
		}
		return ps
	}(), sig.Result, sig.HasResult)
}
