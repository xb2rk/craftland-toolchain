# Phase R2.5 - Performance hardening + Incremental L2

- **Trạng thái:** Active (P3 code xong `E-013`: mode off/shadow/serve, allowlist/rollback, canonical shadow parity; T3 Studio thủ công còn lại; P4 increment 1 xong `E-014`: mutation/reject parity + duplicate-event fix + phân loại fish-it/DigAPet/Bee-Swarm; P4 increment 2 xong `E-015`: generic type model/role/enum/witness + multi-line string, corpus 28/28, PVZ pass, fish-it 524/526 graph parity; R2.5 A/B1 xong, B2/B3 hoãn).
- **Phụ thuộc:** R0, R1, R1.1/R1.2, R2 core xanh (`E-001`..`E-006`).
- **Mục tiêu:** đóng khoảng cách hiệu năng so với wrapper cũ mà vẫn giữ clean-room, deterministic, fail-closed, wrapper mỏng; đưa warm-edit logic-only xuống mức 1-2 s (mục tiêu mềm), full fallback nhanh hơn nhiều, HIT giữ ~0.3-0.6 s.
- **Không mục tiêu:** port merge-serve/stub/parallel-iso/remap black-box của repo cũ; dùng emitter cho Publish; thêm dependency Go ngoài stdlib khi chưa có ADR; rewrite parser/ASAR/WASM trong phase này.

## 1. Baseline đo được (PVZ thật, staged copy, 4 worker)

Nguồn: `E-006`, `E-007`; lệnh profile dùng `FC_COMPILER_PROFILE=1`, `FC_WRAPPER_PROFILE=1`.

| Chế độ                                 |                                                         Tổng wall | Điểm chính                                                                                                   |
| -------------------------------------- | ----------------------------------------------------------------: | ------------------------------------------------------------------------------------------------------------ |
| Clean-room cold                        |                                                           ~20.9 s | parse/index 6.97 s; bindLower 8.21 s; preencode 0.86 s; materialize 1.14 s; validate 1.57 s; overhead ~1.0 s |
| Clean-room warm-edit 1 file            |                                                           ~14.9 s | parse/index 1.08 s; bindLower 8.25 s; preencode 0.90 s; materialize 1.20 s; validate 1.62 s; overhead ~0.8 s |
| Clean-room HIT ổn định                 |                                                        ~0.5-0.6 s | LoadInputs ~0.11 s; cacheGet ~0.08 s; writeOutput ~0.29 s                                                    |
| HIT lần đầu sau cold cache             |                                                            ~3.7 s | outlier cacheGet ~3.3 s (first-read/AV scan); không phải logic cache                                         |
| Stock full compile (repo cũ, headless) |                                                          ~84-90 s | `serveMs=84.3 s`, `hashMs=1.17 s`, `gateMs=3.06 s`, `bad-symbol` nên không lưu snapshot                      |
| Wrapper cũ (docs)                      | merge 2 graph ~2.4-3 s; editor HIT ~0.8-1.0 s; refactor lớn ~14 s | dùng stock incremental/merge, không phải full compile                                                        |

Kết luận baseline:

- Full compile clean-room nhanh hơn stock full ~4 lần trên cùng máy.
- HIT ổn định đã tương đương/đạt yêu cầu cũ; không phải ưu tiên chính.
- Nút thắt warm-edit là full rebuild: `bindLower` tuần tự 8.2 s + encode/validate lặp ~2.8 s + index 1.1 s.
- Nút thắt cold thêm parse ANTLR ~6-7 s wall (~23.7 s CPU cho ~5 MB source).

## 2. Checkpoint A-low - rẻ, ít rủi ro (làm trước)

### A-low-1: single-pass encode + materialize

- Giữ canonical bytes đã encode từ bước generate/preencode; `materializeFiles` tái sử dụng bytes thay vì encode lại toàn bộ.
- Không lặp lại `buildDependencyIndex` / `validateGraphLinks` / `validatePropertyRows` nếu đã thực hiện trong generate; hoặc gộp thành một pass duy nhất có kiểm chứng.
- Giữ nguyên output, proof, manifest, JSON ordering.
- Gate:
  - T1 `go test ./compiler/... -count=1`, race trên các test liên quan.
  - Golden/hermetic + `TestParityCorpusWithStock` 19/19.
  - Profile cho thấy `preencode` + `materializeFiles` giảm rõ; ghi `E-007`.

