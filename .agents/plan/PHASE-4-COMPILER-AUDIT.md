# Audit toàn bộ compiler OB56 — phần chưa generic và spec tái cấu trúc tương đương stock

**Ngày:** 2026-12-18
**Trạng thái:** Audit tĩnh toàn bộ production `compiler/internal`, `compiler/backend`, `compiler/contract` (loại trừ parser generated trong `parser/gen` và test), đối chiếu bằng chứng REA/Ghidra/probe đã chốt ở các lát cắt trước. Chưa chạy probe mới trong lượt này và **chưa sửa code compiler**. Publish tiếp tục đi stock direct.
**Liên quan:** [Phase 4 rewrite](PHASE-4-COMPILER-REWRITE.md), [E-019](../memory/EVIDENCE.md), [D-027](../memory/DECISIONS.md).

## 1. Kết luận nhanh

Baseline xanh ở lát cắt 4/r5/r6 không đồng nghĩa compiler đã generic hoàn toàn. Các project PlantsVsZombiesFCC (326 file), DigAPet (257), fish-it (526) và LethalRun (116) đạt canonical parity, corpus 33/33, reject 8/8, carrier metadata 18 accept + 18 reject, 48 mutation áp dụng được, full/incremental ở 1/2/4/8 worker trùng byte. Nhưng rà soát production cho thấy vẫn còn logic suy từ **text của kiểu**, **tên element/API/thư viện**, **thứ tự fallback của name-index**, hoặc heuristic chỉ mới đúng trên project đã thấy.

Không thấy nhánh `.go` production nào chọn ngữ nghĩa theo tên project/fixture (chỉ còn nhắc PVZ trong `wrapper/README.md`). Điểm chưa generic nằm ở tầng biểu diễn kiểu, scope, conversion và ABI chứ không nằm ở tên game.

Phân loại dùng trong báo cáo:

- **ABI/schema đã chứng minh:** hằng số opcode, field `VarValue`, sentinel `-1/-2`, payload vector, floor `100000`. Giữ nguyên giá trị, nhưng phải gom vào profile/codec có digest và gate drift thay vì rải rác.
- **Metadata-derived hợp lệ nhưng lookup chưa chặt:** ID lấy từ `BuiltinSymbol.json` bằng tên trần. Phải truy theo `(origin, module, kind, owner, name, declaration site)`.
- **Heuristic cần probe/sửa (P0/P1):** các mục A/B bên dưới. Chưa có probe thì giữ fail-closed, không nới thêm.
- **Đã chốt ở lát cắt 1–4/r5/r6, không hồi quy:** caller effective-return độc lập usage, setter tổng hợp dùng `retSub`, enum carrier theo identity của literal member, alias tree/node ẩn, nominal `define` chỉ từ nguồn đăng ký được, `[combine]`, readonly/platform, `typeof`, entity-return dùng chung projection, indexed compound update dùng binder operator chung, witness TypeID theo vị trí wire, L3 lock liên tiến trình.

## 2. P0 — có thể accept sai hoặc sinh wire sai âm thầm trên project chưa thấy

### A-01. Conversion theo text thay vì bảng quan hệ kiểu đã resolve

- **Vị trí:** `compiler/internal/compiler/source_types.go:39-61` (`assignmentCompatibleAt`), `binding_types.go:10-55` (`bindCast`/`bindLiteralCast`), `binding_types.go:57-79` (`runtimeCastTarget`), `resource.go:85-103` (`editorEnumCast`).
- **Hiện trạng:** mọi giá trị có kiểu đều gán được vào `string` (`source_types.go:40`); cast literal `int`/`float` khác carrier bị đặt thành `"0"` (`binding_types.go:45-48`); `nil` cast được sang mọi target (`binding_types.go:23-27`); runtime value cast được sang danh sách 10 primitive hardcode hoặc mọi collection/function/alias/enum/tuple (`runtimeCastTarget`); cast sang enum EditorGen chấp nhận mọi runtime value (`resource.go:101`).
- **Phân loại:** Heuristic. Một số chiều đã có đối chứng parity ở return (`int`/`bool`/`object`/`List<int>`/`entity` sang `string`, `List<int>` sang `List<float>`...) nhưng chưa có ma trận theo ngữ cảnh (assignment, local init, argument, return, list/map element, cast tường minh).
- **Sửa generic:** một `ConversionMatrix` duy nhất trên `TypeRef` đã resolve: `(actual, expected, operationContext, key)` → accept/reject + conversion node. Nguồn: trace `assignmentCheckWithContext` (`0x8319a0`), `CompileArgValue2VarValueData` (`0x84a760`), `CompileVarRefDynamic2VarValueData` (`0x8495e0`) bằng REA có mục tiêu, cộng probe accept/reject hai chiều cho từng ngữ cảnh.
- **Gate:** fixture reject/accept theo từng ngữ cảnh; cấm nhánh `typ == "string"` và danh sách primitive trong `runtimeCastTarget`; giữ parity 4 project.

### A-02. Enum wire representation chọn boxing theo tên element

- **Vị trí:** `emit_lower.go:152-167` (`enumValue.wireValue`): element `"Type"`, `"EventID"`, `"Property"`, `"int64"` → boxed int64, còn lại plain int. `emit.go:409` gọi `wireValue("")` cho enum assembly. `enums.go:258-273` (`enumScalar`) chỉ nhận `scalarInt`/`scalarString`.
- **Hiện trạng:** đúng với các element đã thấy (`LevelObjectType.Car` boxed, `CameraType.ThirdPerson` plain...) nhưng quyết định bằng **tên text của element** thay vì identity/carrier đã bind vào operand (trái tinh thần D-024/D-026).
- **Sửa generic:** operand enum mang `element TypeRef` + carrier; boxing suy từ carrier của element type và vị trí wire (graph operand vs assembly default), không suy từ chuỗi tên. Assembly dùng projection riêng đã chứng minh (`field 16/17` vs field nguyên thường).
- **Gate:** probe element type tùy biến (element `int64` đặt tên lạ, `Type` alias, resource EditorGen) ở graph default/assignment/argument/return/list/map/cast.

### A-03. Prelude fallback vượt scope import

- **Vị trí:** `declarations.go:159-178` (`external(..., prelude=true)` ở `resource.go:144,276,284`, `enums.go:202,225,231,238,285`), `binding_calls.go:98-105` (`visibleBuiltinCalls`), `builtin_properties.go:84-96` (StdLibrary luôn visible + fallback prelude khi không thấy visible).
- **Hiện trạng:** declaration chưa import vẫn có thể được chọn qua fallback nếu không có ứng viên imported nào. Đây là đường có thể accept code stock reject (thiếu import) hoặc chọn sai module khi trùng tên.
- **Sửa generic:** scope builtin phải là dữ liệu: profile/registry liệt kê chính xác module nào auto-import (prelude) kèm bằng chứng probe từng thư viện. Ngoài danh sách đó, lookup chỉ qua import/cùng module; nhiều ứng viên → ambiguous fail-closed.
- **Gate:** probe bỏ import cho từng thư viện hay dùng (`StdLibrary`, `Math`, builtin property theo component); probe trùng tên hai module.

### A-04. Overload không xếp hạng; default arg chỉ nhận literal/nil

- **Vị trí:** `binding_calls.go:9-106` (`callCandidates`, `visibleBuiltinCalls`), `binding_calls.go:139-182` (`bindCall`: hơn một ứng viên khớp → reject, `binding_calls.go:177-179`), `binding_calls.go:152-161` (default chỉ literal/nil, dừng ở default đầu tiên không đủ điều kiện), `binding_calls.go:235-246` (`acceptCallMode`).
- **Hiện trạng:** không có ranking theo độ khớp (exact > nominal upcast > carrier conversion...); default expression không phải literal/nil làm mất ứng viên thay vì được bind như biểu thức hằng.
- **Sửa generic:** candidate resolution theo đúng pha của stock: resolve package trước, rồi xếp hạng conversion bằng `ConversionMatrix` (A-01); default arg bind bằng cùng binder biểu thức với expected type đã resolve. Trace `ParseFuncCallExpr2FuncCaller` (`0x855c20`), `CheckFuncCallExprValid` (`0x867080`) để chốt thứ tự ambiguous/default/out.
- **Gate:** probe overload builtin trùng tên khác chữ ký, overload khác nhau chỉ bởi conversion, default là hằng/enum/biểu thức, `out var`, `start`/`wait` trên cùng một tên.

