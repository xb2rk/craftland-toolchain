package emit

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/wire"
)

// operatorRow is one row of the single operator table: binary
// op → opcode (dialect), selector, result carrier shape.
// Compound assignment reuses the same rows via the assign-op
// binary mapping in package ast (AssignOp.Binary).
type operatorRow struct {
	op       ir.BinaryOp
	opcode   dialect.Opcode
	selector int64
	ret      dialect.BuiltinType
	bitwise  bool
}

var operatorTable = []operatorRow{
	{ir.OpLt, dialect.OpCompare, 1, dialect.BuiltinBool, false},
	{ir.OpLte, dialect.OpCompare, 2, dialect.BuiltinBool, false},
	{ir.OpGte, dialect.OpCompare, 3, dialect.BuiltinBool, false},
	{ir.OpGt, dialect.OpCompare, 4, dialect.BuiltinBool, false},
	{ir.OpEq, dialect.OpCompare, 5, dialect.BuiltinBool, false},
	{ir.OpNeq, dialect.OpCompare, 6, dialect.BuiltinBool, false},
	{ir.OpAnd, dialect.OpCompare, 7, dialect.BuiltinBool, false},
	{ir.OpOr, dialect.OpCompare, 8, dialect.BuiltinBool, false},
	{ir.OpAdd, dialect.OpArithmetic, 1, dialect.BuiltinNumber, false},
	{ir.OpSub, dialect.OpArithmetic, 2, dialect.BuiltinNumber, false},
	{ir.OpMul, dialect.OpArithmetic, 3, dialect.BuiltinNumber, false},
	{ir.OpDiv, dialect.OpArithmetic, 4, dialect.BuiltinNumber, false},
	{ir.OpMod, dialect.OpArithmetic, 5, dialect.BuiltinNumber, false},
	{ir.OpBitAnd, dialect.OpBitwiseCommon, 6, dialect.BuiltinInt, true},
	{ir.OpBitOr, dialect.OpBitwiseCommon, 7, dialect.BuiltinInt, true},
	{ir.OpBitXor, dialect.OpBitwiseCommon, 8, dialect.BuiltinInt, true},
	{ir.OpShl, dialect.OpBitwiseCommon, 9, dialect.BuiltinInt, true},
	{ir.OpShr, dialect.OpBitwiseCommon, 10, dialect.BuiltinInt, true},
}

func operatorInfo(op ir.BinaryOp) (operatorRow, bool) {
	for _, r := range operatorTable {
		if r.op == op {
			return r, true
		}
	}
	return operatorRow{}, false
}

// assignBaseBinaryOp maps a compound assign op to its binary
// operator (IR-local mirror of ast.AssignOp.Binary; emit does
// not import frontend/ast).
func assignBaseBinaryOp(op ir.AssignOp) (ir.BinaryOp, bool) {
	switch op {
	case ir.AssignOpAdd:
		return ir.OpAdd, true
	case ir.AssignOpSub:
		return ir.OpSub, true
	case ir.AssignOpMul:
		return ir.OpMul, true
	case ir.AssignOpDiv:
		return ir.OpDiv, true
	case ir.AssignOpMod:
		return ir.OpMod, true
	case ir.AssignOpBitAnd:
		return ir.OpBitAnd, true
	case ir.AssignOpBitOr:
		return ir.OpBitOr, true
	case ir.AssignOpBitXor:
		return ir.OpBitXor, true
	case ir.AssignOpShl:
		return ir.OpShl, true
	case ir.AssignOpShr:
		return ir.OpShr, true
	}
	return 0, false
}

func vectorToken(op ir.BinaryOp) (string, bool) {
	switch op {
	case ir.OpAdd:
		return "+", true
	case ir.OpSub:
		return "-", true
	case ir.OpMul:
		return "*", true
	}
	return "", false
}

func assignOpToken(op ir.AssignOp) string {
	switch op {
	case ir.AssignOpEq:
		return "="
	case ir.AssignOpAdd:
		return "+="
	case ir.AssignOpSub:
		return "-="
	case ir.AssignOpMul:
		return "*="
	case ir.AssignOpDiv:
		return "/="
	case ir.AssignOpMod:
		return "%="
	case ir.AssignOpBitAnd:
		return "&="
	case ir.AssignOpBitOr:
		return "|="
	case ir.AssignOpBitXor:
		return "^="
	case ir.AssignOpShl:
		return "<<="
	case ir.AssignOpShr:
		return ">>="
	}
	return "="
}

