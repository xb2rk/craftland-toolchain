# Context — môi trường và tài nguyên tham chiếu

- **Cập nhật:** 2026-12-26 (xem mục cuối cho trạng thái mới nhất; các mục trước là lịch sử V1)

## Cập nhật 2026-12-26 (spec-first, chưa đụng fix)

- **Authority grammar:** `project.fc-format/docs/GRAMMAR.md` (1066 dòng) là single source of truth FC grammar, cộng `compiler/internal/parser/grammar/{FCGParser.g4,FCGLexer.g4}` để đối chiếu OB56. **Luật D-059:** trích spec + dựng `matrix.json`/oracle trước khi viết lexer/parser/bind; cấm corpus làm debugger.
- **Tree sạch:** `feat/compiler-v2` @ `03a7b20` sau khi dọn WIP Phase 3 sang `Temp/opencode/phase3-wip-2026-12-26`; `go test ./compiler-v2/...` PASS. Chưa fix P0/P1 (E-056) theo yêu cầu.
- **Phase 1.2 DONE (E-057, D-061, D-062):** Config thuần + CachePolicy, dialect O(1) Lookup/SchemaSet + implicit hash fail-closed, source namespace/cap/FC-only/cancel, **semantic EditorGen digest** (tách volatile registration ID), contract domain tag/canonical proof/wire fail-closed, resolve import cycle, archguard AST. Gate coverage ≥95% bỏ theo yêu cầu → core+edge+false-positive.
- **Plan tiếp:** `PHASE-3.0-GRAMMAR-SPEC.md` → `PHASE-3.1-ORACLE-MATRIX.md` → `PHASE-3.2-IMPLEMENT.md`; nợ còn mở `DEBT-001..007`, quyết định `D-059..D-062`, bằng chứng `E-052..E-057`.
- **Hướng OB56:** phát triển/cải thiện từ V1 + GRAMMAR.md trước, mới tìm oracle/conference cho delta OB56 sau.

## Trạng thái hiện tại (2026-12-26)

- **Branch:** `feat/compiler-v2` mới từ `main` @ `8a79152` — **clean-room `compiler-v2/`**, không dùng cây `compiler2/`; cây cũ archive tại `archived/compiler2-2026-12` @ `e677ea5` (remote chưa đẩy do thiếu GitHub auth, DEBT-006). V1 `compiler/` đóng băng tính năng, chạy song song làm baseline/fallback.
- **Entry point bắt buộc:** `AGENTS.md` gốc + `.agents/REFERENCES.md` + `docs/REFERENCE-INDEX.json` (6 reference path tuyệt đối + hash, đã verify). Không mò/đoán path.
- **Oracle pin:** `profiles.json`/golden/`testenv` pin 1.14.0 `3349e38d…108c` tại `...\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0\library\release`; Studio release giờ là 1.14.1 `DAC143C3…0261E`. Chạy parity luôn set `FC_TEST_COMPILER` + `FC_REQUIRE_STOCK_PARITY=1` (DEBT-002). Cả `BuiltinSymbol.json` (`655E0099…`) trùng hai nơi.
- **Baseline đo 2026-12-26 (E-052):** hermetic mini 4.23 ms/599.6 KB; pinned cold 1.14.0 81.4 ms/61.9 MB/456k allocs; PVZ parity 325/325; corpus parity test lỗi path (DEBT-004); cache **1.8 GB / 23.774 file** (DEBT-003).
- **Kế hoạch sống:** `.agents/plan/MASTER-PLAN-V2.md`; phase tiếp theo `.agents/plan/PHASE-0.5-CACHE-CONTAINMENT.md` rồi `PHASE-1-TYPED-FOUNDATION.md`. Nợ: `.agents/memory/DEBT.md`; quyết định mới: D-055..D-058.

---

- **Cập nhật:** 2026-12-18

## Trạng thái repo mới

