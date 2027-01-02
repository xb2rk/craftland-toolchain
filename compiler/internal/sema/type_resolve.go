package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// resolveType converts one AST domain type to its handle. The
// second result is false when the type does not resolve (unknown
// or ambiguous name, malformed generic arity); the handle is
// then invalid and callers diagnose at their own rule site.
//
// Named resolution order (namedTypeID for project decls,
// then the nullableDeclaration origin loop for editor/builtin):
// dialect carrier spellings win for unqualified scalar names;
// declarations are tried project-visible first, then editor,
// then builtin, in the kind order (type, enum, tuple,
// alias, component, funcpoint) intersected per origin below.
// Alias and funcpoint names stay Named handles — expansion and
// signature equivalence are assignability rules, not identity.
// resolveTypeFull is ResolveType plus the checker-context
// fallbacks for bare graph names in type positions: alias-
// to-module graph resolution first (graphImport: the
// alias need not equal the graph name), then a direct
// KindGraph lookup per origin. Checker type positions must
// use this entry (single owner for the fallback semantics);
// registry-internal resolution keeps plain ResolveType.
func (r *Registry) resolveTypeFull(from Module, dt ast.DomainType) (TypeHandle, bool) {
	if h, ok := r.resolveType(from, dt); ok {
		return h, true
	}
	// Qualified uses of shadow (unregistered project)
	// defines resolve to a permissive broken handle with
	// no use-site diagnostic (stock probes 2026-12-31);
	// the decl itself diagnoses in checkHeaderDecl.
	if dt.Qualifier != "" && dt.Type.Kind == ast.TypeNamed {
		if h, ok := r.shadowDefineHandle(from, dt); ok {
			return h, true
		}
	}
	if dt.Qualifier == "" && dt.Type.Kind == ast.TypeNamed {
		if h, ok := r.resolveGraphTypeArg(from, dt); ok {
			return h, true
		}
		for _, origin := range [3]Origin{OriginProject, OriginEditor, OriginBuiltin} {
			res := r.resolve(from, origin, KindGraph, dt.Type.Name, origin != OriginProject)
			if res.Status == LookupFound {
				return NamedType(res.Symbol.ID), true
			}
		}
	}
	return TypeHandle{}, false
}

// shadowDefineHandle resolves a qualified type name to
// the permissive broken handle when the qualifier's
// module declares a plain (shadow) define of that name.
func (r *Registry) shadowDefineHandle(from Module, dt ast.DomainType) (TypeHandle, bool) {
	for _, imp := range r.imports[from] {
		if imp.decl == nil || imp.decl.Alias != dt.Qualifier {
			continue
		}
		if _, isShadow := r.shadowDefines[imp.module][dt.Type.Name]; isShadow {
			// Cyclic/self-referential define chains do
			// not solve in stock: uses report
			// TypeUndefined at the use site (REA probes
			// 2027-01-02 alias_cycle2/alias_self_ref),
			// unlike solvable shadow defines whose
			// qualified uses stay silent.
			if r.shadowDefineCycles(imp.module, dt.Type.Name) {
				return TypeHandle{}, false
			}
			return NamedType(SymbolID{Module: imp.module, Kind: KindType, Name: dt.Type.Name}), true
		}
		return TypeHandle{}, false
	}
	return TypeHandle{}, false
}

// shadowDefineCycles follows bare shadow-define targets
// within one module and reports whether the chain cycles
// (including self-reference). Shadow defines carry no
// DeclInfo (never indexed), so the chain is tracked from
// the recorded bare targets instead.
func (r *Registry) shadowDefineCycles(module Module, name string) bool {
	visited := map[string]bool{}
	cur := name
	for {
		if visited[cur] {
			return true
		}
		visited[cur] = true
		next := r.shadowDefines[module][cur]
		if next == "" {
			return false
		}
		if _, ok := r.shadowDefines[module][next]; !ok {
			return false
		}
		cur = next
	}
}

