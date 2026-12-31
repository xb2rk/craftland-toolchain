package ir

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
)

// AssignOp classifies varModify operators (GRAMMAR §7.6).
// Canonical vocabulary in dialect.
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

// AllStmtPayloads lists one zero instance of every stmt
// payload type in grammar order: the exhaustiveness surface
// emit's stmt dispatch proves against (archguard compares
// case labels to these types). The payload type IS the stmt
// kind; there is no separate Kind field.
func AllStmtPayloads() []StmtPayload {
	return []StmtPayload{
		&BlockPayload{}, &ExprStmtPayload{}, &CallStmtPayload{},
		&VarDeclPayload{}, &AssignPayload{}, &FuncPointAssignPayload{},
		&SelfModifyPayload{}, &ReturnPayload{}, &IfPayload{},
		&WhilePayload{}, &ForPayload{}, &SwitchPayload{},
		&BreakPayload{}, &ContinuePayload{},
	}
}

// Block is a statement list in braces.
type Block struct {
	Stmts []*Stmt
	Span  contract.Span
}

// Stmt is one lowered statement: span + sealed payload
// (payload type discriminates the node kind).
type Stmt struct {
	Span    contract.Span
	Payload StmtPayload
}

// StmtPayload is sealed to this package.
type StmtPayload interface{ isStmtPayload() }

// BlockPayload wraps a nested block used as a statement.
type BlockPayload struct{ Block *Block }

func (*BlockPayload) isStmtPayload() {}

// ExprStmtPayload is a bare expression statement.
type ExprStmtPayload struct{ Expr *Expr }

func (*ExprStmtPayload) isStmtPayload() {}

// CallStmtPayload is a call statement (plain, wait, or start;
// the mode arrives with the Ref slot on the call Expr).
type CallStmtPayload struct{ Call *Expr }

func (*CallStmtPayload) isStmtPayload() {}

// VarDeclPayload declares a local; Slot is lower-assigned in this
// frame. Declared is nil for the inference form (`var x = ...`),
// where the type is in Init.Type.
type VarDeclPayload struct {
	Name     string
	NameSpan contract.Span
	Declared *TypeRef
	Init     *Expr
	Slot     int
}

func (*VarDeclPayload) isStmtPayload() {}

// AssignPayload is `target op= value`.
type AssignPayload struct {
	Op     AssignOp
	Target *Expr
	Value  *Expr
}

func (*AssignPayload) isStmtPayload() {}

// FuncPointAssignPayload is `target = anonFunc`.
type FuncPointAssignPayload struct {
	Target *Expr
	Value  *Expr
}

func (*FuncPointAssignPayload) isStmtPayload() {}

// SelfModifyPayload is `target++` / `target--`.
type SelfModifyPayload struct {
	Target *Expr
	Inc    bool
}

func (*SelfModifyPayload) isStmtPayload() {}

// ReturnPayload returns Value (nil for a bare return).
type ReturnPayload struct{ Value *Expr }

func (*ReturnPayload) isStmtPayload() {}

// IfPayload branches; Else is nil or a StmtBlock/StmtIf statement.
// ElseSpan is the `else` keyword span (stock else-CodeBlock f1);
// CondSpan is the full condition span including parentheses
// (stock CodeBlock f1 keys on the '(' token for arm blocks).
type IfPayload struct {
	Cond     *Expr
	Then     *Block
	Else     *Stmt
	ElseSpan contract.Span
	CondSpan contract.Span
}

func (*IfPayload) isStmtPayload() {}

// WhilePayload loops on Cond.
type WhilePayload struct {
	Cond *Expr
	Body *Block
}

func (*WhilePayload) isStmtPayload() {}

// RangeForIR is `key, value in collection` with lower-assigned
// frame slots for both binders.
type RangeForIR struct {
	Key        string
	KeySpan    contract.Span
	KeySlot    int
	Value      string
	ValSpan    contract.Span
	ValueSlot  int
	Collection *Expr
}

// ForClauseIR is `var = start, end [, step]`; the iterator type
// is int (sema-owned decision, recorded here by lower); Step is
// nil when omitted.
type ForClauseIR struct {
	Var      string
	VarSpan  contract.Span
	IterSlot int
	Start    *Expr
	End      *Expr
	Step     *Expr
}

// ForPayload is a for statement; exactly one of Range/Clause is
// non-nil (grammar-closed by construction in lower).
type ForPayload struct {
	Range  *RangeForIR
	Clause *ForClauseIR
	Body   *Block
}

func (*ForPayload) isStmtPayload() {}

// SwitchClauseIR is one case/default clause. Value is nil exactly
// for the default clause (IsDefault restates it for readers).
type SwitchClauseIR struct {
	Value     *Expr
	IsDefault bool
	Body      *Block
	Span      contract.Span
}

// SwitchPayload is a switch statement (OB56 form). Subject
// is evaluated once into the capture local at SubjectSlot
// (lower-allocated, named "$switch" in emit); clauses compare
// against that slot in source order with no fallthrough.
type SwitchPayload struct {
	Subject     *Expr
	SubjectSlot int
	Clauses     []SwitchClauseIR
}

func (*SwitchPayload) isStmtPayload() {}

// BreakPayload marks a break statement (no data).
type BreakPayload struct{}

func (*BreakPayload) isStmtPayload() {}

// ContinuePayload marks a continue statement (no data).
type ContinuePayload struct{}

func (*ContinuePayload) isStmtPayload() {}
