package alloc

import "sort"

// DerivedType is one interned structural (anonymous) type entry. Named
// types keep allocation identity; anonymous collection and tuple types
// have a structural declaration witness and a candidate-local ID.
type DerivedType struct {
	ID    uint64
	Key   string
	Kind  string
	Parts []uint64
}

// InternType returns the stable ID for a derived-type key, allocating
// it on first use. After FreezeTypes a miss records the key in
// MissingTypes and returns 0 instead of allocating an order-dependent
// ID during lowering: the deterministic symbol phase must have
// pre-resolved every type the lowering pass can request.
func (a *Allocator) InternType(key, kind string, parts []uint64) uint64 {
	if old, ok := a.derived[key]; ok {
		return old.ID
	}
	if a.frozen {
		a.missingMu.Lock()
		if a.missingTypes == nil {
			a.missingTypes = map[string]bool{}
		}
		a.missingTypes[key] = true
		a.missingMu.Unlock()
		return 0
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

// FreezeTypes makes the derived/runtime type table immutable. It is
// called after the deterministic symbol phase and before any graph
// lowering, so parallel workers can never allocate order-dependent IDs.
func (a *Allocator) FreezeTypes() { a.frozen = true }

// MissingTypes returns the derived-type keys requested after the freeze
// (fail-closed diagnostics for the pipeline). The map is the live
// recorder; callers read it after lowering quiesces.
func (a *Allocator) MissingTypes() map[string]bool { return a.missingTypes }

// DerivedTable returns the live derived-type table. Callers read it for
// assembly emission and L2 cache payloads; mutation goes through
// InternType, RestoreDerived and RollbackDerived.
func (a *Allocator) DerivedTable() map[string]DerivedType { return a.derived }

func sameDerivedParts(a, b []uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ValidateL2Derived independently checks a cached per-graph derived table
// against the deterministic allocator without mutating the real allocator.
func (a *Allocator) ValidateL2Derived(list []DerivedType) bool {
	probe := &Allocator{
		SeedEff:  a.SeedEff,
		Types:    a.Types,
		Props:    a.Props,
		Events:   a.Events,
		reserved: a.reserved,
		derived:  map[string]DerivedType{},
	}
	for _, t := range list {
		if t.ID == 0 || t.ID <= a.SeedEff || t.ID > StableMaxID || t.Key == "" || t.Kind == "" {
			return false
		}
		id := probe.InternType(t.Key, t.Kind, t.Parts)
		if id != t.ID {
			return false
		}
		got, ok := probe.derived[t.Key]
		if !ok || got.ID != t.ID || got.Kind != t.Kind || !sameDerivedParts(got.Parts, t.Parts) {
			return false
		}
	}
	return true
}

// RestoreDerived inserts one validated cached derived type into the live
// allocator, preserving the same collision table used by StableID. It
// returns whether a new entry was inserted so a caller can roll back.
func (a *Allocator) RestoreDerived(t DerivedType) (bool, bool) {
	if t.ID == 0 || t.ID <= a.SeedEff || t.ID > StableMaxID || t.Key == "" || t.Kind == "" {
		return false, false
	}
	if a.reserved[t.ID] {
		return false, false
	}
	a.ensureTaken()
	if old, exists := a.derived[t.Key]; exists {
		if old.ID != t.ID || old.Kind != t.Kind || !sameDerivedParts(old.Parts, t.Parts) {
			return false, false
		}
		return false, true
	}
	want := "derived\x00" + t.Key
	if owner, used := a.taken[t.ID]; used && owner != want {
		return false, false
	}
	if a.derived == nil {
		a.derived = map[string]DerivedType{}
	}
	a.derived[t.Key] = t
	a.taken[t.ID] = want
	return true, true
}

// RollbackDerived removes a derived entry previously restored by
// RestoreDerived, together with its collision-table slot.
func (a *Allocator) RollbackDerived(key string) {
	t, ok := a.derived[key]
	if !ok {
		return
	}
	delete(a.derived, key)
	if a.taken != nil && a.taken[t.ID] == "derived\x00"+key {
		delete(a.taken, t.ID)
	}
}

// DerivedTypes returns every interned derived type sorted by ID, the
// canonical order for cache payloads and emission.
func (a *Allocator) DerivedTypes() []DerivedType {
	out := make([]DerivedType, 0, len(a.derived))
	for _, v := range a.derived {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
