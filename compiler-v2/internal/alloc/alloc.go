package alloc

import "craftland/compiler-v2/internal/ir"

// Allocator hands out deterministic IDs/slots.
//
// Why a single owner: ID assignment is part of the observable output. If more
// than one place "just increments a counter", determinism and debuggability
// rot. Centralizing allocation makes the rule explicit and testable.
type Allocator struct {
	nextNode   ir.NodeID
	nextSymbol ir.SymbolID
	nextType   ir.TypeID
	nextGraph  ir.GraphID
	nextSlot   ir.SlotID
}

// New creates an allocator whose sequences start at 1.
// Zero stays reserved as the "invalid/absent" sentinel across all ID types.
func New() *Allocator {
	return &Allocator{
		nextNode:   1,
		nextSymbol: 1,
		nextType:   1,
		nextGraph:  1,
		nextSlot:   1,
	}
}

func (a *Allocator) Node() ir.NodeID {
	id := a.nextNode
	a.nextNode++
	return id
}

func (a *Allocator) Symbol() ir.SymbolID {
	id := a.nextSymbol
	a.nextSymbol++
	return id
}

func (a *Allocator) Type() ir.TypeID {
	id := a.nextType
	a.nextType++
	return id
}

func (a *Allocator) Graph() ir.GraphID {
	id := a.nextGraph
	a.nextGraph++
	return id
}

func (a *Allocator) Slot() ir.SlotID {
	id := a.nextSlot
	a.nextSlot++
	return id
}
