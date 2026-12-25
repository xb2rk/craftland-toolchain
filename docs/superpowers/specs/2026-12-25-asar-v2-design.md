# asar v2 Design

**Date:** 2026-12-25
**Status:** Approved in conversation (2026-12-25)
**Scope:** Big-bang rewrite of `asar/` into `asar/v1` (frozen) + `asar/v2` (new engine and catalog), re-baselined onto frozen stock `1.20.4825069`.

## Intent and Why

Craftland Studio updated from `1.20.4813431` (stock SHA256 `50f8678cf434c15d1019f937fc6942a03c2003a5b391c04149ab4a672b157c03`) to `1.20.4825069` (`32d0f0d4fbab3467efbeb6d5b0b6af6dcb7d7f589980548407593dbbad5344ab`). The v1 catalog broke on almost every axis: 11/26 active specs failed `path not in stock asar` because hashed leaf names changed; after a 1:1 filename remap, 35/123 active replacement rules still missed because minifier identifiers, webpack module IDs (`363:` -> `1605:`), CSS `data-v-*` hashes changed, and upstream logic changed (`editorview` compile chain gained `compilingPromise`, `expandOnHover` moved from boolean to numeric delay); dupscan jumped 14 -> 53 duplicate-found-unpatched (84 unallowlisted) and signatures gained 4 missing / 4 stale. `publish-route` lost 4/13 rules, which breaks the `FCC_BUILD_KIND` stock-direct guarantee.

The goal is a v2 engine whose patches are bound to **semantic identities** rather than stock-specific minified text, so a future Studio update becomes `snapshot -> diagnose -> rebase -> review` instead of a manual re-anchoring crisis.

## Goals

- Freeze the current stock (`1.20.4825069`) and archive v1 intact as `asar/v1` for differential parity and rollback.
- One unified, Zod-validated catalog (`asar/v2/catalog/catalog.json`) with baseline pins, active selection, deny list, variants, invariants, and baseline-scoped gate dispositions.
- Semantic target resolution (`entry:` via HTML script src, `chunk:` via webpack runtime map, `symbol:`, `literal`) with fail-closed uniqueness.
- AST-anchored patch templates via `oxc-parser` + `magic-string`, preserving captured minified identifiers and never reformatting untouched minified code.
- Explicit duplicate-anchor policy: fail-closed with all match positions reported, resolved by scope narrowing, `expect: "all"`, or per-site targets/variants.
- Post-patch invariants including a syntactic/call-chain proof for `publish-route`.
- Unified single-pass gate report (`report.json`), `--strict` fail-closed build, and `diagnose`/`rebase` workflow.
- Differential parity: v2 on frozen old stock `50f8678c` must reproduce the v1 active candidate byte-for-byte.

## Non-Goals / Anti-Goals

- No numeric byte offsets in authored catalog anchors (they are a new form of hardcode). Offsets appear only in generated diagnostic reports.
- No `@babel/*` AST printer (would rewrite minified bundles and break byte determinism).
- No changes to injected runtime JS dependencies: `_patchmods` runtime stays zero-dependency (ADR D-003, PHASE-5-TRACK-B).
- No production use of `@electron/asar`; clean-room TS ASAR codec stays (dev-only oracle allowed with ADR note).
- v2.0 ports the 26 active specs; the perf/trial group is ported only if time permits after active parity, otherwise archived.

## Constraints

- Node >= 24 (local 26.12.1), npm 12.0.2; TypeScript 5.9.3; root prettier 3.10.3 (`format:check` covers all Markdown/JSON/TS).
- D-003 / PHASE-5-TRACK-B: ASAR/devtools Node/TS, Go stdlib-only, no Python production, clean-room ASAR codec.
- `allowScripts: false` on every npm dependency in `asar/v2/package.json`.
- Repack unchanged must stay byte-identical to stock; `replace_file` must match SHA-256 pin; writes must be atomic and outside live Studio.
- `publish-route` must remain in active selection; `crafttool install`/`verify` stay fail-closed without it.

## Approaches Considered

1. **Incremental re-baseline of v1 (chosen previously as A, rejected for v2):** edit the 35 anchors and 15 paths in place. Cheapest now, but guarantees the same breakage next Studio update.
2. **Big-bang v2 with semantic catalog (chosen):** higher upfront cost, converts update breakage into an automated diagnosis plus small reviewed diff. Keeps v1 frozen as oracle so the big-bang is verifiable.
3. **Full JS decompilation / pretty-print rewrite:** rejected; would destroy byte determinism and ASAR integrity compatibility.

## Architecture

### Layout

```
evidence/v2/stock/
  app-32d0f0d4.asar        # frozen new stock, read-only, outside Git
  app-50f8678c.asar        # frozen old stock, parity oracle, outside Git
asar/
├─ v1/                     # verbatim move of current asar/ (src, runtime, specs, test, docs, package.json)
├─ v2/
│  ├─ src/
│  │  ├─ catalog.ts        # Zod schemas, catalog loader, selection closure
│  │  ├─ stock.ts          # ASAR parse/extract/verifyUnchanged + StockIndex
│  │  ├─ resolve.ts        # entry/chunk/symbol/literal resolver + uniqueness
│  │  ├─ anchors.ts        # oxc-parser AST scope + magic-string template application
│  │  ├─ apply.ts          # cumulative planner/applicator, collects all failures
│  │  ├─ gates.ts          # anchor lint, dupscan, signature spans, invariants, unified report
│  │  ├─ diagnose.ts       # MATCH|PATH_MOVED|ANCHOR_DRIFT|CAPABILITY_CHANGED|BROKEN + rebase diff
│  │  ├─ cli.ts            # snapshot|diagnose|rebase|build|verify|report
│  │  └─ types.ts
│  ├─ catalog/
│  │  ├─ catalog.json      # single source of truth
│  │  └─ baselines.json    # pinned stock fingerprints + capability probes
│  ├─ runtime/             # copied v2 loader snippets/modules + generated spec
│  └─ test/
└─ README.md
```

