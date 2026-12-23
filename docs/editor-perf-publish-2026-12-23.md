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

## Next: package-size / publish cost audit

Open question: after Build/Publish, nobody can see how large the
published package is, what players download per platform, or which
atlases/assets dominate. Audit targets in stock code:
`packageAtlas`/`buildAtlasEntity` (chunk:2650 + 1370 copy),
`SaveOrDelete`, template registration (`Ze`), `downloadTemplate.
PackageList`, `ResourcePackageInfo.RefPackages`,
`UGCGameDataDownloadDesc` (`DownloadDesc`, `IsGzip`, `ContentData`).
The report must dedupe by SHA1 across shared packages and separate:
upload size, client download per platform (Android/iOS/WebGL), and
expanded size after gunzip. UX/QoL endpoint: post-publish panel with
totals per platform, breakdown by atlas/mesh/audio/UI/scene/library,
top contributors, and delta vs the previous publish.
