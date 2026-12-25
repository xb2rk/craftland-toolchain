# Changelog

Mọi thay đổi đáng chú ý được ghi ở đây. Định dạng tham khảo Keep a Changelog; version theo `VERSION`.

## [Unreleased] - 2026-12-18

### Changed

- ASAR toolchain tách `asar/v1` (đóng băng, oracle parity trên stock `1.20.4813431`) và `asar/v2` (engine/catalog mới trên stock đóng băng `1.20.4825069`, SHA256 `32d0f0d4…`): catalog Zod-validated với baseline pin, semantic target (`entry:` qua HTML script src, `chunk:` qua webpack runtime map, `leafPrefix:`), anchor engine `oxc-parser` + `magic-string` (template `$vN` giữ identifier minified, duplicate fail-closed kèm mọi vị trí, scope theo method/marker), variants theo capability cho drift thật (`publish-route` compile chain, `expandOnHover` numeric, gameview entry v2) kèm invariant `publishLabelChain`, một pipeline gate/report thống nhất (`diagnose`/`rebase`/`build --strict`). Loader bootstrap resolve entry từ HTML thay vì hardcode webpack module ID. Parity: v2 build trên stock cũ byte-identical với candidate active của v1 (`7e5dd798…`). `crafttool verify`/CI/`install` chuyển sang `asar/v2`; `tools/stock-hashes.json` pin stock mới.
- Catalog v2 tách per-spec để dễ duyệt/sửa tay: `asar/v2/catalog/catalog.json` giờ là index nhỏ (`selection`/`denyList`/`baselineId`), mỗi spec một file `catalog/specs/<id>.spec.json`, dispositions tách thành `catalog/dispositions.json`; loader ghép lại và validate chéo như trước (parity sha giữ nguyên). Thêm CLI `catalog list`/`catalog show`. Audit per-spec ở `asar/v2/docs/SPEC-AUDIT.md`; `ui-controls-no-expand-on-hover` retired (upstream tự redesign hover). Nhóm perf P1 + editor specs + UX (`ui-gameview-fullscreen-btn`, `ui-publish-minimize`) port vào catalog ở trạng thái `trial`.

### Fixed