### A-low-2: parallel validator

- Validator vẫn độc lập hoàn toàn với emitter (không import package compiler/emit).
- Chia làm 2 pha: dựng bảng symbol/manifest/assembly chung một lần; decode + kiểm tra graph song song theo worker.
- Gom lỗi theo thứ tự file chuẩn để output diagnostic deterministic; flag/entry không phụ thuộc thứ tự worker.
- Gate:
  - Toàn bộ negative controls hiện có pass; thêm test deterministic lỗi khi nhiều graph lỗi.
  - `TestParityCorpusWithStock` xanh; profile `validate` giảm.
  - Không thay đổi output/proof.

### A-low-3: L1 index cache + toolchain/EditorGen cache + snapshot reuse

- L1 hiện cache `gnode`; nâng cấp cache thêm `FileIndex` đã index (decls/imports/refchains) hoặc định dạng compact tương đương:
  - `.fcc/.fcgt`: không cần giữ full tree sau index (nếu đúng nhu cầu), cache kết quả index + metadata;
  - `.fcg`: giữ tree cần cho lowering + index.
  - Key vẫn gồm content SHA-256 + parser/grammar version + dialect ID; corrupt/miss xóa và build lại fail-closed; entry format có version mới, tách epoch cache.
- Disk cache `builtinSymbol`/`EditorGenLib` đã parse, keyed hash toolchain/EditorGen + dialect; luôn verify hash trước khi dùng; corrupt/miss rebuild.
- Reuse `generation.Context` giữa `LoadInputs` và `Compile` trong cùng process để tránh quét/hash/parse toolchain lần hai, nhưng vẫn giữ kiểm tra drift nguồn (fail-closed nếu file đổi giữa chừng).
- Gate:
  - `TestParseCacheOnlyReparsesChangedFile`, corrupt/bad entries, compile deterministic với cache.
  - Test cache invalidation khi đổi dialect/toolchain/EditorGen.
  - Profile warm index giảm; cold/warm output không đổi.

## 3. Checkpoint A-big - allocator/symbol phase + parallel lowering

Đây là việc khó nhất của A; chia nhỏ bắt buộc.

### A-big-1: tách symbol/ID resolution khỏi lowering

- Hiện `allocResult` có `next` toàn cục, `derived` cấp phát lười qua `internType()` trong lúc emit, và `facts` map bị ghi trong lúc lowering.
- Thiết kế lại:
  - Phase symbol/ID: xác định toàn bộ base type/prop/event/derived type ID theo thứ tự deterministic, không phụ thuộc thứ tự hoàn thành worker; có thể giữ thứ tự file/member chuẩn hoặc dùng key ổn định nếu được chứng minh tương đương canonical.
  - Phase lowering: `emitGraphFile` chỉ đọc bảng symbol immutable, ghi facts/unresolved vào cấu trúc riêng của từng file; không ghi shared map/`freshID`.
  - Nếu chưa thể bỏ hoàn toàn lazy derived allocation, làm pre-pass deterministic thu thập key trước khi cấp ID; ghi rõ trong ADR/evidence.
- Gate:
  - Output byte-identical giữa 1/2/4/8 worker (hoặc canonical/deterministic tương đương; cập nhật golden nếu có lý do rõ và được duyệt).
  - `TestParityCorpusWithStock` 19/19 + `TestParityProjectWithStock` PVZ.
  - Không tăng thời gian full compile đáng kể.

### A-big-2: parallel lowering

- Worker pool parse + lowering theo file/graph; dynamic work scheduling nếu cần cân bằng file lớn.
- Merge `facts`, `unresolved`, diagnostics, graphs/assemblies theo thứ tự chuẩn (sorted path/decl) trước khi tạo manifest/bundle.
- Gate:
  - Determinism 1/2/4/8 worker; `-race` hermetic/concurrent tests.
  - Profile `bindLower` giảm rõ (mục tiêu ~2-3 s trên 4-8 worker); ghi `E-007`.
  - Nếu A-big-2 quá rủi ro: dừng ở A-big-1, ghi quyết định, chuyển sang B1 với full fallback.

## 4. Checkpoint A-hit - L3 archive/output (timebox, optional)

- **Quyết định sau A-big-2 (`E-010`):** skip — HIT ổn định ~0.6 s (`loadInputs` 131 ms, `cacheGet` 89 ms, `writeOutput` 321 ms); gộp 323 file thành archive không còn đáng theo timebox. Chuyển sang B1.

