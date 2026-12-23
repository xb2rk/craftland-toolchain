package bind

// Wire lowering for graph functions, operands and literal values.

import (
	"fmt"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/syntax"
)

func (c *GraphCtx) lowerFunction(f *irpkg.FunctionIR) *wire.Msg {
	fc := wire.Caller(f.Pos, f.Name, c.Opcodes.CodeBlock, nil, c.lowerBlock(f.Body))
	c.lowerParams(fc, f.Params, f.ParamIDs)
	if f.EventID != nil {
		return wire.NewMsg(map[int][]any{1: wire.V64(*f.EventID), 2: wire.Sub(fc)})
	}
	if f.ResultID != 0 {
		fc.V[wire.FuncCallerFieldReturnType] = wire.V64(f.ResultID)
	}
	return fc
}

func (c *GraphCtx) lowerParams(fc *wire.Msg, params []syntax.Param, ids []uint64) {
	var keys, defs []*wire.Msg
	for i, p := range params {
		pos := fmt.Sprintf("%s:%d:%d", c.Display, p.Line, p.Col)
		keys = append(keys, wire.VarValueString(pos))
		tid := ids[i]
		def := wire.NewMsg(map[int][]any{})
		if tid != 0 {
			def.V[wire.FuncDefParamFieldType] = wire.V64(tid)
			def.V[wire.FuncDefParamFieldOutType] = wire.V64(tid)
		}
		if p.IsOut {
			def.V[wire.FuncDefParamFieldIsUpvalue] = wire.V64(1)
			def.V[wire.FuncDefParamFieldType] = wire.V64(carrier.PinString)
			fc.V[wire.FuncCallerFieldUseUpvalue] = wire.V64(1)
		}
		defs = append(defs, def)
	}
	fc.V[wire.FuncCallerFieldParams] = wire.Sub(wire.ListVal(keys))
	if len(defs) != 0 {
		fc.V[wire.FuncCallerFieldDefParamInfos] = wire.MsgsToAny(defs)
	}
}