- Siết schema + selection integrity cho catalog spec: `parseSpec` từ chối khóa lạ (top-level, file entry, replacement, replace_file) và `risk` ngoài {low, medium, high}; `validateSpecs` kiểm tra tên file khớp `id` cùng tính toàn vẹn của `active.json` (id tồn tại/không trùng, đóng kín `dependsOn`, catalog có `publish-route` thì selection bắt buộc chứa nó); `specs stage` (đường `install:asar`) áp cùng kiểm tra qua `validateCatalog` nên candidate build từ selection thiếu nhãn publish bị chặn từ khâu stage. CI chạy thêm toàn bộ test suite asar; `crafttool verify` thêm gate `loader gen-spec --check`. Wrapper route `FCC_BUILD_KIND=build` thành `stock-direct` với reason `build-direct` (trước đây rơi vào nhánh unsupported); dev CLI cảnh báo khi dùng `-kind publish` (kind chỉ vào identity, vẫn emit bằng backend mới). `Get-FileSha256Lower` trong `studio-common.ps1` có fallback .NET khi `Get-FileHash` lỗi.
- `crafttool verify` (và GitHub CI) giờ chạy cả ASAR gates: `specs validate` toàn catalog (gồm enforce `retiredReason`/`retiredDate`) và kiểm tra freshness của `SPEC-INVENTORY.md` đã commit; CI cài + build `asar/` trước khi chạy verify.
- Refactor catalog spec ASAR theo đợt: schema spec có thêm `description` và trường retire có cấu trúc (`retiredReason`/`retiredDate`, `validateSpecs` fail-closed khi spec retired thiếu lý do); toàn bộ 14 spec retired được chuẩn hoá kèm lý do trích bằng chứng từ lịch sử v1, `ui-compile-signature-skip`/`sig-probe` retire trên main và vào deny-list cùng `atlas-parallel`/`gif-png-material`; gộp chuỗi nhãn publish thành một spec `publish-route` (guard install/verify kiểm đúng spec này), thu hẹp `editorgen-trace` thành `editorgen-stable-ids` với ổn định ID được gate theo mode (tắt cho publish/build, giữ stock nhất có thể); retire spec `warn-off` tĩnh (canonical là runtime module cùng tên); rút gọn các title dài nhồi lịch sử vào `description`; thêm README theo từng nhóm spec (compile/perf/editor/ui/trials/retired) và `asar/runtime/README.md` (bảng ánh xạ canonical spec↔module).
- Build/Publish trong Studio đi qua compiler mới thay vì stock-direct như công bố: spec `zz-release-route` — nguồn duy nhất thread `fcMode` để `editorgen-trace` gắn nhãn `FCC_BUILD_KIND=publish/build` — bị loại khỏi active selection từ đợt thu hẹp `3c0117e`, và `ec08ea8` chỉ thêm lại `editorgen-trace` một mình, nên wrapper nhận nhãn rỗng và route preview (emitter + cache) cho cả Publish. Sửa: đưa `zz-release-route` lại vào `asar/specs/active.json`, khai `dependsOn: zz-release-route` cho `editorgen-trace` để spec engine fail-closed khi selection thiếu nó, và thêm guard `checkPublishLabelSelection` vào `crafttool install`/`verify` (bỏ qua bằng `--allow-unlabeled-publish` khi install có chủ đích). Thêm test catalog thật (asar) và guard test (tools) chống hồi quy.
- Sửa treo vĩnh viễn sau khi kill compiler: project lock chuyển từ file-existence + heartbeat/reclaim theo mtime/PID sang OS advisory lock giữ handle (`internal/filelock`) để kernel tự release khi process chết; L3 Get/Put bỏ entry lock (entry đã publish bất biến, publish bằng rename + recheck tại commit, xoá corrupt có guard chống xoá nhầm entry vừa thay), chỉ maintenance giữ try-lock dạng skip-entry-bận; `Clean` sweep staging/temp mồ côi cũ hơn 1 giờ. Xoá thư mục cache không còn cần để cứu compile kẹt.
- Sửa toàn bộ lệch compiler so với stock OB56 đã chốt bằng REA/probe (audit mục 7–9): cặp chuyển đổi strict theo TypeID (BigFloat/Type/ScriptID) dùng chung mọi ngữ cảnh strict; miền số theo toán tử (Arithmetic nhận int/float/Number/BigFloat, int64 chỉ còn trong indexed compound, `%` loại BigFloat; vòng for nhận int/float/Number); literal nguyên đóng hộp int64 theo biên độ ngoài int32; encoder BigFloat mantissa×10^exponent; cast literal khác carrier về 0 của carrier đích; compound string phát StrConcat, Number/BigFloat qua setter mode; hex float (grammar + remap token, chờ regen ANTLR chính thức), color 3/4 ký tự mở rộng nibble, reject escape `\0`; bỏ prelude fallback cho API/enum identifier; enum boxing theo ID/carrier thay vì tên element; `var z = nil` storage `-2`; reject empty literal không expected, hàm thiếu return và trùng graph field; fingerprint toolchain pin thêm `UGCMetaTypeMap.bytes` (golden identity cập nhật).
- Bỏ phụ thuộc EditorGen không cần thiết cho function value/graph import (A-05); gom hằng opcode/sentinel về `opcodes.go` (B-02). Các mục cấu trúc A-06/A-07/B-01/B-03/B-13 được thu hẹp tường minh ở audit mục 10/D-031 (giữ nguyên dựa vào pin drift + parity); regen ANTLR chính thức chờ jar 4.9.3.
- Regen chính thức lexer/parser bằng ANTLR 4.9.3 (jar tải từ antlr.org): grammar `float_` gồm HEX_FLOAT_LIT; gỡ vá tay BasicLit/Float_, remap token và SetTokenType. Verify + corpus parity xanh trên parser đã regen (E-024/D-032).
- Validate scalar ID từ mirror đã pin tại điểm nạp builtin symbol (B-01): lệch/thiếu ID bắt buộc fail-closed, không đổi cache format.

