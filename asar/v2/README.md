# asar v2

Semantic, AST-anchored ASAR patch toolchain for Craftland Studio.

- One Zod-validated catalog in `catalog/catalog.json` with baseline pins.
- Semantic targets (`entry:`, `chunk:`, `symbol:`, `literal`, `leafPrefix`).
- `oxc-parser` scope + `magic-string` application; `$v`/`$x` capture templates
  on the high-risk anchors (publish chain, CSS hashes, renamed identifiers),
  remaining literal finds proven identical across both frozen baselines.
  Duplicates fail closed; a dupscan-lite gate covers exact-find copies in
  other leaves via baseline-scoped dispositions. The v1 signature-span gate
  is not ported (post-patch invariants cover the publish chain instead).
- Frozen baseline stock `1.20.4825069` (evidence outside Git).

See `docs/superpowers/specs/2026-12-25-asar-v2-design.md`.

Deferred: the v1 perf/trial spec group is not ported in v2.0 (only the 26
active specs). Port it as an additional catalog/baseline after v2.0 parity
stays green on the frozen stock.

`runtime/` JS is a generated copy of the v1 build output (kept byte-identical
for differential parity; listed in root `.prettierignore`). Regenerate it by
building `asar/v1` and copying `dist/runtime` here; do not hand-edit.
