# Live trial — B1+B2+B3 candidate

Gate for graduating the loader/runtime from staging to the live install.
Do not skip the DISABLE step.

## Current trial candidate (2026-12-22)

- Stock: `50f8678cf434c15d1019f937fc6942a03c2003a5b391c04149ab4a672b157c03`
- Candidate: `1199650c15d70bfe25b245ae39e047d2b5afb489b6e3eefe539adaeae006c2a1`
  (23 active UI/loader specs + B1 parallel 5 + B2 atlas-skip/tier3 split 6,
  34 specs, 14 leaves changed; B3 runtime in `_patchmods`)
- Runtime: `dist/runtime` synced to `_patchmods` (7 manifest modules +
  `_proto-scan`/`_fc-opt` helpers, 10 files)
- Verified before install: strict anchors/dupes build, CLI verify
  (byte-identical repack), loader audit 24/24,
  `loader gen-spec --check`, `asar npm run check` 151 pass / 6 skip / 0 fail
- Backups: `app.asar.pre-b123-77ebf1ba.bak`, `_patchmods.pre-b123-77ebf1ba.bak`

## Checklist

- [ ] Studio fully closed; back up current `app.asar` and `_patchmods`.
- [ ] Install candidate + sync runtime (see RUNBOOK).
- [ ] Reopen Studio. FE log shows `[patchmod] main: ready` and
      `[patchmod] renderer: ready` in editor, gameview and index windows,
      with no `[patchmod] ... failed` lines.
- [ ] DISABLE test: create `_patchmods/DISABLE`, reopen -> stock runtime
      behaviour (no ready lines, baseline spawn counts); remove it,
      reopen -> loader active again.
- [ ] Save a UI text edit, then Run: count `fccompile` spawns.
      Target: dedupe collapses the save-triggered + build spawns when
      inputs are unchanged; a second Run with no edits spawns 0 times.
- [ ] Edit one `.fcg` file, then Run: exactly one new spawn.
- [ ] Break a script, Run: compile fails, is not memoized, next Run retries.
- [ ] GIF atlas displays; HUD creation has no new
      \"Failed to create CustomUI\" spam; no new console errors vs stock.
- [ ] Cancel from the Loading card mid-build: compiler child dies promptly
      and no client windows open for the cancelled run.
- [ ] Publish smoke on a copy: stock-direct route still works (Publish
      must never take the preview/dedupe path).

- [ ] B1 parallel build: build/run a project with several atlases and
      meshes; materials, textures and colliders all appear (no missing
      mesh/material), console has no new errors. Preview with forced
      rebuild still re-encodes PVR (force must not be skipped).
- [ ] B2 atlas cache: after a build, `.fc-atlas.json` sits next to
      `merged_image.png` and `Cache/Atlas/<id>/.fc-atlas-pvr.json` next to
      the WebGL PVR. Rebuild unchanged: merge/PVR not redone. Replace a
      source sprite's pixels: atlas re-merges and PVR regenerates.
- [ ] B2 package cache: `<package>.pck.fp.json` sidecars (v2) appear next
      to built packages; second unchanged build reuses them, deleting a
      `.pck` forces regeneration. Publish smoke still passes.
- [ ] B3 scheduler: save + Run back-to-back never spawns two compilers at
      once; cancel during a queued compile spawns nothing afterwards.

## Rollback

Restore the backed-up `app.asar` and `_patchmods` while Studio is
closed; verify hashes match the pre-trial values.
