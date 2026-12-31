# mutation-reject-parity fixture

- Hermetic bundle mutations: `compiler/internal/parity/
  mutation_test.go` (TestMutationHarness) — flipped fields,
  unknown wire fields, dropped assemblies and manifest
  tampering must diff canonically; unknown-field corruption
  must additionally be rejected by `internal/validate`;
  consistent ID renaming must stay equal.
- Stock reject parity (env-gated):
  `compiler/internal/session/realproject_test.go`
  TestStockRejectParity compiles lab fixtures
  S014_platform_reject, S015_readonly_reject and
  S017_async_result_reject (stock exit=1 in
  `lab/stock-oracle/expected/matrix.jsonl`) with the PVZ
  editor pin and requires candidate rejection.
