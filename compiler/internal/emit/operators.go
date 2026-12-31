package emit

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// Operator wire matrix. Every operator
// decision on the emit side — binary op -> opcode/selector/
// return carrier, compound assign op -> base binary op, setter
// mode per target carrier, vector intrinsic token, unary wire
// shape — is declared as data in this file; the dispatchers
// below only look rows up. Typing/promotion results arrive
// already decided by sema (sema/operator_matrix.go); emit owns
// opcode selection, parameter order, and return-pin shape.
// Compound assignment reuses the same rows via the assign-op
// binary mapping tables here (mirror of ast.AssignOp.Binary;
// emit does not import frontend/ast).

// operatorRow is one row of the binary operator table: binary
// op -> opcode (dialect), selector, result carrier shape.
type operatorRow struct {
	op       ir.BinaryOp
	opcode   dialect.Opcode
	selector int64
	ret      dialect.BuiltinType
	bitwise  bool
}

// operatorByOp is indexed by the dense dialect.BinaryOp
// values: O(1) lookup, zero row = no wire op.
var operatorByOp = [int(dialect.OpShr) + 1]operatorRow{
	ir.OpLt:     {op: ir.OpLt, opcode: dialect.OpCompare, selector: 1, ret: dialect.BuiltinBool},
	ir.OpLte:    {op: ir.OpLte, opcode: dialect.OpCompare, selector: 2, ret: dialect.BuiltinBool},
	ir.OpGte:    {op: ir.OpGte, opcode: dialect.OpCompare, selector: 3, ret: dialect.BuiltinBool},
	ir.OpGt:     {op: ir.OpGt, opcode: dialect.OpCompare, selector: 4, ret: dialect.BuiltinBool},
	ir.OpEq:     {op: ir.OpEq, opcode: dialect.OpCompare, selector: 5, ret: dialect.BuiltinBool},
	ir.OpNeq:    {op: ir.OpNeq, opcode: dialect.OpCompare, selector: 6, ret: dialect.BuiltinBool},
	ir.OpAnd:    {op: ir.OpAnd, opcode: dialect.OpCompare, selector: 7, ret: dialect.BuiltinBool},
	ir.OpOr:     {op: ir.OpOr, opcode: dialect.OpCompare, selector: 8, ret: dialect.BuiltinBool},
	ir.OpAdd:    {op: ir.OpAdd, opcode: dialect.OpArithmetic, selector: 1, ret: dialect.BuiltinNumber},
	ir.OpSub:    {op: ir.OpSub, opcode: dialect.OpArithmetic, selector: 2, ret: dialect.BuiltinNumber},
	ir.OpMul:    {op: ir.OpMul, opcode: dialect.OpArithmetic, selector: 3, ret: dialect.BuiltinNumber},
	ir.OpDiv:    {op: ir.OpDiv, opcode: dialect.OpArithmetic, selector: 4, ret: dialect.BuiltinNumber},
	ir.OpMod:    {op: ir.OpMod, opcode: dialect.OpArithmetic, selector: 5, ret: dialect.BuiltinNumber},
	ir.OpBitAnd: {op: ir.OpBitAnd, opcode: dialect.OpBitwiseCommon, selector: 6, ret: dialect.BuiltinInt, bitwise: true},
	ir.OpBitOr:  {op: ir.OpBitOr, opcode: dialect.OpBitwiseCommon, selector: 7, ret: dialect.BuiltinInt, bitwise: true},
	ir.OpBitXor: {op: ir.OpBitXor, opcode: dialect.OpBitwiseCommon, selector: 8, ret: dialect.BuiltinInt, bitwise: true},
	ir.OpShl:    {op: ir.OpShl, opcode: dialect.OpBitwiseCommon, selector: 9, ret: dialect.BuiltinInt, bitwise: true},
	ir.OpShr:    {op: ir.OpShr, opcode: dialect.OpBitwiseCommon, selector: 10, ret: dialect.BuiltinInt, bitwise: true},
}

func operatorInfo(op ir.BinaryOp) (operatorRow, bool) {
	if int(op) >= len(operatorByOp) {
		return operatorRow{}, false
	}
	row := operatorByOp[op]
	if row.op != op {
		return operatorRow{}, false
	}
	return row, true
}

