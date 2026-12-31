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

## E-041 - R-04/R-05: call-mode and operand-kind entry points (REA)

## E-042 - Post-V2 project parity sweep: 6/6 equal (đóng DoD "6/6 project parity equal")

- **Ngày:** 2026-12-22
- **Môi trường:** Windows 11; Go 1.27.5; stock OB56 mặc định của `testenv.TestToolchain` (Studio `fccompile_external_OB56.exe`, hash pin `3349e38d...`); compiler tại `8bd619d` (`GeneratorVersion 0.2.0-v2`, sau landing V2-6). Projects tại `D:\Craftland Projects\<name>`, EditorGen mặc định `<project>\Temp\UGCLanguage\editorGen` (plantsvspet vừa được rebuild EditorGen trước lượt chạy này theo xác nhận của người dùng, nên không còn lệch EditorGen).
- **Mục tiêu:** chạy lại `TestParityProjectWithStock` cho cả 6 project từng đo ở baseline r7 (E-040/ROADMAP §0.1), sau đợt refactor V2-1 → V2-6 chưa từng có run ghi nhận. Đây là lần đầu plantsvspet được chạy lại kể từ fix S3 Option B (`e53d365`, D-046).
- **Lệnh (mỗi project):** `$env:FC_TEST_PROJECT = "D:\Craftland Projects\<name>"; go test -count=1 ./compiler/backend/ -run '^TestParityProjectWithStock$' -v` (test đã chuyển sang package `compiler/backend` ở V2-4c; test stage bản sao source/EditorGen ra TempDir, không ghi vào project thật).
- **Kết quả:** cả 6 **PASS canonical equal** (stock = emitter files), không diff:

  | Project            | Output files (stock = emitter) | Thời gian test |
  | ------------------ | ------------------------------ | -------------- |
  | LethalRun          | 116                            | 27.25 s        |
  | plantsvspet        | 119                            | 13.44 s        |
  | DigAPet            | 257                            | 50.91 s        |
  | StealAPet          | 320                            | 40.44 s        |
  | PlantsVsZombiesFCC | 324                            | 47.20 s        |
  | fish-it            | 526                            | 56.81 s        |

- **Kết luận:**
  - DoD của ROADMAP-COMPILER-V2 §6 "6/6 project parity equal (kể cả plantsvspet)" **đạt** trên checkout hiện tại. Diff plantsvspet (`Client_WeatherMgr.fcg`, graph-local entity type ID) đóng bằng Option B (D-046): R-01/E-040 + fix `e53d365` đã đúng; refactor V2 không phá parity ở cả 6 project.
  - Chưa sửa gì trong lượt này theo quyết định đã chốt: phần tồn đọng Track A còn mở là S6 (comparator còn witness pass, chưa thuần BindingKey — hệ quả D-046 đã ghi), R-03/S5 (luật export EditorGen thay heuristic prefix). Các hạng mục ngoài đợt: T3 Studio thủ công, P6 tự sinh EditorGenLib, lệnh crafttool `probe-oracle`/`snapshot-inspect`/`editorgen-generate`, Bee-Swarm (chưa chạy trong lượt này).

## E-043 - Lane 1: song song hoá CompareOutputs + EditorGen disk cache trong comparator

- **Ngày:** 2026-12-22
- **Môi trường:** Windows 11; Go 1.27.5; stock OB56 mặc định của `testenv.TestToolchain`; fixture gate dùng `FC_TEST_COMPILER` = Studio OB56 mặc định và `FC_TEST_EDITORGEN` = `D:\Craftland Projects\PlantsVsZombiesFCC\Temp\UGCLanguage\editorGen`; sweep dùng `FC_TEST_PROJECT` như E-042.
- **Thay đổi (chỉ `compiler/backend` + DAG guard):** (1) `bindSide` stock/emitter chạy song song (ID map và cây đã decode riêng mỗi phía; editor/builtin/index dùng chung chỉ đọc; giữ độ ưu tiên lỗi stock-first như bản tuần tự). (2) Canonical hoá assembly/graph song song theo từng file qua `canonicalCompareMaps`: mỗi job một `canonicalizer` riêng (tránh race trên `unproven`), merge `unproven` bằng union, thứ tự diff và thông điệp lỗi giữ nguyên. (3) `bindAssemblyFieldTypes` song song theo file: worker thu additions cục bộ, merge theo thứ tự file đã sort nên ngữ nghĩa xung đột của `ids.Bind` không đổi. (4) Quét witness trong `typeOperandPlans` song song theo file (chỉ đọc index/editor/allocator view). (5) `readEditorSnapshot` nhận `DiskCache` + salt (cùng subdir `_editorgen` và `EditorGenKeySalt` như pipeline) khi `SourceOptions.CacheDir` được đặt, thay cho `disk=nil` trước đây. Worker lấy từ `SourceOptions.Workers`, mặc định `NumCPU`. DAG guard thêm cạnh `backend → internal/blobcodec|incremental|parallel`.
- **Không làm trong lane này (có chủ đích):** vòng emit lại trong `typeOperandPlans` giữ tuần tự vì `alloc.Allocator` không thread-safe cho intern (chỉ `missingMu`); hứng type-operand plan ngay lúc compile thật là follow-up thiết kế riêng. Builtin symbol trong compare vẫn nạp trực tiếp chưa qua disk cache.
- **Kết quả gate:** `go vet` sạch; race trên bộ fixture parity trong repo (`TestParityMiniWithStock`, `TestCarrierIdentityWithStock`, `TestParityImplicitEnumsWithStock`, `TestRejectParityInvalidWithStock`, `TestCompareOutputs*`, `TestTypeOperand*`, `TestCanonical*`) PASS không data race; full `go test ./compiler/... ./wrapper/...` PASS (môi trường mặc định, corpus ngoài skip như trước); `crafttool verify --skip-format` OK.
- **Sweep 6 projects (đối chiếu E-042):** cả 6 vẫn PASS canonical equal (LethalRun 116, plantsvspet 119, DigAPet 257, StealAPet 320, PlantsVsZombiesFCC 324, fish-it 526). Thời gian test từng project không cải thiện đo được so với E-042 (PVZ 57.94s so với 47.20s; fish-it 61.31s so với 56.81s; DigAPet 69.09s so với 50.91s) — lượt chạy end-to-end bị chi phối bởi stock `.exe` và nhiễu AV/máy như đã ghi ở E-011/E-013, nên chưa kết luận được mức tăng tốc của riêng compare; cần micro-benchmark tách phase `CompareOutputs` để đo (follow-up).
- **Ghi chú môi trường có từ trước (không phải hồi quy lane này):** `TestParityCorpusWithStock` fail ngay ở `os.ReadDir(testdata/corpus)` khi set `FC_TEST_EDITORGEN` vì thư mục corpus ngoài git không có trên máy này (đã tìm ở repo và `D:\Craftland Projects`); ở môi trường mặc định test skip ở bước RealEditorGen trước đó. Follow-up test hygiene: đổi `Fatal` thành `Skip` khi thiếu thư mục corpus.

## E-044 - Lane 2-5: parser tay thay ANTLR trên đường production (cold PVZ ~2s)

- **Ngày:** 2026-12-22
- **Môi trường:** Windows 11; Go 1.27.5; stock OB56 mặc định của `testenv.TestToolchain`; projects tại `D:\Craftland Projects` như E-042/E-043.
- **Lane 2 (differential harness):** dump chuẩn hoá cây `syntax.Node` (kind/token/channel/vị trí) + so accept/reject; gate lexer trên 1699 file và gate cây trên 43 fixture + 23 snippet + 1656 Assets của 6 projects. Invalid input chỉ gate accept/reject (hình dạng recovery tree được phép khác).
- **Lane 3 (lexer tay, `b5ac984`):** lexer hai mode DEFAULT/MODE1 (chèn EOS kiểu Go) khớp ANTLR token-for-token (type/text/channel/line/col) trên 1699 file.
- **Lane 4 (parser tay, `94d442c`):** recursive descent đủ 124 rules của `FCGParser.g4`, precedence climbing theo thứ tự alternative ANTLR, dựng thẳng `syntax.Node` (đã decoupled khỏi ANTLR từ V2-1). Ba điểm mơ hồ được chốt bằng harness trên project thật: generic-postfix vs comparison (`<domainType>` chỉ được nhận khi token theo sau `>` không mở đầu operand mới, và bị từ chối khi type argument tự nó là generic type lồng nhau — khớp prediction của ANTLR); tuple-literal vs codeBlock (cờ ngữ cảnh `braceIsBlock` trong condition của if/while/for); `entity` trơn là `typeNotReservedWord` chứ không phải `entityT`.
- **Lane 5 (cutover, lượt này):** mọi call site production chuyển sang `parser.HandSource` — pipeline `sourceParser`, emit bundle re-read, loader EditorGen/libraries, và `generation.declarations()` viết lại trên Node (`TokenText()`; consumer duy nhất của `Params` là exact-match `EventID`/`PropID` trong `inferOperandRole` nên việc bỏ khoảng trắng kiểu `GetText()` của ANTLR không đổi hành vi). Recognizer ANTLR chuyển thành gói `internal/parser/antlroracle` chỉ dùng cho test oracle; DAG guard khoá `internal/parser` chỉ còn cạnh `syntax`. Mặc định workers của `fcbackend` đổi 1 → `NumCPU` (test pin mặc định cập nhật theo).
- **Kết quả gate sau cutover:** full `go test ./compiler/... ./wrapper/...` PASS (golden byte-identical — cây Node của parser tay khớp ANTLR nên identity/proof không đổi); race trên fixture parity trong repo PASS không data race; `crafttool verify --skip-format` OK; DAG guard PASS.
- **Đo cold compile (mode matrix PVZ, Workers=4, cache L2 miss toàn bộ):** candidate elapsed **1.65–2.61s** mỗi lượt (trước cutover ~12–17s ở cùng Workers=4 theo E-010/E-011), trong khi stock elapsed 34–41s — parity loop giờ bị chi phối bởi stock `.exe`, đúng dự đoán. Mục tiêu cold 2–5s cho PVZ 324 file đạt ngay ở Workers=4; mặc định NumCPU của fcbackend cho thêm dư địa.
- **Sweep 6 projects sau cutover:** cả 6 PASS canonical equal (LethalRun 116/18.3s, plantsvspet 119/12.9s, DigAPet 257/54.2s, StealAPet 320/48.5s, PlantsVsZombiesFCC 324/42.1s, fish-it 526/42.5s; thời gian gồm stock run nên dao động theo máy/AV, không dùng để kết luận tốc độ emitter).
- **Kết luận:** Lane 2-5 hoàn tất. Parser tay đã chứng minh mở rộng được nhờ ba khoá: `.g4` giữ làm nguồn chuẩn trong repo, ANTLR oracle đối chiếu liên tục trong test, và coverage gate trên toàn bộ Assets project thật. Chưa đụng theo thứ tự đã chốt: S6 gom comparator witness về BindingKey chung, Track C (`probe-oracle`/`snapshot-inspect`), T3 Studio thủ công, và Track D tự sinh EditorGen (REA R-03) sau parser + T3.

## E-045 - S6 lát 1: BindingKey vocabulary xuống bind zone, mọi witness pass qua BindKey

- **Ngày:** 2026-12-22
- **Thay đổi:** `BindingKey` và toàn bộ builders chuyển từ `compiler/backend` xuống `compiler/internal/bind` (nơi sở hữu `IDSpace`/`Bindings`); backend giữ type alias + builder re-export để bề mặt public không đổi. Thêm builders còn thiếu: `EventShapeBindingKey`, `GenericTypeBindingKey`, `ReceiverBindingKey`, `LocalTypeBindingKey`, `FuncReturnBindingKey`, `NamedBindingKey` (cho tên authoritative từ EditorGen/builtin registry), và một điểm apply duy nhất `bind.BindKey(ids, key, id)`.
- **Pass đã chuyển:** `bindEventTypeWitness` (event shape), `bindAssemblyFieldTypes` (derived func class), `bindReturnTypesByCallOp` (func-return theo op+name), `bindLocalVarTypeIDs` (local-type theo scope key của D-046), `BindStockReceiverTypes` (receiver singleton), `BindStockReturnTypes.record` (derived func class), `BindAssemblyGenerics.bindName` (generic family+args), `BindEditorIDs` + `BindBuiltinPropertyNames` (tên authoritative qua `NamedBindingKey`), và tên derived trong `typeOperandPlans` refs. Mọi tên được bind giữ nguyên y hệt bản trước (kể cả hậu tố stock ID trong tên func-return để tránh đụng độ liên graph) — lát này là tái cấu trúc điểm xây key, không đổi hành vi.
- **Kết quả gate:** `go vet` sạch; full `go test ./compiler/... ./wrapper/...` PASS; race trên fixture parity trong repo PASS không data race; sweep `TestParityProjectWithStock` PVZ (324) và plantsvspet (119) PASS canonical equal; `crafttool verify --skip-format` OK; DAG guard không đổi (bind zone tự chứa builders, backend đã có cạnh bind).
- **Nợ S6 còn lại (ghi nhận, chưa làm lát này):** `bindEventTypes` vẫn resolve shape bằng `bind.FindTypeShape(CleanType(p.Type))` dạng chuỗi — cần chuyển sang typed resolution từ `TypeNode` của declaration; `typeOperandPlans` vẫn emit lại để trích plan (hứng plan lúc compile thật là follow-up từ Lane 1, vướng `alloc.Allocator` không thread-safe); tên `FuncReturnBindingKey` còn nhúng số ID stock để đạt uniqueness liên graph; `BindStockReturnTypes` vẫn khớp declaration bằng position string. Mục tiêu cuối S6 (comparator không còn logic suy nghĩa riêng ngoài key builder chung) chưa đạt hoàn toàn — lát này đạt phần khung key/apply điểm chung.

