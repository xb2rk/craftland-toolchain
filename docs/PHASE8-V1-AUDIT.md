# Audit-0 — Register mechanism V1 + census ID/drift (2026-12-29)

Bước đầu của đợt big-bang theo V1 (plan: `.opencode/plan/2026-12-29-bigbang-v1-audit-redesign-plan.md`).
Audit này **không sửa code**. Nó trả lời: (1) mọi field ID trong wire thuộc lớp nào theo
taxonomy F1/F2/A1/A2/S và đang do ai mint/join/resolve; (2) mechanism cốt lõi nào của V1 đã được
port, drift chỗ nào, chưa port chỗ nào; (3) domain nào giữ nguyên / vá / big-bang.

Nguồn sự thật theo thứ tự AGENTS.md: GRAMMAR > stock pins/oracle > facts V1 đã neo.
Mọi tham chiếu `file:line` là của cây tại thời điểm audit (HEAD `dc011b3` + bản working tree).

Trạng thái engram tại thời điểm audit: MCP hồi phục, `mem_doctor` 10/10 ok, project
`craftland-toolchain` nhận diện qua git remote — không cần clear/migrate.

## 1. ID census — taxonomy và từng field

Taxonomy (theo plan §2, phân loại theo **provenance**, không theo giá trị số):

- **F1 FixedStock**: ID do editor/stock sở hữu (`app.asar`/EditorGenLib snapshot +
  BuiltinSymbol mirror + carrier pins). Khớp tuyệt đối; nuôi fingerprint/cache.
- **F2 SemanticDerived**: danh tính cấu trúc type phái sinh. Số do allocator cấp; so khớp bằng
  cấu trúc qua witness.
- **A1 AllocatedNamed**: symbol của project (type/prop/event space). Số tự do, tự nhất quán.
- **A2 PathPositional**: suy từ đường dẫn/vị trí nguồn (chuỗi). Chuẩn hoá spelling.
- **S Sentinel**: không phải ID (`RetVoid=-1`, `RetSub=-2`, pin `0`=object).

Bảng phân loại wire hiện có một nguồn duy nhất cho không gian ID:
`idFieldSpaces` trong `compiler/internal/wire/schema.go:116` (26 field, 4 space
`type`/`owner.property`/`event`/`api`, port từ V1 `compwire.IDFieldSpaces`). Nâng cấp SOT
đã lập ở plan §7: thêm cột provenance vào đúng bảng này thay vì tự phân loại rải rác.

### 1.1. Field số (đã có trong `idFieldSpaces`)

| Field nhóm | Space | Lớp thực tế theo provenance | Mint/Join hiện tại | Resolve/tiêu thụ | Gate | Drift ghi nhận |
| --- | --- | --- | --- | --- | --- | --- |
| `UgcType_ID/BaseTypeIDs/AcceptTypeIDs/GenericsID/T0ID/T1ID`, `TypeComp_ID/Addables/MutuallyExclusives`, `EnumType_TypeID/ItemTypeID`, `TypeProp_Type`, `CustomParam_Type`, `VarDef_TypeID`, `FuncCaller_ParamTypes/ReturnType`, `FuncDefParam_Type/OutType` | type | Hỗn hợp theo **từng giá trị**: pin builtin (F1), wire ID builtin/editor (F1), ID đã cấp phát project (A1), derived intern (F2), sentinel (S, chỉ ReturnType) | pins: `dialect` carrier table; F1: join ở sema `wireIDs` (mirror+editor, `sema/wire_ids.go`); A1: alloc space `type`; F2: alloc `InternType` qua sema `DerivedTypeID` | emit đọc TypeRef.IDs đã stamp (lower) cho hầu hết; assembly dùng declared projection qua `assemblyTypeID` | F1 exact; F2/A1 witness; S exact | Phân loại theo range (`> IDFloor`) thay vì provenance ở validate/parity/graphrow — xem §1.3 |
| `TypeProp_ID`, `TypeComp_Props` | owner.property | A1 (prop project) hoặc F1 (prop builtin/editor/native, kể cả ID âm) | A1: alloc space `prop`; F1: `PropBinding`/mirror props/editor props | emit `propID` qua `Reg.PropBinding` (chưa stamp hết vào IR); facts/index qua `SymbolNumbers` | F1 exact; A1 witness | Prop ID là nhóm emit còn resolve qua oracle nhiều nhất |
| `CustomEvent_ID`, `Rule_EventType` | event | A1 (event project/listener, space `event`) hoặc F1 (stock/editor event) | A1: symbol phase `SpaceEvent` (`sema/symbol_phase.go:70`); F1: mirror `EventsByFile`/editor `Events` | Rule do emit ghi theo binding sema; parity bind listener bằng witness tên | F1 exact; A1 witness tên | Hai đường cấp số khác bản chất (allocator vs mirror) cùng một field — phải phân biệt bằng provenance, không bằng số |
| `CustomAPI_ID`, `FuncCaller_Type` | api | F1 thuần (API builtin; opcode là hằng dialect) | Mirror `APIsByFile` qua `Reg.APIID(module,name)`; opcode đỉnh từ `dialect` | emit `apiID` qua Reg | Exact | `FuncCaller_Type` lẫn opcode hằng số (không phải ID) với API ID mirror — cùng space, khác bản chất; audit chấp nhận vì mirror là nguồn F1 duy nhất |

