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

	"craftland/compiler-v2.5/internal/sema"
	"craftland/compiler-v2.5/internal/toolchain"
)

// StableMaxID is the top of the allocatable ID range.
const StableMaxID = (uint64(1) << 53) - 1

const allocFloor = 100000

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
	Props      map[string]uint64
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

// Allocate builds the allocator for one compilation from the sema
// index and generation. Named symbols that already carry mirror or
// editor IDs are not allocated (V1 semantics); everything else gets
// a stable keyed ID in deterministic symbol order.
func Allocate(ix *sema.Index, gen *toolchain.Generation) *Allocator {
	var seedEff uint64
	floor := uint64(allocFloor)
	reserved := map[uint64]bool{}
	hasEditor := gen != nil && gen.Editor != nil
	if gen != nil {
		floor = gen.Floor()
	}
	if hasEditor {
		seedEff = gen.Editor.EffectiveSeed(floor)
		for id := range gen.Editor.Reserved {
			reserved[id] = true
		}
	} else {
		seedEff = floor
	}
	a := &Allocator{
		SeedEff:  seedEff,
		Types:    map[string]uint64{},
		Props:    map[string]uint64{},
		Events:   map[string]uint64{},
		reserved: reserved,
		derived:  map[string]DerivedType{},
	}
	if ix == nil {
		return a
	}
	features := gen.Features()
	a.ensureTaken()
	allocSym := func(space map[string]uint64, namespace, key string) {
		if _, dup := space[key]; dup {
			return
		}
		if id := a.StableID(namespace, key); id != 0 {
			space[key] = id
		}
	}
	eventCounts := map[string]int{}
	syms := ix.Symbols()
	for _, s := range syms {
		if s.ID.Kind == sema.KindEvent && s.ID.Owner == "" && !s.HasWireID && s.EditorID == 0 {
			eventCounts[s.ID.Name]++
		}
	}
	for _, s := range syms {
		if s.HasWireID || s.EditorID != 0 {
			continue
		}
		switch s.ID.Kind {
		case sema.KindEnum, sema.KindAlias, sema.KindComponent:
			allocSym(a.Types, "type", s.ID.Name)
		case sema.KindTuple:
			if features.TupleAssembly {
				allocSym(a.Types, "type", s.ID.Name)
			}
		case sema.KindType:
			// Named define types: allocated when no mirror/editor ID
			// exists (editor-less V1 parity plus project defines).
			allocSym(a.Types, "type", s.ID.Name)
		case sema.KindEvent:
			if s.ID.Owner != "" {
				continue // graph listeners are not allocated (V1)
			}
			if eventCounts[s.ID.Name] > 1 {
				if a.eventSites == nil {
					a.eventSites = map[eventSite]uint64{}
				}
				key := s.ID.Name + "\x00" + s.ID.Module
				id := a.StableID("event", key)
				if id != 0 {
					a.eventSites[eventSite{s.ID.Module, s.ID.Name}] = id
					if a.Events[s.ID.Name] == 0 {
						a.Events[s.ID.Name] = id
					}
				}
				continue
			}
			allocSym(a.Events, "event", s.ID.Name)
		}
		// Component/tuple fields -> prop space.
		if s.ID.Kind == sema.KindComponent || (s.ID.Kind == sema.KindTuple && features.TupleAssembly) {
			for _, f := range ix.MergedFields(s) {
				allocSym(a.Props, "prop", s.ID.Name+"."+f.Name)
			}
		}
	}
	return a
}
