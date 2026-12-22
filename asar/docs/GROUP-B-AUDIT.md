# Group B audit — patcher lineage, app.asar evolution, live verdicts

Snapshot: 2026-12-22. Working build installed in Studio:
`b72685b9…` (A + tier3) with A runtime. Original stock preserved as
`resources/app.real.asar` (`50f8678c…`); every backup/variant lives under
`resources/archive/`.

## 1. Patcher lineage (old -> new)

Old repository `craftland-patcher` (Go CLI + Node/Python tooling, flat
`asar/specs/`, pinned release artifacts per version). Releases shipped
three artifacts: static-spec candidate, a separate loader asar, and an
`fccompile_wrapper.exe` (serve mode, cache-server family). RC.5
(2026-12-17, candidate `8d94b30b…`, loader `ade0741b…`) enabled 24
features: 18 root specs (incl. monolithic `tier3-egd`, `scene-cow-p1`,
`scene-gzip-stash-p2`, `sprite-import`, `editorgen-trace`,
`zz-release-route`) + 6 trials. Anchor/dupscan/signature gates and the
JS runtime modules already existed there.

New monorepo `craftland-toolchain` (bootstrap `6686bc9`, 2026-12-17)
ported it to a single TypeScript toolchain:

| Commit                                     | What                                                                                                                                                                                                                            |
| ------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `fb1d353`                                  | B0: TS ASAR codec, spec engine, CLI                                                                                                                                                                                             |
| `93b2f7d`                                  | B1: loader host, sync, verification                                                                                                                                                                                             |
| `ba3071c`, `e73972c`                       | B2: runtime modules in TS; signature/dupscan/module audit gates + catalog                                                                                                                                                       |
| `4ad7943`                                  | B2.1: bounded startup-cache LRU, freeze-guard cache order                                                                                                                                                                       |
| `98f7fe9`, `80698ac`, `592be46`, `94e74eb` | synthetic-stock/COW harness, release pins, mutation corpus, CI handoff                                                                                                                                                          |
| `e7b0965`                                  | UI hover spec (Track B)                                                                                                                                                                                                         |
| `00cd01f`, `69ee947`                       | Phase 1 fixes: Console/Overview toggle, tab drag wiring                                                                                                                                                                         |
| `06e5bb8`…`1e55072`                        | Phase 1.1–1.3: loading card/cancel/kill-switch, compact chrome, busy guards, pill, panel toggle, layout autosave, build yields/chunking, initial signature skip                                                                 |
| `3c0117e`                                  | Restructure: domain catalog (`product/{ui,perf,editor,compile}`, `loader/`, `generated/`, `registry/`, `trials/{perf,probes}/`, `retired/`), recursive staging, generated loader spec, inventory; loader-first active candidate |
| `efda510`                                  | B1+B2+B3: bounded/ordered parallelism, atlas fingerprint v2, tier3 split (5 specs), compile scheduler + `_fc-opt` helpers, strengthened signature skip                                                                          |

Old -> new deltas that matter:

- One candidate instead of candidate+loader+wrapper; cache-server family
  retired and deny-listed (ADR-004), never revived without new ADR.
- Loader spec is generated from `runtime/snippets` (`loader gen-spec`),
  not hand-maintained; JS runtime modules became TS compiled to
  `dist/runtime` (7 manifest modules + `_proto-scan` helper; B adds
  `_fc-opt` helper, synced verbatim, not a manifest module).
- Spec `find` anchors for Group B are preserved from RC.5 (verified:
  mesh/bus/atlas/pvr/mesh2collider finds identical, atlas-skip adds 4
  finds on top of the old 4, tier3 monolith 12 finds -> 11 in the split
  union); the `replace` texts of the parallel five and atlas-skip were
  rewritten in `efda510`.
- RC.5 scope was deliberately narrowed: new B excludes scene COW/gzip,
  trials/probes, `editorgen-trace`, `zz-release-route`, wrapper.

