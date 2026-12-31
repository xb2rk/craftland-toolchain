// Package session orchestrates one whole compile and then
// nothing else (no dependency heuristics here — that is the
// anti-pattern this package must not reintroduce):
// parse once, build the registry, allocate + freeze, check,
// lower, emit, assembly facts/index/manifest, validate, and
// hand back the materialized bundle. Every decision in that
// chain belongs to its owning package; session only wires
// typed inputs to typed outputs and fails closed on the
// first stage that reports errors.
//
// Files arrive already read (source.File values from the
// caller's single-read snapshot); session never touches disk
// except through assembly.WriteBundle at the caller's ask.
package session
