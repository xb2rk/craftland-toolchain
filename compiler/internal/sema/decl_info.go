package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// DeclInfo is the normalized per-symbol fact row computed
// once at Build, after imports resolve and the decl index
// exists. Consumers read facts from here instead of
// re-switching on the AST decl and re-resolving signature,
// field, enum, tuple, graph, and component-base types on
// every call. The slice is parallel to Registry.symbols and
// is built by buildDeclInfo; a nil row set (hand-assembled
// registries in tests) simply reports no facts.
type DeclInfo struct {
	// Candidate is the precomputed callable candidate for
	// func/func-header/declare-func/funcpoint decls.
	Candidate    Candidate
	HasCandidate bool
	// Static/Platform describe graph and callable decls.
	Static   bool
	Platform Platform
	// Deprecated/Preview precompute the [deprecated] /
	// [preview] custom decorators for stock's use-site
	// warnings (CheckCustomDecorator in stock).
	Deprecated bool
	Preview    bool
	// GraphDecl/DeclareGraphDecl/DeclareFunc mark the
	// concrete AST decl forms whose Static/platform facts
	// consumers read without re-asserting the decl node.
	GraphDecl        bool
	DeclareGraphDecl bool
	DeclareFunc      bool
	// Fields holds member field facts in declaration order
	// for graph, declare-graph, component, and tuple owners.
	Fields []DeclFieldFact
	// Bases holds resolved [combine ...] component bases.
	Bases []TypeHandle
	// HasNonPartialBase marks a non-partial component part
	// (the componentHasBase query reads it over same-named
	// entries only).
	HasNonPartialBase bool
	// EnumBase is the resolved enum storage base handle.
	EnumBase    TypeHandle
	HasEnumBase bool
	// EnumElementType is the resolved [element T] target
	// (invalid when absent or unresolvable).
	EnumElementType     TypeHandle
	EnumElementIsDefine bool
	Accepts             []TypeHandle
	// DefineTypeDecl facts: IsDefine marks the decl form;
	// DefineTarget is the domain resolved at Build (invalid
	// when absent or unresolvable); DefineBareName is the
	// bare-named domain name for define-chain walks (""
	// otherwise); DefineNotNull precomputes [notnull].
	IsDefine       bool
	DefineTarget   TypeHandle
	DefineBareName string
	DefineNotNull  bool
	// AliasDecl facts: AliasExpr is the declared alias
	// expression (consumers evaluate it structurally);
	// AliasLeaf is the precomputed single-leaf target
	// (invalid for binary aliases or unresolvable leaves).
	AliasExpr ast.AliasExpr
	AliasLeaf TypeHandle
	// EnumDecl decode facts: EnumCarrier is the voted
	// member carrier (0 when members do not decode to one
	// carrier); EnumAnyLiteral reports any declared member
	// literal; EnumHasElement reports an [element T]
	// decorator; EnumMembers carries per-member decoded
	// values in declaration order.
	EnumCarrier    dialect.BuiltinType
	EnumAnyLiteral bool
	EnumHasElement bool
	EnumMembers    []EnumMemberFact
}

// DeclFieldFact is one declared member field's precomputed
// facts: resolved type (under the owner kind's resolution
// mode), readonly/platform decorators, and the default
// expression where the decl carries one.
type DeclFieldFact struct {
	Name     string
	Type     TypeHandle
	HasType  bool
	Readonly bool
	Platform Platform
	// Deprecated/Preview precompute the field's own
	// [deprecated] / [preview] decorators (stock warns at
	// component/script field access, not at type use).
	Deprecated bool
	Preview    bool
	Default    ast.Expr
	Decl       *ast.FieldDecl
}

// hasCustomDecorator reports a [name] custom decorator.
func hasCustomDecorator(decs []ast.Decorator, name string) bool {
	for _, d := range decs {
		if d.Kind == ast.DecoratorCustom && d.Name == name {
			return true
		}
	}
	return false
}

// declDecorators extracts the decorator list of every decl
// form that carries one (nil for forms without).
func declDecorators(decl ast.Node) []ast.Decorator {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		return d.Decorators
	case *ast.FuncHeaderDecl:
		return d.Decorators
	case *ast.GraphDecl:
		return d.Decorators
	case *ast.ComponentDecl:
		return d.Decorators
	case *ast.TupleDecl:
		return d.Decorators
	case *ast.EnumDecl:
		return d.Decorators
	case *ast.DefineTypeDecl:
		return d.Decorators
	case *ast.FieldDecl:
		return d.Decorators
	case *ast.AliasDecl:
		return d.Decorators
	case *ast.DeclareGraphDecl:
		return d.Decorators
	}
	return nil
}