// assignmentMode maps a compound-assign op to the stock setter
// mode (V1 propertyAssignmentMode): plain "=" is 0; arithmetic
// compounds need a numeric carrier, bitwise compounds need
// int. Selectors are the operator table's.
func assignmentMode(t ir.TypeRef, op ir.AssignOp) (int64, bool) {
	if op == ir.AssignOpEq {
		return 0, true
	}
	base, ok := assignBaseBinaryOp(op)
	if !ok {
		return 0, false
	}
	row, ok := operatorInfo(base)
	if !ok {
		return 0, false
	}
	carrier := carrierOf(t)
	if base == ir.OpAdd && t.IsString() {
		return 0, true
	}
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

func (b *builder) emitUnary(fc *fnCtx, span contract.Span, op ir.UnaryOp, operand *ir.Expr) *wire.Msg {
	v := b.emitValueExpr(fc, operand)
	switch op {
	case ir.OpNot:
		m := callerMsg(b.posString(span), dialect.OpNot.CallerName(), b.opcode(dialect.OpNot, span), []*wire.Msg{v}, nil)
		if id, ok := pinOf(dialect.BuiltinBool); ok {
			m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
		}
		return funcVal(m)
	case ir.OpNeg:
		// Unary minus lowers through Arithmetic(-1 * v) (V1
		// lowerBinary); selector from OpMul, ReturnType Number.
		mulRow, _ := operatorInfo(ir.OpMul)
		m := callerMsg(b.posString(span), dialect.OpArithmetic.CallerName(), b.opcode(dialect.OpArithmetic, span),
			[]*wire.Msg{wire.VarValueInt(-1), wire.VarValueInt(mulRow.selector), v}, nil)
		if id, ok := pinOf(dialect.BuiltinNumber); ok {
			m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
		} else if id, ok := b.storageTypeIDOK(operand.Type); ok && id != 0 {
			m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
		}
		return funcVal(m)
	case ir.OpPos:
		return v
	case ir.OpBitNot:
		// Stock shape (lab S005): BitwiseNot (118), one param,
		// int return pin. Operand int-only enforced by sema.
		m := callerMsg(b.posString(span), dialect.OpBitwiseNot.CallerName(), b.opcode(dialect.OpBitwiseNot, span), []*wire.Msg{v}, nil)
		if id, ok := pinOf(dialect.BuiltinInt); ok {
			m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
		}
		return funcVal(m)
	default:
		b.unsupported(span, "unary op %d unsupported", op)
		return wire.NewMsg(wire.MsgVarValue)
	}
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
func (b *builder) emitVectorBinary(span contract.Span, spec sema.VectorABI, iname string, first, second *wire.Msg, retType ir.TypeRef) (*wire.Msg, bool) {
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

// emitBinaryValues shapes one binary caller from pre-lowered
// operands: vector intrinsics first, then string concat, then
// the operator table (compare/arithmetic [l, sel, r];
// bitwise [l, r, sel] with f1 at the left operand).
func (b *builder) emitBinaryValues(fc *fnCtx, span, leftPos contract.Span, op ir.BinaryOp, l, r *wire.Msg, lTyp, rTyp, resultType ir.TypeRef) *wire.Msg {
	_ = fc
	if tok, isVecOp := vectorToken(op); isVecOp {
		lc, rc := carrierOf(lTyp), carrierOf(rTyp)
		if spec, ok := sema.VectorABISpec(sema.ScalarType(lc)); ok && lc == rc && lc != dialect.BuiltinUnknown {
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
			if spec, ok := sema.VectorABISpec(sema.ScalarType(rc)); ok && rc != dialect.BuiltinUnknown {
				if row, ok2 := dialect.CarrierOf(lc); ok2 && row.Numeric {
					if iname, has := spec.BinaryByToken(tok); has {
						if msg, ok2 := b.emitVectorBinary(span, spec, iname, r, l, rTyp); ok2 {
							return msg
						}
					}
				}
			}
			if spec, ok := sema.VectorABISpec(sema.ScalarType(lc)); ok && lc != dialect.BuiltinUnknown {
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
