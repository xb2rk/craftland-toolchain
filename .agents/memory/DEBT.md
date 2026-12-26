# Debt register — nợ được phép hoãn

Mọi nợ ở đây là **quyết định có kiểm soát**, không phải TODO rải rác. Một entry hợp lệ bắt buộc có:
`hiện tại` · `lý do hoãn` · `policy tập trung trong code` · `test khóa hành vi` · `trigger mở lại` · `phase dự kiến đóng`.
Cấm hardcode ID/project/graph name để "cho qua parity".

---

### DEBT-001 — Derived ID từ declaration-site / fixed ID thay vì semantic BindingKey

- **Hiện tại:** V1 và thiết kế `compiler-v2` ban đầu cấp ID cho symbol/chưa-khai-báo từ khóa nguồn tất định (scope, site, canonical encoding, domain-separated), không tái hiện counter/order-state toàn cục của stock.
- **Lý do hoãn:** chưa có evidence stock đầy đủ cho thứ tự cấp ID của lớp chưa khai báo (R-01/R-02 trong plan cũ); V1 vẫn đúng trên corpus 28, PVZ 325/325, fish-it 524/526 với mô hình này; chủ repo muốn dev nhanh từ V1, defer REA/Oracle.
- **Policy tập trung:** một `IDPolicy` duy nhất trong `compiler-v2/alloc`, mọi derived key đi qua canonical binary encoding có domain separation; `Generation` mang `DebtFlags` khai báo rõ tập luật đang hoãn. Không `fmt.Sprintf` làm hash key, không const ID rải rác.
- **Test khóa:** `TestDerivedIDPolicyStableOnCorpus` (khoá output hiện tại để mọi thay đổi sau này lộ rõ) + determinism 1/2/4/8 workers.
- **Trigger mở lại:** xuất hiện fixture/project có diff ID so stock không giải thích được bằng policy, hoặc bump generation/ABI.
- **Đóng dự kiến:** Phase 4/7 (sau khi thu thập evidence; bắt buộc REA/Ghidra 60 phút nếu probe bế tắc).

### DEBT-002 — Pin oracle OB56 1.14.0 vs bản cài 1.14.1

- **Hiện tại:** `profiles.json`, golden, `testenv` pin `fccompile.exe` 1.14.0 `3349E38D…108c` (nay chỉ còn tại `compiler.release.1140`); Studio release có 1.14.1 `DAC143C3…0261E`. Chạy pinned bench/parity với 1.14.1 bị `unreviewed_toolchain` fail-closed; `testenv.StockCompiler` tìm `fccompile_external_OB56.exe` nên parity test tự skip nếu không set `FC_TEST_COMPILER`.
- **Lý do hoãn:** cần đối chứng 1.14.0 vs 1.14.1 trên corpus + PVZ trước khi re-pin để phân biệt "đổi luật stock" với "lỗi emitter".
- **Policy tập trung:** `docs/REFERENCE-INDEX.json` + `testenv.StockCompiler` fail-closed có hash pin (`FC_REQUIRE_STOCK_PARITY=1`).
- **Test khóa:** `TestParityMiniWithStock` 6/6, `TestParityProjectWithStock` PVZ 325/325 trên 1.14.0 (E-052).
- **Trigger mở lại:** Phase 0 đối chứng; tự động mở nếu Studio update compiler.
- **Đóng dự kiến:** Phase 0.

### DEBT-003 — [CLOSED E-053] Cache phình tới 1.8 GB, không quota/auto-prune

