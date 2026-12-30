package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Collection typing ports V1 bind/collection_ir.go (audit
// 15.4) over handles: decomposition, index read/write
// assignability, constructor fits against the builtin List/Map
// libraries, literal element checks, and indexed compound
// updates. Wire IDs for the ABI intrinsics (ListGetElement
// etc.) join with the mirror metadata work; the erased ABI
// shapes below are the names/signatures emit will key on.

// FamilyKind classifies a collection family.
type FamilyKind uint8

const (
	FamilyNone FamilyKind = iota
	FamilyList
	FamilyMap
)

func (k FamilyKind) String() string {
	switch k {
	case FamilyList:
		return "list"
	case FamilyMap:
		return "map"
	}
	return "unknown"
}

// CollectionABI is the erased ABI shape of one family:
// library file and read/write intrinsic names (V1
// CollectionAPIs). Wire IDs are resolved from the mirror by
// emit-side joins, not here.
type CollectionABI struct {
	Library string
	Read    string
	Write   string
	Erased  string
}

// CollectionABISpec returns the ABI spec for a family, if any.
func CollectionABISpec(f FamilyKind) (CollectionABI, bool) {
	switch f {
	case FamilyList:
		return CollectionABI{
			Library: "List.fcc", Read: "ListGetElement",
			Write: "ListSetElement", Erased: "List<object>",
		}, true
	case FamilyMap:
		return CollectionABI{
			Library: "Map.fcc", Read: "MapGetValue",
			Write: "SetElement", Erased: "Map<object, object>",
		}, true
	}
	return CollectionABI{}, false
}

// Decompose splits a collection handle into family, key type,
// and element type. List keys are always int (V1
// SourceType.Collection convention).
func (r *Registry) Decompose(h TypeHandle) (FamilyKind, TypeHandle, TypeHandle, bool) {
	switch p := h.Payload.(type) {
	case *ListTypePayload:
		if h.Class == TypeList {
			return FamilyList, ScalarType(dialect.BuiltinInt), p.Elem, true
		}
	case *MapTypePayload:
		if h.Class == TypeMap {
			return FamilyMap, p.Key, p.Elem, true
		}
	}
	return FamilyNone, TypeHandle{}, TypeHandle{}, false
}

// IndexReadType types a collection index read: the base must
// decompose and the key must be assignable to the key type
// (V1 bindCollectionRead with bindAfterType + compatibility).
func (r *Registry) IndexReadType(base TypeHandle, key CastValue) (TypeHandle, bool) {
	_, keyType, elem, ok := r.Decompose(base)
	if !ok || (!key.Type.Valid() && key.Form.Kind != FormNil) {
		return TypeHandle{}, false
	}
	if !r.CompatibleValue(keyType, key, AssignCompat(false)) {
		return TypeHandle{}, false
	}
	return elem, true
}

// indexWriteOK reports whether writing value at key is legal:
// key assignable to the key type and value assignable to the
// element type.
func (r *Registry) indexWriteOK(base TypeHandle, key, value CastValue) bool {
	_, keyType, elem, ok := r.Decompose(base)
	if !ok || (!key.Type.Valid() && key.Form.Kind != FormNil) ||
		(!value.Type.Valid() && value.Form.Kind != FormNil) {
		return false
	}
	return r.CompatibleValue(keyType, key, AssignCompat(false)) &&
		r.CompatibleValue(elem, value, AssignCompat(false))
}

// ConstructorFits reports whether target is the stock-library
// New constructor (declared in List.fcc/Map.fcc, which live in
// the builtin tier) supplying an untyped container for typ's
// family (V1 collectionConstructorFits).
func (r *Registry) ConstructorFits(typ TypeHandle, target SymbolID) bool {
	fam, _, _, ok := r.Decompose(typ)
	if !ok || target.Origin != OriginBuiltin || target.Kind != KindFunc || target.Name != "New" {
		return false
	}
	spec, ok := CollectionABISpec(fam)
	return ok && target.Module == spec.Library
}

// valueConstructorFits reports whether arg is a fresh
// stock-library New() call (any import-alias spelling) whose
// untyped container fits want (V1
// assignmentCompatibleAtMode's collectionConstructorFits arm).
func (r *Registry) valueConstructorFits(want TypeHandle, arg CastValue) bool {
	if !arg.Form.HasCtor {
		return false
	}
	return r.ConstructorFits(want, arg.Form.CtorTarget)
}

// ListLiteralResult types a list literal against an expected
// type. With no explicit list type, expected object becomes
// List<object>; empty braces against a Map expected type are
// accepted as that Map (V1 bindCollectionLiteral quirk).
func (r *Registry) ListLiteralResult(expected TypeHandle, items []CastValue) (TypeHandle, bool) {
	if !expected.Valid() {
		return TypeHandle{}, false
	}
	if fam, _, _, ok := r.Decompose(expected); ok && fam == FamilyMap && len(items) == 0 {
		return expected, true
	}
	if c, ok := scalarCarrierOf(expected); ok && c == dialect.BuiltinObject {
		expected = ListType(expected)
	}
	fam, _, elem, ok := r.Decompose(expected)
	if !ok || fam != FamilyList {
		return TypeHandle{}, false
	}
	for _, it := range items {
		if (it.Form.Kind != FormNil && !it.Type.Valid()) || !r.CompatibleValue(elem, it, AssignCompat(false)) {
			return TypeHandle{}, false
		}
	}
	return expected, true
}

// MapLiteralResult types a map literal against an expected Map
// type: every key/value pair must be assignable pairwise.
func (r *Registry) MapLiteralResult(expected TypeHandle, entries [][2]CastValue) (TypeHandle, bool) {
	fam, keyType, elem, ok := r.Decompose(expected)
	if !ok || fam != FamilyMap {
		return TypeHandle{}, false
	}
	for _, e := range entries {
		if (e[0].Form.Kind != FormNil && !e[0].Type.Valid()) ||
			(e[1].Form.Kind != FormNil && !e[1].Type.Valid()) ||
			!r.CompatibleValue(keyType, e[0], AssignCompat(false)) ||
			!r.CompatibleValue(elem, e[1], AssignCompat(false)) {
			return TypeHandle{}, false
		}
	}
	return expected, true
}

// IndexedCompoundOK types an indexed compound update
// (`base[key] op= value`, V1 bindIndexedUpdate): key and the
// incoming value must fit, the compound operation computes in
// compound mode (int64 arithmetic allowed), and the result
// must fit the element type again.
func (r *Registry) IndexedCompoundOK(base TypeHandle, key, value CastValue, op ast.BinaryOp) bool {
	_, keyType, elem, ok := r.Decompose(base)
	if !ok || (!key.Type.Valid() && key.Form.Kind != FormNil) ||
		(!value.Type.Valid() && value.Form.Kind != FormNil) {
		return false
	}
	if !r.CompatibleValue(keyType, key, AssignCompat(false)) ||
		!r.CompatibleValue(elem, value, AssignCompat(false)) {
		return false
	}
	result, ok := r.BinaryResultMode(op, RuntimeValue(elem), value, true)
	if !ok {
		return false
	}
	return r.CompatibleValue(elem, RuntimeValue(result), AssignCompat(false))
}

// needsTempCapture reports whether an indexed-update address
// operand (base or key) must be captured into a temp slot
// before the update (V1 capture(): literals, enum items, and
// nil are used as-is; everything else captures once). Slot
// allocation itself belongs to the checker/frame family.
func needsTempCapture(v CastValue) bool {
	switch v.Form.Kind {
	case FormLiteral, FormNil, FormEnumValue:
		return false
	}
	return true
}
