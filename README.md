# craftland-toolchain

A deterministic FCG compiler replacement for **Craftland Studio / Free Fire UGC**
(stock OB56), plus the ASAR patching toolchain that installs it into the Studio
and the stock-parity oracle that proves it behaves like the stock compiler.

Pure Go core (stdlib only) · byte-stable output · parity vs. stock, not just green tests.

**Current release: `v1.0.0`** — the compiler feature matrix is complete
(38/43 rows `ported`, 2 `intentional-delta`, 3 `deferred-seam`, 0 pending;
see [`compiler/FEATURE-MATRIX.json`](compiler/FEATURE-MATRIX.json)).

> **Legacy snapshots:** the previous compiler generations (v1/v2/v2.5/v3) lived in
> `archived/` on the `v1.0.0` tag. They were removed from `main` immediately after
> tagging to keep the working tree focused — check out tag `v1.0.0` (or any
> pre-cleanup commit) to inspect them. They are reference material, never built.

## Install

There are four ways in, depending on what you want. All Studio-install paths are
**hash-guarded**: installers back the stock binaries up exactly once and refuse
to patch something they cannot verify.

### Prerequisites

| Tool                     | Version                                                                 | Needed for                                                                         |
| ------------------------ | ----------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| Go                       | Version pinned in `compiler/go.mod` / `tools/go.mod` (currently 1.27.5) | compiler, `crafttool`                                                              |
| Node.js                  | >= 24 (npm 12.x)                                                        | ASAR toolchain, formatting                                                         |
| PowerShell 5.1+ / `pwsh` | any recent                                                              | the `npm run install:*` entry points (Windows — Craftland Studio is a Windows app) |
| Craftland Studio         | installed locally                                                       | anything that installs _into_ Studio                                               |

The Studio's stock `app.asar` is **not** in this repo. Installers locate it via the
trusted backup `app.real.asar` in the Studio resources directory or the
`CRAFTLAND_STOCK_ASAR` environment variable; the expected sha256 is pinned in
[`tools/stock-hashes.json`](tools/stock-hashes.json) and is the source of truth.

### Option 1 — Full Studio install via npm (recommended for end users)

From the repo root, the `install:*` scripts wrap `scripts/install.ps1`, which
delegates the compiler half to `crafttool install` and builds/applies the patched
`app.asar` itself (from the verified stock — never from an already-modified file):

```powershell
npm run install:studio     # everything: compiler slot + patched app.asar
npm run install:compiler   # compiler slot only (skip ASAR)
npm run install:asar       # patched app.asar only (skip compiler)
npm run build:asar         # build the patched app.asar candidate, do not apply it
```

Each has a matching uninstall that restores the originals:

```powershell
npm run uninstall:studio
npm run uninstall:compiler
npm run uninstall:asar
```

What the ASAR half guarantees: it uses `resources\app.real.asar` as the trusted
stock backup, auto-creates that backup only if the current `app.asar` matches a
known stock hash, and **refuses to auto-backup or patch an unknown/modified**
`app.asar`. Parameters (`-StudioDir`, `-SkipCompiler`, `-SkipAsar`,
`-NoApplyAsar`) are documented at the top of `scripts/install.ps1`;
`CRAFTLAND_STUDIO_DIR` overrides auto-detection.

### Option 2 — Drive `crafttool` directly (bundles / scripted installs)

```powershell
# One-command install from this checkout: build the version-stamped slot
# binary and swap it into both Studio slot names (stock backed up once)
go run ./tools/cmd/crafttool install --build

# Build a distributable bundle (fcwrap slot binary + fccompile, version-stamped, checksummed zip)
go run ./tools/cmd/crafttool bundle --out dist --os windows --arch amd64

# Or install a bundle zip, a bundle directory, or a bare fccompile binary into the Studio slot
go run ./tools/cmd/crafttool install --from dist\craftland-toolchain-<version>-windows-amd64.zip
go run ./tools/cmd/crafttool install --from path\to\fccompile.exe --slot <slot-dir>

# Roll back to the backed-up stock compiler
go run ./tools/cmd/crafttool uninstall

# Machine-state diagnosis: slot occupants vs stock pin, FE (app.real.asar)
# pin drift, embedded-asset integrity, cache quota pressure
go run ./tools/cmd/crafttool doctor
```

`crafttool install` backs the stock slot binaries up once (`*.real.exe`
siblings, never overwritten) before swapping, and fails closed if the active ASAR
selection lacks the `publish-route` spec (without its `FCC_BUILD_KIND` label the
wrapper cannot tell Publish from Preview — pass `-allow-unlabeled-publish` only
if you really mean it). Run `crafttool install --help` for flags.

