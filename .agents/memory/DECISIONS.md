# Decisions Log

- **Ngày bắt đầu:** 2026-12-17
- **Định dạng:** mỗi mục có ID, trạng thái, ngày, bối cảnh, quyết định, hệ quả. Append-only.

---

## D-001 — Đóng băng `craftland-patcher`, chuyển sang repo mới `craftland-toolchain`

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Bối cảnh:** repo cũ trộn compiler/wrapper/cache/ASAR/loader/patchmod, nửa JS nửa Go, khó bảo trì; chưa có người dùng bên ngoài.
- **Quyết định:** dừng phát triển repo cũ; giữ read-only làm oracle + tham chiếu rollback. Repo mới `craftland-toolchain` là repo chính.
- **Hệ quả:** không dual-maintain; được phép archive repo cũ; mọi pin cũ chỉ giữ trong repo cũ/tag.

## D-002 — Monorepo nhiều unit độc lập, không trộn toolchain

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** monorepo với `compiler/`, `wrapper/`, `tools/` (Go); `asar/`, `devtools/` (Node/TS); `patchmod/`, `lab/`, `release/`. Mỗi unit có version/test/release riêng; CI path filter; giao tiếp qua artifact/JSON/CLI, không import chéo ngôn ngữ.
- **Hệ quả:** Go dùng `go.work`; mỗi unit Node có `package.json` riêng; release manifest pin chéo.

## D-003 — Tech stack: Go stdlib-only + Node/TS; Python chỉ lab

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** compiler + wrapper + crafttool dùng Go 1.27.5, stdlib-only (thêm dependency cần ADR). ASAR/devtools dùng Node 24 + TypeScript/JS; runtime inject JS thuần. Không dùng Python cho production.
- **Hệ quả:** build offline đơn giản, ít supply-chain; test Go built-in + node:test; không thêm DB ở giai đoạn đầu.

## D-004 — Clean-room rewrite, không port 1:1; chỉ giữ tương thích biên ngoài

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** viết lại compiler/cache/wrapper theo kiến trúc mới; giữ tương thích cách Studio gọi `fccompile_external.exe`, argv/env/exit code, vị trí file output, format `.fcg`/bundle/assembly/manifest, ASAR/loader runtime. Không cần tương thích Meta v4, proof v3, cache root cũ, layout package cũ, merge-serve/stub/parallel-iso/remap legacy.
- **Hệ quả:** cache format/epoch mới; rollback bằng binary cũ; tái sử dụng code/thuật toán có chọn lọc kèm test, không bê nguyên cấu trúc.

## D-005 — Symbolic IR trước ID; cache hai tầng

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** AST/HIR dùng `SymbolRef` chưa có ID số; allocator tất định sinh IDMap/SlotPlan ở cuối pipeline. L1 parse/declaration cache + L2 bound HIR cache (khi đo thấy đáng) chỉ chứa dữ liệu trước ID. L3 exact bundle cache **được phép** chứa ID/slot nhưng key phải là `BundleIdentity` đầy đủ + producer namespace/version, restore phải verify generation/binding/proof.
- **Hệ quả:** không cache/xuyên generation ID thô; worker count không vào key; cache sai phải fail-closed.

## D-006 — Dialect là dữ liệu; compiler không spawn stock lúc runtime

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** mọi khác biệt compiler/Studio version nằm trong `CompilerDialect` descriptor (compiler hash, grammar/schema version, builtin/library digest, implicit enum values, platform rules, feature flags, diagnostic map, ABI profile). Bảng enum ngầm định (thay `elementprobe.go`) sinh offline từ oracle; emitter không được exec compiler stock lúc chạy.
- **Hệ quả:** thêm version mới = thêm descriptor + fixture/test; dialect lạ fail-closed về stock direct ở wrapper.

## D-007 — Một wire codec duy nhất, một nguồn schema

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** chỉ `compiler/internal/compwire` giữ codec/schema; xóa/loại bản vendored trùng trong `lab`/package khác khi port. Test phát hiện duplicate/lệch schema.
- **Hệ quả:** sửa schema một chỗ; golden/fuzz test đi kèm.

