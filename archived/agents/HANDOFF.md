# Handoff — craftland-toolchain (2026-12-26)

- **Repo:** `C:\Users\N0BODY\Documents\Git\craftland-toolchain`
- **Branch đang làm:** `feat/compiler-v2` @ `995436b` — Phase 3.2 xong; deep audit E-061 đã ghi 7 file `.agents/audit/` + `.agents/memory/FACTS-REBOOT-AUDIT.md` (tree có các file bằng chứng mới, chưa commit).
- **Nhánh cũ:** `archived/compiler2-2026-12` @ `e677ea5` (cây `compiler2`, chỉ lưu trữ). Remote chưa đẩy do thiếu GitHub auth (DEBT-006).
- **V1 (`compiler/`):** đóng băng tính năng, chạy song song làm baseline/fallback; Phase 0.5 đã chặn phình cache.

## Cập nhật 2026-12-27 — Phase 8 GRAMMAR-first (thay cho các mục "KHÔNG CHẠY TEST" bên dưới)

- **Dọn plan cũ:** 27 file `PHASE-0..7`/`MASTER-PLAN*` (DONE/superseded) → `.agents/archived/plan/` (+ `INDEX.md` truy vết). Plan sống duy nhất: `.agents/plan/PHASE-8-GRAMMAR-FIRST-ROADMAP.md` (G0–G8). `.agents/plan/` chỉ còn `README.md`, `TEST-PLAN.md`, `PHASE-5-TRACK-B.md` (Track B), `PHASE-8-*.md`.
- **`AGENTS.md`:** gỡ lệnh cấm `go test` tuyệt đối → test unit/package/fixture **bắt buộc**; **vẫn cấm Project Full** tới G8 + phép tường minh. Đảo thứ tự authority thành GRAMMAR-first (`GRAMMAR.md §` trước, stock chỉ pin diag/bytes); cấm vá khóa-tên (giữ cấm witness mọc theo diagnostic).
- **Việc kế tiếp:** G0 catalog 94 mã → G1 harness Layer 0 dựng lại trong Git → G2 diag-from-catalog → G3 `registry`/`CarrierRegistry` → G4 calls/conversion/allocator → G5 `ir` → G6 lower/emit/validate → G7 parity/cache/slot → G8 full (chờ phép).
- Các mục E-06x/E-07x bên dưới là lịch sử tại thời điểm ghi (kể cả đoạn "KHÔNG CHẠY TEST" của E-072) — không áp dụng lại; luật hiện hành là `AGENTS.md` mới + `PHASE-8`.
- **Phase 8 G0+G1 DONE (E-073, 2026-12-27):** `lab/oracle/catalog.json` (94 mã, tất định), `lab/stock-oracle/expected/matrix.jsonl` (80 seed, byte-identical ×2), `compiler-v2/session/corpus_parity_test.go` chạy thật 28 pass / 31 false-reject / 19 false-accept / 2 manifest (`lab/stock-oracle/expected/baseline.md`). Không đổi production. Kế tiếp: **G2** (RuleID từ catalog + alias tag + determinism). Nợ có sẵn: `assembly/assembly_test.go` import `bind` đã xóa; `session/compile_test.go` mini+`FixedTypes` đỏ từ đợt `sema` trước.
- **Phase 8 G2 DONE (E-074, 2026-12-27):** `contract.RuleID` từ catalog nhúng (`diag_rules.go` + `diag_rules_gen.go`/`diag_catalog.json` sinh bởi `lab/oracle/gen_contract_rules.py`, regen tất định + gofmt-clean); `diag.Collector.AddRule` format template + fallback `UnknownCompileFailure`; mọi điểm phát đã chuyển Rule (wire/proof nội bộ ≥1001); alias `AliasOp` AST→parser→`TypeSystem` (union/intersection + cycle-guard, test xanh); determinism test xanh. Harness thêm so mã candidate: baseline **21 pass / 30 false-reject / 19 false-accept / 8 wrong-code / 2 manifest** (wrong-code lộ sai mã thuộc G4 detection). Suite xanh: contract/diag/sema/parser/lexer/resolve. Nợ có sẵn (ngoài G2): `lower/emit/assembly` *_test.go còn import `bind` đã xóa; `session/compile_test.go` mini đỏ từ trước. Kế tiếp: **G3** (`sema/registry.go` + EditorSnapshot + `CarrierRegistry` đầy đủ).
- **Pre-G3 audit DONE (E-075, 2026-12-27):** harness so cả message (baseline 21/29/18/8/2/2, matrix byte-identical ×2 kể cả `messages`); IDA severity spike đạt giới hạn thời gian — chỉ xác nhận được cấu trúc (`GetSeverity` getter @`0x5f2fc0`, enum descriptor `qword_F61590`) rồi worker báo phân tích chưa xong, chi tiết ở `lab/oracle/ida-severity.md`; severity/phase catalog vẫn provisional, **retry spike này trước G4**.
- **Phase 8 G3 DONE (E-076, 2026-12-27):** `sema.Registry` thay `Index` + `BuildRegistry(mirror, implicit, ...)`; `DeclRef` thêm `Site/ReadOnly/Platform`, `Visible/External`; enum typed (`ElementValue`, decode đủ int/âm/string/float/bool/color); EditorGen `.fcc` ghi nhận thật + merge symbol IDs; **1.325 implicit enums** decode ở `dialect` (sha pin mới `db783eb9…`); `PropertyRef`/`ParamRef` typed; parser generic `Args` cấu trúc; `CarrierRegistry` thêm literal parsers + `BigFloatParts` + `OperatorABI`; `resolveAliases` duyệt theo khóa đã sort (hết phụ thuộc map-order). Suite xanh: contract/diag/sema/parser/dialect/lexer/resolve. Baseline harness: **20 pass / 29 false-reject / 21 false-accept / 8 wrong-code / 2 manifest** (detection là G4). Kế tiếp: **G4** (calls/conversion/`SymbolAllocator`) + retry IDA severity trước khi phát mã mới.
- **Phase 8 G4 DONE (E-077, 2026-12-27):** ma trận chuyển đổi theo ngữ cảnh (strict-id-pair theo mirror ID thô, nominal, enum/element-type, nil/[notnull], collection đệ quy, function-type); `CallTable` khớp ứng viên platform→args→out→assignability với đúng mã catalog; async/return/cast/composite/property-readonly/[accept]/event-platform đầy đủ; `SymbolAllocator` dùng chung toàn project (topo + freeze cuối, collision fail-closed `Exceeded`); khai báo trùng bị chặn. IDA severity vẫn không trích được → **DEBT-014**. Baseline harness: **74 pass / 0 false-reject / 2 false-accept / 2 wrong-code / 2 manifest** (`lab/stock-oracle/expected/baseline.md`). Đợt dọn generic kèm theo: bảng selector/scalar gom một chỗ trong `carrier.go`, strict-pair theo mirror ID có hằng đặt tên, `isFailedExpr` có invariant ghi rõ, bỏ đường dẫn tuyệt đối khỏi catalog, xoá scaffolding debug. Kế tiếp: **G5** (`ir` typed); trước G5/G6 retry IDA theo DEBT-014. Tách file cơ học `registry.go`/`bind.go` hoãn tới trước G5 (gate: harness không regress).
- **Phase 8 G6 DONE (E-080, 2026-12-27):** emit tách trách nhiệm + `EmitAll`, opcode/selector từ IR, `CodeBlock` mỗi arm, for-range 1020, LocString `@LOC_STRING_V2`, zero theo carrier, wire packed; assembly enum/alias/tuple/component/event đủ shape + default composite; validate toàn bundle + pins fail-closed; session manifest từ facts với phân loại project/library đúng stock. Spike Ghidra DEBT-014 đã xong: **0/94 severity** (không có registry tập trung; enum map runtime-built) — chi tiết `lab/oracle/ida-severity.md`, nợ giữ nguyên. Baseline: **75 pass / 0 false-reject / 2 false-accept / 2 wrong-code / 1 manifest**. Plan đã tick hết ở `C:\Users\N0BODY\.opencode\plan\phase8-g6-plan.md`. Kế tiếp: **G7** (canonical parity đầy đủ + cache/slot).
- **Baseline G6 đã commit + restructure R1–R4 DONE (E-081, 2026-12-27):** `cd8582b` (baseline G0–G6) → `3f729fe` R1 enum một đường (`sema.EnumCarrierOf`, vector enum giữ giá trị + encode đúng shape VarValue f8/f10/f11, descriptor bổ sung WireFields EnumType/EnumItem + VarValue vector vốn thiếu khiến field=0) → `9d7b803` R2 (`EnumDecl.ElementType` typed, `Param.Default` là `Expr`) → `848691b` R3 (gom hằng vô danh, tách miền `ugcDeclare*`/`asmAttr*`) → `4581e3b` R4 (`isSpaceByte`/`isNewlineByte` dùng chung, khoá CRLF). Mỗi increment: test đỏ trước, full suite xanh, harness giữ **75 pass**. Plan: `C:\Users\N0BODY\.opencode\plan\phase8-restructure-plan.md` (R5 typed carrier constants hoãn theo trigger; phát hiện phụ: descriptor còn thiếu WireFields `CustomEvent`/`CustomAPI` cùng lớp No=0 — xử lý ở G7). Chưa push (DEBT-006). Kế tiếp: **G7**.
- **R5 DONE toàn bộ (E-082, 2026-12-27):** `1504512` codec chặn field 0 + WireFields CustomEvent/CustomAPI/CustomParam (field event trước đây toàn số 0); `4986415` inventory test AST vs descriptor (chứng minh bằng planted-typo) + `binaryWire` fail-closed khi opcode drift + pin thêm Break/Continue; `52d1dc5` `dialect.OpcodeName` typed constants đủ 28 opcode descriptor + khoá set-equality, mọi literal opcode trong emit/sema đã thay bằng hằng (carrier giữ chuỗi vì tập type mở). Mỗi increment giữ **75 pass**. Plan R5 đã tick ở `phase8-restructure-plan.md`. Kế tiếp: **G7** (canonical parity + cache/slot).
- **B2 + G5 DONE (E-079, 2026-12-27):** invariant `TypeInfo.Ref` + xoá nhánh tách chuỗi (test khoá), xoá `Outs`/API chết; IR typed payloads + `methods.go`; lower literal fail-closed + `OperatorABI` + block scope + typed member/index/locstring/funcvalue (emit giữ wire cũ tạm cho payload mới tới G6). Toàn bộ `go test ./compiler-v2/...` xanh, vet toàn cây sạch, harness giữ **74 pass**. Plan chi tiết đã tick hết ở `.agents/plan/PHASE-8-G5-PLAN.md`. Kế tiếp: **G6** (thay emit/assembly/validate theo IR mới); trước G6 retry IDA theo DEBT-014.
- **Phase 8 G4.5 DONE (E-078, 2026-12-27):** xoá package `resolve` chết (0 importer); port test cũ từ `bind` đã xoá sang `sema` ở lower/emit/assembly — **`go vet ./compiler-v2/...` và `go test ./compiler-v2/...` xanh toàn cây lần đầu**; tách file theo trách nhiệm (`sema`: registry/record/lookup/editor/decls/expr/convert; `ast`: lõi/decls/stmt/expr; parser `hand_type.go`); representation một đường (`Result` structured, `Types.Ref` điền lúc build, `Display()` duy nhất, set scalar gom một chỗ, strict-pair theo mirror ID). Harness giữ nguyên **74 pass**. Kế tiếp: **G5**.

