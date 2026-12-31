package sema

import (
	"strings"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

func (c *checker) checkLiteral(v *ast.LiteralExpr, expected *TypeHandle) CastValue {
	if v.Kind == ast.LitNil {
		c.record(v, Resolved{})
		return NilCastValue()
	}
	// Stock cannot compile rune literals anywhere
	// (Error_UncompilableValue, probes 2026-12-30: decl,
	// return, object, collection element/key and even enum
	// members). Diagnose but keep the string carrier so
	// checking continues without cascading mismatches.
	if v.Kind == ast.LitRune {
		c.diagk(RuleSemaOperandInvalid, DiagKindUncompilable, v.Span(), "uncompilable rune literal")
	}
	carrier := literalCarrier(v.Kind)
	t := ScalarType(carrier)
	// bindExpectedType: an int/float literal under a
	// BigFloat expectation classifies as BigFloat.
	if expected != nil && expected.Valid() {
		if car, ok := c.reg.ScalarCarrier(*expected); ok && car == dialect.BuiltinBigFloat {
			if v.Kind == ast.LitInt || v.Kind == ast.LitFloat {
				t = ScalarType(dialect.BuiltinBigFloat)
			}
		}
	}
	c.recordType(v, t)
	return LiteralValue(t, v.Value)
}

func (c *checker) checkVectorLit(v *ast.VectorLitExpr) TypeHandle {
	carrier, ok := dialect.CarrierByName(v.Head)
	var t TypeHandle
	if ok {
		t = ScalarType(carrier.Type)
	} else {
		c.diag(RuleSemaTypeUnknown, v.Span(), "unknown vector head %s", v.Head)
	}
	var vals []CastValue
	for _, e := range v.Elems {
		vals = append(vals, c.checkExprFull(e))
	}
	if t.Valid() {
		if !c.reg.vectorLiteralOK(t, vals) {
			names := make([]string, 0, len(vals))
			for _, cv := range vals {
				names = append(names, c.typeNameOf(cv))
			}
			c.diagk(RuleSemaOperandInvalid, DiagKindVectorLiteral, v.Span(), "vector literal invalid: %s components must be numeric (%s)", v.Head, strings.Join(names, ", "))
		}
	}
	c.recordType(v, t)
	return t
}

func (c *checker) checkListLit(v *ast.ListLitExpr, expected *TypeHandle) TypeHandle {
	var declared TypeHandle
	hasDeclared := false
	var elemExp *TypeHandle
	if v.Type != nil {
		h, ok := c.resolveType(*v.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, v.Type.Span(), "unknown list type %s", v.Type.Type.Name)
		} else {
			declared, hasDeclared = h, true
		}
	}
	ctx := declared
	if !hasDeclared && expected != nil {
		ctx = *expected
	}
	if ctx.Valid() {
		if _, _, elem, ok := c.reg.decompose(ctx); ok {
			e := elem
			elemExp = &e
		}
	}
	var vals []CastValue
	for _, e := range v.Elems {
		if elemExp != nil {
			vals = append(vals, c.checkExprExpectedFull(e, *elemExp))
		} else {
			vals = append(vals, c.checkExprFull(e))
		}
	}
	var result TypeHandle
	if hasDeclared {
		result = declared
	} else if expected != nil && expected.Valid() {
		if r, ok := c.reg.listLiteralResult(*expected, vals); ok {
			result = r
		} else {
			c.diagk(RuleSemaOperandInvalid, DiagKindListLiteral, v.Span(), "list literal does not fit expected type %s", c.typeName(*expected))
			result = *expected
		}
	} else {
		// Bare-brace literal with no declared or expected
		// type: stock rejects (Error_GenericMissTypeDecl,
		// probe 2026-12-30). Keep the synthesized result so
		// downstream checks stay quiet.
		c.diag(RuleSemaBareCollection, v.Span(), "bare list literal needs a type constraint")
		if len(vals) > 0 && vals[0].Type.Valid() {
			result = ListType(vals[0].Type)
		} else {
			result = ListType(ScalarType(dialect.BuiltinObject))
		}
	}
	c.recordType(v, result)
	return result
}

