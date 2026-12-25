package ir

import "craftland/compiler-v2/internal/diag"

// Kind tags a node's concrete shape.
// It exists for diagnostics/switching; the type system still prefers sealed
// node structs over "kind + map[string]any" bags.
type Kind uint8

const (
	KindInvalid Kind = iota
	KindModule
	KindFuncDecl
	KindName
)

// Node is a sealed IR node.
//
// The unexported marker method means only types in this package can implement
// Node. That gives us a closed set we can switch over safely, without falling
// back to stringly-typed maps.
type Node interface {
	nodeKind() Kind
	nodeSpan() diag.Pos
}

// Module is the root node for one compiled unit.
type Module struct {
	Span  diag.Pos
	Name  string
	Decls []NodeID // indices into a owning arena; IDs, not pointers, keep the structure copy-friendly
}

func (n *Module) nodeKind() Kind    { return KindModule }
func (n *Module) nodeSpan() diag.Pos { return n.Span }

// FuncDecl is a named function declaration.
// It is intentionally small for M0; fields will grow as sema/lowering land.
type FuncDecl struct {
	Span   diag.Pos
	Name   string
	Symbol SymbolID // filled by sema; zero until resolved
}

func (n *FuncDecl) nodeKind() Kind    { return KindFuncDecl }
func (n *FuncDecl) nodeSpan() diag.Pos { return n.Span }

// Name is a reference to a name before/after resolution.
type Name struct {
	Span   diag.Pos
	Value  string
	Symbol SymbolID // resolved by sema; zero means unresolved
}

func (n *Name) nodeKind() Kind    { return KindName }
func (n *Name) nodeSpan() diag.Pos { return n.Span }
