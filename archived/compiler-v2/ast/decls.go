package ast

import "craftland/compiler-v2/contract"

type (
	ImportDecl struct {
		Path  string        `json:"path"`
		Alias string        `json:"alias"`
		Span  contract.Span `json:"span"`
	}
	EnumMember struct {
		Name       string        `json:"name"`
		Value      Expr          `json:"value,omitempty"`
		Decorators []Decorator   `json:"decorators,omitempty"`
		Span       contract.Span `json:"span"`
	}
	EnumDecl struct {
		Name        string        `json:"name"`
		ElementType *TypeRef      `json:"elementType,omitempty"`
		Members     []EnumMember  `json:"members"`
		Partial     bool          `json:"partial,omitempty"`
		Decorators  []Decorator   `json:"decorators,omitempty"`
		Span        contract.Span `json:"span"`
	}
	DefineDecl struct {
		Name       string        `json:"name"`
		Target     TypeRef       `json:"target"`
		Decorators []Decorator   `json:"decorators,omitempty"`
		Span       contract.Span `json:"span"`
	}
	Param struct {
		Name    string        `json:"name"`
		Type    TypeRef       `json:"type"`
		IsOut   bool          `json:"out,omitempty"`
		Default Expr          `json:"default,omitempty"`
		Span    contract.Span `json:"span"`
	}
	FuncDecl struct {
		Name       string        `json:"name"`
		Params     []Param       `json:"params,omitempty"`
		Result     *TypeRef      `json:"result,omitempty"`
		Body       *Block        `json:"body,omitempty"`
		NameSpan   contract.Span `json:"nameSpan,omitempty"`
		Decorators []Decorator   `json:"decorators,omitempty"`
		Static     bool          `json:"static,omitempty"`
		Async      bool          `json:"async,omitempty"`
		Span       contract.Span `json:"span"`
	}
	EventDecl struct {
		Name           string        `json:"name"`
		QualifiedOwner string        `json:"qualifiedOwner,omitempty"`
		Params         []Param       `json:"params,omitempty"`
		Body           *Block        `json:"body,omitempty"`
		Decorators     []Decorator   `json:"decorators,omitempty"`
		Span           contract.Span `json:"span"`
	}
	GraphDecl struct {
		Name       string        `json:"name"`
		Decls      []Decl        `json:"decls,omitempty"`
		Decorators []Decorator   `json:"decorators,omitempty"`
		Static     bool          `json:"static,omitempty"`
		Span       contract.Span `json:"span"`
	}
	FieldDecl struct {
		Name       string        `json:"name"`
		Type       TypeRef       `json:"type"`
		Init       Expr          `json:"init,omitempty"`
		Decorators []Decorator   `json:"decorators,omitempty"`
		Span       contract.Span `json:"span"`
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
