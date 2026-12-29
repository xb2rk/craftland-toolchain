package ast_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Phase 8R Increment 4 truth table for the single literal
// parse. Expectations come from fresh stock probes
// (lab/stock-oracle fixtures I4P1-I4P22, 2026-12-29) decoded
// from stock OB56 output; probe IDs referenced per group.

func TestParseLiteralValueInt(t *testing.T) {
	cases := []struct {
		text  string
		neg   bool
		i64   int64
		i64OK bool
		decOK bool
	}{
		{"0", false, 0, true, true},
		{"42", false, 42, true, true},
		{"1_000", false, 1000, true, true},                              // I4P2
		{"0x10", false, 16, true, false},                                // I4P2 value, I4P21 BigFloat reject
		{"0XFF", false, 255, true, false},                               // I4P2
		{"0b101", false, 5, true, false},                                // I4P2
		{"0o17", false, 15, true, false},                                // I4P2
		{"0123", false, 83, true, false},                                // I4P15 octal value, I4P18 BigFloat reject
		{"0o123", false, 83, true, false},                               // I4P15
		{"0777", false, 511, true, false},                               // I4P15
		{"08", false, 0, false, false},                                  // I4P1 stock grammar reject
		{"9223372036854775807", false, 9223372036854775807, true, true}, // I4P6 accepted
		{"9223372036854775808", false, 0, false, true},                  // I4P6 rejected into int; decimal parts still exact
		{"10", true, -10, true, true},                                   // folded neg
		{"0x10", true, -16, true, false},                                // folded neg, prefixed
	}
	for _, tc := range cases {
		v := ast.ParseLiteralValue(dialect.LitInt, tc.text, tc.neg)
		if v.Kind != dialect.LitInt {
			t.Errorf("%q kind = %d, want LitInt", tc.text, v.Kind)
		}
		if v.I64OK != tc.i64OK || (tc.i64OK && v.I64 != tc.i64) {
			t.Errorf("%q neg=%v I64 = %d/%v, want %d/%v", tc.text, tc.neg, v.I64, v.I64OK, tc.i64, tc.i64OK)
		}
		if v.DecOK != tc.decOK {
			t.Errorf("%q neg=%v DecOK = %v, want %v (Dec=%+v)", tc.text, tc.neg, v.DecOK, tc.decOK, v.Dec)
		}
		if tc.decOK {
			wantNeg := tc.neg
			if v.Dec.Neg != wantNeg {
				t.Errorf("%q Dec.Neg = %v, want %v", tc.text, v.Dec.Neg, wantNeg)
			}
		}
	}
	// Exact decimal parts for the plain decimal spellings.
	v := ast.ParseLiteralValue(dialect.LitInt, "1_000", false)
	if v.Dec.Digits != "1000" || v.Dec.Exp != 0 {
		t.Errorf("1_000 Dec = %+v, want digits 1000 exp 0", v.Dec)
	}
}

