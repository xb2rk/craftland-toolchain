# compiler-v2

`craftland/compiler-v2` is the clean-room reboot of the FCG compiler core.

## Why this exists

`compiler/` (v1) is the production baseline. The earlier `compiler2` effort proved stock parity was reachable, but the path there was driven by parity-diff/fact-finding and the core accumulated coupling to stock quirks. This module rebuilds the core so the design stays understandable and extendable, then re-attaches stock parity as an isolated conformance layer.

## How it is shaped

The pipeline is a one-way DAG. Each layer owns one job and exposes a small typed interface:

```
source (read once) -> syntax -> sema -> lowering -> backend/ob56 -> validate
                         \         \        \            \
                          +---------+--------+------------+--> diag (typed errors)
                                      \
                                     model (versioned ABI/schema descriptors, data only)
```

- `driver/` orchestrates a session; it holds immutable snapshots so inputs are read once.
- `alloc/` is the single owner of deterministic ID/slot assignment.
- `cache/` keys on content + model + options (only data that is stable before ID assignment).
- `conformance/` (deferred) runs stock oracle + canonical compare + fact records; it may depend on backend, never the reverse.

## Rules that matter

- **Typed boundaries.** IDs are newtypes; nodes are sealed/closed; no `map[string]any` across package boundaries (decode edges convert immediately).
- **Deterministic.** Same input + model + options => same output, regardless of worker count.
- **Generic-first.** New behavior = data/descriptor + a general rule + a test. No per-project/file special cases.
- **Fail closed.** Unsupported/unknown shape => explicit diagnostic, never a guessed encoding.
- **Fact-finding is evidence-based.** A parity diff detects; it does not explain. Confirm mechanisms with REA+Ghidra (25 min budget per analysis), record a fact (input, tool/version, evidence, conclusion), then encode as model data + a repro test.

## Layout

```
cmd/fccompiler-v2/     CLI stub (M0) -> real flags in M3
internal/
  diag/                structured diagnostics (code/pos/severity)
  source/              immutable file snapshots (read once, content-hashed)
  syntax/              lexer/parser/AST
  sema/                symbol/type resolve, HIR
  ir/                  typed IDs + sealed nodes
  model/               versioned ABI/schema descriptors (data)
  lowering/            HIR -> target-shaped IR
  backend/ob56/        encoder/emitter (bytes)
  alloc/               deterministic ID/slot allocator (single owner)
  validate/            independent validator (bytes + model)
  driver/              session orchestration
  cache/               content-addressed cache (M3)
  conformance/         stock oracle/compare/facts (deferred M4+)
  guard/               architecture boundary tests
testdata/{synthetic,golden}/
```

## Status

M0 scaffold is in place (typed primitives, boundaries, DAG guard, CLI stub). Next: M1 frontend+sema over synthetic fixtures. See `.agents/plan/COMPILER-V2-REBOOT-PLAN.md` and `D-054` in `.agents/memory/DECISIONS.md`.
