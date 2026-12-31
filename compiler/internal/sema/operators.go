package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
)

// Operator typing dispatch: every
// decision lives in the data matrix of operator_matrix.go —
// unary rows for prefix ops, binaryOpRows for the binary
// families. These entry points only classify operands, gate
// on usability, and run the ordered rows; no operator or
// carrier dispatch remains here. Semantics port
// bind/operators.go over handles: exact-scalar
// checks for arithmetic/bitwise/logical/unary (enum-typed
// operands do not unwrap), scalar-carrier chain for ordering,
// vector ABI first with scalar fallthrough.

// OperatorFail is the typed reason an operator typing was
// rejected. The spellings are the diagnostic category words;
// DiagKind is the single mapping to presentation kinds.
type OperatorFail uint8

const (
	FailGeneric OperatorFail = iota
	FailArith
	FailBitwise
	FailComparison
	FailLogic
	FailVector
)

func (f OperatorFail) String() string {
	switch f {
	case FailArith:
		return "arithmetic"
	case FailBitwise:
		return "bitwise"
	case FailComparison:
		return "comparison"
	case FailLogic:
		return "logic"
	case FailVector:
		return "vector"
	}
	return "generic"
}

// DiagKind maps the failure to its diagnostic kind.
func (f OperatorFail) DiagKind() contract.DiagKind {
	switch f {
	case FailArith:
		return DiagKindOperandArith
	case FailBitwise:
		return DiagKindOperandBitwise
	case FailComparison:
		return DiagKindOperandCompare
	case FailLogic:
		return DiagKindOperandLogic
	case FailVector:
		return DiagKindOperandVector
	}
	return DiagKindOperandGeneric
}

// OperatorVerdict is the structured answer for one operator
// typing: result type when it types, typed failure when it
// does not. Callers consume Fail directly instead of
// re-classifying operands to reconstruct why typing failed.
type OperatorVerdict struct {
	Result TypeHandle
	OK     bool
	Fail   OperatorFail
}

// unaryType types a prefix operation.
func (r *Registry) unaryType(op ast.UnaryOp, operand CastValue) OperatorVerdict {
	facts := r.FactsOf(operand.Type)
	ctx := unOpCtx{op: op, operand: operand, facts: facts, nilForm: operand.Form.Kind == FormNil}
	res, _, ok := contract.RunOrdered(ctx, unaryOpRows)
	if !ok {
		return OperatorVerdict{Fail: unaryInvalidCategory(op, facts)}
	}
	return OperatorVerdict{Result: res, OK: true}
}

// binaryType types a binary operation. allowInt64 is the
// compound-assignment mode: local/field and indexed
// compound updates accept int64 arithmetic even though
// stock arithmetic expressions reject it.
func (r *Registry) binaryType(op ast.BinaryOp, left, right CastValue, allowInt64 bool) OperatorVerdict {
	lf := r.FactsOf(left.Type)
	if left.Form.Kind == FormNil {
		lf.OrderOK = true
	}
	rf := r.FactsOf(right.Type)
	if right.Form.Kind == FormNil {
		rf.OrderOK = true
	}
	ctx := binOpCtx{
		reg:        r,
		op:         op,
		fam:        binaryOpFamily[op],
		left:       left,
		right:      right,
		lc:         lf,
		rc:         rf,
		allowInt64: allowInt64,
	}
	if !operandUsable(left) || !operandUsable(right) {
		return OperatorVerdict{Fail: binaryInvalidCategory(op, lf, rf)}
	}
	res, _, ok := contract.RunOrdered(ctx, binaryOpRows)
	if !ok {
		return OperatorVerdict{Fail: binaryInvalidCategory(op, lf, rf)}
	}
	return OperatorVerdict{Result: res, OK: true}
}

func operandUsable(v CastValue) bool {
	return v.Form.Kind == FormNil || v.Type.Valid()
}