### Option 3 — Compiler only, no Studio patching

For using `fccompile` as a standalone CLI on your `PATH`:

```powershell
# Windows: build from this checkout -> %LOCALAPPDATA%\craftland-toolchain\bin (+ PATH, fcwrap.json template)
powershell -ExecutionPolicy Bypass -File .\scripts\install-compiler.ps1

# POSIX shells: same idea, prefix defaults to ~/.local
./scripts/install.sh            # or: PREFIX=/opt/craftland ./scripts/install.sh
./scripts/install.sh --uninstall
```

`install-compiler.ps1 -Slot` additionally installs _into_ the Studio compiler
slot by delegating to `crafttool install --build` — that is the publish-path
replacement, it asks you to type `REPLACE` to confirm, and `-Uninstall -Slot`
(or `crafttool uninstall` directly) restores stock.

### Option 4 — Develop from a clone

```powershell
git clone <repo-url> craftland-toolchain
cd craftland-toolchain
go run ./tools/cmd/crafttool doctor      # toolchain versions + real-machine references
go run ./tools/cmd/crafttool bootstrap   # checks tools, runs npm ci
go run ./tools/cmd/crafttool verify      # the full local gate (see Development)
```

## Usage

### The compiler — `fccompile`

`compiler/cmd/fccompile` is **one binary with two personalities**:

- **Dev CLI:** compile projects, inspect the bundle cache
  (`fccompile cache stats|clean|prune`, also reachable via `crafttool cache`).
- **Studio slot wrapper:** when Studio spawns it with stock argv
  (`-i/-o/-e/-s/-g/-bnd`), it detects slot mode, routes by kind/mode
  (`compiler/internal/studiowrap`), and compiles in place of the stock binary.
  Invoke the wrapper manually with the `wrap` subcommand.

### `crafttool` — repo orchestration CLI

`crafttool` only orchestrates: it shells out to the unit CLIs and never imports
compiler/ASAR domain code.

| Command                                    | What it does                                                                           |
| ------------------------------------------ | -------------------------------------------------------------------------------------- |
| `doctor`                                   | Toolchain versions and required-file / real-machine reference checks                   |
| `bootstrap`                                | Verify toolchain, `npm ci`                                                             |
| `verify [--skip-format]`                   | publish-label + ASAR catalog validate + gofmt (warn) + `go vet` + `go test` + prettier |
| `bench [--project DIR]`                    | Compiler benchmarks (hermetic mini by default)                                         |
| `parity [--project DIR] [--editorgen DIR]` | Corpus/project parity tests against stock                                              |
| `bundle` / `install` / `uninstall`         | Build, install, and roll back the Studio compiler slot (see Option 2)                  |
| `patchmods sync`                           | Sync the `_patchmods` runtime layout into a Studio install (dry-run by default)        |
| `cache stats\|clean\|prune`                | L3 bundle-cache administration (delegates to `fccompile cache`)                        |
| `version`                                  | Print the repo version (root `VERSION` file)                                           |

## Repository layout

```text
compiler/          The compiler. The only actively developed code.
  cmd/fccompile/   Unified binary: dev CLI + Studio slot wrapper.
  internal/        Pipeline packages (below) + seams (backend, blobstore,
                   parallel, studiowrap) + test-only archguard/testkit.
  FEATURE-MATRIX.json
  testdata/        core / edge / false-positive fixtures, corpus_v1, stock_oracle
asar/
  v1/              Legacy spec set + runtime (reference parity target).
  v2/              Current ASAR toolchain: catalog/ (baselines, catalog,
                   dispositions, specs), src/ (anchors, resolve, apply,
                   gates, stock, cli), runtime/ modules injected into Studio.
tools/             crafttool CLI, stock-hashes.json (stock sha256 pin), devtools.
lab/               Oracle assets kept as evidence: stock-oracle expected
                   outputs, oracle extraction, grammar oracle. Not shipped.
docs/              ROADMAP.md (phase plan), PHASE* audit/baseline notes,
                   drift audits, REFERENCE-INDEX.json.
scripts/           install.ps1 / install-compiler.ps1 / install.sh entry points,
                   commit-msg hook (scripts/hooks/).
```

## How the compiler works

One request flows through the pipeline left to right; each stage has exactly
one owner (enforced by `archguard` import-DAG tests), reads the disk only at
the edges, and passes immutable data forward:

```text
Snapshot ─► AST ─► sema (Ref + Facts) ─► alloc freeze ─► IR ─► lower ─► emit
        ─► wire .fcg/.fccb ─► assembly (index/row/manifest) ─► validate
```