### Catalog Schema (Zod v4)

`catalog.json` top level: `{ schemaVersion: 2, baselines, selection: string[], denyList: string[], specs: SpecV2[], dispositions: Disposition[] }`.

`SpecV2`:

- `id`, `title`, `description?`, `risk: "low"|"medium"|"high"`, `status: "production"|"trial"|"probe"|"retired"`, `dependsOn?`, `conflictsWith?`, `retiredReason?`, `retiredDate?`.
- `targets: TargetV2[]` — discriminated union on `selector`: `entry:<html stem>`, `chunk:<id>`, `symbol:<marker>`, `literal:<leaf path>`, `module:<logical name>`.
- `patches: PatchV2[]`:
  - `scope?`: `{ moduleId?: number, method?: string, property?: string, afterMarker?: string, beforeMarker?: string }` (symbolic range only).
  - `template`: minified-safe pattern with `$v1`, `$v2` identifier captures.
  - `expect`: `"exactly-one"` (default) | `{ "all": number }`.
  - `disambiguate?`: `{ afterMarker?, beforeMarker?, targetId? }`.
  - `variants?`: `[{ when: "<capability-probe-id>", targetOverride?, template?, expect? }]`.
- `invariants?`: `syntax:valid`, `assertContains:<literal>`, `assertNotContains:<literal>`, `publishLabelChain` (AST call-chain proof), `loaderDi:<moduleId>`.
- Dispositions (dupscan allowlist, signature dispositions, short-anchor allowlist) are records in the catalog keyed by `baselineId`, so they expire when baseline changes.

### Key Algorithms

- **StockIndex**: parse ASAR header, verify unchanged repack byte-identical, extract blobs, derive `chunkMap` (webpack runtime map) and `entryMap` (`<script defer src="app://./js/<stem>.<hash>.js">` from `*.html`), index quoted literals and webpack module spans.
- **Anchor resolution**: if `scope.method`/`property` is given, `oxc-parser` locates the exact AST node span `[start,end]`; otherwise find symbolic `afterMarker`/`beforeMarker` window; within that window match `template` by normalizing `$vN` captures to identifier wildcards. Every match records `{ leaf, offset, context }`.
- **Duplicate policy**: 0 matches -> `ANCHOR_MISS`; >1 with `expect: "exactly-one"` -> `DUPLICATE_ANCHOR` listing **all** positions, fail-closed; `expect: { all: N }` requires exactly N matches and patches all; per-site targets/variants give each copy its own identity.
- **Application**: `magic-string` edits each resolved range, cumulative across specs in dependency order; collect every failure into `ApplyResult.errors` instead of aborting on first.
- **Verification**: `node --check` on patched JS leaves; invariant checks; unified dupscan + signature + anchor gate on the same resolved plan; emit `report.json` with numeric offsets for audit.

### Loader Bootstrap v2

Drop hardcoded webpack module IDs from `DEFAULT_ANCHORS`. Main: prepend before the stable `(()=>{` prefix following the license banner in `background.js`. Renderer: resolve `<stem>` via `entryMap` from `editorview.html`/`gameview.html`/`index.html`, prepend before first `(()=>{`. Generated loader spec becomes a catalog artifact derived from `runtime/snippets/*`, not a separately synced truth.

### Cutover

Replace `crafttool.go` `checkAsarGates` and `.github/workflows/verify.yml` with `asar/v2` commands via a single `ASAR_UNIT` constant; update `tools/stock-hashes.json` to `32d0f0d4…` and `asar/v2/runtime/manifest.json` `stockPackage` to `1.20.4825069` only at cutover. Keep `asar/v1` for one release cycle.

## Testing Strategy

- Synthetic-stock property tests: rehash leaf names, rename minified identifiers, renumber webpack module IDs -> v2 still applies.
- Duplicate anchor test: two identical sites -> fail-closed with 2 reported positions; `expect: { all: 2 }` patches both; narrowed scope patches one.
- Differential parity test: v2 build on frozen `50f8678c` equals v1 active candidate byte-for-byte.
- Live-stock strict gate: `v2 build --strict` on frozen `32d0f0d4` with 0 errors, `node --check` on all patched leaves, `publishLabelChain` invariant pass, loader audit pass.
- Root `prettier --check .` and `go test ./...` stay green.

## Risks and Mitigations

| Risk                                                                    | Mitigation                                                                                                           |
| ----------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| Template over-match on minified code                                    | Unique target leaf + symbolic/AST scope + exactly-one gate + post-patch invariants; numeric offsets in report only.  |
| `publish-route` upstream compile-chain refactor cannot be auto-migrated | Hand-port with capability variant and AST `publishLabelChain` proof; human review required in `rebase`.              |
| `oxc-parser` native binding on CI                                       | Pinned version `@oxc-parser/binding-win32-x64` / linux via npm optionalDependencies; Node 24 on `windows-latest` CI. |
| Big-bang migration scope exceeds time                                   | Active 26 specs are the gate; perf/trial group explicitly optional and archived with evidence if deferred.           |
