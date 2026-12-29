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
- [x] P5.0.4 Checking: declarations, signatures, calls (out vars,
      defaults filled from the end with cloned basicLit, D-028.3),
      assignments/casts/returns, control flow, async rules
      (no result; results via `out var`, GRAMMAR §4.7).
      Ported forward from V1 bind (`source_types.go`
      assignmentCompatibleAtMode + strictIDPair + nullableDeclaration,
      `binding_types.go` operandAssignable, `operators.go`
      bindBinaryOperatorMode, `vector_expr.go` bindVectorOperator
      matrix, `binding.go` bindExpectedType/locStr/thisEntity,
      `binding_calls.go` candidate visibility). Editor tier merged
      from EditorGenSymbol snapshot (ERes values/carrier, element
      types, components/events); nominal bases global by name.
- [x] P5.0.5 False-positive gate: checker over PVZ (327 files) and
      fish-it (525 files) both reach **0 diagnostics** with the
      48-lib release mirror+headers and each project's EditorGen
      tier. Hermetic accept/reject matrix in `check_test.go`.
      Fixes were general rules only (documented in commits).
- [~] P5.0.6 Pin ambiguous/speculative corners with stock probes:
      parser supersets decided in Phase A (`.agents/v2.5/probes.md`).
      Remaining: unknown-arg handling in `typeof(...)` / generic
      postfix currently accepted silently (P5.0.6). NOTE:
      `ZombieRegistry` is **not** a meta-type; it is a script graph
      alias (`Assets/Scripts/.../Server_ZombieRegistry.fcg`,
      imported as `ZombieRegistry`, used as module call receiver /
      generic postfix receiver). Real typeof args in PVZ/fish-it
      corpuses are ordinary types/components. Probe needed for:
      (1) `typeof(UnknownType)`, (2) generic postfix with unknown
      type arg, (3) generic postfix with script-alias arg.
- [ ] Full `go test ./compiler-v2.5/... -count=1` + `go vet` green,
      sema coverage >= 90%, benchmarks recorded.

## Acceptance
- Deterministic diagnostics (typed RuleID + span), no panic on fuzz.
- No `map[string]any`, no reparse-from-spelling type keys; type
  identity is structural `(origin, module, kind, owner, name)`.
- Every diagnostic family has accept+reject fixtures traced to
  GRAMMAR/V1/D-decision/stock probe evidence.

## V1 bind -> v2.5 map (port pass 2026-12-27)

Forward port from V1 behavior (corpus is confirmation, not the
spec source). V2 consulted for structure only.

| V1 subsystem (archived/compiler-v1/internal/bind) | v2.5 home | Status |
|---|---|---|
| `type_model.go` isKnownType/scalarCarrier/nilCastDefault, LoopIndexType | `sema/typemodel.go` IsKnownType/EnumCarrier/ZeroIsNil | partial: nullable rules pending |
| `source_types.go` assignmentCompatibleAtMode, strictIDPair:69/4/108/3/286, nullableDeclaration (per-decl `[notnull]`), collectionAssignable inContainer, componentTypeAssignable | `typemodel.go` StrictAssignable(new) | porting in 5.0.4b |
| `binding.go` bindExpectedType/bindTypedValue; `collection_ir.go` bindCollectionLiteral expected-driven composites (bare `{}` in Map context, object->List<object>) | `check.go` checkExprExpected | porting in 5.0.4b |
| `operators.go` bindBinaryOperatorMode: bitwise exact-int, arithmetic int/float/Number/BigFloat (% rejects BigFloat, int64 only compound-indexed), string concat, compare rules | `check.go` checkBinary/checkCompound | porting in 5.0.4b |
| `vector_expr.go` bindVectorOperator ABI matrix | `check.go` vector branch | porting in 5.0.4b (checker-level matrix, no wire ABI yet) |
| `binding_calls.go` callCandidates/visibleBuiltinCalls (own graph -> imported builtin packages, two-package ambiguity), out-arg identity rules | `registry.go` resolve + `check.go` checkCall | mostly ported; out-arg pre-existence check pending |
| `declarations.go` Visible/External unique-or-prelude, QualifiedImport; `syntax/indexbuild.go` Decl.NotNull from `[notnull]` | `registry.go` | porting (NotNull capture + partial conflict) |
| `loader/libraries.go` merge ComponentBases by name across partial files | `registry.go` componentBases + mergedFields | porting |
| `replication.go` entityComponentAssignable (componentName + extends via bases) | `typemodel.go` entityAssignable | porting |

Deferred explicitly: V1 lowering/emit halves of bind files
(emit_lower, body_ir lowering, witness/alloc) belong to P6/P7.

## Phase A — foundation hardening (done 2026-12-27)

- [x] Lexer token-stream equiv vs V1 `LexHand`: golden fixtures in
      `internal/frontend/lexer/testdata/equiv/golden.json`
      (12 cases, generated from archived V1 then scaffolding
      removed), canonical comparison in `TestLexEquivGolden`.
- [x] Stock probes for parser supersets (`.agents/v2.5/probes.md`):
      event max one dot, no trailing comma in declaration params,
      decorators/fields/enum members require EOS, switch tuple
      subjects accepted. Parser tightened/speculative switch
      subject implemented from probe evidence; corpus still
      900/900 clean.
- [x] `NormalizePath` edge table (abs, `//`, `..` clamping).
- [x] Archguard: ban `map[string][]any` forms; 800-line cap for
      frontend/sema with ratchet allowlist for the two pre-existing
      sema files (split in Phase C below).
- [x] `dialect.Descriptor.Validate()` pure structural rules + tests.
      Descriptor *data* loading and pin enforcement remain Phase E.

## Phase C debt
- Split `sema/check.go` (1362 at the P5.0.4 gate) and
  `sema/registry.go` (1226) below the 800-line cap and remove
  their archguard ratchet entries. This is a prerequisite for
  Phase E (no further checker growth in monolith files).

## Deferred (later phases)
- EditorGen snapshot semantics beyond header parse (with registry).
- Diagnostic severity/phase per code from binary `ErrorCodeData`
  (DEBT-014; until extracted, frontend/sema rules default to Error
  and are documented provisional).
- Session/CLI: real argv handling, cache, parallel (P8).

## DEBT (2026-12-27) - thisEntity/globalEntity semantics
- Trạng thái: ĐÃ SỬA THEO USER (chưa validate oracle/corpus-targeted).
- Quyết định user: `thisEntity` và `globalEntity` là 2 entity singleton độc lập.
  - `thisEntity` = entity hiện tại (receiver của graph). Ví dụ server PVZFCC: `thisEntity<Player>` để check owner (`thisEntity == Owner`); client: `thisEntity == GetLocalPlayer()`.
  - `globalEntity` = entity global tạo từ đầu session, giữ component/static graph gắn Global Module.
  - Chúng KHÔNG phải `entity<Entity>` / `entity<Global>` và KHÔNG phải "entity có component Entity/Global".
- V2.5 hiện tại: `EntityRefExpr` typed ở AST; checker trả về builtin `entity` cho bare `thisEntity/globalEntity`; `thisEntity<T>/globalEntity<T>` retarget thành `entity<T>`.
- Cần validate lại: stock/oracle + corpus evidence (PVZ/Fish-It cases có dùng thisEntity/globalEntity và generic postfix), xác nhận type-display/wire/assignability expectations.
