package compiler

// Casts, assignability and collection type helpers.

import (
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
	"strings"
)

func (c *graphCtx) bindCast(value typedOperand, target syntax.SourceType) (typedOperand, bool) {
	if target.Text == "" || value.typ == "" {
		return typedOperand{}, false
	}
	enumCast := c.enumScalar(c.file, value.typ) == target.Text || c.enumScalar(target.File, target.Text) == value.typ ||
		value.enum != nil && target.Text == "string"
	if c.declarationValueAssignable(target, value) || enumAssignableTo(value, target.Text) || enumCast ||
		c.declarationValueAssignable(c.enumElementType(target.File, target.Text), value) || c.entityCast(value, target.Text) ||
		c.enumAcceptsValue(target.File, target.Text, value) ||
		(value.hasRuntimeValue() && c.runtimeCastTarget(target)) || c.tupleCastAllowed(value, target) {
		value.typ, value.source = target.Text, target
		return value, true
	}
	if value.isNil {
		value.typ, value.source = target.Text, target
		value.nilCast = true
		return value, true
	}
	if typ, ok := c.editorEnumCast(value, target.Text); ok {
		target.Text = typ
		value.typ, value.source = typ, target
		return value, true
	}
	if value.literal != "" {
		return c.bindLiteralCast(value, target)
	}
	return typedOperand{}, false
}

func (c *graphCtx) bindLiteralCast(value typedOperand, target syntax.SourceType) (typedOperand, bool) {
	switch {
	case value.typ == "int" && target.Text == "int64":
		if _, ok := parseIntegerLiteral(value.literal); !ok {
			return typedOperand{}, false
		}
	case (value.typ == "int" || value.typ == "float") && (target.Text == "int" || target.Text == "float"):
		// Explicit scalar casts of constants read the target carrier slot.
		// A constant in a different carrier has no value in that slot.
		value.literal = "0"
	case c.nominalAssignable(target.File, value.typ, target.Text):
	case c.scalarCarrier(target.File, target.Text) != "":
		// A constant in a different carrier reads the target carrier
		// slot, which holds its zero value (verified in stock dumps
		// for string/bool/int targets, audit E-021).
		value.literal = scalarZeroLiteral(c.scalarCarrier(target.File, target.Text))
	default:
		return typedOperand{}, false
	}
	value.typ, value.source = target.Text, target
	return value, true
}

func (c *graphCtx) isBigFloatType(file, typ string) bool {
	if c.bs == nil {
		return false
	}
	id, ok := c.namedTypeID(file, typ)
	return ok && id == c.bs.TypesByName["BigFloat"]
}

func (c *graphCtx) runtimeCastTarget(target syntax.SourceType) bool {
	if carriers.isRuntimeCast(target.Text) {
		return true
	}
	if _, _, _, ok := target.Collection(); ok {
		return true
	}
	if _, ok := c.functionSignature(target); ok {
		return true
	}
	if c.sameBuiltinType(target, target) || c.aliasDeclaration(target.File, target.Text) != nil {
		return true
	}
	if c.enumScalar(target.File, target.Text) != "" {
		return true
	}
	if c.enumElement(target.File, target.Text) != "" {
		return true
	}
	return false
}

// Stock only casts to a tuple type from object or List<object>
// (Error_TupleCastSourceInvalid otherwise).
func (c *graphCtx) tupleCastAllowed(value typedOperand, target syntax.SourceType) bool {
	if _, ok := c.tupleDeclarationAt(target.File, target.Text); !ok {
		return false
	}
	if value.typ == "object" {
		return true
	}
	family, _, element, isCollection := syntax.CollectionTypes(value.typ)
	return isCollection && family == "List" && element == "object"
}

func (v typedOperand) hasRuntimeValue() bool {
	return v.symbol.kind != 0 || v.call != nil || v.property != nil || v.graphField != nil ||
		v.collectionRead != nil || v.operator != nil || v.entity != ""
}

func (v typedOperand) isEntity() bool {
	return isEntity(v.typ) || v.enum != nil && isEntity(v.enumBase)
}

func unwrapTo(n *syntax.Node, rule syntax.Kind) *syntax.Node {
	for n != nil {
		if n.Kind == rule {
			return n
		}
		if len(n.Children) != 1 {
			break
		}
		n = n.Children[0]
	}
	return nil
}

func canAssign(want, actual string) bool {
	return actual != "" && (want == actual || want == "object" || (rootEntityType(want) && isEntity(actual)) ||
		(want == "Number" && numberType(actual)))
}

func numberType(typ string) bool { return typ == "int" || typ == "float" || typ == "Number" }

func rootEntityType(typ string) bool { return typ == "entity" || typ == "entity<Entity>" }

func (c *graphCtx) entityCast(value typedOperand, target string) bool {
	// Resource enum values cast directly to a typed entity view in
	// stock (e.g. EResKeySound.MoleSound as entity<SoundEffect>).
	if value.enum != nil {
		component, hasPrefix := strings.CutPrefix(target, "entity<")
		component, hasSuffix := strings.CutSuffix(component, ">")
		return hasPrefix && hasSuffix && c.componentType(component) != 0
	}
	// A runtime caller or read keeps its operand under a typed entity
	// assertion. Literal conversions use a distinct wire representation.
	if !value.isEntity() && value.typ != "object" && !value.hasRuntimeValue() {
		return false
	}
	if rootEntityType(target) {
		return true
	}
	component, hasPrefix := strings.CutPrefix(target, "entity<")
	component, hasSuffix := strings.CutSuffix(component, ">")
	return hasPrefix && hasSuffix && c.componentType(component) != 0
}

func operandAssignable(want string, v typedOperand) bool {
	if canAssign(want, v.typ) || (want == "float" || want == "int64") && v.typ == "int" {
		return true
	}
	if enumAssignableTo(v, want) || v.enumBase != "" && v.enumBase == want || rootEntityType(want) && v.isEntity() {
		return true
	}
	_, _, _, collection := syntax.CollectionTypes(want)
	return v.isNil && !v.nilCast && (isEntity(want) || collection)
}

func enumAssignableTo(value typedOperand, target string) bool {
	if value.enum == nil {
		return false
	}
	if value.enum.Carrier != "" {
		return target == value.enum.Carrier
	}
	return value.enum.IsString && target == "string" || !value.enum.IsString && target == "int"
}

func (c *graphCtx) callArgumentAssignable(f loader.Callable, p syntax.Param, value typedOperand) bool {
	want := p.Type
	if c.assignmentCompatibleAt(f.File, want, value) {
		return true
	}
	expected := syntax.SourceType{Text: want, File: f.File, Node: p.TypeNode}
	if _, ok := c.functionSignature(expected); ok {
		return value.isNil && !value.nilCast || c.sameFunctionType(expected, value.source)
	}
	family, key, element, ok := syntax.CollectionTypes(want)
	actual, _, _, known := syntax.CollectionTypes(value.typ)
	if f.Builtin && family == "List" && element == "object" && !known {
		_, tuple := c.tupleDeclarationAt(value.source.File, value.typ)
		return tuple
	}
	return f.Builtin && ok && known && family == actual && element == "object" && (family == "List" || key == "object")
}

// The generic collection retains its element types in the binder, even
// when a FuncDefParam uses the erased collection type in the wire ABI.
func (c *graphCtx) resultType(expr *syntax.Node) string {
	if v, ok := c.bindOperand(expr); ok {
		return v.typ
	}
	return ""
}
