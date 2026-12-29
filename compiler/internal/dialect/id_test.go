package dialect_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
)

// TestIDDomains pins the Phase 8R ID decision: one physical
// type, three value domains, one wire conversion pair.
func TestIDDomains(t *testing.T) {
	// Wire roundtrip preserves negatives (stock-local IDs) and
	// sentinels exactly.
	for _, id := range []dialect.ID{-174009, -2, -1, 0, 1, 240, dialect.IDFloor, dialect.MaxStableID} {
		if got := dialect.IDFromUint64(id.Uint64()); got != id {
			t.Errorf("roundtrip %d: got %d", id, got)
		}
	}
	if dialect.RetVoid.Uint64() != ^uint64(0) || dialect.RetSub.Uint64() != ^uint64(0)-1 {
		t.Errorf("sentinel wire forms = %d/%d, want MaxUint64/MaxUint64-1",
			dialect.RetVoid.Uint64(), dialect.RetSub.Uint64())
	}
	// Allocated domain is (IDFloor, MaxStableID] only.
	for _, tc := range []struct {
		id   dialect.ID
		want bool
	}{
		{dialect.IDFloor + 1, true},
		{dialect.MaxStableID, true},
		{dialect.IDFloor, false},
		{0, false},
		{-174009, false},
		{dialect.RetVoid, false},
	} {
		if got := tc.id.IsAllocated(); got != tc.want {
			t.Errorf("ID(%d).IsAllocated() = %v, want %v", tc.id, got, tc.want)
		}
	}
	// Stock domain: negatives and the positive reserved range,
	// never 0 (the object pin) and never allocated IDs.
	if !dialect.ID(-174009).IsStock() || !dialect.ID(777).IsStock() {
		t.Error("negative/reserved IDs must be stock")
	}
	if dialect.ID(0).IsStock() || (dialect.IDFloor + 1).IsStock() {
		t.Error("0 and allocated IDs must not be stock")
	}
	// Sentinels are recognized by predicate, not ad-hoc < 0.
	if !dialect.RetVoid.IsReturnSentinel() || !dialect.RetSub.IsReturnSentinel() {
		t.Error("RetVoid/RetSub must be return sentinels")
	}
	if dialect.ID(-174009).IsReturnSentinel() || dialect.ID(240).IsReturnSentinel() {
		t.Error("ordinary IDs must not be return sentinels")
	}
}
