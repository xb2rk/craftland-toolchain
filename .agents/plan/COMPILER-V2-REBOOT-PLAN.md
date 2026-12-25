# Compiler V2 Reboot — Implementation Plan (B+)

> **For agentic workers:** This is the living roadmap for the `compiler-v2/` reboot. Execute milestone-by-milestone; do not start a milestone until the previous gate is green. Keep changes big-bang by layer, not scattered patches.

**Goal:** Rebuild the compiler as a clean, deterministic, maintainable core (`compiler-v2/`) whose stock/OB56 parity is an isolated conformance layer, not the driver of core design.

**Architecture:** A one-way DAG (`syntax -> sema -> lowering -> backend -> validate`) over typed IR and typed IDs. `model/` holds versioned ABI/schema descriptors as data. `driver/` owns read-once snapshots and orchestration. `conformance/` (deferred) holds stock oracle/comparator/fact records and depends on backend — never the reverse.

**Tech Stack:** Go 1.27.5, stdlib-only, module `craftland/compiler-v2`.

**Status:** M0 scaffold landed on `feat/compiler-v2-reboot` (this document is the contract for M1+).

## Why reboot (context)

`compiler/` (v1) is the production baseline and stays untouched. `compiler2` on `archive/compiler-v1.5-stock-parity` reached 0-diff PVZ+fish-it but was driven by parity/fact-finding (probe, diff, per-mechanism fixes) — high cost, high coupling to stock quirks. The reboot keeps the *goal* (stock parity eventually) but changes the *method*: build a typed, deterministic core first; attach parity as conformance with recorded facts.

## Global Constraints (apply to every task)

- **DAG one-way:** `syntax -> sema -> lowering -> backend/ob56 -> validate`. `model` is pure data. `conformance` may depend on backend; backend must not depend on conformance.
- **No stringly-typed boundaries:** typed IDs/newtypes (`SourceID/NodeID/SymbolID/TypeID/GraphID/SlotID`), closed enums/sealed node types, `[]T`+index or typed-key maps. `map[string]any` only at a decode edge, converted immediately to typed structs.
- **Deterministic:** same input + model + options => same bytes/output, independent of worker count. ID allocation and encoding each have a single owner.
- **Generic-first:** a new case = descriptor/data + a general rule + a test. No special-casing by project/file name (`PVZ`, `fish-it`, ...).
- **Fail closed:** unknown/unsupported shape => explicit diagnostic/unsupported error, never a guessed encoding.
- **Big-bang by layer:** replace a whole layer behind an interface + tests; no piecemeal cross-layer patches.
- **Measure before optimizing:** benchmark/pprof points at a real cost before changing representation. Record numbers in `docs/perf-baseline-v2.md` (method + machine + command).
- **Read once, share:** sources/toolchain/model read once into immutable snapshots (content-hashed). No re-decode/re-marshal in hot paths.

## Stock fact-finding rule (deferred, but binding when activated)

- A parity diff **detects** a mismatch; it does **not** explain the mechanism.
- Confirm mechanisms with **REA + Ghidra** (budget **25 minutes per analysis**). Narrow the question and re-run rather than exceeding budget blindly.
- Record every fact as a fact record: `{input, tool/version, evidence, conclusion}` before encoding into `model/` or a test.
- Each fact => one typed descriptor/data entry + one minimal reproducing test. No ad-hoc `if`.

## Milestones & Gates

### M0 — Skeleton & guardrails (DONE in scaffold)
**Deliverables**
- `compiler-v2/` module (`craftland/compiler-v2`, go 1.27.5), directory layout per architecture.
- Typed primitives: `diag` (Code/Severity/Pos/Diagnostic), `source` (ID/File/FileSet, read-once, SHA-256), `ir` (typed IDs + sealed node pattern), `model` (versioned typed descriptors), `alloc` (single-owner deterministic allocator).
- Boundary package stubs: `syntax`, `sema`, `lowering`, `backend/ob56`, `validate`, `cache`, `driver`, `conformance` (deferred).
- DAG/import-boundary guard test (`internal/guard/guard_test.go`).
- CLI stub `cmd/fccompiler-v2`.
- Repo `AGENTS.md` + global REA rule recorded.

**Gate**
- `go test ./...` in `compiler-v2/` green.
- Guard test fails on any v1/compiler2 import or forbidden edge.

### M1 — Frontend + Sema (synthetic) (DONE)
**Deliverables**
- Lexer/parser producing typed AST (`syntax`), no wire knowledge. Subset: `import ... as`, `[static] graph`, `func`, field/param/var, `return`/assign/expr stmts, exprs (name/int/string/bool, call, member, binary `+ - * == !=`, parens).
- Symbol table + type resolve + HIR (`sema`) for the same subset; typed scopes/symbols/types, stable diag codes/positions.
- Golden AST/HIR tests; diagnostics tests (parse error position, unsupported top-level, type error, unresolved name).
- Synthetic fixtures under `compiler-v2/testdata/synthetic/` (+ goldens in `testdata/golden/`).

**Gate (green)**
- Deterministic parse+resolve over synthetic fixtures (`parser_test.go`, `resolver_test.go`).
- Unknown/unsupported constructs fail closed with diagnostics (no panic, no guess) (`CodeUnsupported`/`CodeParseError`/`CodeTypeError`/`CodeNameError`).
- No stock/oracle dependency. `go test ./... -count=1` + `go vet ./...` + `go build ./...` green.

