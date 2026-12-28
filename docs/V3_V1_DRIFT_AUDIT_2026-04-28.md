# V3 vs V1 Drift Audit (Deep, code-read)

Date: 2026-04-28  
Branch: `v2.5`  
Scope: `compiler-v3/internal/**` vs `archived/compiler-v1/internal/**` (parity reference)  
Method: read-only code inspection via `read`/`glob` only (no shell). User forbade shell until P0/P1 fixes complete.

## 0) Evidence / honesty

### What was read in this audit pass (file-level)
V3 core (read):
- `compiler-v3/internal/session/session.go` (L1-L1219)
- `compiler-v3/internal/session/session_test.go` (L1-L894)
- `compiler-v3/internal/assembly/bundle.go` (L1-L173)
- `compiler-v3/internal/assembly/deps.go` (L1-L333)
- `compiler-v3/internal/assembly/manifest.go` (L1-L147)
- `compiler-v3/internal/assembly/json_export.go` (L1-L58)
- `compiler-v3/internal/assembly/metadata.go` (L1-L34)
- `compiler-v3/internal/assembly/*_test.go` (bundle/deps/manifest/metadata)
- `compiler-v3/internal/emit/emit.go` (L1-L128)
- `compiler-v3/internal/emit/graph.go` (L1-L320)
- `compiler-v3/internal/emit/expr.go` (L1-L442)
- `compiler-v3/internal/emit/call.go` (L1-L260)
- `compiler-v3/internal/emit/stmt.go` (L1-L360)
- `compiler-v3/internal/emit/types.go` (L1-L234)
- `compiler-v3/internal/emit/member.go` (L1-L260)
- `compiler-v3/internal/emit/member_assign.go` (L1-L260)
- `compiler-v3/internal/emit/assign.go` (L1-L260)
- `compiler-v3/internal/emit/storage.go` (L1-L220)
- `compiler-v3/internal/emit/literal.go` (L1-L220)
- `compiler-v3/internal/emit/operators.go` (L1-L220)
- `compiler-v3/internal/emit/assembly.go` (L1-L260)
- `compiler-v3/internal/lower/lower.go` (L1-L520)
- `compiler-v3/internal/lower/expr.go` (L1-L520)
- `compiler-v3/internal/lower/lower_test.go` (L1-L220)
- `compiler-v3/internal/ir/ir.go` (L1-L333)
- `compiler-v3/internal/ir/ir_test.go` (L1-L220)
- `compiler-v3/internal/alloc/alloc.go` (L1-L320)
- `compiler-v3/internal/alloc/alloc_test.go` (L1-L220)
- `compiler-v3/internal/contract/{diag,digest,doc,keys,span}.go`
- `compiler-v3/internal/dialect/{dialect,dialect_test,dialect_bench_test,doc}.go`
- `compiler-v3/internal/source/{snapshot,doc}.go`
- `compiler-v3/internal/toolchain/{generation,load,editor_snapshot,editor,pins,doc}.go`
- `compiler-v3/internal/validate/validate.go` (L1-L359)
- `compiler-v3/internal/wire/{wire,access,helpers,value}.go`
- `compiler-v3/internal/frontend/ast/{ast,decls,exprs,types}.go`
- `compiler-v3/internal/frontend/parser/{parser,parser_expr,parser_decl,parser_stmt,parser_type}.go`
- `compiler-v3/internal/frontend/lexer/{lexer,token}.go`
- `compiler-v3/internal/sema/{check,check_expr,check_call,check_binary,check_member,check_lit,ref,registry,registry_build,registry_resolve,typemodel,typemodel_assign,member_types,member_refs,alloc_adapter}.go`

V1 reference read:
- `archived/compiler-v1/internal/emit/{dependency,files,assembly,validate,links,tuple,profile,editorlink,bundle,aliases}.go` (glob/listed; deep-read: dependency/files/assembly/validate/links/tuple/profile/editorlink/bundle/aliases where needed)
- `archived/compiler-v1/internal/validate/validate.go` (L1-L564)
- `archived/compiler-v1/internal/bind/{graph,graphfile,emit_lower,binding_calls,builtin_bind,replication,listeners,element_enums,...}.go` (glob/listed; deep-read key files above)
- V1 bind graph/lowering key files: `graphfile.go` (L1-L731), `emit_lower.go` (L1-L301), `binding_calls.go` (L1-L234), `builtin_bind.go` (L1-L60), `replication.go` (L1-L249), `listeners.go` (L1-L38), `element_enums.go` (L1-L109)

### What was NOT fully read line-by-line
- Not every line of all 98 V3 `.go` files was read in this pass. Not read in full: many `sema/*_test.go`, some `frontend/parser` recovery edge paths not exercised by read slices, all `emit/*_test.go`, all `wire/*_test.go`, all `toolchain/*_test.go`, and many V1 bind files (`bindings.go`, `body_ir.go`, `collection_ir.go`, `control.go`, `binding.go`, `binding_types.go`, `operators.go`, `project_calls.go`, `source_types.go`, `type_model.go`, `typid.go`, `vector_expr.go`, etc.).
- Therefore: conclusions are **high-confidence for audited stages** (session/manifest/deps/assembly/emit/lower/sema core/validate/wire/IR/alloc/toolchain/frontend core) and **explicitly marked as partial** where V1 counterpart was not opened.

### Runtime evidence constraint
- No shell commands run in this pass (user hard constraint). No new `go test`/`go vet` output can be provided now.
- Last known local commits (from previous pass context): `a17fad6`, `6efdafd`, `6b50984`, `e3f8082`, `5004d35`, `df29d33`, `b1e5cb1`, `1b33178`, `0e7db12`.

## 1) Executive verdict

**V3 is not V1-parity complete. Previous fixes were real but local/patch-level, not the required model-level big bang.**

Main structural drift (still present):
1. **P0-A / dependency-manifest model drift (BIG BANG needed):** V3 builds ScriptDepend/refs by session heuristics (`session.collectProjectScriptDeps/collectRefScriptDeps/collectRefDepSupplement` + `assembly.CollectGraphDeps`) over names/stems/IDs. V1 builds a typed dependency index from emitted assemblies + editor snapshot + bind facts, then computes graph rows by role-aware wire walk and owner/event/property/component/enum validation.
2. **P0-B / assembly `.fccb` parity drift (BIG BANG needed):** V3 emits minimal shapes (enum/component/event/alias-ish) with missing V1 field semantics (event args, component bases/defaults/readonly/attrs full parity, tuple/alias/type/funcpoint behavior, derived/type-operand plans, etc.). V1 emits field-level stock-shaped declarations.
3. **P0-C / element-enum fact model incomplete:** V3 records element-enum values in sema (`member_refs.go`) and forwards to manifest; this is directionally right but not V1 fact-table/role-complete and not proven parity-complete.
4. **P1-A / tuple full-context incomplete:** V3 parser+sema+emit support unnamed contextual tuple and default fill; but full V1 context matrix/call/return/nested/default/init/assignment parity not proven.
5. **P1-B / platform enforcement incomplete:** V3 checks only selected points (`sema.checkSymbolPlatform` for resolved call symbol, `checkEventListenerPlatform`). V1 checks platform across bind/call/listener/builtin/property/replication/API paths (`checkPlatform`).
6. **P1-C / validator parity missing (BIG BANG needed):** V3 validate is structural only (manifest shape, blob existence/decode, graph IDs, key presence). V1 validate is semantic/deep (unknown fields policy, assembly symbol tables, owner/prop ownership, script depend IDs exist, graph signature/caller/value rules, cross-graph links, force-export constraints).

V3 has real architectural advantages (typed IR, separated phases, immutable source snapshot, typed diagnostics, no shell in core packages), but parity-critical semantics were moved into ad-hoc session heuristics.

## 2) Stage-by-stage comparison

## 2.1 Contract / diagnostics / span / digest (V3) vs V1 utility/diag style

### V3
- Files: `compiler-v3/internal/contract/{diag.go,span.go,digest.go,keys.go,doc.go}`
- `diag.go`: typed `Diagnostic{Severity,Code,Message,Primary,Related,Hints}` + `Bag` dedupe by structured key (`L15-L98`, `L100-L156`). Good: no string parsing back.
- `span.go`: typed file/span.
- `digest.go`: SHA-256 helpers.
- `keys.go`: deterministic key sorting.

### V1
- V1 uses simpler error/diag patterns spread across packages (not a single typed diag bag contract as in V3).

### Drift / assessment
- **V3 better (architecture):** diagnostics are typed and dedupable (`diag.go`), supports clean session collection.
- **Risk:** message text still matters for some parity (`Error_CallNonServerMetaWithServer:<name>` in sema/check.go L282-L309) — must remain V1-compatible where stock/comparator expects code/text shape.
- **No P0 parity bug found here.**

## 2.2 Source snapshot

### V3
- `source/snapshot.go` L15-L83: `ReadSnapshot` reads all inputs once, stores immutable `File{ID,Path,Bytes,Hash}`; stable by path/name; rejects duplicates (`"duplicate source path"`); supports dirs.
- `doc.go` states single-read invariant.

### V1
- V1 had file loading in older flow (less centralized typed snapshot object in this form).

### Assessment
- **V3 better and aligned with AGENTS single-read rule.** This is good.
- Minor parity-sensitive note: path normalization/identity must match downstream display/path rules (see P1-C).

## 2.3 Toolchain / generation / editor / mirror / pins

### V3
- `toolchain/generation.go`: immutable `Generation` with `Editor`, `Mirror`, `Pins`, `ReleaseDir`, feature flags; floor/descriptor accessors.
- `toolchain/load.go`:
  - Loads `BuiltinSymbol.json`, `UGCMetaTypeMap.bytes`, editor snapshot.
  - Loads mirror enums/components/types from release `.fcc` files (`LoadMirror`, L120-L214).
  - Mirror enum values are per-file (`EnumsByFile`) and also first-name map (`EnumsByName`) with conflict deletion (`L168-L205`), avoiding wrong cross-library collision.
  - Derives element-enum value type by marker `@EnumValueType=` and maps to mirror ID (`resolveElementType`, L218-L260).