### Added

- Khởi tạo repo `craftland-toolchain` (monorepo nhiều unit độc lập) thay cho `craftland-patcher` đã đóng băng.
- Bộ khung Go workspace: `compiler/` (module `craftland/compiler`) và `tools/` (module `craftland/tools`).
- CLI `crafttool` với `bootstrap`, `doctor`, `verify`, `version`; có unit test.
- Tooling gốc: `.gitattributes`, `.gitignore`, `.editorconfig`, prettier config/lock, `VERSION`, CI `verify.yml` (Windows).
- Bộ plan/memory/archived trong `.agents/`; `docs/README.md`; README cho từng unit.
- Tài liệu chi tiết: master plan, test plan, traceability, phase R0/R1, decisions, context, glossary, evidence, old-repo archive.
- **R1 Compiler Core + Contract + Dialect:** `PreparedInputs`/`BundleIdentity`/`VerifiedBundle`/`CompilerBackend` + proof canonical; snapshot loader/verify; `dialect` descriptor OB56/1.14.0 và bảng implicit enum offline; parser/index lexer + generated parser (grammar `cc12-antlr4.9.3`, bỏ `tokPos` toàn cục); symbolic HIR/bind, allocator tất định; emit assembly/graph/manifest, CLI `fcbackend`.
- Validator độc lập `compiler/internal/validate` với negative controls proof/identity/file/owner-PropID/event/return type/graph link/unknown wire/missing blob.
- Fixture/golden T1: `compiler/testdata/fixtures/{mini,invalid,enums}`, `compiler/testdata/golden/mini-synthetic.json`; parity T2 với stock OB56 cho mini và implicit enum; reject-parity fixture lỗi.
- Fuzz tests: `FuzzCompwire`, `FuzzLexerParser`, `FuzzEditorGenSymbolFingerprint`; guard test cấm dependency ngoài stdlib, wire codec trùng và profile trùng.

### R1.1 hardening

- **T1 hermetic thật sự:** fixture toolchain `compiler/testdata/toolchain/` (`BuiltinSymbol.json` + `StdLibrary.fcc` + fake compiler) và `internal/testenv` dựng `EditorGen`/dialect fixture; thêm `TestHermeticCompileMini/Deterministic/ImplicitEnums/MissingImplicitEnum/Invalid/SnapshotDrift/GoldenMini/Concurrent` và golden `compiler/testdata/golden/mini-hermetic.json`; chuyển toàn bộ validator tests sang hermetic (không còn skip khi không có Studio).
- **Bảng implicit enum OB56 đầy đủ:** probe offline stock cho 1.325 member của các `[element ...]` enum trong 7 module thư viện, ghi vào `dialect/profiles.json`; thêm test cho `ItemIDType`, `CameraType`, `BuiltInUIType`.
- **Corpus parity với stock:** port 19 fixture cũ vào `compiler/testdata/corpus/` (bindingeffects, bodyir, callaliases, callmodes, casepaths, collections, collectionwrites, control, editorresources, generation, graphbody, initializers, instances, links, modern_assembly, outargs, propertyvalues, tuplefields, vectorexpr) + `TestParityCorpusWithStock`; `TestParityProjectWithStock` env-gated cho project Studio thật.
- **Sửa bug qua corpus:** validator chấp nhận generic declaration rỗng tên (`declare=16`, List/Map structural) và external EditorGen graph link (`GetGlobalEntity<opGetGraphField>`), không báo sai là graph link nội bộ; parity helper bind event param derived types để so canonical; `ModuleDepend` so không phụ thuộc thứ tự.
- **Tối ưu in-process:** cache builtin index (`BuiltinSymbol` + 48 thư viện `.fcc`) theo `(compilerHash, librariesHash, mirrorHash)`; warm compile mini với toolchain thật ~74 ms/43 MB thay vì ~428 ms/176 MB (cold parse còn ~363 ms/134 MB; R2 sẽ cache đĩa/L1). Đo bằng `benchmark_test.go`; thử parse song song thư viện bị loại vì tăng allocation gấp ~2–3 lần do DFA cache riêng mỗi parser.
- **Dọn legacy/refactor nhỏ:** tách `loadCallables` khỏi `binding.go` sang `builtin_libraries.go`; xóa `runEmitBundleWithWorkers`/`writeBundle`/`writeJSON`/`writeFile`/`readGroundTruth`/`compareAllocVsGroundTruth`/`validateOutput`; đổi `labBundle` → `bundleBuilder`, env legacy `FC_PHASE3_PROFILE` → `FC_COMPILER_PROFILE`.
- **Dependency injection:** `dialect.Registry` + `snapshot.LoadOptions.Registry` + `Backend.NewBackendWithRegistry` cho phép test hermetic và toolchain review khác không đụng global state.

