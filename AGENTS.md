# AGENTS.md — craftland-toolchain (refactor/v1 big-bang)

Luật làm việc cho mọi agent/worker trong repo. File này thắng mọi thói quen mặc định của model.
File này + `compiler/FEATURE-MATRIX.json` + `docs/ROADMAP.md` là ba nguồn chuẩn duy nhất của đợt
refactor. Mọi tài liệu cũ đều là evidence, không còn là authority.

## Trạng thái nhánh

- Branch: `refactor/v1` — big-bang `compiler/` trống từ đầu, port best-of (ngữ nghĩa V1 + kiến trúc V3).
  Tag trước khi bắt đầu: `pre-bigbang-2026-12-28`. Lộ trình đầy đủ: `docs/ROADMAP.md`.
- `compiler/` = module mới duy nhất đang phát triển (`craftland/compiler`). **Chỉ code trong này.**
- `archived/` (compiler v1/v2/v2.5/v3, agents/docs cũ, CI cũ) đã xoá khỏi `main` ngay sau tag
  `v1.0.0` (2026-12-31) — snapshot pre-cleanup nằm ở tag đó; cần tra oracle V1 thì checkout tag
  `v1.0.0`. Lý do: FEATURE-MATRIX đã complete (38 ported / 2 intentional-delta / 3 deferred-seam,
  0 pending) nên 837 file đóng băng không còn là nguồn làm việc hằng ngày, chỉ gây nhiễu.
- `lab/oracle/`, `lab/stock-oracle/`, `lab/grammar-oracle/` = tài sản bằng chứng giữ nguyên (tracked). `corpus/` ở root chỉ là thư mục local (gitignored), không phải nguồn tracked.
- `tools/`, `asar/` = tooling hạ tầng, không thuộc đợt big-bang này.

## Phân cấp sự thật (thắng khi xung đột)

1. `docs/GRAMMAR.md` trong repo này (snapshot vendored của grammar.formatter, ngữ pháp/ngữ nghĩa số 1; upstream là ref `grammar.formatter` ở References — snapshot lệch upstream thì upstream thắng và refresh snapshot cùng commit).
2. Stock pins + oracle: `compiler.release` OB56, `lab/stock-oracle/expected`, corpus V1.
3. Facts V1 đã neo trong drift audit (snapshot `docs/V3_V1_DRIFT_AUDIT_2026-04-28.md` ở tag `v1.0.0`, §12, §15).
4. Docs/plan cũ trong snapshot `archived/` ở tag `v1.0.0` và `.agents/` — chỉ để tra cứu, không tự làm authority.

V1 sai với OB56 ở đâu thì GRAMMAR thắng; mỗi delta như vậy là một row `intentional-delta`
trong FEATURE-MATRIX kèm nguồn, không sửa lặng lẽ.

## Đọc theo thứ tự (mỗi lần bắt đầu session)

1. `AGENTS.md` (file này) và các row FEATURE-MATRIX của package hôm nay.
2. `docs/ROADMAP.md` — phase hiện tại, cổng nghiệm thu.
3. `docs/REFERENCE-INDEX.json` và `.agents/REFERENCES.md` — đường dẫn/hash máy thật; **không mò/đoán path**.
4. Evidence lịch sử trong snapshot `archived/agents/memory/` ở tag `v1.0.0` và drift audit khi chạm khu vực có lịch sử.
5. Engram: search theo topic của package hôm nay (xem mục Memory).

## References máy thật (read-only trừ cache.root)