- `toolchain/editor_snapshot.go` / `editor.go`: editor declarations/layout/profile/reserved IDs.
- `toolchain/pins.go`: pins + digest checks.

### V1
- V1 used loader/editor/builtin symbol data directly in bind/emit; mirror/descriptor handling spread across bind/loader/dialect.

### Drift / assessment
- **V3 better:** clear immutable generation object and per-file mirror enum map (fixes same-name collision class).
- **Drift risk:** V3 mirror currently selected by generation release; session also passes mirror pin to validator when set (commit `e3f8082`), but OB56 mirror pin not set by default to avoid real release break (known compromise).
- **Potential parity gap:** V1 bind/editor/builtin symbol resolution has more nuanced API/property/enum lookup surfaces; V3 sema/emit use selected subsets (`CallablesByName`, `Editor*` maps). Needs parity audit by use-case.

## 2.4 Dialect / wire

### V3
- `dialect/dialect.go`: descriptor registry, implicit enum lookup (`LookupImplicitEnum`), built-in descriptors/pins. Pure typed.
- `wire/wire.go/access.go/helpers.go/value.go`: typed message/value wrappers (`Msg`, set/get helpers, var value constructors, field IDs). No shell/IO.

### V1
- V1 had `compwire` + binding/lowering helpers intertwined.

### Assessment
- **V3 better:** wire isolated and typed.
- **Parity risk:** any missing field-id helper or wrong helper semantics becomes emit parity bug (see assembly emitter).

## 2.5 Frontend (lexer/parser/AST)

### V3
- AST typed (`frontend/ast/*.go`): explicit node kinds for decl/stmt/expr/types.
- Parser (`parser*.go`) recursive descent, lookahead/speculative parsing, diagnostics with spans; supports tuple type/literal, unnamed tuple literal `{Field=...}` (`parser_expr.go` around L360-L420), generics, graph/listen forms etc.
- Lexer (`lexer/lexer.go`, `token.go`) tokenizes keywords/literals/operators.

### V1
- V1 syntax package/parser with different structure (`internal/syntax`/parser equivalent historically); behavior was the reference.

### Drift / assessment
- **V3 better:** typed AST, no regex parse-back.
- **Known fixed P1:** unnamed tuple literal parsing added.
- **Open P1-A:** need full matrix vs V1/GRAMMAR for tuple literals in all contexts (return/call/nested/default/field init/ternary/collection etc.), and anonymous/typed tuple coercion rules.
- **Potential drift:** parser recovery may differ from V1 (acceptable only if diagnostics equivalent enough and accepted constructs same).

## 2.6 Sema (registry/typecheck/facts)

### V3 files
- Registry/build/resolve: `registry.go`, `registry_build.go`, `registry_resolve.go`
- Type model/assign: `typemodel.go`, `typemodel_assign.go`, `member_types.go`
- Checkers: `check.go`, `check_expr.go`, `check_call.go`, `check_binary.go`, `check_member.go`, `check_lit.go`, `ref.go`
- Facts: `member_refs.go` (element-enum value facts), `check.go` records event refs
- Alloc adapter: `alloc_adapter.go`

### What V3 does
- Builds index from mirror/editor/libs/project.
- Resolves types/calls/members; checks assignability.
- Records event listener refs (`check.go` L235-L309): `checkEventListenerPlatform` compares graph platform and event decl platform.
- Records call symbol platform (`checkSymbolPlatform`, L282-L309) for resolved symbol calls (`check_call.go` L66-L90).
- Tuple literal contextual binding (`check_lit.go` L430-L520): binds unnamed tuple only when expected is tuple; checks field count/unknown/duplicate; assigns by expected field type.
- Element enum values recorded by resolved enum member with element type (`member_refs.go`).

### V1 equivalent
- V1 bind/semantics spread across `bind/*` (type model, declaration registry, call binding, listeners, replication/property checks, element enums, builtin bind etc.), with `graphfile`/`body_ir`/`emit_lower` doing bind+lower in same zone.

### Drift / assessment
- **V3 better:** clearer separation (sema vs lower vs emit), typed symbol IDs/tiers.
- **P1-B drift (major):** platform checks only at two sema points. Missing V1-equivalent checks in:
  - builtin API/platform selection (`bind/builtin_bind.go`, call candidate selection)
  - listener binding path (`bind/listeners.go` had `checkPlatform` when source event sig resolved and when builtin selected)
  - property replication/editor/builtin property access (`replication.go` L87-L127)
  - any emit/lower point that V1 guarded via bound facts.
- **P0-C drift:** element-enum fact source is sema-time member ref only. V1 used bind facts collection (`alloc.Facts.Elements`) with graph-level fact merge and validated during manifest row build.
- **P1-A drift:** tuple checking exists but is not proven complete for all V1 assignment/call/return contexts and nested/alias/default behavior.
- **Potential drift:** sema call resolution may accept/reject differently from V1 candidate scoring (`bind/binding_calls.go` has candidate matching/overload/default arg behavior).

## 2.7 Alloc

### V3
- `alloc/alloc.go`: deterministic allocator with seed/floor/reserved; typed spaces; `Alloc`/`AllocDerived`/`Facts`-like? (facts are separate in V3 sema/member_refs currently). Tests exist.

### V1
- `alloc` also deterministic; bind/emit integrated facts and derived type IDs tightly.

### Assessment
- **V3 better:** isolated pure allocator.
- **Drift risk:** V3 session/sema/emit must use same keying as V1 where ID stability matters. Derived type IDs / type operand plans are not obviously modeled as V1 (`emit/dependency.go` expects derived plans usage; V1 bind tracked `UsedDerived/TypeOperands`).

## 2.8 Lower (V3) vs V1 bind+lower mixed

### V3
- `lower/lower.go`, `lower/expr.go`: converts checked AST to typed IR (`ir.Graph`). Handles functions/events/listeners/blocks/statements/exprs.
- Stores type info and symbol refs in IR nodes.

### V1
- V1 `bind/graphfile.go` performed binding and produced bound graph; lowering happened later (`LowerGraphFile`) but in same bind package with shared GraphCtx (`emit_lower.go`, `body_ir.go`, etc.). Facts (`Events/Properties/Enums/Components/Elements`) collected during bind/lower.

### Assessment
- **V3 better architecture:** real separation (sema -> lower -> emit).
- **Parity risk:** lowering/binding semantics may diverge because V1 logic is spread across many bind files not fully ported/audited. Need parity tests around control-flow, calls, selectors, indexing, literals, implicit conversions, event listener bodies, out params, anon funcs, vector/component access.
- **Missing fact plumbing:** lower currently does not emit bind facts needed by V1-style dependency rows except sema element refs and ref collector.

## 2.9 IR

### V3
- `ir/ir.go`: typed graph IR (`Graph`, `Func`, `Param`, `EventListener`, statements/exprs) with spans and typed fields.

### V1
- V1 had `internal/ir` too but bind-owned structures and wire lowering were tightly coupled.

### Assessment
- **V3 better:** explicit typed IR.
- **Risk:** IR must carry enough info for emit parity (positions, raw IDs, source types, default/nullability, out/upvalue, etc.). Any missing field forces emit heuristics.

## 2.10 Emit (graph/expr/call/stmt/types/assembly)

### V3 graph emission
- `emit/graph.go`: emits graph msg (id/name/declare/variables/functions/rules/listeners). Uses alloc IDs and type IDs; field defaults via `defaultValue`/`literalWireValue`; params encoded.
- `emit/expr.go`: emits literals/calls/operators/member access/index etc. includes unnamed tuple literal emission with expected tuple field defaults (`L384-L442`) and named/positional tuple handling.
- `emit/call.go`: emits direct/indirect/local/builtin/project calls.
- `emit/stmt.go`: emits blocks/control flow/assign/def local/return.
- `emit/types.go`: type ID resolution helpers.
- `emit/member*.go`, `assign*.go`, `storage.go`, `literal.go`, `operators.go`: support pieces.

### V1 equivalent
- V1 lowering/emission was mostly in `bind/graphfile.go` + `bind/emit_lower.go` + `bind/body_ir.go` + `bind/*` and `emit/assembly.go`/`dependency.go` for assembly/manifest. Graph wire shape logic lived in bind lower functions (`LowerGraphFile`, `LowerOperand`, `lowerCall`, etc.).

### Assessment
- **V3 better:** emit is separated package; easier to test.
- **Drift risks:**
  - Opcode/operand shapes must match V1 exactly (many V1 special cases in `emit_lower.go`/`graphfile.go` not line-audited against V3).
  - Tuple default fill in V3 is only when expected tuple type is known (`expr.go` L384-L442). Need to confirm V1 behavior for all tuple contexts.
  - Call argument/receiver/out/default handling parity not fully audited.
  - Graph/function/listener metadata (`declare` value, upvalue/param/outType, return type IDs) need field-level parity checks.

### V3 assembly emitter (`emit/assembly.go`) — major P0-B drift
V3 currently emits:
- event: `EventMetaDeclare(id,name)` only (`L96-L109`)
- component: `TypeMetaDeclare(id,name,base[164])`, fields basic type/id/name/attributes only when typeID known (`L110-L170`)
- enum: type+enum msg + values (`L171-L230`)
- alias: only `domainAlias`/name+type (`L231-L260`)

Missing vs V1 (`archived/compiler-v1/internal/emit/assembly.go`):
- Event args (`ArgsType`, `ArgsName`) and full event shape.
- Component bases from source/builtin relations (`componentBase`), derived plans/type operands, default value messages, readonly attr parity, prop type resolution through source alias/type context.
- Tuple declaration emission (`emitTupleDeclaration`), tuple layout/prop defaults/derived IDs.
- Enum carrier validation/DecodeEnumValues parity and robust erroring.
- Alias full behavior (`aliasDecl`, meta/type structure).
- `type` declarations (`Error_IdentifierUndefined` path in V1), funcpoint stock behavior.
- Tracking used derived IDs / type operands for manifest/index.