### R1.2 refactor & cancellation

- **Tách file lớn:** `index.go` → `ast.go` + `index.go` + `paths.go` (bỏ hẳn delta/invalidate shadow analysis không dùng); `emitgraph.go` → `emitgraph.go` + `emit_lower.go`; `binding.go` → `binding.go` + `binding_calls.go` + `binding_types.go`; `manifest.go` → `dependency.go` + `manifest.go`; `validate/validate.go` → `validate.go` + `graph.go` + `resolve.go`.
- **Dọn legacy compiler:** xóa các driver lab không còn dùng (`runEmit`, `runEmitGraph`, `runIndex`, `runDeltaInvalidate`, `emitAssemblies`); chuyển helper test `readEditorSnapshot`/`compilerContract` ra khỏi production (`editorgen_helpers_test.go`).
- **Thu gọn `internal/generation`:** loại code wrapper cũ không còn dùng (`detail`, replication, stringcollection, builtin calls, builtin scalar table, merge manifest helpers, ProcessGeneration/CompatibleSnapshot/Record, fingerprint cache/registration APIs, wrapper-only validation); giữ lại đúng toolchain pin, EditorGen symbol fingerprint, registry harvest, `PartialFields`, `ResourceKeyIDs`, `BlobSourcePath` và `ValidateGraphSignatures`. `context.go`/`validate.go` gọn còn phần compiler/validator cần.
- **Context cancellation:** `Backend.Compile` truyền `ctx` qua snapshot scan (`LoadWithContextContext`, `VerifyWithContextRegistryContext`), `buildProjectIndexContext` (worker loop), `generateBundleModeContext`, và `loadBuiltinIndexContext`; cache chỉ lưu kết quả hoàn chỉnh, không poison cache khi bị hủy. Thêm `TestHermeticCompileCanceledContext`.

### P2 — Productization / parameterized CLI + cache management

- **Đã xong `E-012`:** `snapshot.LoadOptions`/`backend.LoadOptions` thêm `DialectProfilesPath` + `DialectID` (descriptor reviewed JSON ngoài embedded, fail-closed nếu sai/không khớp toolchain; `PreparedInputs.DialectProfilesPath` runtime-only); `dialect.LoadFile`/`Registry.Select`; `fcbackend` refactor dùng public `backend.LoadInputs`/`backend.New`, flag > `FC_BACKEND_*` > default, thêm `-cache`/`-optimize`/`-profiles`/`-dialect`, giữ `-parseCache` alias; wrapper thêm env `FC_WRAPPER_DIALECT_PROFILES`/`FC_WRAPPER_DIALECT_ID` (vẫn mỏng); `cache.Store.Stats/Clean` + `compiler/cmd/fccache`; `crafttool bench|parity|cache stats|clean|prune` orchestrate subprocess; benchmark `BenchmarkCompileProject` env-gated. Tests: config precedence, alternate profiles compile, cache stats/clean, dialect load/select, wrapper env pass-through, crafttool CLI; `crafttool verify` xanh.

