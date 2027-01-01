# Stock binary inventory vs candidate (2026-12-31)

Method: REA/Ghidra analysis of the extension `fccompile.exe`
(sha256 `dac143c3…`, the build pinned by `expected/pins.json`)
plus targeted stock probes. The release-dir build
(`43a28fbc…`, 8.7 MB) is string-obfuscated (gap sections with
~8.0 entropy, no plaintext templates) but behaviorally identical
in every probe run this session; all static analysis below is
against the extension build.

## Diagnostic code inventory

- Extension binary contains **100** unique `Error_*` tokens
  (4 are concatenation artefacts of Go string blobs:
  `Error_ErrorCode`, `Error_ErrorCodeData`, `Error_ErrorEntry`,
  `Error_ErrorSeverity` and two mega- concatenations that are
  enum-name blobs, not codes).
- `lab/oracle/catalog.json` lists 94 codes, all present in the
  binary (catalog is a subset).
- Candidate `backend/stockdiag.go` maps **70** codes; no mapped
  code is absent from the binary (no dead mappings). Tuple-field,
  quaternion-literal, unsupported-dynamic-ref, package
  (alias-duplicate/circular/ref-fcg), call-undef-api, not-a-graph,
  modify-script, symbol-identifier-undefined, partial-type-mismatch,
  call-undef-event, no-return-value-in-event, param-is-out/not-out,
  not-a-graph-or-component, for-loop-step-omitted, prop-init-not-const,
  partial-duplicate, client-and-server-script-ref,
  call-func-by-invalid-func-exp, domain-passed-as-value, and
  as-type-unknown-exp codes were mapped across the Phase 13
  follow-ups with stock-probed triggers and spans.
- REA spot-trace (2027-01-01, extension build dac143c3…):
  UnknownCompileFailure emitters are internal-consistency
  FatalLog fallbacks (ParseDotOPExpr2ValueData nil limit-OP,
  IsLocalScriptPropOperand/IsLocalScriptFuncOperand file-map
  miss, VariableRefDynamic.GetType,
  ParseIdentLiteralValueExpr2ValueData) — ~15 probed source
  shapes all collapse into mapped families
  (UnsupportedDynamicRef/NotSupportFeature/UndefinedInDomain);
  no source-level trigger found. SymbolIdentifierDuplicate
  emits only from (*AssemblyData).LoadFCCSymbol.func1 (symbol
  table collision during .fcc symbol loading; cross-file
  duplicates and builtin shadowing both accept in stock
  probes). AsTypeUnknownExp traced to ParseExpOPExpr operand
  kind dispatch: composite literal casts (list/map/vector)
  report it in stock and candidate now mirrors that.
- Unmapped codes fall back to stock in the fcwrap slot by
  design (stockdiag fallback), and render generically in the
  dev CLI. Unmapped real codes by theme (probe-to-map queue):
  alias solve/coexist (probed 2026-12-31: mixed |/& accepts;
  unknown member collapses to IdentifierUndefined),
  UnableDetermine local/property type (no live trigger found
  across nil/var/field variants — likely editor-snapshot
  paths), Unknown arithmetic/comparison/logic/func-caller
  types (probed: they collapse into the mapped
  NonNumeric*/CallUndefAPI families),
  SymbolIdentifierDuplicate (probed: cross-file duplicates
  and builtin shadowing both accept in stock),
  DotAccessError (probed shapes collapse into
  UnsupportedDynamicRef / ModifyScriptFunc),
  UserAPIInFCC (project .fcc callable decls —
  same fork family as nominal define registration; deliberate
  non-implementation, candidate fixtures rely on the shape),
  BranchStatement* (parser), CompileSyntaxError /
  PrecompileSyntaxError, InvalidIdentifier,
  AsTypeUnknownExp, ParsingTheExpression,
  ErrorCodeGraphKeyword* (editor-internal, ignore).
- `NameSpaceInvoke` warning template exists only in the
  catalog, not in either binary (no emitter in current stock).
- Accepted deltas (owner sign-off 2027-01-01): stock panics
  (Go panic, exit 2, no diagnostics) on int/float as BigFloat
  casts (I5P2/I5P4) and int32-overflowing enum members
  (enum-assembly) — ledgered in FEATURE-MATRIX row
  `stock-panic-clean-reject`, sweep divExit2 ratchet keeps
  verifying stock still exits 2 while candidate rejects
  cleanly. L1/L2 cache and daemon seams closed as
  intentional-delta on measured grounds (parse 3.65% of
  compile CPU; no long-lived client).
- `SanitizeAgentMarker` (FCCompileEvent.go) only sanitizes a
  telemetry marker string (rune filter `[A-Za-z0-9_-]`, `.`→`-`,
  capped) — no compiler-semantics analog needed.
- `CompileSchedule` (PushFile2Schedule/_IsCyclic/_TopologicalSort)
  is stock's file compile ordering; candidate analog is
  `sema.TopoOrder`.

## Hermetic CI operation (spec, 2027-01-01)

Goal: both oracle gates run on stockless CI runners.

