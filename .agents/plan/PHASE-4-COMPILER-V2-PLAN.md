# Phase 4.5 - Compiler V2 Strangler Plan (OB56)

- **Date:** 2026-12-18
- **Status:** Proposed (after r7; plantsvspet 1 diff remains)
- **Scope:** close the remaining structural debt so the compiler is generic by construction, not by accumulated witnesses. This plan does not change OB56 target, Preview/Publish direct-to-stock policy, or the REA/Ghidra oracle rule.

## 1. Why grammar/lexer/parser being "correct" was not enough

The stock compiler is not `parse -> emit bytes`. Decompile/oracle shows a multi-phase pipeline where correctness depends on semantic state built across phases:

| Phase (stock, REA names)                                                                                   | What it actually does                                                                                                 | Failure mode when reimplemented as syntax-only                                              |
| ---------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| Parse (`FCG.g4`/`FCC.g4`, ANTLR Go runtime)                                                                | Builds parse tree + typed literals/decl nodes.                                                                        | Syntax accepted, but no wire semantics yet.                                                 |
| Symbol/type collection (`EnterGraphDecl`, `_MergeAlias`, type tree build)                                  | Registers graph/script names, merges alias/type trees, allocates script/derived type nodes via global counters/state. | Wrong or missing type IDs (e.g. plantsvspet `entity<Client_UIWeather>` local type ID `22`). |
| Binding/resolution (`GetVarType*`, `ParseExprNode*`, `FCGCallArgTypeCheck*`, `assignmentCheckWithContext`) | Resolves overloads, operand carriers, aliases, implicit conversions by `(node, contextType, srcType, dstType)`.       | "Parses fine" but wrong carrier/TypeID/wire slot (W-01..W-09 class of bugs).                |
| Post-validate/IR lowering (`CheckControlFlowLaws`, branch/body build)                                      | Enforces missing return / control-flow laws; lowers to typed statement/expr IR.                                       | Valid-looking source emits invalid wire.                                                    |
| Emit (`Pack*`)                                                                                             | Serializes already-resolved IDs/slots.                                                                                | Any earlier wrong decision becomes a byte diff.                                             |

Conclusion: parser correctness is necessary but small. Most divergences were **semantic binding + ID allocation + ABI carrier** decisions, not grammar bugs. The only grammar-side drift found was hex float (`HEX_FLOAT_LIT`) and it was fixed by official ANTLR regen.

## 2. Current measured debt (production code, 2026-12-18)

Inventory command: `rg` over `compiler/internal/compiler compiler/internal/generation compiler/internal/validate`.

| Debt                                                                               |                                                                                                                                                  Count/evidence | Why it is risky                                                                                                           |
| ---------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------: | ------------------------------------------------------------------------------------------------------------------------- |
| Mirror name lookups (`TypesByName[`, `EnumsByName[`, `APIsByFile[`)                |                                                                                                                                                      32 / 7 / 8 | Mirror-derived and mostly pinned, but name-keyed lookups bypass resolved identity and hide missing bindings.              |
| Text/shape parsing (`cleanType(`, `findTypeShape`, `typeIDOf(`)                    |                                                                                                                                                       6 / 3 / 2 | Reconstructs semantic shape from spelling; duplicates binder knowledge.                                                   |
| String-kind branches (`== "int64"/"string"/"Number"/"BigFloat"/"Type"/"Property"`) |                                                                                                                                                    9/12/5/7/2/1 | Type behavior encoded as ad-hoc string checks.                                                                            |
| Intrinsic name tables (`collectionAPIs`, `vectorExpressions`, `uniqueAPI`)         |                                                                                                                                                       6 / 6 / 4 | Necessary until mirror carries signatures, but each table is a local ABI contract that must stay REA-pinned.              |
| Comparator witness/binding passes                                                  | 6 passes (`bindAssemblyGenerics`, `bindEventTypes`, `bindStockReceiverTypes`, `bindStockReturnTypes`, `bindAssemblyFieldTypes`, `bindEditorIDs`) + typeof plans | Each new ID kind needs a new witness; this is the patchwork source.                                                       |
| ID allocation model mismatch                                                       |       stock monotonic/global in type-tree/merge path (`_MergeAlias @0x8251c0` increments `DAT_00f384c8` for alias node id) vs candidate hash-stable derived IDs | Parity relies on name/key rebinding; undeclared script/derived IDs surface as raw diffs (`plantsvspet` graph local type). |
| EditorGen adapter heuristics                                                       |                                                                                     EResKey prefix, blobID `prefix+path`, force-export listener/param-type rule | Narrowly observed; not fully probed.                                                                                      |

## 3. REA evidence relevant to the remaining diff

