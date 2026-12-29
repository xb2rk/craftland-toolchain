package alloc

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"

	"craftland/compiler/internal/dialect"
)

// Space is a named allocation space. The string value is the hash
// namespace byte-for-byte (V1: "type", "prop", "event"), so it is
// part of the ID contract, not a display label.
type Space string

const (
	SpaceType  Space = "type"
	SpaceProp  Space = "prop"
	SpaceEvent Space = "event"
)

// Allocator assigns deterministic IDs for one compilation. The
// named spaces are keyed by caller-built identity strings (for
// example module-qualified type identities from the sema registry),
// never by bare names alone: two modules may declare the same type
// name and must receive different IDs.
type Allocator struct {
	seedEff  uint64
	reserved map[uint64]bool
	taken    map[uint64]string
	spaces   map[Space]map[string]uint64
	derived  map[string]DerivedType
	byID     map[uint64]DerivedType
	frozen   bool
	missing  map[string]bool
	exceeded bool
}

// New builds an empty allocator. seedEff is the effective seed
// (max of the editor UIDSeed and dialect.IDFloor, computed by the
// toolchain/session layer); reserved holds editor-owned IDs that
// probing must skip. The reserved set is copied.
func New(seedEff uint64, reserved map[uint64]bool) *Allocator {
	res := make(map[uint64]bool, len(reserved))
	for id := range reserved {
		res[id] = true
	}
	return &Allocator{
		seedEff:  seedEff,
		reserved: res,
		taken:    map[uint64]string{},
		spaces:   map[Space]map[string]uint64{},
		derived:  map[string]DerivedType{},
	}
}

// SeedEff returns the effective seed the allocator was built with.
func (a *Allocator) SeedEff() uint64 { return a.seedEff }

// Exceeded reports whether the allocatable range was exhausted
// (seed at/above the ceiling, or no free ID found). Session turns
// this into a diagnostic; the allocator never reports on its own.
func (a *Allocator) Exceeded() bool { return a.exceeded }

// Reserve marks an ID as editor-reserved so probing avoids it.
func (a *Allocator) Reserve(id uint64) { a.reserved[id] = true }

// IsReserved reports whether id is in the reserved set.
func (a *Allocator) IsReserved(id uint64) bool { return a.reserved[id] }

// StableHash is the deterministic keyed hash behind StableID:
// sha256(namespace || 0 || key || 0 || salt), first 8 bytes
// big-endian, masked to dialect.MaxStableID. Exported so tests and
// diagnostics can reproduce candidate IDs from the documented
// formula (the V1 byte format, preserved for ID parity).
func StableHash(namespace, key string, salt uint64) uint64 {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%d", namespace, key, salt)
	sum := h.Sum(nil)
	return binary.BigEndian.Uint64(sum[:8]) & dialect.MaxStableID.Uint64()
}

// StableID derives a key-addressed ID in [seedEff+1,
// dialect.MaxStableID], probing with a keyed salt past reserved IDs
// and collisions. It returns 0 (and sets Exceeded) only when the
// range is empty or exhausted. Note the one order-sensitive case:
// if two keys collide at salt 0, whichever allocates first holds
// the ID; the Phase 3 bulk allocation runs in a deterministic
// (topological) order, which is what makes probing reproducible.
func (a *Allocator) StableID(namespace, key string) dialect.ID {
	maxID := dialect.MaxStableID.Uint64()
	if a.seedEff >= maxID {
		a.exceeded = true
		return 0
	}
	minID := a.seedEff + 1
	span := maxID - a.seedEff // == MaxStableID-minID+1
	for salt := uint64(0); salt < span; salt++ {
		id := minID + StableHash(namespace, key, salt)%span
		if id == 0 || a.reserved[id] {
			continue
		}
		if _, used := a.taken[id]; used {
			continue
		}
		a.taken[id] = namespace + "\x00" + key
		return dialect.ID(id)
	}
	a.exceeded = true
	return 0
}

// IDFor returns the allocated ID for an identity in a space.
func (a *Allocator) IDFor(space Space, identity string) (dialect.ID, bool) {
	if m, ok := a.spaces[space]; ok {
		id, ok := m[identity]
		return dialect.ID(id), ok
	}
	return 0, false
}

// TypeID is IDFor(SpaceType, identity).
func (a *Allocator) TypeID(identity string) (dialect.ID, bool) {
	return a.IDFor(SpaceType, identity)
}

// Allocate returns the ID for an identity, allocating it on first
// use. Re-allocating the same identity is idempotent. It returns 0
// only when the range is exhausted (see Exceeded).
func (a *Allocator) Allocate(space Space, identity string) dialect.ID {
	if id, ok := a.IDFor(space, identity); ok {
		return id
	}
	id := a.StableID(string(space), identity)
	if id == 0 {
		return 0
	}
	m, ok := a.spaces[space]
	if !ok {
		m = map[string]uint64{}
		a.spaces[space] = m
	}
	m[identity] = id.Uint64()
	return id
}

// BulkItem is one allocation request in an ordered batch. The
// batch order is the caller's canonical (topological) order and
// is part of the result: the taken table is global across
// spaces, so cross-space sequencing affects collision probing.
type BulkItem struct {
	Space    Space
	Identity string
}

// AllocateOrdered allocates items in slice order, returning the
// ID per item (0 only where the range is exhausted; see
// Exceeded). Repeated identities dedupe through Allocate, so a
// second identical batch returns identical IDs. This is the
// bulk entry point for the sema symbol phase: the allocator
// owns the mechanics, the caller owns the order.
func (a *Allocator) AllocateOrdered(items []BulkItem) []dialect.ID {
	out := make([]dialect.ID, len(items))
	for i, it := range items {
		out[i] = a.Allocate(it.Space, it.Identity)
	}
	return out
}
