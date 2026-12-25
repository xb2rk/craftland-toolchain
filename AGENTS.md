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

## References (authoritative — read before guessing/patching)

- **Compiler / stock toolchain (this repo):** `compiler/` (v1 reference), `compiler-v2/` (v2). Stock symbols/types (ground truth for IDs): `compiler/testdata/toolchain/BuiltinSymbol.json` (builtin types: `object=0,bool=2,int=3,float=4,string=5`). Stock UID seed: `compiler/testdata/fixtures/*/EditorGen/EditorGenSymbol.json`. Stock oracle binary: `dist/fccompile_external.exe` (also `dist/craftland-fccompiler-0.2.0-v2-windows-amd64/fccompile_external.exe`). Dialect/enum manifest: `compiler/internal/dialect/profiles.json`. v1 emit/bind provenance: `compiler/internal/bind/`, `compiler/internal/compwire/`, `compiler/internal/symalloc/`.
- **fc-format / decompile-format reference:** `PlantsVsZombiesFCC/tools` (fc-format tools). Locate this workspace on the machine before reverse/format work; not vendored in this repo.
- **Craftland Studio VSCode extension (grammar/language ref):** `~/.vscode/extensions/craftlandstudio.ffugclanguage-1.12.0`.
- **craftland-patcher docs & our findings:** `docs/OB56-COMPILER-REWRITE-SPEC.md`, `docs/cache-handoff-2026-12-23.md`, `docs/editor-perf-publish-2026-12-23.md`, `docs/superpowers/specs/2026-12-25-compiler-v2-bplus-design.md`; decisions/evidence/context: `.agents/memory/DECISIONS.md`, `.agents/memory/EVIDENCE.md`, `.agents/memory/CONTEXT.md`, `.agents/plan/COMPILER-V2-REBOOT-PLAN.md`; v2 fact records: `compiler-v2/internal/conformance/facts/records/`.

**Rule:** use these as source of truth for type IDs/opcodes/shapes; do not hardcode guessed numbers. Confirm unknowns via REA+Ghidra and record as fact+test.
