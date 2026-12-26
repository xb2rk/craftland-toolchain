# AGENTS.md — craftland-toolchain

Luật làm việc cho mọi agent/worker trong repo. File này thắng mọi thói quen mặc định của model. Khi xung đột với "cách nhanh nhất để test xanh", luật dưới đây thắng.

## Đọc theo thứ tự (mỗi lần bắt đầu session)

1. `AGENTS.md` (file này) — luật + reference index.
2. `.agents/HANDOFF.md` — trạng thái hiện tại, lệnh tái lập, việc còn lại.
3. `.agents/plan/README.md` → `.agents/plan/MASTER-PLAN-V2.md` — kế hoạch thực thi duy nhất đang sống.
   **Luật spec-first:** trước khi viết lexer/parser/bind phải trích đặc tả từ `project.fc-format/docs/GRAMMAR.md`, `compiler/internal/parser/grammar/*.g4` và dựng expected matrix/oracle. **Cấm dùng corpus làm debugger test→vá lặp.**
4. `.agents/memory/DECISIONS.md` (đọc 5 mục cuối) + `.agents/memory/DEBT.md` — quyết định và nợ được phép hoãn.
5. `docs/REFERENCE-INDEX.json` (hoặc `.agents/REFERENCES.md`) — đường dẫn/hash máy thật; **không bao giờ mò hoặc đoán path**.
6. `docs/ARCHITECTURE.md` khi chạm `compiler-v2/`, `compiler/README.md` khi chạm V1.

## References máy thật (đã verify 2026-12-25, chi tiết: `.agents/REFERENCES.md`)

| ID                      | Đường dẫn                                                                                                   | Vai trò                                                                                                                           |
| ----------------------- | ----------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `studio.resources`      | `C:\Users\N0BODY\AppData\Local\Programs\Craftland Studio\resources`                                         | `app.asar` (patch) + `app.real.asar` (stock backup)                                                                               |
| `compiler.release`      | `C:\Users\N0BODY\AppData\Local\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release` | `fccompile.exe`/`fccompile.real.exe` OB56 1.14.1 `DAC143C3…`, 48 `.fcc`, `BuiltinSymbol.json` `655E0099…`, `UGCMetaTypeMap.bytes` |
| `compiler.release.1140` | `C:\Users\N0BODY\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0\library\release`                   | bản pin hiện tại `fccompile.exe` 1.14.0 `3349E38D…`                                                                               |
| `project.pvz`           | `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC`                                    | project thật + `Temp\UGCLanguage\editorGen` + `Assets`                                                                            |
| `project.fc-format`     | `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\tools\fc-format`                    | `docs/GRAMMAR_AND_SYNTAX.md`, `docs/ARCHITECTURE.md`, `docs/history/*` (124 rules, NLSEMI)                                        |
| `ext.ffugclanguage`     | `C:\Users\N0BODY\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0`                                   | `dist/server_syntax.js`, `library/release`, `github/copilot-instructions.md`                                                      |
| `cache.root`            | `%LOCALAPPDATA%\craftland-toolchain\cache`                                                                  | 1.8 GB / 23.774 file (baseline 2026-12-25), **không có auto-prune**                                                               |

Mọi đường dẫn trên là **read-only** trừ `cache.root`; kiểm tra drift bằng `go run ./tools/cmd/crafttool doctor` (sau Phase 1) hoặc `docs/REFERENCE-INDEX.json`. Không khẳng định "không có môi trường" khi chưa kiểm tra path/hash.

## Luật big-bang (core-rewrite-guard)

