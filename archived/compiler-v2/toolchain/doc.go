// Package toolchain harvests one pinned compiler generation exactly once and
// freezes it into Generation. Project and EditorGen bytes come exclusively
// from source.Manager; toolchain files (exe, .fcc libraries, mirror, meta)
// are streamed or read once into indexed slots. Every pin in the descriptor
// is checked fail-closed before a Generation is returned.
package toolchain
