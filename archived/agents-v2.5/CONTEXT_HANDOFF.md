# CONTEXT HANDOFF — đọc đầu tiên khi session mới / sau compact / context reset

File này là điểm vào duy nhất. Nó tóm tắt trạng thái, cách chạy, cách test,
và kỷ luật làm việc. Chi tiết thiết kế/audit nằm ở các file được trỏ tới —
đọc theo thứ tự ở mục 2, không đọc lan man.

## 0. Nếu vừa bị compact context

1. Nếu hệ thống báo compaction / "FIRST ACTION REQUIRED": **gọi
   `mem_session_summary` trước tiên** với nội dung tóm tắt đã có, rồi mới
   làm tiếp. Không tự gọi `mem_context` trừ khi được yêu cầu rõ.
2. Sau đó đọc mục 1–3 của file này và kiểm tra working tree thật
   (`git status`, `git log --oneline -5`) — đừng tin trí nhớ của session cũ.
3. **Không dùng subagent** trừ khi người dùng yêu cầu tường minh
   (yêu cầu đứng này áp dụng cho tới khi người dùng gỡ bỏ).

## 1. Người dùng và cách làm việc

- Trả lời bằng **tiếng Việt**. Nói thẳng, có bằng chứng (`file:line`, lệnh
  đã chạy), không nịnh, không khẳng định khi chưa kiểm tra.
- **Tuyệt đối không vá theo census/output diff.** Việc đến từ inventory
  đóng băng; census chỉ nghiệm thu. Bucket mới xuất hiện → thêm hàng vào
  `INVENTORY-V1-V25.md` kèm nguồn V1 trước, mới đụng code.
- Hướng đi đã chốt: **big-bang rewrite `compiler-v3/`**, V1 làm gốc ngữ
  nghĩa, V2 làm gốc tổ chức (descriptor + parity). `compiler-v2.5/` đóng
  băng làm fallback từ checkpoint `9bcdaf0`.
- Mọi thay đổi hành vi: test đỏ trước, trong cùng increment xoá đường cũ,
  chạy suite liên quan + `go vet`. Không báo "xanh" bằng đọc code.
- Sửa file bằng công cụ `read`/`edit`/`write`. **Không** dùng PowerShell
  `Get-Content | Set-Content` trên file UTF-8 (làm hỏng tiếng Việt) và
  tránh glob `*.go` trong shell Windows (dễ lỗi cú pháp) — dùng đường dẫn
  thư mục + `-g '*.go'` với `rg`, hoặc công cụ grep/glob chuyên dụng.

## 2. Thứ tự đọc tài liệu (mỗi session mới)

1. `.agents/v2.5/CONTEXT_HANDOFF.md` — file này.
2. `.agents/v2.5/DESIGN-BIGBANG.md` — quyết định + kiến trúc đích + §13 học từ V2.
3. `.agents/v2.5/INVENTORY-V1-V25.md` — audit gộp V1/v2.5, mục 7 (SSoT),
   mục 8 (bloat), mục 9 (bản đồ V2).
4. `.agents/v2.5/P7-FACTS.md` — hợp đồng facts (nguồn gốc của Ref union).
5. `.agents/v2.5/P7-AUDIT.md` — shape từng category kèm `file:line` của V1.
6. `.agents/v2.5/P7-BASELINE.md` — số census gốc để đối chiếu.
7. `AGENTS.md` ở gốc repo + `docs/REFERENCE-INDEX.json` — luật và reference.
8. GRAMMAR authority: `<projects-root>/PlantsVsZombiesFCC/tools/fc-format/docs/GRAMMAR.md`
   (§5 graph body, §6 signatures, §7 statements, §8 expressions, §9 types).

## 3. Môi trường (máy Windows hiện tại)

- Repo: `C:\Users\hoangtuan.ngo_ctv\Documents\Git\craftland-toolchain`, nhánh `v2.5`.
- Reference chuẩn hoá bằng token (không hardcode username):
  `${LOCALAPPDATA}` = `os.UserCacheDir()`, `${USERPROFILE}` = `os.UserHomeDir()`,
  `${PROJECTS_ROOT}` = env `CRAFTLAND_PROJECTS_ROOT` (máy này: `D:\Craftland Projects`).
