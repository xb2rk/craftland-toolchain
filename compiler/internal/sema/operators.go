package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Operator typing ports V1 bind/operators.go (audit 15.2) over
// handles. V1 checks operand *spellings* exactly (Typ == "int",
// "string", "bool", numberType set), so enum-typed operands do
// not unwrap for arithmetic/bitwise/logical ops; only ordering
// compares walk the scalar-carrier chain (V1 canOrder). Vector
// operands delegate to the vector family first in V1
// (bindVectorOperator): here they fail closed until
// sema-vector extends BinaryResultMode with the axis ABI.

// UnaryResult types a prefix operation. `!` imposes no operand
// restriction in V1 (bindOperator returns bool unconditionally);
// V3's stricter bool/int rule is deliberately not taken.
// `+`/`-` require an exact int/float/Number/BigFloat scalar
// (int64 rejected); `+` follows V3's attributed-to-V1 rule of
// treating unary plus like minus. `~` is int-only: stock
// emits BitwiseNot (118) for int operands and rejects int64/
// float operands with "expected to be int" (Phase 6 stock
// probes: lab S005 + fresh int64/float probes), overriding
// V1's binder reject and V3's int/int64 acceptance.
func (r *Registry) UnaryResult(op ast.UnaryOp, operand CastValue) (TypeHandle, bool) {
	switch op {
	case ast.OpNot:
		if operand.Form.Kind == FormNil || operand.Type.Valid() {
			return ScalarType(dialect.BuiltinBool), true
		}
		return TypeHandle{}, false
	case ast.OpNeg, ast.OpPos:
		c, ok := scalarCarrierOf(operand.Type)
		if !ok {
			return TypeHandle{}, false
		}
		switch c {
		case dialect.BuiltinInt, dialect.BuiltinFloat, dialect.BuiltinNumber, dialect.BuiltinBigFloat:
			return operand.Type, true
		}
		return TypeHandle{}, false
	case ast.OpBitNot:
		c, ok := scalarCarrierOf(operand.Type)
		if !ok || c != dialect.BuiltinInt {
			return TypeHandle{}, false
		}
		return ScalarType(dialect.BuiltinInt), true
	}
	return TypeHandle{}, false
}

// BinaryResult types a binary operation in expression mode
// (int64 arithmetic rejected, as in stock).
func (r *Registry) BinaryResult(op ast.BinaryOp, left, right CastValue) (TypeHandle, bool) {
	return r.BinaryResultMode(op, left, right, false)
}

// BinaryResultMode types a binary operation. allowInt64 is the
// compound-assignment mode (V1 bindCompoundOperator): indexed
// compound updates accept int64 arithmetic even though stock
// arithmetic expressions reject it. Result precedence mirrors
// V1: BigFloat > float > Number > int64 (compound) > int.
func (r *Registry) BinaryResultMode(op ast.BinaryOp, left, right CastValue, allowInt64 bool) (TypeHandle, bool) {
	if !operandUsable(left) || !operandUsable(right) {
		return TypeHandle{}, false
	}
	// V1 tries the vector ABI first (bindVectorOperator); on
	// failure it falls through to the scalar rules below, which
	// is why vector equality and string concat still typecheck.
	if isVectorOperand(left.Type) || isVectorOperand(right.Type) {
		if res, ok := r.VectorBinaryResult(op, left, right); ok {
			return res, true
		}
	}
	// String concat wins for + when either side is a string
	// scalar (V1 checks spellings before the op switch).
	if op == ast.OpAdd {
		if c, ok := scalarCarrierOf(left.Type); ok && c == dialect.BuiltinString {
			return ScalarType(dialect.BuiltinString), true
		}
		if c, ok := scalarCarrierOf(right.Type); ok && c == dialect.BuiltinString {
			return ScalarType(dialect.BuiltinString), true
		}
	}
	switch op {
	case ast.OpBitAnd, ast.OpBitOr, ast.OpBitXor, ast.OpShl, ast.OpShr:
		lc, lok := scalarCarrierOf(left.Type)
		rc, rok := scalarCarrierOf(right.Type)
		if lok && rok && lc == dialect.BuiltinInt && rc == dialect.BuiltinInt {
			return ScalarType(dialect.BuiltinInt), true
		}
		return TypeHandle{}, false
	case ast.OpAdd, ast.OpSub, ast.OpMul, ast.OpDiv, ast.OpMod:
		return arithmeticResult(op, left, right, allowInt64)
	case ast.OpEq, ast.OpNeq:
		// OB56 accepts equality between unrelated types.
		return ScalarType(dialect.BuiltinBool), true
	case ast.OpAnd, ast.OpOr:
		lc, lok := scalarCarrierOf(left.Type)
		rc, rok := scalarCarrierOf(right.Type)
		if lok && rok && lc == dialect.BuiltinBool && rc == dialect.BuiltinBool {
			return ScalarType(dialect.BuiltinBool), true
		}
		return TypeHandle{}, false
	case ast.OpLt, ast.OpLte, ast.OpGt, ast.OpGte:
		if r.canOrder(left) && r.canOrder(right) {
			return ScalarType(dialect.BuiltinBool), true
		}
		return TypeHandle{}, false
	}
	return TypeHandle{}, false
}

