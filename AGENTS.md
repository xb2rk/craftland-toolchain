# AGENTS.md — craftland-toolchain

Luật làm việc cho mọi agent/worker trong repo. File này thắng mọi thói quen mặc định của model. Khi xung đột với "cách nhanh nhất để test xanh", luật dưới đây thắng.

## Đọc theo thứ tự (mỗi lần bắt đầu session)

1. `AGENTS.md` (file này) — luật + reference index.
2. `.agents/HANDOFF.md` — trạng thái hiện tại, lệnh tái lập, việc còn lại.
3. `.agents/plan/README.md` → `.agents/plan/PHASE-8-GRAMMAR-FIRST-ROADMAP.md` — kế hoạch thực thi duy nhất đang sống (phase cũ ở `.agents/archived/plan/`, chỉ tra cứu).
   **Luật GRAMMAR-first:** trước khi viết lexer/parser/bind phải **đọc mục liên quan trong `project.fc-format/docs/GRAMMAR.md` và trích số mục** (124 rule §13, precedence §8.1, ambiguity §11); chỉ khi GRAMMAR im lặng/mâu thuẫn mới đối chiếu `compiler/internal/parser/grammar/*.g4` + bundle `server_syntax.js`. **Expected matrix sinh từ GRAMMAR** (mỗi hàng gắn `GRAMMAR §`); stock run chỉ để pin diag-code/bytes và làm trọng tài. **Cấm dùng corpus làm debugger test→vá lặp**, cấm mò luật bằng cách chạy stock trên fixture tự chế.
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
| `project.fc-format`     | `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\tools\fc-format`                    | **`docs/GRAMMAR.md` (1080 dòng — authority ngữ pháp/ngữ nghĩa số 1: §2 token, §3–§11, §13 rule index 124, §14 concordance)**; `docs/GRAMMAR_AND_SYNTAX.md`, `docs/ARCHITECTURE.md` phụ |
| `ext.ffugclanguage`     | `C:\Users\N0BODY\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0`                                   | `dist/server_syntax.js`, `library/release`, `github/copilot-instructions.md`                                                      |
| `cache.root`            | `%LOCALAPPDATA%\craftland-toolchain\cache`                                                                  | 1.8 GB / 23.774 file (baseline 2026-12-25), **không có auto-prune**                                                               |

Mọi đường dẫn trên là **read-only** trừ `cache.root`; kiểm tra drift bằng `go run ./tools/cmd/crafttool doctor` (sau Phase 1) hoặc `docs/REFERENCE-INDEX.json`. Không khẳng định "không có môi trường" khi chưa kiểm tra path/hash.

## Luật test (gỡ 2026-12-27) + luật cấm vá cứng

- **ĐƯỢC và BẮT BUỘC chạy test** ở phạm vi unit/package/fixture: `go test ./compiler-v2/<pkg>/...`, test đỏ trước ở boundary mới (red-first), `-race`/fuzz/bench trên fixture được phép. Mọi xác nhận phải có lệnh chạy thật + output; không báo "xanh" bằng đọc code.
- **VẪN CẤM tuyệt đối test trên Project Full** tới khi code đầy đủ **và** chủ repo cho phép tường minh (gate G8 trong `PHASE-8-GRAMMAR-FIRST-ROADMAP.md`): mọi test/host đọc cả project (`FC_TEST_PROJECT`, PVZ/DigAPet/Bee-Swarm/fish-it/StealAPet/LethalRun…), 48 `.fcc` stock, `corpus/` full, mutation full, hoặc harness chạy `session.Compile` trên project thật. Chạy nhầm = hủy increment. (Harness `corpus_parity_test.go` dựng lại ở G1 **chỉ** chạy fixture trong `testdata/`, không nhận path project.)
- **CẤM VĨNH VIỄN** vá để hạ diagnostic: thêm nhánh `if/switch/case` khóa theo tên project/enum/graph/ID, hoặc field witness mọc theo diagnostic. `switch` trên kiểu đã đặt tên (carrier/origin/kind) và bảng dữ liệu (catalog/descriptor/mirror) là hợp lệ. Mọi luật semantic mới phải có: trích `GRAMMAR.md §` (hoặc `OB56 §`/mirror/EditorGen khi GRAMMAR im lặng) + fixture + expected (stock pin code/bytes) **trước** khi viết code (D-059, `docs/OB56-COMPILER-REWRITE-SPEC.md §3`).
- **CẤM** tạo git branch mới khi chưa có lệnh tường minh; khi báo cáo phải phân biệt "code branch" và "git branch".
- Vi phạm luật Project-Full / vá cứng = hủy increment, revert về gate fixture xanh gần nhất.

## Luật big-bang (core-rewrite-guard)

- **Đơn vị công việc = thay thế package**, không vá hàm trong representation sai. Thay xong phải xóa đường cũ **trong cùng increment**. Không dual-path, không shim/facade, không "tạm thời" không hạn.
- Chỉ được giữ khi rewrite: **external contracts** (Studio slot argv/env, wire + `ScriptManifest.json` canonical-parity với stock, tính tất định) và **bằng chứng hành vi** (fixture/golden/probe/bench ở phạm vi `testdata`, không phải Project Full). Go API nội bộ, layout, cache format được phá tự do.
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
# Được phép: test unit/package/fixture trong compiler-v2 (bắt buộc, red-first)
go test ./compiler-v2/<pkg>/... -count=1
go test ./compiler-v2/session/ -run '<FixtureName>' -count=1   # harness G1, chỉ fixture
# CẤM tới G8 + phép tường minh: mọi lệnh đọc project full, vd
#   FC_TEST_PROJECT=... go test ./compiler/backend -run TestParityProjectWithStock
#   go test -tags parity ./compiler-v2/session -run TestCorpusParityFullProject   # (dạng full-project)
```

## Kỷ luật thực thi

- Mỗi increment: test đỏ ở boundary mới (fixture/unit) → implement → xóa cũ cùng increment → chạy suite liên quan trong phạm vi fixture/package → **parity (fixture) + benchmark gate** → commit revert được. Regression >5% không lý do ghi trong commit = chặn merge.
- Lệch plan phải sửa plan trước (ghi lý do), không lệch lặng lẽ.
- Trước khi báo xong: chạy mọi suite liên quan (phạm vi fixture/package), `go vet`, và grep dấu hiệu nợ: dual-path, stringly diagnostics/keys, opcode const trùng, `os.ReadFile` trong pure core, `O_APPEND` không rotate, `fsync` trên cache rebuildable. Không được mở rộng phạm vi sang Project Full để "chắc ăn hơn".

## REA + Ghidra (khi bế tắc)

Thứ bậc authority: `GRAMMAR.md` → `.g4`/`server_syntax.js` (khi GRAMMAR im lặng) → `OB56 §3` + mirror/EditorGen pins → stock catalog (diag code/severity, §package G0) → stock probe (xác nhận/pin, không khám phá luật) → REA/IDA. **Bắt buộc REA/Ghidra (timeout 60 phút)** chỉ khi các tầng trên không giải thích được: diff wire/ID/field-presence, câu hỏi counter/thứ tự cấp ID, stock accept vs candidate reject ở pha semantic, hoặc thêm generation/protocol mới. Clean-room: raw dump để ngoài Git (`evidence/`), không bao giờ copy decompile/pseudocode vào production.