## E-046 - S6-2a..2g: xoá heuristic khỏi parser/comparator bằng cơ chế phán định thống nhất

- **Ngày:** 2026-12-22
- **Bối cảnh:** audit sau Lane 5 chỉ ra các điểm heuristic theo mẫu quan sát (follow-token reject list và nested-generic reject cho generic-postfix, content-scan cho brace literals, token-shape forms cho identLiteralValue, pattern lexer đoán từ `.g4` reconstruct, tên func-return nhúng stock ID). Đợt này thay toàn bộ bằng cơ chế thống nhất: speculative parse theo thứ tự alternative của grammar, acceptance = parse sạch chạm follow-set suy ra từ grammar của rule bao ngoài, quay lui khi không đạt; tie-break cuối theo thứ tự alternative.
- **2a (ambiguity thống nhất):** `parseExprRetry(follow)` ở mọi điểm vào biểu thức (generic-first rồi quay lui thành comparison); retry tuple-prefix thu hẹp đúng phạm vi head của if/while/for với `withTupleAllowed` mở lại trong parens/args/index/braces lồng nhau. Xoá `atOperandStartReject`, `isNestedGenericType`, `braceIsBlock`.
- **2b:** bare `{...}` thử lần lượt listV → tupleV → mapV bằng `specNode` (xoá `braceLiteralKind` scan).
- **2c:** `identLiteralValue` bằng full speculation hai dạng (domainType DOT qid, rồi type_-only DOT qid) với follow-set của field value (xoá 3 token-shape forms); phủ cả base generic như `entity<Player>.Foo`.
- **2d:** differential probing hệ thống cho lexer (hàng nghìn probe số/escape/string/màu/operator ở cả ngữ cảnh MODE1): sửa type byte-escape luôn `BYTE_VALUE` khi hoà, `COLOR_HEX_LIT` chỉ là `#` + hex thuần, và error-skip theo mô hình ANTLR (viable-prefix + ký tự dead-end) cho escape hỏng, string/rune/comment chưa đóng.
- **2e:** `FuncReturnBindingKey(file, op, name)` cấu trúc theo file chứa graph, bỏ số ID stock khỏi tên binding.
- **2f:** coverage gate 124/124 kind được exercise bởi fixtures+snippets (allowlist trống); 15 kind header/decorator thiếu được bổ sung bằng snippets tương ứng.
- **2g:** differential test cho `declarations()` đối đầu trích xuất kiểu ANTLR cũ trên 8 header mẫu (kể cả spaced generic) — khớp hoàn toàn.
- **Kết quả gate:** lexer stream khớp trên 1699 file + toàn bộ probe; cây parse khớp trên 43 fixtures + 37 snippets và 1656 Assets của 6 projects; full `go test ./compiler/... ./wrapper/...` PASS; race spot (mini/carrier/compare) PASS; sweep spot PVZ (324) và DigAPet (257) PASS canonical equal; `crafttool verify --skip-format` OK.
- **Sai lệch còn chấp nhận có ghi nhận:** input mơ hồ thật sự (cả hai cách đọc đều sạch, vd `a<List<int>>(1)`) được phân giải theo thứ tự grammar thay vì config-priority của ANTLR — nằm trong nhóm accept-only của equiv gate và sẽ bị phát hiện nếu xuất hiện trong code thật; hình dạng cây recovery trên input invalid khác ANTLR (chỉ gate accept/reject). Nợ S6 còn lại: `bindEventTypes` resolve shape bằng chuỗi (`FindTypeShape(CleanType(...))`) cần chuyển sang typed resolution, và `typeOperandPlans` vẫn emit lại để trích plan (hứng plan lúc compile thật).

## E-048 - Binary thống nhất fccompiler + bundle/install + trial serve (đóng export)

- **Ngày:** 2026-12-22
- **Flag inventory của stock (dynamic):** chạy bản sao `fccompile_external_OB56.exe` (Go 1.21.13, module `fcg_parser`) trong TempDir với `-h/-help/--help/-version/--version`/flag lạ/no-args: usage của Go flag package liệt kê đủ 16 flags — routed: `-i` (string, required), `-o` (string, default `./Temp/UGCLanguage/compiled`), `-e` (string, default `./Temp/UGCLanguage//editorGen`), `-s` (string, default `.../editorGen/EditorGenSymbol.json`), `-bnd` (string), `-g`/`-d` (bool); delegated: `-c`/`-k`/`-m`/`-beta`/`-ver`/`-elog` (bool), `-agent`/`-session` (string) và mọi token lạ/help/version (kể cả `-version` không tồn tại ở stock — delegation trả nguyên văn lỗi+usage của stock). Danh sách này khớp `flagSpecs` hiện có của studiowrap, không cần bổ sung. Scope chưa kiểm kê động được: env vars nội bộ của stock (delegation truyền env nguyên vẹn nên không ảnh hưởng hành vi của ta; REA strings pass là follow-up tùy chọn).
- **Gộp binary (`10ab56d`, `9afd4fa`):** module `wrapper` chuyển vào compiler thành `internal/studiowrap` (DAG guard khoá chỉ import `contract`/`backend`/`cache`); `compiler/cmd/fccompiler` là binary duy nhất — argv có flag Studio thì slot mode (`studiowrap.Main`, delegation/lock/modes/telemetry nguyên vẹn), không có thì dev mode (`RunDev`, nguyên logic fcbackend). Dev flags `--workers/--cache` (kèm `-parseCache`) được chấp nhận trong slot invocation và tách khỏi argv delegation; workers precedence: dev flag > `FC_BACKEND_WORKERS` > `FC_WRAPPER_WORKERS` > NumCPU (bỏ cap 4 cũ). `compiler/cmd/fcbackend` đã xoá, `go.work` còn compiler+tools.
- **Export (`73f8474`):** `crafttool bundle` build `fccompiler`+`fccache` với version stamp từ `contract.GeneratorVersion`, đóng gói zip kèm `checksums.sha256` và `install-slot.ps1`/`uninstall-slot.ps1` tự kiểm checksum; `crafttool install --from <zip|dir|binary> [--slot <dir>]` và `uninstall` thực hiện cùng logic swap bằng Go (backup stock thành `fccompile_external.real.exe` đúng một lần). Build từ source chạy bằng `go build` như trước — không có ldflags nào trong repo trước đợt này.
- **Trial serve trên slot tạm** (toàn bộ thư mục release của stock sao sang TempDir, stock đổi tên `.real.exe`, binary bundle đặt tên `fccompile_external.exe`; workspace staged bản sao Assets+EditorGen, không đụng project thật): PVZ serve exit 0 (324 files, telemetry route=emitter-compile mode=serve producerVersion=0.2.0-v2, elapsedMs 3507) và output hash-identical với dev-mode chạy cùng workspace; DigAPet serve exit 0 (257 files, 2985ms, hash-identical); mini serve exit 0 (6 files, 215ms). Drill rollback (`FC_WRAPPER_ROLLBACK=1`) → stock-direct reason=rollback exit 0; drill publish (`FCC_BUILD_KIND=publish`) → stock-direct reason=publish-direct exit 0; `crafttool uninstall` khôi phục stock đúng hash gốc. Lần chạy đầu trong slot thiếu file toolchain cạnh binary (chỉ chép mỗi `.exe`) đã fail đúng như máy thật thiếu thư mục release sẽ fail — slot cài đặt thật luôn có đủ thư mục release.
- **Kết quả gate:** vet sạch; full suite PASS; race spot PASS; `crafttool verify --skip-format` OK (kể cả sau khi xoá module wrapper khỏi `go.work`). Đây là phần tự động hoá được của T3; gate mở project trong Studio thật (Preview/Run Game trong GUI) vẫn còn nguyên theo TEST-PLAN.

## E-049 - Cài thật vào slot Studio + sửa lệch -ver (argv0 slot detection)

- **Ngày:** 2026-12-22
- **Bối cảnh:** thư mục release của Studio đã có sẵn `fccompile_external.real.exe` (backup) cùng các bản stock cùng hash `3349E38D...` dưới nhiều tên; slot `fccompile_external.exe` hiện tại chính là stock.
- **Đã làm:** `crafttool bundle` + `crafttool install` cài `fccompiler` (hash `CDCA1F21...`) đè slot `fccompile_external.exe` (backup stock giữ nguyên không bị ghi đè lần hai). Smoke trực tiếp trên binary đã cài: serve-mode mini staged exit 0 (telemetry emitter-compile, 6 files); dev-mode `--version` qua `go run` in `fccompiler dev`.
- **Lệch phát hiện khi cài:** `-ver` đứng một mình trước đây bị dev-mode bắt (in version của ta) thay vì delegate cho stock như wrapper cũ — trên slot thật Studio có thể hỏi version đúng cách này. Đã sửa: slot mode còn được chọn khi tên binary bắt đầu `fccompile_external` (argv0), nên binary đã cài delegate `-ver`/`-h` cho stock đúng nguyên văn (kiểm chứng: `-ver` in `1.14.0` từ stock, exit 0). Test `TestIsSlotInvocation` khoá hành vi này.
- **Rollback:** `crafttool uninstall` khôi phục `fccompile_external.real.exe` về slot (đã kiểm chứng ở trial E-048 trên slot tạm; trên slot thật chỉ cần chạy lệnh khi muốn gỡ).

## E-050 - Cài cả ba tên slot Studio (fccompile_external.exe / fccompile.exe / fccompile_external_OB56.exe)

- **Ngày:** 2026-12-22
- **Phát hiện:** Studio lúc thì gọi `fccompile_external.exe`, lúc lại gọi `fccompile.exe` (cả hai cùng tồn tại trong thư mục release, cùng nội dung stock) — và còn tên theo dialect `fccompile_external_OB56.exe`. Cài một tên là chưa đủ.
- **Thay đổi:** `crafttool install/uninstall` (và PS scripts trong bundle) nay cài/gỡ cho cả ba tên slot, mỗi tên backup một lần vào `<tên>.real.exe` tương ứng (không ghi đè backup đã có). Nhận diện slot-mode của binary mở rộng theo argv0: `fccompile.exe` hoặc prefix `fccompile_` đều là slot (binary dev mang tên `fccompiler` không khớp). `findStockCompiler` bỏ qua candidate trùng hash với exe đang chạy để delegation không bao giờ lặp về chính mình khi các tên slot đều là bản của ta.
- **Kết quả cài thật vào thư mục release:** cả ba tên slot đều là binary fccompiler 0.2.0-v2 (hash `9D40EB72...`); cả ba backup (`.real.exe` cho từng tên) đều là stock gốc hash `3349E38D...`. Kiểm chứng trực tiếp: `fccompile.exe -ver` delegate cho stock in `1.14.0` exit 0; serve-mode mini qua đường `fccompile.exe` exit 0 (6 files, telemetry emitter-compile). Unit test mở rộng cho swap đa tên, self-skip của findStockCompiler và argv0 detection; toàn bộ test liên quan xanh.

## E-051 - Profile sau cutover + tối ưu HIT/cold: snapshot hash song song, ghi output fast-path, cachePut song song

