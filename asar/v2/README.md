# asar v2

Semantic, AST-anchored ASAR patch toolchain for Craftland Studio.

- Zod-validated catalog split for per-spec editing (see Layout).
- Semantic targets (`entry:`, `chunk:`, `symbol:`, `literal`, `leafPrefix`).
- `oxc-parser` scope + `magic-string` application; `$v`/`$x` capture templates
  on the high-risk anchors (publish chain, CSS hashes, renamed identifiers),
  remaining literal finds proven identical across both frozen baselines.
  Duplicates fail closed; a dupscan-lite gate covers exact-find copies in
  other leaves via baseline-scoped dispositions. The v1 signature-span gate
  is not ported (post-patch invariants cover the publish chain instead).
- Frozen baseline stock `1.20.4825069` (evidence outside Git).

## Catalog layout

```
catalog/
├─ catalog.json        # index: schemaVersion, baselineId, selection[], denyList[]
├─ baselines.json      # frozen-stock fingerprints
├─ dispositions.json   # baseline-scoped gate dispositions
└─ specs/
   ├─ loader.spec.json
   ├─ publish-route.spec.json
   └─ ...             # one file per spec; filename must equal <id>.spec.json
```

Browse with `catalog list [--status trial|production|retired]` and
`catalog show <id>` instead of opening the whole catalog. The engine assembles
index + dispositions + spec files into one `CatalogV2` at load time and
validates the cross-field rules (selection closure, mandatory
`publish-route`, deny-list, duplicate ids) on the assembled result.

## Runtime

`runtime/` ships built JS directly (byte-identical to the v1 build output,
kept for differential parity; listed in root `.prettierignore`). See
`runtime/README.md`. Edit the JS here when changing runtime behavior.

Deferred: most of the v1 perf/trial group is not ported yet (only the active
set plus the P1/editor/UX trials listed in `docs/SPEC-AUDIT.md`). Port the
rest as additional catalog specs after v2.0 parity stays green.

See `docs/superpowers/specs/2026-12-25-asar-v2-design.md`.
