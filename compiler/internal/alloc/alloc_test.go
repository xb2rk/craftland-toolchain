package alloc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"craftland/compiler/internal/dialect"
)

// expectedID independently replicates the documented allocation
// formula (V1 internal/alloc stableHash + StableID): salt probing
// over sha256(namespace || 0 || key || 0 || salt), first 8 bytes BE
// masked with MaxStableID, mapped into [seedEff+1, MaxStableID],
// skipping reserved and taken IDs. Tests pin the implementation to
// the formula, not to captured output.
func expectedID(seedEff uint64, namespace, key string, reserved, taken map[uint64]bool) uint64 {
	minID := seedEff + 1
	span := dialect.MaxStableID.Uint64() - minID + 1
	for salt := uint64(0); ; salt++ {
		h := sha256.New()
		fmt.Fprintf(h, "%s\x00%s\x00%d", namespace, key, salt)
		sum := h.Sum(nil)
		id := minID + (binary.BigEndian.Uint64(sum[:8])&dialect.MaxStableID.Uint64())%span
		if reserved[id] || taken[id] {
			continue
		}
		return id
	}
}

type allocCases struct {
	SeedEff uint64 `json:"seedEff"`
	Golden  []struct {
		Space     string `json:"space"`
		Namespace string `json:"namespace"`
		Key       string `json:"key"`
	} `json:"golden"`
	ReservedSkip struct {
		Namespace string `json:"namespace"`
		Key       string `json:"key"`
	} `json:"reservedSkip"`
	OrderKeys []string `json:"orderKeys"`
}