### M2 — Lowering + Alloc + OB56 backend (synthetic) (DONE)
**Deliverables**
- Lowering (`lowering.Lower`) HIR/AST -> target-shaped `ir.Program` with deterministic ID/slot allocation (single owner `alloc.Allocator`, encounter order).
- Model-driven synthetic OB56 schema registry (`model.SyntheticOB56Registry`, versioned data) + typed wire codec (`internal/wire`, no `any`).
- OB56 emitter (`backend/ob56`) consumes typed IR + model descriptors (field numbers/kinds from model), emits deterministic bytes.
- Independent validator (`internal/validate`) decodes bytes via schema + checks structural invariants (no emit/bind import).

**Gate (green)**
- Same input => byte-identical output across repeated runs (`emit_test` determinism + golden). (Parallel worker-count determinism is M3; M2 path is pure/deterministic.)
- Golden byte-stable fixture: `testdata/golden/mini_graph.ob56.bin` (101 bytes, synthetic schema). Validator accepts valid output and rejects corrupted/unknown-schema/truncated bytes.
- No `map[string]any` across package boundaries (grep clean; only comments mention it). Guard test green.

### M3 — Driver / Cache / CLI end-to-end (DONE)
**Deliverables**
- `driver.Session`: load(snapshot) -> parse -> sema -> lower -> emit -> validate, read-once snapshots (`source.FileSet`).
- Deterministic parallelism: parse + per-file build run via worker pool; results merged by stable index/order (not completion order).
- In-memory content-addressed cache (`internal/cache.Memory`): L1 parse (key = source hash), L2 lower (key = schema version + source hash). Cache hit preserves byte-identical output.
- `fccompiler-v2` CLI flags/config (explicit): `-out`, `-workers`, `-schema`, positional inputs (sorted for stability).
- `compiler-v2/docs/perf-baseline-v2.md` (numbers + method + machine).

**Gate (green)**
- End-to-end synthetic compile green; cache hit preserves byte-identical output (`TestSessionCacheHitPreservesByteIdenticalOutput`).
- Deterministic across worker counts 1/2/4 (`TestSessionDeterministicAcrossWorkerCounts`).
- Benchmarks recorded (see perf baseline); no optimization without profile pointer.

### M4 — Conformance harness (M4a/M4b-partial DONE, M4b-realwire/M5 DEFERRED)
**M4a deliverables (done)**
- `internal/conformance/{oracle,compare,corpus,facts}`.
- Stock oracle runner (pinned toolchain identity, stock args, staged workspace, structured `StockRun`).
- Basic canonical/structural comparator (dir/file inventory+hash diff; semantic equivalence hooks later).
- Fact-record format + first REA/Ghidra-backed fact (`F-M4A-001-stock-identity`) with repro test.

**M4b deliverables (partial, done)**
- Typed manifest model (`model.Manifest`) + semantic manifest compare (`compare.CompareManifest` compares GraphID2Path display paths + ModuleDepend; ignores non-stable IDs) with tests.
- Smoke harness parses stock `ScriptManifest.json` and asserts semantic fields (mini: 3 graph paths, ModuleDepend=[StdLibrary]).
- Fact `F-M4A-002-stock-manifest-contract` (REA/Ghidra search_strings: ScriptManifest.json/GenScriptManifest.* symbols + stock-run evidence) with repro test.
- Fact `F-M4A-003-stock-output-naming` (stock-run+decode observation; prefix semantics marked unconfirmed) with repro test.

**M4b wire-fact step (done)**
- F-M4B-001 (REA/Ghidra): stock uses Go protobuf wire (protobuf/goog protobuf string evidence) + captured .fcg is protobuf TLV.
- F-M4B-002 (REA+stock-run+decode): real stock Lib.fcg decoded by `wire.DecodeRaw`; observed envelope fields recorded; test `TestM4B_DecodeRealStockGraphProtobuf`.
- `wire.DecodeRaw` (schema-less protobuf TLV decode) + `model.OB56RealGraphEnvelopeRegistry` (partial fact-backed descriptor) + captured testdata (`mini.stock.*.fcg.bin`).

**M4b remaining (deferred, needs REA facts)**
- Confirm graph node/field semantics and .fccb format via narrow REA+Ghidra questions (25m/question); extend real schema descriptors.
- Replace synthetic backend emit with fact-backed real OB56 graph emitter (only after schema facts); semantic compare for binary contents (canonical equiv where IDs nondeterministic).

**Gate (M4a/M4b-partial green)**
- Harness runs on small fixture with real stock + captured output (`TestM4A_StockOracleRunsMiniFixture`, mini, exit 0, 6 output files captured; manifest parsed+semantically checked).
- Facts cite REA/Ghidra or observed evidence and have repro tests (`facts` package: 3 fact tests pass).

### M5 — Stock-parity matrix (DEFERRED)
**Deliverables**
- Corpus/matrix expansion (PVZ, fish-it, ...), fact backfill per mismatch.
- Ship/slot decision (wrapper integration) only after parity + perf gates.

**Gate**
- Canonical parity at defined scope; no per-project patches; perf baseline not regressed beyond agreed threshold.

## Out of scope (for now)

- Stock parity work inside core (deferred to M4/M5).
- Editing `compiler/` (v1) or reviving `compiler2`.
- Wrapper/Studio slot cutover, T3 manual Studio verification.
- Fact-finding by parity-diff guessing.

## Recording (where truth lives)

- Plan/roadmap (this file): `.agents/plan/COMPILER-V2-REBOOT-PLAN.md`.
- Decisions (append-only): `.agents/memory/DECISIONS.md` (`D-xxx`).
- Current state / next step: `.agents/memory/CONTEXT.md`.
- Evidence (bench/RE/facts): `.agents/memory/EVIDENCE.md`.
- Pause handoff: `.agents/HANDOFF.md`.