## Đã làm hôm nay

1. Bootstrap + branch hygiene + reference registry + baseline (E-052); heredoc của plan/governance xem `docs/README.md`, `AGENTS.md`.
2. Phase 0.5 cache containment (E-053: **1.8 GB → 1.1 GB**, freed 714 MB, bench không regress).
3. Phase 1 typed foundation (E-054) + Phase 2 single-read (E-055: **20.16 ms / 4.19 MB / 1,396 allocs**, −75% time / −93% bytes / −99.7% allocs so V1).
4. **Audit + dọn WIP (E-056, D-059, D-060):** phát hiện vòng test→vá ở Phase 3 do plan under-specified; dọn WIP sang `Temp/opencode/phase3-wip-2026-12-26`; đưa `project.fc-format/docs/GRAMMAR.md` (1066 dòng) vào authority registry; viết lại plan theo luật **spec-first**; **chưa đụng fix P0/P1** theo yêu cầu.

## Điểm authority quan trọng nhất (luôn đọc trước khi code)

- `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\tools\fc-format\docs\GRAMMAR.md` — single source of truth FC grammar (token vocabulary, 124 rule, precedence, §11 ambiguity resolutions).
- `compiler/internal/parser/grammar/{FCGParser.g4,FCGLexer.g4}` — đối chiếu OB56.
- `docs/REFERENCE-INDEX.json` + `.agents/REFERENCES.md` — 7 reference path + hash, `crafttool doctor` kiểm.

