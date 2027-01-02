package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// defineKeywordSpan derives the `define` keyword span
// from the define name token span (the decl span starts
// at a leading decorator when present; stock anchors
// the shadow-define diagnostic at the keyword).
func defineKeywordSpan(h *ast.DefineTypeDecl) contract.Span {
	ns := h.Name.Span()
	col := ns.StartCol - len("define ")
	if col < 0 {
		col = 0
	}
	startByte := ns.StartByte - len("define ")
	if startByte < 0 {
		startByte = 0
	}
	return contract.Span{
		File: ns.File, Path: ns.Path,
		StartByte: startByte, EndByte: ns.StartByte,
		StartLine: ns.StartLine, StartCol: col,
	}
}

// Header-file declaration checking: a direct switch on the
// concrete decl type. Each case is the former keyed-table
// row body verbatim; HeaderDeclKinds lists the kinds handled
// here so archguard can prove the set equal to
// dialect.AllHeaderKinds. A graph decl in a header file has
// no HeaderKind and checks like a graph file.

// HeaderDeclKinds lists the dialect.HeaderKind values
// checkHeaderDecl handles, in switch order.
func HeaderDeclKinds() []dialect.HeaderKind {
	return []dialect.HeaderKind{
		dialect.HeaderFunc, dialect.HeaderEvent, dialect.HeaderTuple,
		dialect.HeaderComponent, dialect.HeaderEnum, dialect.HeaderAlias,
		dialect.HeaderDefine, dialect.HeaderFuncPoint, dialect.HeaderDeclareGraph,
	}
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
	for _, e := range c.reg.componentEntries(name) {
		if info, ok := c.reg.infoOf(e.ID); ok && info.HasNonPartialBase {
			return true
		}
	}
	return false
}

// checkDefineTarget reports an unresolvable plain-define
// target at its own span, skipping bare names that are
// sibling defines in the same file (stock provenance:
// REA probes 2027-01-02 alias_undef_rhs/alias_generic_broken
// vs the I0P1 sibling-target silence).
func (c *checker) checkDefineTarget(h *ast.DefineTypeDecl) {
	if h.Domain == nil || c.file == nil {
		return
	}
	siblings := map[string]bool{}
	for _, d := range c.file.HeaderDecls {
		if other, ok := d.(*ast.DefineTypeDecl); ok {
			siblings[other.Name.Name] = true
		}
	}
	target := *h.Domain
	var args []ast.DomainType
	if target.Type.Kind == ast.TypeGeneric {
		args = target.Type.Args
	} else {
		args = []ast.DomainType{target}
	}
	for _, arg := range args {
		if arg.Qualifier == "" && siblings[arg.Type.Name] {
			continue
		}
		if _, ok := c.resolveType(arg); !ok {
			c.diagk(RuleSemaUnresolvedName, DiagKindUndefined, arg.Span(), "unresolved name %s", qualifiedTypeName(arg))
		}
	}
}

