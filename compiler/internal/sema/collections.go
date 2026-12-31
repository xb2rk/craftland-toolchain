package sema

import (
	"craftland/compiler/internal/dialect"
)

// Collection typing ports bind/collection_ir.go (audit
// 15.4) over handles: decomposition, index read/write
// assignability, constructor fits against the builtin List/Map
// libraries, literal element checks, and indexed compound
// updates. Wire IDs for the ABI intrinsics (ListGetElement
// etc.) join with the mirror metadata work; the erased ABI
// shapes below are the names/signatures emit will key on.

// Collection families use the canonical dialect.GenericFamily
// vocabulary (FamilyList/FamilyMap); there is no sema-local
// second enum for the same concept. The erased ABI specs
// (library + read/write names) live in dialect as pure data.

// decompose splits a collection handle into family, key type,
// and element type. List keys are always int (
// SourceType.Collection convention).
func (r *Registry) decompose(h TypeHandle) (dialect.GenericFamily, TypeHandle, TypeHandle, bool) {
	switch p := h.Payload.(type) {
	case *ListTypePayload:
		if h.Class == TypeList {
			return dialect.FamilyList, ScalarType(dialect.BuiltinInt), p.Elem, true
		}
	case *MapTypePayload:
		if h.Class == TypeMap {
			return dialect.FamilyMap, p.Key, p.Elem, true
		}
	}
	return dialect.FamilyNone, TypeHandle{}, TypeHandle{}, false
}

// IndexFail classifies an index-read verdict.
type IndexFail int

const (
	IndexOK IndexFail = iota
	IndexNotCollection
	IndexKeyInvalid // key has no usable type (and is not nil)
	IndexKeyNotFit  // key type does not fit the key type
)

// IndexVerdict is the structured answer for an index read:
// the element type flows whenever the base decomposes, even
// when the key does not fit, so downstream checks can
// continue without cascading.
type IndexVerdict struct {
	Elem    TypeHandle
	KeyType TypeHandle
	Fail    IndexFail
}

// indexVerdictOf types a collection index read: the base
// must decompose and the key must be assignable to the key
// type. Single derivation point shared by the index check
// and the assignment cascade guard.
func (r *Registry) indexVerdictOf(base TypeHandle, key CastValue) IndexVerdict {
	_, keyType, elem, ok := r.decompose(base)
	if !ok {
		return IndexVerdict{Fail: IndexNotCollection}
	}
	if !key.Type.Valid() && key.Form.Kind != FormNil {
		return IndexVerdict{Elem: elem, KeyType: keyType, Fail: IndexKeyInvalid}
	}
	if !r.compatibleValue(keyType, key, AssignCompat(false)) {
		return IndexVerdict{Elem: elem, KeyType: keyType, Fail: IndexKeyNotFit}
	}
	return IndexVerdict{Elem: elem, KeyType: keyType, Fail: IndexOK}
}

// Indexed writes are judged by the checker: the key through
// IndexVerdictOf, the value/result through CompatibleValue
// and TypeCompound. There is no separate index-write helper.

// constructorFits reports whether target is the stock-library
// New constructor (declared in List.fcc/Map.fcc, which live in
// the builtin tier) supplying an untyped container for typ's
// family.
func (r *Registry) constructorFits(typ TypeHandle, target SymbolID) bool {
	fam, _, _, ok := r.decompose(typ)
	if !ok || target.Module.Origin != OriginBuiltin || target.Kind != KindFunc || target.Name != "New" {
		return false
	}
	spec, ok := dialect.CollectionABISpec(fam)
	return ok && target.Module.Path == spec.Library
}

// valueConstructorFits reports whether arg is a fresh
// stock-library New call (any import-alias spelling) whose
// untyped container fits want (
// assignmentCompatibleAtMode's collectionConstructorFits arm).
func (r *Registry) valueConstructorFits(want TypeHandle, arg CastValue) bool {
	if !arg.Form.HasCtor {
		return false
	}
	return r.constructorFits(want, arg.Form.CtorTarget)
}

// listLiteralResult types a list literal against an expected
// type. With no explicit list type, expected object becomes
// List<object>; empty braces against a Map expected type are
// accepted as that Map.
func (r *Registry) listLiteralResult(expected TypeHandle, items []CastValue) (TypeHandle, bool) {
	if !expected.Valid() {
		return TypeHandle{}, false
	}
	if fam, _, _, ok := r.decompose(expected); ok && fam == dialect.FamilyMap && len(items) == 0 {
		return expected, true
	}
	if c, ok := scalarCarrierOf(expected); ok && c == dialect.BuiltinObject {
		expected = ListType(expected)
	}
	fam, _, elem, ok := r.decompose(expected)
	if !ok || fam != dialect.FamilyList {
		return TypeHandle{}, false
	}
	for _, it := range items {
		if (it.Form.Kind != FormNil && !it.Type.Valid()) || !r.compatibleValue(elem, it, AssignCompat(false)) {
			return TypeHandle{}, false
		}
	}
	return expected, true
}

// mapLiteralResult types a map literal against an expected Map
// type: every key/value pair must be assignable pairwise.
func (r *Registry) mapLiteralResult(expected TypeHandle, entries [][2]CastValue) (TypeHandle, bool) {
	fam, keyType, elem, ok := r.decompose(expected)
	if !ok || fam != dialect.FamilyMap {
		return TypeHandle{}, false
	}
	for _, e := range entries {
		if (e[0].Form.Kind != FormNil && !e[0].Type.Valid()) ||
			(e[1].Form.Kind != FormNil && !e[1].Type.Valid()) ||
			!r.compatibleValue(keyType, e[0], AssignCompat(false)) ||
			!r.compatibleValue(elem, e[1], AssignCompat(false)) {
			return TypeHandle{}, false
		}
	}
	return expected, true
}

// Indexed compound updates are typed by TypeCompound
// (compound.go): key fit, compound-mode binary typing and
// result re-fit are its sequential steps.

// Indexed temp capture is decided by the checker's
// needsTempShape on AST operands and stamped per operand
// on the statement record (stampTempCapture); there is no
// CastValue-form duplicate of that rule here.
