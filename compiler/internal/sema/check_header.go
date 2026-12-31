package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// headerCheckCtx is the per-declaration input of sema's
// header-check table (Phase 8R Inc3, keyed in Inc9): each Try
// asserts ctx.d to its own ast decl type. Rows key on
// dialect.HeaderKind via ast.DeclKindOf — the same enum
// ir/lower/emit key on — so archguard compares the three
// stages set-for-set instead of by count and name list.
type headerCheckCtx struct {
	c *checker
	d ast.Decl
}

// hasElementDecorator reports an [element] decorator, which
// stock's grammar accepts only on enum declarations (probes
// 2026-12-30: on component/tuple/graph it is a parse error).
func hasElementDecorator(ds []ast.Decorator) (ast.Decorator, bool) {
	for _, d := range ds {
		if d.Kind == ast.DecoratorElement {
			return d, true
		}
	}
	return ast.Decorator{}, false
}

// componentHasBase reports whether any non-partial component
// declaration shares the name (any origin: builtin abstract
// bases satisfy editor partials, e.g. Player).
func (c *checker) componentHasBase(name string) bool {
	for i := range c.reg.symbols {
		s := c.reg.symbols[i]
		if s.ID.Kind != KindComponent || s.ID.Name != name {
			continue
		}
		if cd, ok := c.reg.declOf(s.ID).(*ast.ComponentDecl); ok && cd.Modifier != "partial" {
			return true
		}
	}
	return false
}

// headerCheckRows is sema's decl-kind handler table. Rows
// match disjoint kinds, so keyed lookup replaces the ordered
// run; Try bodies keep their type asserts as
// the safety net behind the classifier.
var headerCheckRows = []contract.KeyedRow[dialect.HeaderKind, headerCheckCtx, bool]{
	{Key: dialect.HeaderFunc, Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-func", Why: "func header resolves its signature", Source: "GRAMMAR §4 decl *ast.FuncHeaderDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.FuncHeaderDecl)
			if !ok {
				return false, false
			}
			ctx.c.res.Sigs[h] = ctx.c.resolveSignature(h.Sig, h.Async)
			return true, true
		}}},
	{Key: dialect.HeaderEvent, Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-event", Why: "event header checks param domain types", Source: "GRAMMAR §4 decl *ast.EventHeaderDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.EventHeaderDecl)
			if !ok {
				return false, false
			}
			for _, p := range h.Params {
				ctx.c.checkDomainType(p.Type)
			}
			return true, true
		}}},
	{Key: dialect.HeaderTuple, Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-tuple", Why: "tuple decl checks name domain and fields", Source: "GRAMMAR §4 decl *ast.TupleDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.TupleDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkDomainType(h.Name)
			if dec, bad := hasElementDecorator(h.Decorators); bad {
				ctx.c.diag(RuleSemaUnhandled, dec.Span(), "[element] is only valid on enum declarations")
			}
			for i := range h.Fields {
				ctx.c.checkFieldDecl(&h.Fields[i], false)
			}
			return true, true
		}}},
	{Key: dialect.HeaderComponent, Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-component", Why: "component decl checks name, [combine] bases, and fields", Source: "GRAMMAR §4 decl *ast.ComponentDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.ComponentDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkDomainType(h.Name)
			if dec, bad := hasElementDecorator(h.Decorators); bad {
				ctx.c.diag(RuleSemaUnhandled, dec.Span(), "[element] is only valid on enum declarations")
			}
			// Stock: a partial component without a non-partial
			// base declaration of the same name is undefined
			// (Error_SymbolIdentifierUndefined, probe
			// 2026-12-30); abstract/concrete bases satisfy it.
			if h.Modifier == "partial" && !ctx.c.componentHasBase(h.Name.Type.Name) {
				ctx.c.diag(RuleSemaUnresolvedName, h.Name.Span(), "partial component %s has no base declaration", h.Name.Type.Name)
			}
			for _, dec := range h.Decorators {
				if dec.Kind == ast.DecoratorCombine {
					for _, bt := range dec.Types {
						ctx.c.checkDomainType(bt)
					}
				}
			}
			for i := range h.Fields {
				ctx.c.checkFieldDecl(&h.Fields[i], false)
			}
			return true, true
		}}},
	{Key: dialect.HeaderEnum, Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-enum", Why: "enum decl checks name domain and member values", Source: "GRAMMAR §4 decl *ast.EnumDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.EnumDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkDomainType(h.Name)
			// Declaration-level decode gate (stock probe
			// 2026-12-30): members must decode to one
			// carrier (bare members vote int), and an
			// [element T] carrier must equal it — stock
			// rejects unused declarations too. Builtin-tier
			// enums never reach this (project headers only).
			if carrier, valid := decodeEnumMembers(h); !valid {
				ctx.c.diag(RuleSemaEnumDeclInvalid, h.Name.Span(), "enum %s members do not decode to one carrier", h.Name.Type.Name)
			} else if dec := enumElementDecorator(h); dec != nil {
				if eh, ok := ctx.c.resolveType(*dec); ok {
					// [element entity] carries the entity
					// family handle, invisible to
					// ScalarCarrier; map it explicitly so
					// int members mismatch like stock
					// (Error_EnumElementTypeMismatch,
					// probe 2026-12-30).
					ec, ok := ctx.c.reg.ScalarCarrier(eh)
					if !ok && isEntityType(eh) {
						ec, ok = dialect.BuiltinEntity, true
					}
					if ok && ec != carrier {
						ctx.c.diag(RuleSemaEnumDeclInvalid, dec.Span(), "enum %s element carrier %v does not match member carrier %v", h.Name.Type.Name, ec, carrier)
					}
				}
			}
			for _, m := range h.Members {
				if m.Value != nil {
					ctx.c.checkExpr(m.Value)
				}
			}
			return true, true
		}}},
	{Key: dialect.HeaderAlias, Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-alias", Why: "alias decl checks its alias expression", Source: "GRAMMAR §4 decl *ast.AliasDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.AliasDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkAliasExpr(h.Type)
			return true, true
		}}},
	{Key: dialect.HeaderDefine, Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-define", Why: "define decl checks name and domain types", Source: "GRAMMAR §4 decl *ast.DefineTypeDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.DefineTypeDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkDomainType(ast.DomainType{Type: h.Name})
			if h.Domain != nil {
				ctx.c.checkDomainType(*h.Domain)
			}
			return true, true
		}}},
	{Key: dialect.HeaderFuncPoint, Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-funcpoint", Why: "funcpoint decl checks name and resolves signature", Source: "GRAMMAR §4 decl *ast.DefineFuncPointDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.DefineFuncPointDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkDomainType(ast.DomainType{Type: h.Name})
			ctx.c.res.Sigs[h] = ctx.c.resolveSignature(h.Sig, h.Async)
			return true, true
		}}},
	{Key: dialect.HeaderDeclareGraph, Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-declaregraph", Why: "declare graph checks member types and signatures", Source: "GRAMMAR §4 decl *ast.DeclareGraphDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.DeclareGraphDecl)
			if !ok {
				return false, false
			}
			for _, m := range h.Body {
				switch mm := m.(type) {
				case *ast.DeclarePropDecl:
					ctx.c.checkDomainType(mm.Type)
				case *ast.DeclareFuncDecl:
					ctx.c.res.Sigs[mm] = ctx.c.resolveSignature(mm.Sig, mm.Async)
				default:
					ctx.c.diag(RuleSemaUnhandled, m.Span(), "unhandled declare member %T", m)
				}
			}
			return true, true
		}}},
}

