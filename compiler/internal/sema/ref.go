package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
)

// RefKind classifies one fully resolved reference. Every value
// the checker resolves carries exactly one Ref; RefNone is
// never a valid outcome (the zero Ref means "not yet resolved"
// and Validate rejects it). Lower copies Ref into IR nodes
// verbatim; emit switches on RefKind and never re-resolves
// names (one resolve, one encode).
//
// Kinds are added one family at a time: a new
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
	RefLocal
	RefSelfField
	RefFuncValue
	RefEventValue
	RefProperty
	RefVectorAxis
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
	case RefLocal:
		return "local"
	case RefSelfField:
		return "self_field"
	case RefFuncValue:
		return "func_value"
	case RefEventValue:
		return "event_value"
	case RefProperty:
		return "property"
	case RefVectorAxis:
		return "vector_axis"
	case RefNone:
		return "none"
	}
	return "unknown"
}

// Ref is the sealed resolution envelope carried through IR:
// kind + payload, nothing else. Per-kind facts (spans, targets,
// decoded literals) live in the payload struct for that kind.
// This replaces the god-struct, where 25 fields sat behind a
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
	case RefLocal:
		_, ok := r.Payload.(*LocalRefPayload)
		return ok
	case RefSelfField:
		_, ok := r.Payload.(*SelfFieldRefPayload)
		return ok
	case RefFuncValue:
		_, ok := r.Payload.(*FuncValueRefPayload)
		return ok
	case RefEventValue:
		_, ok := r.Payload.(*EventValueRefPayload)
		return ok
	case RefProperty:
		_, ok := r.Payload.(*PropertyRefPayload)
		return ok
	case RefVectorAxis:
		_, ok := r.Payload.(*VectorAxisRefPayload)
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

