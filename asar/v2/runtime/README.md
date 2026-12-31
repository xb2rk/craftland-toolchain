# Loader runtime (patchmod) + injector — v2

Two layers inject toolchain behavior into Craftland Studio:

1. **Injector (static)** — `snippets/main-loader.js` and
   `snippets/renderer-loader.js` are prepended by the `loader` catalog spec
   (`catalog/specs/loader.spec.json`) into the candidate `app.asar`. They
   bootstrap the runtime from `LocalData/Utilities/_patchmods` and fail safe
   to stock on any error.
2. **Runtime modules (dynamic)** — the JS modules in `modules/`, synced to
   `_patchmods` at install time. The `_patchmods/DISABLE` sentinel disables
   all runtime modules instantly — but **not** static specs already baked
   into app.asar. Full rollback of static behavior requires restoring the
   stock `app.real.asar`.

## v2 note on sources

In v2 this directory ships the **built JS** directly (there is no TS build
step for the runtime here). These files are byte-identical copies of the v1
build output (`asar/v1/dist/runtime`, compiled from the TS sources in
`asar/v1/runtime/`), kept identical for differential parity. Edit the JS
here when changing runtime behavior; `types.d.ts` documents the shared
ambient contract (`PatchmodApi`, manifest shapes). The build copies this
directory to `dist/runtime/` for `loader sync`-style consumers.

## Modules (manifest)

| Module               | Context  | Purpose                                                                                                                                                         | Touches compile path? |
| -------------------- | -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------- |
| `read-probe`         | renderer | Env-gated read instrumentation (sentinel-gated).                                                                                                                | No                    |
| `warn-off`           | renderer | Console.warn filter; canonical replacement for the retired static `warn-off` spec.                                                                              | No                    |
| `log-method-filters` | renderer | HandleLogMsg prototype wrap; canonical replacement for that part of the `log-noise` spec.                                                                       | No                    |
| `cache-uptodate`     | renderer | CheckCacheUpToDate mtime fast-path; canonical replacement for the retired `cache-uptodate-fix` + `audio-skip` specs.                                            | No                    |
| `import-observer`    | renderer | Sentinel-gated (`import-observer.enabled`) read-only load/import timing probe; dormant unless the sentinel exists.                                              | No                    |

Dormant files kept for parity (not in the manifest, measured no-hit):
`freeze-guard.js`, `startup-cache.js`, `compile-dedupe.js` (retired
2026-12-31: 7 spawns / 0 memo-hit / 0 coalesce on stock 1.20.4830487 —
CompileInternal wipes outputs and regenerates the editor lib before its
only CallCompiler call site, and stock compile gates already serialize;
see `docs/EDITOR-FLOW-MAP.md` 15.5). Helpers `_fc-opt.js` and
`_proto-scan.js` are shared libraries, not manifest modules.

## Host binding rules

- Primary binding is the DI container singleton (token from the token
  module); exports-scan via `_proto-scan` is the fallback.
- Numeric module ids in the manifest are hints, verified at build time —
  never hard requirements.
- Every module must fail safe to stock behavior: no host found, no key, any
  error → original behavior untouched.

## Adding a module

Header comment stating purpose, host binding, and fail-safe behavior;
manifest entry in `manifest.json`; if it replaces a static spec, retire that
spec in the same change (its file under `catalog/specs/` gets
`status: retired` with `retiredReason`/`retiredDate`). Modules that wrap the
compile path are Tier 1 and must bypass labeled publish/build compiles.
