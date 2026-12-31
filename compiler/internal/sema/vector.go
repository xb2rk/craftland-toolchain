package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Vector typing ports bind/vector_expr.go:
// Vector2/Vector3 are grammar intrinsics backed by Math.fcc
// ABI functions (spec data lives in dialect; wire IDs join
// with mirror metadata). Quaternion has a literal form
// (arity 4) but no axis or binary ABI. Operands are exact
// scalar carriers — checks spellings (numberType), so
// enum-typed components reject like in operators.

// binaryToken spells the binary ops that have vector ABI
// intrinsics as operator tokens. Vector binary typing lives
// in the operator matrix (operator_matrix.go, op-vector-abi
// row); dialect specs key intrinsics by this token.
var binaryTokens = map[ast.BinaryOp]string{
	ast.OpAdd: "+", ast.OpSub: "-", ast.OpMul: "*",
}

func binaryToken(op ast.BinaryOp) string {
	return binaryTokens[op]
}

// VectorArity returns the literal arity of a vector carrier
// handle: Vector2=2, Vector3=3, Quaternion=4.
func (r *Registry) VectorArity(h TypeHandle) (int, bool) {
	c, ok := scalarCarrierOf(h)
	if !ok {
		return 0, false
	}
	switch c {
	case dialect.BuiltinVector2:
		return 2, true
	case dialect.BuiltinVector3:
		return 3, true
	case dialect.BuiltinQuaternion:
		return 4, true
	}
	return 0, false
}

// numberScalar reports the numberType set over exact scalar
// carriers: int, float, Number (no int64, no BigFloat).
func numberScalar(h TypeHandle) bool {
	c, ok := scalarCarrierOf(h)
	if !ok {
		return false
	}
	switch c {
	case dialect.BuiltinInt, dialect.BuiltinFloat, dialect.BuiltinNumber:
		return true
	}
	return false
}

// VectorLiteralOK reports whether elems form a valid vector
// literal of h's carrier: exact arity and every component a
// numberType scalar.
func (r *Registry) VectorLiteralOK(h TypeHandle, elems []CastValue) bool {
	arity, ok := r.VectorArity(h)
	if !ok || len(elems) != arity {
		return false
	}
	for _, e := range elems {
		if !numberScalar(e.Type) {
			return false
		}
	}
	return true
}

// VectorAxisType returns the axis value type (always float)
// for a supported (base, axis) pair.
func (r *Registry) VectorAxisType(base TypeHandle, axis dialect.VectorAxis) (TypeHandle, bool) {
	carrier, cok := scalarCarrierOf(base)
	if !cok {
		return TypeHandle{}, false
	}
	spec, ok := dialect.VectorABISpec(carrier)
	if !ok {
		return TypeHandle{}, false
	}
	if _, ok := spec.Axes[axis]; !ok {
		return TypeHandle{}, false
	}
	return ScalarType(dialect.BuiltinFloat), true
}

// Axis writes go through the generic assign/compound
// judgements against the axis type (float): there is no
// axis-specific write helper.
