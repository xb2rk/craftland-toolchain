package sema

import "craftland/compiler/internal/dialect"

// TypeClass classifies a TypeHandle payload. The handle set is
// the single type-identity vocabulary for every sema family:
// checkers produce handles, assignability/cast/call rules
// consume them, and lower renders them into ir.TypeRef. Handles
// are built only through the Resolve* entry points and the
// constructors below — an invalid (zero) handle means "type did
// not resolve" and is never equal or assignable to anything.
type TypeClass uint8

const (
	TypeNone TypeClass = iota
	TypeScalar
	TypeNamed
	TypeList
	TypeMap
	TypeFunc
	TypeGeneric
)

func (c TypeClass) String() string {
	switch c {
	case TypeScalar:
		return "scalar"
	case TypeNamed:
		return "named"
	case TypeList:
		return "list"
	case TypeMap:
		return "map"
	case TypeFunc:
		return "func"
	case TypeGeneric:
		return "generic"
	}
	return "none"
}

// TypeHandle is a resolved type identity: class + sealed
// payload, mirroring Ref's envelope discipline. There is no
// row of kind-selected fields (the V3 TypeInfo god-struct); a
// new type shape is a new payload struct.
type TypeHandle struct {
	Class   TypeClass
	Payload TypePayload
}

// TypePayload is sealed to this package.
type TypePayload interface{ isTypePayload() }

// ScalarTypePayload is a dialect builtin carrier type (int,
// string, Color, object, ...).
type ScalarTypePayload struct{ Carrier dialect.BuiltinType }

func (*ScalarTypePayload) isTypePayload() {}

// NamedTypePayload is a declaration-named type: define, enum,
// tuple, component, alias, or funcpoint, identified by its
// registry SymbolID. Alias names stay named (expansion happens
// in assignability, V1 sameSourceType semantics); funcpoint
// names stay named (their derived identity differs from an
// inline signature's).
type NamedTypePayload struct{ Target SymbolID }

func (*NamedTypePayload) isTypePayload() {}

// ListTypePayload is List<Elem>.
type ListTypePayload struct{ Elem TypeHandle }

func (*ListTypePayload) isTypePayload() {}

// MapTypePayload is Map<Key, Elem>.
type MapTypePayload struct{ Key, Elem TypeHandle }

func (*MapTypePayload) isTypePayload() {}

// ParamType is one function parameter in a signature type:
// its type identity plus the out flag (identity-relevant, V1
// sameFunctionParameters).
type ParamType struct {
	Type TypeHandle
	Out  bool
}

// FuncTypePayload is an inline function signature type
// (func(...) [result]); parameter names are not identity.
type FuncTypePayload struct {
	Async     bool
	Params    []ParamType
	Result    TypeHandle
	HasResult bool
}

func (*FuncTypePayload) isTypePayload() {}

// GenericTypePayload is a generic-family instantiation that is
// neither List nor Map (today: entity<Arg>).
type GenericTypePayload struct {
	Family dialect.GenericFamily
	Args   []TypeHandle
}

func (*GenericTypePayload) isTypePayload() {}

var (
	_ TypePayload = (*ScalarTypePayload)(nil)
	_ TypePayload = (*NamedTypePayload)(nil)
	_ TypePayload = (*ListTypePayload)(nil)
	_ TypePayload = (*MapTypePayload)(nil)
	_ TypePayload = (*FuncTypePayload)(nil)
	_ TypePayload = (*GenericTypePayload)(nil)
)

// Valid reports whether h is a resolved type (class and payload
// agree). The zero handle is invalid.
func (h TypeHandle) Valid() bool {
	switch h.Class {
	case TypeScalar:
		_, ok := h.Payload.(*ScalarTypePayload)
		return ok
	case TypeNamed:
		_, ok := h.Payload.(*NamedTypePayload)
		return ok
	case TypeList:
		_, ok := h.Payload.(*ListTypePayload)
		return ok
	case TypeMap:
		_, ok := h.Payload.(*MapTypePayload)
		return ok
	case TypeFunc:
		_, ok := h.Payload.(*FuncTypePayload)
		return ok
	case TypeGeneric:
		_, ok := h.Payload.(*GenericTypePayload)
		return ok
	}
	return false
}