### A-05. Function value phụ thuộc việc có EditorGen snapshot

- **Vị trí:** `source_types.go:306-330` (`bindFunctionValue`): `c.alloc.editor == nil` → fail.
- **Hiện trạng:** gán function/graph value chỉ bind được khi tiến trình có EditorGen. Project hermetic không EditorGen (hoặc EditorGen chưa sinh) sẽ reject oan; ngược lại chưa chứng minh mọi graph đều có registration ID khi có EditorGen.
- **Sửa generic:** function value là symbol như mọi tham chiếu khác: resolve declaration site + projection theo origin; thiếu registration thì fail có chẩn đoán tại site, không fail vì vắng cả snapshot.
- **Gate:** fixture không EditorGen gán local/graph function value; fixture có EditorGen nhưng graph thiếu blob ID.

### A-06. TypeID lookup theo thứ tự name-index; unresolved rơi về 0

- **Vị trí:** `emit.go:205-255` (`typeIDOf`/`baseTypeIDOf`: `namedTypeID` → `TypesByName` → `EnumsByName` → `alloc.Types[text]` → `editor.types[text]` → recurse `entity<` theo text → bare `List`/`Map` → unresolved trả `0`), `emit.go:88-122` (index first-wins, enum trùng tên đặt 0), `resource.go:265-310` (`namedTypeID`: thứ tự kind type/enum/tuple/alias/component/funcpoint, fallback `name == "object"`), `resource.go:130-153` (`componentType` fallback theo tên trần), `entity_return.go:53-59` (nhãn `Entity`/`Global` theo tên trần).
- **Hiện trạng:** hai nguồn khác origin/module/owner trùng tên có thể bị chọn sai mà không có chẩn đoán ambiguous. Riêng bare `List`/`Map` ở `emit.go:245,251` là erased ID của graph slot, khác erased family ID `1/216` của assembly (`tuple_assembly.go:18`) — đúng theo slot nhưng đang trộn trong cùng một hàm theo text.
- **Sửa generic:** emitter chỉ nhận `TypeRef`/symbol đã resolve kèm origin+site từ binder; name-index của mirror chỉ dùng trong adapter builtin với khóa `(file, owner, name)` và báo ambiguous khi trùng khác ID. Projection theo slot là hàm riêng theo enum `WireSlot` (storage/param/return/assembly field/event param/type operand), dùng chung cho binder, ID phase, emitter, validator, comparator.
- **Gate:** probe collision type/enum/component cùng tên khác module/origin, qualified vs bare, `entity<C>` lồng trong `List`/`Map`, generic chưa resolve.

### A-07. Canonical comparator/validator tự khai schema — có thể che diff

- **Vị trí:** `canonical.go:170-193` (`idFields` khai tay theo `(schema, field)`), `canonical.go:185-193` (`unordered`), `canonical.go:194-214` (`distinctEventRules`), `canonical.go:269-324` (field không có trong `idFields` thì space rỗng; `Graph.Rules` được sort khi các rule phân biệt), `entity_return.go:108-142` (comparator witness dùng ngưỡng `id <= profile.Symbol.Seed`, `entity_return.go:137`), `manifest.go:616-622` + `canonical.go:215+` (operand role từ profile).
- **Hiện trạng:** schema khai tay dễ thiếu field mới/khác miền ID, và `unordered`/`distinctEventRules` nới lỏng thứ tự dựa trên quan sát project hiện có. Comparator là oracle của mọi gate; schema của chính nó chưa được sinh từ `compwire` nên diff có thể bị che hoặc báo giả.
- **Sửa generic:** chú thích miền ID và tínhunordered phải nằm trong schema `compwire`/profile, mỗi ngoại lệ kèm evidence ID; field số nguyên chưa được phân loại thì gate strict phải fail chứ không mặc định space rỗng. Ngưỡng witness lấy từ miền ID đã bind trong artifact, không từ `Seed` của profile.
- **Gate:** mutation cố ý đổi owner/PropID, đổi thứ tự rule có thứ tự nghĩa, thêm field ID lạ — comparator phải báo diff.

### A-08. Fingerprint toolchain chưa pin `UGCMetaTypeMap.bytes`

- **Vị trí:** `generation/context.go:70-110` (`ReadToolchain` chỉ hash `.fcc`, EXE và `BuiltinSymbol.json`); `snapshot/snapshot.go:111` chỉ xét `.fcg/.fcc/.fcgt`.
- **Hiện trạng:** candidate hiện không đọc `UGCMetaTypeMap.bytes` (110660 byte trong thư mục release OB56) nên output hôm nay không phụ thuộc trực tiếp. Nhưng identity toolchain chưa bao gồm dữ liệu type runtime này: đổi file mà không đổi EXE/`.fcc`/mirror sẽ không làm lệch cache.
- **Sửa generic:** hoặc pin digest của `.bytes` vào toolchain identity (khuyến nghị), hoặc ghi rõ unused-by-design kèm test drift. Khi importer bắt đầu đọc `.bytes` thì digest bắt buộc vào registry/cache identity trước.
- **Gate:** đổi một byte của `.bytes` (trong bản sao toolchain) phải làm miss cache/fail verify theo lựa chọn đã chốt.

## 3. P1 — reject sai, neo theo tên, hoặc drift khi toolchain đổi

### B-01. Scalar ID và component base là hằng số tay

`emit.go:155-167`: `object=0, bool=2, int=3, float=4, string=5, Vector3=6, Vector2=159, Color=87, int64=108, componentBase=164`. Giá trị đúng với OB56 đã pin (comment ghi từ BuiltinSymbol) nhưng không derive từ mirror. **Sửa:** resolve theo `(file, component name)` từ `BuiltinSymbol.json` đã pin + assert bằng giá trị profile có digest; lệch → fail-closed chờ review profile.

### B-02. Opcode và nhãn intrinsic rải rác nhiều file

`emitgraph.go:171-186` (95, 1001, 1006, 1011, 1014, 2004, 2013, 2014, 1060, 1061, 1065, 117, sentinel), `emit_lower.go:237-241` (55/56/1015), `project_calls.go:11-18` (1012/1013/2002/2003/10000/10002), `control.go:263-269` (1002/1004/1005/1007/1020), `collection_ir.go:213` (94), `generation/validate.go:84-90` (`callerKindTag` lặp lại 55/56/1012/1013/1014/1015). Đây là ABI đã chứng minh, không phải heuristic — nhưng phải là **một bảng duy nhất** trong profile/codec: tên → opcode + operand layout + return disposition + nhãn `Invoke ...`. Hiện nhãn được lặp literal ở `operators.go`, `control.go`, `project_calls.go`, `collection_ir.go`, `emitgraph.go` nên rất dễ lệch một chữ mà canonical vẫn qua nếu comparator không đọc nhãn.

### B-03. Intrinsic theo tên file thư viện + tên API

`collection_ir.go:20-23` (`List.fcc`/`Map.fcc`, `ListGetElement`/`ListSetElement`/`MapGetValue`/`SetElement`, erased spelling theo text), `vector_expr.go:21-42` (`Math.fcc`, bảng trục/hàm Vector2/Vector3), `body_ir.go:203-210` (`StdLibrary.fcc` + `LogInfo/LogWarning/LogError/Assert` khi không debug), `operators.go:149-156` (`uniqueAPI("Connect")`), `builtin_properties.go:84` (`StdLibrary.fcc`). **Sửa:** registry adapter khai intrinsic theo signature đã resolve (receiver type + tên + chữ ký) thuộc module builtin đã pin; tên file/API là dữ liệu profile, có gate drift. Cần probe lại việc bỏ `Log*` ở mode optimize cho alias và API log khác, và mọi `out` param (B-05).

### B-04. Return type của operator suy theo nhánh hardcode

`operators.go:161-183`: Compare → `scalarBool`, Arithmetic → `typeID("Number")`, BitwiseCommon → `scalarInt`, Not → `scalarBool`, Connect → `scalarString`. Chưa có probe cho operand `int64`/enum carrier `int64` qua Arithmetic/Bitwise. **Sửa:** return type của operator là kết quả của operation đã bind (theo carrier của operand và bảng operator ABI), lưu trong `operatorIR` từ lúc bind như caller thường (D-024).

