# Drift audit 2026-12-30 — new compiler vs V1 (OB55) vs stock (OB56)

Baseline rules used throughout (owner-confirmed): **V1 is a mechanism
reference, stock OB56 is the drift oracle.** V1 (archived) does not serve
current toolchains out of the box (`unreviewed_toolchain`: embedded profile
pins stock 1.14.0 exe hash; current stock is 1.14.1 — libraries/mirror/
metamap hashes are identical). A working V1 lane is reproducible: pin the
current exe hash into a temp copy of `profiles.json`, build a temp copy of
archived V1 with the one-line registry fix (`internal/compiler/api.go`
`Registry: b.registry` → the loaded local `registry`), place the probe
binary beside stock in the release dir, run with
`FC_WRAPPER_DIALECT_PROFILES` + `FC_WRAPPER_MODE=serve`, delete the probe.
V1 still cannot serve PVZ (binder rejects `var x BigFloat = <number>`
locals) — fish-it is the clean three-way lane.

## Fixed (proven regressions vs stock, each with a hermetic test)

1. **Log-call stripping gate** (`f81511b`): emit dropped every
   StdLibrary LogInfo/LogWarning/LogError/Assert call whenever an editor
   generation existed. V1 gates stripping on `!Debug` (stock `-d`).
   Restored `Debug` end-to-end (studiowrap `-d`, dev `-debug`,
   `CompileOptions.Debug` → `session.Request.Debug` → `emit.Deps.Debug`,
   identity field omitempty, L3 key part only when set).
   Evidence: PVZ debug bundle carries the same 468 log calls as stock `-d`.
2. **Collection zero values** (`d788123`, narrowed in `499c67a`):
   - Fields without initializer: scalar fields emit carrier zero;
     enum/tuple/List/Map fields omit `VarDef.Value` entirely (stock probes
     G6/G9/G16/G17).
   - Locals without initializer: carrier zero for scalars, empty
     VarValue for tuple/Map/List (stock G16). Explicit `{}` literals are a
     separate path and keep IsMap/IsList shapes.
   - Bare `{}` in a Map-typed position reclassifies to an empty map
     literal at lower (checker verdict type), instead of staying a list.
3. **Tuple declared defaults** (`70a72f1`): unwritten tuple fields take
   their declared `Init` (e.g. `Size float = 1.0, MergeTier int = -1`),
   not carrier zero; tuple fields without a declared default take the
   null/empty zero per type (G18 probe).
4. **Vector unary fold** (`70a72f1`): `Vector3{0,-1000,0}` /
   `Vector3{0,0,+10.0}` fold to dirty `Vector3Value` bytes like stock
   instead of emitting `NewVector3` calls.
5. **String escape set** (`f021586`): stock decodes only `\" \n \t`;
   `\b \f \r \\` and everything else stay literal. Verified by codepoints
   against `JsonUtil.fcg` source bytes vs stock canonical dumps.
6. **Span anchors** (`cd46aeb`): declaration out-params key and record
   declPos on the `out` keyword; call-site out-var args anchor on the name
   token. (An earlier one-sided fix was reversed by the same evidence.)
7. **L3 cache producer namespace** (`435c05b`, `499c67a`): session cache
   key now carries backend `ProducerVersion` (bumped on every
   output-affecting change; currently v6). Previously a fixed binary
   kept serving pre-fix bundles from L3.
8. **Facts registration matrix** (`499c67a`): harvested from stock with
   G1–G15 mini-fixtures (see `TestDeriveFactsEnumRegistrationMatrix`):
   - Enum value refs: Enums always; Components too — except the direct
     field-decl initializer operand (nested subexpressions still register
     both).
   - Casts register nothing; param/result/local type annotations register
     nothing for enums; generic List/Map arguments register nothing at
     type positions; entity views register their component; typeof and
     generic-postfix type loads recurse all generic arguments.
   - Field annotations register components (entity views/named) but never
     enums.
   PVZ manifest rows now match stock sets on all 302 rows.
9. **Manifest + comparator** (`e8d8aa1`): header-only files emit
   ScriptDepend rows from import edges; `PartialPropItems` is `{}` never
   null; comparator folds stock's ×3 Scripts repetition, ModuleDepend
   order (already sorted), and per-session registration-ID suffixes.
10. **Assembly order** (`e8d8aa1`, `499c67a`): generic declarations
    interleave after the referencing declaration in encounter order, and
    component headers emit after all non-component headers (stock order;
    V1 used pure source order). Declare values themselves already matched.

## Performance (profiled on PVZ full compile)

- Registry Build-time indexes (`33a6c33`): materialized `MembersOf`
  slices, first-graph-per-(module,projection) table, name-indexed
  `graphNamed`. Profile duration 7.52s → 5.90s.