### P3 — Wrapper cutover Preview (code) + canonical shadow parity

- **Đã xong `E-013` (code), `D-018`:** wrapper thêm `FC_WRAPPER_MODE=off|shadow|serve` (mặc định serve), `FC_WRAPPER_ROLLBACK` pin `stock-direct` (thắng allowlist), `FC_WRAPPER_ALLOWLIST` (basename/path, rỗng/`*` = all), mode lạ fail-closed về stock.
- **Shadow canonical:** tách comparator `CompareOutputs` ra production `compiler/internal/compiler/parity_compare.go` + expose `backend.CompareOutputs`/`ParityRequest`/`ParityReport`; `TestParity*` dùng chung comparator. Shadow chạy stock ghi output authoritative, emitter/L3 chỉ vào memory, so canonical (assembly/graph/manifest/bindings/inventory), ghi `shadow.jsonl` (status, counts + sample ≤32/nhóm, `emitterMs`, `compareMs`) và telemetry `mode/shadowStatus/shadowEqual/shadowDiff`; lỗi vẫn trả exit code stock.
- **Đo & test:** stock cùng input 2 run khác 246/323 file (ID không tất định) → xác nhận cần canonical diff; PVZ staged shadow equal 323/323 (`emitterMs` 303 ms, `compareMs` 24.3 s); `TestCompareOutputs*`, `TestModesOffRollbackAndAllowlist`, `TestShadowMode*` pass; parity corpus 19/19 + PVZ project pass; `crafttool verify` xanh. Còn gate thủ công T3 Studio (Preview/Run Game/2 build/rollback drill/Publish stock).

### P4 — Gate OB56 trước Preview

- Thêm ma trận stock Debug và candidate Debug/Optimize. PVZ, DigAPet và fish-it pass 12/12 ô canonical. Optimize được kiểm như trường phân vùng cache của OB56.
- Shadow ghi thời gian stock riêng và kiểm lại identity nguồn/EditorGen sau canonical compare, kể cả khi candidate lấy bundle từ L3. Thêm script lặp lại cold, HIT, warm-edit, invalidation, concurrency và stock rollback qua CLI. T3 Run Game trong Studio còn mở.
- L3 dùng khóa liên tiến trình cho từng nhóm cache key trong lúc đọc, sửa entry hỏng, publish và dọn cache. Lỗi I/O tạm thời giữ entry tại chỗ. Stress test có nhiều Store, nhiều tiến trình và ca chia sẻ file Windows.

### P4 — Định danh carrier của enum OB56

- `crafttool parity` chạy ma trận carrier sinh từ metadata OB56. Probe bao phủ mỗi chiều của tên nominal cùng Type ID có carrier int/string và ca cùng base nhưng khác ID.
- Kiểm tương thích khi khởi tạo local, dùng định danh builtin trong callback/cast, và tách luật so sánh, điều kiện và return theo kết quả stock. Giữ `[notnull]` theo khai báo trong registry và cache. Producer r6 cách ly bundle cũ.
- Binder dùng cùng quan hệ định danh và kế thừa cho operand trực tiếp, carrier của enum và nhánh của alias hợp. Đối chiếu các tên builtin qua Type ID từ mirror và kiểm tra lại khai báo theo scope. Giữ carrier wire đã bind.
- Pin probe hai chiều và ca reject cùng base, khác miền hoặc khác enum. Bump producer lên r5 để cách ly bundle cache theo quy tắc bind mới.

### P4 — Canonical witness và ma trận compiler