### B-05. Mọi tham số `out` đều bị ép storage string

`emit_lower.go:26-48` (`lowerParams`): `IsOut` → `FuncDefParamFieldType = scalarString`, `IsUpvalue = 1`, `UseUpvalue = 1`. Cần probe `out` với các kiểu `int64`, `float`, `entity<C>`, enum, `Type` để xác nhận đây là quy tắc ABI của OB56 hay chỉ đúng với các `out string` đã thấy. Nếu chỉ đúng một phần, storage type phải suy từ `TypeRef` của param + cờ out.

### B-06. Default của assembly và literal encoder theo text

`emit.go:421-449` (`defaultValueMsg` đặc biệt `Type`, còn lại chỉ bool/float/string/hoặc int trần), `emit_lower.go:285-330` (`encodeLiteralValue` switch theo text kiểu + tiền tố literal, vector payload field 6/8/11/10 với component 0 bị bỏ). Phần vector payload và int64-default-trần ở assembly đã có chứng minh dump; phần switch theo text chưa. **Sửa:** literal được parse thành giá trị typed ngay ở binder (kiểu đã resolve + payload hằng), encoder chọn field theo `(carrier, wire slot)`; không parse lại text ở emit.

### B-07. Nullability và zero-value theo danh sách tên

`source_types.go:65-91` (`nullableDeclaration`: `Type`/`Color` hardcode, alias/funcpoint/tuple/component mặc định nullable), `type_model.go:11-39` (`isKnownType`), `type_model.go:43-65` (`scalarCarrier` đi theo nominal parent cuối cùng), `type_model.go:78-80` (`loopIndexType` chỉ `int/int64/Number`). **Sửa:** nullability/`[notnull]` là thuộc tính declaration trong registry cho mọi kind và cả builtin mirror; tập kiểu có zero dùng `TypeRef.kind`. Probe `nil` cho từng kind kể cả nominal `[notnull]` của builtin.

### B-08. Phân tích collection theo text, đệ quy một chiều

`binding_types.go:167-193` (`collectionTypes` tách `Map` bằng dấu phẩy đếm `< >`, không đếm ngoặc của `Func(...)` — key là function type sẽ tách sai), `source_types.go:137-145` (`componentTypeAssignable` chỉ đệ quy `List`, không `Map`), `collection_ir.go:163-164` (rỗng không expected → mặc định `List<object>`), `binding_types.go:156-163` (tuple truyền vào `List<object>` builtin qua nhánh riêng). **Sửa:** family/args lấy từ AST type node đã parse (`sourceType.collection()` đã có một phần ở `source_types.go:19-28`) và mang theo trong `TypeRef`; mọi fallback phải có probe tương ứng `Map<Func<...>,...>` và tuple→collection.

### B-09. Danh tính kiểu hàm và so sánh kiểu nguồn

`source_types.go:250` đặt tên tổng hợp `"Func(" + ...`, `source_types.go:278-304` (`signatureIdentity`/`sourceTypeIdentity` fallback về text khi không resolve được kind), `source_types.go:109-123` (`sameBuiltinType` so qua name-index hai chiều), `source_types.go:147-170` (`nominalParents` lấy mirror `nominalBases` theo tên trần). **Sửa:** identity của function type là cấu trúc `(async, params đã resolve gồm out, result)` do registry intern một lần; không tồn tại fallback text.

### B-10. Import resolution theo basename

`declarations.go:88-103` (`resolveDeclarationImport`): target không có thư mục thì thử EditorGen rồi builtin theo basename. Hai module cùng basename khác thư mục/origin sẽ va nhau. **Sửa:** module identity là đường dẫn canonical + origin như D-025 đã chốt cho registry; basename chỉ là adapter cho thư viện builtin phẳng, kèm probe collision.

### B-11. Force-export và resource-key theo luật quan sát hẹp

`manifest.go:529-544` (`needsForceExport`: mọi static graph có listener — kể cả chỉ listener event tùy biến — đều có self-export; comment tự ghi “across both stock corpora”), `generation/manifest.go:58` và `editorgen.go:157-164` (`EResKey*` + Items rỗng → resource key; `EResKey` mà carrier không phải string thì bỏ qua), `generation/validate.go:36-78` (`ParsePartialFields` chỉ nhận file đúng tên `EditorGenLib.fcc`), `editorgen.go:15,319-328` (`EditorGenLib.fcc` + `blobID` từ prefix + display path). **Sửa:** các luật này thuộc adapter EditorGen/manifest — phải có probe biên (static không listener nhưng được tham chiếu, instance có listener, resource enum có Items, partial property trong `.fcc` đi kèm) và gom về một spec role duy nhất, không lặp điều kiện ở hai nơi.

### B-12. Graph ID tổng hợp khi thiếu EditorGen

`emitgraph.go:435-448`: không có EditorGen thì dùng `"own://" + displayPath(file)`. Đây là ID bịa, chỉ chấp nhận được trong test hermetic. **Sửa:** production backend fail-closed khi thiếu EditorGen cho graph cần registration; đường tổng hợp chỉ bật bằng profile test tường minh.

### B-13. Storage projection rẽ nhánh theo tên

`emitgraph.go:227-268` (`storageTypeIDAt`): alias → `object`; `func(`/`asyncfunc(` theo tiền tố text → `TypesByName["FuncPoint"]`; `"Property"` → `scalarInt64`; enum project/EditorGen/builtin theo tên trần; `editor.enumBases[typ]` tra theo text. Alias→object và `Property`→int64 đã có chứng minh, nhưng điểm vào vẫn là text. **Sửa:** đúng như A-06 — projection nhận `TypeRef` đã resolve; các quả chứng minh ở trên trở thành các khẳng định trong bảng projection theo slot.

## 4. P2 — gom về một nguồn, giảm lệch chữ/schema

- **C-01.** `canonical.go:170-193` nên sinh tự động từ chú thích schema `compwire` (miền ID theo field) cộng ngoại lệ đã review kèm evidence; `manifest.go:412` hiện gọi `needsForceExport` trực tiếp từ `FileIndex` thay vì từ facts đã bind.
- **C-02.** Chuỗi nhãn `"Invoke ..."`/`"CodeBlock"` lặp ở `emitgraph.go`, `emit_lower.go`, `operators.go`, `control.go`, `project_calls.go`, `collection_ir.go`, `body_ir.go`; nên sinh từ bảng opcode của B-02 để comparator đọc nhãn có ý nghĩa.
- **C-03.** `emit.go:459-464` (`displayPath` gắn `./Assets/`) và các điểm tự nối `file:line:col` cho declaration position nên dùng một hàm identity của path đã chuẩn hóa ở snapshot, tránh mỗi pha tự ghép.
- **C-04.** Hai đường đọc `.fcc` (registry đọc theo dòng ở `generation`, compiler đọc bằng ANTLR) cần một declaration projection dùng chung như plan mục 3 đã nêu; hiện là điểm có thể lệch parse mà corpus chưa phủ hết (xem mục 6).
- **C-05.** Mỗi thay đổi semantics/ABI phải bump producer version và cache key liên quan (đã là quy trình ở lát cắt 1–4); các P0/P1 sửa xong phải có dòng bump tương ứng để L2/L3 cũ không phát lại wire cũ.

## 5. Spec đích (clean-room, không copy decompile vào production)