- **Ngày:** 2026-12-22
- **Profile mới (slot thật, PVZ staged, `FC_WRAPPER_PROFILE=1`):** cold trước tối ưu: loadInputs 156ms, compile 1951ms, cachePut 677ms, writeOutput 447ms (wall 3.4s); HIT: loadInputs 150ms, cacheGet 81ms, writeOutput 580ms (wall ~820-870ms). DigAPet cold: compile 2234ms, wall 3.8s — con số 47→54s thấy ở test parity end-to-end là thời gian của stock `.exe` (34-41s) cộng nhiễu AV/máy, không phải emitter (phần emitter ~2-3s).
- **Tối ưu đã làm:** (1) `snapshot.scanFiles` đọc+hash song song theo NumCPU (kết quả vẫn sort theo path, fingerprint không đổi). (2) `writeBundleAtomic`: fast-path no-op khi thư mục đích đã khớp chính xác bundle (cùng file-set từng byte, kể cả không có entry thừa) + hardlink file không đổi khi phải ghi lại + ghi stage song song. (3) `cache.Store.Put` ghi file stage song song (vẫn fsync từng file trước rename — ngữ nghĩa durability giữ nguyên, chỉ chồng lấp độ trễ sync).
- **Đo lại sau tối ưu:** HIT writeOutput 580ms → 77-90ms, wall HIT ~300-338ms; cold cachePut 677-797ms → 127-147ms, writeOutput 447-469ms → 135ms. Cold còn dao động theo tải máy (compile 1.8-2.8s giữa các lượt) — breakdown nội bộ engine chưa tách thêm (profile engine chưa in ở slot mode; đây là việc profile tiếp theo nếu muốn đào compile).
- **Audit log lỗi (fixture invalid-event-conflict):** đường Studio (slot serve) khi emitter reject sẽ fallback stock với argv gốc — output người dùng thấy là của stock, khớp từng dòng đầu với stock chạy trực tiếp (exit 1, cùng `[Error_ArgsCountMissMatch]...`). Dev-mode in JSON diagnostics có cấu trúc của ta (`code`/`file`/`line`/`column`), khác wording của stock — reject-parity gate chỉ khoá accept/reject + sự hiện diện diagnostics. Muốn dev-mode khớp wording stock là một đợt mapping riêng, không làm lượt này.
- **Sửa phụ:** binary mang tên slot trước đây bắt mọi invocation vào slot-mode (kể cả dev flags) — nay dev flags dài (`--assets`/`--compiler`...) thắng argv0 (Studio không gửi chúng); `testenv.TestToolchain` ưu tiên `fccompile_external.real.exe` khi đã cài slot (nếu không, tests dùng nhầm binary của ta làm stock và bị toolchain-pin từ chối đúng thiết kế fail-closed).

## E-047 - Typed event resolution + captured type-operand plans (đóng nợ S6 còn lại)

- **Ngày:** 2026-12-22
- **Typed resolution (`eed1ad0`):** `bind.TypeShapeOfSourceType` resolve shape từ `syntax.SourceType` có Node: collection decompose từ cây (`SourceType.Collection`), tuple tra declaration index; member spelling ưu tiên `TypeNode` hơn text lưu trữ. `bindEventTypes` (comparator) chuyển hẳn sang đường typed; `FindTypeShape` còn lại cho đường production string-based `derivedTypeOf` ở bind (ngoài phạm vi comparator).
- **Capture plan:** `emit.Builder` ghi `TypeOperandPlans` trong lúc phát hành thật — assembly ghi marks từ `EmitCtx.TypeOperands` (cấp map mới mỗi file), graph ghi marks từ `BoundGraph.TypeOperands` (cấp map trước khi lower song song). Engine `CompileForParity` trả kèm snapshot allocator (Types/Props/DerivedTable đã freeze). Comparator dùng đường captured khi `ParitySourceIndex` có plans: lọc theo witness scan (vẫn chạy, chỉ đọc) rồi build refs từ snapshot bằng cùng code với đường replay (`buildTypeOperandRefs` dùng chung). Thiếu plan cho file witness nào (vd graph lấy từ L2 cache không có marks) thì quay lui toàn bộ sang replay như cũ. Ghi marks không đổi output (chỉ ghi thêm vào map phụ).
- **Kết quả gate:** vet sạch; full `go test ./compiler/... ./wrapper/...` PASS (môi trường mặc định); race trên fixture parity trong repo PASS; sweep `TestParityProjectWithStock` PVZ/DigAPet/plantsvspet PASS canonical equal với đường captured; `crafttool verify --skip-format` OK. (Lưu ý môi trường: với `FC_TEST_EDITORGEN` đặt sẵn, `TestParityCorpusWithStock`/mutation-corpus fail vì thiếu `testdata/corpus` ngoài git có từ trước — các mutation mini vẫn PASS.)
- **Audit wrapper/export (không đổi code lượt này):** `wrapper/` hiện có đầy đủ phạm vi MASTER-PLAN R2/P3 (lock, route off/shadow/serve, rollback pin, allowlist pilot, staging atomic, telemetry + shadow JSONL, fallback stock, Publish luôn stock-direct) kèm test race; repo không có install/export script nào (cũng không có trong lịch sử git của repo) — việc đặt `fcwrap.exe` vào slot `fccompile_external.exe` của Studio là thao tác tay thuộc gate T3. Thiếu theo Track C: lệnh `crafttool probe-oracle`/`snapshot-inspect`/`editorgen-generate`; mặc định `FC_WRAPPER_WORKERS` min(GOMAXPROCS,4) chưa đồng bộ với mặc định NumCPU mới của fcbackend.
- **Còn lại sau đợt này:** `derivedTypeOf` ở bind zone vẫn là đường chuỗi (production bind, không thuộc comparator); các mục Track C/T3/Track D như E-046 đã ghi.
- **Follow-up còn lại của lane:** micro-benchmark tách thời gian `CompareOutputs`; hứng plan lúc compile để bỏ emit lại; disk cache cho builtin trong compare; tinh chỉnh workers/GOGC dựa trên số đo tách phase.

## E-052 - Bootstrap, branch hygiene và baseline đo trước compiler-v2

- **Ngày:** 2026-12-26
- **Máy:** AMD Ryzen 7 8745H with Radeon 780M Graphics, Windows, Go 1.27.5, Node 24.
- **Branch:** `feat/compiler-v2` mới từ `main` @ `8a79152`; cây `compiler2` cũ ở `archived/compiler2-2026-12` @ `e677ea5`. Remote push chưa xong (thiếu GitHub credentials).
- **Bootstrap/verify:** `npm --prefix asar/v2 ci && npm --prefix asar/v2 run build`; `crafttool bootstrap` OK; `crafttool verify` OK (catalog 38 spec / selection 25; prettier warns 4 file cũ, verify vẫn OK). `go test ./compiler/... -count=1` PASS.
- **Benchmark hermetic** (`go test ./compiler/internal/compiler -run "^$" -bench ... -benchmem -benchtime=20x -count=1`):
  - `BenchmarkCompileHermeticMini`: **4,231,155 ns/op · 599,631 B/op · 5,519 allocs/op**
  - `BenchmarkSnapshotLoadHermetic`: **1,834,300 ns/op · 82,353 B/op · 359 allocs/op**
  - `BenchmarkIndexHermeticMiniNoCache`: **689,155 ns/op · 114,213 B/op · 1,206 allocs/op**
  - `BenchmarkIndexHermeticMiniParseCacheWarm`: **834,600 ns/op · 82,872 B/op · 1,033 allocs/op** (warm chậm hơn no-cache → không port L1 máy móc)
- **Benchmark pinned** (`FC_TEST_COMPILER=<extension 1.14.0>`, `-benchtime=3x`):
  - `BenchmarkLoadBuiltinIndexPinnedCold`: **102,350,700 ns/op · 62,017,896 B/op · 456,340 allocs/op** (lần chạy đầu với 1.14.1) / **81,396,600 ns/op · 61,936,277 B/op · 456,226 allocs/op** (1.14.0, lần lặp ấm hơn) — dùng mốc **81.4 ms / 61.9 MB / 456k allocs** làm baseline so sánh (khớp `docs/perf-baseline.md` 84 ms / 62 MB).
  - `BenchmarkCompilePinnedToolchainMini`: **28,801,400 ns/op · 5,602,482 B/op · 19,313 allocs/op**.
- **Parity với stock 1.14.0** (`3349e38d…108c` tại `compiler.release.1140`):
  - `TestParityMiniWithStock`: **PASS 6/6** (2.34 s).
  - `TestParityProjectWithStock` PVZ (`FC_TEST_PROJECT=...\PlantsVsZombiesFCC`): **PASS 325/325** (90.36 s).
  - `TestParityCorpusWithStock`: **FAIL** `open ...\testdata\corpus` (`parity_test.go:219` dùng `../../testdata/corpus`; 33 fixture thật ở `compiler/testdata/corpus`) — lỗi có từ trước A0 (DEBT-004).
  - Với stock 1.14.1 (`DAC143C3…0261E` tại `compiler.release`): `BenchmarkCompilePinnedToolchainMini` fail `snapshot: generation: unreviewed_toolchain` do `profiles.json` pin 1.14.0 (DEBT-002).
- **Cache disk baseline** (`%LOCALAPPDATA%\craftland-toolchain\cache`, `FC_CACHE_DIR` rỗng): **1.8 GB / 23,774 file**
  - `v2/l3` 636 MB · `v2/inc/_graphs` 629 MB · `v2/inc/_builtin` 2.3 MB · `v2/inc/_editorgen` 8.0 MB
  - legacy `l1` 236 MB (`_graphs` 209 MB) · legacy `bundles/craftland-emitter` 212 MB
  - `telemetry.jsonl` 40 KB · `last_identity.json` 4 KB · `locks` 9 KB
- **Kết luận:** mọi phase rewrite so số với bảng này; regression >5% không lý do = chặn merge.

## E-053 - Phase 0.5 cache containment: 1.8 GB → 1.1 GB, auto-prune + rotation

- **Ngày:** 2026-12-26
- **Thay đổi:** `compiler/cache/policy.go`, `maintain.go`, `cache.go`, `compiler/internal/incremental/parse.go`, `compiler/internal/blobcodec/disk.go`, `compiler/cmd/fccache/main.go`, `tools/internal/crafttool/crafttool.go`.
- **Cơ chế:** một `CachePolicy` + `Store.Maintain` gộp L1/L2/L3/logs/legacy (age expiry rồi quota LRU, try-lock + `RecentUseGrace`, single-flight `MaintainAsync` có coalesce và delay 400 ms); bỏ `os.Chtimes` trên L3 hit; bỏ `fsync` trên dữ liệu rebuildable; rotate `telemetry.jsonl`/`shadow.jsonl`; `fccache maintain` + `crafttool cache maintain` dùng chung chính sách.
- **Gate test:** `go test ./compiler/cache -count=1 -race` PASS; `go test ./compiler/... -count=1` PASS; `go test ./tools/internal/crafttool -count=1` PASS; `crafttool verify` OK.
- **Bench sau (cùng máy/cùng lệnh với E-052):**
  - `BenchmarkCompileHermeticMini` (20x): **4,128,990 ns/op · 603,288 B/op · 5,523 allocs** (baseline 4,231,155 — nhanh hơn ~2.4%).
  - `BenchmarkLoadBuiltinIndexPinnedCold` (3x, 1.14.0): **78,573,900 ns/op · 61,950,197 B/op · 456,216 allocs** (baseline 81,396,600 — nhanh hơn ~3.5%, allocs gần như không đổi).
  - `BenchmarkCompilePinnedToolchainMini` (3x): **30,062,100 ns/op · 5,525,005 B/op · 19,342 allocs** (baseline 28,801,400 — +4.4%, trong ngưỡng 5%).
- **Chạy maintenance trên máy thật (`go run ./compiler/cmd/fccache maintain`):**
  - Trước: **1.8 GB / 23.774 file** (`v2/l3` 641,116,943 B / 8,777 file; `v2/inc` 675,548,554 B / 8,879 file; legacy `l1` 236 MB + `bundles` 212 MB).
  - Sau: `removed=1906 freed=714397708` (714 MB), **1.1 GB / 14.166 file**; `v2/l3` 522,632,559 B / 7,152 file, `v2/inc` 531,858,920 B / 6,980 file → tổng managed **1,054,491,479 B ≤ 1 GiB**; thư mục legacy `l1/` và `bundles/` đã biến mất.
- **Kết luận:** DEBT-003 đóng cho V1; thiết kế `CachePolicy` được kế thừa ngay vào `compiler-v2` Phase 6.

## E-054 - Phase 1: nền typed `compiler-v2/` và doctor kiểm reference

- **Ngày:** 2026-12-26
- **Module:** `compiler-v2/go.mod` (`craftland/compiler-v2`), `go.work` += `./compiler-v2`; `crafttool verify` tự chạy vet/test cả 3 module.
- **Landing:** `config` (Config bất biến sau Validate, DefaultWorkers ≤ 4, không env/IO đoán path), `contract` (named IDs, Diagnostic/Span/DiagCode, sealed FieldValue + WireMessage canonical sort + unknown passthrough, identity length-prefixed domain-separated, ProofFor/VerifyProof), `diag` (Collector dedup + canonical order), `dialect` (Descriptor v2 data + hash-pinned `implicit_enums.json`, fail-closed validate), `archguard_test.go` (DAG allowlist + cấm `map[string][]any`, `os.Getenv`, `os.ReadFile` trong core).
- **Doctor:** `crafttool doctor` đọc `docs/REFERENCE-INDEX.json`, kiểm tồn tại 7 entry và khớp 5 sha256 được pin; báo drift thay vì đoán. Chạy thật: `doctor: OK`.
- **Gate:** `go test ./compiler-v2/... -count=1 -race` PASS; `go vet ./compiler-v2/...` sạch; `crafttool verify` OK.

## E-055 - Phase 2: single-read source + Generation (3→1 lần đọc)

