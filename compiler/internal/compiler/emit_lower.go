package compiler

// Wire lowering for graph functions, operands and literal values.

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"craftland/compiler/internal/alloc"
	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/syntax"
)

func (c *graphCtx) lowerFunction(f *irpkg.FunctionIR) *wire.Msg {
	fc := caller(f.Pos, f.Name, opCodeBlock, nil, c.lowerBlock(f.Body))
	c.lowerParams(fc, f.Params, f.ParamIDs)
	if f.EventID != nil {
		return msg(map[int][]any{1: v64(*f.EventID), 2: sub(fc)})
	}
	if f.ResultID != 0 {
		fc.V[wire.FuncCallerFieldReturnType] = v64(f.ResultID)
	}
	return fc
}

func (c *graphCtx) lowerParams(fc *wire.Msg, params []syntax.Param, ids []uint64) {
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

func (c *graphCtx) lowerOperand(op irpkg.TypedOperand) *wire.Msg {
	if op.ComponentView != 0 {
		if f := c.graphFacts(); f != nil {
			f.Components[op.ComponentView] = true
		}
	}
	switch {
	case op.DefaultValue:
		file := op.Source.File
		if file == "" {
			file = c.file
		}
		return c.localDefault(file, op.Typ)
	case op.OutName != "":
		return strVal(op.Position)
	case op.Symbol.Kind != 0:
		return funcVal(lowerRead(op.Position, op.Symbol))
	case op.Property != nil:
		if lowered := c.lowerPropertyRead(*op.Property); lowered != nil {
			return funcVal(lowered)
		}
	case op.GraphField != nil:
		if lowered := c.lowerGraphField(*op.GraphField); lowered != nil {
			return funcVal(lowered)
		}
	case op.CollectionRead != nil:
		if lowered := c.lowerCollectionRead(*op.CollectionRead); lowered != nil {
			return funcVal(lowered)
		}
	case op.IsNil:
		if op.NilCast {
			file := op.Source.File
			if file == "" {
				file = c.file
			}
			if value := c.nilCastDefault(file, op.Typ); value != nil {
				return value
			}
		}
		return msg(map[int][]any{})
	case op.Call != nil:
		if lowered := c.lowerCall(*op.Call); lowered != nil {
			return funcVal(lowered)
		}
	case op.List != nil:
		items := make([]*wire.Msg, 0, len(op.List))
		for _, item := range op.List {
			v := c.lowerOperand(item)
			if v == nil {
				return nil
			}
			items = append(items, v)
		}
		return listVal(items)
	case op.Entries != nil:
		return c.lowerMap(op.Entries)
	case op.LocString != nil:
		text, args := c.lowerOperand(op.LocString.Text), c.lowerOperand(op.LocString.Arguments)
		if text != nil && args != nil {
			return msg(map[int][]any{
				wire.VarValueFieldListValue:      {text, args},
				wire.VarValueFieldLocStringValue: s1("@LOC_STRING_V2"),
			})
		}
	case op.Event != 0:
		return int64Val(op.Event)
	case op.TypeValue != nil:
		return c.lowerTypeLiteral(*op.TypeValue)
	case op.PropertyValue != 0:
		return int64Val(op.PropertyValue)
	case op.FunctionValue != nil:
		return c.lowerFunctionValue(*op.FunctionValue)
	case op.GraphRef != "":
		return strVal(op.GraphRef)
	case op.Enum != nil:
		return enumWireValue(*op.Enum, op.EnumBase, c.enumBoxed(op))
	case op.Entity != "":
		return funcVal(c.runtimeEntity(op.Entity, op.Position))
	case op.Operator != nil:
		if lowered := c.lowerOperator(*op.Operator); lowered != nil {
			return funcVal(lowered)
		}
	default:
		return literalVarValue(op.Literal, op.Typ, c)
	}
	return nil
}

// Enum declarations and graph operands share primitive encoding. An operand
// may additionally carry an ID or resource reference from a bound element type.
// enumBoxed reports whether an enum operand uses the boxed int64
// carrier: its element type resolves to int64, or its type ID is one of
// the builtin int64-backed identity types Type/EventID/Property
// (resolved from the pinned mirror, not from the element name).
func (c *graphCtx) enumBoxed(op irpkg.TypedOperand) bool {
	if carriers.isBoxedInt64(c.scalarCarrier(op.Source.File, op.EnumBase)) {
		return true
	}
	if c.bs == nil {
		return false
	}
	id, ok := c.namedTypeID(op.Source.File, op.EnumBase)
	if !ok {
		return false
	}
	return id == c.bs.TypesByName["Type"] || id == c.bs.TypesByName["EventID"] ||
		id == c.bs.TypesByName["Property"]
}

func enumWireValue(v alloc.EnumValue, element string, boxed bool) *wire.Msg {
	if v.Literal != "" {
		return encodeLiteralValue(v.Literal, v.Carrier)
	}
	if v.IsString {
		if isEntity(element) {
			return msg(map[int][]any{wire.VarValueFieldEntityRefValue: s1(v.Str)})
		}
		return strVal(v.Str)
	}
	if boxed {
		return int64Val(uint64(v.Integer))
	}
	return intVal(v.Integer)
}

func (c *graphCtx) lowerFunctionValue(value irpkg.FunctionValue) *wire.Msg {
	receiver := msg(map[int][]any{})
	if value.Receiver != nil {
		receiver = c.lowerOperand(*value.Receiver)
		if receiver == nil {
			return nil
		}
	}
	return msg(map[int][]any{
		wire.VarValueFieldListValue: msgsToAny([]*wire.Msg{
			receiver, strVal(value.Graph), intVal(int64(value.Slot)),
		}),
		wire.VarValueFieldIsFuncPoint: v64(1),
	})
}

func (c *graphCtx) lowerCall(ir irpkg.CallIR) *wire.Msg {
	f := ir.Target
	var receiver *wire.Msg
	if ir.Indirect != nil {
		receiver = c.lowerOperand(*ir.Indirect)
		if receiver == nil {
			return nil
		}
	} else if f.GraphID != "" {
		receiver = c.graphReceiver(ir.Receiver, ir.Position)
		if receiver == nil {
			return nil
		}
	}
	var args []*wire.Msg
	for _, op := range ir.Operands {
		v := c.lowerOperand(op)
		if v == nil {
			c.unres("call-operand:" + ir.Target.Name)
			return nil
		}
		args = append(args, v)
	}
	op, operands := f.APIID, args
	switch {
	case f.Builtin:
	case ir.Indirect != nil:
		op = opInvokeFunctionValue
		if ir.Mode == irpkg.CallStart {
			op = opStartFunctionValue
		}
		operands = []*wire.Msg{receiver, listVal(args)}
	case f.GraphID != "":
		op = opInvokeGraphFunc
		if ir.Mode == irpkg.CallStart {
			op = opStartGraphFunc
		}
		operands = []*wire.Msg{receiver, strVal(f.GraphID), strVal(f.Position), listVal(args)}
	default:
		op = opInvokeLocalFunc
		if ir.Mode == irpkg.CallStart {
			op = opInvokeLocalFuncAsync
		}
		operands = []*wire.Msg{strVal(f.Position), listVal(args)}
	}
	call := caller(ir.Position, "Invoke "+f.Name, op, operands, nil)
	if ir.ResultID != 0 {
		call.V[wire.FuncCallerFieldReturnType] = v64(ir.ResultID)
	}
	return call
}

// Opcode constants live in opcodes.go.

func (c *graphCtx) bindStatementCall(cs *syntax.Node) *irpkg.CallIR {
	mode := irpkg.CallStatement
	var prefix *syntax.Node
	for i, ch := range cs.Children {
		switch ch.Tok {
		case "start":
			// Local starts use the callee position.
			mode, prefix = irpkg.CallStart, ch
		case "wait":
			mode, prefix = irpkg.CallWait, ch
		}
		if ch.Kind == syntax.KindExpression && i+1 < len(cs.Children) && cs.Children[i+1].Tok == "(" {
			s, ok := c.callTarget(ch)
			if !ok {
				break
			}
			s.mode = mode
			collectCallArgs(&s, cs.Children[i+1:])
			if ir, ok := c.bindCall(s); ok {
				if prefix != nil && (ir.Indirect != nil || ir.Target.Builtin) {
					ir.Position = c.pos(prefix)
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
