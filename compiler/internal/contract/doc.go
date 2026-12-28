// Package contract defines the typed diagnostic and digest surface
// shared by every compiler phase. It is a leaf package: standard
// library only, no IO, no phase logic.
//
// WHY a Bag instead of a plain []Diagnostic: V3's Collector died
// unused (zero callers) while five packages reinvented private
// diag() helpers appending to raw slices, formatting messages with
// Sprintf at each site. The Bag is therefore the accumulator the
// pipeline actually passes around: session owns one Bag and hands
// *Bag to each phase as an out-param; phases report through
// Errorf/Warningf so formatting, dedupe, and ordering live in one
// place. A phase returning a bare []Diagnostic re-creates the V3
// failure mode.
//
// Ownership and concurrency: a Bag is NOT safe for concurrent use.
// Parallel workers (a later seam) each own a private Bag; session
// merges them by Add and publishes Sorted() for deterministic
// output. Items preserves first-insertion order; Sorted is the
// explicit canonical ordering.
//
// Diagnostic is a permissive carrier: the zero value is legal data
// (empty Rule/Severity/Phase). Fail-closed judgement about
// unresolved diagnostics belongs to session/validate, not here —
// this package records, it does not decide.
//
// RuleID values are owned by the producing package beside its rule
// table (sema, alloc, lower, ... declare their own consts of this
// type). This package only declares the Phase 1-2 vocabulary it
// itself needs (source/toolchain/dialect/frontend/session) so the
// taxonomy is not frozen before its owners exist.
package contract