## Phase 1.2 DONE (2026-12-26, E-057, D-061, D-062)

Hardening P0/P1 xong: Config thuần + CachePolicy; dialect O(1) Lookup + SchemaSet + fail-closed implicit hash; source namespace/cap/cancel + FC-only filter; **semantic EditorGen digest** (P0, chống cache miss giả); contract domain tag/canonical proof/fail-closed wire; resolve import cycle; archguard AST. Test core+edge+false-positive, `go test -race` xanh. Gate coverage ≥95% đã bỏ theo yêu cầu (D-062).

## Phase 3.0 DONE (2026-12-26, E-058)

Chủ repo duyệt **Option A** (declarative bảng + generic hand engine + typed AST; ANTLR chỉ ở lab). Đã viết design doc `docs/superpowers/specs/2026-12-26-compiler-v2-grammar-engine-design.md`, bảng `G-001..G-085` (`.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md`) và `compiler-v2/grammar/fc.grammar.json` (**124/124 rule khớp `.g4`**). Chưa có code parser production mới.

## Phase 3.1 DONE (2026-12-26, E-059)

Oracle test-only `//go:build oracle` tận dụng ANTLR V1 (`lab/grammar-oracle/run.sh`), `matrix-manifest.json` đóng băng **379/379 accept** (48 `.fcc` + 324 PVZ + 7 fixture §11), sha256 tái lập được; `go list -deps ./compiler-v2/...` sạch ANTLR.

