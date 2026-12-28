// Package emit encodes lowered IR into wire graph messages.
//
// It switches on IR kinds and sema RefKinds only — it never
// resolves names or types (archguard bans the resolution entry
// points here, as in lower). Numeric identities come from
// typed sources: dialect carrier pins and the opcode table,
// the frozen allocator, and the toolchain mirror/editor
// snapshots passed in Deps. IR slot numbers are taken as
// given (lower assigned them); emit's frame tracker only
// verifies declaration order and allocates the synthetic
// $modify capture slots IR does not carry.
//
// GraphID and display-path spelling are owned by
// internal/assembly (canonical-path-id): Deps carries the two
// functions (assembly.GraphIDFunc / assembly.DisplayPathFunc);
// emit delegates and never re-derives the Assets/ rule.
package emit
