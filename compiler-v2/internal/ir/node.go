package ir

import "craftland/compiler-v2/internal/diag"

// Kind tags a node's concrete shape.
// The type system prefers sealed node structs over "kind + map[string]any" bags;
// Kind exists for diagnostics, pretty dumps, and exhaustive switches.
type Kind uint8

const (
	KindInvalid Kind = iota
	KindFile
	KindImport
	KindGraphDecl
	KindAliasDecl
	KindComponentDecl
	KindEnumDecl
	KindFuncDecl
	KindFieldDecl
	KindParam
	KindBlock
	KindVarDecl
	KindReturnStmt
	KindAssignStmt
	KindExprStmt
	KindCallExpr
	KindMemberExpr
	KindNameExpr
	KindIntLit
	KindFloatLit
	KindStringLit
	KindBoolLit
	KindNilLit
	KindBinaryExpr
	KindUnaryExpr
	KindCastExpr
	KindIfStmt
	KindWhileStmt
	KindBreakStmt
	KindContinueStmt
	KindTypeName
)

func (k Kind) String() string {
	switch k {
	case KindInvalid:
		return "Invalid"
	case KindFile:
		return "File"
	case KindImport:
		return "Import"
	case KindGraphDecl:
		return "GraphDecl"
	case KindAliasDecl:
		return "AliasDecl"
	case KindComponentDecl:
		return "ComponentDecl"
	case KindEnumDecl:
		return "EnumDecl"
	case KindFuncDecl:
		return "FuncDecl"
	case KindFieldDecl:
		return "FieldDecl"
	case KindParam:
		return "Param"
	case KindBlock:
		return "Block"
	case KindVarDecl:
		return "VarDecl"
	case KindReturnStmt:
		return "ReturnStmt"
	case KindAssignStmt:
		return "AssignStmt"
	case KindExprStmt:
		return "ExprStmt"
	case KindCallExpr:
		return "CallExpr"
	case KindMemberExpr:
		return "MemberExpr"
	case KindNameExpr:
		return "NameExpr"
	case KindIntLit:
		return "IntLit"
	case KindFloatLit:
		return "FloatLit"
	case KindStringLit:
		return "StringLit"
	case KindBoolLit:
		return "BoolLit"
	case KindNilLit:
		return "NilLit"
	case KindBinaryExpr:
		return "BinaryExpr"
	case KindUnaryExpr:
		return "UnaryExpr"
	case KindCastExpr:
		return "CastExpr"
	case KindIfStmt:
		return "IfStmt"
	case KindWhileStmt:
		return "WhileStmt"
	case KindBreakStmt:
		return "BreakStmt"
	case KindContinueStmt:
		return "ContinueStmt"
	case KindTypeName:
		return "TypeName"
	default:
		return "Kind(?)"
	}
}

// Node is a sealed IR/AST node.
//
// The unexported marker method means only types in this package can implement
// Node. That gives us a closed set we can switch over safely, without falling
// back to stringly-typed maps.
type Node interface {
	NodeKind() Kind
	NodeSpan() diag.Pos

	// seal is unexported so only this package can satisfy Node.
	seal()
}

// base is embedded by every node to satisfy the common Node methods.
// It keeps span/kind boilerplate out of each concrete node.
type base struct {
	Kind Kind
	Span diag.Pos
}

func (b base) NodeKind() Kind    { return b.Kind }
func (b base) NodeSpan() diag.Pos { return b.Span }
func (b base) seal()              {}

// File is the root node for one parsed source file.
type File struct {
	base
	SourceName string // original source filename (e.g. "Arith.fcg")
	Imports    []*ImportDecl
	Decls      []Decl // top-level declarations (e.g. GraphDecl)
}

// ImportDecl represents: import "path" as Alias
type ImportDecl struct {
	base
	Path  string // raw string content (without quotes)
	Alias string
}

// Decl is a sealed top-level/member declaration node.
type Decl interface {
	Node
	declNode()
}

// GraphDecl represents: [static] graph Name { ... }
type GraphDecl struct {
	base
	Static  bool
	Name    string
	Members []Decl // FieldDecl / FuncDecl
	Symbol  SymbolID
}

func (*GraphDecl) declNode() {}

// AliasDecl represents: alias Name = Type
type AliasDecl struct {
	base
	Name   string
	Symbol SymbolID
	Target *TypeName
}

func (*AliasDecl) declNode() {}

// ComponentDecl represents: component Name { fields... }
type ComponentDecl struct {
	base
	Name   string
	Symbol SymbolID
	Fields []*FieldDecl
}

func (*ComponentDecl) declNode() {}

type EnumDecl struct {
	base
	Name    string
	Members []EnumMember
	Symbol  SymbolID
}
func (*EnumDecl) declNode() {}