## D-008 — Wrapper mỏng; Publish luôn stock direct tới khi có runtime package gate

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** wrapper chỉ parse invocation/lock/snapshot/route/telemetry/fallback. Preview dùng emitter cho dialect hỗ trợ; lỗi/không hỗ trợ → stock direct. Publish luôn stock direct cho tới khi Track B3 (material/texture/animation/prefab/scene trên client thật) xanh + ADR mới.
- **Hệ quả:** wrapper không chứa merge/remap/canonical/validation phức tạp; cutover shadow → pilot → Preview default + rollback pin.

## D-009 — Test 3 tầng; corpus/evidence lớn ngoài Git

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** T1 fast CI (unit/golden/property/fuzz); T2 differential với stock trên 4 corpus + mutation (local/nightly/release); T3 Studio/E2E/runtime. Fixture nhỏ commit trong testdata; corpus/manifest/log để ngoài Git, ghi hash + cách tái lập. Không so raw byte với stock (ID stock không tất định) — so canonical.
- **Hệ quả:** mỗi bug fix/feature có test/fixture; golden sinh từ oracle + review; coverage gate theo rule/feature.

## D-010 — REA/Ghidra là oracle chẩn đoán, không copy code

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** dùng REA static/pclntab/strings trước, JS oracle cho grammar, Ghidra decompile chỉ đúng hàm cần; mọi phát hiện ghi evidence (SHA/ngày/lệnh/kết luận) + biến thành fixture/test/dialect; không đưa mã decompile vào production.
- **Hệ quả:** quy trình leo thang khi "thiếu/sai" nằm trong MASTER-PLAN mục 8.

## D-011 — fc-format/fclint là track riêng, không vướng bản quyền

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** `PlantsVsZombiesFCC/tools/fc-format` do chủ repo tự viết (phong cách prettier), không cần license ngoài; giữ nguyên tại project game ở giai đoạn đầu. 10% edge case là backlog. Khi compiler có parser/CST ổn định, Track B5 mới hợp nhất grammar/dialect và port sang `devtools/`.
- **Hệ quả:** không chặn Track A; formatter có thể làm oracle phụ cho parser.

## D-012 — Làm theo vertical slice, không port leaf hàng loạt trước

- **Ngày:** 2026-12-17
- **Trạng thái:** Accepted
- **Quyết định:** triển khai theo lát cắt end-to-end (R1 compiler core trước, R2 incremental/wrapper...), mỗi lát cắt có differential/oracle gate; không port toàn bộ leaf package rồi mới chạy.
- **Hệ quả:** phát hiện sớm hợp đồng ngầm với Studio; tránh tạo shim vô hạn.

## D-014 — R2.5: tối ưu theo checkpoint, stable ID + L2 graph cache fail-closed; Track B sau Preview cutover

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Bối cảnh:** đo PVZ thật cho thấy clean-room full cold ~20.9 s (stock full ~84-90 s cùng máy), HIT ổn định ~0.5-0.6 s, nhưng warm-edit vẫn ~14.9 s do full rebuild (bindLower tuần tự 8.2 s, encode/validate lặp ~2.8 s, L1 chỉ cache parse tree). Wrapper cũ nhanh vì serve snapshot/merge stock chứ không full compile.
- **Quyết định:** triển khai `PHASE-3-PERFORMANCE-INCREMENTAL.md` theo checkpoint nhỏ, commit riêng: A-low (single-pass encode/materialize, parallel validator, L1 index/toolchain cache, snapshot reuse) → A-big (tách symbol/ID khỏi lowering, parallel lowering) → A-hit timebox (L3 archive/output) → B1 (stable symbol IDs + L2 per-graph cache cho logic-only edit, fallback full fail-closed) → B2/B3 chỉ khi đo thấy cần. Không port merge/transform black-box của repo cũ. Parameterization/CLI làm có chọn lọc phục vụ wrapper/ops/test; Track B (ASAR/loader/devtools/Publish gate/patchmod) để sau khi Preview cutover ổn định, WASM chỉ lab + ADR.
- **Hệ quả:** mỗi checkpoint phải có benchmark trước/sau, determinism 1/2/4/8 worker, corpus/PVZ parity xanh, fail-closed cache/mutation test, cập nhật plan/evidence/CHANGELOG; bước nào quá rủi ro/lợi ích thấp thì dừng và ghi lý do. Wrapper vẫn chỉ route/lock/telemetry/staging/fallback; Publish tiếp tục stock direct.

