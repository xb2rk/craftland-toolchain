package symalloc

import "testing"

func TestAllocator_DeterministicHash(t *testing.T) {
	a := New(0)
	id1 := a.AllocType("Foo")
	id2 := a.AllocType("Foo")
	if id1 != id2 { t.Fatalf("not stable: %d %d", id1, id2) }
	if id1 < AllocFloor { t.Fatalf("below floor: %d", id1) }
	b := New(0)
	if b.AllocType("Foo") != id1 { t.Fatalf("not deterministic across allocators") }
}

func TestAllocator_StockSeq(t *testing.T) {
	a := New(0)
	a.Mode = ModeStockSeq
	a.Counter = 100017
	id1 := a.AllocType("A")
	id2 := a.AllocType("B")
	if id1 != 100018 || id2 != 100019 { t.Fatalf("seq ids: %d %d", id1, id2) }
}

func TestAllocator_InternRuntimeEntity(t *testing.T) {
	a := New(0)
	a.Mode = ModeStockSeq
	a.Counter = 100000
	x := a.InternRuntimeEntity("thisEntity")
	y := a.InternRuntimeEntity("globalEntity")
	x2 := a.InternRuntimeEntity("thisEntity")
	if x != x2 { t.Fatalf("not stable") }
	if x == y { t.Fatalf("different keys should differ") }
}
