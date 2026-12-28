package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// ResolveType converts one AST domain type to its handle. The
// second result is false when the type does not resolve (unknown
// or ambiguous name, malformed generic arity); the handle is
// then invalid and callers diagnose at their own rule site.
//
// Named resolution order (V1 namedTypeID for project decls,
// then the nullableDeclaration origin loop for editor/builtin):
// dialect carrier spellings win for unqualified scalar names;
// declarations are tried project-visible first, then editor,
// then builtin, in the V1 kind order (type, enum, tuple,
// alias, component, funcpoint) intersected per origin below.
// Alias and funcpoint names stay Named handles — expansion and
// signature equivalence are assignability rules, not identity.
func (r *Registry) ResolveType(from Module, dt ast.DomainType) (TypeHandle, bool) {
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
		// Bare entity is the empty entity generic (Phase 7
		// stock probe: it resolves in every type position and
		// carries dialect pin 240; #38 item 4 decided against
		// ScalarType(BuiltinEntity) because the empty generic
		// is the load-bearing bare-entity handle across cast,
		// graph-refs, lower and emit).
		return GenericType("entity", nil), true
	}
	return ScalarType(row.Type), true
}

// Named lookup attempts are data-driven (Pattern G). Each row is
// (origin, kind, prelude). Order is semantic (V1).
type namedAttempt struct {
	origin  Origin
	kind    Kind
	prelude bool
}

var namedTypeAttempts = []namedAttempt{
	{OriginProject, KindType, false},
	{OriginProject, KindEnum, false},
	{OriginProject, KindTuple, false},
	{OriginProject, KindAlias, false},
	{OriginProject, KindComponent, false},
	{OriginProject, KindFuncPoint, false},
	{OriginEditor, KindType, true},
	{OriginEditor, KindEnum, true},
	{OriginEditor, KindTuple, true},
	{OriginEditor, KindComponent, true},
	{OriginBuiltin, KindType, true},
	{OriginBuiltin, KindEnum, true},
	{OriginBuiltin, KindTuple, true},
	{OriginBuiltin, KindComponent, true},
	{OriginBuiltin, KindAlias, true},
}

// resolveNamedByAttempts returns the first found symbol by
// ordered attempts; ambiguous/found stop the scan.
func (r *Registry) resolveNamedByAttempts(from Module, name string, attempts []namedAttempt) (SymbolID, bool) {
	for _, at := range attempts {
		res := r.Resolve(from, at.origin, at.kind, name, at.prelude)
		if res.Status == LookupAmbiguous {
			return SymbolID{}, false
		}
		if res.Status == LookupFound {
			return res.Symbol.ID, true
		}
	}
	return SymbolID{}, false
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
	return NamedType(id), true
}

func (r *Registry) resolveGenericType(from Module, dt ast.DomainType) (TypeHandle, bool) {
	args := dt.Type.Args
	switch dt.Type.Family {
	case ast.FamilyList:
		if len(args) != 1 {
			return TypeHandle{}, false
		}
		elem, ok := r.ResolveType(from, args[0])
		if !ok {
			return TypeHandle{}, false
		}
		return ListType(elem), true
	case ast.FamilyMap:
		if len(args) != 2 {
			return TypeHandle{}, false
		}
		key, ok1 := r.ResolveType(from, args[0])
		elem, ok2 := r.ResolveType(from, args[1])
		if !ok1 || !ok2 {
			return TypeHandle{}, false
		}
		return MapType(key, elem), true
	case ast.FamilyEntity:
		hs := make([]TypeHandle, 0, len(args))
		for _, a := range args {
			h, ok := r.ResolveType(from, a)
			if !ok {
				// entity<Graph>: graph names are not value
				// types (named attempts exclude KindGraph),
				// but they are valid entity arguments (V1
				// typid graphImport branch).
				h, ok = r.resolveGraphTypeArg(from, a)
			}
			if !ok {
				return TypeHandle{}, false
			}
			hs = append(hs, h)
		}
		return GenericType("entity", hs), true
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
		h, ok := r.ResolveType(from, p.Type)
		if !ok {
			return TypeHandle{}, false
		}
		params = append(params, ParamType{Type: h, Out: p.Out})
	}
	var result TypeHandle
	hasResult := ft.Sig.Result != nil
	if hasResult {
		h, ok := r.ResolveType(from, *ft.Sig.Result)
		if !ok {
			return TypeHandle{}, false
		}
		result = h
	}
	return FuncType(ft.Async, params, result, hasResult), true
}

