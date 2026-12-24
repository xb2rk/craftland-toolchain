// Package ast defines the typed syntax tree the compiler2 frontend
// produces and every later stage consumes.
//
// Design choices (and why they differ from the v1 CST):
//   - Nodes are typed Go structs, not a generic tree with rule kinds.
//     A binder bug that confuses a statement kind for an expression
//     kind is a compile error here, not a runtime surprise.
//   - Types are syntax trees (TypeExpr), not text. Text is only a
//     derived canonical rendering (String) for diagnostics/hashing
//     at the edges; resolution works on structure.
//   - No parent pointers, no token leakage: tokens exist only in
//     the lexer/parser. Once built, a File is pure data that later
//     stages (and a future Rust port) can consume without the lexer.
//   - Spans are the only diagnostic plumbing: every node records
//     where it came from, so errors never need textual re-parsing.
package ast

import (
	"strings"

	"craftland/compiler2/internal/contract"
)

// Span is contract.Span re-exported for node brevity.
type Span = contract.Span

// DeclKind classifies a top-level (or graph-member) declaration.
type DeclKind int

const (
	DeclDefine DeclKind = iota
	DeclAlias
	DeclEnum
	DeclComponent
	DeclTuple
	DeclEvent
	DeclFunc
	DeclGraph
)

func (k DeclKind) String() string {
	switch k {
	case DeclDefine:
		return "define"
	case DeclAlias:
		return "alias"
	case DeclEnum:
		return "enum"
	case DeclComponent:
		return "component"
	case DeclTuple:
		return "tuple"
	case DeclEvent:
		return "event"
	case DeclFunc:
		return "func"
	case DeclGraph:
		return "graph"
	}
	return "unknown"
}

// MemberKind classifies members inside component/tuple/enum/graph.
type MemberKind int

const (
	MemberField MemberKind = iota
	MemberFunc
	MemberEvent
	MemberEnumValue
)

func (k MemberKind) String() string {
	switch k {
	case MemberField:
		return "field"
	case MemberFunc:
		return "func"
	case MemberEvent:
		return "event"
	case MemberEnumValue:
		return "enum-value"
	}
	return "unknown"
}

// Decorator is a bracketed annotation such as [platform_server],
// [element float] or [combine A, B]. Types holds the type arguments
// (empty for bare decorators like [readonly]).
type Decorator struct {
	Name  string
	Types []*TypeExpr
	Span  Span
}

// Import is one import declaration. Two stock forms exist:
//
//	import "path" as Alias
//	import Member as Alias from "path"   (selective member import)
//
// Member is "" for the first form.
type Import struct {
	Target string // raw path string content
	Member string
	Alias  string
	Span   Span
}

// File is one parsed source file (.fcc header or .fcg graph file).
type File struct {
	Path    string // slash-normalized relative path
	Imports []Import
	Decls   []*Decl
}

// Decl is one top-level declaration.
type Decl struct {
	Kind       DeclKind
	Name       string
	Span       Span
	Decorators []Decorator

	// Modifiers as written before the kind keyword.
	Static   bool // static graph
	Abstract bool // abstract component
	Partial  bool // partial component
	Async    bool // async func (top-level func declarations)
	// Declare marks `declare [static] graph` declarations: EditorGen
	// emits these for externally registered graphs (Res and package
	// graphs). They are declarations to bind against, never graphs
	// this compile emits.
	Declare bool

	// Target is the defined/aliased type for define and alias.
	Target *TypeExpr

	// Members for enum/component/tuple/graph bodies.
	Members []*Member

	// Params/Result/Body for func and event declarations.
	Params []Param
	Result *TypeExpr
	Body   []Stmt
}

// Platform returns "server"/"client" from [platform_server] /
// [platform_client] decorators, or "" when unannotated.
func (d *Decl) Platform() string {
	for _, dec := range d.Decorators {
		switch dec.Name {
		case "platform_server":
			return "server"
		case "platform_client":
			return "client"
		}
	}
	return ""
}

// HasDecorator reports whether a bare decorator is present.
func (d *Decl) HasDecorator(name string) bool {
	for _, dec := range d.Decorators {
		if dec.Name == name {
			return true
		}
	}
	return false
}

// Member is one declaration inside a component/tuple/enum/graph.
type Member struct {
	Kind       MemberKind
	Name       string
	Span       Span
	Decorators []Decorator

	// Type is the field type (nil when inferred from Init).
	Type *TypeExpr
	// Init is the field/enum-member initializer.
	Init *Expr

	// Func/event shape.
	Async  bool
	Params []Param
	Result *TypeExpr
	Body   []Stmt
}

// Platform returns the member's platform annotation, if any.
func (m *Member) Platform() string {
	for _, dec := range m.Decorators {
		switch dec.Name {
		case "platform_server":
			return "server"
		case "platform_client":
			return "client"
		}
	}
	return ""
}

// Param is one function parameter. Type may be nil only for
// malformed input (diagnosed by the parser); Out marks `out var`.
type Param struct {
	Name    string // may be "" for type-only func-type params
	Type    *TypeExpr
	Out     bool
	Default *Expr
	// Span is the position token stock embeds for this parameter:
	// the name token, except for out parameters where it is the
	// `out` keyword token. NameSpan always holds the name token.
	Span     Span
	NameSpan Span
}

// TypeKind classifies a type expression.
type TypeKind int

const (
	TypeNamed TypeKind = iota
	TypeGeneric
	TypeFunc
	TypeUnion
	TypeIntersect
)

