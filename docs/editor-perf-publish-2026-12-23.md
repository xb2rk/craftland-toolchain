# Editor perf publish notes (2026-12-23)

Main is the release line: default builds must be safe for outsiders to
build and use. Measurement-only probes/telemetry and candidates without
a felt, measured win stay off the default publish path. Trial specs
remain in the catalog for A/B testing; they are not selected by
`asar/specs/active.json` unless promoted here.

## Promoted into the default publish set

- **`io-purge-fast`** — `purgeDeletedFiles` previously probed every
  GFile tree node with `ExistsSync`+`StatSync` on each project load
  (top sampled IO caller). One Dirent walk builds the existence map;
  decisions become lookups; any failure falls back to stock logic.
  Live result: purge signatures disappeared from top IO stacks and
  load-phase lag dropped roughly 3x on PlantsVsZombiesFCC.
- **`io-load-yields` (throughput form)** — fingerprint module 74310
  memoizes stat + full md5 result (was recomputed in ve() prepare,
  loadLastExistingFiles and _importSingle for the same files),
  `GetTotalFileCount` walks with Dirent, load progress callbacks are
  throttled to 50ms. No macrotask yields during initial load: scene
  and assets do not exist yet, so mid-load responsiveness has no
  value and yields only add hops (v1/v2 responsiveness variants were
  measured insufficient and are not shipped).
- **compile-dedupe epoch guard + aligned key** — any
  `GenerateEditorLib` regen invalidates the memoize, so stale compiled
  outputs cannot pair with fresh EditorGen registration IDs (the
  signature-skip HUD failure class). Key uses compiler content hash
  (recopies keep identical bytes), registration-normalized
  `EditorGenSymbol.json` (same canonicalization as the Go compiler),
  fcconfig content, `.fcg/.fcc` stamps and `.ecad` content hashes.

## Retired (kept in tree as records, not loaded by default)

- **`ui-compile-signature-skip`** — live HUD breakage: signature hits
  skipped the spawn after EditorGen regen and paired new registration
  IDs with stale compiled output (`HudAssetID is empty`). See
  `asar/specs/retired/ui-compile-signature-skip.spec.json`.
- **`startup-cache` runtime module** — removed from the default
  manifest. Measured 0 hits in two sessions (working set ~120MB vs
  64MiB cap; OS page cache already serves these reads).
- **`freeze-guard` runtime module** — removed from the default
  manifest. Negative-only caching measured 592 hits / 128,903
  `existsSync` calls (0.5%).

## Held back from the default publish set (trial, test before promoting)

These exist as specs/modules on the audit branch and may return only
after a clean, felt A/B win with no visual regression:

- `trial-visit-yields` — smoother during export visit, but does not
  cut total build time; single-resource blocks remain inside pacItem.
- `io-prepare-concurrency` (ve workers 4→12) — no clean wall-time
  proof yet.
- `mesh-parallel`, `bus-else-parallel`, `mesh2collider-parallel` —
  live-clean in single sessions, but no felt speedup on warm NVMe;
  promote one at a time if a cold project shows a win.
- `atlas-skip` + tier3 + `pvr-parallel` — no regression observed, but
  atlas did not collapse back-to-back; `.fc-atlas-pvr.json` has never
  been written on either test project (W3). Needs its own probe.
- `io-stat-share` — ~48-70% in-session stat hit rate but no clear
  open-time win; v1 caused a library-cache ENOENT hang (async deletes
  were not invalidated). v2 fixes that path; re-test before enabling.
- `io-meta-share`, `io-index-cache`, `io-import-batch`,
  `io-import-direct` — index fast-path counts are high (Dig 654 fast
  - 976 direct of 1,796; PVZ ~89%), but this is the highest-risk tier
    (serialized tree reconstruction) and needs complete-tree + in-game
    visual acceptance on both projects before promotion.

## Probe/telemetry hygiene for release builds

- Release candidates must not select probe specs (`trial-timing`,
  `gv-load-probe`, `ui-tab-profile`, `ui-yield`, `sig-probe`).
- Deployed `_patchmods` must not enable telemetry options (`dlog`,
  `stack`) and must not carry the `read-probe.enabled` sentinel.
  Audit modules (`audit-longtask`, `audit-export-marks`,
  `io-stat-share`) are not in the default manifest.
- Warn: `npm run install:asar` / `install:studio` always rebuilds
  from `active.json` (the release set). To test a trial candidate,
  build it explicitly and copy `dist/cand-*.asar` over
  `resources\app.asar` after closing Studio; do not run the install
  scripts in between or they overwrite the candidate with production.

## First clean publish candidate (P1)

Built strict on stock from the release branch with only the promoted
set above (no probe specs selected):
SHA-256 `7e5dd798b936c4e089b7fa209a68e09f0285a5ba20b2ec6f0b59e062570e22a1`.
Verified: spec schema/validate clean, asar suite green, loader audit
green, candidate contains the io markers and no trial-time/index
probe markers. Apply by copying the candidate over
`resources\app.asar` after closing Studio (with a backup), then sync
the cleaned runtime manifest (no `dlog`/`stack`, no read-probe
sentinel). Do not use `npm run install:asar` to apply trial
candidates — it rebuilds the default active set.

**P3** (adds the FERuntime hook): the first hook lived only in
`packagePrebuild`, which Publish/Build does not call (mode
`prebuild` only). Live Publish on PVZ therefore produced no report.
P3 also hooks `packageFERuntimeGameData` — the shared tail for
FERuntime/Build/release modes — using the same `downloadDesc`
object. SHA-256
`3e160723c74692bbebfa09bccf59d0f85445aa0097a4b007f2d8267b53d5e6bf`.

