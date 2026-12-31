package sema

import (
	"slices"

	"craftland/compiler/internal/dialect"
)

// Type facts: the single owner for "what is this type?"
// questions. Every domain (operators, compound, cast,
// collections, compatibility) derives its operand/target
// classification from FactsOf instead of re-walking the
// handle with ad-hoc helpers, so a fact is computed in
// exactly one way everywhere. FactsOf is pure over the
// registry snapshot: same handle in, same facts out.
//
// Vocabulary:
//   - ExactCarrier: the handle itself is a scalar type
//     (scalarCarrierOf semantics; enum-typed handles are
//     NOT exact scalars).
//   - Carrier: the scalar carrier reached through enum
//     bases, defines and aliases (ScalarCarrier semantics).
//   - Named: the handle is a named type; Kind is its
//     declaration kind.
//   - Collection: List/Map decomposition (key/elem types).
//   - Func: the inline signature payload, when present.
//   - GenericArgs: entity<...> arguments (bare entity has
//     the entity family with no args).
//   - Children: structural child handles in declaration
//     order (collection parts, func params/result, generic
//     args) for identity/interning walks.

// TypeFacts is the precomputed classification of one
// TypeHandle.
type TypeFacts struct {
	Valid bool

	ExactCarrier dialect.BuiltinType
	ExactOK      bool

	Carrier   dialect.BuiltinType
	CarrierOK bool

	Named   SymbolID
	NamedOK bool

	IsEnum       bool
	IsVector     bool // exact Vector2/Vector3/Quaternion carrier
	OrderOK      bool // orderable exactly or via the carrier chain
	ScalarOrEnum bool // exact scalar or enum-typed

	IsCollection bool
	Family       dialect.GenericFamily
	KeyType      TypeHandle
	ElemType     TypeHandle

	Func        *FuncTypePayload
	GenericArgs []TypeHandle
	Children    []TypeHandle
}

// FactsOf classifies t. It is the only place that combines
// the exact-scalar, carrier-chain, named-identity and
// collection views of a handle.
// Numeric reports whether the exact carrier is in the
// arithmetic set (int/float/Number/BigFloat, plus int64 in
// compound mode). Enum-typed handles are not exact scalars
// and never numeric here.
func (f TypeFacts) Numeric(allowInt64 bool) bool {
	if !f.ExactOK {
		return false
	}
	if slices.Contains(arithCarriersPlain, f.ExactCarrier) {
		return true
	}
	return allowInt64 && f.ExactCarrier == dialect.BuiltinInt64
}

func (r *Registry) FactsOf(t TypeHandle) TypeFacts {
	f := TypeFacts{Valid: t.Valid()}
	if c, ok := scalarCarrierOf(t); ok {
		f.ExactCarrier, f.ExactOK = c, true
		f.IsVector = slices.Contains(vectorCarriers, c)
		if orderCarriers[c] {
			f.OrderOK = true
		}
	}
	if c, ok := r.ScalarCarrier(t); ok {
		f.Carrier, f.CarrierOK = c, true
		if orderCarriers[c] {
			f.OrderOK = true
		}
	}
	if id, ok := namedTarget(t); ok {
		f.Named, f.NamedOK = id, true
		f.IsEnum = id.Kind == KindEnum
	}
	f.ScalarOrEnum = f.ExactOK || f.IsEnum
	if fam, key, elem, ok := r.Decompose(t); ok {
		f.IsCollection, f.Family, f.KeyType, f.ElemType = true, fam, key, elem
		switch fam {
		case dialect.FamilyList:
			f.Children = []TypeHandle{elem}
		case dialect.FamilyMap:
			f.Children = []TypeHandle{key, elem}
		}
	}
	if fp, ok := t.Payload.(*FuncTypePayload); ok && t.Class == TypeFunc {
		f.Func = fp
		for _, prm := range fp.Params {
			f.Children = append(f.Children, prm.Type)
		}
		if fp.HasResult {
			f.Children = append(f.Children, fp.Result)
		}
	}
	if gp, ok := t.Payload.(*GenericTypePayload); ok && t.Class == TypeGeneric {
		f.Family = gp.Family
		f.GenericArgs = gp.Args
		f.Children = append(f.Children, gp.Args...)
	}
	return f
}

// scalarCarrierOf returns the carrier when h itself is a
// scalar type handle (exact-scalar view). Preference order
// for new code is FactsOf; this remains for identity-level
// reads that need no classification.
func scalarCarrierOf(h TypeHandle) (dialect.BuiltinType, bool) {
	p, ok := h.Payload.(*ScalarTypePayload)
	if !ok || h.Class != TypeScalar {
		return 0, false
	}
	return p.Carrier, true
}

// namedTarget returns the SymbolID when h is a named type.
func namedTarget(h TypeHandle) (SymbolID, bool) {
	if h.Class != TypeNamed {
		return SymbolID{}, false
	}
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok {
		return SymbolID{}, false
	}
	return p.Target, true
}
