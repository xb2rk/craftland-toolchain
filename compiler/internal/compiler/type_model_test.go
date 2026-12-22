package compiler

import (
	"testing"

	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/carrier"
	"craftland/compiler/internal/syntax"
)

func TestEnumCarrierInference(t *testing.T) {
	cases := []struct {
		name      string
		decl      syntax.Decl
		itemType  uint64
		base      string
		wantNames []string
	}{
		{
			name: "int",
			decl: syntax.Decl{Members: []syntax.Member{
				{Kind: "enum-member", Name: "Zero", InitText: "0"},
				{Kind: "enum-member", Name: "One"},
			}},
			itemType:  carrier.PinInt,
			wantNames: []string{"Zero", "One"},
		},
		{
			name: "string",
			decl: syntax.Decl{Members: []syntax.Member{
				{Kind: "enum-member", Name: "A", InitText: `"alpha"`},
				{Kind: "enum-member", Name: "B", InitText: "`" + "beta" + "`"},
			}},
			itemType:  carrier.PinString,
			wantNames: []string{"A", "B"},
		},
		{
			name: "color",
			decl: syntax.Decl{Members: []syntax.Member{
				{Kind: "enum-member", Name: "Red", InitText: "#FF0000"},
				{Kind: "enum-member", Name: "Blue", InitText: "#0000FFFF"},
			}},
			itemType:  carrier.PinColor,
			base:      "Color",
			wantNames: []string{"Red", "Blue"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values, itemType, ok := carrier.DecodeEnumValues(tc.decl)
			if !ok {
				t.Fatal("enumValues rejected valid enum")
			}
			if itemType != tc.itemType || carrier.EnumBaseName(tc.decl) != tc.base {
				t.Fatalf("carrier = (%d, %q), want (%d, %q)", itemType, carrier.EnumBaseName(tc.decl), tc.itemType, tc.base)
			}
			if len(values) != len(tc.wantNames) {
				t.Fatalf("values = %+v, want %v", values, tc.wantNames)
			}
			for i, name := range tc.wantNames {
				if values[i].Name != name {
					t.Fatalf("value %d = %q, want %q", i, values[i].Name, name)
				}
			}
		})
	}
}

func TestEnumCarrierRejectsMixedKinds(t *testing.T) {
	decl := syntax.Decl{Members: []syntax.Member{
		{Kind: "enum-member", Name: "A", InitText: `"alpha"`},
		{Kind: "enum-member", Name: "B", InitText: "1"},
	}}
	if _, _, ok := carrier.DecodeEnumValues(decl); ok {
		t.Fatal("mixed string/int enum was accepted")
	}
	if carrier.EnumBaseName(decl) != "" {
		t.Fatalf("mixed enum inferred base %q", carrier.EnumBaseName(decl))
	}
}

func TestLoopIndexTypes(t *testing.T) {
	for _, typ := range []string{"int", "float", "Number"} {
		if !bind.LoopIndexType(typ) {
			t.Fatalf("bind.LoopIndexType(%q) = false, want true", typ)
		}
	}
	for _, typ := range []string{"string", "int64", "BigFloat", "bool"} {
		if bind.LoopIndexType(typ) {
			t.Fatalf("bind.LoopIndexType(%q) = true, want false", typ)
		}
	}
}
