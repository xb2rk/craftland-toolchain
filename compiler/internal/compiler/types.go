package compiler

import (
	"craftland/compiler/internal/syntax"
	"encoding/json"
	"sort"
	"strings"
)

// Named types keep allocation identity. Anonymous collection and tuple
// types have a structural declaration witness and a candidate-local ID.
type derivedType struct {
	ID    uint64
	Key   string
	Kind  string
	Parts []uint64
}

func (a *allocResult) internType(key, kind string, parts []uint64) uint64 {
	if old, ok := a.derived[key]; ok {
		return old.ID
	}
	if a.frozen {
		// The deterministic symbol phase must have pre-resolved every type
		// the lowering pass can request. A miss is a compiler bug, never a
		// reason to allocate an order-dependent ID during lowering.
		a.missingMu.Lock()
		if a.missingTypes == nil {
			a.missingTypes = map[string]bool{}
		}
		a.missingTypes[key] = true
		a.missingMu.Unlock()
		return 0
	}
	id := a.stableID("derived:"+kind, key)
	if id != 0 {
		if a.derived == nil {
			a.derived = map[string]derivedType{}
		}
		a.derived[key] = derivedType{ID: id, Key: key, Kind: kind, Parts: parts}
	}
	return id
}

// freezeTypes makes the derived/runtime type table immutable. It is called
// after the deterministic symbol phase and before any graph lowering, so
// parallel workers can never allocate order-dependent IDs.
func (a *allocResult) freezeTypes() { a.frozen = true }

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

// validateL2Derived independently checks a cached per-graph derived table
// against the deterministic allocator without mutating the real allocator.
func (a *allocResult) validateL2Derived(list []derivedType) bool {
	probe := &allocResult{
		SeedEff:  a.SeedEff,
		Types:    a.Types,
		Props:    a.Props,
		Events:   a.Events,
		reserved: a.reserved,
		derived:  map[string]derivedType{},
	}
	for _, t := range list {
		if t.ID == 0 || t.ID <= a.SeedEff || t.ID > stableMaxID || t.Key == "" || t.Kind == "" {
			return false
		}
		id := probe.internType(t.Key, t.Kind, t.Parts)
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

// restoreDerived inserts one validated cached derived type into the live
// allocator, preserving the same collision table used by stableID. It
// returns whether a new entry was inserted so a caller can roll back.
func (a *allocResult) restoreDerived(t derivedType) (bool, bool) {
	if t.ID == 0 || t.ID <= a.SeedEff || t.ID > stableMaxID || t.Key == "" || t.Kind == "" {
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
		a.derived = map[string]derivedType{}
	}
	a.derived[t.Key] = t
	a.taken[t.ID] = want
	return true, true
}

func (a *allocResult) rollbackDerived(key string) {
	t, ok := a.derived[key]
	if !ok {
		return
	}
	delete(a.derived, key)
	if a.taken != nil && a.taken[t.ID] == "derived\x00"+key {
		delete(a.taken, t.ID)
	}
}

func (a *allocResult) derivedTypes() []derivedType {
	out := make([]derivedType, 0, len(a.derived))
	for _, v := range a.derived {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

type typeShape struct {
	kind, key, name string
	parts           []string
}

func findTypeShape(idx *ProjectIndex, typ string) (typeShape, bool) {
	if family, key, elem, ok := collectionTypes(typ); ok {
		parts := []string{cleanType(elem)}
		if family == "Map" {
			parts = append([]string{cleanType(key)}, parts...)
		}
		sig, _ := json.Marshal(parts)
		return typeShape{kind: family, key: family + string(sig), parts: parts}, true
	}
	if idx == nil {
		return typeShape{}, false
	}
	var tuple *syntax.Decl
	for _, fi := range idx.Files {
		for i, d := range fi.Decls {
			if d.Kind != "tuple" || d.Name != typ {
				continue
			}
			if tuple != nil {
				return typeShape{}, false
			}
			tuple = &fi.Decls[i]
		}
	}
	if tuple == nil {
		return typeShape{}, false
	}
	var fields [][2]string
	var parts []string
	for _, m := range tuple.Members {
		if m.Kind != "tuple-field" || m.Name == "" || m.TypeText == "" {
			return typeShape{}, false
		}
		parts = append(parts, cleanType(m.TypeText))
		fields = append(fields, [2]string{m.Name, parts[len(parts)-1]})
	}
	sig, _ := json.Marshal(fields)
	return typeShape{kind: "tuple", key: "tuple:" + tuple.Name + ":" + string(sig), name: tuple.Name, parts: parts}, true
}

func cleanType(s string) string { return strings.Join(strings.Fields(s), "") }

func (c *emitCtx) derivedTypeOf(text string, path map[string]bool) (uint64, bool) {
	if c.alloc.derived == nil {
		return 0, false
	}
	shape, ok := findTypeShape(c.idx, cleanType(text))
	if !ok {
		return 0, false
	}
	if shape.kind == "tuple" && c.alloc.editor != nil && c.alloc.editor.contract.TupleAssembly {
		return c.alloc.Types[shape.name], true
	}
	if id := c.alloc.derived[shape.key].ID; id != 0 {
		c.recordDerived(shape.key)
		return id, true
	}
	if path[shape.key] {
		c.unres("recursive type " + text)
		return 0, true
	}
	path[shape.key] = true
	defer delete(path, shape.key)
	var parts []uint64
	for _, part := range shape.parts {
		id, ok := c.derivedTypeOf(part, path)
		if !ok {
			id = c.typeIDOfSource(sourceType{text: part, file: c.file})
		}
		if id == 0 && part != "object" {
			c.unres("unresolved type member " + part)
			return 0, true
		}
		parts = append(parts, id)
	}
	if c.alloc.editor != nil && c.alloc.editor.contract.TupleAssembly {
		if family := assemblyGenericFamily[shape.kind]; family != 0 && allObjectTypes(parts) {
			return family, true
		}
	}
	id := c.alloc.internType(shape.key, shape.kind, parts)
	if id != 0 {
		c.recordDerived(shape.key)
	}
	return id, true
}

// internType routes graph-scope type requests through a per-graph derived
// witness map so a successful lowering can be persisted in the L2 cache.
func (c *graphCtx) internType(key, kind string, parts []uint64) uint64 {
	id := c.alloc.internType(key, kind, parts)
	if id != 0 && c.usedDerived != nil {
		if t, ok := c.alloc.derived[key]; ok {
			c.usedDerived[key] = t
		}
	}
	return id
}
