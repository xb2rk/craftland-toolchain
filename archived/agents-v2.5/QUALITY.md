# v2.5 Quality Checklist

## Per phase (required)
- [ ] Scope/invariants written (what this phase owns / does not own).
- [ ] Unit tests: happy path + negative path + deterministic output.
- [ ] Edge/false-positive fixtures added when phase touches behavior.
- [ ] Corpus/oracle slice run when phase touches observable compiler behavior (user granted permission).
- [ ] Benchmark recorded when phase touches hot path (read/load/parse/emit/compile).
- [ ] `go test ./compiler-v2.5/... -count=1` + `go vet ./...` clean.
- [ ] Evidence recorded (command + key output).

## Code rules
- Typed contracts/IDs/handles; no stringly field lookup (`set(schema,field,...)` forbidden).
- No `map[string]any`; no regex diagnosis parsing.
- Core pure packages: no direct IO/env/process/time.Now.
- One concept, one owner, one type (avoid parallel TypeRef/TypeInfo/string spellings).
- Small constructors, explicit errors/diagnostics, deterministic ordering.

## Test quality
- Table-driven for mappings/rules.
- Fuzz parser/lexer/wire decode when introduced.
- Golden/expected fixtures pinned by source (GRAMMAR/OB56/mirror/oracle).
- Benchmarks use `-benchmem`; compare same workload before/after.

## Documentation
- Package `doc.go` explains responsibility and boundary.
- Public APIs have comments stating invariants.
- Baselines/benchmarks recorded under `.agents/v2.5/`.
