package compiler

import (
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/syntax"
)

type binaryOperator struct {
	op       uint64
	selector int64
}

type operatorIR struct {
	binary      binaryOperator
	pos         string
	left, right typedOperand
	not, concat bool
}

var binaryOperators = map[string]binaryOperator{
	"<":  {opCompare, 1},
	"<=": {opCompare, 2},
	">=": {opCompare, 3},
	">":  {opCompare, 4},
	"==": {opCompare, 5},
	"!=": {opCompare, 6},
	"&&": {opCompare, 7},
	"||": {opCompare, 8},
	"+":  {opArithmetic, 1},
	"-":  {opArithmetic, 2},
	"*":  {opArithmetic, 3},
	"/":  {opArithmetic, 4},
	"%":  {opArithmetic, 5},
	"&":  {opBitwiseCommon, 6},
	"|":  {opBitwiseCommon, 7},
	"^":  {opBitwiseCommon, 8},
	"<<": {opBitwiseCommon, 9},
	">>": {opBitwiseCommon, 10},
}

func (c *graphCtx) bindOperator(n *syntax.Node) (typedOperand, bool) {
	if n == nil || n.Kind != syntax.KindExpression {
		return typedOperand{}, false
	}
	k := n.Children
	if len(k) == 2 && k[0].Tok == "!" {
		v, ok := c.bindOperand(k[1])
		return typedOperand{typ: "bool", operator: &operatorIR{pos: c.pos(k[0]), left: v, not: true}}, ok
	}
	if len(k) == 2 && k[0].Tok == "-" {
		v, ok := c.bindOperand(k[1])
		if !ok || !(numberType(v.typ) || v.typ == "BigFloat") {
			return typedOperand{}, false
		}
		minusOne := typedOperand{typ: "int", literal: "-1"}
		return typedOperand{typ: v.typ, operator: &operatorIR{
			binary: binaryOperators["*"], pos: c.pos(k[0]), left: minusOne, right: v,
		}}, true
	}
	if len(k) != 3 {
		return typedOperand{}, false
	}
	if k[0].Tok == "(" && k[2].Tok == ")" {
		return c.bindOperand(k[1])
	}
	token := tokTextJoined(k[1])
	_, known := binaryOperators[token]
	if !known || k[0].Kind != syntax.KindExpression || k[2].Kind != syntax.KindExpression {
		return typedOperand{}, false
	}
	l, lOK := c.bindOperand(k[0])
	r, rOK := c.bindAfter([]typedOperand{l}, k[2], "")
	if !lOK || !rOK {
		return typedOperand{}, false
	}
	if value, ok := c.bindVectorOperator(token, c.pos(tokAt(k[1])), l, r); ok {
		return value, true
	}
	return c.bindBinaryOperator(token, c.pos(tokAt(k[1])), c.pos(tokAt(k[0])), l, r)
}

// A compound write uses the same scalar operator as its read/compute/write
// expression, with the write site as the position of the generated operation.
func (c *graphCtx) bindBinaryOperator(token, pos, leftPos string, l, r typedOperand) (typedOperand, bool) {
	return c.bindBinaryOperatorMode(token, pos, leftPos, l, r, false)
}

// bindCompoundOperator serves indexed compound updates, whose
// read-compute-write lowering accepts int64 arithmetic even though
// stock rejects int64 in arithmetic expressions.
func (c *graphCtx) bindCompoundOperator(token, pos, leftPos string, l, r typedOperand) (typedOperand, bool) {
	return c.bindBinaryOperatorMode(token, pos, leftPos, l, r, true)
}

