package ast

import "craftland/compiler-v2/contract"

// Node is implemented by every AST node.
type Node interface {
	NodeSpan() contract.Span
}

// DeclKind is the closed set of declaration kinds.
type DeclKind uint8

const (
	DeclImport DeclKind = iota + 1
	DeclEnum
	DeclDefine
	DeclFunc
	DeclEvent
	DeclGraph
	DeclField
	DeclAlias
	DeclComponent
	DeclTuple
	DeclDeclareGraph
	DeclImportPart
	DeclDefineFuncPoint
)

func (k DeclKind) String() string {
	switch k {
	case DeclImport:
		return "import"
	case DeclEnum:
		return "enum"
	case DeclDefine:
		return "define"
	case DeclFunc:
		return "func"
	case DeclEvent:
		return "event"
	case DeclGraph:
		return "graph"
	case DeclField:
		return "field"
	case DeclAlias:
		return "alias"
	case DeclComponent:
		return "component"
	case DeclTuple:
		return "tuple"
	case DeclDeclareGraph:
		return "declare-graph"
	case DeclImportPart:
		return "import-part"
	case DeclDefineFuncPoint:
		return "define-func-point"
	default:
		return "unknown"
	}
}

// Decl is the sealed declaration hierarchy.
type Decl interface {
	Node
	declKind() DeclKind
}

// FuncTypeRef is a function-point type (anonFuncHeaderDecl).
type FuncTypeRef struct {
	Async  bool     `json:"async,omitempty"`
	Params []Param  `json:"params,omitempty"`
	Result *TypeRef `json:"result,omitempty"`
}

// AliasOp distinguishes union (|) from intersection (&) alias RHS (GRAMMAR §4.3/§9.4).
type AliasOp uint8

const (
	AliasNone AliasOp = iota
	AliasUnion
	AliasIntersection
)

// TypeRef is a resolved-spelling type with optional generic arguments,
// union alternatives (aliasStmt OR) and function-point shape.
type TypeRef struct {
	Name         string        `json:"name"`
	Args         []TypeRef     `json:"args,omitempty"`
	Alternatives []TypeRef     `json:"alternatives,omitempty"`
	AliasOp      AliasOp       `json:"aliasOp,omitempty"`
	Func         *FuncTypeRef  `json:"func,omitempty"`
	Nullable     bool          `json:"nullable,omitempty"`
	Span         contract.Span `json:"span"`
}

func (t TypeRef) NodeSpan() contract.Span { return t.Span }

// File is one parsed source file.
type File struct {
	Path     string                `json:"path"`
	Decls    []Decl                `json:"decls"`
	Comments []string              `json:"comments,omitempty"`
	Source   []contract.Diagnostic `json:"diagnostics,omitempty"`
}

func (f *File) NodeSpan() contract.Span {
	if len(f.Decls) == 0 {
		return contract.Span{}
	}
	return f.Decls[0].NodeSpan()
}

// Declaration nodes.