1. **Registry hợp nhất.** Một declaration index cho builtin/project/EditorGen. Khóa symbol: `(origin, module canonical, kind, owner, name, site)`. Name-index của mirror chỉ tồn tại trong adapter builtin. Mọi lookup qua scope/import trước, ambiguous → diagnostic fail-closed.
2. **TypeRef đã resolve.** Mọi kiểu trong binder/IR là cấu trúc: kind (scalar/nominal/enum/alias/tuple/collection/entity/function/type-literal), identity của declaration, carrier, element/parent, nullability, platform/readonly lấy từ declaration. Text chỉ còn ở biên parse.
3. **ConversionMatrix.** Quan hệ accept và conversion node suy một lần theo ngữ cảnh thao tác (A-01), dùng chung cho assignment, cast, argument, return, control, collection element, operator.
4. **Typed operand & call:** operand mang kiểu nguồn, kiểu sau conversion, loại giá trị, payload hằng đã parse, symbol/type-literal đã bind; call mang overload đã chọn kèm bằng chứng xếp hạng, receiver, mode, effective return độc lập cách dùng; write lvalue sinh operation ghi riêng (`retSub=-2`). Lvalue giữ base/key đã evaluate một lần (indexed update đã đúng hướng này).
5. **Lớp ABI OB56 có profile.** Scalar ID derive + assert từ mirror đã pin; bảng opcode/layout/return-disposition/nhãn; field `VarValue` từ schema codec; payload vector; sentinel. Projection theo `WireSlot` một hàm duy nhất cho mọi pha.
6. **ID phase chỉ từ tham chiếu.** Duyệt đúng các tham chiếu mà emitter sẽ ghi (kể cả TypeID trong operand `typeof`/generic lồng), cấp ID tất định theo miền+owner+site, freeze, freeze xong còn tham chiếu → lỗi kèm site tạo tham chiếu; không còn trả `0` cho unresolved ngoài `object` tường minh.
7. **Fingerprint đầy đủ.** Mọi file thực sự đọc đều vào identity: EXE, cây `.fcc`, `BuiltinSymbol.json`, `UGCMetaTypeMap.bytes` (hoặc unused-by-design có test), profile, toàn bộ EditorGen, mode debug/optimize. Drift → miss/fail trước khi emit.
8. **Validator/comparator độc lập nhưng dùng chung schema.** Đọc artifact đã ghi + registry đã pin; kiểm `(owner, PropID)`, type edge, enum values, event binding, dependency closure; schema miền ID sinh từ codec, ngoại lệ có evidence.

Gắn vào các lát cắt sở hữu hiện có, không mở lát cắt mới:

| Lát cắt                | Việc                                                                                            | Gate đóng                                                                                                                                      |
| ---------------------- | ----------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| 1 — Caller/operand     | A-01 (phần call/operator), A-02, B-04, B-05                                                     | Probe caller/operand/enum theo ma trận ngữ cảnh; hai diff fish-it lịch sử vẫn kín                                                              |
| 2 — `.fcc`/EditorGen   | A-03, A-05, A-06 (registry), B-01 (derive+assert), B-07, B-09, B-10, B-11, B-12, A-08           | Fixture visibility/collision/prelude/force-export/resource-key; reject parity                                                                  |
| 3 — Kiểm toán pipeline | A-01 (bảng quan hệ), A-06 (projection theo slot), A-07, B-02, B-03, B-06, B-08, B-13, C-01…C-05 | Comparator strict (mutation owner/thứ tự phải báo diff); 4 project + corpus + mutation xanh; byte-identical 1/2/4/8 worker và full/incremental |
| 4 — Preview            | Chạy lại toàn bộ gate trên + Studio shadow/T3/rollback                                          | Chưa đạt thì Preview và Publish vẫn stock                                                                                                      |

## 6. Giới hạn bằng chứng — cần probe/REA tiếp

Đã có bằng chứng tốt (từ các lượt trước, giữ nguyên): `CompileArgValue2VarValueData` `0x84a760`, `CompileVarRefDynamic2VarValueData` `0x8495e0`, `ParseTupleFieldRef2ValueData` `0x853000`, `ParseEnumTypeMemberExpr` `0x85a3a0`, `GenValueDataEnumItem` `0x84e9a0`, `ParseArguments2ValueArray` `0x8664a0`, `CompileIFuncCaller2FuncCallerData` `0x84c420`, `CompileFunctionReturnTypeID` `0x84bd60` (declared type tree quyết định boxing/Int64/Float/String/Entity; `ReturnType` của source call độc lập usage; `retSub=-2`; floor `100000`).

Chưa đủ bằng chứng, không suy diễn trong production:

- Quan hệ conversion theo từng ngữ cảnh của stock (`assignmentCheckWithContext` `0x8319a0` cần REA có mục tiêu + probe ma trận).
- Xếp hạng overload/default/`out` (`ParseFuncCallExpr2FuncCaller` `0x855c20`, `CheckFuncCallExprValid` `0x867080`).
- Phạm vi prelude thật của từng thư viện builtin và builtin property partial qua base component.
- Cast literal khác carrier có thật sự ra `0` ở mọi cặp (int→float, float→int, int64, số âm/lớn) hay chỉ ở cặp đã thấy.
- `out` param với storage không phải string; operand của Arithmetic/Bitwise với carrier `int64`.
- Scope/overload trùng tên giữa builtin và project; alias có ID cao ở return; partial property EditorGen ngoài `EditorGenLib.fcc`.
- Stock có đọc `UGCMetaTypeMap.bytes` hay không và nó ảnh hưởng output ở đâu.
- `idFields`/`unordered`/`distinctEventRules` của comparator: cần đối chiếu với descriptor schema OB56 thay vì tin danh sách tay hiện tại.

Raw evidence lịch sử (REA identity + probe) nằm ngoài Git tại `evidence/oracle/2026-12-18/compiler-rewrite-audit/` và các thư mục slice/carrier tương ứng. Lượt audit này không tạo raw evidence mới.

## 7. Kết quả probe P0 ngày 2026-12-18 (REA + black-box, E-020)