- Kiểm `typeof` bằng witness tại operand đã bind, kể cả generic lồng và property default trong assembly. Canonical comparator giữ riêng số boxed thường, EventID và PropID.
- Pha cấp ID chuẩn bị ABI cho field, local, parameter và caller trước khi serialize. Dùng chung scalar encoder cho graph và assembly. Thêm probe type literal, reject type thiếu và ma trận full/incremental theo worker count.

### P4 — Registry khai báo FCC và EditorGen

- Dùng cùng declaration index cho builtin, project và EditorGen. Resolve import theo module, giữ cặp owner và property, ghép signature và ID theo module. Registry generation đọc signature bằng grammar ANTLR dùng trong compiler.
- Hỗ trợ alias hợp, giao và nhóm lồng, cạnh `[combine]`, quyền ghi field và platform của listener. Resolve `typeof` qua registry và pha cấp ID. Thêm probe dương và probe reject với stock OB56, đổi producer version và cache chứa khai báo.

### P4 — Rewrite caller và operand OB56

- Binder lưu kiểu trả về hiệu lực của mỗi thao tác. Cấp ID và emitter dùng chung phép chiếu return, gồm kiểu entity của component project và caller bỏ kết quả.
- Operand enum giữ literal carrier và kiểu element để graph và assembly dùng chung encoding. Indexed compound update dùng cùng binder với scalar expression. Thêm probe stock `calleroperand` và `invalid-enum-assembly`, đổi producer version và cache EditorGen disk format.

### P4 — Corpus / reject parity (increment 2: generic type model + fish-it)

- **Đã xong `E-015`, `D-020`..`D-023`:** thay các nhánh rời rạc bằng generic: operand role suy từ signature `EventID`/`PropID` (+ profile `Roles` chỉ bổ sung API không có declaration); enum carrier suy từ literal member (string/Color/int, trộn = invalid); type model chung `type_model.go` (`isKnownType`/`scalarCarrier`/`nilCastDefault`/`coercibleTo`) cho default + `nil as T` + control coercion; `bindEventTypeWitness` dùng chung (xóa dead `bindStockEventTypes`); erased generic `List`/`Map` bind canonical; event trùng tên giữa file có ID theo declaration site; `ComponentItems` chấp nhận enum ID; `INTERPRETED_STRING_LIT` cho phép multi-line + regenerate lexer ANTLR 4.9.3.
- **Fixture/test:** thêm 8 corpus (`colorenum`, `controlconditions`, `dualevents`, `eventvisibility`, `localdefaults`, `multilinestring`, `nilcast`, `qualifiedevent`) → corpus **28/28** PASS; unit tests enum carrier/coercion/operand role/erased generics; PVZ T2 PASS 129 s.
- **fish-it:** từ reject 94 diagnostics → emitter accept, bundle valid, 526 file; canonical parity **524/526** graph equal. Còn 2 graph lệch: (1) `GlobalConsumableShop.fcg:47` statement call `Math.Next(...)` stock giữ return type `int=3`, candidate `retSub=-2`; (2) `TeleportManager.fcg:369` arg enum element `LevelObjectType.Car=412` stock boxed int64 (`16/17`), candidate plain int — trong khi default value của element enum lại plain int (`collectionwrites`). Chi tiết + hướng xử lý ở `.agents/HANDOFF.md` / `E-015`; chưa vá cục bộ.

### P4 — Corpus / reject parity (increment 1)

