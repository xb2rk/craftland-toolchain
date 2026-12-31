package sema

import "craftland/compiler/internal/dialect"

// strictIDPair is the V1 strictIDPair matrix over scalar
// carriers. The rules are semantic (between types), so they
// switch on the dialect carrier identity — never on mirror pin
// numbers, which belong to dialect alone.
func strictIDPair(want, actual TypeHandle, inContainer bool) bool {
	wp, wok := want.Payload.(*ScalarTypePayload)
	ap, aok := actual.Payload.(*ScalarTypePayload)
	if !wok || !aok || want.Class != TypeScalar || actual.Class != TypeScalar {
		return false
	}
	switch wp.Carrier {
	case dialect.BuiltinBigFloat:
		// Stock probe P3a (Increment 0): a Number value also
		// binds to BigFloat (outside containers, like the
		// other V1 pairs); Number does NOT narrow back to
		// int/float/int64 (probes P5a-P5c reject).
		return !inContainer && (ap.Carrier == dialect.BuiltinInt ||
			ap.Carrier == dialect.BuiltinInt64 || ap.Carrier == dialect.BuiltinFloat ||
			ap.Carrier == dialect.BuiltinNumber)
	case dialect.BuiltinFloat, dialect.BuiltinInt64:
		return ap.Carrier == dialect.BuiltinInt
	case dialect.BuiltinInt:
		return ap.Carrier == dialect.BuiltinTypeType
	case dialect.BuiltinScriptID:
		return ap.Carrier == dialect.BuiltinStaticScriptID
	}
	return false
}

// sameMirrorNamed reports whether want and actual are distinct
// stock-named parts joined to the same mirror wire ID (V1
// sameBuiltinType over bind/source_types.go): deprecated stock
// aliases share the mirror ID of their replacement
// (CustomHudWidgetID = CustomUIWidgetID = 325,
// PlayerUISwitchType = DefaultUIType = 247 in
// BuiltinSymbol.json), so stock accepts either spelling where
// the type is expected. Only top-level builtin/editor parts
// carry joined mirror IDs (project parts keep allocator IDs,
// never in wireIDs), the origin must match, and the type/enum
// mirror spaces never cross (V1 kept the TypesByName and
// EnumsByName arms separate).
func (r *Registry) sameMirrorNamed(want, actual TypeHandle) bool {
	wp, wok := want.Payload.(*NamedTypePayload)
	ap, aok := actual.Payload.(*NamedTypePayload)
	if !wok || !aok || wp.Target == ap.Target {
		return false
	}
	wt, at := wp.Target, ap.Target
	if wt.Origin != at.Origin || wt.Owner != "" || at.Owner != "" {
		return false
	}
	if (wt.Kind == KindEnum) != (at.Kind == KindEnum) {
		return false
	}
	switch wt.Kind {
	case KindType, KindEnum, KindTuple, KindComponent:
	default:
		return false
	}
	wid, ok := r.WireID(wt)
	if !ok {
		return false
	}
	aid, ok := r.WireID(at)
	return ok && aid == wid
}

// nominalAssignable reports whether want appears in actual's
// nominal parent chain (V1 nominalParents over define decls).
func (r *Registry) nominalAssignable(want, actual TypeHandle) bool {
	seen := map[SymbolID]bool{}
	cur := actual
	for {
		p, ok := cur.Payload.(*NamedTypePayload)
		if !ok || seen[p.Target] {
			return false
		}
		seen[p.Target] = true
		parent, ok := r.nominalParentHandle(cur)
		if !ok {
			return false
		}
		if SameType(parent, want) {
			return true
		}
		cur = parent
	}
}
