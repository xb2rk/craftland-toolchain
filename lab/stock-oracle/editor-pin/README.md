# Vendored editor pin

Frozen copy of the PVZ `Temp/UGCLanguage/editorGen` snapshot
(2026-12-31), so `TestStockDiagnosticParity` runs hermetically
without `CRAFTLAND_PROJECTS_ROOT` (CI included). The sweep
prefers the live PVZ pin when the env var points at one and
falls back to this directory.

| File | sha256 |
| --- | --- |
| EditorGenSymbol.json | abb1ae511dbd5ccd36f5fbe1edbc1cf8786f0f7311ad60d8a709d113560261fc |
| EditorGenLib.fcc | 2a23e7e95552bb8deaedc05196f6d9aac891538e46f85872dc8bf87efaa550d3 |
| BA9iBjOL.fcc | 1328aa9a45d2187ee1ef46bdfd568a5f7e0d6b82682de17da7546026f99bd3ae |
| sQGQ0ldo.fcc / wehss29x.fcc | e56d400e8e7ccef4ee61fcb83aa68de718d56baf60c94ec3c23104bf3f57caff |

Refresh: copy the five files from the PVZ editorGen dir over
this directory, update the hashes above, and regenerate the
oracle matrix (`lab/stock-oracle/run.sh`, which also rewrites
`expected/pins.json`) so matrix and pin stay paired. Note the
matrix in `expected/` was generated under an older pin
(`pins.json`); the seed verdicts are insensitive to the pin
evolution between the two snapshots (sweep green under both).
