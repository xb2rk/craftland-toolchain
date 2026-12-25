package alloc

import "testing"

func TestAllocatorSequencesAreDeterministicAndNonZero(t *testing.T) {
	// Why this test exists: zero is the "absent" sentinel, and determinism means
	// the same call order must yield the same IDs every time. A regression here
	// would silently corrupt identity across the whole pipeline.
	a := New()

	if got := a.Node(); got != 1 {
		t.Fatalf("first node id = %d, want 1", got)
	}
	if got := a.Symbol(); got != 1 {
		t.Fatalf("first symbol id = %d, want 1", got)
	}
	if got := a.Type(); got != 1 {
		t.Fatalf("first type id = %d, want 1", got)
	}
	if got := a.Graph(); got != 1 {
		t.Fatalf("first graph id = %d, want 1", got)
	}
	if got := a.Slot(); got != 1 {
		t.Fatalf("first slot id = %d, want 1", got)
	}

	// Two fresh allocators must agree, because "deterministic" means
	// independent of ambient state. We compare from the same starting point.
	freshA := New()
	freshB := New()
	for i := 0; i < 3; i++ {
		if an, bn := freshA.Node(), freshB.Node(); an != bn {
			t.Fatalf("node sequence diverged at step %d: %d vs %d", i, an, bn)
		}
	}
}