## 2. app.asar candidate chain (hash-verified from archive)

| Hash        | Meaning                                                      |
| ----------- | ------------------------------------------------------------ |
| `50f8678c…` | stock original (preserved as `app.real.asar`)                |
| `f35bc0d1…` | early trial candidate (pre-trial4 backup)                    |
| `78d2b7fb…` | hover-fix candidate (pre-consolefix backup)                  |
| `5c133a33…` | console-fix (pre-tabdrag)                                    |
| `c4f52151…` | tab-drag (pre-phase1)                                        |
| `377e6a57…` | Phase 1 (pre-phase11)                                        |
| `eb3cb1cd…` | Phase 1.1 (pre-phase12)                                      |
| `94effcd2…` | Phase 1.2 (pre-pillfix)                                      |
| `c0991c66…` | pill polish (pre-phase13)                                    |
| `e2d2e583…` | Phase 1.3 (pre-restructure)                                  |
| `77ebf1ba…` | restructure / loader-first = "A" (UI + loader)               |
| `1199650c…` | full B (A + B1 parallel + B2 atlas/tier3, B3 runtime)        |
| `b72685b9…` | A + tier3 only (archived; currently installed working build) |
| `18287d42…` | A + tier3 + parallel5 (temp only)                            |
| `0a22d4a0…` | A + tier3 + pvr-parallel (temp only)                         |
| `5ccd3bc1…` | A + pvr-parallel (temp only)                                 |

## 3. How the current patcher works

`specs stage` flattens the recursive catalog (retired excluded) ->
`build`: select specs (`active.json` by default, or `--only/--exclude`;
`dependsOn` topological) -> strict anchor lint (short finds need
allowlist) -> dupscan gate (duplicate-literal candidates need allowlist)
-> signature dispositions (informational unless `--strict-signatures`)
-> apply replacements with exact occurrence counts -> `node --check`
every JS leaf -> repack (unchanged leaves byte-identical) -> candidate
hash. Loader: generated bootstrap spec + protocol hook, audit 24/24
(module files, DI/token checks, disposition marker hits), hash-verified
sync to `_patchmods`, `DISABLE` file kills runtime only. Install and
rollback follow `docs/RUNBOOK.md` with timestamped backups.

Catalog today: 66 specs, 23 active (20 UI + signature-skip +
loader + protocol-hook). `product/perf` 14 (parallel 5, atlas-skip,
tier3 split 5, scene COW/gzip, sprite-import), trials/probes 11,
retired 11.

## 4. Group B live verdicts (PlantsVsZombiesFCC, in-game)

| Build                        | Sprites in game | Mesh/prefab/anim             | Verdict                            |
| ---------------------------- | --------------- | ---------------------------- | ---------------------------------- |
| stock `50f8678c`             | OK              | OK                           | baseline clean (twice)             |
| A `77ebf1ba`                 | OK              | not explicitly checked       | UI+loader innocent for sprites     |
| A+tier3 `b72685b9`           | OK              | ambiguous (see below)        | tier3 innocent for sprites         |
| A+tier3+parallel5 `18287d42` | BROKEN (square) | n/a                          | culprit inside parallel5 minus pvr |
| A+tier3+pvr `0a22d4a0`       | OK              | reported missing (see below) | pvr-parallel innocent for sprites  |
| A+pvr `5ccd3bc1`             | OK              | reported still missing       | mesh symptom not tier3-specific    |
| full B `1199650c`            | BROKEN (square) | editor preview OK            | static B culprit confirmed         |

Dead ends already eliminated offline: atlas `.pck` files parse clean
(VFS index, gunzip lengths), embedded PVR bytes equal disk PVR, UIAtlas
rects match `image_info.json`, main Client packages parse clean, tier3
await-propagation covers every 2650 callsite and callers await
(`packPckStrategies`, `buildAtlas`).

