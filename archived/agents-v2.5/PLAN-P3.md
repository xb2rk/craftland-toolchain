# P3 Plan — Foundation (compiler-v2.5)

## Goal
Build the v2.5 foundation so later phases do not repeat V1/V2 debt:
single-read immutable inputs, typed contracts/IDs/diagnostics/digests, typed dialect lookup seam, and archguard boundaries.

## Scope (P3 only)
- `internal/contract`: typed IDs, span, phase/severity, rule IDs, diagnostics, digest helpers, deterministic collector.
- `internal/source`: single-read immutable `Snapshot` (files + bytes + digest), deterministic ordering, path normalization, fs abstraction for tests.
- `internal/toolchain`: immutable `Generation` loader skeleton (descriptor/catalog pins) with deterministic generation digest.
- `internal/dialect`: descriptor/lookup typed seam (scalar/carrier vocab + field/schema/opcode handle lookup), no project logic.
- `internal/archguard`: boundary tests (imports/IO/stringly map bans for core packages).
- Not in P3: parser/sema/lower/emit semantics, cache disk, parallel runtime, incremental runtime.

## Checklist
- [x] P3.0 Plan/context written
- [x] P3.1 Contract types + tests
- [x] P3.2 Source snapshot single-read + tests (including read-count)
- [x] P3.3 Toolchain generation + dialect lookup seam + tests
- [x] P3.4 Archguard tests
- [x] `go test ./compiler-v2.5/... -count=1` green
- [x] `go vet ./compiler-v2.5/...` clean
- [x] Commit evidence

## Acceptance criteria
- No `map[string]any` / `map[string][]any` in compiler-v2.5 core packages.
- No `e.set(string,string,...)` style API introduced; emit seam uses typed field handles/builders only (when implemented).
- Source reads each file once; snapshot carries bytes+digest+normalized path+stable order.
- Toolchain/dialect loads once and exposes typed lookup; generation digest deterministic.
- Diagnostics are typed (`RuleID`, `Phase`, `Severity`, `Span`) with deterministic ordering.
- Core packages (`contract,dialect,frontend,sema,ir,lower,emit,assembly,validate`) have no direct OS/env/process IO.
- Tests and vet pass with real command output recorded.

## Evidence commands
- `go test ./compiler-v2.5/... -count=1`
- `go vet ./compiler-v2.5/...`

## Risks / notes
- Keep P3 minimal: seams/interfaces only, no semantic port.
- Avoid over-abstraction/generics; use typed IDs and small structs.
- Scalar/carrier names are typed vocab, but stock IDs/behavior come from descriptor/catalog data.
