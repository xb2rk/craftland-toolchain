// Package alloc is the sole ID source for the compiler: every
// project symbol, property, event and derived (structural) type ID
// is assigned here, deterministically, from a typed namespace and an
// identity key.
//
// WHY keyed hashing (V1 D-047/D-048, semantics ported): a symbol's
// ID derives from sha256(namespace || key || salt) mapped into
// [seedEff+1, dialect.MaxStableID], probing past editor-reserved
// IDs and collisions. Adding, removing or reordering unrelated
// symbols therefore never changes an existing ID — the prerequisite
// for the Phase 9 per-graph cache. A sequential counter would
// renumber everything after any insertion and is deliberately not
// used. The hash input format is part of the contract: it is the
// V1 formula byte for byte, so IDs match the oracle.
//
// Lifecycle: named spaces (type/prop/event) are allocated by the
// sema symbol phase; derived types are interned during that phase
// and then frozen with FreezeTypes before lowering, so lowering
// can never mint an order-dependent ID (a post-freeze intern miss
// is recorded in MissingTypes and returns 0). The allocator itself
// knows nothing of sema, the frontend, or the toolchain: session
// passes the effective seed (toolchain Generation.SeedEff over
// dialect.IDFloor) and the editor reserved set, both in the
// domain ID type. Failure is
// reported by a 0 return plus Exceeded()/MissingTypes(); session
// converts those to contract diagnostics at its boundary.
//
// An Allocator is not safe for concurrent use; session owns one
// allocator per compilation and hands it to phases sequentially
// (parallel lowering is a Phase 9 seam at the session layer).
package alloc
