// Package parity is the canonical field-wise comparator
// between a stock compiler output bundle and a candidate
// bundle (Phase 6, after V1 backend.CompareOutputs).
//
// The gate is structural isomorphism, not byte or raw-count
// equality (D7): stock allocates symbol IDs independently on
// every run, so every ID-space field (wire.IDSpaceOf) is
// renamed through the binding table derived from that side's
// own evidence, and canonical renderings are compared.
// Report.Equal additionally requires both sides' binding
// conflicts to agree — a one-sided witness disagreement is
// not an isomorphism verdict even when the rendered texts
// happen to match. Fixed stock IDs (F1)
// compare exact through the same tables; path/position
// spellings (A2) canonicalize; stock-nondeterministic
// collections (Graph.Variables order) compare as name-keyed
// sets. The comparator is pure (map in, report out); running
// stock or compiling candidates belongs to callers/session,
// and the return-class oracle comes from the same compile
// that produced the candidate bundle (session.Result).
//
// This package also hosts the corpus smoke tests
// (parity_test.go), which remain a determinism harness, not
// output parity — the comparator below is the real gate.
package parity
