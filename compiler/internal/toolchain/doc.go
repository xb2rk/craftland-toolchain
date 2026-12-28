// Package toolchain loads the immutable Generation: the builtin
// mirror (BuiltinSymbol.json), library sources, and the editor
// snapshot (EditorGenSymbol.json). Everything is read exactly
// once here; later phases consume the parsed tables and never
// touch the toolchain release directory.
//
// Scope notes (deliberate deferrals, owned elsewhere):
//   - There is no per-generation dialect.Descriptor: the dialect
//     carrier table is global immutable vocabulary. Opcode/
//     feature tables join dialect with their first consumers
//     (sema/emit increments), not here.
//   - EditorSnapshot.BlobID and Generation.GraphID are deferred
//     to the assembly increment, which owns the single canonical
//     path->display->graphID function (matrix
//     canonical-path-id). The snapshot Prefix needed to compute
//     them is loaded here.
//   - Canonical parity ID-space classification (V3
//     IDFieldSpaces) belongs to the parity package (Phase 6).
package toolchain
