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
  Includes lexing.

## P0/P1 restructure + corpus (2026-12-27)

Parser bench after the file split (same input as above):

```text
BenchmarkParseFile-16    	   58624	     21299 ns/op	   16328 B/op	      73 allocs/op
```

V1 comparison, same snippet, temporary bench in archived V1
(`HandSource{}.Parse`, file deleted after measuring, `GOWORK=off`):

```text
BenchmarkHandParseSnippetTmp-16    	   25384	     47524 ns/op	   37192 B/op	     381 allocs/op
```

Caveat: outputs differ (V1 generic syntax.Node tree vs v2.5 typed AST),
both include lexing. v2.5 measured ~2.2x faster with ~5x fewer allocs
on this input; do not generalize beyond it.

Lexer on a real corpus file (92,718-byte `BigDecimal.fcg` from PVZ
Assets via `FC_BENCH_FILE`):

```text
BenchmarkLexRealFile-16    	     412	   3209810 ns/op	 4766381 B/op	    6880 allocs/op
```

Known optimization candidate: `Token.Text` copies token spellings;
a span-only token design would cut most of these allocations.

Corpus differential (env-gated `TestCorpusDifferential`):

```bash
FC_CORPUS_ROOTS='.../PlantsVsZombiesFCC/Assets;.../UGCLanguage/release' \
  go test ./internal/frontend/parser -run TestCorpusDifferential -count=1 -v
```

Result: `corpus: 375/375 clean, 0 with diagnostics`.
Initial run was 367/375; all 8 failures shared one rule gap
(`LocString{..., List<T>{}}` typed list head in `locStrV`, fixed
generally in parser_expr.go, pinned by a fixture).

fish-it differential (same harness, `Assets` root): initial run
524/525 — one file used a line break inside an interpreted string
(`"..."` spanning lines, accepted by V1 `interpretedStringLen`;
rune literals still reject breaks). Fixed generally in the lexer
(kind-dependent line-break rule + rune-counted columns), pinned by
`TestLex_MultilineInterpretedString`. Combined PVZ+fish-it+release
run: `corpus: 900/900 clean, 0 with diagnostics`.

Coverage after P0 tests: lexer 90.3%, parser 88.4%, contract 96.6%,
dialect 85.1%, source 83.3%, toolchain 85.7%, session 77.8%.

Phase A (2026-12-27): lexer equiv vs V1 golden 12/12 PASS
(`TestLexEquivGolden`); stock probes recorded in
`.agents/v2.5/probes.md` (8 parser decisions changed/kept:
event-dot limit, param trailing comma, decorator/field EOS,
switch tuple subject). Parser corpus after tightening:
900/900 clean (unchanged).

Sema registry real-index builds (2026-12-27, env-gated
`TestBuildRealIndex`):
- PVZ: 13,630 symbols / 379 files / 0 diagnostics.
- fish-it: 15,398 symbols / 577 files / 0 diagnostics.
- sema package coverage after registry+typemodel: 84.1%.

Sema checker real-corpus gate (2026-12-27, env-gated
`TestCheckRealCorpus`, release mirror+libs + EditorGen tier):
- PVZ: 13,676 symbols / 327 files / **0 diagnostics**.
- fish-it: 15,457 symbols / 525 files / **0 diagnostics**.
Convergence path on PVZ: 14,410 → 2,468 → 1,178 → 209 → 80 → 25
→ 1 → 0, each step a general V1 mechanism (indexing, tiered
resolution, nullable/strictIDPair, operators, expected-type,
editor snapshot), not per-file patches.

- Next comparable baselines: toolchain load, full compile on same corpus.