// NewGraphFieldRef binds a resolved graph field access. The
// editor flag derives from the target's origin (single owner):
// editor-tier declare graphs are the editor fields, whatever
// the recording call site believed.
func NewGraphFieldRef(target SymbolID, field string, editor bool) Ref {
	return Ref{Kind: RefGraphField, Payload: &GraphFieldRefPayload{
		Target: target, Field: field, Editor: editor || target.Module.Origin == OriginEditor,
	}}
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
// enum declaration, member name, storage base type, and the
// member's typed literal value (emit encodes from Value; the
// zero LiteralValue marks hand-built refs without a value).
type EnumValueRefPayload struct {
	Enum   SymbolID
	Member string
	Base   TypeHandle
	Value  dialect.LiteralValue
	// Qualified marks a three-part (Lib.Enum.Member) or
	// otherwise qualifier-carrying reference: stock registers
	// Enums only for those, never Components (probe
	// 2026-12-30). Unqualified (bare Enum.Member heads and
	// ident-literal forms) register both.
	Qualified bool
}

func (*EnumValueRefPayload) isRefPayload() {}

var _ RefPayload = (*EnumValueRefPayload)(nil)

// NewEnumValueRef binds a resolved enum item. qualified
// marks qualifier-carrying references (three-part heads).
func NewEnumValueRef(enum SymbolID, member string, base TypeHandle, value dialect.LiteralValue, qualified bool) Ref {
	return Ref{Kind: RefEnumValue, Payload: &EnumValueRefPayload{Enum: enum, Member: member, Base: base, Value: value, Qualified: qualified}}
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

// LocalRefPayload is an identifier bound to a frame local
// (parameter, var decl, out var, loop binder). The slot number
// is lower's to assign from its own frame — the checker records
// resolution, not numbering. DeclSpan is the declaration
// anchor emit renders as the wire declPos (name token, or the
// `out` keyword for out params); zero for span-less defines.
type LocalRefPayload struct {
	DeclSpan contract.Span
}

func (*LocalRefPayload) isRefPayload() {}

var _ RefPayload = (*LocalRefPayload)(nil)

// NewLocalRef binds a frame-local identifier declared at
// declSpan.
func NewLocalRef(declSpan contract.Span) Ref {
	return Ref{Kind: RefLocal, Payload: &LocalRefPayload{DeclSpan: declSpan}}
}

// SelfFieldRefPayload is a bare field of the enclosing graph
// used as a value. It is its own kind, not a RefGraphField
// with a flag: stock encodes self-graph property access with
// a different opcode (Set/GetSelfGraphProperty) than
// cross-graph field access, and emit must not guess which.
type SelfFieldRefPayload struct {
	Graph SymbolID
	Field string
}

func (*SelfFieldRefPayload) isRefPayload() {}

var _ RefPayload = (*SelfFieldRefPayload)(nil)

// NewSelfFieldRef binds a bare enclosing-graph field.
func NewSelfFieldRef(graph SymbolID, field string) Ref {
	return Ref{Kind: RefSelfField, Payload: &SelfFieldRefPayload{Graph: graph, Field: field}}
}

// FuncValueRefPayload is a function name used as a value (or as
// a callee head): the declaration and its slot among the owning
// graph's funcs in declaration order (-1 when the owner is not
// a graph, where graph-local slots do not exist).
type FuncValueRefPayload struct {
	Target SymbolID
	Slot   int
}

func (*FuncValueRefPayload) isRefPayload() {}

var _ RefPayload = (*FuncValueRefPayload)(nil)

// NewFuncValueRef binds a function-value reference.
func NewFuncValueRef(target SymbolID, slot int) Ref {
	return Ref{Kind: RefFuncValue, Payload: &FuncValueRefPayload{Target: target, Slot: slot}}
}

// EventValueRefPayload is an event name used as a value
// (EventID operand): the event header declaration.
type EventValueRefPayload struct {
	Target SymbolID
}

func (*EventValueRefPayload) isRefPayload() {}

var _ RefPayload = (*EventValueRefPayload)(nil)

// NewEventValueRef binds an event-value reference.
func NewEventValueRef(target SymbolID) Ref {
	return Ref{Kind: RefEventValue, Payload: &EventValueRefPayload{Target: target}}
}

// PropertyRefPayload is a component property access: through an
// entity instance (Static=false, result is the field type) or
// via the component type name (Static=true, result is a
// Property handle). Owner is the component declaration.
type PropertyRefPayload struct {
	Owner  SymbolID
	Member string
	Static bool
}

func (*PropertyRefPayload) isRefPayload() {}

var _ RefPayload = (*PropertyRefPayload)(nil)

// NewPropertyRef binds a component property access.
func NewPropertyRef(owner SymbolID, member string, static bool) Ref {
	return Ref{Kind: RefProperty, Payload: &PropertyRefPayload{Owner: owner, Member: member, Static: static}}
}

// VectorAxisRefPayload is a vector component read (v.X): the
// carrier and the typed axis, resolved once here so emit never
// re-parses the member spelling against axis names.
type VectorAxisRefPayload struct {
	Carrier dialect.BuiltinType
	Axis    dialect.VectorAxis
}

func (*VectorAxisRefPayload) isRefPayload() {}

var _ RefPayload = (*VectorAxisRefPayload)(nil)

// NewVectorAxisRef binds a vector axis read.
func NewVectorAxisRef(carrier dialect.BuiltinType, axis dialect.VectorAxis) Ref {
	return Ref{Kind: RefVectorAxis, Payload: &VectorAxisRefPayload{Carrier: carrier, Axis: axis}}
}

// typeNameKindOrder is the namedTypeID lookup order for
// visible project declarations (resource.go). It is an ordered
// rule, not a detail: a name declared as both an enum and a
// component resolves to the earlier kind.
var typeNameKindOrder = [6]Kind{
	KindType, KindEnum, KindTuple, KindAlias, KindComponent, KindFuncPoint,
}

// typeNameRef resolves a type-position qualified name against
// the visible project declarations and returns its Ref. The
// first kind in typeNameKindOrder with a unique visible match
// wins; an Ambiguous result in any kind stops the search
// instead of falling through (a later kind must never silently
// claim a name an earlier kind could not uniquely resolve).
// Full origin/prelude policy (editor components, builtin
// enums) belongs to the type/assign family and extends this
// helper there.
func (r *Registry) typeNameRef(from Module, qualified string, span contract.Span, prelude bool) (Ref, LookupResult) {
	var res LookupResult
	for _, kind := range typeNameKindOrder {
		res = r.resolve(from, OriginProject, kind, qualified, prelude)
		switch res.Status {
		case LookupAmbiguous:
			return Ref{}, res
		case LookupFound:
			return NewTypeNameRef(res.Symbol.ID, span), res
		}
	}
	return Ref{}, res
}