| ID | Đường dẫn (token, expand bởi `crafttool doctor`) | Vai trò |
| --- | --- | --- |
| `studio.resources` | `${LOCALAPPDATA}\Programs\Craftland Studio\resources` | `app.asar` / `app.real.asar` (stock backup) |
| `compiler.release` | `${LOCALAPPDATA}\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release` | stock `fccompile.exe` OB56 1.14.1, 48 `.fcc`, `BuiltinSymbol.json`, `UGCMetaTypeMap.bytes` |
| `compiler.release.ob56ext` | `${USERPROFILE}\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.1\library\release` | `fccompile.exe` dòng OB56 (`1.14.x`=OB56, `1.13.x`=OB55, `x`=hotfix; xem INDEX) |
| `project.pvz` | `${PROJECTS_ROOT}\PlantsVsZombiesFCC` | project thật + `Temp\UGCLanguage\editorGen` + `Assets` |
| `grammar.formatter` | `${USERPROFILE}\Documents\Git\craftland-formatter` | `docs/GRAMMAR.md` 1290 dòng (authority ngữ pháp/ngữ nghĩa số 1, đã kiểm chứng 2026-12-28); `docs/GRAMMAR_AND_SYNTAX.md`, `docs/ARCHITECTURE.md` phụ. Bản vendored trong PVZ xem `project.pvz` |
| `ext.ffugclanguage` | `${USERPROFILE}\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.1` | `dist/server_syntax.js`, `library/release`, copilot instructions |
| `project.digapet` / `project.fish-it` / `project.lethalrun` / `project.plantsvspet` / `project.stealapet` / `project.steal-an-egg` | `${PROJECTS_ROOT}\<DigAPet\|fish-it\|LethalRun\|plantsvspet\|StealAPet\|Steal-An-Egg>` | 7 project test/parity thật (mỗi project: `Assets` + `Temp\UGCLanguage\editorGen`); StealAPet dùng bản build snapshot `StealAPet-<timestamp>-build` (bản source `StealAPet` đang dang dở, cả stock lẫn candidate đều reject — không dùng làm đối chứng parity) |
| `cache.root` | `${LOCALAPPDATA}\craftland-toolchain\cache` | cache local (bounded policy) |

Token: `${LOCALAPPDATA}` = `os.UserCacheDir()`, `${APPDATA}` = `os.UserConfigDir()` (Roaming),
`${USERPROFILE}` = `os.UserHomeDir()`, `${PROJECTS_ROOT}` = `$CRAFTLAND_PROJECTS_ROOT` (đặt per-machine,
vd `D:\Craftland Projects`; chưa đặt thì `doctor` skip các ref project, không fail).
**Không bao giờ commit username/path tuyệt đối của một máy** — hash pin trong registry là phần máy-độc-lập.
Không khẳng định "không có môi trường" khi chưa kiểm tra path/hash.

## Editor recon (app.asar)

- Nguồn sự thật cho luồng editor là stock **đang cài** theo hash đã ghi trong
  `docs/EDITOR-FLOW-MAP.md`. Extract/beautify bằng `scripts/recon/stock-extract.mjs`
  + `scripts/recon/beautify-all.mjs` ra scratch gitignored; không sửa bản extract,
  không coi thư mục `Git\app.asar` cũ là source. Beautify chỉ là format lại JS minified.
- `docs/EDITOR-FLOW-MAP.md` (cái gì chạy, bằng chứng nào) + engram topic
  `editor-flow/recon` (tại sao chốt thế) là một cặp phải cập nhật cùng nhau.
- Heap `io-*` tải/import trong catalog đã **retired** (xem map mục 12): không revive,
  không promote, không dùng làm thiết kế khi chưa có baseline stock mới +
  A/B trên project thật + cổng bundle/visual ở gameview.
- Module `_patchmods` là bề mặt deploy riêng, chưa được bao phủ bởi quyết định trên:
  phải audit từng module trước khi dựa vào. Probe mới luôn bắt đầu bằng observer read-only.
- Không bypass đường construction của `_importSingle`; wasm (EditorApp/GameApp) là
  consumer ở ranh giới, không phải bề mặt patch.

## Cấu trúc đích (`compiler/`)

```text
compiler/
  cmd/fccompile/ (unified: dev CLI + Studio slot wrapper)
  internal/
    contract/ dialect/ wire/ source/ toolchain/
    frontend/{ast,lexer,parser}/
    sema/ facts/ alloc/ ir/ lower/ emit/ assembly/ validate/
    parity/ archguard/ (test-only)  testkit/ (test-only)
    session/ backend/ studiowrap/ blobstore/ parallel/
  FEATURE-MATRIX.json
  testdata/{core,edge,false_positive,corpus_v1,stock_oracle}/
```

