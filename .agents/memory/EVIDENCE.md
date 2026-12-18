# Evidence Log

- **Ngày mở:** 2026-12-17
- **Quy tắc:** append-only; mỗi mục gồm ngày, mục tiêu, môi trường/SHA, lệnh, kết quả/tóm tắt, kết luận, fixture/ADR liên quan. Log/artifact lớn lưu ngoài Git ở `evidence/` và chỉ trích đường dẫn.

## E-001 — Bootstrap repo mới

- **Ngày:** 2026-12-17
- **Môi trường:** Windows; Go 1.27.5; Node 24.22.3; npm 12.0.2; Git 2.52.0.
- **Lệnh:** `npm install --no-audit --no-fund`; `go run ./tools/cmd/crafttool bootstrap|doctor|verify`.
- **Kết quả (2026-12-17):**
  - `npm install`: thêm 1 package (prettier 3.10.3), lockfile `package-lock.json` đã tạo.
  - `bootstrap`: OK, Go workspace modules `compiler, tools`.
  - `verify`: OK — gofmt sạch; `go vet ./...` + `go test ./...` cho `compiler` (`internal/contract`, no test files) và `tools` (`internal/crafttool` test PASS ~0.8s); prettier check all matched.
  - `doctor`: OK — Go 1.27.5, Node v24.22.3, npm 12.0.2, git 2.52.0, đủ file bắt buộc.
- **Kết luận:** repo bootstrap sẵn sàng cho R1; `crafttool verify` là gate T1 ban đầu. Log chi tiết nằm trong phiên làm việc, không cần lưu ngoài Git.

## E-002 — Tham chiếu oracle stock OB56 (từ repo cũ)

- **Ngày:** 2026-12-17 (kế thừa phân tích repo cũ)
- **Oracle:** `fccompile_external_OB56.exe`, SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c`, version 1.14.0, Go 1.21.13, PE x86-64, `trimpath=true`.
- **Evidence cũ:** REA `inspect_go_binary` `ev_fafc9391d6f127812bb8a48934f326a785dd5decd072cb56adc42c42e0ae2876`; `inspect_pe_imports` `ev_f973473452a0309a2b1de76debd4ee0528a32922c82a868cc885ec1f2ad982f6`; pclntab 24.754 function.
- **Kết luận:** binary đơn luồng, không có flag parallel/incremental/cache; wrapper cũ phải bù trừ bằng merge/remap; emitter mới cần tự sở hữu parallelism/incremental/cache.
- **Ghi chú REA:** Ghidra 12.1.4 startup lần đầu chậm/timeout; lần sau ưu tiên static REA + pclntab + JS oracle trước, tăng startup timeout khi cần decompile.

## E-003 — R1 compiler core: implicit enum offline + cổng kiểm chứng

- **Ngày:** 2026-12-17
- **Môi trường:** Windows; Go 1.27.5; Node 24.22.3; npm 12.0.2; Git 2.52.0. Oracle OB56 `fccompile_external_OB56.exe` SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c` (1.14.0); libraries `d2074b18…`, mirror `655e0099…`; EditorGen PVZ thật (stable `stable:549f353e…`, volatile `generation:4f53cda1…`, seed 100017).
- **Mục tiêu:** đạt gate R1 — vertical slice compiler core, dialect implicit enum dữ liệu offline, validator độc lập, determinism và parity canonical với stock.
- **Thu thập enum offline:** chạy stock trên project tạm `ElementWitness.fcg` (`var witness0 VFXType = VFXType.FrozenGrenade`, `witness1 VFXType.Thunder`); giải mã Graph thấy operand string lần lượt `UGC_T_37_WZY_WS_VFX4`, `WS_VFX_THUNDER`, storage type ID `380` (EffectID). Ghi vào `compiler/internal/dialect/profiles.json` (`ImplicitEnumValues`) và fixture `compiler/testdata/fixtures/enums/Assets/Enums.fcg`; runtime emitter không spawn stock.
- **Lệnh:**
  - `go run ./tools/cmd/crafttool verify`
  - `go test ./compiler/internal/compiler -run 'TestCompileMiniEndToEnd|TestCompileDeterministicAcrossWorkers|TestGoldenMiniSynthetic|TestCompileImplicitEnumsFixture|TestMissingImplicitEnumFailsClosed|TestParityMiniWithStock|TestParityImplicitEnumsWithStock|TestRejectParityInvalidWithStock|TestNoStockSpawnInProductionSources|TestRepoGuardsStdlibAndSingleCodec' -count=1 -v`
  - `go test ./compiler/internal/validate -count=1 -v`
  - `go test -race ./compiler/internal/compiler -run TestCompileDeterministicAcrossWorkers -count=1`
  - fuzz smoke: `FuzzCompwire`, `FuzzLexerParser`, `FuzzEditorGenSymbolFingerprint` (`-fuzztime=2s`).
- **Kết quả (2026-12-17):**
  - `crafttool verify`: OK — gofmt sạch; `go vet` sạch; toàn bộ Go tests pass (`internal/compiler`, `compwire`, `contract`, `dialect`, `snapshot`, `validate`, `tools/crafttool`); prettier check pass.
  - `TestParityMiniWithStock`: pass — canonical assembly/graph, owner/PropID, dependency manifest rows khớp stock; `TestParityImplicitEnumsWithStock`: pass — `ElementEnumValueIDs["29"] = ["UGC_T_37_WZY_WS_VFX4","WS_VFX_THUNDER"]`, graph canonical parity; `TestRejectParityInvalidWithStock`: pass.
  - `TestCompileDeterministicAcrossWorkers`: 1/2/4/1 worker byte-identical; race detector pass.
  - Validator: positive pass; 9 negative controls (proof/identity/file/owner-PropID/event/return type/graph link/unknown wire/missing graph blob) đều bị reject; thêm 1 blob không tham chiếu bị reject.
  - Golden `compiler/testdata/golden/mini-synthetic.json` khớp; identity key `d3abdc70c4133b972dde2fb6b0ff156e9f3295c5cd712d51089131d74505605a`; proof totalBytes 2432.
  - Fuzz smoke pass: `FuzzCompwire` ~114k execs/2s, `FuzzEditorGenSymbolFingerprint` ~193k execs/2s, `FuzzLexerParser` 431 execs/2s; không panic/hang.
  - `TestMissingImplicitEnumFailsClosed` (`VFXType.Sphere` không có trong bảng) fail-closed với lỗi nêu rõ key, không spawn stock.
- **Kết luận:** R1 đạt toàn bộ gate phase; sẵn sàng commit và chuyển R2.
- **Fixture/test/ADR cập nhật:** `compiler/testdata/fixtures/enums/Assets/Enums.fcg`; `compiler/internal/dialect/profiles.json`; `compiler/testdata/golden/mini-synthetic.json`; tests R1; `E-002` (oracle); quyết định `D-006`.

## E-004 — R1.1 hardening: T1 hermetic, đầy đủ implicit enum, corpus parity, cache in-process

- **Ngày:** 2026-12-18
- **Môi trường:** Windows; Go 1.27.5; Node 24.22.3; npm 12.0.2. Oracle OB56 `3349e38d…` (1.14.0); libraries `d2074b18…`, mirror `655e0099…`; EditorGen PVZ thật (stable `549f353e…`, volatile `4f53cda1…`, seed 100017).
- **Mục tiêu:** đóng nợ R1 sau audit — T1 không skip khi thiếu Studio, tối ưu parse thư viện toolchain, mở rộng parity corpus, sửa bug validator/dialect và dọn dead code.
- **Probe enum offline:** mở rộng `ElementWitness.fcg` thành 1.325 biến `var witnessN EnumType = EnumType.Member` (13 batch function, 100 biến/batch) cho tất cả member của enum có decorator `[element ...]` trong 7 module thư viện; chạy stock một lần, giải mã Graph bằng `compwire`, lấy int/int64/string value + localType; ghi vào `ImplicitEnumValues` trong `profiles.json`. Runtime không spawn stock.
- **Lệnh:**
  - `go test ./compiler/internal/compiler -run 'TestHermetic|TestParityCorpusWithStock|TestParityMiniWithStock|TestParityImplicitEnumsWithStock|TestRejectParityInvalidWithStock' -count=1 -v`
  - `go test -race ./compiler/internal/compiler -run TestHermetic -count=1`
  - `go test ./compiler/internal/compiler -run '^$' -bench 'BenchmarkCompilePinnedToolchainMini|BenchmarkLoadBuiltinIndexPinnedCold|BenchmarkCompileHermeticMini' -benchtime=1x|5x -benchmem`
  - `go run ./tools/cmd/crafttool verify`
- **Kết quả (2026-12-18):**
  - **T1 hermetic:** `TestHermetic{CompileMini,CompileDeterministicAcrossWorkers,CompileImplicitEnums,MissingImplicitEnumFailsClosed,CompileRejectsInvalidFixture,GoldenMini,CompileDetectsSnapshotDrift,ConcurrentCompiles,BuiltinIndexCacheReuses}` pass không cần Studio; `validate` tests chạy hermetic (positive + 9 negative controls). Race pass.
  - **Corpus parity:** 19/19 fixture pass canonical parity với stock (`bindingeffects`, `bodyir`, `callaliases`, `callmodes`, `casepaths`, `collections`, `collectionwrites`, `control`, `editorresources`, `generation`, `graphbody`, `initializers`, `instances`, `links`, `modern_assembly`, `outargs`, `propertyvalues`, `tuplefields`, `vectorexpr`).
  - **Bug tìm & sửa:** validator reject sai generic declaration rỗng tên (`declare=16` List/Map) trong modern_assembly/tuplefields; validator reject sai external EditorGen graph link (`GetGlobalEntity` + `GetGraphField`) trong editorresources; parity thiếu bind event param derived types trong generation; `ModuleDepend` stock khác thứ tự nhưng canonical order-insensitive.
  - **Benchmark toolchain thật OB56 (mini project, 4 worker):**
    - Trước (không cache, cold mỗi lần): `Backend.Compile` ~428 ms, ~176 MB/op, ~2.75M allocs; `loadCallables` ~375 ms, ~131 MB/op.
    - Sau (builtin index cache in-process, warm): `Backend.Compile` ~74 ms, ~43 MB/op, ~0.48M allocs; cold parse `loadCallables` ~363 ms / ~134 MB (đo lại baseline).
    - Thử parse thư viện song song 1/2/4/8 worker: 363/270/225/203 ms nhưng allocation tăng 134→173→230→323 MB do mỗi parser ANTLR có DFA cache riêng → loại, giữ tuần tự + cache in-process; cold-start sẽ xử lý bằng cache đĩa L1 ở R2.
  - **Quan sát T2 project PVZ:** `FC_TEST_PROJECT=...\PlantsVsZombiesFCC` — stock hiện reject project tại `Client_PlantSkillFxData.fcg:58:58` (`Error_IdentifierUndefinedInDomain: PlantSkillFxData in enum EResCSV`), không phải lỗi emitter; `TestParityProjectWithStock` để env-gated chờ project state sạch.
- **Kết luận:** R1.1 đóng nợ T1/performance/coverage; sẵn sàng R2 (cache L1–L3/incremental + wrapper).
- **Bổ sung R1.2 (2026-12-18):** refactor file lớn (index/emitgraph/binding/manifest/validate), xóa driver lab + delta shadow analysis dead code, chuyển helper editorgen test ra khỏi production, thu gọn `internal/generation` bỏ wrapper legacy, truyền `context.Context` qua snapshot/index/generate với `TestHermeticCompileCanceledContext`; `go test ./compiler/... ./tools/...` pass (bao gồm 19/19 corpus parity).
- **Fixture/test/ADR cập nhật:** `compiler/testdata/toolchain/*`; `compiler/testdata/golden/mini-hermetic.json`; `compiler/testdata/corpus/*`; `compiler/internal/testenv`; `compiler/internal/dialect/profiles.json`; `compiler/internal/compiler/{api,builtin_cache,builtin_libraries,manifest,alloc,editorgen,bundle_files,parity_test,hermetic_test,benchmark_test,ast,index,paths,emit,emitgraph,emit_lower,binding,binding_calls,binding_types,dependency,compiler_contract}.go`; `compiler/internal/generation/*`; `compiler/internal/snapshot/snapshot.go`; `compiler/internal/validate/{validate,graph,resolve}.go`.

## E-005 - R2: L1/L3 cache + wrapper mỏng, concurrent/atomic/fallback

- **Ngày:** 2026-12-18
- **Môi trường:** Windows; Go 1.27.5; Node 24.22.3; npm 12.0.2. Oracle OB56 `3349e38d.` (1.14.0); toolchain thật `resources/LocalData/Utilities/UGCLanguage/release`.
- **Mục tiêu:** hiện thực R2 core - public contract/backend/cache, L1 parse cache đĩa, L3 exact bundle store, wrapper mỏng route/lock/telemetry/fallback; giữ T1/T2 xanh.
- **Lệnh:**
  - `go test ./compiler/... ./tools/... -count=1`
  - `cd wrapper; go test -race ./... -count=1`
  - `go test -race ./compiler/cache ./compiler/internal/compiler -run 'TestParseCache|TestHermeticCompileWithParseCache|TestPrune|TestConcurrentPutGet' -count=1`
  - `go test ./compiler/internal/compiler -run '^$' -bench 'BenchmarkIndexHermeticMiniNoCache|BenchmarkIndexHermeticMiniParseCacheWarm|BenchmarkCompileHermeticMini$' -benchtime=20x -benchmem`
  - `go run ./tools/cmd/crafttool verify`
  - smoke thật: build `wrapper/cmd/fcwrap`, chạy trên bản copy `compiler/testdata/fixtures/mini/Assets` với `FC_WRAPPER_STOCK=<OB56>`, `FC_CACHE_DIR=<temp>` và fixture EditorGen tạm (seed 100017); chạy Preview 2 lần, Publish 1 lần.
