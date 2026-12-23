package ir

// Assembly IR: the bound declaration-level view of one project
// file. Bind lowers header declarations (types, enums, components,
// tuples, events, aliases) into these resolved records during its
// declaration phase; emit then encodes them to the Assembly wire
// message without ever seeing syntax trees or the toolchain again.
// All numeric identities are final (mirror/editor/allocator IDs).

// UgcTypeIR is one TypeMap entry.
type UgcTypeIR struct {
	Name       string
	ID         uint64
	Declare    uint64
	Bases      []uint64 // BaseTypeIDs
	Accept     []uint64 // AcceptTypeIDs
	GenericsID uint64   // 0 when not a generic instantiation
	T0         uint64
	T1         uint64
}

// PropIR is one CmpProps entry. Default is a bound constant operand
// (literal or composite of literals), nil when absent.
type PropIR struct {
	Name       string
	ID         uint64
	TypeID     uint64
	Attributes uint64
	Default    *Operand
}

// CompIR is one Components entry (component or tuple layout).
type CompIR struct {
	ID         uint64
	Props      []uint64
	Addables   []uint64
	Exclusives []uint64
}

// EnumItemIR is one bound enum member. Value is always a literal
// operand (auto-increment values are materialized by bind).
type EnumItemIR struct {
	Name  string
	Value *Operand
}

// EnumIR is one bound enum declaration.
type EnumIR struct {
	Name       string
	TypeID     uint64
	ItemTypeID uint64
	Items      []EnumItemIR
}

// EventIR is one bound header event declaration.
type EventIR struct {
	Name     string
	ID       uint64
	ArgTypes []uint64
	ArgNames []string
}

// AssemblyFile is the bound assembly content of one project file.
// Emit decides wire presence: header files always get an assembly,
// graph files only when entries exist.
type AssemblyFile struct {
	Path   string
	Types  []UgcTypeIR
	Props  []PropIR
	Comps  []CompIR
	Enums  []EnumIR
	Events []EventIR
}