| Stage         | Package(s)                                           | Responsibility                                                                                                                                                  |
| ------------- | ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Ingest        | `source/`, `toolchain/`                              | Read project/stock inputs **once** into an immutable snapshot; nothing downstream touches disk                                                                  |
| Frontend      | `frontend/lexer`, `frontend/parser`, `frontend/ast`  | Hand-written lexer/parser producing the AST (no generated parser)                                                                                               |
| Semantics     | `sema/`                                              | Name resolution, types, casts — decision order is encoded as ordered `Rule{ID, Why, Source}` tables, diagnostics carry the rule ID                              |
| IDs           | `alloc/`                                             | The only place IDs are minted; happens after sema freezes ("cache before ID allocation is symbolic data")                                                       |
| Vocabulary    | `dialect/`                                           | Opcodes, constants, stock pins, and the single `IDFloor`/`MaxStableID` ID-space definitions; every carrier fact (`int`, `BigFloat`, …) lives in one dialect row |
| IR + lowering | `ir/`, `lower/`                                      | Graph IR; lowering copies resolved facts, decides nothing new                                                                                                   |
| Wire format   | `wire/`, `emit/`                                     | The `.fcg`/`.fccb` binary schema (owned here) and encoding                                                                                                      |
| Packaging     | `assembly/`                                          | Symbol tables, manifest, blob inventory for a project bundle                                                                                                    |
| Checking      | `validate/`                                          | Independent, bytes-only bundle validator — re-derives everything from the emitted bytes, imports almost nothing                                                 |
| Parity        | `parity/`                                            | Canonical field-by-field bundle comparison vs. stock/V1 corpus (alpha-renaming of IDs) — the definition of "done" for semantics                                 |
| Seams         | `backend/`, `blobstore/`, `parallel/`, `studiowrap/` | Identity/load/compile/publish, L3 bundle cache, deterministic worker pool, Studio slot adapter. `session/` only orchestrates.                                   |

Key invariants: deterministic output regardless of worker count (sort before
hash/write), typed carriers instead of stringly-typed maps, and "no test or
oracle = not done".

## How the ASAR side works

Studio ships its logic inside `app.asar`. The `asar/v2` toolchain produces a
**patched candidate** from the verified stock file, driven by a declarative
catalog instead of ad-hoc string edits:

- `asar/v2/catalog/` — registered stock baselines (`baselines.json`, by sha256),
  the active spec selection (`catalog.json`), per-finding dispositions, and the
  patch specs themselves (`specs/`, one JSON per behaviour: anchors,
  replacements, conditions).
- `asar/v2/src/` — anchor resolution, drift detection (`diagnose` classifies
  every active rule as MATCH / PATH_MOVED / ANCHOR_DRIFT / CAPABILITY_CHANGED /
  BROKEN against a baseline), gated application, and the CLI:
  `build --stock <asar> --catalog <dir> --out <candidate.asar>`.
- `asar/v2/runtime/` — JS modules copied into the patched app (loader bootstrap,
  compile-dedupe hooks). The `publish-route` spec tags spawned compiler
  processes with `FCC_BUILD_KIND=publish|build` so the slot wrapper routes
  Publish vs. Preview correctly; `crafttool verify`/`install` fail closed if
  that spec is missing from the active selection.
- `asar/v1/` is the previous generation (specs + a training/runtime layout) kept
  as the parity reference the v2 output is proven byte-identical against.

`crafttool patchmods sync --source <runtime-dir> --dest <dir>` (dry-run unless
`--apply`) mirrors the resulting `_patchmods` layout into a Studio install.

## Development

Read [`AGENTS.md`](AGENTS.md) first — it is the working agreement for this repo
(truth hierarchy, per-package rules, evidence requirements) and outranks habit.
Then [`docs/ROADMAP.md`](docs/ROADMAP.md) for the current phase and
[`compiler/FEATURE-MATRIX.json`](compiler/FEATURE-MATRIX.json) for per-feature status.

Minimum gate before claiming an increment done (real runs, not readings):

```bash
go test ./compiler/... -count=1
go vet ./compiler/...
go run ./tools/cmd/crafttool doctor
```

`crafttool verify` runs the wider gate (Go vet/tests, ASAR catalog validation,
prettier). Commits are authored solely by the human maintainer — AI co-author
trailers are stripped by the repo hook; enable it once per clone:

```bash
git config core.hooksPath scripts/hooks
```

## Stock references (machine-local, never committed)

Path tokens such as the Studio resources directory and the stock compiler
release (`compiler.release`) are resolved per machine by `crafttool doctor`
from environment/local config — see `docs/REFERENCE-INDEX.json`. The repo pins
**hashes**, not absolute paths or usernames.

## License

MIT — see [`LICENSE`](LICENSE).
