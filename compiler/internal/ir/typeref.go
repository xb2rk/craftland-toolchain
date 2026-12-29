package ir

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/sema"
)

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

// GenericFamily is the generic constructor family. Canonical
// vocabulary in dialect (Phase 8R Inc8).
type GenericFamily = dialect.GenericFamily

const (
	FamilyNone   = dialect.FamilyNone
	FamilyList   = dialect.FamilyList
	FamilyMap    = dialect.FamilyMap
	FamilyEntity = dialect.FamilyEntity
)

// AliasOp is the alias combination operator. Canonical
// vocabulary in dialect (Phase 8R Inc8).
type AliasOp = dialect.AliasOp

const (
	AliasOr  = dialect.AliasOr
	AliasAnd = dialect.AliasAnd
)

// TypeRef is the IR form of a resolved type (Phase 8R Inc8:
// one source of truth for identity). The envelope carries the
// class, carrier facts, and the stamped wire projections;
// shape AND named identity live on the sealed Payload selected
// by Class (Named -> NamedTypePayload, Generic ->
// GenericPayload, Func -> FuncPayload, Alias -> AliasPayload;
// Unknown/Void/Scalar carry no payload). Carrier is the
// dialect handle — a typed BuiltinType, never a spelled name —
// and CarrierRow() is the only way back to its fact row. Scalar
// is meaningful when the type's storage scalar is known even
// though the carrier is not builtin itself (define/enum over a
// scalar). IDs carries the storage/declared/return wire
// projections resolved by sema and stamped by lower after the
// freeze (Phase 8R Inc2): emit and assembly read them verbatim
// and never re-resolve names. IR never re-resolves names:
// lower copies these fields from sema verbatim. The pre-Inc8
// envelope SymbolID duplicated IDs.Declared; it is gone.
type TypeRef struct {
	Class        TypeClass
	Carrier      dialect.BuiltinType
	Scalar       dialect.ScalarKind
	ColorCarrier bool
	IDs          TypeIDs
	Payload      TypePayload
	// ScalarCarrier is the resolved scalar carrier for named
	// types (D3 stamp): lower fills it from sema's ScalarCarrier
	// decision so emit never re-resolves enum bases through the
	// Registry. BuiltinUnknown when the type has no scalar
	// carrier. Distinct from Carrier, which only scalar-class
	// refs record directly.
	ScalarCarrier dialect.BuiltinType
}

// Named returns the declared symbol identity and display name
// of a TypeNamed ref.
func (t TypeRef) Named() (sema.SymbolID, string, bool) {
	p, ok := t.Payload.(*NamedTypePayload)
	if !ok {
		return sema.SymbolID{}, "", false
	}
	return p.Symbol, p.Name, true
}

// NamedSymbol returns only the declared symbol identity.
func (t TypeRef) NamedSymbol() (sema.SymbolID, bool) {
	sym, _, ok := t.Named()
	return sym, ok
}

// NamedTypePayload is a declared named type (project, builtin,
// or editor): the sema symbol identity plus the display name.
// The numeric wire identity lives in TypeRef.IDs, never here.
type NamedTypePayload struct {
	Symbol sema.SymbolID
	Name   string
}

func (*NamedTypePayload) isTypePayload() {}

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
	// ChildID is the assembly entry ID minted for this nested
	// alias node (D3 stamp, lower): emit reads it instead of
	// minting at encode time. HasChildID is false on the root
	// node (its ID is the header SymbolID) and on hand-built IR.
	ChildID    dialect.ID
	HasChildID bool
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