// Compound assign ops map to their binary op through
// dialect.AssignOp.Binary — the shared vocabulary carries
// the method, so emit keeps no mirrored assignBaseTable.

// assignTokenByOp spells one assign op for diagnostics,
// indexed by the dense dialect.AssignOp values.
var assignTokenByOp = [int(dialect.AssignOpShr) + 1]string{
	ir.AssignOpEq:     "=",
	ir.AssignOpAdd:    "+=",
	ir.AssignOpSub:    "-=",
	ir.AssignOpMul:    "*=",
	ir.AssignOpDiv:    "/=",
	ir.AssignOpMod:    "%=",
	ir.AssignOpBitAnd: "&=",
	ir.AssignOpBitOr:  "|=",
	ir.AssignOpBitXor: "^=",
	ir.AssignOpShl:    "<<=",
	ir.AssignOpShr:    ">>=",
}

func assignOpToken(op ir.AssignOp) string {
	if int(op) < len(assignTokenByOp) && assignTokenByOp[op] != "" {
		return assignTokenByOp[op]
	}
	return "="
}

// The vector token bridges to dialect.VectorABI.BinaryByToken,
// which keys intrinsics by written token so emit never
// imports frontend/ast for enum keys.
// vectorTokenByOp is indexed by the dense dialect.BinaryOp
// values; empty cell = not a vector op.
var vectorTokenByOp = [int(dialect.OpShr) + 1]string{
	ir.OpAdd: "+",
	ir.OpSub: "-",
	ir.OpMul: "*",
}

func vectorToken(op ir.BinaryOp) (string, bool) {
	if int(op) < len(vectorTokenByOp) && vectorTokenByOp[op] != "" {
		return vectorTokenByOp[op], true
	}
	return "", false
}

// isCompoundAssignOp reports whether op is a compound assign
// (everything except plain "="). Single owner for the check.
func isCompoundAssignOp(op ir.AssignOp) bool {
	return op != ir.AssignOpEq
}

// compoundIsStringAdd reports the string-concat compound case:
// += on a string-domain target lowers through the Connect
// concat rewrite instead of a setter arithmetic mode. Single
// owner for the predicate (assignmentMode + the assign.go
// rewrite sites).
func compoundIsStringAdd(t ir.TypeRef, op ir.AssignOp) bool {
	return op == ir.AssignOpAdd && t.IsString()
}

// assignmentMode maps a compound-assign op to the stock setter
// mode: plain "=" is 0; arithmetic
// compounds need a numeric carrier, bitwise compounds need
// int. Selectors are the operator table's.
func assignmentMode(t ir.TypeRef, op ir.AssignOp) (int64, bool) {
	if op == ir.AssignOpEq {
		return 0, true
	}
	base, ok := op.Binary()
	if !ok {
		return 0, false
	}
	row, ok := operatorInfo(base)
	if !ok {
		return 0, false
	}
	if compoundIsStringAdd(t, op) {
		return 0, true
	}
	carrier := carrierOf(t)
	if row.bitwise {
		if carrier == dialect.BuiltinInt {
			return row.selector, true
		}
		return 0, false
	}
	if crow, ok := dialect.CarrierOf(carrier); ok && crow.Numeric {
		return row.selector, true
	}
	return 0, false
}

func (b *builder) stringConcatValue(span contract.Span, current, rhs *wire.Msg) *wire.Msg {
	id, ok := b.apiID("", "Connect")
	if !ok {
		b.diag(RuleEmitMissingID, span, "string concat Connect API unresolved")
		return nil
	}
	m := callerMsg(b.posString(span), "Invoke Connect", id, []*wire.Msg{current, rhs}, nil)
	if sid, ok := pinOf(dialect.BuiltinString); ok {
		m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(sid))
	}
	return funcVal(m)
}

// unaryShape classifies the wire lowering of one unary op.
// The table below is the only place ir.UnaryOp values are
// dispatched on; emitUnary switches on the shape.
type unaryShape uint8

const (
	unaryNone unaryShape = iota
	unaryNot
	unaryNegMul
	unaryPassthrough
	unaryBitNot
)

