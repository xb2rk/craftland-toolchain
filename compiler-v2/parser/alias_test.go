package parser

import (
	"testing"

	"craftland/compiler-v2/ast"
)

// GRAMMAR §4.3/§9.4: alias RHS distinguishes union (|) from intersection (&).
func TestParseAliasRecordsUnionAndIntersection(t *testing.T) {
	src := "alias NumberLike = int | float\nalias EntityAndTransform = entity<Player> & Transform\n"
	f, diags := Parse([]byte(src), 1)
	if len(diags) != 0 {
		t.Fatalf("parse diags: %+v", diags)
	}
	want := map[string]ast.AliasOp{
		"NumberLike":         ast.AliasUnion,
		"EntityAndTransform": ast.AliasIntersection,
	}
	found := map[string]bool{}
	for _, d := range f.Decls {
		ad, ok := d.(*ast.AliasDecl)
		if !ok {
			continue
		}
		op, wantOp := want[ad.Name]
		if !wantOp {
			t.Fatalf("unexpected alias %s", ad.Name)
		}
		if ad.Target.AliasOp != op {
			t.Fatalf("%s: AliasOp = %d, want %d", ad.Name, ad.Target.AliasOp, op)
		}
		if len(ad.Target.Alternatives) != 2 {
			t.Fatalf("%s: alternatives = %d, want 2", ad.Name, len(ad.Target.Alternatives))
		}
		found[ad.Name] = true
	}
	if len(found) != len(want) {
		t.Fatalf("aliases found %v, want %v", found, want)
	}
}
