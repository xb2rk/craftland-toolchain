package ast

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
)

// IdentExpr is a single-token identifier (qualifiedIdent, including
// thisEntity/globalEntity spellings preserved in Name).
type IdentExpr struct {
	Name  string
	Span_ contract.Span
}

func (e *IdentExpr) Span() contract.Span { return e.Span_ }
func (*IdentExpr) node()                 {}
func (*IdentExpr) expr()                 {}

// EntityRefExpr is a bare thisEntity/globalEntity primary
// (GRAMMAR §8.2). Global distinguishes the two host references
// without spelling comparisons downstream.
type EntityRefExpr struct {
	Global bool
	Span_  contract.Span
}

func (e *EntityRefExpr) Span() contract.Span { return e.Span_ }
func (*EntityRefExpr) node()                 {}
func (*EntityRefExpr) expr()                 {}

// LiteralKind classifies atomic literals (GRAMMAR §10.2
// basicLit atoms). Canonical vocabulary lives in dialect
// ; this alias is the identical type.
type LiteralKind = dialect.LiteralKind

const (
	LitInt    = dialect.LitInt
	LitFloat  = dialect.LitFloat
	LitImag   = dialect.LitImag
	LitString = dialect.LitString
	LitRune   = dialect.LitRune
	LitBool   = dialect.LitBool
	LitNil    = dialect.LitNil
	LitColor  = dialect.LitColor
)

// LiteralExpr is an atomic literal. Text is the token spelling; Neg
// records a folded leading minus from basicLit (enum/default forms).
// Value is the typed value parsed once at construction
// (ParseLiteralValue); it is excluded from JSON so the frozen
// AST goldens keep pinning tree shape and spelling — typed
// values are pinned by parser truth-table tests.
type LiteralExpr struct {
	Kind  LiteralKind
	Text  string
	Neg   bool
	Value dialect.LiteralValue `json:"-"`
	Span_ contract.Span
}

func (e *LiteralExpr) Span() contract.Span { return e.Span_ }
func (*LiteralExpr) node()                 {}
func (*LiteralExpr) expr()                 {}

// VectorLitExpr is `Vector2{...}`/`Vector3{...}`/`Quaternion{...}` (§10.1).
type VectorLitExpr struct {
	Head  string
	Elems []Expr
	Span_ contract.Span
}

func (e *VectorLitExpr) Span() contract.Span { return e.Span_ }
func (*VectorLitExpr) node()                 {}
func (*VectorLitExpr) expr()                 {}

// ListLitExpr is `List<T>{...}` or a bare `{...}` list form (§10.1).
// Type is nil for the bare brace form.
type ListLitExpr struct {
	Type  *DomainType
	Elems []Expr
	Span_ contract.Span
}

func (e *ListLitExpr) Span() contract.Span { return e.Span_ }
func (*ListLitExpr) node()                 {}
func (*ListLitExpr) expr()                 {}

// MapItem is one `key: value` entry (GRAMMAR §10.1).
type MapItem struct {
	Key   Expr
	Value Expr
	Span_ contract.Span
}

// MapLitExpr is `Map<K,V>{...}` or a bare `{k: v}` map form (§10.1).
// Type is nil for the bare brace form.
type MapLitExpr struct {
	Type  *DomainType
	Items []MapItem
	Span_ contract.Span
}

func (e *MapLitExpr) Span() contract.Span { return e.Span_ }
func (*MapLitExpr) node()                 {}
func (*MapLitExpr) expr()                 {}

// NamedField is one `Name = value` struct-literal field (GRAMMAR §10.1).
type NamedField struct {
	Name  string
	Value Expr
	Span_ contract.Span
}

// TupleLitExpr is a named struct literal `Type{Field = value}` (§10.1).
type TupleLitExpr struct {
	Qualifier string // dotted head qualifier, may be empty
	Name      string
	Fields    []NamedField
	Span_     contract.Span
}

func (e *TupleLitExpr) Span() contract.Span { return e.Span_ }
func (*TupleLitExpr) node()                 {}
func (*TupleLitExpr) expr()                 {}

// LocStringLitExpr is `LocString{text, list}` (GRAMMAR §10.1).
type LocStringLitExpr struct {
	Text  Expr
	Args  *ListLitExpr
	Span_ contract.Span
}

func (e *LocStringLitExpr) Span() contract.Span { return e.Span_ }
func (*LocStringLitExpr) node()                 {}
func (*LocStringLitExpr) expr()                 {}

// CallExpr is `callee(args)` (GRAMMAR §8.4). Args elements are Expr
// or *OutVarArgExpr.
type CallExpr struct {
	Callee Expr
	Args   []Expr
	Span_  contract.Span
}