### 1.2. Field chuỗi mang danh tính (A2) và manifest JSON

| Field | Lớp | Mint hiện tại | Chuẩn hoá parity | Ghi chú |
| --- | --- | --- | --- | --- |
| `Graph_ID` | A2 | `assembly.GraphIDFunc(ed)` (base64 prefix\|\|path — canonical-path-id owner ở assembly theo doc toolchain) | fold qua `canonicalPathString` | Đường dẫn tuyệt đối của máy chạy — không bao giờ so thô |
| `VarDef_ID`, `FuncCaller_ID` | A2 | vị trí nguồn `file:dòng:cột`, cột **0-based** (`emit.posString`, sửa C2a) | fold path + giữ hậu tố vị trí | Neo token nào (dot/member name/head) là quyết định sema/emit (C9) |
| `VarValue_StringValue` (chứa position/blob ID) | A2 | declPos qua `posString`; blob ID base64 đường dẫn | fold string + thử decode base64 (C4) | Cùng một field chứa cả literal người dùng — fold có guard `Assets/` |
| `Assembly_OriginalScriptPath` | A2 | đường dẫn nguồn | fold | — |
| Manifest `GraphID2Path` key | A2 | = `Graph_ID` | qua inventory key | — |
| Manifest `ScriptDepend.Scripts` | A2 (blob ID) | session `ScriptImports` → assembly blob | qua bindings | Hiện mimic stock lặp ×3 (`assembly/manifest.go:120`); quyết định đã chốt: quay về V1 sort+compact ở D5 |
| Manifest `ComponentItems/EnumItems/EventItems`, `PartialPropItems` | A1/F1 lẫn theo phần tử | facts (xem §3) + graphrow merge | witness theo space | Array hỗn hợp provenance là điểm phải phân loại từng phần tử, không phân loại theo field |
| Manifest `ElementEnumValueIDs` key | F1 (key số) | session join qua `SymbolNumbers` theo **tên** (`session.go manifestInput`), fallback key tên cho hermetic (`assembly/manifest.go` doc tự ghi drift này) | so chuỗi key | Lỗi lớp digapet `VFXType` vs `29` nằm ở đây: join theo tên thay vì SymbolID typed |

### 1.3. Ai mint / convert / resolve — bản đồ điểm chạm

**Mint (số tự cấp)** — toàn bộ nằm ở `compiler/internal/alloc/`:
`StableID` (hash `sha256(namespace\0key\0salt)` mask `MaxStableID` `alloc.go:76`),
`Allocate/AllocateOrdered` theo space `type|prop|event`, `InternType` cho derived
(`alloc/derived.go`, namespace `"derived:"+kind`, kind là hậu tố khoá đã đóng băng:
`List/Map/func/entity`). Seed hiệu dụng tính ở session:
`max(UIDSeed, IDFloor)` (`session/session.go:114`, `toolchain EffectiveSeed`).
**Phát hiện:** session gọi `alloc.New(seed, nil)` và không có caller production nào gọi
`Reserve()` — tập reserved của editor (snapshot có sẵn `Reserved`, `editor_snapshot.go:106`)
**không được truyền vào allocator**. V1 `AllocateWithEditor` nạp reserved từ editor
(`alloc/alloc.go:213` V1). Hiện tại chỉ dựa vào ngưỡng `seedEff`; nếu một ID reserved
nào lớn hơn seedEff thì va chạm có thể xảy ra. Verdict: **drift thật, sửa ở D1**
(truyền `snapshot.Reserved` vào `alloc.New`).

