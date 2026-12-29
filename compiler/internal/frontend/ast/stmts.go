package ast

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
)

// BlockStmt is `{ statementList }` (GRAMMAR §7).
type BlockStmt struct {
	Stmts []Stmt
	Span_ contract.Span
}

func (s *BlockStmt) Span() contract.Span { return s.Span_ }
func (*BlockStmt) node()                 {}
func (*BlockStmt) stmt()                 {}

// ReturnStmt is `return [expression]` (GRAMMAR §7.1).
type ReturnStmt struct {
	Value Expr // nil for bare return
	Span_ contract.Span
}

func (s *ReturnStmt) Span() contract.Span { return s.Span_ }
func (*ReturnStmt) node()                 {}
func (*ReturnStmt) stmt()                 {}

// BreakStmt is the `break` statement (GRAMMAR §7.2).
type BreakStmt struct{ Span_ contract.Span }

func (s *BreakStmt) Span() contract.Span { return s.Span_ }
func (*BreakStmt) node()                 {}
func (*BreakStmt) stmt()                 {}

// ContinueStmt is the `continue` statement (GRAMMAR §7.2).
type ContinueStmt struct{ Span_ contract.Span }

func (s *ContinueStmt) Span() contract.Span { return s.Span_ }
func (*ContinueStmt) node()                 {}
func (*ContinueStmt) stmt()                 {}

// VarDecl is `var Name [Domain] [= init]` (GRAMMAR §7.5). Type is nil
// for the inference form `var Name = init`; Init may be *AnonFuncExpr.
type VarDecl struct {
	Name     string
	NameSpan contract.Span // name token (Span_ starts at `var`)
	Type     *DomainType
	Init     Expr
	Span_    contract.Span
}

// VarDeclStmt wraps a VarDecl as a statement.
type VarDeclStmt struct {
	Decl  *VarDecl
	Span_ contract.Span
}

func (s *VarDeclStmt) Span() contract.Span { return s.Span_ }
func (*VarDeclStmt) node()                 {}
func (*VarDeclStmt) stmt()                 {}

// AssignOp classifies varModify operators (GRAMMAR §7.6).
// Canonical vocabulary in dialect (Phase 8R Inc8); Binary()
// lives on the dialect type.
type AssignOp = dialect.AssignOp

const (
	AssignOpEq     = dialect.AssignOpEq
	AssignOpAdd    = dialect.AssignOpAdd
	AssignOpSub    = dialect.AssignOpSub
	AssignOpMul    = dialect.AssignOpMul
	AssignOpDiv    = dialect.AssignOpDiv
	AssignOpMod    = dialect.AssignOpMod
	AssignOpBitAnd = dialect.AssignOpBitAnd
	AssignOpBitOr  = dialect.AssignOpBitOr
	AssignOpBitXor = dialect.AssignOpBitXor
	AssignOpShl    = dialect.AssignOpShl
	AssignOpShr    = dialect.AssignOpShr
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

// IfStmt is `if Cond { } [else if ...] [else { }]` (GRAMMAR §7.7).
type IfStmt struct {
	Cond Expr
	Then *BlockStmt
	Else Stmt // *BlockStmt, *IfStmt, or nil
	// ElseSpan is the `else` keyword span (stock else-CodeBlock f1).
	ElseSpan contract.Span
	Span_    contract.Span
}

func (s *IfStmt) Span() contract.Span { return s.Span_ }
func (*IfStmt) node()                 {}
func (*IfStmt) stmt()                 {}

// WhileStmt is `while Cond { }` (GRAMMAR §7.9).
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
	Key     string
	KeySpan contract.Span
	Value   string
	ValSpan contract.Span
	Expr    Expr
	Span_   contract.Span
}

// ForClause is `Var = Start, End [, Step]` (GRAMMAR §7.8 forClause).
// Step is nil when omitted. VarSpan is the iterator name token.
type ForClause struct {
	Var     string
	VarSpan contract.Span
	Start   Expr
	End     Expr
	Step    Expr
	Span_   contract.Span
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

// SwitchClause is one case/default clause (GRAMMAR §7.10). Value is
// nil for the default clause.
type SwitchClause struct {
	Value Expr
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