// infoOf returns the DeclInfo row for id (first index wins,
// matching declOf).
func (r *Registry) infoOf(id SymbolID) (DeclInfo, bool) {
	if r.declIndex == nil || len(r.declInfos) != len(r.symbols) {
		return DeclInfo{}, false
	}
	idx, ok := r.declIndex[id]
	if !ok || idx < 0 || idx >= len(r.declInfos) {
		return DeclInfo{}, false
	}
	return r.declInfos[idx], true
}

// buildDeclInfo computes every symbol's DeclInfo row and
// the aggregate component-base index. It runs at the end of
// Build, after imports resolve, split decls merge, and the
// decl index exists, so type resolution here follows exactly
// the modes the former per-call consumers used.
func (r *Registry) buildDeclInfo() {
	r.declInfos = make([]DeclInfo, len(r.symbols))
	r.compBases = map[string][]TypeHandle{}
	for i := range r.symbols {
		sym := &r.symbols[i]
		info := r.computeDeclInfo(sym.ID, sym.Decl)
		r.declInfos[i] = info
		if sym.ID.Kind == KindComponent {
			r.compBases[sym.ID.Name] = append(r.compBases[sym.ID.Name], info.Bases...)
		}
	}
}

func (r *Registry) computeDeclInfo(id SymbolID, decl ast.Node) DeclInfo {
	var info DeclInfo
	decs := declDecorators(decl)
	info.Deprecated = hasCustomDecorator(decs, "deprecated")
	info.Preview = hasCustomDecorator(decs, "preview")
	switch d := decl.(type) {
	case *ast.FuncDecl:
		info.Candidate, info.HasCandidate = r.buildCandidate(id, d.Sig, d.Async, PlatformFromDecorators(d.Decorators))
		info.Platform = PlatformFromDecorators(d.Decorators)
	case *ast.FuncHeaderDecl:
		info.Candidate, info.HasCandidate = r.buildCandidate(id, d.Sig, d.Async, PlatformFromDecorators(d.Decorators))
		info.Platform = PlatformFromDecorators(d.Decorators)
	case *ast.DeclareFuncDecl:
		info.DeclareFunc = true
		info.Candidate, info.HasCandidate = r.buildCandidate(id, d.Sig, d.Async, PlatformAny)
	case *ast.DefineFuncPointDecl:
		info.Candidate, info.HasCandidate = r.buildCandidate(id, d.Sig, d.Async, PlatformAny)
	case *ast.GraphDecl:
		info.GraphDecl = true
		info.Static = d.Static
		info.Platform = GraphPlatform(d.Decorators)
		for _, m := range d.Body {
			fd, ok := m.(*ast.FieldDecl)
			if !ok {
				continue
			}
			info.Fields = append(info.Fields, r.fieldFact(id.Module, fd, false))
		}
	case *ast.DeclareGraphDecl:
		info.DeclareGraphDecl = true
		info.Static = d.Static
		for _, m := range d.Body {
			p, ok := m.(*ast.DeclarePropDecl)
			if !ok {
				continue
			}
			fact := DeclFieldFact{Name: p.Name}
			if h, ok := r.resolveType(id.Module, p.Type); ok {
				fact.Type, fact.HasType = h, true
			}
			info.Fields = append(info.Fields, fact)
		}
	case *ast.ComponentDecl:
		info.Platform = PlatformFromDecorators(d.Decorators)
		info.HasNonPartialBase = d.Modifier != "partial"
		for i := range d.Fields {
			info.Fields = append(info.Fields, r.fieldFact(id.Module, &d.Fields[i], true))
		}
		for _, dec := range d.Decorators {
			if dec.Kind != ast.DecoratorCombine {
				continue
			}
			for _, bt := range dec.Types {
				if h, ok := r.resolveType(id.Module, bt); ok {
					info.Bases = append(info.Bases, h)
				}
			}
		}
	case *ast.TupleDecl:
		for i := range d.Fields {
			info.Fields = append(info.Fields, r.fieldFact(id.Module, &d.Fields[i], false))
		}
	case *ast.EnumDecl:
		if base, ok := r.enumBaseHandle(d, id.Module); ok {
			info.EnumBase, info.HasEnumBase = base, true
		}
		if dec := enumElementDecorator(d); dec != nil {
			info.EnumHasElement = true
			if h, ok := r.resolveType(id.Module, *dec); ok {
				info.EnumElementType = h
				_, info.EnumElementIsDefine = h.Payload.(*NamedTypePayload)
			}
		}
		info.EnumCarrier, _ = decodeEnumMembers(d)
		for _, m := range d.Members {
			if m.Value != nil {
				info.EnumAnyLiteral = true
				break
			}
		}
		info.EnumMembers = decodeEnumMemberValues(d)
		info.Accepts = r.acceptTypes(id.Module, d.Decorators)
	case *ast.AliasDecl:
		info.AliasExpr = d.Type
		if leaf, ok := r.aliasLeafHandleExpr(d.Type, id.Module); ok {
			info.AliasLeaf = leaf
		}
	case *ast.DefineTypeDecl:
		info.IsDefine = true
		info.DefineNotNull = hasNotNull(d.Decorators)
		if d.Domain != nil {
			if h, ok := r.resolveTypeFull(id.Module, *d.Domain); ok {
				info.DefineTarget = h
			}
			if d.Domain.Qualifier == "" && d.Domain.Type.Kind == ast.TypeNamed {
				info.DefineBareName = d.Domain.Type.Name
			}
		}
		info.Accepts = r.acceptTypes(id.Module, d.Decorators)
	case *ast.FieldDecl:
		info.Platform = PlatformFromDecorators(d.Decorators)
	}
	return info
}

