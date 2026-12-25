# Loader runtime (patchmod) + injector

Two layers inject toolchain behavior into Craftland Studio:

1. **Injector (static)** — `snippets/main-loader.ts` and
   `snippets/renderer-loader.ts` are generated into
   `specs/generated/loader.spec.json` (`loader gen-spec`) and baked
   into the candidate `app.asar` as text replacements. They bootstrap
   the runtime from `LocalData/Utilities/_patchmods` and fail safe to
   stock on any error.
2. **Runtime modules (dynamic)** — TypeScript modules in `modules/`,
   compiled to `dist/runtime/` and synced by the loader. The
   `_patchmods/DISABLE` sentinel disables all runtime modules
   instantly — but **not** static specs already baked into app.asar.
   Full rollback of static behavior requires restoring the stock
   `app.real.asar`.

## Modules (manifest)

| Module               | Context  | Purpose                                                                                                                                                         | Touches compile path? |
| -------------------- | -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------- |
| `compile-dedupe`     | renderer | Serializes/coalesces/memoizes editor compile spawns; regen-epoch invalidation guards the memoize. Bypasses publish/build/`-c` when `publish-route` labels them. | **Yes (Tier 1)**      |
| `freeze-guard`       | renderer | Watchdog against editor freeze patterns.                                                                                                                        | No                    |
| `read-probe`         | renderer | Env-gated read instrumentation (sentinel-gated).                                                                                                                | No                    |
| `warn-off`           | renderer | Console.warn filter; canonical replacement for the retired static `warn-off` spec.                                                                              | No                    |
| `log-method-filters` | renderer | HandleLogMsg prototype wrap; canonical replacement for that part of the `log-noise` spec.                                                                       | No                    |
| `cache-uptodate`     | renderer | CheckCacheUpToDate mtime fast-path; canonical replacement for the retired `cache-uptodate-fix` + `audio-skip` specs.                                            | No                    |
| `startup-cache`      | main     | Bounded LRU for `app://` install files; canonical replacement for the retired `startup-cache` spec.                                                             | No                    |

Helpers `_fc-opt` and `_proto-scan` are shared libraries, not manifest
modules.

## Host binding rules

- Primary binding is the DI container singleton (token from the token
  module); exports-scan via `_proto-scan` is the fallback.
- Numeric module ids in the manifest are hints, verified at build time
  by `signatures.json` — never hard requirements.
- Every module must fail safe to stock behavior: no host found, no
  key, any error → original behavior untouched.

## Adding a module

Header comment stating purpose, host binding, and fail-safe behavior;
manifest entry; tests under `asar/test/loader/`; if it replaces a
static spec, retire that spec in the same change and record the
mapping in `specs/retired/README.md`. Modules that wrap the compile
path are Tier 1 (`specs/product/compile/README.md` rules) and must
bypass labeled publish/build compiles.