**P4** fixes the FERuntime hook: `r` is not the project module in
that scope (it is a module import), so `r.GetTempPath()` threw and
the fail-safe swallowed the whole report. The hook now resolves the
project module via `a.V.Get(l.B)`. SHA-256
`728d2d2d0029b42805ed9c487c0f79ec5576933aad5b69d8a0b5b467fc07b603`.

**P5** adds the reconciliation fields: per-package × per-platform
gross bytes, mask histogram, shared-library (`fab_*`) unique bytes
per platform, `adjustedBytes` (unique minus shared) and
`downloadBytes` (adjusted plus the matching game-data length).
First live PVZ numbers (P4, Build mode): Android 17.47MiB /
iOS 18.59MiB unique FileList bytes vs Craftland-side sizes around
14–15MB (Android emulator 14.76MB) — the gap is the shared-library
slice plus store-side counting differences, which P5 makes directly
visible. SHA-256
`75ef789a4f77f3c17fb5506043b5b8677ffcb036d0574cd5279573b4225a6f20`.

**P6** fixes the prebuild hook scope bug: inside
`packagePrebuild`, an inner `let r = new L.ju(...)` shadows the
project module, so the hook's `r.GetTempPath()` threw and the
fail-safe swallowed the report (live: Pre-release Package produced
`Temp/Prebuild/package.zip` but no `[pkg-size]` line). The hook now
resolves the project module via `a.V.Get(l.B)`, same as the
FERuntime hook. SHA-256
`fabc92fcd4d747254e3e5e9ad0fe6b2efd6c12265a262b70e84ad78d2ac789b1`.
First P5 live numbers (PVZ Publish): Android unique 17.92MiB,
shared `fab_*` slice 6.40MiB, adjusted 11.52MiB; iOS unique
19.05MiB, shared 7.98MiB, adjusted 11.06MiB — store/emulator sizes
(14.76MB Android, ~14-15MB iOS) sit between adjusted and gross, so
the shared-library inclusion rule still needs the client-side
`GetNeedDownloadSize` audit to pin down exactly.
Stock's own `Temp/PackageHistory/*.prl.csv` (per-resource
`Package,UUID,Type,SHA1,Size`) cross-checks the payload level:
PVZ release `sumSize` 33.57MB across all platform variants
(AutoPlatformed textures 24.42MB summed over 3 platforms,
AutoCommon 3.70MB, AutoWebglsp 2.69MB, AutoClient 2.47MB) — per-
platform download is the mask-filtered FileList sum from the hook,
not this CSV total and not a cross-platform average.

**P7** fixes the remaining prebuild-hook shadowing: inside
`packagePrebuild`'s block, inner `let l` (the FEUserLevelData path)
also shadows the module import `l`, so `(a.V.Get(l.B))` still threw
and the fail-safe swallowed the report (live: Pre-release Package at
18:44 wrote `Temp/Prebuild/package.zip` 53,68MiB but no `[pkg-size]`
line). The hook now captures the project module into `__fcPM` at
function entry, before either shadow. SHA-256
`5d9baec812a4030a10c5a3f982b8ca0b62e57c3295c7ab313c7635bc9ccbe52a`.

## Package-size report (implemented, P2)

Audit finding: stock already computes the exact source of truth.
`Ze()` registers every published file into
`downloadTemplate.PackageList[].FileList[]` as
`{SubFileID, URL, PlatformRequireMask, FileSize, SHA1}` (masks:
Android=1, IOS=2, WebGL/Desktop=4, Server=8), and `packagePrebuild`
already zips those files into `package.zip` with a manifest.
Disk folders such as `Cache/packages` sum multiple platform variants
and `Cache/Atlas` holds working intermediates, so neither is a
published-size number.

Method (no cross-platform averaging): a client downloads exactly one
platform subset, so the report is per platform. For platform P,
include entries whose mask intersects P (mask 7 = all clients counts
into each client platform), report gross `FileSize` sum and
unique-by-SHA1 bytes, plus file counts, category breakdown by URL
(atlas/packages/other), top packages, `FEUserLevelData.bytes`
lengths and `package.zip` size. Spec `pkg-size-report` hooks
`packagePrebuild` after the zip is written, writes
`Temp/ProjectCache/package-size-last.json`, appends one line to
`%TEMP%/fc-package-size.jsonl`, and emits a `[pkg-size]` summary via
`console.userLog`. Fail-safe: any error is swallowed.

Candidate **P2** = P1 active set + `pkg-size-report`, SHA-256
`db872267f6a176ecc332306ef8a9017e0714481600b776fc28b6d209f7262085`,
built strict on stock; asar suite green (100 pass / 12 skip on main).
Disk cross-check at audit time: PVZ atlas `.pck` 6.9MB total
(2.2–2.5MB per platform), Dig 18.6MB (6.0–6.8MB per platform);
`Cache/packages` ~49–51MB across all variants (not a download size);
`FEUserLevelData.bytes` ~2.3MB per build variant.

Build/Publish progress already goes through the shared
ProjectLoading surface (`Ni.B.Show` in Build and store-build flows),
which `ui-projectloading-minimize` turns into the corner pill — so
minimizing Build/Publish progress to a pill is already covered by the
active set; the pre-build options dialog is a settings dialog, not
progress, and is a separate UX item if wanted later.
