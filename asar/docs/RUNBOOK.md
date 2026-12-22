# Runbook — build, audit, sync, install, rollback

## Prerequisites

- Node >= 24, npm 12.x. Run `npm ci` once in `asar/`.
- A stock copy outside Git, e.g. `evidence/track-b/stock/app-50f8678c.asar`
  or `%LOCALAPPDATA%\\Programs\\Craftland Studio\\resources\\app.asar.pre-uihover-50f8678c.bak`.
  Never build from, or write into, the live install except at the final
  install step below.

## Build a candidate

```powershell
cd asar
npm run check
node dist/src/cli.js specs stage --specs specs --out <staging-dir>
node dist/src/cli.js specs audit --stock <stock.asar> --specs <staging-dir>
node dist/src/cli.js build --stock <stock.asar> --specs <staging-dir> --out <candidate.asar> --strict-anchors --strict-dupes
node dist/src/cli.js verify <candidate.asar>
```

Notes:

- A plain `build` uses `active.json`. Use `--only` / `--exclude`
  for other profiles (see docs/ARCHITECTURE.md).
- `specs audit` may report signature \"missing\" dispositions for
  specs a candidate does not select. Anchor lint and the dupscan gate
  are the fail-closed gates for UI/loader candidates.
- After splitting a spec, remap its dupscan/anchor allowlist entries by
  `findSha256` + authored path; ids alone are not enough.

## Loader runtime

```powershell
node dist/src/cli.js loader gen-spec --runtime dist/runtime --out specs/generated/loader.spec.json --check
node dist/src/cli.js loader audit --stock <stock.asar> --runtime dist/runtime --specs specs
node dist/src/cli.js loader sync --source dist/runtime --dest <staging>\\_patchmods
node dist/src/cli.js loader sync --source dist/runtime --dest <staging>\\_patchmods --apply
```

Sync is dry-run by default. Live installs require `--allow-live --apply`
and should be preceded by a backup of the existing `_patchmods` tree.

## Install (only when explicitly requested)

1. Close Craftland Studio completely.
2. Back up `resources/app.asar` to `app.asar.pre-<old8>.bak` and
   `_patchmods` to `_patchmods.pre-<tag>.bak`.
3. Copy the verified candidate over `resources/app.asar`; compare SHA-256.
4. Sync runtime with `loader sync ... --allow-live --apply`.
5. Reopen Studio and run the live checklist in docs/LIVE-TRIAL.md.

## Rollback

- Runtime only: create `_patchmods/DISABLE`, reopen Studio (stock
  runtime behaviour; static specs in `app.asar` still apply).
- Full: restore the backed-up `app.asar` (or stock backup) while Studio
  is closed, restore/remove `_patchmods`, reopen.

## Troubleshooting

- \"unknown spec id\": build/audit from a staged catalog, or select ids
  that exist in the recursive source catalog.
- \"dependsOn ... not in the selected set\": co-select the dependency
  (e.g. signature-skip needs the fc kill-switch).
- Loader audit cannot find the protocol-hook spec: it accepts both
  `specs/loader-protocol-hook.spec.json` and
  `specs/loader/loader-protocol-hook.spec.json`.
