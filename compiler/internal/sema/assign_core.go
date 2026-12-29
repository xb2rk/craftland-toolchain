package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// noStringRule suppresses the want==string branch. Alias leaf
// evaluation passes it set: V1 aliasAccepts checks leaves with
// operandAssignable, which has no string rule, while direct
// assignment (and container element checks, which recurse
// through assignmentCompatibleAtMode) do apply it.
func (r *Registry) assignable(want, actual TypeHandle, inContainer, noStringRule bool, seen map[SymbolID]bool) bool {
	if !want.Valid() || !actual.Valid() {
		return false
	}
	if SameType(want, actual) {
		return true
	}
	// Builtin named parts sharing one mirror ID are the same
	// type (stock deprecated aliases: CustomHudWidgetID/
	// CustomUIWidgetID, PlayerUISwitchType/DefaultUIType;
	// V1 sameBuiltinType). Stock probes P2/P4 (Increment 0).
	if r.sameMirrorNamed(want, actual) {
		return true
	}
	// V1 canAssign top-of-operandAssignable: object accepts any
	// valid actual; Number accepts the numeric carriers.
	// Stock probes P3b/P3c/P5d/P5f widen V1's int/float/Number
	// set with int64 and BigFloat (Number is the numeric union).
	if wp, ok := want.Payload.(*ScalarTypePayload); ok && want.Class == TypeScalar {
		switch wp.Carrier {
		case dialect.BuiltinObject:
			return true
		case dialect.BuiltinNumber:
			if ac, ok := scalarCarrierOf(actual); ok {
				switch ac {
				case dialect.BuiltinInt, dialect.BuiltinInt64, dialect.BuiltinFloat, dialect.BuiltinNumber, dialect.BuiltinBigFloat:
					return true
				}
			}
		}
	}
	// Bare entity accepts any entity-view actual, never the
	// reverse (V1 canAssign rootEntityType rule; Phase 7 stock
	// probe rejected bare -> entity<Comp>).
	if isBareEntity(want) && isEntityGeneric(actual) {
		return true
	}
	// Entity views: entity<Entity> is the root view accepting
	// every entity view (V1 canAssign rootEntityType), and a
	// [combine Base] component view assigns to its base view
	// transitively (V1 entityComponentAssignable). Reverse
	// directions reject.
	if r.entityViewAssignable(want, actual) {
		return true
	}
	// string accepts any valid actual (V1
	// assignmentCompatibleAtMode checks typ=="string" before
	// alias expansion on either side: a binary-alias actual
	// such as StringOrLocString flows to string). Suppressed
	// for alias leaves (noStringRule, see below).
	if wp, ok := want.Payload.(*ScalarTypePayload); ok && !noStringRule && wp.Carrier == dialect.BuiltinString && want.Class == TypeScalar {
		return true
	}
	// Alias on the want side: evaluate the alias expression
	// against the actual type (V1 aliasAccepts).
	if p, ok := want.Payload.(*NamedTypePayload); ok && p.Target.Kind == KindAlias {
		d, ok := r.declOf(p.Target).(*ast.AliasDecl)
		if !ok || seen[p.Target] {
			return false
		}
		seen[p.Target] = true
		defer delete(seen, p.Target)
		return r.aliasAcceptsTypes(d, moduleOf(p.Target), d.Type, actual, inContainer, true, seen)
	}
	// Alias on the actual side: single-leaf aliases expand to
	// their target; binary aliases have no single target type.
	// Cyclic alias pairs fail closed via the same seen guard
	// as the want side (Phase 7 audit: unbounded recursion).
	if p, ok := actual.Payload.(*NamedTypePayload); ok && p.Target.Kind == KindAlias {
		if seen[p.Target] {
			return false
		}
		d, ok := r.declOf(p.Target).(*ast.AliasDecl)
		if !ok {
			return false
		}
		seen[p.Target] = true
		defer delete(seen, p.Target)
		target, ok := r.aliasLeafHandle(d, moduleOf(p.Target))
		if !ok {
			return false
		}
		return r.assignable(want, target, inContainer, noStringRule, seen)
	}
	// Function types compare by signature (V1 sameFunctionType).
	if wf, wok := r.funcSignatureOf(want); wok || isFuncish(actual) {
		af, aok := r.funcSignatureOf(actual)
		return wok && aok && sameFuncSignature(wf, af)
	}
	// Enum value flows to its storage carrier (V1 enumScalar
	// branch); nominal chains reach the same rule through
	// ScalarCarrier on the way to object roots.
	if wp, ok := want.Payload.(*ScalarTypePayload); ok && want.Class == TypeScalar {
		if sc, sok := r.ScalarCarrier(actual); sok && sc == wp.Carrier {
			return true
		}
	}
	// Strict ID-pair conversions by dialect pin.
	if strictIDPair(want, actual, inContainer) {
		return true
	}
	// Nominal inheritance: want appears in actual's parent chain.
	if r.nominalAssignable(want, actual) {
		return true
	}
	// Enum values flow to their element type (V1
	// declarationValueAssignable's enumElementType branch):
	// covers [element T] define targets the scalar-carrier
	// branch above cannot see. The seen guard keeps cyclic
	// element decorators fail-closed.
	if p, ok := actual.Payload.(*NamedTypePayload); ok && p.Target.Kind == KindEnum && !seen[p.Target] {
		if elem, ok := r.enumElementHandle(actual); ok {
			seen[p.Target] = true
			defer delete(seen, p.Target)
			if r.assignable(want, elem, inContainer, noStringRule, seen) {
				return true
			}
		}
	}
	// Collections recurse element-wise inside the container.
	switch wp := want.Payload.(type) {
	case *ListTypePayload:
		ap, ok := actual.Payload.(*ListTypePayload)
		if ok && want.Class == TypeList && actual.Class == TypeList {
			// V1 recurses through assignmentCompatibleAtMode, so
			// the string rule applies to elements too (noStringRule
			// resets to false here, matching that recursion).
			return r.assignable(wp.Elem, ap.Elem, true, false, seen)
		}
	case *MapTypePayload:
		ap, ok := actual.Payload.(*MapTypePayload)
		if ok && want.Class == TypeMap && actual.Class == TypeMap {
			return r.assignable(wp.Key, ap.Key, true, false, seen) &&
				r.assignable(wp.Elem, ap.Elem, true, false, seen)
		}
	}
	return false
}

