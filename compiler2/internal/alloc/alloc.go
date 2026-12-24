// Package alloc owns deterministic, key-addressed ID allocation.
//
// For a (namespace, key) pair, candidate IDs are derived from
// salted SHA-256 hashes mapped into [seedEff+1, 2^53-1]; a
// candidate colliding with an already-taken or editor-reserved ID
// retries with the next salt, bounded so exhaustion fails closed
// instead of looping. Because IDs are pure functions of (seedEff,
// namespace, key, reserved set, insertion order only for
// collisions), reordering graph bodies never renumbers unrelated
// symbols — the prerequisite for per-graph caching later.
//
// Lifecycle: symbols are allocated during the sequential symbol
// phase, then Freeze() makes the table immutable. Lowering workers
// only read; a request for an unregistered key after freeze records
// a missing entry and returns 0 (fail-closed diagnostic upstream)
// instead of allocating an order-dependent ID mid-flight.
package alloc

import (
	"crypto/sha256"
	"encoding/binary"
	"sort"
	"strings"
	"sync"
)

// StableMaxID bounds allocated IDs (JS-safe integer range; stock IDs
// must survive JSON round-trips).
const StableMaxID = (uint64(1) << 53) - 1

// maxProbes bounds collision retries per key. With a 2^53-wide
// range and realistic symbol counts, a free candidate is found
// within a handful of salts; hitting the bound means the range is
// effectively exhausted and allocation must fail closed.
const maxProbes = 4096

// Namespace names for the named spaces. Derived types use
// "derived:<kind>" namespaces.
const (
	SpaceType    = "type"
	SpaceProp    = "prop"
	SpaceEvent   = "event"
	SpaceDerived = "derived"
)

// DerivedType is one interned structural (anonymous) type entry:
// generic instantiations, tuple structs and function types.
type DerivedType struct {
	ID    uint64
	Key   string
	Kind  string // "struct" | "func" | "entity" | ...
	Parts []uint64
}

// Allocator is the deterministic ID table for one compile.
type Allocator struct {
	SeedEff uint64

	mu       sync.Mutex
	reserved map[uint64]bool
	taken    map[uint64]string
	named    map[string]map[string]uint64 // namespace -> key -> id
	derived  map[string]DerivedType

	frozen  bool
	missing map[string]bool
	// Exceeded is set when the ID range is exhausted (fail-closed).
	Exceeded bool
}

// New returns an allocator at effective seed seedEff (already
// max(seed, floor)). Reserved IDs (EditorGen-owned) are avoided.
func New(seedEff uint64, reserved map[uint64]bool) *Allocator {
	res := make(map[uint64]bool, len(reserved))
	for id := range reserved {
		res[id] = true
	}
	return &Allocator{
		SeedEff:  seedEff,
		reserved: res,
		taken:    map[uint64]string{},
		named:    map[string]map[string]uint64{},
		derived:  map[string]DerivedType{},
		missing:  map[string]bool{},
	}
}

// StableID allocates (or returns the existing) ID for (namespace,
// key) via the salted probing scheme. Before freeze it allocates on
// first use; after freeze an unknown key records a miss and
// returns 0.
func (a *Allocator) StableID(namespace, key string) uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	if id, ok := a.named[namespace][key]; ok {
		return id
	}
	if a.frozen {
		a.missing[namespace+"\x00"+key] = true
		return 0
	}
	id := a.probeLocked(namespace, key)
	if id == 0 {
		return 0
	}
	if a.named[namespace] == nil {
		a.named[namespace] = map[string]uint64{}
	}
	a.named[namespace][key] = id
	return id
}

// probeLocked implements the bounded salted probing loop. Caller
// holds mu.
func (a *Allocator) probeLocked(namespace, key string) uint64 {
	minID := a.SeedEff + 1
	if minID > StableMaxID {
		a.Exceeded = true
		return 0
	}
	span := StableMaxID - minID + 1
	for salt := uint64(0); salt < maxProbes; salt++ {
		id := minID + stableHash(namespace, key, salt)%span
		if a.reserved[id] {
			continue
		}
		if _, used := a.taken[id]; used {
			continue
		}
		a.taken[id] = namespace + "\x00" + key
		return id
	}
	a.Exceeded = true
	return 0
}

// stableHash derives a full-width hash of (namespace, key, salt)
// from streamed binary fields (no text formatting on the hot path).
func stableHash(namespace, key string, salt uint64) uint64 {
	h := sha256.New()
	h.Write([]byte(namespace))
	h.Write([]byte{0})
	h.Write([]byte(key))
	h.Write([]byte{0})
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], salt)
	h.Write(buf[:])
	sum := h.Sum(nil)
	return binary.BigEndian.Uint64(sum[:8])
}

// StableHash is exported for diagnostics/tests that must reproduce
// candidate IDs without allocating.
func StableHash(namespace, key string, salt uint64) uint64 {
	return stableHash(namespace, key, salt)
}

// Named allocates/returns the ID for a named symbol in a space
// (SpaceType/SpaceProp/SpaceEvent). Key is the caller's canonical
// identity string (a bare name, or name+"\x00"+file for per-site
// events). After freeze, unknown keys miss like StableID.
func (a *Allocator) Named(space, key string) uint64 {
	return a.StableID(space, key)
}

// Lookup returns the allocated ID without allocating.
func (a *Allocator) Lookup(space, key string) (uint64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.named[space][key]
	return id, ok
}

// InternDerived allocates/returns a derived (structural) type ID.
// The namespace is "derived:<kind>" so collision probing never
// crosses kinds.
func (a *Allocator) InternDerived(key, kind string, parts []uint64) uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	if old, ok := a.derived[key]; ok {
		return old.ID
	}
	if a.frozen {
		a.missing["derived:"+kind+"\x00"+key] = true
		return 0
	}
	id := a.probeLocked(SpaceDerived+":"+kind, key)
	if id == 0 {
		return 0
	}
	a.derived[key] = DerivedType{ID: id, Key: key, Kind: kind, Parts: append([]uint64(nil), parts...)}
	if a.named[SpaceDerived+":"+kind] == nil {
		a.named[SpaceDerived+":"+kind] = map[string]uint64{}
	}
	a.named[SpaceDerived+":"+kind][key] = id
	return id
}

// DerivedLookup returns a derived entry by key without allocating.
func (a *Allocator) DerivedLookup(key string) (DerivedType, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	d, ok := a.derived[key]
	return d, ok
}

// DerivedTable returns a copy of the derived table keyed by derived
// key. Callers must not mutate the allocator through it.
func (a *Allocator) DerivedTable() map[string]DerivedType {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]DerivedType, len(a.derived))
	for k, v := range a.derived {
		out[k] = DerivedType{ID: v.ID, Key: v.Key, Kind: v.Kind, Parts: append([]uint64(nil), v.Parts...)}
	}
	return out
}

// Freeze makes the allocation tables immutable. Called after the
// symbol phase, before any parallel lowering.
func (a *Allocator) Freeze() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.frozen = true
}

// Frozen reports whether Freeze has been called.
func (a *Allocator) Frozen() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.frozen
}

// Missing returns sorted "namespace:key" entries requested after
// freeze. A non-empty result means the symbol phase failed to
// pre-register something lowering needs — a bug the pipeline
// surfaces as diagnostics.
func (a *Allocator) Missing() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, 0, len(a.missing))
	for k := range a.missing {
		out = append(out, strings.ReplaceAll(k, "\x00", ":"))
	}
	sort.Strings(out)
	return out
}

// IsReserved reports whether id is editor-reserved (never allocated).
func (a *Allocator) IsReserved(id uint64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reserved[id]
}
