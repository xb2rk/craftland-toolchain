package sema_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
)

// sema-operators red tests. Semantics: V1 bind/operators.go
// (audit 15.2) — exact-scalar operand checks (enum-typed
// operands do NOT unwrap for arithmetic/bitwise), canOrder via
// scalar-carrier chain, compound mode allowing int64. V3
// check_expr.go divergences adopted only where V1 is silent
// (unary + treated like -); V3's stricter `!` and its `~`
// acceptance are NOT taken (V1: `!` unrestricted, `~` unbound).

func opFixture(t *testing.T) (*sema.Registry, sema.Module) {
	t.Helper()
	reg := typeFixtureRegistry(t)
	return reg, reg.SourceModule("project/Types.fcc")
}

func sc(b dialect.BuiltinType) sema.TypeHandle { return sema.ScalarType(b) }
func rv(h sema.TypeHandle) sema.CastValue      { return sema.RuntimeValue(h) }

// fitsType is the assignability assertion for type-to-type
// cases: a runtime value under the plain write context.
func fitsType(reg *sema.Registry, want, actual sema.TypeHandle, inContainer bool) bool {
	return reg.CompatibleValue(want, rv(actual), sema.AssignCompat(inContainer))
}

func TestUnaryResult(t *testing.T) {
	reg, from := opFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	cases := []struct {
		desc string
		op   ast.UnaryOp
		in   sema.TypeHandle
		want dialect.BuiltinType
		ok   bool
	}{
		{"not bool", ast.OpNot, sc(dialect.BuiltinBool), dialect.BuiltinBool, true},
		{"not int unrestricted (V1)", ast.OpNot, sc(dialect.BuiltinInt), dialect.BuiltinBool, true},
		{"not string unrestricted (V1)", ast.OpNot, sc(dialect.BuiltinString), dialect.BuiltinBool, true},
		{"neg int", ast.OpNeg, sc(dialect.BuiltinInt), dialect.BuiltinInt, true},
		{"neg float", ast.OpNeg, sc(dialect.BuiltinFloat), dialect.BuiltinFloat, true},
		{"neg Number", ast.OpNeg, sc(dialect.BuiltinNumber), dialect.BuiltinNumber, true},
		{"neg BigFloat", ast.OpNeg, sc(dialect.BuiltinBigFloat), dialect.BuiltinBigFloat, true},
		{"neg int64 rejected", ast.OpNeg, sc(dialect.BuiltinInt64), 0, false},
		{"neg string rejected", ast.OpNeg, sc(dialect.BuiltinString), 0, false},
		{"neg enum rejected (exact scalar only)", ast.OpNeg, byName("PlainRank"), 0, false},
		{"pos float like neg", ast.OpPos, sc(dialect.BuiltinFloat), dialect.BuiltinFloat, true},
		{"pos int64 rejected", ast.OpPos, sc(dialect.BuiltinInt64), 0, false},
		{"bitnot int (stock S005)", ast.OpBitNot, sc(dialect.BuiltinInt), dialect.BuiltinInt, true},
		{"bitnot int64 rejected (stock probe)", ast.OpBitNot, sc(dialect.BuiltinInt64), 0, false},
		{"bitnot float rejected (stock probe)", ast.OpBitNot, sc(dialect.BuiltinFloat), 0, false},
	}
	for _, tc := range cases {
		got, ok := reg.UnaryResult(tc.op, rv(tc.in))
		if ok != tc.ok {
			t.Errorf("%s: ok=%v, want %v", tc.desc, ok, tc.ok)
			continue
		}
		if tc.ok {
			c, isSc := scalarCarrierOfT(got)
			if !isSc || c != tc.want {
				t.Errorf("%s: result carrier=%v, want %v", tc.desc, c, tc.want)
			}
		}
	}
	// Nil operand: `!` still types bool per V1 bindOperand flow.
	got, ok := reg.UnaryResult(ast.OpNot, sema.NilCastValue())
	if !ok || !sema.SameType(got, sc(dialect.BuiltinBool)) {
		t.Errorf("not nil = %+v/%v, want bool/true", got, ok)
	}
	if _, ok := reg.UnaryResult(ast.OpNeg, sema.NilCastValue()); ok {
		t.Errorf("neg nil must reject")
	}
}

