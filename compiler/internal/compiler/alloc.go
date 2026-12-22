package compiler

// Phase 3 slice 1 (canonical-equivalent compiler path):
// deterministic ID allocator.
//
// The stock compiler allocates some ID spaces (notably graph
// functions' unnamed local types) in topo order whose peer ordering
// is Go-map-dependent, so two stock compiles of identical input
// differ in every numeric ID (PHASE2.md). A self-written compiler
// does not need to reproduce those numbers: it needs ONE internally
// consistent assignment per generation, comparable to stock only at
// the canonical name/owner level (the replay comparator's level).
//
// This allocator assigns every symbol a stable, key-addressed ID derived
// from its namespace and canonical name/signature (or derived-type key) in
// [effective seed + 1, 2^53 - 1]. Adding, removing or reordering unrelated
// graph bodies therefore never changes an existing symbol ID, which is the
// prerequisite for a machine-local per-graph cache. Collisions and reserved
// EditorGen IDs are resolved by deterministic keyed probing; exhausting the
// range is fail-closed through Exceeded.
//
// Spaces: types (defineType/enum/tuple/alias/funcpoint/component/
// graph names), props (component fields as Owner.syntax.Member, matching
// stock PropNameIndex keying), events (defineEvent + header-declared
// events), and derived/runtime types created during the symbol phase.
// Function/local IDs are out of scope for this slice.

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
	"sync"
)

type eventSite struct{ file, name string }

type allocResult struct {
	SeedEff        uint64
	Types          map[string]uint64
	Props          map[string]uint64
	Events         map[string]uint64
	eventSites     map[eventSite]uint64
	Order          []string // allocation trace, for audit/debugging
	Exceeded       bool
	reserved       map[uint64]bool
	derived        map[string]derivedType
	editor         *editorSnapshot
	facts          map[string]*graphFacts
	elements       map[string]enumValue
	elementStorage map[string]uint64
	debug          bool
	frozen         bool            // derived/runtime IDs are immutable
	missingMu      sync.Mutex      // guards missingTypes during parallel lowering
	missingTypes   map[string]bool // requests made after freeze, fail-closed
	taken          map[uint64]string
}

const (
	allocFloor  = 100000
	stableMaxID = (uint64(1) << 53) - 1
)

// ensureTaken builds the collision table from already-assigned named and
// derived symbols. Every later allocation checks this table and reserved.
func (a *allocResult) ensureTaken() {
	if a.taken != nil {
		return
	}
	a.taken = map[uint64]string{}
	for _, space := range []struct {
		name  string
		items map[string]uint64
	}{{"type", a.Types}, {"prop", a.Props}, {"event", a.Events}} {
		for name, id := range space.items {
			a.taken[id] = space.name + "\x00" + name
		}
	}
	for name, t := range a.derived {
		a.taken[t.ID] = "derived\x00" + name
	}
}

// eventID returns the declaration-site event ID. Identical repeated event
// declarations in separate files get distinct stable IDs, matching stock.
func (a *allocResult) eventID(file, name string) uint64 {
	if a.eventSites != nil {
		if id := a.eventSites[eventSite{file, name}]; id != 0 {
			return id
		}
	}
	return a.Events[name]
}