**Verdict:** P0-B not done. Needs big-bang rewrite by decl-kind table.

## 2.11 Assembly bundle/manifest/deps (V3) vs V1 emit/dependency+files

### V3
- `assembly/bundle.go`: `Materialize` sorts paths, rejects duplicates, marshals manifest deterministically (`L44-L92`). `WriteBundle` stages temp+atomic swap+unique backup (`.old-<n>`) (`L95-L173`) — fixes delete-old risk.
- `assembly/deps.go`: graph dep scan from lowered graph msg (`CollectGraphDeps`) scanning Int64/VarDef IDs against known maps; ignores local func slots except caller opcodes; wildcard for unknown callee (`L21-L146`). Also `collectTypeIDs` scans all int64 values (`L171-L205`).
- `assembly/manifest.go`: manifest struct/JSON marshal.
- `assembly/json_export.go`: graph JSON export.
- `session/session.go` owns dependency row construction (see 2.12).

### V1
- `emit/dependency.go`:
  - Builds dependency index from assemblies (`buildDependencyIndex`) including type/enum/event/prop/component owner tables and property-name binding validation (`L58-L168`).
  - Computes graph row from graph msg + facts + index (`graphRow`, L170-L318): validates required property/event IDs, resolves owner/enum/event/component references to declaring script path, merges `facts` (Properties/Enums/Events/Components/Elements), produces `DependencyRow{Scripts,ComponentItems,PartialPropItems,EnumItems,EventItems}`.
  - `merge*ID` validates membership in index.
- `emit/files.go`: `MaterializeFiles` builds index, validates property rows, validates graph links, then emits bundle files and manifest; rejects unresolved diagnostics/empty graph inventory.

### Drift / assessment (critical)
- **V3 good local fixes:** duplicate output guard; atomic write; no fixed `.old` deletion.
- **V3 bad structural drift:** deps are inferred from wire IDs with broad heuristics, not from declaration ownership/facts.
  - `collectRefDepSupplement` (`session.go` L642-L713) adds any known component/event/enum/type ID seen anywhere in graph wire as dependency. This can over-add deps (false positives) and still miss owner-script semantics required by V1.
  - `CollectGraphDeps` (`assembly/deps.go`) adds any known type/component/enum ID encountered. No role distinction (type operand vs event ID vs property owner etc.) except minimal local-func param caller filter.
  - `collectProjectScriptDeps` (`session.go` L533-L640) scans refs and maps by module/display/stem heuristics; can mis-associate in complex module identity cases.
  - No owner->script mapping by `compPaths/eventPaths/enumPaths` from assembly declarations.
  - No `PartialPropItems`/component/event existence validation equivalent to V1 `mergeProp/mergeEvent/mergeComponent/mergeEnum`.
  - Graph row `Scripts` currently from ad-hoc ref collection, not from ID owners of actually referenced symbols.

**Verdict:** P0-A remains open. This is the main reason “fix passed case” but parity not trustworthy.

## 2.12 Session orchestration

### V3
`session/session.go` is the orchestrator and currently also owns too much semantic logic:
- loads generation (`L35-L84`)
- parses project/libs (`L86-L170`)
- sema+alloc+lower+emit graphs (`L170-L360`)
- emits assemblies (`L361-L430`)
- collects refs (`collectAllRefs`, `collectExprRefs`, etc. L430-L533)
- builds script deps (`collectProjectScriptDeps`, `collectRefScriptDeps`, `collectRefDepSupplement` L533-L760)
- builds manifest rows and graph ID maps (`L760-L930`)
- validates with `validate.Validate` (`L930-L980`)

### V1 equivalent
- V1 flow was split across bind/emit/validate with dependency index in emit and graph facts in bind. (Exact V1 session entry not opened in this pass.)

### Assessment
- **V3 better:** one visible pipeline.
- **V3 worse (current):** session violates intended boundaries by embedding dep/fact heuristics that belong to typed dependency/index phase.
- **Specific drift points:**
  - `graphDisplayPath` always returns `./Assets/<clean>` (`L300-L320` area) even when source not under Assets-like relation; V1 `displayPath` only prefixed when already `Assets/...`.
  - `displayBySource` built from all lowered project files (good fix for case 3) but keyed by `file.Source.Path`; cross-check key canonicalization still needed.
  - `collectProjectScriptDeps` maps modules by stem/path contains and may overmatch (`strings.Contains(graphDep.Module, "/"+stem)` style) — risky.
  - `supplementRefDeps` / `collectRefDepSupplement` scans all VarDef/Int64 values from wire and adds if ID exists in known sets (`L642-L713`), which reintroduces false-positive risk (type/value IDs can collide with event/enum IDs in bad maps) and is not role-aware.
  - Manifest ScriptDepend created for graph files only; component/event/enum ownership scripts are not represented as V1 index paths.

## 2.13 Validate

### V3
`validate/validate.go` L26-L359:
- checks required manifest fields exist and JSON types (`validateManifest`).
- checks duplicate module depend, object type of ScriptDepend/ElementEnumValueIDs/GraphID2Path/ForceExportScripts.
- checks every declared graph blob exists, decode `.fcg`, name/ID match (`checkGraphBlobs`).
- checks every assembly blob referenced by GraphID2Path exists and decode `.fccb`.
- checks unreferenced `.fcg/.fccb`.
- checks ScriptDepend/ForceExport keys exist in GraphID2Path.

### V1
`archived/compiler-v1/internal/validate/validate.go` L1-L564:
- `decodeAndCheckUnknown` for manifest/assemblies/graphs.
- Builds semantic indices: component owners, enum IDs, property owner/type, event/type/API tables, editor/component metadata, alias table.
- Validates component/enum/event/resource/alias declarations.
- Validates ScriptDepend ID rows are known and prop owner IDs exist (`validateScriptDepend`).
- Validates graph signatures and function/listener structure (`validateGraphSignature`).
- Validates rule event refs and func graph refs against manifest and signatures (`validateRuleEventRefs`, `validateFuncGraphRefs`).
- Validates all FuncCallers/values/params for allowed roles and ID existence (`validateFuncCaller`, `validateValue`, `validateVarDef`, `validateFuncSignature`).
- Validates cross-graph links and property ownership (`ensureLinkEdge`, component/prop checks).

### Drift / assessment
- **Critical P1-C/P0 support gap:** V3 validator cannot catch most semantic manifest/graph drift. It can pass structurally malformed-but-well-formed-wire bundles that V1 would reject.
- Need a big-bang validator upgrade (can be staged but must be model-based), at least for: known IDs in ScriptDepend, prop-owner consistency, event IDs existence, function graph ref validity, caller op/role basic invariants, unknown field policy where schema requires.

## 2.14 Tests

### V3 tests present (from glob earlier)
- `session/session_test.go`, `assembly/*_test.go`, `alloc/alloc_test.go`, `lower/lower_test.go`, `ir/ir_test.go`, `dialect/dialect_test.go`, `toolchain/*_test.go`, `wire/*_test.go`, `frontend/parser/*_test.go`, `sema/*_test.go`, etc.

### Observed issues
- `session/session_test.go` contains env-gated tests with hardcoded real path (`D:\Craftland Projects\PlantsVsZombiesFCC\Temp\UGCLanguage\editorGen`) around older cases. New tests must not copy this pattern.
- Added runnable local tests for case 3 / tuple / element-enum are directionally good but coverage is still thin (not full matrix, not false-positive negative cases for all dep classes, not platform full matrix, not assembly field-level parity).

### V1
- V1 had corpus/oracle/parity infrastructure and many bind/emit tests.

### Assessment
- **V3 weaker parity confidence currently** (no shell evidence in this pass, and coverage not matrix-complete).
- Must add core/edge/false-positive for every remaining P0/P1 fix.

## 3) "Có làm đúng không?" by reported P0/P1

| Item | Current status | Correct? | Why |
|---|---|---:|---|
| P0 graph/blob ID mismatch | Fixed by `assembly.GraphID` + `EmitProjectWithGraphIDs` | Mostly yes | Same display-path ID rule used in manifest and graph emission (`session.go` L223-L275; `assembly/deps.go` L305-L333). Still depends on canonical display-path rule matching V1. |
| P0 case 3 event decl in `.fcc` + graph listener => missing `.fccb`/deps | Partially fixed | Partly | `.fccb` emitted for header decl files (`session.go` L361-L430, `emit/assembly.go`); manifest includes those script paths; `displayBySource` includes non-graph project files (`session.go` L206-L260). But dep/fact model still heuristic, not V1-complete. |
| P0 missing assembly/ScriptDepend closure | Not fully fixed | No (not parity-complete) | Uses heuristic ID scans and stem/path mapping, not V1 dependency index/owner resolution. |
| P0 int64-literal false-positive deps | Narrow fix only | Partly | Guard for `ValueCase == wire.VarValueFieldInt64Value` in `CollectGraphDeps` (`assembly/deps.go` L83-L110) avoids some prop-ID-as-event/enum/component misclass. But broad int64 scan still role-unaware and can still misclassify in other cases. |
| P0 duplicate `<output>.old` deletion risk | Fixed | Yes | Unique backup name + atomic staged write (`assembly/bundle.go` L95-L173). |
| P0 duplicate input path across roots fail-loud | Fixed | Mostly yes | Snapshot rejects duplicates by cleaned path (`source/snapshot.go` L35-L83). Need to confirm same rule for display collisions across different source roots after normalization. |
| P1 tuple unnamed literal / type inference | Partially fixed | Partly | Parser+sema+emit support contextual unnamed tuple (`parser_expr.go` L360-L420, `sema/check_lit.go` L430-L520, `emit/expr.go` L384-L442). Full context matrix unproven. |
| P1 platform server/client checks | Partially fixed | No (incomplete) | Only symbol call and event-listener checks in sema. Missing V1-wide enforcement points. |
| P1 missing `.fccb` emission for event decl case | Fixed symptom | Partly | Assembly file emitted; content/field parity still incomplete. |
| P1 comparator/manifest robustness | Partially fixed | Partly | Duplicate output rejection, staged write, order-insensitive some graph collections in parity, pin check hook. But semantic validator still shallow. |