func (c *checker) checkMapLit(v *ast.MapLitExpr, expected *TypeHandle) TypeHandle {
	var declared TypeHandle
	hasDeclared := false
	if v.Type != nil {
		h, ok := c.resolveType(*v.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, v.Type.Span(), "unknown map type %s", v.Type.Type.Name)
		} else {
			declared, hasDeclared = h, true
		}
	}
	ctx := declared
	if !hasDeclared && expected != nil {
		ctx = *expected
	}
	var keyExp, elemExp *TypeHandle
	if ctx.Valid() {
		if _, key, elem, ok := c.reg.decompose(ctx); ok {
			k, e := key, elem
			keyExp, elemExp = &k, &e
		}
	}
	var entries [][2]CastValue
	for _, it := range v.Items {
		var kv, vv CastValue
		if keyExp != nil {
			kv = c.checkExprExpectedFull(it.Key, *keyExp)
		} else {
			kv = c.checkExprFull(it.Key)
		}
		if elemExp != nil {
			vv = c.checkExprExpectedFull(it.Value, *elemExp)
		} else {
			vv = c.checkExprFull(it.Value)
		}
		entries = append(entries, [2]CastValue{kv, vv})
	}
	var result TypeHandle
	if hasDeclared {
		result = declared
	} else if expected != nil && expected.Valid() {
		if r, ok := c.reg.mapLiteralResult(*expected, entries); ok {
			result = r
		} else {
			c.diagk(RuleSemaOperandInvalid, DiagKindMapLiteral, v.Span(), "map literal does not fit expected type %s", c.typeName(*expected))
			result = *expected
		}
	} else {
		c.diag(RuleSemaBareCollection, v.Span(), "bare map literal needs a type constraint")
		if len(entries) > 0 && entries[0][0].Type.Valid() && entries[0][1].Type.Valid() {
			result = MapType(entries[0][0].Type, entries[0][1].Type)
		} else {
			result = MapType(ScalarType(dialect.BuiltinObject), ScalarType(dialect.BuiltinObject))
		}
	}
	c.recordType(v, result)
	return result
}

func (c *checker) checkTupleLit(v *ast.TupleLitExpr, expected *TypeHandle) TypeHandle {
	var target TypeHandle
	// An expected non-tuple type (e.g. object parameter of a
	// builtin collection func) does not retarget the literal:
	// the headed form keeps its declaration type.
	if expected != nil && expected.Valid() {
		if id, isNamed := namedTarget(*expected); isNamed && id.Kind == KindTuple {
			target = *expected
		}
	}
	if !target.Valid() && v.Name != "" {
		h, ok := c.resolveType(ast.DomainType{
			Qualifier: v.Qualifier,
			Type:      ast.TypeRef{Kind: ast.TypeNamed, Name: v.Name},
		})
		if !ok {
			c.diag(RuleSemaTypeUnknown, v.Span(), "unknown tuple type %s", v.Name)
		} else {
			target = h
		}
	}
	// Fields are always named (the parser produces no
	// positional tuple fields); unnamed literals take their
	// target type from expected above.
	var overrides []NamedValue
	for _, f := range v.Fields {
		var ft TypeHandle
		hasFT := false
		if target.Valid() && f.Name != "" {
			if h, _, ok := c.reg.tupleFieldType(target, f.Name); ok {
				ft, hasFT = h, true
			}
		}
		var fv CastValue
		if hasFT {
			fv = c.checkExprExpectedFull(f.Value, ft)
		} else {
			fv = c.checkExprFull(f.Value)
		}
		if f.Name == "" {
			c.diagk(RuleSemaOperandInvalid, DiagKindTupleField, f.Value.Span(), "tuple literal field without a name")
			continue
		}
		overrides = append(overrides, NamedValue{Name: f.Name, Value: fv})
	}
	if target.Valid() {
		if _, ok := c.reg.tupleLiteralPlan(target, overrides); !ok {
			if id, isNamed := namedTarget(target); isNamed && id.Kind == KindEnum {
				// Stock treats an enum head in literal
				// position as an unsupported feature
				// naming the enum.
				c.diagk(RuleSemaOperandInvalid, DiagKindCastNotSupport, v.Span(), "Features not yet supported by the compiler:%s", id.Name)
			} else {
				c.diagk(RuleSemaOperandInvalid, DiagKindTuplePlan, v.Span(), "tuple literal plan rejected for %s", c.typeName(target))
			}
		}
	}
	c.recordType(v, target)
	return target
}

func (c *checker) checkIdentLiteral(v *ast.IdentLiteralExpr) CastValue {
	c.checkDomainType(v.Type)
	t, ok := c.resolveType(v.Type)
	if !ok {
		c.record(v, Resolved{})
		return RuntimeValue(TypeHandle{})
	}
	if id, isNamed := namedTarget(t); isNamed && id.Kind == KindEnum {
		if item, ok2 := c.resolveEnumItem(v.Type.Type.Name, v.Name, c.localShadowed(v.Type.Type.Name)); ok2 {
			// Element-enum facts recorded in resolveEnumItem.
			c.record(v, Resolved{Ref: NewEnumValueRef(item.Enum, v.Name, item.Base, item.Value, v.Type.Qualifier != ""), HasRef: true, Type: t, HasType: true})
			return enumItemCastValue(item, t)
		}
		c.diagk(RuleSemaUnresolvedName, DiagKindUndefinedDomain, v.Span(), "enum %s has no member %s", v.Type.Type.Name, v.Name)
	}
	c.recordType(v, t)
	return RuntimeValue(t)
}
