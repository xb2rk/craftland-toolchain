// Package validate is the independent semantic validator for a
// materialized bundle. It re-derives every fact from the bundle
// bytes plus the caller-supplied editor snapshot and
// operand-role profile, importing only wire/assembly schemas,
// dialect pins and toolchain snapshot types — never emit or
// sema — so a bug in the producers cannot also blind the
// checker.
//
// Non-goals: bundle Identity/Proof verification (backend owns
// that contract) and EditorGenDir disk reads (single-read rule:
// the snapshot arrives parsed).
package validate
