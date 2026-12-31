// Package toolchain loads the immutable Generation: the builtin
// mirror (BuiltinSymbol.json), library sources, and the editor
// snapshot (EditorGenSymbol.json). Everything is read exactly
// once here; later stages consume the parsed tables and never
// touch the toolchain release directory.
//
// Scope notes (owned elsewhere):
//   - There is no per-generation dialect.Descriptor: the dialect
//     carrier table is global immutable vocabulary, and opcode/
//     feature tables live in dialect with their consumers, not
//     here.
//   - EditorSnapshot.BlobID and Generation.GraphID live in
//     internal/assembly, which owns the single
//     path->display->graphID function; this package loads the
//     Prefix it needs.
//   - Canonical ID-space classification is wire.IDSpaceOf in the
//     wire schema; parity alpha-renaming per space is parity's.
package toolchain
