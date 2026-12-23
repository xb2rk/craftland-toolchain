package bind

import (
	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/syntax"
)

// binaryOpSpec identifies an operator by opcode *name* plus its
// selector within that opcode. The numeric opcode is resolved from
// the active generation's OpcodeTable at bind time — baking numbers
// into a package-level map would pin every generation to OB56.
type binaryOpSpec struct {
	opcode   string
	selector int64
}

var binaryOperators = map[string]binaryOpSpec{
	"<":  {opcode: "Compare", selector: 1},
	"<=": {opcode: "Compare", selector: 2},
	">=": {opcode: "Compare", selector: 3},
	">":  {opcode: "Compare", selector: 4},
	"==": {opcode: "Compare", selector: 5},
	"!=": {opcode: "Compare", selector: 6},
	"&&": {opcode: "Compare", selector: 7},
	"||": {opcode: "Compare", selector: 8},
	"+":  {opcode: "Arithmetic", selector: 1},
	"-":  {opcode: "Arithmetic", selector: 2},
	"*":  {opcode: "Arithmetic", selector: 3},
	"/":  {opcode: "Arithmetic", selector: 4},
	"%":  {opcode: "Arithmetic", selector: 5},
	"&":  {opcode: "BitwiseCommon", selector: 6},
	"|":  {opcode: "BitwiseCommon", selector: 7},
	"^":  {opcode: "BitwiseCommon", selector: 8},
	"<<": {opcode: "BitwiseCommon", selector: 9},
	">>": {opcode: "BitwiseCommon", selector: 10},
}

// binaryOp resolves one operator token against this graph's opcode
// table. Unknown tokens return the zero BinaryOperator (map-miss
// semantics preserved from the previous package-level table).
func (c *GraphCtx) binaryOp(token string) irpkg.BinaryOperator {
	op, _ := c.binaryOpSpec(token)
	return op
}

// binaryOpWithTable resolves an operator against an explicit table
// for free functions that have no GraphCtx (property assignment mode).
func binaryOpWithTable(t OpcodeTable, token string) irpkg.BinaryOperator {
	spec, ok := binaryOperators[token]
	if !ok {
		return irpkg.BinaryOperator{}
	}
	return irpkg.BinaryOperator{Op: t.ByName(spec.opcode), Selector: spec.selector}
}

func carriersOrDefault(reg *carrier.Registry) *carrier.Registry {
	if reg != nil {
		return reg
	}
	return carrier.Table
}

func (c *GraphCtx) binaryOpSpec(token string) (irpkg.BinaryOperator, bool) {
	spec, ok := binaryOperators[token]
	if !ok {
		return irpkg.BinaryOperator{}, false
	}
	return irpkg.BinaryOperator{Op: c.Opcodes.ByName(spec.opcode), Selector: spec.selector}, true
}

func (c *GraphCtx) bindOperator(n *syntax.Node) (irpkg.TypedOperand, bool) {
	if n == nil || n.Kind != syntax.KindExpression {
		return irpkg.TypedOperand{}, false
	}
	k := n.Children
	if len(k) == 2 && k[0].Tok == "!" {
		v, ok := c.bindOperand(k[1])
		return irpkg.TypedOperand{Typ: "bool", Operator: &irpkg.OperatorIR{Pos: c.pos(k[0]), Left: v, Not: true}}, ok
	}
	if len(k) == 2 && k[0].Tok == "-" {
		v, ok := c.bindOperand(k[1])
		if !ok || !(numberType(v.Typ) || v.Typ == "BigFloat") {
			return irpkg.TypedOperand{}, false
		}
		minusOne := irpkg.TypedOperand{Typ: "int", Literal: "-1"}
		return irpkg.TypedOperand{Typ: v.Typ, Operator: &irpkg.OperatorIR{
			Binary: c.binaryOp("*"), Pos: c.pos(k[0]), Left: minusOne, Right: v,
		}}, true
	}
	if len(k) != 3 {
		return irpkg.TypedOperand{}, false
	}
	if k[0].Tok == "(" && k[2].Tok == ")" {
		return c.bindOperand(k[1])
	}
	token := tokTextJoined(k[1])
	_, known := binaryOperators[token]
	if !known || k[0].Kind != syntax.KindExpression || k[2].Kind != syntax.KindExpression {
		return irpkg.TypedOperand{}, false
	}
	l, lOK := c.bindOperand(k[0])
	r, rOK := c.bindAfter([]irpkg.TypedOperand{l}, k[2], "")
	if !lOK || !rOK {
		return irpkg.TypedOperand{}, false
	}
	if value, ok := c.bindVectorOperator(token, c.pos(tokAt(k[1])), l, r); ok {
		return value, true
	}
	return c.bindBinaryOperator(token, c.pos(tokAt(k[1])), c.pos(tokAt(k[0])), l, r)
}

// A compound write uses the same scalar operator as its read/compute/write
// expression, with the write site as the position of the generated operation.
func (c *GraphCtx) bindBinaryOperator(token, pos, leftPos string, l, r irpkg.TypedOperand) (irpkg.TypedOperand, bool) {
	return c.bindBinaryOperatorMode(token, pos, leftPos, l, r, false)
}

