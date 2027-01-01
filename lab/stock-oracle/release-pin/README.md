# Vendored stock release pin

Frozen subset of the stock `fccompile` release directory
(OB56 line, copied 2027-01-01 from the local Studio install):
every `*.fcc` library plus `BuiltinSymbol.json` — the only
inputs `backend.LoadInputs` reads from a release dir
(mirror JSON + library sources). Executables and
`UGCMetaTypeMap.bytes` are excluded (unread by the loader).

Purpose: the oracle gates (`TestStockDiagnosticParity`,
`TestCandidateGoldenBundles`) pass this directory as a
`ReleaseHints` candidate, so they run hermetically on
stockless CI runners. Resolution order: explicit
`-release` / `CRAFTLAND_STOCK_RELEASE` env → this pin →
standard install roots.

| File | sha256 |
| --- | --- |
| BuiltinSymbol.json | 655e0099ad23ad1131ec72f846e4d4797bc2848196a2f93fb40a0acd8e1898ba |

All other files: see `sha256sums.txt` (regenerated with the
pin). Refresh: re-copy `*.fcc` + `BuiltinSymbol.json` from
the install release dir over this directory, regenerate
`sha256sums.txt`, update the hash above, and regenerate the
oracle matrix (`lab/stock-oracle/run.sh`) so pin and matrix
stay paired. See INVENTORY.md "Hermetic CI operation".
