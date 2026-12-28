package ir

import (
	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/dialect"
	"craftland/compiler-v2.5/internal/frontend/ast"
)

// ModuleKind classifies a lowered source module.
type ModuleKind uint8

const (
	ModuleUnknown ModuleKind = iota
	ModuleGraph
	ModuleHeader
)

// SymbolID is a lightweight symbol identity reference for IR/lowering.
type SymbolID struct {
	Module string
	Owner  string
	Name   string
	Kind   uint8
	Tier   uint8
}

// Program is the deterministic IR root for one compilation unit.
type Program struct {
	Modules []Module
}

// Module is one lowered source file.
type Module struct {
	Kind   ModuleKind
	FileID contract.FileID
	Path   string
	Graph  *Graph
}

// Graph is a lowered graph declaration.
type Graph struct {
	Name   string
	Static bool
	Vars   []VarDecl
	Funcs  []Func
	Events []EventListener
}

// TypeRef is a typed type reference carried into IR/lower.
type TypeRef struct {
	Kind    ast.TypeKind
	Name    string
	Builtin dialect.BuiltinType
	Family  ast.GenericFamily
	Args    []TypeRef
}

// VarDecl is a lowered variable declaration.
type VarDecl struct {
	Name string
	Type TypeRef
	Init *Expr
}

// Func is a lowered function.
type Func struct {
	Name   string
	Async  bool
	Params []Param
	Result *TypeRef
	Body   []Stmt
	Span   contract.Span
}

// EventListener is a lowered graph event listener.
type EventListener struct {
	Segments []string
	Params   []Param
	Body     []Stmt
}

// Param is a lowered function parameter.
type Param struct {
	Name string
	Type TypeRef
	Out  bool
}

// StmtKind classifies IR statements.
type StmtKind uint8

const (
	StmtInvalid StmtKind = iota
	StmtVar
	StmtAssign
	StmtCompoundAssign
	StmtIncDec
	StmtFuncPointAssign
	StmtReturn
	StmtIf
	StmtFor
	StmtWhile
	StmtSwitch
	StmtBlock
	StmtExpr
	StmtCall
	StmtBreak
	StmtContinue
)

// Stmt is a typed IR statement node.
type Stmt struct {
	Kind StmtKind
	Span contract.Span

	Var        *VarDecl
	Assign     *AssignStmt
	Compound   *CompoundAssignStmt
	IncDec     *IncDecStmt
	FuncAssign *FuncPointAssignStmt
	Return     *ReturnStmt
	If         *IfStmt
	For        *ForStmt
	While      *WhileStmt
	Switch     *SwitchStmt
	Block      []Stmt
	Expr       *Expr
	Call       *CallExpr
}

// AssignStmt is a lowered assignment.
type AssignStmt struct {
	Target Expr
	Value  Expr
}

// CompoundAssignStmt is a lowered compound assignment.
type CompoundAssignStmt struct {
	Op     ast.AssignOp
	Target Expr
	Value  Expr
}

// IncDecStmt is a lowered ++/-- statement.
type IncDecStmt struct {
	Inc    bool
	Target Expr
}

// FuncPointAssignStmt is a lowered func-point assignment.
type FuncPointAssignStmt struct {
	Target Expr
	Value  FuncPointValue
}

// FuncPointValue is a lowered anonymous func value.
type FuncPointValue struct {
	Async  bool
	Params []Param
	Result *TypeRef
	Body   []Stmt
	Span   contract.Span
}

// ReturnStmt is a lowered return.
type ReturnStmt struct {
	Value *Expr
}

// IfStmt is a lowered if statement.
type IfStmt struct {
	Cond Expr
	Then []Stmt
	Else []Stmt
}

// ForStmt is a lowered for statement (range or numeric clause).
type ForStmt struct {
	Range  *RangeFor
	Clause *NumericFor
	Body   []Stmt
}

// RangeFor is `for k,v in expr`.
type RangeFor struct {
	Key   string
	Value string
	Expr  Expr
}

// NumericFor is `for i = start, end[, step]`.
type NumericFor struct {
	Var   string
	Start Expr
	End   Expr
	Step  *Expr
}

// WhileStmt is a lowered while statement.
type WhileStmt struct {
	Cond Expr
	Body []Stmt
}

// SwitchCase is one switch clause.
type SwitchCase struct {
	Value *Expr
	Body  []Stmt
}