// headerCheckTable is the keyed form of headerCheckRows.
var headerCheckTable = contract.NewKeyedTable(headerCheckRows)

// headerGraphRow covers a graph decl in a header file: it has
// no HeaderKind (ast.DeclKindOf reports false) and lowers as
// a graph file, not a header kind, so it stays an ordered row
// beside the keyed table.
var headerGraphRow = contract.Row[headerCheckCtx, bool]{
	Rule: contract.Rule{ID: "check-header-graph", Why: "a graph decl in a header file checks like a graph file", Source: "GRAMMAR §4 decl *ast.GraphDecl"},
	Try: func(ctx headerCheckCtx) (bool, bool) {
		h, ok := ctx.d.(*ast.GraphDecl)
		if !ok {
			return false, false
		}
		ctx.c.checkGraph(h)
		return true, true
	},
}

// HeaderDeclKinds lists the dialect.HeaderKind values sema's
// header table handles, in table order. Archguard proves the
// set equal to dialect.AllHeaderKinds.
func HeaderDeclKinds() []dialect.HeaderKind {
	return headerCheckTable.Keys()
}

func (c *checker) checkHeaderDecl(d ast.Decl) {
	c.record(d, Resolved{})
	ctx := headerCheckCtx{c: c, d: d}
	if kind, ok := ast.DeclKindOf(d); ok {
		if _, _, handled := headerCheckTable.Run(kind, ctx); handled {
			return
		}
	} else if _, isGraph := d.(*ast.GraphDecl); isGraph {
		if _, handled := headerGraphRow.Try(ctx); handled {
			return
		}
	}
	c.diag(RuleSemaUnhandled, d.Span(), "unhandled header decl %T", d)
}