func TestParseLiteralValueFloat(t *testing.T) {
	cases := []struct {
		text  string
		neg   bool
		f64   float64
		f64OK bool
		decOK bool
	}{
		{"1_0.5", false, 10.5, true, true},   // I4P8
		{".5", false, 0.5, true, true},       // I4P8
		{"0x1.8p1", false, 3, true, false},   // I4P8 float ok, I4P9 BigFloat reject
		{"0123.5", false, 123.5, true, true}, // I4P8/I4P22
		{"1e3", false, 1000, true, true},     // I4P8
		{"1.5", true, -1.5, true, true},      // folded neg
		{"1e", false, 0, false, false},       // dangling exponent
	}
	for _, tc := range cases {
		v := ast.ParseLiteralValue(dialect.LitFloat, tc.text, tc.neg)
		if v.Kind != dialect.LitFloat {
			t.Errorf("%q kind = %d, want LitFloat", tc.text, v.Kind)
		}
		if v.F64OK != tc.f64OK || (tc.f64OK && v.F64 != tc.f64) {
			t.Errorf("%q neg=%v F64 = %v/%v, want %v/%v", tc.text, tc.neg, v.F64, v.F64OK, tc.f64, tc.f64OK)
		}
		if v.DecOK != tc.decOK {
			t.Errorf("%q neg=%v DecOK = %v, want %v (Dec=%+v)", tc.text, tc.neg, v.DecOK, tc.decOK, v.Dec)
		}
	}
	dec := []struct {
		text   string
		neg    bool
		kind   dialect.LiteralKind
		digits string
		exp    int32
	}{
		{"1_0.5", false, dialect.LitFloat, "105", -1},
		{".5", false, dialect.LitFloat, "5", -1},
		{"0123.5", false, dialect.LitFloat, "01235", -1},
		{"1.50e3", false, dialect.LitFloat, "150", 1},
		{"0.5e-2", true, dialect.LitFloat, "05", -3},
		{"1.25e100", false, dialect.LitFloat, "125", 98},
	}
	for _, tc := range dec {
		v := ast.ParseLiteralValue(tc.kind, tc.text, tc.neg)
		if !v.DecOK || v.Dec.Digits != tc.digits || v.Dec.Exp != tc.exp || v.Dec.Neg != tc.neg {
			t.Errorf("%q Dec = %+v (ok=%v), want digits %q exp %d neg %v", tc.text, v.Dec, v.DecOK, tc.digits, tc.exp, tc.neg)
		}
	}
	// Imaginary spellings carry no numeric value (I4P13).
	v := ast.ParseLiteralValue(dialect.LitImag, "3i", false)
	if v.Kind != dialect.LitImag || v.F64OK || v.DecOK {
		t.Errorf("3i = %+v, want kind-only LitImag", v)
	}
}

func TestParseLiteralValueStringRuneBoolColor(t *testing.T) {
	strCases := []struct{ text, want string }{
		{`"x\ty"`, "x\ty"},    // I4P19 interpreted escape
		{"`raw\\n`", "raw\n"}, // I4P19 raw escapes decode too
		{`"q\"z"`, `q"z`},     // I4P19
		{"`a \" b`", `a " b`}, // raw content: escaped quote decodes like interpreted
		{`""`, ""},            // empty
		{"`plain`", "plain"},  // raw without escapes
	}
	for _, tc := range strCases {
		v := ast.ParseLiteralValue(dialect.LitString, tc.text, false)
		if v.Kind != dialect.LitString || v.Str != tc.want {
			t.Errorf("%q Str = %q, want %q", tc.text, v.Str, tc.want)
		}
	}
	runeCases := []struct {
		text string
		want rune
	}{
		{`'A'`, 'A'},
		{`'\n'`, '\n'},
		{`'\x41'`, 'A'},
	}
	for _, tc := range runeCases {
		v := ast.ParseLiteralValue(dialect.LitRune, tc.text, false)
		if v.Kind != dialect.LitRune || v.Rune != tc.want {
			t.Errorf("%q Rune = %q, want %q", tc.text, v.Rune, tc.want)
		}
	}
	if v := ast.ParseLiteralValue(dialect.LitBool, "true", false); !v.Bool {
		t.Errorf("true Bool = %+v, want true", v)
	}
	if v := ast.ParseLiteralValue(dialect.LitBool, "false", false); v.Bool {
		t.Errorf("false Bool = %+v, want false", v)
	}
	// I4P10 decoded stock values (sign-extended int32).
	colorCases := []struct {
		text   string
		want   int64
		wantOK bool
	}{
		{"#F00", -16776961, true},
		{"#F008", -16777080, true},
		{"#FF0000", -16776961, true},
		{"#FF000080", -16777088, true},
		{"#00000000", 0, true},
		{"#FF", 0, false}, // I4P11 stock rejects bad length
		{"#FFFFF", 0, false},
	}
	for _, tc := range colorCases {
		v := ast.ParseLiteralValue(dialect.LitColor, tc.text, false)
		if v.ColorOK != tc.wantOK || (tc.wantOK && v.Color != tc.want) {
			t.Errorf("%q Color = %d/%v, want %d/%v", tc.text, v.Color, v.ColorOK, tc.want, tc.wantOK)
		}
	}
	// Nil carries kind only.
	v := ast.ParseLiteralValue(dialect.LitNil, "nil", false)
	if v.Kind != dialect.LitNil || v.I64OK || v.F64OK || v.DecOK || v.ColorOK {
		t.Errorf("nil = %+v, want kind-only LitNil", v)
	}
}
