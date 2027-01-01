package dialect

// ID is the single domain identifier type: every ID above the wire layer —
// allocated, stock mirror/editor, derived — is an ID. Three
// value domains share the one physical type:
//
//   - Allocated IDs (minted by alloc): IDFloor < id <=
//     MaxStableID. The ceiling exists because allocated IDs
//     cross JS/float64 surfaces; alloc enforces it.
//   - Stock IDs (mirror/editor): any int64, including
//     negatives (stock-local IDs such as prop -174009 are real
//     identities and round-trip intact). The candidate
//     compiler never mints in this range.
//   - Return sentinels RetVoid (-1) / RetSub (-2): not IDs at
//     all; they live in return-type fields and are recognized
//     by IsReturnSentinel, never by ad-hoc id<0 tests.
//
// Presence is never encoded as 0: 0 is a valid pin (object).
// API surfaces that may lack an ID carry an explicit Has*
// bool beside it (ir.TypeRef IDs, TypeRef.HasSymbol).
//
// Wire conversion happens at exactly one boundary pair:
// ID.Uint64 for encode, IDFromUint64 for decode. The wire
// package keeps VarintValue uint64 as its encoding mechanism.
type ID int64

// Uint64 converts an ID to its wire varint form
// (two's complement; negative stock IDs and sentinels
// round-trip through IDFromUint64).
func (id ID) Uint64() uint64 { return uint64(id) }

// IDFromUint64 converts a wire varint back to a domain ID.
func IDFromUint64(u uint64) ID { return ID(int64(u)) }

// IsAllocated reports whether id is in the compiler-mintable
// range (IDFloor, MaxStableID].
func (id ID) IsAllocated() bool { return id > IDFloor && id <= MaxStableID }

// IsStock reports whether id is in the stock-owned range
// (id <= IDFloor), where only negative values are real stock
// identities; 0 is the object pin, not a stock ID.
func (id ID) IsStock() bool { return id < 0 || (id > 0 && id <= IDFloor) }

// IsFloor reports whether id is exactly IDFloor: the
// pre-registered ECustomShop named id in the editorGen ID
// simulation (and the boundary of the allocated range).
func (id ID) IsFloor() bool { return id == IDFloor }

// IsReturnSentinel reports whether id is RetVoid or RetSub.
func (id ID) IsReturnSentinel() bool { return id == RetVoid || id == RetSub }

// TypeIDs is the resolved wire identity of one type: three
// projections (storage / declared / return), each with an
// explicit presence bit, because 0 is a valid pin (object)
// and a missing ID must fail closed downstream, never
// default to 0. Sema computes it, lower stamps it on IR,
// emit and assembly only read it.
type TypeIDs struct {
	Storage     ID
	HasStorage  bool
	Declared    ID
	HasDeclared bool
	Return      ID
	HasReturn   bool
}
