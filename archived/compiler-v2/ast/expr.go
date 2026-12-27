package ast

import "craftland/compiler-v2/contract"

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
	ExprMapEntry
	ExprTuple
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
	BinShl
	BinShr
	BinLogAnd
	BinLogOr
	BinXor
)

type UnaryOp uint8

const (
	UnNot UnaryOp = iota + 1
	UnNeg
	UnBitNot
	UnPos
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
		Target   Expr          `json:"target"`
		Name     string        `json:"name"`
		NameSpan contract.Span `json:"nameSpan,omitempty"`
		Span     contract.Span `json:"span"`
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
		Type       TypeRef          `json:"type"`
		Kind       CompositeKind    `json:"kind,omitempty"`
		Items      []Expr           `json:"items,omitempty"`
		Entries    []NamedFieldExpr `json:"entries,omitempty"`
		MapEntries []MapEntryExpr   `json:"mapEntries,omitempty"`
		Span       contract.Span    `json:"span"`
	}
	MapEntryExpr struct {
		Key   Expr          `json:"key"`
		Value Expr          `json:"value"`
		Span  contract.Span `json:"span"`
	}
	TupleExpr struct {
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
		Decorators []Decorator   `json:"decorators,omitempty"`
		Span       contract.Span `json:"span"`
	}
	DeclareGraphDecl struct {
		Name       string        `json:"name"`
		Static     bool          `json:"static,omitempty"`
		Fields     []FieldDecl   `json:"fields,omitempty"`
		Funcs      []FuncDecl    `json:"funcs,omitempty"`
		Decorators []Decorator   `json:"decorators,omitempty"`
		Span       contract.Span `json:"span"`
	}
	FuncLitExpr struct {
		Func FuncDecl      `json:"func"`
		Span contract.Span `json:"span"`
	}
	OutArgExpr struct {
		Name string        `json:"name"`
		Span contract.Span `json:"span"`
		// NameSpan is the span of the bound identifier itself (the
		// stock out-operand position), distinct from the whole
		// `out var` span in Span.
		NameSpan contract.Span `json:"nameSpan,omitempty"`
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
func (*MapEntryExpr) exprKind() ExprKind            { return ExprMapEntry }
func (*TupleExpr) exprKind() ExprKind               { return ExprTuple }
func (e *FuncLitExpr) NodeSpan() contract.Span      { return e.Span }
func (e *OutArgExpr) NodeSpan() contract.Span       { return e.Span }
func (e *VectorLitExpr) NodeSpan() contract.Span    { return e.Span }
func (e *LocStringLitExpr) NodeSpan() contract.Span { return e.Span }
func (e *SelfEntityExpr) NodeSpan() contract.Span   { return e.Span }
func (e *GlobalEntityExpr) NodeSpan() contract.Span { return e.Span }
func (e *NamedFieldExpr) NodeSpan() contract.Span   { return e.Span }
func (e *MapEntryExpr) NodeSpan() contract.Span     { return e.Span }
func (e *TupleExpr) NodeSpan() contract.Span        { return e.Span }

// AliasDecl and ComponentDecl (G-017, G-020).
type (
	AliasDecl struct {
		Name       string        `json:"name"`
		Target     TypeRef       `json:"target"`
		Decorators []Decorator   `json:"decorators,omitempty"`
		Span       contract.Span `json:"span"`
	}
	ComponentDecl struct {
		Name       string        `json:"name"`
		Fields     []FieldDecl   `json:"fields,omitempty"`
		Abstract   bool          `json:"abstract,omitempty"`
		Partial    bool          `json:"partial,omitempty"`
		Decorators []Decorator   `json:"decorators,omitempty"`
		Span       contract.Span `json:"span"`
	}
)

func (*AliasDecl) declKind() DeclKind            { return DeclAlias }
func (*ComponentDecl) declKind() DeclKind        { return DeclComponent }
func (d *AliasDecl) NodeSpan() contract.Span     { return d.Span }
func (d *ComponentDecl) NodeSpan() contract.Span { return d.Span }

// Typed extensions for the complete 124-rule FC grammar (G-012..G-057).
// Existing fields are preserved so resolve/Index stays source-compatible.

// Decorator is one `[name]` / `[accept T, U]` / `[element T]` / `[combine T, U]`
// / `[bridging]` / `[readonly]` annotation (G-012..G-014).
type Decorator struct {
	Name string        `json:"name"`
	Args []TypeRef     `json:"args,omitempty"`
	Kind string        `json:"kind,omitempty"`
	Span contract.Span `json:"span"`
}

// ImportPartDecl is `import Name [as Alias] from "path"` (G-010).
type ImportPartDecl struct {
	Name  string        `json:"name"`
	Alias string        `json:"alias,omitempty"`
	Path  string        `json:"path"`
	Span  contract.Span `json:"span"`
}

// DefineFuncPointDecl is `define Type: func(...) Result` (G-016).
type DefineFuncPointDecl struct {
	Name       string        `json:"name"`
	Target     FuncTypeRef   `json:"target"`
	Decorators []Decorator   `json:"decorators,omitempty"`
	Span       contract.Span `json:"span"`
}

func (*ImportPartDecl) declKind() DeclKind             { return DeclImportPart }
func (*DefineFuncPointDecl) declKind() DeclKind        { return DeclDefineFuncPoint }
func (d *ImportPartDecl) NodeSpan() contract.Span      { return d.Span }
func (d *DefineFuncPointDecl) NodeSpan() contract.Span { return d.Span }

// Additional sealed expression nodes.
const (
	ExprIdentLiteral ExprKind = iota + 19
)

// IdentLiteralValueExpr is `domainType.QualifiedIdent` used as field default (G-023).
type IdentLiteralValueExpr struct {
	Type TypeRef       `json:"type"`
	Name string        `json:"name"`
	Span contract.Span `json:"span"`
}

func (*IdentLiteralValueExpr) exprKind() ExprKind        { return ExprIdentLiteral }
func (e *IdentLiteralValueExpr) NodeSpan() contract.Span { return e.Span }

// CompositeKind distinguishes list/tuple/map literal families (G-078).
type CompositeKind uint8

const (
	CompositeList CompositeKind = iota + 1
	CompositeTuple
	CompositeMap
)

// Full 11 assignment operators from FCGParser.g4:92 (G-033).
const (
	AssignAnd AssignOp = iota + 8
	AssignXor
	AssignOr
	AssignRShift
	AssignLShift
	AssignMod
)

// EventDecl.Body / FuncDecl body already cover eventListenHeaderDecl;
// QualifiedOwner records `event Owner.Name` when present.
// GraphDecl.Decls already carries propertyDecl / funcDecl / eventDecl.
