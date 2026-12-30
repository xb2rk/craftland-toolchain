package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// resolveType resolves a type position in the current module,
// with one checker-level addition over ResolveType: graph
// names as generic arguments (entity<Other>): the named-type
// attempts deliberately exclude KindGraph (graphs are not
// value types), but postfix projections name them in type
// position; resolve the visible graph. (Bare `entity`
// resolves in ResolveType itself since Phase 7.)
func (c *checker) resolveType(dt ast.DomainType) (TypeHandle, bool) {
	if h, ok := c.reg.ResolveType(c.mod, dt); ok {
		c.recordTypeSpan(dt, h)
		return h, true
	}
	if dt.Qualifier == "" && dt.Type.Kind == ast.TypeNamed {
		// Alias-to-module resolution first (V1 graphImport):
		// the alias need not equal the graph name.
		if h, ok := c.reg.resolveGraphTypeArg(c.mod, dt); ok {
			c.recordTypeSpan(dt, h)
			return h, true
		}
		for _, origin := range [3]Origin{OriginProject, OriginEditor, OriginBuiltin} {
			res := c.reg.Resolve(c.mod, origin, KindGraph, dt.Type.Name, origin != OriginProject)
			if res.Status == LookupFound {
				h := NamedType(res.Symbol.ID)
				c.recordTypeSpan(dt, h)
				return h, true
			}
		}
	}
	return TypeHandle{}, false
}

// recordTypeSpan stores a resolved type position for lower.
// Synthesized DomainTypes carry the zero span and are skipped:
// they have no source occurrence to key on.
func (c *checker) recordTypeSpan(dt ast.DomainType, h TypeHandle) {
	span := dt.Span()
	if span == (contract.Span{}) {
		return
	}
	if c.res.TypesBySpan == nil {
		c.res.TypesBySpan = map[contract.Span]TypeHandle{}
	}
	c.res.TypesBySpan[span] = h
}

func (c *checker) checkDomainType(dt ast.DomainType) {
	if _, ok := c.resolveType(dt); !ok {
		c.diag(RuleSemaTypeUnknown, dt.Span(), "unknown type %s", dt.Type.Name)
	}
}

func (c *checker) checkAliasExpr(e ast.AliasExpr) {
	switch a := e.(type) {
	case *ast.AliasTypeExpr:
		c.checkDomainType(a.Type)
	case *ast.AliasParenExpr:
		c.checkAliasExpr(a.Inner)
	case *ast.AliasBinaryExpr:
		c.checkAliasExpr(a.Left)
		c.checkAliasExpr(a.Right)
	case nil:
		return
	default:
		c.diag(RuleSemaUnhandled, e.Span(), "unhandled alias expr %T", e)
	}
}

// valueOf classifies a checked node as a cast operand: literal
// text for basic literals, enum form for resolved enum items,
// nil for the nil literal, runtime otherwise. This is the one
// place operand shapes are classified for the pure cores.
func (c *checker) valueOf(e ast.Expr) CastValue {
	r, ok := c.res.ByNode[e]
	if lit, isLit := e.(*ast.LiteralExpr); isLit && lit.Kind == ast.LitNil {
		return NilCastValue()
	}
	if !ok || !r.HasType {
		if lit, isLit := e.(*ast.LiteralExpr); isLit && lit.Kind == ast.LitNil {
			return NilCastValue()
		}
		return RuntimeValue(TypeHandle{})
	}
	if r.HasRef && r.Ref.Kind == RefEnumValue {
		if p, ok2 := r.Ref.Payload.(*EnumValueRefPayload); ok2 {
			base, hasBase := scalarCarrierOf(p.Base)
			if !hasBase && isEntityType(p.Base) {
				// [element entity] enums: the base is the
				// entity family (generic handle), which
				// scalarCarrierOf cannot see.
				base, hasBase = dialect.BuiltinEntity, true
			}
			return EnumItemValue(r.Type, base, hasBase, hasBase && base == dialect.BuiltinString, p.Enum.Origin == OriginEditor)
		}
	}
	if lit, isLit := e.(*ast.LiteralExpr); isLit {
		return LiteralValue(r.Type, lit.Value)
	}
	if r.HasRef && r.Ref.Kind == RefCall {
		if p, ok2 := r.Ref.Payload.(*CallRefPayload); ok2 && p.HasTarget {
			// Fresh-call identity for the constructor rule
			// (V1 value.Call.Target).
			return CastValue{Type: r.Type, Form: ValueForm{
				Kind: FormRuntime, CtorTarget: p.Target, HasCtor: true,
			}}
		}
	}
	return RuntimeValue(r.Type)
}

// literalCarrier maps an atomic literal kind to its carrier
// handle. The kind→class step is lexer vocabulary owned here
// (rune literals classify as int, imaginary as float, per
// GRAMMAR §10.2); the class→carrier step is the dialect row
// fact (CarrierByPrimitiveLiteral), never a second switch.
func literalCarrier(k ast.LiteralKind) dialect.BuiltinType {
	var class dialect.LiteralClass
	switch k {
	case ast.LitInt, ast.LitRune:
		class = dialect.LiteralInt
	case ast.LitFloat, ast.LitImag:
		class = dialect.LiteralFloat
	case ast.LitString:
		class = dialect.LiteralString
	case ast.LitBool:
		class = dialect.LiteralBool
	case ast.LitColor:
		class = dialect.LiteralColor
	default:
		return dialect.BuiltinUnknown
	}
	row, ok := dialect.CarrierByPrimitiveLiteral(class)
	if !ok {
		return dialect.BuiltinUnknown
	}
	return row.Type
}

func (c *checker) asyncContext() bool {
	if len(c.rets) == 0 {
		return false
	}
	return c.rets[len(c.rets)-1].async
}

func (c *checker) platformDiag(platform Platform, point PlatformPoint, name string, span contract.Span) {
	if v := c.gate.Check(platform, point, name); v != nil {
		c.diag(RuleSemaPlatform, span, "platform violation %s", v.Code)
	}
}

// namedTarget returns the SymbolID when h is a named type.
func namedTarget(h TypeHandle) (SymbolID, bool) {
	if h.Class != TypeNamed {
		return SymbolID{}, false
	}
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok {
		return SymbolID{}, false
	}
	return p.Target, true
}