- **Đã xong `E-014`:** mutation differential generator `TestParityMutationsWithStock` (9 mutation grammar-agnostic × fixture `mini`,`control`; `FC_TEST_MUTATION_FULL=1` thêm 4 corpus; stock/emitter accept-reject phải khớp, accept/accept canonical parity, reject/reject phải có diagnostics + bundle invalid).
- **Bug fix:** stock chấp nhận event khai báo trùng y hệt; `indexParsedFile` gộp event trùng cùng tên/SigHash/params, bump `parseCacheParserVer` → `fcg-antlr4.9.3-index-v3`; khác signature/component trùng vẫn reject. Fixture mới: corpus `duplicateevent` (corpus 20/20), reject `invalid-event-conflict`, `invalid-component-dup`.
- **Phân loại project:** fish-it (525 source) stock accept nhưng emitter 94 diagnostics (`assignment-value` 37, `return-value` 19, `control-binding` 10, ...; `parse` = multi-line string literal `DiceDetailBackpackScriptClient.fcg:180`); DigAPet/Bee-Swarm thiếu EditorGen (blocked). Ghi `corpus/manifest.json` ngoài Git.
- **Tests:** compiler internal PASS 55.2 s (mutation full PASS 45.3 s); PVZ project + corpus 20/20 PASS 134.2 s.

### R2.5 roadmap - performance + incremental L2

- **B1 (đã xong `E-011`):** allocator stable ID theo `sha256(namespace,key,salt)` trong `[SeedEff+1, 2^53-1]`, probing deterministic, reserved EditorGen + collision + hết range fail-closed (`Exceeded`); L2 per-graph cache đĩa dưới `ParseCacheDir/l1/_graphs`, key `l2GraphCacheVersion` + allocator version + `l2InterfaceDigest` (identity trừ source digests, EditorGen, toolchain, dialect features, roles, element witnesses, assembly interface bytes, declarations/signatures/params/positions/imports — loại trừ duy nhất `Member.BodyHash`) + file + sourceDigest; value graph bytes + manifest row + `graphFacts` + derived/runtime types; hit validate derived bằng probe allocator + decode graph + kiểm tra Graph ID, miss bind/lower canonical, store chỉ khi không diagnostics. PVZ staged: cold 23.1 s (nhiễu; full cache-off 14.96 s), warm-edit 1 graph wall 3.0 s / compile 2.12 s (312 hits/1 miss), HIT 0.63 s; first warm-edit outlier 8.8 s; output 323/323 trùng full compile; mutation interface/derived/corrupt/tamper fallback fail-closed; workers 1/2/4/8 deterministic; corpus 19/19 + PVZ parity pass.
- **A-big-2 (đã xong `E-010`):** `parallelForContext` claim việc atomic; bind song song per file (facts/unresolved/scope riêng), symbol phase tuần tự + freeze, lower + encode + dependency row song song với profile worker riêng và mutex cho `missingTypes`; merge kết quả theo canonical order. PVZ cold compile 12.7 s (bindGraph 1.53 s, bindLowerWall 1.08 s, generateBundle 4.68 s); warm-edit 1 file wall 8.3 s/compile 7.3 s; workers 1/4/8 output byte-identical 323/323; corpus 19/19 + PVZ parity pass. A-hit skip vì HIT ổn định ~0.6 s (`cacheGet` 89 ms, `writeOutput` 321 ms).
- **A-big-1 (đã xong `E-009`):** tách `bindGraphFile` + `resolveBoundGraphTypes` + `freezeTypes` khỏi `lowerGraphFile`; facts/unresolved per-file; `internType` sau freeze fail-closed nếu thiếu; output PVZ byte-identical 323/323, golden mini giữ nguyên; fixture `symbols` + determinism 1/2/4/8; PVZ parity pass. Profile warm-edit: bindGraph ~5.7 s, resolveSymbols ~2.0 s, bindLower ~3.1 s (symbol pass thêm ~1-2 s chờ A-big-2 parallel hóa).
- **A-low (đã xong, `b25fb84`, `77edbe0`, `e72bb81`):** encode graph/assembly một lần (materialize đọc lại bytes canonical), validator song song theo graph với thứ tự lỗi deterministic, L1 index+tree cache format v2, disk cache parsed toolchain/EditorGen dưới `ParseCacheDir` với checksum/xóa-rebuild fail-closed, reuse `generation.Context` trong process. Profile PVZ (`E-008`): materializeFiles 1,145→185 ms, validate 1,569→856 ms, loadBuiltin ~390→~10 ms, loadEditor ~90→~2 ms, indexWall warm 1,077→352-600 ms; cold 20,9→19,8 s; bindLower tuần tự vẫn là nút thắt chính (~8-10 s).
- Lập `PHASE-3-PERFORMANCE-INCREMENTAL.md` với baseline PVZ từ `E-007`, checkpoint A-low (single-pass encode/materialize, parallel validator, L1 index/toolchain cache/snapshot reuse), A-big (tách symbol/ID khỏi lowering + parallel lowering), A-hit timebox (L3 archive/output), B1 (stable IDs + L2 graph cache logic-only edit, false-closed fallback), B2/B3 nếu cần.
- Cập nhật `D-014`, `MASTER-PLAN.md`, `TRACEABILITY.md` (REQ-25), `CONTEXT.md`; ghi `E-007` (baseline profile clean-room + benchmark wrapper cũ: stock full 84,3 s vs clean-room cold 20,9 s; HIT ổn định 0,5-0,6 s; warm-edit 14,9 s do full rebuild).
- Roadmap sau R2.5: P2 parameterized/CLI có chọn lọc; P3 wrapper shadow/pilot/cutover Preview + T3 Studio; P4 corpus/reject parity; P5 Track B (ASAR/loader/devtools/Publish gate/patchmod; WASM chỉ lab + ADR).

