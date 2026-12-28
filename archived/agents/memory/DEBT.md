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

### DEBT-007 — [CLOSED E-063] Frontend grammar coverage chưa đầy đủ (thay bằng quy trình spec-first)

- **Hiện tại:** đã đóng E-063 — hand lexer/parser Hướng 2 phủ **124/124 rule**, **382/382 accept / 0 mismatch**, differential V1 506 file/probes, không còn allowlist `[G-084]`. Rule chưa cài vẫn fail-closed `DiagUnsupportedFeature(G-xxx)` cho mọi mở rộng sau này.
- **Lịch sử:** `compiler-v2/{lexer,parser}` commit `b5d36ca` chỉ phủ tập luật tự đoán; WIP thử nghiệm với 48 `.fcc`/PVZ bị dừng và lưu tại `Temp/opencode/phase3-wip-2026-12-26`. Không dùng WIP này làm nền tảng.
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

### DEBT-012 — [CLOSED E-062] Nợ mở sau deep audit E-061 (plan contradictions + 3 rule chưa có fixture)

- **Hiện tại:** (1) `F-GATE-002` ghi 4 mâu thuẫn tài liệu: E-058 chọn Option A vs D-063 Hướng 2; `G-033` vỡ bảng markdown do `|=|`; `G-040` cast precedence cần khóa bằng `expr_cast.fcg`; `G-008` caller-extension vs V1 `looksLikeGraphFile()` lookahead. (2) `ORACLE_FULL_RULES=1` mới phủ 121/124 rule (thiếu fixture cho `anonFuncDecl`, `decoratorBridgingDecl`, `funcPointModify`). (3) `F-M4A-003` prefix `0xBBAD73E05C3D` không phải byte literal trong stock binary (Ghidra `search_bytes` complete, 0 match) → semantics chưa confirmed. (4) `ScriptRefPasses=3` chỉ suy gián tiếp từ 3 class `HandleImportFileToManifest` + live capture.
- **Lý do:** deep audit phải ghi đúng trạng thái đúng/sai/không rõ, không tự vá lặng lẽ.
- **Policy tập trung:** `.agents/memory/FACTS-REBOOT-AUDIT.md` §2–3 + `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md` (`G-xxx` là law); mọi sửa plan ghi rõ lý do trước khi code (core-rewrite-guard #9).
- **Test khóa:** `bash lab/grammar-oracle/run.sh` 379/379 + 3 fixture mới → 382/382; `G-033`/`G-040`/`G-008` khóa bằng fixture tương ứng; `CompareManifest` so display path (không phụ thuộc prefix).
- **Trigger mở lại:** trước slice Hướng 2 đầu tiên (1–4); mục (3)–(4) chỉ mở lại nếu cần byte-identity tên file/manifest.
- **Đóng E-062:** 4 mâu thuẫn đã sửa trong plan + `GRAMMAR.md`; 3 fixture đã thêm → matrix 382/382, rule coverage 124/124; Option A fail-closed `[G-084]` được test khóa đến khi Hướng 2 thay package.

---

### DEBT-013 — [MỞ LẠI DEBT-005] V2 bind/sema/emit/validate chỉ là skeleton (13–31% V1), chưa parity toàn project

- **Ngày:** 2026-12-27 · **Evidence:** `.agents/audit/V1-V2-DEEP-AUDIT-2026-12-27.md`, `E-069`/`E-070` trong `EVIDENCE.md`.
- **Hiện tại (số đo trực tiếp):**
  - V1 `compiler/`: **257 file / 75.175 dòng** (non-test 193 / 64.918). V2 `compiler-v2/`: **89 file / 12.864 dòng** (non-test 65 / 9.826).
  - `bind` **6.333 / 35 file → 853 / 5 file (13,5%)**; `carrier` **651 + `vector_expr.go` 140 → 0**; `loader` **1.647 (`EditorSnapshot`) → 0**; `emit` **2.302 → 589+116 (31%)**; `validate` **898+131 → 140 (13,5%)**; `studiowrap` **1.730 → 210 (12%)**; `alloc` **655 (topo-order) → `policy` 204 (per-file)**.
  - Frontend **đạt** 124/124 rule + 382/382 matrix + differential V1 506 → không có nợ ở parser/grammar tổng thể, **trừ** `parser/hand_stmt.go:243-261` bỏ `forClause.Key` (vi phạm `FCGParser.g4:87`).
  - `mini.stock.{Lib,Main,Uses}.fcg.bin` **3/3 byte-identical** (531/691/281 B), `Session` worker 2/4 cùng bytes; **nhưng** `Session` trên PVZ 329 file phát **19 false positive** (đã giảm từ 69 sau khi thêm `CallableNames`): `unresolved sample`×2, `applied`×1, `PlantDebuffKind`×4, `EResKeyPrefab`×1, `arithmetic … "Vector3" and …`×15. Stock `fccompile.exe 3349e38d…` chấp nhận `Vector3{1,2,3}` + `a + a` + `for i = 0,3,1` (EXIT=0) và `out var applied` → chứng minh 19 diag là lỗi V2, không phải lỗi stock.
- **Lý do hoãn:** KHÔNG còn lý do để hoãn — đây là **lỗi/chỗ thiếu chặn cutover**, không phải nợ có kiểm soát. `DEBT-005` trước đó đã liệt kê đúng các mục này nhưng bị xếp "defer" trong khi `E-067`/`E-068` báo "DONE / tất cả gate xanh"; nay **mở lại để chuyển thành chặn Phase 7**.
- **Policy tập trung:** một `SymbolIndex` 4 tầng bất biến (mirror → EditorGen snapshot → `.fcc` headers → `.fcg` callables), một `CarrierRegistry` + `VectorABIs` data-driven từ `dialect.Carriers` + mirror `Math.fcc`, bind 2-pass **không short-circuit giữa chừng**, spec-first `forClause`/`outVarArgExpr`, full-project parity gate (PVZ + 48 `.fcc`) cho **mọi** phase semantic. Không hardcode tên enum/project/file, không `map[string][]any`, không stock-seq bridge (`F-REA-007`).
- **Test khóa:** `Session` PVZ **0 diagnostic**, `stock.1140` 48/48, mini **3/3 byte-identical**, matrix 382/382 + 124/124, differential 506, `-race`, archguard, bench trước/sau ≤5% regression.
- **Trigger mở lại / chặn:** chặn **7.5 cutover** tới khi đóng; mở lại nếu bất kỳ corpus/stock diff nào không giải thích được bằng fact REA có Evidence ID + sha256 + verdict.
- **Đóng dự kiến:** Phase 7 increments B1–B4 (`.agents/plan/PHASE-7-CUTOVER.md` cập nhật sau audit từng file).
- **Phát hiện bổ sung từ exhaustive 258-file audit** (`.agents/audit/V1-V2-EXHAUSTIVE-FILE-AUDIT.md`):
  - **Sai wire chắc chắn (không chỉ 19 diag PVZ):** bitwise `&|^<<>>` → `OpArithmetic` (`emit/emit.go:430-446`, `OpBitwiseCommon=117` không dùng); range loop → `ProcessCtlForIndex` (`emit.go:255`, `1020` không dùng); property write → `SetSelfGraphProperty` (`emit.go:267`, V1 `SetReplicationData`); `a[i]` → `CallBuiltin "Get"` (`lower/lower.go:482`); default mọi type → `IntValue(0)` (`emit.go:497-507`); `CallModeStmt`/`OutArgExpr`/`TupleExpr` bị drop (`bind/types.go:366-449,:619`); `emit` chỉ lấy `Graphs[0]` (`emit.go:35-45`); slot field/local đụng nhau (`lower.go:106-119,:161-172`, `emit.go:282-285`); hex/bin/oct literal → 0 (`lower.go:357-370`); compound member mất `Op` (`lower.go:229-236`).
  - **Data/P0 khác:** `compiler-v2/dialect/data/implicit_enums.json` `"members": {}` so V1 `compiler/internal/dialect/profiles.json` có **1.325** giá trị; `assembly/assembly.go:84-86` phát `TypeComp.Props` unpacked so V1 `KPacked`; `wire/codec.go:56-65` không check `spec.Kind` cho `IntVal`/`BoolVal`; `policy/id.go:133-140` hash collision trả 0 không `Exceeded`; `blobstore/store.go:69-81` `Get` không verify SHA-256 dù doc cam kết; `validate/validate.go` chỉ 1 tầng; **`backend/` canonical parity layer 1.735 dòng V1 = 0 trong V2**.
  - **Giải mã chênh 55.092 dòng:** **36.373 dòng (66% delta)** là generated ANTLR (V2 cố ý không copy); hand-parser V1 2.649 < V2 3.678; **18.719 dòng còn lại là khoảng cách semantic/infra thật** (bind, carrier, EditorSnapshot, L2 cache, validator, parity, slot runtime).
- **Nguyên nhân audit trước báo OK (để không lặp):** `.agents/audit/PHASE-4-5-DEEP-AUDIT.md:3-6` chỉ tự soi package V2, `§4`/`§5` đã ghi gap nhưng xếp roadmap; `E-068` dùng parser matrix + mini byte parity làm gate, **không chạy `Session` PVZ**; `E-067` ghi false fact "2 quirk string-offset của stock" (thực ra lỗi decoder của mình, đã sửa ở E-069).

---

### DEBT-014 — Severity/phase per-code trong catalog còn provisional (chưa trích `ErrorCodeData` từ binary bằng REA)

- **Ngày:** 2026-12-27 · **Evidence:** `lab/oracle/ida-severity.md` (E-075, retry ở G4.0 vẫn `auto_analysis_ready=false`).
- **Hiện tại:** `lab/oracle/catalog.json` có đủ **94** template `[Error_*]` (đã đối chiếu chéo: bản 1.14.1 cho tập mã + template giống hệt) nhưng `severity` mặc định `Error` cho mọi mã và `phase` là heuristic theo họ mã. Chưa loại trừ mã nào thực chất là Warning (khi đó candidate chặn compile trong khi stock chỉ cảnh báo).
- **Policy tập trung:** một nguồn duy nhất — bảng `ErrorCodeData` (code → template + severity + phase + priority/lockey) trích từ binary bằng IDA khi worker sẵn sàng; cập nhật qua `extract_catalog.py` → `gen_contract_rules.py` (regen tất định), cấm sửa tay.
- **Test khóa:** 14 mã đã exercised đều live-verify là reject thật qua harness (`-tags parity`); các mã còn lại mang `status: needs-probe` trong catalog.
- **Trigger mở lại:** trước khi G5/G6 phát các mã chưa exercised ở quy mô lớn (đặc biệt mọi mã có thể là Warning), hoặc khi IDA database warm. Spike lại đúng phạm vi hẹp đã ghi trong `ida-severity.md` (enum descriptor `qword_F61590`, điểm render `fccSymbolDiagnostic.Message` @`0x86cc00`, mẫu điểm phát).
- **Đóng dự kiến:** trước G5/G6, hoặc chấp nhận rủi ro có ghi nhận của chủ repo.

---

### DEBT-015 — [MỞ] compiler-v3 parity còn nợ (pragmatic gate, không RE 100% stock)

- **Ngày:** 2026-12-28 · **Scope:** `compiler-v3/` (Inc 7).
- **Đã có (verified):** `go vet ./compiler-v3/...` + `go test ./compiler-v3/... -count=1` PASS. REA `ses_d43e54b29ffeyl3iv6IeEvuglm`/`ses_d43b2f3c0ffe4g1Kpk6fYGSAaf` cho evidence `-k/-m/-g` control-flow + readonly/ElementEnumValueIDs paths. Fixes giữ lại: BitNot opcode 118 (`dialect`+`emit`), ModuleDepend encounter-order/empty `[]`, dep walker floor `<100000` + editor enum ownership, ref-based dep supplement per-file (fix S011a manifest), `-g` mode combos, CLI stock-delegate tạm cho `-k/-m`.
- **Đã revert (sai hướng stock):** nới lỏng sema Property assignable / async-result-accepted (stock thực tế báo `Error_AssignmentTypeNotMatch` / `Error_NoReturnInAsyncFunc` cho S011/S015/S017; stock vẫn best-effort emit file nhưng có diagnostic).
- **Nợ còn lại:**
  1. `-k/-m` native byte-identical chưa chứng minh (CLI đang stock-delegate tạm; giữ đến khi có evidence serializer/format).
  2. `ElementEnumValueIDs` rỗng / `ScriptDepend` over-approx trên LethalRun (stock 100 rows vs v3 106, missing 0 extra 6 diff 100; blobSame 0 blobDiff 116). Cần V1/V2 facts đầy đủ (elements/witness + role semantics) — không RE 100% mù.
  3. S011/S015/S017: stock emits diagnostics nhưng vẫn best-effort emit artifact; v3 hiện reject-only (không emit). Quyết định policy parity (diagnostic-match là hard gate; artifact-best-effort là soft/debt).
  4. Chưa có stock accept/reject validate matrix đầy đủ; CLI inventory matrix mới cover cơ bản.
  5. Blob parity chưa đạt (emit encoding/order). Không chặn bằng RE byte-level 100%; ưu tiên manifest-core + project-real gates.
- **Policy:** stock là oracle/wrapper cho mode khó (`-k/-m`). Gate pragmatic: diagnostic class + names/count + manifest-core fields; ScriptDepend/ElementEnumValueIDs/blob hash là soft diff cho đến khi có evidence/facts đủ.
- **Trigger đóng:** khi có fixture/REA evidence cho từng hạng mục hoặc khi project-real parity đạt mà không cần byte-identical toàn bộ.
