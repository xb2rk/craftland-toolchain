# Handoff — craftland-toolchain (Track A / compiler)

- **Cập nhật:** 2026-12-18
- **Repo:** `C:\Users\N0BODY\Documents\Git\craftland-toolchain`
- **Remote:** `origin` = `https://github.com/xb2rk/craftland-toolchain.git` (branch `main`)
- **Phạm vi session:** chỉ Track A (compiler/cache/wrapper/parity). Track B (ASAR/loader/devtools/Publish gate/patchmod/WASM) làm ở session fork riêng.
- **Trạng thái hiện tại:** P4 increment 2 đã xong code + docs + test (corpus 28/28, PVZ T2 pass, fish-it 524/526 graph parity). 2 graph fish-it còn lệch được ghi rõ bên dưới, **chưa vá cục bộ**.

## 1. Commit / cây làm việc

Đợt này commit 2 commit riêng (code và docs):

1. `feat(compiler): generic type model, roles, enum carriers and event witnesses (P4-2)` — code + fixture mới.
2. `docs(evidence): record P4 increment 2 and fish-it 524/526 parity` — `.agents/**`, `CHANGELOG.md`, `compiler/README.md`, `HANDOFF.md`.

Trước đợt này HEAD là `bd0700b docs(evidence): record P4 mutation parity and fish-it classification`.

Không đưa lên Git: `corpus/manifest.json` (manifest/hash project ngoài Git), log, cache, binary, fixture lớn. Chỉ fixture nhỏ trong `compiler/testdata/`.

## 2. Đã làm trong P4 increment 2

Chi tiết đầy đủ ở `.agents/memory/EVIDENCE.md` `E-015`, quyết định ở `DECISIONS.md` `D-019`..`D-023`.

- **Generic type model** (`compiler/internal/compiler/type_model.go`, `D-022`):
  - `isKnownType(file, typ)`, `scalarCarrier(file, typ)`, `nilCastDefault(file, typ)`, `coercibleTo(actual, expected)`.
  - `localDefault(file, typ)` và `nil as T` dùng chung; default value mang `source.file` (local, graph field, tuple field) để resolve enum/nominal đúng file khai báo.
  - `binding_types.go` nhận `nil as T` cho mọi T (cờ `nilCast`); `control.go` dùng `coercibleTo` cho loop bound/if guard.
- **Enum carrier** (`enums.go`, `D-021`):
  - `enumLiteralCarrier` / `enumCarrierKind` suy carrier từ literal member: string/backtick → string, `#RRGGBB[AA]` → Color, số → int; trộn carrier = invalid; enum rỗng literal → int.
  - `enumBaseName` trả `[element T]` nếu có, ngược lại `Color` khi carrier Color; `scalarColor = 87` (component Color).
  - `projectEnumType`, `enumElement`, `editorgen.go`, `resource.go` dùng chung carrier; enum element trong code/tuple/EditorGen giữ source file.
- **Operand role** (`generation/registry.go`, `dialect.go`, `manifest.go`, `D-020`):
  - `inferOperandRole` suy `EventID` / `PropID` từ mọi signature của API thư viện; xung đột → lỗi.
  - `HarvestRegistry` merge reviewed `p.Roles` (chỉ dùng cho API không có declaration nguồn như `GetReplicationData` / `SetReplicationData`), fail-closed nếu role cho API lạ, sai space/position hoặc drift so với signature.
  - `dialect.Validate` chỉ validate entry trong `Roles` (không bắt buộc non-empty); `profileOperandRoles` đọc `p.Roles()`.
  - Root cause cũ của fish-it `PlayerWishThrow.fcg` (thiếu role `DispatchEventToPlayer`) đã hết.
- **Event witness / erased generics** (`witness.go`, `parity_compare.go`, `tuple_assembly.go`, `D-023`):
  - `bindEventTypeWitness` là binder duy nhất cho event parameter type ID (tuple theo declaration name, generic/structural theo `struct:` shape), dùng chung; xóa dead code `bindStockEventTypes` và bản trùng trong `parity_compare.go`.
  - `bindAssemblyGenerics` luôn bind canonical `List` (ID 1) → `struct:List["object"]`, `Map` (ID 216) → `struct:Map["object","object"]` kể cả khi assembly không có generic declaration; nếu có declaration thì vẫn validate field erased; xung đột tên/shape fail-closed.