- Gom bundle cache thành một archive/manifest duy nhất (hoặc format nhiều file ít overhead hơn) thay vì 323 file rời; verify per-file digest, fsync một lần, atomic rename; giữ fail-closed/tamper tests.
- Tối ưu ghi output: parallel an toàn hoặc hardlink/copy khi có bằng chứng; giữ atomic swap, không để lại file stale.
- Timebox: chỉ làm nếu HIT/output còn đáng kể sau A-low/A-big; HIT hiện đã ~0.5 s.
- Gate: toàn bộ cache tamper/prune/concurrent tests; wrapper atomic swap tests; HIT benchmark trước/sau.

## 5. Checkpoint B - Incremental graph cache

### B1: stable symbol IDs + L2 graph cache cho logic-only edit

- Dựa trên A-big-1: symbol ID ổn định theo key (kind + qualified name/signature) hoặc cơ chế tương đương không phụ thuộc file/body graph khác; collision handling tường minh, test.
- L2 per-graph cache (machine-local, không vào `BundleIdentity`; entry trước ID/symbol interface):
  - Key: compiler/dialect/toolchain/EditorGen/allocator version + source digest graph + digest symbol interface/dependency liên quan.
  - Value: canonical graph bytes + manifest row + facts/interface metadata.
- Luồng logic-only edit:
  - Parse/index file đổi; xác định file/graph đổi.
  - Nếu symbol/interface/allocator không đổi (hoặc thay đổi chỉ nội bộ graph): re-lower graph đổi; lấy bytes/row cache cho graph không đổi; rebuild manifest sorted; rebuild proof/validation; ghi output/L3.
  - Nếu symbol/interface/file thêm-xóa/import/EditorGen/toolchain đổi hoặc bất kỳ điều kiện không chắc chắn: fallback full compile (sau A đã nhanh hơn) - fail-closed.
- Gate:
  - Mutation tests: sửa literal/thân hàm/comment, thêm/xóa/đổi tên member, thêm/xóa file, đổi import, đổi property/event/enum/component, retype, đổi EditorGen/toolchain.
  - So sánh với full compile cùng source: output/proof/manifest/canonical tương đương; không serve stale; reject diagnostics giống full.
  - Determinism 1/2/4/8 worker; cache corrupt/tamper fallback; race tests.
  - Đo warm-edit logic 1 graph mục tiêu ~0.5-2 s; fallback full ~4-8 s (tùy A-big); ghi evidence.

### B2: reverse dependency closure cho interface edit (chỉ khi cần)

- Khi B1 xong, đo tần suất/độ trễ interface edit; nếu fallback full còn quá chậm mới thêm:
  - Reverse dependency graph (imports/exports/signatures/properties/events) để xác định closure graph bị ảnh hưởng.
  - Chỉ re-lower closure; nếu không chứng minh được đầy đủ thì fallback full.
- Không bắt buộc nếu B1 + A đã đủ tốt; tránh tái tạo complexity merge/transform của repo cũ.

### B3: nếu cần - tối ưu manifest/proof/validator incremental

- Chỉ làm khi profile B1 cho thấy validate/manifest/proof chiếm phần lớn.
- Vẫn giữ validator độc lập, verify proof/identity đầy đủ, không cache kết quả chưa verify.

## 6. Gate chung, đo lường và quy tắc dừng

Mỗi checkpoint:

1. Commit riêng, message rõ; cập nhật `CHANGELOG.md`, `EVIDENCE.md`, `TRACEABILITY.md` nếu hành vi/hiệu năng đổi.
2. `go run ./tools/cmd/crafttool verify` xanh; race test các package bị đổi.
3. Output deterministic 1/2/4/8 worker; `TestParityCorpusWithStock` 19/19; `TestParityProjectWithStock` khi đụng allocator/emit/output.
4. Benchmark PVZ staged copy (cold, HIT, warm-edit) trước/sau; lưu log ngoài Git, tóm tắt số + lệnh vào `EVIDENCE.md`.
5. Nếu một bước quá rủi ro/lợi ích thấp: dừng, ghi lý do, không cố; giữ code cũ nếu chưa chứng minh an toàn.

## 7. Roadmap sau Phase R2.5