## Phase 3.2 DONE (2026-12-26, E-060)

Engine Option A thay thế hoàn toàn parser cũ: `grammar` (Spec embed 124 rule), `lexer` (MODE1/NLSEMI), `ast` sealed, `parser` (dispatch table + Pratt theo precedence table + typed builders). **379/379 khớp oracle ANTLR, 0 mismatch**; fuzz 30s PASS; `go test -race`, `verify`, `doctor` OK. Bench đầu tiên: 1.83 s / 137 MB / 1,006k allocs (chưa tối ưu).

## Deep audit DONE (2026-12-26, E-061, D-063, DEBT-012)

Đọc trọn V1 (74.928 dòng / 376 file) + reboot `7350ac8` (11.005 dòng / 87 file) + authority, đối chiếu 10 facts bằng **IDA 9.5** (`provider_id="ida"`, `idalib`) + 2 truy vấn Ghidra hẹp. Chốt **Hướng 2** = explicit hand-written rule-per-function kiểu V1, giữ `G-001..G-088` + `fc.grammar.json` 124/124 + `matrix-manifest.json` 379/379 làm gate; không lấy code/hooks/bridge reboot; ưu tiên IDA cho binary. Bằng chứng: `.agents/audit/{V1-PARSER,V1-BIND,V1-EMIT-WIRE,V1-INFRA,REBOOT-V2,IDA-FACT,SPEC-GATES}-EVIDENCE.md` + `.agents/memory/FACTS-REBOOT-AUDIT.md`.

## DEBT-012 CLOSED (2026-12-26, E-062)

4 mâu thuẫn `F-GATE-002` đã sửa trong `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md` (Amendment D-063; G-008 token-prediction; G-033 bảng; G-040 cast precedence), design doc addendum, `MASTER-PLAN-V2.md`, và `project.fc-format/docs/GRAMMAR.md` (§3.1/3.2 + §8.1/8.6). Thêm 3 fixture → **matrix 382/382, rule coverage 124/124**; `ext.ffugclanguage/dist/server_syntax.js` đối chiếu 124/124 rule.

## Phase 3.3 DONE (2026-12-27, E-063, DEBT-007 CLOSED)

Hướng 2 thay hoàn toàn Option A: `lexer/hand.go` + `parser/{hand,hand_decl,hand_stmt,hand_expr}.go`, mở rộng `ast/ast.go`; **xóa** `lexer/engine.go`, `parser/{decl,stmt,expr}.go`, `grammar/spec.go`, bỏ allowlist `[G-084]`. Gate: **382/382 + 124/124 rule**, differential V1 506 file/probes, fuzz 30s, `-race`, verify/doctor xanh. Bench `0.240 s / 74.3 MB / 407.5k allocs` (tốt hơn E-060 cả 3 chỉ số).

## Phase 4 & 5 DONE + Deep Audit (2026-12-27, E-065, E-066)

`ir`, `builtin`, `policy`, `bind`, `lower`, `wire`, `emit`, `validate` + descriptor 27 opcode / 51 WireFields / ABIPins. Deep audit `.agents/audit/PHASE-4-5-DEEP-AUDIT.md`: sửa 5 findings (int literal widening, `x++`, wire field 0, O(1) FieldNo, tách bench setup); bench `ParseRealProject` 0.2235 s / 74.43 MB / 407k allocs, `EmitGraph` 27.7 µs, `ValidateGraph` 10.3 µs; fuzz 4 mục 30s PASS; `go test -race` + `verify`/`doctor` xanh.

