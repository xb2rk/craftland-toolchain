package compiler

// Wire lowering for graph functions, operands and literal values.

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	wire "craftland/compiler/internal/compwire"
)

func (c *graphCtx) lowerFunction(f *functionIR) *wire.Msg {
	fc := caller(f.pos, f.name, opCodeBlock, nil, c.lowerBlock(f.body))
	c.lowerParams(fc, f.params)
	if f.eventID != nil {
		return msg(map[int][]any{1: v64(*f.eventID), 2: sub(fc)})
	}
	if f.result.text == "" {
		fc.V[wire.FuncCallerFieldReturnType] = v64(retVoid)
	} else if id := c.returnTypeID(f.result); id != 0 {
		fc.V[wire.FuncCallerFieldReturnType] = v64(id)
	}
	return fc
}

func (c *graphCtx) lowerParams(fc *wire.Msg, params []Param) {
	var keys, defs []*wire.Msg
	for _, p := range params {
		pos := fmt.Sprintf("%s:%d:%d", c.display, p.Line, p.Col)
		keys = append(keys, strVal(pos))
		tid := c.storageTypeID(p.Type)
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
		return boxedTypeOrInt64(*op.typeValue)
	case op.propertyValue != 0:
		return int64Val(op.propertyValue)
	case op.functionValue != nil:
		return c.lowerFunctionValue(*op.functionValue)
	case op.graphRef != "":
		return strVal(op.graphRef)
	case op.enum != nil:
		if op.enum.isString {
			if isEntity(op.enumBase) {
				return msg(map[int][]any{wire.VarValueFieldEntityRefValue: s1(op.enum.str)})
			}
			return strVal(op.enum.str)
		}
		return intVal(op.enum.integer)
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
	// Graph calls carry the declared result even when the caller discards it.
	// A builtin invoked as a statement uses the subcaller marker.
	if f.result == "" || (f.builtin && ir.mode != callExpression) {
		call.V[wire.FuncCallerFieldReturnType] = v64(retSub)
	} else if id := c.returnTypeID(sourceType{f.result, f.file, f.resultType}); id != 0 {
		call.V[wire.FuncCallerFieldReturnType] = v64(id)
	}
	return call
}

const (
	opInvokeFunctionValue  uint64 = 55
	opStartFunctionValue   uint64 = 56
	opInvokeLocalFuncAsync uint64 = 1015
)

func (c *graphCtx) bindStatementCall(cs *gnode) *callIR {
	mode := callStatement
	var prefix *gnode
	for i, ch := range cs.Children {
		switch ch.Tok {
		case "start":
			// Local starts use the callee position.
			mode, prefix = callStart, ch
		case "wait":
			mode, prefix = callWait, ch
		}
		if ch.Rule == "expression" && i+1 < len(cs.Children) && cs.Children[i+1].Tok == "(" {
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
		c.unres("literal:" + t)
		return nil
	case typeText == "Vector2" || strings.HasPrefix(t, "Vector2{"):
		if vals, ok := parseFloatList(t); ok && len(vals) == 2 {
			return vector2Value(vals[0], vals[1])
		}
		c.unres("literal:" + t)
		return nil
	case typeText == "Quaternion" || strings.HasPrefix(t, "Quaternion{"):
		if vals, ok := parseFloatList(t); ok && len(vals) == 4 {
			return quaternionValue(vals)
		}
		c.unres("literal:" + t)
		return nil
	case typeText == "bool" || t == "true" || t == "false":
		return boolVal(t == "true")
	case typeText == "float":
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			bits := float32bits(float32(f))
			b := []byte{byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)}
			return &wire.Msg{V: map[int][]any{6: {b}}}
		}
	case typeText == "string" || t[0] == '"' || t[0] == '\x60':
		if value, ok := stringLiteralValue(t); ok {
			return strValue(value)
		}
	default:
		if n, ok := parseIntegerLiteral(t); ok {
			return intValue(n)
		}
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			bits := float32bits(float32(f))
			b := []byte{byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)}
			return &wire.Msg{V: map[int][]any{6: {b}}}
		}
	}
	c.unres("literal:" + t)
	return nil
}

func quaternionValue(values []float64) *wire.Msg {
	return msg(map[int][]any{10: {vectorPayload(values)}})
}

func float32bits(f float32) uint32 { return math.Float32bits(f) }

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