- **Ngày:** 2026-12-26
- **Landing:** `compiler-v2/source` (Manager đọc mỗi file 1 lần, fan-out bounded, merge sorted, case-fold lookup, fingerprint SHA-256 độc lập size+mtime, bỏ `StringCollection.json`); `compiler-v2/toolchain` (`Load` stream hash exe, mỗi `.fcc` đọc 1 lần vào indexed slots, mirror + meta 1 lần, EditorGen chỉ từ Manager, đối chiếu 4 pin fail-closed → `Generation` bất biến); archguard mở `os.ReadFile`/`os.Open` **chỉ** cho `source` + `toolchain`.
- **Pin libraries mới:** descriptor dùng canonical encoding `(path, digest, size)` length-prefixed → 48 `.fcc` của stock 1.14.0 cho `a9cb8c43da710305a161a86eb9ad2c5d8aea91da2ddbf90152a904a48c2fda74` (Compiler/Mirror/MetaTypeMap vẫn khớp pin reviewed 1.14.0); đã cập nhật `compiler-v2/dialect/data/profiles.json` kèm provenance.
- **Gate:** `go test ./compiler-v2/... -count=1 -race` PASS; `TestLoadRealPinnedToolchain` PASS 48 libraries; `crafttool doctor` OK.
- **Benchmark cold (`BenchmarkLoadPinnedToolchainCold`, 3x, stock 1.14.0 + PVZ EditorGen):** **20,158,767 ns/op · 4,189,269 B/op · 1,396 allocs/op** so với baseline V1 E-052 **81,396,600 ns/op · 61,950,197 B/op · 456,216 allocs** → **giảm ~75% thời gian, ~93% bytes, ~99.7% allocs** (vượt mục tiêu ≥50% của Phase 2).

## E-056 - Deep audit Phase 1–2, phát hiện GRAMMAR.md, dọn WIP Phase 3

- **Ngày:** 2026-12-26
- **Bối cảnh:** Chủ repo yêu cầu audit quy trình Phase 1/2, giải thích vòng test→vá ở Phase 3, và cập nhật `GRAMMAR.md` mới.
- **Authority mới:** `project.fc-format/docs/GRAMMAR.md` (**1066 dòng, 2026-12-26**) — single source of truth FC grammar: §1.2 compiled-rule vocabulary (124 rule), §2 token categories, §8.1 precedence, §9 types, **§11.1–11.8 ambiguity resolutions**, §13 rule index, §14 concordance (301-file corpus). Đã đưa vào `docs/REFERENCE-INDEX.json`, `.agents/REFERENCES.md`, `AGENTS.md`, `MASTER-PLAN-V2.md`.
- **WIP cleanup:** Toàn bộ sửa Phase 3 dang dở (`ast`, `config/archguard`, `lexer`, `parser`, `source`, `testdata/edge`, `corpus_test.go`, `testenv`, `PHASE-3-FRONTEND.md`) sao lưu sang `C:\Users\N0BODY\AppData\Local\Temp\opencode\phase3-wip-2026-12-26\`; `git restore --worktree -- compiler-v2` → tree sạch tại `03a7b20`; `go test ./compiler-v2/... -count=1` PASS.
- **Audit quy trình:** Phase 1/2 có plan task-level + TDD + archguard + bench nên đúng hình thức; **không có gate `-cover`** → đo thật: `config` 84.6%, `contract` 78.3%, `diag` 68.0%, `dialect` 85.7%, `source` 79.0%, `toolchain` 81.6% (đều <95%). Đổi Libraries pin `d2074b18…` → `a9cb8c43…` chỉ ghi E-055, chưa có ADR. `CachePolicy` chưa vào `config` dù D-057 yêu cầu thiết kế từ đầu.
- **Audit kỹ thuật (chi tiết `PHASE-1.2-HARDENING.md`, DEBT-008..011):**
  - P0: `Generation.SemanticDigest` dùng raw `Sources.Fingerprint()` → hồi quy cache hygiene của V1 (`EditorGenSemanticDigest`, `91e0522`), no-op regen gây miss giả.
  - P1: `Config.Validate` gọi `os.Stat` + mutate; `dialect` slice O(n) + `WireSchemas[0]` placeholder + thiếu kiểm `ImplicitEnumsSha`; `source.byPath` trùng tên Assets/EditorGen + thiếu size cap; `contract` thiếu domain tag/canonical proof/duplicate field reject; `resolve` chưa bắt import cycle + interner chết.
- **Kết luận:** Không đụng code fix (theo yêu cầu). Thứ tự kế tiếp: `PHASE-1.2-HARDENING.md` → `PHASE-3.0` → `PHASE-3.1` → `PHASE-3.2`.

## E-057 - Phase 1.2 hardening xong (P0/P1 audit E-056)

- **Ngày:** 2026-12-26
- **Gate thay đổi (D-062):** không ép coverage ≥95%; test core + edge + chống false positive, `go test -race`.
- **Landing theo task:**
  1. `config`: `Validate()` thuần/idempotent/không `os.Stat`; `CachePolicy` (MaxBytes/MaxAge/RecentUseGrace/LogMaxBytes/LogMaxFiles/MinFreeDisk) vào `Config` từ ngày 1; archguard AST chặn `os.Getenv/ReadFile/Open/Stat/ReadDir` ngoài `source`/`toolchain`, không bị comment false positive (self-check test).
  2. `dialect`: `Lookup` O(1) theo opcode/carrier/schema-kind/role; `SchemaKind` + `SchemaGraph` thay `WireSchemas[0]`; `ImplicitEnumsSha` bắt buộc; reject trailing/unknown JSON; ADR D-061 cho Libraries pin.
  3. `source`: key `SourceKey{Kind, Path}` (Assets/EditorGen không đè nhau), FC-only filter `.fcg/.fcc/.fcgt` + `EditorGenSymbol.json`, cap/file + cap/tổng, cancel sớm khi lỗi/ctx hủy.
  4. **P0 semantic digest:** `Manager.SemanticFingerprint()` chuẩn hóa hậu tố `EDITOR_GEN_RESOURCE_REGISTERATION_ID<alnum>` (evidence V1 `generation/config.go`), `Generation.SemanticDigest` dùng semantic, `Generation.RawDigest` giữ raw để audit; test no-op regen không đổi semantic nhưng đổi raw, đổi nội dung semantic thì đổi digest, sửa Assets vẫn đổi digest.
  5. `contract`: domain tag `craftland-compiler-v2-identity-v1`; `VerifyProof` canonical-order + reject duplicate; `WireMessage.Canonical() (WireMessage,error)` fail-closed duplicate/nil/depth/list-cap. `resolve`: `DiagImportCycle` + `CheckImportCycles` DFS deterministic, self-import fail-closed, bỏ interner chết.
- **Test chống false positive tiêu biểu:** permuted proof chấp nhận / duplicate proof từ chối; `a < b` không bị nhầm generic (parser cũ), acyclic import chain không bị báo cycle; comment chứa `os.ReadFile` không bị archguard báo; no-op EditorGen regen không gây miss nhưng semantic edit vẫn đổi key.
- **Gate:** `go test ./compiler-v2/... -count=1 -race` PASS; `crafttool verify` OK; `doctor` OK.

## E-058 - Phase 3.0 xong: Option A, 85 quyết định G-xxx, 124/124 rule khớp .g4

- **Ngày:** 2026-12-26
- **Approach đã duyệt:** A — declarative grammar data + generic hand-driven engine + typed AST (design: `docs/superpowers/specs/2026-12-26-compiler-v2-grammar-engine-design.md`). Loại B (rule-per-function dễ trượt vá hàm), C (sinh LALR xung đột MODE1 NLSEMI + 8 ambiguity). ANTLR V1 **chỉ ở lab làm oracle**, không bao giờ vào production binary.
- **Authority đã trích:** `compiler/internal/parser/grammar/FCGLexer.g4` (136 dòng, MODE1/NLSEMI) + `FCGParser.g4` (144 dòng, 124 rule) + `project.fc-format/docs/GRAMMAR.md` (1066 dòng, §11 ambiguity, §14 concordance 301 file).
- **Deliverables:**
  - `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md`: `G-001..G-085` — mỗi dòng có rule `.g4`, § `GRAMMAR.md`, why/how, invariant, fixture; không ô TBD; G-084 fail-closed `DiagUnsupportedFeature(G-xxx)`, G-085 switch/case reject theo §1.2 V6.
  - `compiler-v2/grammar/fc.grammar.json`: 124 rule (**kiểm tra set bằng đúng 124 rule `.g4`**), 43 token MODE1, channel1, eos, 11 precedence levels, assignOps, decorator catalog, ambiguity range; provenance + `G-001..G-085`.
- **Survey thực tế:** 372 file FC (48 `.fcc` stock 1.14.0 + 324 `.fcg/.fcc/.fcgt` PVZ) → decorator phổ biến `deprecated`, `platform_server`, `platform_client`, `playerUID`, `readonly`, `preview`; operators gồm `>>`, `<<`, `>>=`, `+=`, `*=`, `-=` — đều nằm trong bảng `.g4`/`fc.grammar.json`.
- **Gate:** `python` kiểm tra 124/124 rule equal, `prettier --check` sạch, `go test ./compiler-v2/...` PASS. Chưa có dòng code lexer/parser production mới.

## E-059 - Phase 3.1 xong: oracle test-only + matrix đóng băng 379/379

- **Ngày:** 2026-12-26
- **Oracle:** `compiler/internal/parser/antlroracle/oracle_test.go` (`//go:build oracle`, test-only) emit JSONL `path, sha256, accept, errs, rule_hash, rule_count`; driver `lab/grammar-oracle/run.sh`; WHY/HOW `lab/grammar-oracle/README.md`. `go list -deps ./compiler-v2/...` **sạch ANTLR**.
- **Matrix:** `compiler-v2/parser/testdata/matrix-manifest.json` — 379 file / **379 accept / 0 reject**:
  - stock 1.14.0 `.fcc`: 48/48, jsonl sha256 `c7e1c8eb…6f8`
  - PVZ `Assets`: 324/324, jsonl sha256 `830ad6cb…e9f`
  - 7 fixture tự viết phủ §11 (`amb_nlsemi`, `amb_generic`, `amb_brace`, `amb_composite`, `decl_all`, `stmt_all`, `expr_all`): 7/7, jsonl sha256 `ef628825…462`
- **Reproduce:** `bash lab/grammar-oracle/run.sh` tái sinh **đúng 3 sha256** ở trên; full JSONL để ngoài Git (`%LOCALAPPDATA%\Temp\opencode\grammar-oracle-out`).
- **Gate:** `go test ./compiler-v2/...`, `go test ./compiler/internal/parser/antlroracle` PASS; prettier sạch. Chưa có code parser production mới (chờ Phase 3.2).

## E-060 - Phase 3.2 xong: Option A declarative lexer/parser engine, 379/379 khớp oracle

- **Ngày:** 2026-12-26
- **Thay thế hoàn toàn** parser tay cũ (`lexer.go`, `token.go`, `parser/*.go` cũ) bằng engine chạy theo `compiler-v2/grammar/fc.grammar.json` + bảng `G-001..G-086`:
  - `grammar`: Spec typed (embed JSON), 124 rule, 43 token MODE1, 11 precedence levels, typeWords/literalPatterns/assignOps từ `FCGLexer.g4`/`FCGParser.g4`.
  - `lexer`: MODE1/NLSEMI state machine, longest-match unified operator+literal, `TokEOF` synthesized; production không ANTLR.
  - `ast`: sealed typed hierarchy mở rộng (Alias/Component/Tuple/DeclareGraph/FuncTypeRef/NamedField/Vector/LocString/SelfEntity/GlobalEntity/OutArg).
  - `parser`: dispatch table theo `TokenKind` cho decl/stmt/graph + Pratt engine theo `precedence` table + follow-set recovery + typed AST builders (không CST).
- **Gate matrix (đối chiếu oracle ANTLR `//go:build oracle`):** stock 1.14.0 **48/48**, PVZ `Assets` **324/324**, fixture tự viết **7/7** → **379/379 accept khớp, 0 mismatch**.
- **OB56 delta ghi nhận:** G-086 `for item in items` / `for _, element in elements` (single/blank range), G-052 negative enum literal, G-040 cast postfix, G-076 generic `effect<Effect>.Color = tint` / `List.Contain(...)`, G-078 struct composite `Type{Field = value}`.
- **Fuzz:** `FuzzLexer` 172k execs, `FuzzParser` 113k execs (30s mỗi cái) không panic.
- **Bench đầu tiên (baseline để tối ưu sau, chưa tối ưu):** `BenchmarkParseRealProject` 324 file PVZ = **1.83 s / 137 MB / 1,006k allocs**; chậm hơn mốc tham chiếu frontend V2 (~227 ms / 215 MB) do regex literal match từng vị trí — sẽ tối ưu bằng token-class dispatch/profile ở phase sau, **không đổi correctness để đuổi tốc độ**.
- **Gate:** `go test ./compiler-v2/... -count=1 -race` PASS; `go vet` sạch; `crafttool verify` OK; `doctor` OK.

## E-061 — Deep audit V1 + reboot + authority + 10 facts bằng IDA 9.5 / Ghidra

