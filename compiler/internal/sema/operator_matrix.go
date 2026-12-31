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
// in this file; UnaryResult/BinaryResultMode (operators.go) only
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

// compoundArithWant is the exact-scalar want-carrier set the
// graph-field compound gate admits for arithmetic ops
// (assign.go, via compoundWantOK).
var compoundArithWant = []dialect.BuiltinType{
	dialect.BuiltinInt, dialect.BuiltinInt64, dialect.BuiltinFloat,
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

// opndClass is the pre-classification of one operand for the
// operator rows: nil form, handle validity, exact scalar
// carrier (scalarCarrierOf — enum-typed operands do NOT count),
// and orderability.
type opndClass struct {
	nilForm bool
	valid   bool
	exact   dialect.BuiltinType
	exactOK bool
	orderOK bool
}

func classifyOpnd(r *Registry, v CastValue) opndClass {
	c := opndClass{
		nilForm: v.Form.Kind == FormNil,
		valid:   v.Type.Valid(),
	}
	if carrier, ok := scalarCarrierOf(v.Type); ok {
		c.exact, c.exactOK = carrier, true
		if orderCarriers[carrier] {
			c.orderOK = true
		}
	}
	// canOrder chain: anything not already orderable and
	// not nil may still order via its scalar-carrier chain.
	if !c.orderOK && !c.nilForm {
		if carrier, ok := r.ScalarCarrier(v.Type); ok && orderCarriers[carrier] {
			c.orderOK = true
		}
	}
	if c.nilForm {
		c.orderOK = true
	}
	return c
}

func (c opndClass) isVector() bool {
	return c.exactOK && slices.Contains(vectorCarriers, c.exact)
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
// code (bitwise folds into the assignment check), so the
// diagnostic message carries the category for presentation
// mapping — the verdict itself is unchanged.
func unaryInvalidCategory(op ast.UnaryOp, oc opndClass) string {
	switch op {
	case ast.OpBitNot:
		return "bitwise"
	case ast.OpNeg:
		if oc.isVector() {
			return "vector"
		}
		return "arithmetic"
	}
	return "generic"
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

func binaryInvalidCategory(op ast.BinaryOp, lc, rc opndClass) string {
	switch op {
	case ast.OpBitAnd, ast.OpBitOr, ast.OpBitXor, ast.OpShl, ast.OpShr:
		// Bitwise/shift failures fold into the assignment
		// check in stock even for vector operands.
		return "bitwise"
	case ast.OpEq, ast.OpNeq, ast.OpLt, ast.OpLte, ast.OpGt, ast.OpGte:
		return "comparison"
	case ast.OpAnd, ast.OpOr:
		return "logic"
	}
	if lc.isVector() || rc.isVector() {
		return "vector"
	}
	return "arithmetic"
}

func (c opndClass) numeric(allowInt64 bool) bool {
	if !c.exactOK {
		return false
	}
	if slices.Contains(arithCarriersPlain, c.exact) {
		return true
	}
	return allowInt64 && c.exact == dialect.BuiltinInt64
}

// binOpCtx is the binary-row input: the operator, its family,
// both operand values, their classes, and the mode flag.
type binOpCtx struct {
	reg        *Registry
	op         ast.BinaryOp
	fam        opFamily
	left       CastValue
	right      CastValue
	lc         opndClass
	rc         opndClass
	allowInt64 bool
}

// vectorBinaryTry is the body of the op-vector-abi row:
// bindVectorOperator over the ABI name tables in vector.go.
// `*` scales by a number scalar on either side; `+`/`-`/`*`
// between same-carrier vectors use the intrinsic. Quaternion
// has no binary ABI. Failure does not decide — the scalar rows
// still run, which is why equality/concat typecheck on vector
// operands.
func vectorBinaryTry(c binOpCtx) (TypeHandle, bool) {
	if c.op == ast.OpMul && numberScalar(c.left.Type) {
		if spec, ok := VectorABISpec(c.right.Type); ok {
			if _, ok := spec.BinaryName(c.op); ok {
				return c.right.Type, true
			}
		}
		return TypeHandle{}, false
	}
	spec, ok := VectorABISpec(c.left.Type)
	if !ok {
		return TypeHandle{}, false
	}
	if _, ok := spec.BinaryName(c.op); !ok {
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
			Why:    "vector operands try the Math.fcc ABI first (+/- same carrier, * scalar scale either side); failure falls through to the scalar rows",
			Source: "bindVectorOperator; stock probes I6P11/I6P38-I6P44, S007_vector",
		},
		Try: func(c binOpCtx) (TypeHandle, bool) {
			if !c.lc.isVector() && !c.rc.isVector() {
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
				(c.lc.exactOK && c.lc.exact == dialect.BuiltinString ||
					c.rc.exactOK && c.rc.exact == dialect.BuiltinString) {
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
			if c.fam == famBitwise && c.lc.exactOK && c.rc.exactOK &&
				c.lc.exact == dialect.BuiltinInt && c.rc.exact == dialect.BuiltinInt {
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
			if c.fam != famArith || !c.lc.numeric(c.allowInt64) || !c.rc.numeric(c.allowInt64) {
				return TypeHandle{}, false
			}
			if c.op == ast.OpMod &&
				(c.lc.exact == dialect.BuiltinBigFloat || c.rc.exact == dialect.BuiltinBigFloat) {
				return TypeHandle{}, false
			}
			// Stock rejects the float/int64 pairing even
			// in compound mode (float += int64 folds into
			// the assignment check at the caller).
			if (c.lc.exact == dialect.BuiltinInt64 && c.rc.exact == dialect.BuiltinFloat) ||
				(c.rc.exact == dialect.BuiltinInt64 && c.lc.exact == dialect.BuiltinFloat) {
				return TypeHandle{}, false
			}
			for _, rung := range arithRank {
				if rung.compoundOnly && !c.allowInt64 {
					continue
				}
				if c.lc.exact == rung.carrier || c.rc.exact == rung.carrier {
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
			if c.fam == famLogical && c.lc.exactOK && c.rc.exactOK &&
				c.lc.exact == dialect.BuiltinBool && c.rc.exact == dialect.BuiltinBool {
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
			if c.fam == famOrder && c.lc.orderOK && c.rc.orderOK {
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
	oc      opndClass
}

var unaryOpRows = []contract.Row[unOpCtx, TypeHandle]{
	{
		Rule: contract.Rule{
			ID:     "op-unary-not",
			Why:    "! imposes no operand restriction beyond usability (nil or valid handle); result is bool",
			Source: "bind/operators.go; stock probes I6P09-I6P12",
		},
		Try: func(c unOpCtx) (TypeHandle, bool) {
			if c.op == ast.OpNot && (c.oc.nilForm || c.oc.valid) {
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
			if c.op == ast.OpPos && c.oc.valid {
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
			if c.op == ast.OpNeg && c.oc.exactOK &&
				slices.Contains(arithCarriersPlain, c.oc.exact) {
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
			if c.op == ast.OpBitNot && c.oc.exactOK && c.oc.exact == dialect.BuiltinInt {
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

// Compound decision predicates for check_stmt: the checker
// only consumes verdicts; every carrier/operator comparison
// behind a compound diagnostic lives in this matrix
// (archguard single-owner ratchet). Stock probes
// 2026-12-31 (batch 4) pin each predicate.

// CompoundEnumAcceptable reports the stock compound-mode
// enum flow: an int-carrier enum value combines into an int
// target or a same-enum target under arithmetic compound
// assignment (expression-mode enum arithmetic still rejects).
func (r *Registry) CompoundEnumAcceptable(op ast.BinaryOp, vv CastValue, targetT TypeHandle) bool {
	if binaryOpFamily[op] != famArith {
		return false
	}
	id, isNamed := namedTarget(vv.Type)
	if !isNamed || id.Kind != KindEnum {
		return false
	}
	carrier, ok := r.ScalarCarrier(vv.Type)
	if !ok || carrier != dialect.BuiltinInt {
		return false
	}
	if tc, ok := scalarCarrierOf(targetT); ok && tc == dialect.BuiltinInt {
		return true
	}
	if tid, isNamed := namedTarget(targetT); isNamed && tid == id {
		return true
	}
	return false
}

// IsBigFloatType reports whether t resolves (through
// named/define chains) to the BigFloat carrier.
func (r *Registry) IsBigFloatType(t TypeHandle) bool {
	carrier, ok := r.ScalarCarrier(t)
	return ok && carrier == dialect.BuiltinBigFloat
}

// CompoundModOnBigFloatTarget reports the compound-only
// BigFloat % folding (expression mode stays
// NonNumericForArithmetic).
func (r *Registry) CompoundModOnBigFloatTarget(op ast.BinaryOp, targetT TypeHandle) bool {
	return op == ast.OpMod && r.IsBigFloatType(targetT)
}

// CompoundTargetScalarOrEnum reports whether a compound
// target is a scalar or enum type: only for those does a
// value that does not fit the target fold into the
// assignment check — tuple/entity/list targets report the
// operator error instead.
func CompoundTargetScalarOrEnum(t TypeHandle) bool {
	if _, ok := scalarCarrierOf(t); ok {
		return true
	}
	id, isNamed := namedTarget(t)
	return isNamed && id.Kind == KindEnum
}

// IndexedStringElementRejectsOp reports the indexed-compound
// exception: string elements under non-+ operators report
// the operator error instead of folding into the assignment
// check.
func (r *Registry) IndexedStringElementRejectsOp(targetT TypeHandle, op ast.BinaryOp) bool {
	carrier, ok := r.ScalarCarrier(targetT)
	return ok && carrier == dialect.BuiltinString && op != ast.OpAdd
}

// compoundWantOK is the graph-field compound gate (assign.go):
// the want carrier must be an exact numeric scalar for
// arithmetic ops, exact int for bitwise ops. String want
// under + is admitted (stock probe 2026-12-30: self, alias,
// and postfix graph-field string += all compile to
// Get+Connect+Set shapes; BinaryResultMode still gates the
// argument to string). The gate lives in the matrix.
func compoundWantOK(op ast.BinaryOp, want TypeHandle) bool {
	c, ok := scalarCarrierOf(want)
	if !ok {
		return false
	}
	switch binaryOpFamily[op] {
	case famArith:
		if c == dialect.BuiltinString {
			return op == ast.OpAdd
		}
		return slices.Contains(compoundArithWant, c)
	case famBitwise:
		return c == dialect.BuiltinInt
	}
	return false
}