**Join F1** — toolchain nạp một lần: Mirror (`BuiltinSymbol.json`: types/enums/components/
props/events/APIs) và `EditorSnapshot` (`EditorGenSymbol.json`: prefix, UIDSeed, Reserved,
Types/EnumIDs/Components/Props/Events/Graphs). sema nối vào bảng `wireIDs` theo SymbolID
typed: builtin qua `AttachMirror`/`mirrorWireID` (`sema/wire_ids.go:22,130`), editor qua
`joinEditorWireIDs` (`:172`). Điểm yếu đã biết: component builtin join theo
`ComponentsByFile[path.Base(module)][name]` — module base không khớp khóa mirror là miss.
Đây là nghi phạm chính của open item A-UIW (§5).

**Convert `uint64`** — đếm thực tế trên cây: `.Uint64()` ở emit 35, assembly 19, parity 22,
alloc 14, sema 9 (kể cả test). Nội bộ domain còn lưu khoá `uint64` ở:
`alloc` (`taken/spaces/byID/reserved` dạng `map[uint64]`, `alloc.go:29`), `assembly`
(`SymbolNumbers/BindingNames` trả `map[uint64]...`, facts sets, `Index` props/paths),
`parity` (`Bindings map[IDSpace]map[uint64]string` + các bảng witness). Cast dẫn xuất
`uint64(...)` ngoài test: emit 9, assembly 3, session 2. Đây là phần việc dọn ở D1/D5/D7
theo quyết định §2.1 của plan: miền thuần `dialect.ID` (vốn đã là `type ID int64`),
uint64 chỉ còn ở codec varint của wire và phép hash.

**Resolve lúc encode (oracle)** — emit vẫn giữ `*sema.Registry` trong `Deps` với 14 điểm chạm
production: `ReceiverReturnIDValue` (value.go:206), `ScalarCarrier` (value.go:430,443;
assembly.go:261), `APIID`/`EventIDByName`/`PropBinding`×2/`IDFor`/`WireID` (types.go),
`EditorGraphFieldByTarget` (member.go:146), `StableID("alias",...)` (assembly.go:364 —
**mint số ngay tại emit cho alias child**, trái với nguyên tắc stamp-trước-encode),
`DerivedByID`×2 (generics.go). Lower đã stamp ba projection ID của TypeRef và SymbolID của
header (`lower/types.go:42`, `markHeader`), nhưng prop/event/API/alias ID chưa stamp vào IR.
Verdict: backlog Inc9b chưa đóng — chính là việc của D3+D4.

**Phân loại bằng range số (drift hệ thống):** `graphrow.go` dùng `id >= floor`
(`uint64(dialect.IDFloor)`) để quyết định thuộc tính đưa vào row; `validate/graph.go:207`
so thô tương tự; parity so `id <= IDFloor` ở nhiều điểm. Khi một ID F1 lớn hơn IDFloor
(editor seed vượt sàn) hoặc ID A1 bị đọc như F1, phân loại lật. Đây là drift lớp khái niệm,
không phải lỗi từng chỗ — sửa bằng provenance stamp (D3) + predicate tập trung (D1/D6).

## 2. Register mechanism V1 → bản hiện tại

Chú thích verdict: **ported** = cơ chế tương đương đã land và có fixture; **drift** = có port
nhưng khác V1 ở điểm ảnh hưởng hành vi/độ chặt; **chưa port** = cố ý hoãn (Phase 9) hoặc bỏ sót;
**khác có chủ đích** = lệch V1 theo GRAMMAR/quyết định đã ghi.

### 2.1. `bind/` (→ sema + lower + một phần emit)