- **Ngày:** 2026-12-26
- **Môi trường:** `rea doctor` → `ida` configured/available (`REA_IDA_MCP_CONFIG=C:\Users\N0BODY\.config\rea\ida-mcp.json`, `idalib`, upstream `20261222.0.1`); Ghidra 12.2 (`ghidra.startup_timeout_ms=1800000`, `delivery.agent_result_budget_bytes=1048576`).
- **Target binary:** `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c` (12,196,352 B, Go 1.21.13 PE x86_64) + đối chiếu `dac143c39cbb1ad7b17aae0d07b9ed64bf1a66a53ecc79668d2a9baef9a0261e` (1.14.1).
- **Đọc trọn code:** V1 74.928 dòng (376 file), reboot 11.005 dòng (87 file), authority 1.781 dòng + `GRAMMAR.md` 1066 → 7 file `.agents/audit/*.md` + `.agents/memory/FACTS-REBOOT-AUDIT.md`.
- **Bằng chứng IDA nổi bật (Evidence ID):**
  - `GenCustomUID = ++qword_F384C8` @ `0x869c00` (`ev_48db596e…`), `FCCompiler.GenCustomUID @ 0x894580` (`ev_81132a64…`), `CompileFunctionReturnTypeID @ 0x84bd60` (`ev_1905288b…`) → `F-M4B-003` CONFIRMED; `dac143c3…` tương ứng `0x8954c0` / `qword_F3A4C8`.
  - `GenManifestFile @ 0x886d80` = `json.MarshalIndent(..., "  ", 2)` + `ExportCodeFile` (`ev_3b979e41…`); 5 key manifest + `ScriptDependItem.AddScriptRef` append không dedupe (`ev_28006b1b…`, partial); `HandleImportFileToManifest` trên 3 class.
  - `.fccb @ 0x9f8a57` (`ev_47597cf5…`), `0x8abb56 ∈ main.GenPreCompileAssembly @ 0x8aa820` (IDA `ev_68c7097f…`; Ghidra decompile `ev_11b8447a…` thấy `runtime_concatstring2(".fccb")` + `ExportMessage2File` + `DAT_00f384c8++`).
  - Ghidra `search_bytes("BBAD73E05C3D")` quét trọn 12,580,352 B / 9 segment → **0 match** (`ev_3f494257…`) → `F-M4A-003` UNCLEAR / REFUTED-AS-BINARY-LITERAL.
- **Kết luận:** 10 facts adjudicate xong (6+ CONFIRMED, 2 PARTIAL, 1 UNCLEAR, 1 CONFIRMED→REJECTED-FOR-OUR-ARCH); chốt Hướng 2 + ưu tiên IDA (D-063). Không đụng code production.
- **Gate tiếp theo:** sửa 4 mâu thuẫn `F-GATE-002` + bổ sung 3 fixture trước `.agents/plan/PHASE-3.3-EXPLICIT-HAND-PARSER.md`.

## E-062 — Đóng DEBT-012: giải 4 mâu thuẫn authority + 124/124 rule coverage

- **Ngày:** 2026-12-26
- **Authority mới đối chiếu:** `ext.ffugclanguage/dist/server_syntax.js` (2,088,694 B) chứa **124/124 rule.name** khớp `FCGParser.g4`/`fc.grammar.json`; `GRAMMAR.md` §13 index cũng liệt kê đủ 124/124.
- **Bằng chứng oracle probe** (`go test -tags oracle ./compiler/internal/parser/antlroracle`, xóa file probe sau khi chạy):
  - `fcc_graph_body` (`.fcc` chứa `graph G { Count int }`): `antlr_errs=0, hand_errs=0`, cây chọn `sourceFile → graphFile` → **G-008 quyết định bằng token, không bằng extension**; `fcg_header_only`: `antlr_errs=1, hand_errs=3`.
  - `cast_add` (`var x = a + b as float`): cây `expression(expression(a), '+', expression(expression(b), 'as', domainType(float)))` → `a + (b as float)` → **G-040 `AS` precedence cao nhất**, khớp `FCGParser.g4:96`, `GRAMMAR.md:615`, V1 `precCast=13`.
  - `anon_func`, `bridging_component`, `func_point_modify`: `antlr_errs=0, hand_errs=0`.
- **Sửa tài liệu/plan:** `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md` (Amendment D-063 + G-008/G-033/G-040), `docs/superpowers/specs/2026-12-26-compiler-v2-grammar-engine-design.md` (Amendment Hướng 2), `.agents/plan/README.md`, `MASTER-PLAN-V2.md`, và `project.fc-format/docs/GRAMMAR.md` (§3.1/3.2 token-prediction + `graph IDENTIFIER`; §8.1/8.6 cast precedence example).
- **Matrix:** thêm 3 fixture `amb_anonfunc.fcg`, `decl_bridging.fcc`, `stmt_funcpoint.fcg` → **382/382 accept**; `ORACLE_FULL_RULES=1` đo **124/124 rule** (trước 121/124). 3 sha256 JSONL stock/PVZ giữ nguyên (`c7e1c8eb…`, `830ad6cb…`), authored `2d23f0ab…`.
- **Test gate:** `compiler-v2/parser/engine_test.go` đọc fixture count từ `matrix-manifest.json`; Option A fail-closed `[G-084]` trên 2 fixture chưa cài được assert rõ thay vì bỏ qua im lặng. `crafttool verify` OK; `go test ./compiler-v2/... -count=1 -race` + `go vet` PASS.

## E-063 — Phase 3.3 DONE: thay Option A bằng hand parser explicit (Hướng 2)

- **Ngày:** 2026-12-27 · **Plan:** `.agents/plan/PHASE-3.3-EXPLICIT-HAND-PARSER.md` (7 slice, D-063).
- **Thay/xóa:** `compiler-v2/lexer/hand.go` (2-mode/NLSEMI, 129 token, longest-match, tie-breaks), `compiler-v2/parser/{hand,hand_decl,hand_stmt,hand_expr}.go` (rule-per-function, Pratt 13 mức, follow-set retry), mở rộng `ast/ast.go`, `grammar/doc.go`, `parser/doc.go`. **Xóa** `lexer/engine.go`, `lexer/engine_test.go`, `parser/{decl,stmt,expr}.go`, `grammar/spec.go`; bỏ allowlist `[G-084]`.
- **Gate:** oracle **382/382 accept, 0 mismatch** (48 + 324 + 10); differential vs V1 (`//go:build oracle`, `antlroracle/hand_diff_test.go`) **506 file/probes, 0 mismatch** token stream + accept/reject; `TestOracleRuleCoverage124` **124/124 rule**; `FuzzLexer` 287,090 execs / `FuzzParser` 149,626 execs (30s) PASS; `go test ./compiler-v2/... -count=1 -race`, `go vet`, `crafttool verify`, `doctor` OK; `go list -deps` sạch ANTLR.
- **Bench (profile-driven, AMD Ryzen 7 8745H):** E-060 Option A `1.83 s / 137 MB / 1,006k allocs` → E-063 `0.240 s / 74.3 MB / 407.5k allocs` (−87% time, −46% bytes, −60% allocs). `pprof` chỉ `tokenizeHand` 88% alloc → bỏ `cands` heap, lọc channel1 lúc scan, bỏ copy slice thứ 2.

## E-064 — Dọn 4 mục nhỏ sau Phase 3.3 (trước Phase 4)

- **Ngày:** 2026-12-27
- **Wire decorator/modifier vào typed AST:** thay `Attributes []string` bằng `Decorators []Decorator` (Name/Args/Kind/Span) trên mọi decl + `EnumMember` + `FieldDecl`; thêm `EnumDecl.Partial`, `ComponentDecl.{Abstract,Partial}`; `hand_expr.go` lưu context decorator; `hand_decl.go` sửa `headerKeyword()` để `partial enum` không bị dispatch nhầm sang `defineComponent`. Test mới `TestDecoratorsAndModifiersInTypedAST` khóa hành vi.
- **Đổi nhãn drift:** `compiler-v2/dialect/data/profiles.json:4` + `dialect_test.go:27` `GrammarVersion` từ `cc12-antlr4.9.3` → `fc-ob56-124rules-huong2` (metadata, không vào identity hash).
- **Xóa rác:** `var _ = contract.Span{}` trong `hand_stmt.go`.
- **Gate:** `go test ./compiler-v2/... -count=1 -race`, `go vet`, `crafttool verify`/`doctor`, differential V1 506 file/probes + 124/124 rule — xanh. Bench `0.203 s / 74.4 MB / 407.1k allocs`.

## E-065 — Phase 4 DONE: `ir` + `builtin` + `policy` + `bind` + `lower`

- **Ngày:** 2026-12-27 · **Plan:** `.agents/plan/PHASE-4-IR-BIND-ALLOC.md` (slices 4.0–4.5, chủ repo chốt giữ flat layout + `BuiltinIndex` từ `Generation.Mirror`).
- **Deliverables:** `ir` (typed IDs + sealed Program/Instr/Value); `builtin` (parse mirror pinned `655e0099…` → Types/Enums/EnumItems/APIs/Events + `ValidateScalars` fail-closed, tích hợp read-once qua `Generation.Builtins`); `policy` (`IDPolicy` key-addressed keyed-salt không phụ thuộc thứ tự, floor `100000`, freeze/missing/exhaustion fail-closed, `ObjectEncodingPolicy`, `GenericFamilyPolicy`); `bind` (ProjectIndex trên `resolve`, TypeModel + scalar carrier + 3 numeric families + cast E-021, EnumWitness 3 nguồn + `ManifestKind` derive từ mirror, `Facts` tagged union, `[]TypeRequest` một phát); `lower` (AST+Bind → `ir.Program`, slot 0-based, span `./Assets/...:line:col0`).
- **Gate:** `go test ./compiler-v2/... -count=1 -race`, `go vet`, archguard, `crafttool verify`/`doctor` OK.

## E-066 — Phase 5 DONE + Deep Audit & Benchmark (`.agents/audit/PHASE-4-5-DEEP-AUDIT.md`)

- **Ngày:** 2026-12-27 (dừng trước Phase 6 theo yêu cầu).
- **Deliverables:** mở rộng `dialect.Descriptor` với 27 `Opcodes`, 12 `Carriers`, 51 `WireFields`, `ABIPins` (từ `V1-EMIT-WIRE-EVIDENCE.md` + IDA); `wire` (TLV typed + Wrap/Unwrap, fail-closed wire 3/4/6 & field 0); `emit` (Graph/VarDef/FuncCaller/VarValue, float field 6 f32, envelope f2); `validate` độc lập.
- **Benchmark (sau tách setup + O(1) `FieldNo`)**: `BenchmarkParseRealProject` 0.2235 s / 74.43 MB / 407,096 allocs; `LoadPinnedToolchainCold` 28.5 ms / 5.41 MB / 12,922 allocs; `EmitGraph` 27.7 µs / 13.7 KB / 254 allocs; `ValidateGraph` 10.3 µs / 6.7 KB / 59 allocs; `FullPipeline(emit+validate)` 35.0 µs / 20.4 KB / 313 allocs.
- **Fix tìm được khi audit**: A-1 int literal→int64 false positive; A-2 `x++` false positive; A-3 `wire.Decode` field 0 (`FuzzWireDecode` 2.46M execs); A-4 `Lookup.FieldNo` O(1) (emit 109→27.7 µs); A-5 tách benchmark setup.
- **Gap còn lại (Phase 5/6)**: selector binary/unary/call args, golden byte-parity stock, TypeRequest→lower generic call, ScriptManifest/.fccb assembly, BlobStore/Session/cmd/layout.

## E-067 — Phase 5.1 DONE: emit byte-parity + Manifest + .fccb assembly

- **Ngày:** 2026-12-27
- **Byte parity**: `TestStockParityMiniLib` **531/531 bytes** khớp `mini.stock.Lib.fcg.bin` (Graph ID `u61z4...`, VarDef, FuncCaller, DefParamInfos, ReturnType, selector/argBox). Đạt được nhờ `NameSpan`, `WireMessage.Order` (f2 trước f1), `ReturnInstr` không f9, `ABIPins.GraphIDPrefixHex=BBAD73E05C3D` (F-M4A-003 observed contract).
- **Structural parity**: `TestStockParityMiniAll` Lib/Main/Uses khớp số field, wire type, f1/f5/f6 & varint. Main/Uses còn 2 quirk string-offset của stock serializer (`Invoke Arithmetic` f2-split, `UgcType.Name` thiếu ký tự đầu) → ghi nợ có trigger REA hẹp ở Phase 7.1, **không** vá diff-driven.
- **Manifest & assembly**: `emit.BuildManifest` khớp stock `mini.stock.ScriptManifest.json` (GraphID2Path 3/3, ModuleDepend, ScriptDepend 3x/6x); `assembly.EmitAssembly` f2 envelope + TypeMap/CmpProps/Components + f5 display path (`Alias.fcc`, `Comp.fcc`).

## E-068 — Phase 6 DONE: BlobStore + Session + cmd/studiowrap (dừng tại plan Phase 7)

