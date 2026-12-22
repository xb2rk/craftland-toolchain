package compiler

// Casts, assignability and collection type helpers.

import (
	"craftland/compiler/internal/syntax"
	"strconv"
	"strings"
)

func (c *graphCtx) bindCast(value typedOperand, target sourceType) (typedOperand, bool) {
	if target.text == "" || value.typ == "" {
		return typedOperand{}, false
	}
	enumCast := c.enumScalar(c.file, value.typ) == target.text || c.enumScalar(target.file, target.text) == value.typ ||
		value.enum != nil && target.text == "string"
	if c.declarationValueAssignable(target, value) || enumAssignableTo(value, target.text) || enumCast ||
		c.declarationValueAssignable(c.enumElementType(target.file, target.text), value) || c.entityCast(value, target.text) ||
		c.enumAcceptsValue(target.file, target.text, value) ||
		(value.hasRuntimeValue() && c.runtimeCastTarget(target)) || c.tupleCastAllowed(value, target) {
		value.typ, value.source = target.text, target
		return value, true
	}
	if value.isNil {
		value.typ, value.source = target.text, target
		value.nilCast = true
		return value, true
	}
	if typ, ok := c.editorEnumCast(value, target.text); ok {
		target.text = typ
		value.typ, value.source = typ, target
		return value, true
	}
	if value.literal != "" {
		return c.bindLiteralCast(value, target)
	}
	return typedOperand{}, false
}

func (c *graphCtx) bindLiteralCast(value typedOperand, target sourceType) (typedOperand, bool) {
	switch {
	case value.typ == "int" && target.text == "int64":
		if _, ok := parseIntegerLiteral(value.literal); !ok {
			return typedOperand{}, false
		}
	case (value.typ == "int" || value.typ == "float") && (target.text == "int" || target.text == "float"):
		// Explicit scalar casts of constants read the target carrier slot.
		// A constant in a different carrier has no value in that slot.
		value.literal = "0"
	case c.nominalAssignable(target.file, value.typ, target.text):
	case c.scalarCarrier(target.file, target.text) != "":
		// A constant in a different carrier reads the target carrier
		// slot, which holds its zero value (verified in stock dumps
		// for string/bool/int targets, audit E-021).
		value.literal = scalarZeroLiteral(c.scalarCarrier(target.file, target.text))
	default:
		return typedOperand{}, false
	}
	value.typ, value.source = target.text, target
	return value, true
}

func (c *graphCtx) isBigFloatType(file, typ string) bool {
	if c.bs == nil {
		return false
	}
	id, ok := c.namedTypeID(file, typ)
	return ok && id == c.bs.TypesByName["BigFloat"]
}

func scalarZeroLiteral(carrier string) string {
	switch carrier {
	case "bool":
		return "false"
	case "string":
		return "\"\""
	case "Color":
		return "#00000000"
	case "Vector3":
		return "Vector3{0,0,0}"
	case "Vector2":
		return "Vector2{0,0}"
	case "Quaternion":
		return "Quaternion{0,0,0,0}"
	default:
		return "0"
	}
}

func (c *graphCtx) runtimeCastTarget(target sourceType) bool {
	switch target.text {
	case "object", "bool", "int", "int64", "float", "string", "LocString", "Vector2", "Vector3", "Quaternion", "Color", "Type":
		return true
	}
	if _, _, _, ok := target.collection(); ok {
		return true
	}
	if _, ok := c.functionSignature(target); ok {
		return true
	}
	if c.sameBuiltinType(target, target) || c.aliasDeclaration(target.file, target.text) != nil {
		return true
	}
	if c.enumScalar(target.file, target.text) != "" {
		return true
	}
	if c.enumElement(target.file, target.text) != "" {
		return true
	}
	return false
}

// Stock only casts to a tuple type from object or List<object>
// (Error_TupleCastSourceInvalid otherwise).
func (c *graphCtx) tupleCastAllowed(value typedOperand, target sourceType) bool {
	if _, ok := c.tupleDeclarationAt(target.file, target.text); !ok {
		return false
	}
	if value.typ == "object" {
		return true
	}
	family, _, element, isCollection := collectionTypes(value.typ)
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
	_, _, _, collection := collectionTypes(want)
	return v.isNil && !v.nilCast && (isEntity(want) || collection)
}

func enumAssignableTo(value typedOperand, target string) bool {
	if value.enum == nil {
		return false
	}
	if value.enum.carrier != "" {
		return target == value.enum.carrier
	}
	return value.enum.isString && target == "string" || !value.enum.isString && target == "int"
}

func (c *graphCtx) callArgumentAssignable(f callable, p Param, value typedOperand) bool {
	want := p.Type
	if c.assignmentCompatibleAt(f.file, want, value) {
		return true
	}
	expected := sourceType{text: want, file: f.file, node: p.typeNode}
	if _, ok := c.functionSignature(expected); ok {
		return value.isNil && !value.nilCast || c.sameFunctionType(expected, value.source)
	}
	family, key, element, ok := collectionTypes(want)
	actual, _, _, known := collectionTypes(value.typ)
	if f.builtin && family == "List" && element == "object" && !known {
		_, tuple := c.tupleDeclarationAt(value.source.file, value.typ)
		return tuple
	}
	return f.builtin && ok && known && family == actual && element == "object" && (family == "List" || key == "object")
}

// The generic collection retains its element types in the binder, even
// when a FuncDefParam uses the erased collection type in the wire ABI.
func collectionTypes(typ string) (family, key, value string, ok bool) {
	family, args, found := strings.Cut(typ, "<")
	if !found || !strings.HasSuffix(args, ">") {
		return "", "", "", false
	}
	args = args[:len(args)-1]
	if family == "List" && args != "" {
		return family, "int", args, true
	}
	if family != "Map" {
		return "", "", "", false
	}
	depth := 0
	for i, r := range args {
		switch r {
		case '<':
			depth++
		case '>':
			depth--
		case ',':
			if depth == 0 && i > 0 && i+1 < len(args) {
				return family, strings.TrimSpace(args[:i]), strings.TrimSpace(args[i+1:]), true
			}
		}
	}
	return "", "", "", false
}

func (c *graphCtx) resultType(expr *syntax.Node) string {
	if v, ok := c.bindOperand(expr); ok {
		return v.typ
	}
	return ""
}

func primitiveLiteralType(s string) string {
	if s == "true" || s == "false" {
		return "bool"
	}
	if len(s) >= 2 && s[0] == s[len(s)-1] && (s[0] == '"' || s[0] == 0x60) {
		return "string"
	}
	if _, ok := parseIntegerLiteral(s); ok {
		return "int"
	}
	if _, ok := parseColorLiteral(s); ok {
		return "Color"
	}
	if t := strings.TrimPrefix(s, "-"); strings.HasPrefix(t, "0x") || strings.HasPrefix(t, "0X") {
		if _, err := strconv.ParseFloat(s, 64); err == nil {
			return "float"
		}
	}
	if strings.ContainsAny(s, ".eE") {
		if _, err := strconv.ParseFloat(s, 32); err == nil {
			return "float"
		}
	}
	return ""
}
