# compiler-v2 perf baseline (M3)

## Why this exists

This is a baseline, not a target. We record it so later changes can prove "no regression" or justify an optimization with a profile. Per project rule: measure before optimizing; only optimize when a profile points at the cost.

## Method

- Command:
  ```powershell
  go test -bench=BenchmarkSession -benchmem -count=1 ./internal/driver/...
  ```
- Fixture: `compiler-v2/testdata/synthetic/mini_graph.fcg` (small synthetic FCG-shaped graph; M1/M2 subset).
- Pipeline measured: session end-to-end (snapshot -> parse -> sema -> lower -> emit -> validate). Cache-hit case uses in-memory L1/L2 cache warmed once.
- Date: 2026-12-25
- Machine/OS: Windows (amd64), Intel(R) Core(TM) i7-14700
- Go: go1.27.5 windows/amd64

## Results (count=1)

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| `BenchmarkSessionEndToEnd-28` (workers=1) | 25,719 | 24,366 | 237 |
| `BenchmarkSessionEndToEndParallel4-28` (workers=4) | 25,962 | 24,367 | 237 |
| `BenchmarkSessionCacheHit-28` (workers=1, warmed L1+L2) | 15,848 | 17,233 | 158 |

## Notes (how to read)

- The fixture is intentionally tiny (1 file, 1 graph). Numbers show pipeline overhead/shape, not real-project throughput.
- Parallel-4 is ~same as workers=1 here because there is only 1 input unit; parallelism benefit appears with many files/graphs (M3 structure supports it, this benchmark doesn't stress it).
- Cache-hit skips sema+lower (L1/L2 in-memory hit) and still emits+validates; ~38% fewer allocs vs cold on this fixture.
- Do not treat these as "good/bad". Re-measure on real fixtures/projects (M4+/corpus) before making performance claims.
