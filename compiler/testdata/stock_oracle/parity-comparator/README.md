# parity-comparator fixture

Tests live in `compiler/internal/parity/comparator_test.go`:

- Synthetic alpha-renaming bundles (same names, different
  allocated IDs) must compare equal; renamed variable,
  extra/missing files and a missing manifest must diff.
- Stock smoke: `lab/stock-oracle/expected/S005_unary/out`
  and `S008_bitwise/out` self-compare equal (blob names embed
  frozen temp absolute paths; the comparator pairs files by
  manifest display path, never by blob name), and the
  canonical graphs expose BitwiseNot / BitwiseCommon.

Run: `go test ./compiler/internal/parity/ -count=1`
