package alloc

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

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

// FormatVersion identifies the StableHash byte format. Cache
// keys embed it (Phase 9.1b) so a format change busts L3
// entries instead of silently reusing numbers from another
// scheme. Bump only when the hash input format changes.
const FormatVersion = "stablehash-v1"

// maxCollisionRounds bounds the keyed-salt probe in StableID
// (V2 policy lesson): a key whose first 1024 candidate slots are
// all reserved or taken fails closed via Exceeded instead of
// scanning an unbounded range. With the 2^53-scale span, reaching
// the bound needs 1024 consecutive collisions for one key.
const maxCollisionRounds = 1024

// Allocator assigns deterministic IDs for one compilation. The
// named spaces are keyed by caller-built identity strings (for
// example module-qualified type identities from the sema registry),
// never by bare names alone: two modules may declare the same type
// name and must receive different IDs.
//
// All identity arithmetic is in the dialect.ID domain (int64);
// uint64 appears only inside StableHash, the byte-level hash the
// ID is derived from. The seed passed to New is already the
// effective seed (editor UIDSeed raised to dialect.IDFloor,
// computed by the toolchain Generation), and reserved holds
// editor-owned IDs probing must skip.
type Allocator struct {
	seedEff  dialect.ID
	reserved map[dialect.ID]bool
	taken    map[dialect.ID]string
	spaces   map[Space]map[string]dialect.ID
	derived  map[string]DerivedType
	byID     map[dialect.ID]DerivedType
	frozen   bool
	missing  map[string]bool
	exceeded bool
}

// New builds an empty allocator. reserved holds editor-owned IDs
// that probing must skip. The reserved set is copied.
func New(seedEff dialect.ID, reserved map[dialect.ID]bool) *Allocator {
	res := make(map[dialect.ID]bool, len(reserved))
	for id := range reserved {
		res[id] = true
	}
	return &Allocator{
		seedEff:  seedEff,
		reserved: res,
		taken:    map[dialect.ID]string{},
		spaces:   map[Space]map[string]dialect.ID{},
		derived:  map[string]DerivedType{},
	}
}

// SeedEff returns the effective seed the allocator was built with.
func (a *Allocator) SeedEff() dialect.ID { return a.seedEff }

// Exceeded reports whether the allocatable range was exhausted
// (seed at/above the ceiling, or no free ID found within the
// bounded probe). Session turns this into a diagnostic; the
// allocator never reports on its own.
func (a *Allocator) Exceeded() bool { return a.exceeded }

// Reserve marks an ID as editor-reserved so probing avoids it.
func (a *Allocator) Reserve(id dialect.ID) { a.reserved[id] = true }

// IsReserved reports whether id is in the reserved set.
func (a *Allocator) IsReserved(id dialect.ID) bool { return a.reserved[id] }

// StableHash is the deterministic keyed hash behind StableID:
// sha256(namespace || 0 || key || 0 || salt), first 8 bytes
// big-endian, masked to dialect.MaxStableID. Exported so tests and
// diagnostics can reproduce candidate IDs from the documented
// formula (the V1 byte format, preserved for ID parity; the salt
// is decimal text — V2's binary-salt variant is deliberately not
// adopted because the byte format is part of the cache contract).
func StableHash(namespace, key string, salt uint64) uint64 {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%d", namespace, key, salt)
	sum := h.Sum(nil)
	return binary.BigEndian.Uint64(sum[:8]) & dialect.MaxStableID.Uint64()
}

// StableID derives a key-addressed ID in [seedEff+1,
// dialect.MaxStableID], probing with a keyed salt past reserved
// IDs and collisions, bounded by maxCollisionRounds. It returns
// 0 (and sets Exceeded) only when the range is empty or the bound
// is exhausted. A key's slot sequence depends only on its
// namespace+key, the seed and the reserved set — never on when
// other keys allocated — except that a slot already taken by a
// different key is skipped, which is why bulk callers use
// AllocateSet (sorted assignment) rather than raw StableID.
func (a *Allocator) StableID(namespace, key string) dialect.ID {
	if a.seedEff >= dialect.MaxStableID {
		a.exceeded = true
		return 0
	}
	minID := a.seedEff + 1
	span := uint64(dialect.MaxStableID - a.seedEff) // == MaxStableID-minID+1
	for salt := uint64(0); salt < maxCollisionRounds; salt++ {
		id := minID + dialect.ID(StableHash(namespace, key, salt)%span)
		if id == 0 || a.reserved[id] {
			continue
		}
		if _, used := a.taken[id]; used {
			continue
		}
		a.taken[id] = namespace + "\x00" + key
		return id
	}
	a.exceeded = true
	return 0
}

// IDFor returns the allocated ID for an identity in a space.
func (a *Allocator) IDFor(space Space, identity string) (dialect.ID, bool) {
	if m, ok := a.spaces[space]; ok {
		id, ok := m[identity]
		return id, ok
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
		m = map[string]dialect.ID{}
		a.spaces[space] = m
	}
	m[identity] = id
	return id
}

// BulkItem is one allocation request in an unordered batch. The
// batch is a set: AllocateSet's result depends only on the set of
// identities, never on slice order.
type BulkItem struct {
	Space    Space
	Identity string
}

// AllocateSet allocates a batch of identities as a pure function
// of the identity set: items are deduplicated and assigned in
// (space, identity) sorted order, so probing outcomes (the only
// order-sensitive step) are reproducible regardless of the order
// the caller collected them in. The returned slice aligns with
// the input order. Repeated identities dedupe through Allocate,
// so a second identical batch returns identical IDs. This is the
// bulk entry point for the sema symbol phase.
func (a *Allocator) AllocateSet(items []BulkItem) []dialect.ID {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(x, y BulkItem) int {
		if c := strings.Compare(string(x.Space), string(y.Space)); c != 0 {
			return c
		}
		return strings.Compare(x.Identity, y.Identity)
	})
	byItem := make(map[BulkItem]dialect.ID, len(sorted))
	for _, it := range sorted {
		if _, ok := byItem[it]; ok {
			continue
		}
		byItem[it] = a.Allocate(it.Space, it.Identity)
	}
	out := make([]dialect.ID, len(items))
	for i, it := range items {
		out[i] = byItem[it]
	}
	return out
}