- **Ngày:** 2026-12-27 · **Plan dừng:** `.agents/plan/PHASE-7-CUTOVER.md` (chưa thi công).
- **Deliverables**: `blobstore` (combined quota, age/quota 2-pass, **log rotation tại writer**, atomic publish không fsync, kernel try-lock Windows/Unix); `session` (single-read Generation → parse → bind → lower → emit/assembly → validate → manifest → Identity/Proof); `cmd/fccompiler-v2` + `studiowrap` (slot argv `-i/-o/-e/-s/-g/-bnd`, typed `Route`, publish/build stock-direct, atomic output swap, telemetry qua BlobStore).
- **Gate**: `go test ./compiler-v2/... -count=1 -race` (22 package) PASS; `go vet`, `crafttool verify`/`doctor` OK; 382/382 + 124/124 + differential 506; `TestSessionMiniFixtureDeterministicAndProof` worker 2/4 cùng bytes, Proof đúng, Lib byte-identical, Manifest khớp stock; `TestRunMiniSlotOutputAtomic` xanh.
- **Bench cuối**: ParseRealProject 0.215 s / 74.5 MB / 407k allocs; EmitGraph 64 µs (tăng do thêm selector/DefParamInfos đúng stock); ValidateGraph 17.7 µs; FullPipeline 74.2 µs.
- **Layout**: giữ flat + `cmd/` (theo khuyến nghị đã chốt); dời sang `internal/` sẽ phá harness differential `antlroracle` (luật `internal` Go), để sau cutover 7.5.

## E-069 — Phase 7.1 CORRECTION + Phase 7.2 probe (sửa false fact E-067)

- **Ngày:** 2026-12-27 · **Sửa lại E-067:** nhận định _"Main/Uses còn 2 quirk string-offset của stock serializer"_ là **SAI** — do decoder tạm thời decode chuỗi ASCII như nested protobuf. Decode đúng schema → **không có quirk nào**.
- **Byte parity thật:** `mini.stock.{Lib,Main,Uses}.fcg.bin` **3/3 byte-identical** (531 / 691 / 281 B), cả ở `emit` lẫn `Session` (worker 2/4 cùng bytes, Proof đúng, Manifest khớp stock). Các sửa cần thiết đều là semantic/spec: `ast.MemberExpr.NameSpan`, `ast.VarStmt.NameSpan`, `contract.WireMessage.Order` (f2 trước f1), `lower.CallIndex` + `session.BuildCallIndex` (receiver `GetGlobalEntity`, `": "+graphID`, target func span), `LocalDeclInstr` type-info `f17/f16`, `ABIPins.TypeNumber=7`/`TypeEntity=100760`, `bind.EnumWitness.FixedTypes` witness.
- **Corpus probe:** `mini` 5 file / `stock.1140` 48 `.fcc` → **0 diagnostic**; PVZ 329 file: **69 → 19 false positive** sau project-wide `CallableNames`/`CallableReturns` + `Number`→numeric widening.
- **Stock probe trực tiếp** (`fccompile.exe 3349e38d…`, `-g`, EditorGenSymbol.json từ PVZ): source có `var a Vector3 = Vector3{1,2,3}`, `var b Vector3 = a + a`, `for i = 0, 3, 1 { var x int = i }` → **EXIT=0**; `SetMaterialProperty(..., out var applied)` chỉ lỗi client-only API, **không** lỗi `out var`.

## E-070 — Deep audit V1 ↔ V2 toàn codebase (mở lại DEBT-005 → DEBT-013)

- **Evidence đầy đủ:** `.agents/audit/V1-V2-DEEP-AUDIT-2026-12-27.md` (+ phụ lục per-file sau khi hoàn tất).
- **Số liệu:** V1 257 file/75.175 dòng vs V2 89 file/12.864 dòng; `bind` 6.333→853 (13,5%), `carrier` 651+140→0, `loader/EditorSnapshot` 1.647→0, `emit` 2.302→705 (31%), `validate` 1.029→140 (13,5%), `studiowrap` 1.730→210 (12%).
- **19 diag PVZ = lỗi V2, có `file:line`:** `parser/hand_stmt.go:243-261` mất `forClause.Key` (vi phạm `FCGParser.g4:87`); `bind/types.go:619` no-op `OutArgExpr` (V1 `binding_calls.go:203-215`); `session/compile.go:157-165` short-circuit pass 1 nên `extra` `:168-198` không chạy (`PlantDebuffKind`); không nạp EditorGen declaration scope (`EResKeyPrefab`, V1 `loader/editor.go:86-127`); `bind/types.go:63-77` thiếu carrier/vector ABI (`Vector3`, V1 `carrier/carrier.go:383-396` + `vector_expr.go:136-146`).
- **Kết luận governance:** `E-068` "tất cả gate xanh" chỉ đúng cho **frontend + 5 file mini**, không đúng cho semantic parity; mọi phase semantic từ nay bắt buộc có full-project gate (PVZ + 48 `.fcc`).

## E-071 — Exhaustive audit 258/258 file `.go` + red gate parity

- **Ngày:** 2026-12-27 · **Deliverables:** `.agents/audit/V1-V2-EXHAUSTIVE-FILE-AUDIT.md` (5 slice, 1 dòng/file + `file:line` + edge case + verdict + phân bổ dòng) và `.agents/audit/V1-V2-FILE-INVENTORY-258.md` (**258/258 path literal đã verify**).
- **Giải mã 55.092 dòng chênh (64.918 vs 9.826 non-test):** **36.373 dòng (66%) là generated ANTLR** (`parser/antlr` 13.835 + `parser/gen` 21.218 + `fcg_lexer.go` 1.320); hand lexer+parser V2 **3.030 > V1 2.697**; **18.719 dòng là gap thật**: canonical parity 1.735↔0, EditorSnapshot+codec+L1/L2 2.681↔0, carrier/bind/type-compat ~5.5k↔853, L3/slot runtime ~3.3k↔532, validate 1.029↔140.
- **P0 sai wire/ngữ nghĩa có `file:line`:** G-036 `parser/hand_stmt.go:243-261`; unary `~` → `UnNeg` `hand_expr.go:224-228`; alias mất AND/OR `hand_expr.go:547`; `OutArgExpr`/`CallModeStmt`/`TupleExpr` drop `bind/types.go:366-449,:619`; bitwise → `OpArithmetic` `emit.go:430-446`; range → `ForIndex` `emit.go:255`; property → `SetSelfGraphProperty` `emit.go:267`; `a[i]` → builtin `"Get"` `lower.go:482`; default mọi type → `IntValue(0)` `emit.go:497-507`; emit chỉ `Graphs[0]` `emit.go:35-45`; field/local slot đụng `lower.go:106-119,:161-172`; hex/bin/oct → 0 `lower.go:357-370`; compound member mất Op `lower.go:229-236`; `TypeComp.Props` unpacked `assembly.go:84-86`; `implicit_enums.json` rỗng vs V1 1.325; `policy/id.go:133-140` collision fail-open; `blobstore/store.go:69-81` Get không verify SHA-256, `:139-151` rotate xoá active log, `:227-239` TOCTOU.
- **Red gate (`compiler-v2/session/corpus_parity_test.go`, tag `parity`):** `stock.1140` 48 file / 49 artifact / **0 diag** ✅ · `mini` **3/3 byte-identical** ✅ · `pvz` 329 file **19 diag** ❌ (chặn B1–B5).
- **Plan cập nhật:** `.agents/plan/PHASE-7-CUTOVER.md` big-bang B1–B5 (thay package, xóa đường cũ, gate full-project mỗi slice).

## E-072 — Phase 7 Bước 0 DONE: spec-first + stock expected matrix (KHÔNG CHẠY TEST)

- **Ngày:** 2026-12-27 · Authority: `AGENTS.md` luật cấm tuyệt đối `go test`/mọi test; `OB56-COMPILER-REWRITE-SPEC.md:78-81`; `GRAMMAR.md §14.3`.
- **Deliverables:** `.agents/plan/PHASE-7-SEMANTIC-SPEC.md` (bảng `S-001..S-022` + kiểm kê V1↔V2 5 nhóm kèm `file:line`), `lab/stock-oracle/{run.sh,fixtures/*,expected/*}`.
- **Stock probe:** `fccompile.exe 3349e38d…` trên 18 fixture cô lập → 14 accept + 4 expected-reject (`S011_editorgen` `Error_AssignmentTypeNotMatch` Property→int, `S014_platform_reject` `Error_CallNonServerMetaWithServer`, `S015_readonly_reject` `Error_AssignmentTypeNotMatch` int→Property, `S017_async_result_reject` `Error_NoReturnInAsyncFunc`); `S016_ambiguous_import` bare `Log` với StdLibrary+Math **accept**.
- **Big-bang package:** dọn `bind/`, `editor/`, `corpus_parity_test.go`; tạo `sema/` (`Index` 4 tầng, `CarrierRegistry`, `TypeSystem`, `CallTable`), `session/compile.go` gọi `sema.BindProject`; `go build ./compiler-v2/...` PASS. **Không chạy `go test`** theo luật mới.

## E-073 — Phase 8 G0+G1 DONE: catalog 94 mã + harness Layer 0 trong Git (luật test mới)

- **Ngày:** 2026-12-27 · Authority: `project.fc-format/docs/GRAMMAR.md` (§1–§14, §13 rule index), `AGENTS.md §Luật test` (gỡ cấm `go test`; Project Full vẫn cấm tới G8), `.agents/plan/PHASE-8-GRAMMAR-FIRST-ROADMAP.md`.
- **G0:** `lab/oracle/{extract_catalog.py,catalog.json,README.md}` — **94** template `[Error_*]` + **6** warning, pin `3349e38d…` trùng `corpus/manifest.json`; extractor chạy 2 lần cùng SHA-256 `94bb1511…`. 12 mã `fixture-verified`, còn lại `needs-probe`.
- **G1:** `lab/stock-oracle/{gen_seeds.py,seeds.json,run.sh,expected/{matrix.jsonl,pins.json,baseline.md}}` — **80 seed** (18 lab + 33 `v1corpus_*` + 8 `v1invalid_*` + mini/symbols/enums + carrier accept/17 reject), 100% `grammarRef`, 0 trùng, 0 setup-error; matrix **byte-identical qua 2 lần chạy** (chỉ pin trường ổn định; blob stock không tất định theo F-REA-007). 51 accept / 29 reject, **14/94** mã được exercised; `v1invalid_invalid-enum-assembly` là stock panic (exit 2).
- **Harness:** `compiler-v2/session/corpus_parity_test.go` (tag `parity`, fixture-only, chốt `FC_TEST_PROJECT`, kiểm pin catalog + drift `fixtureSha256`) — chạy thật 59,7 s: **28 pass / 31 false-reject / 19 false-accept / 2 manifest-mismatch** (baseline đỏ cho G2–G6, không vá). `go build ./compiler-v2/...`, `go vet` (session, cả 2 mode tag), archguard PASS. **Nợ có sẵn không thuộc G1:** `assembly/assembly_test.go` import `bind` đã xóa (vet toàn tree đỏ), `session/compile_test.go` mini+`FixedTypes` đỏ từ đợt `sema` trước.
- **Không đổi production** ở increment này.

## E-074 — Phase 8 G2 DONE: RuleID từ catalog + alias typed + determinism

- **Ngày:** 2026-12-27 · Authority: `GRAMMAR.md §4.3/§9.4` (alias), `OB56 §3.2`, catalog G0 (`3349e38d…`).
- **Thiết kế generic:** `contract/diag_rules.go` (registry nhúng `diag_catalog.json`, `RuleInfo{Code,Template,Severity,Phase}`, `RuleByCode`) + bản sinh `diag_rules_gen.go` (94 hằng `Rule*` theo thứ tự catalog) bởi `lab/oracle/gen_contract_rules.py` — regen 2 lần cùng SHA-256, gofmt-clean; test đối chiếu nhúng↔`lab/oracle/catalog.json` (`diag_rules_test.go`). Rule nội bộ `>=1001` cho wire/proof (không giả danh mã stock). `Diagnostic.Code/DiagCode` **xóa**, thay bằng `Diagnostic.Rule`.
- **Collector:** `AddRule/AddRulePhase` format template stock + kiểm số placeholder (lệch → `Error_UnknownCompileFailure` kèm ghi chú nội bộ); dedup/order theo rule. Toàn bộ điểm phát đã chuyển: `sema` (mismatch→`AssignmentTypeNotMatch` với args expected/actual, số học→`UnknownArithmeticType`, unresolved→`IdentifierUndefined`, unsupported→`NotSupportFeature`), `parser/lexer` (syntax→`CompileSyntaxError`), `resolve` (cycle→`PackageCircularRef`, ambiguous→`IdentifierAmbiguous`, missing→`PackageNotExist`), `session/lower` unsupported, `emit/validate/assembly` wire→`RuleInternalWireSchema`.
- **Alias:** `ast.AliasOp{None,Union,Intersection}` ghi ở parser (sửa `_ = op`); `sema.ParseTypeRef` mở rộng alias đặt tên (depth-cap chống vòng), `TypeSystem.assignableRefs/aliasAssignable` đúng ngữ nghĩa union/intersection hai chiều + seen-stack cycle-guard. Test: parser op-recording, `TestAliasUnionAssignable`, `TestAliasCycleFailsClosed`, `TestBindProjectDeterministic` — đều xanh.
- **Harness:** so thêm mã candidate (`wrong-code`). Chạy thật 60,0 s: **21 pass / 30 false-reject / 19 false-accept / 8 wrong-code / 2 manifest** (`expected/baseline.md`). 7 pass cũ chuyển thành wrong-code (trước đây chỉ so accept-bool): sai mã phần lớn do chưa detect đúng điều kiện (platform/generic) — việc của G4, không vá ở G2.
- **Suite xanh:** `contract/diag/sema/parser/lexer/resolve`. **Nợ có sẵn ngoài G2:** `lower/emit/assembly` `*_test.go` import `bind` đã xóa từ Bước 1 (setup failed); `session/compile_test.go` mini+`FixedTypes` đỏ từ trước G1 — ghi nhận, xử lý ở G3/G6.