- Stock oracle 1.14.1: `%LOCALAPPDATA%\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release\fccompile.exe`
  (sha256 `DAC143C3…0261E`). Pin 1.14.0 ở thư mục extension VSCode 1.12.0.
- Kiểm tra môi trường: `go run ./tools/cmd/crafttool doctor` (kỳ vọng `doctor: OK`).

## 4. Sáu project test

| Project (thư mục dưới PROJECTS_ROOT) | `.fcg` | Thời gian census gần nhất* |
|---|---:|---|
| `LethalRun` | 115 | ~20s — gauge nhanh, dùng khi test lặp |
| `plantsvspet` | 117 | ~55–90s |
| `DigAPet` | 256 | ~36s |
| `StealAPet-2611041441-build` | 295 | ~28–40s |
| `PlantsVsZombiesFCC` | 320 | ~40–50s |
| `fish-it` | 502 | ~47s+ |

\* Thời gian gồm cả stock compile; thay đổi theo máy. Mỗi project có
`Assets/` + `Temp/UGCLanguage/editorGen`.

Lưu ý riêng fish-it: **stock tự exit 1** vì lỗi có sẵn trong project
(`Error_PropInitNotMatch`/`Error_PropInitNotConst` — `ROLL_POP_SCALE Vector2`).
Đó không phải lỗi của compiler ta; khi so parity phải tính điểm này.

## 5. Cách chạy test / census / benchmark

```powershell
# Unit + vet — chạy mỗi increment, bắt buộc trước khi báo cáo
go test ./compiler-v2.5/... -count=1
go vet ./compiler-v2.5/...

# Census một project (oracle: stock trước, v2.5 sau; in diag theo phase/rule/msg + span đầu)
$env:FC_RELEASE_ROOT="$env:LOCALAPPDATA\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release"
$env:FC_PROJECT_ROOT='D:\Craftland Projects\LethalRun\Assets'
$env:FC_EDITOR_ROOT='D:\Craftland Projects\LethalRun\Temp\UGCLanguage\editorGen'
go test ./compiler-v2.5/internal/oracle -run TestStockVsV25Smoke -v -count=1 -timeout 600s

# Doctor (reference drift)
$env:CRAFTLAND_PROJECTS_ROOT='D:\Craftland Projects'
go run ./tools/cmd/crafttool doctor
```

Chính sách (đã chốt ở DESIGN §8):

- **Không** chạy đủ 6 project mỗi increment. Increment: unit fixtures +
  LethalRun. Đủ 6 chỉ ở cổng phase (sema xong / emit xong / bundle xong)
  và trước khi claim parity.
- "0 diag" ≠ parity. Chỉ field-diff canonical mới được gọi là parity.
  Chưa có harness đó ở v2.5 — đó là increment 1 của v3.
- Benchmark hiệu năng (`go test -bench`) chỉ khi chạm hot path. Census có
  ngân sách thời gian ngầm: DigAPet từng lên 528s vì hồi quy bậc hai
  (`Symbols()` sort lại mỗi lần gọi, đã cache). Nếu một project vượt ~2×
  thời gian bảng trên, dừng lại tìm hồi quy trước khi nghi ngờ stock.

## 6. Trạng thái code tại thời điểm handoff

- Commit cuối: xem `git log --oneline -5`. Chuỗi mốc chính:
  `1a82fae` checkpoint trước đóng băng → TP-A `0f04501` → TP-B `9a791c1` →
  TP-C `d7ffcdc` → TP-D `ee326e4` → TP-E checkpoint `9bcdaf0` → docs
  `96ad55b` → SSoT scan `745eddb` → bloat audit `6ce3da9`.
- Census lần gần nhất trước checkpoint: LethalRun 0, plantsvspet 0,
  DigAPet 0 diag; StealAPet 74 và PVZFCC ~460 là số **trước** các fix
  VarDef-forward-ref / tuple-write / fact-property-write / graphNamed
  cùng ngày — chưa chạy lại. Nếu ai quay lại v2.5, việc đầu tiên là chạy
  lại hai census này, không suy đoán.
