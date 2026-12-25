package ir

// The ID types below are distinct on purpose.
//
// The compiler moves many kinds of "integer handles" around. Using named types
// makes the compiler reject mixes at build time (a SymbolID cannot be passed
// where a TypeID is expected), which is cheaper than debugging a wrong-index bug.

// NodeID identifies a node within one IR/AST arena.
// Zero is reserved as "invalid / absent" so optional references stay explicit.
type NodeID uint32

// SymbolID identifies a resolved symbol (decl/binding) in the symbol table.
type SymbolID uint32

// TypeID identifies a resolved type in the type table.
type TypeID uint32

// GraphID identifies a graph/unit in the compiled program.
type GraphID uint32

// SlotID identifies an allocated slot in the target layout (emit/ABI land).
// Allocation is owned by a single allocator to keep determinism.
type SlotID uint32

// IsValid reports whether the ID refers to a real entry (non-zero).
func (id NodeID) IsValid() bool   { return id != 0 }
func (id SymbolID) IsValid() bool { return id != 0 }
func (id TypeID) IsValid() bool   { return id != 0 }
func (id GraphID) IsValid() bool  { return id != 0 }
func (id SlotID) IsValid() bool   { return id != 0 }