- **Hiện tại:** `cache.root` 1.8 GB / 23.774 file (E-052); L3 có `Prune()` nhưng 0 call site tự động; L1/L2 không eviction; logs append-only; `Chtimes` trên mỗi hit; fsync trên rebuildable; ~448 MB rác layout cũ `bundles/`+`l1/`.
- **Lý do hoãn:** phát hiện trong đợt audit sau khi thiết kế V2; cần xử lý cầm máu trước khi xây `compiler-v2`.
- **Policy tập trung:** `CachePolicy` + `Maintainer` gộp mọi lớp (`compiler/cache` cho V1, `blobstore`/`cache` cho `compiler-v2`); archguard cấm `O_APPEND` không rotate và `fsync` rebuildable.
- **Test khóa:** `TestCacheBoundedAfterNIdentityChanges`, `TestAllLayersPrunedIncludingLogs`, `TestLogRotation`.
- **Trigger mở lại:** tự động đóng bởi Phase 0.5; mở lại nếu quota bị vượt trong thực tế.
- **Đóng dự kiến:** Phase 0.5 (V1) + Phase 6 (v2 thiết kế sẵn).

### DEBT-004 — `TestParityCorpusWithStock` lỗi path trên `main`

- **Hiện tại:** `compiler/backend/parity_test.go:219` mở `../../testdata/corpus` → `repo/testdata/corpus` (không tồn tại); 33 fixture thật nằm ở `compiler/testdata/corpus`. A0 đã ghi 3 test parity lỗi tương tự.
- **Lý do hoãn:** lỗi test-infra có sẵn trên V1 đã đóng băng; không sửa representation V1 ngoài cache containment.
- **Policy tập trung:** `testenv.CorpusRoot` (đường dẫn tuyệt đối từ repo root) trong `compiler-v2/testenv`.
- **Test khóa:** `TestParityCorpusWithStock` chạy thật với 33 fixture (`FC_REQUIRE_STOCK_PARITY=1`).
- **Trigger mở lại:** Phase 0/Phase 4 khi cần corpus parity gate.
- **Đóng dự kiến:** Phase 4 (v2) hoặc sửa 1 dòng trên V1 nếu chặn Phase 0.

### DEBT-005 — Scope fallback & type compatibility chưa có stock probe

- **Hiện tại:** project-wide ambient scope, mirror entity args, EditorGen ambient scope, `binaryResultType` promotion và type compatibility sâu (assign/return/arg/cast/out) chưa được khoá bằng đối chứng stock đầy đủ.
- **Lý do hoãn:** đúng chiến lược "V1 chạy tốt thì giữ + defer conference/oracle"; không đoán wire/semantic.
- **Policy tập trung:** `DebtFlags` trên `Generation`; luật chưa có evidence phát `Diagnostic` có `DiagCode` thay vì đoán (fail-closed), fixture chặn hồi quy.
- **Test khóa:** matrix accept/reject + mutation/reject parity với stock.
- **Trigger mở lại:** bất kỳ diff accept/reject nào so stock, hoặc fixture/project mới.
- **Đóng dự kiến:** Phase 4 (từng luật một, có evidence + test).

### DEBT-006 — Push archived branch & dọn remote branch name

- **Hiện tại:** local `archived/compiler2-2026-12` đã tồn tại; remote `origin/feat/compiler-v2` vẫn trỏ `e677ea5` do `fatal: could not read Username for 'https://github.com'`.
- **Lý do hoãn:** thiếu GitHub credentials trong phiên bootstrap.
- **Policy tập trung:** tên branch `feat/compiler-v2` đã được dùng cho clean-room; archived branch giữ toàn bộ lịch sử.
- **Test khóa:** `git branch -a` sau khi push; `origin/feat/compiler-v2` phải trỏ HEAD của nhánh mới.
- **Trigger mở lại:** có auth GitHub.
- **Đóng dự kiến:** ngay khi có credentials.

---

### DEBT-007 — Frontend grammar coverage chưa đầy đủ (thay bằng quy trình spec-first)