// bindCompoundOperator serves indexed compound updates, whose
// read-compute-write lowering accepts int64 arithmetic even though
// stock rejects int64 in arithmetic expressions.
func (c *GraphCtx) bindCompoundOperator(token, pos, leftPos string, l, r irpkg.TypedOperand) (irpkg.TypedOperand, bool) {
	return c.bindBinaryOperatorMode(token, pos, leftPos, l, r, true)
}

func (c *GraphCtx) bindBinaryOperatorMode(token, pos, leftPos string, l, r irpkg.TypedOperand, allowInt64 bool) (irpkg.TypedOperand, bool) {
	op, known := c.binaryOpSpec(token)
	if !known {
		return irpkg.TypedOperand{}, false
	}
	if token == "+" && (l.Typ == "string" || r.Typ == "string") {
		return irpkg.TypedOperand{Typ: "string", Operator: &irpkg.OperatorIR{Pos: pos, Left: l, Right: r, Concat: true}}, true
	}
	typ := l.Typ
	switch op.Op {
	case c.Opcodes.BitwiseCommon:
		if l.Typ != "int" || r.Typ != "int" {
			return irpkg.TypedOperand{}, false
		}
		pos = leftPos
	case c.Opcodes.Arithmetic:
		numeric := func(typ string) bool {
			return numericForArithmetic(typ) || allowInt64 && typ == "int64"
		}
		if !numeric(l.Typ) || !numeric(r.Typ) ||
			token == "%" && (l.Typ == "BigFloat" || r.Typ == "BigFloat") {
			return irpkg.TypedOperand{}, false
		}
		if l.Typ == "BigFloat" || r.Typ == "BigFloat" {
			typ = "BigFloat"
		} else if l.Typ == "float" || r.Typ == "float" {
			typ = "float"
		} else if l.Typ == "Number" || r.Typ == "Number" {
			typ = "Number"
		} else if allowInt64 && (l.Typ == "int64" || r.Typ == "int64") {
			typ = "int64"
		}
	case c.Opcodes.Compare:
		switch token {
		case "==", "!=":
			// OB56 accepts equality between unrelated types with a warning.
		case "&&", "||":
			if l.Typ != "bool" || r.Typ != "bool" {
				return irpkg.TypedOperand{}, false
			}
		default:
			if !c.canOrder(l) || !c.canOrder(r) {
				return irpkg.TypedOperand{}, false
			}
		}
		typ = "bool"
	}
	return irpkg.TypedOperand{Typ: typ, Operator: &irpkg.OperatorIR{Binary: op, Pos: pos, Left: l, Right: r}}, true
}

// Stock arithmetic expressions accept int, float, Number and BigFloat
// operands; int64 is rejected (Error_NonNumericForArithmetic), and the
// modulus operator additionally rejects BigFloat.
func numericForArithmetic(typ string) bool {
	return numberType(typ) || typ == "BigFloat"
}

func (c *GraphCtx) canOrder(value irpkg.TypedOperand) bool {
	if value.IsNil || numberType(value.Typ) || c.carriers().IsNumeric(value.Typ) {
		return true
	}
	file := value.Source.File
	if file == "" {
		file = c.File
	}
	carrierName := c.scalarCarrier(file, value.Typ)
	return numberType(carrierName) || c.carriers().IsNumeric(carrierName)
}

func (c *GraphCtx) lowerOperator(op irpkg.OperatorIR) *wire.Msg {
	l := c.LowerOperand(op.Left)
	if op.Not {
		if l == nil {
			return nil
		}
		f := wire.Caller(op.Pos, "Invoke Not", c.Opcodes.Not, []*wire.Msg{l}, nil)
		f.V[wire.FuncCallerFieldReturnType] = wire.V64(carrier.PinBool)
		return f
	}
	r := c.LowerOperand(op.Right)
	if op.Concat {
		id, ok := c.BS.UniqueAPI("Connect")
		if !ok || l == nil || r == nil {
			c.unres("string-connect:" + op.Pos)
			return nil
		}
		f := wire.Caller(op.Pos, "Invoke Connect", id, []*wire.Msg{l, r}, nil)
		f.V[wire.FuncCallerFieldReturnType] = wire.V64(carrier.PinString)
		return f
	}
	return c.lowerBinary(op.Binary, op.Pos, l, r)
}

func (c *GraphCtx) lowerBinary(op irpkg.BinaryOperator, pos string, left, right *wire.Msg) *wire.Msg {
	if left == nil || right == nil {
		c.unres("binary-operand:" + pos)
		return nil
	}
	var name string
	var ret uint64
	params := []*wire.Msg{left, wire.VarValueInt(op.Selector), right}
	switch op.Op {
	case c.Opcodes.Compare:
		name, ret = "Invoke Compare", carrier.PinBool
	case c.Opcodes.Arithmetic:
		name, ret = "Invoke Arithmetic", c.numberTypeID()
	case c.Opcodes.BitwiseCommon:
		name, ret = "Invoke BitwiseCommon", carrier.PinInt
		params = []*wire.Msg{left, right, wire.VarValueInt(op.Selector)}
	default:
		return nil
	}
	f := wire.Caller(pos, name, op.Op, params, nil)
	f.V[wire.FuncCallerFieldReturnType] = wire.V64(ret)
	return f
}