Raw evidence (pseudocode REA, script và JSON hai vòng probe) nằm ngoài Git tại `evidence/oracle/2026-12-18/compiler-p0-probe/`. Oracle OB56 SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c`, EditorGen fish-it bản sao. Vòng 1: 73 ca stock+candidate (parity cho ca cờ). Vòng 2: 54 ca tập trung ngữ cảnh argument/local/prelude/overload/default. Dưới đây là luật đã chốt và các lệch thật còn lại; chưa sửa code trong lượt này.

### 7.1 Conversion có hai cơ chế khác nhau

**Cơ chế strict — `assignmentCheckWithContext`** (`AssignmentCheckHelper.go:258`, địa chỉ `0x8319a0`), dùng cho đối số hàm (`CheckFuncCallExprValid` `0x867080`, gọi với visit-map mới cho từng đối số) và khởi tạo biến local. Thứ tự phán quyết suy từ pseudocode:

1. Unwrap cả hai type node; node null → reject.
2. `isSameTypeForAssignment` (`0x830200`): giống hệt theo interface, hoặc (không virtual, không phải alias trong suốt) thì bằng nhau khi `ID()` bằng nhau. Loại virtual: nếu một phía virtual → không same.
3. Cờ “cứng” `bVar2`: tắt khi một phía là alias node có field `+0x70 < 1`, hoặc expected virtual; ngược lại `bVar2 = !actual.IsVirtual()`. Chỉ khi cờ bật mới xét subclass/combine/enum-element/entity/container ở bước 5–8.
4. Cặp ID đặc biệt theo `ID()` của type node đã unwrap (đã tra tên trong `BuiltinSymbol.json` OB56):

   | Expected | Actual được chấp nhận | Tên                                                                                  |
   | -------- | --------------------- | ------------------------------------------------------------------------------------ |
   | `69`     | `3`, `108`, `4`       | `BigFloat` ← `int`/`int64`/`float`                                                   |
   | `4`      | `3`                   | `float` ← `int`                                                                      |
   | `108`    | `3`                   | `int64` ← `int`                                                                      |
   | `3`      | `1027`                | `int` ← `Type`                                                                       |
   | `286`    | `287`                 | `ScriptID`/`GraphID` ← `StaticScriptID`/`StaticGraphID` (mirror có hai tên trùng ID) |
   | `5`      | mọi actual            | `string` ← mọi kiểu                                                                  |

5. Khi cờ bật: `IsSubClassOf` / `IsCombineHas` / `IsEnumElementType` (expected, actual) → accept.
6. Actual ID `-2` (nil) và `IsNullable(expected)` → accept. `IsNullable` (`0x831000`): enum node (hoặc node thật của nó là enum) → `false`; còn lại `!HasDecorator("notnull")`. Probe argument xác nhận `int`/`BigFloat` ([notnull] trong StdLibrary.fcc) không nhận nil, còn `string`/`object`/`List<int>`/tuple nhận.
7. Đệ quy có visit-pair guard chống vòng lặp:
   - Cả hai là subclass của `Entity`: thay mỗi phía bằng node trong của nó (field `+0xb0`, thiếu thì tìm tên `"Entity"`) rồi đệ quy — tức `entity<C>` so theo `C`.
   - Expected là `List<object>` (`IsListOfObject`) và actual `RealNode` là tuple → accept.
   - Cả hai subclass `List`: `containerAssignmentCheck` trên tham số generic đầu (`+0xc0`).
   - Cả hai subclass `Map`: `containerAssignmentCheck` trên cả hai tham số (`+0xc0`, `+0xd0`).
8. Một phía là alias → `isAliasMatchWithContext`; cả hai `FuncPoint` → `IsFuncSignMatch`; còn lại reject.

`containerAssignmentCheckWithContext` (`0x832fc0`): unwrap hai phía; nếu expected ID `69` mà actual khác `69` → reject; nếu cả hai generic thì tên family (chuỗi tại `+0xb0`) phải bằng nhau rồi đệ quy từng tham số; ngoài ra rơi về `assignmentCheckWithContext`. Hệ quả đã kiểm chứng bằng probe: `List<BigFloat>` không nhận `List<int>` nhưng `List<Number>` nhận `List<int>` — vì `Number` là alias union (`alias Number = int | int64 | float | BigFloat` trong StdLibrary.fcc) nên không rơi vào nhánh ID `69`, mà đi qua alias match. Đây là chỗ candidate hiện đang đúng kết quả dù đi đường khác.

**Cơ chế permissive — return.** Mọi cặp ở vòng 1 đều được stock chấp nhận ở vị trí return kể cả `float`←`int64`, `int`←`float`, `bool`←`int`, `Type`←`int`, `StaticScriptID`←`ScriptID`, `Number`←`string`; candidate cũng chấp nhận hết (đường cast của `bindCast`). Return đi qua `CompileArgValue2VarValueData` theo declared type tree chứ không qua cổng strict trên. Khi sửa ConversionMatrix (A-01) phải giữ hai cơ chế này tách nhau theo ngữ cảnh, không gộp thành một bảng accept.

**Literal cast.** `5 as float`, `5.5 as int`, `5 as int64`, `-5 as float` đều parity-equal: luật đọc carrier đích của hằng khác carrier cho kết quả `0` như candidate đang làm (`binding_types.go:45-48`) là đúng với stock. Nhưng stock còn chấp nhận cast literal sang target khác hẳn — `"s" as int`, `5 as bool`, `5 as string`, `true as int` — nơi candidate reject. Giá trị wire của các ca này chưa kiểm chứng (xem V-02).

### 7.2 Resolution của call: tên trước, kiểm kiểu sau, không xếp hạng overload

- `ParseFuncCallExpr2FuncCaller` (`0x855c20`) chỉ phân loại hình gọi (funcpoint/local/API/domain/instance) rồi gọi hàm dựng caller tương ứng; caller mang đúng một `FuncHeaderDecl`. Không có vòng lặp ứng viên.
- Tên trần đi qua `ParseNoDomainIdentifier2ValueData` (`0x861bc0`) theo thứ tự: biến local (CallStack) → property của script hiện tại → hàm của script hiện tại → `refScriptMapping` (file .fcg đã tham chiếu) → `refPackageMapping` (file .fcc theo alias) → `IsAPIFuncOperand` → `IsEventOperand` → `IsTypeOperand` → `Error_IdentifierUndefined`.
- `IsAPIFuncOperand` (`0x85ea60`): `GetOtherIdentifierFromCache("", name)` lấy danh sách file từ `otherIdentifierPackageMapping[name]`, rồi tra **một** `FuncHeaderDecl` trong `APIDefLib[name]` của file đó. `GetIdentifierFromCache` (`0x86afc0`): danh sách ≥2 file → `Error_IdentifierAmbiguous ... please use package alias`, bất kể đối số có khớp một phía hay không; đúng 1 file → dùng ngay.
- `ParseArguments2ValueArray` (`0x8664a0`): parse từng đối số với expected type theo chỉ số formal; `out var` tạo `VariableDefinition` mang kiểu formal; **điền default**: với caller không phải FuncPoint, mọi formal còn thiếu ở cuối được điền bằng `Clone()` của default ValueData của formal, dừng ở formal đầu tiên không có default cloneable. FuncPoint caller không được điền.
- `CheckFuncCallExprValid`: số đối số phải bằng đúng số formal (sau khi điền default); từng cặp dùng `assignmentCheckWithContext`; sai → `Error_AssignmentTypeNotMatch`; out/value nhầm loại → `Error_ParamIsOut`/`Error_ParamIsNotOut`.

Probe đối chiếu: hai package cùng export `Length` (`Strings.fcc`/`List.fcc`) → cả hai chiều gọi trần đều `Error_IdentifierAmbiguous` ở stock (candidate cũng reject nhưng chẩn đoán unbound — kết quả reject tương đương, khác mã lỗi). Gọi qua alias `Strings.Length("s")` parity-equal. Chỉ import một package thì dùng chữ ký của package đó; đối số sai kiểu đều reject ở cả hai phía (trừ `string` nhận mọi kiểu theo luật 7.1). Default literal của builtin (`ColorGet(r,g,b,a = 255)`) gọi thiếu/thừa đều khớp stock/candidate và parity-equal khi bỏ qua. Grammar của formal default chỉ nhận literal (probe: default là enum member hoặc `1 + 2` đều lỗi parse ở tầng ANTLR), và project `.fcc` không được định nghĩa `func` (`Error_UserAPIInFCC`) nên candidate không cần hỗ trợ default biểu thức cho `.fcc` project.

### 7.3 Prelude: tách vị trí type khỏi vị trí identifier

- **Vị trí type** (`Color`, `Vector3`...): tên builtin tra global trong TypeTree nên dùng được khi chỉ import `List.fcc` — stock và candidate đều chấp nhận.
- **Vị trí identifier/giá trị**: phải qua package đã import. Stock reject `LevelObjectType.Car` và `WaitForMillisecond(...)` khi chỉ import `List.fcc`; tên trần của package đã import (`Length` khi import `List.fcc`) dùng được. Candidate hiện **lệch** ở hai ca: `LevelObjectType.Car` không import vẫn accept (đường `external(..., prelude=true)` cho enum builtin), và `Next(...)` trần không import `Math.fcc` vẫn accept (fallback một-module trong `visibleBuiltinCalls`, `binding_calls.go:98-105`). `WaitForMillisecond` không import thì candidate cũng reject vì ứng viên nằm nhiều module — trùng kết quả do lý do khác.

### 7.4 Các lệch thật cần sửa (thứ tự ưu tiên, chưa sửa trong lượt này)

- **V-01 (P0, thu hẹp):** ngữ cảnh strict (argument, khởi tạo local) thiếu các cặp ID trong mục 7.1 bước 4: candidate reject `int`←`Type`, `ScriptID`←`StaticScriptID`, `BigFloat`←`int`/`int64` trong khi stock accept. Sửa bằng bảng cặp ID theo identity đã resolve, không theo text `"Type"`/`"BigFloat"`.
- **V-02 (P0):** literal cast sang target không cùng họ số: stock accept (`"s" as int`, `5 as bool`, `5 as string`, `true as int`), candidate reject. Cần probe wire của stock cho nhóm này trước khi nới `bindLiteralCast`.
- **V-03 (P0, chiều ngược):** cast runtime sang tuple: stock reject `int as AuditTuple` bằng `Error_TupleCastSourceInvalid` (tuple chỉ nhận `object`/`List<object>`), candidate accept qua `runtimeCastTarget`.
- **V-04 (P0):** prelude identifier như mục 7.3 — bỏ fallback prelude cho enum/API identifier, giữ đường global cho tên type ở vị trí type.
- **V-05 (P1):** chẩn đoán ambiguous khác mã (`Error_IdentifierAmbiguous` của stock vs unbound của candidate) — kết quả reject giống nhau; chỉ cần khớp khi gate so mã lỗi.
- **Đã đúng, không đổi:** `string` nhận mọi actual ở ngữ cảnh strict; cặp `float`/`int64`←`int`; container `List<float>`←`List<int64>` reject; nil theo `IsNullable` ở argument; default literal điền ở cuối và FuncPoint không điền; return permissive.

### 7.5 Điểm còn mở

Wire của V-02; `out` param không phải string (B-05) chưa probe; scope khi package tự tham chiếu và alias chọn lọc (selective import) chưa có probe riêng; `UGCMetaTypeMap.bytes` stock có đọc hay không chưa kết luận được bằng REA ở lượt này (không thấy consumer trong các hàm đã đọc).

## 8. Kết quả probe vòng 3 ngày 2026-12-18 (E-021)

Raw evidence nằm ngoài Git tại `evidence/oracle/2026-12-18/compiler-p0-probe/` (`probe3.cjs`, `probe4.cjs`, `p0-probe3-results.json`, `p0-probe4-results.json`, pseudocode REA `text50.txt`/`text51.txt`, bundle `rea-evidence-bundle.json`). Vòng 3: 225 ca; vòng 4: 16 ca tách escape, loop, hex float và color. Oracle OB56 SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c`, EditorGen fish-it bản sao.

