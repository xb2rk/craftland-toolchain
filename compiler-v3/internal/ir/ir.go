// Package ir is the typed intermediate representation between sema
// and emit. Lower copies sema's resolutions (Ref, ExprTypes) into
// these nodes verbatim; IR contains no name-resolution decisions
// (DESIGN-BIGBANG increment 5 gate). Emit (increment 6) will switch
// on Kind/payload types exhaustively.
package ir

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/sema"
)

// TypeRef is the IR form of a resolved sema type. It carries the
// carrier identity (dialect vocabulary) and the declaring symbol's
// ID; it never re-resolves names. Alias types copy alternatives and
// operator verbatim (decision: lower does not pick an alternative).
type TypeRef struct {
	Class        sema.TypeClass
	Name         string // spelling for unknown/named display
	Carrier      dialect.BuiltinType
	Scalar       dialect.ScalarKind
	ColorCarrier bool
	SymbolID     sema.SymbolID
	HasSymbol    bool
	Family       ast.GenericFamily
	Args         []TypeRef
	Func         *ast.FuncTypeRef
	AliasOp      ast.AliasOp
	Alternatives []TypeRef
	CtorFamily   ast.GenericFamily
}

// TypeRefFromInfo copies a resolved sema type into IR form. This is
// a mechanical 1-1 copy (symbol pointer becomes SymbolID); it makes
// no resolution decisions.
func TypeRefFromInfo(t sema.TypeInfo) TypeRef {
	r := TypeRef{
		Class:        t.Class,
		Name:         t.Name,
		Carrier:      t.Builtin,
		Scalar:       t.Scalar,
		ColorCarrier: t.ColorCarrier,
		Family:       t.Family,
		Func:         t.Func,
		AliasOp:      t.AliasOp,
		CtorFamily:   t.CtorFamily,
	}
	if t.Symbol != nil {
		r.SymbolID = t.Symbol.ID
		r.HasSymbol = true
	}
	for _, a := range t.Args {
		r.Args = append(r.Args, TypeRefFromInfo(a))
	}
	for _, a := range t.Alternatives {
		r.Alternatives = append(r.Alternatives, TypeRefFromInfo(a))
	}
	return r
}

// CarrierSpec returns the dialect data row for this type's carrier.
func (t TypeRef) CarrierSpec() dialect.CarrierSpec { return dialect.CarrierOf(t.Carrier) }

// IsString reports whether this type's scalar domain is string
// (builtin string carrier or a define/enum over string). Single
// definition shared by emit's concat/assign decisions.
func (t TypeRef) IsString() bool {
	return t.Carrier == dialect.BuiltinString || t.Scalar == dialect.ScalarString
}

// ExprKind classifies IR expression nodes (grammar-closed forms).
type ExprKind uint8

const (
	ExprLiteral ExprKind = iota + 1
	ExprIdent
	ExprMember
	ExprCall
	ExprEntityRef
	ExprUnary
	ExprBinary
	ExprCast
	ExprTypeof
	ExprIdentLiteral
	ExprGenericPostfix
	ExprIndex
	ExprListLit
	ExprMapLit
	ExprTupleLit
	ExprVectorLit
	ExprLocString
	ExprAnonFunc
	ExprOutVar
)

// Expr is one lowered expression. Ref is the sema resolution copied
// verbatim for value-position Ident/Member/Call/EntityRef nodes;
// HasRef is false for purely structural nodes (literals, binary…).
type Expr struct {
	Kind    ExprKind
	Span    contract.Span
	Type    TypeRef
	HasType bool
	Ref     sema.Ref
	HasRef  bool
	Payload ExprPayload
}

// ExprPayload is sealed to this package; emit type-switches exhaustively.
type ExprPayload interface{ isExprPayload() }

// LiteralPayload is an atomic literal (text kept; carrier encode is emit's job).
type LiteralPayload struct {
	Kind ast.LiteralKind
	Text string
	Neg  bool
}

func (*LiteralPayload) isExprPayload() {}

// IdentPayload carries the written name and, for RefLocalSlot, the
// slot lower assigned in this frame (-1 when not a local).
type IdentPayload struct {
	Name      string
	LocalSlot int
}

func (*IdentPayload) isExprPayload() {}

// MemberPayload is object.member; the resolution itself lives in Ref.
type MemberPayload struct {
	Object   *Expr
	Name     string
	NameSpan contract.Span
	DotSpan  contract.Span
}

func (*MemberPayload) isExprPayload() {}

