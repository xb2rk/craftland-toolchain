package sema

import (
	"sort"

	"craftland/compiler/internal/alloc"
)

// TopoOrder returns the project modules in import-topological
// order: dependencies before dependents. Ties and cycles break
// by sorted slash-path, as a pure function of the registry
// (V1 alloc.topoOrder semantics, drift audit 15.18), but over
// this registry's resolved imports — the single import resolver
// — instead of V1 alloc's separate basename fallback. Builtin
// and editor modules never appear: their IDs come from the
// mirror/editor tables, not from allocation.
func (r *Registry) TopoOrder() []Module {
	paths := make([]string, 0)
	for m := range r.modules {
		if m.Origin == OriginProject {
			paths = append(paths, m.Path)
		}
	}
	sort.Strings(paths)
	deps := map[string][]string{}
	for _, p := range paths {
		seen := map[string]bool{}
		for _, im := range r.imports[Module{Origin: OriginProject, Path: p}] {
			tgt := im.module
			if tgt.Origin == OriginProject && tgt.Path != p && !seen[tgt.Path] {
				seen[tgt.Path] = true
				deps[p] = append(deps[p], tgt.Path)
			}
		}
		sort.Strings(deps[p])
	}
	done := map[string]bool{}
	order := []Module{}
	var visit func(p string, stack map[string]bool)
	visit = func(p string, stack map[string]bool) {
		if done[p] || stack[p] {
			return
		}
		stack[p] = true
		for _, dep := range deps[p] {
			visit(dep, stack)
		}
		delete(stack, p)
		if !done[p] {
			done[p] = true
			order = append(order, Module{Origin: OriginProject, Path: p})
		}
	}
	for _, p := range paths {
		visit(p, map[string]bool{})
	}
	return order
}

// namedSpace maps a top-level declaration kind to its
// allocation space (V1 AllocateWithEditor kind switch). Graphs
// allocate nothing (names live in the registration string
// space); functions allocate nothing here (their runtime IDs
// are derived keys owned by the derived-types family).
func namedSpace(k Kind) (alloc.Space, bool) {
	switch k {
	case KindType, KindEnum, KindAlias, KindFuncPoint, KindComponent, KindTuple:
		return alloc.SpaceType, true
	case KindEvent:
		return alloc.SpaceEvent, true
	}
	return "", false
}

// AllocateNamedSymbols bulk-allocates the named IDs of every
// project declaration in canonical order: file topo order
// (TopoOrder), then index (source) order within the file, with
// component/tuple fields allocated in SpaceProp immediately
// after their owner. Identities are SymbolID strings — never
// bare names, so same-named declarations in different modules
// receive different IDs (the recorded supersession of V1's
// bare-name keys; see the alloc-ids matrix row).
//
// This is the decl-level half of the symbol phase. Derived
// interning during checking (signatures, operands) joins with
// the checker families; the caller freezes the allocator
// (FreezeTypes) at the session boundary after checking, per
// the no-replay ruling recorded in docs/ROADMAP.md. The pass
// is idempotent: re-running returns the same IDs.
func (r *Registry) AllocateNamedSymbols(al *alloc.Allocator) {
	var items []alloc.BulkItem
	add := func(s *Symbol) {
		if space, ok := namedSpace(s.ID.Kind); ok {
			if _, joined := r.WireID(s.ID); !joined {
				items = append(items, alloc.BulkItem{Space: space, Identity: s.ID.String()})
			}
		}
		if s.ID.Kind == KindComponent || s.ID.Kind == KindTuple {
			for _, mi := range r.members[s.ID] {
				m := &r.symbols[mi]
				if m.ID.Kind == KindField {
					if _, joined := r.WireID(m.ID); !joined {
						items = append(items, alloc.BulkItem{Space: alloc.SpaceProp, Identity: m.ID.String()})
					}
				}
			}
		}
	}
	for _, mod := range r.TopoOrder() {
		for i := range r.symbols {
			s := &r.symbols[i]
			if s.ID.Owner != "" || moduleOf(s.ID) != mod {
				continue
			}
			add(s)
		}
	}
	// Editor-tier locals (negative-ID snapshot enums and any
	// part without a joined stock ID) allocate locally above
	// the effective seed, exactly like V1's AllocateWithEditor
	// pass over the editor index: positive stock IDs come
	// from the join and are skipped. Builtin parts are never
	// allocated (mirror-owned).
	var editorPaths []string
	for m := range r.modules {
		if m.Origin == OriginEditor {
			editorPaths = append(editorPaths, m.Path)
		}
	}
	sort.Strings(editorPaths)
	for _, p := range editorPaths {
		mod := Module{Origin: OriginEditor, Path: p}
		for i := range r.symbols {
			s := &r.symbols[i]
			if s.ID.Owner != "" || moduleOf(s.ID) != mod {
				continue
			}
			add(s)
		}
	}
	if len(items) > 0 {
		al.AllocateOrdered(items)
	}
}