- **Kết quả (2026-12-18):**
  - **L1 parse cache:** `TestParseCacheOnlyReparsesChangedFile` pass - lần đầu 5 miss/5 store, lần hai 5 hit, sửa đúng `Alias.fcc` chỉ miss 1 + hit 4; đổi dialect scope miss lại 5. `TestParseCacheCorruptEntryRemovedAndRebuilt`: xóa entry hỏng rồi rebuild, lần sau 5 hit; `TestParseCacheSkipsParseErrorsAndBadEntries`: parse error không cache, trailing-data/bad digest bị reject+xóa; `TestHermeticCompileWithParseCache`: compile 2 lần giống identity/proof/output, tạo 5 entry L1.
  - **L1 benchmark (hermetic mini, 4 worker):** no cache 35.61 ms/op, 30.65 MB/op, 415k allocs; warm cache 1.34 ms/op, 130 KB/op, 1.48k allocs (~26x nhanh hơn, ~235x ít allocation). `BenchmarkCompileHermeticMini` 51.76 ms/op, 33.86 MB/op (chưa bật L1).
  - **L3 cache:** `compiler/cache` pass roundtrip, producer namespace isolation, tamper file/metadata/trailing/extra/missing/stale, reject unvalidated/producer mismatch/missing manifest/bad proof/StringCollection/path traversal/absolute path, prune oldest + protect recent entry, concurrent Put/Get; race pass.
  - **Wrapper:** `wrapper` tests pass (race pass) - argv/delegated table gồm Publish/`-c`/`-k`/`-m`/`-beta`/help/version/agent/session/elog/unknown/multi-input; Preview compile rồi cache hit + atomic output swap/stale cleanup; snapshot/compile/validation/output/symbol fallback stock với argv gốc; cache corruption rebuild + warning; lock mutual exclusion/timeout/cancel/stale reclaim/heartbeat/token-safe release; hai build đồng thời cùng project serialize, một compile một hit; lock busy trả exit 1 route error; telemetry JSONL đủ schema.
  - **Real smoke (OB56 + toolchain thật, fixture mini):** Preview lần 1 route `emitter-compile` exit 0 (6 files/2432 bytes, ~507 ms gồm `go run`); lần 2 route `emitter-cache-hit` exit 0 (6 files/2432 bytes, ~119 ms); 5 entry L1; Publish route `stock-direct` giữ nguyên exit code stock (exit 2 do fixture EditorGen tối giản thiếu field stock yêu cầu - wrapper không can thiệp).
  - **T2 corpus:** 19/19 fixture pass canonical parity với stock sau thay đổi contract/cache/wrapper (`TestParityCorpusWithStock`).
- **Kết luận:** R2 core đạt gate T1 + corpus T2; T3 Studio/PVZ và cutover chuyển R3. L2 bound HIR cache chưa bật vì chưa có bằng chứng phần bind/emit đáng tối ưu sau L1 + builtin index cache.
- **Fixture/test/ADR cập nhật:** `compiler/cache/cache.go`, `compiler/cache/cache_test.go`; `compiler/contract/{contract,hash}.go`; `compiler/backend/backend.go`; `compiler/internal/compiler/{parse_cache.go,parse_cache_test.go,index.go,api.go,repo_guard_test.go,benchmark_test.go}`; `wrapper/internal/fcwrap/{args,run,lock,output,telemetry,args_test,lock_test,run_test}.go`; `wrapper/go.mod`; `go.work`; `D-013`; `PHASE-2-CACHE-WRAPPER.md`.

## E-006 - PVZ thật chạy lại: parity T2 PASS + wrapper smoke cold/HIT/warm-edit

- **Ngày:** 2026-12-18
- **Môi trường:** Windows; Go 1.27.5; Node 24.22.3; npm 12.0.2. Stock OB56 `3349e38d.` (1.14.0); toolchain thật `resources/LocalData/Utilities/UGCLanguage/release`. PVZ `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC`, EditorGen build lại lúc `2026-12-18 00:53:20`; `EditorGenSymbol.json` SHA-256 `06DC0BEA99C78CB4ABF20F8256C0761D82FF98470E570B6D49B8CDD7BF568687`, `EditorGenLib.fcc` SHA-256 `6F5B4B5BE2D3358B65CE044A8BA0845938EDAB8BD33A3C90EE23BC6CC88EDC27`; project 322 file nguồn `.fcg/.fcc/.fcgt`, tổng 5,066,119 bytes.
- **Mục tiêu:** kiểm chứng lại parity PVZ sau khi rebuild EditorGenLib; đo wrapper thật trên quy mô PVZ (cold/HIT/warm-edit) để chốt R2 gate và ưu tiên R3.
- **Lệnh:**
  - `FC_TEST_PROJECT=...\PlantsVsZombiesFCC go test ./compiler/internal/compiler -run '^TestParityProjectWithStock$' -count=1 -v`
  - Build `wrapper/cmd/fcwrap`; stage bản copy chỉ file nguồn PVZ + EditorGen vào temp (không ghi vào project thật); chạy Preview 3 lần (cold, HIT, sửa 1 file `Client_PlantEntity.fcg` thêm newline) với `FC_WRAPPER_STOCK=<OB56>`, `FC_CACHE_DIR=<temp>`, `FC_WRAPPER_WORKERS=4`.
- **Kết quả (2026-12-18):**
  - **PVZ parity T2:** `TestParityProjectWithStock` **PASS** (110.43s), không còn lỗi stock `PlantSkillFxData`; canonical assembly/graph/manifest/binding khớp stock trên toàn project.
  - **Wrapper cold:** route `emitter-compile`, exit 0, wall 24,456 ms (elapsedMs 24,267), 323 output files / 22,237,127 bytes, tạo 322 L1 entries.
  - **Wrapper HIT:** route `emitter-cache-hit`, exit 0, wall 4,094 ms (elapsedMs 4,068), cùng identity key/323 files; L1 giữ 322 entries.
  - **Wrapper warm-edit:** sửa 1 file, route `emitter-compile`, exit 0, wall 14,169 ms (elapsedMs 14,075), L1 tăng lên 323 entries (chỉ thêm 1 entry cho file đổi).
- **Quan sát:** HIT ~4.1s còn cao so với cache hit lý tưởng (snapshot/EditorGen/toolchain hash + L1/L3 restore + ghi lại 323 files 22MB trên Windows). Đây là mục tiêu tối ưu đầu R3 (HIT fast-path), cần profile trước khi sửa; chưa tối ưu cảm tính.
- **Kết luận:** R2 gate T1/T2 (bao gồm PVZ thật) xanh sau rebuild EditorGenLib; chuyển R3: HIT fast-path, shadow/pilot/allowlist, rollback + release pin, T3 Studio/Run Game, Publish vẫn stock direct.
- **Fixture/test/ADR cập nhật:** `PHASE-2-CACHE-WRAPPER.md`; `E-005`/`D-013`; chưa đổi code production trong bước đo này.

## E-007 - Baseline R2.5: profile stage PVZ + benchmark wrapper cũ

- **Ngày:** 2026-12-18
- **Môi trường:** Windows 11; AMD Ryzen 7 8745H (8C/16T); Go 1.27.5; Node 24.22.3. Stock OB56 `3349e38d...` (1.14.0); toolchain thật `resources/LocalData/Utilities/UGCLanguage/release`; PVZ 322 source/5,066,119 bytes, output 323 file/22,237,127 bytes.
- **Mục tiêu:** đo stage compile/wrapper trên PVZ staged, so sánh wrapper cũ; chốt baseline cho R2.5.
- **Lệnh:**
  - Build `wrapper/cmd/fcwrap` với profiling; chạy PVZ staged copy (`%TEMP%/opencode/pvz-r2-smoke`) với `FC_WRAPPER_STOCK=<OB56>`, `FC_CACHE_DIR=<temp>`, `FC_WRAPPER_WORKERS=4`, `FC_COMPILER_PROFILE=1`, `FC_WRAPPER_PROFILE=1`; cold, HIT, warm-edit 1 file.
  - Build/chạy wrapper cũ: `go run ./cmd/crafttool spawn --project <PVZ thật> --mode serve --stage-dir <temp>` trên bản copy staging (source read-only), ghi shadow-v2.
- **Kết quả:**
  - **Clean-room cold:** wall 20,908 ms; loadInputs 242 ms; compile 19,753 ms: verifySnapshot 106 ms, loadEditor 97 ms, loadBuiltin 390 ms, indexWall 6,974 ms (parseIndex CPU 23,739 ms / 4 worker), generateBundle 9,442 ms (bindLower 8,209 ms tuần tự; preencode 857 ms; dependencies 145 ms), materializeFiles 1,145 ms, validate 1,569 ms, proof 21 ms; cachePut 412 ms; writeOutput 226 ms.
  - **Clean-room warm-edit 1 file:** wall 14,876 ms; compile 13,976 ms: indexWall 1,077 ms (parse cache hit 321/322; parseCacheHit CPU 3,411 ms), generateBundle 9,539 ms (bindLower 8,246 ms; preencode 901 ms), materializeFiles 1,204 ms, validate 1,620 ms; cachePut 383 ms; writeOutput 312 ms.
  - **Clean-room HIT:** lần đầu cache mới 3,740 ms (`cacheGet` 3,298 ms outlier first-read/AV; writeOutput 299 ms); các lần sau 503-602 ms (loadInputs 113-132 ms, cacheGet 76-91 ms, writeOutput 276-315 ms); entry mới tạo sau warm-edit HIT lần đầu 602 ms.
  - **8 worker thử nhanh:** cold wall 22,406 ms; indexWall 5,595 ms nhưng parseIndex CPU 36,852 ms (contention); bindLower vẫn 8,579 ms.
  - **Wrapper cũ (headless PVZ staged):** exit 0 wall 90.0 s; shadow-v2 `serveMs` 84,303 ms, `hashMs` 1,167 ms, `gateMs` 3,057 ms; verdict `full-nostore`, reasons `hit:no-snapshot-for-key`, `merge:no-prev`, `bad-symbol` (không lưu snapshot nên không reproduce HIT/merge).
- **Kết luận:** clean-room full compile nhanh hơn stock full ~4x; HIT ổn định đạt mục tiêu; warm-edit chậm do full rebuild + bindLower tuần tự + encode/validate lặp. Chốt checkpoint A-low/A-big/A-hit/B1/B2 trong `PHASE-3-PERFORMANCE-INCREMENTAL.md`; commit profiling `764f6c5`.
- **Fixture/test/ADR cập nhật:** `PHASE-3-PERFORMANCE-INCREMENTAL.md`; `MASTER-PLAN.md`; `TRACEABILITY.md`; `D-014`; `CHANGELOG.md`.

## E-008 - R2.5 A-low: single-pass encode/materialize, parallel validator, L1 index + toolchain disk caches

- **Ngày:** 2026-12-18
- **Môi trường:** Windows 11; AMD Ryzen 7 8745H (8C/16T); Go 1.27.5; Node 24.22.3. Stock OB56 `3349e38d...` (1.14.0); toolchain thật `resources/LocalData/Utilities/UGCLanguage/release`; PVZ staged copy 322 source/5,066,119 bytes (313 `.fcg` + 9 `.fcc`), output 323 file/22,237,127 bytes.
- **Mục tiêu:** thực hiện checkpoint A-low-1/2/3 của R2.5: encode blob một lần, validator song song độc lập, L1 index cache + disk cache toolchain/EditorGen + reuse generation.Context.
- **Lệnh:**
  - `go test ./compiler/... ./tools/... -count=1`; `cd wrapper; go test -race ./... -count=1`
  - `go test -race ./compiler/internal/compiler -run 'TestParseCache|TestBuiltinDiskCache|TestEditorGenDiskCache|TestGenerationContext|TestHermeticCompileWithParseCache|TestHermeticCompileWithDiskCaches|TestHermeticCompileDeterministicAcrossWorkers' -count=1`
  - `go test ./compiler/internal/compiler -run '^TestParityCorpusWithStock$' -count=1 -v` (19/19)
  - Build `wrapper/cmd/fcwrap`; chạy PVZ staged với `FC_WRAPPER_WORKERS=4`, `FC_COMPILER_PROFILE=1`, `FC_WRAPPER_PROFILE=1`, `FC_CACHE_DIR=<temp>/cache-bench`; cold, rồi sửa 1 dòng `Assets/Scripts/Components/Client_PlantEntity.fcg` (thêm newline/comment) và HIT.
- **Kết quả (2026-12-18):**
  - **A-low-1 (`b25fb84`):** `generate/preencode` giữ bytes canonical của graph/assembly; `materializeFiles` dùng lại bytes đã encode, không encode lại. `materializeFiles` cold 1,145 ms → 185 ms; warm-edit 1,204 ms → 239-302 ms (máy có nhiễu AV/CPU nên dao động; cấu trúc bỏ hẳn pass encode thứ hai). Output/proof/golden/corpus giữ nguyên.
  - **A-low-2 (`77edbe0`):** `validate.Validate` dựng bảng symbol/manifest chung một lần rồi kiểm tra từng graph song song theo `Workers`; lỗi gom theo thứ tự graph-ID đã sort nên deterministic. Thêm `TestParallelValidationDeterministic` (nhiều graph lỗi, workers 0/1/2/4/8 cho cùng lỗi). `validate` cold 1,569 ms → 856 ms; warm-edit 1,620 ms → 1,426 ms (nhiễu cùng máy).
  - **A-low-3 (`e72bb81`):**
    - L1 format v2 (`FCL1IDX`, parser version `fcg-antlr4.9.3-index-v2`) cache `FileIndex` đầy đủ (decls/imports/refs/gnode con cần cho lowering) + tree cho `.fcg`; `.fcc/.fcgt` chỉ cache index, không giữ full tree. Key vẫn content SHA-256 + parser version + dialect; entry hỏng/trailing/sai digest bị xóa và parse lại fail-closed. `TestParseCacheOnlyReparsesChangedFile` so `reflect.DeepEqual` toàn bộ `FileIndex` (kể cả gnode/`graphTree`) giữa cold và warm.
    - Disk cache `builtinSymbol` + `editorSnapshot` đặt dưới `ParseCacheDir/_builtin` và `_editorgen`, key theo hash toolchain/profile/registry/EditorGen files, entry có SHA-256 + key trong body; lỗi/thiếu/sửa file bị xóa và rebuild. `TestBuiltinDiskCacheRoundTripCorruptAndKeyInvalidation`, `TestEditorGenDiskCacheRoundTripCorruptAndTamper`, `TestHermeticCompileWithDiskCachesAndCorruption` xác nhận codec `DeepEqual` với parse trực tiếp, xóa/rebuild entry hỏng, đổi toolchain/EditorGen/contract tạo key khác; EditorGen file digest được verify lại trước khi dùng cache.
    - `generation.NewGenerationFromProfiles` cache in-process `generation.Context` theo toolchain + profile + symbol identity; `TestGenerationContextReusedWithinProcess` xác nhận cùng pointer khi content không đổi; `Verify` vẫn quét/hash lại source/EditorGen/toolchain để phát hiện drift (`TestHermeticCompileDetectsSnapshotDrift` vẫn pass).
    - Profile PVZ warm-edit: `indexWall` 1,077 ms → 352-600 ms; `parseCacheHit` CPU 3,411 ms → 628-1,167 ms; `loadBuiltin` 332-390 ms → 9-11 ms; `loadEditor` 83-97 ms → 1-3 ms; `verifySnapshot` ~78-81 ms (vẫn hash đầy đủ). Cold wall 20,908 ms → 19,838 ms; warm-edit wall ~15,2 s (compile 13,57 s) trong lúc máy đo có nhiễu AV/CPU (bindLower dao động 8,6-11,8 s, cachePut 0,7-0,9 s, HIT first-read outlier 4,7-5,3 s); các stage đã tối ưu rõ nhưng `bindLower` tuần tự vẫn là nút thắt chính → chuyển A-big.
  - **Regression:** toàn bộ `compiler/...` pass (gồm 19/19 corpus parity, 37,9 s), `wrapper` race pass, race trên cache/validator/generation tests pass; CLI/wrapper output giữ nguyên.