func operandUsable(v CastValue) bool {
	return v.Form.Kind == FormNil || v.Type.Valid()
}

func isVectorOperand(h TypeHandle) bool {
	c, ok := scalarCarrierOf(h)
	if !ok {
		return false
	}
	switch c {
	case dialect.BuiltinVector2, dialect.BuiltinVector3, dialect.BuiltinQuaternion:
		return true
	}
	return false
}

func arithmeticResult(op ast.BinaryOp, left, right CastValue, allowInt64 bool) (TypeHandle, bool) {
	lc, lok := scalarCarrierOf(left.Type)
	rc, rok := scalarCarrierOf(right.Type)
	if !lok || !rok {
		return TypeHandle{}, false
	}
	numeric := func(c dialect.BuiltinType) bool {
		switch c {
		case dialect.BuiltinInt, dialect.BuiltinFloat, dialect.BuiltinNumber, dialect.BuiltinBigFloat:
			return true
		case dialect.BuiltinInt64:
			return allowInt64
		}
		return false
	}
	if !numeric(lc) || !numeric(rc) {
		return TypeHandle{}, false
	}
	if op == ast.OpMod && (lc == dialect.BuiltinBigFloat || rc == dialect.BuiltinBigFloat) {
		return TypeHandle{}, false
	}
	promoted := dialect.BuiltinInt
	switch {
	case lc == dialect.BuiltinBigFloat || rc == dialect.BuiltinBigFloat:
		promoted = dialect.BuiltinBigFloat
	case lc == dialect.BuiltinFloat || rc == dialect.BuiltinFloat:
		promoted = dialect.BuiltinFloat
	case lc == dialect.BuiltinNumber || rc == dialect.BuiltinNumber:
		promoted = dialect.BuiltinNumber
	case allowInt64 && (lc == dialect.BuiltinInt64 || rc == dialect.BuiltinInt64):
		promoted = dialect.BuiltinInt64
	}
	return ScalarType(promoted), true
}

// canOrder mirrors V1 canOrder: nil, number spellings, numeric
// carriers (incl. int64/BigFloat), or a scalar-carrier chain
// reaching a numeric carrier (int-backed enums order).
func (r *Registry) canOrder(v CastValue) bool {
	if v.Form.Kind == FormNil {
		return true
	}
	if c, ok := scalarCarrierOf(v.Type); ok && isOrderCarrier(c) {
		return true
	}
	c, ok := r.ScalarCarrier(v.Type)
	return ok && isOrderCarrier(c)
}

func isOrderCarrier(c dialect.BuiltinType) bool {
	switch c {
	case dialect.BuiltinInt, dialect.BuiltinInt64, dialect.BuiltinFloat,
		dialect.BuiltinNumber, dialect.BuiltinBigFloat:
		return true
	}
	return false
}