## 4) V3 có hơn V1 ở đâu (thật sự)

- **Architecture/maintainability:** tách phase rõ (`source/frontend/sema/ir/lower/emit/assembly/validate/session`) thay vì bind+lower+emit trộn mạnh như V1.
- **Typed diagnostics:** `contract.Bag` structured dedupe.
- **Single-read snapshot:** rõ và enforce được.
- **Typed wire/IR/AST:** giảm stringly bugs.
- **Safer bundle write:** staged temp + atomic swap + unique backup.
- **Mirror enum collision handling:** per-file map (`EnumsByFile`) tránh cross-library same-name pollution.
- **Testability:** dễ viết unit/local fixtures hơn V1 monolith.

## 5) V3 kém/đang thua V1 ở đâu (parity-critical)

- **Thiếu fact/index model của V1 cho deps/manifest** (lớn nhất).
- **Thiếu assembly field-level parity**.
- **Thiếu semantic validator depth**.
- **Thiếu platform enforcement coverage**.
- **Tuple support chưa matrix-complete**.
- **Một số logic parity nằm sai layer** (session heuristic thay vì typed facts/index).
- **Chưa có bằng chứng chạy mới** do shell bị cấm.

## 6) Big-bang plan (cụ thể, làm khi được code tiếp)

## P0-A (BIG BANG, ưu tiên 1): Dependency/Facts/Index/GraphRow

### Mục tiêu
Thay heuristic session bằng model V1-equivalent nhưng typed:

### Thiết kế đề xuất
- New package `compiler-v3/internal/facts` (hoặc `emit/facts`) với typed structs:
  - `GraphFacts{Events, Properties, Enums, Components, Elements, TypeOperands, UsedDerived}`.
  - ID types rõ ràng (`EventID`, `PropKey{Owner,Prop}`, `ComponentID`, `EnumID`, `ElementEnumValueKey`).
- Sema/lower/emit ghi facts tại điểm bind/emit thật (không scan mù):
  - event ref khi bind/listen/call event.
  - property ref khi bind property access/value.
  - component/enum/type operand khi resolve type operand.
  - element enum when implicit/member value resolved.
- New `assembly/index.go` (hoặc `emit/dependency_index.go`): build index from emitted assembly msgs + editor snapshot.
  - tables: `compPaths`, `enumPaths`, `eventPaths`, `props`, `propertyNames`, `typeIDs`...
  - validate property name binding conflicts like V1.
- New `assembly/graphrow.go`: role-aware walk graph msg.
  - recognize FuncCaller op roles (param role table from schema/opcodes).
  - collect IDs by role; merge facts; resolve owner script path via index.
  - emit `DependencyRow` only from proven refs.
- Session chỉ orchestrate:
  - parse/check/lower/emit
  - build index from assemblies
  - compute rows from graph msg+facts
  - build manifest
  - validate

### Delete old paths (same increment)
- Remove/replace `collectProjectScriptDeps`, `collectRefScriptDeps`, `collectRefDepSupplement`, `CollectGraphDeps` broad scan.
- Keep only typed row/index code.

### Tests
- core: case-3 event decl in `.fcc` listened by graph => `.fccb` + ScriptDepend script path + GraphID2Path.
- edge: imported module same stem different path; same enum name different modules; literal int64 must not create event/component dep.
- false-positive: graph with int literals / unrelated IDs / no refs => no extra ScriptDepend entries.

## P0-B (BIG BANG, ưu tiên 1 cùng cụm): Assembly emitter parity

### Thiết kế
- Rewrite `emit/assembly.go` by decl kind table mirroring V1:
  - enum: carrier decode/validate, item values, type+enum wire.
  - tuple: layout/props/defaults/derived type.
  - component: bases, prop attrs readonly, default value, source/builtin type resolution.
  - event: args type+name.
  - alias: proper alias declaration shape.
  - type/funcpoint: V1-compatible behavior (including intentional no-op/diagnostic cases).
- Emit deterministic order but preserve required fields.
- Add typed helper for type resolution/default encoding reused by graph+assembly.

### Tests
- golden/structural tests by schema field presence for each decl kind.
- false-positive: funcpoint/unsupported decl should not emit wrong runtime decl.

## P0-C: Element-enum facts
- Move/confirm source of truth to fact recording at bind/lower/resolve points with element-type metadata.
- Ensure manifest `ElementEnumValueIDs` comes from graph facts/index merge, not ad-hoc list only.
- Tests: explicit element enum member use; no record on non-element enum; dedupe.

## P1-A: Tuple full-context
- Propagate expected type through all contexts (call args, return, assignment, var init, composite nested).
- Support named/unnamed forms per grammar; reject unknown/dup/missing required where V1 rejects.
- Ensure default fill rules are V1-equivalent.
- Tests core/edge/false-positive.

## P1-B: Platform full enforcement
- Add platform metadata to resolved symbols/call targets/builtin/property/replication.
- Central check function reused by sema/lower/bind points.
- Enforce at V1-equivalent points: listener binding, call candidate selection/invoke, property read/write, builtin/editor API use, replication ops.
- Keep `EnforcePlatform` generation feature gate.

## P1-C: Canonical path/ID + validator parity
- One canonical function for source->display->graphID->blob name->manifest keys.
- Validator upgrade (big bang): unknown fields policy, ID existence, owner-prop consistency, event/property/component refs, graph signature/call graph refs, ScriptDepend keys/IDs sanity, cross-graph link checks.
- Tests: malformed manifest/unknown field/wrong owner/invalid graph ref rejected.

## 7) Recommended execution order (when coding allowed)

1. **P0-A facts/index/row** (replace heuristics).  
2. **P0-B assembly parity** (needed for index correctness).  
3. **P0-C element-enum via facts**.  
4. **P1-C validator + path canonicalization**.  
5. **P1-A tuple matrix**.  
6. **P1-B platform full points**.  
7. Run evidence (when shell allowed): `go test ./compiler-v3/... -count=1`, `go vet ./compiler-v3/...`, targeted real-project/corpus checks.

## 8) Minimal "definition of done" for P0/P1

- No session dep heuristic based on raw int64 scans or stem-only association for ScriptDepend correctness.
- Assembly `.fccb` field-level parity for supported decl kinds used by corpus/projects.
- Manifest rows come from index+facts; validator catches semantic mismatch classes V1 catches for same scope.
- Tuple/platform behaviors covered by core/edge/false-positive tests.
- All claims backed by fresh command output (after shell ban lifted).

## 9) File/LOC index (quick jump)

V3 key drift points:
- `compiler-v3/internal/session/session.go`: L206-L360 (display/path/graph mapping), L430-L760 (ref/deps heuristics), L760-L980 (manifest build/validate call).
- `compiler-v3/internal/assembly/deps.go`: L21-L146 (role-unaware graph scan), L171-L205 (all int64 type scan), L305-L333 (GraphID).
- `compiler-v3/internal/assembly/manifest.go`: L15-L147.
- `compiler-v3/internal/assembly/bundle.go`: L44-L173.
- `compiler-v3/internal/emit/assembly.go`: L47-L260 (minimal emitter).
- `compiler-v3/internal/validate/validate.go`: L26-L359 (structural only).
- `compiler-v3/internal/sema/check.go`: L235-L309 (platform checks limited points).
- `compiler-v3/internal/sema/check_lit.go`: L430-L520 (tuple contextual binding).
- `compiler-v3/internal/sema/member_refs.go`: L14-L120 (element enum fact record).
- `compiler-v3/internal/frontend/parser/parser_expr.go`: L360-L430 (unnamed tuple literal).

V1 parity anchors:
- `archived/compiler-v1/internal/emit/dependency.go`: L58-L318 (index + graphRow facts/role validation).
- `archived/compiler-v1/internal/emit/files.go`: L14-L78 (materialize validates deps/links then writes).
- `archived/compiler-v1/internal/emit/assembly.go`: L68-L284 (field-level assembly emission).
- `archived/compiler-v1/internal/validate/validate.go`: L105-L564 (semantic validation).
- `archived/compiler-v1/internal/bind/listeners.go`: L10-L38.
- `archived/compiler-v1/internal/bind/builtin_bind.go`: L20-L60.
- `archived/compiler-v1/internal/bind/replication.go`: L58-L249.
- `archived/compiler-v1/internal/bind/element_enums.go`: L25-L109.
- `archived/compiler-v1/internal/bind/graphfile.go`: L165-L731 (bind/lower graph + facts).
- `archived/compiler-v1/internal/bind/emit_lower.go`: L16-L301 (wire lowering).
- `archived/compiler-v1/internal/bind/binding_calls.go`: L12-L233 (call candidate/platform/arg matching).

## 10) Bottom line

- Câu trả lời trực tiếp: **chưa đọc hết 100% 98 file V3 line-by-line trong pass này**; đã đọc đủ các file lõi để kết luận drift kiến trúc.  
- Câu trả lời kỹ thuật: **V3 đã vá đúng một số symptom P0/P1, nhưng chưa đạt parity V1 vì model dependency/assembly/validator/platform/tuple còn lệch cấu trúc.**  
- Hướng đúng: **big-bang có kiểm soát theo A/B/C/D ở trên**, không tiếp tục vá heuristic trong `session.go`/`deps.go`.

## 11) Inventory Appendix (full V3 file inventory, audit status)

Legend: `READ` = read in this pass (whole file or substantial slices), `PARTIAL` = read partially/indirectly, `NOT READ` = not read line-by-line in this pass.

### 11.1 V3 non-test source files

