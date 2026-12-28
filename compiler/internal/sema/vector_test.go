package sema_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
)

// sema-vector red tests. Semantics: V1 bind/vector_expr.go
// (audit 15.25) — Vector2/Vector3 intrinsic ABI (Math.fcc names
// pinned, wire IDs deferred), Quaternion literal-only (no axis
// ABI, no binary ops).

func TestVectorArityAndLiteral(t *testing.T) {
	reg := typeFixtureRegistry(t)
	v2 := sc(dialect.BuiltinVector2)
	v3 := sc(dialect.BuiltinVector3)
	q := sc(dialect.BuiltinQuaternion)
	i, f, n := sc(dialect.BuiltinInt), sc(dialect.BuiltinFloat), sc(dialect.BuiltinNumber)

	for h, want := range map[sema.TypeHandle]int{v2: 2, v3: 3, q: 4} {
		got, ok := reg.VectorArity(h)
		if !ok || got != want {
			t.Errorf("arity(%+v) = %d/%v, want %d", h, got, ok, want)
		}
	}
	if _, ok := reg.VectorArity(i); ok {
		t.Errorf("int has no vector arity")
	}

	if !reg.VectorLiteralOK(v3, []sema.CastValue{rv(i), rv(f), rv(n)}) {
		t.Errorf("Vector3{int,float,Number} must accept")
	}
	if reg.VectorLiteralOK(v3, []sema.CastValue{rv(i), rv(f)}) {
		t.Errorf("Vector3 with 2 elems must reject (arity 3)")
	}
	if reg.VectorLiteralOK(v3, []sema.CastValue{rv(i), rv(i), rv(sc(dialect.BuiltinString))}) {
		t.Errorf("string component must reject")
	}
	if reg.VectorLiteralOK(v3, []sema.CastValue{rv(i), rv(i), rv(sc(dialect.BuiltinBigFloat))}) {
		t.Errorf("BigFloat component must reject (numberType set)")
	}
	if reg.VectorLiteralOK(v3, []sema.CastValue{rv(i), rv(i), rv(sc(dialect.BuiltinInt64))}) {
		t.Errorf("int64 component must reject")
	}
	if !reg.VectorLiteralOK(q, []sema.CastValue{rv(f), rv(f), rv(f), rv(f)}) {
		t.Errorf("Quaternion literal (4 numerics) must accept")
	}
	if reg.VectorLiteralOK(i, []sema.CastValue{rv(i)}) {
		t.Errorf("non-vector literal type must reject")
	}
}

func TestVectorAxisAndWrite(t *testing.T) {
	reg := typeFixtureRegistry(t)
	v2 := sc(dialect.BuiltinVector2)
	v3 := sc(dialect.BuiltinVector3)
	q := sc(dialect.BuiltinQuaternion)
	flt := sc(dialect.BuiltinFloat)

	got, ok := reg.VectorAxisType(v3, dialect.VectorAxisZ)
	if !ok || !sema.SameType(got, flt) {
		t.Errorf("Vector3.Z = %+v/%v, want float", got, ok)
	}
	if _, ok := reg.VectorAxisType(v2, dialect.VectorAxisZ); ok {
		t.Errorf("Vector2 has no Z axis")
	}
	if _, ok := reg.VectorAxisType(q, dialect.VectorAxisX); ok {
		t.Errorf("Quaternion has no axis ABI")
	}
	if _, ok := reg.VectorAxisType(sc(dialect.BuiltinInt), dialect.VectorAxisX); ok {
		t.Errorf("int has no axes")
	}

	if !reg.VectorAxisWriteOK(v3, dialect.VectorAxisX, rv(sc(dialect.BuiltinInt)), ast.OpAdd, true) {
		t.Errorf("Vector3.X += int must accept")
	}
	if !reg.VectorAxisWriteOK(v3, dialect.VectorAxisX, rv(flt), ast.OpAdd, false) {
		t.Errorf("Vector3.X = float must accept")
	}
	if reg.VectorAxisWriteOK(v3, dialect.VectorAxisX, rv(sc(dialect.BuiltinString)), ast.OpAdd, false) {
		t.Errorf("Vector3.X = string must reject")
	}
	if reg.VectorAxisWriteOK(q, dialect.VectorAxisX, rv(flt), ast.OpAdd, false) {
		t.Errorf("Quaternion axis write must reject")
	}
}

