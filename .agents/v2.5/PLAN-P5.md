# P5 Plan — Sema (semantic analysis)

## Scope
- `internal/sema`: symbol registry, one type model, name/type checking.
  Output is typed facts for P6 (IR); sema does not lower or emit.
- Pure core: inputs arrive as immutable data (source snapshots +
  toolchain Generation). File loading lives in `toolchain`/`session`
  edges, never inside sema.
- Behavior baseline: V1 `internal/bind` (35 files, inventory in
  `archived/agents/audit/V1-BIND-EVIDENCE.md`), improved with V2/D-027
  lessons: no syntax.Node string walks, no text-keyed type lookup,
  one type model, typed diagnostics from day one.

## Pre-P5 hardening
- [x] Parser recursion depth guard (`maxParseDepth=512`, one diagnostic
      per file) + deep-nesting tests (`aa44552`).

## Checklist
- [x] P5.0.1 Toolchain inputs loader: BuiltinSymbol mirror parse
      (V1 loader semantics), `.fcc` lib sources read once sorted,
      SHA-256 pin verification vs `docs/REFERENCE-INDEX.json`,
      Generation digest over descriptor+mirror+libs.
      Evidence: `TestLoadRealRelease` on the installed release =
      48 lib files, 599 builtin types, mirror pin verified.
- [x] P5.0.2a Toolchain hardening (V2 verdict): descriptor Pins,
      mirror scalar validation on pinned loads, unnamed-name reject,
      EnumItems, EditorGen libs + stable/volatile fingerprint,
      Generation Raw/Semantic digest split (DEBT-009 lesson).
- [x] P5.0.2 Registry: 4-tier SymbolIndex (mirror -> EditorGen ->
      `.fcc` headers -> `.fcg` callables), import scope first,
      name-first resolution with ambiguity reject (D-028),
      operand-role harvest from signatures (D-020).
      Evidence: real-index builds over PVZ (13,630 symbols, 379
      files, 0 diags) and fish-it (15,398 symbols, 577 files,
      0 diags). Two general import-resolution rules were fixed
      from corpus evidence (lib-form project targets, bare
      part-form lib/editor basenames) and pinned by fixtures.
- [x] P5.0.3 Type model (core): single owner for carrier/known/
      zero-value (D-021/D-022); enum carrier from members; alias
      expansion with cycle guard; structural SameType. Numeric
      domains per operator (D-029) and strict/permissive pair
      matrix (D-028) land with checking in P5.0.4; scalar IDs are
      validated against the pinned mirror in toolchain (D-033).
- [ ] P5.0.4 Checking: declarations, signatures, calls (out vars,
      defaults filled from the end with cloned basicLit, D-028.3),
      assignments/casts/returns, control flow, async rules
      (no result; results via `out var`, GRAMMAR §4.7).
- [ ] P5.0.5 False-positive gate: sema over PVZ + fish-it corpora
      (900 files) must reach 0 diagnostics on stock-accepted input
      (DEBT-013), plus accept/reject fixture matrix. Fixes are
      general rules only - no project/graph/name hardcoding.
- [ ] P5.0.6 Pin ambiguous/speculative corners with stock probes
      (pinned fccompile 1.14.0, temp inputs outside Git): event
      3-segment chains, trailing comma in params, same-line
      decorator/field eos, switch tuple subject, `return func...`,
      generic-vs-comparison chains, NLSEMI after `>`.
      Parser changes only where a probe contradicts GRAMMAR.
- [ ] Full `go test ./compiler-v2.5/... -count=1` + `go vet` green,
      sema coverage >= 90%, benchmarks recorded.

## Acceptance
- Deterministic diagnostics (typed RuleID + span), no panic on fuzz.
- No `map[string]any`, no reparse-from-spelling type keys; type
  identity is structural `(origin, module, kind, owner, name)`.
- Every diagnostic family has accept+reject fixtures traced to
  GRAMMAR/V1/D-decision/stock probe evidence.

## Deferred (later phases)
- EditorGen snapshot semantics beyond header parse (with registry).
- Diagnostic severity/phase per code from binary `ErrorCodeData`
  (DEBT-014; until extracted, frontend/sema rules default to Error
  and are documented provisional).
- Session/CLI: real argv handling, cache, parallel (P8).