| File | Status | Role / parity note |
|---|---|---|
| `compiler-v3/internal/alloc/alloc.go` | READ | Deterministic ID allocator; pure. Needs parity check vs V1 alloc keying/derived IDs. |
| `compiler-v3/internal/assembly/bundle.go` | READ | Materialize/write bundle; duplicate-output guard + atomic staged write fixed. |
| `compiler-v3/internal/assembly/deps.go` | READ | **P0-A drift hotspot**: role-unaware wire ID scan. |
| `compiler-v3/internal/assembly/json_export.go` | READ | Graph JSON export helper. |
| `compiler-v3/internal/assembly/manifest.go` | READ | Manifest schema/marshal. |
| `compiler-v3/internal/assembly/metadata.go` | READ | Metadata helper. |
| `compiler-v3/internal/contract/diag.go` | READ | Typed diagnostics bag. |
| `compiler-v3/internal/contract/digest.go` | READ | SHA-256 helpers. |
| `compiler-v3/internal/contract/doc.go` | READ | Package doc. |
| `compiler-v3/internal/contract/keys.go` | READ | Sorted key helpers. |
| `compiler-v3/internal/contract/span.go` | READ | Span/type IDs. |
| `compiler-v3/internal/dialect/dialect.go` | READ | Descriptor registry/implicit enum lookup. |
| `compiler-v3/internal/dialect/doc.go` | READ | Doc. |
| `compiler-v3/internal/emit/assembly.go` | READ | **P0-B drift hotspot**: minimal `.fccb` emitter. |
| `compiler-v3/internal/emit/assign.go` | READ | Assignment emission. |
| `compiler-v3/internal/emit/call.go` | READ | Call emission. |
| `compiler-v3/internal/emit/emit.go` | READ | Emit entry/result. |
| `compiler-v3/internal/emit/expr.go` | READ | Expr emission; tuple literal emission. |
| `compiler-v3/internal/emit/graph.go` | READ | Graph msg emission. |
| `compiler-v3/internal/emit/literal.go` | READ | Literal encoding. |
| `compiler-v3/internal/emit/member.go` | READ | Member access emission. |
| `compiler-v3/internal/emit/member_assign.go` | READ | Member assignment emission. |
| `compiler-v3/internal/emit/operators.go` | READ | Operator emission. |
| `compiler-v3/internal/emit/stmt.go` | READ | Statement emission. |
| `compiler-v3/internal/emit/storage.go` | READ | Storage/type defaults. |
| `compiler-v3/internal/emit/types.go` | READ | Type ID resolution. |
| `compiler-v3/internal/frontend/ast/ast.go` | READ | AST root/interfaces. |
| `compiler-v3/internal/frontend/ast/decls.go` | READ | Decl nodes. |
| `compiler-v3/internal/frontend/ast/exprs.go` | READ | Expr nodes. |
| `compiler-v3/internal/frontend/ast/stmts.go` | READ | Stmt nodes. |
| `compiler-v3/internal/frontend/ast/types.go` | READ | Type nodes. |
| `compiler-v3/internal/frontend/lexer/doc.go` | NOT READ | Lexer doc (low risk). |
| `compiler-v3/internal/frontend/lexer/lexer.go` | READ | Lexer implementation. |
| `compiler-v3/internal/frontend/lexer/token.go` | READ | Token kinds. |
| `compiler-v3/internal/frontend/parser/parser.go` | READ | Parser entry/core. |
| `compiler-v3/internal/frontend/parser/parser_decl.go` | READ | Decl parsing. |
| `compiler-v3/internal/frontend/parser/parser_expr.go` | READ | Expr parsing; unnamed tuple literal. |
| `compiler-v3/internal/frontend/parser/parser_stmt.go` | READ | Stmt parsing. |
| `compiler-v3/internal/frontend/parser/parser_type.go` | READ | Type parsing. |
| `compiler-v3/internal/ir/ir.go` | READ | Typed IR model. |
| `compiler-v3/internal/lower/expr.go` | READ | Lower expressions. |
| `compiler-v3/internal/lower/header.go` | NOT READ | Header/lowering helper; **not audited line-by-line**. |
| `compiler-v3/internal/lower/lower.go` | READ | Lower entry/graph/function lowering. |
| `compiler-v3/internal/parity/doc.go` | NOT READ | Parity package doc. |
| `compiler-v3/internal/parity/parity.go` | NOT READ | Parity comparator/runner logic; **important but not audited this pass**. |
| `compiler-v3/internal/sema/alloc_adapter.go` | READ | Sema->alloc adapter. |
| `compiler-v3/internal/sema/check.go` | READ | Main checker; partial platform checks. |
| `compiler-v3/internal/sema/check_binary.go` | READ | Binary op checks. |
| `compiler-v3/internal/sema/check_call.go` | READ | Call checks; call symbol platform hook. |
| `compiler-v3/internal/sema/check_expr.go` | READ | Expr checks. |
| `compiler-v3/internal/sema/check_lit.go` | READ | Literal checks; tuple contextual binding. |
| `compiler-v3/internal/sema/check_member.go` | READ | Member checks. |
| `compiler-v3/internal/sema/doc.go` | NOT READ | Doc. |
| `compiler-v3/internal/sema/member_refs.go` | READ | Element-enum fact recording. |
| `compiler-v3/internal/sema/member_types.go` | READ | Member type resolution. |
| `compiler-v3/internal/sema/ref.go` | READ | Ref collection. |
| `compiler-v3/internal/sema/registry.go` | READ | Registry model. |
| `compiler-v3/internal/sema/registry_build.go` | READ | Registry build. |
| `compiler-v3/internal/sema/registry_resolve.go` | READ | Registry resolve. |
| `compiler-v3/internal/sema/typemodel.go` | READ | Type model. |
| `compiler-v3/internal/sema/typemodel_assign.go` | READ | Assignability. |
| `compiler-v3/internal/session/session.go` | READ | **P0-A orchestration/heuristics hotspot**. |
| `compiler-v3/internal/source/doc.go` | READ | Doc. |
| `compiler-v3/internal/source/snapshot.go` | READ | Single-read snapshot. |
| `compiler-v3/internal/testkit/testkit.go` | NOT READ | Test helper; not audited. |
| `compiler-v3/internal/toolchain/doc.go` | READ | Doc. |
| `compiler-v3/internal/toolchain/editor.go` | READ | Editor decl model. |
| `compiler-v3/internal/toolchain/editor_snapshot.go` | READ | Editor snapshot parse. |
| `compiler-v3/internal/toolchain/generation.go` | READ | Generation object. |
| `compiler-v3/internal/toolchain/load.go` | READ | Load release/editor/mirror. |
| `compiler-v3/internal/toolchain/pins.go` | READ | Pins/digests. |
| `compiler-v3/internal/validate/validate.go` | READ | **P1-C structural-only validator**. |
| `compiler-v3/internal/wire/access.go` | READ | Wire accessors. |
| `compiler-v3/internal/wire/helpers.go` | READ | Wire helpers. |
| `compiler-v3/internal/wire/value.go` | READ | Wire values. |
| `compiler-v3/internal/wire/wire.go` | READ | Wire msg core. |

### 11.2 V3 test files (inventory)

| File | Status | Note |
|---|---|---|
| `compiler-v3/internal/alloc/alloc_bench_test.go` | NOT READ | Bench. |
| `compiler-v3/internal/alloc/alloc_test.go` | READ (partial/scan earlier) | Alloc behavior. |
| `compiler-v3/internal/archguard/archguard_test.go` | NOT READ | Architecture guard. |
| `compiler-v3/internal/assembly/bundle_test.go` | READ | Bundle tests. |
| `compiler-v3/internal/assembly/deps_test.go` | READ | Deps tests (needs more false-positive matrix). |
| `compiler-v3/internal/assembly/manifest_test.go` | READ | Manifest tests. |
| `compiler-v3/internal/assembly/metadata_test.go` | READ | Metadata test. |
| `compiler-v3/internal/contract/contract_test.go` | NOT READ | Contract tests. |
| `compiler-v3/internal/dialect/dialect_bench_test.go` | NOT READ | Bench. |
| `compiler-v3/internal/dialect/dialect_test.go` | READ | Dialect tests. |
| `compiler-v3/internal/emit/emit_bench_test.go` | NOT READ | Bench. |
| `compiler-v3/internal/emit/emit_corpus_test.go` | NOT READ | Corpus emit tests. |
| `compiler-v3/internal/emit/emit_test.go` | NOT READ | Emit unit tests; **needs audit for parity coverage**. |
| `compiler-v3/internal/emit/parity_test.go` | NOT READ | Emit parity tests. |
| `compiler-v3/internal/frontend/lexer/equiv_test.go` | NOT READ | Lexer equivalence. |
| `compiler-v3/internal/frontend/lexer/lexer_bench_test.go` | NOT READ | Bench. |
| `compiler-v3/internal/frontend/lexer/lexer_fuzz_test.go` | NOT READ | Fuzz. |
| `compiler-v3/internal/frontend/lexer/lexer_test.go` | NOT READ | Unit tests. |
| `compiler-v3/internal/frontend/parser/corpus_test.go` | NOT READ | Corpus parser. |
| `compiler-v3/internal/frontend/parser/parser_bench_test.go` | NOT READ | Bench. |
| `compiler-v3/internal/frontend/parser/parser_fuzz_test.go` | NOT READ | Fuzz. |
| `compiler-v3/internal/frontend/parser/parser_test.go` | NOT READ | Parser unit tests. |
| `compiler-v3/internal/ir/ir_test.go` | READ (partial) | IR tests. |
| `compiler-v3/internal/lower/lower_corpus_test.go` | NOT READ | Corpus lower. |
| `compiler-v3/internal/lower/lower_test.go` | READ (partial) | Lower tests. |
| `compiler-v3/internal/parity/parity_bench_test.go` | NOT READ | Bench. |
| `compiler-v3/internal/parity/parity_test.go` | NOT READ | Parity tests; **important, not audited**. |
| `compiler-v3/internal/sema/check_coverage_test.go` | NOT READ | Coverage-oriented tests. |
| `compiler-v3/internal/sema/check_more2_test.go` | NOT READ | Extra checks. |
| `compiler-v3/internal/sema/check_more_test.go` | NOT READ | Extra checks. |
| `compiler-v3/internal/sema/check_test.go` | NOT READ | Core sema checks. |
| `compiler-v3/internal/sema/drift_test.go` | NOT READ | Drift tests. |
| `compiler-v3/internal/sema/ref_test.go` | NOT READ | Ref tests. |
| `compiler-v3/internal/sema/sema_bench_test.go` | NOT READ | Bench. |
| `compiler-v3/internal/sema/sema_test.go` | NOT READ | Sema tests. |
| `compiler-v3/internal/session/session_test.go` | READ | Session tests; contains old env-gated hardcoded editorDir cases (must not replicate pattern). |
| `compiler-v3/internal/source/snapshot_bench_test.go` | NOT READ | Bench. |
| `compiler-v3/internal/source/snapshot_test.go` | NOT READ | Snapshot tests. |
| `compiler-v3/internal/toolchain/editor_test.go` | NOT READ | Toolchain tests. |
| `compiler-v3/internal/toolchain/load_test.go` | NOT READ | Toolchain tests. |
| `compiler-v3/internal/toolchain/pins_test.go` | NOT READ | Pin tests. |
| `compiler-v3/internal/toolchain/toolchain_test.go` | NOT READ | Toolchain tests. |
| `compiler-v3/internal/validate/validate_test.go` | NOT READ | Validator tests; **must expand for P1-C**. |
| `compiler-v3/internal/wire/access_sync_test.go` | NOT READ | Access sync test. |
| `compiler-v3/internal/wire/fuzz_test.go` | NOT READ | Fuzz. |
| `compiler-v3/internal/wire/wire_test.go` | NOT READ | Wire tests. |

