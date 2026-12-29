# seam-studiowrap fixture

Covered by `compiler/internal/studiowrap/studiowrap_test.go`:
delegate flags (-k/-m/-agent) to stock, publish kind always
stock unless dangerous double-switch (mode + FC_WRAP_DANGEROUS
env + explicit allowlist) unlocks, editor mode publishes ours
and falls back to stock on compile failure, shadow mode
preserves stock outcome and records equal/diff telemetry,
malformed config forces off, unknown flags delegate, config
precedence (defaults < JSON file < -fcwrap-* dev flags <
rollback env), stale project-lock steal.

Binary-verified against the real stock fccompile.exe on a copy
of LethalRun: shadow publishes stock's tree and records
parity diffs (known ledger classes); editor output is
byte-identical to cmd/fccompile; dangerous mode answers a
publish invocation only with both switches on.
