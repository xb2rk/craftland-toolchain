package ir

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/sema"
)

// FileKind selects the file form (mirrors AST, GRAMMAR §3).
type FileKind uint8

const (
	GraphFileKind FileKind = iota + 1
	HeaderFileKind
)

// Param is one function/event parameter in IR form. Default is
// the lowered default value expression (OB56 default parameter
// values; nil when none). Slot is the lower-assigned frame slot.
type Param struct {
	Name     string
	NameSpan contract.Span
	Type     TypeRef
	Out      bool
	Default  *Expr
	Slot     int
	Span     contract.Span
}

// Func is a lowered function (or a header signature when Body is
// nil). Result is nil for void.
type Func struct {
	Name     string
	NameSpan contract.Span
	Async    bool
	Params   []Param
	Result   *TypeRef
	Body     *Block
	Span     contract.Span
	// ParamBase is the frame slot of Params[0] for anon
	// funcs (stamped by lower, which owns slot numbering);
	// HasParamBase distinguishes an unstamped hand-built
	// func (emit falls back to its own tracker).
	ParamBase    int
	HasParamBase bool
}

// Field is a graph/tuple/component/declare field in IR form.
// Type is nil when inferred from Init. ReadOnly records a
// [readonly] field decorator (assembly attributes bit).
type Field struct {
	Name     string
	NameSpan contract.Span
	Type     *TypeRef
	Init     *Expr
	ReadOnly bool
	Span     contract.Span
	// PropID is the bound property ID for header fields (D3
	// stamp, lower); HasPropID false when unbound or unstamped
	// (hand-built IR).
	PropID    dialect.ID
	HasPropID bool
}

// EventListener is a graph event rule body in IR form. Segments
// is the dotted name split at the single permitted dot. EventID
// is the allocator-issued event ID when the registry carries one.
type EventListener struct {
	Name       string // last dotted segment
	Segments   []string
	NameSpan   contract.Span
	Params     []Param
	Body       *Block
	Span       contract.Span
	EventID    dialect.ID
	HasEventID bool
}

// Graph is one lowered graph (definition or declare header).
// SymbolID is the allocator ID of the graph symbol when issued.
type Graph struct {
	Name   string
	Static bool
	// PlatformClient records a [platform_client] decorator; stock
	// uses server declare flags when it is omitted.
	PlatformClient bool
	// PlatformBoth records both platform decorators on the
	// graph; stock declare flags carry both platform sets.
	PlatformBoth bool
	Fields       []Field
	Funcs        []Func
	Events       []EventListener
	Module       string
	SymbolID     dialect.ID
	HasSymbol    bool
	Span         contract.Span
}

// HeaderKind classifies header-file declarations. Canonical
// vocabulary in dialect as DeclKind; this alias
// keeps ir-local spellings working.
type HeaderKind = dialect.HeaderKind

const (
	HeaderTuple        = dialect.HeaderTuple
	HeaderComponent    = dialect.HeaderComponent
	HeaderEnum         = dialect.HeaderEnum
	HeaderDefine       = dialect.HeaderDefine
	HeaderFuncPoint    = dialect.HeaderFuncPoint
	HeaderFunc         = dialect.HeaderFunc
	HeaderEvent        = dialect.HeaderEvent
	HeaderDeclareGraph = dialect.HeaderDeclareGraph
	HeaderAlias        = dialect.HeaderAlias
)

// AllHeaderKinds lists every HeaderKind in declaration order:
// the single enumeration stage handler tables prove
// exhaustiveness against (Phase 8R Inc3/Inc8).
func AllHeaderKinds() []HeaderKind { return dialect.AllHeaderKinds() }

// HeaderDecl is one lowered header declaration: a small envelope
// (kind + identity + span) plus a sealed payload selected by Kind.
// (V3 carried every header field on one struct behind the Kind;
// the payload split is the anti-bloat correction: adding a header
// kind adds a payload struct, never envelope fields.)
type HeaderDecl struct {
	Kind      HeaderKind
	Name      string
	NameSpan  contract.Span
	Span      contract.Span
	SymbolID  dialect.ID
	HasSymbol bool
	// Symbol is the sema identity of the declaration (Phase
	// 8R Inc8): lower stamps it so emit never recovers
	// identity from the numeric ID via a reverse map.
	Symbol  sema.SymbolID
	Module  string
	Payload HeaderPayload
}

// HeaderPayload is sealed to this package; each concrete payload
// pairs with exactly one HeaderKind.
type HeaderPayload interface{ isHeaderPayload() }

// TupleHeaderPayload is a tuple declaration.
type TupleHeaderPayload struct{ Fields []Field }

func (*TupleHeaderPayload) isHeaderPayload() {}

// ComponentHeaderPayload is a component declaration. Modifier is
// the source spelling: "", "abstract", or "partial" (bridging is
// a decorator fact lower records on the component's fields'
// types, not a modifier).
type ComponentHeaderPayload struct {
	Modifier string
	Fields   []Field
	// Bases are the [combine ...] decorator component bases
	// in source order (assembly base list after the builtin
	// Component base).
	Bases []TypeRef
}

func (*ComponentHeaderPayload) isHeaderPayload() {}

// EnumHeaderPayload is an enum declaration. ElemCarrier is
// the resolved element carrier (D3 stamp, lower) driving the
// assembly item-type pin; BuiltinUnknown when unresolved.
type EnumHeaderPayload struct {
	Members     []EnumMemberIR
	ElemCarrier dialect.BuiltinType
}

func (*EnumHeaderPayload) isHeaderPayload() {}

// EnumMemberIR is one enum member; Value is the lowered literal
// expression when the member carries an explicit value.
type EnumMemberIR struct {
	Name  string
	Value *Expr
	Span  contract.Span
}

// DefineHeaderPayload is a `define Name: Type` declaration.
type DefineHeaderPayload struct{ Domain *TypeRef }

func (*DefineHeaderPayload) isHeaderPayload() {}

// FuncPointHeaderPayload is a `define Name: func(...)` declaration.
type FuncPointHeaderPayload struct{ Func *FuncTypeRef }

func (*FuncPointHeaderPayload) isHeaderPayload() {}

// FuncHeaderPayload is a header function signature (Body nil).
type FuncHeaderPayload struct{ Func *Func }

func (*FuncHeaderPayload) isHeaderPayload() {}

// EventHeaderPayload is a header event declaration (signature).
type EventHeaderPayload struct{ Params []Param }

func (*EventHeaderPayload) isHeaderPayload() {}

// DeclareGraphHeaderPayload is a `declare ... graph` header.
type DeclareGraphHeaderPayload struct{ Graph *Graph }

func (*DeclareGraphHeaderPayload) isHeaderPayload() {}

// AliasHeaderPayload is an alias declaration; Type is the
// resolved alias TypeRef (Class TypeAlias, alternatives verbatim).
type AliasHeaderPayload struct{ Type TypeRef }

func (*AliasHeaderPayload) isHeaderPayload() {}

// File is one lowered source file.
type File struct {
	Path    string
	FileID  contract.FileID
	Kind    FileKind
	Graph   *Graph
	Headers []HeaderDecl
	Span    contract.Span
}
