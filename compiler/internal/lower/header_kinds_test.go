package lower_test

import (
	"testing"

	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/lower"
)

// TestHeaderKindsCoverAllIRKinds pins lower's header handler
// table against ir.AllHeaderKinds: a new HeaderKind without a
// lower row fails here (Phase 8R Inc3 exhaustiveness).
func TestHeaderKindsCoverAllIRKinds(t *testing.T) {
	got := lower.HeaderKinds()
	want := ir.AllHeaderKinds()
	if len(got) != len(want) {
		t.Fatalf("lower.HeaderKinds = %d kinds, want %d (ir.AllHeaderKinds)", len(got), len(want))
	}
	seen := map[ir.HeaderKind]bool{}
	for _, k := range got {
		if seen[k] {
			t.Errorf("lower.HeaderKinds lists %d twice", k)
		}
		seen[k] = true
	}
	for _, k := range want {
		if !seen[k] {
			t.Errorf("lower has no header row for ir.HeaderKind %d", k)
		}
	}
}