### 11.3 V1 parity-anchor inventory (read status)

| File | Status | Why relevant |
|---|---|---|
| `archived/compiler-v1/internal/emit/dependency.go` | READ | Canonical dep/index/graph-row model. |
| `archived/compiler-v1/internal/emit/files.go` | READ | Materialize+validate order. |
| `archived/compiler-v1/internal/emit/assembly.go` | READ | Field-level `.fccb` parity anchor. |
| `archived/compiler-v1/internal/emit/validate.go` | NOT READ | Extra emit validation. |
| `archived/compiler-v1/internal/emit/links.go` | NOT READ | Graph link validation. |
| `archived/compiler-v1/internal/emit/tuple.go` | NOT READ | Tuple emit parity. |
| `archived/compiler-v1/internal/emit/profile.go` | NOT READ | Profile behavior. |
| `archived/compiler-v1/internal/emit/editorlink.go` | NOT READ | Editor link behavior. |
| `archived/compiler-v1/internal/emit/bundle.go` | NOT READ | Bundle shape parity. |
| `archived/compiler-v1/internal/emit/aliases.go` | NOT READ | Alias emit parity. |
| `archived/compiler-v1/internal/validate/validate.go` | READ | Deep semantic validator parity anchor. |
| `archived/compiler-v1/internal/bind/graphfile.go` | READ | Bind/lower graph + facts. |
| `archived/compiler-v1/internal/bind/emit_lower.go` | READ | Lowering parity anchor. |
| `archived/compiler-v1/internal/bind/binding_calls.go` | READ | Call binding/platform/arg rules. |
| `archived/compiler-v1/internal/bind/builtin_bind.go` | READ | Builtin/property/platform behavior. |
| `archived/compiler-v1/internal/bind/replication.go` | READ | Property/event/platform/replication rules. |
| `archived/compiler-v1/internal/bind/listeners.go` | READ | Listener binding/platform. |
| `archived/compiler-v1/internal/bind/element_enums.go` | READ | Implicit element enum resolution. |
| `archived/compiler-v1/internal/bind/*` (other files) | NOT READ | Many bind semantics still unaudited (body/control/operators/type model/tuple/project calls/etc.). |

### 11.4 What is still missing for "đủ chi tiết / đủ inventory"

To claim full inventory+drift audit, still need:
- Per-file line-by-line read notes for all V3 source/test files listed above (especially remaining test files not opened).
- V1 bind deep audit for files not read (`body_ir/control/collection_ir/operators/type_model/binding_types/bindings/project_calls/vector_expr/tuple_*` etc.) with line-level mapping.
- Executed test evidence (`go test ./compiler-v3/... -count=1`, `go vet ./compiler-v3/...`) and corpus/real-project parity output. **Blocked by user no-shell constraint (git-only exception).**

## 12) Feature parity matrix (explicit status)

Status legend:
- `OK` = implemented and locally reasoned matching V1 shape in audited code.
- `PARTIAL` = some path fixed/implemented but not V1-complete.
- `MISSING/DRIFT` = known mismatch or not modeled.
- `UNKNOWN` = not audited enough to claim.

| Feature / behavior | V1 anchor (read) | V3 location | Status | Evidence / drift |
|---|---|---|---|---|
| Input snapshot single-read | V1 loader flow (not fully re-read) | `source/snapshot.go` L15-L83 | OK | V3 reads once, immutable files, rejects duplicate path. |
| Graph ID from display path | V1 `bind/graphfile.go`/emit path rules | `assembly/deps.go` `GraphID` L305-L333; `session.go` L223-L275 | PARTIAL | Same hash concept; V3 `graphDisplayPath` always prefixes `./Assets/<clean>` (session.go) while V1 `displayPath` only prefixes when already `Assets/...`. Canonicalization not fully proven identical. |
| `.fcg` graph emission (vars/funcs/rules/listeners) | V1 `bind/graphfile.go` + `bind/emit_lower.go` | `emit/graph.go`, `emit/stmt.go`, `emit/expr.go`, `emit/call.go` | PARTIAL | Structure present; full opcode/field parity not line-mapped against V1 bind lower. |
| `.fccb` assembly emission | V1 `emit/assembly.go` L68-L284 | `emit/assembly.go` L47-L260 | DRIFT | V3 emits minimal decls only; missing event args, component bases/defaults/readonly/attrs full parity, tuple decls, alias full shape, type/funcpoint V1 behavior, derived/type operand tracking. |
| Event decl in header `.fcc` => `.fccb` + manifest dep (case 3) | V1 emit/files+dependency | `session.go` (emit assemblies/displayBySource/script dep supplement) | PARTIAL | Symptom fixed (runnable test added in prior pass), but dep ownership model still heuristic, not V1 index/facts. |
| ScriptDepend row computation | V1 `emit/dependency.go` `buildDependencyIndex`+`graphRow` L58-L318 | `session.go` L533-L930, `assembly/deps.go` L21-L205 | DRIFT (P0-A) | V3 uses name/stem/ID scans (`collect*ScriptDeps`, `CollectGraphDeps`, `collectRefDepSupplement`); V1 uses assembly index + facts + role-aware wire walk + owner validation. |
| Literal int64 misclassified as event/component dep | V1 role-aware row build | `assembly/deps.go` L83-L110 | PARTIAL | Guard for `VarValueFieldInt64Value` added; still role-unaware overall. |
| Property/enum/component/event ownership validation | V1 `dependency.go` mergeProp/mergeEvent/mergeComponent/mergeEnum | V3 none equivalent | MISSING/DRIFT | No owner-script resolution by ID; no missing-owner validation. |
| Element enum value IDs in manifest | V1 facts.Elements + graphRow | `sema/member_refs.go` L14-L120, `session.go` manifest build | PARTIAL (P0-C) | Recorded in sema and forwarded; not full V1 facts/index model; parity conditions unproven. |
| Tuple unnamed literal `{Field=...}` | V1 parser/bind/value path | `parser/parser_expr.go` ~L360-L430, `sema/check_lit.go` L430-L520, `emit/expr.go` L384-L442 | PARTIAL (P1-A) | Contextual binding/default fill works for covered cases; full matrix unproven. |
| Tuple decl assembly/layout/defaults | V1 `emit/tuple.go` L22-L225 | `emit/assembly.go` component/tuple handling minimal | DRIFT | V3 lacks V1 tuple assembly field/default/layout/derived emission. |
| Platform check event listener | V1 `bind/listeners.go` L10-L37 | `sema/check.go` L235-L281 | PARTIAL | Present for listener symbol lookup. |
| Platform check call symbol | V1 `bind/binding_calls.go` L184, replication/builtin paths | `sema/check_call.go` L66-L90 + `sema/check.go` L282-L309 | PARTIAL | Only selected resolved-symbol calls. |
| Platform check property/builtin/editor/replication/API | V1 `bind/builtin_bind.go`, `bind/replication.go`, graph bind | not found as equivalent | MISSING/DRIFT (P1-B) | No full V1 coverage. |
| Manifest validation depth | V1 `validate/validate.go` L105-L564 | `validate/validate.go` L26-L359 | DRIFT (P1-C) | V3 structural-only; V1 semantic (ID existence, owner/prop, signatures, call roles, links). |
| Graph cross-link validation | V1 `emit/links.go` L20-L73 | V3 no equivalent in session/validate | MISSING/DRIFT | V3 does not validate linked graph target/member/script-edge like V1. |
| ForceExport validation | V1 `validate/validate.go` | V3 checks key exists only | PARTIAL/DRIFT | No deep validation of force-export semantics. |
| Bundle write safety | V1 simple write path (`emit/files.go`) | `assembly/bundle.go` L95-L173 | OK / V3 better | Atomic staged write + unique backup; safer than V1 fixed .old replacement. |
| Duplicate output names | V1 no explicit same guard shown | `assembly/bundle.go` L44-L76 | OK / V3 better | Rejects duplicate normalized output names. |
| Duplicate input path roots | V1 loader behavior varies | `source/snapshot.go` L52-L76 | OK | Fails loud. |
| JSON export / metadata | V1 emit/bundle support | `assembly/json_export.go`, `assembly/metadata.go` | PARTIAL | Present; parity not audited deeply. |
| Parity comparator | V1 used oracle/stock compare differently | `parity/parity.go` L1-L524 | V3-specific tool | Canonicalizes IDs/order; graph top-level collections order-insensitive only (L406-L416). Useful but not a substitute for stock parity run evidence. |
| Parser/lexer feature coverage | V1 syntax/parser | frontend parser/lexer files | PARTIAL | Core read; tests not audited. |
| Type system / assignability | V1 bind type model | `sema/typemodel*.go`, `member_types.go` | PARTIAL | Typed model exists; full parity unproven. |
| Lowering control flow/calls/anon/returns | V1 bind/body_ir/control/graphfile | `lower/*.go` | PARTIAL | Implemented; not line-mapped to V1 bind lowering. |
| IR model | V1 ir + bind coupling | `ir/ir.go` | OK (design) | Typed and separated. |
| Toolchain/editor/mirror load | V1 loader/editor | `toolchain/*.go` | PARTIAL | Solid structure; parity of lookup/ID surfaces not fully proven. |
| Tests blocking P0/P1 claims | V1 corpus/oracle tests | `session_test.go` + package tests | PARTIAL | Some runnable guards added earlier; no fresh command output in this pass (shell forbidden). |

