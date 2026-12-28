package ast

import "craftland/compiler-v2.5/internal/contract"

// GraphDecl is `[static] graph Name { graphElementList }` (GRAMMAR §3.1/§5).
type GraphDecl struct {
	Static     bool
	Name       string
	Body       []Decl // FieldDecl, FuncDecl, EventListenerDecl
	Decorators []Decorator
	Span_      contract.Span
}

func (d *GraphDecl) Span() contract.Span { return d.Span_ }
func (*GraphDecl) node()                 {}
func (*GraphDecl) decl()                 {}

// FieldDecl is `name [type] [= value]` (GRAMMAR §5, tuple/component fields).
// Type is nil for the `name = value` form. NameSpan is the field-name token
// (Span_ may start earlier at a decorator, P7 wire pos needs the name token).
type FieldDecl struct {
	Name       string
	NameSpan   contract.Span
	Type       *DomainType
	Init       Expr
	Decorators []Decorator
	Span_      contract.Span
}

func (d *FieldDecl) Span() contract.Span { return d.Span_ }
func (*FieldDecl) node()                 {}
func (*FieldDecl) decl()                 {}

// FuncDecl is a func definition with a body (GRAMMAR §4.7).
// NameSpan is the func-name token (Span_ starts at async/func).
type FuncDecl struct {
	Async      bool
	Name       string
	NameSpan   contract.Span
	Sig        Signature
	Body       *BlockStmt
	Decorators []Decorator
	Span_      contract.Span
}

func (d *FuncDecl) Span() contract.Span { return d.Span_ }
func (*FuncDecl) node()                 {}
func (*FuncDecl) decl()                 {}

// EventListenerDecl is `event [seg.]Name(params) { ... }` in a graph body
// (GRAMMAR §4.8). Segments preserves the full dotted chain. NameSpan is the
// last segment's name token.
type EventListenerDecl struct {
	Segments []string
	NameSpan contract.Span
	Params   []Param
	Body     *BlockStmt
	Span_    contract.Span
}

func (d *EventListenerDecl) Span() contract.Span { return d.Span_ }
func (*EventListenerDecl) node()                 {}
func (*EventListenerDecl) decl()                 {}

// AnonFuncExpr is an anonymous function value (GRAMMAR §4.7).
type AnonFuncExpr struct {
	Async bool
	Sig   Signature
	Body  *BlockStmt
	Span_ contract.Span
}

func (e *AnonFuncExpr) Span() contract.Span { return e.Span_ }
func (*AnonFuncExpr) node()                 {}
func (*AnonFuncExpr) expr()                 {}

// DefineTypeDecl is `define Name [: Domain]` (GRAMMAR §4.2).
type DefineTypeDecl struct {
	Name       TypeRef
	Domain     *DomainType
	Decorators []Decorator
	Span_      contract.Span
}

func (d *DefineTypeDecl) Span() contract.Span { return d.Span_ }
func (*DefineTypeDecl) node()                 {}
func (*DefineTypeDecl) decl()                 {}

// DefineFuncPointDecl is `define Name : func...` (GRAMMAR §4.2).
type DefineFuncPointDecl struct {
	Name  TypeRef
	Async bool
	Sig   Signature
	Span_ contract.Span
}

func (d *DefineFuncPointDecl) Span() contract.Span { return d.Span_ }
func (*DefineFuncPointDecl) node()                 {}
func (*DefineFuncPointDecl) decl()                 {}

// AliasDecl is `alias Name = type` (GRAMMAR §4.3).
type AliasDecl struct {
	Name       string
	Type       AliasExpr
	Decorators []Decorator
	Span_      contract.Span
}

func (d *AliasDecl) Span() contract.Span { return d.Span_ }
func (*AliasDecl) node()                 {}
func (*AliasDecl) decl()                 {}

// EnumMember is one enumStmtDecl (GRAMMAR §4.4). Value is a basicLit.
type EnumMember struct {
	Name       string
	Value      Expr
	Decorators []Decorator
	Span_      contract.Span
}

// EnumDecl is `[partial] enum Name { ... }` (GRAMMAR §4.4).
type EnumDecl struct {
	Partial    bool
	Name       DomainType
	Members    []EnumMember
	Decorators []Decorator
	Span_      contract.Span
}

func (d *EnumDecl) Span() contract.Span { return d.Span_ }
func (*EnumDecl) node()                 {}
func (*EnumDecl) decl()                 {}

// TupleDecl is `tuple Name { fields }` (GRAMMAR §4.5).
type TupleDecl struct {
	Name       DomainType
	Fields     []FieldDecl
	Decorators []Decorator
	Span_      contract.Span
}

func (d *TupleDecl) Span() contract.Span { return d.Span_ }
func (*TupleDecl) node()                 {}
func (*TupleDecl) decl()                 {}

// ComponentDecl is `[abstract|partial] component Name { fields }` (§4.6).
type ComponentDecl struct {
	Modifier   string // "", "abstract", or "partial"
	Name       DomainType
	Fields     []FieldDecl
	Decorators []Decorator
	Span_      contract.Span
}

func (d *ComponentDecl) Span() contract.Span { return d.Span_ }
func (*ComponentDecl) node()                 {}
func (*ComponentDecl) decl()                 {}

// FuncHeaderDecl is a signature-only func declaration (GRAMMAR §4.7, header).
type FuncHeaderDecl struct {
	Async      bool
	Name       string
	NameSpan   contract.Span
	Sig        Signature
	Decorators []Decorator
	Span_      contract.Span
}

func (d *FuncHeaderDecl) Span() contract.Span { return d.Span_ }
func (*FuncHeaderDecl) node()                 {}
func (*FuncHeaderDecl) decl()                 {}

// EventHeaderDecl is a signature-only event declaration (GRAMMAR §4.8).
type EventHeaderDecl struct {
	Name       string
	Params     []Param
	Decorators []Decorator
	Span_      contract.Span
}

func (d *EventHeaderDecl) Span() contract.Span { return d.Span_ }
func (*EventHeaderDecl) node()                 {}
func (*EventHeaderDecl) decl()                 {}

// DeclareMember is one declare-graph block member (GRAMMAR §4.9).
type DeclareMember interface {
	Node
	declareMember()
}

// DeclarePropDecl is `Name DomainType` inside declare graph.
type DeclarePropDecl struct {
	Name     string
	NameSpan contract.Span
	Type     DomainType
	Span_    contract.Span
}

func (d *DeclarePropDecl) Span() contract.Span { return d.Span_ }
func (*DeclarePropDecl) node()                 {}
func (*DeclarePropDecl) declareMember()        {}

// DeclareFuncDecl is `[async] func Name signature` inside declare graph.
type DeclareFuncDecl struct {
	Async    bool
	Name     string
	NameSpan contract.Span
	Sig      Signature
	Span_    contract.Span
}

func (d *DeclareFuncDecl) Span() contract.Span { return d.Span_ }
func (*DeclareFuncDecl) node()                 {}
func (*DeclareFuncDecl) declareMember()        {}

// DeclareGraphDecl is `declare [static] graph Name { ... }` (§4.9).
type DeclareGraphDecl struct {
	Static     bool
	Name       string
	Body       []DeclareMember
	Decorators []Decorator
	Span_      contract.Span
}

func (d *DeclareGraphDecl) Span() contract.Span { return d.Span_ }
func (*DeclareGraphDecl) node()                 {}
func (*DeclareGraphDecl) decl()                 {}
