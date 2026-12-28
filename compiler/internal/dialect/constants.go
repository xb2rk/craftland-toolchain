package dialect

// IDFloor is the lower bound of the compiler-allocatable ID space:
// IDs below it belong to the reserved stock/editor range (mirror
// pins, editor UIDSeeds), and derived/project IDs start above it.
// Single source for the value — alloc and toolchain read it from
// here, never a local copy (V3's assembly package redeclared it
// once; the archguard now bans that).
//
// Provenance: present since the OB55-era compiler (V1
// internal/alloc allocFloor) and carried unchanged into OB56. It
// is an ID-space constant of the toolchain, not an OB56 feature —
// hence the name IDFloor, not OB56Floor (the V3 name wrongly
// implied OB56 origin).
const IDFloor = 100000

// MaxStableID is the largest allocatable ID: 2^53-1, the largest
// integer exact in float64 and in JS, since IDs cross the
// wire/JS-facing surfaces. Single source: alloc aliases or reads
// it, and toolchain UIDSeed validation rejects seeds above it.
//
// Provenance: same as IDFloor — OB55-era, carried into OB56
// unchanged (V1 alloc StableMaxID).
const MaxStableID uint64 = (uint64(1) << 53) - 1

// Assembly generic family tags (UgcType GenericsID): the erased
// List<object> / Map<object,object> assembly declarations carry
// these fixed IDs instead of derived interning (V1 bind/typid.go
// AssemblyGenericFamily, shared with V1 emit/tuple.go; single
// source here so sema collapse and emit registration agree).
const (
	AssemblyFamilyList uint64 = 1
	AssemblyFamilyMap  uint64 = 216
)

// AssemblyGenericDeclare is the UgcType declare value (field 1)
// marking a generic-family declaration row in assembly TypeMap
// (V1 emit/tuple.go assemblyGenericDeclare; emit registration
// and assembly binding validation read the same value here).
const AssemblyGenericDeclare uint64 = 16