func loadCases(t *testing.T) allocCases {
	t.Helper()
	// package dir: internal/alloc -> module root is ../..
	path := filepath.Join("..", "..", "testdata", "core", "alloc-ids", "cases.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var c allocCases
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStableIDMatchesDocumentedFormula(t *testing.T) {
	c := loadCases(t)
	a := New(dialect.ID(c.SeedEff), nil)
	taken := map[uint64]bool{}
	for _, g := range c.Golden {
		want := expectedID(c.SeedEff, g.Namespace, g.Key, nil, taken)
		got := a.StableID(g.Namespace, g.Key)
		if got != dialect.ID(want) {
			t.Fatalf("%s/%s: StableID=%d want formula %d", g.Namespace, g.Key, got, want)
		}
		if got == 0 || got.Uint64() <= c.SeedEff || got > dialect.MaxStableID {
			t.Fatalf("%s/%s: id %d out of range", g.Namespace, g.Key, got)
		}
		taken[got.Uint64()] = true
	}
	if StableHash("prop", "Monster.HP", 0) != expectedHash("prop", "Monster.HP", 0) {
		t.Fatalf("StableHash drifted from documented formula")
	}
}

func expectedHash(namespace, key string, salt uint64) uint64 {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%d", namespace, key, salt)
	sum := h.Sum(nil)
	return binary.BigEndian.Uint64(sum[:8]) & dialect.MaxStableID.Uint64()
}

func TestStableIDReservedSkipProbes(t *testing.T) {
	c := loadCases(t)
	ns, key := c.ReservedSkip.Namespace, c.ReservedSkip.Key
	blocked := expectedID(c.SeedEff, ns, key, nil, nil)
	want := expectedID(c.SeedEff, ns, key, map[uint64]bool{blocked: true}, nil)
	if want == blocked {
		t.Fatalf("test setup: probe did not move past reserved id %d", blocked)
	}
	a := New(dialect.ID(c.SeedEff), map[dialect.ID]bool{dialect.ID(blocked): true})
	if got := a.StableID(ns, key); got != dialect.ID(want) {
		t.Fatalf("StableID=%d want probed %d (reserved %d)", got, want, blocked)
	}
	if !a.IsReserved(dialect.ID(blocked)) {
		t.Fatalf("IsReserved(%d)=false", blocked)
	}
}

func TestAllocateOrderIndependent(t *testing.T) {
	c := loadCases(t)
	forward := New(dialect.ID(c.SeedEff), nil)
	reverse := New(dialect.ID(c.SeedEff), nil)
	for _, k := range c.OrderKeys {
		forward.Allocate(SpaceType, k)
	}
	for i := len(c.OrderKeys) - 1; i >= 0; i-- {
		reverse.Allocate(SpaceType, c.OrderKeys[i])
	}
	for _, k := range c.OrderKeys {
		f, okF := forward.IDFor(SpaceType, k)
		r, okR := reverse.IDFor(SpaceType, k)
		if !okF || !okR || f != r {
			t.Fatalf("key %q: forward=%d,%v reverse=%d,%v", k, f, okF, r, okR)
		}
	}
}

func TestAllocateSpacesAreIdentityKeyedAndIdempotent(t *testing.T) {
	a := New(dialect.IDFloor, nil)
	id1 := a.Allocate(SpaceType, "modA.ScoreType")
	id2 := a.Allocate(SpaceType, "modA.ScoreType")
	id3 := a.Allocate(SpaceType, "modB.ScoreType")
	if id1 == 0 || id1 != id2 {
		t.Fatalf("idempotent allocate: %d vs %d", id1, id2)
	}
	if id3 == 0 || id3 == id1 {
		t.Fatalf("same name different module must differ: %d vs %d", id1, id3)
	}
	// Same identity string in a different space is a different allocation.
	p1 := a.Allocate(SpaceProp, "modA.ScoreType")
	if p1 == 0 || p1 == id1 {
		t.Fatalf("cross-space id collision: prop=%d type=%d", p1, id1)
	}
	if got, ok := a.TypeID("modA.ScoreType"); !ok || got != id1 {
		t.Fatalf("TypeID=%d,%v want %d", got, ok, id1)
	}
}

func TestInternTypeAndFreeze(t *testing.T) {
	a := New(dialect.IDFloor, nil)
	id := a.InternType("List<int>", DerivedList, []dialect.ID{7})
	if id == 0 {
		t.Fatalf("InternType returned 0")
	}
	if again := a.InternType("List<int>", DerivedList, []dialect.ID{7}); again != id {
		t.Fatalf("re-intern: %d want %d", again, id)
	}
	a.FreezeTypes()
	if got := a.InternType("List<int>", DerivedList, []dialect.ID{7}); got != id {
		t.Fatalf("frozen hit: %d want %d", got, id)
	}
	if got := a.InternType("Map<string,int>", DerivedMap, []dialect.ID{1, 2}); got != 0 {
		t.Fatalf("frozen miss must return 0, got %d", got)
	}
	missing := a.MissingTypes()
	if !slices.Contains(missing, "Map<string,int>") {
		t.Fatalf("MissingTypes=%v, want Map<string,int> recorded", missing)
	}
	dts := a.DerivedTypes()
	if len(dts) != 1 || dts[0].ID != id || dts[0].Key != "List<int>" || !slices.Equal(dts[0].Parts, []dialect.ID{7}) {
		t.Fatalf("DerivedTypes=%+v", dts)
	}
}

func TestExceededFailsClosed(t *testing.T) {
	a := New(dialect.MaxStableID, nil)
	if got := a.StableID("type", "MyType"); got != 0 {
		t.Fatalf("seed at ceiling: StableID=%d want 0", got)
	}
	if !a.Exceeded() {
		t.Fatalf("Exceeded()=false after range exhaustion")
	}
	b := New(dialect.MaxStableID+1, nil)
	if got := b.Allocate(SpaceType, "MyType"); got != 0 || !b.Exceeded() {
		t.Fatalf("seed past ceiling: id=%d exceeded=%v", got, b.Exceeded())
	}
}

// AllocateSet allocates a batch as a pure function of the
// identity set (D1): input order never changes per-identity IDs,
// repeated identities dedupe, the returned slice aligns with
// input order, and a second pass is idempotent. This supersedes
// the old caller-order contract of AllocateOrdered.
func TestAllocateSet(t *testing.T) {
	items := []BulkItem{
		{SpaceType, "modB.TypeB"},
		{SpaceProp, "modB.TypeB.Field"},
		{SpaceType, "modA.TypeA"},
		{SpaceType, "modB.TypeB"},
		{SpaceEvent, "modC.Event"},
	}
	a := New(dialect.IDFloor, nil)
	ids := a.AllocateSet(items)
	for i, id := range ids {
		if id == 0 {
			t.Fatalf("ids[%d] (%v/%q) = 0", i, items[i].Space, items[i].Identity)
		}
	}
	if ids[0] != ids[3] {
		t.Fatalf("repeated identity must dedupe: %d vs %d", ids[0], ids[3])
	}
	byItem := make(map[BulkItem]dialect.ID, len(items))
	for i, it := range items {
		byItem[it] = ids[i]
	}
	// Shuffled input order yields identical per-identity IDs.
	shuffled := []BulkItem{items[4], items[2], items[3], items[1], items[0]}
	b := New(dialect.IDFloor, nil)
	sids := b.AllocateSet(shuffled)
	for i, it := range shuffled {
		if sids[i] != byItem[it] {
			t.Fatalf("shuffled allocation for %v/%q = %d, want %d", it.Space, it.Identity, sids[i], byItem[it])
		}
	}
	again := a.AllocateSet(items)
	for i := range items {
		if again[i] != ids[i] {
			t.Fatalf("second set pass ids[%d] = %d, want %d (idempotent)", i, again[i], ids[i])
		}
	}
}

// Translated from V1 TestStableSymbolIDsIndependentOfFileOrder
// AndAdditions (stable_ids_test.go): appending unrelated symbols
// at the end of the canonical order must not change existing
// IDs, and derived interning is independent of named allocation.
func TestAllocateSetIndependentOfAdditions(t *testing.T) {
	base := []BulkItem{
		{SpaceType, "project/A.fcc/component/Widget"},
		{SpaceType, "project/A.fcc/enum/Mode"},
		{SpaceEvent, "project/A.fcc/event/Ping"},
		{SpaceProp, "project/A.fcc/component/Widget.Value"},
	}
	extra := append(append([]BulkItem(nil), base...),
		BulkItem{SpaceType, "project/Z.fcc/type/Added"},
		BulkItem{SpaceProp, "project/Z.fcc/component/Other.X"},
	)
	a := New(dialect.ID(100017), nil)
	idsA := a.AllocateSet(base)
	c := New(dialect.ID(100017), nil)
	idsC := c.AllocateSet(extra)
	for i := range base {
		if idsA[i] == 0 || idsC[i] != idsA[i] {
			t.Fatalf("item %d changed after additions: %d vs %d", i, idsA[i], idsC[i])
		}
	}
	if idsC[len(base)] == 0 || idsC[len(extra)-1] == 0 {
		t.Fatalf("added symbols not allocated: %v", idsC)
	}
	// Derived interning does not depend on unrelated named ids.
	intRow, _ := dialect.CarrierByName("int")
	intPin := intRow.Pin
	da := New(dialect.ID(100017), nil)
	da.AllocateSet(base)
	dc := New(dialect.ID(100017), nil)
	dc.AllocateSet(extra)
	if got, want := dc.InternType("List<int>", DerivedList, []dialect.ID{dialect.ID(intPin)}), da.InternType("List<int>", DerivedList, []dialect.ID{dialect.ID(intPin)}); got != want || got == 0 {
		t.Fatalf("derived id changed after additions: %d vs %d", got, want)
	}
}

func TestReserveAfterConstruction(t *testing.T) {
	a := New(dialect.IDFloor, nil)
	a.Reserve(1234567)
	if !a.IsReserved(1234567) || a.IsReserved(7654321) {
		t.Fatalf("Reserve/IsReserved mismatch")
	}
}
