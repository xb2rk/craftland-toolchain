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
	Kind    ModuleKind
	FileID  contract.FileID
	Path    string
	Graph   *Graph
	Imports []string
	Header  []HeaderDecl
}

// HeaderKind classifies one header declaration for assembly emission.
type HeaderKind uint8

const (
	HeaderNone HeaderKind = iota
	HeaderType
	HeaderAlias
	HeaderEnum
	HeaderTuple
	HeaderComponent
	HeaderEvent
	HeaderFuncPoint
)

// HeaderField is one component/tuple field declaration.
type HeaderField struct {
	Name     string
	NameSpan contract.Span
	Type     TypeRef
	Init     *Expr
	ReadOnly bool
}

// EnumMemberIR is one lowered enum member (Value nil = implicit).
type EnumMemberIR struct {
	Name     string
	NameSpan contract.Span
	Value    *Expr
}

// HeaderDecl is one lowered header (.fcc) declaration.
type HeaderDecl struct {
	Kind      HeaderKind
	Name      string
	NameSpan  contract.Span
	Target    *TypeRef // define underlying / alias resolved type
	ElemType  *TypeRef // enum element carrier type
	Members   []EnumMemberIR
	Fields    []HeaderField
	Bases     []string
	Params    []Param
	Partial   bool
	Abstract  bool
}

// Graph is a lowered graph declaration.
type Graph struct {
	Name string
	Static bool
	// PlatformClient records a [platform_client] decorator. Stock uses
	// server flags when omitted (V1 graphDeclareValue: +8 unless client).
	PlatformClient bool
	Vars   []VarDecl
	Funcs  []Func
	Events []EventListener
}

// OriginKind records the sema declaration kind a TypeRef resolved to
// (mirrors sema.Kind numbering via conversion in lower).
type OriginKind uint8

const (
	OriginNone OriginKind = iota
	OriginType
	OriginEnum
	OriginAlias
	OriginTuple
	OriginComponent
	OriginFunc
	OriginEvent
	OriginGraph
	OriginField
)

// TypeRef is a typed type reference carried into IR/lower.
type TypeRef struct {
	Kind    ast.TypeKind
	Name    string
	Builtin dialect.BuiltinType
	Family  ast.GenericFamily
	Args    []TypeRef
	Origin  OriginKind
}

// VarDecl is a lowered variable declaration. NameSpan is the name token
// (wire VarDef f1 / local decl pos key on it).
type VarDecl struct {
	Name     string
	NameSpan contract.Span
	Type     TypeRef
	Init     *Expr
}

// Func is a lowered function. NameSpan is the func-name token (wire f1).
type Func struct {
	Name     string
	NameSpan contract.Span
	Async    bool
	Params   []Param
	Result   *TypeRef
	Body     []Stmt
	Span     contract.Span
}

// EventListener is a lowered graph event listener. NameSpan is the last
// segment's name token.
type EventListener struct {
	Segments []string
	NameSpan contract.Span
	Params   []Param
	Body     []Stmt
	// EventID is the resolved event wire ID (HasEventID=false ⇒ the
	// allocator owns it at emit time).
	EventID    uint64
	HasEventID bool
}

// Param is a lowered function parameter. NameSpan is the param-name token
// (wire f4 positions / DefParamInfos key on it).
type Param struct {
	Name     string
	NameSpan contract.Span
	Type     TypeRef
	Out      bool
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

// RangeFor is `for k,v in expr`. KeySpan/ValSpan are the iterator name
// tokens (wire 1020 params key on them).
type RangeFor struct {
	Key     string
	KeySpan contract.Span
	Value   string
	ValSpan contract.Span
	Expr    Expr
}

// NumericFor is `for i = start, end[, step]`. VarSpan is the iterator
// name token.
type NumericFor struct {
	Var     string
	VarSpan contract.Span
	Start   Expr
	End     Expr
	Step    *Expr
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

// IdentExpr is a lowered identifier reference. Fact is the
// sema-resolved static resolution (event/graph-ref), nil for ordinary
// locals/fields.
type IdentExpr struct {
	Name   string
	Symbol SymbolID
	HasSym bool
	Fact   *MemberFact
}

// EntityRefExpr is thisEntity/globalEntity.
type EntityRefExpr struct {
	Global bool
}

// MemberFactKind classifies a sema-resolved static member access.
type MemberFactKind uint8

const (
	MemberFactNone MemberFactKind = iota
	MemberFactEnum
	MemberFactProperty
	MemberFactGraphField
	MemberFactEvent
	MemberFactTuple
	MemberFactGraphRef
	MemberFactPropertyValue
)

// MemberFact is the sema resolution of a static member access carried
// into IR so emit encodes it without re-resolving names.
type MemberFact struct {
	Kind MemberFactKind
	// Enum:
	EnumType   string
	EnumText   string
	EnumString bool
	EnumBoxed  bool
	// Property value:
	Component string
	// Event / property wire ID (HasID=false ⇒ allocator owns it):
	ID    uint64
	HasID bool
	// Graph field / graph ref:
	Graph       string
	GraphModule string
	FieldSpan   contract.Span
	// Tuple field slot:
	Slot int
}

// MemberExpr is a lowered member access. NameSpan is the member-name
// token (wire property operands key on it); DotSpan is the dot token.
// Fact is the sema static resolution when the access has no receiver
// value (Type.Member forms), nil otherwise.
type MemberExpr struct {
	Object   Expr
	Name     string
	NameSpan contract.Span
	DotSpan  contract.Span
	Fact     *MemberFact
}

// IndexExpr is a lowered index access.
type IndexExpr struct {
	Object Expr
	Index  Expr
}

// CallMode classifies a call prefix (GRAMMAR §7.4): plain invoke,
// `start` (async detached) or `wait` (await). Zero is the plain form.
type CallMode uint8

const (
	CallPlain CallMode = iota
	CallStart
	CallWait
)

// CallExpr is a lowered call with resolved callee identity when known.
// Result is the sema-resolved result type of the callee signature, nil
// for void/unresolved (wire f9 keys on it).
type CallExpr struct {
	Callee    Expr
	Args      []Expr
	Mode      CallMode
	Target    SymbolID
	HasTarget bool
	Result    *TypeRef
	// TargetSpan is the resolved callee declaration's name-token span.
	TargetSpan contract.Span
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

// TupleField is a lowered tuple literal field in declaration order.
// HasValue=false means the literal omitted it (emit uses the field
// type zero); Type is the declared field type.
type TupleField struct {
	Name     string
	Value    Expr
	Type     TypeRef
	HasValue bool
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

// OutVarExpr is an out-arg expression. NameSpan is the out-var name token.
type OutVarExpr struct {
	Name     string
	NameSpan contract.Span
}

// GenericPostfixExpr is expr<Type,...>.
type GenericPostfixExpr struct {
	Object Expr
	Args   []TypeRef
}

// IdentLiteralExpr is DomainType.Name literal form. HasValue means
// sema decoded the enum member (Value is the literal source text).
type IdentLiteralExpr struct {
	Type     TypeRef
	Name     string
	Value    string
	IsString bool
	Boxed    bool
	HasValue bool
}

// LocStringExpr is a LocString literal.
type LocStringExpr struct {
	Text Expr
	Args []Expr
}