| Mechanism V1 | Nằm ở V1 | Bản hiện tại | Verdict |
| --- | --- | --- | --- |
| Declaration registry (resolve/visible/qualified import theo site) | `declarations.go` | `sema/registry_resolve.go` (SymbolID typed thay chuỗi `file#name`) | ported |
| Binding keys cho parity (`NamedBindingKey`, `FuncDerivedBindingKey`, `ReceiverBindingKey`, `EventShapeBindingKey`, `GenericTypeBindingKey`...) | `bindingkey.go`, `bindings.go` | parity `Bindings` theo `(IDSpace, id)` + tên; witness riêng từng loại | drift: V1 `BindKey` **lỗi khi xung đột**; bản hiện tại bind first-wins hoặc im lặng không bind (diff thay error) — xem A-PARITY |
| `bindAfter`/`commitOutputs` (out-var sống qua toán hạng phải) | `binding.go`, `body_ir.go` | sema check sequences | ported (Inc0, census pvz 173→35) |
| Type-ID của nguồn: `TypeIDOfSource`, derived theo spelling, collection/entity suy từ node | `typid.go:15` | `sema/derived.go DerivedTypeID` + `storage_ids.go storageRules` trên typed payload | ported, nâng cấp typed; còn open item A-UIW |
| Storage decision list (erased List/Map, enum element, funcpoint...) | `storageTypeIDFor` (graphfile.go) + typid | `storageRules` ordered rows (`storage_ids.go:46`) | ported Inc?/8R; row order là ngữ nghĩa, đã có provenance |
| `entityReturnBinding` + `returnTypeID` (Entity/Global→receiver singleton; project comp→`module#name`; builtin/editor→wire ID; editor-gated) | `entity_return.go:21,73` | `storage_ids.go returnID/entityReturnID/entityReturnKey` | **drift**: (i) cổng Kind thêm `KindGraph` (C9, có chủ đích); (ii) thêm cổng `OriginProject` — V1 lấy mọi component decl thấy được; (iii) join wire thu hẹp về một đường `WireID` thay ba bảng của V1 (BS TypesByName/ComponentMirror/editor) — nghi phạm A-UIW; (iv) switch theo **tên** `"Entity"`/`"Global"` giữ nguyên từ V1 (cả hai đều stringly; nên đổi sang so pin/wire ID) |
| `BindStockReturnTypes` (witness theo class từ khai báo builtin + func project; xung đột = error) | `entity_return.go:110` | parity `bindDerivedReturnIDs` + oracle `BuiltinReturnClasses/DeclaredReturnClasses/ReturnClassKey` | ported D2; fail-mode drift như trên |
| `BindStockReceiverTypes` (chứng minh shape caller intrinsic rồi mới bind) | `witnessbind.go:41` | parity `bindReceiverWitness` (gom theo kind, bất đồng thì không bind) | ported C3; V1 còn kiểm tra tên caller + không tham số và **error** khi không chứng minh được — bản hiện tại chỉ kiểm tra nhất quán, nới lỏng hơn |
| `graphReceiver` + `SelectorPosition` (receiver tổng hợp neo tại dot) | `project_calls.go:196` | emit `member.go` graphFieldReceiver (dot) vs `call.go` (member name) | ported C9 — tách field-read/call đúng mẫu stock |
| `graphRegistrationID`/`CandidateGraphID`/`displayPath` | `graph.go` | seam assembly `GraphIDFunc/DisplayPathFunc` truyền qua `emit.Deps` | ported |
| Assignability/cast/operator matrices | `source_types.go`, `binding_types.go`, `operators.go` | `sema/assign_*.go`, `cast*.go`, `operator_matrix.go` | ported Inc5/Inc6; 3 ô lệch stock đã ghi divergence (I6P42/46/55) |
| Enum trần + element enums | `enums.go`, `element_enums.go` | `sema/elementenums.go` + bảng giá trị `dialect/implicitenums.json` (1325 entries từ V1 `profiles.json`) | ported; SOT giá trị chuyển từ V1 profile sang dialect (đúng chủ: data ở dialect, trigger ở sema) |
| Property binding (builtin/editor/đồng hành) | `replication.go`, `builtin_bind.go` | `sema` member resolution + `PropBinding` | ported |
| Collection read/write + collection API ID | `collection_ir.go` | `sema/collections.go` + emit | ported |
| Alias declaration/accepts | `aliases.go` | sema alias handling; emit còn `StableID("alias", childSite)` lúc encode (`assembly.go:364`) | **drift**: mint số tại emit — phải stamp ở D3 |
| Listener ID | `listeners.go listenerID` | sema listener binding (space `event` qua symbol phase) + parity witness tên | ported C8 |
| Symbol phase pre-intern (`PreInternAssemblyFieldTypes`, resolve*) | `symbol_phase.go` | `sema/check_intern.go InternDerivedTypes` + `symbol_phase.go AllocateNamedSymbols`, freeze ở session | ported |
| Editor part-import member | `editor_graphs.go bindEditorGraphField` | rule `member-editor-part-import` | ported Inc0 |
| Vector ABI/literal/axis | `vector_expr.go` | sema vector + emit operator tables | ported Inc6 |

