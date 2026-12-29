package ir

import "craftland/compiler/internal/dialect"

// TypeClass classifies a resolved type (mirrors the sema type
// classes: unknown/void are distinct, named/scalar are distinct).
type TypeClass uint8

const (
	TypeUnknown TypeClass = iota
	TypeNamed
	TypeScalar
	TypeGeneric
	TypeFunc
	TypeAlias
	TypeVoid
)

// GenericFamily is the generic constructor family (mirrors AST).
type GenericFamily uint8

const (
	FamilyNone GenericFamily = iota
	FamilyList
	FamilyMap
	FamilyEntity
)

// AliasOp is the alias combination operator (mirrors AST).
type AliasOp uint8

const (
	AliasOr AliasOp = iota + 1
	AliasAnd
)

// TypeRef is the IR form of a resolved type. Identity facts live
// on the envelope; shape facts live on the sealed Payload selected
// by Class (Generic -> GenericPayload, Func -> FuncPayload, Alias
// -> AliasPayload; other classes carry no payload). Carrier is the
// dialect handle — a typed BuiltinType, never a spelled name —
// and CarrierRow() is the only way back to its fact row. Scalar is
// meaningful when the type's storage scalar is known even though
// the carrier is not builtin itself (define/enum over a scalar).
// SymbolID is the allocator-assigned symbol ID when the type is
// declared by a project symbol; HasSymbol distinguishes "no
// symbol" from a (never-issued) zero ID. IDs carries the
// storage/declared/return wire projections resolved by sema
// and stamped by lower after the freeze (Phase 8R Inc2): emit
// and assembly read them verbatim and never re-resolve names.
// IR never re-resolves names: lower copies these fields from
// sema verbatim.
type TypeRef struct {
	Class        TypeClass
	Name         string
	Carrier      dialect.BuiltinType
	Scalar       dialect.ScalarKind
	ColorCarrier bool
	SymbolID     dialect.ID
	HasSymbol    bool
	IDs          TypeIDs
	Payload      TypePayload
}

// TypeIDs is the stamped wire identity of a TypeRef: the three
// projections (storage / declared / return) with explicit
// presence bits, because 0 is a valid pin (object) and a
// missing ID must fail closed downstream, never default to 0.
type TypeIDs struct {
	Storage     dialect.ID
	HasStorage  bool
	Declared    dialect.ID
	HasDeclared bool
	Return      dialect.ID
	HasReturn   bool
}

// TypePayload is sealed to this package; consumers type-switch
// exhaustively on Class/Payload pairs.
type TypePayload interface{ isTypePayload() }

// GenericPayload is a List/Map/entity type application. Args are
// in source order; CtorFamily records the constructor family for
// generic constructor literals (List<int>{...}).
type GenericPayload struct {
	Family     GenericFamily
	Args       []TypeRef
	CtorFamily GenericFamily
}

func (*GenericPayload) isTypePayload() {}

// FuncPayload is a function-point type.
type FuncPayload struct{ Func *FuncTypeRef }

func (*FuncPayload) isTypePayload() {}

// AliasPayload is an alias union/intersection. Alternatives are
// copied verbatim, in order: lower does not pick an alternative.
type AliasPayload struct {
	Op           AliasOp
	Alternatives []TypeRef
}

func (*AliasPayload) isTypePayload() {}

// FuncSig is a lowered function signature.
type FuncSig struct {
	Params []Param
	Result *TypeRef // nil = void
}

// FuncTypeRef is a lowered anonymous-function type (funcpoint).
type FuncTypeRef struct {
	Async bool
	Sig   FuncSig
}

// CarrierRow returns the dialect fact row for this type's carrier
// handle. ok is false for user types with no builtin carrier.
func (t TypeRef) CarrierRow() (dialect.Carrier, bool) {
	return dialect.CarrierOf(t.Carrier)
}

// IsString reports whether this type's scalar domain is string
// (builtin string carrier, or a named/defined type over string).
func (t TypeRef) IsString() bool {
	return t.Carrier == dialect.BuiltinString || t.Scalar == dialect.ScalarString
}
