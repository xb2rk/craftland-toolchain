package emit

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/wire"
)

// Operator wire matrix (Phase 8R Increment 6). Every operator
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

// assignBaseRow maps a compound assign op to the binary
// operator it computes with (IR-local mirror of
// ast.AssignOp.Binary).
type assignBaseRow struct {
	assign ir.AssignOp
	base   ir.BinaryOp
}

var assignBaseTable = []assignBaseRow{
	{ir.AssignOpAdd, ir.OpAdd},
	{ir.AssignOpSub, ir.OpSub},
	{ir.AssignOpMul, ir.OpMul},
	{ir.AssignOpDiv, ir.OpDiv},
	{ir.AssignOpMod, ir.OpMod},
	{ir.AssignOpBitAnd, ir.OpBitAnd},
	{ir.AssignOpBitOr, ir.OpBitOr},
	{ir.AssignOpBitXor, ir.OpBitXor},
	{ir.AssignOpShl, ir.OpShl},
	{ir.AssignOpShr, ir.OpShr},
}

func assignBaseBinaryOp(op ir.AssignOp) (ir.BinaryOp, bool) {
	for _, r := range assignBaseTable {
		if r.assign == op {
			return r.base, true
		}
	}
	return 0, false
}

// assignTokenRow spells one assign op for diagnostics.
type assignTokenRow struct {
	assign ir.AssignOp
	token  string
}

var assignTokenTable = []assignTokenRow{
	{ir.AssignOpEq, "="},
	{ir.AssignOpAdd, "+="},
	{ir.AssignOpSub, "-="},
	{ir.AssignOpMul, "*="},
	{ir.AssignOpDiv, "/="},
	{ir.AssignOpMod, "%="},
	{ir.AssignOpBitAnd, "&="},
	{ir.AssignOpBitOr, "|="},
	{ir.AssignOpBitXor, "^="},
	{ir.AssignOpShl, "<<="},
	{ir.AssignOpShr, ">>="},
}

func assignOpToken(op ir.AssignOp) string {
	for _, r := range assignTokenTable {
		if r.assign == op {
			return r.token
		}
	}
	return "="
}

// vectorOpTokenRow is one vector-ABI binary op spelling. The
// token bridges to sema.VectorABI.BinaryByToken, which keys
// intrinsics by written token so emit never imports
// frontend/ast for enum keys.
type vectorOpTokenRow struct {
	op    ir.BinaryOp
	token string
}

var vectorOpTokenTable = []vectorOpTokenRow{
	{ir.OpAdd, "+"},
	{ir.OpSub, "-"},
	{ir.OpMul, "*"},
}

func vectorToken(op ir.BinaryOp) (string, bool) {
	for _, r := range vectorOpTokenTable {
		if r.op == op {
			return r.token, true
		}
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
	unaryNot unaryShape = iota
	unaryNegMul
	unaryPassthrough
	unaryBitNot
)

type unaryOpRow struct {
	op    ir.UnaryOp
	shape unaryShape
}

var unaryOpTable = []unaryOpRow{
	{ir.OpNot, unaryNot},
	{ir.OpNeg, unaryNegMul},
	{ir.OpPos, unaryPassthrough},
	{ir.OpBitNot, unaryBitNot},
}

func unaryShapeOf(op ir.UnaryOp) (unaryShape, bool) {
	for _, r := range unaryOpTable {
		if r.op == op {
			return r.shape, true
		}
	}
	return 0, false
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