### 2.2. `emit/` (→ emit + assembly)

| Mechanism V1 | Nằm ở V1 | Bản hiện tại | Verdict |
| --- | --- | --- | --- |
| `assemblyPropertyTypeFor` + `emitAssemblyGeneric`/`AssemblyGeneric` (chỉ field tuple/component đăng ký generic; erased khai khi field chạm) | `emit/tuple.go:63,72` | `emit/generics.go collectHeaderGenerics` | ported C8 (trước đó over-declare từ event params — đã sửa) |
| `EmitAssemblyForFile`/`ugcTypeMsg`/`defaultValueMsg` | `emit/assembly.go` | `emit/assembly.go` header handlers + `emitFieldDefault` | ported; còn resolve qua Reg ở các điểm §1.3 |
| `buildDependencyIndex`/`graphRow`/`newManifest` | `emit/dependency.go` | `assembly/index.go`, `graphrow.go`, `manifest.go` | **drift cấu trúc**: V1 graphRow đọc một nguồn wire; bản hiện tại **gộp facts (từ IR) + walk wire** trong `GraphRow` (`graphrow.go:13` doc tự mô tả "merges") — hai SOT cho một row. Việc của D5 |
| `GenerateBundle` + L2 digest/cache key/restore | `emit/bundle.go` (1090 dòng) | session pipeline chạy thẳng; không có tầng cache | chưa port — **có chủ đích**, thuộc Phase 9 deferred-seam |
| `MaterializeFiles`/`ParseScriptManifest` | `emit/files.go` | `assembly.Materialize` | ported |
| `LoadBuiltinSymbol`/`ValidatePins` (fail-closed lúc load) | `emit/validate.go` | toolchain mirror load + `dialect.ValidatePins` | ported |
| Scripts formula | V1: sort + compact (intentional-delta của V1 so stock) | Hiện tại: mimic stock imports×3 (`manifest.go:120`, `session.go:329`) | **khác V1 có chủ đích ngược chiều** — C6 theo stock; quyết định 2026-12-29: quay về V1 + ledger ở D5 |

### 2.3. `alloc/` (→ alloc + sema)

| Mechanism V1 | Nằm ở V1 | Bản hiện tại | Verdict |
| --- | --- | --- | --- |
| `StableHash`/`StableID` (namespace byte giữ nguyên `"type"/"prop"/"event"`; probing né reserved/collision) | `alloc/alloc.go:145,172` | `alloc/alloc.go:76,90` — cùng công thức byte | ported |
| `Allocate` + `topoOrder` (thứ tự topo của index quyết định probing) | `alloc/alloc.go:185,308` | `AllocateOrdered` theo thứ tự symbol phase của sema | drift: thứ tự deterministic nhưng là thứ tự nội bộ sema; mục tiêu D1 là sort theo danh tính để là hàm thuần của tập |
| `AllocateWithEditor` nạp reserved + floor từ editor | `alloc/alloc.go:193,213` | `alloc.New(seed, nil)` ở session, không Reserve | **drift** (xem §1.3) |
| `eventID(file,name)` | `alloc/alloc.go:115` | space `event` cấp ở symbol phase | ported về chủ sở hữu; cần đối chiếu byte key khi D1 đóng băng builder |
| `InternType`/`FreezeTypes`/`MissingTypes` | `alloc/derived.go:20` | `alloc/derived.go` giống hệt vai trò | ported |
| `ValidateL2Derived`/`RestoreDerived`/`RollbackDerived` | `alloc/derived.go:72,100,128` | không có | chưa port — thuộc tầng cache Phase 9 |
| `Facts` (GraphFacts/ElementWitness/ElementStorage ghi lúc bind) | `alloc/facts.go` | `assembly/facts.go DeriveFacts` từ IR sau freeze, qua `reg+al` oracle | **drift chủ sở hữu**: V1 ghi tại bind point; bản hiện tại tái suy từ IR bằng oracle (`factDeriver.symbolNum/propBinding/joinedNum`) — việc của D5 (stamp facts lúc check/lower) |

### 2.4. `generation/` + `carrier/` (→ toolchain + dialect + session)

