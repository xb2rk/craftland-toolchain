package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Vector typing ports V1 bind/vector_expr.go (audit 15.25):
// Vector2/Vector3 are grammar intrinsics backed by Math.fcc
// ABI functions (names pinned here; wire IDs join with mirror
// metadata). Quaternion has a literal form (arity 4) but no
// axis or binary ABI. Operands are exact scalar carriers —
// V1 checks spellings (numberType), so enum-typed components
// reject like in operators.

// VectorABI is the intrinsic spec of one vector carrier.
type VectorABI struct {
	Carrier     dialect.BuiltinType
	Constructor string
	Axes        map[dialect.VectorAxis]AxisABI
	Binary      map[ast.BinaryOp]string
}

// AxisABI names the get/set intrinsics of one axis.
type AxisABI struct {
	Read  string
	Write string
}

var vectorABIs = map[dialect.BuiltinType]VectorABI{
	dialect.BuiltinVector2: {
		Constructor: "NewVector2",
		Axes: map[dialect.VectorAxis]AxisABI{
			dialect.VectorAxisX: {Read: "Vector2GetX", Write: "Vector2SetX"},
			dialect.VectorAxisY: {Read: "Vector2GetY", Write: "Vector2SetY"},
		},
		Binary: map[ast.BinaryOp]string{
			ast.OpAdd: "Vector2Add", ast.OpSub: "Vector2Sub", ast.OpMul: "Vector2Scale",
		},
	},
	dialect.BuiltinVector3: {
		Constructor: "NewVector3",
		Axes: map[dialect.VectorAxis]AxisABI{
			dialect.VectorAxisX: {Read: "GetX", Write: "SetX"},
			dialect.VectorAxisY: {Read: "GetY", Write: "SetY"},
			dialect.VectorAxisZ: {Read: "GetZ", Write: "SetZ"},
		},
		Binary: map[ast.BinaryOp]string{
			ast.OpAdd: "Add", ast.OpSub: "Sub", ast.OpMul: "Mul",
		},
	},
}

// VectorABISpec returns the ABI spec for a vector carrier
// handle (Vector2/Vector3 only; Quaternion has none).
func VectorABISpec(h TypeHandle) (VectorABI, bool) {
	c, ok := scalarCarrierOf(h)
	if !ok {
		return VectorABI{}, false
	}
	spec, ok := vectorABIs[c]
	spec.Carrier = c
	return spec, ok
}

// AxisRead returns the read intrinsic name for an axis.
func (s VectorABI) AxisRead(axis dialect.VectorAxis) (string, bool) {
	a, ok := s.Axes[axis]
	return a.Read, ok && a.Read != ""
}

// BinaryByToken returns the binary intrinsic name for a
// written operator token ("+", "-", "*"). Emit consumes
// tokens so it never imports frontend/ast for enum keys.
func (s VectorABI) BinaryByToken(tok string) (string, bool) {
	switch tok {
	case "+":
		return s.BinaryName(ast.OpAdd)
	case "-":
		return s.BinaryName(ast.OpSub)
	case "*":
		return s.BinaryName(ast.OpMul)
	}
	return "", false
}

// BinaryName returns the binary intrinsic name for an op.
func (s VectorABI) BinaryName(op ast.BinaryOp) (string, bool) {
	name, ok := s.Binary[op]
	return name, ok && name != ""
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

// numberScalar reports the V1 numberType set over exact scalar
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
	spec, ok := VectorABISpec(base)
	if !ok {
		return TypeHandle{}, false
	}
	if _, ok := spec.Axes[axis]; !ok {
		return TypeHandle{}, false
	}
	return ScalarType(dialect.BuiltinFloat), true
}

// VectorAxisWriteOK reports whether writing value to an axis
// is legal: supported axis, numeric value, and — for compound
// assignments — the float binary operation must typecheck
// (V1 bindVectorWrite reads current axis value, computes,
// writes back).
func (r *Registry) VectorAxisWriteOK(base TypeHandle, axis dialect.VectorAxis, value CastValue, op ast.BinaryOp, compound bool) bool {
	if _, ok := r.VectorAxisType(base, axis); !ok {
		return false
	}
	if !numberScalar(value.Type) {
		return false
	}
	if compound {
		_, ok := r.BinaryResultMode(op, RuntimeValue(ScalarType(dialect.BuiltinFloat)), value, false)
		return ok
	}
	return true
}

// VectorBinaryResult types vector binary operations as V1
// bindVectorOperator: `*` scales by a number scalar on either
// side; `+`/`-`/`*` between same-carrier vectors use the ABI
// intrinsic. Quaternion has no binary ABI. Callers fall
// through to scalar rules on failure (V1 bindOperator order),
// which is why equality/concat still work on vector operands.
func (r *Registry) VectorBinaryResult(op ast.BinaryOp, left, right CastValue) (TypeHandle, bool) {
	if op == ast.OpMul && numberScalar(left.Type) {
		if spec, ok := VectorABISpec(right.Type); ok {
			if _, ok := spec.BinaryName(op); ok {
				return right.Type, true
			}
		}
		return TypeHandle{}, false
	}
	spec, ok := VectorABISpec(left.Type)
	if !ok {
		return TypeHandle{}, false
	}
	if _, ok := spec.BinaryName(op); !ok {
		return TypeHandle{}, false
	}
	if op == ast.OpMul {
		if !numberScalar(right.Type) {
			return TypeHandle{}, false
		}
		return left.Type, true
	}
	if !SameType(left.Type, right.Type) {
		return TypeHandle{}, false
	}
	return left.Type, true
}
