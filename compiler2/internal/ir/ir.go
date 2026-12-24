// Package ir is the bound intermediate representation between bind
// and emit. Bind produces these values from the typed AST with all
// names resolved to identities; emit lowers them to wire messages
// without ever seeing syntax trees or the toolchain again.
//
// TypeRef lives here (not in bind) because it is part of the IR
// vocabulary both sides share. Facts live on the graph result, not
// on the allocator: what a graph *used* is a property of its
// binding, discovered during lowering.
package ir

import (
	"strings"

	"craftland/compiler2/internal/contract"
)

// TypeKind classifies a resolved type.
type TypeKind int

const (
	TypeUnknown TypeKind = iota
	TypeScalar           // builtin scalar/identity carrier (int, string, Type, ...)
	TypeEnum
	TypeComponent
	TypeTuple
	TypeFunc
	TypeGeneric // List<T>, Map<K,V>, custom generic instantiation
	TypeEntity  // entity<T> or bare entity
	TypeUnion
	TypeIntersect
	TypeAlias // transparent alias resolved to its target kind at bind time for most uses
)

func (k TypeKind) String() string {
	switch k {
	case TypeScalar:
		return "scalar"
	case TypeEnum:
		return "enum"
	case TypeComponent:
		return "component"
	case TypeTuple:
		return "tuple"
	case TypeFunc:
		return "func"
	case TypeGeneric:
		return "generic"
	case TypeEntity:
		return "entity"
	case TypeUnion:
		return "union"
	case TypeIntersect:
		return "intersect"
	case TypeAlias:
		return "alias"
	}
	return "unknown"
}

// FuncSig is a resolved function signature (parameter names kept for
// diagnostics, excluded from identity keys by construction in bind).
type FuncSig struct {
	Params []ParamSig
	Result TypeRef
	Async  bool
}

type ParamSig struct {
	Name string
	Type TypeRef
	Out  bool
}

// TypeRef is a resolved type: canonical text plus the identities
// emit needs (mirror/editor/allocator IDs) and carrier facts bind
// computed. Exactly one ID family is normally non-zero; ID() picks
// the authoritative one in emit order mirror > editor > allocator.
type TypeRef struct {
	Kind  TypeKind
	Head  string // canonical head name ("int", "List", "Player", "entity", ...)
	Text  string // canonical rendering, e.g. "List<Map<string,int>>"
	Args  []TypeRef
	Parts []TypeRef // union/intersection operands
	Func  *FuncSig

	// Carrier is the scalar carrier name for value purposes
	// ("int", "string", "bool", "float", "Color", "Vector3", ...),
	// resolved through enums/aliases. "" for pure nominal types.
	Carrier string

	MirrorID uint64 // builtin mirror component ID, 0 if none
	EditorID int64  // EditorGen type ID (may be negative for enums), 0 if none
	AllocID  uint64 // allocator ID for project/derived types, 0 if none

	// StorageID is the wire storage projection of this type
	// (collections erase to their family carrier, aliases to
	// object, function types to FuncPoint, Property to int64).
	// HasStorage distinguishes "projection computed, value 0"
	// (the object pin is 0) from "no projection: use ID()".
	// Computed by bind, which owns the projection rules; emit
	// only reads it.
	StorageID  uint64
	HasStorage bool

	// DeclSite is "file\x00name" for project declarations, used for
	// identity keys and diagnostics. Empty for builtin/editor types.
	DeclSite string
}

// ID returns the authoritative numeric type ID for wire emission.
//
// Derived kinds (generic instantiations, function types) are the
// exception to the mirror-first order: their wire identity is the
// allocator's derived ID, while the mirror ID they also carry is
// only the erased family carrier (bare `List`), proven by stock
// assembly parity on nested generics (modern_assembly/tuplefields).
func (t TypeRef) ID() uint64 {
	if (t.Kind == TypeGeneric || t.Kind == TypeFunc) && t.AllocID != 0 {
		return t.AllocID
	}
	if t.MirrorID != 0 {
		return t.MirrorID
	}
	if t.EditorID > 0 {
		return uint64(t.EditorID)
	}
	return t.AllocID
}

// IsZero reports whether this is the zero/unknown type.
func (t TypeRef) IsZero() bool { return t.Kind == TypeUnknown && t.Head == "" }

// UnknownType is the fallback resolved type for failures (already
// diagnosed at the failure site).
func UnknownType() TypeRef { return TypeRef{Kind: TypeUnknown, Head: "?"} }

// OperandKind classifies bound operands.
type OperandKind int

const (
	OpLit OperandKind = iota
	OpName
	OpMember
	OpCall
	OpIndex
	OpComposite
	OpUnary
	OpBinary
	OpCast
	OpTypeOf
	OpFuncLit
	OpGenericAccess
	OpOutVar
)

