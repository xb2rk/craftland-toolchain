# Cache/L2/L3 Handoff (2026-12-23)

## What was done (committed)

- `b833483` `fix(cache): simplify layout and log identity miss reasons`
  - L3 layout: `v2/l3/<key[:2]>/<key>/...` (removed legacy nested/compat path).
  - Incremental cache default slot: `v2/inc/...` (studiowrap).
  - Telemetry enriched: `sourcesDigest`, `editorGenDigest`, `editorStable`, `editorVolatile`, `sourceCount`, `editorGenFileCount`, `debug`, `optimize`, `identityChanged` + `cache/last_identity.json` diff.
  - `fccache stats` reports `l3_entries/l3_bytes` and `v2/inc`, `v2/l3`.
  - Installer default slots now only `fccompile.exe` + `fccompile_external.exe` (no `fccompile_external_OB56.exe`).

- `3087f4f` `fix(snapshot): canonicalize editorgen symbol digest for l3 identity`
  - Canonicalized `EditorGenSymbol.json` registration-suffix noise when scanning EditorGen (uses existing `generation.NormalizeSymbolBytes`).

- `6cb8cf7` `perf(l2): key graph cache by imported assembly deps`
  - L2 graph key split into global env/decl digest + imported assembly dep digest.

- `0b6d5c9` `perf(l2): dependency-precise graph cache invalidation`
  - L2 per-graph key uses `L2GlobalDigest` (env + all non-graph `.fcc/.fcgt` decls, fail-closed) + per-graph `L2AssemblyDepDigest` + per-graph `L2DeclDepDigest` over transitive imported project-graph closure.
  - Fail-closed: unproved import => no L2 reuse for that graph.
  - Added tests proving unrelated graph/decl changes do not miss unaffected graphs while true imported dependency changes do.

- `91e0522` `fix(cache): key l3 identity by semantic editor snapshot`
  - Added `EditorSnapshot.SemanticDigest()` (compiler-consumed semantic fields; excludes raw EditorGen file hashes / raw volatile-stable strings).
  - `snapshot.Load` computes `EditorGenSemanticDigest`; `contract.Identity()` uses it for L3 key (`EditorGenDigest` semantic, `EditorGenRawDigest` for audit; fallback raw when missing).
  - Verify prefers semantic digest (accepts no-op Studio regen when semantic same).
  - Telemetry records `editorGenRawDigest`.

- `ec08ea8` `fix(asar): stabilize editorgen resource ids on every regen`
  - Generalized existing `editorgen-trace` spec: `fcStable=true` (not project/flag gated), added to `asar/specs/active.json`.

- `5ca484d` `fix(asar): guard undefined fcMode in editorgen trace hook`
  - Fixed latent ReferenceError (`FCC_BUILD_KIND:fcMode` when `fcMode` undefined).

## Evidence (PVZ, real Studio runs)

- Before semantic+asar fix: L3 misses every run. `sourcesDigest` stable, but EditorGen changed every run (`editorGenDigest/editorStable/editorVolatile` churn).
- After `91e0522` (semantic key) but before asar stabilization: miss still happened, but telemetry proved **semantic EditorGen digest also changed** (real semantic drift, not raw noise).
- After asar stabilization (`ec08ea8`/`5ca484d`) and Studio restart (runs around 19:05:08Z-19:06:51Z, `sourcesDigest=67eeb7d1...` stable):
  - Run 1: compile 7851ms, miss (sources changed vs previous baseline).
  - Run 2: compile 6309ms, miss; `editorVolatile` stayed the same (`generation:6ae6137c...`) but `editorStable`/semantic changed once.
  - Run 3: **cache hit 941ms** (`emitter-cache-hit`, same identity key).
  - Run 4: **cache hit 911ms**.
  => L3 hit is working/stable after settle.

## Root cause (audited)

- `app.asar` (`js/editorview.31a63902.js`) `CompileInternal()` deletes `compiled/` + `editorGen/` and regenerates EditorGen every compile.
- `GenerateEditorLib()` writes `EditorGenLib.fcc`, per-root-package `.fcc` (except `ff`), `EditorGenSymbol.json`.
- `GenerateSymbolFile()` builds NameSpace from `MG()` (`NamespaceId/NamespaceIntId/UIDSeed=GetMaxTypeIdAsSeed()+1`) and live project state.
- Volatile drift came from random resource IDs per regen (`GenerateGraphMapEnumSymbol` uses `Math.random()` IDs; `ERes*/Res` treated volatile by compiler symbol fingerprint). The asar patch stabilizes collected resource IDs deterministically.

## Next steps (recommended)

1. **Observe settle miss**: capture two `Temp/UGCLanguage/editorGen` snapshots around the one remaining stable-drift miss (run1->run2 pattern) and diff semantic fields to identify which non-ERes field changed (UIDSeed/namespace/component/graph order?).
2. **Generalize stabilization safely** (asar): if drift is from another deterministic-but-regenerated ID source, extend ID-preserving/stable generation with fail-closed guards (only when logical identity unchanged). Do not randomize/hardcode.
3. **L2 telemetry**: expose graph cache hit/miss/store/corrupt counts in studiowrap telemetry/profile (currently only visible in compiler profile). Needed to prove warm incremental benefit when L3 misses.
4. **.fcc/.fcgt precision**: if needed, move non-graph decl invalidation from global to symbol/type reference footprint (bind/lower) — only with fail-closed proof.
5. **Hot-reload/session**: add in-memory compiler session/daemon (reuse parsed snapshot/index/L2) for Studio compile loop; keep disk cache as durable layer.
6. **Standalone EditorGen generator (long-term)**: parity project against Studio-generated EditorGen (golden raw+semantic diff). Only enable when identical/fail-closed.
7. **Install script**: `npm run install:asar` failed in this shell due PS `Get-FileHash` incompat; manual build+copy used. Fix script for PS5/WinPS compatibility.

## Notes / cautions

- Do not loosen L3 key heuristically. Semantic-same hit is correct; semantic-different miss is correct.
- Do not commit unrelated `asar/runtime` / `asar/docs` worktree changes.
- Stock app.asar backup is `resources/app.real.asar` (verified). Patched app.asar currently applied.
