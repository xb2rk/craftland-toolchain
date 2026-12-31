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
		c.diagUncompilable(v.Span(), "uncompilable rune literal")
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
	// Representability is decided here, once, from the
	// frontend-parsed value (dialect.LiteralValue): a
	// spelling its target carrier cannot represent is
	// Error_UncompilableValue at bind (probes I4P6/I4P7/
	// I4P9/I4P11/I4P13/I4P18), never an emit-stage cascade.
	// The literal keeps its classified type so downstream
	// checks do not pile mismatches onto it.
	if v.Kind != ast.LitRune {
		car := carrier
		if expected != nil && expected.Valid() {
			if ec, ok := c.reg.ScalarCarrier(*expected); ok {
				car = ec
			}
		}
		if v.Value.UncompilableFor(car) {
			c.diagUncompilable(v.Span(), "uncompilable literal")
		}
	}
	c.recordType(v, t)
	return LiteralValue(t, v.Value)
}

// quaternionHasVariable reports whether any component of
// a Quaternion literal is not a constant-valued literal
// (sign-folded literals count as constants).
func quaternionHasVariable(v *ast.VectorLitExpr) bool {
	for _, e := range v.Elems {
		if !isConstantComponent(e) {
			return true
		}
	}
	return false
}

func isConstantComponent(e ast.Expr) bool {
	switch t := e.(type) {
	case *ast.LiteralExpr:
		return true
	case *ast.UnaryExpr:
		if t.Op == ast.OpNeg {
			return isConstantComponent(t.Value)
		}
	}
	return false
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
	if t.Valid() && carrier.Type == dialect.BuiltinQuaternion && quaternionHasVariable(v) {
		// Stock: Quaternion literals take constant
		// components only (Error_QuaternionLiteralsWithVariable,
		// probe 2026-12-31); Vector2/Vector3 accept variables.
		c.diagk(RuleSemaOperandInvalid, DiagKindQuaternionVar, v.Span(), "Quaternion literals with variables are not supported, please use a constant value or use math API to calculate")
	} else if t.Valid() {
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
		var val CastValue
		if elemExp != nil {
			val = c.checkExprExpectedFull(e, *elemExp)
		} else {
			val = c.checkExprFull(e)
		}
		vals = append(vals, val)
		// Declared List<T>: stock validates each element
		// against T in container mode and reports
		// GenericMissmatch at the element (probes
		// v1carrier_DifferentEnum/ScalarWidth/Sibling).
		if hasDeclared && elemExp != nil && val.Type.Valid() &&
			!c.reg.compatibleValue(*elemExp, val, AssignCompat(true)) {
			c.diagk(RuleSemaOperandInvalid, DiagKindGenericMismatch, e.Span(), "list element does not fit %s", c.typeName(*elemExp))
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
		// Declared Map<K,V>: keys and values validate
		// against K/V in container mode (stock
		// GenericMissmatch at the offending part).
		if hasDeclared {
			if keyExp != nil && kv.Type.Valid() &&
				!c.reg.compatibleValue(*keyExp, kv, AssignCompat(true)) {
				c.diagk(RuleSemaOperandInvalid, DiagKindGenericMismatch, it.Key.Span(), "map key does not fit %s", c.typeName(*keyExp))
			}
			if elemExp != nil && vv.Type.Valid() &&
				!c.reg.compatibleValue(*elemExp, vv, AssignCompat(true)) {
				c.diagk(RuleSemaOperandInvalid, DiagKindGenericMismatch, it.Value.Span(), "map value does not fit %s", c.typeName(*elemExp))
			}
		}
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
			c.diagk(RuleSemaTypeUnknown, DiagKindTupleTypeUndefined, v.Span(), "unknown tuple type %s", v.Name)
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
		overrides = append(overrides, NamedValue{Name: f.Name, NameSpan: f.Span_, ValueSpan: f.Value.Span(), Value: fv})
	}
	if target.Valid() {
		if _, rej := c.reg.tupleLiteralPlan(target, overrides); rej.Kind != tuplePlanOK {
			if id, isNamed := namedTarget(target); isNamed && id.Kind == KindEnum {
				// Stock treats an enum head in literal
				// position as an unsupported feature
				// naming the enum.
				c.diagk(RuleSemaOperandInvalid, DiagKindCastNotSupport, v.Span(), "Features not yet supported by the compiler:%s", id.Name)
			} else {
				tupleName := c.typeName(target)
				if id, isNamed := namedTarget(target); isNamed {
					tupleName = id.Name
				}
				switch rej.Kind {
				case tuplePlanDuplicate:
					c.diagk(RuleSemaOperandInvalid, DiagKindTupleFieldDup, rej.NameSpan, "Tuple field is duplicated:'%s' in tuple '%s'", rej.Field, tupleName)
				case tuplePlanUnknownField:
					c.diagk(RuleSemaOperandInvalid, DiagKindTupleFieldUndefined, rej.NameSpan, "Tuple field is undefined:'%s' in tuple '%s'", rej.Field, tupleName)
				case tuplePlanFieldMismatch:
					c.diagk(RuleSemaOperandInvalid, DiagKindTupleFieldMismatch, rej.ValueSpan, "Tuple field type mismatch in tuple '%s', field '%s' expected %s, actual %s", tupleName, rej.Field, c.shortTypeName(rej.Expected), c.typeNameOf(rej.Actual))
				default:
					c.diagk(RuleSemaOperandInvalid, DiagKindTuplePlan, v.Span(), "tuple literal plan rejected for %s", c.typeName(target))
				}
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
			c.warnEnumMember(item, v.Span())
			// Element-enum facts recorded in resolveEnumItem.
			c.record(v, Resolved{Ref: NewEnumValueRef(item.Enum, v.Name, item.Base, item.Value, v.Type.Qualifier != ""), HasRef: true, Type: t, HasType: true})
			return enumItemCastValue(item, t)
		}
		c.diagk(RuleSemaUnresolvedName, DiagKindUndefinedDomain, v.Span(), "enum %s has no member %s", v.Type.Type.Name, v.Name)
	}
	c.recordType(v, t)
	return RuntimeValue(t)
}