- **Event trùng tên giữa file** (`alloc.go`, `emit.go`, `replication.go`, `listeners.go`, `canonical.go`, `source_types.go`):
  - `allocResult.eventSites` + `eventID(file, name)`: event trùng tên ở nhiều file có ID theo declaration site; `bindEvent` trả thêm `file`; `visibleDeclAt` chỉ bắt các declaration **visible** tại site phải trùng signature (duplicate ẩn khác signature được bỏ qua); `sameParamTypes`/`sameSourceType` resolve type theo file.
  - `canonical.go` bỏ ambiguity check cho `eventSpace` (cùng tên khác site ID là hợp lệ).
  - `validate.go`: `ComponentItems` chấp nhận enum ID (khớp stock, ví dụ `Mutation` 100606 trong fish-it).
- **Multi-line string literal** (`parser/grammar/FCGLexer.g4`, `parser/lexer/fcg_lexer.go`):
  - `INTERPRETED_STRING_LIT: '"' ( '\\' . | ~["\\] )* '"'` (bỏ loại trừ `\r\n`), regenerate bằng ANTLR 4.9.3.
  - Lưu ý: `fcg_lexer.go` header đổi thành `// Code generated from FCGLexer.g4 by ANTLR 4.9.3. DO NOT EDIT.`; serialized ATN thay đổi lớn là bình thường.
  - Lệnh regen tham khảo: jar ở `C:\Users\N0BODY\AppData\Local\Temp\opencode\cc12-antlr-spike\antlr-4.9.3-complete.jar`, java JDK 21, output tạm; thay import `github.com/antlr/antlr4/runtime/Go/antlr` → `craftland/compiler/internal/compiler/parser/antlr`.
- **Fixture corpus mới (8):** `colorenum`, `controlconditions`, `dualevents`, `eventvisibility`, `localdefaults`, `multilinestring`, `nilcast`, `qualifiedevent` → tổng **28 fixture**.
- **Unit tests mới:** `type_model_test.go` (`TestEnumCarrierInference`, `TestEnumCarrierRejectsMixedKinds`, `TestCoercibleControlTypes`), `generation/registry_test.go` (`TestInferOperandRoleFromSignatures`), `tuple_assembly_test.go` (`TestBindAssemblyGenericsBindsErasedFamilies`).
- **Golden:** `compiler/testdata/golden/mini-synthetic.json` cập nhật `identity.registryHash` (`bb8ee063...`) và `identity.key` (`9d3f639c...`) do `Registry.Roles` có thêm role suy luận; proof files/manifest giữ nguyên.
- **Probe tạm:** `compiler/internal/compiler/zz_debug_test.go` đã bị xóa trước commit. Cách làm lại xem mục 5.

## 3. Kết quả test đã chạy (2026-12-18)

| Gate       | Lệnh                                                                                                                                                                                                                                                                                    | Kết quả                                                                              |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| Corpus T2  | `go test ./compiler/internal/compiler -run TestParityCorpusWithStock -count=1`                                                                                                                                                                                                          | **PASS 28/28** (~44 s)                                                               |
| PVZ T2     | `$env:FC_TEST_PROJECT='C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC'; go test ./compiler/internal/compiler -run TestParityProjectWithStock -count=1 -v`                                                                                                       | **PASS** 129.07 s                                                                    |
| fish-it T2 | `$env:FC_TEST_PROJECT='C:\Users\N0BODY\Documents\Craftland Studio\Projects\fish-it'; $env:FC_TEST_EDITORGEN='C:\Users\N0BODY\Documents\Craftland Studio\Projects\fish-it\Temp\UGCLanguage\editorGen'; go test ./compiler/internal/compiler -run TestParityProjectWithStock -count=1 -v` | **FAIL chỉ còn 2 graph** (stock=526, emitter=526; 524 equal)                         |
| Unit mới   | `go test ./compiler/internal/{compiler,generation,dialect,validate} -run '...' -count=1`                                                                                                                                                                                                | PASS                                                                                 |
| Verify     | `go run ./tools/cmd/crafttool verify`                                                                                                                                                                                                                                                   | xem log lần chạy cuối; phải xanh trước khi push (gofmt/vet/test 3 module + prettier) |

Ghi chú: `compiler/testdata/corpus` chạy chậm ~44 s; iterate bằng `-run "TestParityCorpusWithStock/<fixture>$"`.

## 4. Việc còn lại — 2 graph fish-it lệch (root cause đã khoanh vùng)

Emitter đã accept fish-it (trước đây reject 94 diagnostics), bundle validator hợp lệ, 526 file khớp; chỉ 2 graph khác canonical:

### 4.1 `_Scripts/ConsumableShop/Global/GlobalConsumableShop.fcg` (lệch tại offset canonical ~25087)

