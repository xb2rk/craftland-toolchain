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

## P4.1 lexer baseline (2026-12-27)

Command:
```bash
go test ./internal/frontend/lexer -run '^$' -bench BenchmarkLex -benchmem -count=1
```

Result:
```text
BenchmarkLex-16    	  183258	      6047 ns/op	   11952 B/op	      20 allocs/op
```

Fuzz smoke:
```bash
go test ./internal/frontend/lexer -run FuzzLex -fuzz FuzzLex -fuzztime=2s
```
Result: `PASS`, 203455 execs (2s), no panic.

## P4 parser baseline (2026-12-27, rebuild)

Command:
```bash
go test ./internal/frontend/parser -run '^$' -bench BenchmarkParseFile -benchmem -count=1
```

Result:
```text
BenchmarkParseFile-16    	   60096	     20478 ns/op	   16328 B/op	      73 allocs/op
```

Fuzz smoke:
```bash
go test ./internal/frontend/parser -run FuzzParse -fuzz FuzzParse -fuzztime=3s
```
Result: `PASS`, 150048 execs (3s), no panic.

- Bench input: import + graph with field, func, for-clause, if/return.
  Includes lexing. No V1 parser baseline recorded on the same input yet;
  record one before claiming parser optimizations.

- Next comparable baselines: toolchain load, full compile on same corpus.