- **R0 bootstrap + R1 compiler core + R1.1/R1.2 hardening + R2 core:** đã đạt gate (`E-001`, `E-003`, `E-004`, `E-005`); R2.5 performance/incremental L2: đã xong A-low (`E-008`), A-big-1 (`E-009`), A-big-2 (`E-010`, parallel bind/lower + canonical merge), B1 (`E-011`, stable symbol IDs + L2 per-graph cache logic-only edit), P2 (`E-012`, parameterized backend/CLI + cache ops + crafttool bench/parity/cache), P3 code (`E-013`, mode off/shadow/serve + allowlist/rollback + canonical shadow parity; T3 Studio là gate thủ công còn lại), P4 increment 1 (`E-014`, mutation/reject parity + dup-event fix + phân loại fish-it/DigAPet/Bee-Swarm), P4 increment 2 (`E-015`, generic type model/role/enum/witness + multi-line string; corpus 28/28; fish-it 524/526 graph parity); A-hit skip theo timebox; B2/B3 hoãn theo số đo; tiếp theo: 2 graph lệch còn lại của fish-it, T3 Studio thủ công, P5 Track B; P6 tự sinh EditorGenLib cuối roadmap optional (`D-015`).
- **CLI/cache vận hành (sau P2):** `fcbackend` flag > `FC_BACKEND_*` > default, hỗ trợ `-profiles`/`-dialect` (JSON descriptor reviewed), `-cache`/`-parseCache`, `-optimize`, `-kind`; `fccache stats|clean|prune -root DIR` và `crafttool cache ...` chỉ tác động `bundles/` L3; `crafttool bench` chạy Go benchmark (`BenchmarkCompileHermeticMini`, `BenchmarkCompileProject` env-gated), `crafttool parity` chạy corpus/project parity với env `FC_TEST_*`; wrapper thêm `FC_WRAPPER_DIALECT_PROFILES`/`FC_WRAPPER_DIALECT_ID`.
- **Sau B1 (PVZ staged, 4 worker):** cold (cache mới) wrapper wall 23.1 s / compile 17.5 s (lần chạy chịu nhiễu AV; full compile không cache 14.96 s); warm-edit logic-only 1 graph (append comment `Client_PlantEntity.fcg`) ổn định wall 3.0 s / compile 2.12 s: `graphCacheHits` 312, misses 1, stores 1, `graphCacheLookup` 0.30 s, bind/lower 1 graph ~0.03 s, `generateBundle` 0.55 s, `indexWall` 0.41 s, `validate` 0.90 s, `verifySnapshot` 0.08 s, `loadInputs` 0.13 s, HIT kế tiếp wall 0.63 s; first warm-edit sau cold có outlier 8.8 s do đọc 312 entry cache lần đầu/AV. Output 323/323 file SHA-256 trùng full compile (`compiled-b1-full`).
- **Sau A-big-2 (PVZ staged, 4 worker):** cold wrapper wall 17.7 s / compiler profile 12.7 s (indexWall 6.46 s, generateBundle 4.68 s: bindGraph 1.53 s, resolveSymbols 1.87 s, bindLowerWall 1.08 s; validate 0.78 s); warm-edit 1 file wall 8.33 s / compile 7.32 s (indexWall 1.31 s, generateBundle 4.82 s: bindGraph 1.64 s, resolveSymbols 1.87 s, bindLowerWall 1.09 s; validate 0.87 s); HIT ổn định ~0.6 s (first-read outlier ~4.7 s do AV). Output workers 1/4/8 byte-identical. Baseline `E-007`: cold 20.9 s, warm-edit 14.9 s, HIT 0.5-0.6 s. Profile env: `FC_COMPILER_PROFILE=1`, `FC_WRAPPER_PROFILE=1`.
- **Module Go:** `compiler/` (`craftland/compiler`), `tools/` (`craftland/tools`), `wrapper/` (`craftland/wrapper`), stdlib-only, dùng chung `go.work`; chưa có dependency ngoài stdlib. Public API mới: `compiler/contract`, `compiler/backend`, `compiler/cache`; L1 parse cache trong `compiler/internal/compiler/parse_cache.go`.
- **Wrapper:** `wrapper/cmd/fcwrap` parse argv Studio, lock project heartbeat/token, snapshot → L1/L3 → emitter/fallback stock direct, output atomic swap, telemetry JSONL (`FC_CACHE_DIR`, `FC_WRAPPER_STOCK`, `FC_WRAPPER_TELEMETRY`, `FC_WRAPPER_WORKERS`, `FCC_BUILD_KIND`, `FC_WRAPPER_DIALECT_PROFILES`, `FC_WRAPPER_DIALECT_ID`, `FC_WRAPPER_MODE`, `FC_WRAPPER_ROLLBACK`, `FC_WRAPPER_ALLOWLIST`, `FC_WRAPPER_SHADOW_LOG`).
- **Sau P3 (wrapper cutover code, `E-013`):** `FC_WRAPPER_MODE=off|shadow|serve` (default `serve`); `FC_WRAPPER_ROLLBACK` truthy → `stock-direct` reason `rollback` (thắng allowlist); `FC_WRAPPER_ALLOWLIST` rỗng/`*` = all, còn lại basename (case-insensitive) hoặc path resolve theo cwd, `,`/`;`; mode lạ fail-closed về stock. `shadow` chạy stock ghi output thật (authoritative) → emitter/L3 vào memory → `backend.CompareOutputs` (canonical: assembly/graph/manifest/bindings/inventory, vì stock ID đổi mỗi run — đo 2 run khác 246/323 file) → `shadow.jsonl` (1 dòng/build: `status`, `diff` counts + sample ≤ 32 tên/nhóm, `emitterMs`, `compareMs`); telemetry thêm `mode`, `shadowStatus`, `shadowEqual`, `shadowDiff`; lỗi vẫn trả exit stock. `Config.Compare` injectable; comparator production ở `compiler/internal/compiler/parity_compare.go`, expose qua `compiler/backend`. Test: `mode_test.go`, `p3_test.go`, `TestCompareOutputs*`; parity tests dùng chung comparator. PVZ staged shadow (`cache-b1`): equal 323/323, `emitterMs` 303, `compareMs` 24.3 s, wall 86.7 s (stock ~60 s + AV). **Còn lại T3 thủ công** (Studio Preview cold/HIT/warm-edit, Run Game, 2 build đồng thời, rollback drill, Publish stock direct).
- **Sau P4 increment 1 (`E-014`):** `TestParityMutationsWithStock` (mutation grammar-agnostic × fixture: mặc định `mini`,`control`; `FC_TEST_MUTATION_FULL=1` thêm `bodyir`,`generation`,`collections`,`tuplefields`; accept/reject phải khớp stock, accept/accept canonical equal, reject/reject có diagnostics + bundle invalid). Fix stock chấp nhận event trùng y hệt: `indexParsedFile` gộp event cùng tên/SigHash/params, `parseCacheParserVer` → `fcg-antlr4.9.3-index-v3` (L1 cache cũ bị invalidate); khác signature/component trùng vẫn reject. Fixture: corpus `duplicateevent` (corpus **20/20**), reject `invalid-event-conflict` + `invalid-component-dup`. Phân loại: fish-it (525 source) stock accept / emitter reject 94 diagnostics (`assignment-value` 37, `return-value` 19, `control-binding` 10, `unbound-call-statement` 7, `event-type` 4, `local-type` 4, `local-value` 4, `graph-default` 3, `local-encoding` 3, `parse` 1 = multi-line string literal `DiceDetailBackpackScriptClient.fcg:180`, `unresolved` 1, `value-write` 1); DigAPet/Bee-Swarm thiếu EditorGen (blocked). Manifest/hash/classification ở `corpus/manifest.json` (ngoài Git).
- **Sau P4 increment 2 (`E-015`, `D-019`..`D-023`):** generic hoá type system/ID — `type_model.go` (`isKnownType`/`scalarCarrier`/`nilCastDefault`/`coercibleTo`) dùng chung default + `nil as T` + control coercion; enum carrier suy từ literal member (string/Color/int, trộn invalid, `scalarColor=87`); operand role suy từ signature `EventID`/`PropID` + profile `Roles` chỉ bổ sung API không declaration; `bindEventTypeWitness` dùng chung, erased `List`/`Map` canonical bind, event trùng tên giữa file có ID theo declaration site, `ComponentItems` chấp nhận enum ID; lexer `INTERPRETED_STRING_LIT` cho multi-line string (ANTLR regen). Corpus **28/28 PASS** (thêm `colorenum`, `controlconditions`, `dualevents`, `eventvisibility`, `localdefaults`, `multilinestring`, `nilcast`, `qualifiedevent`); PVZ T2 PASS 129.07 s; fish-it emitter accept/bundle valid 526 file, canonical **524/526** graph equal — còn 2 graph lệch: `GlobalConsumableShop.fcg:47` statement call `Math.Next` stock `ReturnType=int(3)` vs cand `retSub`; `TeleportManager.fcg:369` arg `LevelObjectType.Car` stock boxed int64 (`16/17`) vs cand plain int (default value element-enum vẫn plain int). Chi tiết/handoff ở `.agents/HANDOFF.md`; T3 Studio thủ công vẫn còn; DigAPet/Bee-Swarm blocked; P5/P6 sau.
- **Log/cache vận hành:** cache root = `FC_CACHE_DIR` → `os.UserCacheDir()/craftland-toolchain/cache` → `<exeDir>/.fc-cache`; L1 `<root>/l1/<2hex>/<key>.bin` (entry ≤ 256 MiB), L2 `<root>/l1/_graphs` (entry ≤ 256 MiB), L3 `<root>/bundles/<producer>/<version>/<identityKey>/` (meta ≤ 4 MiB, file ≤ 512 MiB, entry hỏng bị xóa rebuild fail-closed), lock `<root>/locks/*.lock`; telemetry `<root>/telemetry.jsonl` (~0.4–0.6 KB/dòng, append-only chưa rotate), shadow `<root>/shadow.jsonl` (vài KB/dòng nếu diff, append-only). Đo `cache-b1`: L3 1296 file/85.3 MB (1 bundle PVZ ~323 file/21–22 MB), L1 643 file/56.4 MB (trong đó `_graphs` 316 file/21.3 MB). `fccache clean|prune -max-bytes` chỉ tác động L3; L1/L2 chưa có prune tự động. Stock không có cache bền/incremental; output mình canonical-equivalent chứ không byte-identical vì ID khác.
- **Fixture/golden trong Git:** `compiler/testdata/fixtures/{mini,invalid,invalid-event-conflict,invalid-component-dup,enums}`, `compiler/testdata/toolchain/` (hermetic), `compiler/testdata/corpus/` (28 fixture, thêm 8 fixture P4 increment 2), golden `mini-synthetic.json` (stock) + `mini-hermetic.json` (T1).
- **Backend/validator:** `compiler/internal/compiler/api.go` (`Backend.Compile`) + `compiler/internal/validate` độc lập; CLI `compiler/cmd/fcbackend`; T1 hermetic chạy không cần Studio nhờ `internal/testenv` + `dialect.Registry` injectable.
- **Parity oracle:** stock OB56 + EditorGen PVZ thật (`C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\Temp\UGCLanguage\editorGen`) chỉ dùng trong test; `TestParityCorpusWithStock` phủ 28 fixture, `TestParityMiniWithStock`, `TestParityImplicitEnumsWithStock`, `TestRejectParityInvalidWithStock` (3 fixture), `TestParityMutationsWithStock`; `TestParityProjectWithStock` bật bằng `FC_TEST_PROJECT`; `CompareOutputs` là comparator canonical dùng chung. Fish-it có EditorGen riêng tại `...\fish-it\Temp\UGCLanguage\editorGen`.
- **Implicit enum offline:** `compiler/internal/dialect/profiles.json` chứa đầy đủ 1.325 member của enum `[element ...]` trong 7 module (gồm `VFXType.FrozenGrenade`/`Thunder`, `ItemIDType.DefaultFist`, `CameraType.ThirdPerson`, `BuiltInUIType.ActionHud`); không spawn stock lúc runtime.
- **Tối ưu:** builtin index cache in-process theo hash toolchain; warm compile toolchain thật ~74 ms/43 MB (trước ~428 ms/176 MB); cold parse còn ~363 ms/134 MB, sẽ xử lý bằng cache đĩa/L1 ở R2.
- **Refactor R1.2:** tách các file lớn (`index`/`emitgraph`/`binding`/`manifest`/`validate`) thành đơn vị nhỏ hơn; xóa driver lab/delta dead code; thu gọn `internal/generation` về đúng phần compiler+validator dùng (bỏ wrapper legacy); truyền `context.Context` qua snapshot/index/generate để hủy compile giữa chừng an toàn; thêm test hủy context.
- **Evidence/traceability:** `memory/EVIDENCE.md` (`E-002`, `E-003`, `E-004`, `E-005`, `E-006`), `.agents/plan/TRACEABILITY.md`.
- **R2 smoke thật:** fixture mini với toolchain OB56 thật qua wrapper: Preview đầu `emitter-compile` exit 0, lần hai `emitter-cache-hit` exit 0; L1 5 entry. PVZ thật sau rebuild EditorGenLib: `TestParityProjectWithStock` PASS (110.43s); wrapper staged PVZ cold ~24.3s / HIT ~4.1s / warm-edit 1 file ~14.1s, L1 322→323 entries.

