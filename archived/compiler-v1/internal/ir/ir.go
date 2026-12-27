// Package ir owns the bound intermediate representation vocabulary:
// statements, functions, calls, operands and the small record types
// they compose (wave V2-3d). Bind constructs these values from syntax
// trees; emit lowers them to wire messages. The types are pure data -
// all behavior (binding, lowering, type resolution) stays in
// internal/compiler until the bind zone extraction (V2-3e), so this
// package depends only on syntax, loader and alloc vocabulary.
package ir

import (
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// Block is a bound statement sequence: resolved operands and lexical
// slot identities. Wire lowering never walks its syntax or modifies a
// value scope.
type Block []StatementIR

// StatementIR is one bound statement: exactly one of Local, Assignment,
// Call, Result or Control is set (Jump marks loop break/continue).
type StatementIR struct {
	Local      *LocalIR
	Assignment *AssignmentIR
	Call       *CallIR
	Result     *TypedOperand
	Control    *ControlIR
	Pos        string
	Jump       string
}

// LocalIR is a bound local variable declaration.
type LocalIR struct {
	Pos         string
	Type        syntax.SourceType
	Value       TypedOperand
	Declaration string
	StorageID   uint64
}

// FunctionIR is one bound function, anonymous function or event rule.
type FunctionIR struct {
	Name     string
	Pos      string
	Result   syntax.SourceType
	Params   []syntax.Param
	Body     Block
	EventID  *uint64
	ParamIDs []uint64
	ResultID uint64
}

// AssignmentIR is a bound assignment / self-modify / property write.
type AssignmentIR struct {
	Pos          string
	Assignment   string
	Value        TypedOperand
	Index        *CollectionReadIR
	Field        *GraphFieldIR
	Property     *PropertyIR
	PropertyMode int64
	Symbol       *ValueSymbol
	Call         *CallIR
	Locals       []LocalIR
}

// CallMode distinguishes expression calls from statement calls and
// start/wait launch modes.
type CallMode uint8

const (
	CallExpression CallMode = iota
	CallStatement
	CallStart
	CallWait
)

// CallIR is a bound call with its resolved operands and result type.
type CallIR struct {
	Target   loader.Callable
	Result   syntax.SourceType // effective result of the operation, independent of mode
	ResultID uint64
	Position string
	Operands []TypedOperand
	Mode     CallMode
	Receiver *TypedOperand
	Indirect *TypedOperand
}

// StorableKind classifies a resolved value's storage.
type StorableKind uint8

const (
	LocalSlot StorableKind = iota + 1
	GraphField
)

// ValueSymbol is a resolved value with declaration identity, not just
// a spelling.
type ValueSymbol struct {
	Kind     StorableKind
	Owner    string
	Name     string
	Typ      string
	Position string
	Slot     int
	Source   syntax.SourceType
}

// ValueScope is a lexical scope chain of resolved values.
type ValueScope struct {
	Parent   *ValueScope
	Values   map[string]ValueSymbol
	BaseSlot int
}

// NewScope creates an empty scope chained to parent (nil for roots).
func NewScope(parent *ValueScope) *ValueScope {
	return &ValueScope{Parent: parent, Values: map[string]ValueSymbol{}}
}

// Find resolves name through the scope chain.
func (s *ValueScope) Find(name string) (ValueSymbol, bool) {
	for at := s; at != nil; at = at.Parent {
		if v, ok := at.Values[name]; ok {
			return v, true
		}
	}
	return ValueSymbol{}, false
}

// TypedOperand is one bound operand value: a symbol, literal, call
// result, collection read, property reference or composite value,
// discriminated by which payload field is set.
type TypedOperand struct {
	Typ            string
	Position       string
	Source         syntax.SourceType
	Symbol         ValueSymbol
	Literal        string
	List           []TypedOperand
	Entries        []MapEntry
	Event          uint64
	OutName        string
	Enum           *alloc.EnumValue
	EnumBase       string
	TypeValue      *TypeLiteral
	PropertyValue  uint64
	FunctionValue  *FunctionValue
	GraphRef       string
	EnumLocal      uint64
	ElementEnum    uint64
	Property       *PropertyIR
	GraphField     *GraphFieldIR
	CollectionRead *CollectionReadIR
	IsNil          bool
	NilCast        bool
	ComponentView  uint64
	Call           *CallIR
	Operator       *OperatorIR
	LocString      *LocStringIR
	DefaultValue   bool
	Entity         string
}

// MapEntry is one key/value pair of a bound map literal.
type MapEntry struct {
	Key   TypedOperand
	Value TypedOperand
}

// LocStringIR is a bound localized-string literal.
type LocStringIR struct {
	Text      TypedOperand
	Arguments TypedOperand
}

// CollectionReadIR is a bound collection element read.
type CollectionReadIR struct {
	Family   string
	Typ      string
	Position string
	Base     TypedOperand
	Key      TypedOperand
	Source   syntax.SourceType
}

// GraphFieldIR is a bound cross-graph field reference.
type GraphFieldIR struct {
	GID               string
	Member            string
	Typ               string
	Position          string
	QualifierPosition string
	SelectorPosition  string
	MemberPosition    string
	Receiver          *TypedOperand
	Source            syntax.SourceType
	External          bool
	Self              bool
}

// PropertyIR is a bound component property reference.
type PropertyIR struct {
	Component string
	Member    string
	Position  string
	Source    syntax.SourceType
	ID        uint64
	Receiver  TypedOperand
	ReadOnly  bool
}

// ControlKind classifies bound control flow.
type ControlKind uint8

const (
	BranchControl ControlKind = iota + 1
	WhileControl
	IndexControl
	RangeControl
)

// ControlIR is a bound if/while/for statement.
type ControlIR struct {
	Kind   ControlKind
	Pos    string
	Values []TypedOperand
	Vars   []ValueSymbol
	Body   Block
	Arms   []BranchIR
	Valid  bool
}

// BranchIR is one arm of a bound branch statement.
type BranchIR struct {
	Condition TypedOperand
	Body      Block
	Pos       string
	Valid     bool
}

// BinaryOperator is a pinned wire operator selector.
type BinaryOperator struct {
	Op       uint64
	Selector int64
}

// OperatorIR is a bound binary/unary operator expression.
type OperatorIR struct {
	Binary BinaryOperator
	Pos    string
	Left   TypedOperand
	Right  TypedOperand
	Not    bool
	Concat bool
}

// VectorABI is the intrinsic axis/binary operation table for one
// vector type, from the pinned Math.fcc mirror.
type VectorABI struct {
	Constructor string
	Axes        map[string]VectorAxisABI
	Binary      map[string]string
}

// VectorAxisABI names one axis getter/setter pair.
type VectorAxisABI struct {
	Read  string
	Write string
}

// VectorAxisIR is a bound vector component access.
type VectorAxisIR struct {
	Base TypedOperand
	ABI  VectorAxisABI
	Pos  string
}

// TypeLiteral is a bound type value: a registered type ID or a
// structural type the symbol pass interns before serialization.
type TypeLiteral struct {
	ID        uint64
	Kind      string
	Key       string
	Spelling  string
	Parts     []TypeLiteral
	Component uint64
}

// FunctionValue is a bound function reference value.
type FunctionValue struct {
	Graph    string
	Slot     int
	Receiver *TypedOperand
}