## 13) Test audit status (no-run, read-only)

### Confirmed existing relevant tests (by name/location)
- `compiler-v3/internal/session/session_test.go`: includes local guards for case 3 event-decl deps, tuple contextual, element-enum manifest end-to-end (from prior pass context) and older env-gated S002 tests with hardcoded editor path (risk pattern; not to copy).
- `compiler-v3/internal/assembly/deps_test.go`: dep scan tests (needs role/fact false-positive expansion).
- `compiler-v3/internal/assembly/bundle_test.go`: bundle/materialize/write behavior.
- `compiler-v3/internal/assembly/manifest_test.go`: manifest shape.
- `compiler-v3/internal/validate/validate_test.go`: exists but **not audited** in this pass.
- `compiler-v3/internal/emit/emit_test.go`, `emit_corpus_test.go`, `emit/parity_test.go`: exist but **not audited**.
- `compiler-v3/internal/parity/parity_test.go`: exists but **not audited**.
- `compiler-v3/internal/sema/*_test.go`: many exist but **not audited**.

### What is missing (test gaps for claimed P0/P1 parity)
- P0-A: graph-row/index tests proving ScriptDepend comes from owner IDs/roles, not raw int64 scans; false-positive tests for int literal/event/component collisions.
- P0-B: assembly field-level tests for event args, component bases/defaults/readonly, tuple decl, alias forms, type/funcpoint cases.
- P1-A: tuple matrix (call arg, return, nested, var init, field default/init, bad missing/extra/duplicate/unknown cases).
- P1-B: platform matrix (server->client, client->server, builtin, property replication, event listen, allowed same-platform) with expected V1 diag code.
- P1-C: validator rejects unknown IDs, bad owner/prop mapping, bad graph links, bad event refs, malformed force export.
- Full command evidence not available now: `go test ./compiler-v3/... -count=1`, `go vet ./compiler-v3/...` (shell forbidden except git).

## 14) Final honest status

- **Inventory đủ danh sách file:** có (Section 11).  
- **Audit line-by-line 100% mọi file:** chưa.  
- **Feature matrix chi tiết:** có bản matrix tường minh (Section 12) nhưng nhiều ô vẫn `PARTIAL/UNKNOWN/DRIFT` vì chưa đọc hết V1 bind + chưa có test/run evidence.  
- **P0/P1 đủ chưa:** chưa. Đặc biệt P0-A/P0-B/P1-C còn drift kiến trúc.  
- **Bị chặn bởi constraint:** không chạy được test/vet/corpus/real-project vì shell bị cấm (chỉ git được phép).

## 15) Function-level V1 anchor notes (continued pass)

This section records concrete V1 functions/behaviors read after the initial report, to support function-level parity mapping.

### 15.1 V1 bind/project_calls.go (L1-L210)
- `graphImport` resolves graph alias/import to target file+graph decl+graph ID; rejects shadowed alias, ambiguous imports, non-.fcg targets, parse-error targets.
- `bindGraphRef` returns `ScriptID`/`StaticScriptID` by graph import.
- `graphProjection` resolves instance/static projection.
- `projectSelector` parses `alias` or `<domainType>` selector form.
- `bindGraphField` resolves graph field access (local/imported graph or editor graph field), records selector/member positions, source type, external flag.
- `lowerGraphField/lowerGraphFieldWrite/fieldAddress/graphReceiver` lower graph field get/set with globalEntity default receiver; self-write uses local field key path.
- `propertyAssignmentMode` allows `=` and compound assignments only for numeric/bitwise-compatible scalar types.
- **V3 parity implication:** V3 must preserve graph field addressing/selector semantics and write-mode rules; not fully mapped in this pass.

### 15.2 V1 bind/operators.go (L1-L200)
- Binary op table includes compare/arithmetic/bitwise/logic (`binaryOperators`).
- `bindOperator` handles `!`, unary `-` (numeric/BigFloat only), parens, vector-op delegation, then binary.
- `bindBinaryOperatorMode` enforces: no string except `+` concat path; bitwise int-only; arithmetic numeric rules (`%` rejects BigFloat), BigFloat/float/Number promotion; compare rules (`== !=` loose, ordering requires orderable/numeric carrier); returns typed operator IR.
- `lowerOperator/lowerBinary` emit Not/Connect/Compare/Arithmetic/BitwiseCommon with pinned return type IDs.
- **V3 parity implication:** P1-A/P0 correctness depends on exact operator typing/positions/return carriers; V3 emit/sema need line-level mapping (not done).

### 15.3 V1 bind/control.go (L1-L233)
- `controlAST` normalizes if/while/for(index/range) syntax.
- `bindControlStatement` binds values, commits outputs, binds loop body.
- `bindControl` validates while condition, for-index (`int` var, index args, optional step literal inference), range (`key,value` types from collection).
- `bindBranches` binds if/else-if/else arms, commits condition outputs.
- `lowerBranches/lowerControl` emit ProcessCtlIf/While/ForIndex/ForRange with CodeBlock bodies and captured operands.
- `bindLoopBody` creates scope/loop depth and declares loop vars.
- **V3 parity implication:** loop var typing, step inference, output commit timing, invalid-branch handling must match V1.

### 15.4 V1 bind/collection_ir.go (L1-L269)
- Defines collection ABI for List/Map read/write (`CollectionAPIs`) and signature matching.
- `collectionConstructorFits` restricts List/Map constructor compatibility.
- `bindCollectionRead` handles tuple field/member path? (delegates to `bindTupleField` for `.member`) and index reads with key type check.
- `collectionAPIID` resolves intrinsic by signature then mirror fallback; fails closed on declared-shape mismatch.
- `bindIndexedUpdate` captures dynamic base/key into temp locals, computes compound op with `bindCompoundOperator`, rewrites to `=`.
- `lowerCollectionRead/lowerCollectionWrite/lowerMap` emit ABI calls/map literal.
- `lowerValueWrite` enforces assignment mode compatibility and emits SetLocalVarByIndex/SetSelfGraphProperty.
- **V3 parity implication:** indexed compound update capture, collection ABI signature checks, and map/list literal typing are high-risk parity surfaces.

### 15.5 V1 emit/links.go (L1-L73)
- `validateGraphLinks` validates graph-to-graph calls/field refs: target exists, script dependency edge exists (except self/external rules), external graph cannot appear as project inventory, function/member belongs to linked graph.
- **V3 gap:** no equivalent validator pass found (Section 12 row). P1-C big-bang should import this invariant.

### 15.6 V1 emit/validate.go (L1-L154)
- Validates builtin scalar pins, intrinsics collection APIs and vector Math APIs/signatures.
- Builds operand roles map (`OperandRolesFor`) with conflict/missing checks.
- **V3 status:** V3 has toolchain/load+pins checks but parity-equivalent intrinsic/operand-role validation not fully mapped.

### 15.7 V1 emit/tuple.go (L1-L225)
- Emits tuple declarations with field prop IDs/defaults/layout.
- Emits/records assembly generics and binds generic IDs/names.
- **V3 gap:** V3 assembly emitter lacks tuple declaration/generic binding parity.

### 15.8 V1 emit/aliases.go (L1-L43)
- Emits alias tree (`&` base / accept refs), recursive child alias nodes with stable IDs.
- **V3 gap:** V3 alias emission is ad-hoc/minimal.

### 15.9 V3 lower/header.go (read this pass)
- Lowers header decls (tuple/component/enum/define/funcpoint/alias/func header/event header/declare graph) to IR header decls and attaches SymbolID from sema.
- **Parity note:** structural lowering exists; must verify emitted assembly fields match V1 for each header kind.

### 15.10 V3 parity/parity.go + doc.go (read this pass)
- Canonical comparator alpha-renames ID-space values and sorts Graph top-level repeated message fields only (`schema == "Graph"`); preserves semantic order for statement/arg/list-like containers.
- **Note:** useful for tests but not stock-oracle evidence; also has known limitation for unseen-ID permutation in ordered packed lists.

### 15.11 V3 testkit/testkit.go (read this pass)
- Minimal hermetic mirror/std-lib fixture; pinned OB56 mirror digest constant.
- **Risk:** hermetic fixtures are good for unit tests but insufficient for full parity claim without corpus/real-project runs.

### 15.12 V1 bind/type_model.go (L1-L86)
- `isKnownType` accepts scalar carriers, object/entity, collections, tuple decls, aliases, nominal parents/assignable, enum element/scalar, declared enum.
- `scalarCarrier` walks enum element/scalar/nominal parent chain to scalar primitive.
- `nilCastDefault` returns scalar zero for scalar carrier else nil.
- `LoopIndexType` allows only int/float/Number.
- **V3 mapping:** V3 has `typemodel.go/typemodel_assign.go/member_types.go`; parity not line-mapped. Need to confirm same scalar/nil-cast/loop-index rules.

### 15.13 V1 bind/declarations.go (L1-L281)
- `DeclarationRegistry` indexes project+builtin+editor declarations/imports/members and resolves visibility (`Visible`, `QualifiedImport`, `External`, `EntriesFor`, `ProjectImports`).
- Handles local import path normalization and qualified declaration splitting.
- **V3 mapping:** V3 `sema/registry*.go` provides symbol resolution but is a different model; must verify same import visibility/ambiguity/prelude behavior as V1 for P0-A/P1-B.