Open anomalies: (a) sprite squares only in game, editor preview fine —
points at package registration/template (`downloadDesc`/`Ze` SHA1s) or
PVR content vs PNG (ETC2 not yet pixel-compared); (b) mesh/prefab loss
reported on tier3+pvr and A+pvr builds but absent on stock — user
attributes it to own mesh/anim optimization changes + cache state,
needs one explicit re-check on the current A+tier3 build; (c) editing
UI text still spawns fccompile (signature-skip miss; only a `.ui` file
changed) — gate to instrument.

## 5. Remaining audit work packages

- W1 atlas-parallel freeze: full read of 2650 `buildAtlas/packageAtlas`
  and 1370 `buildAtlas/buildAtlasEntity/packageAtlas`; semantics of
  `P.BC/zZ/Cd` snapshot util; `downloadTemplate` push atomicity under
  concurrency; live variant atlas-parallel-only.
- W2 atlas-skip: `Ol.statSync` bigint passthrough in stock provider;
  callsite guard ignores source-pixel changes at equal rects; PVR
  sidecar params hardcode and why no `.fc-atlas-pvr.json` ever appeared.
- W3 tier3: locate/extract `downloadDesc` and audit template SHA1s vs
  files; identify the 1 dropped monolith replacement; `prepare` keep +
  `followOldPck` CSV reuse interaction; why atlas `.pck` fp sidecars
  never appear.
- W4 signature-skip spawn: instrument a trial candidate logging each
  signature component; candidates: EditorGen fresh-hash determinism,
  `.fcc` stamp volatility under `copyPackageFiles` on save, fcconfig
  rewrite.
- W5 runtime B3 isolation: B runtime over A+tier3 asar, DISABLE A/B,
  spawn counts per LIVE-TRIAL checklist.
- W6 scene COW/gzip (B4, not in any tested candidate): byte/canonical
  harness vs stock or retire.

Graduation rule per spec: stays only if (1) offline output matches stock
semantically on a real snapshot, (2) live A/B clean, (3) independently
disableable. Otherwise retire with recorded reason. Full B re-enters
`active.json` only after LIVE-TRIAL + Publish gate pass.

## 7. W1/W2 findings (2026-12-22 audit pass)

- Ol provider exposes `StatSync(e)` (capital, no options, plain
  `fs.statSync(e)`) and `existsSync` checks inside. It has NO lowercase
  `statSync` method. Every `statSync(p,{bigint:true})` in atlas-skip
  v2 (ED + gameview dc guards/tails, PVR helper) therefore throws
  TypeError, is swallowed, and stamps become `null`. DC guard still
  works via infoHash + PNG hash; pixel-only source changes at equal
  rects are invisible to it (same flaw as the pre-existing callsite
  guard). Fix direction: `require("fs").statSync(p,{bigint:true})`
  (require("crypto") already works in ED context — sidecar was written
  once) or Ol.StatSync + size/mtimeMs. Runtime modules use api.fs
  (real fs) and are unaffected.
- Snapshot util P (module 59661): `BC(dir)` parses `<dir>.info` JSON
  per call (no shared mutable global), `Cd(dir,file)` rewrites the
  .info by walking the dir and hashing each file with module 74310's
  `v`, `zZ(snapshot, relPath)` compares snapshot entry vs current
  file. Distinct atlas dirs => no cross-atlas snapshot race found.
- H0 PVR encode: gameview variant writes `<out>.tmp-<Date.now>-<rand>.pvr`
  then renames (unique per call); packageAtlas variant (V) writes the
  platform output directly via PVRTexToolCLI_etc2.exe for ETC2 formats.
  Concurrent encodes on distinct outputs look safe; empirically
  pvr-parallel alone is sprite-clean.
- atlas-parallel (2650): concurrent packageAtlas touches only
  per-atlas dirs plus two sync push blocks into shared
  `downloadTemplate.PackageList` / `RefPackages` after awaited
  SaveOrDelete + Ze. No shared mutable state found in Je/Ze/BC/Cd yet;
  remaining suspects: template registration timing vs Cd .info writes,
  or the 1370 BUS exporter path (buildAtlasEntity+packageAtlas) if it
  runs in the preview build. Decisive test: atlas-parallel-only variant.