func (c *GraphCtx) LowerOperand(op irpkg.TypedOperand) *wire.Msg {
	if op.ComponentView != 0 {
		if f := c.graphFacts(); f != nil {
			f.Components[op.ComponentView] = true
		}
	}
	switch {
	case op.DefaultValue:
		file := op.Source.File
		if file == "" {
			file = c.File
		}
		return c.localDefault(file, op.Typ)
	case op.OutName != "":
		return wire.VarValueString(op.Position)
	case op.Symbol.Kind != 0:
		return wire.FuncVal(lowerRead(op.Position, op.Symbol, c.Opcodes))
	case op.Property != nil:
		if lowered := c.lowerPropertyRead(*op.Property); lowered != nil {
			return wire.FuncVal(lowered)
		}
	case op.GraphField != nil:
		if lowered := c.lowerGraphField(*op.GraphField); lowered != nil {
			return wire.FuncVal(lowered)
		}
	case op.CollectionRead != nil:
		if lowered := c.lowerCollectionRead(*op.CollectionRead); lowered != nil {
			return wire.FuncVal(lowered)
		}
	case op.IsNil:
		if op.NilCast {
			file := op.Source.File
			if file == "" {
				file = c.File
			}
			if value := c.nilCastDefault(file, op.Typ); value != nil {
				return value
			}
		}
		return wire.NewMsg(map[int][]any{})
	case op.Call != nil:
		if lowered := c.lowerCall(*op.Call); lowered != nil {
			return wire.FuncVal(lowered)
		}
	case op.List != nil:
		items := make([]*wire.Msg, 0, len(op.List))
		for _, item := range op.List {
			v := c.LowerOperand(item)
			if v == nil {
				return nil
			}
			items = append(items, v)
		}
		return wire.ListVal(items)
	case op.Entries != nil:
		return c.lowerMap(op.Entries)
	case op.LocString != nil:
		text, args := c.LowerOperand(op.LocString.Text), c.LowerOperand(op.LocString.Arguments)
		if text != nil && args != nil {
			return wire.NewMsg(map[int][]any{
				wire.VarValueFieldListValue:      {text, args},
				wire.VarValueFieldLocStringValue: wire.S1("@LOC_STRING_V2"),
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
		return wire.VarValueString(op.GraphRef)
	case op.Enum != nil:
		return EnumWireValue(*op.Enum, op.EnumBase, c.enumBoxed(op), c.carriers())
	case op.Entity != "":
		return wire.FuncVal(c.runtimeEntity(op.Entity, op.Position))
	case op.Operator != nil:
		if lowered := c.lowerOperator(*op.Operator); lowered != nil {
			return wire.FuncVal(lowered)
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
func (c *GraphCtx) enumBoxed(op irpkg.TypedOperand) bool {
	if c.carriers().IsBoxedInt64(c.scalarCarrier(op.Source.File, op.EnumBase)) {
		return true
	}
	if c.BS == nil {
		return false
	}
	id, ok := c.namedTypeID(op.Source.File, op.EnumBase)
	if !ok {
		return false
	}
	return id == c.BS.TypesByName["Type"] || id == c.BS.TypesByName["EventID"] ||
		id == c.BS.TypesByName["Property"]
}

func EnumWireValue(v alloc.EnumValue, element string, boxed bool, carriers *carrier.Registry) *wire.Msg {
	if v.Literal != "" {
		return carriersOrDefault(carriers).EncodeLiteral(v.Literal, v.Carrier)
	}
	if v.IsString {
		if isEntity(element) {
			return wire.NewMsg(map[int][]any{wire.VarValueFieldEntityRefValue: wire.S1(v.Str)})
		}
		return wire.VarValueString(v.Str)
	}
	if boxed {
		return int64Val(uint64(v.Integer))
	}
	return wire.VarValueInt(v.Integer)
}

func (c *GraphCtx) lowerFunctionValue(value irpkg.FunctionValue) *wire.Msg {
	receiver := wire.NewMsg(map[int][]any{})
	if value.Receiver != nil {
		receiver = c.LowerOperand(*value.Receiver)
		if receiver == nil {
			return nil
		}
	}
	return wire.NewMsg(map[int][]any{
		wire.VarValueFieldListValue: wire.MsgsToAny([]*wire.Msg{
			receiver, wire.VarValueString(value.Graph), wire.VarValueInt(int64(value.Slot)),
		}),
		wire.VarValueFieldIsFuncPoint: wire.V64(1),
	})
}

func (c *GraphCtx) lowerCall(ir irpkg.CallIR) *wire.Msg {
	f := ir.Target
	var receiver *wire.Msg
	if ir.Indirect != nil {
		receiver = c.LowerOperand(*ir.Indirect)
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
		v := c.LowerOperand(op)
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
		op = c.Opcodes.InvokeFunctionValue
		if ir.Mode == irpkg.CallStart {
			op = c.Opcodes.StartFunctionValue
		}
		operands = []*wire.Msg{receiver, wire.ListVal(args)}
	case f.GraphID != "":
		op = c.Opcodes.InvokeGraphFunc
		if ir.Mode == irpkg.CallStart {
			op = c.Opcodes.StartGraphFunc
		}
		operands = []*wire.Msg{receiver, wire.VarValueString(f.GraphID), wire.VarValueString(f.Position), wire.ListVal(args)}
	default:
		op = c.Opcodes.InvokeLocalFunc
		if ir.Mode == irpkg.CallStart {
			op = c.Opcodes.InvokeLocalFuncAsync
		}
		operands = []*wire.Msg{wire.VarValueString(f.Position), wire.ListVal(args)}
	}
	call := wire.Caller(ir.Position, "Invoke "+f.Name, op, operands, nil)
	if ir.ResultID != 0 {
		call.V[wire.FuncCallerFieldReturnType] = wire.V64(ir.ResultID)
	}
	return call
}

// Opcode constants live in opcodes.go.

func (c *GraphCtx) bindStatementCall(cs *syntax.Node) *irpkg.CallIR {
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
func literalVarValue(text, typeText string, c *GraphCtx) *wire.Msg {
	v := c.carriers().EncodeLiteral(text, typeText)
	if v == nil && strings.TrimSpace(text) != "" {
		c.unres("literal:" + strings.TrimSpace(text))
	}
	return v
}

// Stock encodes a BigFloat literal as decimal mantissa * 10^exponent
// with trailing decimal zeros stripped (100 -> mantissa 1, exponent 2;
// 1.5 -> mantissa 15, exponent -1; -1 -> mantissa -1 as uint64).

func quaternionValue(values []float64) *wire.Msg { return wire.VarValueQuaternion(values) }

func floatVal(f float64) *wire.Msg { return wire.VarValueFloat(f) }

func vectorPayload(vals []float64) []byte { return wire.VectorPayload(vals) }

func vector3Value(x, y, z float64) *wire.Msg { return wire.VarValueVector3(x, y, z) }

func vector2Value(x, y float64) *wire.Msg { return wire.VarValueVector2(x, y) }
