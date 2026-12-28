// Package parity is the canonical field-wise comparator
// between a stock compiler output bundle and a candidate
// bundle (Phase 6, after V1 backend.CompareOutputs).
//
// Stock allocates symbol IDs independently on every run, so
// parity is defined at the canonical name level, never byte
// equality: every ID-space field (wire.IDSpaceOf) is renamed
// through the binding table derived from that side's own
// assemblies, and the canonical renderings are compared.
// The comparator is pure (map in, report out); running stock
// or compiling candidates belongs to callers/session.
//
// This package also hosts the corpus smoke tests
// (parity_test.go), which remain a determinism harness, not
// output parity — the comparator below is the real gate.
package parity