- Source line 47: `Math.Next(seed, minAmt, maxAmt + 1);` (builtin call dùng như statement, có return `int`).
- Stock wire: `FuncCaller.ReturnType` (field 9) = **3** (`scalarInt`).
- Candidate wire: `FuncCaller.ReturnType` = **18446744073709551614** (`retSub = -2`).
- Nguyên nhân: `compiler/internal/compiler/emit_lower.go` `lowerCall` có:
  ```go
  if f.result == "" || (f.builtin && ir.mode != callExpression) {
      call.V[wire.FuncCallerFieldReturnType] = v64(retSub)
  } else if id := c.returnTypeID(...); id != 0 { ... }
  ```
  Rule `f.builtin && ir.mode != callExpression` quá rộng: nó biến mọi builtin call dạng statement thành `retSub`, trong khi stock giữ declared result cho `Math.Next(...)`.
- **Nhưng không được bỏ hẳn exception**: thử đổi thành chỉ `if f.result == ""` làm fixture `bodyir` fail ở `Probe.fcg:83` (`v.Y += 2.0`, compound vector field assignment): stock dùng `retSub=-2`, candidate khi đó dùng declared result `6`. Vì vậy cần phân biệt **call thường** (stock giữ declared result) với **compound assignment/operator call đặc biệt** (stock dùng `retSub`).
- Hướng generic cần rút spec (REA/Ghidra hoặc probe thêm): xem trong `binding`/`operators.go`/`tuple_fields.go` loại callIR nào sinh ra call cho `v.Y += 2.0` (khả năng là operator/assignment lowering có `mode`/`op` riêng) và đánh dấu đúng loại đó thay vì mọi `f.builtin`. Đừng thêm điều kiện theo tên hàm.

### 4.2 `_Scripts/Global/TeleportManager.fcg` (lệch tại offset canonical ~130807)

- Source line 369: `FilterLevelObjects(LevelObjectType.Car)` (truyền vào `DefLocalVar`; signature `FilterLevelObjects(filterType LevelObjectType) List<entity<LevelObject>>`).
- Stock wire cho argument enum element `LevelObjectType.Car = 412`: **boxed int64** `{"Fields":{"16":[1],"17":[412]}}` (`IsInt64=1`, `Int64Value=412`).
- Candidate wire: **plain int** `{"Fields":{"5":[412]}}` (`VarValueFieldIntValue`).
- **Nhưng default value của element-enum lại là plain int**: fixture `collectionwrites` (`Item ItemIDType = ItemIDType.DefaultFist`, `CameraStyle CameraType = CameraAPI.CameraType.ThirdPerson`, map default `{"fist": ItemIDType.DefaultFist, ...}`) stock dùng plain int `{"Fields":{"5":[1]}}`. Thử cho mọi element-enum emit boxed int64 (`emit_lower.go` `op.elementEnum != 0`) làm fail `collectionwrites` + `generation`.
- Kết luận: representation phụ thuộc ngữ cảnh (**compile-time default** → plain int; **runtime value như function argument / expression** → boxed int64). Cần rút spec generic cho value representation của element enum theo ngữ cảnh (có thể liên quan `elementEnum`/`enumLocal` + `defaultValue` flag hoặc typed conversion khi bind argument), rồi implement một chỗ duy nhất. Kiểm tra thêm: assignment thường, return, comparison, collection literal runtime (không phải default) để đảm bảo rule đúng, không chỉ vá 2 fixture.

Sau khi fix: chạy lại `TestParityCorpusWithStock` (28/28), PVZ T2, fish-it T2 (kỳ vọng 526/526), `TestParityMutationsWithStock` (`FC_TEST_MUTATION_FULL=1` nếu có thời gian), rồi mới commit.

## 5. Cách debug canonical diff (probe đã xóa khỏi tree)

Trước đây có `compiler/internal/compiler/zz_debug_test.go` (đã xóa) tái hiện đúng các bước của `CompareOutputs` để in diff canonical của từng graph:

