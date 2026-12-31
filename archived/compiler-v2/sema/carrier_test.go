package sema_test

import (
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/sema"
)

func TestParseIntLiteralBases(t *testing.T) {
	cases := map[string]int64{
		"0": 0, "42": 42, "-7": -7, "0xFF": 255, "0X10": 16, "0b101": 5,
		"0o17": 15, "1_000": 1000, "0xDEAD_BEEF": 3735928559, "-0x10": -16,
	}
	for in, want := range cases {
		got, ok := sema.ParseIntLiteral(in)
		if !ok || got != want {
			t.Fatalf("ParseIntLiteral(%q) = %d,%v want %d,true", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "0x", "12a", "0b12", "1.5"} {
		if _, ok := sema.ParseIntLiteral(bad); ok {
			t.Fatalf("ParseIntLiteral(%q) unexpectedly ok", bad)
		}
	}
}

func TestParseFloatAndBigFloat(t *testing.T) {
	if f, ok := sema.ParseFloatLiteral("1.5"); !ok || f != 1.5 {
		t.Fatalf("ParseFloatLiteral 1.5 = %v,%v", f, ok)
	}
	if f, ok := sema.ParseFloatLiteral("1_000.5"); !ok || f != 1000.5 {
		t.Fatalf("ParseFloatLiteral underscore = %v,%v", f, ok)
	}
	if _, ok := sema.ParseFloatLiteral("3i"); ok {
		t.Fatal("imaginary literal must not parse as float")
	}
	m, e, ok := sema.BigFloatParts("123.45")
	if !ok || m != 12345 || e != -2 {
		t.Fatalf("BigFloatParts(123.45) = %d,%d,%v want 12345,-2,true", m, e, ok)
	}
	m, e, ok = sema.BigFloatParts("-2.5e3")
	if !ok || m != -25 || e != 2 {
		t.Fatalf("BigFloatParts(-2.5e3) = %d,%d,%v want -25,2,true", m, e, ok)
	}
}

func TestOperatorABISelections(t *testing.T) {
	r := sema.NewCarrierRegistry(nil, nil)
	bit, ok := r.OperatorABI(ast.BinAnd, "int", "int")
	if !ok || bit.Opcode != "OpBitwiseCommon" || bit.Selector != 6 || bit.Carrier != "int" {
		t.Fatalf("bitwise & = %+v,%v", bit, ok)
	}
	if _, ok := r.OperatorABI(ast.BinShl, "float", "int"); ok {
		t.Fatal("shift on float must be rejected (bitwise is int-only)")
	}
	connect, ok := r.OperatorABI(ast.BinAdd, "string", "string")
	if !ok || connect.Opcode != "Connect" || !connect.Indirect {
		t.Fatalf("string + = %+v,%v, want indirect Connect", connect, ok)
	}
	if _, ok := r.OperatorABI(ast.BinAdd, "int64", "int64"); ok {
		t.Fatal("int64 arithmetic must be rejected by OperatorABI")
	}
	if _, ok := r.OperatorABI(ast.BinMod, "BigFloat", "BigFloat"); ok {
		t.Fatal("BigFloat modulo must be rejected")
	}
	cmp, ok := r.OperatorABI(ast.BinLt, "int", "int")
	if !ok || cmp.Opcode != "OpCompare" || cmp.Selector != 1 || cmp.Carrier != "bool" {
		t.Fatalf("compare < = %+v,%v", cmp, ok)
	}
	arith, ok := r.OperatorABI(ast.BinAdd, "int", "float")
	if !ok || arith.Opcode != "OpArithmetic" || arith.Selector != 1 || arith.Carrier != "float" {
		t.Fatalf("int+float = %+v,%v, want OpArithmetic/float", arith, ok)
	}
}

func TestZeroValueByCarrier(t *testing.T) {
	r := sema.NewCarrierRegistry(nil, nil)
	if _, ok := r.ZeroValue("float").(contract.FloatVal); !ok {
		t.Fatalf("float zero type = %T, want FloatVal", r.ZeroValue("float"))
	}
	if _, ok := r.ZeroValue("string").(contract.StrVal); !ok {
		t.Fatalf("string zero type = %T, want StrVal", r.ZeroValue("string"))
	}
	if _, ok := r.ZeroValue("int64").(contract.MsgVal); !ok {
		t.Fatalf("int64 zero type = %T, want boxed MsgVal", r.ZeroValue("int64"))
	}
	if _, ok := r.ZeroValue("Vector3").(contract.MsgVal); !ok {
		t.Fatalf("Vector3 zero type = %T, want empty MsgVal", r.ZeroValue("Vector3"))
	}
	if v, ok := r.ZeroValue("int").(contract.IntVal); !ok || int64(v) != 0 {
		t.Fatalf("int zero = %v,%v", r.ZeroValue("int"), ok)
	}
}
