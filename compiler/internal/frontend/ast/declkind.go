package ast

import "craftland/compiler/internal/dialect"

// DeclKindOf classifies a header declaration by its dialect
// HeaderKind (Phase 8R Inc9): the single decl->kind mapping
// every stage keys its handler table on. GraphDecl reports
// false — a graph in a header file lowers as a graph file,
// not a header kind (sema keeps its extra graph row).
func DeclKindOf(d Decl) (dialect.HeaderKind, bool) {
	switch d.(type) {
	case *TupleDecl:
		return dialect.HeaderTuple, true
	case *ComponentDecl:
		return dialect.HeaderComponent, true
	case *EnumDecl:
		return dialect.HeaderEnum, true
	case *DefineTypeDecl:
		return dialect.HeaderDefine, true
	case *DefineFuncPointDecl:
		return dialect.HeaderFuncPoint, true
	case *FuncHeaderDecl:
		return dialect.HeaderFunc, true
	case *EventHeaderDecl:
		return dialect.HeaderEvent, true
	case *DeclareGraphDecl:
		return dialect.HeaderDeclareGraph, true
	case *AliasDecl:
		return dialect.HeaderAlias, true
	}
	return 0, false
}