- `fcg_parser/src.(*FCCompiler).EnterGraphDecl` (`0x879060`, `FCCompiler.go:964`): registers graph name in `refScriptMapping`, duplicate-name error only; **no ID allocation observed**.
- `fcg_parser/src.(*AliasCompilerHelper)._MergeAlias` (`0x8251c0`, `AliasCompilerHelper.go:114`): when merging alias nodes creates a new alias/type node, it sets node id from a global monotonic counter (`DAT_00f384c8 + 1`, stored into node and written back). This confirms stock script/alias type IDs are allocation-order state, not content-hash IDs.
- Implication: candidate hash-stable IDs are acceptable only when every such ID is either declared in output metadata or rebound by a single shared binding key. The remaining plantsvspet diff is an undeclared/binding-gap case, not a parser case.

Raw decompile: `evidence/oracle/2026-12-18/compiler-p0-probe/text81.txt`, `text82.txt`, bundle `rea-evidence-bundle5.json` (local temp/oracle folder; outside git).

## 4. Recommended approach: strangler, not big-bang

Big-bang rewrite would discard passing parity gates and create a long uncheckable interval. Do strangler slices; every slice must keep existing parity projects green and add one structural invariant.

### Slice S1 - One binding-key model (highest leverage)

- **Goal:** one source of truth for "stock ID <-> semantic key".
- **Work:** extract a shared `BindingKey` builder used by both emitter allocation and comparator binding. Keys must be structural (kind + owner + name + normalized signature/shape), never display spelling.
- **Replace:** the six comparator bind passes become consumers of one key index; `bindAssemblyFieldTypes`/return/receiver/generic/event become thin adapters or deleted.
- **Gate:** PVZ/DigAPet/fish-it/LethalRun/StealAPet parity equal; plantsvspet diff reduced or explained by key gap.
- **REA check:** confirm key fields match stock's own identity inputs (name/signature/owner), not guessed fields.

### Slice S2 - Shape carried from binder (remove text reconstruction)

- **Goal:** stop parsing type meaning from strings after bind.
- **Work:** make binder produce a canonical `TypeShape`/`TypeRef` for every expr/decl/param/field; store on typed nodes. `derivedTypeOf`/storage projection consume shape, not `cleanType/findTypeShape` spelling.
- **Delete after parity:** string-shape reconstruction in hot paths; keep only a narrow display/diagnostic formatter.
- **Gate:** corpus + reject + all parity projects.

### Slice S3 - Script/derived type allocation policy

- **Goal:** eliminate raw numeric ID diffs for undeclared derived/script types.
- **Options (choose by evidence):**
  - **A. Stock-order allocator:** reproduce stock traversal/order and monotonic allocation for script/type nodes (needs REA trace of full TypeTree build / CompileAll order).
  - **B. Fully declared derived types:** emit explicit type metadata for every derived/script func/entity type so stock loader/canonical compare binds by key, never by naked number.
- **Preferred direction:** B if OB56 format accepts it (generic, no order emulation); else A with REA-proven order.
- **Gate:** plantsvspet becomes parity-equal; no comparator special-case for graph-local script type IDs.

### Slice S4 - Name-index cleanup

- **Goal:** make remaining `TypesByName`/`EnumsByName`/`APIsByFile` lookups either (a) mirror bootstrap only, or (b) resolved through binder identity.
- **Work:** annotate each remaining lookup as BOOTSTRAP/ABI/DIAGNOSTIC; convert ABI-path lookups to resolved IDs/shapes.
- **Gate:** no new name-keyed lookup in emit/bind hot path without annotation test.

### Slice S5 - EditorGen adapter probe + normalization

- **Goal:** remove narrow heuristics.
- **Work:** REA-probe `_IsExportGraph` / resource-pack path for edge cases (non-EResKey prefixes, nested resources, param-type force export, partial EditorGen outside `EditorGenLib.fcc`). Then replace prefix heuristics with probed rule.
- **Gate:** existing editorgen fixtures + real EditorGen projects.

## 5. What NOT to do

- Do not big-bang rewrite parser/binder/emitter in one branch without parity gates.
- Do not copy Ghidra/REA pseudocode into production; keep raw evidence outside git.
- Do not "fix" plantsvspet by special-casing `Client_UIWeather`/ID 22/graph names.
- Do not add more comparator-only witnesses unless they are explicitly temporary and recorded with an exit criterion.

## 6. Immediate next actions

1. Record this plan in README and memory (E-038: MergeAlias monotonic script-type node counter).
2. Start S1: inventory every comparator bind pass and define `BindingKey` structs + one builder function (no behavior change yet).
3. Run focused parity (plantsvspet + StealAPet) after S1 scaffold; then full five-project gate.
4. REA trace for S3 decision: find where `_MergeAlias` result IDs are consumed for graph-local entity script types and where graph param/local type IDs are assigned (`TypeTree`/`GenType*`/file compile order).
