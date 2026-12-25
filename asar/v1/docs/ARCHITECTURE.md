# Architecture — asar unit

## Boundary

This unit owns the Craftland Studio `app.asar` patch toolchain and the
`_patchmods` runtime. It does not own the FCG compiler, the wrapper, or
the Unity WASM apps.

```text
stock app.asar (outside Git)
  -> specs/ catalog (recursive, domain-grouped)
  -> specs stage (flattened staging dir, retired/ excluded)
  -> build (strict anchors/dupes fail-closed, node --check, atomic write)
  -> candidate app.asar
       |- static text specs (product/*, loader/*, generated/loader.spec.json)
       |- loader bootstrap snippets (main + renderer)
  -> dist/runtime (built from runtime/)
  -> loader sync -> LocalData/Utilities/_patchmods (manifest + modules/*.js)
```

- `lab/wasm` is a separate unit: it only produces hash-pinned profile
  copies of EditorApp/GameApp WASM. Installing a profile is a separate,
  explicitly pinned step; nothing in `asar/` imports it.
- The compiler/wrapper boundary is files + env/argv only. The publish
  label chain is owned by a single spec, `publish-route`: it threads
  `fcMode` through Export/CompileForBuild/runCompile/CompileInternal,
  hands it to `GenerateEditorLib(fcMode)`, and forwards it as
  `FCC_BUILD_KIND` in the compiler spawn env. It is part of the default
  active selection, not opt-in, and `crafttool install`/`verify` refuse
  a selection without it. Without the label the wrapper cannot tell
  Studio Build/Publish from Preview and would serve Publish from the
  new emitter. `editorgen-stable-ids` (deterministic EditorGen IDs,
  mode-gated off for publish/build) declares
  `dependsOn: publish-route`. Phase310 routing stays an opt-in catalog
  entry.

## Catalog layout

| Path                               | Meaning                                                                                      |
| ---------------------------------- | -------------------------------------------------------------------------------------------- |
| `specs/active.json`                | Default production selection for a plain `build`.                                            |
| `specs/registry/`                  | Aux data: anchor/dupscan allowlists and signature registry.                                  |
| `specs/generated/loader.spec.json` | Generated from `runtime/snippets`; never edit by hand. Check with `loader gen-spec --check`. |
| `specs/product/ui/`                | Editor/GameView UX patches, one concern per spec.                                            |
| `specs/product/perf/`              | Build/load performance patches (atlas, mesh, PVR, scene, tier3).                             |
| `specs/product/editor/`            | Editor behaviour patches (throttling, refresh, logging).                                     |
| `specs/product/compile/`           | Compile-path patches (trace, release route, signature skip).                                 |
| `specs/loader/`                    | Loader glue that is not generated (protocol hook).                                           |
| `specs/trials/perf/`               | Performance trials; enable deliberately, measure before/after.                               |
| `specs/trials/probes/`             | Measurement-only probes; keep env-gated, never default.                                      |
| `specs/retired/`                   | Superseded/rejected specs. Excluded from staging; ADR-004 deny-list still applies by id.     |

Every spec may declare `status`, `kind`, `dependsOn`,
`conflictsWith` and `evidence`. Application order honors
`dependsOn` topologically, independent of file-name order.
`docs/SPEC-INVENTORY.md` is generated from the catalog
(`specs inventory`); do not edit it by hand.

## Staging contract

`specs stage` flattens the recursive catalog into one directory
(basename collisions with different content are an error) and excludes
`retired/`. All existing gates (anchor lint, dupscan, signatures) read
aux files from the catalog root or `registry/`, so staged and source
catalogs behave identically.

## Runtime contract

- Loader snippets are fail-safe: any error degrades to stock behaviour.
- `_patchmods/DISABLE` disables all runtime modules instantly; static
  specs already baked into `app.asar` are unaffected.
- `runtime/modules/_proto-scan.ts` is a shared helper synced verbatim;
  it is intentionally not listed as a manifest module.
- `read-probe` is dormant unless a `read-probe.enabled` sentinel exists.

## Candidate profiles

- **Default active** (`active.json`): UI split specs + `loader` +
  `loader-protocol-hook` + `publish-route` + `editorgen-stable-ids`.
  This is the current production candidate.
- **UI-only**: build with `--exclude loader,loader-protocol-hook`.
- **Track B perf**: select ids under `product/perf` explicitly
  (`--only ...`); scene/tier3 changes need their own Publish gate.
- **Trials**: stage with `stageTrial` semantics (full non-retired
  catalog) or select trial ids explicitly on a staged catalog.

Signature dispositions are evaluated for the whole registry; when a
candidate does not select the specs that cover a disposition, audit
reports it as missing. That is informational unless
`--strict-signatures` is used for a candidate that selects them.