## Máy phát triển

- **Workspace mới:** `C:\Users\N0BODY\Documents\Git\craftland-toolchain`
- **Repo cũ (đóng băng):** `C:\Users\N0BODY\Documents\Git\craftland-patcher` — nhánh `phase3/emit` @ `3ad503c1bd8d5806c5cf3e6c828b5b2a3515fc27` (2026-12-17).
- **Toolchain đo được:**
  - Go `go1.27.5 windows/amd64`
  - Node `v24.22.3`, npm `12.0.2`
  - Python `3.13.11` (chỉ dùng cho lab/script nếu cần)
  - Git `2.52.0.windows.1`
- **Craftland Studio:** cài tại `C:\Users\N0BODY\AppData\Local\Programs\Craftland Studio`.
- **Ghidra:** `D:\Program Files\ghidra_12.2_PUBLIC` (12.2; `GHIDRA_INSTALL_DIR` trong user env và `~/.config/opencode/opencode.jsonc`) — dùng qua REA/Ghidra headless khi cần; startup lần đầu chậm, ưu tiên static REA/pclntab trước.

## Oracle compiler stock

- **File:** `C:\Users\N0BODY\AppData\Local\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release\fccompile_external_OB56.exe`
- **SHA-256:** `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c`
- **Thông tin:** version 1.14.0, Go 1.21.13, PE x86-64, `trimpath=true`, `CGO_ENABLED=1`, ~12.196.352 bytes; không có flag parallel/incremental/cache; đơn luồng.
- **Số liệu tham chiếu repo cũ:** 24.754 function trong pclntab; các symbol quan trọng: `main.Compiler`, `main.PreCompileAssembly`, `main.Preprocessing`, `_TopologicalSort`, `GenCustomUID`, `GetTokenStream`, `ParseCmpTypeMemberExpr`, `CheckPlatformDecorator`, `ParseTupleFieldRef2ValueData`.
- **Pin trong repo cũ:** `releases/v2.0.12-rc.5.json` (wrapper `f1d5c038…`, ASAR candidate `8d94b30b…`, loader `ade0741b…`, stock ASAR `50f8678c…`, stock compiler `3349e38d…`).