// CallPayload is callee+args; mode/target/result live in Ref (RefCall).
type CallPayload struct {
	Callee *Expr
	Args   []*Expr
}

func (*CallPayload) isExprPayload() {}

// UnaryPayload is a prefix operation.
type UnaryPayload struct {
	Op    ast.UnaryOp
	Value *Expr
}

func (*UnaryPayload) isExprPayload() {}

// BinaryPayload is an infix operation; result typing is in Expr.Type.
// OpSpan is the operator token span (stock caller f1 for
// compare/arithmetic callers).
type BinaryPayload struct {
	Op          ast.BinaryOp
	Left, Right *Expr
	OpSpan      contract.Span
}

func (*BinaryPayload) isExprPayload() {}

// CastPayload is `value as Target`.
type CastPayload struct {
	Value  *Expr
	Target TypeRef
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

// GenericPostfixPayload is postfixed component/graph view `obj<T>`.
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
}

func (*IndexPayload) isExprPayload() {}

// ListPayload is a list literal; ElemType is nil for the bare brace form.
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

// MapPayload is a map literal; ElemType is nil for the bare brace form.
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

// TuplePayload is a named tuple literal.
type TuplePayload struct {
	Qualifier string
	Name      string
	Fields    []NamedFieldIR
}

func (*TuplePayload) isExprPayload() {}

// VectorPayload is a Vector2/Vector3/Quaternion literal.
type VectorPayload struct {
	Head    string
	Carrier dialect.BuiltinType
	Elems   []*Expr
}

func (*VectorPayload) isExprPayload() {}

// LocStringPayload is LocString{text, args}.
type LocStringPayload struct {
	Text *Expr
	Args *Expr
}

func (*LocStringPayload) isExprPayload() {}

// AnonFuncPayload wraps a lowered anonymous function (own frame).
type AnonFuncPayload struct{ Func *Func }

func (*AnonFuncPayload) isExprPayload() {}

// OutVarPayload is an `out var name` call argument; lower assigned Slot.
type OutVarPayload struct {
	Name     string
	NameSpan contract.Span
	Slot     int
}

func (*OutVarPayload) isExprPayload() {}

// StmtKind classifies IR statement nodes (grammar-closed forms).
type StmtKind uint8

const (
	StmtBlock StmtKind = iota + 1
	StmtExpr
	StmtCall
	StmtVarDecl
	StmtAssign
	StmtFuncPointAssign
	StmtSelfModify
	StmtReturn
	StmtIf
	StmtWhile
	StmtFor
	StmtSwitch
	StmtBreak
	StmtContinue
)

// Block is a statement list in braces.
type Block struct {
	Stmts []*Stmt
	Span  contract.Span
}

// Stmt is one lowered statement.
type Stmt struct {
	Kind    StmtKind
	Span    contract.Span
	Payload StmtPayload
}

// StmtPayload is sealed to this package.
type StmtPayload interface{ isStmtPayload() }

// BlockPayload wraps a nested block used as a statement.
type BlockPayload struct{ Block *Block }

func (*BlockPayload) isStmtPayload() {}

// ExprStmtPayload is a bare expression statement.
type ExprStmtPayload struct{ Expr *Expr }

func (*ExprStmtPayload) isStmtPayload() {}

// CallStmtPayload is a call statement; mode/target/result are in the
// call Expr's Ref (sema recorded RefCall on the statement node).
type CallStmtPayload struct{ Call *Expr }

func (*CallStmtPayload) isStmtPayload() {}

// VarDeclPayload declares a local; Slot is lower-assigned in this frame.
type VarDeclPayload struct {
	Name     string
	NameSpan contract.Span
	Declared *TypeRef // nil = inference form; type is in Init.Type
	Init     *Expr
	Slot     int
}

func (*VarDeclPayload) isStmtPayload() {}

// AssignPayload is `target op= value`.
type AssignPayload struct {
	Op     ast.AssignOp
	Target *Expr
	Value  *Expr
}

func (*AssignPayload) isStmtPayload() {}

// FuncPointAssignPayload is `target = anonFunc`.
type FuncPointAssignPayload struct {
	Target *Expr
	Value  *Expr
}

func (*FuncPointAssignPayload) isStmtPayload() {}

// SelfModifyPayload is `target++` / `target--`.
type SelfModifyPayload struct {
	Target *Expr
	Inc    bool
}

func (*SelfModifyPayload) isStmtPayload() {}

// ReturnPayload returns Value (nil for bare return).
type ReturnPayload struct{ Value *Expr }

func (*ReturnPayload) isStmtPayload() {}