// fieldFact resolves one field decl's type. full selects the
// resolveTypeFull mode component fields use through fieldOf;
// graph and tuple fields resolve plainly.
func (r *Registry) fieldFact(from Module, fd *ast.FieldDecl, full bool) DeclFieldFact {
	fact := DeclFieldFact{
		Name: fd.Name, Readonly: fieldIsReadonly(fd),
		Platform:   PlatformFromDecorators(fd.Decorators),
		Deprecated: hasCustomDecorator(fd.Decorators, "deprecated"),
		Preview:    hasCustomDecorator(fd.Decorators, "preview"),
		Default:    fd.Init, Decl: fd,
	}
	if fd.Type != nil {
		var h TypeHandle
		var ok bool
		if full {
			h, ok = r.resolveTypeFull(from, *fd.Type)
		} else {
			h, ok = r.resolveType(from, *fd.Type)
		}
		if ok {
			fact.Type, fact.HasType = h, true
		}
	}
	return fact
}

// acceptTypes resolves the [accept T] decorator types of a
// builtin enum/define decl, skipping unresolvable spellings
// exactly as acceptsValue did per call.
func (r *Registry) acceptTypes(from Module, decs []ast.Decorator) []TypeHandle {
	var out []TypeHandle
	for _, dec := range decs {
		if dec.Kind != ast.DecoratorAccept {
			continue
		}
		for _, dt := range dec.Types {
			if h, ok := r.resolveType(from, dt); ok {
				out = append(out, h)
			}
		}
	}
	return out
}

// buildCandidate resolves one callable signature into a
// Candidate. Parameter/result types resolve from the
// declaration's module; HasDefault is set only for basicLit
// defaults (GRAMMAR §6.3), so non-literal defaults fail to
// fill during matching, as in stock.
//
// Broken signature types truncate like stock (REA probes
// 2027-01-02): the parameter list ends at the first param
// whose type does not resolve (calls then arity-mismatch
// against the truncated list), and an unresolvable result
// drops to no-result. The declaration itself already
// diagnosed the broken types in the checker pass.
func (r *Registry) buildCandidate(target SymbolID, sig ast.Signature, async bool, platform Platform) (Candidate, bool) {
	from := target.Module
	cand := Candidate{Target: target, HasTarget: true, Module: target.Module.Path, Async: async, Platform: platform}
	for _, p := range sig.Params {
		h, ok := r.resolveType(from, p.Type)
		if !ok {
			break
		}
		cand.Params = append(cand.Params, CallParam{
			Type: h, Out: p.Out, HasDefault: isBasicLitDefault(p.Default),
		})
	}
	if sig.Result != nil {
		if h, ok := r.resolveType(from, *sig.Result); ok {
			cand.Result, cand.HasResult = h, true
		}
	}
	return cand, true
}