// declOf returns the AST node registered for id, or nil.
func (r *Registry) declOf(id SymbolID) ast.Node {
	for i := range r.symbols {
		if r.symbols[i].ID == id {
			return r.symbols[i].Decl
		}
	}
	return nil
}

// ScalarCarrier follows enum bases, alias targets (single-leaf),
// and nominal parents until a scalar carrier is reached
// (V1 scalarCarrier). It reports false for reference-like
// types (collections, functions, tuples, components). Alias
// expansion here is a recorded handle-level delta: V1's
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
			switch d := r.declOf(p.Target).(type) {
			case *ast.EnumDecl:
				base, ok := r.enumBaseHandle(d, moduleOf(p.Target))
				if !ok {
					return 0, false
				}
				h = base
			case *ast.DefineTypeDecl:
				if d.Domain == nil {
					return 0, false
				}
				parent, ok := r.ResolveType(moduleOf(p.Target), *d.Domain)
				if !ok {
					return 0, false
				}
				h = parent
			case *ast.AliasDecl:
				target, ok := r.aliasLeafHandle(d, moduleOf(p.Target))
				if !ok {
					return 0, false
				}
				h = target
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
// inferred from the first member's literal kind (V1
// carrier.EnumBaseName inference, translated cases in
// TestScalarCarrierEnumInference), else int (V1: an enum
// without an explicit carrier is int-backed).
func (r *Registry) enumBaseHandle(d *ast.EnumDecl, from Module) (TypeHandle, bool) {
	for _, dec := range d.Decorators {
		if dec.Kind == ast.DecoratorElement && dec.Type != nil {
			return r.ResolveType(from, *dec.Type)
		}
	}
	for _, m := range d.Members {
		lit, ok := m.Value.(*ast.LiteralExpr)
		if !ok {
			continue
		}
		switch lit.Kind {
		case ast.LitString, ast.LitRune:
			return ScalarType(dialect.BuiltinString), true
		case ast.LitColor:
			return ScalarType(dialect.BuiltinColor), true
		case ast.LitInt, ast.LitFloat, ast.LitImag, ast.LitBool:
			// int-backed per V1 inference for numeric members;
			// float/bool members are rejected by the enum
			// family, not silently typed here.
			return ScalarType(dialect.BuiltinInt), true
		}
		break
	}
	return ScalarType(dialect.BuiltinInt), true
}

// aliasLeafHandle resolves a single-leaf alias chain link
// (parentheses unwrapped). Binary alias expressions have no
// single target handle and report false here; assignability
// evaluates them structurally in assign.go.
func (r *Registry) aliasLeafHandle(d *ast.AliasDecl, from Module) (TypeHandle, bool) {
	expr := d.Type
	for {
		switch e := expr.(type) {
		case *ast.AliasParenExpr:
			expr = e.Inner
		case *ast.AliasTypeExpr:
			return r.ResolveType(from, e.Type)
		default:
			return TypeHandle{}, false
		}
	}
}

// nominalParentHandle returns the nominal parent of a named
// define/enum type: a KindType decl's declared domain type
// (V1 nominalParents' project branch). The builtin mirror
// NominalBases join is deferred with wire-ID joins.
func (r *Registry) nominalParentHandle(h TypeHandle) (TypeHandle, bool) {
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindType {
		return TypeHandle{}, false
	}
	d, ok := r.declOf(p.Target).(*ast.DefineTypeDecl)
	if !ok || d.Domain == nil {
		return TypeHandle{}, false
	}
	return r.ResolveType(moduleOf(p.Target), *d.Domain)
}