// IfPayload branches; Else is nil or a StmtBlock/StmtIf statement.
// ElseSpan is the `else` keyword span (stock else-CodeBlock f1).
type IfPayload struct {
	Cond     *Expr
	Then     *Block
	Else     *Stmt
	ElseSpan contract.Span
	// CondSpan is the full condition span including parentheses
	// (stock CodeBlock f1 keys on the '(' token for arm blocks).
	CondSpan contract.Span
}

func (*IfPayload) isStmtPayload() {}

// WhilePayload loops on Cond.
type WhilePayload struct {
	Cond *Expr
	Body *Block
}

func (*WhilePayload) isStmtPayload() {}

// RangeForIR is `key, value in collection`.
type RangeForIR struct {
	Key        string
	KeySpan    contract.Span
	KeySlot    int
	Value      string
	ValSpan    contract.Span
	ValueSlot  int
	Collection *Expr
}

// ForClauseIR is `var = start, end [, step]`; iterator type is int
// (sema D-4); Step is nil when omitted.
type ForClauseIR struct {
	Var      string
	VarSpan  contract.Span
	IterSlot int
	Start    *Expr
	End      *Expr
	Step     *Expr
}

// ForPayload is a for statement; exactly one of Range/Clause is set.
type ForPayload struct {
	Range  *RangeForIR
	Clause *ForClauseIR
	Body   *Block
}

func (*ForPayload) isStmtPayload() {}

// SwitchClauseIR is one case/default clause.
type SwitchClauseIR struct {
	Value     *Expr // nil = default
	IsDefault bool
	Body      *Block
	Span      contract.Span
}

// SwitchPayload is a switch statement.
type SwitchPayload struct {
	Subject *Expr
	Clauses []SwitchClauseIR
}

func (*SwitchPayload) isStmtPayload() {}

// Param is one function/event parameter in IR form.
type Param struct {
	Name     string
	NameSpan contract.Span
	Type     TypeRef
	Out      bool
	Default  *Expr
	Slot     int
	Span     contract.Span
}

// Func is a lowered function (or header signature when Body is nil).
type Func struct {
	Name     string
	NameSpan contract.Span
	Async    bool
	Params   []Param
	Result   *TypeRef // nil = void
	Body     *Block
	Span     contract.Span
}

// Field is a graph/tuple/component/declare field in IR form.
type Field struct {
	Name     string
	NameSpan contract.Span
	Type     *TypeRef // nil when inferred from Init
	Init     *Expr
	Span     contract.Span
}

// EventListener is a graph event rule body in IR form. EventID is
// the baked wire/editor event ID when sema's registry carries one;
// project events without one are owned by the allocator at emit.
type EventListener struct {
	Name       string // last dotted segment
	Segments   []string
	NameSpan   contract.Span
	Params     []Param
	Body       *Block
	Span       contract.Span
	EventID    uint64
	HasEventID bool
}

// Graph is one lowered graph (definition or declare header).
type Graph struct {
	Name   string
	Static bool
	// PlatformClient records a [platform_client] decorator; stock
	// uses server declare flags when it is omitted.
	PlatformClient bool
	Fields         []Field
	Funcs          []Func
	Events         []EventListener
	Module         string
	SymbolID       sema.SymbolID
	HasSymbol      bool
	Span           contract.Span
}

// HeaderKind classifies header-file declarations.
type HeaderKind uint8

const (
	HeaderTuple HeaderKind = iota + 1
	HeaderComponent
	HeaderEnum
	HeaderDefine
	HeaderFuncPoint
	HeaderFunc
	HeaderEvent
	HeaderDeclareGraph
	HeaderAlias
)

// EnumMemberIR is one enum member; Value is the lowered literal when present.
type EnumMemberIR struct {
	Name  string
	Value *Expr
	Span  contract.Span
}

// HeaderDecl is one lowered header declaration.
type HeaderDecl struct {
	Kind      HeaderKind
	Name      string
	NameSpan  contract.Span
	Span      contract.Span
	SymbolID  sema.SymbolID
	HasSymbol bool
	Module    string
	Fields    []Field
	Members   []EnumMemberIR
	Funcs     []Func
	Params    []Param
	Result    *TypeRef
	Domain    *TypeRef
	Async     bool
	Static    bool
	Modifier  string
	Graph     *Graph
}

// File is one lowered source file.
type File struct {
	Path    string
	FileID  contract.FileID
	Kind    ast.FileKind
	Graph   *Graph
	Headers []HeaderDecl
	Span    contract.Span
}