- **Hiện tại:** `compiler-v2/{lexer,parser}` commit `b5d36ca` chỉ phủ tập luật tự đoán; WIP thử nghiệm với 48 `.fcc`/PVZ bị dừng và lưu tại `Temp/opencode/phase3-wip-2026-12-26`. Không dùng WIP này làm nền tảng.
- **Lý do:** plan `PHASE-3-FRONTEND.md` under-specified (không trích `GRAMMAR.md` 1066 dòng, `*.g4`, §11 ambiguity, expected matrix) → rơi vào vòng test→vá; đã archive, thay bằng `PHASE-3.0/3.1/3.2`.
- **Policy tập trung:** mọi rule chưa cài phát `DiagUnsupportedFeature` kèm **số rule/§ của GRAMMAR.md**, không đoán AST; quyết định nằm trong `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md` (`G-xxx`).
- **Test khóa:** `matrix.json` (301 corpus + 48 `.fcc` + 315 PVZ + core/edge tự viết).
- **Trigger mở lại:** Phase 3.0 + 3.1 xong; mọi rule OB56 delta so OB55 phải có evidence.
- **Đóng dự kiến:** Phase 3.2 slices 3.2.1–3.2.5.

### DEBT-008 — [CLOSED E-057] Hardening Phase 1–2 P0/P1 (audit E-056)

- **Hiện tại:** `Config.Validate` đụng `os.Stat` và mutate; `CachePolicy` chưa có trong `config`; `dialect` lookup O(n) + `WireSchemas[0]` placeholder + thiếu kiểm `ImplicitEnumsSha`; `source.byPath` trùng tên Assets/EditorGen âm thầm + không size cap; `contract` thiếu domain tag/canonical proof/duplicate field reject; `resolve` chưa bắt import cycle + interner chết.
- **Lý do:** chủ repo yêu cầu "chưa đụng Fix", chỉ dọn WIP + viết plan/context trước.
- **Policy tập trung:** `.agents/plan/PHASE-1.2-HARDENING.md` (tasks 1.2.1–1.2.5), mỗi task test đỏ → coverage ≥95% → ADR nếu đổi hợp đồng/pin.
- **Test khóa:** `go test -cover -race ./compiler-v2/...` ≥95% mọi package.
- **Trigger:** bắt đầu Phase 1.2 ngay sau khi duyệt plan; **chặn Phase 3.2 và Phase 4** tới khi xong 1.2.4.

### DEBT-009 — [CLOSED E-057] Semantic EditorGen digest bị hồi quy sang raw fingerprint

- **Hiện tại:** `toolchain/load.go:computeSemanticDigest` hash `Sources.Fingerprint()` (raw mọi file) → no-op Studio regen với ID volatile sẽ đổi `Generation.SemanticDigest`, gây miss giả (V1 đã sửa bằng `EditorGenSemanticDigest` trong `91e0522`, `docs/cache-handoff-2026-12-23.md`).
- **Policy tập trung:** tách raw vs semantic trong Phase 1.2 task 1.2.4; xem `docs/ARCHITECTURE.md` §4.
- **Test khóa:** fixture EditorGen no-op regen → digest không đổi; đổi semantic field → digest đổi.
- **Đóng dự kiến:** Phase 1.2.4.

### DEBT-010 — [CLOSED D-061] Libraries pin đổi encoding chưa có ADR

- **Hiện tại:** `compiler-v2/dialect/data/profiles.json` pin `a9cb8c43…` (canonical path+digest+size) thay V1 `d2074b18…` (JSON-map); đã ghi E-055 nhưng chưa có entry `DECISIONS.md`.
- **Policy tập trung:** ADR mới trong Phase 1.2.2 nêu rõ lý do + hệ quả (không so sánh trực tiếp `Generation.LibrariesHash` với golden V1).
- **Đóng dự kiến:** Phase 1.2.2.

### DEBT-011 — [CLOSED D-062] Coverage Phase 1–2 dưới ngưỡng 95%

- **Đo E-056:** `config` 84.6%, `contract` 78.3%, `diag` 68.0%, `dialect` 85.7%, `source` 79.0%, `toolchain` 81.6%; không có gate `-cover` ở từng phase.
- **Policy tập trung:** thêm `go test -cover` ≥95% vào gate mọi phase trong `AGENTS.md` + `PHASE-1.2-HARDENING.md`.
- **Đóng dự kiến:** Phase 1.2.
