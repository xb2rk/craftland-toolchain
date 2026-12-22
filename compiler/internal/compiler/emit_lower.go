package compiler

// Wire lowering for graph functions, operands and literal values.

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/syntax"
)

func (c *graphCtx) lowerFunction(f *functionIR) *wire.Msg {
	fc := caller(f.pos, f.name, opCodeBlock, nil, c.lowerBlock(f.body))
	c.lowerParams(fc, f.params, f.paramIDs)
	if f.eventID != nil {
		return msg(map[int][]any{1: v64(*f.eventID), 2: sub(fc)})
	}
	if f.resultID != 0 {
		fc.V[wire.FuncCallerFieldReturnType] = v64(f.resultID)
	}
	return fc
}

func (c *graphCtx) lowerParams(fc *wire.Msg, params []Param, ids []uint64) {
	var keys, defs []*wire.Msg
	for i, p := range params {
		pos := fmt.Sprintf("%s:%d:%d", c.display, p.Line, p.Col)
		keys = append(keys, strVal(pos))
		tid := ids[i]
		def := msg(map[int][]any{})
		if tid != 0 {
			def.V[wire.FuncDefParamFieldType] = v64(tid)
			def.V[wire.FuncDefParamFieldOutType] = v64(tid)
		}
		if p.IsOut {
			def.V[wire.FuncDefParamFieldIsUpvalue] = v64(1)
			def.V[wire.FuncDefParamFieldType] = v64(scalarString)
			fc.V[wire.FuncCallerFieldUseUpvalue] = v64(1)
		}
		defs = append(defs, def)
	}
	fc.V[wire.FuncCallerFieldParams] = sub(listVal(keys))
	if len(defs) != 0 {
		fc.V[wire.FuncCallerFieldDefParamInfos] = msgsToAny(defs)
	}
}

func sameParams(a, b []Param) bool {
	if len(a) != len(b) {
		return false
	}
	for i, p := range a {
		if p.Type != b[i].Type || p.IsOut != b[i].IsOut {
			return false
		}
	}
	return true
}

func (c *graphCtx) lowerOperand(op typedOperand) *wire.Msg {
	if op.componentView != 0 {
		if f := c.graphFacts(); f != nil {
			f.components[op.componentView] = true
		}
	}
	switch {
	case op.defaultValue:
		file := op.source.file
		if file == "" {
			file = c.file
		}
		return c.localDefault(file, op.typ)
	case op.outName != "":
		return strVal(op.position)
	case op.symbol.kind != 0:
		return funcVal(lowerRead(op.position, op.symbol))
	case op.property != nil:
		if lowered := c.lowerPropertyRead(*op.property); lowered != nil {
			return funcVal(lowered)
		}
	case op.graphField != nil:
		if lowered := c.lowerGraphField(*op.graphField); lowered != nil {
			return funcVal(lowered)
		}
	case op.collectionRead != nil:
		if lowered := c.lowerCollectionRead(*op.collectionRead); lowered != nil {
			return funcVal(lowered)
		}
	case op.isNil:
		if op.nilCast {
			file := op.source.file
			if file == "" {
				file = c.file
			}
			if value := c.nilCastDefault(file, op.typ); value != nil {
				return value
			}
		}
		return msg(map[int][]any{})
	case op.call != nil:
		if lowered := c.lowerCall(*op.call); lowered != nil {
			return funcVal(lowered)
		}
	case op.list != nil:
		items := make([]*wire.Msg, 0, len(op.list))
		for _, item := range op.list {
			v := c.lowerOperand(item)
			if v == nil {
				return nil
			}
			items = append(items, v)
		}
		return listVal(items)
	case op.entries != nil:
		return c.lowerMap(op.entries)
	case op.locString != nil:
		text, args := c.lowerOperand(op.locString.text), c.lowerOperand(op.locString.arguments)
		if text != nil && args != nil {
			return msg(map[int][]any{
				wire.VarValueFieldListValue:      {text, args},
				wire.VarValueFieldLocStringValue: s1("@LOC_STRING_V2"),
			})
		}
	case op.event != 0:
		return int64Val(op.event)
	case op.typeValue != nil:
		return c.lowerTypeLiteral(*op.typeValue)
	case op.propertyValue != 0:
		return int64Val(op.propertyValue)
	case op.functionValue != nil:
		return c.lowerFunctionValue(*op.functionValue)
	case op.graphRef != "":
		return strVal(op.graphRef)
	case op.enum != nil:
		return op.enum.wireValue(op.enumBase, c.enumBoxed(op))
	case op.entity != "":
		return funcVal(c.runtimeEntity(op.entity, op.position))
	case op.operator != nil:
		if lowered := c.lowerOperator(*op.operator); lowered != nil {
			return funcVal(lowered)
		}
	default:
		return literalVarValue(op.literal, op.typ, c)
	}
	return nil
}

