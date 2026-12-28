// Package alloc owns deterministic, key-addressed ID allocation
// (port of V1 internal/alloc semantics): IDs derive from
// sha256(namespace || key || salt) mapped into [seedEff+1, 2^53-1],
// skipping editor-reserved IDs and collisions by deterministic
// probing. Allocation inputs come from the sema index symbols.
package alloc

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"

	"craftland/compiler-v3/internal/dialect"
)

// StableMaxID is the top of the allocatable ID range. The numeric
// bound lives in dialect (single source); this alias keeps the
// alloc-local name for existing callers/tests.
const StableMaxID = dialect.MaxStableID

// DerivedType is one interned structural type entry.
type DerivedType struct {
	ID    uint64
	Key   string
	Kind  string
	Parts []uint64
}

type eventSite struct{ file, name string }

// Allocator assigns deterministic IDs for one compilation.
type Allocator struct {
	SeedEff    uint64
	Types      map[string]uint64
	typesByID  map[string]uint64
	Props      map[string]uint64
	propsByID  map[string]uint64
	Events     map[string]uint64
	eventSites map[eventSite]uint64
	reserved   map[uint64]bool
	derived    map[string]DerivedType
	taken      map[uint64]string
	Exceeded   bool
}

func (a *Allocator) ensureTaken() {
	if a.taken != nil {
		return
	}
	a.taken = map[uint64]string{}
	for name, id := range a.Types {
		a.taken[id] = "type\x00" + name
	}
	for name, id := range a.Props {
		a.taken[id] = "prop\x00" + name
	}
	for name, id := range a.Events {
		// Per-site entries share the bare-name slot; recording the
		// bare owner here is only for collision bookkeeping.
		if _, exists := a.taken[id]; !exists {
			a.taken[id] = "event\x00" + name
		}
	}
	for key, t := range a.derived {
		a.taken[t.ID] = "derived\x00" + key
	}
}

// StableHash is the deterministic keyed hash behind StableID.
func StableHash(namespace, key string, salt uint64) uint64 {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%d", namespace, key, salt)
	sum := h.Sum(nil)
	return binary.BigEndian.Uint64(sum[:8]) & StableMaxID
}

