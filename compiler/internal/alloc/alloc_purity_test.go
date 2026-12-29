package alloc

import (
	"fmt"
	"testing"

	"craftland/compiler/internal/dialect"
)

// D1 purity contract: AllocateSet is a pure function of the
// identity set. Two allocators fed the same identities in
// different input orders (including duplicates) must agree on
// every per-identity ID, because assignment happens in sorted
// (space, identity) order regardless of caller order.
func TestAllocateSetPureFunctionOfIdentitySet(t *testing.T) {
	var items []BulkItem
	for i := 0; i < 40; i++ {
		items = append(items, BulkItem{SpaceType, fmt.Sprintf("mod%d.Type%d", i%5, i)})
		items = append(items, BulkItem{SpaceProp, fmt.Sprintf("mod%d.Type%d.Field", i%5, i)})
	}
	// Reverse + rotate the input order deterministically.
	rev := make([]BulkItem, 0, len(items)+1)
	for i := len(items) - 1; i >= 0; i-- {
		rev = append(rev, items[i])
	}
	rev = append(rev, items[7]) // duplicate identity

	a := New(dialect.IDFloor, nil)
	idsA := a.AllocateSet(items)
	b := New(dialect.IDFloor, nil)
	idsB := b.AllocateSet(rev)

	byItem := make(map[BulkItem]dialect.ID, len(items))
	for i, it := range items {
		if idsA[i] == 0 {
			t.Fatalf("items[%d] (%v/%q) allocated 0", i, it.Space, it.Identity)
		}
		byItem[it] = idsA[i]
	}
	for i, it := range rev {
		if idsB[i] != byItem[it] {
			t.Fatalf("rev[%d] (%v/%q) = %d, want %d (order leaked into assignment)", i, it.Space, it.Identity, idsB[i], byItem[it])
		}
	}
}

// The collision probe is bounded (V2 lesson): when every
// candidate slot within the bound is reserved, StableID fails
// closed (0 + Exceeded) instead of scanning forever.
func TestStableIDBoundedProbeFailsClosed(t *testing.T) {
	seed := dialect.MaxStableID - 1 // span 1: the only slot is MaxStableID
	a := New(seed, map[dialect.ID]bool{dialect.MaxStableID: true})
	if got := a.StableID("type", "OnlyType"); got != 0 {
		t.Fatalf("StableID with sole slot reserved = %d, want 0", got)
	}
	if !a.Exceeded() {
		t.Fatal("Exceeded()=false after bounded probe exhaustion")
	}
	// The same key allocates fine without the reservation.
	b := New(seed, nil)
	if got := b.StableID("type", "OnlyType"); got != dialect.MaxStableID {
		t.Fatalf("StableID = %d, want the sole slot %d", got, dialect.MaxStableID)
	}
}