type EnumMember struct {
	Name string
	Span diag.Pos
}

// FieldDecl represents: Name Type [= Init]
// Used for graph fields in the M1 subset.
type FieldDecl struct {
	base
	Name   string
	Type   *TypeName
	Init   Expr // may be nil
	Symbol SymbolID
	TypeID TypeID
}

func (*FieldDecl) declNode() {}

// FuncDecl represents: func Name(params) [ReturnType] { Body }
type FuncDecl struct {
	base
	Name   string
	Params []*Param
	Return *TypeName // nil means no explicit return type (void)
	Body   *Block
	Symbol SymbolID
}

func (*FuncDecl) declNode() {}

// Param represents a function parameter: Name Type
type Param struct {
	base
	Name   string
	Type   *TypeName
	Symbol SymbolID
	TypeID TypeID
}

// Stmt is a sealed statement node.
type Stmt interface {
	Node
	stmtNode()
}

// Block is a brace-delimited statement list.
type Block struct {
	base
	Stmts []Stmt
}

func (*Block) stmtNode() {}

// VarDecl represents: var Name Type [= Init]
type VarDecl struct {
	base
	Name   string
	Type   *TypeName
	Init   Expr // may be nil
	Symbol SymbolID
	TypeID TypeID
}

func (*VarDecl) stmtNode() {}

// ReturnStmt represents: return [Value]
type ReturnStmt struct {
	base
	Value Expr // may be nil
}

func (*ReturnStmt) stmtNode() {}

// AssignStmt represents: Target = Value
type AssignStmt struct {
	base
	Target Expr
	Value  Expr
}

func (*AssignStmt) stmtNode() {}

// ExprStmt wraps an expression used as a statement.
type ExprStmt struct {
	base
	Expr Expr
}

func (*ExprStmt) stmtNode() {}

// Expr is a sealed expression node.
type Expr interface {
	Node
	exprNode()
}

// NameExpr is a reference to a name (identifier).
type NameExpr struct {
	base
	Name   string
	Symbol SymbolID // resolved by sema; zero means unresolved
	TypeID TypeID
}

func (*NameExpr) exprNode() {}

// IntLit is an integer literal.
type IntLit struct {
	base
	Value  string // keep original lexeme for deterministic round-trip/dump
	TypeID TypeID
}

func (*IntLit) exprNode() {}

type FloatLit struct {
	base
	Value string
	TypeID TypeID
}
func (*FloatLit) exprNode() {}

// StringLit is a string literal.
type StringLit struct {
	base
	Value  string // unquoted content
	TypeID TypeID
}

func (*StringLit) exprNode() {}

// BoolLit is a boolean literal.
type BoolLit struct {
	base
	Value  bool
	TypeID TypeID
}

func (*BoolLit) exprNode() {}

// NilLit is nil.
type NilLit struct { base; TypeID TypeID }
func (*NilLit) exprNode() {}

// UnaryExpr represents: Op X
type UnaryExpr struct {
	base
	Op     string
	X      Expr
	TypeID TypeID
}
func (*UnaryExpr) exprNode() {}

// CastExpr represents: X as Type
type CastExpr struct {
	base
	X      Expr
	Target *TypeName
	TypeID TypeID
}
func (*CastExpr) exprNode() {}

// IfStmt represents: if (cond) { ... } else { ... }
type IfStmt struct {
	base
	Cond     Expr
	Then     *Block
	Else     *Block
	ElseSpan diag.Pos
}
func (*IfStmt) stmtNode() {}

// WhileStmt represents: while (cond) { ... }
type WhileStmt struct {
	base
	Cond Expr
	Body *Block
}
func (*WhileStmt) stmtNode() {}

type BreakStmt struct { base }
func (*BreakStmt) stmtNode() {}

type ContinueStmt struct { base }
func (*ContinueStmt) stmtNode() {}

// BinaryExpr represents: Left Op Right
type BinaryExpr struct {
	base
	Op     string
	Left   Expr
	Right  Expr
	TypeID TypeID
}

func (*BinaryExpr) exprNode() {}

// MemberExpr represents: Object.Name
type EnumLiteralValue struct {
	String    string
	IsString  bool
	LocalType uint64
}

type MemberExpr struct {
	base
	Object    Expr
	Name      string
	Symbol    SymbolID // resolved member symbol when known
	TypeID    TypeID
	EnumValue *EnumLiteralValue // v1-proven dialect element-enum literal
}

func (*MemberExpr) exprNode() {}

// CallExpr represents: Callee(Args...)
type CallExpr struct {
	base
	Callee Expr
	Args   []Expr
	TypeID TypeID
}

func (*CallExpr) exprNode() {}

// TypeName is a named type reference.
type TypeName struct {
	base
	Name   string
	TypeID TypeID // resolved by sema
}