## 8. Fixes applied (2026-12-22, candidate 8ebdb709)

- `atlas-parallel`: RETIRED to `specs/retired/` after live proof
  (A+tier3 clean, +atlas-parallel sprites square in game). Sequential
  stock `packageAtlas` loops restored in both 2650 and 1370 copies.
  Mechanism still not fully explained offline (all files parse clean);
  prime remaining suspect is template registration timing under
  concurrency, but no evidence justified keeping it.
- `atlas-skip`: stamps now use `require("fs").statSync(...,{bigint:true})`
  (Ol has no lowercase statSync — previously all stamps were null).
  Callsite guards (6867 + 1370) now include per-source SHA-256 content
  hashes (`_fcSrc`) in the compared image_info JSON, closing the
  pixel-only-change blind spot of the RC.5 guard.
- Candidate `8ebdb709…` = A(23) + tier3(5) + mesh/bus/pvr/mesh2collider
  - atlas-skip-fixed, strict gates pass, `npm run check` 151 pass.
    Installed with B runtime (compile-dedupe v3 etc.) pending live
    verification: sprites, meshes, spawn counts.
- Still open: W4 signature-skip spawn miss; W3 template downloadDesc
  extraction (not found in Client/Server packages by needle search —
  may be base64-nested in prebuild data); W6 scene COW/gzip decision.

## 9. Measurement run 2026-12-22 (trial-timing variant cffe2661)

- One Play on PlantsVsZombiesFCC: fccompile spawned TWICE ~30s each (open-trigger 30.05s incl EditorGen 601ms; build-trigger inside exportFCG 28.7s). Signature-skip did not dedupe across triggers (flags/argv differ by path).
- Build span 38.9s: exportFCG 29.8s (77%, mostly second compile), resourceExport 6.1s (atlas 3.7s with pvr-parallel, visit 1.6s, strategy 0.39s, meshCombine 0.33s). visitResources parallelization worth at most ~1.6s; compile dedupe worth ~30s per Play.
- Compiler first output arrives ~27s after spawn. EditorGen warm cost 25ms.
- Focus probe: 183 samples, document.hidden in 62, one 2.57s timer gap, RSS 1.3-2.4GB. In-game 0% stall did NOT reproduce this run; next capture adds argv to spawn events.

- Dedupe open-vs-build fccompile (~30s x2 per Play): PARKED by user 2026-12-22. Scheduler already serializes spawns; killing the second compiler process was floated as fallback but is unsafe mid-build (outputs already deleted by CompileInternal). Proper fix needs argv equivalence proof (next measurement logs argv).

## 10. Warm measurement with optimized compiler (2026-12-22, variant d46268fd)

- fccompile now ~2.3s/spawn (was ~30s). Argv identical on all 4 spawns; CompileInternal flags e=false t=false on all checks.
- sig-probe: 4/4 checks hit=false. Segment lengths stable 139/47/1/1/6/6/6 except one _eg segment length 6->7, proving the EditorGen fresh-hash segment (_eg) is unstable at least sometimes; other misses may be _eg value changes at equal length or the .fcg/.fcc stamp-list hash. Probe v2 (log segment values) needed to pinpoint.
- Build spans warm: 10.5s and 9.8s (compile 2.3s, visit ~2-2.5s, atlas 0.13s warm vs 4.7s cold, strategy 0.4-0.5s warm). Client boots healthy ~2s (gv-load log).
- LocalDB shutdown grace (gv-localdb-harden + ui-stoprun-grace) included in this variant; persistence verdict pending user confirmation. Server DB file updated during session (73982 bytes).
- Dedupe value now ~2.3s per Play (compile) — much smaller than before compiler optimization. Fix requires sig component pinpoint first.
