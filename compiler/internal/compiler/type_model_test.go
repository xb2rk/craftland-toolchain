package compiler

import "testing"

func TestEnumCarrierInference(t *testing.T) {
	cases := []struct {
		name      string
		decl      Decl
		itemType  uint64
		base      string
		wantNames []string
	}{
		{
			name: "int",
			decl: Decl{Members: []Member{
				{Kind: "enum-member", Name: "Zero", InitText: "0"},
				{Kind: "enum-member", Name: "One"},
			}},
			itemType:  scalarInt,
			wantNames: []string{"Zero", "One"},
		},
		{
			name: "string",
			decl: Decl{Members: []Member{
				{Kind: "enum-member", Name: "A", InitText: `"alpha"`},
				{Kind: "enum-member", Name: "B", InitText: "`" + "beta" + "`"},
			}},
			itemType:  scalarString,
			wantNames: []string{"A", "B"},
		},
		{
			name: "color",
			decl: Decl{Members: []Member{
				{Kind: "enum-member", Name: "Red", InitText: "#FF0000"},
				{Kind: "enum-member", Name: "Blue", InitText: "#0000FFFF"},
			}},
			itemType:  scalarColor,
			base:      "Color",
			wantNames: []string{"Red", "Blue"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values, itemType, ok := enumValues(tc.decl)
			if !ok {
				t.Fatal("enumValues rejected valid enum")
			}
			if itemType != tc.itemType || enumBaseName(tc.decl) != tc.base {
				t.Fatalf("carrier = (%d, %q), want (%d, %q)", itemType, enumBaseName(tc.decl), tc.itemType, tc.base)
			}
			if len(values) != len(tc.wantNames) {
				t.Fatalf("values = %+v, want %v", values, tc.wantNames)
			}
			for i, name := range tc.wantNames {
				if values[i].name != name {
					t.Fatalf("value %d = %q, want %q", i, values[i].name, name)
				}
			}
		})
	}
}

func TestEnumCarrierRejectsMixedKinds(t *testing.T) {
	decl := Decl{Members: []Member{
		{Kind: "enum-member", Name: "A", InitText: `"alpha"`},
		{Kind: "enum-member", Name: "B", InitText: "1"},
	}}
	if _, _, ok := enumValues(decl); ok {
		t.Fatal("mixed string/int enum was accepted")
	}
	if enumBaseName(decl) != "" {
		t.Fatalf("mixed enum inferred base %q", enumBaseName(decl))
	}
}

func TestCoercibleControlTypes(t *testing.T) {
	accepted := [][2]string{
		{"bool", "bool"},
		{"int", "int"},
		{"int", "bool"},
		{"int64", "bool"},
		{"Number", "bool"},
		{"int64", "int"},
		{"Number", "int"},
		{"int", "Number"},
	}
	for _, pair := range accepted {
		if !coercibleTo(pair[0], pair[1]) {
			t.Fatalf("coercibleTo(actual=%q, expected=%q) = false, want true", pair[0], pair[1])
		}
	}
	rejected := [][2]string{
		{"string", "bool"},
		{"bool", "string"},
		{"float", "int"},
		{"int", "float"},
		{"bool", "int"},
	}
	for _, pair := range rejected {
		if coercibleTo(pair[0], pair[1]) {
			t.Fatalf("coercibleTo(actual=%q, expected=%q) = true, want false", pair[0], pair[1])
		}
	}
}
