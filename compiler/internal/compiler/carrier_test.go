package compiler

import (
	"reflect"
	"testing"

	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

func carrierMirrorFixture() *loader.BuiltinSymbol {
	return &loader.BuiltinSymbol{TypesByName: map[string]uint64{
		"object": carrier.PinObject, "bool": carrier.PinBool, "int": carrier.PinInt,
		"float": carrier.PinFloat, "string": carrier.PinString, "Vector3": carrier.PinVector3,
		"int64": carrier.PinInt64, "Vector2": carrier.PinVector2, "Color": carrier.PinColor,
		"Type": carrier.PinType, "Component": 164,
		"EventID": 358, "Property": 180,
	}}
}

func TestCarrierPinsValidateAgainstMirror(t *testing.T) {
	bs := carrierMirrorFixture()
	if err := emit.ValidateBuiltinScalars(bs); err != nil {
		t.Fatalf("pinned mirror rejected: %v", err)
	}
	// Optional scalars may be absent (minimal hermetic fixture).
	bs.TypesByName["Color"] = 0
	delete(bs.TypesByName, "Color")
	delete(bs.TypesByName, "Vector2")
	if err := emit.ValidateBuiltinScalars(bs); err != nil {
		t.Fatalf("mirror without optional scalars rejected: %v", err)
	}
	// Drift on any pinned carrier fails closed.
	bs = carrierMirrorFixture()
	bs.TypesByName["bool"] = 999
	if err := emit.ValidateBuiltinScalars(bs); err == nil {
		t.Fatal("bool id drift accepted, want fail-closed")
	}
	bs = carrierMirrorFixture()
	delete(bs.TypesByName, "int")
	if err := emit.ValidateBuiltinScalars(bs); err == nil {
		t.Fatal("missing required int accepted, want fail-closed")
	}
}

func TestEncodeLiteralViaRegistry(t *testing.T) {
	cases := []struct {
		text, typ string
		want      *wire.Msg
	}{
		{"true", "bool", wire.VarValueBool(true)},
		{"false", "bool", wire.VarValueBool(false)},
		{"#ff0000", "Color", wire.VarValueInt(mustColor(t, "#ff0000"))},
		{"Vector3{1,2,3}", "", wire.VarValueVector3(1, 2, 3)},
		{"Vector2{1,2}", "Vector2", wire.VarValueVector2(1, 2)},
		{"1.5", "float", wire.VarValueFloat(1.5)},
		{`"x"`, "string", strVal("x")},
		{"42", "int", wire.VarValueInt(42)},
		{"3000000000", "", wire.BoxedInt64Value(3000000000)},
		{"", "int", nil},
		{"garbage", "float", nil},
	}
	for _, tc := range cases {
		got := carrier.Table.EncodeLiteral(tc.text, tc.typ)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("carrier.Table.EncodeLiteral(%q, %q) = %+v, want %+v", tc.text, tc.typ, got, tc.want)
		}
	}
}

func mustColor(t *testing.T, s string) int64 {
	t.Helper()
	v, ok := syntax.ParseColorLiteral(s)
	if !ok {
		t.Fatalf("syntax.ParseColorLiteral(%q) failed", s)
	}
	return v
}