- Chưa làm ở v2.5: assembly `.fccb` thật, manifest bundle, field-diff
  parity. Đây là lý do big-bang thay vì vá tiếp.

## 7. Việc tiếp theo (theo DESIGN §9)

- ✅ Increment 1 xong: module `compiler-v3/` + port `contract`/`source`/`wire`
  + package `parity` (canonical comparator, cổng phân biệt đúng/sai đạt).
- ✅ Increment 2 xong: frontend (`ast`/`lexer`/`parser` + toàn bộ test) chép
  nguyên trạng sang v3 — test xanh không sửa; corpus differential
  1644/1644 clean trên cả 6 project (10,5s).
- ✅ Increment 3 xong: port `toolchain`/`dialect`/`alloc`; descriptor nạp
  thật qua `dialect.OB56Descriptor()` + `toolchain.ValidatePins` fail-closed
  (nil descriptor bị từ chối); **wire là chủ duy nhất của schema layout**
  (bảng schema trùng trong descriptor đã xoá); archguard AST (DAG + parity
  test-only + field ratchet) xanh; fuzz wire decode/round-trip đã bắt và
  sửa lỗi mất byte do sai wire-type (field sai loại được giữ verbatim ở
  `Msg.U`); parity có thêm structured `DiffPath`. Nợ ghi nhận: constructor
  `Generation` còn nhận `desc=nil` cho test hermetic (session ở increment 7
  phải bắt buộc descriptor hợp lệ); việc phân bổ ID theo Index nằm ở
  increment 4 phía sema (`alloc` ở v3 không import sema).
- ✅ Increment 4 xong: sema port + Ref union (mọi Ident/Member/Call/EntityRef
  đã check đều có Ref; độ phủ 6 project: 0 missing, ~452k refs) + chốt
  D-1..D-5, D-7..D-10, D-12, D-13 bằng fixture (`drift_test.go`), cổng
  corpus sema 6 project đều 0 diag. Ngoại lệ ghi nhận: D-6 (ambiguity vẫn
  chọn ứng viên đầu xác định), D-11 (editor enum nhận nil), `!` giữ chặt
  bool/int chờ stock probe. Phân bổ ID theo Index (adapter alloc) vẫn
  thuộc increment 4 phía sema khi lower/emit cần — hiện sema chưa dùng alloc.
- ✅ Audit cleanup (4 commit sau 7ed7092): xóa MemberFact/CallFact
  (Ref là kênh duy nhất); contract.SortedKeys một chỗ; floor/2^53-1
  một nguồn trong dialect; wire consts khóa bằng test đối chiếu
  Schemas; vector axis typed từ bảng dialect (V1 VectorExpressions,
  Quaternion không axis) + tag Builtin tại constructor, xóa fallback
  spelling (ngoại lệ ghi nhận: `rootEntityComponentName` — mirror
  component Entity ID 10); ratchet phủ Ref/Symbol/Index/checker/
  TypeInfo/EditorSnapshot; Snapshot/Symbols trả copy sâu.
- ✅ Increment 5 xong: package `ir` + `dialect.CarrierSpec()` +
  `lower.LowerProject` (chép Ref/ExprTypes, cấp slot, alias chép nguyên,
  SymbolID duy nhất ở sema). Cổng: archguard cấm Resolve* trong lower;
  corpus lower 6 project đều 0 diag. Plan: `.opencode/plan/increment-5-ir-lower.md`.
- ✅ Increment 6 xong: package `emit` (tách file theo trách nhiệm,
  descriptor Lookup + CarrierSpec + bảng operator/ABI trong dialect,
  `sema.Allocate` adapter). Cổng: **LethalRun parity 115/115 graph**
  canonical-equal với stock (`TestEmitParityStock`, env FC_STOCK_PARITY=1);
  emit corpus 6 project 0 unsupported. Loader enum-items đã fail-loud
  + có test khoá. Plan: `.opencode/plan/increment-6-emit.md`; quy tắc
  parity đầy đủ trong engram topic `architecture/compiler-v3-parity-rules`.