// isShadowDefineHandle reports whether h is a permissive
// broken handle for an unregistered project define.
func (r *Registry) isShadowDefineHandle(h TypeHandle) bool {
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindType {
		return false
	}
	_, isShadow := r.shadowDefines[p.Target.Module][p.Target.Name]
	return isShadow
}

// isBrokenHandle reports whether h is permissive-broken:
// a shadow define, or a named enum whose [element] type
// failed to resolve at Build (EnumHasElement without
// EnumBase). Stock diagnoses such enums at their members
// and stays silent at use sites (probes 2026-12-31).
func (r *Registry) isBrokenHandle(h TypeHandle) bool {
	if r.isShadowDefineHandle(h) {
		return true
	}
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindEnum {
		return false
	}
	info, ok := r.infoOf(p.Target)
	return ok && info.EnumHasElement && !info.HasEnumBase
}

func (r *Registry) resolveType(from Module, dt ast.DomainType) (TypeHandle, bool) {
	switch dt.Type.Kind {
	case ast.TypeReserved:
		return scalarByName(dt.Type.Name)
	case ast.TypeNamed:
		return r.resolveNamedType(from, dt)
	case ast.TypeGeneric:
		return r.resolveGenericType(from, dt)
	case ast.TypeFunc:
		return r.resolveFuncType(from, dt)
	}
	return TypeHandle{}, false
}

func scalarByName(name string) (TypeHandle, bool) {
	row, ok := dialect.CarrierByName(name)
	if !ok {
		return TypeHandle{}, false
	}
	switch row.Type {
	case dialect.BuiltinList, dialect.BuiltinMap:
		// Generic families have no scalar identity.
		return TypeHandle{}, false
	case dialect.BuiltinEntity:
		// Bare entity is the empty entity generic (
		// stock probe: it resolves in every type position and
		// carries dialect pin 240; #38 item 4 decided against
		// ScalarType(BuiltinEntity) because the empty generic
		// is the load-bearing bare-entity handle across cast,
		// graph-refs, lower and emit).
		return GenericType(dialect.FamilyEntity, nil), true
	}
	return ScalarType(row.Type), true
}

func (r *Registry) resolveNamedType(from Module, dt ast.DomainType) (TypeHandle, bool) {
	name := dt.Type.Name
	if dt.Qualifier == "" {
		if h, ok := scalarByName(name); ok {
			return h, true
		}
	} else {
		name = dt.Qualifier + "." + name
	}
	id, ok := r.resolveNamedByAttempts(from, name, namedTypeAttempts)
	if !ok {
		return TypeHandle{}, false
	}
	// A define whose bare-named Domain chain cycles back
	// to itself (define A: B / define B: A) is not a usable
	// type in stock (probe 2026-12-30); reject the name so
	// every type position diagnoses uniformly.
	if info, isDef := r.infoOf(id); isDef && info.IsDefine && r.defineChainCycles(id) {
		return TypeHandle{}, false
	}
	return NamedType(id), true
}

// defineChainCycles reports whether following bare-named
// define Domains from id revisits a define in the chain.
func (r *Registry) defineChainCycles(id SymbolID) bool {
	seen := map[SymbolID]bool{}
	for {
		if seen[id] {
			return true
		}
		seen[id] = true
		info, ok := r.infoOf(id)
		if !ok || !info.IsDefine || info.DefineBareName == "" {
			return false
		}
		next, ok := r.resolveNamedByAttempts(id.Module, info.DefineBareName, namedTypeAttempts)
		if !ok {
			return false
		}
		id = next
	}
}