Luồng dữ liệu: `Snapshot → AST → sema(Ref + Facts) → alloc freeze → IR → wire .fcg/.fccb → index/row/manifest → validate`.
Session chỉ orchestrate. Các package ngoài lõi (đều qua seam có chủ sở hữu, không vào core):
`blobstore` (cache store), `backend` (identity/load/compile/publish),
`studiowrap` (Studio slot adapter), `parallel` (worker pool tất định) và
`cmd/fcwrap`. Row `seam-daemon-hotreload` vẫn deferred (hoãn — xem ROADMAP).

## Luật kỹ thuật (bắt buộc)

- **Single-read**: source/toolchain đọc 1 lần, truyền `Snapshot/Generation` immutable; phase sau không đọc đĩa.
- **Một câu hỏi, một chủ sở hữu**: tra tên → sema; cấp ID → alloc; schema → wire; từ vựng/hằng số → dialect;
  kiểm artifact → validate. Thêm cạnh import phải sửa bảng archguard kèm lý do.
- **Typed > stringly**: không `map[string][]any`, không diagnostics chuỗi, không so tên type bằng chuỗi ngoài
  dialect/biên resolve. Carrier là handle typed; mọi fact của carrier (`int`, `BigFloat`, …) nằm trong **một row**
  ở dialect (port mẫu V1 `carrier.go` D-050), validate pin fail-closed lúc load.
- **Field ratchet (core envelopes only):** chỉ các struct envelope/sealed lõi (`Diagnostic`, `Span`, Ref envelope + payloads, `TypeRef`, verdict families, wire/dialect vocabulary rows, `DeclInfo`, session envelopes) có entry trong bảng field-count của `archguard` (`field_ratchet_test.go`); struct dữ liệu thường (AST nodes, IR payloads, toolchain mirrors) không cap — shape của chúng do corpus/golden tests pin. Nâng trần = sửa bảng kèm lý do trong cùng commit. `Ref` là envelope nhỏ + sealed payload theo kind — cấm god-struct kiểu "only the fields for Kind are meaningful" của V3; thêm kind mới là thêm payload struct riêng, không thêm field vào struct chung. **Ngân sách Row/Ctx/Verdict (review rule, không có test máy):** thêm một `Row`/`Ctx`/`Verdict` type mới phải xoá một đường cũ có kích thước ngang bằng hoặc lớn hơn trong cùng increment.
- **Thứ tự `if` phải giải thích được**: các họ quyết định có thứ tự (cast, call candidates, platform points,
  decl-kind emit) mã hóa thành ordered rule table `Rule{ID, Why, Source}` trong package chủ;
  diagnostic mang rule ID; fixture đặt tên theo rule ID. Cấm chen `if` khóa theo tên project/enum/graph/ID để hạ diagnostic.
- **Hằng số ID-space một nguồn**: `IDFloor` (100000, vùng stock/editor sở hữu bên dưới; có từ thời OB55, mang sang OB56 — không mang ý nghĩa OB56, cấm đặt tên/ghi provenance OB56) và `MaxStableID` (2^53−1,
  trần an toàn JS) chỉ khai trong dialect; archguard cấm khai lại ở package khác.
- **No dual-path/shim**: thay package thì xóa đường cũ trong cùng increment; không "tạm thời" không hạn.
- **Matrix trước, code sau**: tính năng mới xuất hiện (kể cả từ project thật) → thêm row FEATURE-MATRIX
  kèm nguồn + fixture dự kiến trước, mới đụng code. Row chỉ `ported` khi fixture tồn tại và xanh (archguard ép).
  `Source` của row chỉ giữ anchor + phạm vi land/hoãn ngắn; lý do dài nằm ở engram/commit message —
  cấm nhân bản văn xuôi của engram vào matrix (nguồn của drift, audit SoT 2026-12-29).
- **OB56/GRAMMAR-first**: đọc GRAMMAR/authority trước khi code rule; stock/oracle dùng để pin/confirm.
- **Commit chỉ mang author là người dùng**: cấm trailer `Co-authored-by` của AI (Claude/Copilot/…)
  trong message; hook `scripts/hooks/commit-msg` (cài bằng `git config core.hooksPath scripts/hooks`)
  strip các trailer này — không bypass bằng `--no-verify` cho message.

## Luật test / evidence

