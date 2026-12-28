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
//   - EditorSnapshot.BlobID and Generation.GraphID live in
//     internal/assembly (canonical-path-id, landed Phase 5),
//     which owns the single path->display->graphID function;
//     this package loads the Prefix it needs.
//   - Canonical ID-space classification landed with the wire
//     schema in Phase 5 (wire.IDSpaceOf); parity alpha-renaming
//     per space remains Phase 6 work.
package toolchain
