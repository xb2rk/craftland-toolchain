// Package parity holds the early semantic-smoke harness
// (test-only): it runs the new frontend + registry + symbol
// phase over the frozen V1 corpus project sets and asserts
// acceptance and determinism. It is deliberately NOT the
// Phase 6 parity harness — no emit exists yet, so there is no
// output to field-diff against stock. Calling this smoke
// "parity" in reports would overclaim; the honest name is in
// the test.

package parity