- **Kết luận:** A-low đạt gate chức năng/determinism/fail-closed/parity. Tiếp theo A-big-1: tách symbol/ID phase khỏi lowering để chuẩn bị parallel lowering + stable IDs cho B1.
- **Fixture/test/ADR cập nhật:** `compiler/internal/compiler/{cache_codec,builtin_disk,editorgen_disk,disk_cache,parse_cache,index,api,builtin_cache,editorgen}.go`; `compiler/internal/generation/context.go`; `compiler/internal/validate/validate.go`; `compiler/internal/compiler/{parse_cache_test,disk_cache_test,hermetic_test}.go`; `compiler/internal/validate/validate_test.go`; `PHASE-3-PERFORMANCE-INCREMENTAL.md`.

## E-009 - R2.5 A-big-1: symbol/ID phase tách khỏi lowering, freeze fail-closed

- **Ngày:** 2026-12-18
- **Môi trường:** Windows 11; AMD Ryzen 7 8745H (8C/16T); Go 1.27.5; Node 24.22.3. Stock OB56 `3349e38d...` (1.14.0); toolchain thật `resources/LocalData/Utilities/UGCLanguage/release`; PVZ staged copy 322 source/5,066,119 bytes, output 323 file/22,237,127 bytes.
- **Mục tiêu:** checkpoint A-big-1: tách phase bind/symbol-ID khỏi lowering, loại phụ thuộc thứ tự `alloc.next`/`internType`/`facts`; giữ output deterministic/byte-identical 1/2/4/8 worker, corpus/PVZ parity xanh, không tăng thời gian đáng kể.
- **Lệnh:**
  - `go test ./compiler/... ./tools/... -count=1`; `go run ./tools/cmd/crafttool verify`
  - `go test -race ./compiler/internal/compiler -run 'TestHermeticCompileDeterministicAcrossWorkers|TestHermeticConcurrentCompiles|TestFrozenTypeTable|TestParallelValidationDeterministic' -count=1`
  - `go test ./compiler/internal/compiler -run '^TestParityCorpusWithStock$' -count=1 -v` (19/19)
  - `FC_TEST_PROJECT=...\PlantsVsZombiesFCC go test ./compiler/internal/compiler -run '^TestParityProjectWithStock$' -count=1 -v`
  - Build `wrapper/cmd/fcwrap`; chạy PVZ staged (`cache-abig`, 4 worker, `FC_COMPILER_PROFILE=1`, `FC_WRAPPER_PROFILE=1`): cold, warm-edit `Assets/Scripts/Components/Client_PlantEntity.fcg` (thêm comment), HIT; so SHA-256 323 file output với bản trước A-big-1 (`compiled-bench`).
- **Kết quả (2026-12-18):**
  - **Thiết kế:** `bindGraphFile` chỉ resolve tên/scope/IR và ghi `facts`/`unresolved` vào map riêng của file; `resolveBoundGraphTypes` chạy trước lowering theo đúng thứ tự type-resolution của lowering cũ (`storageTypeID`, `returnTypeID`, runtime entity, collection/tuple/call result) để cấp derived/runtime ID deterministic; `freezeTypes` khóa bảng ID. `lowerGraphFile` chỉ đọc bảng frozen; `internType` sau freeze trả 0 + ghi `missingTypes` → diagnostic `unprepared type: ...` fail-closed. `graphCtx.facts` per-file thay ghi shared `alloc.facts` trong lúc lower.
  - **Tests:** thêm fixture hermetic `compiler/testdata/fixtures/symbols` (runtime entity + function type) và `TestHermeticSymbolPhaseDeterministic` (workers 1/2/4/8, output/identity/proof trùng), `TestFrozenTypeTableRejectsLateAllocation`; mở rộng `TestHermeticCompileDeterministicAcrossWorkers` lên 8 worker. `TestHermeticGoldenMini` giữ nguyên golden (ID/output mini không đổi).
  - **Parity:** corpus 19/19 pass; `TestParityProjectWithStock` **PASS** (114.35 s); output PVZ **byte-identical** với trước refactor: 323/323 file SHA-256 trùng.
  - **Profile PVZ staged (4 worker):**
    - Cold: wall 26,688 ms (cache-abig mới, lần chạy chịu nhiễu máy/AV; compile 20,888 ms): `bindGraph` 5,825 ms, `resolveSymbols` 1,874 ms, `bindLower` 3,050 ms, `preencode` 836 ms, `parseIndex` CPU 23,915 ms/4 worker, `validate` 947 ms, `materializeFiles` 179 ms.
    - Warm-edit 1 file: wall 16,118 ms (compile 14,875 ms): `indexWall` 1,265 ms, `bindGraph` 5,700 ms, `resolveSymbols` 2,005 ms, `bindLower` 3,149 ms, `preencode` 969 ms, `validate` 1,090 ms, `materializeFiles` 172 ms; so với A-low (compile 13.6-16.3 s) tương đương trong nhiễu, symbol pass thêm ~1-2 s sẽ được bù ở A-big-2 khi parallel hóa bind/lower.
    - HIT: outlier first-read `cacheGet` 3,890 ms (wall 4,414 ms); các lần ổn định trước đó 0.5-0.6 s.
  - **Regression:** `crafttool verify` xanh (sau format docs); race selected pass; wrapper tests pass.
- **Kết luận:** A-big-1 đạt gate: symbol/ID deterministic, lowering read-only với allocator frozen, output giữ nguyên byte-for-byte. Tiếp theo A-big-2: parallel hóa bind/lower + merge facts/unresolved/diagnostics theo thứ tự canon.
- **Fixture/test/ADR cập nhật:** `compiler/internal/compiler/{alloc,types,dependency,binding,emitgraph,emit_lower,replication,enums,resource,manifest,symbol_phase}.go`; `symbol_phase_test.go`; `hermetic_test.go`; `compiler/testdata/fixtures/symbols/Assets/Symbols.fcg`; `PHASE-3-PERFORMANCE-INCREMENTAL.md`; `MASTER-PLAN.md` (thêm P6/R6 tự sinh EditorGenLib optional); `DECISIONS.md` (`D-015`).

## E-010 - R2.5 A-big-2: parallel bind/lower, canonical merge; A-hit skipped theo số đo

- **Ngày:** 2026-12-18
- **Môi trường:** Windows 11; AMD Ryzen 7 8745H (8C/16T); Go 1.27.5; Node 24.22.3. Stock OB56 `3349e38d...` (1.14.0); toolchain thật `resources/LocalData/Utilities/UGCLanguage/release`; PVZ staged copy 322 source/5,066,119 bytes, output 323 file/22,237,127 bytes.
- **Mục tiêu:** checkpoint A-big-2: worker pool bind + lower graph theo file, merge facts/unresolved/diagnostics/manifest theo thứ tự canonical; determinism 1/2/4/8 worker; race; profile `bindLower` giảm rõ; đánh giá A-hit theo số đo.
- **Lệnh:**
  - `go test -race ./compiler/internal/compiler -run 'TestHermetic|TestFrozen|TestParseCache' -count=1`
  - `go test ./compiler/internal/compiler -run '^TestParityCorpusWithStock$' -count=1 -v` (19/19)
  - `FC_TEST_PROJECT=...\PlantsVsZombiesFCC go test ./compiler/internal/compiler -run '^TestParityProjectWithStock$' -count=1 -v`
  - `go test ./compiler/internal/validate ./compiler/cache ./wrapper/... -count=1`
  - Build `wrapper/cmd/fcwrap`; PVZ staged 4 worker (`cache-abig2`): cold, warm-edit 1 file, HIT; chạy thêm workers 1 và 8 với cache/output riêng để so SHA-256 323 file với bản 4 worker.
- **Kết quả (2026-12-18):**
  - **Thiết kế:** `parallelForContext` claim việc bằng atomic index, kết quả ghi vào slot theo index; bind phase chạy `bindGraphFile` song song (không chạm shared map; facts/unresolved/scope per-file), sau join main mới gán `alloc.facts` theo thứ tự `idx.Order`; `resolveBoundGraphTypes` + `freezeTypes` vẫn tuần tự canonical; lower phase chạy `lowerGraphFile` + `encodeCandidate` + `graphRow` song song với profile riêng từng worker và `missingTypes` có mutex; main merge `unresolved`, manifest rows, graphs, bytes, elements theo canonical order. Worker 1 dùng cùng pipeline nên không có nhánh output khác biệt.
  - **Determinism/output:** PVZ 323/323 file SHA-256 trùng giữa workers 1/4/8 (`OUTPUT_IDENTICAL`); mini + fixture `symbols` workers 1/2/4/8 trùng identity/proof/output; `TestParityCorpusWithStock` 19/19; `TestParityProjectWithStock` **PASS** 99.20s.
  - **Profile PVZ staged 4 worker:**
    - Cold: wrapper wall 17,711 ms; compiler profile total 12,656 ms; `indexWall` 6,459 ms; `generateBundle` 4,675 ms: `bindGraph` 1,528 ms, `resolveSymbols` 1,867 ms, `bindLowerWall` 1,078 ms (`bindLower` CPU sum 3,125 ms), `preencode` CPU 874 ms, `dependencies` 147 ms; `materializeFiles` 189 ms; `validate` 783 ms.
    - Warm-edit 1 file: wrapper wall 8,331 ms; compile 7,320 ms; `indexWall` 1,307 ms; `generateBundle` 4,815 ms: `bindGraph` 1,639 ms, `resolveSymbols` 1,871 ms, `bindLowerWall` 1,089 ms (`bindLower` CPU sum 3,172 ms), `preencode` CPU 898 ms, `dependencies` 150 ms; `materializeFiles` 162 ms; `validate` 875 ms. So với A-big-1 (wall 16.1 s/compile 14.9 s) và baseline `E-007` (wall 14.9 s): giảm ~45-50%.
    - HIT: entry mới sau warm-edit lần đầu `cacheGet` 4,191 ms (wall 4,659 ms, outlier first-read/AV); lần kế tiếp wall 611 ms (`loadInputs` 131 ms, `cacheGet` 89 ms, `writeOutput` 321 ms).
    - Workers scaling cold: w1 wall 31,919 ms; w8 wall 11,043 ms; output parity với w4.
  - **A-hit đánh giá:** HIT ổn định ~0.6 s, `cacheGet` 89 ms, `writeOutput` 321 ms; L3 archive gộp 323 file không còn đáng theo tiêu chí timebox (rủi ro/hiệu ích thấp). Ghi quyết định skip A-hit, chuyển B1 (stable symbol IDs + L2 graph cache logic-only edit).
  - **Regression:** race hermetic/cache pass; validator/cache/wrapper pass.
- **Kết luận:** A-big-2 đạt gate: bind/lower song song deterministic, output byte-identical, warm-edit 1 file giảm còn ~8.3 s (compile ~7.3 s); bước tiếp theo B1 nhắm logic-only edit 0.5-2 s bằng L2 graph cache + stable ID, fallback full ~8 s đã nhanh hơn nhiều.
- **Fixture/test/ADR cập nhật:** `compiler/internal/compiler/{parallel.go,manifest.go,alloc.go,types.go,api.go}`; `PHASE-3-PERFORMANCE-INCREMENTAL.md` (checkpoint A-big-2, A-hit skip).

## E-011 - R2.5 B1: stable symbol IDs + L2 per-graph cache cho logic-only edit

- **Ngày:** 2026-12-18
- **Môi trường:** Windows 11; AMD Ryzen 7 8745H (8C/16T); Go 1.27.5; Node 24.22.3; stock OB56 `3349e38d...` (1.14.0); toolchain thật `resources/LocalData/Utilities/UGCLanguage/release`; PVZ staged copy 322 source/5,066,119 bytes, output 323 file/22,237,127 bytes.
- **Mục tiêu:** checkpoint B1 — stable symbol IDs + L2 per-graph cache cho logic-only edit, fallback full fail-closed; mutation/interface/derived/corrupt/tamper tests; determinism 1/2/4/8 worker; corpus/PVZ parity; benchmark PVZ.
- **Lệnh:**
  - `go test ./compiler/internal/compiler -count=1`
  - `go test -race ./compiler/internal/compiler -run 'TestL2|TestHermeticCompileDeterministicAcrossWorkers|TestHermeticConcurrentCompiles|TestHermeticSymbolPhaseDeterministic|TestStable|TestFrozen|TestParseCache|TestHermeticCompileWithDiskCachesAndCorruption' -count=1`
  - `go test ./compiler/internal/validate ./compiler/cache ./wrapper/... -count=1`
  - `go test ./compiler/internal/compiler -run '^TestParityCorpusWithStock$' -count=1 -v` (19/19)
  - `FC_TEST_PROJECT=...\PlantsVsZombiesFCC go test ./compiler/internal/compiler -run '^TestParityProjectWithStock$' -count=1 -v`
  - Build `wrapper/cmd/fcwrap`; PVZ staged 4 worker, cache mới `cache-b1`: cold, warm-edit logic-only 1 graph (append comment `Assets/Scripts/Components/Client_PlantEntity.fcg`), HIT; full compile cache-off sang output riêng để so SHA-256 323 file.