## Phase 5.1 & Phase 6 DONE — DỪNG TẠI PLAN PHASE 7 (E-067, E-068)

Phase 5.1: `mini.stock.Lib.fcg.bin` **531/531 byte-identical**, Main/Uses structural parity, `ScriptManifest.json` + `.fccb` assembly khớp contract stock. Phase 6: `blobstore` (quota + rotation tại writer + kernel try-lock), `session` (Parser→Bind→Lower→Emit/Assembly→Validate→Manifest→Proof, worker 2/4 cùng bytes), `cmd/fccompiler-v2` + `studiowrap` (slot argv, typed Route, atomic output swap). Tất cả gate xanh (`go test -race`, `vet`, `verify`, `doctor`, 382/382 + 124/124 + 506 differential).

## Deep audit E-069/E-070 + DEBT-013 MỞ LẠI (2026-12-27)

- **E-069 (sửa E-067):** 2 "quirk serializer" là lỗi decoder của mình → `mini.stock.{Lib,Main,Uses}.fcg.bin` **3/3 byte-identical** (531/691/281 B), cả `emit` lẫn `Session`. PVZ probe 69→19 false positive; Stock `fccompile.exe 3349e38d…` chấp nhận `Vector3` arithmetic + `for i = 0,3,1` + `out var` (EXIT=0).
- **E-070 / DEBT-013:** deep audit toàn codebase (`V1 75.175 dòng / 257 file` vs `V2 12.864 dòng / 89 file`) chứng minh V2 bind 13,5% V1, carrier/vector & EditorSnapshot 0%, validate 13,5%, studiowrap 12%; 19 diag PVZ là lỗi V2 (`forClause.Key`, `OutArgExpr`, short-circuit bind, thiếu EditorGen scope & vector ABI). `DEBT-005` mở lại thành `DEBT-013` **chặn cutover**. Evidence: `.agents/audit/V1-V2-DEEP-AUDIT-2026-12-27.md` + `.agents/audit/V1-V2-EXHAUSTIVE-FILE-AUDIT.md`.
- **Bài học gate:** mọi phase semantic bắt buộc full-project parity gate (PVZ + 48 `.fcc`), không dùng parser matrix + mini byte parity thay thế.

## Bước 0 Phase 7 DONE (E-072) — KHÔNG CHẠY TEST (luật cấm tuyệt đối AGENTS.md)

- `AGENTS.md`: **CẤM VĨNH VIỄN TUYỆT ĐỐI `go test` / mọi lệnh test**, cấm thêm `if/switch` vá theo diagnostic, cấm tạo git branch trái lệnh.
- Dọn sạch vòng vá: xóa `compiler-v2/bind/`, `compiler-v2/editor/`, `compiler-v2/session/corpus_parity_test.go`; big-bang tạo `compiler-v2/sema/` (`Index` 4 tầng, `CarrierRegistry`, `TypeSystem`, `CallTable`) + viết lại `session/compile.go`; `go build ./compiler-v2/...` PASS.
- **Bước 0**: `.agents/plan/PHASE-7-SEMANTIC-SPEC.md` (22 quyết định `S-001..S-022` + kiểm kê đầy đủ V1↔V2 `file:line` 5 nhóm) + `lab/stock-oracle/run.sh` + **18 fixture cô lập** + `expected/expected.jsonl` (14 accept / 4 expected-reject có stderr stock thật).
- **Chưa xong**: rà `sema/` theo bảng S-xxx (2 nhánh `sema/bind.go` graph-field scope & `sema/types.go` nil assignable phải gắn `S-001`/`S-013`), rồi Bước 2 (`lower`/`emit`/`validate` typed) và xác nhận bằng **stock expected matrix** — không chạy test.

## Việc tiếp theo

1. Rà `sema/` + `lower`/`emit`/`validate` theo `S-001..S-022` & expected matrix (không chạy test).
2. `DEBT-006`: chờ GitHub credentials để push archived branch + nhả `origin/feat/compiler-v2`.
3. Giữ flat layout + `cmd/` tới sau cutover (dời `internal/` phá harness differential).

## Lệnh tái lập nhanh

```bash
go run ./tools/cmd/crafttool doctor
go run ./tools/cmd/crafttool verify
go test ./compiler-v2/... -count=1 -cover -race
go test ./compiler/cache -count=1 -race
```
