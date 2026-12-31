# backend-public-api fixture

Covered by `compiler/internal/backend/identity_test.go` (identity
determinism/sensitivity, proof round-trip + tamper rejection,
bundle digest order independence) and `backend_test.go`
(hermetic compile -> verified bundle -> publish, tamper refusal,
ErrCompileFailed shape, LoadInputs over real temp dirs with the
toolchain-generation mirror fixture). End-to-end: `cmd/fccompile`
is a thin shell over backend.LoadInputs/Compile/Publish; binary
A/B on the 6 real projects is byte-identical to the pre-9.4
binary.
