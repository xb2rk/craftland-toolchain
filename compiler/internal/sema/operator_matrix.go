package sema

import (
	"slices"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Operator typing matrix. Every operator
// decision — operand classes x operator x mode (expression vs
// compound) -> result carrier or reject — is declared as data
// in this file; UnaryType/BinaryType (operators.go) only
// classify operands and run the ordered rows. Typing/promotion
// belongs to sema, so the matrix lives here; emit owns the
// opcode/return-carrier side (emit/operators.go).
//
// Semantics follow bind/operators.go +
// bindVectorOperator, verified against fresh stock
// probes I6P01-I6P60 and S005/S007/S008/S010. Three
// cells diverge from stock and keep candidate behaviour there:
// vector division, compound
// float += int64, compound on vector locals (candidate rejects
// at emit setter mode). Row order is load-bearing and preserves
// the earlier precedence exactly: vector ABI first (falling
// through on failure), then either-side string concat, then the
// scalar op families.

// opFamily classifies a binary operator once, as data, so rows
// key on the family instead of re-switching on the operator.
type opFamily uint8

const (
	famNone opFamily = iota
	famArith
	famBitwise
	famEquality
	famLogical
	famOrder
)

var binaryOpFamily = map[ast.BinaryOp]opFamily{
	ast.OpAdd: famArith, ast.OpSub: famArith, ast.OpMul: famArith,
	ast.OpDiv: famArith, ast.OpMod: famArith,
	ast.OpBitAnd: famBitwise, ast.OpBitOr: famBitwise, ast.OpBitXor: famBitwise,
	ast.OpShl: famBitwise, ast.OpShr: famBitwise,
	ast.OpEq: famEquality, ast.OpNeq: famEquality,
	ast.OpAnd: famLogical, ast.OpOr: famLogical,
	ast.OpLt: famOrder, ast.OpLte: famOrder, ast.OpGt: famOrder, ast.OpGte: famOrder,
}

// arithRankRow is one rung of arithmetic promotion, highest
// first. compoundOnly rungs (int64) participate only in
// compound-assignment mode.
type arithRankRow struct {
	carrier      dialect.BuiltinType
	compoundOnly bool
}

var arithRank = []arithRankRow{
	{dialect.BuiltinBigFloat, false},
	{dialect.BuiltinFloat, false},
	{dialect.BuiltinNumber, false},
	{dialect.BuiltinInt64, true},
	{dialect.BuiltinInt, false},
}

// arithCarriersPlain is the exact-scalar numeric set accepted
// in expression mode; compound mode additionally admits int64.
var arithCarriersPlain = []dialect.BuiltinType{
	dialect.BuiltinInt, dialect.BuiltinFloat,
	dialect.BuiltinNumber, dialect.BuiltinBigFloat,
}

// orderCarriers is the carrier set that may be ordered:
// numeric carriers, reached exactly or via the scalar-carrier
// chain (int-backed enums order; string-backed do not).
var orderCarriers = map[dialect.BuiltinType]bool{
	dialect.BuiltinInt: true, dialect.BuiltinInt64: true,
	dialect.BuiltinFloat: true, dialect.BuiltinNumber: true,
	dialect.BuiltinBigFloat: true,
}

// vectorCarriers is the exact-scalar carrier set whose operands
// try the vector ABI before the scalar rows.
var vectorCarriers = []dialect.BuiltinType{
	dialect.BuiltinVector2, dialect.BuiltinVector3, dialect.BuiltinQuaternion,
}

// Operator rows classify operands through TypeFacts
// (facts.go) directly; the only CastValue fact facts cannot
// see is nil form, carried explicitly in the row contexts.

// Numeric reports whether the exact carrier is in the
// arithmetic set (int/float/Number/BigFloat, plus int64 in
// compound mode). Enum-typed handles are not exact scalars
// and never numeric here.
func (f TypeFacts) Numeric(allowInt64 bool) bool {
	if !f.ExactOK {
		return false
	}
	if slices.Contains(arithCarriersPlain, f.ExactCarrier) {
		return true
	}
	return allowInt64 && f.ExactCarrier == dialect.BuiltinInt64
}

// binaryInvalidCategory names why a binary operation was
// rejected, by operator family (vector operands win first):
// stock maps each family to a distinct error code, so the
// diagnostic message carries the category for presentation
// mapping — the verdict itself is unchanged.
// binaryOpText spells a binary operator for diagnostics.
func binaryOpText(op ast.BinaryOp) string {
	switch op {
	case ast.OpAdd:
		return "+"
	case ast.OpSub:
		return "-"
	case ast.OpMul:
		return "*"
	case ast.OpDiv:
		return "/"
	case ast.OpMod:
		return "%"
	case ast.OpEq:
		return "=="
	case ast.OpNeq:
		return "!="
	case ast.OpLt:
		return "<"
	case ast.OpLte:
		return "<="
	case ast.OpGt:
		return ">"
	case ast.OpGte:
		return ">="
	case ast.OpAnd:
		return "&&"
	case ast.OpOr:
		return "||"
	case ast.OpBitAnd:
		return "&"
	case ast.OpBitOr:
		return "|"
	case ast.OpBitXor:
		return "^"
	case ast.OpShl:
		return "<<"
	case ast.OpShr:
		return ">>"
	}
	return "?"
}

// unaryExpectedText phrases the operand restriction a unary
// operator was rejected for (empty when unrestricted —
// failure then means the operand itself was unusable).
func unaryExpectedText(op ast.UnaryOp) string {
	switch op {
	case ast.OpNeg:
		return " (expected int, float, Number, or BigFloat)"
	case ast.OpBitNot:
		return " (expected int)"
	}
	return ""
}

// unaryInvalidCategory names why a unary operation was
// rejected, by operator family (vector operands win for
// arithmetic): stock maps each family to a distinct error
// code (bitwise folds into the assignment check).
func unaryInvalidCategory(op ast.UnaryOp, f TypeFacts) OperatorFail {
	switch op {
	case ast.OpBitNot:
		return FailBitwise
	case ast.OpNeg:
		if vectorArithOperand(f) {
			return FailVector
		}
		return FailArith
	}
	return FailGeneric
}

// unaryOpText spells a unary operator for diagnostics.
func unaryOpText(op ast.UnaryOp) string {
	switch op {
	case ast.OpNeg:
		return "-"
	case ast.OpPos:
		return "+"
	case ast.OpNot:
		return "!"
	case ast.OpBitNot:
		return "~"
	}
	return "?"
}

func binaryInvalidCategory(op ast.BinaryOp, lc, rc TypeFacts) OperatorFail {
	switch op {
	case ast.OpBitAnd, ast.OpBitOr, ast.OpBitXor, ast.OpShl, ast.OpShr:
		// Bitwise/shift failures fold into the assignment
		// check in stock even for vector operands.
		return FailBitwise
	case ast.OpEq, ast.OpNeq, ast.OpLt, ast.OpLte, ast.OpGt, ast.OpGte:
		return FailComparison
	case ast.OpAnd, ast.OpOr:
		return FailLogic
	}
	if vectorArithOperand(lc) || vectorArithOperand(rc) {
		return FailVector
	}
	return FailArith
}

// vectorArithOperand reports Vector2/Vector3 carriers:
// Quaternion is vector-shaped for storage, but stock
// arithmetic treats it as non-numeric (probes 2026-12-31:
// Quaternion op anything reports NonNumericForArithmetic,
// never UnknownVectorArithmeticType).
func vectorArithOperand(f TypeFacts) bool {
	return f.IsVector && f.ExactCarrier != dialect.BuiltinQuaternion
}

// binOpCtx is the binary-row input: the operator, its family,
// both operand values, their classes, and the mode flag.
type binOpCtx struct {
	reg        *Registry
	op         ast.BinaryOp
	fam        opFamily
	left       CastValue
	right      CastValue
	lc         TypeFacts
	rc         TypeFacts
	allowInt64 bool
}

// vectorBinaryTry is the body of the op-vector-abi row:
// bindVectorOperator over the ABI name tables in vector.go.
// `*` scales by a number scalar on either side; `+`/`-`/`*`
// between same-carrier vectors use the intrinsic. `/` by a
// number scalar on either side scales by the reciprocal
// (stock probes 2026-12-31: Vector3/float, float/Vector3 and
// Vector3/int accept; vector/vector and Quaternion/float
// reject). Quaternion has no binary ABI. Failure does not
// decide — the scalar rows still run, which is why
// equality/concat typecheck on vector operands.
func vectorBinaryTry(c binOpCtx) (TypeHandle, bool) {
	if c.op == ast.OpMul && numberScalar(c.left.Type) {
		if spec, ok := dialect.VectorABISpec(c.rc.ExactCarrier); ok {
			if _, ok := spec.BinaryByToken(binaryToken(c.op)); ok {
				return c.right.Type, true
			}
		}
		return TypeHandle{}, false
	}
	if c.op == ast.OpDiv {
		if _, ok := dialect.VectorABISpec(c.lc.ExactCarrier); ok && numberScalar(c.right.Type) {
			return c.left.Type, true
		}
		if _, ok := dialect.VectorABISpec(c.rc.ExactCarrier); ok && numberScalar(c.left.Type) {
			return c.right.Type, true
		}
		return TypeHandle{}, false
	}
	spec, ok := dialect.VectorABISpec(c.lc.ExactCarrier)
	if !ok {
		return TypeHandle{}, false
	}
	if _, ok := spec.BinaryByToken(binaryToken(c.op)); !ok {
		return TypeHandle{}, false
	}
	if c.op == ast.OpMul {
		if !numberScalar(c.right.Type) {
			return TypeHandle{}, false
		}
		return c.left.Type, true
	}
	if !SameType(c.left.Type, c.right.Type) {
		return TypeHandle{}, false
	}
	return c.left.Type, true
}

// binaryOpRows is the ordered binary typing matrix. First
// deciding row wins; undecided means reject (the stop row is
// the caller's operand-invalid diagnostic, unchanged).
var binaryOpRows = []contract.Row[binOpCtx, TypeHandle]{
	{
		Rule: contract.Rule{
			ID:     "op-vector-abi",
			Why:    "vector operands try the Math.fcc ABI first (+/- same carrier, * scalar scale either side, / scalar either side scaled by the reciprocal); failure falls through to the scalar rows",
			Source: "bindVectorOperator; stock probes I6P11/I6P38-I6P44, S007_vector",
		},
		Try: func(c binOpCtx) (TypeHandle, bool) {
			if !c.lc.IsVector && !c.rc.IsVector {
				return TypeHandle{}, false
			}
			return vectorBinaryTry(c)
		},
	},
	{
		Rule: contract.Rule{
			ID:     "op-string-concat",
			Why:    "either-side exact string scalar makes + a string concat, before the arithmetic family",
			Source: "bind/operators.go (spelling check before the op switch); stock probes I6P22/I6P24/I6P44",
		},
		Try: func(c binOpCtx) (TypeHandle, bool) {
			if c.op == ast.OpAdd &&
				(c.lc.ExactOK && c.lc.ExactCarrier == dialect.BuiltinString ||
					c.rc.ExactOK && c.rc.ExactCarrier == dialect.BuiltinString) {
				return ScalarType(dialect.BuiltinString), true
			}
			return TypeHandle{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "op-equality-any",
			Why:    "== and != accept any usable operand pair, including nil and unrelated types",
			Source: "bind/operators.go; stock probes I6P27/I6P30/I6P31",
		},
		Try: func(c binOpCtx) (TypeHandle, bool) {
			if c.fam == famEquality {
				return ScalarType(dialect.BuiltinBool), true
			}
			return TypeHandle{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "op-bitwise-exact-int",
			Why:    "bitwise ops and shifts require exact int on both sides (int64, float and enum operands reject)",
			Source: "bind/operators.go; stock probes I6P25/I6P26, S008_bitwise",
		},
		Try: func(c binOpCtx) (TypeHandle, bool) {
			if c.fam == famBitwise && c.lc.ExactOK && c.rc.ExactOK &&
				c.lc.ExactCarrier == dialect.BuiltinInt && c.rc.ExactCarrier == dialect.BuiltinInt {
				return ScalarType(dialect.BuiltinInt), true
			}
			return TypeHandle{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "op-arith-promote",
			Why:    "arithmetic promotes exact numeric scalars BigFloat>float>Number>int64(compound only)>int; % rejects BigFloat; int64 rejects in expression mode and paired with float even in compound mode",
			Source: "bind/operators.go; stock probes I6P15-I6P21/I6P23/I6P46, spec GRAMMAR §8.1",
		},
		Try: func(c binOpCtx) (TypeHandle, bool) {
			if c.fam != famArith || !c.lc.Numeric(c.allowInt64) || !c.rc.Numeric(c.allowInt64) {
				return TypeHandle{}, false
			}
			if c.op == ast.OpMod &&
				(c.lc.ExactCarrier == dialect.BuiltinBigFloat || c.rc.ExactCarrier == dialect.BuiltinBigFloat) {
				return TypeHandle{}, false
			}
			// Stock rejects the float/int64 pairing even
			// in compound mode (float += int64 folds into
			// the assignment check at the caller).
			if (c.lc.ExactCarrier == dialect.BuiltinInt64 && c.rc.ExactCarrier == dialect.BuiltinFloat) ||
				(c.rc.ExactCarrier == dialect.BuiltinInt64 && c.lc.ExactCarrier == dialect.BuiltinFloat) {
				return TypeHandle{}, false
			}
			for _, rung := range arithRank {
				if rung.compoundOnly && !c.allowInt64 {
					continue
				}
				if c.lc.ExactCarrier == rung.carrier || c.rc.ExactCarrier == rung.carrier {
					return ScalarType(rung.carrier), true
				}
			}
			return TypeHandle{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "op-logical-exact-bool",
			Why:    "&& and || require exact bool on both sides",
			Source: "bind/operators.go; stock probes I6P35/I6P36",
		},
		Try: func(c binOpCtx) (TypeHandle, bool) {
			if c.fam == famLogical && c.lc.ExactOK && c.rc.ExactOK &&
				c.lc.ExactCarrier == dialect.BuiltinBool && c.rc.ExactCarrier == dialect.BuiltinBool {
				return ScalarType(dialect.BuiltinBool), true
			}
			return TypeHandle{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "op-order-carrier",
			Why:    "ordering compares require both sides orderable: nil, exact numeric carriers, or a scalar-carrier chain reaching one (int enums order, string/bool/vector reject)",
			Source: "canOrder; stock probes I6P28-I6P34/I6P37",
		},
		Try: func(c binOpCtx) (TypeHandle, bool) {
			if c.fam == famOrder && c.lc.OrderOK && c.rc.OrderOK {
				return ScalarType(dialect.BuiltinBool), true
			}
			return TypeHandle{}, false
		},
	},
}

// unOpCtx is the unary-row input.
type unOpCtx struct {
	op      ast.UnaryOp
	operand CastValue
	facts   TypeFacts
	nilForm bool
}

var unaryOpRows = []contract.Row[unOpCtx, TypeHandle]{
	{
		Rule: contract.Rule{
			ID:     "op-unary-not",
			Why:    "! imposes no operand restriction beyond usability (nil or valid handle); result is bool",
			Source: "bind/operators.go; stock probes I6P09-I6P12",
		},
		Try: func(c unOpCtx) (TypeHandle, bool) {
			if c.op == ast.OpNot && (c.nilForm || c.facts.Valid) {
				return ScalarType(dialect.BuiltinBool), true
			}
			return TypeHandle{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "op-unary-pos-identity",
			Why:    "unary + is the identity on any usable operand (int/float/bool/string/enum/list all accept, result keeps the operand type); only - is restricted",
			Source: "stock probes s6_up_* (+ behaves like -; do not restrict)",
		},
		Try: func(c unOpCtx) (TypeHandle, bool) {
			// Stock probe (2026-12-31): unary + on int64
			// accepts (identity), unlike unary -.
			if c.op == ast.OpPos && c.facts.Valid {
				return c.operand.Type, true
			}
			return TypeHandle{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "op-unary-negpos-exact",
			Why:    "- requires an exact int/float/Number/BigFloat scalar (int64, string, enum and vector reject) and keeps the operand type",
			Source: "bind/operators.go; stock probes I6P01-I6P05/I6P13/I6P14",
		},
		Try: func(c unOpCtx) (TypeHandle, bool) {
			if c.op == ast.OpNeg && c.facts.ExactOK &&
				slices.Contains(arithCarriersPlain, c.facts.ExactCarrier) {
				return c.operand.Type, true
			}
			return TypeHandle{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "op-unary-bitnot-int",
			Why:    "~ is int-only; any other exact carrier rejects",
			Source: "stock probes S005_unary + I6P06-I6P08 (stock rejects int64/float/Number/bool operands)",
		},
		Try: func(c unOpCtx) (TypeHandle, bool) {
			if c.op == ast.OpBitNot && c.facts.ExactOK && c.facts.ExactCarrier == dialect.BuiltinInt {
				return ScalarType(dialect.BuiltinInt), true
			}
			return TypeHandle{}, false
		},
	},
}

// isCompoundAssign reports whether an assign op is compound
// (anything except plain "="). Single owner for the check on
// the sema side; check_stmt consumes it.
func isCompoundAssign(op ast.AssignOp) bool {
	return op != ast.AssignOpEq
}

// Compound assignment verdicts live in compound.go
// (TypeCompound ordered rows); this matrix owns only
// expression-mode typing.