// Enum declarations and graph operands share primitive encoding. An operand
// may additionally carry an ID or resource reference from a bound element type.
// enumBoxed reports whether an enum operand uses the boxed int64
// carrier: its element type resolves to int64, or its type ID is one of
// the builtin int64-backed identity types Type/EventID/Property
// (resolved from the pinned mirror, not from the element name).
func (c *graphCtx) enumBoxed(op typedOperand) bool {
	if c.scalarCarrier(op.source.file, op.enumBase) == "int64" {
		return true
	}
	if c.bs == nil {
		return false
	}
	id, ok := c.namedTypeID(op.source.file, op.enumBase)
	if !ok {
		return false
	}
	return id == c.bs.TypesByName["Type"] || id == c.bs.TypesByName["EventID"] ||
		id == c.bs.TypesByName["Property"]
}

func (v enumValue) wireValue(element string, boxed bool) *wire.Msg {
	if v.literal != "" {
		return encodeLiteralValue(v.literal, v.carrier)
	}
	if v.isString {
		if isEntity(element) {
			return msg(map[int][]any{wire.VarValueFieldEntityRefValue: s1(v.str)})
		}
		return strVal(v.str)
	}
	if boxed {
		return int64Val(uint64(v.integer))
	}
	return intVal(v.integer)
}

func (c *graphCtx) lowerFunctionValue(value functionValue) *wire.Msg {
	receiver := msg(map[int][]any{})
	if value.receiver != nil {
		receiver = c.lowerOperand(*value.receiver)
		if receiver == nil {
			return nil
		}
	}
	return msg(map[int][]any{
		wire.VarValueFieldListValue: msgsToAny([]*wire.Msg{
			receiver, strVal(value.graph), intVal(int64(value.slot)),
		}),
		wire.VarValueFieldIsFuncPoint: v64(1),
	})
}

func (c *graphCtx) lowerCall(ir callIR) *wire.Msg {
	f := ir.target
	var receiver *wire.Msg
	if ir.indirect != nil {
		receiver = c.lowerOperand(*ir.indirect)
		if receiver == nil {
			return nil
		}
	} else if f.graphID != "" {
		receiver = c.graphReceiver(ir.receiver, ir.position)
		if receiver == nil {
			return nil
		}
	}
	var args []*wire.Msg
	for _, op := range ir.operands {
		v := c.lowerOperand(op)
		if v == nil {
			c.unres("call-operand:" + ir.target.name)
			return nil
		}
		args = append(args, v)
	}
	op, operands := f.apiID, args
	switch {
	case f.builtin:
	case ir.indirect != nil:
		op = opInvokeFunctionValue
		if ir.mode == callStart {
			op = opStartFunctionValue
		}
		operands = []*wire.Msg{receiver, listVal(args)}
	case f.graphID != "":
		op = opInvokeGraphFunc
		if ir.mode == callStart {
			op = opStartGraphFunc
		}
		operands = []*wire.Msg{receiver, strVal(f.graphID), strVal(f.position), listVal(args)}
	default:
		op = opInvokeLocalFunc
		if ir.mode == callStart {
			op = opInvokeLocalFuncAsync
		}
		operands = []*wire.Msg{strVal(f.position), listVal(args)}
	}
	call := caller(ir.position, "Invoke "+f.name, op, operands, nil)
	if ir.resultID != 0 {
		call.V[wire.FuncCallerFieldReturnType] = v64(ir.resultID)
	}
	return call
}

// Opcode constants live in opcodes.go.

func (c *graphCtx) bindStatementCall(cs *syntax.Node) *callIR {
	mode := callStatement
	var prefix *syntax.Node
	for i, ch := range cs.Children {
		switch ch.Tok {
		case "start":
			// Local starts use the callee position.
			mode, prefix = callStart, ch
		case "wait":
			mode, prefix = callWait, ch
		}
		if ch.Kind == syntax.KindExpression && i+1 < len(cs.Children) && cs.Children[i+1].Tok == "(" {
			s, ok := c.callTarget(ch)
			if !ok {
				break
			}
			s.mode = mode
			collectCallArgs(&s, cs.Children[i+1:])
			if ir, ok := c.bindCall(s); ok {
				if prefix != nil && (ir.indirect != nil || ir.target.builtin) {
					ir.position = c.pos(prefix)
				}
				return &ir
			}
			c.unres("unbound-call-statement:" + s.qualifier + "." + s.name + ":" + s.position)
			return nil
		}
	}
	c.unres("call-statement")
	return nil
}

// literalVarValue converts literal text to a VarValue for field defaults
// (shared with emit.go defaults where shapes overlap).
func literalVarValue(text, typeText string, c *graphCtx) *wire.Msg {
	v := encodeLiteralValue(text, typeText)
	if v == nil && strings.TrimSpace(text) != "" {
		c.unres("literal:" + strings.TrimSpace(text))
	}
	return v
}