func (c *graphCtx) bindBinaryOperatorMode(token, pos, leftPos string, l, r typedOperand, allowInt64 bool) (typedOperand, bool) {
	op, known := binaryOperators[token]
	if !known {
		return typedOperand{}, false
	}
	if token == "+" && (l.typ == "string" || r.typ == "string") {
		return typedOperand{typ: "string", operator: &operatorIR{pos: pos, left: l, right: r, concat: true}}, true
	}
	typ := l.typ
	switch op.op {
	case opBitwiseCommon:
		if l.typ != "int" || r.typ != "int" {
			return typedOperand{}, false
		}
		pos = leftPos
	case opArithmetic:
		numeric := func(typ string) bool {
			return numericForArithmetic(typ) || allowInt64 && typ == "int64"
		}
		if !numeric(l.typ) || !numeric(r.typ) ||
			token == "%" && (l.typ == "BigFloat" || r.typ == "BigFloat") {
			return typedOperand{}, false
		}
		if l.typ == "BigFloat" || r.typ == "BigFloat" {
			typ = "BigFloat"
		} else if l.typ == "float" || r.typ == "float" {
			typ = "float"
		} else if l.typ == "Number" || r.typ == "Number" {
			typ = "Number"
		} else if allowInt64 && (l.typ == "int64" || r.typ == "int64") {
			typ = "int64"
		}
	case opCompare:
		switch token {
		case "==", "!=":
			// OB56 accepts equality between unrelated types with a warning.
		case "&&", "||":
			if l.typ != "bool" || r.typ != "bool" {
				return typedOperand{}, false
			}
		default:
			if !c.canOrder(l) || !c.canOrder(r) {
				return typedOperand{}, false
			}
		}
		typ = "bool"
	}
	return typedOperand{typ: typ, operator: &operatorIR{binary: op, pos: pos, left: l, right: r}}, true
}

// Stock arithmetic expressions accept int, float, Number and BigFloat
// operands; int64 is rejected (Error_NonNumericForArithmetic), and the
// modulus operator additionally rejects BigFloat.
func numericForArithmetic(typ string) bool {
	return numberType(typ) || typ == "BigFloat"
}

func (c *graphCtx) canOrder(value typedOperand) bool {
	if value.isNil || numberType(value.typ) || value.typ == "int64" || value.typ == "BigFloat" {
		return true
	}
	file := value.source.file
	if file == "" {
		file = c.file
	}
	carrier := c.scalarCarrier(file, value.typ)
	return numberType(carrier) || carrier == "int64"
}

func (c *graphCtx) lowerOperator(op operatorIR) *wire.Msg {
	l := c.lowerOperand(op.left)
	if op.not {
		if l == nil {
			return nil
		}
		f := caller(op.pos, "Invoke Not", opNot, []*wire.Msg{l}, nil)
		f.V[wire.FuncCallerFieldReturnType] = v64(scalarBool)
		return f
	}
	r := c.lowerOperand(op.right)
	if op.concat {
		id, ok := c.bs.uniqueAPI("Connect")
		if !ok || l == nil || r == nil {
			c.unres("string-connect:" + op.pos)
			return nil
		}
		f := caller(op.pos, "Invoke Connect", id, []*wire.Msg{l, r}, nil)
		f.V[wire.FuncCallerFieldReturnType] = v64(scalarString)
		return f
	}
	return c.lowerBinary(op.binary, op.pos, l, r)
}

func (c *graphCtx) lowerBinary(op binaryOperator, pos string, left, right *wire.Msg) *wire.Msg {
	if left == nil || right == nil {
		c.unres("binary-operand:" + pos)
		return nil
	}
	var name string
	var ret uint64
	params := []*wire.Msg{left, intVal(op.selector), right}
	switch op.op {
	case opCompare:
		name, ret = "Invoke Compare", scalarBool
	case opArithmetic:
		name, ret = "Invoke Arithmetic", c.numberTypeID()
	case opBitwiseCommon:
		name, ret = "Invoke BitwiseCommon", scalarInt
		params = []*wire.Msg{left, right, intVal(op.selector)}
	default:
		return nil
	}
	f := caller(pos, name, op.op, params, nil)
	f.V[wire.FuncCallerFieldReturnType] = v64(ret)
	return f
}
