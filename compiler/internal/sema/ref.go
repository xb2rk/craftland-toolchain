package sema

import "craftland/compiler/internal/contract"

// RefKind classifies one fully resolved reference. Every value
// the checker resolves carries exactly one Ref; RefNone is
// never a valid outcome (the zero Ref means "not yet resolved"
// and Validate rejects it). Lower copies Ref into IR nodes
// verbatim; emit switches on RefKind and never re-resolves
// names (one resolve, one encode).
//
// Kinds are added one family at a time (ROADMAP Phase 3): a new
// kind lands together with its payload struct, constructor,
// Validate case, and tests. Declaring a kind without a payload
// is not allowed — an empty placeholder would silently pass
// handler switches that should be red.
type RefKind uint8

const (
	RefNone RefKind = iota
	RefTypeName
	RefCall
	RefTupleField
	RefGraphRef
	RefGraphField
	RefEntityRef
	RefEnumValue
)

func (k RefKind) String() string {
	switch k {
	case RefTypeName:
		return "type_name"
	case RefCall:
		return "call"
	case RefTupleField:
		return "tuple_field"
	case RefGraphRef:
		return "graph_ref"
	case RefGraphField:
		return "graph_field"
	case RefEntityRef:
		return "entity_ref"
	case RefEnumValue:
		return "enum_value"
	case RefNone:
		return "none"
	}
	return "unknown"
}

// Ref is the sealed resolution envelope carried through IR:
// kind + payload, nothing else. Per-kind facts (spans, targets,
// decoded literals) live in the payload struct for that kind.
// This replaces the V3 god-struct, where 25 fields sat behind a
// "only the fields for Kind are meaningful" comment — unchecked
// by the compiler and the root of the drift documented in
// engram refactor-v1/anti-bloat.
type Ref struct {
	Kind    RefKind
	Payload RefPayload
}

// RefPayload is sealed to this package; consumers type-switch
// exhaustively over the payload structs registered here.
type RefPayload interface{ isRefPayload() }

// Validate reports whether Kind and Payload agree. It is the
// runtime half of handler completeness (compile-time sealing is
// the other half): a Ref with a kind but no payload, or a
// payload under the wrong kind, is a checker bug.
func (r Ref) Validate() bool {
	switch r.Kind {
	case RefTypeName:
		_, ok := r.Payload.(*TypeNameRefPayload)
		return ok
	case RefCall:
		_, ok := r.Payload.(*CallRefPayload)
		return ok
	case RefTupleField:
		_, ok := r.Payload.(*TupleFieldRefPayload)
		return ok
	case RefGraphRef:
		_, ok := r.Payload.(*GraphRefPayload)
		return ok
	case RefGraphField:
		_, ok := r.Payload.(*GraphFieldRefPayload)
		return ok
	case RefEntityRef:
		_, ok := r.Payload.(*EntityRefPayload)
		return ok
	case RefEnumValue:
		_, ok := r.Payload.(*EnumValueRefPayload)
		return ok
	}
	return false
}

// TypeNameRefPayload is a resolved type-position reference: a
// type spelling in source (DomainType) bound to its declaration.
type TypeNameRefPayload struct {
	Target SymbolID
	Span   contract.Span // the type-name occurrence span
}

func (*TypeNameRefPayload) isRefPayload() {}

var _ RefPayload = (*TypeNameRefPayload)(nil)

// CallRefPayload is a resolved call: the winning candidate
// (when it has a declaration identity), the invocation mode,
// and the result type. The full signature stays with the
// checker that matched it; duplicating it here would fork it.
type CallRefPayload struct {
	Target    SymbolID
	HasTarget bool
	Mode      CallMode
	Result    TypeHandle
	HasResult bool
}

func (*CallRefPayload) isRefPayload() {}

var _ RefPayload = (*CallRefPayload)(nil)

// NewCallRef binds a matched call candidate to its invocation
// mode and result type. It is the only constructor for
// RefCall; sema checkers must not hand-assemble Ref values.
func NewCallRef(target SymbolID, hasTarget bool, mode CallMode, result TypeHandle, hasResult bool) Ref {
	return Ref{
		Kind: RefCall,
		Payload: &CallRefPayload{
			Target: target, HasTarget: hasTarget, Mode: mode,
			Result: result, HasResult: hasResult,
		},
	}
}

// TupleFieldRefPayload is a resolved tuple field access: the
// tuple declaration, the field name, and its declaration slot
// (the List ABI index lower/emit read by).
type TupleFieldRefPayload struct {
	Tuple SymbolID
	Field string
	Slot  int
}

