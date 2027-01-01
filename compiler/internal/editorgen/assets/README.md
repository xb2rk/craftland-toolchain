# Vendored stock assets (embedded)

Byte-exact copies extracted from the installed Studio
`app.asar` (FE 1.20.4830487, asar SHA-256 pinned in
`docs/EDITOR-FLOW-MAP.md` §7.1), embedded via `go:embed`
so headless editorGen generation works without a Studio
install:

| File | Stock source in app.asar | sha256 |
| --- | --- | --- |
| `description.ecad` | `ECA/description.ecad` | 7b6da9d4c8f1a818e1f3532a2492dd2c199bd9f29ce47ae61d678edcb715965a |
| `WorkshopAudio.csv` | `Config/csv/sound/WorkshopAudio.csv` | 9caeecc8e44c06faad252d4767c5ef7f1941910fc8d31585ba67acb2f475d7c5 |
| `fe_loc-en.json` | `Config/loc/FE/fe_loc-en.json` | b6c974519b016bb4d46768b653a0fde26486d4648ff98ec01266b4744b84dc77 |
| `ff-en.json` | `Config/loc/FF/en.json` | 224044671eb36c7c1d55b67c626e5bd0d2fee0b4aca44369e71049922dbc9311 |

Hashes are machine-checked by
`TestEmbeddedStockAssetsPinned` and mirrored in
`sha256sums.txt`. The `.gitattributes` `-text` rule for
this directory keeps the bytes identical on every
platform. Refresh: re-extract from the new stock asar,
re-copy, update both hash listings in the same commit
(mirroring the vendored `docs/GRAMMAR.md` discipline). An
explicit `-description`/`-config` path always wins over
these embedded copies.
