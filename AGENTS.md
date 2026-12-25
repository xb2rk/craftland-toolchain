# craftland-toolchain — agent rules

This file is the repo-scoped rule set. Keep it short, load-bearing, and about *how/why* we work — not a tour of the code.

## Project map (why the split exists)

- `compiler/` — v1 compiler (production baseline). Stable, parity-proven path.
- `compiler-v2/` — v2 reboot (`feat/compiler-v2-reboot`). Architecture-first rebuild; see `.agents/plan/COMPILER-V2-REBOOT-PLAN.md`.
- `archive/compiler-v1.5-stock-parity` (branch) — parked `compiler2`/V4 stock-parity work kept as evidence/reference, not active development.

## Compiler-v2 rules (non-negotiable)

- **Architecture-first, parity-isolated (B+).** Build a clean core first; stock-parity is a conformance layer attached later (fact-on-demand). Never let fact-finding leak into the core.
- **Big-bang by layer.** Replace a whole layer behind a clear interface + tests. Do not scatter piecemeal patches across layers.
- **Generic-first.** A new case means data/a general rule + a test. No special-casing by project or file name (`PVZ`, `fish-it`, etc.).
- **No stringly-typed boundaries.** Across module boundaries use typed IDs/newtypes (`SourceID`, `SymbolID`, `TypeID`, ...), closed enums/sealed node types, and `[]T`+index or typed-key maps. `map[string]any` is allowed only at a decode edge, converted immediately into typed structs.
- **Deterministic.** Same input + model + options => same output, independent of worker count. ID allocation and encoding each have a single owner.
- **Fail closed.** Unknown/unsupported shape => explicit diagnostic/unsupported error, never a guessed encoding.
- **Measure before optimizing.** Benchmark/profile first; change representation only when a profile points at it.

## Stock fact-finding / RE (when working on conformance)

- **Do not infer mechanism from parity-diff.** A diff detects a mismatch; it does not explain the rule.
- **Confirm facts with REA + Ghidra.** Budget **25 minutes per analysis** run. Record the result as a fact record (input, tool/version, evidence, conclusion) before encoding it into `model/` or a test.
- **Every fact becomes data + a repro test.** One fact = one minimal reproducing fixture/test + one typed descriptor/fact entry. No ad-hoc `if`.

## Documentation & code style (how to read it later)

- Prefer **How/Why** over What. The reader can see *what* from code; write down the reason, the invariant, and the trade-off.
- Write code like a human: clear names, small functions, comments where the *why* is non-obvious, doc comments on exported/keystone types, and blank lines that let the eye breathe.
- Keep docs factual. Plans/decisions/evidence live in `.agents/` (see below); do not duplicate them into code comments.

## Where to record

- Plan/roadmap: `.agents/plan/COMPILER-V2-REBOOT-PLAN.md` (index: `.agents/plan/README.md`).
- Decisions (append-only, `D-xxx`): `.agents/memory/DECISIONS.md`.
- Current state / next step: `.agents/memory/CONTEXT.md`.
- Evidence (benchmarks, RE facts): `.agents/memory/EVIDENCE.md`.
- Pause handoff: `.agents/HANDOFF.md`.