- **Đơn vị công việc = thay thế package**, không vá hàm trong representation sai. Thay xong phải xóa đường cũ **trong cùng increment**. Không dual-path, không shim/facade, không "tạm thời" không hạn.
- Chỉ được giữ khi rewrite: **external contracts** (Studio slot argv/env, wire + `ScriptManifest.json` canonical-parity với stock, tính tất định) và **bằng chứng hành vi** (corpus/golden/probe/bench). Go API nội bộ, layout, cache format được phá tự do.
- Ưu tiên: `bảo trì > đúng có bằng chứng > mở rộng > tối ưu có đo > tốc độ viết code`.
- **Không `map[string][]any` / `map[int][]any` / diagnostics chuỗi / regex parse ngược / TypeText suy nghĩa** trong `compiler-v2`. Mọi khái niệm là kiểu đã đặt tên; mọi quan hệ là field có nghĩa.
- Nợ hoãn (VD fixed ID): tập trung trong **một policy duy nhất** + entry `.agents/memory/DEBT.md` kèm **test khóa hành vi hiện tại** + trigger mở lại. Cấm hardcode ID/project/graph name.
- Comment chỉ viết **why/invariant**; lịch sử để git/ADR, không khảo cổ trong code. Package `doc.go` + doc exported symbol là bắt buộc.

## Bản đồ monorepo & ranh giới

| Unit                | Vai trò                                                                                                             | Ranh giới cứng                                                                        |
| ------------------- | ------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| `compiler/`         | V1 đang chạy — **đóng băng tính năng**, chỉ giữ làm baseline/fallback tới cutover                                   | Không refactor thêm; không tính năng mới                                              |
| `compiler-v2/`      | Clean-room rewrite (module `craftland/compiler-v2`), xây từ nền trắng, **không copy code từ `compiler2/` archived** | stdlib-only; core thuần không IO/env/goroutine; mọi cache đi qua `BlobStore` có quota |
| `asar/`             | Patch `app.asar` (v1 lịch sử, v2 đang hoạt động theo `docs/superpowers/`)                                           | Không import Go/compiler; stock chỉ đọc+patch có hash-guard                           |
| `tools/`            | `crafttool` orchestrator (bootstrap/verify/parity/bench/cache/doctor/install)                                       | Subprocess + artifact JSON; không import domain compiler/ASAR                         |
| `lab/`              | Oracle, benchmark, thử nghiệm ngoài production                                                                      | Production không import; ANTLR nếu giữ chỉ ở đây                                      |
| `docs/`, `.agents/` | `docs/` = spec WHY/HOW ổn định; `.agents/` = trạng thái sống, quyết định, nợ, bằng chứng                            | Không nhét lịch sử vào code comment                                                   |

Giao tiếp liên ngôn ngữ duy nhất: artifact JSON/CLI ở `tools/` và env contract `FCC_*` giữa `asar` ↔ slot wrapper. Publish/Build **luôn stock-direct**.

## Lệnh chuẩn

```bash
go run ./tools/cmd/crafttool bootstrap
go run ./tools/cmd/crafttool verify
go run ./tools/cmd/crafttool cache stats
go test ./compiler/... -count=1
FC_REQUIRE_STOCK_PARITY=1 FC_TEST_COMPILER=<stock> go test ./compiler/backend -run TestParity -count=1
```

## Kỷ luật thực thi

- Mỗi increment: test đỏ ở boundary mới → implement → xóa cũ → **parity + benchmark gate** → commit revert được. Regression >5% không lý do ghi trong commit = chặn merge.
- Lệch plan phải sửa plan trước (ghi lý do), không lệch lặng lẽ.
- Trước khi báo xong: chạy toàn bộ suite liên quan, `go vet`, và grep dấu hiệu nợ: dual-path, stringly diagnostics/keys, opcode const trùng, `os.ReadFile` trong pure core, `O_APPEND` không rotate, `fsync` trên cache rebuildable.

## REA + Ghidra (khi bế tắc)

Mặc định dùng fixture + stock probe. **Bắt buộc REA/Ghidra (timeout 60 phút)** khi: diff wire/ID/field-presence mà probe không giải thích được, câu hỏi counter/thứ tự cấp ID, stock accept vs candidate reject ở pha semantic, hoặc thêm generation/protocol mới. Clean-room: raw dump để ngoài Git (`evidence/`), không bao giờ copy decompile/pseudocode vào production.
