package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// resolveType resolves a type position in the current module
// via ResolveTypeFull (registry-owned fallback: graph names
// as generic arguments, entity<Other>) and records the span
// for lower.
func (c *checker) resolveType(dt ast.DomainType) (TypeHandle, bool) {
	h, ok := c.reg.resolveTypeFull(c.mod, dt)
	if !ok {
		return TypeHandle{}, false
	}
	c.recordTypeSpan(dt, h)
	return h, true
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
	if h.Valid() {
		c.res.TypeOrder = append(c.res.TypeOrder, h)
	}
}

func (c *checker) checkDomainType(dt ast.DomainType) {
	if _, ok := c.resolveType(dt); !ok {
		c.diag(RuleSemaTypeUnknown, dt.Span(), "unknown type %s", dt.Type.Name)
	}
}

// diagGenericArgFailures emits one TypeUnknown diag per
// unresolvable top-level generic argument of dt. In type
// positions stock pairs the arg-token diag with the
// whole-type diag (each pass; the Bag dedupes stock's
// second pass here, so the distinct set emits once —
// probes 2026-12-31 u5f/f1/f3).
func (c *checker) diagGenericArgFailures(dt ast.DomainType) {
	if dt.Type.Kind != ast.TypeGeneric {
		return
	}
	for _, a := range dt.Type.Args {
		if _, ok := c.resolveType(a); !ok {
			c.diag(RuleSemaTypeUnknown, a.Span(), "unknown generic argument type %s", qualifiedTypeName(a))
		}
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
		c.diag(RuleSemaUnhandled, e.Span(), "unhandled %s", humanConstruct(e))
	}
}

// enumItemCastValue builds the enum-item operand form for
// an enum handle: carrier facts come from the item's base
// (entity-family bases read as the entity carrier).
func enumItemCastValue(item ResolvedEnumItem, t TypeHandle) CastValue {
	base, hasBase := scalarCarrierOf(item.Base)
	if !hasBase && isEntityType(item.Base) {
		base, hasBase = dialect.BuiltinEntity, true
	}
	return EnumItemValue(t, base, hasBase, hasBase && base == dialect.BuiltinString, item.Enum.Module.Origin == OriginEditor)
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
		msg, kind := platformMessage(v)
		c.diagk(RuleSemaPlatform, kind, span, "%s", msg)
	}
}