// aliasAcceptsTypes evaluates an alias expression against the
// actual type: leaves recurse through assignable, "|" is any,
// "&" is all (V1 aliasAccepts accepts()).
func (r *Registry) aliasAcceptsTypes(d *ast.AliasDecl, from Module, expr ast.AliasExpr, actual TypeHandle, inContainer, noStringRule bool, seen map[SymbolID]bool) bool {
	switch e := expr.(type) {
	case *ast.AliasParenExpr:
		return r.aliasAcceptsTypes(d, from, e.Inner, actual, inContainer, noStringRule, seen)
	case *ast.AliasTypeExpr:
		leaf, ok := r.ResolveType(from, e.Type)
		if !ok {
			return false
		}
		return r.assignable(leaf, actual, inContainer, noStringRule, seen)
	case *ast.AliasBinaryExpr:
		left := r.aliasAcceptsTypes(d, from, e.Left, actual, inContainer, noStringRule, seen)
		if e.Op == ast.AliasOr && left {
			return true
		}
		right := r.aliasAcceptsTypes(d, from, e.Right, actual, inContainer, noStringRule, seen)
		if e.Op == ast.AliasOr {
			return right
		}
		return left && right
	}
	return false
}

func isFuncish(h TypeHandle) bool {
	if h.Class == TypeFunc {
		return true
	}
	p, ok := h.Payload.(*NamedTypePayload)
	return ok && p.Target.Kind == KindFuncPoint
}

// funcSignatureOf normalizes an inline func handle or a named
// funcpoint declaration to its signature payload.
func (r *Registry) funcSignatureOf(h TypeHandle) (*FuncTypePayload, bool) {
	if p, ok := h.Payload.(*FuncTypePayload); ok && h.Class == TypeFunc {
		return p, true
	}
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindFuncPoint {
		return nil, false
	}
	d, ok := r.declOf(p.Target).(*ast.DefineFuncPointDecl)
	if !ok {
		return nil, false
	}
	resolved, ok := r.ResolveType(moduleOf(p.Target), ast.DomainType{Type: ast.TypeRef{
		Kind: ast.TypeFunc,
		Func: &ast.FuncTypeRef{Async: d.Async, Sig: d.Sig},
	}})
	if !ok {
		return nil, false
	}
	fp, ok := resolved.Payload.(*FuncTypePayload)
	return fp, ok
}

func sameFuncSignature(a, b *FuncTypePayload) bool {
	return a.Async == b.Async && sameParams(a.Params, b.Params) &&
		a.HasResult == b.HasResult && (!a.HasResult || SameType(a.Result, b.Result))
}