## D-015 — Tự sinh EditorGenLib là hạng mục cuối, optional, có fallback Studio

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted (định hướng; chỉ triển khai sau khi Track A/cutover ổn định)
- **Bối cảnh:** compiler hiện dùng `EditorGenLib.fcc` + `EditorGenSymbol.json` do Studio/EditorGen sinh; muốn giảm phụ thuộc Studio và có thể tái lập headless/hermetic.
- **Quyết định:** thêm hạng mục P6/R6 "tự sinh EditorGenLib" ở cuối roadmap, optional. Phải nghiên cứu format/ID thực tế, viết generator + comparator với bản Studio, có fixture/corpus và ADR riêng; nếu không chứng minh tương đương (ID/semantics) thì fallback dùng bản Studio-generated, không đoán.
- **Hệ quả:** không chặn R2.5/R3–R5; chỉ bắt đầu khi có thời gian và sau khi Preview ổn định; mọi thay đổi identity/cache do EditorGenLib sinh khác phải được đo và ghi evidence.

## D-013 — R2: public API `contract`/`backend`/`cache`, L1 parse cache đĩa, wrapper module riêng

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Bối cảnh:** wrapper là module Go riêng (`craftland/wrapper`) cần import contract/backend/cache mà không phá boundary `internal`; L3 phải dùng chung giữa compiler/wrapper; L1 cần sống qua tiến trình để warm-edit không parse lại toàn bộ.
- **Quyết định:** chuyển `contract` ra `compiler/contract`; thêm public `compiler/backend` (adapter `Backend` + `LoadInputs`) và `compiler/cache` (L3 store path `bundles/<producer>/<producerVersion>/<key>`); L1 parse cache đặt trong `compiler/internal/compiler/parse_cache.go`, key gồm content SHA-256 + parser version + dialect ID, header/payload có digest, entry hỏng bị xóa fail-closed; `CompileOptions.ParseCacheDir` là đường dẫn runtime-only không vào identity; wrapper dùng `craftland/wrapper` trong `go.work`, lock file có heartbeat/token, output atomic swap, telemetry JSONL, env `FC_CACHE_DIR`/`FC_WRAPPER_*`.
- **Hệ quả:** cache epoch mới tách khỏi cache cũ; L2 chỉ bật khi benchmark chứng minh đáng (hiện chưa); wrapper không đọc wire/canonical trực tiếp; T3/cutover giữ ở R3.

## D-016 — B1: stable symbol IDs + L2 per-graph cache machine-local, fail-closed; hoãn B2/B3

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Bối cảnh:** sau A-big-2 warm-edit 1 file vẫn rebuild toàn bộ graph (~8.3 s wall/7.3 s compile). Logic-only edit chỉ đổi thân/comment một graph; các graph khác cần tái dùng nếu ID và interface không đổi.
- **Quyết định:** chuyển allocator sang stable ID key-addressed (`stableID` băm namespace+key, probe deterministic tránh reserved/collision, hết range `Exceeded` fail-closed) cho type/prop/event/derived-runtime. Thêm L2 per-graph cache cục bộ (đĩa dưới `ParseCacheDir/l1/_graphs`, không vào `BundleIdentity`/manifest/proof) key gồm version cache/allocator + `l2InterfaceDigest` + file + sourceDigest; `l2InterfaceDigest` loại trừ duy nhất `Member.BodyHash` (vùng logic-only), vẫn gồm identity trừ source digests, EditorGen, toolchain, dialect features, roles, element witnesses, assembly interface bytes và mọi declaration/signature/params/positions/imports. Hit phải validate derived table bằng probe allocator + decode graph + khớp Graph ID; store chỉ khi compile không diagnostics và không unresolved; entry hỏng/tamper bị xóa và rebuild full miss. B2/B3 hoãn theo số đo B1 (logic-only đã chỉ miss 1 graph; validator ~0.9 s chỉ xử lý nếu cần gắt mục tiêu wall).
- **Hệ quả:** ID không còn tuần tự theo file/member nên golden proof/output thay đổi một lần (đã regenerate `mini-hermetic.json`/`mini-synthetic.json`); mọi thay đổi interface/EditorGen/toolchain đều fail-closed về full compile; warm-edit logic-only đạt ~3.0 s wall/2.12 s compile trên PVZ staged, HIT giữ ~0.63 s.

