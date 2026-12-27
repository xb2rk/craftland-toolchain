// Package alloc owns deterministic, key-addressed ID allocation for the
// compiler (wave V2-3b, D-047/D-048).
//
// The allocator assigns every symbol a stable ID derived from its
// namespace and canonical name/signature (or derived-type key) in
// [effective seed + 1, 2^53 - 1]. Adding, removing or reordering
// unrelated graph bodies therefore never changes an existing symbol ID,
// which is the prerequisite for the machine-local per-graph cache.
// Collisions and reserved EditorGen IDs are resolved by deterministic
// keyed probing; exhausting the range is fail-closed through Exceeded.
//
// This package intentionally depends only on the syntax index model.
// The former back-pointer to the editor snapshot is gone: callers pass
// the editor-derived allocation inputs (floor, reserved IDs, tuple
// assembly) explicitly through Editor, and read editor semantics from
// their own editor handle. Per-graph bind facts and element-enum
// witnesses are recorded in the same Allocator because their lifecycle
// is the allocator lifecycle (created with the editor allocation, read
// by dependency indexing and the L2 codec under the same freeze rules).
package alloc

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"sync"

	"craftland/compiler/internal/syntax"
)

type eventSite struct{ file, name string }

// Allocator is the deterministic ID assignment for one compilation.
// Types, Props and Events are the named spaces; derived holds internened
// structural types; facts/elements are the per-file bind records the
// symbol phase and lowering workers populate under the freeze rules.
type Allocator struct {
	SeedEff        uint64
	Types          map[string]uint64
	Props          map[string]uint64
	Events         map[string]uint64
	eventSites     map[eventSite]uint64
	Order          []string // allocation trace, for audit/debugging
	Exceeded       bool
	reserved       map[uint64]bool
	derived        map[string]DerivedType
	facts          map[string]*Facts
	elements       map[string]EnumValue
	elementStorage map[string]uint64
	Debug          bool
	frozen         bool // derived/runtime IDs are immutable
	missingMu      sync.Mutex
	missingTypes   map[string]bool // requests made after freeze, fail-closed
	taken          map[uint64]string
}

const (
	allocFloor  = 100000
	StableMaxID = (uint64(1) << 53) - 1
)

// NewAllocator returns an empty allocator at an effective seed, for
// tests and probes that need the ID mechanics without a full index.
func NewAllocator(seedEff uint64) *Allocator {
	return &Allocator{
		SeedEff:        seedEff,
		Types:          map[string]uint64{},
		Props:          map[string]uint64{},
		Events:         map[string]uint64{},
		reserved:       map[uint64]bool{},
		elements:       map[string]EnumValue{},
		elementStorage: map[string]uint64{},
	}
}

// Index is the allocation input: the indexed files in project order.
// Order is the file order from the index builder; allocation itself
// runs in import-topological order derived from Files.
type Index struct {
	Files map[string]*syntax.FileIndex
	Order []string
}

// Editor carries the editor-derived allocation inputs. A nil Editor is
// the editor-less allocation (no reserved IDs, default floor, no
// derived/facts tables), matching the pre-extraction behavior.
type Editor struct {
	Floor         uint64
	Reserved      map[uint64]bool
	TupleAssembly bool
}

