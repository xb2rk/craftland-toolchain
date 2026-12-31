package carrier

import (
	"testing"

	"craftland/compiler/internal/syntax"
)

func TestCarrierZeroLiterals(t *testing.T) {
	want := map[string]string{
		"bool": "false", "string": `""`, "int": "0", "int64": "0",
		"float": "0", "Color": "#00000000", "Vector2": "Vector2{0,0}",
		"Vector3": "Vector3{0,0,0}", "Quaternion": "Quaternion{0,0,0,0}",
	}
	for name, lit := range want {
		if got := Table.ZeroLiteral(name); got != lit {
			t.Errorf("zeroLiteral(%q) = %q, want %q", name, got, lit)
		}
	}
	if got := Table.ZeroLiteral("unknown"); got != "0" {
		t.Errorf("zeroLiteral(unknown) = %q, want legacy default 0", got)
	}
	for _, name := range []string{"object", "Type", "LocString", "BigFloat"} {
		if Table.IsValueCarrier(name) {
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
		if got := Table.LiteralKind(lit); got != want {
			t.Errorf("Table.LiteralKind(%q) = %q, want %q", lit, got, want)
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
		kind, ok := Table.EnumLiteralKind(tc.lit)
		if kind != tc.kind || ok != tc.ok {
			t.Errorf("Table.EnumLiteralKind(%q) = (%q, %v), want (%q, %v)", tc.lit, kind, ok, tc.kind, tc.ok)
		}
	}
}

func TestEnumValuesDecodeViaRegistry(t *testing.T) {
	strDecl := syntax.Decl{Kind: "enum", Members: []syntax.Member{
		{Name: "A", InitText: `"a"`}, {Name: "B", InitText: `"b"`},
	}}
	values, itemType, valid := DecodeEnumValues(strDecl)
	if !valid || itemType != pinString || len(values) != 2 ||
		values[0].Str != "a" || !values[0].IsString || values[1].Str != "b" {
		t.Fatalf("string enum decode = %+v type=%d valid=%v", values, itemType, valid)
	}

	colorDecl := syntax.Decl{Kind: "enum", Members: []syntax.Member{{Name: "C", InitText: "#ff0000"}}}
	values, itemType, valid = DecodeEnumValues(colorDecl)
	wantColor, _ := syntax.ParseColorLiteral("#ff0000")
	if !valid || itemType != pinColor || len(values) != 1 || values[0].Integer != wantColor {
		t.Fatalf("Color enum decode = %+v type=%d valid=%v", values, itemType, valid)
	}

	intDecl := syntax.Decl{Kind: "enum", Members: []syntax.Member{
		{Name: "A", InitText: "5"}, {Name: "B"}, {Name: "C"},
	}}
	values, itemType, valid = DecodeEnumValues(intDecl)
	if !valid || itemType != pinInt || len(values) != 3 ||
		values[0].Integer != 5 || values[1].Integer != 6 || values[2].Integer != 7 {
		t.Fatalf("int enum decode = %+v type=%d valid=%v", values, itemType, valid)
	}

	boolDecl := syntax.Decl{Kind: "enum", Members: []syntax.Member{{Name: "T", InitText: "true"}}}
	values, itemType, valid = DecodeEnumValues(boolDecl)
	if !valid || itemType != pinBool || len(values) != 1 ||
		values[0].Literal != "true" || values[0].Carrier != "bool" {
		t.Fatalf("bool enum decode = %+v type=%d valid=%v", values, itemType, valid)
	}

	mixed := syntax.Decl{Kind: "enum", Members: []syntax.Member{
		{Name: "A", InitText: "1"}, {Name: "B", InitText: `"x"`},
	}}
	if _, _, valid := DecodeEnumValues(mixed); valid {
		t.Fatal("mixed-carrier enum accepted, want invalid")
	}
}

func TestCarrierFlags(t *testing.T) {
	for _, name := range []string{"int", "int64", "float", "BigFloat"} {
		if !Table.IsNumeric(name) {
			t.Errorf("isNumeric(%q) = false, want true", name)
		}
	}
	if Table.IsNumeric("string") || Table.IsNumeric("Number") {
		t.Error("isNumeric(string/Number) = true, want false (Number is operand typing, not a carrier)")
	}
	if !Table.IsBoxedInt64("int64") || Table.IsBoxedInt64("int") {
		t.Error("isBoxedInt64 mismatch: want only int64")
	}
	for _, name := range []string{"bool", "int", "int64", "float", "string", "LocString", "Vector2", "Vector3", "Quaternion", "Color", "Type", "object"} {
		if !Table.IsRuntimeCast(name) {
			t.Errorf("isRuntimeCast(%q) = false, want true", name)
		}
	}
	if Table.IsRuntimeCast("BigFloat") || Table.IsRuntimeCast("entity") {
		t.Error("isRuntimeCast(BigFloat/entity) = true, want false")
	}
}