- **Kết quả (2026-12-18):**
  - **Stable IDs:** `allocResult.stableID(namespace,key)` băm `sha256(namespace+"\x00"+key+"\x00"+salt)` vào `[SeedEff+1, 2^53-1]`, probing deterministic qua salt; `taken`/`reserved` table; hết range/rỗi trả 0 + `Exceeded` fail-closed. Type/prop/event theo namespace/key; derived/runtime type theo key canonical (`List[...]`, tuple, entity, func...). `TestStableSymbolIDsIndependentOfFileOrderAndAdditions`, `TestStableIDCollisionProbeReservedAndExhaustion`.
  - **L2 cache:** `l2_graph_cache.go` lưu dưới `ParseCacheDir/l1/_graphs`; key `fcg-l2-graph-v1` + `stable-id-v1` + `l2InterfaceDigest` + file + sourceDigest; value canonical graph bytes + `dependencyRow` + `graphFacts` + derived table. `l2InterfaceDigest` gồm identity trừ source digests, EditorGen files/contract, dialect features qua identity, operand roles, element witnesses/storage, assembly interface byte hashes, toàn bộ per-file imports/declarations/signatures/params/positions — loại trừ duy nhất `Member.BodyHash`. Hit chạy `validateL2Derived` (probe allocator, không mutate allocator live), decode graph (`len(U)==0`, Graph ID khớp `blobID`), restore derived theo `idx.Order`; miss bind/lower song song; store chỉ khi `len(diagnostics)==0`, `bg.unresolved` rỗng, `bg.derived != nil`, không lỗi; entry corrupt/tamper bị xóa, giảm hits + tăng misses/corrupt, rebuild full.
  - **Tests:** thêm `l2_graph_cache_test.go` (`TestL2GraphCacheLogicEditReuseAndParity`: warm-edit body/comment chỉ miss 1 graph, hit 2 graph còn lại, byte/proof/identity bằng full compile; `TestL2GraphCacheDerivedMetadataSymbols` (fixture symbols, tamper derived bị reject/rebuild); `TestL2GraphCacheCorruptionFallback` (payload hỏng + graph bytes tamper valid checksum); `TestL2GraphCacheInterfaceMutationsFallBackAndMatchFull` (10 mutation: thêm/xóa file, import, member, rename, retype, enum, event, func signature, EditorGen — tất cả 0 hit, kết quả/diagnostic bằng full compile); `TestL2GraphCacheElementFactsRoundTrip`; `TestL2GraphCacheDeterministicAcrossWorkers`), `l2_interface_test.go` (`TestL2InterfaceDigestLogicBoundaryAndIdentitySensitivity`: BodyHash không đổi digest; signature/position/import/identity mutation đổi digest), `stable_ids_test.go`. Cập nhật `pipeline_test.go`, `symbol_phase_test.go`; regenerate golden `mini-hermetic.json` + `mini-synthetic.json` một lần do stable IDs đổi output (identity/proof canonical vẫn hợp lệ).
  - **Test/parity:** full compiler tests **PASS** 38.55 s; race subset **PASS** 16.3 s; validate/cache/wrapper **PASS**; `TestParityCorpusWithStock` **19/19 PASS** 27.5 s; `TestParityProjectWithStock` **PASS** 99.06 s.
  - **Profile PVZ staged 4 worker:**
    - Cold (cache-b1 sạch): wrapper wall 23,065 ms; compiler total 17,542 ms; `graphCacheHits` 0, `graphCacheMisses` 313, `graphCacheStores` 313, `graphCacheLookup` 13.6 ms, `graphCacheStore` 237.6 ms (nhiễu AV/máy; full compile cache-off cạnh đó wall 14,958 ms); output 323/323 SHA-256 **trùng** full compile.
    - Warm-edit logic-only 1 graph (stable): wrapper wall **3,005 ms**; compile **2,118 ms**; `graphCacheHits` **312**, `graphCacheMisses` **1**, `graphCacheStores` **1**, `graphCacheLookup` 300 ms, `bindGraph` 26.6 ms, `resolveSymbols` 0.5 ms, `bindLower` 4.0 ms, `generateBundle` 546 ms; `indexWall` 409 ms (`parseCacheHit` 321, `parseCacheMiss` 1), `materializeFiles` 144 ms, `validate` 898 ms, `verifySnapshot` 80 ms, `loadInputs` 129 ms, `cacheGet` ~0 ms. So với A-big-2 (`E-010`) wall 8,331 ms/compile 7,320 ms: giảm ~64% wall/~71% compile.
    - First warm-edit after cold có outlier wall 8,845 ms (compile 7,815 ms; `graphCacheLookup` 5,054 ms do đọc 312 entry cache lần đầu/AV), các lần sau ổn định ~3.0 s.
    - HIT kế tiếp: wrapper wall **631 ms** (`loadInputs` 115 ms, `cacheGet` 83 ms, `writeOutput` 280 ms).
  - **Đánh giá B2/B3:** logic-only edit đã chỉ miss 1 graph nên B2 (reverse dependency closure cho interface edit) không cải thiện trường hợp chính và làm tăng phức tạp; B3 validator incremental có thể tiết kiệm ~0.9 s nhưng phải giữ validator độc lập/verify proof đầy đủ → hoãn, chỉ làm nếu cần gắt mục tiêu wall ≤2 s. Ghi `D-016`.
  - **Regression:** `crafttool verify` xanh (sau format docs); wrapper/validate/cache tests pass; race pass.
- **Kết luận:** B1 đạt gate chức năng/fail-closed/parity/determinism: logic-only edit 1 graph giảm còn ~3.0 s wall (compile 2.12 s), HIT ~0.63 s; output/proof/identity khớp full compile; mọi thay đổi interface/EditorGen/toolchain/cache hỏng đều fallback full hoặc rebuild an toàn.
- **Fixture/test/ADR cập nhật:** `compiler/internal/compiler/{alloc,types,emit,emitgraph,entity_return,manifest,symbol_phase,project_calls,api}.go`; `l2_graph_cache.go`; `{l2_graph_cache_test,l2_interface_test,stable_ids_test,pipeline_test,symbol_phase_test}.go`; `compiler/testdata/golden/{mini-hermetic,mini-synthetic}.json`; `DECISIONS.md` (`D-016`); `PHASE-3-PERFORMANCE-INCREMENTAL.md`; `TRACEABILITY.md`; `MASTER-PLAN.md`; `CONTEXT.md`; `CHANGELOG.md`.

## E-012 - P2: parameter hóa backend/CLI + `crafttool bench|parity|cache` + cache management

- **Ngày:** 2026-12-18
- **Môi trường:** Windows 11; Go 1.27.5; Node 24.22.3; repo `craftland-toolchain`.
- **Mục tiêu:** P2 — parameter hóa dialect/profile/toolchain/EditorGen/workers/cache/kind qua contract/backend/CLI; thêm `crafttool bench|parity|cache stats|clean|prune`; quản lý cache L3 an toàn; giữ wrapper mỏng, không phá contract.
- **Lệnh:**
  - `gofmt -w ...` các file P2
  - `go test ./compiler/cmd/fcbackend ./compiler/cmd/fccache ./compiler/backend ./compiler/cache ./compiler/internal/dialect ./compiler/internal/snapshot ./tools/internal/crafttool ./wrapper/internal/fcwrap -count=1`
  - `go run ./tools/cmd/crafttool cache stats|prune --max-bytes 0|clean --root %TEMP%/opencode-p2-cache-smoke`
  - `go run ./tools/cmd/crafttool bench --benchtime=1x`
  - `go run ./tools/cmd/crafttool verify` (sau format docs)
- **Kết quả (2026-12-18):**
  - **Thiết kế:** `dialect.LoadFile`/`Registry.Select`; `snapshot.LoadOptions` + `backend.LoadOptions` thêm `DialectProfilesPath` + `DialectID` (path runtime-only trong `PreparedInputs`, không vào identity; verify/compile dùng cùng registry; fail-closed nếu file thiếu/sai hoặc ID không khớp toolchain). `fcbackend` dùng public `backend.LoadInputs`/`backend.New`; precedence flag > env `FC_BACKEND_*` > default; thêm `-cache`, `-optimize`, `-profiles`, `-dialect`, giữ `-parseCache` alias; root/toolchain suy ra từ assets/compiler; worker >0 validate. `wrapper` thêm 2 env `FC_WRAPPER_DIALECT_PROFILES`/`FC_WRAPPER_DIALECT_ID` (đường dẫn chuẩn hóa theo cwd) nhưng vẫn chỉ route/lock/telemetry/output/fallback.
  - **Cache management:** `cache.Store.Stats()` (entries/bytes/oldest/newest), `Clean()` (xóa mọi entry dưới `bundles/`, giữ lock/telemetry/L1), `Prune()` giữ nguyên; CLI `compiler/cmd/fccache stats|clean|prune`; `crafttool cache` chỉ delegate `go run ./compiler/cmd/fccache` nên logic cache vẫn nằm trong package `compiler/cache`.
  - **Crafttool:** `bench` chạy `go test` benchmark (flag `--module/--package/--bench/--benchtime/--project/--compiler`; export `FC_TEST_*`), mặc định `BenchmarkCompileHermeticMini`; thêm `BenchmarkCompileProject` env-gated; `parity` chạy `TestParityCorpusWithStock|TestParityProjectWithStock` với env `FC_TEST_*`; `cache` stats/clean/prune; tất cả có test CLI/usage/merge env.
  - **Tests:** fcbackend config precedence (env đầy đủ nhưng flag thắng; env workers rác bị bỏ qua khi flag hợp lệ; defaults suy dẫn; `-parseCache` fallback; lỗi missing/worker/kind/arg) + integration compile hermetic mini với profile JSON ngoài + cache + proof; backend alternate reviewed profile compile + dialect ID; dialect file/select/trailing/malformed; cache Stats/Clean giữ unrelated; wrapper env pass-through; crafttool help/usage/mergeEnv; fccache CLI usage/empty-root.
  - **Smoke:** tất cả package test trên **PASS**; `crafttool cache` empty-root in `entries=0/bytes=0`, prune/clean `removed=0/freed=0`; `crafttool bench --benchtime=1x` PASS `BenchmarkCompileHermeticMini 42630300 ns/op 33764424 B/op`.
  - **Regression/verify:** `crafttool verify` xanh (gofmt/vet/test 3 module + prettier) sau format docs; contract identity không đổi (field mới runtime-only `json:"-"`).
- **Kết luận:** P2 đạt gate: parameter hóa backend/CLI có precedence rõ và fail-closed; crafttool có bench/parity/cache; cache L3 thống kê/xóa/prune an toàn; wrapper vẫn mỏng.
- **Fixture/test/ADR cập nhật:** `compiler/{contract/contract.go,backend/backend.go,backend/backend_test.go,internal/snapshot/snapshot.go,internal/compiler/api.go,internal/compiler/benchmark_test.go,internal/dialect/dialect.go,internal/dialect/dialect_test.go,cache/cache.go,cache/cache_test.go,cmd/fcbackend/main.go,cmd/fcbackend/main_test.go,cmd/fccache/main.go,cmd/fccache/main_test.go}`; `tools/internal/crafttool/{crafttool.go,crafttool_test.go}`; `wrapper/internal/fcwrap/{run.go,run_test.go}`; README/compiler/tools/wrapper docs; `PHASE-3-PERFORMANCE-INCREMENTAL.md`; `TRACEABILITY.md`; `MASTER-PLAN.md`; `CONTEXT.md`; `CHANGELOG.md`; `DECISIONS.md` (`D-017`).

## E-013 - P3 (code): wrapper modes off/shadow/serve + allowlist/rollback + canonical shadow parity

- **Ngày:** 2026-12-18
- **Môi trường:** Windows 11; AMD Ryzen 7 8745H; Go 1.27.5; Node 24.22.3; stock OB56 `3349e38d...` (1.14.0); PVZ staged copy `pvz-r2-smoke` (cache `cache-b1` sẵn có) + project PVZ thật cho T2.
- **Mục tiêu:** P3 code — thêm mode `off/shadow/serve`, rollback pin, allowlist pilot, shadow log + telemetry; shadow so sánh **canonical** (vì stock ID không tất định) dùng chung comparator với parity test; giữ wrapper mỏng và stock output luôn authoritative.
- **Lệnh:**
  - `go test ./wrapper/internal/fcwrap ./compiler/backend ./compiler/internal/compiler -count=1`
  - `go test -race ./wrapper/... -count=1`
  - `FC_TEST_PROJECT=...\PlantsVsZombiesFCC go test ./compiler/internal/compiler -run 'TestParityProjectWithStock|TestParityCorpusWithStock|TestParityImplicitEnumsWithStock|TestRejectParityInvalid' -count=1`
  - Build `wrapper/cmd/fcwrap` → `fcwrap-p3.exe`; chạy shadow trên PVZ staged (`FC_WRAPPER_MODE=shadow`, `FC_CACHE_DIR=cache-b1`, stock thật, 4 worker)
  - `go run ./tools/cmd/crafttool verify`