func encodeLiteralValue(text, typeText string) *wire.Msg {
	t := strings.TrimSpace(text)
	if t == "" {
		return nil
	}
	switch {
	case typeText == "Color" || strings.HasPrefix(t, "#"):
		if color, ok := parseColorLiteral(t); ok {
			return intVal(color)
		}
	case typeText == "Vector3" || strings.HasPrefix(t, "Vector3{"):
		if vals, ok := parseFloatList(t); ok && len(vals) == 3 {
			return vector3Value(vals[0], vals[1], vals[2])
		}
	case typeText == "Vector2" || strings.HasPrefix(t, "Vector2{"):
		if vals, ok := parseFloatList(t); ok && len(vals) == 2 {
			return vector2Value(vals[0], vals[1])
		}
	case typeText == "Quaternion" || strings.HasPrefix(t, "Quaternion{"):
		if vals, ok := parseFloatList(t); ok && len(vals) == 4 {
			return quaternionValue(vals)
		}
	case typeText == "bool" || t == "true" || t == "false":
		return boolVal(t == "true")
	case typeText == "float":
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return floatVal(f)
		}
	case typeText == "int64":
		if n, ok := parseIntegerLiteral(t); ok {
			return boxedTypeOrInt64(uint64(n))
		}
	case typeText == "BigFloat":
		if v, ok := bigFloatLiteralValue(t); ok {
			return v
		}
	case typeText == "string" || t[0] == '"' || t[0] == '\x60':
		if value, ok := stringLiteralValue(t); ok {
			return strVal(value)
		}
	default:
		if n, ok := parseIntegerLiteral(t); ok {
			if n < -2147483648 || n > 2147483647 {
				return boxedTypeOrInt64(uint64(n))
			}
			return intVal(n)
		}
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return floatVal(f)
		}
	}
	return nil
}

// Stock encodes a BigFloat literal as decimal mantissa * 10^exponent
// with trailing decimal zeros stripped (100 -> mantissa 1, exponent 2;
// 1.5 -> mantissa 15, exponent -1; -1 -> mantissa -1 as uint64).
func bigFloatLiteralValue(t string) (*wire.Msg, bool) {
	s := strings.TrimSpace(t)
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	exp10 := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil {
			return nil, false
		}
		exp10 = e
		s = s[:i]
	}
	intPart, fracPart := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, fracPart = s[:i], s[i+1:]
	}
	digits := strings.ReplaceAll(intPart+fracPart, "_", "")
	exp10 -= len(fracPart)
	digits = strings.TrimLeft(digits, "0")
	bf := &wire.Msg{V: map[int][]any{}}
	if digits == "" {
		return &wire.Msg{V: map[int][]any{wire.VarValueFieldBigFloatValue: {bf}}}, true
	}
	for strings.HasSuffix(digits, "0") {
		digits = strings.TrimSuffix(digits, "0")
		exp10++
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return nil, false
	}
	mant := n
	if neg {
		mant = -n
	}
	if mant != 0 {
		bf.V[wire.BigFloatValueFieldMantissa] = []any{mant}
	}
	if exp10 != 0 {
		bf.V[wire.BigFloatValueFieldExponent] = []any{uint64(int64(exp10))}
	}
	return &wire.Msg{V: map[int][]any{wire.VarValueFieldBigFloatValue: {bf}}}, true
}

func quaternionValue(values []float64) *wire.Msg {
	return msg(map[int][]any{10: {vectorPayload(values)}})
}

func floatVal(f float64) *wire.Msg {
	bits := math.Float32bits(float32(f))
	b := []byte{byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)}
	return msg(map[int][]any{6: {b}})
}

// parseFloatList extracts comma-separated floats inside {...}.
func parseFloatList(t string) ([]float64, bool) {
	i := strings.Index(t, "{")
	j := strings.LastIndex(t, "}")
	if i < 0 || j <= i {
		return nil, false
	}
	parts := strings.Split(t[i+1:j], ",")
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		f, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return nil, false
		}
		out = append(out, f)
	}
	return out, true
}

// Vector and quaternion payloads are opaque nested messages
// whose wire form is: for each nonzero float32 component, tag
// (field<<3|5) + 4-byte little-endian float. Zero components are
// omitted entirely — verified against stock dumps of {0,0,0} (empty),
// {1,1} Vector2, and nonzero Vector3 defaults.
func vectorPayload(vals []float64) []byte {
	b := make([]byte, 0, 5*len(vals))
	for i, f := range vals {
		if f == 0 {
			continue
		}
		bits := math.Float32bits(float32(f))
		b = append(b, byte((i+1)<<3|5), byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24))
	}
	return b
}

func vector3Value(x, y, z float64) *wire.Msg {
	return &wire.Msg{V: map[int][]any{8: {vectorPayload([]float64{x, y, z})}}}
}
func vector2Value(x, y float64) *wire.Msg {
	return &wire.Msg{V: map[int][]any{11: {vectorPayload([]float64{x, y})}}}
}