// ScalarType builds a handle for a dialect builtin carrier.
// Unknown builder values (no carrier row) yield the invalid
// handle rather than a guess.
func ScalarType(b dialect.BuiltinType) TypeHandle {
	if _, ok := dialect.CarrierOf(b); !ok {
		return TypeHandle{}
	}
	return TypeHandle{Class: TypeScalar, Payload: &ScalarTypePayload{Carrier: b}}
}

// NamedType builds a handle for a declaration-named type.
func NamedType(id SymbolID) TypeHandle {
	return TypeHandle{Class: TypeNamed, Payload: &NamedTypePayload{Target: id}}
}

// ListType builds List<elem>; an invalid elem yields invalid.
func ListType(elem TypeHandle) TypeHandle {
	if !elem.Valid() {
		return TypeHandle{}
	}
	return TypeHandle{Class: TypeList, Payload: &ListTypePayload{Elem: elem}}
}

// MapType builds Map<key, elem>; invalid parts yield invalid.
func MapType(key, elem TypeHandle) TypeHandle {
	if !key.Valid() || !elem.Valid() {
		return TypeHandle{}
	}
	return TypeHandle{Class: TypeMap, Payload: &MapTypePayload{Key: key, Elem: elem}}
}

// FuncType builds an inline signature handle. Params are copied.
func FuncType(async bool, params []ParamType, result TypeHandle, hasResult bool) TypeHandle {
	ps := append([]ParamType(nil), params...)
	for _, p := range ps {
		if !p.Type.Valid() {
			return TypeHandle{}
		}
	}
	if hasResult && !result.Valid() {
		return TypeHandle{}
	}
	return TypeHandle{Class: TypeFunc, Payload: &FuncTypePayload{
		Async: async, Params: ps, Result: result, HasResult: hasResult,
	}}
}

// GenericType builds a generic-family handle (entity today).
func GenericType(family dialect.GenericFamily, args []TypeHandle) TypeHandle {
	as := append([]TypeHandle(nil), args...)
	for _, a := range as {
		if !a.Valid() {
			return TypeHandle{}
		}
	}
	return TypeHandle{Class: TypeGeneric, Payload: &GenericTypePayload{Family: family, Args: as}}
}

// SameType is strict structural identity (V1 sameSourceType
// over resolved handles): scalars by carrier, named types by
// SymbolID, collections element-wise, function signatures by
// async + per-parameter (type, out) + result. An alias name is
// NOT the same type as its target (expansion lives in
// Assignable); a named funcpoint is NOT the same type as its
// inline signature (signature equivalence lives in Assignable
// too). Invalid handles are same as nothing.
func SameType(a, b TypeHandle) bool {
	if !a.Valid() || !b.Valid() || a.Class != b.Class {
		return false
	}
	switch ap := a.Payload.(type) {
	case *ScalarTypePayload:
		bp := b.Payload.(*ScalarTypePayload)
		return ap.Carrier == bp.Carrier
	case *NamedTypePayload:
		bp := b.Payload.(*NamedTypePayload)
		return ap.Target == bp.Target
	case *ListTypePayload:
		bp := b.Payload.(*ListTypePayload)
		return SameType(ap.Elem, bp.Elem)
	case *MapTypePayload:
		bp := b.Payload.(*MapTypePayload)
		return SameType(ap.Key, bp.Key) && SameType(ap.Elem, bp.Elem)
	case *FuncTypePayload:
		bp := b.Payload.(*FuncTypePayload)
		return ap.Async == bp.Async && sameParams(ap.Params, bp.Params) &&
			ap.HasResult == bp.HasResult && (!ap.HasResult || SameType(ap.Result, bp.Result))
	case *GenericTypePayload:
		bp := b.Payload.(*GenericTypePayload)
		if ap.Family != bp.Family || len(ap.Args) != len(bp.Args) {
			return false
		}
		for i := range ap.Args {
			if !SameType(ap.Args[i], bp.Args[i]) {
				return false
			}
		}
		return true
	}
	return false
}

func sameParams(a, b []ParamType) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Out != b[i].Out || !SameType(a[i].Type, b[i].Type) {
			return false
		}
	}
	return true
}
