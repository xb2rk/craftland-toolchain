package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
)

// Operator typing dispatch (Phase 8R Increment 6): every
// decision lives in the data matrix of operator_matrix.go —
// unary rows for prefix ops, binaryOpRows for the binary
// families. These entry points only classify operands, gate
// on usability, and run the ordered rows; no operator or
// carrier dispatch remains here. Semantics port V1
// bind/operators.go (audit 15.2) over handles: exact-scalar
// checks for arithmetic/bitwise/logical/unary (enum-typed
// operands do not unwrap), scalar-carrier chain for ordering,
// vector ABI first with scalar fallthrough.

// UnaryResult types a prefix operation.
func (r *Registry) UnaryResult(op ast.UnaryOp, operand CastValue) (TypeHandle, bool) {
	ctx := unOpCtx{op: op, operand: operand, oc: classifyOpnd(r, operand)}
	res, _, ok := contract.RunOrdered(ctx, unaryOpRows)
	return res, ok
}

// BinaryResult types a binary operation in expression mode
// (int64 arithmetic rejected, as in stock).
func (r *Registry) BinaryResult(op ast.BinaryOp, left, right CastValue) (TypeHandle, bool) {
	return r.BinaryResultMode(op, left, right, false)
}

// BinaryResultMode types a binary operation. allowInt64 is the
// compound-assignment mode (V1 bindCompoundOperator): indexed
// and local/field compound updates accept int64 arithmetic
// even though stock arithmetic expressions reject it.
func (r *Registry) BinaryResultMode(op ast.BinaryOp, left, right CastValue, allowInt64 bool) (TypeHandle, bool) {
	if !operandUsable(left) || !operandUsable(right) {
		return TypeHandle{}, false
	}
	ctx := binOpCtx{
		reg:        r,
		op:         op,
		fam:        binaryOpFamily[op],
		left:       left,
		right:      right,
		lc:         classifyOpnd(r, left),
		rc:         classifyOpnd(r, right),
		allowInt64: allowInt64,
	}
	res, _, ok := contract.RunOrdered(ctx, binaryOpRows)
	return res, ok
}

func operandUsable(v CastValue) bool {
	return v.Form.Kind == FormNil || v.Type.Valid()
}