## D-018 — P3: wrapper mode off/shadow/serve + allowlist/rollback; shadow so canonical parity dùng chung với test

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Bối cảnh:** cần cutover Preview an toàn (pilot/rollback/shadow) nhưng stock OB56 allocator ID không tất định giữa các lần chạy (đo 2 run cùng input khác 246/323 file), nên shadow so byte giữa stock và emitter luôn báo khác; đồng thời logic canonical parity đang nằm trong test, không dùng chung được.
- **Quyết định:** (1) tách canonical comparator ra production `compiler/internal/compiler/parity_compare.go` (`CompareOutputs`) và expose qua `compiler/backend`; parity tests chuyển sang gọi comparator này (một nguồn sự thật cho T2 và shadow). (2) Wrapper thêm `FC_WRAPPER_MODE=off|shadow|serve` (default serve), `FC_WRAPPER_ROLLBACK` pin về `stock-direct` reason `rollback` (thắng cả allowlist), `FC_WRAPPER_ALLOWLIST` (basename hoặc path; rỗng/`*` = all), mode lạ fail-closed về stock. (3) `shadow` luôn chạy stock ghi output thật làm authoritative; emitter/L3 chỉ chạy vào memory, so canonical với stock output, ghi `shadow.jsonl` (đường dẫn `FC_WRAPPER_SHADOW_LOG` hoặc `<cacheRoot>/shadow.jsonl`) counts + sample ≤ 32 tên/nhóm; telemetry thêm `mode`/`shadowStatus`/`shadowEqual`/`shadowDiff`; lỗi compare/emitter vẫn trả exit code stock. (4) `Config.Compare` injectable cho test; production mặc định `backend.CompareOutputs`.
- **Hệ quả:** shadow có tín hiệu diff có nghĩa (PVZ: 323/323 equal, 0 diff) và không bao giờ ghi đè output stock; parity test và runtime dùng cùng code. `compareMs` ~24 s/build trong shadow là chấp nhận (chẩn đoán) và có thể tối ưu sau. T3 Studio/Run Game/2 build đồng thời/rollback drill vẫn là gate thủ công còn lại trước khi bật `serve` rộng; `telemetry.jsonl`/`shadow.jsonl` append-only chưa tự rotate; khi emitter thành công ở serve chưa phát lại warning stderr của stock (cần cân nhắc trước cutover).

## D-017 — P2: parameter hóa CLI/backend theo precedence flag > env > default, cache ops qua fccache

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Bối cảnh:** cần vận hành/bench/parity/cache management mà không phình wrapper; các knob dialect/profile/toolchain/EditorGen/workers/cache/kind phải đi qua contract/backend/CLI có kiểm soát và fail-closed.
- **Quyết định:** thêm `DialectProfilesPath`/`DialectID` vào snapshot/backend LoadOptions (và `dialect.LoadFile`/`Registry.Select`; path runtime-only trong PreparedInputs, không vào identity; verify dùng lại cùng registry). `fcbackend` parse flag với precedence flag > env `FC_BACKEND_*` > default, giữ `-parseCache` làm alias `-cache`; wrapper chỉ thêm 2 env dialect. Cache L3 có `Stats`/`Clean` (không đụng lock/telemetry/L1); CLI `fccache` sở hữu logic quản lý cache; `crafttool` chỉ orchestrate subprocess (`bench`/`parity`/`cache`), không import domain compiler. Không thêm dependency Go/Node; không đổi `BundleIdentity`/contract bắt buộc.
- **Hệ quả:** CLI/công cụ vận hành có test riêng và docs; wrapper vẫn mỏng; mọi thay đổi P3/P4 sau này dùng cùng config precedence và cache management.