- **Kết quả (2026-12-18):**
  - **Phát hiện stock không tất định byte:** chạy stock OB56 2 lần cùng input/dir → 323 file mỗi bên nhưng **246/323 file khác SHA-256** (chỉ 77 trùng) do allocator ID đổi mỗi run. Vì vậy shadow byte-diff (`323 different`) là vô nghĩa; chuyển shadow sang canonical parity.
  - **Canonical comparator dùng chung:** tách logic `assertParityWithStock` (assembly/graph canonical, bindings, manifest rows, `GraphID2Path`, `ModuleDepend`, inventory) ra production `compiler/internal/compiler/parity_compare.go` (`ParityRequest`/`ParityReport`/`CompareOutputs`); expose qua `compiler/backend` (`CompareOutputs`, type alias). `assertParityWithStock` + `TestParityImplicitEnumsWithStock` dùng lại helper production; thêm `TestCompareOutputsDetectsTamper` (baseline equal; drop assembly → missing+assembly diff; manifest `{}` → manifest+graph diff; blob hỏng → assembly diff; không mutate stock dir) và `TestCompareOutputsRejectsMissingStockOutput`.
  - **Wrapper modes:** `FC_WRAPPER_MODE=off|shadow|serve` (default `serve`), `FC_WRAPPER_ROLLBACK` truthy phủ mode/allowlist → `stock-direct` reason `rollback`; `FC_WRAPPER_ALLOWLIST` (rỗng/`*` = all; basename case-insensitive hoặc path resolve theo cwd; `,`/`;`) reject → `stock-direct` `not-allowlisted`; mode lạ → `stock-direct` `unsupported-mode:*`. `shadow`: chạy stock ghi output thật (authoritative) → lấy emitter/L3 vào memory (không ghi đè output) → `CompareOutputs` → ghi `<cacheRoot>/shadow.jsonl` (hoặc `FC_WRAPPER_SHADOW_LOG`) một dòng/build: `status` (`equal|diff|emitter-error|compare-error|stock-failed`), `diff` counts + tối đa 32 tên/nhóm, `cacheHit`, `emitterMs`, `compareMs`; telemetry thêm `mode`, `shadowStatus`, `shadowEqual` (bool), `shadowDiff` (tổng số mục khác); mọi lỗi compare/emitter vẫn trả exit code stock. Emitter lỗi/stock fail thì không gọi compare.
  - **Tests:** `mode_test.go` (`resolveMode`/rollback/unknown, `projectAllowed`, `resolveWorkers`), `p3_test.go` (shadow equal + L3 hit không compile lại, shadow diff giữ nguyên stock output + không leak file emitter, sample giới hạn 32/count 40, emitter error, compare error, stock failure exit 9, mode off/rollback/allowlist reject/allowlist serve), cập nhật tests wrapper cũ; all **PASS**, race wrapper **PASS**.
  - **Parity regression:** compiler internal **PASS** 35.95 s; `TestParityCorpusWithStock` 19/19 + `TestParityImplicitEnumsWithStock` + `TestRejectParityInvalidWithStock` + `TestParityProjectWithStock` (PVZ thật, staged sources) **PASS** 140.8 s.
  - **Shadow smoke PVZ staged (`cache-b1`):** `route=shadow-stock reason=shadow-equal shadowStatus=equal shadowEqual=true exit=0`; `diff={stockFiles:323, emitterFiles:323}` (0 khác mọi nhóm); emitter L3 hit **303 ms**, compare **24.3 s**, stock run + tổng wall **86.7 s** (staging PVZ + AV như các lần trước). Ghi chú: `compareMs` gồm đọc 323 file stock + bindings/index/editor snapshot cho cả 2 phía; phù hợp shadow chẩn đoán, chưa tối ưu.
  - **`crafttool verify`:** xanh sau format (gofmt/vet/test 3 module + prettier).
- **Kết luận:** P3 code đạt gate chức năng: shadow canonical diff = 0 trên PVZ (323/323 file), stock output luôn được giữ, rollback/allowlist fail-closed về stock, wrapper vẫn mỏng, comparator canonical dùng chung test + runtime. **Còn lại gate thủ công T3:** chạy trong Studio thật (Preview cold/HIT/warm-edit, Run Game, 2 build đồng thời, rollback drill bằng `FC_WRAPPER_ROLLBACK`/off) — chưa thực hiện trong session này.
- **Fixture/test/ADR cập nhật:** `compiler/internal/compiler/{parity_compare.go,parity_test.go}` (xóa `editorgen_helpers_test.go` sau khi chuyển `readEditorSnapshot` sang production), `compiler/backend/backend.go`; `wrapper/internal/fcwrap/{mode.go,mode_test.go,shadow.go,telemetry.go,run.go,p3_test.go}`; `wrapper/README.md`; `compiler/README.md`; `PHASE-3-PERFORMANCE-INCREMENTAL.md`; `TRACEABILITY.md`; `MASTER-PLAN.md`; `CONTEXT.md`; `CHANGELOG.md`; `DECISIONS.md` (`D-018`).

## E-014 - P4 (increment 1): mutation/reject parity + duplicate identical event + phân loại fish-it

- **Ngày:** 2026-12-18
- **Môi trường:** Windows 11; Go 1.27.5; Node 24.22.3; stock OB56 `3349e38d...` (1.14.0); EditorGen PVZ thật; project fish-it, DigAPet, Bee-Swarm tại `Documents/Craftland Studio/Projects`.
- **Mục tiêu:** P4 increment 1 — mutation differential generator; reject parity + negative controls; fixture mới cho bug phát hiện; phân loại các project ngoài PVZ (manifest/hash ngoài Git).
- **Lệnh:**
  - `go test ./compiler/internal/compiler -run '^TestParityMutationsWithStock$' -count=1 -v` (mặc định 2 fixture) và `FC_TEST_MUTATION_FULL=1` (6 fixture)
  - `FC_TEST_PROJECT=...\fish-it FC_TEST_EDITORGEN=...\fish-it\Temp\UGCLanguage\editorGen go test ./compiler/internal/compiler -run '^TestParityProjectWithStock$' -count=1 -v`
  - `go test ./compiler/internal/compiler -run 'TestRejectParityInvalidWithStock|TestParityCorpusWithStock' -count=1 -v`
  - `go test ./compiler/internal/compiler -count=1`
  - `FC_TEST_PROJECT=...\PlantsVsZombiesFCC go test ./compiler/internal/compiler -run 'TestParityProjectWithStock|TestParityCorpusWithStock' -count=1`
- **Kết quả (2026-12-18):**

## E-040 - R-01: entity graph-local type ID được cấp qua GetEntityTypeNodeWithComponent

- **Ngày:** 2026-12-18 (REA/Ghidra, OB56 `3349e38d...`).
- **Hàm/địa chỉ:**
  - `ParseEntityType2TypeNode @0x869660` (`fcg_parser/src/ExpressionCompilerHelper.go:2761`): resolve component/domain type rồi gọi `GetEntityTypeNodeWithComponent`.
  - `GetEntityTypeNodeWithComponent @0x869080` (`fcg_parser/src/ExpressionCompilerHelper.go:2708`): dựng tên `entity<%v>` / `entity<%v:%v>`; `FindType`; nếu chưa có/tạo mới thì tạo `EntityTypeTreeNode` (id=-1), lấy ID bằng call vtable +0x20 trên compiler/context (`iVar4 = (**(code **)(iStack...+0x20))(...)`), gán id, `DefineType` vào TypeTree (hoặc replace TypeTreeNodePoint). Cũng add component ref manifest khi FCG và component ID > 99999.
  - `ParseType2TypeNodeWithCreate @0x867fc0` (`ExpressionCompilerHelper.go:2575`): named type miss + create => tạo `VirtualTypeTreeNode` id=-1 rồi `DefineType` (ID gán sau theo đường merge/define); entity/list/map dispatch tới parser riêng.
  - `EnterGraphDecl @0x879060` (FCCompiler.go:964) chỉ đăng ký tên graph/check trùng; `_MergeAlias @0x8251c0` / `GetAlias @0x824f80` cấp ID bằng global counter `DAT_00f384c8+1` (E-039).
- **Kết luận R-01:** ID graph-local/entity type (ví dụ DefLocalVar type cho `entity<Client_UIWeather graph>`) là ID cấp theo trạng thái/order compile (compiler/context counter / type-tree define-merge), không phải tên ổn định trong source. Candidate đang dùng derived hash ID => khác số nhưng có thể bind semantic.
- **Hệ quả:** xác nhận S3 Option B là phù hợp cho parity canonical: bind bằng khóa semantic (source decl position/scope cho DefLocalVar; type identity cho các node khác) thay vì tái hiện counter toàn cục mong manh. plantsvspet đã equal sau bind DefLocalVar theo source decl position (commit `e53d365`).
- **Raw:** REA pseudocode thu thập phiên 2026-12-18 (open binary 3349e38d..., functions 0x869660/0x869080/0x867fc0/0x879060/0x882700/0x872660/0x824f80/0x8251c0/0x824d00). Không copy decompile vào production.

  - **Mutation parity (`mutation_parity_test.go`):** 9 mutation grammar-agnostic (append-comment, append-garbage, truncate-half, drop-last-brace, duplicate-last-line, unknown-type, unterminated-comment, swap-assign, unknown-call) × fixture (`mini`,`control`; full env thêm `bodyir`,`generation`,`collections`,`tuplefields`). Mỗi case: stock accept ⇔ emitter accept; accept/accept phải canonical parity (`CompareOutputs` equal); reject/reject phải có `*CompileError` + diagnostics và bundle không valid. Default **PASS** 16.4 s; `FC_TEST_MUTATION_FULL=1` **PASS** 45.3 s (54 case, một số mutation không áp dụng bị skip).
  - **Bug + fix 1 (từ mutation `control/duplicate-last-line`):** stock chấp nhận khai báo event trùng y hệt (`event ProbePulse(amount int)` 2 lần → exit 0; khác signature → reject `Error_ArgsCountMissMatch`; component trùng → reject `Error_IdentifierRedefinition`). Emitter reject `event-type: ProbePulse` vì `visibleDeclAt` đếm 2 decl. Fix `indexParsedFile` gộp event trùng cùng tên + `SigHash` + params trong cùng file; bump `parseCacheParserVer` `fcg-antlr4.9.3-index-v2` → `-v3` (invalidate L1 cũ). Khác signature vẫn giữ 2 decl → reject.
  - **Fixture mới:** corpus `duplicateevent` (accept/accept canonical, corpus **20/20** PASS); reject fixture `invalid-event-conflict` (event khác signature) + `invalid-component-dup` (component trùng) → `TestRejectParityInvalidWithStock` table 3 fixture đều reject với diagnostics, bundle invalid.
  - **fish-it (525 source, digest `2f9901c9...`, có EditorGen):** stock **accept**, emitter **reject 94 diagnostics** (chưa phải parity pass): `assignment-value` 37, `return-value` 19, `control-binding` 10, `unbound-call-statement` 7, `event-type` 4, `local-type` 4, `local-value` 4, `graph-default` 3, `local-encoding` 3, `parse` 1, `unresolved` 1, `value-write` 1. Nguồn `parse` duy nhất: `DiceDetailBackpackScriptClient.fcg:180` có **multi-line string literal** (newline thô trong `"..."`); grammar `INTERPRETED_STRING_LIT` cấm `\r\n`, stock chấp nhận → cần regenerate lexer bằng ANTLR tool. Nhóm inference/generic chiếm 74/94 (`PlayerEffect.fcg` 28, `PlayerFishingUIClient.fcg` 17...).
  - **DigAPet (184 source, digest `8361a407...`) & Bee-Swarm (117 source, digest `479ebc4c...`):** chưa có `Temp/UGCLanguage/editorGen` (chỉ `ProjectSettings/EditorGenSymbolSetting.asset`) → chặn T2 parity tới khi Studio mở project sinh EditorGen hoặc P6; ghi vào `corpus/manifest.json` (ngoài Git, kèm stock hash + classification fish-it).
  - **Regression:** `go test ./compiler/internal/compiler -count=1` **PASS** 55.2 s; PVZ project + corpus 20/20 **PASS** 134.2 s.
- **Kết luận:** có mutation/reject parity gate tự động và bằng chứng cho 4 bug-class mới (dup event fix + 3 fixture reject); fish-it được phân loại rõ thay vì coi là pass; các hạng mục còn lại của P4: fix multi-line string (lexer regen), nhóm local inference/return/value 74 chẩn đoán fish-it, chạy lại DigAPet/Bee-Swarm khi có EditorGen, mở rộng mutation corpus.
- **Fixture/test/ADR cập nhật:** `compiler/internal/compiler/{mutation_parity_test.go,parity_test.go,index.go,parse_cache.go}`; `compiler/testdata/corpus/duplicateevent/`; `compiler/testdata/fixtures/{invalid-event-conflict,invalid-component-dup}/`; `corpus/manifest.json` (ngoài Git); `PHASE-3-PERFORMANCE-INCREMENTAL.md`; `TRACEABILITY.md`; `MASTER-PLAN.md`; `CONTEXT.md`; `CHANGELOG.md`; `compiler/README.md`.

## E-015 - P4 (increment 2): type model/role/enum/witness generic + multi-line string + fish-it gần đạt parity

- **Ngày:** 2026-12-18
- **Môi trường:** Windows 11; Go 1.27.5; Node 24.22.3; stock OB56 `3349e38d...` (1.14.0); EditorGen PVZ thật; project PVZ + fish-it (có `Temp/UGCLanguage/editorGen`).
- **Mục tiêu:** P4 increment 2 — thay các nhánh chắp vá bằng type model/role/enum/witness generic theo `D-020`..`D-023`; hỗ trợ multi-line string literal (regenerate lexer); đưa fish-it từ reject 94 diagnostics sang canonical parity.
- **Thay đổi chính:**
  - **Lexer multi-line string:** `FCGLexer.g4` `INTERPRETED_STRING_LIT` bỏ loại trừ `\r\n` (`~["\\]`), regenerate `parser/lexer/fcg_lexer.go` bằng ANTLR 4.9.3; fixture `multilinestring` (kèm `Lib.fcg`, `Comp.fcc`, `Alias.fcc` để kiểm tra dependency/index) parity PASS.
  - **Type model chung (`type_model.go`, `D-022`):** `isKnownType`, `scalarCarrier`, `nilCastDefault`, `coercibleTo`; `localDefault(file, typ)` và nil cast dùng chung; default mang `source.file` (local, graph field, tuple field) để resolve enum/nominal đúng file khai báo. `binding_types.go` nhận `nil as T` cho mọi T; `control.go` dùng `coercibleTo` cho loop/if/index.
  - **Enum carrier (`D-021`):** `enumLiteralCarrier`/`enumCarrierKind`/`enumBaseName` suy loại từ literal member (string/Color/int, trộn = invalid); `scalarColor = 87`; `projectEnumType`/`enumElement`/EditorGen dùng chung carrier; fixture `colorenum` (`#RRGGBB`/`#RRGGBBAA`, enum không `[element]`).
  - **Operand role (`D-020`):** `generation.inferOperandRole` suy `EventID`/`PropID` từ signature thư viện; `HarvestRegistry` merge reviewed `p.Roles` (chỉ cho API không có declaration như `GetReplicationData`/`SetReplicationData`) và fail-closed khi drift/xung đột/unknown API; `dialect.Validate` chỉ validate entry; `profileOperandRoles` đọc `p.Roles()`.
  - **Event witness/erased generics (`D-023`):** `bindEventTypeWitness` binder dùng chung cho `bindEventTypes` (chuyển vào `witness.go`, xóa dead `bindStockEventTypes`); `bindAssemblyGenerics` bind canonical `List`/`Map` erased family ID cả khi assembly không có declaration, xung đột tên/shape fail-closed; fixture `dualevents` (2 file khai báo cùng event), `eventvisibility` (trùng ẩn khác signature chỉ visible tại site mới phải khớp), `qualifiedevent` (event trong type `Types.ModeChanged`), `controlconditions`, `localdefaults`, `nilcast`.
  - **Event ID theo declaration site:** `allocResult.eventSites`/`eventID(file, name)` cho event trùng tên giữa file; `emit.go` dùng `alloc.eventID`; `Store`/listeners/`sameParamTypes` so type theo file; `canonical.go` bỏ ambiguity check cho `eventSpace` (cùng tên khác site ID hợp lệ); `validate.go` `ComponentItems` chấp nhận enum ID (khớp stock, ví dụ `Mutation`).
  - **Enum element representation (chưa xong hoàn toàn):** thử boxed int64 cho mọi element-enum member làm fail corpus (`collectionwrites`/`generation` default cần plain int), đã revert; xem mục còn lại bên dưới.
