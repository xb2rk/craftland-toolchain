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

## D-024 — Caller và operand mang ngữ nghĩa đã bind vào ABI OB56

- **Ngày:** 2026-12-18
- **Trạng thái:** Accepted
- **Quyết định:** `callIR` giữ effective result độc lập với mode. Pha cấp ID và emitter dùng cùng phép chiếu return. Operand enum mang danh tính enum, carrier của literal và element đã phân giải. Encoding graph chọn boxing theo element của value. Indexed compound update dùng cùng binder operator với expression.
- **Hệ quả:** thay đổi wire làm đổi producer version của bundle và cache graph. Disk EditorGen có format mới để round-trip carrier. Chi tiết và gate ở [plan lát cắt 1](../plan/PHASE-4-COMPILER-REWRITE.md#kết-quả-lát-cắt-1-ngày-2026-12-18).

## D-025 — Registry khai báo chung cho FCC và EditorGen

- **Ngày** — 2026-12-18
- **Trạng thái** — Accepted
- Dùng cùng declaration projection cho ba nguồn. Registry giữ nguồn và đường dẫn module trong identity, áp scope import trước khi chọn khai báo, và tra member theo owner. Adapter ghép khai báo với ID mirror hoặc registration của đúng module.
- Binder và assembly dùng metadata từ declaration. Validator đọc type edges, property owner và alias graph từ artifact. Comparator dùng binding độc lập trên kết quả của mỗi compiler. [Kết quả lát cắt 2](../plan/PHASE-4-COMPILER-REWRITE.md#kết-quả-lát-cắt-2-ngày-2026-12-18).

## D-026 — Witness type operand theo vị trí trên wire

- **Ngày** — 2026-12-18
- **Trạng thái** — Accepted
- Lấy shape từ operand đã bind và dùng cùng projection với emitter để định vị trong wire. Kiểm đường đi qua caller/slot hoặc owner/member, boxed carrier, và quan hệ ID với type đã khai báo. Generic không có declaration dùng nhất quán một ID cho một shape trong mỗi generation.
- Chỉ VarValue có witness nhận remap Type ID. Pha cấp ID chuyển storage ID và return ID vào IR để emitter serialize. [Kết quả lát cắt 3](../plan/PHASE-4-COMPILER-REWRITE.md#kết-quả-lát-cắt-3-ngày-2026-12-18).

## D-027 - Phân loại ABI, metadata-derived và heuristic trong audit compiler

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted
- **Bối cảnh:** baseline lát cắt 1–4/r5/r6 xanh trên 4 project nhưng rà soát toàn production vẫn thấy conversion theo text kiểu, enum boxing theo tên element, prelude fallback, overload không xếp hạng, TypeID lookup theo name-index và comparator tự khai schema. Nếu coi mọi hằng số là heuristic sẽ phá ABI đã chứng minh; nếu coi heuristic là ABI sẽ khóa sai semantics cho project mới.
- **Quyết định:** phân loại bốn nhóm — ABI/schema đã chứng minh (opcode, field VarValue, sentinel, payload vector: giữ giá trị, gom vào profile/codec có digest), metadata-derived hợp lệ nhưng phải truy theo `(origin, module, kind, owner, name, site)` thay vì tên trần, heuristic P0/P1 (chưa có probe thì fail-closed, sửa bằng ConversionMatrix/TypeRef/wire-slot projection dùng chung), và phần đã chốt ở D-019..D-026 (không hồi quy). Spec và ma trận gate: [audit compiler](../plan/PHASE-4-COMPILER-AUDIT.md).
- **Hệ quả:** thứ tự sửa theo lát cắt sở hữu 1→2→3, Preview ở lát cắt 4 chỉ mở khi các gate tương ứng xanh; Publish tiếp tục stock direct. Mỗi sửa đổi semantics/ABI phải bump producer/cache identity và giữ parity PlantsVsZombiesFCC/DigAPet/fish-it/LethalRun + corpus/reject/carrier/mutation.

## D-028 - Hai cơ chế conversion và resolution theo tên trước khi kiểm kiểu

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted
- **Bối cảnh:** probe P0 (E-020) cho thấy `assignmentCheckWithContext` của stock là cổng strict dùng cho đối số và khởi tạo local, trong khi return đi đường conversion permissive theo declared type tree (`CompileArgValue2VarValueData`); gộp hai ngữ cảnh thành một bảng accept sẽ sai một trong hai chiều. Resolution của call cũng là name-first: một identifier thuộc đúng một package/header hoặc ambiguous, không có xếp hạng overload theo đối số.
- **Quyết định:** (1) ConversionMatrix phải tách theo ngữ cảnh — strict theo bảng cặp ID/type-relation của `assignmentCheckWithContext` (kèm `IsNullable`, container đệ quy và phân biệt alias union `Number` với `BigFloat` trần), permissive ở return/chuyển đổi giá trị như hiện tại đã khớp probe. (2) Overload giữ nguyên tắc resolve-tên-trước: ≥2 package visible cùng identifier → reject ambiguous bất kể đối số; một package → đúng header của nó rồi mới kiểm kiểu. (3) Default điền từ cuối bằng default literal đã clone của formal (grammar .fcc chỉ cho literal), không điền cho funcpoint caller. (4) Prelude chỉ áp dụng cho tên type ở vị trí type; identifier giá trị/API/enum phải qua package đã import.
- **Hệ quả:** hàng sửa còn lại thu hẹp thành V-01 (thêm cặp ID strict còn thiếu), V-02 (literal cast khác họ — chờ probe wire), V-03 (chặn cast sang tuple trừ object/List<object>), V-04 (bỏ prelude fallback cho identifier). `string` nhận mọi actual và cast literal số sai carrier ra `0` là luật stock đã chứng minh, giữ nguyên. Chi tiết: [audit mục 7](../plan/PHASE-4-COMPILER-AUDIT.md#7-kết-quả-probe-p0-ngày-2026-12-18-rea--black-box-e-020).

## D-029 - Miền số theo toán tử, literal theo biên độ và modify theo họ đích

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted
- **Bối cảnh:** probe vòng 3 (E-021) cho thấy candidate gom miền số bằng danh sách text (`numberType`, `propertyAssignmentMode`, `loopIndexType`) trong khi stock phân miền theo toán tử và họ đích: Arithmetic nhận int/float/Number/BigFloat nhưng int64 không trộn float, BitwiseCommon chỉ nhận int, vòng for chỉ nhận int/float/Number, compound string đi qua StrConcat. Literal nguyên ở graph operand được đóng hộp int64 theo carrier đích hoặc biên độ ngoài int32.
- **Quyết định:** (1) Numeric domain tách theo toán tử như trên, không dùng một danh sách số chung. (2) Compound assignment phát theo `ModifyType` và họ đích như `_ExitVarModify` (StrConcat cho string với mọi RHS, Arithmetic cho Number/BigFloat, setter riêng cho container/vector) thay vì mode số áp cho mọi đích. (3) Integer literal chọn representation theo (carrier đích, biên độ int32) ở lớp ABI. (4) Cặp strict của `assignmentCheckWithContext` dùng chung cho mọi ngữ cảnh strict kể cả phần tử container. (5) Siết các accept thừa đã chứng minh: hàm thiếu return, trùng graph field, empty literal không có expected type.
- **Hệ quả:** thứ tự sửa theo lát cắt ở mục 8.4 của audit; `break` trong anonymous function và gán anon sai chữ ký cần thêm bằng chứng wire trước khi đổi hành vi. Chi tiết: [audit mục 8](../plan/PHASE-4-COMPILER-AUDIT.md#8-kết-quả-probe-vòng-3-ngày-2026-12-18-e-021).

## D-030 - Đóng toàn bộ lệch probe bằng miền đã chốt, không nới heuristic ngoài bằng chứng

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted
- **Bối cảnh:** E-020/E-021 đã chốt V-01..V-04 và W-01..W-09 bằng REA/probe; yêu cầu sửa hết để khớp stock tối đa thay vì vá từng fixture.
- **Quyết định:** áp đúng các miền đã chốt ở D-028/D-029 và audit mục 8 (cặp ID strict, miền số theo toán tử, literal theo biên độ, BigFloat mantissa×10^exponent, StrConcat cho compound string, loop domain int/float/Number, prelude chỉ cho vị trí type, enum boxing theo ID); siết accept thừa (thiếu return, trùng graph field, empty literal không expected); pin thêm `UGCMetaTypeMap.bytes` vào fingerprint toolchain. Hex float dùng remap token + vá tay parser đã sinh vì jar ANTLR không có trong máy; grammar đã cập nhật để regen chính thức sau này.
- **Hệ quả:** corpus/reject/carrier/mutation và parity bốn project xanh sau sửa, probe 3 từ 37 lệch xuống 0 sau các vòng đóng tiếp theo. Tái cấu trúc A-06/A-07/B-02 hoãn vì không đổi hành vi đã chứng minh và rủi ro hồi quy cao; Preview/Publish vẫn stock tới khi qua gate Studio T3. Chi tiết: [audit mục 9](../plan/PHASE-4-COMPILER-AUDIT.md#9-đợt-sửa-toàn-bộ-lệch-vòng-3-ngày-2026-12-18-e-022).

## D-031 - Thu hẹp phạm vi cấu trúc A-06/A-07/B-01/B-03/B-13 sau khi đóng lệch hành vi

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted
- **Bối cảnh:** sau E-022 toàn bộ lệch hành vi đã probe đều đã đóng và parity xanh; các mục cấu trúc còn lại (A-06 thứ tự name-index, A-07 schema comparator khai tay, B-01 hằng scalar, B-03 intrinsic theo tên, B-13 storage projection theo text) không có lệch hành vi nào chưa parity, trong khi tái cấu trúc TypeRef/schema toàn cục có rủi ro hồi quy cao và phải có đợt riêng với gate đầy đủ.
- **Quyết định:** đóng A-05 (bỏ phụ thuộc EditorGen không cần thiết) và B-02 (gom bảng opcode một chỗ). Các mục A-06/A-07/B-01/B-03/B-13 được thu hẹp tường minh: giữ nguyên hiện trạng, dựa vào pin toolchain để chặn drift và parity bốn project làm bằng chứng; không coi là đã tái cấu trúc. Parser hex float giữ remap token + vá tay cho tới khi có jar ANTLR 4.9.3 để regen chính thức.
- **Hệ quả:** không còn lệch hành vi đã biết trong phạm vi đã probe; việc mở lại các mục cấu trúc phải kèm spec và gate riêng. Chi tiết: [audit mục 10](../plan/PHASE-4-COMPILER-AUDIT.md#10-đóng-nốt-a-05b-02-và-thu-hẹp-phạm-vi-cấu-trúc-còn-lại-ngày-2026-12-18-e-023).

## D-032 - Regen parser chính thức bằng jar ANTLR 4.9.3 tải từ nguồn chính thức

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (thay thế phần parser của D-031)
- **Bối cảnh:** D-031 hoãn regen vì jar không còn trên máy sau khi profile cũ biến mất; vá tay generated parser + remap token đã parity-equal nhưng là nợ trong generated code.
- **Quyết định:** tải `antlr-4.9.3-complete.jar` từ trang chủ ANTLR, regen lexer/parser từ grammar hiện tại (`float_` đã gồm HEX_FLOAT_LIT), đổi package/import về fork nội bộ, gỡ vá tay và remap token. Grammar là nguồn duy nhất cho parser; mọi thay đổi parser sau này đi qua regen.
- **Hệ quả:** verify + corpus parity xanh trên parser đã regen (E-024); jar nằm ngoài Git — máy khác cần tải lại cùng phiên bản khi regen. Các mục cấu trúc A-06/A-07/B-01/B-03/B-13 vẫn thu hẹp như D-031 cho tới khi có đợt tái cấu trúc riêng được duyệt.

## D-033 - Scalar ID được validate từ mirror đã pin (B-01)

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (thay thế phần B-01 của D-031)
- **Bối cảnh:** D-031 giữ hằng số scalar tay và dựa vào pin digest để chặn drift; pin chỉ chặn khi toàn bộ toolchain đổi, không chặn mirror tự thân lệch ID so với hằng số ABI trong code.
- **Quyết định:** mọi đường vào builtin symbol (`loadBuiltinSymbol`, `decodeBuiltinSymbol`) đều chạy `validateBuiltinScalars`: ID trong `TypesByName` phải bằng bảng kỳ vọng OB56 đã pin; thiếu scalar bắt buộc hoặc lệch ID (kể cả optional Vector2/Color/Component khi có mặt) đều fail-closed.
- **Hệ quả:** drift scalar bị chặn tại điểm nạp thay vì âm thầm renumber wire; hermetic fixture tối thiểu vẫn nạp được nhờ các scalar optional. Verify + corpus/carrier/implicit xanh sau thay đổi (E-025). A-06/A-07/B-03/B-13 tiếp tục theo D-031 cho tới khi có đợt tái cấu trúc TypeRef/schema riêng được duyệt.

## D-034 - Storage Property derive từ mirror và guard schema comparator

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (bổ sung D-031/D-033)
- **Bối cảnh:** B-13 còn nhánh `Property` trả hằng số tay trong khi `FuncPoint` đã derive từ mirror; A-07 dựa vào bảng tay không có chắn drift ngoài các ca đã thấy.
- **Quyết định:** (1) Carrier int64 của `Property` derive từ `TypesByName["int64"]` khi mirror có mặt. (2) Ba identity type `Type/EventID/Property` vào bảng pin optional của B-01. (3) Guard test schema bao phủ cả `idFields` lẫn `unordered`: entry lạ hoặc sai kind đều fail test.
- **Hệ quả:** drift ID identity và drift schema comparator bị chặn ở điểm nạp/test; phần TypeRef toàn cục của A-06/B-03 vẫn theo D-031 cho tới khi có đợt riêng được duyệt.

## D-035 - Hằng field một nguồn từ compwire và nhận diện theo danh tính đã resolve

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (bổ sung D-031/D-034)
- **Bối cảnh:** `idFields`/`unordered` dùng số field trần tách khỏi bảng `Schemas` (drift hình thức không bị `Schemas` phát hiện); storage projection nhận diện func/Property bằng text trong khi mirror đã có ID ổn định.
- **Quyết định:** (1) Mọi số field của comparator lấy từ hằng `wire.*` trong `compwire/access.go` — nguồn số duy nhất cạnh `Schemas`, có guard test bao phủ khoảng trống. (2) `storageTypeIDAt` nhận diện funcpoint/Property theo khai báo/ID đã resolve trước, text chỉ là fallback cho inline type không mang node AST.
- **Hệ quả:** đổi số field phải sửa một chỗ và bị guard test chặn; phần TypeRef toàn cục của A-06 (mang node qua mọi projection) và B-03 vẫn theo D-031 cho tới khi có đợt riêng được duyệt.

## D-036 - Lát cắt rewrite TypeRef qua storage và ID-space sinh từ schema

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (tiếp nối D-035; thu hẹp thêm D-031)
- **Bối cảnh:** người dùng chốt hướng big-bang rewrite thay vì vá tiếp; các lát cắt kiểm chứng được đi trước là mang `sourceType` xuyên storage và sinh bảng comparator từ dữ liệu schema.
- **Quyết định:** (1) `compwire.IDFieldSpaces` là nguồn duy nhất cho phân loại ID-space; canonical sinh `idFields` từ đó. (2) Storage projection nhận `sourceType` (kèm node) cho return/local/param/graph-field; nhận diện func/collection từ node đã parse, text chỉ là fallback ở site không có node. (3) Intrinsic collection/vector được validate với mirror đã pin mỗi lần nạp/decode.
- **Hệ quả:** đổi classification sửa một chỗ trong `compwire`; drift intrinsic fail-closed ở điểm nạp. Phần còn lại của A-06 (xóa hẳn fallback text ở site thiếu node) và B-03 theo signature vẫn cần đợt tiếp theo có gate riêng.

## D-037 - Fallback text chỉ còn khi thiếu node hoặc thiếu mirror

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (bổ sung D-036)
- **Bối cảnh:** sau lát cắt mang `sourceType` qua storage, các nhánh text còn lại chỉ chạy ở đúng hai tình huống biên: site không có node AST, hoặc mirror tối thiểu không có entry (hermetic fixture).
- **Quyết định:** (1) Prefix func trong storage chỉ áp khi `t.node == nil`; có node thì `functionSignature` là thẩm quyền duy nhất. (2) Fallback text `Property` chỉ khi mirror thiếu hẳn `Property`; có mặt thì nhận diện theo ID đã resolve. (3) Vector intrinsic dispatch theo TypeID đã resolve trong mirror, keyword text chỉ là fallback hermetic.
- **Hệ quả:** đường chính của storage/vector không còn phụ thuộc text khi đủ dữ liệu; xóa hẳn fallback ở site thiếu node cần mang node tới mọi call site còn sót (type-only paths), đợt riêng có gate parity.

## D-038 - Đường storage duy nhất mang sourceType, không còn fallback text

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (bổ sung D-036/D-037)
- **Bối cảnh:** wrapper text-only không còn call site sau khi return/local/param/field đều mang `sourceType`; giữ lại chỉ tạo đường suy đoán thứ hai có thể che lỗi thiếu node.
- **Quyết định:** (1) Xóa `storageTypeID/storageTypeIDAt`; mọi storage projection đi qua `storageTypeIDFor`. (2) Xóa fallback prefix func và text Property trong storage: thiếu node/ID thì unresolved fail-closed. (3) Carrier Number trong Arithmetic derive từ mirror đã pin.
- **Hệ quả:** một đường storage duy nhất để kiểm chứng; native collection APIs là ngoại lệ có ghi nhận — không có chữ ký nguồn trong `.fcc` nên bảng tên đối chiếu mirror là cơ chế đúng, không phải nợ signature.

## D-039 - Assembly emit resolution mang sourceType

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (bổ sung D-036/D-038)
- **Bối cảnh:** các lát cắt trước mang `sourceType` qua storage/binder nhưng assembly emit vẫn resolve kiểu bằng text tại event params, component/tuple properties và alias refs.
- **Quyết định:** mọi resolution ở assembly emit đi qua `typeIDOfSource(sourceType)`: node đã parse quyết định collection/entity, scoped `namedTypeID` quyết định tên định danh, derived shape vẫn key theo spelling đã chuẩn hóa. Text-only entry point `typeIDOf(text)` chỉ còn là wrapper cho site không có node.
- **Hệ quả:** một cơ chế resolution cho cả graph và assembly; thêm loại mới cần mở rộng `typeIDOfSource` một chỗ. Phần còn lại của A-06 là các site suy diễn từ spelling tổng hợp (derived key, alias leaf đã bind) — không phải fallback đoán mò.

## D-040 - baseTypeIDOf scoped-only; structural spelling qua typeIDOfSource

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (bổ sung D-039)
- **Bối cảnh:** nhánh `entity<>/List<>/Map<>` dạng text trong `baseTypeIDOf` là đường suy đoán thứ hai tách khỏi `typeIDOfSource` mang node.
- **Quyết định:** (1) Structural spelling chỉ được xử lý trong `typeIDOfSource` (node trước, spelling dữ-liệu-đã-bind sau). (2) `baseTypeIDOf` thu hẹp thành scoped `namedTypeID` + bare fallback site-less + unresolved, với một call site duy nhất. (3) Derived parts và storage resolver đi qua `typeIDOfSource`.
- **Hệ quả:** thêm hình dạng kiểu mới sửa một chỗ; bare fallback site-less còn lại phục vụ witness/manifest không file với spelling đã bind — xóa hẳn cần mang file/site vào các context đó, đợt riêng.

## D-041 - Xóa bare fallback site-less khi mọi emitCtx đã mang site

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (hoàn tất phần fallback của D-040)
- **Bối cảnh:** manifest/witness loops đã gán `emit.file` theo từng file; fallback tên trần chỉ còn cứu test tổng hợp thiếu `idx`.
- **Quyết định:** mang `idx` vào test tổng hợp và xóa khối bare fallback trong `baseTypeIDOf`; resolution không site thì unresolved thay vì đoán theo name-index toàn cục.
- **Hệ quả:** một cơ chế resolution duy nhất (scoped) cho graph và assembly; collection intrinsic native vẫn là bảng tên đối chiếu mirror như D-038 đã ghi nhận.

## D-042 - Collection intrinsic theo chữ ký khi có decl nguồn, native thì theo mirror

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (bổ sung D-038)
- **Bối cảnh:** `ListGetElement/ListSetElement/MapGetValue/SetElement` không có decl trong bất kỳ `.fcc` nào của release OB56 (chỉ có trong `BuiltinSymbol.json`), nên không tồn tại chữ ký nguồn để resolve; các intrinsic có decl nguồn thì có thể và nên kiểm chứng theo chữ ký.
- **Quyết định:** (1) Có decl nguồn: resolve theo chữ ký (số tham số, receiver erased, ID khớp mirror), lệch thì fail-closed. (2) Native mirror-only: dùng entry mirror đã pin + `validateIntrinsics` đối chiếu mỗi lần nạp. Đây là ngoại lệ có bằng chứng, không phải nợ signature.
- **Hệ quả:** đường collection không còn tra bảng tên mù quáng khi nguồn có chữ ký; phần thu hẹp còn lại duy nhất là chính ngoại lệ native này, chờ phê duyệt tường minh của người dùng để đóng D-031.

## D-043 - Chữ ký collection native suy từ binary stock

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (thay thế cách xử lý ngoại lệ native ở D-042 theo lựa chọn đào sâu của người dùng)
- **Bối cảnh:** người dùng không phê duyệt thu hẹp D-031/D-038 cho native collection APIs mà yêu cầu truy vết stock; các `*HeaderDecl` constructor trong binary dựng sẵn toàn bộ chữ ký (loại tham số, return) của từng intrinsic.
- **Quyết định:** chữ ký native được suy từ pseudocode của các constructor đó và mã hóa thành dữ liệu trong `collectionABI` (clean-room: chỉ hành vi, không copy decompile vào production); mọi resolve/validate đều đối chiếu chữ ký này, lệch thì fail-closed. Constructor của Map read chưa định vị trực tiếp trong binary — chữ ký read của Map là suy luận đối xứng có parity kiểm chứng, ghi rõ giới hạn này thay vì khẳng định quá mức.
- **Hệ quả:** bảng collection không còn là bảng tên vô căn cứ: từng mục truy được tới địa chỉ hàm stock; ngoại lệ native chuyển từ “chấp nhận” sang “đã dẫn xuất từ binary”, chỉ còn Map-read constructor cần xác minh trực tiếp ở đợt REA sau.

## D-044 - Map read chữ ký đã xác minh trực tiếp từ constructor

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (đóng giới hạn còn lại của D-043)
- **Bối cảnh:** D-043 ghi Map-read là suy luận đối xứng vì chưa tìm thấy constructor theo tên `MapGetValue`; tên thật trong binary là `MapGetElementHeaderDecl 0x835560`.
- **Quyết định:** giữ nguyên chữ ký Map read trong `collectionABI` — nay có bằng chứng trực tiếp (args=2, receiver Map node +0x160, key/return object node +0x70); ghi nhận errata cho E-035/D-043.
- **Hệ quả:** cả bốn chữ ký collection native đều truy được tới constructor stock đã decompile; không còn mục suy luận đối xứng trong bảng này.

## D-045 - Derived func intern on-demand và witness assembly-field

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted
- **Bối cảnh:** func-typed fields/params/locals ở stock mang derived func ID (không khai báo), candidate dùng FuncPoint carrier nên lệch assembly; bind witness theo vị trí từng gây lệch graph do carrier dùng chung bị bind thành một class cụ thể.
- **Quyết định:** (1) typeIDOfSource intern class on-demand trong symbol phase (miss sau freeze mới fallback FuncPoint). (2) Pre-intern tuple/component func fields trước freeze ở cả manifest và witness replay. (3) Comparator bind assembly field func IDs theo cùng class key, khớp theo tên field trong owner. (4) Bump producer r6->r7 + golden identity.
- **Hệ quả:** StealAPet equal toàn bộ; witness không còn độc ID carrier dùng chung vì emitter không phát carrier cho func types đã intern được.

## D-046 - S3: graph-local type IDs dùng binding semantic (Option B) cho parity

- **Ngày** - 2026-12-18
- **Trạng thái** - Accepted (dựa trên R-01/E-040)
- **Bối cảnh:** R-01 cho thấy entity/graph-local type IDs được cấp bởi compiler/context/type-tree define path (vtable +0x20 trong GetEntityTypeNodeWithComponent; GetAlias/_MergeAlias global counter `DAT_00f384c8+1`) theo order-state compile. Candidate dùng derived hash IDs.
- **Quyết định:** Chọn **Option B** cho lớp graph-local type IDs chưa có tên assembly ổn định: không tái hiện global counter stock; thay vào đó bind semantic bằng khóa nguồn ổn định (ví dụ DefLocalVar: scope function/rule + source declaration position string). Áp dụng generic, không special-case graph/name/id.
- **Hệ quả:** parity canonical xanh khi khóa semantic đủ. S1 phải tiếp tục đưa khóa này vào BindingKey chung (emitter+oracle) và mở rộng cho các site graph-local type ID khác nếu xuất hiện. Option A chỉ xem lại nếu gặp case OB56 từ chối metadata/binding không đủ.

## D-047 - Tách package theo stage trong cùng module compiler, khóa DAG bằng guard test

- **Ngày** - 2026-12-22
- **Trạng thái** - Accepted (bổ sung D-002/D-013; không đổi boundary ngoài `compiler/`)
- **Bối cảnh:** `internal/compiler` phình thành một god package (81 file `.go`, gồm cả parser lồng bên trong) dùng chung namespace; mọi thay đổi đều biên dịch và kiểm tra cùng một cục, coupling ẩn qua các type dùng chung (`Decl`/`FileIndex`, `emitCtx`, binding) khó truy vết khi mở rộng.
- **Quyết định:** (1) Tách theo stage của pipeline trong cùng module `craftland/compiler` — không thêm `go.mod` riêng cho từng concern: `parser → syntax → ir → bind → alloc → emit`, `incremental` bọc L1/L2 ở biên dữ liệu pre-ID, `pipeline`/`Backend` là composition root. (2) Concern ngang không thành package nghiệp vụ riêng: `parallel` là leaf thuần không mang type compiler, cấp phát ID thuộc stage `alloc`, L3 giữ ở `compiler/cache` public. (3) Import DAG khóa bằng `TestRepoGuardsImportDAG` dạng allowlist theo package: thêm cạnh import mới phải sửa allowlist kèm ADR. (4) Migration theo lối strangler: di chuyển cơ học từng package coupling thấp → cao, không đổi behavior, `verify` + parity xanh sau mỗi bước. Bước đã làm: `parallel` → `internal/parallel` (`ForContext`), `parser` → `internal/parser` (`antlr`/`gen`/`lexer` chỉ đổi import path, không đổi nội dung generated).
- **Hệ quả:** compile/test từng stage độc lập, cycle bị compiler chặn thay vì kỷ luật tay; `internal/compiler` thu hẹp dần thành pipeline. Chi phí: trong thời gian chuyển đổi phải giữ allowlist và import path nhất quán; các đợt `syntax`/`ir`/`bind`/`alloc`/`emit`/`incremental` còn lại làm sau, mỗi đợt một PR cơ học.

## D-048 - Đợt V2 duy nhất: phá tự do trừ bề mặt khớp stock, đóng băng tính năng trong đợt

- **Ngày** - 2026-12-22
- **Trạng thái** - Accepted (sửa nhịp thực thi của D-047; mục tiêu zone/DAG của D-047 giữ nguyên)
- **Bối cảnh:** repo chưa có user, chưa có release hay cache ngoài máy dev phải giữ tương thích, nên thuế tương thích cộng dồn (đường legacy song song, dual-version) không mua được gì. Ngược lại strangler vô hạn dễ dừng ở trạng thái nửa vời, còn một commit/PR big-bang duy nhất không review được và không truy được nguyên nhân khi parity đỏ.
- **Quyết định:** (1) Một đợt V2 là một lần landing: bump `GeneratorVersion` đúng một lần ở slice cuối (V2-6), không dual-version, không dual-reader, không migration cache. Bên trong đợt, thi công theo slice V2-1 (`syntax`) → V2-2 (carrier registry) → V2-3 (`ir`/`bind`/`alloc`) → V2-4 (`emit`/`pipeline`) → V2-5 (`incremental`) → V2-6 (landing), mỗi slice commit riêng với cổng `verify` + parity riêng. (2) Phá tự do mọi hợp đồng nội bộ và bề mặt trong repo, **trừ**: layout bundle/wire mà Studio đọc (`SchemaVersion ob56-wire-1`, schema `compwire` khớp stock) và giá trị ID/ngữ nghĩa dialect OB56 đã pin theo mirror — đổi ở đó là mất parity với stock, không phải vấn đề tương thích user. (3) Đóng băng tính năng trong đợt: thay đổi tính năng chờ landing hoặc đi kèm commit refactor tách riêng trong đúng slice của nó. (4) Rollback: trước landing revert theo slice, sau landing revert cả đợt; allowlist DAG của D-047 cập nhật theo từng slice và khoá lại ở landing.
- **Hệ quả:** đợt V2 có một điểm rơi version duy nhất và không để lại đường legacy; chi phí là một giai đoạn đóng băng tính năng — bù lại mọi slice đều có cổng parity riêng để lỗi bị khoanh vùng trong slice gây ra.

## D-049 - Typed AST hybrid: lõi Node + Kind, wrapper có kiểu cho rule nóng

- **Ngày** - 2026-12-22
- **Trạng thái** - Accepted (chi tiết hoá D-047 cho lát syntax; bằng chứng từ `.agents/plan/TYPED-AST-INVENTORY.md`)
- **Bối cảnh:** `gnode` trộn rule node và terminal node, so khớp bằng chuỗi `Rule`, đường fallback suy tên rule từ `reflect`, `TokType` trần (60/70) và truy cập con theo vị trí rải khắp 28 file production — đây là coupling lớn nhất của lõi. Grammar có 124 rule tương ứng đúng 124 context generated.
- **Quyết định:** (1) Package `internal/syntax` sở hữu `Node{Kind, Tok, TokKind, Channel, Line, Col, Children}` với `Kind` là enum theo rule index của grammar và `TokKind` là hằng có tên thay `TokType` trần; nguồn `Kind` duy nhất là `GetRuleIndex()`, xoá hẳn fallback `reflect`. (2) Guard test đối chiếu bảng `Kind` với `parser.RuleNames()` (số lượng + thứ tự) để thêm rule vào grammar mà quên khai báo thì fail ngay. (3) Wrapper view có kiểu cho các rule nóng/dễ sai — `Expression` (selector/call/cast/index hiện đang đếm con), `QualifiedIdent`, `DomainType`, nhóm statement và header — với accessor có tên; rule còn lại dùng lõi `Node` + `Kind`. (4) Builder mới giữ nguyên token stream kênh 0 và toàn bộ token kênh khác trong `Children` để `hashNode` và cache codec tương đương; cổng qua slice gồm test tương đương builder mới với `dumpTree` trên corpus trước khi chuyển consumer. (5) Shape JSON của `Decl`/`Member`/`Param`/`FileIndex` giữ nguyên; các trường `*gnode` chưa export được thay bằng node có kiểu.
- **Hệ quả:** hết so khớp chuỗi rule và fallback tên; thêm rule vào grammar chỉ sửa một bảng enum + guard. Chi phí: wrapper cho rule nóng phải bảo trì khi grammar đổi — chấp nhận vì đó là các rule có consumer thật, không sinh wrapper cho cả 124 rule.

## D-050 - Carrier descriptor registry thay các switch carrier stringly-typed

- **Ngày** - 2026-12-22
- **Trạng thái** - Accepted (thay cách cài đặt của D-021/D-022, giữ nguyên ngữ nghĩa)
- **Bối cảnh:** tri thức carrier đang rải và so bằng chuỗi trần ở nhiều nơi: `scalarDefault`, `scalarZeroLiteral` (bool/string/Color/Vector2/Vector3/Quaternion), `enumLiteralCarrier` (kèm ràng buộc int32 riêng của OB56), `enumBaseName` (ngoại lệ int/string), `enumValues`, `runtimeCastTarget` (list cứng gồm LocString/Type), và `emit_lower` so thẳng `"int64"`. Thêm một carrier mới (như đã xảy ra với bool/string/Color bên cạnh int) phải sửa từng switch và dễ sót đúng một chỗ.
- **Quyết định:** (1) Zone type-model trong `bind` (slice V2-2) sở hữu `CarrierRegistry`: mỗi carrier là một descriptor gồm `CarrierID`, zero literal, bộ phân tích literal-kind, và ràng buộc riêng theo dialect (ví dụ khoảng int32 của OB56). (2) Mọi nơi đọc carrier đi qua registry; tên carrier dạng chuỗi chỉ còn xuất hiện trong dữ liệu descriptor đã pin. (3) Descriptor đối chiếu bảng scalar đã pin của mirror OB56 (kế thừa tinh thần D-033): carrier lạ hoặc lệch mirror thì fail-closed unresolved như hành vi hiện tại. (4) Ngữ nghĩa giữ nguyên: enum không suy được carrier chung vẫn invalid (D-021), `nil as T` vẫn dùng zero của chuỗi carrier (D-022); `enumBaseName`/`enumValues` dùng registry thay ngoại lệ int/string rải rác.
- **Hệ quả:** thêm carrier cho dialect tương lai là thêm một descriptor + test parity mục tiêu trong một zone, không đụng các switch rải rác; đổi một carrier sửa đúng một descriptor.

## D-051 - Audit bề mặt contract cho landing V2-6

- **Ngày** - 2026-12-22
- **Trạng thái** - Accepted (audit phục vụ D-048; slice landing V2-6)
- **Bối cảnh:** rà soát bề mặt `compiler/contract` + `compiler/backend` và consumer thật (backend/cache/snapshot/validate/internal compiler, wrapper; `tools` chỉ qua subprocess). Bề mặt contract đã hẹp và đúng ngữ nghĩa (9 type + `CompilerBackend` + nhóm helper identity/proof, leaf stdlib-only). Điểm xấu nhất: `ParityRequest`/`ParityReport`/`ParitySourceIndex` định nghĩa trong `internal/compiler/parity_compare.go` rồi được `backend` alias re-export — lõi rò qua bề mặt ngoài.
- **Quyết định:** (1) Giữ hình dạng chính (`PreparedInputs`, `BundleIdentity`, `VerifiedBundle`, `Proof`, `CompileOptions`, `CompilerBackend`) — các trường identity trùng lặp kể cả `Seed`/`EffectiveSeed` là payload content-addressing, không phải dư thừa, không gộp trong đợt này. (2) Tại landing bump `GeneratorVersion` một lần (`0.1.0-r7` → bản V2) kèm regen golden có bằng chứng; `SchemaVersion` giữ `ob56-wire-1`, `ValidatorVersion` chỉ bump nếu validator thật sự đổi hành vi. (3) Chuyển parity types về zone `backend` cùng `CompareOutputs` từ V2-4, `backend` hết alias sang `internal/compiler`. (4) Đổi tên `CompileOptions.ParseCacheDir` → `CacheDir` cho đúng phạm vi cache máy-cục-bộ L1+L2, đổi đồng bộ wrapper/fcbackend nhờ compile bắt hết trong monorepo. (5) Mô hình interface của wrapper (fake backend trong test) giữ nguyên.
- **Hệ quả:** bề mặt ngoài sau V2 vẫn là một điểm đổi duy nhất cho mọi consumer trong repo, và đổi nó sau này chỉ tốn công bằng chứng (golden/parity) chứ không tốn công tương thích — vì không còn user pin version cũ.

## D-052 - Landing V2-6 đã thực thi (bump version một lần + CacheDir)

- **Ngày** - 2026-12-22
- **Trạng thái** - Accepted (thực thi D-048/D-051; đóng đợt V2)
- **Bối cảnh:** V2-1 → V2-5 đã chuyển toàn bộ zone khỏi god package; chỉ còn landing: bump `GeneratorVersion`, đổi tên `ParseCacheDir` → `CacheDir`, regen golden.
- **Quyết định:** (1) `GeneratorVersion` `0.1.0-r7` → `0.2.0-v2` đúng một lần ở `compiler/contract`; `SchemaVersion` giữ `ob56-wire-1`, `ValidatorVersion` giữ `r1`. (2) Golden regen bằng chính test golden (`TestGoldenMiniSynthetic`/`TestHermeticGoldenMini`): diff chỉ gồm `key` + `producerVersion` — mọi file digest trong proof không đổi, tức wire/dialect không đổi, chỉ identity đổi theo version. (3) `CompileOptions.ParseCacheDir` → `CacheDir` trên toàn monorepo (compiler, wrapper, backend tests); không còn tham chiếu trong code (doc lịch sử giữ tên cũ).
- **Hệ quả:** mọi bundle/identity mới dùng `0.2.0-v2`; L3 cache cũ theo version cũ tự nhiên không khớp key (không cần migration vì không có user/cache phải giữ). Đợt V2 hoàn tất; bước tiếp theo ngoài đợt là T3/P5/P6 như README đã ghi.

## D-053 - Lock bằng OS advisory try-lock; L3 Get/Put lock-free

- **Ngày** - 2026-12-23
- **Trạng thái** - Accepted (thay cơ chế lock file heartbeat/token của wrapper và entry lock blocking của L3)
- **Bối cảnh:** kill compiler giữa compile để lại project lock file (file-existence + heartbeat) mà run sau phải chờ reclaim theo mtime/PID — cảm giác kẹt vĩnh viễn, chỉ xoá cả thư mục cache mới chạy lại; đồng thời L3 entry lock (`LockFileEx` không timeout) là đường treo vô hạn thật sự khi holder còn sống.
- **Quyết định:** (1) Thêm leaf `internal/filelock`: OS advisory lock non-blocking (`LockFileEx` FAIL_IMMEDIATELY trên Windows, `flock LOCK_NB` trên Unix), lock file persistent không bao giờ xoá, kernel tự release khi holder chết. (2) Project lock dùng filelock giữ handle suốt compile; xoá heartbeat/token/pidAlive/stale-reclaim và `Config.LockStaleAfter`; pid trong lock file chỉ để chẩn đoán timeout (ghi từ offset 1 vì Windows không đọc được byte đang khoá). Deadline chờ 10 phút giữ nguyên như tripwire. (3) L3 Get/Put bỏ entry lock: entry đã publish bất biến nên reader lock-free; Put publish bằng rename + recheck tại commit (retry vài lần, thua race với entry hợp lệ cùng identity coi như thành công); xoá entry corrupt có guard mtime để reader chậm không xoá nhầm entry vừa được thay. (4) Maintenance (Clean/Prune) giữ stripe lock nhưng dạng try-lock: bận thì skip entry, không block behind compile. (5) `Clean` sweep staging/temp mồ côi của writer bị kill khi cũ hơn 1 giờ.
- **Hệ quả:** đúng đắn của cache đến từ atomic publish + verify thay vì lock; mọi đường cache đều bounded và degrade thành miss/rebuild thay vì treo. Đánh đổi: hai writer cùng identity đua nhau có thể lãng phí một lần stage thừa; reader đua với maintenance có thể nhận miss giả và tính lại. Chưa xử lý holder sống-mà-treo (heartbeat theo tiến độ + fencing trước commit) — để dành khi có bằng chứng orphan process thật.

## D-055 - Clean-room compiler-v2 trên branch feat/compiler-v2; archive cây compiler2

- **Ngày:** 2026-12-26
- **Trạng thái:** Accepted
- **Bối cảnh:** `main` có V1 `compiler/` chạy đúng (corpus 28, PVZ 325/325, fish-it 524/526); nhánh `feat/compiler-v2` cũ chứa `compiler2/` (31k LOC) nhưng thiếu vỏ production (cmd inert, không L1/L2/L3, studiowrap, Session, validator) và có nhiều pocked chưa có evidence. Chủ repo muốn xây lại từ đầu, tự viết test/core/test-data, không kế thừa representation của `compiler2`.
- **Quyết định:** (1) Đổi tên nhánh cũ thành `archived/compiler2-2026-12` (chỉ lưu trữ); `feat/compiler-v2` tạo mới từ `main` cho đợt clean-room. (2) Xây `compiler-v2/` (module `craftland/compiler-v2`) từ nền trắng, **không copy code từ `compiler2/` archived**; V1 `compiler/` đóng băng tính năng, chạy song song làm baseline/fallback tới cutover. (3) Hợp đồng typed, cấm `map[string][]any`, CST/diag chuỗi, env/IO trong core; single-read + Generation bất biến + cache có quota ngay từ thiết kế. (4) Nợ hoãn (fixed ID...) nằm trong policy tập trung + `.agents/memory/DEBT.md` kèm test khóa. (5) REA/Ghidra 60 phút là leo thang bắt buộc khi probe bế tắc, không ép mọi lúc.
- **Hệ quả:** một cây code mới sạch, V1 luôn có sẵn để đối chứng; không dual-path bên trong `compiler-v2`; cutover xoá V1 chỉ sau parity + perf + slot trial (MASTER-PLAN-V2.md). Lưu ý: nhánh archived từng có D-054 riêng với nghĩa khác — không nhầm khi merge lịch sử.

## D-056 - `AGENTS.md` gốc + reference index machine-readable

- **Ngày:** 2026-12-26
- **Trạng thái:** Accepted
- **Bối cảnh:** `main` không có `AGENTS.md` root; `.agents/` có 26 file plan chồng chéo 3 hướng; AI phải mò đường dẫn máy thật (Studio, compiler, BuiltinSymbol, project, fc-format, extension) và nhiều pin đã lệch.
- **Quyết định:** (1) Tạo `AGENTS.md` root là entry point duy nhất: luật + thứ tự đọc + bảng reference tuyệt đối. (2) `docs/REFERENCE-INDEX.json` là nguồn sự thật machine-readable, `.agents/REFERENCES.md` là bản prose; mọi path read-only trừ `cache.root`; drift phải báo + cập nhật có bằng chứng. (3) `.agents/` chỉ giữ trạng thái sống/quyết định/nợ/bằng chứng; `docs/` giữ spec WHY/HOW ổn định; plan cũ dọn vào `archived/`.
- **Hệ quả:** không còn đoán path/hash; `crafttool doctor` (Phase 1) kiểm registry ngay khi bootstrap.

## D-057 - Cache có quota gộp, tự prune, không touch-on-hit, không fsync rebuildable

- **Ngày:** 2026-12-26
- **Trạng thái:** Accepted
- **Bối cảnh:** Đo thực tế `cache.root` = 1.8 GB / 23.774 file; `v2/l3` 636 MB + `v2/inc/_graphs` 629 MB không eviction, cộng 448 MB rác layout cũ; `Store.Prune` 0 call site tự động; `restoreEntry` gọi `os.Chtimes` mỗi hit; `Put` fsync mọi file rebuildable; logs append-only.
- **Quyết định:** (1) `CachePolicy` typed duy nhất (quota gộp L1+L2+L3+logs, MaxAge, RecentUseGrace, MinFreeDisk, LogMaxBytes/Files, PruneAsync) + một `Maintainer` quét mọi lớp. (2) Auto-prune bất đồng bộ sau `Put`, try-lock như D-053, không block compile. (3) Bỏ `Chtimes` trên hit, bỏ `fsync` trên cache rebuildable (giữ fsync output Studio), rotate log, xoá sạch namespace đời cũ khi bump version. (4) Dọn một lần legacy `bundles/` + `l1/` sau guard xác nhận layout `v2` active. (5) Áp dụng Phase 0.5 cho V1 để cầm máu và thiết kế sẵn cho `compiler-v2` Phase 6.
- **Hệ quả:** cache bounded có số đo trước/sau; không còn phụ thuộc người nhớ chạy `crafttool cache prune`.

## D-058 - Chốt baseline trước khi viết code v2

- **Ngày:** 2026-12-26
- **Trạng thái:** Accepted
- **Bối cảnh:** Cần số thật làm ngưỡng chặn regression >5% cho mọi phase rewrite.
- **Quyết định:** Ghi baseline E-052 (hermetic, pinned 1.14.0, parity mini/PVZ, cache 1.8 GB, lỗi path corpus, drift 1.14.1) vào `.agents/memory/EVIDENCE.md` trước khi tạo `compiler-v2/`; mọi benchmark sau so với bảng này trên cùng máy (AMD Ryzen 7 8745H, Go 1.27.5).
- **Hệ quả:** tối ưu nào không có số trước/sau không được tính là tối ưu.

## D-059 - Luật spec-first cho frontend: trích GRAMMAR.md + *.g4 + matrix trước khi code

- **Ngày:** 2026-12-26
- **Trạng thái:** Accepted (sửa lỗi quy trình Phase 3)
- **Bối cảnh:** Chủ repo cập nhật `project.fc-format/docs/GRAMMAR.md` (1066 dòng, single source of truth: token vocabulary, 124 rule, precedence, §11 ambiguity resolutions). Trong khi đó mình đã viết plan `PHASE-3-FRONTEND.md` quá sơ, nhảy vào code parser và rơi vào vòng test→vá với 48 `.fcc`/PVZ; một lỗi lookahead sinh hàng trăm diagnostic dây chuyền. Đây là vi phạm tinh thần "plan kĩ càng mọi thứ rồi mới code" của `AGENTS.md`.
- **Quyết định:** (1) WIP Phase 3 dọn về `03a7b20`, bản sao lưu `Temp/opencode/phase3-wip-2026-12-26`; `PHASE-3-FRONTEND.md` thay bằng bộ `PHASE-3.0-GRAMMAR-SPEC.md` → `PHASE-3.1-ORACLE-MATRIX.md` → `PHASE-3.2-IMPLEMENT.md`. (2) **Luật spec-first:** trước khi viết lexer/parser/bind phải có `G-xxx` decision table trích từ `GRAMMAR.md` + `compiler/internal/parser/grammar/*.g4` + token survey, và `matrix.json` expected accept/reject + rule inventory từ oracle test-only (`lab/`). (3) Cấm dùng corpus làm debugger; rule chưa cài → `DiagUnsupportedFeature` kèm số rule + `DEBT-007`. (4) Mọi phase bắt buộc coverage ≥95% + `-race`. (5) Chiến lược OB56: **phát triển/cải thiện từ V1 + GRAMMAR.md (OB55-based) trước**, mới dùng oracle/REA để tìm delta OB56 sau — không làm ngược lại.
- **Hệ quả:** `AGENTS.md`, `MASTER-PLAN-V2.md`, `.agents/REFERENCES.md`, `docs/REFERENCE-INDEX.json` được cập nhật để AI luôn thấy authority path; không lặp lại vòng vá grammar.

## D-060 - Tạm dừng fix Phase 1–2, lập backlog hardening có gate trước Phase 4

- **Ngày:** 2026-12-26
- **Trạng thái:** Accepted (chỉ lập plan, chưa sửa code theo yêu cầu chủ repo)
- **Bối cảnh:** Deep audit Phase 1–2 (E-056) phát hiện P0 hồi quy semantic EditorGen digest, P1 Config đụng IO/dialect O(n)+placeholder/source namespace/contract/resolve/coverage <95%.
- **Quyết định:** (1) Không đụng code fix trong bước này; viết `.agents/plan/PHASE-1.2-HARDENING.md` (tasks 1.2.1–1.2.5) + `DEBT-008..011`. (2) Phase 1.2 chạy **trước** Phase 3.2 và Phase 4; riêng 1.2.4 (semantic digest) là điều kiện chặn. (3) Mọi thay đổi pin/encoding phải có ADR mới (DEBT-010).
- **Hệ quả:** Tree sạch tại `03a7b20`, mọi việc còn lại nằm trong plan/DEBT để thực thi có kiểm soát.

## D-061 - Libraries pin theo canonical encoding của compiler-v2

- **Ngày:** 2026-12-26
- **Trạng thái:** Accepted
- **Bối cảnh:** V1 pin `Libraries = d2074b18...` tính từ JSON-map của registry; `compiler-v2` dùng canonical binary encoding length-prefixed `(path, digest, size)` cho 48 `.fcc` stock 1.14.0 → `a9cb8c43da710305a161a86eb9ad2c5d8aea91da2ddbf90152a904a48c2fda74` (E-055). Đây là định nghĩa pin mới, không phải drift.
- **Quyết định:** Giữ pin `a9cb8c43...` trong `compiler-v2/dialect/data/profiles.json` kèm provenance; **không** so sánh trực tiếp `Generation.LibrariesHash` với `contract.PreparedInputs.LibrariesHash` của V1 hay golden V1. Compiler/Mirror/MetaTypeMap vẫn khớp pin reviewed 1.14.0.
- **Hệ quả:** mọi đối chiếu giữa V1 và v2 phải đi qua canonical wire/output parity, không qua giá trị hash libraries; đóng DEBT-010.

## D-062 - Gate test Phase 1.2: core + edge + chống false positive, không ép % coverage

- **Ngày:** 2026-12-26
- **Trạng thái:** Accepted (chủ repo chỉ đạo)
- **Bối cảnh:** Yêu cầu coverage ≥95%/package dễ đẩy việc viết test "để đạt số" thay vì test có意图; người dùng quan tâm các case dễ phá và dễ false positive hơn.
- **Quyết định:** Bỏ gate bắt buộc ≥95% trong `PHASE-1.2-HARDENING.md`, `MASTER-PLAN-V2.md` và mọi phase sau. Thay bằng: test core + edge + false-positive có tên hành vi/invariant rõ, `-race`, parity/bench có số trước-sau. Phase 1.2 đã thi công theo gate này.
- **Hệ quả:** không đo coverage làm điều kiện pass; vẫn có thể chạy `go test -cover` để tham khảo.

## D-063 - Chốt Hướng 2 (explicit hand-written rule-per-function) sau deep audit + ưu tiên IDA 9.5

- **Ngày:** 2026-12-26
- **Trạng thái:** Accepted (sửa định hướng so với D-058/E-058 Option A)
- **Bối cảnh:** Deep audit toàn bộ V1 (74.928 dòng / 376 file), nhánh `origin/feat/compiler-v2-reboot` (11.005 dòng / 87 file), authority `GRAMMAR.md` + `.g4` + `G-001..G-088` + matrix 379/379, và 10 reboot facts bằng IDA 9.5 (`idalib`) + 2 truy vấn Ghidra hẹp (`.agents/memory/FACTS-REBOOT-AUDIT.md`). Reboot chứng minh diff-driven hook/bridge dẫn tới ~30 commit vá cục bộ và copy trực tiếp V1 (`symalloc`, `stock_schema`), không clean-room; đồng thời V1 hand parser đã chứng minh rule-per-function khớp 124 rule khi có differential gate.
- **Quyết định:** (1) Chọn **Hướng 2**: explicit hand-written rule-per-function kiểu V1 (1 hàm/rule, Pratt expression, MODE1/NLSEMI, speculative retry có follow-set), **không** CST/ANTLR/Option A generic engine; giữ `G-001..G-088`, `fc.grammar.json` 124/124, `matrix-manifest.json` 379/379 làm gate cứng, ANTLR chỉ test-only. (2) Không lấy code/harness/hooks/bridge của reboot; chỉ lấy 10 fact đã adjudicate + quy tắc _diff detects, REA explains_. (3) Mọi fact ghi theo trình tự bày đủ thông tin → xét đúng/sai/không rõ → verdict `CONFIRMED/PARTIAL/UNCLEAR/REJECTED-FOR-OUR-ARCH`, kèm Evidence ID + target sha256 + limitations. (4) Ưu tiên **IDA 9.5** qua REA (`provider_id="ida"`) cho mọi phân tích binary; Ghidra chỉ khi cần `search_bytes` hoặc decompile hàm lớn.
- **Hệ quả:** phải sửa 4 mâu thuẫn tài liệu `F-GATE-002` (E-058 Option A, G-033 markdown, G-040 cast precedence, G-008 extension vs lookahead) trong plan/ADR **trước** slice code đầu tiên; bổ sung 3 fixture còn thiếu (`anonFuncDecl`, `decoratorBridgingDecl`, `funcPointModify`); không dùng stock-seq bridge vào core (giữ DEBT-001).
