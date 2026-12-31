package dialect

// IDFloor is the lower bound of the compiler-allocatable ID space:
// IDs below it belong to the reserved stock/editor range (mirror
// pins, editor UIDSeeds), and derived/project IDs start above it.
// Single source for the value — alloc and toolchain read it from
// here, never a local copy (a local redeclaration would
// silently fork the floor; archguard bans that).
//
// Provenance: present since the OB55-era compiler and carried
// unchanged into OB56. It is an ID-space constant of the
// toolchain, not an OB56 feature — hence IDFloor, not
// OB56Floor (which would wrongly imply OB56 origin).
const IDFloor ID = 100000

// MaxStableID is the largest allocatable ID: 2^53-1, the largest
// integer exact in float64 and in JS, since IDs cross the
// wire/JS-facing surfaces. Single source: alloc aliases or reads
// it, and toolchain UIDSeed validation rejects seeds above it.
//
// Provenance: same as IDFloor — OB55-era, carried into OB56 unchanged.
const MaxStableID ID = (ID(1) << 53) - 1

// Assembly generic family tags (UgcType GenericsID): the erased
// List<object> / Map<object,object> assembly declarations carry
// these fixed IDs instead of derived interning (single source
// here so sema collapse and emit registration agree).
const (
	AssemblyFamilyList uint64 = 1
	AssemblyFamilyMap  uint64 = 216
)

// AssemblyGenericDeclare is the UgcType declare value (field 1)
// marking a generic-family declaration row in assembly TypeMap
// (emit registration and assembly binding validation read the
// same value here).
const AssemblyGenericDeclare uint64 = 16