- Mọi xác nhận phải có **lệnh chạy thật + output**; không báo "xanh" bằng đọc code.
- Mỗi increment: fixture đỏ ở boundary mới → implement → xóa cũ → chạy `go test ./compiler/... -count=1`,
  `go vet ./compiler/...`, parity liên quan, grep dấu hiệu nợ (dual-path, stringly keys, đọc đĩa trong core,
  hardcode project-specific, literal ID-space trùng). Regression benchmark >5% phải có lý do bằng văn bản.
- Parity là định nghĩa của "xong" cho hạng mục ngữ nghĩa: field-diff canonical với stock/V1 corpus,
  không đếm diagnostic.
- Comment: WHY/HOW + nguồn ngay tại package doc, exported API và từng rule row. Cấm comment khảo cổ
  ("bản cũ V3 từng…") — lịch sử nằm trong matrix và git history.
- Tự do thiết kế nội bộ (table-driven, helper theo domain) được khuyến khích; giữ `gofmt` + `vet` +
  cổng local một lệnh, vì đó là hạ tầng chống drift rẻ nhất.

## Memory mỗi session

- **Engram** lưu "tại sao": quyết định + lý do + gotcha, `topic_key` gắn row/package
  (vd `refactor-v1/sema-cast`). Mở đầu session: search topic hôm nay; kết thúc: `mem_save`/`mem_update`.
  Kiểm tra sức khỏe bằng `mem_current_project`/`mem_doctor` trước khi dựa vào (đã từng degraded).
- **Codegraph** (khi đã index) cho câu hỏi cấu trúc/quote-hệ trong code *đóng băng* (snapshot `archived/*` ở tag `v1.0.0`) —
  nơi index không stale. **Zvec-grep** cho câu hỏi ngữ nghĩa cắt ngang workspace đang sống;
  exact lookup dùng grep/rg. Cả hai là chỉ mục dẫn đường, không thay code/fixture làm bằng chứng.
- Thứ tự thắng khi mâu thuẫn: code + fixture > FEATURE-MATRIX > engram/index.

## Handoff sang session mới

Session mới không cần lịch sử chat cũ. Chỉ cần gửi prompt mẫu (điền mục tiêu hôm nay):

```text
Đang ở branch refactor/v1 (craftland-toolchain). Đọc AGENTS.md, docs/ROADMAP.md,
các row FEATURE-MATRIX liên quan và engram topic refactor-v1/<package>, rồi làm
Phase <N> increment <tên package>: audit nguồn (GRAMMAR/V1 ở tag v1.0.0/stock) ->
fixture đỏ -> implement -> xóa đường cũ -> chạy cổng go test + vet + parity liên quan ->
cập nhật row matrix cùng commit -> lưu quyết định vào engram.
Chỉ code trong compiler/. Báo cáo bằng số liệu lệnh thật, không báo xanh bằng đọc code.
```

Agent mở đầu phải tự làm trước khi code: kiểm tra `git branch`/`git status`, chạy
`crafttool doctor` (lưu ý `CRAFTLAND_PROJECTS_ROOT` chưa đặt thì các ref project skip),
đọc row của hôm nay, nêu rõ cổng nghiệm thu của increment. Kết thúc session: commit nhỏ,
trạng thái row trong matrix cập nhật cùng commit, `mem_save` quyết định mới theo topic
package, session summary ở mốc phase. Nếu context bị compact: AGENTS.md + ROADMAP +
FEATURE-MATRIX + engram topic là đủ dựng lại trạng thái — chat cũ không phải nguồn sự thật.

## Lệnh chuẩn

```bash
go test ./compiler/... -count=1
go vet ./compiler/...
go run ./tools/cmd/crafttool doctor
GOWORK=off go build ./...   # trong snapshot tag v1.0.0 (archived/compiler-v1|v2.5|v3) khi cần build bản đóng băng
```

## Kỷ luật thực thi

- Increment = thay một package/họ hành vi, nhỏ và revert được. Lệch roadmap thì sửa `docs/ROADMAP.md`
  (kèm lý do) **trước** khi code lệch.
- Không tạo git branch mới khi chưa có lệnh tường minh.
- Trước khi báo xong: chạy cổng ở mục Test, `go vet`, grep nợ, và cập nhật trạng thái row matrix trong cùng commit.
