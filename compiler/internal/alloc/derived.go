package alloc

import (
	"slices"

	"craftland/compiler/internal/dialect"
)

// DerivedKind is the structural family of an interned derived
// type. The spellings are the StableID namespace suffixes
// ("derived:"+kind), so they must never change.
type DerivedKind string

const (
	DerivedList   DerivedKind = "List"
	DerivedMap    DerivedKind = "Map"
	DerivedFunc   DerivedKind = "func"
	DerivedEntity DerivedKind = "entity"
)

// DerivedType is one interned structural (anonymous) type entry:
// a collection/tuple/function shape identified by a caller-built
// structural key, with the component IDs it was built from.
type DerivedType struct {
	ID    dialect.ID
	Key   string
	Kind  DerivedKind
	Parts []dialect.ID
}

// FamilyID maps collection kinds to their assembly generic
// family tags; other kinds have no assembly declaration.
func (d DerivedType) FamilyID() (dialect.ID, bool) {
	switch d.Kind {
	case DerivedList:
		return dialect.ID(dialect.AssemblyFamilyList), true
	case DerivedMap:
		return dialect.ID(dialect.AssemblyFamilyMap), true
	}
	return 0, false
}

// InternType returns the stable ID for a derived-type key,
// allocating it on first use (namespace "derived:"+kind; existing
// key returns the recorded ID regardless of the parts argument).
// parts is copied. After FreezeTypes, a miss records the key in
// MissingTypes and returns 0 instead of allocating: the sema
// symbol phase must have pre-resolved every derived type the
// lowering pass can request, in deterministic order.
func (a *Allocator) InternType(key string, kind DerivedKind, parts []dialect.ID) dialect.ID {
	if old, ok := a.derived[key]; ok {
		return old.ID
	}
	if a.frozen {
		if a.missing == nil {
			a.missing = map[string]bool{}
		}
		a.missing[key] = true
		return 0
	}
	id := a.StableID("derived:"+string(kind), key)
	if id != 0 {
		a.derived[key] = DerivedType{ID: id, Key: key, Kind: kind, Parts: slices.Clone(parts)}
		a.byID = nil // invalidate the DerivedByID index
	}
	return id
}

// FreezeTypes makes the derived table immutable. Called by the
// symbol phase after pre-interning, before any lowering. Named
// space allocation (Allocate) is not gated by the freeze — it is
// the symbol phase's own output, not a lowering-time request.
func (a *Allocator) FreezeTypes() { a.frozen = true }

// MissingTypes returns the sorted derived-type keys requested
// after the freeze (fail-closed evidence for session diagnostics).
// It returns nil when nothing was missed.
func (a *Allocator) MissingTypes() []string {
	if len(a.missing) == 0 {
		return nil
	}
	out := make([]string, 0, len(a.missing))
	for k := range a.missing {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// DerivedByID returns the interned derived type with the
// given ID, using a lazily built index (invalidated by every
// new InternType). The returned Parts slice is shared with
// the table and must be treated as read-only; callers that
// need an owned copy use DerivedTypes. This is the hot-path
// lookup emit's generic registration uses per derived ID —
// DerivedTypes copies and sorts the whole table per call.
func (a *Allocator) DerivedByID(id dialect.ID) (DerivedType, bool) {
	if a.byID == nil {
		a.byID = make(map[dialect.ID]DerivedType, len(a.derived))
		for _, t := range a.derived {
			a.byID[t.ID] = t
		}
	}
	t, ok := a.byID[id]
	return t, ok
}

// DerivedTypes returns the interned derived types sorted by ID,
// with Parts copied so callers cannot mutate the table.
func (a *Allocator) DerivedTypes() []DerivedType {
	out := make([]DerivedType, 0, len(a.derived))
	for _, t := range a.derived {
		t.Parts = slices.Clone(t.Parts)
		out = append(out, t)
	}
	slices.SortFunc(out, func(x, y DerivedType) int {
		switch {
		case x.ID < y.ID:
			return -1
		case x.ID > y.ID:
			return 1
		default:
			return 0
		}
	})
	return out
}
