package emit

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/wire"
)

// operatorRow is one row of the single operator table: binary token
// → opcode (by descriptor name), selector, result carrier shape.
// Compound assignment reuses the same rows via assignBaseBinaryOp.
type operatorRow struct {
	op       ast.BinaryOp
	name     string
	opcode   dialect.OpcodeName
	selector int64
	ret      dialect.BuiltinType // BuiltinUnknown = derive from result/operands
	bitwise  bool
}

var operatorTable = []operatorRow{
	{ast.OpLt, "Invoke Compare", dialect.OpCompare, 1, dialect.BuiltinBool, false},
	{ast.OpLte, "Invoke Compare", dialect.OpCompare, 2, dialect.BuiltinBool, false},
	{ast.OpGte, "Invoke Compare", dialect.OpCompare, 3, dialect.BuiltinBool, false},
	{ast.OpGt, "Invoke Compare", dialect.OpCompare, 4, dialect.BuiltinBool, false},
	{ast.OpEq, "Invoke Compare", dialect.OpCompare, 5, dialect.BuiltinBool, false},
	{ast.OpNeq, "Invoke Compare", dialect.OpCompare, 6, dialect.BuiltinBool, false},
	{ast.OpAnd, "Invoke Compare", dialect.OpCompare, 7, dialect.BuiltinBool, false},
	{ast.OpOr, "Invoke Compare", dialect.OpCompare, 8, dialect.BuiltinBool, false},
	{ast.OpAdd, "Invoke Arithmetic", dialect.OpArithmetic, 1, dialect.BuiltinUnknown, false},
	{ast.OpSub, "Invoke Arithmetic", dialect.OpArithmetic, 2, dialect.BuiltinUnknown, false},
	{ast.OpMul, "Invoke Arithmetic", dialect.OpArithmetic, 3, dialect.BuiltinUnknown, false},
	{ast.OpDiv, "Invoke Arithmetic", dialect.OpArithmetic, 4, dialect.BuiltinUnknown, false},
	{ast.OpMod, "Invoke Arithmetic", dialect.OpArithmetic, 5, dialect.BuiltinUnknown, false},
	{ast.OpBitAnd, "Invoke BitwiseCommon", dialect.OpBitwiseCommon, 6, dialect.BuiltinInt, true},
	{ast.OpBitOr, "Invoke BitwiseCommon", dialect.OpBitwiseCommon, 7, dialect.BuiltinInt, true},
	{ast.OpBitXor, "Invoke BitwiseCommon", dialect.OpBitwiseCommon, 8, dialect.BuiltinInt, true},
	{ast.OpShl, "Invoke BitwiseCommon", dialect.OpBitwiseCommon, 9, dialect.BuiltinInt, true},
	{ast.OpShr, "Invoke BitwiseCommon", dialect.OpBitwiseCommon, 10, dialect.BuiltinInt, true},
}

func operatorInfo(op ast.BinaryOp) (operatorRow, bool) {
	for _, r := range operatorTable {
		if r.op == op {
			return r, true
		}
	}
	return operatorRow{}, false
}

// assignBaseBinaryOp maps a compound assign op to its binary operator
// (single mapping shared by every compound-assign shape).
func assignBaseBinaryOp(op ast.AssignOp) (ast.BinaryOp, bool) {
	switch op {
	case ast.AssignOpAdd:
		return ast.OpAdd, true
	case ast.AssignOpSub:
		return ast.OpSub, true
	case ast.AssignOpMul:
		return ast.OpMul, true
	case ast.AssignOpDiv:
		return ast.OpDiv, true
	case ast.AssignOpMod:
		return ast.OpMod, true
	case ast.AssignOpBitAnd:
		return ast.OpBitAnd, true
	case ast.AssignOpBitOr:
		return ast.OpBitOr, true
	case ast.AssignOpBitXor:
		return ast.OpBitXor, true
	case ast.AssignOpShl:
		return ast.OpShl, true
	case ast.AssignOpShr:
		return ast.OpShr, true
	}
	return 0, false
}

