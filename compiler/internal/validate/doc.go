// Package validate is the independent semantic validator for a
// materialized bundle (Phase 6, port of V1
// internal/validate semantics over the new wire schemas).
//
// Independence is the point (drift P1-C: V3's validator was
// 103 LOC of structural checks; V1's was the real gate): this
// package re-derives every fact from the bundle bytes plus the
// caller-supplied editor snapshot and operand-role profile.
// It imports only wire/assembly schemas, dialect pins and
// toolchain snapshot types — never emit or sema — so a bug in
// the producers cannot also blind the checker.
//
// Deliberate non-ports from V1, recorded in FEATURE-MATRIX:
// bundle Identity/Proof verification (no such types exist yet;
// the Phase 9 backend row owns them) and EditorGenDir disk
// reads (single-read rule: the snapshot arrives parsed).
package validate