## Project corpus tham chiếu

- **PlantsVsZombiesFCC (PVZ):** `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC`
  - `tools/fc-format`: formatter/linter tự viết của chủ repo (JS/Node, phong cách prettier; ~90% coverage, 10% edge case backlog). Không vướng bản quyền.
- **DigAPet, Bee-Swarm, Fish-it:** corpus bổ sung theo ghi chép repo cũ (`docs/architecture/cc12/OB56-*`), cần ghi manifest/hash khi dùng.
- **Corpus cục bộ repo mới:** đặt ngoài Git tại `corpus/` (đã ignore), manifest `corpus/manifest.json`.
- **Evidence/benchmark:** ngoài Git tại `evidence/` (đã ignore).

## Tài liệu tham chiếu repo cũ (chỉ đọc)

- `docs/architecture/cc12/OB56-NEXT.md`, `OB56-HANDOFF.md`, `PRODUCTION-INTEGRATION.md`
- `docs/architecture/cc12/PHASE3.md`
- `docs/architecture/CODEBASE-REFACTOR-PLAN.md`, `APP-ASAR-REFACTOR-PLAN.md`
- `lab/cc12-oracle/full/README.md` (grammar reconstruction, 62 file Go ~31k dòng)
- `lab/cc12-oracle/spike/` (FCGLexer.g4/FCGParser.g4 + pipeline)
- `internal/phase310trial/trial.go` (allowlist PVZFCC/DigAPet), `internal/wrapper/*`, `internal/generation/*`
- Extension cài sẵn: `craftlandstudio.ffugclanguage-1.11.1` (dist JS webpack, không có `.g4` gốc; library release là bản 1.13.1 SHA `a5d003dd…`), `craftland-community.fc-format-v5-vscode-1.4.0` (parser JS viết tay).

## Lưu ý vận hành

- Studio gọi external compiler qua slot `fccompile_external.exe`; wrapper phải giữ contract CLI/env/output/exit.
- `StringCollection.json` thuộc live editor, không bao giờ đưa vào cache/archive.
- Stock ID không tất định giữa các lần chạy → chỉ so canonical.
- Cache epoch mới tách hẳn cache root/version cũ.

## Plan / archive (cập nhật 2026-12-27)

- Plan sống duy nhất: `.agents/plan/PHASE-8-GRAMMAR-FIRST-ROADMAP.md` (G0–G8, GRAMMAR-first) + `.agents/plan/TEST-PLAN.md`. Track B (`asar`) ở `.agents/plan/PHASE-5-TRACK-B.md`.
- Toàn bộ phase cũ đã vào `.agents/archived/plan/` (index truy vết: `.agents/archived/plan/INDEX.md`) — chỉ đọc, không dùng làm hướng dẫn.
- Authority ngữ pháp số 1: `project.fc-format/docs/GRAMMAR.md` (xem `AGENTS.md` bảng References). Test unit/package/fixture được phép và bắt buộc; Project Full cấm tới G8 + phép tường minh.
