package toolchain_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/toolchain"
)

// SeedEff/Reserved are generation data (Audit-1 D0): the seed is
// the editor UIDSeed raised to the dialect floor, and the reserved
// set is the snapshot's reserved IDs handed to the allocator
// verbatim (previously dropped at the session wiring).
func TestGenerationSeedAndReserved(t *testing.T) {
	gen := toolchain.NewGeneration("t", nil, nil)
	if got := gen.SeedEff(); got != uint64(dialect.IDFloor) {
		t.Errorf("no-editor SeedEff = %d, want floor %d", got, uint64(dialect.IDFloor))
	}
	if len(gen.Reserved()) != 0 {
		t.Errorf("no-editor Reserved = %v, want empty", gen.Reserved())
	}

	ed := &toolchain.EditorSnapshot{
		UIDSeed:  250000,
		Reserved: map[dialect.ID]bool{-5: true, 130000: true},
	}
	gen = toolchain.NewGenerationFull("t", nil, nil, nil, "", ed)
	if got := gen.SeedEff(); got != 250000 {
		t.Errorf("editor SeedEff = %d, want UIDSeed 250000", got)
	}
	res := gen.Reserved()
	if len(res) != 2 || !res[-5] || !res[130000] {
		t.Errorf("Reserved = %v, want {-5, 130000}", res)
	}
	res[999] = true
	if gen.Reserved()[999] {
		t.Error("Reserved must return a copy; caller mutation leaked into the generation")
	}

	// A UIDSeed below the floor stays at the floor.
	low := &toolchain.EditorSnapshot{UIDSeed: 42}
	gen = toolchain.NewGenerationFull("t", nil, nil, nil, "", low)
	if got := gen.SeedEff(); got != uint64(dialect.IDFloor) {
		t.Errorf("below-floor SeedEff = %d, want floor %d", got, uint64(dialect.IDFloor))
	}
}