func (k OperandKind) String() string {
	switch k {
	case OpLit:
		return "lit"
	case OpName:
		return "name"
	case OpMember:
		return "member"
	case OpCall:
		return "call"
	case OpIndex:
		return "index"
	case OpComposite:
		return "composite"
	case OpUnary:
		return "unary"
	case OpBinary:
		return "binary"
	case OpCast:
		return "cast"
	case OpTypeOf:
		return "typeof"
	case OpFuncLit:
		return "funclit"
	case OpGenericAccess:
		return "generic"
	case OpOutVar:
		return "outvar"
	}
	return "unknown"
}

// LitKind mirrors ast literal kinds for IR consumers.
type LitKind int

const (
	LitInt LitKind = iota
	LitFloat
	LitString
	LitRawString
	LitBool
	LitNil
	LitColor
)

// CallTargetKind classifies how a call was resolved.
type CallTargetKind int

const (
	CallUnresolved CallTargetKind = iota
	CallFunc
	CallAPI // builtin mirror API (library funcs included)
	CallVariable
	CallMethod
)

// CallTarget is the resolved callee identity for a call operand.
type CallTarget struct {
	Kind   CallTargetKind
	Name   string
	APIID  uint64 // mirror API ID when CallAPI
	Site   string // "file\x00name" for project/library funcs
	Method string // method name when CallMethod
	// DeclPos is the formatted declaration position
	// ("<display>:line:col" of the func name token) for
	// project-function calls, whose wire operands carry it.
	// Empty for API/method calls.
	DeclPos string
	// GraphID is the owning graph's registration/blob ID for
	// cross-graph and instance method calls; Receiver is the
	// entity operand for instance calls (nil = static call
	// through the global entity).
	GraphID  string
	Receiver *Operand
}

// GraphFieldTarget is a resolved graph-field access: the owning
// graph plus wire addressing (declaration position for project
// graphs, registration ID for EditorGen graphs). Receiver is the
// entity operand for instance-graph fields (nil for static/alias
// access through the global entity); Self marks fields of the
// enclosing graph reached by qualified name, which write through
// SetSelfGraphProperty. NameSpan/DotSpan are the member and dot
// tokens stock uses for caller/receiver position strings.
type GraphFieldTarget struct {
	GraphID  string
	FieldPos string
	MemberID string
	Receiver *Operand
	Self     bool
	NameSpan contract.Span
	DotSpan  contract.Span
}

// PropTarget is a resolved property access identity. ID is the
// signed mirror/editor prop ID (builtin props may be negative).
type PropTarget struct {
	Name    string
	ID      int64
	Owner   string // component name
	OwnerID uint64
	// ReadOnly mirrors [readonly] on the declaration; assignment
	// to a read-only prop is a bind diagnostic.
	ReadOnly bool
}

// Elem is one composite-literal entry. Key is nil for positional.
type Elem struct {
	Key   *Operand
	Value *Operand
}

// FuncLitIR is a bound anonymous function value.
type FuncLitIR struct {
	Params []ParamIR
	Result TypeRef
	Body   []Stmt
}

// Operand is one bound expression.
type Operand struct {
	Kind OperandKind
	Span contract.Span
	Type TypeRef

	// Lit.
	Lit  LitKind
	Text string

	// Name
	Name    string
	IsLocal bool
	IsField bool
	Slot    int
	// DeclSpan is the declaration-site span of a local/parameter/
	// field read: emit formats it into the position strings stock
	// embeds in GetLocalVarByIndex/GetSelfGraphProperty params.
	DeclSpan contract.Span

	// Member access / generic access.
	Target     *Operand
	GenArgs    []TypeRef
	Prop       *PropTarget
	GraphField *GraphFieldTarget

	// TokSpan is the operator/bracket/dot/callee-name token span
	// stock uses as the FuncCaller ID for this operand (zero:
	// fall back to Span).
	TokSpan contract.Span

	// EventID is set when this operand denotes an event reference
	// (dispatch first argument, listener binding).
	EventID uint64

	// MemberID is the string registration ID for graph members
	// (EditorGen graph props/funcs), whose IDs are opaque strings
	// rather than numbers.
	MemberID string

	// Call.
	Func *Operand
	Args []*Operand
	Call *CallTarget
	Mode CallMode

	// Index / unary / binary / cast.
	Index   *Operand
	Operand *Operand
	Left    *Operand
	Right   *Operand
	Op      string
	Postfix bool

	// Composite literal.
	Elems []Elem

	// TypeOf / cast target type.
	RefType *TypeRef

	// FuncLit.
	FuncLit *FuncLitIR
}

// StmtKind classifies bound statements.
type StmtKind int