func scalarCarrierOfT(h sema.TypeHandle) (dialect.BuiltinType, bool) {
	p, ok := h.Payload.(*sema.ScalarTypePayload)
	if !ok {
		return 0, false
	}
	return p.Carrier, true
}

func TestBinaryResultArithmetic(t *testing.T) {
	reg, from := opFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	i, f, n, bf := sc(dialect.BuiltinInt), sc(dialect.BuiltinFloat), sc(dialect.BuiltinNumber), sc(dialect.BuiltinBigFloat)
	i64, s := sc(dialect.BuiltinInt64), sc(dialect.BuiltinString)

	cases := []struct {
		desc     string
		op       ast.BinaryOp
		l, r     sema.TypeHandle
		compound bool
		want     dialect.BuiltinType
		ok       bool
	}{
		{"int+float", ast.OpAdd, i, f, false, dialect.BuiltinFloat, true},
		{"float*int", ast.OpMul, f, i, false, dialect.BuiltinFloat, true},
		{"int+Number", ast.OpAdd, i, n, false, dialect.BuiltinNumber, true},
		{"Number*float", ast.OpMul, n, f, false, dialect.BuiltinFloat, true},
		{"BigFloat-int", ast.OpSub, bf, i, false, dialect.BuiltinBigFloat, true},
		{"int/BigFloat", ast.OpDiv, i, bf, false, dialect.BuiltinBigFloat, true},
		{"int%int", ast.OpMod, i, i, false, dialect.BuiltinInt, true},
		{"int%BigFloat rejected", ast.OpMod, i, bf, false, 0, false},
		{"int64+int rejected plain", ast.OpAdd, i64, i, false, 0, false},
		{"int64+int compound", ast.OpAdd, i64, i, true, dialect.BuiltinInt64, true},
		{"int64%int compound", ast.OpMod, i64, i, true, dialect.BuiltinInt64, true},
		{"float%int64 plain rejected", ast.OpMod, f, i64, false, 0, false},
		{"string+int concat", ast.OpAdd, s, i, false, dialect.BuiltinString, true},
		{"int+string concat", ast.OpAdd, i, s, false, dialect.BuiltinString, true},
		{"string-string rejected", ast.OpSub, s, s, false, 0, false},
		{"enum+int rejected exact-scalar", ast.OpAdd, byName("PlainRank"), i, false, 0, false},
		{"string enum+int rejected", ast.OpAdd, byName("Mood"), i, false, 0, false},
		{"string enum+string concat via right scalar", ast.OpAdd, byName("Mood"), s, false, dialect.BuiltinString, true},
		{"vector+vector via vector ABI", ast.OpAdd, sc(dialect.BuiltinVector3), sc(dialect.BuiltinVector3), false, dialect.BuiltinVector3, true},
	}
	for _, tc := range cases {
		got, ok := reg.BinaryResultMode(tc.op, rv(tc.l), rv(tc.r), tc.compound)
		if ok != tc.ok {
			t.Errorf("%s: ok=%v, want %v", tc.desc, ok, tc.ok)
			continue
		}
		if tc.ok {
			if c, isSc := scalarCarrierOfT(got); !isSc || c != tc.want {
				t.Errorf("%s: result=%v, want carrier %v", tc.desc, c, tc.want)
			}
		}
	}
	// Plain BinaryResult is the non-compound mode.
	if _, ok := reg.BinaryResult(ast.OpAdd, rv(i64), rv(i)); ok {
		t.Errorf("plain BinaryResult must reject int64 arithmetic")
	}
}