func (c *checker) checkHeaderDecl(d ast.Decl) {
	c.record(d, Resolved{})
	switch h := d.(type) {
	case *ast.FuncHeaderDecl:
		// Stock: defining a user API (func header) in a
		// project .fcc is unsupported (Error_UserAPIInFCC
		// at the name, REA probe 2027-01-02) — builtin-tier
		// headers never reach this project-only checker.
		// The signature still records so qualified calls
		// bind silently beside the declaration error.
		if c.mod.Origin == OriginProject {
			c.diagk(RuleSemaUserAPIInFCC, DiagKindUserAPIInFCC, h.NameSpan,
				"Defining user APIs in fcc is not currently supported:%s", h.Name)
		}
		c.res.Sigs[h] = c.resolveSignature(h.Sig, h.Async, true)
	case *ast.EventHeaderDecl:
		for _, p := range h.Params {
			c.checkDomainType(p.Type)
		}
	case *ast.TupleDecl:
		if !c.dupDeclNames[h.Name.Type.Name] {
			c.checkDomainType(h.Name)
		}
		if dec, bad := hasElementDecorator(h.Decorators); bad {
			c.diag(RuleSemaUnhandled, dec.Span(), "[element] is only valid on enum declarations")
		}
		for i := range h.Fields {
			c.checkFieldDecl(&h.Fields[i], false)
		}
	case *ast.ComponentDecl:
		if !c.dupDeclNames[h.Name.Type.Name] {
			c.checkDomainType(h.Name)
		}
		if dec, bad := hasElementDecorator(h.Decorators); bad {
			c.diag(RuleSemaUnhandled, dec.Span(), "[element] is only valid on enum declarations")
		}
		// Stock: a partial component without a non-partial
		// base declaration of the same name is undefined
		// (Error_SymbolIdentifierUndefined, probe
		// 2026-12-30); abstract/concrete bases satisfy it.
		// A second partial of a based type in the same
		// file is Error_PartialDuplicate (probe
		// 2026-12-31 pd2; no-base partials keep the
		// undefined path above).
		if h.Modifier == "partial" {
			if c.partialSeen == nil {
				c.partialSeen = map[string]bool{}
			}
			if c.partialSeen[h.Name.Type.Name] && c.componentHasBase(h.Name.Type.Name) {
				c.diagk(RuleSemaDuplicate, DiagKindPartialDuplicate, h.Name.Span(), "Partial definition for '%s' already exists in this file. Each type can only be partialed once per file", h.Name.Type.Name)
			}
			c.partialSeen[h.Name.Type.Name] = true
			if !c.componentHasBase(h.Name.Type.Name) {
				c.diagk(RuleSemaUnresolvedName, DiagKindSymbolIdentifierUndefined, h.Name.Span(), "The identifier is undefined:%s, is the symbol missing?", h.Name.Type.Name)
			}
		}
		for _, dec := range h.Decorators {
			if dec.Kind == ast.DecoratorCombine {
				for _, bt := range dec.Types {
					c.checkDomainType(bt)
				}
			}
		}
		for i := range h.Fields {
			c.checkFieldDecl(&h.Fields[i], false)
		}
	case *ast.EnumDecl:
		if h.Partial {
			c.diagk(RuleSemaEnumDeclInvalid, DiagKindPartialTypeMismatch, h.Name.Span(), "Partial's target type %s does not match the current type", h.Name.Type.Name)
		}
		if !c.dupDeclNames[h.Name.Type.Name] {
			c.checkDomainType(h.Name)
		}
		// Declaration-level decode gate (stock probe
		// 2026-12-30): members must decode to one
		// carrier (bare members vote int), and an
		// [element T] carrier must equal it — stock
		// rejects unused declarations too. Builtin-tier
		// enums never reach this (project headers only).
		if carrier, valid := decodeEnumMembers(h); !valid {
			c.diag(RuleSemaEnumDeclInvalid, h.Name.Span(), "enum %s members do not decode to one carrier", h.Name.Type.Name)
		} else if dec := enumElementDecorator(h); dec != nil {
			if _, ok := c.resolveType(*dec); !ok {
				// An unresolvable [element] type breaks
				// member registration in stock: every
				// member reports SymbolIdentifierUndefined
				// (probe 2026-12-31: [element <shadow
				// define>] enum member B).
				for _, m := range h.Members {
					c.diagk(RuleSemaUnresolvedName, DiagKindSymbolIdentifierUndefined, m.Span_, "The identifier is undefined:%s, is the symbol missing?", m.Name)
				}
			}
			if eh, ok := c.resolveType(*dec); ok {
				// [element entity] carries the entity
				// family handle, invisible to
				// ScalarCarrier; map it explicitly so
				// int members mismatch like stock
				// (Error_EnumElementTypeMismatch,
				// probe 2026-12-30).
				ec, ok := c.reg.ScalarCarrier(eh)
				if !ok && isEntityType(eh) {
					ec, ok = dialect.BuiltinEntity, true
				}
				if ok && ec != carrier {
					c.diag(RuleSemaEnumDeclInvalid, dec.Span(), "enum %s element carrier %v does not match member carrier %v", h.Name.Type.Name, ec, carrier)
				}
			}
		}
		for _, m := range h.Members {
			if m.Value != nil {
				c.checkExpr(m.Value)
			}
		}
		// Integer members must fit int32 storage
		// (dialect.EnumStorageInt32Range): stock crashes
		// in assembly on overflow (probe x2, exit 2);
		// candidate rejects at the declaration instead of
		// emitting a wrapped wire value.
		for i, fact := range decodeEnumMemberValues(h) {
			if n, ok := fact.Value.Int64(); ok && (n < -2147483648 || n > 2147483647) {
				c.diag(RuleSemaEnumDeclInvalid, h.Members[i].Span_, "enum %s member %s value %d outside int32 range", h.Name.Type.Name, fact.Name, n)
			}
		}
	case *ast.AliasDecl:
		c.checkAliasExpr(h.Type)
	case *ast.DefineTypeDecl:
		// Stock never registers plain project defines:
		// each reports IdentifierUndefined naming itself
		// at its declaration (probes 2026-12-31, used or
		// not); builtin defines arrive via metadata and
		// never reach this project-header check. The
		// target domain is checked only for names that
		// are not sibling defines in the same file
		// (targets naming sibling defines are silent,
		// probe I0P1 spans; REA probes 2027-01-02:
		// undefined bare/generic targets report at the
		// target span beside the keyword diag).
		if c.mod.Origin == OriginProject {
			c.diagk(RuleSemaUnresolvedName, DiagKindUndefined, defineKeywordSpan(h), "unresolved name %s", h.Name.Name)
			c.checkDefineTarget(h)
			break
		}
		if !c.dupDeclNames[h.Name.Name] {
			c.checkDomainType(ast.DomainType{Type: h.Name})
		}
		if h.Domain != nil {
			c.checkDomainType(*h.Domain)
		}
	case *ast.DefineFuncPointDecl:
		if !c.dupDeclNames[h.Name.Name] {
			c.checkDomainType(ast.DomainType{Type: h.Name})
		}
		c.res.Sigs[h] = c.resolveSignature(h.Sig, h.Async, false)
	case *ast.DeclareGraphDecl:
		for _, m := range h.Body {
			switch mm := m.(type) {
			case *ast.DeclarePropDecl:
				c.checkDomainType(mm.Type)
			case *ast.DeclareFuncDecl:
				c.res.Sigs[mm] = c.resolveSignature(mm.Sig, mm.Async, true)
			default:
				c.diag(RuleSemaUnhandled, m.Span(), "unhandled %s", humanConstruct(m))
			}
		}
	case *ast.GraphDecl:
		c.checkGraph(h)
	default:
		c.diag(RuleSemaUnhandled, d.Span(), "unhandled %s", humanConstruct(d))
	}
}
