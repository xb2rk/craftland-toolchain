// Package ast defines the typed FC syntax tree (GRAMMAR §13 rules).
// Nodes are pure values: no IO, no stringly dispatch. Type identity is
// structural (DomainType/TypeRef), never a reparsed spelling.
package ast

import "craftland/compiler-v2.5/internal/contract"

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
type Decorator struct {
	Kind  DecoratorKind
	Name  string // custom identifier (DecoratorCustom)
	Type  *DomainType
	Types []DomainType // accept/combine lists
	Span_ contract.Span
}

func (d Decorator) Span() contract.Span { return d.Span_ }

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

// TypeRef is one type_ production (GRAMMAR §9).
type TypeRef struct {
	Kind  TypeKind
	Name  string // Named/Reserved spelling; generic base when TypeGeneric
	Args  []DomainType
	Func  *FuncTypeRef
	Span_ contract.Span
}

func (t TypeRef) Span() contract.Span { return t.Span_ }

// FuncTypeRef is a function-point type (GRAMMAR §9.3).
type FuncTypeRef struct {
	Async bool
	Sig   Signature
}

// Signature is `parametersWithOut [result]` (GRAMMAR §6.1/§6.4).
type Signature struct {
	Params []ParamWithOut
	Result *DomainType
}

// ParamWithOut is one parameterWithOutDecl (GRAMMAR §6.3). Default is a
// basicLit expression, nil when no default was declared.
type ParamWithOut struct {
	Out     bool
	Name    string
	Type    DomainType
	Default Expr
	Span_   contract.Span
}

func (p ParamWithOut) Span() contract.Span { return p.Span_ }

// Param is one event parameterDecl (GRAMMAR §6.2): name + type only.
type Param struct {
	Name  string
	Type  DomainType
	Span_ contract.Span
}

func (p Param) Span() contract.Span { return p.Span_ }

// AliasExpr is an alias right-hand side (GRAMMAR §9.4, V1 aliasStmt):
// domain types combined with `|` and `&`, parentheses allowed.
type AliasExpr interface {
	Node
	aliasExpr()
}

type AliasTypeExpr struct {
	Type  DomainType
	Span_ contract.Span
}

func (e *AliasTypeExpr) Span() contract.Span { return e.Span_ }
func (*AliasTypeExpr) node()                 {}
func (*AliasTypeExpr) aliasExpr()            {}

type AliasParenExpr struct {
	Inner AliasExpr
	Span_ contract.Span
}

func (e *AliasParenExpr) Span() contract.Span { return e.Span_ }
func (*AliasParenExpr) node()                 {}
func (*AliasParenExpr) aliasExpr()            {}

type AliasOp uint8

const (
	AliasOr AliasOp = iota + 1
	AliasAnd
)

type AliasBinaryExpr struct {
	Op    AliasOp
	Left  AliasExpr
	Right AliasExpr
	Span_ contract.Span
}

func (e *AliasBinaryExpr) Span() contract.Span { return e.Span_ }
func (*AliasBinaryExpr) node()                 {}
func (*AliasBinaryExpr) aliasExpr()            {}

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
// Type is nil for the `name = value` form.
type FieldDecl struct {
	Name       string
	Type       *DomainType
	Init       Expr
	Decorators []Decorator
	Span_      contract.Span
}

func (d *FieldDecl) Span() contract.Span { return d.Span_ }
func (*FieldDecl) node()                 {}
func (*FieldDecl) decl()                 {}

// FuncDecl is a func definition with a body (GRAMMAR §4.7).
type FuncDecl struct {
	Async      bool
	Name       string
	Sig        Signature
	Body       *BlockStmt
	Decorators []Decorator
	Span_      contract.Span
}

func (d *FuncDecl) Span() contract.Span { return d.Span_ }
func (*FuncDecl) node()                 {}
func (*FuncDecl) decl()                 {}

// EventListenerDecl is `event [seg.]Name(params) { ... }` in a graph body
// (GRAMMAR §4.8). Segments preserves the full dotted chain.
type EventListenerDecl struct {
	Segments []string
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
	Name  string
	Type  DomainType
	Span_ contract.Span
}

func (d *DeclarePropDecl) Span() contract.Span { return d.Span_ }
func (*DeclarePropDecl) node()                 {}
func (*DeclarePropDecl) declareMember()        {}