func TestVectorBinaryResult(t *testing.T) {
	reg := typeFixtureRegistry(t)
	v2 := sc(dialect.BuiltinVector2)
	v3 := sc(dialect.BuiltinVector3)
	q := sc(dialect.BuiltinQuaternion)
	i, f, s := sc(dialect.BuiltinInt), sc(dialect.BuiltinFloat), sc(dialect.BuiltinString)

	cases := []struct {
		desc string
		op   ast.BinaryOp
		l, r sema.TypeHandle
		want sema.TypeHandle
		ok   bool
	}{
		{"V3+V3", ast.OpAdd, v3, v3, v3, true},
		{"V3-V3", ast.OpSub, v3, v3, v3, true},
		{"V2*V2 rejected (scale only)", ast.OpMul, v2, v2, sema.TypeHandle{}, false},
		{"V3*V3 rejected (scale only)", ast.OpMul, v3, v3, sema.TypeHandle{}, false},
		{"float*V3 scale", ast.OpMul, f, v3, v3, true},
		{"V3*float scale", ast.OpMul, v3, f, v3, true},
		{"int*V2 scale", ast.OpMul, i, v2, v2, true},
		{"V3+V2 mismatch", ast.OpAdd, v3, v2, sema.TypeHandle{}, false},
		{"V3+int rejected", ast.OpAdd, v3, i, sema.TypeHandle{}, false},
		{"V3/2 no ABI division", ast.OpDiv, v3, v3, sema.TypeHandle{}, false},
		{"Q+Q no ABI", ast.OpAdd, q, q, sema.TypeHandle{}, false},
		{"V3*string rejected", ast.OpMul, v3, s, sema.TypeHandle{}, false},
		{"V3==V3 equality", ast.OpEq, v3, v3, sc(dialect.BuiltinBool), true},
		{"V3==int equality any-pair", ast.OpEq, v3, i, sc(dialect.BuiltinBool), true},
		// V1 fallthrough quirk: vector attempt fails, then the
		// scalar string-concat rule fires.
		{"V3+string concat fallthrough", ast.OpAdd, v3, s, s, true},
	}
	for _, tc := range cases {
		got, ok := reg.BinaryResult(tc.op, rv(tc.l), rv(tc.r))
		if ok != tc.ok {
			t.Errorf("%s: ok=%v want %v", tc.desc, ok, tc.ok)
			continue
		}
		if tc.ok && !sema.SameType(got, tc.want) {
			t.Errorf("%s: result=%+v want %+v", tc.desc, got, tc.want)
		}
	}
	// ABI spec names pinned (wire IDs deferred).
	spec, ok := sema.VectorABISpec(v3)
	if !ok || spec.Constructor != "NewVector3" {
		t.Fatalf("Vector3 spec = %+v/%v", spec, ok)
	}
	if read, wok := spec.AxisRead(dialect.VectorAxisX); !wok || read != "GetX" {
		t.Errorf("Vector3 X read = %q/%v, want GetX", read, wok)
	}
	if name, wok := spec.BinaryName(ast.OpMul); !wok || name != "Mul" {
		t.Errorf("Vector3 mul intrinsic = %q/%v, want Mul", name, wok)
	}
	spec2, _ := sema.VectorABISpec(v2)
	if name, _ := spec2.BinaryName(ast.OpAdd); name != "Vector2Add" {
		t.Errorf("Vector2 add intrinsic = %q, want Vector2Add", name)
	}
	if _, ok := sema.VectorABISpec(q); ok {
		t.Errorf("Quaternion must have no ABI spec")
	}
}
