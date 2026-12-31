package ir

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/sema"
)

// UnaryOp classifies prefix operators. Canonical vocabulary
// in dialect; this alias is the identical type.
type UnaryOp = dialect.UnaryOp

const (
	OpPos    = dialect.UnaryPos
	OpNeg    = dialect.UnaryNeg
	OpNot    = dialect.UnaryNot
	OpBitNot = dialect.UnaryBitNot
)

// BinaryOp classifies infix operators (GRAMMAR §8.1).
// Canonical vocabulary in dialect.
type BinaryOp = dialect.BinaryOp

const (
	OpAdd    = dialect.OpAdd
	OpSub    = dialect.OpSub
	OpMul    = dialect.OpMul
	OpDiv    = dialect.OpDiv
	OpMod    = dialect.OpMod
	OpEq     = dialect.OpEq
	OpNeq    = dialect.OpNeq
	OpLt     = dialect.OpLt
	OpLte    = dialect.OpLte
	OpGt     = dialect.OpGt
	OpGte    = dialect.OpGte
	OpAnd    = dialect.OpAnd
	OpOr     = dialect.OpOr
	OpBitAnd = dialect.OpBitAnd
	OpBitOr  = dialect.OpBitOr
	OpBitXor = dialect.OpBitXor
	OpShl    = dialect.OpShl
	OpShr    = dialect.OpShr
)

// AllExprPayloads lists one zero instance of every expr
// payload type in grammar order: the exhaustiveness surface
// emit's payload-type dispatch proves against (archguard
// compares case labels to these types). The payload type
// IS the expr kind; there is no separate Kind field.
func AllExprPayloads() []ExprPayload {
	return []ExprPayload{
		&LiteralPayload{}, &IdentPayload{}, &MemberPayload{},
		&CallPayload{}, &EntityRefPayload{}, &UnaryPayload{},
		&BinaryPayload{}, &CastPayload{}, &TypeofPayload{},
		&IdentLiteralPayload{}, &GenericPostfixPayload{},
		&IndexPayload{}, &ListPayload{}, &MapPayload{},
		&TuplePayload{}, &VectorPayload{}, &LocStringPayload{},
		&AnonFuncPayload{}, &OutVarPayload{},
	}
}

// Expr is one lowered expression: span + resolved type +
// sealed payload (payload type discriminates the node kind)
// + the sema Ref copied verbatim by lower (the zero Ref
// means lower has not resolved this node yet; sema
// guarantees every checked node carries a valid Ref). Type
// is the sema-resolved type copied verbatim by lower;
// HasType distinguishes "not yet typed" (structural nodes
// lower fills last) from a void/unknown typing.
type Expr struct {
	Span    contract.Span
	Type    TypeRef
	HasType bool
	Ref     sema.Ref
	Payload ExprPayload
	// EventID is the resolved event ID for RefEventValue exprs
	// (D3 stamp, lower): allocated space first, joined wire ID
	// next, bare-name mirror fallback last. HasEventID false
	// when no resolution succeeded (emit diagnoses).
	EventID    dialect.ID
	HasEventID bool
}

// ExprPayload is sealed to this package; emit type-switches
// exhaustively. Payload structs carry only what lower resolved —
// call mode/target and member resolution live in Expr.Ref, not
// here (duplicating them would fork the fact).
type ExprPayload interface{ isExprPayload() }

// LiteralPayload is an atomic literal: the source spelling
// (kept for diagnostics) plus the frontend-parsed typed value.
// The value's Kind is the single
// classification emit switches on; carrier-driven boxing and
// encoding remain emit's job via the dialect row.
type LiteralPayload struct {
	Text  string
	Value dialect.LiteralValue
}

func (*LiteralPayload) isExprPayload() {}

// IdentPayload carries the written name and, when lower assigned
// one, the local slot in this frame (-1 when not a local).
type IdentPayload struct {
	Name      string
	LocalSlot int
	// DeclSpan is the declaration anchor for RefLocal
	// idents, stamped by lower from the checker ref; emit
	// renders it as the wire declPos.
	DeclSpan contract.Span
}

func (*IdentPayload) isExprPayload() {}

// MemberPayload is object.member.
type MemberPayload struct {
	Object   *Expr
	Name     string
	NameSpan contract.Span
	DotSpan  contract.Span

	// Stamps set by lower: numeric/registration identity and facts
	// emit/annotation reads verbatim instead of re-resolving at encode
	// time. Grouped by stamp family; a nil group means lower did not
	// stamp that family.
	Prop     *PropStamp
	Receiver *ReceiverStamp
	Editor   *EditorStamp
	// CaptureObject is the checker's $modify capture stamp
	// for compound tuple-field writes (receiver operand).
	CaptureObject bool
}

// PropStamp is the bound property identity for property refs:
// the property ID and its declaring owner component ID.
type PropStamp struct {
	ID      dialect.ID
	OwnerID dialect.ID
}