- **Kết quả (2026-12-18):**
  - **Corpus T2:** `TestParityCorpusWithStock` **28/28 PASS** 43.97 s (thêm 8 fixture: `colorenum`, `controlconditions`, `dualevents`, `eventvisibility`, `localdefaults`, `multilinestring`, `nilcast`, `qualifiedevent`).
  - **PVZ T2:** `TestParityProjectWithStock` **PASS** 129.07 s.
  - **fish-it T2:** trước đây reject 94 diagnostics; sau thay đổi **emitter accept, bundle valid, 526 file**; canonical parity **524/526 graph equal**, còn **2 graph khác**:
    1. `_Scripts/ConsumableShop/Global/GlobalConsumableShop.fcg` (line 47 `Math.Next(seed, minAmt, maxAmt + 1);` statement call): stock `FuncCaller.ReturnType = 3` (`int`), candidate `18446744073709551614` (`retSub`). Nguyên nhân: rule `f.builtin && ir.mode != callExpression → retSub` trong `lowerCall` (xem mục next).
    2. `_Scripts/Global/TeleportManager.fcg` (line 369 `FilterLevelObjects(LevelObjectType.Car)` truyền vào `DefLocalVar`): stock argument enum element `Car=412` là boxed int64 (`16/17` IsInt64/Int64Value), candidate plain int (`5`: 412). Trong khi đó element-enum ở **default value** (graph field/local/map default, fixture `collectionwrites`) stock lại emit plain int — cần rule theo ngữ cảnh value-use vs compile-time default, không phải một biểu diễn duy nhất.
  - **Tests đơn vị:** `TestEnumCarrierInference`, `TestEnumCarrierRejectsMixedKinds`, `TestCoercibleControlTypes`, `TestInferOperandRoleFromSignatures`, `TestBindAssemblyGenericsBindsErasedFamilies` PASS; `go test ./compiler/internal/{generation,dialect,validate}` PASS.
  - **Golden:** `RegistryHash` đổi do `Registry.Roles` có thêm role suy luận; cập nhật `identity.registryHash` (`bb8ee063...`) + `identity.key` (`9d3f639c...`) trong `compiler/testdata/golden/mini-synthetic.json` (proof files/manifest giữ nguyên); `TestGoldenMiniSynthetic`/`TestGoldenMiniHermetic` PASS.
  - **Lưu ý gỡ debug:** probe tạm `zz_debug_test.go` đã xóa; cache debug còn ở `C:\Users\N0BODY\AppData\Local\Temp\opencode\fish-parity-debug` (stock `compiled` + bundle cho fish-it, corpus debug tách thư mục con theo fixture) — có thể tái tạo theo mô tả trong `.agents/HANDOFF.md`.
- **Kết luận:** P4 increment 2 hoàn tất phần generic (type model, operand role, enum carrier, event witness, multi-line string) với corpus 28/28 + PVZ xanh; fish-it chỉ còn 2 graph lệch thuộc hai quy tắc value-context cụ thể (statement-call return type của builtin, element-enum argument boxing) — ghi rõ trong handoff thay vì vá cục bộ. Chưa chạy T3 Studio thủ công; DigAPet/Bee-Swarm vẫn blocked thiếu EditorGen.
- **Fixture/test/ADR cập nhật:** `compiler/internal/compiler/{type_model.go,type_model_test.go,enums.go,alloc.go,ast.go,binding.go,binding_types.go,canonical.go,control.go,editorgen.go,emit.go,emitgraph.go,listeners.go,manifest.go,parity_compare.go,replication.go,resource.go,source_types.go,tuple_assembly.go,tuple_assembly_test.go,tuple_fields.go,witness.go,emit_lower.go}`, `compiler/internal/compiler/parser/grammar/FCGLexer.g4` + `parser/lexer/fcg_lexer.go`, `compiler/internal/{dialect/dialect.go,generation/registry.go,generation/registry_test.go,validate/validate.go}`, `compiler/testdata/corpus/{colorenum,controlconditions,dualevents,eventvisibility,localdefaults,multilinestring,nilcast,qualifiedevent}/`; `DECISIONS.md` (`D-019`..`D-023`); `CONTEXT.md`; `CHANGELOG.md`; `MASTER-PLAN.md`; `TRACEABILITY.md`; `PHASE-3-PERFORMANCE-INCREMENTAL.md`; `compiler/README.md`; `.agents/HANDOFF.md`.

## E-016 — Rewrite lát cắt 1, parity caller và operand OB56