// stableID derives a key-addressed ID in [SeedEff+1, 2^53-1]. Reordering
// files or a graph body never changes a symbol's ID; reserved EditorGen IDs
// and collisions probe deterministically with a keyed salt. Exhausting the
// entire range is reported through Exceeded and fails closed.
func (a *allocResult) stableID(namespace, key string) uint64 {
	a.ensureTaken()
	minID := a.SeedEff + 1
	if minID > stableMaxID || stableMaxID < minID {
		a.Exceeded = true
		return 0
	}
	span := stableMaxID - minID + 1
	for salt := uint64(0); salt < span; salt++ {
		h := stableHash(namespace, key, salt)
		id := minID + h%span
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

func stableHash(namespace, key string, salt uint64) uint64 {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%d", namespace, key, salt)
	sum := h.Sum(nil)
	return binary.BigEndian.Uint64(sum[:8]) & stableMaxID
}

// allocate assigns IDs for idx in deterministic topo order.
// seed is the raw UIDSeed from the symbol mirror; effective seed is
// max(seed, allocFloor) per generation context semantics.
func allocate(idx *ProjectIndex, seed uint64) *allocResult {
	return allocateWithEditor(idx, seed, nil)
}

func allocateWithEditor(idx *ProjectIndex, seed uint64, e *editorSnapshot) *allocResult {
	eff := seed
	floor := uint64(allocFloor)
	if e != nil && e.profile != nil && e.profile.Profile.Floor != 0 {
		floor = e.profile.Profile.Floor
	}
	if eff < floor {
		eff = floor
	}
	res := &allocResult{
		SeedEff:  eff,
		Types:    map[string]uint64{},
		Props:    map[string]uint64{},
		Events:   map[string]uint64{},
		editor:   e,
		reserved: map[uint64]bool{},
	}
	if e != nil {
		res.derived = map[string]derivedType{}
		res.facts = map[string]*graphFacts{}
		for id := range e.reserved {
			res.reserved[id] = true
		}
	}
	eventCounts := map[string]int{}
	for _, file := range topoOrder(idx) {
		fi := idx.Files[file]
		if fi == nil {
			continue
		}
		for _, d := range fi.Decls {
			if d.Kind == "event" && d.Name != "" {
				eventCounts[d.Name]++
			}
		}
	}
	alloc := func(space map[string]uint64, namespace, key, why string) {
		if _, dup := space[key]; dup {
			return
		}
		id := res.stableID(namespace, key)
		if id == 0 {
			res.Exceeded = true
			return
		}
		space[key] = id
		res.Order = append(res.Order, fmt.Sprintf("%s=%d (%s)", key, id, why))
	}

	for _, file := range topoOrder(idx) {
		fi := idx.Files[file]
		if fi == nil {
			continue
		}
		for _, d := range fi.Decls {
			switch d.Kind {
			case "type":
				if e == nil && d.Name != "" {
					alloc(res.Types, "type", d.Name, file)
				}
			case "enum", "alias", "funcpoint", "component":
				// Stock TypeByID has no graph names (registration string
				// space) and no tuple names (tuples are structural).
				if d.Name != "" {
					alloc(res.Types, "type", d.Name, file)
				}
			case "tuple":
				if e != nil && e.contract.TupleAssembly && d.Name != "" {
					alloc(res.Types, "type", d.Name, file)
				}
			case "event":
				if d.Name == "" {
					continue
				}
				if eventCounts[d.Name] > 1 {
					if res.eventSites == nil {
						res.eventSites = map[eventSite]uint64{}
					}
					key := d.Name + "\x00" + file
					id := res.stableID("event", key)
					if id == 0 {
						res.Exceeded = true
						continue
					}
					res.eventSites[eventSite{file, d.Name}] = id
					if res.Events[d.Name] == 0 {
						res.Events[d.Name] = id
					}
					res.Order = append(res.Order, fmt.Sprintf("%s=%d (%s)", key, id, file))
					continue
				}
				alloc(res.Events, "event", d.Name, file)
			}
			for _, m := range d.Members {
				switch m.Kind {
				case "field", "tuple-field":
					// Stock PropNameIndex covers component fields only
					// (Owner.syntax.Member); graph fields are locals, not props.
					if m.Name != "" && (d.Kind == "component" || (d.Kind == "tuple" && res.Types[d.Name] != 0)) {
						alloc(res.Props, "prop", d.Name+"."+m.Name, file)
					}
				case "event":
					// syntax.Member events (listeners inside graphs) are not
					// allocated event IDs by stock; only header-declared
					// top-level events are. Keep them out of Events.
					_ = m
				}
			}
		}
	}
	return res
}

// topoOrder returns project files in import-topological order:
// dependencies before dependents; ties (and cycles) broken by
// slash-path sort so the order is a pure function of the index.
func topoOrder(idx *ProjectIndex) []string {
	// edges: file -> imported files (existing keys only)
	deps := map[string][]string{}
	for path, fi := range idx.Files {
		seen := map[string]bool{}
		for _, im := range fi.Imports {
			if tgt := resolveImportTarget(path, im.Target, idx); tgt != "" && tgt != path && !seen[tgt] {
				seen[tgt] = true
				deps[path] = append(deps[path], tgt)
			}
		}
		sort.Strings(deps[path])
	}
	done := map[string]bool{}
	order := []string{}
	paths := append([]string(nil), idx.Order...)
	sort.Strings(paths)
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
			order = append(order, p)
		}
	}
	for _, p := range paths {
		visit(p, map[string]bool{})
	}
	return order
}