- `InternDerivedTypes`: spans materialized once per node instead of
  recomputed inside sort comparators (650ms cum). → 5.46s.
- Wire zero-copy decode + shared encode scratch (`2312472`): payload
  slices alias input; nested encodes reuse depth-indexed buffers.
  Allocations 4.84GB → 4.11GB. → 5.29s.
- GC goal 400 for the batch binary (env `GOGC` still wins): wall
  3443ms → 2929ms on PVZ dev compile, output bytes identical.

## Residual drift accepted / not yet addressed

- **Rule ordering** in graphs (20 PVZ graphs): identical in V1 — inherited,
  runtime-insensitive (rules dispatch by event type).
- **Hash-keyed IDs** (func values in Int64, derived ReturnType IDs, enum
  member IDs in DataParser): stock assigns sequential declaration-order
  IDs; both custom compilers hash. Self-consistent within a bundle;
  cross-version save-data compatibility is the game's migration layer's
  job. Changing this breaks byte-compat with V1 fixtures everywhere.
- **Assemblies (2 files)**: nested generic part naming
  (`Map<string,struct:Map<string,#0>>` vs stock's flattened `#0`) and
  CustomEvent declaration order. Self-consistent IDs; not yet harvested.
- **Manifest**: Scripts dedup vs stock ×3 is the recorded intentional
  delta (comparator folds it). `ModuleDepend` order is stock
  nondeterministic. Header rows now match.
- **Param-key span anchors** for declarations: residual debug-metadata
  differences only (runtime reads positions for diagnostics).
- **Small value diffs**: TowerAbyssDirector empty-vs-IsMap placeholder,
  TowerAbyssSpawn `$modify` slot numbering, DebugBenchmark
  BigFloat-as-Int, UIDebugV2 constant. Each needs its own probe
  before touching. (PlayerLoadout int selector (1 vs 0) resolved
  2026-12-30 — see Fixed #11.)
- **Editor registration IDs**: volatile per editor session by design
  (both compilers); comparator folds them.

11. **Builtin element-enum operand values** (2026-12-30, ProducerVersion
    8): `sema.ResolveEnumItem` stamped bare members with the sequential
    member index, while stock operands carry the reviewed implicit
    value (`ItemIDType.DefaultFist`=1, `USP`=3, `M4A1`=2…). The
    dialect implicit table was wired only into the manifest
    (`ElementEnumValueIDs`), never into operand resolution — V1
    substituted the witness at bind (`enums.go:148-156`). Fix:
    `Registry.AttachImplicitEnums` (session attaches
    `dialect.ImplicitEnumValues()`), element-backed builtin items
    stamp `ImplicitEnumValue.LiteralValue()` (dialect owns the
    int/string table decode), missing/zero key fails closed.
    Runtime symptom was PVZ `[PlayerLoadout] AddItem failed during
    reconciliation` (engine created 0 entities from wrong item ids
    built out of these literals). Tests:
    `TestResolveEnumItemImplicitTableValues`,
    `TestImplicitEnumValueLiteral`,
    `TestEditorEnumIntOverDefineValue`. PVZ PlayerLoadout canonical
    diff after fix: only the two known Int64 hash-ID artifacts.
12. **Bool/float/vector enum carriers** (2026-12-30, ProducerVersion
    10; stock-probed, V1 agrees): `decodeEnumMembers` only accepted
    int/string/rune/color, so `Toggle` (bool), `[element float]
    Weight`, and `Offset` (Vector2) all failed `unresolved_name`
    while stock compiles them (`ItemTypeID` pins 2/4/159). Fix:
    bool/float/vector-lit votes in decode + base inference,
    `dialect.LitVector2/LitVector3` synthetic values, emit
    enum-decode rows. Stock also votes bare members as **int**
    (`Error_EnumElementTypeMismatch` for bare-in-float/string/
    color enums) — decode follows stock there, where V1's
    string-bare=empty diverges. Tests:
    `TestResolveEnumItemBoolFloatVectorCarriers`,
    `TestEmitEnumBoolFloatVectorDecode`,
    `TestEmitAssemblyEnumCarrierPins`.
13. **Recursive tuple defaults** (2026-12-30, ProducerVersion 10;
    stock-probed): `tuple Node { Next Node = Node{} }` crashed
    the candidate with stack overflow (emit default expansion
    recursed; `defaultGuard` had no callers) while stock rejects
    at the declaration (`Error_NotSupportFeature`, decl-only
    included) and V1 rejects via its guard. Fix:
    `checkTupleRecursiveDefaults` (checker-verdict edges +
    guard reachability, `sema.tuple_recursive_default`) plus an
    emit depth backstop. Tests: `TestTupleRecursiveDefaultRejected`
    (self-used, self-decl-only, mutual, nested-ok control).
13a. **Nested generics, alias leaves, func generic arguments**
    (2026-12-30, ProducerVersion 15; stock-probed): generic
    declarations emit **post-order** (inner shapes before the
    outer referencing them) grouped by first reference in
    emission order — a generic first touched by a source-first
    component but also by an emitted-earlier tuple declares
    with the tuple. Unresolved generic arguments now diag in
    emit instead of being silently dropped (which shifted
    T0/T1). Func-type arguments (`Map<func(int) int, int>`)
    carry no declare-16 entry in stock; the binder resolves
    them through `DerivedFuncNames` merged by session
    (previously `undeclared generic argument` aborts).
    Alias leaves resolve by **declared** identity (editor
    enum wire ID, project enum/tuple allocated ID, interned
    generic ID — never storage pin/erased family), define
    domains likewise, and a generic alias leaf's declare-16
    entry precedes the alias entry. Tests:
    `TestEmitAssemblyGenericPostOrder`,
    `TestEmitAssemblyGenericComponentFirstGrouping`,
    `TestEmitAssemblyAliasLeafProjections`,
    `TestBindAssemblyGenericsAcceptsFuncDerivedArgument`.
    End-to-end TypeMap sequences match stock on all five probe
    shapes; PVZ frozen assemblies 2→1 (Storage nested-generic
    naming resolved), fishit unchanged 216/15.
14. **Graph platform context** (2026-12-30, ProducerVersion 11;
    stock-probed): an undecorated graph runs in the **server**
    context (stock declare 20; calls to client graphs rejected),
    not `PlatformAny`; qualified graph funcs inherit their
    containing graph's platform when undecorated (server graphs
    calling client graphs now reject). A graph with both
    decorators gets the distinct `PlatformBoth` context/target
    that matches nothing (both→client, both→server, and even
    both→both cross-graph calls all reject in stock) and
    declare 28. Tests: `TestGraphPlatformDefaults`,
    `TestCheckerGraphPlatformContext` (10 cases),
    `TestEmitGraphDeclarePlatformFlags`. PVZ frozen-snapshot
    parity unchanged (156/2/2); a transient 157th diff under
    the live snapshot was editorGen churn, proven by
    re-running against the frozen snapshot.
15. **Graph receivers and writes** (2026-12-30, ProducerVersion
    12; stock-probed): `entity<Graph>` is not a usable type in
    stock (TypeUndefined in param/local positions; was
    accepted here and mislowered to a globalEntity receiver) —
    graphs are named only via postfix selectors on a bare
    entity receiver, which stay valid. Graph-field string
    `+=` compiles on every receiver shape (self Get+Connect+
    SetSelf, alias/postfix GetGraphProperty+Connect+
    SetGraphProperty mode 0) and accepts any concat operand
    stock accepts (+= int/float/bool/nil probed clean).
    Self-target postfix writes (`thisEntity<G>.F`, `e<G>.F`)
    encode `SetSelfGraphProperty` by target module, not
    receiver shape. Tests:
    `TestCheckerEntityGraphTypeRejected`,
    `TestGraphFieldCompoundGate` (string cases),
    `TestEmitMemberAssigns` (self-postfix + alias Connect).
    PVZ frozen-snapshot parity unchanged; live-tree diffs
    156→164 traced to concurrent PVZ source edits
    (CSVIndex AppearanceGroup column), proven by recompiling
    the frozen Assets copy (graphs canonical-equal).
16. **Enum declaration gate, declared wire IDs, operand
    boxing, cast zero split** (2026-12-30, ProducerVersion 13;
    stock-probed): project enum headers now reject at the
    declaration when members do not decode to one carrier
    (bare member votes int) or when `[element T]`'s carrier
    differs from the member carrier — unused decls included,
    builtin/generated enums exempt (`sema.enum_decl_invalid`).
    Declared TypeIDs for allocation-less editor/builtin enums
    join their wire ID, so tuple/component `TypeProp.Type`
    carries the enum ID (fishit `FishTuple.Rarity` fixed;
    assemblies 16→15). `[element Type|EventID|Property]` enum
    operands box to int64 like stock (`BuiltInUIType` probe:
    1010/1011 boxed). Cast zero-slots (`CastLitZeroSlot`) now
    read the **carrier** zero while define-typed declaration
    defaults stay empty — a regression caught by the fishit
    audit (`nil as MaterialID` must encode present `""`, not
    `VarValue{}`; `carrierZeroValue` split in emit). Tests:
    `TestCheckerEnumDeclDecodeGate`,
    `TestTypeIDsEditorEnumDeclaredWire`,
    `TestEmitEnumBoolFloatVectorDecode` (boxing case),
    `TestEmitValueKinds` (define cast-zero case). Frozen
    6-project parity: pvz 156/2/2, fishit 216/15/11 (one
    assembly fixed, no new graph diffs), digapet manifest
    $elementEnum row fixed, lethalrun/plantsvspet/stealapet
    unchanged.
17. **Switch statements** (2026-12-30; stock-probed, no
    ProducerVersion bump — previously rejected, other
    programs' bytes unchanged): stock captures the subject
    once into a synthetic local slot (`DefLocalVar` named by
    the switch span), then emits one `ProcessCtlIf` whose
    params are a `Compare(...,5,case)` per case plus the
    default `BoolValue=1` arm, with one `CodeBlock` per
    clause in source order (clause-span anchors). Duplicates
    accepted, no fallthrough, empty and default-only switches
    valid, break/continue bind enclosing loops, and default
    must be unique and last (`Error_SwitchDefault` in stock;
    `sema.switch_default` here). The old unconditional
    `switch_unsupported` diag and re-evaluating if-chain
    desugar are gone; lower allocates the capture slot
    (`ir.SwitchPayload.SubjectSlot`, ratchet 2→3) and emit
    declares it in the fnCtx tracker. Tests:
    `TestCheckerSwitchSemantics` (8 cases),
    `TestEmitSwitchDesugar` (stock shape). End-to-end: 8/8
    accepted probe shapes canonical-equal to stock, plus a
    local-after-switch slot-numbering case.
18. **Assign/collection compatibility cells** (2026-12-30;
    stock-probed, no ProducerVersion bump — only previously
    rejected programs change verdict): `[accept T]` builtin
    enums/defines accept T values in **return position only**
    (assign/call-arg/graph-field reject, matching stock;
    casts already accepted). `acceptsValue` is shared by the
    cast arm and `CompatReturn`. Nil index keys bind per
    `NilAssignable` (string/object keys accept, int rejects)
    across index read/write and indexed compound updates,
    including `List<string>[0] += nil` concat. The erased-Map
    builtin cell now also requires an object element type
    (V1 rule; key-object alone no longer accepts any value
    type). Tests: `TestEnumAcceptsReturnCompat`,
    `TestIndexReadWrite` (nil cases),
    `TestIndexedCompoundAndCapture` (nil value cases).
19. **For-header out-vars and anon-func scope** (2026-12-30;
    stock-probed, no ProducerVersion bump — previously
    rejected programs only): for-header `out var`s commit
    into the enclosing scope (visible in body and after the
    loop; loop variables stay loop-scoped), and emit orders
    header operands before the iter slot declaration (was
    slot-mismatch invariant). Anon bodies see only their own
    params — enclosing locals/params are undefined in stock
    (the corpus fixture's capture shape was corrected; stock
    rejects it in inline, named-funcpoint, and static-graph
    variants alike) — but inherit loop depth, so `break`
    inside an anon func defined in a loop is legal, and
    graph fields still resolve. Tests:
    `TestCheckerForHeaderOutVarScope`,
    `TestCheckerAnonFuncScope`,
    `TestCompileForHeaderOutVarSlots`. PVZ frozen parity
    unchanged (156/2/2, 0 diags).
20. **Untyped field inference and bare collection literals**
    (2026-12-30; stock-probed, no ProducerVersion bump): an
    own-graph ident miss now falls back to resolver inference
    for the enclosing graph, so `A = B` / `B = 1` chains
    resolve in both declaration orders (own-graph and
    cross-graph; failures were memoizable false negatives
    under sequential seeding). Conversely, bare-brace
    list/map literals with no declared or expected type now
    reject everywhere (field/local/tuple/component positions;
    stock `Error_GenericMissTypeDecl`) instead of synthesizing
    `List<first-elem>` — typed and explicit `List<int>{...}`
    forms unchanged. Tests:
    `TestCrossGraphUntypedFieldChain`,
    `TestBareCollectionLiteralNeedsType`. PVZ frozen parity
    unchanged (156/2/2, 0 diags).
22. **Qualified enum facts and typeof registration**
    (2026-12-30, ProducerVersion 14; stock-probed): a
    three-part enum value reference (`Lib.Mood.Bright`)
    registers **Enums only** in stock — Components require
    an unqualified head — while unqualified member refs and
    ident-literal forms in tuple fields register both, and
    the field-decl direct-operand exception is unchanged.
    `EnumValueRefPayload.Qualified` carries the distinction
    from sema (three-part rule stamps true; ident-literal
    stamps from its qualifier spelling). `typeof` registers
    only through entity views (`typeof(entity<Comp>)`
    registers Comp; bare named types and List/Map payloads
    register nothing). This closes the ScriptDepend residual:
    frozen manifest diffs fishit 11→0, digapet 3→0; the two
    remaining stealiapet rows are the pre-existing header-row
    spelling pair. Tests: `TestDeriveFactsEnumRegistrationMatrix`
    (qualified + 4 typeof cases), `TestDeriveFactsWalksAllShapes`
    (typeof walker expectation corrected to stock).

## Post-fix 6-project audit (2026-12-30, frozen snapshots)
21. **Alias-head projection, editor reserved types, validator
    caller-Type** (2026-12-30; stock-probed where reachable):
    alias-head field reads bind instance graphs (global
    receiver) but direct calls resolve static graphs only —
    instance-alias calls reject in sema instead of binding
    with a synthesized receiver (stock
    `Error_CallMemberNotStatic`); type-head instance calls
    reject likewise. A locally shadowed alias head never
    resolves as a graph (read path previously hardcoded
    `shadowed=false`). Editor snapshot `addType` now reserves
    positive component/enum type IDs (V1 invariant; negative
    local-enum IDs stay unreserved). The validator resolves
    `FuncCaller.Type` (harvested API IDs — mirror APIs now
    merged into the tables — pinned opcode codes from the
    dialect table, or declared types) and rejects bogus
    values; the parity mutation harness pins it. Tests:
    `TestAliasHeadInstanceCallAndShadow`,
    `TestEditorSnapshotParse` (reserved assertions),
    `TestMutationHarness/bogus_caller_Type_rejected_by_validator`.
    PVZ frozen parity unchanged (156/2/2, 0 diags).

24. **Contextual-literal viability filter; editorEnumCast
    probe** (2026-12-30; stock-probed): contextual-literal
    expected types now vote only among arity/mode-viable
    candidates (a candidate that cannot take the call no
    longer vetoes the retype). Full per-candidate rebind was
    not implemented: stock rejects same-name overloads at
    declaration, same-module builtin duplicates do not exist
    in BuiltinSymbol, and cross-module duplicates are
    package-ambiguous before arguments — so the reachable
    divergence was the veto, not the rebind. Editor-enum
    casts needed no new rule: decl-backed bare editor enums
    (real PVZ EResCSV/EResLevelObject shapes, string and int
    runtime values) cast cleanly through existing arms on
    both compilers, and snapshot-only enums are TypeUndefined
    in stock exactly as here. Tests:
    `TestAgreedParamTypeViabilityFilter`, `TestEditorEnumCast`.
    PVZ frozen parity unchanged (156/1/2, 0 diags).
25. **Duplicate identifiers; durable verdict fixtures**
    (2026-12-30; stock-probed, dac143c3): stock rejects
    duplicate graph members (func/field/listener share one
    namespace), duplicate params/locals in one scope,
    body-top locals redeclaring parameters (incl. anon
    funcs), loop-body locals redeclaring loop variables,
    range key==value, and out-vars colliding within one
    header (same call or cross-operand) or with a same-scope
    local. Nested-block shadowing and same-name locals in
    sibling blocks accept (shadow warning in stock). The
    checker now mirrors this (RuleSemaDuplicate): function
    and loop bodies share the parameter/loop-variable scope
    (checkBlockShared), out-var commits use checked defines
    with spans (OutputDecl.Span). Two stock-ACCEPT shapes
    reversed earlier candidate strictness: duplicate enum
    member names decode, emit both items, and operands take
    the first member (Mood.Calm=1 with Calm=1/Calm=2 —
    candidate assembly canonical-identical to stock);
    duplicate component fields accept. Field-shadowing
    locals and param-shadowing inside nested blocks accept,
    so the bind-initializer-first fixtures were corrected
    to those legal shapes (the body-top param shadow shape
    is stock-illegal). No ProducerVersion bump: only
    verdicts for previously divergent programs change. All
    probes are now durable fixtures:
    `testdata/corpus_v1/sema-duplicate-identifiers`
    (24 cases, reject/accept pinned in cases.json), driven
    by `TestCheckerDuplicateIdentifiers`; enum first-member
    pinned in elementenum Dup case. Frozen 6-project parity
    unchanged except stealiapet graph diffs 165->163
    (deterministic on re-run; ItemConfigs_Client and
    RewardRandomConfig now canonical-equal), 0 diags
    everywhere.
26. **Domain verdict sweep #2: return laxness, missing
    return, direct component field** (2026-12-30; 145
    stock-vs-candidate probes across assign/control/enum/
    tuple/component/collections/operators/calls/casts/
    graph-refs, stock dac143c3): operators, control,
    collections, tuple, calls and casts already match
    stock on every probed cell. Three divergences fixed:
    (a) valued returns are NOT type-checked against the
    declared result in stock (string-from-int,
    List<string>-from-List<int>, wrong tuple, wrong
    entity<Comp> all accept) — checkReturn's compat diag
    removed; decl-init/assign stay strict, and a bare
    return in a value func / value in a void func still
    reject. (b) Result-declared named funcs need a
    syntactic valued return somewhere in the body
    (Error_MissingReturn): if/while/for-only returns count,
    returns inside nested anon funcs count for the outer
    func, anon funcs themselves are exempt. (c) Component
    fields require the accessor form (e<Comp>.Field);
    plain e.Field on an entity<Comp> value rejects
    (Error_UnsupportedDynamicRef). Fixtures:
    `testdata/corpus_v1/sema-verdicts` (12 cases,
    `TestCheckerVerdictFixtures`); three pre-existing
    candidate-only tests corrected to stock-legal shapes
    (accessor form in component-merge tests; fail-closed
    session fixture now uses decl-init mismatch). No
    ProducerVersion bump (verdicts only for previously
    divergent programs). Frozen 6-project parity
    byte-identical counts, 0 diags. Residual found, not
    fixed: anon funcs in non-static graphs — stock accepts,
    candidate emit rejects (`anon func in non-static
    graph`, V1 static-only slot table). No frozen project
    uses the shape; needs an emit slot-model probe of its
    own before touching. **Resolved in item 31.**
27. **Domain verdict sweep #3: graphs/decorators/entity/
    builtin components/events/funcpoints** (2026-12-30; 226
    probes total across sweeps, stock dac143c3): static vs
    instance graph access, unknown/both platform
    decorators, entity views/copies, builtin Entity/Player/
    Collider fields, ItemIDType, switch/for/vector/BigFloat/
    Int64 misc already match stock. Five clusters fixed
    (fixtures in `sema-verdicts`, now 24 cases): (a)
    [readonly] fields reject ALL writes (assign, compound,
    ++/--, funcpoint-assign) for component and graph fields
    (Error_Readonly; reads accept) — writeTargetReadonly in
    check_stmt.go. (b) Partial components need a
    non-partial base declaration of the same name anywhere
    (abstract/concrete satisfy; partial-only is undefined).
    (c) Event listeners must match header param count and
    types (names free) — enforced when an AST header decl
    resolves. (d) typeof of an unresolvable bare type is
    dynamic: sema accepts, lower soft-converts, emit stamps
    the -1 sentinel (stock-identical bytes); qualified
    unknown typeof (typeof(e.Nope)) still rejects. (e)
    [element] on component/tuple/graph rejects (enum-only
    decorator in stock grammar). One false-positive found
    and fixed during parity: the first typeof guard used
    reg.ResolveType and missed graph-type fallbacks,
    breaking digapet/stealapet lower type positions —
    now goes through checker.resolveType. No
    ProducerVersion bump (verdicts + previously-impossible
    typeof emit only). Frozen 6-project parity unchanged,
    0 diags. Residual unchanged from item 26: anon funcs
    in non-static graphs (4 probe shapes, stock accepts).
28. **Domain verdict sweep #4: statement/literal/type/
    assign/operator edges** (2026-12-30; 335 probes total,
    stock dac143c3): already matching — break/continue in
    switch-in-loop, for-var after loop (reject), map range,
    use-before-assign, hex/binary/underscore literals,
    overflow literals (reject), exp floats, 1/0 const,
    empty-brace literals (reject even typed), nested-list
    mismatch, generic arity (List<>/Map<int>/entity<A,B>
    reject), define chains (B: A rejects in stock too),
    lowercase `list`, user type named Int, List<int> to
    List<object>, cast chains. Six clusters fixed (fixtures
    in `sema-verdicts`, now 30 cases): (a) trailing-dot
    floats lex (`5.`, `5.e3`) — lexer consumes '.' after
    digits unconditionally. (b) Rune literals are
    uncompilable in stock everywhere (decl/return/object/
    element/key/enum member) — checkLiteral diagnoses,
    keeping the string carrier to avoid cascades. (c)
    Unary + is identity on any usable operand (new
    op-unary-pos-identity row; Int64 carrier excluded per
    audit pin — program-level Int64 is unnameable in both
    compilers). (d) Literal defaults are compat-checked in
    assign context (float-lit/nil for int reject; int for
    float, string for object accept). (e) Defaults on out
    params reject (Error_DefaultValueOnOutParam). (f)
    Calls through define-func/funcpoint-typed values bind
    indirect: candFromValueType unfolds define aliases and
    strips the funcpoint decl target (previously emit
    demanded a project decl pos). Two pre-existing tests
    corrected to stock shapes (TestUnaryResult Int64 pin
    scoped to the carrier; TestCheckerRefKinds now expects
    the indirect `inc` call targetless). No
    ProducerVersion bump (verdicts + previously-rejected
    legal programs). Frozen parity unchanged, 0 diags;
    sweep divergence = only the item-26 anon residual
    (4 shapes, one cluster).
29. **Cast + default matrices** (2026-12-30; 805 probes
    total, stock dac143c3): the cast matrix diverges
    structurally from the V1-derived candidate rules in 76
    cells. Stock shape: runtime casts accept every target
    except tuples (tuple only from object/List<object>,
    not even Pair as Pair); basic literals accept only
    {int,float,string,bool,color,Type,entity} carriers,
    named enums and entity generics (reject BigFloat,
    object, Number, Int64-name, LocString, UUID-define,
    Vector3, list/map/tuple/func); composite literals
    (vector/list/tuple) reject ALL casts; enum items
    accept {int,float,string,BigFloat,object,Type,enum}
    plus entity views when editor-origin or entity-based
    (EResKeySound/EResSceneMainScene real-code shapes);
    nil follows the basic-literal set. Fixes: tuple-target
    gate in the declared row, entity row restricted to
    runtime + editor/entity-base enum items (ValueForm
    gains EnumEditor; valueOf now maps entity-family enum
    bases), enum-scalar row extended, nil row and
    carrier-zero row restricted to the basic-literal
    target set (Int64 carrier kept core-only since the
    name is unnameable), syntactic composite-literal cast
    gate in the checker. One parity regression caught and
    fixed in flight: editor entity-enums initially lost
    their entity base (generic family invisible to
    scalarCarrierOf). Defaults matrix (112 cells) matches
    after allowing VectorLitExpr defaults to fill calls;
    tuple/list literal defaults reject in both. Bonus
    finds: cyclic defines (A: B / B: A) now reject
    deterministically in ResolveType, and [element entity]
    project enums gate member carriers like stock.
    Fixture: `testdata/corpus_v1/sema-cast-matrix`
    (461 cells, `TestCastMatrixStockVerdicts`; run
    int->UUID not pinned — harness lacks builtin define
    decls). No ProducerVersion bump (verdicts; composite
    casts were previously accepted-but-mislowered).
    Frozen parity unchanged, 0 diags. Sweep divergence =
    only the item-26 anon residual.
30. **Statement sweep** (2026-12-30; 889 probes total,
    stock dac143c3): jumps in nested blocks/switches/
    anon-in-loop, empty bodies, else-if chains, range/map
    forms, self-modify and compound ops on every target
    kind, start/wait matrices, switch on enums, and
    field-initializer forms mostly already match stock
    (including oddballs: start/wait reject alike,
    other-field initializers legal, binary/concat/call
    field inits reject alike). Three fixes: (a) two-
    operand for bounds may be float literals — loop
    variable stays int, step direction synthesizes
    numerically (IndexPlanFor via literalNumber).
    (b) Switch capture slot allocates BEFORE the subject
    lowers, so switch subjects declaring out-vars
    (`switch G(out var x)`) emit instead of slot-mismatch
    failing (verified at CLI level; sema already
    accepted). (c) A field cannot initialize from itself
    (Error_PropInitNotConst; other-field refs legal).
    Fixtures in `sema-verdicts` (now 32 cases). No
    ProducerVersion bump (verdicts; switch slot order
    only changes for subjects that declare locals, of
    which frozen projects have none — parity unchanged).
    Sweep divergence = only the item-26 anon residual.
31. **Anon funcs in non-static graphs** (2026-12-30;
    stock wire probes): stock emits anon funcs in
    non-static graphs with the identical slot model as
    static ones (named funcs first, anons appended;
    local/field/cross-func shapes canonical-identical to
    candidate after the fix, including the funcpoint slot
    value and param bases). Two latent bugs fixed along
    the way: (a) static-graph anon param slots were off
    by the pending var-decl — stock bases anon params at
    the host next-slot AFTER the enclosing declaration
    completes, while out-vars inside the initializer
    still take earlier slots (init-first allocation with
    a pending count in lower frame + emit fnCtx,
    mirroring each other). (b) The AnonFunc name column
    is stock's raw 0-based ANTLR position. The V1
    static-only gate in registerAnon is removed. Pins:
    `TestCompileAnonInNonStaticGraph` (session),
    `TestLowerAnonCaptureSlot` (slot 2). ProducerVersion
    bumped (emitted bytes change for anon shapes:
    previously rejected programs now emit, and static
    anon param slots shift to stock numbering). Frozen
    parity unchanged, 0 diags (no frozen project uses
    anon-in-init shapes affected, or the changes land in
    already-diffing graphs). Full 889-probe sweep now
    diverges on NOTHING.
32. **Refactor (single-owner slots/forms/resolve) +
    builtin-methods & async matrices** (2026-12-30):
    refactor commits first (b431cf9): IR stamps anon
    ParamBase (emit no longer mirrors slot numbering),
    composite-literal cast gate moved into the cast core
    via ValueForm.Composite, checker type resolution
    unified behind Registry.ResolveTypeFull — all
    byte-neutral on frozen parity. Then probes: builtin
    List/Map/Strings methods (66 cells) match stock
    exactly, including erased-object signatures accepting
    mismatched element/key argument types on both
    compilers (candidate mirror matching was already
    faithful); member-style (`xs.Length`) and bare-name
    calls reject on both. Async start/wait matrix (37
    cells) matches after one fix in acceptCallMode:
    start on a BUILTIN async process from a sync context
    rejects (Error_FuncDefMissAsync) while user async
    funcs spawn from sync; wait/plain async calls still
    require async context; out-var async shapes reject
    on both. Fixture: `testdata/corpus_v1/
    sema-builtin-methods` (103 cases +
    `TestBuiltinMethodsStockVerdicts`, builtin stubs are
    verbatim release header signatures). Full sweep now
    992 probes, zero divergence. No ProducerVersion bump
    beyond v16 (verdicts only).

## Post-fix 6-project audit (2026-12-30, frozen snapshots)

Method note: stock compile **rewrites** `Temp/UGCLanguage/editorGen`
in its `-e` dir, so snapshot-churn produces phantom editor-enum
diffs between a stock harvest and a later candidate compile. The
audit therefore captures a pristine editorGen copy per project and
gives stock and candidate separate copies (candidate via swap-in
with backup/restore). Controlled experiment confirmed candidate
stamps snapshot values faithfully (patched-snapshot PVZ compile:
operand 319).

Frozen-snapshot diff counts (graphs / assemblies / manifest rows):

| project | graphs | assemblies | manifest | main buckets |
| --- | --- | --- | --- | --- |
| pvz | 156 | 2 | 2 | returntype naming 83, rule-order 20, hash-int64 ~43, INT64 type-id allocation 39 |
| fishit | 216 | 16 | 11 | returntype 108, rule-order 62, hash-int64 23, INT64 type-id 13 |
| digapet | 119 | 0 | 3 | returntype 68, rule-order 37, type-id 6, $modify 7 |
| lethalrun | 40 | 0 | 0 | returntype 32, rule-order 7, $modify 1 |
| plantsvspet | 83 | 1 | 0 | returntype-hash 36, type-id 25, rule-order 20 |
| stealiapet | 165 | 3 | 3 | returntype 108, rule-order 42, $modify 4, type-id 5+1 |

New residuals found (each needs its own probe before touching):

- **VarDef zero for define-typed fields** (digapet
  `HudOnlineReward._ButtonSprite SpriteID`): stock omits
  `VarDef.Value` for define-over-string fields without
  initializer; candidate emits carrier zero `""`. The
  carrier-scalar rule from Fixed #2 keys on carrier, stock keys
  on the named define type. **Resolved 2026-12-30 (ProducerVersion
  9):** stock probe (fields + locals of `SpriteID`/`AssetID`/
  `AssetConfigID`) shows define types zero to the empty
  VarValue — fields omit, locals carry `VarValue{}` — so
  `emit.zeroValue` returns empty for `KindType` named types.
  Test: `TestEmitDefineZeroValues`.
- **Manifest element-enum key** (digapet): candidate emits
  `ElementEnumValueIDs["VFXType"]` (name) where stock keys by
  numeric ID `"29"` — the `EnumIDs` join in
  `session.manifestInput` missed VFXType for this project.
  Values identical. **Resolved 2026-12-30 (ProducerVersion 9):**
  root cause was the reverse `ByNumber` map — stock IDs are
  not unique across kinds (mirror: VFXType and EffectType
  both 29), so the reverse join lost VFXType to the overwrite.
  `manifestInput` now joins forward via `tables.Joined`.
  Test: `TestManifestInputElementEnumNumericKeyCollision`;
  digapet keys now `['29','34','147']` like stock.
- **Manifest ScriptDepend rows** (fishit 11 rows, digapet 2,
  stealiapet 3): script set differences on individual rows
  (facts/index drift, sets not just repetition).
- **Assembly TypeProp type naming** (fishit
  `ConfigDefine.FishTuple.Rarity`): stock `type:FishRarity`,
  candidate `type:int` (carrier) for enum-typed tuple fields.
- Rest is the known accepted classes: rule ordering (identical
  in V1), hash-keyed vs sequential IDs (self-consistent within
  bundle), return-type witness naming, `$modify` slot
  numbering, CustomEvent declaration order in assemblies
  (fishit 15 of 16), DebugBenchmark BigFloat shape (1 graph).

## Verification baseline

- PVZ normalized canonical compare (oracle both sides, folding raw IDs,
  spans, Int64 hashes, registration suffixes): 295/323 graphs equal
  after the span-anchor fix; residual concentrated in the items above.
- PVZ harness (`TestRealProjectStockCompare`): assemblies 2, manifest 0
  after `e8d8aa1`/`499c67a`.
- Mini-facts matrix (G1–G19, L1–L3): facts rows match stock on all
  fixtures; remaining diff is the G6 Int64 hash artifact only.
- Gameplay: owner-confirmed entry after `70a72f1` (pre-dates the last
  three fixes; retest recommended after reinstall).