## E-075 — Pre-G3 audit: message-compare DONE; IDA severity spike timebox-exit

- **Ngày:** 2026-12-27 · Trước G3 theo chỉ đạo chủ repo.
- **Message-compare:** `run.sh` lưu thêm `messages` (đầy đủ từng dòng `[Error_*] ...`) vào matrix cho 26/29 fixture reject (27 messages; còn lại là syntax free-text/panic không mã); matrix **byte-identical qua 2 lần chạy** kể cả trường mới. Harness so thêm message candidate khi codes khớp → category `wrong-message`. Chạy thật 60 s: **21 pass / 29 false-reject / 18 false-accept / 8 wrong-code / 2 wrong-message / 2 manifest** (`expected/baseline.md`). Hai wrong-message (LocalCarrier/NonNullAlias) lộ sai tên đích (`int` thay vì `ItemID`/`CustomUIWidgetID`) — việc của G4. Số false-* nhích 1–2 case so với E-074 do tính không ổn định của candidate ở alias (ghi nhận, không truy nguyên trong audit này).
- **Catalog completeness (đối chiếu trước spike):** V1/docs/audit tham chiếu 17 mã, tất cả ⊂ catalog; bản 1.14.1 cài đặt có cùng 94 mã và template trích ra **giống hệt** 1.14.0.
- **IDA spike (timebox):** mở `3349e38d…` bằng IDA/idalib qua REA. Xác nhận: `ErrorCodeData.GetSeverity` @`0x5f2fc0` là field-getter thuần (severity nằm tại điểm khởi tạo); enum descriptor tại `qword_F61590`; điểm render `fccSymbolDiagnostic.Message` @`0x86cc00`. Sau đó worker báo `auto_analysis_ready=false` liên tục, không trích được bảng per-code. Báo cáo đầy đủ: `lab/oracle/ida-severity.md`. **Quyết định:** severity/phase trong catalog tiếp tục là provisional (14 mã exercised đã live-verify reject); retry spike này trước khi G4 phát hàng loạt mã chưa exercised. Target đã đóng (`close_binary`).

## E-076 — Phase 8 G3 DONE: Registry + EditorSnapshot + implicit enums + CarrierRegistry actors

- **Ngày:** 2026-12-27 · Authority: `GRAMMAR.md §3.3/§4/§9`, `OB56 §3.1`, V1 `loader/editor.go`, `carrier/carrier.go`, `bind/operators.go:10-28`, `dialect/profiles.json`.
- **Registry thay Index (big-bang cùng increment):** `sema.Registry` + `BuildRegistry(mirror, implicit, ...)`; `DeclRef{Site, ReadOnly, Platform}` từ decorators; `Visible(from,name)`/`External(origin,kind,qualified)`; `PropertyRef` typed thay `map[string]string`; `ParamRef` thay `ast.Param` trong `CallSignature`; trường `Index` của `EnumWitness` đổi tên `Registry`.
- **Enum/EditorGen:** `EnumItems` là `ElementValue` typed (decode int kể cả số âm, string qua unquote thật, float/bool/color dạng literal-carrier); `loadEditorGen` ghi nhận cả decls trong `EditorGenLib.fcc` (trước đây chỉ đọc symbol json) rồi merge ID; `EnumWitness` fallback sang bảng implicit; `resolveAliases` duyệt theo khóa đã sort (hết lệch theo map-order).
- **Implicit enums:** `lab/oracle/gen_implicit_enums.py` sinh `dialect/data/implicit_enums.json` (**18 enum / 1325 members**, tất định), pin sha mới `db783eb9…` trong `profiles.json`; `dialect.Descriptor.ImplicitEnums` decode khi load. Test: tổng 1325, `AIType.DrillZombie={12,282}`, `EffectType.Ammo` string.
- **Parser/sema types:** generic types mang `Args` cấu trúc (parser `genericType` không còn nối chuỗi; `typeRefName`/`typeSpelling` dựng lại spelling cho consumer cũ); `ParseTypeRef` dùng Args trực tiếp, string-split chỉ còn cho synthetic refs; S-001/S-013 đã gắn mã quyết định vào đúng nhánh.
- **CarrierRegistry actors mới:** `ParseIntLiteral` (0x/0b/0o/underscore/dấu, lỗi=false thay vì 0), `ParseFloatLiteral` (chặn imaginary), `BigFloatParts` (mantissa×10^exp), `UnquoteFCString`, `OperatorABI` (bitwise `OpBitwiseCommon` selector 6–10 theo V1, compare selectors 1–8, `Connect` cho string+, vector intrinsic theo mirror ID, reject int64/BigFloat%); `ZeroValue` thêm vector/quaternion/BigFloat dạng payload rỗng.
- **Kiểm chứng:** `go build ./compiler-v2/...`, vet (gồm `-tags parity` session) sạch; suite `contract/diag/sema/parser/dialect/lexer/resolve` xanh (kể cả test mới registry/carrier/implicit/structured-generics). Harness 80 fixture (60 s): **20 pass / 29 false-reject / 21 false-accept / 8 wrong-code / 2 manifest** — detection/conversion thuộc G4; hai fixture carrier (LocalCollection/NonNullAlias) từng dao động giữa các lần chạy đã ổn định 5/5 sau khi sort thứ tự fold alias (vẫn false-accept vì alias fold xóa strict identity — đúng phần việc G4 `strictIDPair`).

## E-077 — Phase 8 G4 DONE: conversion matrix + call matching + SymbolAllocator (IDA severity vào DEBT-014)

- **Ngày:** 2026-12-27 · Authority: `GRAMMAR.md §4.1/§4.3/§4.7/§6/§7.4/§8.6/§9` + `OB56 §3.1/§3.2` (V-01 return riêng, V-05 chọn tên trước đối số, funcpoint không điền default, B-05 out) + V1 `bind/{source_types,binding_types,binding_calls,operators,enums}.go`.
- **G4.0:** retry IDA vẫn `auto_analysis_ready=false` → đóng theo timebox, mở **DEBT-014** (severity/phase provisional; 14 mã exercised đã live-verify).
- **G4.1 Conversion:** `Assignable` theo ngữ cảnh — strict-id-pair theo **mirror ID thô** (69/4/108/3/1027/286/287, chặn BigFloat trong container), nominal upcast theo chuỗi define, enum chỉ về carrier/element-target của nó (element enums widen ở return theo scalar carrier chung, không ở element/local), collection đệ quy theo element, function-type so sánh cấu trúc kể cả cờ out, nil theo `[notnull]` (CustomUIWidgetID) nhưng `string` nhận nil. Danh tính khai báo được giữ cho diagnostic (hết fold mất tên).
- **G4.2 Calls:** `CallTable` lọc ứng viên theo platform → số đối số/default → out-shape → assignability theo ngữ cảnh; ambiguous/args-count/param-out đúng mã catalog; async/wait/start + `FuncDefMissAsync`/`NoReturnInAsyncFunc`/`OutParamMissAssignment`; return thiếu/sai khai báo đúng mã; cast enum-khác-basic và tuple-cast sai nguồn bị chặn; composite kiểm tra phần tử (`GenericMissmatch`), field đặt tên (`TupleField*`), bare `{...}` suy ra List/Map; property readonly builtin/editor đọc như carrier `Property` khi truy cập tĩnh; gán vào `[readonly]` project property bị chặn; `[accept X]` không phải `entity<...>` bị từ chối; listener event khác platform bị từ chối; khai báo type trùng trong file bị chặn (`IdentifierRedefinition`).
- **G4.3 Allocator:** `policy.Allocate` probe theo keyed-salt và set `Exceeded` khi cạn (fail-closed thay vì trả 0 im lặng); `InternDerived` giữ struct-kind; một `IDPolicy` dùng chung toàn project, bind theo thứ tự import-topo, freeze sau khi mọi file bind xong.
- **Đối chiếu GRAMMAR↔OB56:** không mâu thuẫn sửa được cả hai chiều — grammar thắng ở cú pháp (precedence cast §8.6, out/async §6, alias §9.4), OB56 thắng ở conversion/ABI (return riêng V-01, funcpoint không default V-05). Hai template bị dính rác trong catalog đã sửa ở extractor (`Error_GenericMissmatch`, `Error_SwitchDefault`).
- **Kiểm chứng:** `go build ./compiler-v2/...`, vet (gồm `-tags parity` session) sạch; suite `contract/diag/sema/parser/dialect/lexer/resolve/policy` xanh (kể cả test ma trận/call/allocator mới). Harness 80 fixture: **74 pass / 0 false-reject / 2 false-accept / 2 wrong-code / 2 manifest** (`expected/baseline.md`). Còn lại thuộc G5–G7: 2 manifest-only (canonical comparator), 2 syntax free-text không mã (parser strictness), event-conflict dispatch, enum-assembly (stock tự panic exit 2).

## E-078 — Phase 8 G4.5 DONE: cấu trúc hardening (A1 xoá trùng + A2 tách file + B representation)

- **Ngày:** 2026-12-27 · Trước G5 theo chỉ đạo chủ repo; mọi lát cơ học, gate harness không regress.
- **A1:** xoá package `compiler-v2/resolve` (0 importer, trùng `sema.Registry`) + dòng archguard; port 5 file test cũ (`lower`, `emit` x3, `assembly`) từ `bind.BindFile` đã xoá sang `sema.BuildRegistry`+`BindProject` qua helper `bindForTest` từng package. Kết quả: **`go vet ./compiler-v2/...` sạch toàn cây** và **`go test ./compiler-v2/...` xanh toàn bộ** (kể cả `session` mini trước đây đỏ).
- **A2 tách file theo trách nhiệm:** `sema` → `registry.go` (302, types+build), `record.go` (225), `lookup.go` (374), `editor.go` (151), `decls.go` (221), `expr.go` (635, riêng bindExpr+helper), `convert.go` (363, ma trận chuyển đổi); `ast` → `ast.go` (113 lõi), `decls.go`, `stmt.go`, `expr.go`; parser thêm `hand_type.go` (domainType/genericType). Di chuyển nguyên văn theo ranh giới hàm, import sửa theo compiler.
- **B representation:** `CallSignature.Result` là structured `*ast.TypeRef` duy nhất (xoá trường string song song + `ResultRef`); mọi entry `Types` được điền `Ref` lúc `BuildRegistry`; một hàm `TypeRef.Display()` duy nhất cho tên kiểu trong diagnostic (`typeDisplayName`/`funcSpelling` ủy thác về đó); set scalar/numeric gom về `scalarCarrierNames`/`storageCarrierNames`/`numericCarrierNames` trong `carrier.go` (xoá ba bản lặp); strict-pair theo mirror ID thô với hằng đặt tên (`pinInt=3`...); `isFailedExpr` thu gọn thành invariant cascade-guard có ghi rõ (kèm trường hợp `nil` dạng `LitExpr`); catalog bỏ đường dẫn tuyệt đối khỏi `pins` (chỉ giữ hash, regen tất định). Nhánh tách chuỗi `<...>` trong `ParseTypeRef` giữ lại như fallback tổng hợp có ghi rõ phạm vi (production đi đường structured/`Ref`).
- **Kiểm chứng cuối:** `go vet ./compiler-v2/...` + `-tags parity` sạch; `go test ./compiler-v2/...` xanh toàn bộ; `go test ./compiler-v2/sema/ -race` xanh; harness 80 fixture giữ nguyên **74 pass / 0 false-reject / 2 false-accept / 2 wrong-code / 2 manifest** (`expected/baseline.md` sinh lại). Scaffolding debug (`zdebug_test.go` x3) đã xoá.

## E-079 — Phase 8 B2 + G5 DONE: đóng nợ representation + IR typed

