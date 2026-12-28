package sema

import (
	"craftland/compiler-v3/internal/alloc"
	"craftland/compiler-v3/internal/toolchain"
)

// Allocate builds the deterministic ID allocator for one compilation
// from the index and generation (adapter between the pure alloc core
// and sema symbols; alloc itself never imports sema). Symbols that
// already carry mirror/editor IDs are not allocated (V1 semantics);
// everything else gets a stable keyed ID in deterministic symbol
// order. Port of the v2.5 TP-D adapter semantics.
func Allocate(ix *Index, gen *toolchain.Generation) *alloc.Allocator {
	floor := uint64(0)
	reserved := map[uint64]bool{}
	if gen != nil {
		floor = gen.Floor()
	}
	var seedEff uint64
	if gen != nil && gen.Editor != nil {
		seedEff = gen.Editor.EffectiveSeed(floor)
		for id := range gen.Editor.Reserved {
			reserved[id] = true
		}
	} else {
		seedEff = floor
	}
	a := alloc.New(seedEff, reserved)
	if ix == nil {
		return a
	}
	features := gen.Features()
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
		if s.ID.Kind == KindEvent && s.ID.Owner == "" && !s.HasWireID && s.EditorID == 0 {
			eventCounts[s.ID.Name]++
		}
	}
	for _, s := range syms {
		if s.HasWireID || s.EditorID != 0 {
			continue
		}
		switch s.ID.Kind {
		case KindEnum, KindAlias, KindComponent:
			allocSym(a.Types, "type", s.ID.Name)
		case KindTuple:
			if features.TupleAssembly {
				allocSym(a.Types, "type", s.ID.Name)
			}
		case KindType:
			allocSym(a.Types, "type", s.ID.Name)
		case KindEvent:
			if s.ID.Owner != "" {
				continue // graph listeners are not allocated (V1)
			}
			if eventCounts[s.ID.Name] > 1 {
				key := s.ID.Name + "\x00" + s.ID.Module
				if id := a.StableID("event", key); id != 0 {
					a.SetEventSite(s.ID.Module, s.ID.Name, id)
					if a.Events[s.ID.Name] == 0 {
						a.Events[s.ID.Name] = id
					}
				}
				continue
			}
			allocSym(a.Events, "event", s.ID.Name)
		}
		if s.ID.Kind == KindComponent || (s.ID.Kind == KindTuple && features.TupleAssembly) {
			for _, f := range ix.MergedFields(s) {
				allocSym(a.Props, "prop", s.ID.Name+"."+f.Name)
			}
		}
	}
	return a
}