// DeclareFuncDecl is `[async] func Name signature` inside declare graph.
type DeclareFuncDecl struct {
	Async bool
	Name  string
	Sig   Signature
	Span_ contract.Span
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

// --- statements ---

type BlockStmt struct {
	Stmts []Stmt
	Span_ contract.Span
}

func (s *BlockStmt) Span() contract.Span { return s.Span_ }
func (*BlockStmt) node()                 {}
func (*BlockStmt) stmt()                 {}

type ReturnStmt struct {
	Value Expr // nil for bare return
	Span_ contract.Span
}

func (s *ReturnStmt) Span() contract.Span { return s.Span_ }
func (*ReturnStmt) node()                 {}
func (*ReturnStmt) stmt()                 {}

type BreakStmt struct{ Span_ contract.Span }

func (s *BreakStmt) Span() contract.Span { return s.Span_ }
func (*BreakStmt) node()                 {}
func (*BreakStmt) stmt()                 {}

type ContinueStmt struct{ Span_ contract.Span }

func (s *ContinueStmt) Span() contract.Span { return s.Span_ }
func (*ContinueStmt) node()                 {}
func (*ContinueStmt) stmt()                 {}

// VarDecl is `var Name [Domain] [= init]` (GRAMMAR §7.5). Type is nil
// for the inference form `var Name = init`.
type VarDecl struct {
	Name  string
	Type  *DomainType
	Init  Expr // nil, general expression, or *AnonFuncExpr
	Span_ contract.Span
}

type VarDeclStmt struct {
	Decl  *VarDecl
	Span_ contract.Span
}

func (s *VarDeclStmt) Span() contract.Span { return s.Span_ }
func (*VarDeclStmt) node()                 {}
func (*VarDeclStmt) stmt()                 {}

// AssignOp classifies varModify operators (GRAMMAR §7.6).
type AssignOp uint8

const (
	AssignOpEq AssignOp = iota + 1
	AssignOpAdd
	AssignOpSub
	AssignOpMul
	AssignOpDiv
	AssignOpMod
	AssignOpBitAnd
	AssignOpBitOr
	AssignOpBitXor
	AssignOpShl
	AssignOpShr
)

// AssignStmt is `expr op= expr` (GRAMMAR §7.6 varModify).
type AssignStmt struct {
	Op     AssignOp
	Target Expr
	Value  Expr
	Span_  contract.Span
}

func (s *AssignStmt) Span() contract.Span { return s.Span_ }
func (*AssignStmt) node()                 {}
func (*AssignStmt) stmt()                 {}

// FuncPointAssignStmt is `expr = anonFuncDecl` (GRAMMAR §7.6).
type FuncPointAssignStmt struct {
	Target Expr
	Value  *AnonFuncExpr
	Span_  contract.Span
}

func (s *FuncPointAssignStmt) Span() contract.Span { return s.Span_ }
func (*FuncPointAssignStmt) node()                 {}
func (*FuncPointAssignStmt) stmt()                 {}

// SelfModifyStmt is `expr++` / `expr--` (GRAMMAR §7.6 varSelfModify).
type SelfModifyStmt struct {
	Target Expr
	Inc    bool
	Span_  contract.Span
}

func (s *SelfModifyStmt) Span() contract.Span { return s.Span_ }
func (*SelfModifyStmt) node()                 {}
func (*SelfModifyStmt) stmt()                 {}

// CallKind classifies a funcCallStatement prefix (GRAMMAR §7.4).
type CallKind uint8

const (
	CallPlain CallKind = iota + 1
	CallStart
	CallWait
)

// CallStmt is a call used as a statement, optionally start/wait-prefixed.
type CallStmt struct {
	Kind   CallKind
	Callee Expr
	Args   []Expr
	Span_  contract.Span
}

func (s *CallStmt) Span() contract.Span { return s.Span_ }
func (*CallStmt) node()                 {}
func (*CallStmt) stmt()                 {}

// ExprStmt is a bare expression statement that is not call/assign/self form.
// The parser flags it with a diagnostic (V1 exprStatement error path) but
// keeps the node for recovery.
type ExprStmt struct {
	Expr  Expr
	Span_ contract.Span
}

func (s *ExprStmt) Span() contract.Span { return s.Span_ }
func (*ExprStmt) node()                 {}
func (*ExprStmt) stmt()                 {}

type IfStmt struct {
	Cond  Expr
	Then  *BlockStmt
	Else  Stmt // *BlockStmt, *IfStmt, or nil
	Span_ contract.Span
}

func (s *IfStmt) Span() contract.Span { return s.Span_ }
func (*IfStmt) node()                 {}
func (*IfStmt) stmt()                 {}

type WhileStmt struct {
	Cond  Expr
	Body  *BlockStmt
	Span_ contract.Span
}

func (s *WhileStmt) Span() contract.Span { return s.Span_ }
func (*WhileStmt) node()                 {}
func (*WhileStmt) stmt()                 {}

// RangeClause is `Key, Value in Expr` (GRAMMAR §7.8).
type RangeClause struct {
	Key   string
	Value string
	Expr  Expr
	Span_ contract.Span
}

// ForClause is `Var = Start, End [, Step]` (GRAMMAR §7.8 forClause).
type ForClause struct {
	Var   string
	Start Expr
	End   Expr
	Step  Expr // nil when omitted
	Span_ contract.Span
}

// ForStmt is one for statement; exactly one of Range/Clause is set.
type ForStmt struct {
	Paren  bool
	Range  *RangeClause
	Clause *ForClause
	Body   *BlockStmt
	Span_  contract.Span
}

func (s *ForStmt) Span() contract.Span { return s.Span_ }
func (*ForStmt) node()                 {}
func (*ForStmt) stmt()                 {}

// SwitchClause is one case/default clause (GRAMMAR §7.10).
type SwitchClause struct {
	Value Expr // nil means default
	Body  []Stmt
	Span_ contract.Span
}

func (c SwitchClause) IsDefault() bool { return c.Value == nil }

// SwitchStmt is `switch subject { clauses }` (GRAMMAR §7.10).
type SwitchStmt struct {
	Subject Expr
	Clauses []SwitchClause
	Span_   contract.Span
}

func (s *SwitchStmt) Span() contract.Span { return s.Span_ }
func (*SwitchStmt) node()                 {}
func (*SwitchStmt) stmt()                 {}

// --- expressions ---

type IdentExpr struct {
	Name  string
	Span_ contract.Span
}

func (e *IdentExpr) Span() contract.Span { return e.Span_ }
func (*IdentExpr) node()                 {}
func (*IdentExpr) expr()                 {}

// LiteralKind classifies atomic literals (GRAMMAR §10.2 basicLit atoms).
type LiteralKind uint8

const (
	LitInt LiteralKind = iota + 1
	LitFloat
	LitImag
	LitString
	LitRune
	LitBool
	LitNil
	LitColor
)

// LiteralExpr is an atomic literal. Text is the token spelling; Neg
// records a folded leading minus from basicLit (enum/default forms).
type LiteralExpr struct {
	Kind  LiteralKind
	Text  string
	Neg   bool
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
type ListLitExpr struct {
	Type  *DomainType // nil for bare brace form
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

type CallExpr struct {
	Callee Expr
	Args   []Expr // each is Expr or *OutVarArgExpr
	Span_  contract.Span
}

func (e *CallExpr) Span() contract.Span { return e.Span_ }
func (*CallExpr) node()                 {}
func (*CallExpr) expr()                 {}

// OutVarArgExpr is `out var name` (GRAMMAR §6.5).
type OutVarArgExpr struct {
	Name  string
	Span_ contract.Span
}

func (e *OutVarArgExpr) Span() contract.Span { return e.Span_ }
func (*OutVarArgExpr) node()                 {}
func (*OutVarArgExpr) expr()                 {}

type MemberExpr struct {
	Object Expr
	Name   string
	Span_  contract.Span
}

func (e *MemberExpr) Span() contract.Span { return e.Span_ }
func (*MemberExpr) node()                 {}
func (*MemberExpr) expr()                 {}

type IndexExpr struct {
	Object Expr
	Index  Expr
	Span_  contract.Span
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

type UnaryOp uint8

const (
	OpPos UnaryOp = iota + 1
	OpNeg
	OpNot
	OpBitNot
)

type UnaryExpr struct {
	Op    UnaryOp
	Value Expr
	Span_ contract.Span
}

func (e *UnaryExpr) Span() contract.Span { return e.Span_ }
func (*UnaryExpr) node()                 {}
func (*UnaryExpr) expr()                 {}

type BinaryOp uint8

const (
	OpAdd BinaryOp = iota + 1
	OpSub
	OpMul
	OpDiv
	OpMod
	OpEq
	OpNeq
	OpLt
	OpLte
	OpGt
	OpGte
	OpAnd
	OpOr
	OpBitAnd
	OpBitOr
	OpBitXor
	OpShl
	OpShr
)

type BinaryExpr struct {
	Op    BinaryOp
	Left  Expr
	Right Expr
	Span_ contract.Span
}

func (e *BinaryExpr) Span() contract.Span { return e.Span_ }
func (*BinaryExpr) node()                 {}
func (*BinaryExpr) expr()                 {}

// CastExpr is `expr as Domain` (GRAMMAR §8.6; tightest postfix binding).
type CastExpr struct {
	Value Expr
	Type  DomainType
	Span_ contract.Span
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