func (*TupleFieldRefPayload) isRefPayload() {}

var _ RefPayload = (*TupleFieldRefPayload)(nil)

// NewTupleFieldRef binds a resolved tuple field access. It is
// the only constructor for RefTupleField.
func NewTupleFieldRef(tuple SymbolID, field string, slot int) Ref {
	return Ref{
		Kind:    RefTupleField,
		Payload: &TupleFieldRefPayload{Tuple: tuple, Field: field, Slot: slot},
	}
}

// GraphRefPayload is a bare graph name used as a value: the
// graph declaration and whether it is the static projection.
type GraphRefPayload struct {
	Target SymbolID
	Static bool
}

func (*GraphRefPayload) isRefPayload() {}

var _ RefPayload = (*GraphRefPayload)(nil)

// NewGraphRef binds a resolved bare graph reference.
func NewGraphRef(target SymbolID, static bool) Ref {
	return Ref{Kind: RefGraphRef, Payload: &GraphRefPayload{Target: target, Static: static}}
}

// GraphFieldRefPayload is a resolved project/editor graph
// field access. Target is the project graph symbol; for
// editor fields it is the zero SymbolID and Editor is set
// (stock IDs live in the checker result, not the Ref).
type GraphFieldRefPayload struct {
	Target SymbolID
	Field  string
	Editor bool
}

func (*GraphFieldRefPayload) isRefPayload() {}

var _ RefPayload = (*GraphFieldRefPayload)(nil)

// NewGraphFieldRef binds a resolved graph field access.
func NewGraphFieldRef(target SymbolID, field string, editor bool) Ref {
	return Ref{Kind: RefGraphField, Payload: &GraphFieldRefPayload{Target: target, Field: field, Editor: editor}}
}

// EntityRefPayload is a thisEntity/globalEntity reference.
type EntityRefPayload struct {
	Global bool
}

func (*EntityRefPayload) isRefPayload() {}

var _ RefPayload = (*EntityRefPayload)(nil)

// NewEntityRef binds a runtime entity reference.
func NewEntityRef(global bool) Ref {
	return Ref{Kind: RefEntityRef, Payload: &EntityRefPayload{Global: global}}
}

// EnumValueRefPayload is a resolved enum item reference: the
// enum declaration, member name, and storage base type.
type EnumValueRefPayload struct {
	Enum   SymbolID
	Member string
	Base   TypeHandle
}

func (*EnumValueRefPayload) isRefPayload() {}

var _ RefPayload = (*EnumValueRefPayload)(nil)

// NewEnumValueRef binds a resolved enum item.
func NewEnumValueRef(enum SymbolID, member string, base TypeHandle) Ref {
	return Ref{Kind: RefEnumValue, Payload: &EnumValueRefPayload{Enum: enum, Member: member, Base: base}}
}

// NewTypeNameRef binds a resolved type declaration to its
// occurrence span. It is the only constructor for RefTypeName;
// sema checkers must not hand-assemble Ref values.
func NewTypeNameRef(target SymbolID, span contract.Span) Ref {
	return Ref{
		Kind:    RefTypeName,
		Payload: &TypeNameRefPayload{Target: target, Span: span},
	}
}

// typeNameKindOrder is the V1 namedTypeID lookup order for
// visible project declarations (resource.go). It is an ordered
// rule, not a detail: a name declared as both an enum and a
// component resolves to the earlier kind.
var typeNameKindOrder = [6]Kind{
	KindType, KindEnum, KindTuple, KindAlias, KindComponent, KindFuncPoint,
}

// TypeNameRef resolves a type-position qualified name against
// the visible project declarations and returns its Ref. The
// first kind in typeNameKindOrder with a unique visible match
// wins; an Ambiguous result in any kind stops the search
// instead of falling through (a later kind must never silently
// claim a name an earlier kind could not uniquely resolve).
// Full origin/prelude policy (editor components, builtin
// enums) belongs to the type/assign family and extends this
// helper there.
func (r *Registry) TypeNameRef(from Module, qualified string, span contract.Span, prelude bool) (Ref, LookupResult) {
	var res LookupResult
	for _, kind := range typeNameKindOrder {
		res = r.Resolve(from, OriginProject, kind, qualified, prelude)
		switch res.Status {
		case LookupAmbiguous:
			return Ref{}, res
		case LookupFound:
			return NewTypeNameRef(res.Symbol.ID, span), res
		}
	}
	return Ref{}, res
}