- **Ngày:** 2026-12-18. Stock `fccompile_external_OB56.exe` SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c`.
- **Probe:** `calleroperand` và `invalid-enum-assembly` xác nhận return của caller bị bỏ, setter `retSub`, `object` không có return field, `entity<Component>` trỏ runtime entity ID, enum boxed/scalar theo carrier, và reject integer ngoài `int32` ở enum assembly. Fixture dương cũng so read/compute/write cho indexed `int64`, `Number` và `string`.
- **Kết quả:** PlantsVsZombiesFCC, DigAPet và fish-it pass canonical. Hai diff fish-it ở E-015 đã hết. Corpus 29/29, implicit enum, reject 4/4, mutation 48 pass và 6 ca không áp dụng. Chạy trên source/EditorGen bản sao. Lượt mutation dùng trực tiếp EditorGen live gặp `invalid_uid_seed`; chạy lại với bản đóng băng pass.
- **Đối chiếu:** [D-024](DECISIONS.md#d-024--caller-và-operand-mang-ngữ-nghĩa-đã-bind-vào-abi-ob56) và [ma trận snapshot trong plan](../plan/PHASE-4-COMPILER-REWRITE.md#kết-quả-lát-cắt-1-ngày-2026-12-18). Chưa chạy Studio T3.

## E-017 — Registry khai báo và parity OB56

- Ngày 2026-12-18. Dùng stock OB56 SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c` và cùng ba snapshot ở E-016.
- T2 canonical pass PlantsVsZombiesFCC (90,57 s), DigAPet (102,05 s), fish-it (107,28 s). Corpus 32/32, implicit enum, reject 7/7 và 48 mutation áp dụng được đều pass. Các test reject mới kiểm cả mã chẩn đoán của stock và emitter.
- Probe xác nhận alias lồng có type ẩn danh, project alias erase thành `object` trong chữ ký graph, readonly attributes 36, cạnh `[combine]` và platform của listener. `typeof` project trả ID tương ứng, unknown trả boxed `-1`. Probe generic lồng có proof cold và warm trùng nhau ở emitter; canonical witness toàn đường nằm ở lát cắt 3.
- `TestParityBuiltinEnumRegistryWithReviewedProfile` tái sinh và so 1.325 payload cùng carrier. Bảng xuất SHA-256 `9cf31a6a38aa35f33a92010f702565e236793dc0a2b26deaf2a407bf5ca69149`. Log corpus, JSON và manifest hash của các snapshot nằm ngoài Git tại `evidence/oracle/2026-12-18/compiler-rewrite-slice2/`. Studio T3 chưa chạy. [D-025](DECISIONS.md#d-025--registry-khai-báo-chung-cho-fcc-và-editorgen).

## E-018 — Witness TypeID và ma trận full/incremental OB56

- Ngày 2026-12-18. Oracle OB56 SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c`. Ba dự án dùng cùng manifest nguồn và EditorGen đã đóng băng ở E-016.
- Probe đối chiếu TypeID của generic trong đối số, list, map, local, phép gán, return và default graph/assembly. `typeof(List<int>)` dùng cùng ID với event parameter `List<int>` trong một generation. `typeof(entity<C>)` khớp ID của return `entity<C>`; component ID chính là dependency trong manifest, kể cả khi entity lồng trong list. Hai tên chưa resolve khác nhau trong `List<T>` tạo hai shape khác nhau. Một tên chưa resolve đứng một mình trả boxed `-1`.
- Stock xác nhận default assembly `int64 = 5` nằm ở field số nguyên thường và string default giải escape `\n`. Validator/comparator giữ field presence và không đổi miền của các boxed số thường. Probe sửa cặp owner/property dùng hai owner có thật kiểm cả graph operand lẫn manifest.
- Ma trận sửa đúng một function body trên bản sao, giữ nguyên interface và dùng lại baseline cache cho từng worker count 1/2/4/8. So graph, assembly, manifest, bundle proof, identity, diagnostics và validation với full compile trên cùng input đã sửa. Đối chứng kiểu thiếu phải bị từ chối sau khi chuyển chiếu ABI vào pha cấp ID. [Quyết định D-026](DECISIONS.md#d-026--witness-type-operand-theo-vị-trí-trên-wire).
- Kết quả cuối trên snapshot đã pin là canonical parity cho PlantsVsZombiesFCC (326 file), DigAPet (257 file) và fish-it (526 file). Tất cả 12 cặp full/incremental giống từng byte. Mỗi cấu hình warm-edit có một L2 miss và lần lượt 315, 255, 501 hit theo project. Corpus 33/33, reject 8/8, implicit enum và 48 mutation áp dụng được đều pass. Raw profile và test log nằm ở `evidence/oracle/2026-12-18/compiler-rewrite-slice3/`. Studio T3 chưa chạy.

## E-019 - Audit toàn bộ compiler OB56: phần chưa generic và spec tái cấu trúc

- **Ngày:** 2026-12-18. **Phạm vi:** audit tĩnh production `compiler/internal`, `compiler/backend`, `compiler/contract` (loại parser generated và test), đối chiếu evidence REA/Ghidra/probe đã chốt (E-014..E-018, D-019..D-026). Chưa chạy probe mới, chưa sửa code compiler; Publish vẫn stock direct.
- **Kết quả:** không thấy nhánh `.go` chọn ngữ nghĩa theo tên project/fixture. Còn 8 nhóm P0 (conversion theo text gồm `string` nhận mọi kiểu, cast literal khác carrier thành `"0"`, runtime-cast theo danh sách primitive, `editorEnumCast` nhận mọi runtime value; enum boxing theo tên element `Type/EventID/Property/int64`; prelude fallback vượt import; overload không xếp hạng và default arg chỉ literal/nil; function value đòi EditorGen; TypeID lookup theo thứ tự name-index và unresolved rơi về 0; comparator tự khai `idFields/unordered/distinctEventRules` và ngưỡng witness theo `Symbol.Seed`; fingerprint thiếu `UGCMetaTypeMap.bytes`), 13 nhóm P1 (scalar ID/opcode/intrinsic theo hằng số tay và tên file-API, operator return hardcode, `out` ép string, literal encoder theo text, nullability theo tên, parse collection theo text, identity kiểu hàm fallback text, import theo basename, force-export/resource-key theo luật hẹp, graph ID tổng hợp khi thiếu EditorGen, storage projection theo tên) và nhóm P2 gom schema/nhãn/path về một nguồn. Chi tiết và spec đích (registry hợp nhất, TypeRef đã resolve, ConversionMatrix, lớp ABI theo WireSlot, ID phase chỉ từ tham chiếu, fingerprint đầy đủ): [audit](../plan/PHASE-4-COMPILER-AUDIT.md).
- **Giới hạn:** các điểm `assignmentCheckWithContext 0x8319a0`, xếp hạng overload `0x855c20/0x867080`, prelude theo từng thư viện, cast literal khác carrier, `out` không phải string, stock có đọc `UGCMetaTypeMap.bytes` không — cần probe/REA tiếp trước khi sửa code; chưa đủ bằng chứng thì giữ fail-closed. Baseline giữ nguyên: PVZFCC 326, DigAPet 257, fish-it 526, LethalRun 116 file canonical parity; corpus 33/33, reject 8/8, carrier 18+18, mutation 48.
- **Tài liệu cập nhật:** `.agents/plan/PHASE-4-COMPILER-AUDIT.md` (mới), `PHASE-4-COMPILER-REWRITE.md` (mục audit), `DECISIONS.md` (D-027), `README.md` (mục plan). Quyết định: [D-027](DECISIONS.md#d-027--phân-loại-abi-metadata-derived-và-heuristic-trong-audit-compiler).

## E-020 - Probe P0: assignmentCheck, overload/default, prelude của OB56

- **Ngày:** 2026-12-18. REA/Ghidra trên `fccompile_external_OB56.exe` SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c` + black-box stock/candidate trên EditorGen fish-it bản sao. Raw (pseudocode, script, JSON) ngoài Git tại `evidence/oracle/2026-12-18/compiler-p0-probe/`.
- **REA:** `assignmentCheckWithContext` (`0x8319a0`): unwrap → same theo ID → cặp ID đặc biệt (`BigFloat 69`←int/int64/float, `float 4`←int, `int64 108`←int, `int 3`←`Type 1027`, `ScriptID/GraphID 286`←`Static* 287`, `string 5`←mọi kiểu) → subclass/combine/enum-element (khi không virtual/alias trong suốt) → nil `-2` + `IsNullable` (`0x831000`: enum=false, còn lại !`[notnull]`) → entity unwrap đệ quy, `List<object>` nhận tuple, generic container đệ quy theo tham số → alias match / funcpoint sign match. `containerAssignmentCheckWithContext` (`0x832fc0`) cấm expected ID 69 khác actual (nên `List<BigFloat>`≠`List<int>` nhưng `List<Number>` qua alias union vẫn nhận).
- **Call resolution:** `ParseFuncCallExpr2FuncCaller` (`0x855c20`) không có xếp hạng overload — tên giải quyết trước (`ParseNoDomainIdentifier2ValueData` `0x861bc0` → `GetOtherIdentifierFromCache`/`GetIdentifierFromCache`: ≥2 package cùng identifier → `Error_IdentifierAmbiguous`), mỗi (file,name) đúng một header; `ParseArguments2ValueArray` (`0x8664a0`) điền default cloneable cho formal thiếu ở cuối (trừ FuncPoint caller); `CheckFuncCallExprValid` (`0x867080`) chốt số lượng + `assignmentCheck` từng đối số.
- **Đối chiếu:** hai vòng probe (73 + 54 ca). Khớp: ma trận strict argument/local (float/int64/bool/Number/string, container, nil), return permissive (mọi cặp vòng 1), literal cast số sai carrier ra `0`, default `ColorGet`, ambiguous hai package cùng reject, type-position global (`Color`, `Vector3`). **Lệch thật (chưa sửa):** V-01 strict thiếu cặp `int`←`Type`, `ScriptID`←`StaticScriptID`, `BigFloat`←`int`/`int64` (stock accept, candidate reject); V-02 literal cast sang bool/string/int khác loại (stock accept, candidate reject, wire chưa kiểm chứng); V-03 `int as tuple` (stock reject `Error_TupleCastSourceInvalid`, candidate accept); V-04 prelude identifier (`LevelObjectType.Car`, `Next` trần không import: stock reject, candidate accept).
- **Tài liệu cập nhật:** mục 7 của [audit compiler](../plan/PHASE-4-COMPILER-AUDIT.md#7-kết-quả-probe-p0-ngày-2026-12-18-rea--black-box-e-020); [D-028](DECISIONS.md#d-028--hai-cơ-chế-conversion-và-resolution-theo-tên-trước-khi-kiểm-kiểu). Chưa sửa code compiler; hàng sửa V-01..V-04 chờ duyệt ở lượt implement.

## E-021 - Probe vòng 3: operator, compound, control, literal và inference OB56

- **Ngày:** 2026-12-18. REA/Ghidra (`isAliasMatchWithContext 0x831240`, `_ExitVarModify 0x87aca0`) + black-box stock/candidate 225 ca vòng 3 và 16 ca vòng 4, oracle `3349e38d...`, EditorGen fish-it bản sao. Raw ngoài Git tại `evidence/oracle/2026-12-18/compiler-p0-probe/`.
- **REA:** `_ExitVarModify` kiểm `assignmentCheck` trước, reject readonly, rồi phát theo họ đích — local/FieldDefinition dùng `StrConcatHeaderDecl` cho nối chuỗi, PropertyDefinition dùng `Arithmetic`/`BitwiseCommon`/`StrConcat` theo `ModifyType`, List/Map và Vector2/Vector3 dùng setter riêng theo trục. `isAliasMatchWithContext` đệ quy `assignmentCheck` theo từng nhánh accept/intersection.
- **Lệch thật (37 ca):** W-01 literal nguyên ngoài int32 và literal int64 ở return bị stock đóng hộp int64 (field 16/17, đã giải mã từ output hai phía) còn candidate ghi field 5; W-02 BigFloat chưa là số ở biểu thức (`Number+BigFloat`, `-BigFloat`...), compound và container (`List<BigFloat>{1}`), đồng thời `int64+float` stock reject còn candidate accept; W-03 compound string (`string+=int/bool/object/nil`, graph-field/property `string+=int`) stock accept qua StrConcat, candidate reject theo mode số; W-04 cặp strict `BigFloat←int/int64`, `int←Type`, `ScriptID←StaticScriptID` thiếu ở assignment statement; W-05 vòng for nhận float/Number và reject int64/BigFloat ở stock, candidate ngược lại với int64/float, và `break` trong anon function trong loop stock accept còn candidate reject; W-06 hex float và color rút gọn `#abc/#abcd` stock accept candidate reject, escape chỉ lệch ở `\0` (stock lexer reject); W-07 `var z = nil` stock accept, `var xs = {}` không expected stock reject `Error_GenericMissTypeDecl` còn candidate accept; W-08 gán anon sai chữ ký stock accept candidate reject; W-09 thiếu return và trùng graph field candidate accept thừa.
- **Đã khớp:** truthiness/`!` mọi kiểu, logic chỉ bool, ordering chỉ số, bitwise chỉ int, vector/tuple/key strict, range string/tuple reject, shadow/use-before-decl reject, entity strict, payload dispatch event không bị kiểm ở cả hai phía, async sai reject cả hai.
- **Tài liệu cập nhật:** mục 8 của [audit compiler](../plan/PHASE-4-COMPILER-AUDIT.md#8-kết-quả-probe-vòng-3-ngày-2026-12-18-e-021); [D-029](DECISIONS.md#d-029--miền-số-theo-toán-tử-literal-theo-biên-độ-và-modify-theo-họ-đích). Chưa sửa code compiler.

## E-022 - Sửa toàn bộ lệch V/W từ probe P0 và vòng 3

- **Ngày:** 2026-12-18. Sau E-020/E-021, áp dụng toàn bộ sửa trong compiler Go bằng `tools.edit` (không sửa bằng script), kèm probe kiểm chứng 5/5b/6/7/8/9 và chạy lại probe 3 (225 ca). Raw ngoài Git tại `evidence/oracle/2026-12-18/compiler-p0-probe/`.
- **Đã sửa:** cặp strict theo TypeID dùng chung mọi ngữ cảnh strict (BigFloat chặn trong container); miền Arithmetic int/float/Number/BigFloat (int64 chỉ còn trong indexed compound), `%` loại BigFloat, ordering thêm BigFloat; compound string qua StrConcat, Number/BigFloat qua setter mode; literal nguyên đóng hộp int64 theo biên độ ngoài int32; BigFloat encoder mantissa×10^exponent (parity-equal cho 0/1/2/-1/1.5/0.25/100/1000); cast literal khác carrier về 0 của carrier đích (cast sang BigFloat: stock crash exit 2, candidate reject); tuple cast chỉ từ object/List<object>; bỏ prelude cho API/enum identifier; enum boxing theo ID/carrier; loop domain int/float/Number; break/continue trong anon function trong loop thừa hưởng loop context (parity-equal); hex float qua remap token + vá tay BasicLit/Float_ (jar ANTLR không có trong máy, grammar đã cập nhật chờ regen); color 3/4 ký tự mở rộng nibble; `\0` trong chuỗi bị reject; `var z = nil` storage `-2`; empty literal không expected bị reject; gán anon không kiểm chữ ký; thiếu return và trùng graph field bị reject; fingerprint thêm `UGCMetaTypeMap.bytes` vào pin profile + golden identity.
- **Gate:** `crafttool verify --skip-format` OK; corpus + reject + implicit enum (EditorGen PVZ) OK; carrier metadata/identity OK; mutation full OK; parity bốn project OK (PVZ 323 file checkout hiện tại, DigAPet 257, fish-it 526, LethalRun 116). Probe 3 chạy lại: 37 lệch → 3 (hex float, `string++`, break-in-anon), cả ba đóng bằng probe 8/9 với parity-equal hoặc reject khớp.
- **Còn lại:** regen parser chính thức khi có jar ANTLR 4.9.3; tái cấu trúc A-06/A-07/B-02 chưa làm vì không đổi hành vi đã chứng minh. Quyết định: [D-030](DECISIONS.md#d-030--đóng-toàn-bộ-lệch-probe-bằng-miền-đã-chốt-không-nới-heuristic-ngoài-bằng-chứng). Chi tiết: [audit mục 9](../plan/PHASE-4-COMPILER-AUDIT.md#9-đợt-sửa-toàn-bộ-lệch-vòng-3-ngày-2026-12-18-e-022).

## E-023 - Đóng A-05/B-02 và thu hẹp cấu trúc còn lại

- **Ngày:** 2026-12-18. Trên nền E-022: bỏ điều kiện EditorGen trong `bindFunctionValue`/`graphImport` (dùng `candidateGraphID`), gom hằng opcode/sentinel về `compiler/internal/compiler/opcodes.go` (kèm đặt tên hằng 94).
- **Thu hẹp có chủ đích:** A-06/A-07/B-01/B-03/B-13 giữ nguyên với lý do ở [audit mục 10](../plan/PHASE-4-COMPILER-AUDIT.md#10-đóng-nốt-a-05b-02-và-thu-hẹp-phạm-vi-cấu-trúc-còn-lại-ngày-2026-12-18-e-023) (pin drift đã chặn, không đổi hành vi đã parity, rủi ro hồi quy của tái cấu trúc TypeRef/schema). Jar ANTLR 4.9.3 không có trên máy; regen parser chính thức hoãn tới khi có jar, hex float hiện parity-equal nhờ remap token + vá tay.
- **Gate:** `crafttool verify --skip-format` OK; parity bốn project trên code cuối equal (PVZ 323, DigAPet 257, fish-it 526, LethalRun 116). Probe 3 toàn bộ chạy lại trên code cuối: DIVERGENT (0). Quyết định: [D-031](DECISIONS.md#d-031--thu-hẹp-phạm-vi-cấu-trúc-a-06a-07b-01b-03b-13-sau-khi-đóng-lệch-hành-vi).

## E-024 - Regen parser chính thức bằng ANTLR 4.9.3

- **Ngày:** 2026-12-18. Jar `antlr-4.9.3-complete.jar` tải từ `antlr.org/download` (3,508,089 byte, chạy trên JDK hiện có) vì profile cũ `N0BODY` không còn trên máy; regen `FCGLexer.g4`/`FCGParser.g4` (đã gồm HEX_FLOAT_LIT trong `float_`) ra `parser/lexer/fcg_lexer.go` và `parser/gen/{fcg_parser,fcgparser_listener,fcgparser_base_listener}.go`, đổi package (`lexer`/`gen`) và import về `craftland/compiler/internal/compiler/parser/antlr`.
- **Dọn vá tay:** gỡ hand-patch `BasicLit`/`Float_` trong generated parser, wrapper remap HEX_FLOAT_LIT→FLOAT_LIT trong `parser/source.go` và `SetTokenType` trong fork `parser/antlr/token.go` (đã `gofmt -w`).
- **Gate:** `go vet` sạch; `crafttool verify --skip-format` OK; corpus parity (EditorGen PVZ) OK; probe 8 parity-equal cho `0x1p4`, `-0x1p4`, `0x1.8p1`, `#abc`, `#abcd`; `string++` và break-in-anon khớp accept/reject như stock. Còn hai warning ANTLR cũ (146: OTHER match empty, 154: statementList optional) — tồn tại từ trước, không đổi hành vi.
- **Tài liệu cập nhật:** audit mục 10 (điểm Parser), [D-032](DECISIONS.md#d-032--regen-parser-chính-thức-bằng-jar-antlr-493-tải-từ-nguồn-chính-thức); jar nằm ngoài Git tại `Temp/opencode/cc12-antlr-spike/` trên máy này.

## E-025 - B-01: validate scalar IDs từ mirror đã pin

- **Ngày:** 2026-12-18. `validateBuiltinScalars` trong `emit.go` đối chiếu `TypesByName` với bảng kỳ vọng OB56 (`object=0, bool=2, int=3, float=4, string=5, Vector3=6, Color=87, int64=108, Vector2=159, Component=164`) tại `loadBuiltinSymbol` và `decodeBuiltinSymbol`; scalar bắt buộc thiếu hoặc lệch ID đều fail-closed, Vector2/Color/Component optional cho hermetic fixture tối thiểu nhưng lệch khi có mặt vẫn reject. Không đổi cache format/golden identity.
- **Kiểm chứng:** test tạm một lần (xóa sau khi chạy) cho thấy `int=999` bị reject với thông điệp pinned id, thiếu `float` bị reject, optional `Color=42` bị reject; `crafttool verify --skip-format` OK; corpus + reject + carrier + implicit enum (EditorGen PVZ) OK trên cùng code.
- **Tài liệu cập nhật:** audit mục 10 (điểm B-01), [D-033](DECISIONS.md#d-033--scalar-id-được-validate-từ-mirror-đã-pin-b01). Các mục A-06/A-07/B-03/B-13 vẫn theo thu hẹp D-031 cho tới khi có đợt tái cấu trúc riêng.

## E-026 - B-13 derive Property carrier và guard schema A-07

- **Ngày:** 2026-12-18. `storageTypeIDAt` lấy carrier int64 cho `Property` từ `TypesByName["int64"]` (fallback `scalarInt64`); `pinnedScalars` thêm optional `Type=1027`, `EventID=358`, `Property=180`. `TestCanonicalIDFieldsCoverSchema` mở rộng: mọi entry `unordered` phải tồn tại trong schema và là collection (KMsg/KPacked).
- **Gate:** `go vet` sạch; `TestCanonicalIDFieldsCoverSchema` + `TestEmitAssemblySynthetic` PASS; `crafttool verify --skip-format` OK; corpus + reject parity (EditorGen PVZ) OK. Quyết định: [D-034](DECISIONS.md#d-034--storage-property-derive-từ-mirror-và-guard-schema-comparator).

## E-027 - A-07 hằng field từ compwire và B-13 nhận diện theo danh tính đã resolve

- **Ngày:** 2026-12-18. Bổ sung hằng field còn thiếu trong `compiler/internal/compwire/access.go` (`AssemblyFieldCustomAPIData=4`, `EnumTypeFieldItemTypeID=2`, `TypeCompFieldAddables=3`, `TypeCompFieldMutuallyExclusives=4`, `CustomAPIFieldID=2`) và refactor `idFields`/`unordered` trong `canonical.go` dùng toàn bộ hằng `wire.*` thay số trần. `storageTypeIDAt` nhận diện funcpoint qua khai báo đã resolve và Property qua ID đã resolve so với mirror, text chỉ còn fallback.
- **Gate:** `go vet` sạch; `TestCanonicalIDFieldsCoverSchema` PASS; `crafttool verify --skip-format` OK (sau `gofmt -w access.go`); corpus + reject parity (EditorGen PVZ) OK. Quyết định: [D-035](DECISIONS.md#d-035--hằng-field-một-nguồn-từ-compwire-và-nhận-diện-theo-danh-tính-đã-resolve).

## E-028 - Rewrite lát cắt: sourceType qua storage và comparator sinh từ compwire

- **Ngày:** 2026-12-18. `compwire.IDFieldSpaces` trở thành nguồn phân loại ID-space; `canonical.go` sinh `idFields` từ dữ liệu đó (`buildIDFields`). `boundGraphField.typSource` mang `sourceType` xuyên symbol phase; `storageTypeIDFor` dùng `functionSignature`/ `sourceType.collection()` từ node đã parse cho storage của return/local/param/field, text chỉ còn fallback. `validateIntrinsics` đối chiếu bảng collection/vector intrinsic với mirror đã pin tại load/decode.
- **Gate:** `go vet` sạch; `crafttool verify --skip-format` OK; corpus + reject parity (EditorGen PVZ) OK; parity bốn project trên code cuối equal (PVZ 323, DigAPet 257, fish-it 526, LethalRun 116). Quyết định: [D-036](DECISIONS.md#d-036--lát-cắt-rewrite-typref-qua-storage-và-id-space-sinh-từ-schema).

## E-029 - Thu hẹp fallback text trong storage và vector dispatch theo TypeID

- **Ngày:** 2026-12-18. `storageTypeIDFor`: prefix `func(` chỉ còn khi `t.node == nil` (có node thì `functionSignature` quyết định); fallback text `Property` chỉ còn khi mirror thiếu hẳn `Property`. Vector intrinsic dispatch qua `vectorABIFor`: nhận diện Vector2/Vector3 theo TypeID đã resolve trong mirror đã pin, text keyword chỉ là fallback cho hermetic tối thiểu.
- **Gate:** `go vet` sạch; `crafttool verify --skip-format` OK; corpus + reject parity (EditorGen PVZ) OK; parity bốn project trên code cuối equal (PVZ 323, DigAPet 257, fish-it 526, LethalRun 116). Quyết định: [D-037](DECISIONS.md#d-037--fallback-text-chỉ-còn-khi-thiếu-node-hoặc-thiếu-mirror).

## E-030 - Xóa fallback text cuối trong storage và derive Number từ mirror

- **Ngày:** 2026-12-18. Xóa wrapper chết `storageTypeID/storageTypeIDAt` (không còn call site) để đường storage duy nhất là `storageTypeIDFor(file, sourceType)`; xóa fallback prefix `func(` và fallback text `Property` — func/Property được nhận diện bằng `functionSignature`/ID đã resolve, thiếu dữ liệu thì đi tiếp lỗi unresolved thay vì đoán theo text. `numberTypeID()` derive carrier Number từ `TypesByName["Number"]` của mirror đã pin (fallback scoped lookup khi mirror tối thiểu thiếu). Native collection APIs (`ListGetElement`...) chỉ tồn tại trong mirror, không có `.fcc` decl nên không có chữ ký nguồn để resolve — bảng tên đã được `validateIntrinsics` đối chiếu với mirror ở mỗi lần nạp (E-028).
- **Gate:** `go vet` sạch; `crafttool verify --skip-format` OK; corpus + reject parity (EditorGen PVZ) OK; parity bốn project trên code cuối equal (PVZ 323, DigAPet 257, fish-it 526, LethalRun 116). Quyết định: [D-038](DECISIONS.md#d-038--đường-storage-duy-nhất-mang-sourcetype-không-còn-fallback-text).

## E-031 - Mang sourceType qua assembly emit typeIDOf

- **Ngày:** 2026-12-18. Thêm `emitCtx.typeIDOfSource(sourceType)`: derived theo spelling, collection/entity nhận diện từ node đã parse (`sourceType.collection()`, `entityInnerSource`), còn lại qua scoped `namedTypeID` trong `baseTypeIDOf`. Các call site assembly chuyển sang bản mang node: event params (`emit.go`), component/tuple property types (`assemblyPropertyTypeFor`), alias leaves/children (`aliases.go`, node là nút alias tương ứng). Wrapper `assemblyPropertyType(text)` đã xóa; `rg` không còn call site text cho các điểm này.
- **Gate:** `go vet` sạch; `crafttool verify --skip-format` OK; corpus + reject parity (EditorGen PVZ) OK; parity bốn project trên code cuối equal (PVZ 323, DigAPet 257, fish-it 526, LethalRun 116). Quyết định: [D-039](DECISIONS.md#d-039--assembly-emit-resolution-mang-sourcetype).

## E-032 - baseTypeIDOf chỉ còn scoped lookup; entity/List/Map qua typeIDOfSource

- **Ngày:** 2026-12-18. Nhánh text `entity<>`/`List<>`/`Map<>` chuyển khỏi `baseTypeIDOf` vào cuối `typeIDOfSource` (đường mang `sourceType`, xử lý spelling cấu trúc từ dữ liệu đã bind như derived parts/erased/EditorGen carrier); `derivedTypeOf` parts và resolver trong storage đi qua `typeIDOfSource`; `typeIDFor` không còn rút gọn về text. `baseTypeIDOf` giờ chỉ gồm scoped `namedTypeID`, bare fallback site-less (witness/manifest không file) và unresolved — một call site duy nhất từ `typeIDOfSource`.
- **Gate:** `go vet` sạch; `crafttool verify --skip-format` OK; corpus + reject parity (EditorGen PVZ) OK; parity bốn project trên code cuối equal (PVZ 323, DigAPet 257, fish-it 526, LethalRun 116). Quyết định: [D-040](DECISIONS.md#d-040--basetypeidof-scoped-only-structural-spelling-qua-typeidofsource).

## E-033 - Xóa bare fallback site-less trong baseTypeIDOf

- **Ngày:** 2026-12-18. Manifest và type-operand witness vốn đã gán `emit.file` trong vòng lặp trước mỗi lần emit; test tổng hợp `TestEmitAssemblySynthetic` được mang `idx` vào `emitCtx`. Nhờ đó khối bare-name fallback (`TypesByName/EnumsByName/alloc.Types/editor.types` theo tên trần) trong `baseTypeIDOf` không còn đường tới và bị xóa: mọi resolution phải qua scoped `namedTypeID` hoặc unresolved fail-closed.
- **Gate:** `go vet` sạch; `TestEmitAssemblySynthetic` PASS; `crafttool verify --skip-format` OK; corpus + reject parity (EditorGen PVZ) OK; parity bốn project trên code cuối equal (PVZ 323, DigAPet 257, fish-it 526, LethalRun 116). Quyết định: [D-041](DECISIONS.md#d-041--xóa-bare-fallback-site-less-khi-mọi-emitctx-đã-mang-site).

## E-034 - Collection intrinsic resolve theo chữ ký khi có decl nguồn

- **Ngày:** 2026-12-18. `collectionAPIID` resolve read/write intrinsic theo chữ ký (số tham số + kiểu receiver erased + ID phải khớp mirror) khi ứng viên có `.fcc` decl trong thư viện đích; sai shape/khác ID thì fail-closed. Bằng chứng native: `ListGetElement` chỉ xuất hiện trong `BuiltinSymbol.json` (dòng 29604), không có decl nào trong toàn bộ cây `.fcc` của release OB56 — với các API đó resolver dùng entry mirror đã đối chiếu bởi `validateIntrinsics` (E-028).
- **Gate:** `go vet` sạch; `crafttool verify --skip-format` OK; corpus + reject parity (EditorGen PVZ) OK; parity bốn project trên code cuối equal (PVZ 323, DigAPet 257, fish-it 526, LethalRun 116). Quyết định: [D-042](DECISIONS.md#d-042--collection-intrinsic-theo-chữ-ký-khi-có-decl-nguồn-native-thì-theo-mirror).

## E-035 - Chữ ký collection native suy từ binary stock (REA)

- **Ngày:** 2026-12-18. Người dùng không phê duyệt thu hẹp D-031/D-038 mà chọn đào sâu; REA/Ghidra trên OB56 `3349e38d...` decompile các header-decl constructor dựng sẵn chữ ký intrinsic trong stock: `ListGetElementHeaderDecl 0x834ba0` args=2 (receiver offset +0x150, `index` offset +0x90=int) return offset +0x70 (object); `ListSetElementHeaderDecl 0x834640` args=3 (+0x150, index, +0x70 object), không return; `MapSetElementHeaderDecl 0x835000` args=3 (Map offset +0x160, object key, object `value`), không return; `StrConcatHeaderDecl 0x833ca0` args=2 cùng node, return node riêng. Pseudocode thô để ngoài Git tại `evidence/oracle/2026-12-18/compiler-p0-probe/text6*.txt` + `rea-evidence-bundle2.json`; chỉ hành vi/code sạch được đưa vào production.
- **Áp dụng:** `collectionABI` mang `readParams/readReturn/writeParams` suy từ các constructor trên; `collectionAPIID` và `validateIntrinsics` đối chiếu toàn bộ chữ ký (loại + số tham số + return + không out) khi có callable, fail-closed khi lệch. Giới hạn trung thực: constructor của Map read không tìm thấy theo tên `MapGetValue` trong binary (chữ ký read của Map suy từ tính đối xứng với Map set đã decompile + parity corpus/collections); sẽ xác minh trực tiếp khi có đợt REA tiếp theo.
- **Gate:** `go vet` sạch; `crafttool verify --skip-format` OK; corpus + reject parity (EditorGen PVZ) OK; parity bốn project trên code cuối equal (PVZ 323, DigAPet 257, fish-it 526, LethalRun 116). Quyết định: [D-043](DECISIONS.md#d-043--chữ-ký-collection-native-suy-từ-binary-stock).

## E-036 - Map read constructor xác minh trực tiếp trong stock (errata E-035)

- **Ngày:** 2026-12-18. `MapGetElementHeaderDecl @0x835560` được định vị bằng biến thể tên và decompile trực tiếp bằng REA/Ghidra: file `Map.fcc`, Args.len=2 — tham số 1 tại TypeTree +0x160 (cùng node Map với MapSet receiver), tham số 2 tại +0x70 (node object, cùng offset với key/value của MapSet), ReturnType tại +0x70 (object). Chữ ký `(Map<object,object>, object) -> object` khớp đúng suy luận đối xứng ở E-035. `ParseIndexOPExpr2ValueData 0x860900` rẽ nhánh theo `IsSubClassOf(TypeNodeList/TypeNodeMap)` ở các dòng 96/133 trước khi gọi các header-decl này. Pseudocode thô và bundle REA mới để ngoài Git trong cùng thư mục evidence (`text70.txt/text71.txt/rea-evidence-bundle3.json`).
- **Gate:** xem lượt chạy lại sau errata này trên code không đổi hành vi (chỉ comment): verify + corpus/reject + parity bốn project. Quyết định: [D-044](DECISIONS.md#d-044--map-read-chữ-ký-đã-xác-minh-trực-tiếp-từ-constructor).

## E-037 - Đóng diff derived func của StealAPet (intern on-demand + witness assembly-field)

- **Ngày:** 2026-12-18. `typeIDOfSource` intern derived func class on-demand trong symbol phase (params/locals/fields dùng chung ID như stock thay vì FuncPoint carrier); `preInternAssemblyFieldTypes` intern trước freeze ở cả manifest và witness replay; comparator thêm `bindAssemblyFieldTypes` bind TypeProp func IDs theo cùng class key. Bump producer `0.1.0-r6 -> 0.1.0-r7` để invalidate cache/golden (identity golden cập nhật).
- **Gate:** StealAPet parity equal 301/301; bốn project chính equal (PVZ 323, DigAPet 257, fish-it 526, LethalRun 116); `crafttool verify` OK; corpus + reject OK. Còn lại: plantsvspet đúng 1 diff graph `Client_WeatherMgr` (local `uiWeather`: stock script-type ID 22 vs candidate derived intern) — cần truy vết bộ cấp phát script-type của stock.

## E-038 - Stock cấp script/alias type node ID bằng counter toàn cục trong MergeAlias

- **Ngày:** 2026-12-18. REA decompile `fcg_parser/src.(*AliasCompilerHelper)._MergeAlias` (`0x8251c0`, `AliasCompilerHelper.go:114`) cho thấy khi tạo alias/type node mới, stock gán `id = DAT_00f384c8 + 1` rồi ghi ngược counter toàn cục; node được bọc bằng `AliasTypeTreeNode` với `realNode` trỏ về chính nó. `EnterGraphDecl` (`0x879060`) chỉ đăng ký tên graph vào `refScriptMapping`/kiểm tra trùng, không cấp ID.
- **Ý nghĩa:** ID script/derived type ở stock phụ thuộc thứ tự duyệt/merge (allocation-order state), không phải hash nội dung. Đây là nguyên nhân cơ chế của diff còn lại ở plantsvspet (local `entity<Client_UIWeather graph>` có type ID stock 22 nhưng candidate dùng derived hash ID). Candidate chỉ an toàn khi mọi ID như vậy được bind bằng key cấu trúc chung hoặc được emit như metadata khai báo.
- **Raw:** `evidence/oracle/2026-12-18/compiler-p0-probe/text81.txt`, `text82.txt`, `rea-evidence-bundle5.json` (local, ngoài git).

## E-039 - R-01: alias/type-tree node IDs dùng global counter (GetAlias/MergeAlias)

- **Ngày:** 2026-12-18. REA decompile xác nhận cả `AliasCompilerHelper.GetAlias` (`0x824f80`, `AliasCompilerHelper.go:84`) và `_MergeAlias` (`0x8251c0`, `AliasCompilerHelper.go:114`) cấp node ID bằng `DAT_00f384c8 = DAT_00f384c8 + 1` rồi gán vào node mới. `PopOP` (`0x824d00`) gọi `_MergeAlias`.
- **Ý nghĩa:** alias/type-tree node IDs là counter toàn cục theo thứ tự build. Điều này củng cố S3: ID undeclared/derived không nên phụ thuộc comparator per-kind; cần BindingKey chung hoặc metadata bindable. plantsvspet còn 23 type-ID diffs trong 1 graph (stock small IDs như 22/100050/100053/100060/100614/100615/101074 vs candidate derived hash IDs) — đều là ID type-space chưa được bind.
- **Raw:** `evidence/oracle/2026-12-18/compiler-p0-probe/text84.txt`, `r01_EnterDeclareGraphDefFunc.txt`, `r01_GetAlias.txt`, `r01_PushType.txt`, `rea-evidence-bundle7.json`, `rea-evidence-bundle8.json` (local, ngoài git).

## Mẫu ghi mới

```text
## E-xxx — <mục tiêu ngắn>
- Ngày:
- Binary/extension/SHA:
- Câu hỏi:
- Lệnh/probe:
- Kết quả (tóm tắt, log ở evidence/...):
- Kết luận:
- Fixture/test/ADR cập nhật:
```