const (
	StmtBlock StmtKind = iota
	StmtLocal
	StmtAssign
	StmtExpr
	StmtReturn
	StmtBreak
	StmtContinue
	StmtIf
	StmtWhile
	StmtFor
	StmtWait
	StmtStart
)

func (k StmtKind) String() string {
	switch k {
	case StmtBlock:
		return "block"
	case StmtLocal:
		return "local"
	case StmtAssign:
		return "assign"
	case StmtExpr:
		return "expr"
	case StmtReturn:
		return "return"
	case StmtBreak:
		return "break"
	case StmtContinue:
		return "continue"
	case StmtIf:
		return "if"
	case StmtWhile:
		return "while"
	case StmtFor:
		return "for"
	case StmtWait:
		return "wait"
	case StmtStart:
		return "start"
	}
	return "unknown"
}

// CallMode classifies how a call was invoked (start/wait prefix
// statements versus plain calls).
type CallMode int

const (
	CallNormal CallMode = iota
	CallStart
	CallWait
)

func (m CallMode) String() string {
	switch m {
	case CallStart:
		return "start"
	case CallWait:
		return "wait"
	}
	return "call"
}

// LoopVarIR is one for-loop variable with its slot and name-token
// span (control operands embed the formatted span).
type LoopVarIR struct {
	Name string
	Slot int
	Span contract.Span
}

// Stmt is one bound statement.
type Stmt struct {
	Kind StmtKind
	Span contract.Span

	Name   string
	Type   TypeRef
	Slot   int // local slot for StmtLocal
	Op     string
	Target *Operand
	Value  *Operand // assign value / return value lives in Expr for return
	Expr   *Operand

	Body     []Stmt
	ElseBody []Stmt
	// ElseSpan is the `else` token span (final arm position).
	ElseSpan contract.Span

	IndexName string
	ItemName  string
	Vars      []LoopVarIR // for-loop variables in declaration order
	Coll      *Operand
	Start     *Operand
	End       *Operand
	Step      *Operand
}

// ParamIR is one bound parameter.
type ParamIR struct {
	Name string
	Type TypeRef
	Out  bool
	Slot int
	// Span is the parameter name token span (position strings in
	// DefParamInfos keys come from it).
	Span contract.Span
	// Default is the bound default operand, nil when absent.
	Default *Operand
}

// FuncIR is one bound function, anonymous function or event listener.
type FuncIR struct {
	Name      string
	Params    []ParamIR
	Result    TypeRef
	Async     bool
	Body      []Stmt
	SlotCount int
	Span      contract.Span

	// Listener wiring (graph events).
	IsListener bool
	EventID    uint64
	EventName  string
}

// FieldIR is one bound graph field.
type FieldIR struct {
	Name string
	Type TypeRef
	Init *Operand
	Slot int
	Span contract.Span
}

// GraphIR is one bound graph ready for emission.
type GraphIR struct {
	Name      string
	ID        string // registration/blob ID from EditorGen prefix
	File      string
	Static    bool
	Platform  string
	Fields    []FieldIR
	Functions []*FuncIR
	Listeners []*FuncIR
}

// EnumElemKey is a hashable element-enum value key (fixes the v1
// map[any]bool by separating the string/int cases explicitly).
type EnumElemKey struct {
	IsString bool
	Int      int64
	Str      string
}

// PropKey identifies a bound property fact.
type PropKey struct {
	Owner uint64
	ID    int64
}

// Facts is everything lowering discovered about a graph's external
// references. It belongs to the bind result (not the allocator) so
// emit and caching can serialize it per graph.
type Facts struct {
	Enums      map[uint64]bool // enum type IDs used
	Events     map[uint64]bool // event IDs used
	Components map[uint64]bool // component type IDs used
	Props      map[PropKey]bool
	Elements   map[uint64]map[EnumElemKey]bool // enum ID -> element values used
	// TypeOfKeys records canonical typeof witness keys in encounter
	// order (deduplicated), for emit's type-operand plans.
	TypeOfKeys []string
}

// NewFacts returns an empty fact set.
func NewFacts() *Facts {
	return &Facts{
		Enums:      map[uint64]bool{},
		Events:     map[uint64]bool{},
		Components: map[uint64]bool{},
		Props:      map[PropKey]bool{},
		Elements:   map[uint64]map[EnumElemKey]bool{},
	}
}

// GraphFile is the bind output for one .fcg file.
type GraphFile struct {
	Path  string
	Graph *GraphIR
	Facts *Facts
}

// String renders a TypeRef readably (diagnostics/tests).
func (t TypeRef) String() string {
	if t.Text != "" {
		return t.Text
	}
	return t.Head
}

// TypeText joins rendered types (diagnostics).
func TypeText(parts []TypeRef) string {
	strs := make([]string, len(parts))
	for i, p := range parts {
		strs[i] = p.String()
	}
	return strings.Join(strs, ",")
}
