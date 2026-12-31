package alloc

import (
	"fmt"
	"strings"
)

// BoundProperty identifies a bound component property by owner type ID
// and property ID. It is the facts-table key type.
type BoundProperty struct {
	Owner uint64
	ID    uint64
}

// Facts is the per-file record of what binding/lowering actually used:
// enum types and values, events, components and properties. Dependency
// indexing and the L2 graph cache consume it after lowering. The record
// helpers that interpret bound operands live with bind (they need the
// operand vocabulary); this type is the plain table they fill.
type Facts struct {
	Enums      map[uint64]bool
	Events     map[uint64]bool
	Elements   map[uint64]map[any]bool
	Components map[uint64]bool
	Properties map[BoundProperty]bool
}

// NewFacts returns an empty facts table.
func NewFacts() *Facts {
	return &Facts{
		Enums: map[uint64]bool{}, Events: map[uint64]bool{}, Elements: map[uint64]map[any]bool{},
		Components: map[uint64]bool{}, Properties: map[BoundProperty]bool{},
	}
}

// GraphFacts returns the facts table for file, creating it on first
// use. It returns nil when this allocator has no facts table (the
// editor-less allocation), matching the pre-extraction behavior.
func (a *Allocator) GraphFacts(file string) *Facts {
	if a.facts == nil {
		return nil
	}
	f := a.facts[file]
	if f == nil {
		f = NewFacts()
		a.facts[file] = f
	}
	return f
}

// FactsTable returns the live per-file facts map, or nil when this
// allocator has none. The pipeline installs cached tables through it
// (table[file] = facts) and reads dependency rows from it.
func (a *Allocator) FactsTable() map[string]*Facts { return a.facts }

// SetElementWitnesses records the implicit element-enum witnesses
// required by the indexed source, checking that every member of one
// element type agrees on its storage type.
func (a *Allocator) SetElementWitnesses(witnesses map[string]EnumValue) error {
	a.elements = witnesses
	a.elementStorage = map[string]uint64{}
	for key, value := range witnesses {
		typ, _, _ := strings.Cut(key, ".")
		if previous := a.elementStorage[typ]; previous != 0 && previous != value.LocalType {
			return fmt.Errorf("inconsistent element storage type for %s", typ)
		}
		a.elementStorage[typ] = value.LocalType
	}
	return nil
}

// ElementWitness returns the recorded element-enum witness for a
// "Type.Member" key.
func (a *Allocator) ElementWitness(key string) (EnumValue, bool) {
	v, ok := a.elements[key]
	return v, ok
}

// ElementsTable returns the live element-witness map (read-only use by
// the L2 codec).
func (a *Allocator) ElementsTable() map[string]EnumValue { return a.elements }

// ElementStorage returns the storage type ID recorded for an element
// enum type, or 0 when none was witnessed.
func (a *Allocator) ElementStorage(typ string) uint64 { return a.elementStorage[typ] }

// ElementStorageTable returns the live element-storage map (read-only
// use by the L2 codec).
func (a *Allocator) ElementStorageTable() map[string]uint64 { return a.elementStorage }
