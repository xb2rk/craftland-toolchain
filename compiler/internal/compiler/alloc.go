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
// This allocator therefore fixes a total order the stock one lacks:
//   - files: import topo order, ties broken by slash path (binaries
//     differ only where stock's map iteration happened to differ);
//   - within a file: declarations in source order, members in source
//     order, each allocation taking the next counter value starting
//     at the effective seed (max(seed, floor 100000), matching
//     generation context semantics).
//
// Spaces: types (defineType/enum/tuple/alias/funcpoint/component/
// graph names), props (component fields as Owner.Member, matching
// stock PropNameIndex keying), events (defineEvent + header-declared
// events). Function/local IDs are out of scope for this slice.

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

type groundTruth struct {
	Types  map[string]uint64 `json:"types"`
	Props  map[string]uint64 `json:"props"`
	Events map[string]uint64 `json:"events"`
}

func readGroundTruth(path string) groundTruth {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	var gt groundTruth
	if err := json.Unmarshal(b, &gt); err != nil {
		panic(err)
	}
	return gt
}

type allocResult struct {
	SeedEff        uint64
	Types          map[string]uint64
	Props          map[string]uint64
	Events         map[string]uint64
	Order          []string // allocation trace, for audit/debugging
	Exceeded       bool
	next           uint64
	reserved       map[uint64]bool
	derived        map[string]derivedType
	editor         *editorSnapshot
	facts          map[string]*graphFacts
	elements       map[string]enumValue
	elementStorage map[string]uint64
	debug          bool
}

const allocFloor = 100000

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
		next:     eff,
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
	alloc := func(space map[string]uint64, key, why string) {
		if _, dup := space[key]; dup {
			return
		}
		id := res.freshID()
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
			case "type", "enum", "alias", "funcpoint", "component":
				// Stock TypeByID has no graph names (registration string
				// space) and no tuple names (tuples are structural).
				if d.Name != "" {
					alloc(res.Types, d.Name, file)
				}
			case "tuple":
				if e != nil && e.contract.TupleAssembly && d.Name != "" {
					alloc(res.Types, d.Name, file)
				}
			case "event":
				if d.Name != "" {
					alloc(res.Events, d.Name, file)
				}
			}
			for _, m := range d.Members {
				switch m.Kind {
				case "field", "tuple-field":
					// Stock PropNameIndex covers component fields only
					// (Owner.Member); graph fields are locals, not props.
					if m.Name != "" && (d.Kind == "component" || (d.Kind == "tuple" && res.Types[d.Name] != 0)) {
						alloc(res.Props, d.Name+"."+m.Name, file)
					}
				case "event":
					// Member events (listeners inside graphs) are not
					// allocated event IDs by stock; only header-declared
					// top-level events are. Keep them out of Events.
					_ = m
				}
			}
		}
	}
	return res
}

func (a *allocResult) freshID() uint64 {
	for a.next < (1<<53)-1 {
		a.next++
		if !a.reserved[a.next] {
			return a.next
		}
	}
	a.Exceeded = true
	return 0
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

// compareAllocVsGroundTruth summarises determinism-level agreement
// between an allocation and stock ground-truth maps: by construction
// numeric equality is NOT expected (PHASE2.md); what must hold is
// coverage — every stock name is allocated exactly once, and the
// relative ORDER of props/events (which stock keeps stable across
// generations) is preserved where the deterministic topo order agrees
// with source order.
func compareAllocVsGroundTruth(alloc *allocResult, gtTypes, gtProps, gtEvents map[string]uint64) (report string) {
	cov := func(space string, mine, stock map[string]uint64) string {
		missing, extra := 0, 0
		for name := range stock {
			if _, ok := mine[name]; !ok {
				missing++
			}
		}
		for name := range mine {
			if _, ok := stock[name]; !ok {
				extra++
			}
		}
		return fmt.Sprintf("%s: stock=%d mine=%d missing=%d extra=%d", space, len(stock), len(mine), missing, extra)
	}
	orderAgree := func(space string, mine, stock map[string]uint64) string {
		names := make([]string, 0, len(stock))
		for n := range stock {
			if _, ok := mine[n]; ok {
				names = append(names, n)
			}
		}
		sort.Slice(names, func(i, j int) bool { return stock[names[i]] < stock[names[j]] })
		agree := 0
		for i := 1; i < len(names); i++ {
			if mine[names[i-1]] < mine[names[i]] {
				agree++
			}
		}
		total := len(names) - 1
		if total < 0 {
			total = 0
		}
		return fmt.Sprintf("%s order-agreement(adjacent pairs): %d/%d", space, agree, total)
	}
	parts := []string{
		cov("types", alloc.Types, gtTypes),
		cov("props", alloc.Props, gtProps),
		cov("events", alloc.Events, gtEvents),
		orderAgree("props", alloc.Props, gtProps),
		orderAgree("events", alloc.Events, gtEvents),
		"seedEff=" + fmt.Sprint(alloc.SeedEff),
		"allocations=" + fmt.Sprint(len(alloc.Order)),
	}
	return strings.Join(parts, "\n")
}
