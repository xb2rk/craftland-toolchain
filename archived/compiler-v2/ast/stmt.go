package ast

import "craftland/compiler-v2/contract"

type Block struct {
	Stmts []Stmt        `json:"stmts"`
	Span  contract.Span `json:"span"`
}

func (b *Block) NodeSpan() contract.Span { return b.Span }

// Stmt is the sealed statement hierarchy.
type Stmt interface {
	Node
	stmtKind() StmtKind
}

type StmtKind uint8

const (
	StmtVar StmtKind = iota + 1
	StmtAssign
	StmtExpr
	StmtIf
	StmtWhile
	StmtFor
	StmtReturn
	StmtCallMode
	StmtBreak
	StmtContinue
)

type (
	VarStmt struct {
		Name     string        `json:"name"`
		Type     *TypeRef      `json:"type,omitempty"`
		Init     Expr          `json:"init,omitempty"`
		NameSpan contract.Span `json:"nameSpan,omitempty"`
		Span     contract.Span `json:"span"`
	}
	AssignOp uint8

	AssignStmt struct {
		Target Expr          `json:"target"`
		Op     AssignOp      `json:"op"`
		Value  Expr          `json:"value,omitempty"`
		Span   contract.Span `json:"span"`
	}
	ExprStmt struct {
		Expr Expr          `json:"expr"`
		Span contract.Span `json:"span"`
	}
	IfStmt struct {
		Cond Expr          `json:"cond"`
		Then *Block        `json:"then"`
		Else *Block        `json:"else,omitempty"`
		Span contract.Span `json:"span"`
	}
	WhileStmt struct {
		Cond Expr          `json:"cond"`
		Body *Block        `json:"body"`
		Span contract.Span `json:"span"`
	}
	ForStmt struct {
		Bounds []Expr `json:"bounds,omitempty"`
		Key    string `json:"key,omitempty"`
		Value  string `json:"value,omitempty"`
		// KeySpan/ValueSpan are the iterator variable declaration
		// spans (loop operands in stock wire; zero for synthetic ASTs).
		KeySpan   contract.Span `json:"keySpan,omitempty"`
		ValueSpan contract.Span `json:"valueSpan,omitempty"`
		Iter      Expr          `json:"iter,omitempty"`
		Body      *Block        `json:"body"`
		Span      contract.Span `json:"span"`
	}
	ReturnStmt struct {
		Value *Expr         `json:"value,omitempty"`
		Span  contract.Span `json:"span"`
	}
	CallMode uint8

	CallModeStmt struct {
		Mode CallMode      `json:"mode"`
		Call *CallExpr     `json:"call"`
		Span contract.Span `json:"span"`
	}
	BreakStmt struct {
		Span contract.Span `json:"span"`
	}
	ContinueStmt struct {
		Span contract.Span `json:"span"`
	}
)

const (
	AssignSet AssignOp = iota + 1
	AssignAdd
	AssignSub
	AssignMul
	AssignDiv
	AssignInc
	AssignDec
)

const (
	CallWait CallMode = iota + 1
	CallStart
)

func (*VarStmt) stmtKind() StmtKind      { return StmtVar }
func (*AssignStmt) stmtKind() StmtKind   { return StmtAssign }
func (*ExprStmt) stmtKind() StmtKind     { return StmtExpr }
func (*IfStmt) stmtKind() StmtKind       { return StmtIf }
func (*WhileStmt) stmtKind() StmtKind    { return StmtWhile }
func (*ForStmt) stmtKind() StmtKind      { return StmtFor }
func (*ReturnStmt) stmtKind() StmtKind   { return StmtReturn }
func (*CallModeStmt) stmtKind() StmtKind { return StmtCallMode }
func (*BreakStmt) stmtKind() StmtKind    { return StmtBreak }
func (*ContinueStmt) stmtKind() StmtKind { return StmtContinue }

func (s *VarStmt) NodeSpan() contract.Span      { return s.Span }
func (s *AssignStmt) NodeSpan() contract.Span   { return s.Span }
func (s *ExprStmt) NodeSpan() contract.Span     { return s.Span }
func (s *IfStmt) NodeSpan() contract.Span       { return s.Span }
func (s *WhileStmt) NodeSpan() contract.Span    { return s.Span }
func (s *ForStmt) NodeSpan() contract.Span      { return s.Span }
func (s *ReturnStmt) NodeSpan() contract.Span   { return s.Span }
func (s *CallModeStmt) NodeSpan() contract.Span { return s.Span }
func (s *BreakStmt) NodeSpan() contract.Span    { return s.Span }
func (s *ContinueStmt) NodeSpan() contract.Span { return s.Span }