// ensureTaken builds the collision table from already-assigned named and
// derived symbols. Every later allocation checks this table and reserved.
func (a *Allocator) ensureTaken() {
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

func (a *Allocator) eventID(file, name string) uint64 {
	if a.eventSites != nil {
		if id := a.eventSites[eventSite{file, name}]; id != 0 {
			return id
		}
	}
	return a.Events[name]
}

// EventID returns the allocated ID for an event name, preferring the
// per-site allocation when the same event name is declared in several
// files.
func (a *Allocator) EventID(file, name string) uint64 { return a.eventID(file, name) }

// IsReserved reports whether id is in the editor-reserved set that
// StableID probing must avoid.
func (a *Allocator) IsReserved(id uint64) bool { return a.reserved[id] }

// Reserve marks an ID as editor-reserved so StableID probing avoids it.
func (a *Allocator) Reserve(id uint64) {
	if a.reserved == nil {
		a.reserved = map[uint64]bool{}
	}
	a.reserved[id] = true
}

// StableID derives a key-addressed ID in [SeedEff+1, 2^53-1]. Reordering
// files or a graph body never changes a symbol's ID; reserved EditorGen IDs
// and collisions probe deterministically with a keyed salt. Exhausting the
// entire range is reported through Exceeded and fails closed.
func (a *Allocator) StableID(namespace, key string) uint64 {
	a.ensureTaken()
	minID := a.SeedEff + 1
	if minID > StableMaxID || StableMaxID < minID {
		a.Exceeded = true
		return 0
	}
	span := StableMaxID - minID + 1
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

// StableHash is the deterministic keyed hash behind StableID,
// exported for diagnostics and allocation tests that must reproduce
// candidate IDs.
func StableHash(namespace, key string, salt uint64) uint64 {
	return stableHash(namespace, key, salt)
}

func stableHash(namespace, key string, salt uint64) uint64 {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%d", namespace, key, salt)
	sum := h.Sum(nil)
	return binary.BigEndian.Uint64(sum[:8]) & StableMaxID
}

// Allocate assigns IDs for idx in deterministic topo order with no
// editor inputs. seed is the raw UIDSeed from the symbol mirror.
func Allocate(idx Index, seed uint64) *Allocator {
	return AllocateWithEditor(idx, seed, nil)
}

// AllocateWithEditor is Allocate with editor-derived inputs. The
// effective seed is max(seed, floor), where floor is the editor
// profile floor when present and allocFloor otherwise. A non-nil
// editor also enables the derived-type and facts tables.
func AllocateWithEditor(idx Index, seed uint64, e *Editor) *Allocator {
	eff := seed
	floor := uint64(allocFloor)
	if e != nil && e.Floor != 0 {
		floor = e.Floor
	}
	if eff < floor {
		eff = floor
	}
	res := &Allocator{
		SeedEff:  eff,
		Types:    map[string]uint64{},
		Props:    map[string]uint64{},
		Events:   map[string]uint64{},
		reserved: map[uint64]bool{},
	}
	if e != nil {
		res.derived = map[string]DerivedType{}
		res.facts = map[string]*Facts{}
		for id := range e.Reserved {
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
		id := res.StableID(namespace, key)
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
				if e != nil && e.TupleAssembly && d.Name != "" {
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
					id := res.StableID("event", key)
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
					// (Owner.Member); graph fields are locals, not props.
					if m.Name != "" && (d.Kind == "component" || (d.Kind == "tuple" && res.Types[d.Name] != 0)) {
						alloc(res.Props, "prop", d.Name+"."+m.Name, file)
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

// topoOrder returns project files in import-topological order:
// dependencies before dependents; ties (and cycles) broken by
// slash-path sort so the order is a pure function of the index.
func topoOrder(idx Index) []string {
	// edges: file -> imported files (existing keys only)
	deps := map[string][]string{}
	for path, fi := range idx.Files {
		seen := map[string]bool{}
		for _, im := range fi.Imports {
			if tgt := resolveImportTarget(path, im.Target, idx.Files); tgt != "" && tgt != path && !seen[tgt] {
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

// resolveImportTarget mirrors the compiler-side import resolution
// (paths.go in internal/compiler): exact joined-path match first, then
// a unique-basename fallback. The small path helpers are duplicated
// here so this package stays free of pipeline types; the compiler copies
// remain for declaration visibility until the loader/bind zones settle.
func resolveImportTarget(fromFile, target string, files map[string]*syntax.FileIndex) string {
	dir := pathDir(fromFile)
	joined := cleanSlash(dir + "/" + target)
	if _, ok := files[joined]; ok {
		return joined
	}
	base := pathBase(joined)
	found := ""
	for p := range files {
		if pathBase(p) == base {
			if found != "" {
				return ""
			}
			found = p
		}
	}
	return found
}

func pathDir(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	return p[:i]
}

func pathBase(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return p
	}
	return p[i+1:]
}

func cleanSlash(p string) string {
	parts := strings.Split(p, "/")
	var out []string
	for _, part := range parts {
		if part == "." || part == "" {
			continue
		}
		if part == ".." {
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, part)
	}
	return strings.Join(out, "/")
}