// ReceiverStamp is the global-entity return ID synthesized for
// alias-head receivers in graph field/call position.
type ReceiverStamp struct {
	ReturnID dialect.ID
}

// EditorStamp carries stock registration IDs for editor graph
// fields.
type EditorStamp struct {
	GraphID string
	FieldID string
}

func (*MemberPayload) isExprPayload() {}

// CallPayload is callee+args. Call mode and target resolution
// live in Expr.Ref, not here.
type CallPayload struct {
	Callee *Expr
	Args   []*Expr
	// APIID is the joined stock API ID for builtin call targets
	// (D3 stamp, lower). HasAPIID false for non-builtin calls.
	APIID    dialect.ID
	HasAPIID bool
}

func (*CallPayload) isExprPayload() {}

// UnaryPayload is a prefix operation.
type UnaryPayload struct {
	Op    UnaryOp
	Value *Expr
}

func (*UnaryPayload) isExprPayload() {}

// BinaryPayload is an infix operation; result typing is in
// Expr.Type. OpSpan is the operator token span (stock caller f1
// keys on it for compare/arithmetic callers).
type BinaryPayload struct {
	Op          BinaryOp
	Left, Right *Expr
	OpSpan      contract.Span
}

func (*BinaryPayload) isExprPayload() {}

// CastPayload is `value as Target`.
type CastPayload struct {
	Value  *Expr
	Target TypeRef
	// LitAction is the sema-stamped literal-cast verdict, present iff
	// the operand is a literal;
	// emit executes it verbatim and never re-derives cast
	// behavior. Non-literal casts carry no stamp.
	LitAction    dialect.CastLitAction
	HasLitAction bool
}

func (*CastPayload) isExprPayload() {}

// TypeofPayload is `typeof(Target)`.
type TypeofPayload struct{ Target TypeRef }

func (*TypeofPayload) isExprPayload() {}

// IdentLiteralPayload is `Type.Name` (e.g. Color.Red).
type IdentLiteralPayload struct {
	Type TypeRef
	Name string
}

func (*IdentLiteralPayload) isExprPayload() {}

// GenericPostfixPayload is a postfixed component/graph view
// (`obj<T>`).
type GenericPostfixPayload struct {
	Object *Expr
	Args   []TypeRef
}

func (*GenericPostfixPayload) isExprPayload() {}

// IndexPayload is object[index]. BracketSpan is the `[` token span.
type IndexPayload struct {
	Object      *Expr
	Index       *Expr
	BracketSpan contract.Span
	// CaptureObject/CaptureIndex are the checker's $modify
	// temp-capture stamps for compound writes, copied by
	// lower from the statement record.
	CaptureObject bool
	CaptureIndex  bool
}

func (*IndexPayload) isExprPayload() {}

// ListPayload is a list literal; ElemType is nil for the bare
// brace form (contextual typing is sema's, recorded in Expr.Type).
type ListPayload struct {
	ElemType *TypeRef
	Elems    []*Expr
}

func (*ListPayload) isExprPayload() {}

// MapItemIR is one key:value entry.
type MapItemIR struct {
	Key   *Expr
	Value *Expr
	Span  contract.Span
}

// MapPayload is a map literal; ElemType nil for the bare form.
type MapPayload struct {
	ElemType *TypeRef
	Items    []MapItemIR
}

func (*MapPayload) isExprPayload() {}

// NamedFieldIR is one named struct-literal field in source order.
type NamedFieldIR struct {
	Name  string
	Value *Expr
	Span  contract.Span
}

// TuplePayload is a named tuple/struct literal. Qualifier is the
// module qualifier spelling ("" when unqualified); contextual
// unnamed literals have empty Name and are typed via Expr.Type.
type TuplePayload struct {
	Qualifier string
	Name      string
	Fields    []NamedFieldIR
}

func (*TuplePayload) isExprPayload() {}

// VectorPayload is a Vector2/Vector3/Quaternion literal. Carrier
// is the dialect handle for the head spelling.
type VectorPayload struct {
	Head    string
	Carrier dialect.BuiltinType
	Elems   []*Expr
}

func (*VectorPayload) isExprPayload() {}

// LocStringPayload is LocString{text, args}; Args is nil when the
// literal has no argument list.
type LocStringPayload struct {
	Text *Expr
	Args *Expr
}

func (*LocStringPayload) isExprPayload() {}

// AnonFuncPayload wraps a lowered anonymous function (own frame).
type AnonFuncPayload struct{ Func *Func }

func (*AnonFuncPayload) isExprPayload() {}

// OutVarPayload is an `out var name` call argument; lower
// assigned Slot in the current frame.
type OutVarPayload struct {
	Name     string
	NameSpan contract.Span
	Slot     int
}

func (*OutVarPayload) isExprPayload() {}

// EntityRefPayload marks a thisEntity/globalEntity primary;
// the sema Ref carries the global/local discrimination.
type EntityRefPayload struct{}

func (*EntityRefPayload) isExprPayload() {}
