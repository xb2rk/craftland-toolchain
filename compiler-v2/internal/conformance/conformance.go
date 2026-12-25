package conformance

// Package conformance is the deferred stock-parity harness.
//
// Why it exists but is empty in M0: stock parity matters, but fact-finding is
// expensive and must not distort the core. This package is the quarantine
// boundary where oracle runs, canonical comparisons, corpus fixtures, and fact
// records will live (M4+).
//
// Rules (when activated):
//   - A parity diff detects a mismatch; it does not explain the mechanism.
//   - Confirm mechanisms with REA + Ghidra (25 min budget per analysis), then
//     record a fact (input, tool/version, evidence, conclusion).
//   - Each fact becomes one typed descriptor/data entry + one minimal repro test.
//   - No project-name special cases.
