package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// resolvePostfixArg resolves one generic-postfix argument
// (expr<Arg>): graph projections bind first — an import alias
// or same-module graph name wins over a same-named prelude
// type (stock probe P9: thisEntity<Bag> reads the aliased
// graph's fields even though a builtin component Bag exists;
// typid.go entityInnerSource graphImport loop). Plain type
// resolution is the fallback for component/tuple arguments.
func (c *checker) resolvePostfixArg(a ast.DomainType) (TypeHandle, bool) {
	if h, ok := c.reg.resolveGraphTypeArg(c.mod, a); ok {
		c.recordTypeSpan(a, h)
		return h, true
	}
	return c.resolveType(a)
}

func (c *checker) checkGenericPostfix(v *ast.GenericPostfixExpr) TypeHandle {
	objT := c.checkExpr(v.Object)
	var argTypes []TypeHandle
	for _, a := range v.Args {
		h, ok := c.resolvePostfixArg(a)
		if !ok {
			c.diag(RuleSemaTypeUnknown, a.Span(), "unknown generic argument type")
			argTypes = append(argTypes, TypeHandle{})
		} else {
			argTypes = append(argTypes, h)
		}
	}
	// entity<T> retarget: bare entity or entity<U> receiver
	// with one argument denotes entity<T>.
	if len(argTypes) == 1 && argTypes[0].Valid() {
		if isEntityType(objT) {
			t := GenericType(dialect.FamilyEntity, argTypes)
			c.recordType(v, t)
			return t
		}
		if !objT.Valid() {
			// Unknown receiver: both still denote the
			// entity view of the argument (expr<Arg> form).
			t := GenericType(dialect.FamilyEntity, argTypes)
			c.recordType(v, t)
			return t
		}
	}
	c.recordType(v, objT)
	return objT
}