### 8.1 REA bổ sung

- `isAliasMatchWithContext` (`0x831240`): duyệt các nhánh của alias bằng chính `assignmentCheckWithContext` — một chiều đòi mọi nhánh accept đều khớp, chiều ngược chỉ cần một nhánh khớp; với intersection nó tổng hợp alias node mới (thay một thành phần intersection bằng từng accept member) rồi đệ quy. Candidate đã parity ở các ca alias của corpus; ca mới `u + 1` với `u AuditUnion` bị cả hai reject (`Error_NonNumericForArithmetic`).
- `_ExitVarModify` (`0x87aca0`): kiểm `assignmentCheck` trước khi phát, reject readonly cho FieldDefinition/PropertyDefinition, rồi phát theo họ đích: local và FieldDefinition dùng header `StrConcat` khi modify là nối chuỗi; PropertyDefinition dùng `Arithmetic`/`BitwiseCommon`/`StrConcat` theo `ModifyType`; List/Map dùng header setter riêng; Vector2/Vector3 dùng setter đúng trục. Candidate hiện đi đường mode số vào setter (`propertyAssignmentMode`) cộng biến đổi tường minh cho indexed/vector, nên lệch ở W-02/W-03.

### 8.2 Lệch thật (37 ca vòng 3 và các ca vòng 4 cùng nguyên nhân)

**W-01. Literal nguyên ngoài int32 và literal int64 ở return.** `return 3000000000` (kiểu `int`) và `return 9223372036854775807` (kiểu `int64`) đều bị canonical diff: stock đóng hộp int64 (`VarValue 16=1, 17=<giá trị>`, đã giải mã trực tiếp từ cả hai output), candidate ghi field nguyên thường `5`. Quy tắc suy ra: trong graph operand, literal nguyên được đóng hộp int64 khi carrier đích là int64 **hoặc** giá trị nằm ngoài int32. Candidate luôn gán literal kiểu `int` rồi encode theo kiểu đó (`encodeLiteralValue`), không xét carrier đích/biên độ. Gate sửa: biên int32 min/max, `2147483648`, `-2147483649`, và literal int64 qua argument/local/list/map.

**W-02. BigFloat chưa phải số ở operator, compound và container.**

- Biểu thức: stock chấp nhận `Number+BigFloat`, `BigFloat+int`, `BigFloat+BigFloat`, `-BigFloat`; candidate reject (`numberType` ở `operators.go` không có BigFloat).
- Compound: stock chấp nhận `BigFloat+=int`, `BigFloat++`, `Number+=int`, `Number+=BigFloat`, `Number++`, `List<BigFloat>[0]+=int`; candidate reject.
- Container: stock chấp nhận `List<BigFloat>{1}` và `Map<BigFloat,int>{1:2}`; candidate reject vì `collectionAssignable` đệ quy xuống cặp strict `BigFloat←int` chưa có (gốc V-01 ở mục 7).
- Chiều ngược: `int64 + float` — stock reject `Error_NonNumericForArithmetic`, candidate accept với kiểu float. Biên số của Arithmetic vì thế không phải “mọi số trộn được”: int64 không trộn với float.

**W-03. Compound trên string đi qua StrConcat, không qua mode số.**

- Local `string+=int/bool/object/nil`, graph field `string+=int`, property `string+=int`: stock accept (nối chuỗi mọi kiểu, khớp header StrConcat của REA); candidate reject vì `propertyAssignmentMode` chỉ cho arithmetic trên int/int64/float và bitwise trên int.
- Unit `string++` bị cả hai reject — khớp (StrConcat không áp cho ++).
- Đã khớp: trộn int64/float ở compound đều reject; `bool&=` reject ở cả hai (expected int); vector/tuple/graph-field numeric compound và indexed `Number`/`string` khớp (nhiều ca parity-equal).

**W-04. Cặp strict còn thiếu ở phép gán thường (mở rộng V-01).** `BigFloat←int`, `BigFloat←int64`, `int←Type`, `ScriptID←StaticScriptID` tại assignment statement: stock accept, candidate reject (`value-write`). Các cặp này đã được REA chốt ở mục 7.1; candidate mới có một phần ở đường return permissive.

**W-05. Miền kiểu của vòng for.**

- Stock chấp nhận biên và step kiểu `float` và `Number`; reject `int64` (kể cả chỉ step là int64) và `BigFloat` bằng `Error_NonNumericForLoop`.
- Candidate `loopIndexType` là `{int, int64, Number}` nên lệch hai chiều: thiếu float, thừa int64.
- For hai đối số với biên không phải hằng: cả hai reject (stock `Error_ForLoopStepValueOmitted`) — khớp kết quả.
- Biến vòng lặp trùng tên local sẵn có: cả hai accept (shadowing trong thân vòng).
- `break` trong anonymous function khai báo trong thân vòng: stock **accept**, candidate reject vì reset `loopDepth` khi bind anon. Chưa xác minh wire/ngữ nghĩa runtime của break này; cần bằng chứng trước khi đổi.

**W-06. Dạng literal.**

- Hex float `0x1p4`, `0x1.8p1`, `-0x1p4`: stock accept cả ba, candidate reject ở tầng parse.
- Color rút gọn `#abc`, `#abcd`, `#ABC`: stock accept, candidate reject (`parseColorLiteral` chỉ nhận 6/8 chữ số hex). Cách mở rộng nibble và alpha mặc định chưa xác minh từ wire.
- Escape: tách từng escape cho thấy chỉ `\0` lệch — stock lexer báo token recognition error, candidate accept. Các escape `\r`, `\\`, `\uXXXX`, `\xXX`, `\a`, `\v` trong chuỗi thường parity-equal (cả hai accept và wire giống nhau).
- Imaginary `1i`, rune `'a'`: cả hai reject (candidate local-type; stock `Error_UncompilableValue`) — khớp kết quả.
- Octal `010`, binary, thập phân có `_`, `1e3`, `1E-3`, `.5`, `5.`: đều accept/parity như candidate.

**W-07. Inference và khởi tạo.**

- `var z = nil`: stock accept, candidate reject `unresolved-type: nil`.
- `var xs = {}` không có expected type: stock reject `Error_GenericMissTypeDecl`, candidate accept (fallback `List<object>` ở `collection_ir.go:163-164`).
- Các inference còn lại (đọc list/map, trục vector, field tuple/component, gọi hàm, entity/thisEntity, `typeof`, function value, anonymous, `out var`, cast) đều được cả hai chấp nhận; mọi ca parity đều equal.

**W-08. Gán anonymous function không kiểm chữ ký ở stock.** `f = func(value string) int {...}` vào biến `func(value int) int`: stock accept, candidate reject `anonymous-assignment` (đòi `sameFunctionType`). Ngược lại, khởi tạo local bằng hàm sai chữ ký (`Twice` vào `func(string)int`/`func(int)string`) bị cả hai reject — khớp. Wire của anonymous function được gán sai chữ ký chưa kiểm chứng.

**W-09. Return thiếu và trùng tên graph field (candidate accept thừa).**

- Hàm có khai báo kiểu trả về nhưng không có `return`: stock `Error_MissingReturn`, candidate accept.
- Hai graph field cùng tên trong một graph: stock `Error_IdentifierRedefinition`, candidate accept. (Trùng local/param/trùng func khác chữ ký đều bị cả hai reject.)

### 8.3 Đã khớp ở vòng này (không phải lệch)