func (e *CallExpr) Span() contract.Span { return e.Span_ }
func (*CallExpr) node()                 {}
func (*CallExpr) expr()                 {}

// OutVarArgExpr is `out var name` (GRAMMAR §6.5). NameSpan is the name
// token after `out var`.
type OutVarArgExpr struct {
	Name     string
	NameSpan contract.Span
	Span_    contract.Span
}

func (e *OutVarArgExpr) Span() contract.Span { return e.Span_ }
func (*OutVarArgExpr) node()                 {}
func (*OutVarArgExpr) expr()                 {}

// MemberExpr is `object.Name` (GRAMMAR §8.2). NameSpan is the member-name
// token after the dot (wire property operands key on it); DotSpan is the
// dot token (property/graph-field callers key on it).
type MemberExpr struct {
	Object   Expr
	Name     string
	NameSpan contract.Span
	DotSpan  contract.Span
	Span_    contract.Span
}

func (e *MemberExpr) Span() contract.Span { return e.Span_ }
func (*MemberExpr) node()                 {}
func (*MemberExpr) expr()                 {}

// IndexExpr is `object[index]` (GRAMMAR §8.3). BracketSpan is the
// `[` token span (stock collection-read caller f1 keys on it).
type IndexExpr struct {
	Object      Expr
	Index       Expr
	BracketSpan contract.Span
	Span_       contract.Span
}

func (e *IndexExpr) Span() contract.Span { return e.Span_ }
func (*IndexExpr) node()                 {}
func (*IndexExpr) expr()                 {}

// GenericPostfixExpr is `expr<Type,...>` postfix generic access (§8.2).
type GenericPostfixExpr struct {
	Object Expr
	Args   []DomainType
	Span_  contract.Span
}

func (e *GenericPostfixExpr) Span() contract.Span { return e.Span_ }
func (*GenericPostfixExpr) node()                 {}
func (*GenericPostfixExpr) expr()                 {}

// ParenExpr is a parenthesized expression (GRAMMAR §10.3).
type ParenExpr struct {
	Value Expr
	Span_ contract.Span
}

func (e *ParenExpr) Span() contract.Span { return e.Span_ }
func (*ParenExpr) node()                 {}
func (*ParenExpr) expr()                 {}

// UnaryOp classifies prefix unary operators (GRAMMAR §8.1
// level 10). Canonical vocabulary in dialect.
type UnaryOp = dialect.UnaryOp

const (
	OpPos    = dialect.UnaryPos
	OpNeg    = dialect.UnaryNeg
	OpNot    = dialect.UnaryNot
	OpBitNot = dialect.UnaryBitNot
)

// UnaryExpr is a prefix unary operation.
type UnaryExpr struct {
	Op    UnaryOp
	Value Expr
	Span_ contract.Span
}

func (e *UnaryExpr) Span() contract.Span { return e.Span_ }
func (*UnaryExpr) node()                 {}
func (*UnaryExpr) expr()                 {}

// BinaryOp classifies binary operators (GRAMMAR §8.1 levels
// 1-9). Canonical vocabulary in dialect.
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

// BinaryExpr is a binary operation with left-associative tree shape.
// OpSpan is the operator token span (stock caller f1 keys on it for
// compare/arithmetic callers).
type BinaryExpr struct {
	Op     BinaryOp
	Left   Expr
	Right  Expr
	OpSpan contract.Span
	Span_  contract.Span
}

func (e *BinaryExpr) Span() contract.Span { return e.Span_ }
func (*BinaryExpr) node()                 {}
func (*BinaryExpr) expr()                 {}

// CastExpr is `expr as Domain` (GRAMMAR §8.6; tightest postfix binding).
type CastExpr struct {
	Value Expr
	Type  DomainType
	// OpSpan is the `as` keyword token span (stock
	// anchors composite-cast failures there).
	OpSpan contract.Span
	Span_  contract.Span
}

func (e *CastExpr) Span() contract.Span { return e.Span_ }
func (*CastExpr) node()                 {}
func (*CastExpr) expr()                 {}

// TypeofExpr is `typeof(Type)` (GRAMMAR §8.5).
type TypeofExpr struct {
	Type  DomainType
	Span_ contract.Span
}

func (e *TypeofExpr) Span() contract.Span { return e.Span_ }
func (*TypeofExpr) node()                 {}
func (*TypeofExpr) expr()                 {}

// IdentLiteralExpr is `DomainType.Name` field-initializer form
// (GRAMMAR §5 identLiteralValue, e.g. Color.Red).
type IdentLiteralExpr struct {
	Type  DomainType
	Name  string
	Span_ contract.Span
}

func (e *IdentLiteralExpr) Span() contract.Span { return e.Span_ }
func (*IdentLiteralExpr) node()                 {}
func (*IdentLiteralExpr) expr()                 {}
