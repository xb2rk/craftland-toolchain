package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// NilAssignable reports whether nil may be assigned to a
// target of type want (V1 nullableDeclaration): string, Type,
// Color, and object carriers, aliases, function types,
// tuples, and components are nullable; a define type is
// nullable unless declared [notnull]; enums and numeric/bool
// scalars are not.
// Phase 7 stock probe adds: entity generics (bare and <T>)
// and List/Map collections accept nil (V1 operandAssignable
// isEntity/collection nil branch). The object carrier also
// accepts nil: V1 canAssign's object rule fires before the
// nullable check (want=="object" wins even for nil operands).
func (r *Registry) NilAssignable(want TypeHandle) bool {
	if !want.Valid() {
		return false
	}
	switch p := want.Payload.(type) {
	case *ScalarTypePayload:
		// Stock probe (OB56): string and object accept nil in
		// var-init/assign positions; int/float/bool/int64 do not.
		return want.Class == TypeScalar &&
			(p.Carrier == dialect.BuiltinString || p.Carrier == dialect.BuiltinTypeType ||
				p.Carrier == dialect.BuiltinColor || p.Carrier == dialect.BuiltinObject)
	case *NamedTypePayload:
		switch p.Target.Kind {
		case KindAlias, KindFuncPoint, KindTuple, KindComponent:
			return true
		case KindType:
			d, ok := r.declOf(p.Target).(*ast.DefineTypeDecl)
			return ok && !hasNotNull(d.Decorators)
		}
		return false
	case *FuncTypePayload:
		return want.Class == TypeFunc
	case *ListTypePayload:
		return want.Class == TypeList
	case *MapTypePayload:
		return want.Class == TypeMap
	case *GenericTypePayload:
		// Entity views (bare and <T>) accept nil (V1
		// operandAssignable isEntity branch; Phase 7 stock
		// probe accepted var v entity<LevelObject> = nil).
		return want.Class == TypeGeneric && p.Family == dialect.FamilyEntity
	}
	return false
}

// entityViewArg returns the component argument of an
// entity<Comp> handle.
func entityViewArg(h TypeHandle) (TypeHandle, bool) {
	p, ok := h.Payload.(*GenericTypePayload)
	if !ok || h.Class != TypeGeneric || p.Family != dialect.FamilyEntity || len(p.Args) != 1 {
		return TypeHandle{}, false
	}
	return p.Args[0], true
}

// isRootEntityView reports the entity<Entity> handle: V1
// rootEntityType's second form. Typed spelling of the text
// rule: an entity view whose single argument is the component
// named Entity (any origin — V1 compared type text).
func isRootEntityView(h TypeHandle) bool {
	arg, ok := entityViewArg(h)
	if !ok {
		return false
	}
	p, ok := arg.Payload.(*NamedTypePayload)
	return ok && p.Target.Kind == KindComponent && p.Target.Name == "Entity"
}

// entityViewAssignable ports V1 entityComponentAssignable
// (bind/replication.go) + the root branch of canAssign
// (bind/binding_types.go): want entity<Base> accepts actual
// entity<Comp> when Comp combines Base, transitively, over
// [combine …] decorators collected from every split part of
// Comp in every origin (V1 BS.ComponentBases accumulation).
func (r *Registry) entityViewAssignable(want, actual TypeHandle) bool {
	if !isEntityGeneric(want) || !isEntityGeneric(actual) {
		return false
	}
	if isRootEntityView(want) {
		return true
	}
	wantArg, wok := entityViewArg(want)
	actualArg, aok := entityViewArg(actual)
	if !wok || !aok {
		return false
	}
	wp, ok1 := wantArg.Payload.(*NamedTypePayload)
	ap, ok2 := actualArg.Payload.(*NamedTypePayload)
	if !ok1 || !ok2 || wp.Target.Kind != KindComponent || ap.Target.Kind != KindComponent {
		return false
	}
	seen := map[SymbolID]bool{}
	var extends func(cur TypeHandle) bool
	extends = func(cur TypeHandle) bool {
		p := cur.Payload.(*NamedTypePayload)
		if seen[p.Target] {
			return false
		}
		seen[p.Target] = true
		if SameType(cur, wantArg) {
			return true
		}
		// Cross-tier identity (SameComponent, components.go).
		if wp2, ok := wantArg.Payload.(*NamedTypePayload); ok && SameComponent(p.Target, wp2.Target) {
			return true
		}
		for _, base := range r.ComponentBases(p.Target.Name) {
			if extends(base) {
				return true
			}
		}
		return false
	}
	return extends(actualArg)
}

// isBareEntity reports the empty entity generic handle.
func isBareEntity(h TypeHandle) bool {
	p, ok := h.Payload.(*GenericTypePayload)
	return ok && h.Class == TypeGeneric && p.Family == dialect.FamilyEntity && len(p.Args) == 0
}

// isEntityGeneric reports any entity generic handle, bare or
// with one argument.
func isEntityGeneric(h TypeHandle) bool {
	p, ok := h.Payload.(*GenericTypePayload)
	return ok && h.Class == TypeGeneric && p.Family == dialect.FamilyEntity && len(p.Args) <= 1
}

func hasNotNull(decs []ast.Decorator) bool {
	for _, d := range decs {
		if d.Kind == ast.DecoratorCustom && d.Name == "notnull" {
			return true
		}
	}
	return false
}