// StableID derives a key-addressed ID in [SeedEff+1, 2^53-1].
func (a *Allocator) StableID(namespace, key string) uint64 {
	a.ensureTaken()
	minID := a.SeedEff + 1
	if minID > StableMaxID {
		a.Exceeded = true
		return 0
	}
	span := StableMaxID - minID + 1
	for salt := uint64(0); salt < span; salt++ {
		id := minID + StableHash(namespace, key, salt)%span
		if id == 0 || a.reserved[id] {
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

// InternType returns the stable ID for a derived-type key, allocating
// on first use. Sequential emit keeps this deterministic.
func (a *Allocator) InternType(key, kind string, parts []uint64) uint64 {
	if a == nil {
		return 0
	}
	if old, ok := a.derived[key]; ok {
		return old.ID
	}
	id := a.StableID("derived:"+kind, key)
	if id != 0 {
		if a.derived == nil {
			a.derived = map[string]DerivedType{}
		}
		a.derived[key] = DerivedType{ID: id, Key: key, Kind: kind, Parts: parts}
	}
	return id
}

// DerivedTable returns the live derived table (sorted by ID view via
// DerivedTypes).
func (a *Allocator) DerivedTable() map[string]DerivedType { return a.derived }

// DerivedTypes returns interned derived types sorted by ID.
func (a *Allocator) DerivedTypes() []DerivedType {
	if a == nil {
		return nil
	}
	out := make([]DerivedType, 0, len(a.derived))
	for _, v := range a.derived {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// TypeID returns the allocated ID for a named type, if any.
func (a *Allocator) TypeID(name string) (uint64, bool) {
	if a == nil {
		return 0, false
	}
	id, ok := a.Types[name]
	return id, ok
}

// TypeIDFor returns the allocated ID for a type identity key
// (module-qualified, collision-safe across same-named types).
func (a *Allocator) TypeIDFor(id string) (uint64, bool) {
	if a == nil {
		return 0, false
	}
	v, ok := a.typesByID[id]
	return v, ok
}

// SetTypeIDFor records the allocated ID for a type identity key.
func (a *Allocator) SetTypeIDFor(id string, v uint64) {
	if a == nil || id == "" || v == 0 {
		return
	}
	if a.typesByID == nil {
		a.typesByID = map[string]uint64{}
	}
	a.typesByID[id] = v
}

func propIdentityKey(module, owner, member string) string {
	return module + "\x00" + owner + "." + member
}

// PropIDFor returns the allocated ID for a property by identity
// (module + owner + member), collision-safe across modules.
func (a *Allocator) PropIDFor(module, owner, member string) (uint64, bool) {
	if a == nil {
		return 0, false
	}
	v, ok := a.propsByID[propIdentityKey(module, owner, member)]
	return v, ok
}

// SetPropIDFor records the allocated ID for a property identity.
func (a *Allocator) SetPropIDFor(module, owner, member string, v uint64) {
	if a == nil || v == 0 {
		return
	}
	if a.propsByID == nil {
		a.propsByID = map[string]uint64{}
	}
	a.propsByID[propIdentityKey(module, owner, member)] = v
}

// EventIDFor returns the allocated ID for an event by exact
// (module, name) identity. Unlike EventID it never falls back to
// the bare-name slot across modules (empty module keeps the legacy
// bare lookup for hermetic callers).
func (a *Allocator) EventIDFor(module, name string) (uint64, bool) {
	if a == nil {
		return 0, false
	}
	if module == "" {
		id, ok := a.Events[name]
		return id, ok
	}
	if a.eventSites != nil {
		if id, ok := a.eventSites[eventSite{module, name}]; ok {
			return id, true
		}
	}
	return 0, false
}

// PropID returns the allocated ID for Owner.Member.
func (a *Allocator) PropID(owner, member string) (uint64, bool) {
	if a == nil {
		return 0, false
	}
	id, ok := a.Props[owner+"."+member]
	return id, ok
}

// EventID returns the allocated ID for an event declared in file
// (per-site when the name is declared in several files).
func (a *Allocator) EventID(file, name string) (uint64, bool) {
	if a == nil {
		return 0, false
	}
	if a.eventSites != nil {
		if id, ok := a.eventSites[eventSite{file, name}]; ok {
			return id, true
		}
	}
	id, ok := a.Events[name]
	return id, ok
}

// SetEventSite records the per-site ID for an event declared in
// file (used when the same event name is declared by several files;
// the bare-name slot keeps the first site's ID).
func (a *Allocator) SetEventSite(file, name string, id uint64) {
	if a == nil || id == 0 {
		return
	}
	if a.eventSites == nil {
		a.eventSites = map[eventSite]uint64{}
	}
	a.eventSites[eventSite{file, name}] = id
}

// New builds an empty allocator for one compilation. seedEff is the
// effective seed (max of editor UIDSeed and the profile floor) and
// reserved holds editor-owned IDs that probing must skip.
//
// Index-driven named allocation lives with sema (increment 4) as a
// thin adapter over StableID: this package deliberately has no sema
// dependency (archguard DAG).
func New(seedEff uint64, reserved map[uint64]bool) *Allocator {
	if reserved == nil {
		reserved = map[uint64]bool{}
	}
	return &Allocator{
		SeedEff:   seedEff,
		Types:     map[string]uint64{},
		typesByID: map[string]uint64{},
		Props:     map[string]uint64{},
		propsByID: map[string]uint64{},
		Events:    map[string]uint64{},
		reserved:  reserved,
		derived:   map[string]DerivedType{},
	}
}