func TestBinaryResultBitwiseAndCompare(t *testing.T) {
	reg, from := opFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	i, f, s, b := sc(dialect.BuiltinInt), sc(dialect.BuiltinFloat), sc(dialect.BuiltinString), sc(dialect.BuiltinBool)
	i64 := sc(dialect.BuiltinInt64)
	boo := sc(dialect.BuiltinBool)

	bit := []struct {
		desc string
		op   ast.BinaryOp
		l, r sema.TypeHandle
		ok   bool
	}{
		{"int&int", ast.OpBitAnd, i, i, true},
		{"int|int", ast.OpBitOr, i, i, true},
		{"int^int", ast.OpBitXor, i, i, true},
		{"int<<int", ast.OpShl, i, i, true},
		{"int64&int rejected", ast.OpBitAnd, i64, i, false},
		{"float|int rejected", ast.OpBitOr, f, i, false},
		{"enum int&int rejected", ast.OpBitAnd, byName("PlainRank"), i, false},
	}
	for _, tc := range bit {
		got, ok := reg.BinaryResult(tc.op, rv(tc.l), rv(tc.r))
		if ok != tc.ok {
			t.Errorf("%s: ok=%v want %v", tc.desc, ok, tc.ok)
		}
		if tc.ok && !sema.SameType(got, i) {
			t.Errorf("%s: result=%+v want int", tc.desc, got)
		}
	}

	cmp := []struct {
		desc string
		op   ast.BinaryOp
		l, r sema.CastValue
		ok   bool
	}{
		{"int==string any pair", ast.OpEq, rv(i), rv(s), true},
		{"enum==string", ast.OpNeq, rv(byName("Mood")), rv(s), true},
		{"nil==int", ast.OpEq, sema.NilCastValue(), rv(i), true},
		{"bool&&bool", ast.OpAnd, rv(b), rv(b), true},
		{"bool||int rejected", ast.OpOr, rv(b), rv(i), false},
		{"int<bool rejected logical", ast.OpAnd, rv(i), rv(b), false},
		{"int<float order", ast.OpLt, rv(i), rv(f), true},
		{"int64<BigFloat order numeric", ast.OpLte, rv(i64), rv(sc(dialect.BuiltinBigFloat)), true},
		{"int enum < int via carrier", ast.OpLt, rv(byName("PlainRank")), rv(i), true},
		{"string enum < int rejected", ast.OpLt, rv(byName("Mood")), rv(i), false},
		{"string<string rejected order", ast.OpGt, rv(s), rv(s), false},
		{"nil < int", ast.OpLt, sema.NilCastValue(), rv(i), true},
		{"vector < vector deferred", ast.OpLt, rv(sc(dialect.BuiltinVector3)), rv(sc(dialect.BuiltinVector3)), false},
	}
	for _, tc := range cmp {
		got, ok := reg.BinaryResult(tc.op, tc.l, tc.r)
		if ok != tc.ok {
			t.Errorf("%s: ok=%v want %v", tc.desc, ok, tc.ok)
			continue
		}
		if tc.ok && !sema.SameType(got, boo) {
			t.Errorf("%s: result=%+v want bool", tc.desc, got)
		}
	}
	// Invalid operand handles reject even equality.
	if _, ok := reg.BinaryResult(ast.OpEq, rv(sema.TypeHandle{}), rv(i)); ok {
		t.Errorf("invalid operand must reject equality")
	}
}

// TestGraphFieldCompoundGate pins the Inc6 compoundWantOK move:
// the graph-field compound gate verdicts are unchanged after
// moving from assign.go's switch into the operator matrix —
// including the string-want restriction (plain BinaryResultMode
// would concat, the graph-field gate rejects).
func TestGraphFieldCompoundGate(t *testing.T) {
	reg, _ := opFixture(t)
	i, i64, f, s := sc(dialect.BuiltinInt), sc(dialect.BuiltinInt64), sc(dialect.BuiltinFloat), sc(dialect.BuiltinString)
	cases := []struct {
		desc string
		op   ast.BinaryOp
		want sema.TypeHandle
		arg  sema.TypeHandle
		ok   bool
	}{
		{"int64 += int", ast.OpAdd, i64, i, true},
		{"int &= int", ast.OpBitAnd, i, i, true},
		{"string += int gate rejects", ast.OpAdd, s, i, false},
		{"float &= int gate rejects", ast.OpBitAnd, f, i, false},
		{"int64 &= int gate rejects", ast.OpBitAnd, i64, i, false},
	}
	for _, tc := range cases {
		got := reg.CompatibleValue(tc.want, rv(tc.arg), sema.GraphFieldCompat(tc.op, true, false))
		if got != tc.ok {
			t.Errorf("%s: CompatibleValue=%v, want %v", tc.desc, got, tc.ok)
		}
	}
}
