# References — nguồn sự thật máy thật

Verify lần cuối: **2026-12-25**. Machine-readable: [`docs/REFERENCE-INDEX.json`](../docs/REFERENCE-INDEX.json).
Quy tắc: mọi path dưới đây là **read-only** trừ `cache.root`. Không mò, không đoán, không tự thay bằng bản khác khi hash lệch — báo drift và cập nhật registry có bằng chứng.

| ID                      | Đường dẫn tuyệt đối                                                                                         | Vai trò & cách dùng                                                                                                                                                                                                                                                         |
| ----------------------- | ----------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `studio.resources`      | `C:\Users\N0BODY\AppData\Local\Programs\Craftland Studio\resources`                                         | `app.asar` (đã patch) + `app.real.asar` (stock backup, `32d0f0d4…4ab` theo `tools/stock-hashes.json`). Chỉ đọc/so hash; không ghi đè ngoài quy trình release có gate.                                                                                                       |
| `compiler.release`      | `C:\Users\N0BODY\AppData\Local\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release` | 48 `.fcc` + `BuiltinSymbol.json` (`655E0099…`, trùng extension) + `UGCMetaTypeMap.bytes` (110660 B) + `fccompile.exe`/`fccompile.real.exe` **OB56 1.14.1 `DAC143C3…0261E`**. Oracle parity hiện tại của máy; **khác pin `3349e38d…` trong `profiles.json`** (xem DEBT-002). |
| `compiler.release.1140` | `C:\Users\N0BODY\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0\library\release`                   | `fccompile.exe` **1.14.0 `3349e38d…108c`** — bản đang được `profiles.json`, golden, `testenv` pin; dùng để đối chứng 1.14.0 vs 1.14.1 trong Phase 0.                                                                                                                        |
| `project.pvz`           | `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC`                                    | `Assets` (315 `.fcg`) + `Temp\UGCLanguage\editorGen` + `tools\fc-format`. Project parity/bench chuẩn.                                                                                                                                                                       |
| `project.fc-format`     | `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\tools\fc-format`                    | `docs/GRAMMAR_AND_SYNTAX.md` (NLSEMI, 124 rules, line-break legality), `docs/ARCHITECTURE.md`, `docs/history/GRAMMAR_EVIDENCE.md`, `docs/history/FC_COMPILER_EXTERNAL_EVIDENCE_2026-10-26.md`, `baselines/plantsvszombies.json`. Nguồn WHY cho frontend/grammar.            |
| `ext.ffugclanguage`     | `C:\Users\N0BODY\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0`                                   | `dist/server_syntax.js` (2.09 MB, 124 parser rules), `dist/server_semantic.js`, `library/release`, `github/copilot-instructions.md`, `snippets/`. Grammar oracle JS; không có `.g4` gốc.                                                                                    |
| `cache.root`            | `C:\Users\N0BODY\AppData\Local\craftland-toolchain\cache`                                                   | Mặc định khi `FC_CACHE_DIR` rỗng. Baseline 2026-12-25: **1.8 GB / 23.774 file** (`v2/l3` 636 MB, `v2/inc/_graphs` 629 MB, legacy `l1` 236 MB + `bundles` 212 MB). Được phép dọn/maintenance.                                                                                |

## Lệnh kiểm tra drift

```bash
go run ./tools/cmd/crafttool doctor          # sau Phase 1 sẽ kiểm tra cả registry này
Get-FileHash -Algorithm SHA256 "<path>"      # Windows PowerShell
```

Khi path hoặc hash lệch: (1) ghi vào `.agents/memory/EVIDENCE.md`, (2) cập nhật `docs/REFERENCE-INDEX.json` + file này trong cùng commit, (3) nếu là stock compiler thì chạy đối chứng parity trước khi re-pin.