- Cache stock fish-it: `C:\Users\N0BODY\AppData\Local\Temp\opencode\fish-parity-debug\compiled` (đã có `ScriptManifest.json` + `.fccb` + graph).
- Cache emitter: `...\fish-parity-debug\bundle` (cần xóa khi code emit đổi để compile lại).
- Các bước chính của probe:
  1. `testToolchain(t)`, `stageProjectSources(t, projectAssets, editorGen)` cho project hoặc `assembleParityWorkspaceRoot(t, corpusFixture, realEditorGen(t))` cho corpus.
  2. Chạy stock (`runStockCompiler`) nếu cache chưa có, copy `work/compiled` ↔ cache.
  3. Compile emitter qua `loadInputsAt` + `NewBackend().Compile` (hoặc đọc cache bundle).
  4. Dựng bindings giống `CompareOutputs`: `readEditorSnapshot`, `loadBuiltinSymbol`, `loadCallables`, `bs.operandRoles(profileOperandRoles(editor.profile))`, `buildProjectIndex`, `assemblyBindings(stock/cand asms)`, `bindEditorIDs`, `bindAssemblyGenerics`, `bindEventTypes`, `bindPropertyNames`, `bindStockReceiverTypes`, `bindStockReturnTypes`.
  5. `canonicalizer{ids, roles, unproven}.key(graph, "Graph", "")` cho từng side; in `lo=i-400`, `hi=i+1200` quanh byte lệch đầu tiên.
- Kết quả diff hiện tại (stock vs cand) đã tóm tắt ở mục 4. Khi debug xong nhớ xóa file probe (`zz_debug_test.go`) trước khi commit.

## 6. Môi trường / đường dẫn quan trọng

- Toolchain thật: `C:\Users\N0BODY\AppData\Local\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release`
  - Stock oracle `fccompile_external_OB56.exe`, SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c` (1.14.0).
- Projects:
  - PVZ: `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC` (EditorGen ở `Temp\UGCLanguage\editorGen`).
  - fish-it: `C:\Users\N0BODY\Documents\Craftland Studio\Projects\fish-it` (EditorGen ở `Temp\UGCLanguage\editorGen`, có).
  - DigAPet / Bee-Swarm: thiếu `Temp\UGCLanguage\editorGen` (blocked T2 tới khi Studio mở project sinh hoặc P6).
- Go 1.27.5, Node 24.22.3; `go.work` gồm `compiler`, `tools`, `wrapper`; stdlib-only; `npm run format` (prettier root) cho docs/JSON.
- Ngoài Git: `corpus/manifest.json`, `/evidence/`, `/corpus/`; cập nhật manifest khi phân loại project/fixture thay đổi.
- `corpus/manifest.json` hiện vẫn ghi fish-it kiểu cũ (94 diagnostics) — nên cập nhật thành emitter accept + 524/526 graph parity + 2 graph còn lệch trước khi handoff tiếp theo.

## 7. Việc còn lại của roadmap

1. Fix 2 graph fish-it ở mục 4 theo hướng generic (rút spec, không vá tên hàm/fixture) → fish-it 526/526 + corpus/PVZ xanh.
2. Cập nhật `corpus/manifest.json` (fish-it parity mới, corpus 28 fixture) và docs/evidence bổ sung khi fix xong.
3. **T3 Studio thủ công** (chưa chạy): Preview cold/HIT/warm-edit, Run Game, 2 build đồng thời, rollback drill (`FC_WRAPPER_ROLLBACK=1`/`FC_WRAPPER_MODE=off`), Publish vẫn stock direct.
4. DigAPet / Bee-Swarm T2 khi có EditorGen.
5. **P5 Track B** (session fork riêng): ASAR/loader/devtools/Publish gate/patchmod; WASM chỉ lab + ADR.
6. **P6 optional cuối** (`D-015`): tự sinh EditorGenLib/EditorGenSymbol, comparator với bản Studio, fallback Studio.

## 8. Quy tắc bất biến khi làm tiếp

- Clean-room: không copy decompile/pseudocode oracle vào production; chỉ ghi Evidence/spec rồi tự implement.
- Không spawn stock lúc runtime; stock chỉ dùng trong test/parity/shadow.
- Mọi thay đổi allocator/emit/output phải chạy `TestParityProjectWithStock` (PVZ; thêm fish-it khi sửa vùng emit) và `TestParityCorpusWithStock`; `TestParityMutationsWithStock` khi sửa parser/bind/emit.
- Validator độc lập emitter; cache L1/L2 pre-ID; L3 verify đầy đủ `BundleIdentity`; không lưu `StringCollection.json`; entry hỏng fail-closed.
- Wrapper mỏng (route/lock/telemetry/staging/fallback); Publish luôn stock direct.
- Trả lời tiếng Việt; commit code và docs riêng; `crafttool verify` xanh trước khi commit; dùng `write`/`edit` thay heredoc; ưu tiên `bash`/`rg`/`sed`/`grep`, Go/gofmt chạy qua shell thường (PowerShell để có PATH `go`).