// unaryShapeByOp is indexed by the dense dialect.UnaryOp
// values; unaryNone = no wire shape.
var unaryShapeByOp = [int(dialect.UnaryBitNot) + 1]unaryShape{
	ir.OpNot:    unaryNot,
	ir.OpNeg:    unaryNegMul,
	ir.OpPos:    unaryPassthrough,
	ir.OpBitNot: unaryBitNot,
}

func unaryShapeOf(op ir.UnaryOp) (unaryShape, bool) {
	if int(op) >= len(unaryShapeByOp) {
		return unaryNone, false
	}
	shape := unaryShapeByOp[op]
	return shape, shape != unaryNone
}

func (b *builder) emitUnary(fc *fnCtx, span contract.Span, op ir.UnaryOp, operand *ir.Expr) *wire.Msg {
	v := b.emitValueExpr(fc, operand)
	shape, ok := unaryShapeOf(op)
	if !ok {
		b.unsupported(span, "unary op %d unsupported", op)
		return wire.NewMsg(wire.MsgVarValue)
	}
	switch shape {
	case unaryNot:
		m := callerMsg(b.posString(span), dialect.OpNot.CallerName(), b.opcode(dialect.OpNot, span), []*wire.Msg{v}, nil)
		if id, ok := pinOf(dialect.BuiltinBool); ok {
			m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
		}
		return funcVal(m)
	case unaryNegMul:
		// Unary minus lowers through Arithmetic(-1 * v);
		// selector from OpMul, ReturnType Number.
		mulRow, _ := operatorInfo(ir.OpMul)
		m := callerMsg(b.posString(span), dialect.OpArithmetic.CallerName(), b.opcode(dialect.OpArithmetic, span),
			[]*wire.Msg{wire.VarValueInt(-1), wire.VarValueInt(mulRow.selector), v}, nil)
		if id, ok := pinOf(dialect.BuiltinNumber); ok {
			m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
		} else if id, ok := b.storageTypeIDOK(operand.Type); ok && id != 0 {
			m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
		}
		return funcVal(m)
	case unaryPassthrough:
		return v
	case unaryBitNot:
		// Stock shape (lab S005): BitwiseNot (118), one param,
		// int return pin. Operand int-only enforced by sema.
		m := callerMsg(b.posString(span), dialect.OpBitwiseNot.CallerName(), b.opcode(dialect.OpBitwiseNot, span), []*wire.Msg{v}, nil)
		if id, ok := pinOf(dialect.BuiltinInt); ok {
			m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
		}
		return funcVal(m)
	}
	return wire.NewMsg(wire.MsgVarValue)
}

func (b *builder) emitBinary(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.BinaryPayload)
	l := b.emitValueExpr(fc, p.Left)
	r := b.emitValueExpr(fc, p.Right)
	opPos := p.OpSpan
	if b.posString(opPos) == "" {
		opPos = e.Span
	}
	return b.emitBinaryValues(fc, opPos, p.Left.Span, p.Op, l, r, p.Left.Type, p.Right.Type, e.Type)
}

// emitVectorBinary lowers a Math.fcc vector binary intrinsic.
func (b *builder) emitVectorBinary(span contract.Span, spec dialect.VectorABI, iname string, first, second *wire.Msg, retType ir.TypeRef) (*wire.Msg, bool) {
	id, ok := b.apiID("Math.fcc", iname)
	if !ok {
		return nil, false
	}
	m := callerMsg(b.posString(span), "Invoke "+iname, id, []*wire.Msg{first, second}, nil)
	if tid := b.storageTypeID(retType); tid != 0 {
		m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(tid))
	}
	return funcVal(m), true
}

