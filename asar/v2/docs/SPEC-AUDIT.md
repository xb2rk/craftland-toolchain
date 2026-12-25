# Spec Audit (2026-12-25)

Per-spec inventory of the v2 catalog against frozen baselines
`1.20.4813431` (`50f8678c…`, old) and `1.20.4825069` (`32d0f0d4…`, new).
Verdicts: **KEEP** (still needed), **RETIRE** (upstream made it moot),
**SLIM-CANDIDATE** (partly overlapped upstream, needs a trace test),
**TEMPLATE-CANDIDATE** (works today, literal identifiers are rename-fragile),
**UX-DECISION** (preference, not correctness), **PORT-CANDIDATE** (outside the
current selection, anchors still present on the new baseline).

Method: for every v1 spec, count replacement anchors present per stock
(resolved through `chunk:`/`name:`/leaf-prefix on each baseline), inspect the
surrounding new-stock code for behavior changes, and check the v2 catalog for
identity patches (`find === replace`).

## Active catalog (25 selected + 1 retired)

| Spec                                | Why it exists                                                                                                             | Upstream delta in 1.20.4825069                                                                                                                                                                                                                                                                                                                             | Verdict                                                                            |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| `loader`                            | Injects `_patchmods` runtime into main + renderer entries                                                                 | Entry module IDs renumbered (gameview `363:`→`1605:`); v2 resolves entries from HTML instead                                                                                                                                                                                                                                                               | KEEP                                                                               |
| `loader-protocol-hook`              | Routes `app://` handler through loader `wrapProtocol` (kill-switchable)                                                   | Handler text unchanged                                                                                                                                                                                                                                                                                                                                     | KEEP                                                                               |
| `ui-fc-killswitch`                  | Bridges Build cancel to compile cancel + kills child compiler; stock cancel is flag-only                                  | `CompileInternal` gained `refreshFcProjFile()` head; killswitch patches it first, publish-route chains after it                                                                                                                                                                                                                                            | KEEP · TEMPLATE-CANDIDATE (literal `Ha`/`Ge` in replaced text)                     |
| `ui-loading-cancel-wiring`          | Wires `cancelObject` into Build/Run/AddClients progress so Cancel actually stops the flow                                 | Build dialogs restructured (progress keys/events renamed); Show receivers changed (`P`→`b`, etc.) — re-anchored, 2 patches templated                                                                                                                                                                                                                       | KEEP · TEMPLATE-CANDIDATE (8 remaining literals in common/debugView copies)        |
| `ui-build-run-busy-guard`           | Overlapping Build calls queue (wait-then-rerun); RunGame blocks only a second concurrent run (`__fcRunActive` + watchdog) | Trace 2026-12-25: editorview `Compile` returns `Ha.o6` when `isCompiling` and `CompileForBuild` waits on `compilingPromise` in **both** baselines, but the Build _service_ has no reentrancy guard. Follow-up trace found the hard-block/C2 path cancelling Publish (`Publishing canceled…`) and a latchable `_building` flag — fixed same day (see below) | KEEP (wait-then-rerun semantics; see follow-up trace)                              |
| `ui-projectloading-minimize`        | Minimize button + corner progress pill for ProjectLoading                                                                 | Component text largely unchanged; patches 5→7 are chained (patch 7 rewrites patch 5's output)                                                                                                                                                                                                                                                              | KEEP (UX + cancel semantics when no `cancelObject`)                                |
| `ui-controls-no-expand-on-hover`    | Stopped Controls/ObjectSelect hover-expand stretching the layout                                                          | Upstream redesigned hover: Controls default `expandOnHover:!0` removed, ObjectSelect `!0`→`1e3` delay, `registerExpandOnHover` call removed, getter became numeric delay. 4 of 9 patches were identity no-ops on the new baseline                                                                                                                          | **RETIRED 2026-12-25** (remaining 1s-delay suppression accepted as stock behavior) |
| `ui-window-console-overview-toggle` | Toggle Console/Overview panels from Window menu                                                                           | Menu/title literals unchanged                                                                                                                                                                                                                                                                                                                              | KEEP (UX)                                                                          |
| `ui-tab-drag-wiring`                | Panel tab drag between dockers                                                                                            | Tab component text unchanged                                                                                                                                                                                                                                                                                                                               | KEEP (UX)                                                                          |
| `ui-tab-close-buttons`              | Close buttons on panel tabs                                                                                               | Unchanged                                                                                                                                                                                                                                                                                                                                                  | KEEP (UX)                                                                          |
| `ui-compact-topbar`                 | Compact top bar                                                                                                           | Unchanged                                                                                                                                                                                                                                                                                                                                                  | KEEP (UX)                                                                          |
| `ui-compact-tabbar`                 | Tab bar height 31px→26px                                                                                                  | Scoped CSS hash changed (`c2d1ddae`→`508eb1c4`); now a `$x` token template                                                                                                                                                                                                                                                                                 | KEEP (UX)                                                                          |
| `ui-gameview-toolbar-hide`          | Hide GameView toolbar behind a chevron                                                                                    | Gameview entry restructured (new first module); toolbar markup/CSS hash changed — CSS patch templated                                                                                                                                                                                                                                                      | KEEP (UX)                                                                          |
| `ui-gameview-panel-toggle`          | Panel toggle affordance in GameView                                                                                       | Unchanged                                                                                                                                                                                                                                                                                                                                                  | KEEP (UX)                                                                          |
| `ui-debug-menu`                     | Developer submenu in Debug menu                                                                                           | Menu literal unchanged                                                                                                                                                                                                                                                                                                                                     | KEEP (dev aid)                                                                     |
| `ui-window-panel-toggles`           | Window-menu panel toggles (Timeline/Performance)                                                                          | Literals unchanged                                                                                                                                                                                                                                                                                                                                         | KEEP (UX)                                                                          |
| `ui-layout-reset-per-type`          | Reset layout per window type instead of global                                                                            | Layout reset code unchanged; exact-find copies in debug/dyn-profiler views covered by dupscan dispositions                                                                                                                                                                                                                                                 | KEEP                                                                               |
| `ui-build-success-toast`            | Success toast instead of confirm box                                                                                      | Build-success path literals unchanged                                                                                                                                                                                                                                                                                                                      | KEEP (UX)                                                                          |
| `ui-layout-autosave-editor`         | Persist editor layout automatically                                                                                       | Layout save calls unchanged                                                                                                                                                                                                                                                                                                                                | KEEP                                                                               |
| `ui-layout-autosave-gameview`       | Persist gameview layout automatically                                                                                     | Unchanged                                                                                                                                                                                                                                                                                                                                                  | KEEP                                                                               |
| `ui-saveproject-chunking`           | Chunk long saves so the UI yields                                                                                         | Save path unchanged                                                                                                                                                                                                                                                                                                                                        | KEEP                                                                               |
| `ui-build-phase-yields`             | Yield between export phases so cancel lands between phases                                                                | Phase calls renamed locals (`Z`→`Y`, `j.Q`→`Z.Q`, `be`→`Pe`); 2 patches got variants, rest literal-stable                                                                                                                                                                                                                                                  | KEEP · TEMPLATE-CANDIDATE                                                          |
| `editorgen-stable-ids`              | Deterministic EditorGen IDs so L3 cache survives regeneration; mode-gated off for publish/build                           | Stock still generates random IDs; `Oo`→`Ao` namespace rename on the symbol-file patch (templated)                                                                                                                                                                                                                                                          | KEEP (critical for cache)                                                          |
| `publish-route`                     | Threads `fcMode` → `FCC_BUILD_KIND` so Publish/Build route stock-direct                                                   | Stock still emits no label. Compile chain identifiers renamed (`Oo`→`Ao`, `Oi`→`Ai`, catch vars); 4 patches templated, AST invariant guards the chain                                                                                                                                                                                                      | KEEP (critical)                                                                    |
| `io-load-yields`                    | Memoize stat/md5 + throttled progress on project load (sampled IO hot spot)                                               | Load path code unchanged                                                                                                                                                                                                                                                                                                                                   | KEEP                                                                               |
| `io-purge-fast`                     | One Dirent walk instead of per-node ExistsSync+StatSync in `purgeDeletedFiles`                                            | Unchanged                                                                                                                                                                                                                                                                                                                                                  | KEEP                                                                               |

Notes:

- The only identity (`find === replace`) patches in the catalog were the four
  Controls-layout/editorview patches of the now-retired
  `ui-controls-no-expand-on-hover`.
- UX-only specs (compact bars, tab wiring, toolbar hide, window toggles,
  debug menu, success toast, projectloading minimize) have no upstream
  equivalent and no correctness risk; dropping any of them is a product
  preference, not a technical necessity.

## Outside the selection (v1 catalog, candidates)

| Spec                                                                                                    | Why it exists                                                     | New-baseline state                                          | Verdict                                                                     |
| ------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------- | ----------------------------------------------------------- | --------------------------------------------------------------------------- |
| `log-noise`                                                                                             | Filters MapLoadingProgress/Invalid-gfile/Unity log spam at source | 8/8 anchors present                                         | PORTED as trial (dupscan dispositions for gameview copy)                    |
| `no-throttle`                                                                                           | Disables Electron background throttling (minimize freeze)         | 1/1 present                                                 | PORTED as trial                                                             |
| `project-create-refresh`                                                                                | Refreshes file list after CREATE import                           | 1/1 present                                                 | PORTED as trial                                                             |
| `ui-stoprun-grace` (trial)                                                                              | 3s grace before Dispose/kill so LocalDB/DataStorage flush         | 3/3 present                                                 | PORT-CANDIDATE (needs gameview behavior test)                               |
| `gv-localdb-harden` (trial)                                                                             | Atomic tmp+rename LocalDB writes, guarded parse/quarantine        | 0/3 anchors present — gameview LocalDB surface restructured | REWRITE-CANDIDATE (re-investigate surface first)                            |
| `ui-save-compile-guard`                                                                                 | Compile-on-save guard in editorview                               | 0/1 present — the listened anchor is gone                   | DROP-CANDIDATE pending trace (likely superseded by killswitch + busy-guard) |
| cache-server family, `atlas-parallel`, `gif-png-material`, `ui-compile-signature-skip`, `server-tuning` | Various retired experiments                                       | Anchors mostly still present                                | Stay retired/deny-listed (ADR-004); presence is not a reason to revive      |

## Perf group (not in v2 selection yet)

Why the group exists: Studio's build/package pipeline is sequential and
synchronous — PVR encodes per platform, mesh reads one by one, atlas
re-merged every build, package saving synchronous, texture sources re-hashed.
Each spec parallelizes or skips redundant work while preserving output order.

### P1 — low risk, port first (order-preserving parallelism)

| Spec                     | New-baseline anchors           | Notes                                                                                                                                                                                           |
| ------------------------ | ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `bus-else-parallel`      | 1/1 in chunk:6907              | Read Material+PVR concurrently, flush in order. PORTED as trial.                                                                                                                                |
| `mesh-parallel`          | 1/1 in chunk:6907              | Bounded-4 mesh reads. PORTED as trial.                                                                                                                                                          |
| `pvr-parallel`           | chunk:1370 1/1; chunk:2650 0/1 | **Investigated**: upstream already parallelizes platform texture conversion in chunk:2650 via `tt()` allSettled helper — 2650 target dropped as obsolete. PORTED as trial with chunk:1370 only. |
| `mesh2collider-parallel` | ED/E copies 2/2; gameview 0/1  | Gameview target rewritten for the new loop shape (index-ordered Meshes push; non-mesh cases stay sequential). PORTED as trial; ED stays log-only.                                               |

Porting rule for P1: one spec at a time, `status: trial` in the catalog,
build a sample project with stock vs patched and require byte-identical
output, record wall-time before/after. Only then add to `selection`.

### P2 — medium risk, after P1

- `atlas-skip` (7/8 anchors; gameview callsite drifted): fingerprint-gated
  atlas/PVR skip. Needs invalidation tests (change a sprite pixel → must
  re-merge) and the known GIF frame-extraction caveat from v1 dispositions.
- `texture-pack-stat-skip` (0/1 literal path): re-resolve via `chunk:` and
  re-anchor; avoids source md5 on warm visits.
- `sprite-import` (9/9 anchors): verify metadata/registration before CREATE.

### P3 — high risk, only with an equivalence harness

- Tier3 async package family (`atlas-tier3-await`, `-package-fp`,
  `-prepare`, `-sweep` anchors present; `-dogzip` 0/1 after a class rename):
  changes package-save semantics (async, fingerprints, sidecars). Requires
  byte-identical package output on a sample project across repeated builds.
- `scene-cow-p1` / `scene-gzip-stash-p2` (anchors present): copy-on-write
  and gzip-stash memory optimizations; require memory + output checks.

## Improvements still available in asar/v2

1. **Template-upgrade the remaining fragile literals** (loading-cancel
   common/debug copies, killswitch, phase-yields, io-load): only where the
   template renders identically on both baselines (parity test is the gate).
2. ~~**Slim `ui-build-run-busy-guard`~~ Traced 2026-12-25 (see below): keep as-is.
3. ~~**Port the three editor PORT-CANDIDATEs**~~ Done 2026-12-25 (see below).
4. **Keep the audit current**: when a future stock lands, re-run the anchor
   presence count per spec and update verdicts here before re-anchoring.

## Ported 2026-12-25 (trial, not in default selection)

Added to the v2 catalog as `status: trial`, strict-building individually on
both frozen baselines (`ported-specs.test.ts`):

- Editor: `log-noise` (dupscan dispositions for its intentional gameview
  copy), `no-throttle`, `project-create-refresh`.
- Perf P1: `bus-else-parallel`, `mesh-parallel`,
  `mesh2collider-parallel` (gameview target rewritten for the new loop;
  ED copy stays log-only semantics).
- `pvr-parallel`: chunk:2650 target **dropped as obsolete** — upstream
  1.20.4825069 already parallelizes platform texture conversion there via
  its `tt()` allSettled helper. Only the chunk:1370 target is ported.

Promotion to the default selection still requires the live equivalence run
(sample project built in Studio with stock vs patched candidate: identical
output, wall-time recorded). The `trial` specs are inert until selected.

## Busy-guard trace (2026-12-25)

Question: can the `_building` half of `ui-build-run-busy-guard` be dropped
because upstream now serializes compiles?

Findings on both frozen baselines (editorview `Compile`):

- `Compile()` returns `Ha.o6` ("already compiling") when `isCompiling`, and
  `CompileForBuild()` awaits any in-flight `compilingPromise` before
  starting a new compile. `compilingPromise`/`WaitCompileIdle()`/
  `buildScopeCount` exist in **both** `1.20.4813431` and `1.20.4825069` —
  not a new-baseline addition (corrects the first audit pass).
- That serialization lives in the editorview compile class. The Build
  _service_ separately does `SaveProject → OnBuild → _OnBuild` (chunk:2650)
  with no reentrancy guard and shared instance state (`isCanceled`).
  Two overlapping service-level `Build()` calls both save and enter export
  phases concurrently; the compile-level wait only serializes the final
  compile step.
- `RunGame` overlap (common~ / debugView copies) has no upstream guard;
  `__fcRunActive` is the only cross-copy signal.

Verdict: **keep `ui-build-run-busy-guard` whole**. Slimming `_building`
would re-expose service-level concurrent builds; the guard's error toast is
also better UX than a silently queued second full build.

### Follow-up trace (2026-12-25, user report: Run/Publish cancelled)

Full caller trace on the new baseline:

- Editor `Compile(!1,!0)` fires from `OnEvtProjectLoaded` (awaited) and
  `OnEvtProjectBeforeSave` when the save is not `programic`
  (fire-and-forget) — this is the save-UI-triggered compile.
- Run (`RunGame`, common~/debugView) and Publish (`TryBuild`) both go
  through the Build **service** `Build(t)` → `SaveProject(programic)` →
  `OnBuild → Export → CompileForBuild` (waits `compilingPromise`) →
  `CompileInternal → CallCompiler` (where compile-dedupe sits).

Two defects found:

1. **publish/dedupe epoch cancel:** a queued CallCompiler whose epoch moved
   because of a background `GenerateEditorLib` regen (typical when a UI
   save races a Run press) returned
   `Error("compile-dedupe: cancelled while queued")` to the foreground
   caller. Fixed in the runtime module: regen-epoch moves now reschedule
   (recompute key, spawn fresh); only a genuine `CancelCompile` while
   queued drops the call (`cancelGen` split by cause).
2. **busy-guard `_building` latch + hard cancel:** the previous patch
   cleared `_building` only on the happy paths — a throwing
   `SaveProject` latched it forever, and any overlapping Build (including
   Publish's `TryBuild`) was short-circuited with the C2 cancelled
   sentinel, which Publish surfaced as `Publishing canceled, you may
republish if needed.`. Fixed in the spec: a second `Build` now awaits
   the in-flight build promise and then runs fresh (force re-run), and
   `_building` is cleared in a `finally` on every path. `__fcRunActive`
   gained a token watchdog (30 min) so it can never latch if an exception
   escapes before RunGame's try/finally; the already-running message now
   says what to do.

Parity re-baselined again: old-stock candidate sha
`1a1dc0a2d6d3543cbda51b8fb1762705f362c27e6cd0c02d626d97798c5eed52`
(only `js/common~.070a6b7d.js` + `js/debugView.736d5621.js` differ from the
previous pin; the parity test builds its v1 oracle from the converted spec).

## UX review (2026-12-25)

Upstream editor chrome barely changed between baselines: editorview gained
one FE string (`FE_56A_TY_STREAMING_UNLOAD_DISTANCE_OFFSET`); gameview gained
new _widget_ types (ScrollView/EasyList/Prefab reference), not editor chrome.
Tab context menus already offer Close/Close Right/Close Other/Save
Current/Save All/Location — no gap there. Console already exposes
`evt.console.clearLog`. Panel maximize does not exist upstream (double-click
a file tab opens the resource), and implementing docking maximize is a layout
feature, not a safe text patch.

Implemented from this review (trial, not in default selection):

- `ui-gameview-fullscreen-btn`: GameView already implements
  `toggleFullScreen()` (registered as the `unity_full_screen` command, Esc
  exits) but has no toolbar button. The spec adds a Max-icon button as the
  first item of the commands row. Strict-builds on both baselines, including
  chained after `ui-gameview-toolbar-hide`.

Kept as-is after review: all other UX specs (compact bars, tab wiring/close,
toolbar hide, panel toggles, debug menu, success toast,
projectloading-minimize, layout autosave/reset). None were absorbed
upstream; none are cut without a product decision.

## Cache-related inventory (compile/build, 2026-12-25)

Still missing from upstream, already covered by the toolchain:

| Mechanism                       | Where                 | Covers                                                                                               |
| ------------------------------- | --------------------- | ---------------------------------------------------------------------------------------------------- |
| `compile-dedupe` runtime module | `_patchmods` manifest | Serializes/coalesces/memoizes preview compiler spawns by content key; publish/build bypass by design |
| `cache-uptodate` runtime module | `_patchmods` manifest | mtime fast-path for `CheckCacheUpToDate` (audio/texture/terrain reimports)                           |
| `editorgen-stable-ids`          | catalog (active)      | Deterministic EditorGen IDs so compiler L3 hits survive regeneration                                 |
| `io-load-yields`                | catalog (active)      | 30s memo of stat/md5 fingerprints + throttled progress on project load                               |

Candidates not yet ported (the remaining cache wins):

- `texture-pack-stat-skip` (P2): skip PVR repack when stat+format unchanged.
- `atlas-skip` (P2): fingerprint-gated skip of atlas merge / WebGL PVR.
- Tier3 package fingerprint family (P3): reuse packaged output across builds.

Retired with measurements (do not revive without new evidence):
`startup-cache` module (0 hits in two live sessions), `freeze-guard`
module (0.5% hit rate), cache-server family (ADR-004 deny-list).
Compiler-side L1/L2/L3 caches live in the repo compiler, not app.asar;
Publish routes stock-direct, so app-side atlas/package caches above are the
only Publish-path cache wins available.

## Publish panel minimize (2026-12-25)

The publish/build progress panel is a separate component from ProjectLoading
(editorview `wm` render, class `xm`; titles FE_40A_B_SETTING_BUILD /
FE_0_HW_TIP_WAIT_PUBLISH), so `ui-projectloading-minimize` never applied to
it and publishing showed a blocking panel with only Cancel. Added trial spec
`ui-publish-minimize`: minus button beside Cancel, panel hides behind a
fixed corner pill (step text + percent) that restores on click. Anchors are
identical on both frozen baselines; strict-builds solo and chained after the
active selection.

## Autosave compile suppression + compile purpose (2026-12-25)

Trace (new baseline, editorview): the only `.Compile(` callsites are the
awaited compile on project load and the fire-and-forget
`OnEvtProjectBeforeSave` listener (`e !== programic && this.Compile(!1,!0)`).
All other before-save listeners only persist their own state.

- New trial spec `ui-autosave-no-compile`: gates that listener behind
  `globalThis.__fcAutosaveCompile === true` (default off), so auto-save /
  UI-save persists files and assets without spawning fccompiler. The
  project-loaded compile and every foreground compile (Run/Publish/manual
  build) are untouched; set `globalThis.__fcAutosaveCompile = true` in a
  renderer console to restore stock behavior.
- `compile-dedupe` now derives `FCC_COMPILE_PURPOSE` from the publish-route
  kind label (`editor` for direct/background compiles, otherwise the kind:
  `preview`/`build`/`publish`; an existing env value wins) and stamps it
  into the spawn env. The slot wrapper records it as telemetry `purpose`
  only — routing is unchanged. The dedupe key normalises
  `editor`/empty kind to `preview`, so a foreground Run can reuse an
  identical editor compile result instead of recompiling.
- Foreground semantics from the previous fix stand: regen-queued compiles
  reschedule instead of failing; only a genuine `CancelCompile` drops a
  queued call; busy-guard Build waits then re-runs.

## Log panel performance (2026-12-25)

New trial spec `ui-log-panel-perf` (all LogInfo copies: common~ED,
common~LP, gameview; both LogViewers: ED, gameview):

- `getLogs()` caches the filtered list + per-type counts in a WeakMap keyed
  by queue length/head/tail ids + search keyword + category filters +
  categoryVersion; `viewCount` slices per call, so repeated publishes and
  page jumps no longer refilter 1000 lines each time.
- `isMatchLog` caches the translated lowercase text per log object
  (WeakMap), removing per-filter `$t` + `toLowerCase()` over the queue.
- `watchLogInfo` coalesces publishes: at most one `getViewLog` per 50ms
  trailing window instead of one full refilter+render per log line.
- Filter/search changes while parked at the bottom jump `viewCount`
  straight to the queue end in one render; `handleNextPage` likewise jumps
  to the end instead of staircase-paging +50 every ~300ms probe tick.
  This removes the visible stagger-to-latest on filter toggles.

Not done here (follow-ups if still laggy): tail-anchored rendering
(latest window first, prepend on scroll-up) and true virtualisation.
Behavioral tests instantiate the transformed methods from the spec
(`log-panel-perf.test.ts`).

## RegisterAsset dialog + Assets panel performance (2026-12-25)

Traced surfaces (new baseline): the Resource Registration dialog is the
`ResourceRegisteration` component (editorview) — aside tree of registration
categories, and `ResourceContent` listing the selected category's entries
(`currentItem.children`). The Assets panel (`vd`/`op`) is the file browser.

Findings:

- `ResourceContent` rendered **all** filtered children, each mounting a
  `GFileSelector` + `ScriptNameInput`; search lowered every `scriptName`
  per keystroke with no debounce. Worse, row handlers received the
  **filtered** index but indexed the **unfiltered** children array —
  selecting/renaming while searching edited the wrong entry.
- Assets panel: `updateFileNodes` BFS used `Array.shift()` (quadratic) and
  re-lowercased every name per keystroke with no debounce on the keyword
  commit; `sortedData` re-decorated (`GetSize`/`GetLastModifiedTime`/`$t`)
  and re-sorted the whole list on every access and reset `pageNumber`
  inside the getter; the table view rendered all rows.

New trial spec `ui-asset-search-perf` (editorview only):

- Registration list: debounced applied search term (150ms on large lists,
  immediate on small lists/clear), lowercase search caches for scriptName
  and file path, render window capped at 80 rows (reset on every applied
  search change, growing by 80 on scroll-to-bottom), handlers now receive
  the item object
  (wrong-entry bug fixed), and drag-to-reorder via a grip handle
  (splice move + dirty + `onDataChange`, same persistence path as
  add/delete; disabled while searching). Children order is persisted
  registration data, so reorder is meaningful there.
- Assets panel: keyword commits debounced 200ms (empty immediate),
  index-pointer BFS with lowercase name cache, `sortedData` memoized in a
  WeakMap keyed by `fileNodes` identity + sort settings (page reset only
  on cache miss), table view paginated like the grid.

Not done: true virtual scrolling (window grows on scroll instead), and
reorder in the Assets panel (order there is derived from sort settings,
so reorder would need a persisted manual-sort mode — deferred).
Behavioral tests instantiate the transformed methods from the spec
(`asset-search-perf.test.ts`).