- ✅ Audit cleanup inc1–6 (2 commit): inventory bằng số đo trong engram
  `architecture/compiler-v3-audit-cleanup`; đợt 1 dedupe (testkit chung,
  một DomainType renderer, một enum-decode ở emit, IsString về ir) + tách
  file theo trách nhiệm (check_member/lower expr+header/emit
  member+assign+storage); đợt 2 stage hoá precedence của checkMember và
  storageTypeIDOK với fixture khoá từng stage. Cổng sau cả hai đợt:
  vet sạch, full test xanh, corpus LethalRun+fish-it xanh, parity
  LethalRun vẫn 115/115. Tách Ref/HeaderDecl payload hoãn có chủ đích
  (ratchet khoá, churn > lợi ích ở thời điểm này).
- ✅ Audit cleanup đợt 3 (Phase 0–5, commit `d476a33`..`7b8d4f8` + docs):
  drift (CondSpan giữ span `(`, List range key = int, enum storage fallback
  cho enum JSON-only) → SSoT (`dialect.CallerName`, owner consts
  `Entity`/`Global`, `BoxedInt64Value`, `testkit.MirrorPin`) → kiến trúc
  (slot invariant `declareChecked` + lower cấp `$modify` slot theo V1;
  allocation theo identity `TypeIDFor`/`PropIDFor`/`EventIDFor` — header
  event cấp trước, listener-only dùng chung một ID theo tên; emit không
  còn fallback tra tên; index event/prop dựng một lần) → tách
  `check_call.go` thành `check_binary.go`/`member_types.go`/`check_lit.go`.
  Cổng cuối đã chạy: `go vet` + full test xanh; emit corpus 6/6 project
  0 diag (LethalRun 115, plantsvspet 117, DigAPet 256, StealAPet 295,
  PVZFCC 321, fish-it 502); parity **115/115 LethalRun + 117/117
  plantsvspet** canonical-equal với stock.
- ✅ Bổ sung sau audit đợt 3: `EditorFingerprintParts` parse typed struct
  (hash byte-identical với bản stringly trên fixture + file thật PVZFCC,
  khoá bằng `TestEditorFingerprintGoldenFixture`); bỏ spelling fallback
  trong `SameType` — gốc là vector-literal head ở `check_expr.go` dựng
  TypeInfo mất Symbol, nay đi qua `classify` (hermetic không mirror vẫn
  giữ đường dựng theo dialect). Cổng: sema corpus 6/6 project 0 diag,
  parity LethalRun 115/115 + plantsvspet 117/117. **Cố tình để tới Inc 7 /
  stock probe**: siết `desc=nil` ở `toolchain.NewGeneration`, P5.0.6
  (generic postfix chưa resolve nuốt im lặng), `!` chặt hơn V1 (D-3
  remainder), D-6 (ứng viên đầu thay vì ambiguous), stage 12 unknown
  trong `checkMember`.
- Tiếp theo: increment 7 (assembly/manifest/validate/session bundle;
  vật hoá bộ file như stock: tên blob, ScriptManifest, validate).
- Không sửa v2.5 nữa trừ khi người dùng đổi hướng tường minh.

## 8. Bẫy đã gặp (đừng lặp lại)

- Census-driven patching: thêm nhánh theo bucket gần nhất → emit.go x5.
  Thuốc giải: việc đến từ inventory đóng băng (mục 1).
- Resolve lặp ba nơi (sema/lower/emit theo tên chuỗi): thuốc giải là Ref
  union duy nhất ở sema, emit exhaustive.
- Silent default nuốt vocabulary mới (carrier lạ → int): ở v3, lạ là
  diagnostic, không phải nhánh mặc định.
- Descriptor không được nạp dữ liệu: hạ tầng đẹp mà không ai dùng vẫn
  chết. Ở v3 phải có `ValidatePins` + session bắt buộc truyền descriptor.
- Đường dẫn tuyệt đối theo máy trong docs/code: dùng token + env từ mục 3.
- PowerShell phá encoding UTF-8: xem mục 1.