// emitVectorDiv encodes vector/scalar and scalar/vector
// division as stock does (probes 2026-12-31, seed I6P42):
// one scalar Arithmetic reciprocal (1/x) feeding the Mul
// scale intrinsic, vector operand first either way. It
// reports false when neither side is a Vector2/Vector3
// carrier with a numeric scalar opposite, leaving the
// scalar operator table to decide.
func (b *builder) emitVectorDiv(fc *fnCtx, span contract.Span, l, r *wire.Msg, lTyp, rTyp ir.TypeRef) (*wire.Msg, bool) {
	lc, rc := carrierOf(lTyp), carrierOf(rTyp)
	reciprocal := func(scalarMsg *wire.Msg, scalarTyp ir.TypeRef) *wire.Msg {
		one := scalarType(dialect.BuiltinFloat)
		return b.emitBinaryValues(fc, span, span, ir.OpDiv, wire.VarValueFloat(1), scalarMsg, one, scalarTyp, one)
	}
	if spec, ok := dialect.VectorABISpec(lc); ok && lc != dialect.BuiltinUnknown {
		if row, ok2 := dialect.CarrierOf(rc); ok2 && row.Numeric {
			if iname, has := spec.BinaryByToken("*"); has {
				return b.emitVectorBinary(span, spec, iname, l, reciprocal(r, rTyp), lTyp)
			}
		}
	}
	if spec, ok := dialect.VectorABISpec(rc); ok && rc != dialect.BuiltinUnknown {
		if row, ok2 := dialect.CarrierOf(lc); ok2 && row.Numeric {
			if iname, has := spec.BinaryByToken("*"); has {
				return b.emitVectorBinary(span, spec, iname, r, reciprocal(l, lTyp), rTyp)
			}
		}
	}
	return nil, false
}

// emitBinaryValues shapes one binary caller from pre-lowered
// operands: vector intrinsics first, then string concat, then
// the operator table (compare/arithmetic [l, sel, r];
// bitwise [l, r, sel] with f1 at the left operand).
func (b *builder) emitBinaryValues(fc *fnCtx, span, leftPos contract.Span, op ir.BinaryOp, l, r *wire.Msg, lTyp, rTyp, resultType ir.TypeRef) *wire.Msg {
	if op == ir.OpDiv {
		if msg, ok := b.emitVectorDiv(fc, span, l, r, lTyp, rTyp); ok {
			return msg
		}
	}
	if tok, isVecOp := vectorToken(op); isVecOp {
		lc, rc := carrierOf(lTyp), carrierOf(rTyp)
		if spec, ok := dialect.VectorABISpec(lc); ok && lc == rc && lc != dialect.BuiltinUnknown {
			if op == ir.OpMul {
				b.unsupported(span, "binary * on vectors %s", lc.Name())
				return wire.NewMsg(wire.MsgVarValue)
			}
			if iname, has := spec.BinaryByToken(tok); has {
				if msg, ok2 := b.emitVectorBinary(span, spec, iname, l, r, lTyp); ok2 {
					return msg
				}
			}
		}
		if op == ir.OpMul {
			if spec, ok := dialect.VectorABISpec(rc); ok && rc != dialect.BuiltinUnknown {
				if row, ok2 := dialect.CarrierOf(lc); ok2 && row.Numeric {
					if iname, has := spec.BinaryByToken(tok); has {
						if msg, ok2 := b.emitVectorBinary(span, spec, iname, r, l, rTyp); ok2 {
							return msg
						}
					}
				}
			}
			if spec, ok := dialect.VectorABISpec(lc); ok && lc != dialect.BuiltinUnknown {
				if row, ok2 := dialect.CarrierOf(rc); ok2 && row.Numeric {
					if iname, has := spec.BinaryByToken(tok); has {
						if msg, ok2 := b.emitVectorBinary(span, spec, iname, l, r, lTyp); ok2 {
							return msg
						}
					}
				}
			}
		}
	}
	row, ok := operatorInfo(op)
	if !ok {
		b.unsupported(span, "binary op %d unsupported", op)
		return wire.NewMsg(wire.MsgVarValue)
	}
	if op == ir.OpAdd && (lTyp.IsString() || rTyp.IsString()) {
		if concat := b.stringConcatValue(span, l, r); concat != nil {
			return concat
		}
		return wire.NewMsg(wire.MsgVarValue)
	}
	var params []*wire.Msg
	pos := span
	if row.bitwise {
		params = []*wire.Msg{l, r, wire.VarValueInt(row.selector)}
		pos = leftPos
	} else {
		params = []*wire.Msg{l, wire.VarValueInt(row.selector), r}
	}
	m := callerMsg(b.posString(pos), row.opcode.CallerName(), b.opcode(row.opcode, pos), params, nil)
	if id, ok := pinOf(row.ret); ok {
		m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
	} else if id, ok := b.storageTypeIDOK(resultType); ok && id != 0 {
		m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
	} else {
		b.diag(RuleEmitMissingID, span, "binary result type %s unresolved", row.ret.Name())
	}
	return funcVal(m)
}
