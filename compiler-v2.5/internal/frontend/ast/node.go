package ast

import "craftland/compiler-v2.5/internal/contract"

type Node interface {
	Span() contract.Span
	node()
}

type Decl interface {
	Node
	decl()
}

type Stmt interface {
	Node
	stmt()
}

type Expr interface {
	Node
	expr()
}

type File struct {
	Path   string
	FileID contract.FileID
	Decls  []Decl
	Span_  contract.Span
}

func (f *File) Span() contract.Span { return f.Span_ }
func (*File) node()                 {}

type GraphDecl struct {
	Name  string
	Body  []Decl
	Span_ contract.Span
}

func (d *GraphDecl) Span() contract.Span { return d.Span_ }
func (*GraphDecl) node()                 {}
func (*GraphDecl) decl()                 {}

type Param struct {
	Name  string
	Type  TypeRef
	Span_ contract.Span
}

type FuncDecl struct {
	Name   string
	Params []Param
	Result *TypeRef
	Body   *BlockStmt
	Span_  contract.Span
}

func (d *FuncDecl) Span() contract.Span { return d.Span_ }
func (*FuncDecl) node()                 {}
func (*FuncDecl) decl()                 {}

type VarDecl struct {
	Name  string
	Type  TypeRef
	Init  Expr
	Span_ contract.Span
}

func (d *VarDecl) Span() contract.Span { return d.Span_ }
func (*VarDecl) node()                 {}
func (*VarDecl) decl()                 {}

type TypeRef struct {
	Name  string
	Span_ contract.Span
}

func (t TypeRef) Span() contract.Span { return t.Span_ }

type BlockStmt struct {
	Stmts []Stmt
	Span_ contract.Span
}

func (s *BlockStmt) Span() contract.Span { return s.Span_ }
func (*BlockStmt) node()                 {}
func (*BlockStmt) stmt()                 {}

type ReturnStmt struct {
	Value Expr
	Span_ contract.Span
}

func (s *ReturnStmt) Span() contract.Span { return s.Span_ }
func (*ReturnStmt) node()                 {}
func (*ReturnStmt) stmt()                 {}

type ExprStmt struct {
	Expr  Expr
	Span_ contract.Span
}

func (s *ExprStmt) Span() contract.Span { return s.Span_ }
func (*ExprStmt) node()                 {}
func (*ExprStmt) stmt()                 {}

type VarDeclStmt struct {
	Decl  *VarDecl
	Span_ contract.Span
}

func (s *VarDeclStmt) Span() contract.Span { return s.Span_ }
func (*VarDeclStmt) node()                 {}
func (*VarDeclStmt) stmt()                 {}

type AssignStmt struct {
	Target Expr
	Value  Expr
	Span_  contract.Span
}

func (s *AssignStmt) Span() contract.Span { return s.Span_ }
func (*AssignStmt) node()                 {}
func (*AssignStmt) stmt()                 {}

type IfStmt struct {
	Cond  Expr
	Then  *BlockStmt
	Else  Stmt // *BlockStmt or *IfStmt or nil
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

type BreakStmt struct{ Span_ contract.Span }

func (s *BreakStmt) Span() contract.Span { return s.Span_ }
func (*BreakStmt) node()                 {}
func (*BreakStmt) stmt()                 {}

type ContinueStmt struct{ Span_ contract.Span }

func (s *ContinueStmt) Span() contract.Span { return s.Span_ }
func (*ContinueStmt) node()                 {}
func (*ContinueStmt) stmt()                 {}

type IdentExpr struct {
	Name  string
	Span_ contract.Span
}

func (e *IdentExpr) Span() contract.Span { return e.Span_ }
func (*IdentExpr) node()                 {}
func (*IdentExpr) expr()                 {}

type LiteralKind uint8

const (
	LitInt LiteralKind = iota + 1
	LitFloat
	LitString
	LitBool
	LitNil
)

type LiteralExpr struct {
	Kind  LiteralKind
	Text  string
	Span_ contract.Span
}

func (e *LiteralExpr) Span() contract.Span { return e.Span_ }
func (*LiteralExpr) node()                 {}
func (*LiteralExpr) expr()                 {}

type CallExpr struct {
	Callee Expr
	Args   []Expr
	Span_  contract.Span
}

func (e *CallExpr) Span() contract.Span { return e.Span_ }
func (*CallExpr) node()                 {}
func (*CallExpr) expr()                 {}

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

type UnaryOp uint8

const (
	OpNeg UnaryOp = iota + 1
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
