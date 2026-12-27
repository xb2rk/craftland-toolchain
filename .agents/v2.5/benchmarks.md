# v2.5 Benchmarks

Recorded with real commands. Micro-benchmarks only until compile pipeline exists.

## P3 baseline (2026-12-27)

Command:
```bash
go test ./internal/source -run '^$' -bench BenchmarkReadSnapshot -benchmem -count=1
```

Environment:
- windows/amd64
- AMD Ryzen 7 8745H with Radeon 780M Graphics
- go1.27.5

Result:
```text
BenchmarkReadSnapshot-16    	    4592	    227010 ns/op	  137186 B/op	    1804 allocs/op
PASS
ok  	craftland/compiler-v2.5/internal/source	1.916s
```

Command:
```bash
go test ./internal/dialect -run '^$' -bench BenchmarkLookupField -benchmem -count=1
```

Result:
```text
BenchmarkLookupField-16    	33814437	        38.21 ns/op	       0 B/op	       0 allocs/op
PASS
ok  	craftland/compiler-v2.5/internal/dialect	2.137s
```

Notes:
- Workload: 256 small in-memory files via `testing/fstest.MapFS` for snapshot bench.
- Snapshot bench measures single-read snapshot build (normalize+sort+read+digest). Not comparable to V1/V2 full compile.
- Dialect lookup bench confirms typed field lookup is zero-alloc on hot path.
- Next comparable baselines: toolchain load, parser, full compile on same corpus.
