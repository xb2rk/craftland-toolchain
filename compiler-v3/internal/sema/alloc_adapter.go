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
	// allocType allocates by symbol identity: same-named types in
	// different modules get distinct IDs and never silently share
	// the bare-name slot (legacy Types[name] keeps the first).
	allocType := func(s *Symbol) {
		idKey := s.ID.String()
		if _, dup := a.TypeIDFor(idKey); dup {
			return
		}
		key := s.ID.Name
		if _, exists := a.Types[key]; exists {
			key = key + "\x00" + s.ID.Module
		}
		id := a.StableID("type", key)
		if id == 0 {
			return
		}
		a.SetTypeIDFor(idKey, id)
		if _, exists := a.Types[s.ID.Name]; !exists {
			a.Types[s.ID.Name] = id
		}
	}
	allocProp := func(s *Symbol, field string) {
		if _, dup := a.PropIDFor(s.ID.Module, s.ID.Name, field); dup {
			return
		}
		key := s.ID.Name + "." + field
		if _, exists := a.Props[key]; exists {
			key = key + "\x00" + s.ID.Module
		}
		id := a.StableID("prop", key)
		if id == 0 {
			return
		}
		a.SetPropIDFor(s.ID.Module, s.ID.Name, field, id)
		if _, exists := a.Props[s.ID.Name+"."+field]; !exists {
			a.Props[s.ID.Name+"."+field] = id
		}
	}
	eventCounts := map[string]int{}
	syms := ix.Symbols()
	for _, s := range syms {
		if s.ID.Kind == KindEvent && s.ID.Owner == "" && !s.HasWireID && s.EditorID == 0 {
			eventCounts[s.ID.Name]++
		}
	}
	// Pass A: allocate declared (header) events first so graph
	// listeners and dispatch sites can map onto the declared ID.
	// Listener-only event names (no header decl) are allocated by
	// bare name in pass B and shared by every site — dispatch and
	// listener must agree on one ID per name (V1 Alloc.Events).
	for _, s := range syms {
		if s.ID.Kind != KindEvent || s.ID.Owner != "" || s.HasWireID || s.EditorID != 0 {
			continue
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
		if id, ok := a.Events[s.ID.Name]; ok {
			a.SetEventSite(s.ID.Module, s.ID.Name, id)
		}
	}
	for _, s := range syms {
		if s.HasWireID || s.EditorID != 0 {
			continue
		}
		switch s.ID.Kind {
		case KindEnum, KindAlias, KindComponent:
			allocType(s)
		case KindTuple:
			if features.TupleAssembly {
				allocType(s)
			}
		case KindType:
			allocType(s)
		case KindEvent:
			if s.ID.Owner != "" {
				// Graph listener: bind this site to the declared
				// event ID when a header decl exists (pass A);
				// listener-only names allocate once by bare name
				// and every site maps to that ID.
				if id, ok := a.Events[s.ID.Name]; ok {
					a.SetEventSite(s.ID.Module, s.ID.Name, id)
				} else if id := a.StableID("event", s.ID.Name); id != 0 {
					a.Events[s.ID.Name] = id
					a.SetEventSite(s.ID.Module, s.ID.Name, id)
				}
				continue
			}
			// Declared events were allocated in pass A.
		}
		if s.ID.Kind == KindComponent || (s.ID.Kind == KindTuple && features.TupleAssembly) {
			for _, f := range ix.MergedFields(s) {
				allocProp(s, f.Name)
			}
		}
	}
	return a
}
