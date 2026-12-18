package compiler

// Casts, assignability and collection type helpers.

import (
	"strconv"
	"strings"
)

func (c *graphCtx) bindCast(value typedOperand, target sourceType) (typedOperand, bool) {
	enumCast := c.enumScalar(c.file, value.typ) == target.text || c.enumScalar(target.file, target.text) == value.typ
	if target.text == "" || value.typ == "" {
		return typedOperand{}, false
	}
	if base := c.enumElement(value.source.file, value.typ); base == target.text {
		enumCast = true
	}
	if value.typ == target.text || enumAssignableTo(value, target.text) || enumCast || c.entityCast(value, target.text) ||
		c.enumAcceptsValue(target.file, target.text, value) ||
		(value.hasRuntimeValue() && c.runtimeCastTarget(target)) {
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
		n, ok := parseIntegerLiteral(value.literal)
		if !ok {
			return typedOperand{}, false
		}
		id := uint64(n)
		return typedOperand{typ: target.text, source: target, typeValue: &id}, true
	case (value.typ == "int" || value.typ == "float") && (target.text == "int" || target.text == "float"):
		// Explicit scalar casts of constants read the target carrier slot.
		// A constant in a different carrier has no value in that slot.
		value.literal = "0"
	case c.nominalAssignable(target.file, value.typ, target.text):
	default:
		return typedOperand{}, false
	}
	value.typ, value.source = target.text, target
	return value, true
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
	if c.bs.TypesByName[target.text] != 0 || len(c.visibleAliasTypes(target.file, target.text)) != 0 {
		return true
	}
	if c.enumScalar(target.file, target.text) != "" {
		return true
	}
	if c.enumElement(target.file, target.text) != "" {
		return true
	}
	_, ok := c.tupleDeclarationAt(target.file, target.text)
	return ok
}

func (v typedOperand) hasRuntimeValue() bool {
	return v.symbol.kind != 0 || v.call != nil || v.property != nil || v.graphField != nil ||
		v.collectionRead != nil || v.operator != nil || v.entity != ""
}

func (v typedOperand) isEntity() bool {
	return isEntity(v.typ) || v.enum != nil && isEntity(v.enumBase)
}

func unwrapTo(n *gnode, rule string) *gnode {
	for n != nil {
		if n.Rule == rule {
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
	return v.isNil && (isEntity(want) || collection)
}

func enumAssignableTo(value typedOperand, target string) bool {
	return value.enum != nil && (value.enum.isString && target == "string" || !value.enum.isString && target == "int")
}

func (c *graphCtx) callArgumentAssignable(f callable, p Param, value typedOperand) bool {
	want := p.Type
	if c.assignmentCompatibleAt(f.file, want, value) {
		return true
	}
	expected := sourceType{text: want, file: f.file, node: p.typeNode}
	if _, ok := c.functionSignature(expected); ok {
		return value.isNil || c.sameFunctionType(expected, value.source)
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

func (c *graphCtx) resultType(expr *gnode) string {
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
	if strings.ContainsAny(s, ".eE") {
		if _, err := strconv.ParseFloat(s, 32); err == nil {
			return "float"
		}
	}
	return ""
}
