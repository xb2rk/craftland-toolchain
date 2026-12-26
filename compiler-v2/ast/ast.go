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

// TypeRef is a resolved-spelling type with optional generic arguments,
// union alternatives (aliasStmt OR) and function-point shape.
type TypeRef struct {
	Name         string        `json:"name"`
	Args         []TypeRef     `json:"args,omitempty"`
	Alternatives []TypeRef     `json:"alternatives,omitempty"`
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
type (
	ImportDecl struct {
		Path  string        `json:"path"`
		Alias string        `json:"alias"`
		Span  contract.Span `json:"span"`
	}
	EnumMember struct {
		Name       string        `json:"name"`
		Value      *LitExpr      `json:"value,omitempty"`
		Attributes []string      `json:"attributes,omitempty"`
		Span       contract.Span `json:"span"`
	}
	EnumDecl struct {
		Name       string        `json:"name"`
		Members    []EnumMember  `json:"members"`
		Attributes []string      `json:"attributes,omitempty"`
		Span       contract.Span `json:"span"`
	}
	DefineDecl struct {
		Name       string        `json:"name"`
		Target     TypeRef       `json:"target"`
		Attributes []string      `json:"attributes,omitempty"`
		Span       contract.Span `json:"span"`
	}
	Param struct {
		Name    string        `json:"name"`
		Type    TypeRef       `json:"type"`
		IsOut   bool          `json:"out,omitempty"`
		Default *LitExpr      `json:"default,omitempty"`
		Span    contract.Span `json:"span"`
	}
	FuncDecl struct {
		Name       string        `json:"name"`
		Params     []Param       `json:"params,omitempty"`
		Result     *TypeRef      `json:"result,omitempty"`
		Body       *Block        `json:"body,omitempty"`
		Attributes []string      `json:"attributes,omitempty"`
		Static     bool          `json:"static,omitempty"`
		Async      bool          `json:"async,omitempty"`
		Span       contract.Span `json:"span"`
	}
	EventDecl struct {
		Name       string        `json:"name"`
		Params     []Param       `json:"params,omitempty"`
		Body       *Block        `json:"body,omitempty"`
		Attributes []string      `json:"attributes,omitempty"`
		Span       contract.Span `json:"span"`
	}
	GraphDecl struct {
		Name       string        `json:"name"`
		Decls      []Decl        `json:"decls,omitempty"`
		Attributes []string      `json:"attributes,omitempty"`
		Static     bool          `json:"static,omitempty"`
		Span       contract.Span `json:"span"`
	}
	FieldDecl struct {
		Name string        `json:"name"`
		Type TypeRef       `json:"type"`
		Init Expr          `json:"init,omitempty"`
		Span contract.Span `json:"span"`
	}
)

func (*ImportDecl) declKind() DeclKind { return DeclImport }
func (*EnumDecl) declKind() DeclKind   { return DeclEnum }
func (*DefineDecl) declKind() DeclKind { return DeclDefine }
func (*FuncDecl) declKind() DeclKind   { return DeclFunc }
func (*EventDecl) declKind() DeclKind  { return DeclEvent }
func (*GraphDecl) declKind() DeclKind  { return DeclGraph }
func (*FieldDecl) declKind() DeclKind  { return DeclField }

func (d *ImportDecl) NodeSpan() contract.Span { return d.Span }
func (d *EnumDecl) NodeSpan() contract.Span   { return d.Span }
func (d *DefineDecl) NodeSpan() contract.Span { return d.Span }
func (d *FuncDecl) NodeSpan() contract.Span   { return d.Span }
func (d *EventDecl) NodeSpan() contract.Span  { return d.Span }
func (d *GraphDecl) NodeSpan() contract.Span  { return d.Span }
func (d *FieldDecl) NodeSpan() contract.Span  { return d.Span }

// Block is a statement list with a span.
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
		Name string        `json:"name"`
		Type *TypeRef      `json:"type,omitempty"`
		Init Expr          `json:"init,omitempty"`
		Span contract.Span `json:"span"`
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
		Bounds []Expr        `json:"bounds,omitempty"`
		Key    string        `json:"key,omitempty"`
		Value  string        `json:"value,omitempty"`
		Iter   Expr          `json:"iter,omitempty"`
		Body   *Block        `json:"body"`
		Span   contract.Span `json:"span"`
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

// Expr is the sealed expression hierarchy.
type Expr interface {
	Node
	exprKind() ExprKind
}

type ExprKind uint8

const (
	ExprLit ExprKind = iota + 1
	ExprIdent
	ExprCall
	ExprBinary
	ExprUnary
	ExprIndex
	ExprMember
	ExprGeneric
	ExprCast
	ExprComposite
	ExprTypeof
	ExprFuncLit
	ExprOutArg
	ExprVectorLit
	ExprLocStringLit
	ExprSelfEntity
	ExprGlobalEntity
	ExprNamedField
)

type LitKind uint8

const (
	LitInt LitKind = iota + 1
	LitFloat
	LitString
	LitBool
	LitNil
	LitColor
)

type BinaryOp uint8

const (
	BinOr BinaryOp = iota + 1
	BinAnd
	BinEq
	BinNeq
	BinLt
	BinLe
	BinGt
	BinGe
	BinAdd
	BinSub
	BinMul
	BinDiv
	BinMod
)

type UnaryOp uint8

const (
	UnNot UnaryOp = iota + 1
	UnNeg
)

type (
	LitExpr struct {
		Kind LitKind       `json:"kind"`
		Text string        `json:"text"`
		Span contract.Span `json:"span"`
	}
	IdentExpr struct {
		Name string        `json:"name"`
		Span contract.Span `json:"span"`
	}
	CallExpr struct {
		Callee Expr          `json:"callee"`
		Args   []Expr        `json:"args,omitempty"`
		Span   contract.Span `json:"span"`
	}
	BinaryExpr struct {
		Op    BinaryOp      `json:"op"`
		Left  Expr          `json:"left"`
		Right Expr          `json:"right"`
		Span  contract.Span `json:"span"`
	}
	UnaryExpr struct {
		Op      UnaryOp       `json:"op"`
		Operand Expr          `json:"operand"`
		Span    contract.Span `json:"span"`
	}
	IndexExpr struct {
		Target Expr          `json:"target"`
		Index  Expr          `json:"index"`
		Span   contract.Span `json:"span"`
	}
	MemberExpr struct {
		Target Expr          `json:"target"`
		Name   string        `json:"name"`
		Span   contract.Span `json:"span"`
	}
	GenericExpr struct {
		Base Expr          `json:"base"`
		Args []TypeRef     `json:"args"`
		Span contract.Span `json:"span"`
	}
	CastExpr struct {
		Value Expr          `json:"value"`
		Type  TypeRef       `json:"type"`
		Span  contract.Span `json:"span"`
	}
	CompositeExpr struct {
		Type  TypeRef       `json:"type"`
		Items []Expr        `json:"items,omitempty"`
		Span  contract.Span `json:"span"`
	}
	TypeofExpr struct {
		Type TypeRef       `json:"type"`
		Span contract.Span `json:"span"`
	}
)

func (*LitExpr) exprKind() ExprKind       { return ExprLit }
func (*IdentExpr) exprKind() ExprKind     { return ExprIdent }
func (*CallExpr) exprKind() ExprKind      { return ExprCall }
func (*BinaryExpr) exprKind() ExprKind    { return ExprBinary }
func (*UnaryExpr) exprKind() ExprKind     { return ExprUnary }
func (*IndexExpr) exprKind() ExprKind     { return ExprIndex }
func (*MemberExpr) exprKind() ExprKind    { return ExprMember }
func (*GenericExpr) exprKind() ExprKind   { return ExprGeneric }
func (*CastExpr) exprKind() ExprKind      { return ExprCast }
func (*CompositeExpr) exprKind() ExprKind { return ExprComposite }
func (*TypeofExpr) exprKind() ExprKind    { return ExprTypeof }

func (e *LitExpr) NodeSpan() contract.Span       { return e.Span }
func (e *IdentExpr) NodeSpan() contract.Span     { return e.Span }
func (e *CallExpr) NodeSpan() contract.Span      { return e.Span }
func (e *BinaryExpr) NodeSpan() contract.Span    { return e.Span }
func (e *UnaryExpr) NodeSpan() contract.Span     { return e.Span }
func (e *IndexExpr) NodeSpan() contract.Span     { return e.Span }
func (e *MemberExpr) NodeSpan() contract.Span    { return e.Span }
func (e *GenericExpr) NodeSpan() contract.Span   { return e.Span }
func (e *CastExpr) NodeSpan() contract.Span      { return e.Span }
func (e *CompositeExpr) NodeSpan() contract.Span { return e.Span }
func (e *TypeofExpr) NodeSpan() contract.Span    { return e.Span }

// Additional typed nodes derived from FCGParser.g4 (Phase 3.0 G-xxx).

type (
	TupleDecl struct {
		Name       string        `json:"name"`
		Fields     []FieldDecl   `json:"fields,omitempty"`
		Attributes []string      `json:"attributes,omitempty"`
		Span       contract.Span `json:"span"`
	}
	DeclareGraphDecl struct {
		Name       string        `json:"name"`
		Static     bool          `json:"static,omitempty"`
		Fields     []FieldDecl   `json:"fields,omitempty"`
		Funcs      []FuncDecl    `json:"funcs,omitempty"`
		Attributes []string      `json:"attributes,omitempty"`
		Span       contract.Span `json:"span"`
	}
	FuncLitExpr struct {
		Func FuncDecl      `json:"func"`
		Span contract.Span `json:"span"`
	}
	OutArgExpr struct {
		Name string        `json:"name"`
		Span contract.Span `json:"span"`
	}
	VectorLitExpr struct {
		Kind  string        `json:"kind"`
		Items []Expr        `json:"items,omitempty"`
		Span  contract.Span `json:"span"`
	}
	LocStringLitExpr struct {
		Key  Expr          `json:"key"`
		Args Expr          `json:"args"`
		Span contract.Span `json:"span"`
	}
	SelfEntityExpr struct {
		Type TypeRef       `json:"type,omitempty"`
		Span contract.Span `json:"span"`
	}
	GlobalEntityExpr struct {
		Type TypeRef       `json:"type,omitempty"`
		Span contract.Span `json:"span"`
	}
	NamedFieldExpr struct {
		Name  string        `json:"name"`
		Value Expr          `json:"value"`
		Span  contract.Span `json:"span"`
	}
)

func (*TupleDecl) declKind() DeclKind               { return DeclTuple }
func (*DeclareGraphDecl) declKind() DeclKind        { return DeclDeclareGraph }
func (d *TupleDecl) NodeSpan() contract.Span        { return d.Span }
func (d *DeclareGraphDecl) NodeSpan() contract.Span { return d.Span }

func (*FuncLitExpr) exprKind() ExprKind             { return ExprFuncLit }
func (*OutArgExpr) exprKind() ExprKind              { return ExprOutArg }
func (*VectorLitExpr) exprKind() ExprKind           { return ExprVectorLit }
func (*LocStringLitExpr) exprKind() ExprKind        { return ExprLocStringLit }
func (*SelfEntityExpr) exprKind() ExprKind          { return ExprSelfEntity }
func (*GlobalEntityExpr) exprKind() ExprKind        { return ExprGlobalEntity }
func (*NamedFieldExpr) exprKind() ExprKind          { return ExprNamedField }
func (e *FuncLitExpr) NodeSpan() contract.Span      { return e.Span }
func (e *OutArgExpr) NodeSpan() contract.Span       { return e.Span }
func (e *VectorLitExpr) NodeSpan() contract.Span    { return e.Span }
func (e *LocStringLitExpr) NodeSpan() contract.Span { return e.Span }
func (e *SelfEntityExpr) NodeSpan() contract.Span   { return e.Span }
func (e *GlobalEntityExpr) NodeSpan() contract.Span { return e.Span }
func (e *NamedFieldExpr) NodeSpan() contract.Span   { return e.Span }

// AliasDecl and ComponentDecl (G-017, G-020).
type (
	AliasDecl struct {
		Name       string        `json:"name"`
		Target     TypeRef       `json:"target"`
		Attributes []string      `json:"attributes,omitempty"`
		Span       contract.Span `json:"span"`
	}
	ComponentDecl struct {
		Name       string        `json:"name"`
		Fields     []FieldDecl   `json:"fields,omitempty"`
		Attributes []string      `json:"attributes,omitempty"`
		Span       contract.Span `json:"span"`
	}
)

func (*AliasDecl) declKind() DeclKind            { return DeclAlias }
func (*ComponentDecl) declKind() DeclKind        { return DeclComponent }
func (d *AliasDecl) NodeSpan() contract.Span     { return d.Span }
func (d *ComponentDecl) NodeSpan() contract.Span { return d.Span }
