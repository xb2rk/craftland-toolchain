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

func TestCarrierZeroLiterals(t *testing.T) {
	want := map[string]string{
		"bool": "false", "string": `""`, "int": "0", "int64": "0",
		"float": "0", "Color": "#00000000", "Vector2": "Vector2{0,0}",
		"Vector3": "Vector3{0,0,0}", "Quaternion": "Quaternion{0,0,0,0}",
	}
	for name, lit := range want {
		if got := carriers.zeroLiteral(name); got != lit {
			t.Errorf("zeroLiteral(%q) = %q, want %q", name, got, lit)
		}
	}
	if got := carriers.zeroLiteral("unknown"); got != "0" {
		t.Errorf("zeroLiteral(unknown) = %q, want legacy default 0", got)
	}
	for _, name := range []string{"object", "Type", "LocString", "BigFloat"} {
		if carriers.isValueCarrier(name) {
			t.Errorf("isValueCarrier(%q) = true, want false (no wire zero)", name)
		}
	}
}

func TestCarrierLiteralKinds(t *testing.T) {
	cases := map[string]string{
		"true": "bool", "false": "bool", `"x"`: "string", "42": "int",
		"#ff0000": "Color", "1.5": "float", "Vector2{1,2}": "",
		"hello": "", "": "",
	}
	for lit, want := range cases {
		if got := primitiveLiteralType(lit); got != want {
			t.Errorf("primitiveLiteralType(%q) = %q, want %q", lit, got, want)
		}
	}
}

func TestEnumLiteralCarrierViaRegistry(t *testing.T) {
	cases := []struct {
		lit  string
		kind string
		ok   bool
	}{
		{"", "", true},
		{"42", "int", true},
		{"2147483648", "", false}, // OB56 int32 enum constraint
		{"true", "bool", true},
		{`"x"`, "string", true},
		{"#ff0000", "Color", true},
		{"1.5", "float", true},
		{"Vector2{1,2}", "Vector2", true},
		{"Vector3{1,2,3}", "Vector3", true},
		{"Vector3{1,2}", "", false},
		{"Quaternion{0,0,0,0}", "", false}, // preserved: no Quaternion enums
		{"hello", "", false},
	}
	for _, tc := range cases {
		kind, ok := enumLiteralCarrier(tc.lit)
		if kind != tc.kind || ok != tc.ok {
			t.Errorf("enumLiteralCarrier(%q) = (%q, %v), want (%q, %v)", tc.lit, kind, ok, tc.kind, tc.ok)
		}
	}
}

func TestEnumValuesDecodeViaRegistry(t *testing.T) {
	strDecl := syntax.Decl{Kind: "enum", Members: []syntax.Member{
		{Name: "A", InitText: `"a"`}, {Name: "B", InitText: `"b"`},
	}}
	values, itemType, valid := enumValues(strDecl)
	if !valid || itemType != scalarString || len(values) != 2 ||
		values[0].Str != "a" || !values[0].IsString || values[1].Str != "b" {
		t.Fatalf("string enum decode = %+v type=%d valid=%v", values, itemType, valid)
	}

	colorDecl := syntax.Decl{Kind: "enum", Members: []syntax.Member{{Name: "C", InitText: "#ff0000"}}}
	values, itemType, valid = enumValues(colorDecl)
	wantColor, _ := parseColorLiteral("#ff0000")
	if !valid || itemType != scalarColor || len(values) != 1 || values[0].Integer != wantColor {
		t.Fatalf("Color enum decode = %+v type=%d valid=%v", values, itemType, valid)
	}

	intDecl := syntax.Decl{Kind: "enum", Members: []syntax.Member{
		{Name: "A", InitText: "5"}, {Name: "B"}, {Name: "C"},
	}}
	values, itemType, valid = enumValues(intDecl)
	if !valid || itemType != scalarInt || len(values) != 3 ||
		values[0].Integer != 5 || values[1].Integer != 6 || values[2].Integer != 7 {
		t.Fatalf("int enum decode = %+v type=%d valid=%v", values, itemType, valid)
	}

	boolDecl := syntax.Decl{Kind: "enum", Members: []syntax.Member{{Name: "T", InitText: "true"}}}
	values, itemType, valid = enumValues(boolDecl)
	if !valid || itemType != scalarBool || len(values) != 1 ||
		values[0].Literal != "true" || values[0].Carrier != "bool" {
		t.Fatalf("bool enum decode = %+v type=%d valid=%v", values, itemType, valid)
	}

	mixed := syntax.Decl{Kind: "enum", Members: []syntax.Member{
		{Name: "A", InitText: "1"}, {Name: "B", InitText: `"x"`},
	}}
	if _, _, valid := enumValues(mixed); valid {
		t.Fatal("mixed-carrier enum accepted, want invalid")
	}
}

func TestCarrierFlags(t *testing.T) {
	for _, name := range []string{"int", "int64", "float", "BigFloat"} {
		if !carriers.isNumeric(name) {
			t.Errorf("isNumeric(%q) = false, want true", name)
		}
	}
	if carriers.isNumeric("string") || carriers.isNumeric("Number") {
		t.Error("isNumeric(string/Number) = true, want false (Number is operand typing, not a carrier)")
	}
	if !carriers.isBoxedInt64("int64") || carriers.isBoxedInt64("int") {
		t.Error("isBoxedInt64 mismatch: want only int64")
	}
	for _, name := range []string{"bool", "int", "int64", "float", "string", "LocString", "Vector2", "Vector3", "Quaternion", "Color", "Type", "object"} {
		if !carriers.isRuntimeCast(name) {
			t.Errorf("isRuntimeCast(%q) = false, want true", name)
		}
	}
	if carriers.isRuntimeCast("BigFloat") || carriers.isRuntimeCast("entity") {
		t.Error("isRuntimeCast(BigFloat/entity) = true, want false")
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
	v, ok := parseColorLiteral(s)
	if !ok {
		t.Fatalf("parseColorLiteral(%q) failed", s)
	}
	return v
}
