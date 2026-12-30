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
- **Small value diffs**: PlayerLoadout int selector (1 vs 0),
  TowerAbyssDirector empty-vs-IsMap placeholder, TowerAbyssSpawn
  `$modify` slot numbering, DebugBenchmark BigFloat-as-Int,
  UIDebugV2 constant. Each needs its own probe before touching.
- **Editor registration IDs**: volatile per editor session by design
  (both compilers); comparator folds them.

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