Truthiness của `if`/`while` và phủ định `!` trên mọi kiểu; `&&`/`||` chỉ nhận bool; ordering chỉ trên số (string/bool ordering reject cả hai, enum ordering cùng kiểu accept cả hai); equality không kiểm kiểu; bitwise chỉ trên int (int64/bool/float bị reject cả hai); trục vector và field tuple strict đúng; đọc/ghi sai kiểu key bị reject cả hai; range trên string/tuple bị reject, range một biến lỗi parse cả hai; shadow tên builtin/hàm graph khi gọi bị reject cả hai; dùng biến trước khai báo bị reject cả hai; entity strict (`entity` sang `entity<C>` reject, component view đúng parity); dispatch event với payload sai kiểu, thiếu hoặc thừa so với chữ ký event được **cả hai cùng chấp nhận** — hành vi tương đương, không phải lệch; start/wait sai async bị reject cả hai (khác mã lỗi); trùng tên local/param bị reject cả hai.

### 8.4 Hướng sửa theo lát cắt (chưa sửa code ở lượt này)

- Lát 1 (caller/operand): W-01, W-02 (operator), W-03, W-08.
- Lát 2 (khai báo): W-04, W-07, W-09.
- Lát 3 (kiểm toán): W-02 (container), W-05, W-06; break trong anon chờ bằng chứng wire.

Ưu tiên: W-09 và W-07-empty (accept thừa) trước khi nới các ca reject thừa, vì accept thừa âm thầm đổi ngữ nghĩa; mọi sửa đổi phải kèm fixture parity và bump producer/cache identity.

## 9. Đợt sửa toàn bộ lệch vòng 3 ngày 2026-12-18 (E-022)

Raw evidence bổ sung ở cùng thư mục (`probe5.cjs`, `probe5b.cjs`, `probe6.cjs`, `probe7.cjs`, `probe8.cjs`, `probe9.cjs` và JSON tương ứng; `p0-probe3-results.json` là lần chạy lại 225 ca sau đợt sửa đầu — còn 3 lệch tại thời điểm đó, cả ba đã đóng và kiểm chứng lại bằng probe 8/9).

Đã sửa trong code (mỗi thay đổi kèm đối chiếu stock ở các probe trên):

- **V-01/W-04:** bảng cặp strict theo TypeID (`69←3/108/4`, `4←3`, `108←3`, `3←1027`, `286←287`) trong `assignmentCompatibleAtMode`, dùng chung cho argument, khởi tạo local, gán thường và phần tử container; riêng cặp BigFloat bị chặn trong so sánh container như `containerAssignmentCheckWithContext`.
- **V-02:** cast literal khác carrier đọc slot carrier đích (giá trị 0 của carrier đó); parity-equal cho `5 as string`, `"s" as int`, `true as int`, `5 as bool`. Cast literal sang BigFloat làm stock crash (exit 2); candidate reject.
- **V-03:** cast sang tuple chỉ từ object/List<object>; `runtimeCastTarget` không còn nhận tuple.
- **V-04:** bỏ prelude fallback cho tên API trần (`visibleBuiltinCalls`) và enum identifier (`bindEnum`); tên type ở vị trí type vẫn tra global như stock.
- **W-01:** literal nguyên ngoài int32 đóng hộp int64 trong graph operand (encode theo biên độ; cast tường minh sang int64 vẫn đóng hộp như trước).
- **W-02/W-03:** miền Arithmetic là int/float/Number/BigFloat (int64 bị loại khỏi biểu thức, `%` loại BigFloat; int64 vẫn dùng được trong indexed compound qua `bindCompoundOperator` riêng); kiểu kết quả ưu tiên BigFloat>float>Number; compound string phát StrConcat tường minh, compound Number/BigFloat qua setter mode; encoder BigFloat dạng mantissa×10^exponent parity-equal cho {0,1,2,-1,1.5,0.25,100,1000}.
- **W-05:** vòng for nhận int/float/Number; break/continue trong anonymous function định nghĩa trong loop được chấp nhận và parity-equal như stock.
- **W-06:** hex float (grammar `float_` thêm HEX_FLOAT_LIT; parser đã sinh được vá tay ở BasicLit/Float_ cộng remap HEX_FLOAT_LIT→FLOAT_LIT ở token source vì jar ANTLR 4.9.3 không có trong máy — cần regen chính thức khi có jar); color `#abc/#abcd` mở rộng nibble; chuỗi chứa `\0` bị reject như lexer stock.
- **W-07:** `var z = nil` suy kiểu nil với storage type `-2` đóng hộp; `{}` không expected bị reject tương đương `Error_GenericMissTypeDecl`.
- **W-08:** gán anonymous function không còn đòi trùng chữ ký, chỉ đòi đích là funcpoint.
- **W-09:** hàm có kiểu trả về mà không có return bị reject; trùng tên graph field bị reject.
- **A-02:** enum operand boxing theo carrier/ID của element type (int64 hoặc Type/EventID/Property theo mirror) thay vì tên text.
- **A-08:** fingerprint toolchain thêm digest `UGCMetaTypeMap.bytes` (`1c053523...`) vào pin profile OB56 và golden identity.
- **B-05:** out param mọi kiểu đã probe (float/entity/int64/Number/int) đều parity-equal với quy tắc storage string hiện tại — không đổi.

Gate sau đợt sửa: `crafttool verify` xanh (golden identity cập nhật theo pin mới, `TestLoopIndexTypes` cập nhật miền mới); corpus + reject + implicit enum + carrier metadata/identity xanh; mutation full xanh; parity bốn project xanh (PVZ checkout hiện tại 323 file, DigAPet 257, fish-it 526, LethalRun 116). Probe 3 chạy lại: 37 lệch xuống còn 3 tại thời điểm chạy (hex float, `string++`, break-in-anon), cả ba đã đóng và kiểm chứng lại bằng probe 8/9.

Chưa làm (ngoài phạm vi lệch hành vi đã probe): tái cấu trúc tra cứu theo name-index (A-06), sinh schema comparator từ codec (A-07) và bảng opcode tập trung (B-02); các hằng số ABI hiện tại đã đúng với OB56 đã pin. Preview/Publish vẫn stock trực tiếp cho tới khi qua gate Studio T3.

## 10. Đóng nốt A-05/B-02 và thu hẹp phạm vi cấu trúc còn lại ngày 2026-12-18 (E-023)

- **A-05:** `bindFunctionValue` và `graphImport` không còn bắt buộc EditorGen snapshot; graph ID khi thiếu EditorGen đi qua `candidateGraphID` (đường synthetic `own://` sẵn có cho hermetic). Khi có EditorGen hành vi giữ nguyên (`blobID`).
- **B-02:** toàn bộ hằng opcode/sentinel gom về `compiler/internal/compiler/opcodes.go` (hằng 94 được đặt tên `opSetLocalVarByIndex`). Bảng `callerKindTag` trong `generation/validate.go` giữ nguyên vì thuộc package tầng dưới, không import được compiler.
- **Thu hẹp có chủ đích** (ghi rõ để không suy diễn là đã xử lý):
  - _A-06_ (thứ tự name-index trong `typeIDOf`/`namedTypeID`): giữ nguyên. Identifier đã qua registry theo scope ở `declarations.go`; mirror đã pin digest nên drift bị chặn ở `DescriptorFor`. Tái cấu trúc sang TypeRef toàn cục không đổi hành vi đã parity và rủi ro hồi quy cao. Cập nhật: graph field mang `typSource sourceType` xuyên symbol phase, storage/return/local/param đi qua `storageTypeIDFor(file, sourceType)` dùng node đã parse cho func/collection; fallback text chỉ còn ở site không có node.
  - _A-07_ (`idFields`/`unordered`/`distinctEventRules` khai tay trong `canonical.go`): **đã siết bằng guard test** — `TestCanonicalIDFieldsCoverSchema` bắt buộc mọi field số trong `compwire.Schemas` phải được phân loại (ID space hoặc non-ID tường minh) và mọi entry `unordered` phải là collection field (KMsg/KPacked) có thật trong schema; drift schema sẽ fail test thay vì âm thầm che diff. Sinh bảng từ codec vẫn là việc riêng khi sửa `compwire`. Nay số field trong `idFields`/`unordered` lấy từ hằng `wire.*` trong `compwire/access.go` (đã bổ sung AssemblyFieldCustomAPIData, EnumTypeFieldItemTypeID, TypeCompFieldAddables/MutuallyExclusives, CustomAPIFieldID) — một nguồn số duy nhất cạnh `Schemas`.
