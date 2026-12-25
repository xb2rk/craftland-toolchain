// Package symalloc ports v1's deterministic symbol/type ID allocator core.
// Provenance: compiler/internal/alloc/alloc.go (v1). Adapted for v2 (no syntax dep).
// DEBT: full v1 Index/Editor/Facts integration not ported yet; this is the core.
package symalloc

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
)

const (
	AllocFloor  = 100000
	StableMaxID = (uint64(1) << 53) - 1
)

type IDMode uint8

const (
	ModeHash IDMode = iota
	ModeStockSeq
)

// Allocator is the deterministic type/symbol ID assignment.
// Ported from v1 alloc.Allocator (core subset).
type Allocator struct {
	Mode     IDMode
	SeedEff  uint64
	Counter  uint64 // pre-allocation counter; seq returns ++Counter
	Types    map[string]uint64
	Props    map[string]uint64
	Events   map[string]uint64
	Derived  map[string]DerivedType
	Reserved map[uint64]bool
	Fixed    map[string]uint64
	Order    []string
	Exceeded bool
	taken    map[uint64]string
}

type DerivedType struct {
	Kind string
	ID   uint64
	Key  string
}

func New(seedEff uint64) *Allocator {
	return &Allocator{
		SeedEff:  seedEff,
		Types:    map[string]uint64{},
		Props:    map[string]uint64{},
		Events:   map[string]uint64{},
		Derived:  map[string]DerivedType{},
		Reserved: map[uint64]bool{},
		Fixed:    map[string]uint64{},
		taken:    map[uint64]string{},
	}
}


func (a *Allocator) takenMap() map[uint64]string {
	if a.taken == nil {
		a.taken = map[uint64]string{}
	}
	return a.taken
}

func (a *Allocator) markTaken(id uint64, key string) {
	a.takenMap()[id] = key
}

func (a *Allocator) isTaken(id uint64) bool {
	if a.Reserved != nil && a.Reserved[id] { return true }
	_, ok := a.takenMap()[id]
	return ok
}

func stableHash64(space, name string) uint64 {
	h := sha256.Sum256([]byte(space + "\x00" + name))
	return binary.LittleEndian.Uint64(h[:8])
}

func (a *Allocator) allocID(space, name string) uint64 {
	key := space + "\x00" + name
	if a.Fixed != nil {
		if id, ok := a.Fixed[key]; ok {
			a.markTaken(id, key)
			return id
		}
	}
	if a.Mode == ModeStockSeq {
		for {
			a.Counter++
			id := a.Counter
			if id < AllocFloor { continue }
			if id > StableMaxID { a.Exceeded = true; return 0 }
			if a.isTaken(id) { continue }
			a.markTaken(id, key)
			return id
		}
	}
	// Hash mode (v1-proven): deterministic keyed probe.
	h := stableHash64(space, name)
	span := StableMaxID - AllocFloor + 1
	for probe := uint64(0); probe < span; probe++ {
		id := AllocFloor + ((h + probe) % span)
		if a.isTaken(id) { continue }
		a.markTaken(id, key)
		return id
	}
	a.Exceeded = true
	return 0
}

func (a *Allocator) AllocType(name string) uint64 {
	if id, ok := a.Types[name]; ok { return id }
	id := a.allocID("type", name)
	a.Types[name] = id
	a.Order = append(a.Order, "type\x00"+name)
	return id
}

func (a *Allocator) AllocProp(name string) uint64 {
	if id, ok := a.Props[name]; ok { return id }
	id := a.allocID("prop", name)
	a.Props[name] = id
	a.Order = append(a.Order, "prop\x00"+name)
	return id
}

func (a *Allocator) InternDerived(kind, key string) uint64 {
	dk := kind + "\x00" + key
	if d, ok := a.Derived[dk]; ok { return d.ID }
	id := a.allocID("derived", dk)
	a.Derived[dk] = DerivedType{Kind: kind, ID: id, Key: key}
	a.Order = append(a.Order, "derived\x00"+dk)
	return id
}

// InternRuntimeEntity interns a runtime entity type like v1 (runtime:thisEntity/globalEntity).
func (a *Allocator) InternRuntimeEntity(name string) uint64 {
	return a.InternDerived("runtime", name)
}

// InternFuncSig interns a function signature type key.
func (a *Allocator) InternFuncSig(sig string) uint64 {
	return a.InternDerived("funcsig", sig)
}

// Reserve marks an ID as taken (e.g. EditorGen reserved IDs).
func (a *Allocator) Reserve(id uint64) {
	if a.Reserved == nil { a.Reserved = map[uint64]bool{} }
	a.Reserved[id] = true
}

func (a *Allocator) ReserveAll(ids []uint64) {
	for _, id := range ids { a.Reserve(id) }
}

func (a *Allocator) String() string {
	return fmt.Sprintf("symalloc(types=%d derived=%d exceeded=%v)", len(a.Types), len(a.Derived), a.Exceeded)
}

// SortedTypes returns type names in deterministic order.
func (a *Allocator) SortedTypes() []string {
	out := make([]string, 0, len(a.Types))
	for k := range a.Types { out = append(out, k) }
	sort.Strings(out)
	return out
}

// DebugDump returns a stable debug string.
func (a *Allocator) DebugDump() string {
	var b strings.Builder
	for _, k := range a.SortedTypes() {
		fmt.Fprintf(&b, "type %s=%d\n", k, a.Types[k])
	}
	return b.String()
}