| Mechanism V1 | Nằm ở V1 | Bản hiện tại | Verdict |
| --- | --- | --- | --- |
| `HarvestRegistry` + infer operand roles từ mirror | `generation/registry.go:254` | toolchain mirror + `session.InferRoles` → `validate.Options.Roles` | ported |
| `ReservedID(id)` predicate | `generation/registry.go:221` | không có predicate tương đương; thay bằng so `IDFloor` rải rác | drift (gộp trong finding reserved §1.3) |
| Tách fingerprint stable/volatile (`SymbolFingerprintParts`, ERes*) | `generation/symbolparts.go` | `toolchain/fingerprint.go EditorFingerprintParts` + `Generation.Digest/RawDigest/SemanticDigest` | ported — đây là lớp F1/cache chạy đúng thiết kế, giữ nguyên |
| `NewGenerationFromProfiles`/identity | `generation/context.go` | `toolchain.NewGenerationFull` | ported |
| `WalkFuncTree/WalkVVTree` | `generation/graphwalk.go` | validate wirewalk + parity walks | ported, tách chủ theo câu hỏi |
| Carrier registry một chỗ (lookup/zero/literal/enum decode/pins) | `carrier/carrier.go` (651 dòng) | `dialect/carrier.go` (data+validate) + `emit/carrier_behavior.go` (encode) + `sema/cast_literal.go` (verdict) | **khác có chủ đích**: một registry của V1 tách theo chủ câu hỏi (Inc5) — đúng AGENTS, không phải drift |
| Validate graph signatures/partial fields | `generation/validate.go` | `validate/` package | ported |

## 3. Drift tính năng/domain (đối chiếu plan §7, đã kiểm chứng)

1. **sema god-package (9752 LOC, 43 file):** `Registry` ôm resolve tên + projection ID +
   mirror joins + allocator giữ lại (`AttachMirror`/`AttachAllocator`, `wire_ids.go`).
   Cùng một câu hỏi ID được trả lời ở sema, alloc và `assembly.SymbolNumbers`.
2. **Element-enum ba tầng:** trigger ở sema (`resolveEnumItem`), resolve giá trị ở session
   (`session.go` vòng `ImplicitEnumValues`), phát hành ở assembly override. Ngoài ra key
   manifest join theo **tên** (`manifestInput` `EnumIDs map[string]uint64`) — gốc lỗi
   digapet `VFXType` thay vì số `29`.
3. **Manifest hai nguồn:** `GraphRow(g.Msg, facts)` gộp facts từ IR và walk wire
   (`assembly/graphrow.go:21`), cộng `DeriveFacts` tự resolve lại qua oracle thay vì đọc stamp.
4. **Validate options lắp tay ở session:** `Mirror`, `AllocatedEnums`, `DerivedIDs`, `Roles`
   dựng thủ công trong `Compile` (`session.go:203,216`) và `SymbolNumbers` được gọi lại
   nhiều lần (`session`, `manifestInput`, facts) — V1 có `generation.Context` mang sẵn các
   bảng này. SOT của bảng F1/derived đang nằm ở khâu orchestration thay vì Generation.
5. **Parity oracle dựng trùng trong test:** `realproject_test.go:342` tự dựng oracle từ một
   registry thứ hai; production `Compare` nhận oracle rời. Một đường dựng duy nhất sẽ đến từ
   việc `Compile` trả kèm oracle (D7).
6. **Reserved set bị rơi ở khâu wiring** (chi tiết §1.3) — drift duy nhất trong nhóm này có
   nguy cơ va chạm ID thật, không chỉ là vấn đề cấu trúc.

Không phải drift (đã xác nhận có chủ đích): thuật toán lexer/parser giữ nguyên kèm goldens;
carrier tách chủ theo Inc5; cache L2/incremental/parallel/studiowrap/filelock/blobcodec của V1
nằm trong 6 row `deferred-seam` chờ Phase 9 — audit ghi nhận để không bị tính là "thất lạc".

## 4. Bảng phân loại domain: giữ nguyên / vá / big-bang