func assignOpToken(op ast.AssignOp) string {
	switch op {
	case ast.AssignOpEq:
		return "="
	case ast.AssignOpAdd:
		return "+="
	case ast.AssignOpSub:
		return "-="
	case ast.AssignOpMul:
		return "*="
	case ast.AssignOpDiv:
		return "/="
	case ast.AssignOpMod:
		return "%="
	case ast.AssignOpBitAnd:
		return "&="
	case ast.AssignOpBitOr:
		return "|="
	case ast.AssignOpBitXor:
		return "^="
	case ast.AssignOpShl:
		return "<<="
	case ast.AssignOpShr:
		return ">>="
	}
	return "="
}

// assignmentMode maps a compound-assign op to the stock setter mode
// (V1 propertyAssignmentMode): plain "=" is 0; arithmetic compounds
// need a numeric carrier, bitwise compounds need int. Selectors are
// the operator table's.
func assignmentMode(t ir.TypeRef, op ast.AssignOp) (int64, bool) {
	if op == ast.AssignOpEq {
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
	// String += lowers through the Connect intrinsic with mode 0.
	if base == ast.OpAdd && isStringType(t) {
		return 0, true
	}
	if row.bitwise {
		if carrier == dialect.BuiltinInt {
			return row.selector, true
		}
		return 0, false
	}
	if dialect.CarrierOf(carrier).Numeric {
		return row.selector, true
	}
	return 0, false
}

// stringConcatValue lowers `current + rhs` via the Connect intrinsic.
func (b *builder) stringConcatValue(span contract.Span, current, rhs *wire.Msg) *wire.Msg {
	id, ok := b.apiID("", "Connect")
	if !ok {
		b.unsupported(span, "unsupported emit string concat (Connect API unresolved)")
		return nil
	}
	m := stmtCaller(span, "Invoke Connect", id, []*wire.Msg{current, rhs}, nil)
	if sid, ok2 := b.mirrorTypeID("string"); ok2 {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(sid)
	}
	return wire.FuncVal(m)
}

func (b *builder) emitUnary(fc *fnCtx, span contract.Span, op ast.UnaryOp, operand *ir.Expr) *wire.Msg {
	v := b.emitValueExpr(fc, operand)
	switch op {
	case ast.OpNot:
		m := stmtCaller(span, "Invoke Not", b.opcode(dialect.OpNot), []*wire.Msg{v}, nil)
		if id, ok := b.mirrorTypeID("bool"); ok {
			m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
		}
		return wire.FuncVal(m)
	case ast.OpNeg:
		// Unary minus lowers through Arithmetic (V1 lowerBinary), so
		// its ReturnType is the Number carrier like every Arithmetic.
		m := stmtCaller(span, "Invoke Arithmetic", b.opcode(dialect.OpArithmetic), []*wire.Msg{wire.VarValueInt(-1), wire.VarValueInt(3), v}, nil)
		if mid, ok := b.mirrorTypeID(dialect.CarrierOf(dialect.BuiltinNumber).Name); ok {
			m.V[wire.FuncCallerFieldReturnType] = wire.V64(mid)
		} else if id, ok := b.storageTypeIDOK(operand.Type); ok && id != 0 {
			m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
		}
		return wire.FuncVal(m)
	case ast.OpPos:
		return v
	default:
		b.unsupported(span, "unsupported unary op %d", op)
		return wire.NewMsg(map[int][]any{})
	}
}

func (b *builder) emitBinary(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.BinaryPayload)
	l := b.emitValueExpr(fc, p.Left)
	r := b.emitValueExpr(fc, p.Right)
	opPos := p.OpSpan
	if posString(opPos) == "" {
		opPos = e.Span
	}
	return b.emitBinaryValues(fc, opPos, p.Left.Span, p.Op, l, r, p.Left.Type, p.Right.Type, e.Type)
}

