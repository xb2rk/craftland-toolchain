# Compiler V2 — Debt & Provenance Register

Created during the option-B redo (see `.opencode/plan/COMPILER-V2-DEBT-AND-V44-PLAN.md`
for the execution plan). Every borrowed element is tagged with its evidence
class. Rule: **no new element may be added to this register without an
evidence pointer** (stock dump, parity fixture, REA finding, or doc).

Evidence classes:
- **stock-verified** — proven against fccompile_external.real.exe output
  (parity fixture or staged dump) at the cited gate.
- **copied** — code/algorithm taken from the previous compiler; tracked as
  debt until rewritten or re-verified.
- **unverified** — behavior assumed from prior implementation; must gain a
  stock probe before it is relied on by new phases.

## V0–V1 foundation/toolchain

| Element | Class | Notes |
|---|---|---|
| `source.Manager` + stat fingerprint | copied | File body is effectively identical to the previous compiler's (comment-only diff). Scheduled rewrite in D3 (fingerprint hardening, parallel load). |
| `dialect` Registry/Validate/clone frame | copied | Real deltas were: dialect no longer imports generation; implicit_enums.json split out. Frame rewrite tracked in D1. |
| `alloc` deterministic probing | copied (by design) | Algorithm kept byte-for-byte from previous compiler. Rewrite tracked in D2 (bounded probing, no fmt in hash). |
| `toolchain.OpcodeTable` struct + ByName + hand mapping | copied shape | V1-shaped shadow of descriptor data. Removal tracked in D1 (use descriptor map directly). |
| `Features` three bools | copied shape | `IndexedUpdate` is read by no bind/emit code (dead flag). Capability-set conversion tracked in D1. |
| Carrier pin validation (required subset only) | partial | All pins present in mirror ARE checked; optional pins silently skipped when absent from mirror. `FuncPoint` (348) was not even in the descriptor. Total validation tracked in D1. |
| Single-read harvest, Session pinning, L3 hardlink concepts | design kept | Architecture decisions carried over deliberately; implementations are V2-native (toolchain Load, source.Manager single-read, Generation immutability). |

## V2 frontend

| Element | Class | Notes |
|---|---|---|
| Lexer/parser/AST (recursive descent + Pratt) | new | Replaces previous CST/ANTLR approach entirely. AST golden differential vs corpus is the gate. |
| Speculative parsing (`speculate` unify) | new mechanism, heuristic residue | Generic-vs-comparison, brace-head, func-result pockets remain heuristic; D4 replaces with grammar lookahead tables from fc-format docs. |
| `NLBefore` EOS approximation | unverified pocket | Statement termination relies on newline-before-token heuristic. D4. |
| resolve.Index + Interner | new | Bind-level by-name caches are rebuilt per BindProject (D3 moves them into the index). |

## V3 bind/alloc/ir

| Element | Class | Notes |
|---|---|---|
| Two-phase registration → freeze → parallel lowering | new | Structure is V2-native; parallel merge is sorted/deterministic. |
| Scope fallbacks (project-wide ambient, mirror entity args, EditorGen ambient) | unverified pockets | Each fallback needs a stock accept/reject probe; D5 builds the origin scope table. |
| Type compatibility (assign/return/arg/cast, out must-assign) | missing | Structural checks only. D5. |
| `binaryResultType` promotion | unverified pocket | Ad-hoc promotion chain; D5 replaces with carrier-rank table + probes. |

## V4.0–V4.3 emit (committed, parity-gated)

| Element | Class | Notes |
|---|---|---|
| compwire ordered fields + Generation-bound Codec | new, stock-verified | Schema numbers are stock protobuf layout data (also embedded descriptors in stock binary via REA). |
| Assembly encoding rules (declare kinds, attrs, enum auto-increment, alias subtrees) | stock-verified | Initially learned from previous compiler, then proven/corrected by stock header parity (6 fixtures). Generic-entry ID precedence bug was found by parity, fixed in IR. |
| Graph lowering shapes (callers, DefLocalVar, replication, collections, operators) | stock-verified | Parity on mini/collections/control/outargs. Corrections forced by stock: 0-based columns, RetSub/void markers, storage projections, token-span caller IDs. |
| Control flattening, start/wait modes, scope-aware slot reuse | stock-verified | `control` fixture parity. |
| Binary operator selectors / collection intrinsic names / declare formula | stock-verified values, copied placement | Values proven by fixtures; placement as Go literals is the debt — D1 moves them into descriptor data. |
| Comparator rank assignment for opaque derived IDs | unverified pocket | Derived IDs with no assembly declaration (event args, typeof) are ranked by first appearance. Minimise reliance; R4 traces each such ID class to a stock dump. |

## V4.4 redo (in progress, evidence-first)

Rules must cite one of: staged stock dump (links/instances/editorresources/
typeofoperands/bodyir/colorenum), REA finding (GenAnonFuncName
ExpressionCompilerHelper.go:2346; ScriptDependItem.Add*Ref
GenScriptManifest.go:32+; GenGet/SetGraphPropertyCaller
BuiltinAPIFuncCallerHelper.go:1298/1316), fc-format grammar docs, or
craftland-patcher REA notes. The rolled-back transcription stash is
hypothesis-only reference and must not be copied from.