### 15.14 V1 bind/binding_types.go (L1-L197)
- `bindCast` allows declaration-assignable, enum scalar/string cast, entity cast, enum accepts value, runtime cast target, tuple cast from object/List<object>, nil cast, editor enum cast, literal cast rules.
- `runtimeCastTarget` allows runtime-cast scalars/collections/function signatures/builtin same type/aliases/enum scalar/element.
- `callArgumentAssignable` applies assignment compatibility plus builtin generic collection/object special cases and tuple-as-List<object> param case.
- `entityCast`/`enumAssignableTo`/`operandAssignable` encode V1-specific acceptance.
- **V3 mapping:** V3 sema assign/cast/call checks need parity audit against these exact rules (P1-A/P0).

### 15.15 V1 bind/bindings.go (L1-L32)
- ID-space binding map with conflict rejection (`Bind`).
- **V3 mapping:** V3 uses typed IDs/alloc spaces differently; parity impact mainly in canonical comparison/manifest, not runtime semantics.

### 15.16 V1 bind/body_ir.go (L1-L176)
- Binds anonymous func bodies, commits output declarations, binds/lower blocks and statements.
- `bindStatement` handles local/assignment/self-modify/return/call/if-for-while/break-continue/func-point modify.
- `lowerStatement/lowerAssignment` dispatch to local/assign/call/return/control/jump.
- `omitReleaseCall` drops LogInfo/LogWarning/LogError/Assert in non-debug optimized builds (editor contract).
- **V3 mapping:** V3 lower/emit has statement support but this exact release-call omission and anonymous-modification behavior not fully audited.

### 15.17 V1 bind/binding.go (L1-L278)
- Scope/slot declaration, graph-field type inference cache, call syntax struct.
- `bindAfter`/`bindAfterType` use temporary scope overlay for out-param declarations during candidate matching.
- `bindExpectedType` is core operand binder: literals, locals/fields/entity globals/nil, events, graph refs, function values, property/graph field/collection reads, vector/component/enum/type casts, collection/tuple literals, operators, direct/indirect calls.
- `eventOperand` records fact event ID.
- **V3 mapping:** V3 splits into sema+lower+emit; semantic parity of this binder is a major unknown and should be matrix-mapped function-by-function.

### 15.18 V1 bind/symbol_phase.go (L1-L255)
- Pre-lowering symbol/type phase: resolves graph field/func/listener types in lowering order, pre-interns assembly field func-class IDs, then freeze table.
- Resolves operands/calls/operators/graph addresses/runtime entities to allocate derived/runtime IDs deterministically before lowering.
- **V3 mapping:** V3 has alloc adapter (`sema/alloc_adapter.go`) but no equivalent explicit "resolveBoundGraphTypes in lowering order before freeze" pass; potential parity risk for derived ID stability/order.

### 15.19 V1 bind/opcodes.go (L1-L44)
- Pinned OB56 FuncCaller opcode constants and return sentinels (`RetVoid`, `RetSub`).
- **V3 mapping:** V3 wire/emit uses constants/helpers but full opcode parity audit not completed.

### 15.20 V1 bind/tuple_fields.go (L1-L119)
- Resolves tuple field reads by declaration slot (List ABI index).
- Binds tuple literals: expected/type-name resolution, override map, duplicate/unknown field rejection, default binding via `BindTupleDefault` with recursion guard.
- **V3 mapping:** V3 parser/sema/emit handle unnamed tuple literals partially; V3 lacks V1-equivalent tuple declaration default recursion guard and full tuple field read/write parity audit.

### 15.21 V1 bind/tuple_assembly.go (L1-L12)
- `AllObjectTypes` helper for generic/type-shape checks.
- **V3 mapping:** V3 has no equivalent explicit helper audited.

### 15.22 V1 bind/source_types.go (L1-L382)
- Central assignability/type identity logic: `assignmentCompatible*`, strict ID-pair rules (BigFloat/float/int64/int/Type/ScriptID special cases), nullable declarations, declaration assignability/nominal/collection/function signature identity, builtin enum/type ID matching.
- `bindFunctionValue` resolves graph function values with overload disambiguation by expected function type.
- **V3 mapping:** V3 sema `typemodel_assign.go`/call checks implement some rules but not proven equivalent to this matrix (major P1-A/P0 risk).

### 15.23 V1 bind/enums.go (L1-L160)
- Enum type/storage/base resolution across project/editor/builtin.
- `bindEnum` validates visibility, decoded values, duplicate member protection, element-enum witness binding, and records enum facts.
- **V3 mapping:** V3 sema/lower/emit handle enums differently; P0-C element-enum fact path is partial and not V1 fact-table equivalent.

### 15.24 V1 bind/helpers.go (L1-L70)
- `WalkCallers` depth-first FuncCaller walk (used by emit/links validation).
- `statementCaller` sets `RetSub` return type.
- Syntax-node helper wrappers.
- **V3 mapping:** V3 has wire helpers but no identical WalkCallers-based graph link validation path.

### 15.25 V1 bind/vector_expr.go (L1-L147)
- Vector2/Vector3 intrinsic ABI (constructor/axis get-set/binary ops), literal/axis/write/operator binding.
- Uses Math.fcc mirror IDs and numeric type checks.
- **V3 mapping:** V3 emit/lower have operator/member paths but vector intrinsic parity not audited.

### 15.26 V1 bind/resource.go (L1-L298)
- Editor enum bind/cast, component view bind, type literal resolution/interning/lowering, named type ID resolution across project/editor/builtin.
- Records type components/facts for typeof literals.
- **V3 mapping:** V3 type literal / component view / editor enum behavior is spread across sema/lower/emit; parity unproven.

### 15.27 V1 bind/editor_graphs.go (L1-L35)
- Resolves editor graph field through imported editor declaration graph metadata.
- **V3 mapping:** V3 editor graph support not audited in this pass.

### 15.28 V1 bind/bindingkey.go (L1-L98)
- Canonical structural binding keys for type/func/entity/generic/event/receiver/local-type/func-return spaces.
- Single point for comparator/allocator naming.
- **V3 mapping:** V3 does not expose equivalent binding-key model; impacts parity tooling/debuggability more than runtime emit.

### 15.29 V1 bind/assembly.go (L1-L138)
- Rebuilds binding tables from emitted assemblies (types/tuple markers/props/events/apis), validates owner/property edges and ambiguous names.
- Binds unnamed alias nodes deterministically.
- **V3 mapping:** V3 validate/manifest do not rebuild equivalent owner/property/event bindings from assemblies.

### 15.30 V1 bind/aliases.go (L1-L92)
- Alias AST decomposition and alias acceptance evaluation (`|`/`&`), including recursive named alias refs.
- **V3 mapping:** V3 sema type/assign has alias handling in type model but not proven equivalent to this node-level acceptance.

### 15.31 V1 bind/witnessbind.go (L1-L70)
- Binds editor IDs and stock receiver-type witnesses (globalEntity/thisEntity) with strict shape checks.
- **V3 mapping:** V3 parity/witness flow not equivalent; no evidence of same receiver-witness validation.

### 15.32 V1 bind/typid.go (L1-L175)
- Resolves source type IDs: derived shapes, func signatures -> derived func class / FuncPoint fallback, collections/entity runtime types, scoped named type lookup only (no bare-name fallback), fail-closed unresolved-type diagnostics.
- `derivedTypeOf` handles tuple assembly special case, recursive type detection, derived part resolution, generic all-object family collapse.
- **V3 mapping:** V3 `emit/types.go`/session sema resolution is simpler; missing V1-equivalent derived/intern/freeze discipline and entity runtime-type keying.

### 15.33 V1 bind/types.go (L1-L98)
- Computes type shapes for collections/tuples from syntax/index; typed source-type shape variant.
- `internType` stores derived IDs in per-graph used-derived table.
- **V3 mapping:** V3 has no equivalent type-shape cache/witness model.

### 15.34 V1 bind/graph.go (L1-L276)
- Defines bind index/GraphCtx/BoundGraph/BoundGraphField.
- Handles facts recording, editor enum fact recording, platform check (`checkPlatform` with EnforcePlatform gate), display path, graph registration ID/editor blob ID, graph declare value.
- `displayPath` only prefixes `./Assets/` when path already starts with `Assets/`.
- **V3 drift:** V3 `session.graphDisplayPath` prefixes `./Assets/<clean>` unconditionally; V3 platform checks only in sema selected points, not bind-wide with same gate.

### 15.35 V1 emit/profile.go (L1-L67)
- Optional stage profiling (env gated).

### 15.36 V1 emit/editorlink.go (L1-L20)
- Validates external editor graph field reference shape (`GetGraphField` + GlobalEntity receiver + field exists).

### 15.37 V1 emit/bundle.go (L1-L1090, read)
- Full bundle generation orchestration: load/alloc, element witnesses, emit assemblies, build assembly bindings/dependency index, bind graphs, resolve symbols, freeze types, lower graphs in parallel, validate graph links/property rows, materialize manifest rows, L2 graph cache key/digest/restore/store.
- Uses dependency index + graphRow (`d.graphRow`) and validates property rows/graph links before finalizing.
- **V3 drift:** V3 session does analogous orchestration but lacks this index/validation/L2 discipline and uses heuristic deps.

### 15.38 Remaining unread/partial files (updated)
V1 bind source files: all major bind source files listed above have now been read line-range/full in this pass except bind tests (not inventoried). Remaining V1 source not read: `bind/*_test.go` (many), other packages outside emit/bind/validate not needed for this P0/P1 scope.
V1 emit source files unread: none of the listed emit source files remain unread (`aliases,assembly,bundle,dependency,editorlink,files,links,profile,tuple,validate` all read).
V1 validate read: `validate/validate.go` read.
V3 source files: all major source files read; docs/minor docs some not read (`frontend/lexer/doc.go`, `sema/doc.go` were marked NOT READ) but low risk.
V3 tests: still NOT READ line-by-line (Section 11.2 list). No test-coverage matrix by case yet.

Still incomplete for objective: no command evidence (`go test/go vet/corpus/real-project`) due shell restriction; P0/P1 code fixes not implemented; test-coverage matrix not built.
