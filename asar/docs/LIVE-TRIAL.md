# Live trial — loader-first candidate

Gate for graduating the loader/runtime from staging to the live install.
Do not skip the DISABLE step.

## Current trial candidate (2026-12-22)

- Stock: `50f8678cf434c15d1019f937fc6942a03c2003a5b391c04149ab4a672b157c03`
- Candidate: `77ebf1ba510d4642de793b75ed72c95dbf83aca8ea54994dd42f60cf153105ea`
  (UI split specs + `loader` + `loader-protocol-hook`, 11 leaves changed)
- Runtime: `dist/runtime` synced to `_patchmods` (7 manifest modules +
  `_proto-scan` helper)
- Verified before install: strict anchors/dupes build, CLI verify,
  REA structure-only parse (0 failures), loader audit 24/24,
  `loader gen-spec --check`, `asar npm run check` 150 pass / 6 skip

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

## Rollback

Restore the backed-up `app.asar` and `_patchmods` while Studio is
closed; verify hashes match the pre-trial values.