### R2 cache + wrapper mỏng

- **Public API:** chuyển `contract` ra `compiler/contract`; thêm `compiler/backend` (`LoadInputs` + adapter `Backend`) và `compiler/cache` (L3 exact-bundle store `Open/Get/Put/Prune`, namespace producer/version, atomic stage/rename, verify proof/identity/validation/file set, reject `StringCollection.json`, corrupt entry removed fail-closed, prune bảo vệ entry vừa dùng).
- **L1 parse cache:** `compiler/internal/compiler/parse_cache.go` cache cây parse theo content SHA-256 + parser version + dialect ID; entry binary có digest/header, ghi atomic, hỏng bị xóa + parse lại; không cache file lỗi parse; `CompileOptions.ParseCacheDir` runtime-only. Sửa 1 file chỉ parse lại đúng file đó (`TestParseCacheOnlyReparsesChangedFile`). Benchmark index mini warm ~1.34 ms/130 KB so với ~35.6 ms/30.7 MB (chưa cache).
- **Wrapper `craftland/wrapper`:** thêm module vào `go.work`; `cmd/fcwrap` parse argv Studio, delegate Publish/`-c`/flag lạ/help/version, lock project file heartbeat+token, snapshot → L1/L3 → emitter/fallback stock direct, output atomic swap, telemetry JSONL; env `FC_CACHE_DIR`/`FC_WRAPPER_*`/`FCC_BUILD_KIND`; test đầy đủ fallback/cache corruption/concurrency/race.
- **T2 corpus:** 19/19 fixture canonical parity giữ nguyên xanh; smoke thật OB56 + toolchain thật trên fixture mini đạt Preview compile/cache-hit + Publish stock direct. Bằng chứng `E-005`.

### Changed

- Chuyển định hướng từ "port 1:1" sang clean-room rewrite có oracle; chỉ giữ tương thích biên ngoài (Studio CLI/output/ASAR runtime).
- Tách trách nhiệm: compiler/cache/wrapper (Go), ASAR/devtools (Node/TS), lab (oracle/bench), release manifest pin chéo.
- Implicit element enum không còn spawn stock lúc runtime: lấy từ bảng offline trong `dialect/profiles.json`, fail-closed khi thiếu; parser dùng chung một `compwire` codec duy nhất.

### Notes

- `Publish` vẫn stock direct; emitter chỉ dùng Preview khi dialect/hợp đồng được chứng minh.
- Repo cũ `craftland-patcher` chỉ còn vai trò oracle/rollback.