// SwitchStmt is a lowered switch statement.
type SwitchStmt struct {
	Subject Expr
	Cases   []SwitchCase
}

// ExprKind classifies IR expressions.
type ExprKind uint8

const (
	ExprInvalid ExprKind = iota
	ExprLiteral
	ExprIdent
	ExprEntityRef
	ExprMember
	ExprIndex
	ExprCall
	ExprUnary
	ExprBinary
	ExprCast
	ExprTypeof
	ExprList
	ExprMap
	ExprTuple
	ExprVector
	ExprParen
	ExprOutVar
	ExprGenericPostfix
	ExprIdentLiteral
	ExprAnonFunc
	ExprLocString
)

// Expr is a typed IR expression node.
type Expr struct {
	Kind ExprKind
	Span contract.Span
	Type TypeRef

	Literal   *LiteralExpr
	Ident     *IdentExpr
	Entity    *EntityRefExpr
	Member    *MemberExpr
	Index     *IndexExpr
	Call      *CallExpr
	Unary     *UnaryExpr
	Binary    *BinaryExpr
	Cast      *CastExpr
	Typeof    *TypeofExpr
	List      *ListExpr
	Map       *MapExpr
	Tuple     *TupleExpr
	Vector    *VectorExpr
	Inner     *Expr
	OutVar    *OutVarExpr
	Generic   *GenericPostfixExpr
	IdentLit  *IdentLiteralExpr
	AnonFunc  *FuncPointValue
	LocString *LocStringExpr
}

// LiteralKind classifies literal payloads.
type LiteralKind uint8

const (
	LitInvalid LiteralKind = iota
	LitInt
	LitFloat
	LitString
	LitBool
	LitNil
	LitColor
)

// LiteralExpr is a lowered literal.
type LiteralExpr struct {
	Kind LiteralKind
	Text string
	Neg  bool
}

// IdentExpr is a lowered identifier reference.
type IdentExpr struct {
	Name   string
	Symbol SymbolID
	HasSym bool
}

// EntityRefExpr is thisEntity/globalEntity.
type EntityRefExpr struct {
	Global bool
}

// MemberExpr is a lowered member access.
type MemberExpr struct {
	Object Expr
	Name   string
}

// IndexExpr is a lowered index access.
type IndexExpr struct {
	Object Expr
	Index  Expr
}

// CallExpr is a lowered call with resolved callee identity when known.
type CallExpr struct {
	Callee    Expr
	Args      []Expr
	Target    SymbolID
	HasTarget bool
}

// UnaryExpr is a lowered unary expression.
type UnaryExpr struct {
	Op   ast.UnaryOp
	Expr Expr
}

// BinaryExpr is a lowered binary expression.
type BinaryExpr struct {
	Op    ast.BinaryOp
	Left  Expr
	Right Expr
}

// CastExpr is a lowered cast.
type CastExpr struct {
	Type  TypeRef
	Value Expr
}

// TypeofExpr is a lowered typeof.
type TypeofExpr struct {
	Type TypeRef
}

// ListExpr is a lowered list literal.
type ListExpr struct {
	ElemType *TypeRef
	Elems    []Expr
}

// MapEntry is a lowered map literal entry.
type MapEntry struct {
	Key   Expr
	Value Expr
}

// MapExpr is a lowered map literal.
type MapExpr struct {
	KeyType *TypeRef
	ValType *TypeRef
	Items   []MapEntry
}

// TupleField is a lowered tuple literal field.
type TupleField struct {
	Name  string
	Value Expr
}

// TupleExpr is a lowered tuple literal.
type TupleExpr struct {
	Qualifier string
	TypeName  string
	Fields    []TupleField
}

// VectorExpr is a lowered vector literal.
type VectorExpr struct {
	Head  string
	Elems []Expr
}

// OutVarExpr is an out-arg expression.
type OutVarExpr struct {
	Name string
}

// GenericPostfixExpr is expr<Type,...>.
type GenericPostfixExpr struct {
	Object Expr
	Args   []TypeRef
}

// IdentLiteralExpr is DomainType.Name literal form.
type IdentLiteralExpr struct {
	Type TypeRef
	Name string
}

// LocStringExpr is a LocString literal.
type LocStringExpr struct {
	Text Expr
	Args []Expr
}