| Phase                                                         | Nội dung                                                                                                                                                                                                                                    | Gate chính                                                                                         |
| ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| **P2 - Productization / parameterized CLI**                   | Parameter hóa dialect/profile/toolchain/EditorGen/workers/cache/kind qua contract/backend/CLI; `crafttool` bench/parity/cache stats/clean/prune; versioning/cache management; chỉ giữ knob thực sự cần, wrapper vẫn mỏng                    | CLI docs/tests; config precedence; verify xanh; không phá contract                                 |
| **P3 - Wrapper cutover Preview (R3)**                         | Wrapper thêm mode off/shadow/serve, allowlist/pilot, shadow diff log, rollback pin/install; T3 Studio/PVZ cold/HIT/warm-edit/Run Game; hai build đồng thời; Publish vẫn stock direct                                                        | Shadow diff giải thích hết; Run Game smoke; rollback drill; không trộn generation; T3 evidence     |
| **P4 - Corpus / reject parity / dialect**                     | Manifest/hash DigAPet, Bee-Swarm, Fish-it; mutation generator; reject parity + negative controls; bổ sung dialect/toolchain khi cần                                                                                                         | T2 4 project xanh/được phân loại; fixture mới cho bug                                              |
| **P5 - Track B (song song có kiểm soát sau Preview ổn định)** | ASAR/loader/runtime (B0-B2), devtools fc-format/fclint/VS Code (B5), Publish package runtime gate (B3) nếu mở Publish, patchmod khi có yêu cầu, WASM chỉ lab + ADR                                                                          | Mỗi unit verify riêng; release pin hash; T3/runtime gate; ADR cho Publish/WASM                     |
| **P6 - Tự sinh EditorGenLib (cuối, optional)**                | Nghiên cứu và tự sinh `EditorGenLib.fcc` + `EditorGenSymbol.json` từ EditorGen/Studio data hoặc project descriptor thay vì phụ thuộc file Studio build; comparator với bản Studio, fallback dùng bản Studio nếu chưa chứng minh tương đương | Generator + comparator + fixture/corpus; tài liệu format/ID; diff log; fallback an toàn; ADR riêng | Sinh lại được cho PVZ/corpus với ID/semantics khớp tolerance đã định; compiler/parity/cache xanh; nếu không đạt thì giữ Studio-generated + ghi lý do |

Track B không chặn P1/P2/P3; nhưng không nhảy sang ASAR/WASM/patchmod làm trọng tâm trước khi Preview cutover ổn định. `asar/`, `patchmod/`, `devtools/`, `lab/` vẫn là unit riêng, không import compiler.

## 8. Tham chiếu kỹ thuật / công cụ

- REA/Ghidra/REA tools chỉ dùng làm oracle chẩn đoán khi cần bằng chứng hành vi (allocator, schema, implicit enum, diagnostic); không copy code decompile vào production; mọi kết luận phải thành fixture/test/ADR + evidence.
- `tools/fc-format` hoặc formatter JS của project game chỉ dùng tham khảo grammar/CST/test case khi cần; không trở thành dependency runtime của compiler.
- `docs/WRAPPER.md`, `docs/INCREMENTAL-PARALLEL.md`, `docs/RESEARCH-FULL-INCREMENTAL.md` của repo cũ dùng làm tham chiếu lịch sử/ý tưởng; không port merge/transform black-box.
- Profile env: `FC_COMPILER_PROFILE=1`, `FC_WRAPPER_PROFILE=1`; benchmark trên bản copy PVZ (`%TEMP%/opencode/...`), không ghi vào project thật/live Studio.

## 9. Bảng checkpoint

