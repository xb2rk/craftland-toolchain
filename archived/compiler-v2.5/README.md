# compiler-v2.5

Clean rewrite foundation (P3+) for the Craftland compiler.

## Goals
- Port V1 behavior by category, but with V2 lessons: single-read inputs, typed contracts/IR, clear phase boundaries.
- Keep core packages pure and deterministic; IO/orchestration stays at edges.
- Make behavior testable with core/edge/false-positive/corpus/oracle evidence.

## Layout
- `cmd/` entrypoints.
- `internal/contract` typed diagnostics/spans/digests/IDs.
- `internal/source` single-read immutable snapshots.
- `internal/toolchain` immutable generation loading.
- `internal/dialect` typed descriptor lookup (schema/field/opcode/carrier vocab).
- `internal/frontend/*` lexer/parser/AST (GRAMMAR §2–§11; parser split by file/decl/stmt/expr/type, AST split by decl/stmt/expr/type).
- `internal/{sema,ir,lower,emit,assembly,validate}` pure compile phases.
- `internal/session` orchestration (cache/parallel/incremental seams).
- `internal/oracle` stock/corpus comparison helpers.

## Quality gates
- `go test ./compiler-v2.5/... -count=1`
- `go vet ./compiler-v2.5/...`
- Benchmarks recorded in `.agents/v2.5/benchmarks.md` for baseline-sensitive primitives.
- New behavior needs source (GRAMMAR/OB56/mirror/oracle pin) + fixture.
