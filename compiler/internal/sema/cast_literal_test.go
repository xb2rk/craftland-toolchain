package sema

import (
	"testing"

	"craftland/compiler/internal/dialect"
)

// TestLitCastAction pins the Phase 8R Inc9b stamped verdicts
// against the Inc5 probe matrix rows (I5P1-I5P15/S009): sema
// owns the action now; emit only executes it.
func TestLitCastAction(t *testing.T) {
	r := &Registry{}
	sc := func(c dialect.BuiltinType) TypeHandle { return ScalarType(c) }
	cases := []struct {
		desc   string
		target TypeHandle
		val    CastValue
		want   dialect.CastLitAction
	}{
		{"int->int keeps", sc(dialect.BuiltinInt), LiteralValue(sc(dialect.BuiltinInt), dialect.IntLiteralOf(5)), dialect.CastLitKeepInt},
		{"int->int64 keeps", sc(dialect.BuiltinInt64), LiteralValue(sc(dialect.BuiltinInt), dialect.IntLiteralOf(7)), dialect.CastLitKeepInt64},
		{"overflow int->int64 zero", sc(dialect.BuiltinInt64), LiteralValue(sc(dialect.BuiltinInt), dialect.LiteralValue{Kind: dialect.LitInt, Lit: &dialect.IntLit{Dec: dialect.Decimal{Digits: "9999999999999999999999"}, DecOK: true}}), dialect.CastLitZeroSlot},
		{"int->float zero", sc(dialect.BuiltinFloat), LiteralValue(sc(dialect.BuiltinInt), dialect.IntLiteralOf(5)), dialect.CastLitZeroSlot},
		{"float->int zero", sc(dialect.BuiltinInt), LiteralValue(sc(dialect.BuiltinFloat), floatLit()), dialect.CastLitZeroSlot},
		{"float->float encodes", sc(dialect.BuiltinFloat), LiteralValue(sc(dialect.BuiltinFloat), floatLit()), dialect.CastLitEncodeTarget},
		{"float->int64 zero", sc(dialect.BuiltinInt64), LiteralValue(sc(dialect.BuiltinFloat), floatLit()), dialect.CastLitZeroSlot},
		{"int->string zero", sc(dialect.BuiltinString), LiteralValue(sc(dialect.BuiltinInt), dialect.IntLiteralOf(5)), dialect.CastLitZeroSlot},
		{"int->bool zero", sc(dialect.BuiltinBool), LiteralValue(sc(dialect.BuiltinInt), dialect.IntLiteralOf(5)), dialect.CastLitZeroSlot},
		{"string->string encodes", sc(dialect.BuiltinString), LiteralValue(sc(dialect.BuiltinString), dialect.StringLiteralOf("x")), dialect.CastLitEncodeTarget},
		{"string->int zero", sc(dialect.BuiltinInt), LiteralValue(sc(dialect.BuiltinString), dialect.StringLiteralOf("x")), dialect.CastLitZeroSlot},
		{"nil->int zero", sc(dialect.BuiltinInt), LiteralValue(TypeHandle{}, dialect.LiteralValue{Kind: dialect.LitNil, Lit: &dialect.NilLit{}}), dialect.CastLitZeroSlot},
		{"nil form->int zero", sc(dialect.BuiltinInt), NilCastValue(), dialect.CastLitZeroSlot},
		{"runtime defaults encode", sc(dialect.BuiltinInt), RuntimeValue(sc(dialect.BuiltinInt)), dialect.CastLitEncodeTarget},
	}
	for _, tc := range cases {
		cr := r.Cast(tc.target, tc.val)
		if got := r.litCastAction(tc.target, tc.val, cr); got != tc.want {
			t.Errorf("%s: litCastAction = %d, want %d (cast ok=%v rule=%q zero=%v/%v)", tc.desc, got, tc.want, cr.OK, cr.Rule, cr.LiteralZero, cr.HasLiteralZero)
		}
	}
}

func floatLit() dialect.LiteralValue {
	return dialect.LiteralValue{Kind: dialect.LitFloat, Lit: &dialect.FloatLit{F64: 1.5, F64OK: true, Dec: dialect.Decimal{Digits: "15", Exp: -1}, DecOK: true}}
}