- [x] **C0:** plan/ADR/evidence baseline commit (phase này).
- [x] **A-low-1:** single-pass encode/materialize.
- [x] **A-low-2:** parallel validator.
- [x] **A-low-3:** L1 index cache + builtin/editor disk cache + snapshot context reuse.
- [x] **A-big-1:** symbol/ID phase tách khỏi lowering, deterministic.
- [x] **A-big-2:** parallel lowering + deterministic merge (kèm parallel bind; `E-010`).
- [x] **A-hit:** skipped theo timebox — HIT ổn định ~0.6 s, `cacheGet` 89 ms, `writeOutput` 321 ms; gộp archive 323 file không còn đáng (`E-010`).
- [x] **B1:** stable IDs + L2 graph cache logic-only edit + fail-closed fallback (`E-011`): PVZ warm-edit 1 graph wall 3.0 s / compile 2.1 s (`graphCacheHits` 312, misses 1), HIT 0.63 s; output 323/323 trùng full compile.
- [ ] **B2/B3:** hoãn theo số đo B1 — B2 không giúp logic-only edit (đã chỉ miss 1 graph) và interface edit hiếm; B3 validator incremental tiết kiệm ~0.9 s nhưng đánh đổi tính độc lập/fail-closed nên chỉ làm nếu cần gắt mục tiêu wall ≤2 s.
- [x] **P2:** parameterized backend/CLI (alternate reviewed dialect profiles/ID + flag > env > default), `crafttool bench|parity|cache stats|clean|prune`, wrapper env dialect knobs; `E-012`.
- [x] **P3 (code):** wrapper `FC_WRAPPER_MODE=off|shadow|serve`, `FC_WRAPPER_ROLLBACK` pin (thắng allowlist), `FC_WRAPPER_ALLOWLIST` basename/path; mode `shadow` chạy stock ghi output authoritative + emitter/L3 vào memory + canonical parity comparator dùng chung với T2 (`backend.CompareOutputs`) + `shadow.jsonl` counts/sample ≤32 + telemetry `mode/shadowStatus/shadowEqual/shadowDiff`; lỗi/fallback luôn trả exit stock; test `mode_test.go`, `p3_test.go`, `TestCompareOutputs*`; PVZ staged shadow equal 323/323 (`emitterMs` 303 ms, `compareMs` 24.3 s), parity corpus 19/19 + PVZ project pass; `crafttool verify` xanh (`E-013`, `D-018`).
- [ ] **P3-T3 (gate thủ công còn lại):** chạy Studio thật: Preview cold/HIT/warm-edit, Run Game, 2 build đồng thời, rollback drill với `FC_WRAPPER_ROLLBACK=1`/`off`, Publish vẫn stock direct; chưa thực hiện trong session này.
- [x] **P4 (increment 1):** mutation differential `TestParityMutationsWithStock` (accept/reject + canonical; full env 6 fixture), reject table 3 fixture, corpus `duplicateevent` (20/20); fix gộp event trùng y hệt + bump L1 parser v3; phân loại fish-it (94 diagnostics; parse = multi-line string literal), DigAPet/Bee-Swarm blocked thiếu EditorGen; `corpus/manifest.json` ngoài Git (`E-014`).
- [x] **P4 (increment 2):** generic hoá theo `D-019`..`D-023`: `type_model.go` (`isKnownType`/`scalarCarrier`/`nilCastDefault`/`coercibleTo`) cho default + `nil as T` + control; operand role suy từ signature `EventID`/`PropID` + profile `Roles` bổ sung; enum carrier suy từ literal member (string/Color/int); `bindEventTypeWitness` dùng chung + erased `List`/`Map` canonical; event ID theo declaration site; `ComponentItems` chấp nhận enum ID; `INTERPRETED_STRING_LIT` multi-line + lexer regen ANTLR 4.9.3. Fixture mới: `colorenum`, `controlconditions`, `dualevents`, `eventvisibility`, `localdefaults`, `multilinestring`, `nilcast`, `qualifiedevent` → corpus **28/28**, PVZ T2 PASS 129.07 s, fish-it emitter accept 526 file + **524/526** graph parity (`E-015`).
- [ ] **P4 (tiếp):** xử lý 2 graph fish-it còn lệch theo hướng generic: (1) `GlobalConsumableShop.fcg:47` statement call `Math.Next(...)` stock giữ return type `int=3` thay vì `retSub` (rule `f.builtin && ir.mode != callExpression` quá rộng; cần phân biệt operator/compound-statement đặc biệt như `v.Y +=` trong `bodyir` vẫn `retSub`); (2) `TeleportManager.fcg:369` arg `LevelObjectType.Car` là element-enum runtime value → boxed int64 (`16/17`), nhưng default value của element-enum (graph/local/map default, `collectionwrites`) lại plain int — cần rule theo ngữ cảnh value-use vs compile-time default. Chạy lại fish-it parity đủ 526/526, giữ corpus/PVZ xanh; chạy lại DigAPet/Bee-Swarm khi có EditorGen; mở rộng mutation corpus.
- [ ] **P5:** Track B (ASAR/loader/devtools/Publish gate/patchmod; WASM chỉ lab + ADR) — theo roadmap mục 7.