// emitBinaryValues shapes one binary caller from pre-lowered operands:
// vector intrinsics first, then string concat, then the operator
// table (compare/arithmetic [l, sel, r]; bitwise [l, r, sel] with f1
// at the left operand). The caller passes the resolved result type
// via left/right parents when available; arithmetic promotion falls
// back to operand carriers.
func (b *builder) emitBinaryValues(fc *fnCtx, span, leftPos contract.Span, op ast.BinaryOp, l, r *wire.Msg, lTyp, rTyp ir.TypeRef, resultType ir.TypeRef) *wire.Msg {
	_ = fc
	if op == ast.OpAdd || op == ast.OpSub || op == ast.OpMul {
		tok := map[ast.BinaryOp]string{ast.OpAdd: "+", ast.OpSub: "-", ast.OpMul: "*"}[op]
		lc, rc := carrierOf(lTyp), carrierOf(rTyp)
		if spec, ok := dialect.VectorABIOf(lc); ok && lc == rc {
			if tok == "*" {
				b.unsupported(span, "unsupported binary op * on vectors %s", lc.Name())
				return wire.NewMsg(map[int][]any{})
			}
			if iname, has := spec.Binary[tok]; has {
				if id, ok2 := b.apiID("Math.fcc", iname); ok2 {
					m := stmtCaller(span, "Invoke "+iname, id, []*wire.Msg{l, r}, nil)
					if tid := b.storageTypeID(lTyp); tid != 0 {
						m.V[wire.FuncCallerFieldReturnType] = wire.V64(tid)
					}
					return wire.FuncVal(m)
				}
			}
		}
		if op == ast.OpMul {
			if spec, ok := dialect.VectorABIOf(rc); ok && dialect.CarrierOf(lc).Numeric {
				if iname, has := spec.Binary["*"]; has {
					if id, ok2 := b.apiID("Math.fcc", iname); ok2 {
						m := stmtCaller(span, "Invoke "+iname, id, []*wire.Msg{r, l}, nil)
						if tid := b.storageTypeID(rTyp); tid != 0 {
							m.V[wire.FuncCallerFieldReturnType] = wire.V64(tid)
						}
						return wire.FuncVal(m)
					}
				}
			}
			if spec, ok := dialect.VectorABIOf(lc); ok && dialect.CarrierOf(rc).Numeric {
				if iname, has := spec.Binary["*"]; has {
					if id, ok2 := b.apiID("Math.fcc", iname); ok2 {
						m := stmtCaller(span, "Invoke "+iname, id, []*wire.Msg{l, r}, nil)
						if tid := b.storageTypeID(lTyp); tid != 0 {
							m.V[wire.FuncCallerFieldReturnType] = wire.V64(tid)
						}
						return wire.FuncVal(m)
					}
				}
			}
		}
	}
	row, ok := operatorInfo(op)
	if !ok {
		b.unsupported(span, "unsupported binary op %d", op)
		return wire.NewMsg(map[int][]any{})
	}
	if op == ast.OpAdd && (isStringType(lTyp) || isStringType(rTyp)) {
		return b.stringConcatValue(span, l, r)
	}
	var params []*wire.Msg
	pos := span
	if row.bitwise {
		params = []*wire.Msg{l, r, wire.VarValueInt(row.selector)}
		pos = leftPos
	} else {
		params = []*wire.Msg{l, wire.VarValueInt(row.selector), r}
	}
	m := stmtCaller(pos, row.name, b.opcode(row.opcode), params, nil)
	retCarrier := row.ret
	if retCarrier == dialect.BuiltinUnknown {
		// V1 lowerBinary: Arithmetic always returns numberTypeID()
		// (the Number carrier), regardless of operand types.
		retCarrier = arithmeticResultCarrier(resultType, lTyp, rTyp)
		if row.opcode == dialect.OpArithmetic {
			retCarrier = dialect.BuiltinNumber
		}
	}
	if id, ok := b.mirrorTypeID(dialect.CarrierOf(retCarrier).Name); ok {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
	} else if id, ok := b.storageTypeIDOK(resultType); ok && id != 0 {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
	} else {
		b.unsupported(span, "unsupported binary result type %s", dialect.CarrierOf(retCarrier).Name)
	}
	return wire.FuncVal(m)
}

// arithmeticResultCarrier mirrors V1 promotion: sema result carrier
// wins, then BigFloat > float > Number > int by operand carriers.
func arithmeticResultCarrier(resultType, lTyp, rTyp ir.TypeRef) dialect.BuiltinType {
	if c := carrierOf(resultType); c != dialect.BuiltinUnknown {
		return c
	}
	lc, rc := carrierOf(lTyp), carrierOf(rTyp)
	switch {
	case lc == dialect.BuiltinBigFloat || rc == dialect.BuiltinBigFloat:
		return dialect.BuiltinBigFloat
	case lc == dialect.BuiltinFloat || rc == dialect.BuiltinFloat:
		return dialect.BuiltinFloat
	case lc == dialect.BuiltinNumber || rc == dialect.BuiltinNumber:
		return dialect.BuiltinNumber
	}
	return dialect.BuiltinInt
}