- _B-01_ (scalar ID hằng số): **đã triển khai** — `validateBuiltinScalars` đối chiếu `TypesByName` từ mirror đã pin với bảng ID kỳ vọng mỗi lần `loadBuiltinSymbol`/`decodeBuiltinSymbol`, fail-closed khi lệch/thiếu scalar bắt buộc (object/bool/int/float/string/Vector3/int64); Vector2/Color/Component là optional vì hermetic fixture tối thiểu thiếu chúng, nhưng khi có mặt vẫn phải khớp 159/87/164. Drift được chặn ở hai điểm vào thay vì chỉ dựa vào pin digest.
  - _B-03_ (intrinsic theo tên file/API): giữ nguyên. Tên/API đều tra qua mirror đã pin (`APIsByFile`) và đã parity trên bốn project; đổi sang TypeRef thuộc cùng đợt tái cấu trúc A-06. Nay `validateIntrinsics` đối chiếu toàn bộ bảng `collectionAPIs` + `vectorExpressions` với mirror đã pin mỗi lần nạp/decode (thiếu API khi thư viện có mặt → fail-closed).
  - _B-13_ (storage projection theo text): **đã derive một phần** — nhánh `Property` lấy carrier int64 từ `TypesByName["int64"]` của mirror đã pin (fallback hằng số khi mirror tối thiểu thiếu), và ba identity type `Type/EventID/Property` (1027/358/180) đã vào bảng pin optional. Phần còn lại (alias→object ABI, erased collection qua `collectionAPIs`) giữ nguyên vì đã parity; chuyển hẳn sang TypeRef thuộc đợt A-06. Nhánh funcpoint nay nhận diện qua khai báo đã resolve trước, prefix text chỉ còn fallback cho inline type không mang node; nhánh Property nhận diện qua ID đã resolve so với mirror trước khi dùng fallback text.
- **Parser (cập nhật):** jar ANTLR 4.9.3 đã tải từ trang chủ ANTLR (`antlr.org/download/antlr-4.9.3-complete.jar`) và lexer/parser đã regen chính thức từ `FCGLexer.g4`/`FCGParser.g4` (chỉ còn hai warning cũ 146/154); tên package/import đã đổi về fork nội bộ như quy trình trước. Vá tay `BasicLit`/`Float_` và remap token trong `parser/source.go` đã gỡ bỏ; hex float parity-equal trên parser đã regen (probe 8), `crafttool verify` và corpus parity xanh.
- **Gate trên code cuối:** `crafttool verify` xanh; parity bốn project equal (PVZ 323 file checkout hiện tại, DigAPet 257, fish-it 526, LethalRun 116). Probe 3 (225 ca) chạy lại toàn bộ trên code cuối: **DIVERGENT (0)**.
- **Errata (khi probe 3 hoàn tất):** lần chạy lại toàn bộ trên code cuối cho 0 lệch accept/reject và 0 lệch parity trong các ca cờ (`p0-probe3-results.json` mới nhất trong thư mục evidence đi kèm). Như vậy toàn bộ V-01..V-04 và W-01..W-09 đã đóng trên cùng một code cuối được kiểm chứng.## 11. Audit nợ cấu trúc và lộ trình strangler (2026-12-18)

Câu hỏi đặt ra: compiler hiện tại đã “generic” chưa, hay đang vá từng điểm lạ? Kết luận ngắn: **hành vi đã generic trên mọi thứ đã probe** (sáu project đều accept như stock; năm project parity-equal hoàn toàn, `plantsvspet` còn 1 diff ID), nhưng **kiến trúc binding/v witnesses vẫn là patchwork** — đó là nguồn của các điểm lạ còn lại. Big-bang rewrite toàn bộ không khuyến nghị; strangler theo các lát cắt dưới đây là đường có thể kiểm chứng từng bước.

### 11.1 Kiểm kê điểm còn dựa trên text/name-index/witness riêng lẻ

| Nhóm                       | Hiện trạng (đếm bằng grep trên production)                                                                                                                                                    | Đánh giá                                                                                                                                                                                                  |
| -------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Lookup tên trần qua mirror | `TypesByName[` 32 điểm, `EnumsByName[` 7 điểm                                                                                                                                                 | Phần lớn là mirror-derived hợp lệ (đã pin + validate B-01), nhưng vài điểm vẫn tra theo tên trần thay vì identity đã resolve (ví dụ `FuncPoint`, `Number` fallback, erased `List`/`Map` theo family text) |
| Shape suy từ spelling      | `findTypeShape`/`cleanType` trong `types.go`, `typeIDOf(` còn 2 điểm                                                                                                                          | Derived types được nhận diện bằng cách parse chuỗi spelling thay vì mang shape từ binder AST; là nguồn của nhiều nhánh fallback lịch sử                                                                   |
| Intrinsic theo bảng tên    | `collectionAPIs` (6 điểm), `vectorExpressions` (6 điểm)                                                                                                                                       | Đã đối chiếu mirror + chữ ký REA (E-028/E-034/E-035/E-036) nhưng về bản chất vẫn là bảng tên vì mirror API chỉ có tên+ID                                                                                  |
| Witness của comparator     | 6 cơ chế bind riêng: `assemblyBindings`, `bindAssemblyGenerics`, `bindEventTypes`, `bindStockReceiverTypes`, `bindStockReturnTypes`, `bindAssemblyFieldTypes`, cộng `typeOperandPlans` typeof | Mỗi cơ chế tái dựng binding của stock từ một góc khác nhau; thêm một loại ID mới là thêm một witness — đây là dấu hiệu rõ nhất của patchwork                                                              |
| Mô hình cấp phát ID        | Candidate: hash-stable theo seed+key; stock: tuần tự theo thứ tự duyệt (ví dụ 100981…, script-type 22)                                                                                        | Chỉ tương thích nhờ comparator bind theo tên/derived-key; ID không khai báo (script-type locals, derived func ở một số vị trí) lòi ra thành diff số thô                                                   |
| Adapter EditorGen          | `EResKey*` prefix, `blobID` từ prefix+path, force-export theo listener                                                                                                                        | Heuristic quan sát hẹp từ các đợt trước (B-11), chưa có probe biên đầy đủ                                                                                                                                 |

### 11.2 Bằng chứng REA mới: điểm cấp script-type chưa định vị

`EnterGraphDecl` (`0x879060`, `FCCompiler.go:964`) chỉ đăng ký tên graph vào `refScriptMapping` và kiểm tra trùng tên — không cấp ID. `EnterGraphFile` (`0x878f00`) cũng không có phép cấp phát trong phần đã đọc. ID script-type `22` của stock cho `entity<Client_UIWeather>` vì thế được cấp ở khâu dựng TypeTree/merge alias, chưa truy vết được trong lượt này; ứng viên tiếp theo là `_MergeAlias` (`0x8251c0`) và đường dựng TypeTree từ file infos. Đây là điểm mở duy nhất còn lại về hành vi (1 diff của `plantsvspet`).

### 11.3 Lộ trình strangler khuyến nghị (thay big-bang)

1. **Một binding pass duy nhất.** Gộp sáu witness của comparator thành một registry binding-key dùng chung với emitter alloc (cùng một hàm tính class key), để thêm loại ID mới chỉ sửa một chỗ. Gate: sáu project parity giữ nguyên.
2. **Shape mang theo từ binder.** Thay `findTypeShape(cleanType(spelling))` bằng shape cấu trúc lưu trên `typedOperand`/`sourceType` ngay khi bind; `derivedTypeOf` chỉ tra bảng shape đã dựng. Gate: corpus + sáu project.
3. **Chốt mô hình cấp phát bằng REA.** Truy vết điểm cấp script-type/derived ID của stock; chọn một trong hai: (a) tái hiện cấp phát tuần tự của stock theo cùng thứ tự duyệt, hoặc (b) khai báo mọi derived/script type trong assembly để comparator luôn bind theo tên. Quyết định dựa trên bằng chứng ở bước này, không đoán trước.
4. **Dọn name-index còn lại.** Các điểm tra tên trần qua được (3) thì đổi sang identity đã resolve; mirror-derived được giữ lại có ghi chú nguồn.
5. **Probe biên cho adapter EditorGen** (force-export, resource key, partial ngoài `EditorGenLib.fcc`) trước khi sửa luật.

Khuyến nghị: **không big-bang**. Các lát cắt trên giữ parity xanh từng bước và mỗi lát cắt đều có oracle (stock) kiểm chứng được; big-bang đánh đổi một khoảng không kiểm chứng dài cho lợi ích kiến trúc không đo được bằng gate hiện có.
