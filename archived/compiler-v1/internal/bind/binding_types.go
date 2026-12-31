package bind

// Casts, assignability and collection type helpers.

import (
	"craftland/compiler/internal/carrier"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
	"strings"
)

func (c *GraphCtx) bindCast(value irpkg.TypedOperand, target syntax.SourceType) (irpkg.TypedOperand, bool) {
	if target.Text == "" || value.Typ == "" {
		return irpkg.TypedOperand{}, false
	}
	enumCast := c.enumScalar(c.File, value.Typ) == target.Text || c.enumScalar(target.File, target.Text) == value.Typ ||
		value.Enum != nil && target.Text == "string"
	if c.declarationValueAssignable(target, value) || enumAssignableTo(value, target.Text) || enumCast ||
		c.declarationValueAssignable(c.enumElementType(target.File, target.Text), value) || c.entityCast(value, target.Text) ||
		c.enumAcceptsValue(target.File, target.Text, value) ||
		(value.HasRuntimeValue() && c.runtimeCastTarget(target)) || c.tupleCastAllowed(value, target) {
		value.Typ, value.Source = target.Text, target
		return value, true
	}
	if value.IsNil {
		value.Typ, value.Source = target.Text, target
		value.NilCast = true
		return value, true
	}
	if typ, ok := c.editorEnumCast(value, target.Text); ok {
		target.Text = typ
		value.Typ, value.Source = typ, target
		return value, true
	}
	if value.Literal != "" {
		return c.bindLiteralCast(value, target)
	}
	return irpkg.TypedOperand{}, false
}

func (c *GraphCtx) bindLiteralCast(value irpkg.TypedOperand, target syntax.SourceType) (irpkg.TypedOperand, bool) {
	switch {
	case value.Typ == "int" && target.Text == "int64":
		if _, ok := syntax.ParseIntegerLiteral(value.Literal); !ok {
			return irpkg.TypedOperand{}, false
		}
	case (value.Typ == "int" || value.Typ == "float") && (target.Text == "int" || target.Text == "float"):
		// Explicit scalar casts of constants read the target carrier slot.
		// A constant in a different carrier has no value in that slot.
		value.Literal = "0"
	case c.nominalAssignable(target.File, value.Typ, target.Text):
	case c.scalarCarrier(target.File, target.Text) != "":
		// A constant in a different carrier reads the target carrier
		// slot, which holds its zero value (verified in stock dumps
		// for string/bool/int targets, audit E-021).
		value.Literal = carrier.Table.ZeroLiteral(c.scalarCarrier(target.File, target.Text))
	default:
		return irpkg.TypedOperand{}, false
	}
	value.Typ, value.Source = target.Text, target
	return value, true
}

func (c *GraphCtx) isBigFloatType(file, typ string) bool {
	if c.BS == nil {
		return false
	}
	id, ok := c.namedTypeID(file, typ)
	return ok && id == c.BS.TypesByName["BigFloat"]
}

func (c *GraphCtx) runtimeCastTarget(target syntax.SourceType) bool {
	if carrier.Table.IsRuntimeCast(target.Text) {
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
func (c *GraphCtx) tupleCastAllowed(value irpkg.TypedOperand, target syntax.SourceType) bool {
	if _, ok := c.tupleDeclarationAt(target.File, target.Text); !ok {
		return false
	}
	if value.Typ == "object" {
		return true
	}
	family, _, element, isCollection := syntax.CollectionTypes(value.Typ)
	return isCollection && family == "List" && element == "object"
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

func (c *GraphCtx) entityCast(value irpkg.TypedOperand, target string) bool {
	// Resource enum values cast directly to a typed entity view in
	// stock (e.g. EResKeySound.MoleSound as entity<SoundEffect>).
	if value.Enum != nil {
		component, hasPrefix := strings.CutPrefix(target, "entity<")
		component, hasSuffix := strings.CutSuffix(component, ">")
		return hasPrefix && hasSuffix && c.ComponentType(component) != 0
	}
	// A runtime caller or read keeps its operand under a typed entity
	// assertion. Literal conversions use a distinct wire representation.
	if !value.IsEntity() && value.Typ != "object" && !value.HasRuntimeValue() {
		return false
	}
	if rootEntityType(target) {
		return true
	}
	component, hasPrefix := strings.CutPrefix(target, "entity<")
	component, hasSuffix := strings.CutSuffix(component, ">")
	return hasPrefix && hasSuffix && c.ComponentType(component) != 0
}

func operandAssignable(want string, v irpkg.TypedOperand) bool {
	if canAssign(want, v.Typ) || (want == "float" || want == "int64") && v.Typ == "int" {
		return true
	}
	if enumAssignableTo(v, want) || v.EnumBase != "" && v.EnumBase == want || rootEntityType(want) && v.IsEntity() {
		return true
	}
	_, _, _, collection := syntax.CollectionTypes(want)
	return v.IsNil && !v.NilCast && (isEntity(want) || collection)
}

func enumAssignableTo(value irpkg.TypedOperand, target string) bool {
	if value.Enum == nil {
		return false
	}
	if value.Enum.Carrier != "" {
		return target == value.Enum.Carrier
	}
	return value.Enum.IsString && target == "string" || !value.Enum.IsString && target == "int"
}

func (c *GraphCtx) callArgumentAssignable(f loader.Callable, p syntax.Param, value irpkg.TypedOperand) bool {
	want := p.Type
	if c.assignmentCompatibleAt(f.File, want, value) {
		return true
	}
	expected := syntax.SourceType{Text: want, File: f.File, Node: p.TypeNode}
	if _, ok := c.functionSignature(expected); ok {
		return value.IsNil && !value.NilCast || c.sameFunctionType(expected, value.Source)
	}
	family, key, element, ok := syntax.CollectionTypes(want)
	actual, _, _, known := syntax.CollectionTypes(value.Typ)
	if f.Builtin && family == "List" && element == "object" && !known {
		_, tuple := c.tupleDeclarationAt(value.Source.File, value.Typ)
		return tuple
	}
	return f.Builtin && ok && known && family == actual && element == "object" && (family == "List" || key == "object")
}

// The generic collection retains its element types in the binder, even
// when a FuncDefParam uses the erased collection type in the wire ABI.
func (c *GraphCtx) resultType(expr *syntax.Node) string {
	if v, ok := c.bindOperand(expr); ok {
		return v.Typ
	}
	return ""
}
