# EditorGenBuild — stock sinh EditorGenLib/EditorGenSymbol.json như thế nào, và vì sao ta không tự sinh

Tài liệu tham chiếu chốt lại phần "mò cách build EditorGen" của Phase 11
(11.0 §6–§8, 11.2 observatory, 11.3 matrix, 11.4 identity). Không có thí
nghiệm mới trong file này; mọi khẳng định đều trỏ về bằng chứng đã chạy.

## Đường sinh (editorview)

`CompileInternal` xoá `Temp/UGCLanguage/editorGen` + compiledOutput rồi
gọi `GenerateEditorLib(fcMode)`:

1. `GenerateHeaderFile()` (scope rỗng) → `EditorGenLib.fcc`
2. Với mỗi `RootPackageGFile` trừ stem `ff`: `GenerateHeaderFile(stem)` →
   `<stem>.fcc`
3. `GenerateSymbolFile(fcStable)` → `EditorGenSymbol.json`
   (`NameSpace` + `FileSpaces[]`, mỗi space gồm
   Components/Events/Graphs/Enums/Tuples)

`GenerateHeaderFile(scope)` chạy `Generate(scope)`: `Clear()` +
`CollectEditorAliases/Tuples` + 16 generator theo thứ tự cố định. Đo thật
(11.2): toàn bộ header generation chỉ vài ms mỗi scope; đắt là khâu nạp
state lần đầu, `GenerateEnumsSymbol` lạnh, và đuôi ghi file.

## Producer thật của từng section

| Section | Nguồn trong stock |
| --- | --- |
| NameSpace | `projectModule.NamespaceId`, `NamespaceIntId`, `UIDSeed = GetMaxTypeIdAsSeed()+1` |
| Components | `CustomTypeManager.GetTypeSettings()` + `CurrentDescriptionFile.GetVarType(name).IntValue`; props khi có `IntValue>0`; loại component đã có trong `.fcc` |
| Events | `GetEventSettings()` / `customEventDefines`; `GetEventDefine(key).IntValue` |
| Graphs | `FilterByGFileType` theo loại file graph + symbol map theo fileId; resource graph chỉ append ở space chính |
| Enums | `GetEnumSettings()` + `getType(name).IntValue`; resource enums chỉ space chính; các enum tổng hợp có điều kiện (economy/tags/physics/project-layers/data-storage/AC-state) qua `GetNamedTypeID` |
| Tuples | `GetModuleTuples(scope)`; loại tuple đã có trong `.fcc` |
| ECAD | `Cache/<pkg>/description.ecad` nạp qua loader `Fn.wz`; phần tử chưa có trong manager được push vào symbol |

## Input thật — phần lớn không nằm trên đĩa

Settings của project, **resource registrations** (scene/UI data + map
scriptName), trạng thái manager/description dựng trong RAM khi editor load
project, và cache ECAD. Hệ quả đã đo (11.3): cùng một cây project trên đĩa
sinh ra `EResPrefab` 223 item rồi rớt đơn điệu xuống 145 trong lúc import
asset (item bị loại vẫn còn file nguồn); giá trị UI enums ở placeholder
blank/0 rồi được điền đầy ở lượt regen sau khi registration ổn định. Thứ
quyết định "đúng" tại thời điểm regen là trạng thái registration trong
RAM, không phải nội dung thư mục.

## Randomness (chỉ ba nguồn)

1. Res graph ID: `EDITOR_GEN_RESOURCE_REGISTERATION_ID` + hậu tố random,
   một lần mỗi lần module JS nạp.
2. Graph-map resource enum IDs: `+Math.random` mỗi lần sinh.
3. Static resource enum IDs: `-Math.random` mỗi lần sinh.

`editorgen-stable-ids` ổn định (2) và (3) bằng hash-derived IDs khi producer
được thu thập (nay warn khi bail). (1) không được rewrite ở app.asar;
compiler canonical hoá hậu tố này ở tầng identity (`SemanticDigest`, 11.4)
vì compiler không tiêu thụ graph ID của snapshot ở đường output nào.

## Compiler tiêu thụ thế nào

`LoadEditorSnapshot` parse thành Prefix/UIDSeed/Reserved/Types/Components/
Props/Enums/Events/Graphs; `SeedEff = max(UIDSeed, IDFloor)` nuôi
allocator; `EnumIDs` tham gia wire ID qua `sema.joinEditorWireIDs` (nên
strict trong identity); `EditorFingerprintParts` tách stable/generation
phục vụ L3. Bốn file `.fcc` byte-identical qua mọi regen đã đo.

## Vì sao không tự sinh headless

Tự sinh phải tái tạo manager state + nhịp lazy-load của resource
registration một cách tất định — nhưng "tập đúng" trong lúc import chính
là thứ không xác định (223 vs 145 item cùng một đĩa). Không có đáp án
headless nào đúng hơn đáp án của editor tại thời điểm đó, nên identity/L3
đi đường hybrid (11.4) thay vì tự sinh.

Phần chưa mò tới nơi (chỉ cần đào nếu sau này muốn tự sinh thật): dump
producer collections tại thời điểm regen bằng trial spec để xem
registration helper giữ state gì và vì sao item rơi trong storm import;
cơ chế seed của Res ID theo module-load. Đo perf của chính đường sinh
(đuôi ghi file, regen thừa) thuộc Phase 12, không cần tự sinh.