| Domain | Verdict | Việc chính (theo plan §3) |
| --- | --- | --- |
| `toolchain` | giữ, vá nhỏ (D0) | Generation mang sẵn bảng F1+reserved; một API snapshot duy nhất |
| `alloc` | **big-bang nhỏ (D1)** | Truyền reserved thật; sort danh tính trước probing; khoá nội bộ `dialect.ID`; builder danh tính đóng băng byte duy nhất |
| `sema` | **big-bang phần identity (D2)**, phần resolve giữ | Bảng quyết định declared/storage/return phủ đủ Kind×Origin×Carrier; bỏ switch theo tên Entity/Global; Registry thôi giữ allocator sau symbol phase |
| `lower` | vá mở rộng (D3) | Stamp nốt prop/event/API/alias/receiver ID vào IR |
| `emit` | **big-bang (D4)** | Xoá `Deps.Reg` + 14 điểm oracle; thuần encoder trên IR đã stamp |
| `assembly` | **big-bang (D5)** | Facts từ stamp (bỏ oracle tái resolve); một nguồn cho manifest row; join theo SymbolID typed; Scripts về V1 sort+compact |
| `validate` | vá (D6) | Bỏ so thô `IDFloor`, dùng provenance; nhận bảng từ Generation |
| `parity` | **big-bang hạ vai (D7)** | Isomorphism witness là cổng; bỏ đếm diff thô; oracle từ chính compile |
| `session` | vá | Truyền reserved; Generation một mối; hết lắp tay validate options |
| `wire` | vá | Thêm cột provenance vào `idFieldSpaces` (SOT phân loại) |
| `frontend`, `contract`, `source` | giữ nguyên | Chỉ đối chiếu golden/contract cũ |

## 5. Open items phát sinh từ audit (probe trước khi sửa ở domain liên quan)

- **A-UIW:** `entity<UIWidget>` ở fishit (`GetBaitDetail/GetEquipBaitBtn/GetBaitShopBuyBtn`):
  stock derived `100896/100905`, candidate trả `13/41` (storage fallback). Cần truy vết:
  SymbolID của `UIWidget` (Kind/Origin/Module) + vì sao `WireID` miss
  (`mirrorWireID` nhánh component theo `ComponentsByFile[path.Base(module)]`, hoặc symbol
  không phải `KindComponent`). Đây là bằng chứng sống cho drift §2.1 hàng `entityReturnBinding` —
  sửa bằng bảng phủ đủ ma trận ở D2, không patch riêng UIWidget.
- **A-RESERVED:** kiểm tra trên snapshot thật: có ID reserved nào `> seedEff` không.
  Nếu có, va chạm hiện tại là lỗi thật chứ không chỉ là rủi ro lý thuyết.
- **A-PARITY-FAILMODE:** V1 witness xung đột thì error; bản hiện tại không bind và báo diff.
  Chốt fail-mode khi làm D7 (khuyến nghị: giữ không-bind-nhưng-loud, vì harness test-only).
- **A-ALIAS-STABLEID:** alias child ID mint tại emit (`assembly.go:364`) — đưa vào danh sách
  stamp của D3, kèm đối chiếu byte key với V1.
- **A-EVENTKEY:** đối chiếu byte identity của event space giữa symbol phase hiện tại và
  `eventID(file,name)` của V1 trước khi D1 đóng băng builder.

## 6. Phương pháp và bằng chứng

Đã đọc trực tiếp: `wire/schema.go` (toàn bộ bảng ID), `dialect/id.go`, `alloc/alloc.go` +
`alloc/derived.go`, `sema/storage_ids.go`, `sema/derived.go`, `sema/wire_ids.go`,
`session/session.go` (pipeline + manifestInput), `assembly/index.go`, `facts.go`,
`graphrow.go`, `manifest.go`, `toolchain/editor_snapshot.go` + `generation.go`,
`parity/parity.go` (BindingsOf + witness), `validate.Options`; phía V1:
`bind/entity_return.go`, `bind/witnessbind.go`, `bind/typid.go`, và inventory hàm của toàn bộ
`bind/emit/alloc/generation/carrier`. Đếm bằng `rg`: `.Uint64()` và `map[uint64]` theo package,
điểm chạm `Reg.` trong emit, caller của `Reserve(` (duy nhất định nghĩa, không caller production).
Inventory LOC đo bằng `find`+`wc` trên cả hai cây (số liệu ở header plan §1.1).

Cổng đóng Audit-0: mọi field ID của wire schema có lớp (§1), mọi mechanism cốt lõi của V1 có
verdict (§2), mọi drift của plan §7 đã kiểm chứng đúng/sai (§3). Các redesign D0–D7 chờ duyệt
báo cáo này rồi mới bắt đầu.