- **Ngày:** 2026-12-27 · Plan: `.agents/plan/PHASE-8-G5-PLAN.md` (B2.1–B2.6, G5.1–G5.3 đã tick). Authority: `GRAMMAR.md §2.8/§2.9/§7/§8/§10`, `OB56 §3.2/§3.3`, V1 `ir/ir.go` + `ir/methods.go`.
- **B2:** invariant `TypeInfo.Ref` tại mọi constructor (`addType`, record/editor entries) và điền lại toàn bộ lúc cuối `BuildRegistry` bằng `ParseTypeRef` (mở rộng alias đúng); `ForStmt` dùng `refOf`; xoá `CallSignature.Outs` + API chết `OutType`/`ResultTypeRef`/`LookupCall`/`Resolve` (0 caller); gom set scalar/numeric về `carrier.go`; **xoá nhánh tách chuỗi `<...>` trong `ParseTypeRef`** kèm test khoá `TestParseTypeRefRejectsCompositeSpelling` (spelling tổng hợp không Args → `Unknown` fail-closed). Regression tạm thời 74→71→73 trong quá trình được truy về đúng ba constructor thiếu `Ref`/alias chưa mở rộng và sửa triệt để, không khôi phục nhánh.
- **G5.1 IR:** thêm `CallMode` + `OutArg`, payload `Property/CollectionRead/GraphField/VectorAxis/Enum/LocString/FuncValue`, `BinaryValue.Opcode/Selector`, `ReturnSource`, `IndexedAssignInstr`, `Func.Scopes`; `ir/methods.go` (`OutDeclarations`, `VisibleSlot`). Test mới `ir/program_test.go`.
- **G5.2 lower:** literal qua `sema.ParseIntLiteral/ParseFloatLiteral` fail-closed (xoá `Sscanf`), binary qua `CarrierRegistry.OperatorABI`, member/index/locstring/funclit sinh payload typed, compound giữ `Op`, block scope + ghi `Func.Scopes`, iterator của `for` cấp slot trong scope của nó. Emit giữ wire cũ tạm thời cho payload mới (dịch về dạng cũ trong `fillVarValue` + nhánh `IndexedAssignInstr` slot-0) — thay thế ở G6.
- **Kiểm chứng:** `go build`/`go vet` toàn cây + `-tags parity` sạch; `go test ./compiler-v2/...` xanh toàn bộ (kể cả test mới lower literal/compound/indexed, ir payload); harness giữ **74 pass / 0 false-reject / 2 false-accept / 2 wrong-code / 2 manifest**. Scaffolding debug đã xoá.

## E-080 — Phase 8 G6 DONE: emit/assembly/validate/session theo IR typed (+ spike Ghidra DEBT-014)

- **Ngày:** 2026-12-27 · Plan: `C:\Users\N0BODY\.opencode\plan\phase8-g6-plan.md` (tick hết). Authority: V1 `emit/*`+`compwire/*`+`validate/*`, `OB56 §3.2/§3.3`, facts F-M4A-002/F-M4B-002..010.
- **G6.1 emit:** tách `emit.go` thành `graph/caller/control/operators/values(+helpers)`; `EmitAll` phát mọi graph (giữ `Emit` wrapper); opcode/selector lấy từ IR đã resolve (`binaryWire`, hết bảng tự suy khi lower đã điền); if/else mỗi arm bọc `CodeBlock` riêng với condition `true` cho else; for-range dùng `OpProcessCtlForRange` (1020); `LocString` đúng shape stock (`ListValue[key,args]` + `@LOC_STRING_V2` f12, bổ sung field VarValue 9/12/13/14/15/18 + MapValue 1/2 vào descriptor); zero theo carrier (boxed int64/vector/BigFloat = payload rỗng). Wire packed: `wire/codec.go` hỗ trợ `ListVal` trên field `packed` thành một trường LEN duy nhất (test khoá `TestEncodePackedRepeatedVarint`).
- **G6.2 assembly:** tách `types/defaults/pack`; enum carrier suy từ literal thật (string/float/bool/Color/int, auto-increment, mixed fail-closed — khớp V1 `EnumCarrierKind`); alias đệ quy union→Accept/intersection→Base packed; tuple/component/event đầy đủ với `Props` packed, attributes readonly (4|32), combine bases; default composite (list/map gắn `IsMap`+`MapValue`/tuple positional) và nil được bỏ qua đúng luật.
- **G6.3 validate:** `emit/pins.go` (`ValidateBuiltinScalars` theo pin 2/3/4/5/6/159 + opcode bắt buộc, fail-closed); `validate/bundle.go` kiểm manifest strict-decode, graph↔artifact đối chiếu hai chiều, ScriptDepend targets resolve theo graph **hoặc** assembly `.fccb`, khóa `ElementEnumValueIDs` phải là số.
- **G6.4 session:** gate pins lúc vào Compile; `EmitAll` + validate từng graph; manifest đủ dữ liệu từ `BoundFile.Facts` (components/enums/events + element-enum witnesses theo localType), phân loại import theo stem project thật: project scripts vào `ScriptDepend` (giữ triple-pass F-M4A-002, dùng tên file thật trên đĩa cho casefold), thư viện vào `ModuleDepend`; cuối cùng `ValidateBundle` toàn cục sau proof. `BuildCallIndex` đọc return type qua structured result/Ref thay vì chỉ tên trần.
- **Spike Ghidra (DEBT-014, subagent nền): 0/94 severity xác thực** — enum descriptor `DAT_00f61590` toàn 0 tĩnh (map dựng runtime), 3 template mẫu khớp catalog tại điểm phát qua `LogError(DebugInfo, template, ...)` không mang ErrorCode/Severity, không thấy registry tập trung per-code. Báo cáo đầy đủ trong `lab/oracle/ida-severity.md` (evidence `ev_607d53ba…`, `ev_fe93e91c…`, `ev_8574818d…`...). Catalog không đổi; DEBT-014 tiếp tục mở, retry khi có warm database tập trung vào writer của `DAT_00f61590`/`LogError`.
- **Kiểm chứng:** `go build`/`go vet` toàn cây + `-tags parity` sạch; `go test ./compiler-v2/...` xanh toàn bộ (19 package); `sema -race` xanh; harness 80 fixture: **75 pass / 0 false-reject / 2 false-accept / 2 wrong-code / 1 manifest** (`S006_alias` chuyển pass nhờ chuẩn hoá nil/empty trong harness). Còn lại thuộc G7: `v1corpus_casepaths` (stock tạo cả entry `PEER.fcg` theo đúng chữ hoa của import — source/manifest casefold), 2 syntax free-text không mã, event-conflict dispatch, enum-assembly (stock tự panic exit 2).

## E-081 — Baseline G6 commit + restructure R1–R4 (enum/carrier/hằng số/whitespace)

- **Ngày:** 2026-12-27 · Plan: `C:\Users\N0BODY\.opencode\plan\phase8-restructure-plan.md`. Authority: GRAMMAR §2.1/§2.7/§4.1/§4.4/§6.3/§10, `FCGParser.g4:28,128`, V1 `carrier/*`, `compwire/access.go:77-82`, `compwire/value.go:69-82`.
- **Commits (trên `feat/compiler-v2`, chưa push — DEBT-006):** `cd8582b` baseline G0–G6 (243 files, gate tái lập trước commit: vet sạch, suite xanh, harness 75 pass khớp E-080); `3f729fe` R1; `9d7b803` R2; `848691b` R3; `4581e3b` R4.
- **R1:** một luật suy carrier duy nhất `sema.EnumCarrierOf` (member tường minh phải thống nhất, implicit chỉ hợp lệ trên đường int, không giá trị nghĩa là int); xoá `enumCarrier` first-wins ở sema, `enumCarrierKind` + `parseColorLiteral` trùng ở assembly (chuyển về `sema.ParseColorLiteral`/`LiteralTextOf`/`VectorArity`). `EnumMember.Value` thành `ast.Expr` — parser giữ `VectorLitExpr` thay vì nuốt im lặng (trước đây enum vector fallback int âm thầm); decode ghi `ElementValue{ElementLiteral, Carrier: VectorN}`; xoá nhánh `UnaryExpr` chết trong decode (parser gộp dấu âm vào literal). Assembly encode enum vector đúng shape stock: VarValue f11/f8/f10, payload fixed32 theo component, component 0 bị bỏ qua.
- **Phát hiện phụ R1 (lỗi tiềm ẩn thật):** descriptor thiếu toàn bộ WireFields cho `EnumType`/`EnumItem` và VarValue field 8/10/11 — assembly phát các field này với số 0 từ trước mà harness accept/code không bao giờ decode `.fccb` nên không lộ. Đã bổ sung theo hằng V1 `compwire/access.go:77-82`; test wire mới decode cây thật và khoá payload. **Cùng lớp còn sót:** `CustomEvent`/`CustomAPI` cũng thiếu WireFields — ghi nhận để xử lý ở G7 cùng canonical parity, không sửa vội không có test khoá.
- **R2:** `EnumDecl.ElementType *TypeRef` trích typed từ `[element T]` ở parser (sema hết quét decorator chuỗi); `Param.Default`/`ParamRef.Default`/`FuncParam.Default` thành `ast.Expr` — vector param default hết bị nuốt (GRAMMAR §6.3/V9+V12).
- **R3:** hằng vô danh được đặt tên: `blobstore.maxBlobBytes`, `policy.maxCollisionRounds`; hằng assembly tách miền `ugcDeclare*` (UgcType.Declare) vs `asmAttr*` (TypeProp attrs) — cùng giá trị 4 khác miền trước đây dễ nhầm.
- **R4:** `lexer.isSpaceByte`/`isNewlineByte` là phân loại duy nhất cho 5 điểm lặp trong lexer; không tạo hằng cho LF/CR (rune literal đã có tên trong Go). Ngữ nghĩa giữ nguyên có chủ đích: `advance()` chỉ tăng dòng khi LF (parity V1 `lexer_hand.go:304` + ANTLR), CRLF = một lần xuống dòng, CR đơn lẻ không tăng dòng — khoá bằng `TestLexerCRLFLineCounting`. `lower.SpanFunc` giữ một điểm kiểm LF riêng (cùng quy tắc đếm, khác package).
- **Kiểm chứng từng increment:** test đỏ trước ở boundary mới (parser retention, carrier agreement table, registry decode, assembly wire payload + mixed diag, element typed, param vector, predicates + CRLF) → implement → `go vet` sạch, `go test ./compiler-v2/...` xanh toàn bộ, harness `-tags parity` fixture-only giữ **75 pass / 0 false-reject / 2 false-accept / 2 wrong-code / 1 manifest**. R5 (typed carrier/opcode constants thay tên chuỗi) hoãn theo trigger: chỉ mở khi có drift thật — hiện đã fail-closed nhờ `ValidatePins`.

## E-082 — R5 toàn bộ: codec guard, descriptor inventory, typed opcode constants

- **Ngày:** 2026-12-27 · Plan: `C:\Users\N0BODY\.opencode\plan\phase8-restructure-plan.md` mục R5. Đối chiếu V1: `bind/opcodes.go` (const số), `carrier.go` pin consts, `compwire/wire.go` Schemas + `access.go` field consts (hai bảng phải đồng bộ tay — nợ của V1 không mang sang).
- **R5.1+R5.2 (`1504512`):** `wire.Encode` từ chối `FieldNo==0` fail-closed — đây là lưới an toàn bao toàn bộ lớp lỗi "lookup miss thành 0" của R1, kể cả khi assembly `setField` không có collector. Descriptor bổ sung WireFields `CustomEvent` (1 ID varint, 2 Name, 3 ArgsType packed, 4 Attribute, 5 ArgsName), `CustomAPI` (1..5), `CustomParam` (1..3) theo V1 `wire.go:206-215`; trước đó event assembly phát mọi field số 0. Test: `TestEncodeRejectsZeroFieldNumber`, `TestAssemblyEventWireFields`.
- **R5.3+R5.4 (`4986415`):** `TestDescriptorInventory` parse AST của emit/assembly/sema-carrier, đối chiếu mọi schema/field/opcode/carrier literal với descriptor — đã chứng minh bắt drift bằng planted typo (`OpProcessCtlBreakz` → đỏ, revert → xanh). `binaryWire`: tên Op-prefix vắng mặt trong descriptor nay phát diagnostic `RuleInternalWireSchema` thay vì fallback im lặng về bảng legacy; tên indirect (Connect/Math.fcc) giữ nguyên đường legacy; `ValidatePins` thêm `OpProcessCtlBreak/Continue`.
- **R5.5 (`52d1dc5`):** `dialect.OpcodeName` (named string) + hằng cho đủ **28** opcode descriptor (gồm cả 3 tên legacy không tiền tố Op: `InvokeFunctionValue`, `StartFunctionValue`, `ScalarInt` — test ban đầu bắt thiếu đúng 3 tên này) + `IntrinsicConnect`. `OperatorResult.Opcode`, `emit.opcode`, `binaryWire`, `Lookup.OpcodeByName` dùng kiểu này; toàn bộ 19 điểm literal opcode trong emit/sema thành hằng (grep-clean). Số opcode vẫn nằm trong descriptor data — thêm đời compiler chỉ thay data + hằng. IR giữ `Opcode string` vì `ir` là leaf không edge tới `dialect` trong DAG (archguard) — chuyển đổi một lần ở `lower.binaryValue`. Carrier names cố ý giữ string: tập type mở (project/mirror), pin scalar được giữ bởi `ValidatePins` + inventory.
- **Kiểm chứng từng increment:** RED trước (codec accept 0, event field 0, binaryWire im lặng; inventory chứng minh bằng planted typo) → GREEN; `go vet` sạch, full suite xanh, harness `-tags parity` giữ **75 pass** sau cả ba commit. R5 đóng; nợ còn lại thuộc G7 (canonical parity đầy đủ, cache/blobcodec, slot).
