# References — nguồn sự thật máy thật

Verify lần cuối: **2026-12-28**. Machine-readable: [`docs/REFERENCE-INDEX.json`](../docs/REFERENCE-INDEX.json).
Quy tắc: mọi path dưới đây là **read-only** trừ `cache.root`. Không mò, không đoán, không tự thay bằng bản khác khi hash lệch — báo drift và cập nhật registry có bằng chứng.

## Token chuẩn hoá (máy-độc-lập)

Registry **không** chứa username/path tuyệt đối của một máy. Path dùng token,
được `crafttool doctor` expand (`tools/internal/crafttool/references.go`):

| Token | Nguồn expand | Ghi chú |
| --- | --- | --- |
| `${LOCALAPPDATA}` | `os.UserCacheDir()` (`%LOCALAPPDATA%`) | Studio install nằm ở đây: `Programs\Craftland Studio` |
| `${APPDATA}` | `os.UserConfigDir()` (`%APPDATA%`, Roaming) | Chỉ cho user **settings** (vd VSCode `Code\User`); install/extension không nằm ở đây |
| `${USERPROFILE}` | `os.UserHomeDir()` | VSCode extension: `${USERPROFILE}\.vscode\extensions\craftlandstudio.ffugclanguage-*` |
| `${PROJECTS_ROOT}` | `$CRAFTLAND_PROJECTS_ROOT` | Root chứa các project game; **per-machine** (vd `D:\Craftland Projects`). Chưa đặt env ⇒ `doctor` `[skip]` các ref này, không fail |

Hash pin trong registry là phần máy-độc-lập và được giữ nguyên.

## References

| ID                      | Đường dẫn (token)                                                                                                        | Vai trò & cách dùng                                                                                                                                                                                                                                                                                                                      |
| ----------------------- | -------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `studio.resources`      | `${LOCALAPPDATA}\Programs\Craftland Studio\resources`                                                                    | `app.asar` (đã patch) + `app.real.asar` (stock backup, `32d0f0d4…4ab` theo `tools/stock-hashes.json`). Chỉ đọc/so hash; không ghi đè ngoài quy trình release có gate.                                                                                                                                                                    |
| `compiler.release`      | `${LOCALAPPDATA}\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release`                            | 48 `.fcc` + `BuiltinSymbol.json` (`655E0099…`, trùng extension) + `UGCMetaTypeMap.bytes` (110660 B) + `fccompile.exe`/`fccompile.real.exe` **OB56 1.14.1 `DAC143C3…0261E`**. Oracle parity hiện tại của máy; **khác pin `3349e38d…` trong `profiles.json`** (xem DEBT-002). |
| `compiler.release.1140` | `${USERPROFILE}\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0\library\release`                                 | `fccompile.exe` **1.14.0 `3349e38d…108c`** — bản đang được `profiles.json`, golden, `testenv` pin; dùng để đối chứng 1.14.0 vs 1.14.1 trong Phase 0. Extension mới hơn (1.12.1+) cũng có thể cùng tồn tại; pin theo **version thư mục + hash**, không mặc định "mới nhất". |
| `project.pvz`           | `${PROJECTS_ROOT}\PlantsVsZombiesFCC`                                                                                    | `Assets` + `Temp\UGCLanguage\editorGen` + `tools\fc-format`. Project parity/bench chuẩn.                                                                                                                                                                                                                                                  |
| `project.fc-format`     | `${PROJECTS_ROOT}\PlantsVsZombiesFCC\tools\fc-format`                                                                    | **`docs/GRAMMAR.md` (single source of truth: token vocabulary, 124 rule, precedence, §11 ambiguity resolutions)**; `docs/GRAMMAR_AND_SYNTAX.md`, `docs/ARCHITECTURE.md`, `docs/history/GRAMMAR_EVIDENCE.md`, `baselines/plantsvszombies.json` (301-file corpus). **Đọc GRAMMAR.md trước khi viết lexer/parser.** |
| `ext.ffugclanguage`     | `${USERPROFILE}\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0`                                                | `dist/server_syntax.js` (124 parser rules), `dist/server_semantic.js`, `library/release`, `github/copilot-instructions.md`, `snippets/`. Grammar oracle JS; không có `.g4` gốc.                                                                                                                                                 |
| `project.digapet`       | `${PROJECTS_ROOT}\DigAPet`                                                                                                | Project test/parity: `Assets` + `Temp\UGCLanguage\editorGen`.                                                                                                                                                                                                                                                                            |
| `project.fish-it`       | `${PROJECTS_ROOT}\fish-it`                                                                                                | Project test/parity: `Assets` + `Temp\UGCLanguage\editorGen`.                                                                                                                                                                                                                                                                            |
| `project.lethalrun`     | `${PROJECTS_ROOT}\LethalRun`                                                                                              | Project test/parity (nhỏ nhất): `Assets` + `Temp\UGCLanguage\editorGen`.                                                                                                                                                                                                                                                                    |
| `project.plantsvspet`   | `${PROJECTS_ROOT}\plantsvspet`                                                                                            | Project test/parity: `Assets` + `Temp\UGCLanguage\editorGen`.                                                                                                                                                                                                                                                                            |
| `project.stealapet`     | `${PROJECTS_ROOT}\StealAPet-2611041441-build`                                                                            | Project test/parity: `Assets` + `Temp\UGCLanguage\editorGen`.                                                                                                                                                                                                                                                                            |
| `cache.root`            | `${LOCALAPPDATA}\craftland-toolchain\cache`                                                                             | Mặc định khi `FC_CACHE_DIR` rỗng. Baseline 2026-12-25: 1.8 GB / 23.774 file (`v2/l3` 636 MB, `v2/inc/_graphs` 629 MB, legacy `l1` 236 MB + `bundles` 212 MB). Được phép dọn/maintenance.                                                                                                                                             |

## 6 project test

Full gate (baseline/parity) dùng cả 6 project trên; mỗi increment trong lúc
code chỉ cần unit fixtures + project nhỏ nhất (`LethalRun`). Mỗi project chạy
riêng với env (harness hiện tại nhận **một** project mỗi lần chạy):

```powershell
$env:CRAFTLAND_PROJECTS_ROOT = 'D:\Craftland Projects'   # per-machine, không commit
$env:FC_RELEASE_ROOT  = "$env:LOCALAPPDATA\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release"
$env:FC_PROJECT_ROOT  = "$env:CRAFTLAND_PROJECTS_ROOT\LethalRun\Assets"
$env:FC_EDITOR_ROOT   = "$env:CRAFTLAND_PROJECTS_ROOT\LethalRun\Temp\UGCLanguage\editorGen"
go test ./compiler-v2.5/internal/oracle -run TestStockVsV25Smoke -v -count=1 -timeout 300s
```

## Lệnh kiểm tra drift

```bash
go run ./tools/cmd/crafttool doctor          # sau Phase 1 sẽ kiểm tra cả registry này
Get-FileHash -Algorithm SHA256 "<path>"      # Windows PowerShell
```

Khi path hoặc hash lệch: (1) ghi vào `.agents/memory/EVIDENCE.md`, (2) cập nhật `docs/REFERENCE-INDEX.json` + file này trong cùng commit, (3) nếu là stock compiler thì chạy đối chứng parity trước khi re-pin.