func (r *Registry) resolveGenericType(from Module, dt ast.DomainType) (TypeHandle, bool) {
	args := dt.Type.Args
	switch dt.Type.Family {
	case ast.FamilyList:
		if len(args) != 1 {
			return TypeHandle{}, false
		}
		elem, ok := r.resolveType(from, args[0])
		if !ok {
			return TypeHandle{}, false
		}
		return ListType(elem), true
	case ast.FamilyMap:
		if len(args) != 2 {
			return TypeHandle{}, false
		}
		key, ok1 := r.resolveType(from, args[0])
		elem, ok2 := r.resolveType(from, args[1])
		if !ok1 || !ok2 {
			return TypeHandle{}, false
		}
		return MapType(key, elem), true
	case ast.FamilyEntity:
		hs := make([]TypeHandle, 0, len(args))
		for _, a := range args {
			h, ok := r.resolveType(from, a)
			if !ok {
				// entity<Graph> is not a usable type in
				// stock (probe 2026-12-30: TypeUndefined
				// in param/local/cast positions, own graph
				// included) — graphs name themselves only
				// through postfix selectors (expr<Graph>.M),
				// which resolve via resolvePostfixArg, not
				// through this type resolution.
				return TypeHandle{}, false
			}
			hs = append(hs, h)
		}
		return GenericType(dialect.FamilyEntity, hs), true
	}
	return TypeHandle{}, false
}

func (r *Registry) resolveFuncType(from Module, dt ast.DomainType) (TypeHandle, bool) {
	ft := dt.Type.Func
	if ft == nil {
		return TypeHandle{}, false
	}
	params := make([]ParamType, 0, len(ft.Sig.Params))
	for _, p := range ft.Sig.Params {
		h, ok := r.resolveType(from, p.Type)
		if !ok {
			return TypeHandle{}, false
		}
		params = append(params, ParamType{Type: h, Out: p.Out})
	}
	var result TypeHandle
	hasResult := ft.Sig.Result != nil
	if hasResult {
		h, ok := r.resolveType(from, *ft.Sig.Result)
		if !ok {
			return TypeHandle{}, false
		}
		result = h
	}
	return FuncType(ft.Async, params, result, hasResult), true
}

// graphFirstKey keys graphInModule's first-match index.
type graphFirstKey struct {
	mod      Module
	instance bool
}

// buildDeclIndex indexes symbols by ID, first occurrence
// winning (the linear scan's semantics for duplicate IDs),
// and materializes the MembersOf slices plus the
// graphInModule first-match table (profile: linear scans
// and per-call member copies were top checker costs).
func (r *Registry) buildDeclIndex() {
	r.declIndex = make(map[SymbolID]int, len(r.symbols))
	for i := range r.symbols {
		if _, exists := r.declIndex[r.symbols[i].ID]; !exists {
			r.declIndex[r.symbols[i].ID] = i
		}
	}
	r.memberSymbols = make(map[SymbolID][]Symbol, len(r.members))
	for owner, idxs := range r.members {
		mems := make([]Symbol, len(idxs))
		for i, idx := range idxs {
			mems[i] = r.symbols[idx]
		}
		r.memberSymbols[owner] = mems
	}
	r.graphFirst = map[graphFirstKey]SymbolID{}
	// declOf stays here: graphFirst is indexed before
	// buildDeclInfo runs, so DeclInfo facts do not exist yet.
	for i := range r.symbols {
		s := &r.symbols[i]
		if s.ID.Kind != KindGraph || s.ID.Owner != "" {
			continue
		}
		d, ok := r.declOf(s.ID).(*ast.GraphDecl)
		if !ok {
			continue
		}
		key := graphFirstKey{mod: s.ID.Module, instance: !d.Static}
		if _, exists := r.graphFirst[key]; !exists {
			r.graphFirst[key] = s.ID
		}
	}
}

// declOf returns the AST node registered for id, or nil. It
// was the hottest scan in the fish-it profile (linear per
// call, nested inside graph lookups); the Build-time index
// makes it a map hit, with the scan kept as the fallback for
// registries assembled without Build.
func (r *Registry) declOf(id SymbolID) ast.Node {
	if r.declIndex != nil {
		if i, ok := r.declIndex[id]; ok {
			return r.symbols[i].Decl
		}
		return nil
	}
	for i := range r.symbols {
		if r.symbols[i].ID == id {
			return r.symbols[i].Decl
		}
	}
	return nil
}