// TypeExpr is a parsed type syntax tree.
type TypeExpr struct {
	Kind   TypeKind
	Name   string // qualified dotted name for Named/Generic head
	Args   []*TypeExpr
	Params []Param
	Result *TypeExpr
	Parts  []*TypeExpr
	Span   Span
	// Async marks async func types (`async func(...)`), which carry
	// distinct call semantics in bind (start/wait eligibility).
	Async bool
}

// HeadName returns the type's head name (named/generic head, or ""
// for func/union/intersection).
func (t *TypeExpr) HeadName() string {
	if t == nil {
		return ""
	}
	if t.Kind == TypeNamed || t.Kind == TypeGeneric {
		return t.Name
	}
	return ""
}

// String renders the canonical textual form: generics comma-joined
// without spaces, unions with " | ", intersections with " & ".
// It is a derived rendering for diagnostics and hashing at edges —
// never used for resolution.
func (t *TypeExpr) String() string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case TypeNamed:
		return t.Name
	case TypeGeneric:
		parts := make([]string, len(t.Args))
		for i, a := range t.Args {
			parts[i] = a.String()
		}
		return t.Name + "<" + strings.Join(parts, ",") + ">"
	case TypeFunc:
		params := make([]string, len(t.Params))
		for i, p := range t.Params {
			var sb strings.Builder
			if p.Out {
				sb.WriteString("out var ")
			}
			if p.Name != "" {
				sb.WriteString(p.Name)
				sb.WriteByte(' ')
			}
			sb.WriteString(p.Type.String())
			params[i] = sb.String()
		}
		s := "func(" + strings.Join(params, ",") + ")"
		if t.Async {
			s = "async " + s
		}
		if t.Result != nil {
			s += " " + t.Result.String()
		}
		return s
	case TypeUnion:
		parts := make([]string, len(t.Parts))
		for i, p := range t.Parts {
			parts[i] = p.String()
		}
		return strings.Join(parts, " | ")
	case TypeIntersect:
		parts := make([]string, len(t.Parts))
		for i, p := range t.Parts {
			s := p.String()
			if p.Kind == TypeUnion {
				// Parenthesize so the rendering stays unambiguous:
				// `(int|float)&object` must not flatten into
				// `int|float&object` (different AST, same text).
				s = "(" + s + ")"
			}
			parts[i] = s
		}
		return strings.Join(parts, " & ")
	}
	return ""
}

// StmtKind classifies statements.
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

// Stmt is one statement. Exactly the fields for its Kind are set;
// the struct is a discriminated union by Kind (Go has no sum types
// that stay this ergonomic at call sites).
type Stmt struct {
	Kind StmtKind
	Span Span

	// Local: Name, Type (may be nil = inferred), Init.
	// Assign: Target, Op ("=", "+=", ...), Value is in Expr.
	// ExprStmt/Wait/Start: Expr.
	// Return: Expr (nil = bare return).
	Name   string
	Type   *TypeExpr
	Target *Expr
	Op     string
	Expr   *Expr
	Init   *Expr

	// If/While: Expr is the condition, Body is the then/loop body,
	// ElseBody is nil when absent.
	Body     []Stmt
	ElseBody []Stmt

	// For range form: Start, End, Step (Step may be nil).
	// For each form: IndexName ("" for single-var), ItemName, Coll.
	// IndexSpan/ItemSpan are the loop-variable name tokens (wire
	// position strings); ElseSpan is the `else` token.
	IndexName string
	ItemName  string
	IndexSpan Span
	ItemSpan  Span
	ElseSpan  Span
	Coll      *Expr
	Start     *Expr
	End       *Expr
	Step      *Expr
}

// ExprKind classifies expressions.
type ExprKind int

const (
	ExprLit ExprKind = iota
	ExprIdent
	ExprMember
	ExprGeneric
	ExprCall
	ExprIndex
	ExprComposite
	ExprUnary
	ExprBinary
	ExprTypeOf
	ExprFuncLit
	ExprOutVar
)

// LitKind classifies literal leaves.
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

// BraceEntry is one entry of a composite/brace literal. Exactly one
// of these shapes holds:
//   - positional: Key == nil, Value set
//   - map entry:  Key and Value set (colon in source)
//   - named entry: Key is an Ident, Value set (equals in source),
//     Named=true — the key is a field name, never a value expression.
type BraceEntry struct {
	Key   *Expr
	Value *Expr
	Named bool
}

// Expr is one expression node.
type Expr struct {
	Kind ExprKind
	Span Span

	// Literal.
	Lit  LitKind
	Text string // raw token text (strings keep their quotes)

	// Ident: Name is the dotted qualified name as written.
	// Member: Target + Name (single segment).
	// Generic: Target (usually Ident) + Args (type arguments).
	// Composite: Type (may be nil for bare brace literals) + Elems.
	// Call: Func + Args.
	// Index: Target + Index.
	// Unary: Op (+ RawText for -/! etc.), Operand, Postfix.
	// Binary: Op, Left, Right; cast uses Op "as" with Type set.
	// TypeOf: Type.
	// FuncLit: Params, Result, Body.
	// OutVar: Name.
	Name    string
	Target  *Expr
	Args    []*Expr
	Index   *Expr
	Elems   []BraceEntry
	Type    *TypeExpr
	Op      string
	Left    *Expr
	Right   *Expr
	Operand *Expr
	Postfix bool
	Func    *Expr
	GenArgs []*TypeExpr
	Params  []Param
	Result  *TypeExpr
	Body    []Stmt

	// Token spans stock uses for wire position strings:
	// OpSpan is the operator/bracket/dot token; NameSpan is a
	// member name token; TailSpan is the last dotted segment's
	// token (for collapsed qualified idents); DotSpan is the last
	// dot token of a collapsed qualified ident.
	OpSpan   Span
	NameSpan Span
	TailSpan Span
	DotSpan  Span
}