- **Release pin** (`lab/stock-oracle/release-pin/`): vendored
  subset of the stock release dir — every `*.fcc` library plus
  `BuiltinSymbol.json` (~1.7MB total; executables and
  `UGCMetaTypeMap.bytes` excluded: `LoadInputs` reads only the
  mirror JSON and the `.fcc` libs). Tests pass the pin as a
  `ReleaseHints` candidate, so resolution order is:
  explicit `-release` / `CRAFTLAND_STOCK_RELEASE` env → vendored
  pin → standard install roots. Dev machines with an env override
  still test against the live install; default CI falls through
  to the pin and the parity sweep runs in full instead of
  skipping. Refresh: re-copy `*.fcc` + `BuiltinSymbol.json`
  from the install release dir, regenerate `sha256sums.txt`,
  and re-run the matrix generator so pin and matrix stay paired.
- **Candidate goldens** (`lab/stock-oracle/candidate-goldens.json`):
  per-accept-row bundle file SHA-256s produced by the *candidate*
  under the pins. `TestCandidateGoldenBundles` recompiles every
  stock-accepted seed and compares every output file hash, so
  bundle-byte regressions fail CI even where the diag sweep only
  checks accept/reject. Goldens are candidate-only evidence
  (they do not replace the stock matrix); regenerate with
  `UPDATE_CANDIDATE_GOLDENS=1` after an intentional output
  change and review the diff like a golden file. Bundle file
  names are editor-blob IDs derived from the pinned snapshot,
  and seed paths are logical (`Assets/<name>`), so hashes are
  machine-independent.

## Subsystem map (stock owner → candidate owner)

Stock compiles via ANTLR walker listener types sharing
`FCBaseCompiler`: `FCPrecompiler` (identifier caches/symbol
locations), `FCPreprocessing` (pre-pass), `FCCompiler` (main pass,
~490 methods mostly Exit/Enter rule hooks). Expression lowering
is fused into binding via `ParseExpr2*ValueData` helpers and
`Gen*Caller`/`Mock*Value` builders.

| Stock owner group | Candidate owner |
| --- | --- |
| TypeTreeNode family (Alias/Component/Entity/Enum/FuncPoint/Generic/Tuple/Virtual) | sema TypeHandle payloads + FactsOf |
| AliasCompilerHelper (PushOP/PushOrType/_MergeAlias) | sema aliasAccepts/aliasLeafHandle |
| CallStack/CallStackLayer | checker scopes (check_scope.go) |
| CodeBlockCompilerHelper + ProcessControl* | lower + emit stmt/control |
| FuncCaller family (API/FuncPoint/Global/Local) | emit/call.go |
| ValueData*/Mock*Value/Gen*ValueData | emit carrier_behavior + literal |
| AssemblyData/Symbol caches/FCCFileInfo | toolchain Mirror + sema Registry indexes |
| GenScriptManifest/ScriptDependItem | assembly manifest/index |
| FCErrorListener | frontend parser diagnostics |
| CompileSchedule (topo/cycle) | sema TopoOrder |
| CheckCustomDecorator (5 call sites: enum member, component member ×2, script field, func call) | sema warn_deprecated.go at mirrored sites |
| CheckFuncCallExprValid (ParamIsOut etc.) | sema check_call*.go (out-interning is intentional-delta, see FEATURE-MATRIX) |
| (*FCCompiler).ExitFuncDecl (MissingReturn) | checkFuncDecl syntactic return scan |
| GenCustomUID | alloc StableID (candidate deterministic; stock outputs are not run-to-run byte-stable) |

## Gaps found by this audit (all fixed and pinned)

- Decorated func/async members in graph bodies did not parse.
- [deprecated]/[preview] use-site warnings were swallowed
  (no producers); now emitted at the five stock sites.
- Required parameter after a defaulted one was accepted.
- Defaults in anon funcs / funcpoint types were accepted
  (stock: Error_NotSupportFeature).
- Out parameters never assigned anywhere in the body were
  accepted (Error_OutParamMissAssignment presence rule).
- Async mode failures collapsed into generic call_none
  (now AsyncCallFuncWithNotAsync / FuncDefMissAsync).
- MissingReturn conflated with MustReturnValue (split;
  ReturnMissing sweep case now exact).
- Indirect calls through index/member func values failed
  emit (now InvokeFunctionValue like stock).
- Binary/unary operand errors cascaded after unresolved
  operands already diagnosed.
- Plain project defines registered as types (stock never
  registers them: IdentifierUndefined at the declaration,
  qualified uses silent-permissive, funcpoint defines
  register normally).
- PackageCircularRef fired on graph (.fcg) import cycles
  (stock: legal; the rule covers .fcc header cycles only).
  This had blocked every real project candidate-side.
- Decl-init did not Nil-cascade beside invalid-typed
  initializers; bitwise folds, Quaternion classification,
  call-arg invalid suppression, and the per-function
  unresolved-abort gates (incl. the 20-error presentation
  cap) were aligned by probe matrix.

## Remaining systematic work

1. Map remaining `Error_*` codes by theme above, each with a
   stock probe pinning trigger + span before adding the
   (Rule,Kind) producer alignment.
2. Combinatorial differential generator (type × source-form ×
   context axes) over the lab seed pipeline to replace
   hand-written probe batches.
3. Full `fcg_parser/src` procedure diff (17103 procedures in
   binary incl. ANTLR/proto generated; compiler-logic subset
   ~600 names + ~105 big-four logic methods) — spot-traced
   here; exhaustive paging deferred until a subsystem needs it.
