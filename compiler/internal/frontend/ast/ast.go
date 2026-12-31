// Package ast defines the typed FC syntax tree (GRAMMAR §13 rules).
// Nodes are pure values: no IO, no stringly dispatch. Type identity is
// structural (DomainType/TypeRef), never a reparsed spelling.
package ast

import "craftland/compiler/internal/contract"

// Node is any syntax tree node with a source span.
type Node interface {
	Span() contract.Span
	node()
}

// Decl is a top-level or graph-body declaration.
type Decl interface {
	Node
	decl()
}

// Stmt is a statement inside a code block.
type Stmt interface {
	Node
	stmt()
}

// Expr is an expression.
type Expr interface {
	Node
	expr()
}

// FileKind selects the GRAMMAR §3 file form.
type FileKind uint8

const (
	GraphFileKind FileKind = iota + 1
	HeaderFileKind
)

// File is one parsed source file.
type File struct {
	Path        string
	FileID      contract.FileID
	Kind        FileKind
	Imports     []*ImportDecl
	Graph       *GraphDecl // GraphFileKind only
	HeaderDecls []Decl     // HeaderFileKind only
	Span_       contract.Span
}

func (f *File) Span() contract.Span { return f.Span_ }
func (*File) node()                 {}

// ImportDecl is one importDecl (GRAMMAR §3.3).
type ImportDecl struct {
	Lib    bool   // true: importFile form; false: importPartFile form
	Name   string // part-import identifier (empty for Lib)
	Path   string // raw string-token text, quotes preserved
	Alias  string
	HasAli bool
	Span_  contract.Span
}

func (d *ImportDecl) Span() contract.Span { return d.Span_ }
func (*ImportDecl) node()                 {}
func (*ImportDecl) decl()                 {}

// DecoratorKind classifies a §4.1 decorator body.
type DecoratorKind uint8

const (
	DecoratorCustom DecoratorKind = iota + 1
	DecoratorAccept
	DecoratorElement
	DecoratorBridging
	DecoratorCombine
	DecoratorReadOnly
)

// Decorator is one bracket group preceding a declaration or field.
// Which payload fields are set depends on Kind: Custom uses Name,
// Element/Accept use Type (Accept may list more in Types), Combine
// uses Types, Bridging/ReadOnly carry no payload.
type Decorator struct {
	Kind  DecoratorKind
	Name  string // custom identifier (DecoratorCustom)
	Type  *DomainType
	Types []DomainType // accept/combine lists
	// NameSpan is the decorator name/keyword token span
	// (stock anchors some diagnostics there, inside the
	// brackets, rather than at the '['). Excluded from
	// JSON dumps: AST goldens pin the frozen shape.
	NameSpan contract.Span `json:"-"`
	Span_    contract.Span
}

func (d Decorator) Span() contract.Span { return d.Span_ }
