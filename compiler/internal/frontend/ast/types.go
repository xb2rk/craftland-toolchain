package ast

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
)

// DomainType is `[qualifiedIdent .] type_` (GRAMMAR §9.1).
type DomainType struct {
	Qualifier string // empty when unqualified
	Type      TypeRef
	Span_     contract.Span
}

func (t DomainType) Span() contract.Span { return t.Span_ }

// TypeKind classifies a TypeRef.
type TypeKind uint8

const (
	TypeNamed TypeKind = iota + 1
	TypeReserved
	TypeGeneric
	TypeFunc
)

// GenericFamily is the typed generic base of a TypeGeneric,
// assigned by the parser from the List/Map/entity token kind so
// downstream phases compare enums, not spellings. Canonical
// vocabulary in dialect (Phase 8R Inc8).
type GenericFamily = dialect.GenericFamily

const (
	FamilyNone   = dialect.FamilyNone
	FamilyList   = dialect.FamilyList
	FamilyMap    = dialect.FamilyMap
	FamilyEntity = dialect.FamilyEntity
)

// TypeRef is one type_ production (GRAMMAR §9). Name holds the named or
// reserved spelling, or the generic base spelling for TypeGeneric
// (mirroring Family). Args are the generic arguments in source order.
type TypeRef struct {
	Kind   TypeKind
	Name   string
	Family GenericFamily
	Args   []DomainType
	Func   *FuncTypeRef
	Span_  contract.Span
}

func (t TypeRef) Span() contract.Span { return t.Span_ }

// FuncTypeRef is a function-point type (GRAMMAR §9.3).
type FuncTypeRef struct {
	Async bool
	Sig   Signature
}

// Signature is `parametersWithOut [result]` (GRAMMAR §6.1/§6.4).
// Result is nil when the signature declares no result type.
type Signature struct {
	Params []ParamWithOut
	Result *DomainType
}

// ParamWithOut is one parameterWithOutDecl (GRAMMAR §6.3). Default is a
// basicLit expression, nil when no default was declared.
type ParamWithOut struct {
	Out      bool
	Name     string
	NameSpan contract.Span // name token only (Span_ may start at `out`)
	Type     DomainType
	Default  Expr
	Span_    contract.Span
}

func (p ParamWithOut) Span() contract.Span { return p.Span_ }

// Param is one event parameterDecl (GRAMMAR §6.2): name + type only.
type Param struct {
	Name     string
	NameSpan contract.Span
	Type     DomainType
	Span_    contract.Span
}

func (p Param) Span() contract.Span { return p.Span_ }

// AliasExpr is an alias right-hand side (GRAMMAR §9.4, V1 aliasStmt):
// domain types combined with `|` and `&`, parentheses allowed.
type AliasExpr interface {
	Node
	aliasExpr()
}

// AliasTypeExpr is a leaf domain type in an alias expression.
type AliasTypeExpr struct {
	Type  DomainType
	Span_ contract.Span
}

func (e *AliasTypeExpr) Span() contract.Span { return e.Span_ }
func (*AliasTypeExpr) node()                 {}
func (*AliasTypeExpr) aliasExpr()            {}

// AliasParenExpr is a parenthesized alias sub-expression.
type AliasParenExpr struct {
	Inner AliasExpr
	Span_ contract.Span
}

func (e *AliasParenExpr) Span() contract.Span { return e.Span_ }
func (*AliasParenExpr) node()                 {}
func (*AliasParenExpr) aliasExpr()            {}

// AliasOp classifies an alias combination operator (GRAMMAR
// §9.4). Canonical vocabulary in dialect (Phase 8R Inc8).
type AliasOp = dialect.AliasOp

const (
	AliasOr  = dialect.AliasOr
	AliasAnd = dialect.AliasAnd
)

// AliasBinaryExpr combines two alias expressions with `|` or `&`.
type AliasBinaryExpr struct {
	Op    AliasOp
	Left  AliasExpr
	Right AliasExpr
	Span_ contract.Span
}

func (e *AliasBinaryExpr) Span() contract.Span { return e.Span_ }
func (*AliasBinaryExpr) node()                 {}
func (*AliasBinaryExpr) aliasExpr()            {}