// ScalarCarrier follows enum bases, alias targets (single-leaf),
// and nominal parents until a scalar carrier is reached. It reports false for reference-like
// types (collections, functions, tuples, components). Alias
// expansion here is a recorded handle-level delta: the
// string-level walk did not expand alias names.
func (r *Registry) ScalarCarrier(h TypeHandle) (dialect.BuiltinType, bool) {
	seen := map[SymbolID]bool{}
	for h.Valid() {
		switch p := h.Payload.(type) {
		case *ScalarTypePayload:
			return p.Carrier, true
		case *NamedTypePayload:
			if seen[p.Target] {
				return 0, false
			}
			seen[p.Target] = true
			info, hasInfo := r.infoOf(p.Target)
			if !hasInfo {
				return 0, false
			}
			switch {
			case info.HasEnumBase:
				h = info.EnumBase
			case info.IsDefine:
				if !info.DefineTarget.Valid() {
					return 0, false
				}
				h = info.DefineTarget
			case info.AliasExpr != nil:
				if !info.AliasLeaf.Valid() {
					return 0, false
				}
				h = info.AliasLeaf
			default:
				return 0, false
			}
		default:
			return 0, false
		}
	}
	return 0, false
}

// enumBaseHandle resolves an enum's storage base: the
// [element T] decorator when present, else the carrier
// inferred from the first member's literal kind (
// carrier.EnumBaseName inference, translated cases in
// TestScalarCarrierEnumInference), else int (: an enum
// without an explicit carrier is int-backed).
func (r *Registry) enumBaseHandle(d *ast.EnumDecl, from Module) (TypeHandle, bool) {
	for _, dec := range d.Decorators {
		if dec.Kind == ast.DecoratorElement && dec.Type != nil {
			return r.resolveType(from, *dec.Type)
		}
	}
	for _, m := range d.Members {
		if vl, ok := m.Value.(*ast.VectorLitExpr); ok && vl != nil {
			switch vl.Head {
			case "Vector2":
				return ScalarType(dialect.BuiltinVector2), true
			case "Vector3":
				return ScalarType(dialect.BuiltinVector3), true
			}
			break
		}
		lit, ok := m.Value.(*ast.LiteralExpr)
		if !ok {
			continue
		}
		switch lit.Kind {
		case ast.LitString, ast.LitRune:
			return ScalarType(dialect.BuiltinString), true
		case ast.LitColor:
			return ScalarType(dialect.BuiltinColor), true
		case ast.LitBool:
			return ScalarType(dialect.BuiltinBool), true
		case ast.LitFloat:
			return ScalarType(dialect.BuiltinFloat), true
		case ast.LitInt, ast.LitImag:
			return ScalarType(dialect.BuiltinInt), true
		}
		break
	}
	return ScalarType(dialect.BuiltinInt), true
}

// aliasLeafHandleExpr resolves a single-leaf alias chain
// link (parentheses unwrapped). Binary alias expressions
// have no single target handle and report false here;
// assignability evaluates them structurally in assign.go.
func (r *Registry) aliasLeafHandleExpr(expr ast.AliasExpr, from Module) (TypeHandle, bool) {
	for {
		switch e := expr.(type) {
		case *ast.AliasParenExpr:
			expr = e.Inner
		case *ast.AliasTypeExpr:
			return r.resolveType(from, e.Type)
		default:
			return TypeHandle{}, false
		}
	}
}

// nominalParentHandle returns the nominal parent of a named
// define/enum type: a KindType decl's declared domain type. The builtin
// mirror NominalBases join is deferred with wire-ID joins.
func (r *Registry) nominalParentHandle(h TypeHandle) (TypeHandle, bool) {
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindType {
		return TypeHandle{}, false
	}
	info, ok := r.infoOf(p.Target)
	if !ok || !info.IsDefine || !info.DefineTarget.Valid() {
		return TypeHandle{}, false
	}
	return info.DefineTarget, true
}
