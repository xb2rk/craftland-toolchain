package compiler

import (
	"reflect"
	"testing"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

func carrierMirrorFixture() *loader.BuiltinSymbol {
	return &loader.BuiltinSymbol{TypesByName: map[string]uint64{
		"object": scalarObject, "bool": scalarBool, "int": scalarInt,
		"float": scalarFloat, "string": scalarString, "Vector3": scalarVector3,
		"int64": scalarInt64, "Vector2": scalarVector2, "Color": scalarColor,
		"Type": scalarTypeID, "Component": componentBase,
		"EventID": scalarEventID, "Property": scalarProperty,
	}}
}

func TestCarrierPinsValidateAgainstMirror(t *testing.T) {
	bs := carrierMirrorFixture()
	if err := validateBuiltinScalars(bs); err != nil {
		t.Fatalf("pinned mirror rejected: %v", err)
	}
	// Optional scalars may be absent (minimal hermetic fixture).
	bs.TypesByName["Color"] = 0
	delete(bs.TypesByName, "Color")
	delete(bs.TypesByName, "Vector2")
	if err := validateBuiltinScalars(bs); err != nil {
		t.Fatalf("mirror without optional scalars rejected: %v", err)
	}
	// Drift on any pinned carrier fails closed.
	bs = carrierMirrorFixture()
	bs.TypesByName["bool"] = 999
	if err := validateBuiltinScalars(bs); err == nil {
		t.Fatal("bool id drift accepted, want fail-closed")
	}
	bs = carrierMirrorFixture()
	delete(bs.TypesByName, "int")
	if err := validateBuiltinScalars(bs); err == nil {
		t.Fatal("missing required int accepted, want fail-closed")
	}
}

func TestEncodeLiteralViaRegistry(t *testing.T) {
	cases := []struct {
		text, typ string
		want      *wire.Msg
	}{
		{"true", "bool", boolVal(true)},
		{"false", "bool", boolVal(false)},
		{"#ff0000", "Color", intVal(mustColor(t, "#ff0000"))},
		{"Vector3{1,2,3}", "", vector3Value(1, 2, 3)},
		{"Vector2{1,2}", "Vector2", vector2Value(1, 2)},
		{"1.5", "float", floatVal(1.5)},
		{`"x"`, "string", strVal("x")},
		{"42", "int", intVal(42)},
		{"3000000000", "", boxedTypeOrInt64(3000000000)},
		{"", "int", nil},
		{"garbage", "float", nil},
	}
	for _, tc := range cases {
		got := encodeLiteralValue(tc.text, tc.typ)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("encodeLiteralValue(%q, %q) = %+v, want %+v", tc.text, tc.typ, got, tc.want)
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