## D-019 — P4: rút spec generic từ oracle (REA/Ghidra), không vá từng fixture

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Bối cảnh:** fish-it lộ nhiều lệch nhỏ (local inference, return value, event witness, enum carrier) nếu xử lý riêng từng fixture sẽ tạo loạt nhánh chắp vá, khó mở rộng/bảo trì compiler.
- **Quyết định:** dùng REA + Ghidra trên oracle `fccompile_external_OB56.exe` để rút spec generic cho type system/ID, dependency manifest, enum, coercion/control, event/type witness. Chỉ ghi Evidence/spec (hành vi, bảng, quy tắc) rồi tự implement clean-room; không copy pseudocode/decompile vào production.
- **Hệ quả:** thay đổi tiếp theo trong vùng type/emit phải dựa trên spec/evidence và test parity, không thêm heuristic riêng lẻ; nếu chưa đủ evidence thì giữ fail-closed thay vì đoán.

## D-020 — Operand role suy luận từ signature, profile chỉ bổ sung API không có declaration

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Bối cảnh:** `profiles.json` liệt kê tay operand role (EventID/PropID) dễ trôi khi thư viện đổi và bỏ sót API mới; fish-it lệch graph vì thiếu role cho `DispatchEventToPlayer` dù `StdLibrary.fcc` đã khai báo `EventID`.
- **Quyết định:** `generation.HarvestRegistry` suy luận role từ tham số `EventID`/`PropID` trong mọi signature của API; profile `Roles` chỉ dùng cho API không có declaration nguồn (ví dụ `GetReplicationData`/`SetReplicationData` chỉ có trong `BuiltinSymbol.json`), và phải khớp role suy luận nếu cả hai cùng có. `dialect.Validate` chỉ validate entry thay vì bắt buộc danh sách.
- **Hệ quả:** thêm API thư viện có `EventID`/`PropID` tự động có canonical binding; profile ngắn hơn, ít drift; xung đột signature/role fail-closed.

## D-021 — Enum carrier suy luận từ literal member, trộn carrier là invalid

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Bối cảnh:** enum có thể là int, string hoặc Color; heuristic cũ chỉ nhận string và suy Color từ "toàn bộ member là color", dễ sai với enum element/alias.
- **Quyết định:** phân loại từng literal (`string`/backtick → string, `#RRGGBB[AA]` → Color, số → int); mọi member phải cùng carrier, trộn = invalid; enum không có literal → int. `enumBaseName` trả `[element T]` nếu có, ngược lại `Color` khi carrier Color. Storage/type projection dùng chung carrier này cho enum dự án, EditorGen và builtin.
- **Hệ quả:** bỏ nhánh "all color" riêng; enum Color dự án có `scalarColor = 87`; validate/emit dùng cùng carrier.

## D-022 — Một type model chung cho default value và `nil as T`

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Bối cảnh:** `localDefault`, `castNilValue`, `controlTypeAccepts` mỗi nơi có bảng loại riêng, lệch nhau khi gặp enum/nominal/alias/tuple.
- **Quyết định:** gom vào `compiler/internal/compiler/type_model.go`: `isKnownType(file, typ)` (loại có zero value), `scalarCarrier` (đi theo enum element/scalar, nominal parent tới scalar), `nilCastDefault` (zero scalar của carrier, ngược lại nil) và `coercibleTo(actual, expected)` (bool/int index coercion). `localDefault(file, typ)` và `nilCastDefault` dùng chung; default mang `source.file` để resolve enum/nominal đúng file khai báo.
- **Hệ quả:** thêm loại mới chỉ cần mở rộng type model; control/default/cast không còn bảng riêng; hành vi lệch sẽ lộ qua corpus parity.

## D-023 — Erased generic family bind canonical; event type witness dùng chung một binder

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Bối cảnh:** assembly có generic declaration bị erase (`List`=1, `Map`=216) và event witness tham chiếu trực tiếp; trước đây chỉ bind khi có generic declaration, và stock/candidate có hai bản bind event type gần trùng nhau.
- **Quyết định:** luôn bind erased family ID canonical `struct:List["object"]`/`struct:Map["object","object"]` (kể cả khi không có declaration), kiểm tra declaration nếu có; `bindEventTypeWitness` là binder duy nhất cho event parameter type ID (tuple theo tên declaration, generic/structural theo shape), dùng cho cả hai phía; trùng tên khác shape fail-closed thay vì skip.
- **Hệ quả:** witness ổn định giữa stock/candidate; hết dead code `bindStockEventTypes`; ID lạ/không tương thích bị reject thay vì bỏ qua.
