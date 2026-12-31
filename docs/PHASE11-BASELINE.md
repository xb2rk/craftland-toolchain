# Phase 11.0 Baseline — app.asar × compiler inventory

Ngày đo: 2026-12-30. HEAD lúc đo: `eb16965` (sau re-pin parity, xem §3).
Phạm vi 11.0: chốt baseline và inventory — **chưa sửa hành vi pairing/guard**.
Phương pháp: (1) AST tĩnh (oxc-parser) trên hai frozen stock asar trong
`evidence/v2/stock/`, (2) đối chiếu spec patches + gates hiện hành,
(3) log dedupe/telemetry thật trên máy đo, (4) hash đối chiếu binary đang cài.
Mọi đường đi chưa được chứng minh động được ghi rõ là *chưa chứng minh* —
đó là việc của 11.1/11.3, không suy đoán trong báo cáo này.

## 1. Kết luận chính

1. **Chuỗi compile tập trung hẹp:** mọi đường foreground đều hội tụ về một
   `CompileInternal` duy nhất trong editorview, và mọi spawn compiler đều qua
   `CallCompiler` của chính class đó. Đây là điểm chặn duy nhất để gắn label.
2. **Label `fcMode` là patch của mình, không phải của stock:** stock không có
   khái niệm kind nào cả (0 hit `FCC_BUILD_KIND` trong cả hai frozen stocks).
   Không có spec `publish-route` thì mọi compile đều trông như preview với
   wrapper — installer guard hiện tại là fail-closed đúng vì lý do này.
3. **`CompileInternal` xoá toàn bộ thư mục editorGen rồi tái sinh mỗi lần
   compile** (stock), sau đó mới spawn compiler. EditorGen trên đĩa là
   artifact theo-lần-compile, không phải trạng thái bền vững.
4. **EditorGen không suy ra thuần từ Assets:** symbol/header được sinh từ
   trạng thái runtime của `CustomTypeManager`/`CurrentDescriptionFile`,
   project settings, resource-registration settings và cache ECAD. Tự sinh
   headless phải tái tạo đúng các manager state này, không chỉ quét `.fcg/.fcc`.
5. **Randomness trong EditorGen có đúng ba nguồn** (§7): Res graph ID (mỗi lần
   module JS nạp), graph-map resource enum IDs (+random), static resource
   enum IDs (−random). Spec `editorgen-stable-ids` đã ổn định hai nguồn sau
   (khi thu thập được producer), **chưa ổn định Res graph ID**.
6. **SemanticDigest của compiler vẫn chứa các nguồn random còn lại:** snapshot
   digest (gồm Res ID, positive enum IDs, seed, prefix) nằm trong
   `Generation` base parts, nên L3/identity bust khi chúng đổi — bản vá
   stable-ids thu hẹp được phần enum IDs chứ chưa loại bỏ hẳn.
7. **Dedupe log cho thấy regen là chi phí thường trực:** 1.014 lần
   `GenerateEditorLib` trong log tích luỹ 21–30/12, median 64ms nhưng p90
   1.035ms, p99 4.542ms (chi tiết §10).
8. **Slot lúc cuối đợt đo đã arm wrapper** (sau một lần cài tự động lúc
   09:56 local — xem §2), app.asar đang cài khớp candidate rebuild từ stock.

## 2. Trạng thái cài đặt lúc đo (token `${LOCALAPPDATA}` = UserCacheDir)

| Thành phần | Giá trị quan sát |
| --- | --- |
| `resources/app.real.asar` | SHA-256 `32d0f0d4…b5344ab` — **khớp pin** `tools/stock-hashes.json` (stock mới 1.20.4825069) |
| `resources/app.asar` (đang cài) | SHA-256 `e410b9d2…accd` (72.317.515 bytes) — **khớp candidate rebuild hôm nay** từ `app.real.asar` bằng catalog hiện tại (25 selected, strict, 0 problems) |
| `release/fccompile_external.exe` + `fccompile.exe` | cùng SHA-256 `879e68a2…1280`, 8.431.104 bytes, build `craftland/compiler/cmd/fccompile` go1.27.5, sửa lúc 09:56 local — **là wrapper của mình** |
| `release/*.real.exe` (cả hai tên) | cùng SHA-256 `dac143c3…0261e`, 12.201.984 bytes — **stock fccompile thật**, được backup bởi lần cài 09:56 |
| `release/fcwrap.json` | `mode:"serve"`, `dangerousEnabled:false`, `cacheEnabled:true` |
| User bin dir (`…/craftland-toolchain/bin`) | không tồn tại — đường cài “user bin” chưa từng được dùng trên máy này |

Lưu ý quá trình: slot **đổi trạng thái ngay trong đợt đo** — lúc đầu cả hai
binary slot đều là stock (không có `.real`), đến 09:56 một lần cài tự động
(môi trường ngoài repo tự chạy `install:studio` khi commit, xem engram
`refactor-v1/install-studio-restore`) đã swap wrapper vào và tạo đủ hai
backup theo từng tên. Mọi kết luận bên dưới dùng trạng thái cuối này; lịch sử
trạng thái là bằng chứng cho finding P11-BASE-01.

## 3. Frozen baselines, catalog và cổng kiểm chứng

| Baseline | Version | Stock SHA-256 | Leaves |
| --- | --- | --- | --- |
| new (đang chọn) | 1.20.4825069 | `32d0f0d4…b5344ab` | 631 |
| old ( đóng băng đối chiếu) | 1.20.4813431 | `50f8678c…57c03` | 630 |

- Catalog: 38 specs = **25 production (đều selected)** + 12 trial (không
  selected) + 1 retired (`ui-controls-no-expand-on-hover`, không selected).
  `catalog validate` OK (38 specs, selection=25). Deny-list 9 mục giữ nguyên.
- Specs liên quan trực tiếp Phase 11 đều **production + selected**:
  `publish-route` (13 patches), `editorgen-stable-ids` (10 patches),
  cộng các spec guard/killswitch/dedupe runtime đi kèm
  (`ui-fc-killswitch`, `ui-build-run-busy-guard`, `ui-build-phase-yields`).
  `ui-autosave-no-compile` là **trial, chưa selected**.
- `npm --prefix asar/v2 test` lúc bắt đầu đợt đo: **60 pass / 1 fail** —
  parity pin của old-stock candidate bị bỏ lại sau fix publish-route có chủ
  ý (`194451d`, `k||f` → `V||f||B` đổi đúng một selected spec ở cả v1/v2).
  Đã re-pin sau khi tự build lại cả hai candidate và xác nhận v1 ≡ v2
  (`eb16965`); chạy lại: **61/61 pass**.
- Build candidate trên new stock bằng CLI hiện tại: strict, 0 problems,
  11 leaves patched (`background.js`, editorview, gameview, index,
  common~, debugView, common~ED, common~LG, dynamicProfilerView,
  common~E, 8734) — khớp đúng app.asar đang cài (§2).

## 4. Bản đồ caller tới compile (AST tĩnh trên frozen stocks)

Hai baseline cho kết quả cấu trúc **giống hệt nhau** (chỉ khác tên leaf hash);
bảng dưới dùng baseline mới. Method định nghĩa (editorview leaf
`js/editorview.adc3e6ec.js`): `Compile(e,t,a)`, `CompileForBuild(e,t)`,
`runCompile(e,t)`, `runCompileInternal(e,t)`,
`CompileInternal(e,t)` (stock: hai tham số có default), `CallCompiler(...e)`,
`GenerateEditorLib()`, `GenerateSymbolFile()`.

| Đường vào (stock) | Chuỗi tĩnh đã chứng minh | Kind khi chưa patch | Kind sau publish-route |
| --- | --- | --- | --- |
| Project load (`Init`: `OnEvtProjectLoaded`, awaited) | `Compile(false,true)` → `runCompile` → … → `CompileInternal` | không nhãn | contextless → `editor` (default) |
| Project save không phải programic (`Init`: `OnEvtProjectBeforeSave`) | `Compile(false,true)` fire-and-forget | không nhãn | contextless → `editor` |
| Manual/direct qua `Compile` | `Compile(e,t,a)` → `runCompile(e,a)`; tham số chuỗi thứ ba được thread thành `fcMode` | không nhãn | theo chuỗi thứ ba nếu có, ngược lại `editor` |
| Build service (`Build → OnBuild → _OnBuild`, chunk 2650) | `_OnBuild.exportFCG` → `Export(e,n,fcMode)` → `CompileForBuild` → … | không nhãn | `publish` khi `V‖f‖B` (release type / release buildConfig / ItemPackage), `build` khi prebuild, còn lại `preview` (gồm FERuntime play-test) |
| ExportPackage progress (chunk 6867) | `i.Compile()` 0 tham số | không nhãn | ép `"build"` tường minh tại callsite |
| CheckWords (chunk 8734) | `Compile(true,true,true)` — tham số ba là boolean | không nhãn | không phải string nên không thành fcMode → `editor` |
| Run (`RunGame` ở common~/debugView/editorview) | `RunGame` → `Build` khi cần build; nhánh `nobuild` (game_run_last) bỏ qua build | không nhãn | qua Build service như trên |
| Publish (`TryBuild`, `_BuildAndPublishToCenter`) | → `Build` → `_OnBuild` | không nhãn | `publish`/`build` theo tín hiệu trên |
| Resource-registration save/import/rollback | gọi thẳng `GenerateEditorLib()` (không compile) | không nhãn | `undefined` → stable-ids coi là ON; không spawn compiler |

Các `Export` còn lại trong `_OnBuild` (exportMainScene, modExport, exportUI,
locExport, resourceExport) là export dữ liệu khác, **không** phải đường
compile — chỉ `exportFCG` đi vào `CompileForBuild`.

Serialization stock: `Compile()` trả `Ha.o6` khi đang compile;
`CompileForBuild()` await `compilingPromise`; `runCompile` ghi
`compilingPromise`. Build **service** (`SaveProject → OnBuild → _OnBuild`)
không có reentrancy guard riêng và dùng chung `isCanceled` — guard
`_building` hiện tại là của patch, không phải của stock (audit 2026-12-25).

Còn **chưa chứng minh động** (việc của 11.1): nhánh `nobuild` thực tế có bỏ
qua spawn không ở mọi copy của `RunGame`; mọi caller `Compile(` bị che bằng
biến/property động; các đường contextless có vô tình mang nghĩa publish không.

## 5. `CompileInternal` (stock) làm gì, theo đúng thứ tự

1. `refreshFcProjFile()` — ghi lại `fcconfig.json` (includes: `Assets` +
   từng root package đủ điều kiện), `CorePath` = thư mục binary,
   `CompilerExecutable` = chính binary đang chạy.
2. Đọc dirty-words (trừ khi tham số `t` bật), **xoá thư mục
   compiledOutputPath và editorGenPath**, tạo lại rỗng, khôi phục dirty-words.
3. Không có file UGC-language → trả thành công ngay, không spawn.
4. `compileHelper.Clear()` rồi `await GenerateEditorLib()` — lỗi ở đây hủy
   toàn bộ compile trước khi spawn.
5. Dựng danh sách `-i`: asset path tương đối + từng root package có
   `Temp/UGCLanguage/packages/<id>` tồn tại và `ContentVersion["FC"]` đủ ngưỡng.
6. Argv: `-i <joined ;> -o <out> -e <editorGen> -s <EditorGenSymbol.json> -g
   -bnd <boundary> [-d nếu không optimize] [-c nếu t] [-beta nếu env]`.
7. `CallCompiler(...)` spawn tiến trình, log theo boundary, exit 0 thì
   `RefreshManifest` + `HandleAfterCompileSuccess` + `CheckModuleDepend`.

Hệ quả: **editorGen trên đĩa bị xoá và sinh lại trong mọi compile** — không
có chuyện giữ snapshot của lần trước để tái dùng, và mọi consumer bên ngoài
đang đọc editorGen đều đua với bước xoá này.

## 6. `GenerateEditorLib` và các producer thật

`GenerateEditorLib()` (stock, editorview):
`GenerateHeaderFile()` → ghi `EditorGenLib.fcc`;
với mỗi `RootPackageGFile` trừ stem `ff`: `GenerateHeaderFile(stem)` →
`<stem>.fcc`; rồi `GenerateSymbolFile()` → `EditorGenSymbol.json`.
Không có kiểm tra dirty/skip nào trong chính method này.

`GenerateHeaderFile(scope)` gọi `Generate(scope)`: `Clear()` rồi
`CollectEditorAliases/Tuples` + 16 generator theo thứ tự cố định
(custom alias, tuple, component, enum, graph, event, alias, economy enum,
tag-setting enum, round/stage enum, AC-state enum, ECAD, physical-layer enum,
visibility-layer enum, data-table enum, FCC imports), nối các content, và
`ValidateGeneratedNames` log lỗi trùng tên (không dừng sinh).

`GenerateSymbolFile()` sinh một JSON (`NameSpace` + `FileSpaces`):
space chính (`EditorGenLib.fcc`) + một space cho mỗi root package (trừ `ff`),
mỗi space gồm Components/Events/Graphs/Enums/Tuples. Nguồn từng section:

| Section | Nguồn thật trong stock |
| --- | --- |
| NameSpace | `{Name: projectModule.NamespaceId, ID: NamespaceIntId, UIDSeed: CustomTypeManager.GetMaxTypeIdAsSeed()+1}` |
| Components | `CustomTypeManager.GetTypeSettings()` (defines chính / `OtherModuleTypeDefines[pkg]`), ID = `CurrentDescriptionFile.GetVarType(name).IntValue`, props chỉ khi `propID>0` lấy `GetItem(name).IntValue`; bỏ qua component đã có trong `.fcc` (`CustomComponentFromFcc`) |
| Events | `GetEventSettings()` (`customEventDefines` / `__otherModuleEvents[pkg]`), key `entityType::memberPrefix+key`, ID = `GetEventDefine(key).IntValue` |
| Graphs | `projectModule.FilterByGFileType` (hai loại file graph), lọc theo module-prefix trước `://`; ID từ `GetGraphID(gfile)`; vars/funcs từ symbol map theo fileId; resource graph chỉ append ở space chính |
| Enums | `GetEnumSettings()` (`enumDefines` / `__OtherModuleEnumDefines[pkg]`), ID = `getType(name).IntValue`; cộng resource enums (chỉ space chính) và các enum tổng hợp có điều kiện (economy shops, tag setting, physics layers <16, project layers, data-storage sheets, AC-state từ children của resource setting + LoadGFile) — tất cả qua `GetNamedTypeID` |
| Tuples | `GetModuleTuples(scope)` của tuple class; bỏ qua tuple đã có trong `.fcc`; ID = `IntValue` |
| ECAD (mỗi package) | `Cache/<pkg>/description.ecad` nạp bằng loader `Fn.wz`; events/varTypes/lonelyPartials được push vào symbol nếu manager chưa có / đúng module |

Kết luận cho 11.3/11.4: tự sinh EditorGenLib **không** phải bài toán “quét
Assets là xong” — phần lớn ID đến từ trạng thái manager/description đã được
editor dựng khi load project (kèm settings của resource registration).
Phạm vi khả thi phải được chứng minh bằng ma trận 11.3, không giả định trước.

## 7. Randomness inventory (tĩnh)

Chỉ ba nguồn random nằm trên đường EditorGen của stock:

| Nguồn | Giá trị | Khi nào đổi | Được stable-ids patch xử lý? |
| --- | --- | --- | --- |
| `T.resourceGraphId` (common~E, tĩnh module) | `"EDITOR_GEN_RESOURCE_REGISTERATION_ID" + Math.random().toString(36).substr(2,9)` — ID của graph `Res` | một lần khi module JS nạp (đầu session/reload) | **Không** — patch chỉ rewrite enum IDs |
| Graph-map resource enum IDs (`GenerateGraphMapEnumSymbol`) | `Math.floor(1e6*Math.random())` từng entry, mỗi lần sinh | mỗi lần `GenerateEditorLib` | Có, khi producer được thu thập (xem §8) |
| Static resource enum IDs (`GenerateSymbolTableResourceEnumInfo`, common~) | `-Math.floor(1e6*Math.random())` từng entry, mỗi lần sinh | mỗi lần sinh | Có, cùng điều kiện trên |

Không random trong các hàm sinh còn lại: `UIDSeed = maxTypeId+1` tất định
theo trạng thái manager; mọi ID còn lại là `IntValue` từ
description/manager; tên enum của resource là hàm thuần của scriptName.
`Math.random` xuất hiện 205 lần trên toàn bộ new stock nhưng phần còn lại
nằm ngoài đường EditorGen (UI/gameplay), không liên quan snapshot.

## 8. Đánh giá tĩnh `editorgen-stable-ids` (production, selected)

- Thu thập producer bằng **tham chiếu object**: callback
  `RegisterGenStaticEnumSymbol` (chunk 8734) nhận mảng `fcStatic` và push
  mọi static entry; `GenerateGraphMapEnumSymbol` push key entries vào
  `fcKeys`. Chỉ các object được thu thập mới bị rewrite — entry trùng tên
  nhưng khác object thì không.
- Hash đầu vào là `sha256(JSON([NameSpace.Name, entry.Name]))`, lay
  `1 + hash % 999999`, linear-probe tránh tập ID đã dùng (toàn bộ ID không
  thuộc generated set trong document); domain static âm (`-1×`), keys dương
  (`+1×`).
- Bail-out toàn cục và **sạch**: tên trùng trong generated set, domain/ID
  ngoài khoảng, hoặc probe quay vòng → return trước khi áp dụng bất kỳ
  thay đổi nào (plan chỉ apply sau vòng lặp đầy đủ). Nhưng bail-out là
  **im lặng** — không log/metric nào phân biệt “đã ổn định” với “bỏ qua”.
- Nếu callback producer không được gọi (context export chưa sẵn sàng, object
  `vi.i` mới tạo rỗng), các entry đó vắng khỏi generated set và giữ ID random
  mà không dấu hiệu nào trong output cho biết.
- Mode gate: `fcStable = fcMode !== "publish" && fcMode !== "build"` —
  contextless (`undefined`) cũng bật ổn định, kể cả các caller ghi EditorGen
  trực tiếp ngoài compile (§4, hàng cuối) vốn không mang fcMode.
- Không ổn định: Res graph ID (§7), UIDSeed, namespace, và mọi ID không
  thuộc hai producer trên.

## 9. Phía compiler tiêu thụ EditorGen như thế nào

- `LoadEditorSnapshot` parse: Prefix, UIDSeed, Reserved (prop/event/API IDs
  dương), Types/EnumTypes/EnumIDs/Components (ID dương, xung đột thì fail),
  Props (+owner), Enums (giá trị item), Events, Graphs (ID + FieldIDs).
- `EditorSnapshot.Digest()` hash toàn bộ các bảng trên kể cả
  `Graphs[].ID`/`FieldIDs` và `UIDSeed` — tức Res ID random theo session và
  mọi enum ID dương còn random đều nằm trong digest.
- `Generation.SemanticDigest` = base parts (**gồm editor snapshot digest**)
  + stable fingerprint của editor libs. Hệ quả: stable fingerprint một mình
  không cứu L3 khỏi các nguồn §7 còn lại; stable-ids patch cứu phần enum IDs
  nó thu thập được, Res ID vẫn bust semantic digest mỗi lần editor nạp lại
  module (cần chứng minh động ở 11.3 — phân loại này là tĩnh).
- `EditorFingerprintParts` tách volatile đúng cách ở tầng fingerprint:
  entry `ERes*` chỉ đóng góp name+member name/value đã sort vào stable,
  ID của chúng và của `Res` đi vào generation token; suffix registration bị
  normalize. Nhưng lớp này nằm **cạnh** snapshot digest chứ không thay thế nó.
- `SeedEff = max(UIDSeed, IDFloor)` và Reserved cấp cho allocator: đổi seed
  hay reserved là đổi output thật, cache bust là đúng ngữ nghĩa.
- Wrapper chỉ đọc `FCC_BUILD_KIND`. Ba biến app.asar đã gửi
  (`FCC_EDITORGEN_READY`, `FCC_TRACE_ID`, `FCC_COMPILE_PURPOSE`) **không
  được compiler đọc ở bất kỳ đâu** (0 hit trong `compiler/` + `tools/`) —
  quan hệ hiện tại là một chiều.

## 10. Dedupe runtime và số liệu log thật

`compile-dedupe` (runtime module, không phải spec patch):

- **Key**: SHA-256 của (exe content hash nếu ≤64MiB, argv, cwd, kind đã
  chuẩn hoá `editor`/trống→`preview`, `FCC_PHASE310_ONLY`, hash của
  EditorGenSymbol đã normalize suffix registration, fcconfig content hoặc
  `"missing"`, stamp `dev/ino/size/mtimeNs/ctimeNs` của mọi `.fcg/.fcc`
  dưới Assets + Temp packages, content hash của `.ecad`). Quá 20.000 file
  hoặc lỗi đọc → key `null` (không memoize/coalesce).
- **Bypass**: publish/build, strict-preview (`FCC_PHASE310_ONLY=1` và project
  PVZ/DigAPet), hoặc argv chứa `-c`; bypass xoá luôn memoize.
- **Serialize/coalesce/memoize**: tail-chain một spawn tại một thời điểm;
  cùng key đang chạy thì dùng chung promise; `lastGood` chỉ giữ một kết quả
  và chỉ hit khi `ScriptManifest.json` + `EditorGenLib.fcc` +
  `EditorGenSymbol.json` đều tồn tại không rỗng.
- **Epoch theo nguyên nhân**: `GenerateEditorLib` wrapper tăng `epoch` và
  xoá memoize ngay khi bắt đầu regen; call đang xếp hàng gặp regen thì
  tính lại key và spawn mới (không fail foreground); chỉ `CancelCompile`
  thật mới drop call đang xếp hàng.
- **Purpose**: suy từ kind (`editor` khi kind editor/trống, ngược lại chính
  kind; env có sẵn thắng) và ghi vào spawn env + log của module.

Log tích luỹ trên máy đo (`%TEMP%/fc-compile-dedupe.log`, 21–30/12,
file bị giới hạn 1.000 dòng/lần nạp module):

- `GenerateEditorLib`: **1.014 lần**, 0 fail; min 0ms, median **64ms**,
  p90 **1.035ms**, p99 4.542ms, max 17.375ms, mean 419ms.
- Theo ngày, median dao động 22–110ms; các lần đầu session thường vài giây
  (30/12: 3.304ms → 371ms → 22ms ×3) — khớp với chi phí nạp manager lần đầu
  hơn là chi phí sinh thuần.
- Dòng `spawn` chỉ có 19 (đếm được, nhưng log bị cap theo tiến trình và
  định dạng log đã thay đổi giữa các phiên bản) — **không dùng làm tỉ lệ
  tổng spawn**; các tỉ lệ kiểu này phải đo lại bằng instrumentation ở 11.2.

Telemetry wrapper hiện hành (`fcwrap-telemetry.jsonl`, schema hiện tại):
ngày 30/12 có 3 lần serve thành công trên PVZ với `emitMs` 1.074–1.342.
File `telemetry.jsonl` cùng thư mục cache chứa 879 row schema cũ
(producer `craftland-emitter 0.2.0-v2` thời V1) — mọi phân tích phải lọc
theo schema/thời gian, hai file không được trộn.

## 11. Finding register (để 11.1+ xử lý, không sửa trong 11.0)

- **P11-BASE-01 — Slot tự đổi trạng thái giữa đợt đo.** Lúc bắt đầu đo slot
  chưa có wrapper (cả hai binary là stock, không `.real`); 09:56 một lần cài
  tự động từ môi trường ngoài đã swap wrapper vào + tạo đủ backup. Baseline
  “đang chạy trong editor” chỉ đúng từ thời điểm đó; mọi đo động ở 11.1 phải
  ghi lại trạng thái slot tại thời điểm đo.
- **P11-BASE-02 — Default contextless là `editor`.** `CompileInternal`
  patched có `fcMode='editor'` mặc định; compile trực tiếp, project-load và
  CheckWords đi qua đường này. An toàn publish hiện phụ thuộc *toàn vẹn* vào
  việc publish-route đã gắn nhãn đủ mọi đường Build — chưa có chứng minh động.
- **P11-BASE-03 — Res graph ID chưa được ổn định ở cả hai phía.** Random mỗi
  lần nạp module, nằm trong snapshot digest → semantic digest → L3/identity.
- **P11-BASE-04 — Stable-ids bail/collection hụt là im lặng.** Không có
  telemetry “ví đu được ổn định / đã bail / producer vắng mặt”.
- **P11-BASE-05 — Đầu vào EditorGen vượt khỏi project files.** Manager state,
  settings, resource registrations và ECAD cache là input thật (§6); tự sinh
  headless chưa có cơ sở khẳng định khả thi cho tới khi 11.3 chứng minh phần
  nào tái tạo được từ đĩa.
- **P11-BASE-06 — Wrapper bỏ qua purpose/trace/ready.** Không join được một
  thao tác editor tới đúng một lần compile trong telemetry của compiler;
  `FCC_EDITORGEN_READY` hiện chỉ là khẳng định đã await, không kèm digest.
- **P11-BASE-07 — Dedupe stamp không phải content hash.** `.fcg/.fcc` dùng
  stat stamp (`ino/size/mtimeNs/ctimeNs`); sửa file giữ nguyên size và
  timestamp (công cụ ghi đè tại chỗ) có thể hit memoize sai — rủi ro thấp
  nhưng cần test ở 11.1. `.ecad` đã dùng content hash.
- **P11-BASE-08 — Telemetry test làm bẩn dữ liệu thật.** Đã quan sát một row
  từ test malformed-config ghi vào telemetry người dùng thật (30/12 02:50 UTC);
  các test studiowrap phải cách ly cache root/telemetry path.
- **P11-BASE-09 — Parity pin dễ mục.** Fix publish-route đã làm candidate đổi
  mà pin không đổi theo trong cùng commit (đã sửa ở `eb16965`); quy trình:
  mọi thay đổi selected spec phải re-pin kèm kiểm chứng v1≡v2 trong cùng đợt.

## 12. Lệnh đã chạy cho baseline này

- `git fetch origin refactor/v1` + đối chiếu HEAD (0/0 lệch).
- `npm --prefix asar/v2 run build` + `npm --prefix asar/v2 test`
  (trước re-pin: 60 pass/1 fail parity; sau: **61 pass/0 fail**).
- `node dist/src/cli.js catalog validate catalog` (trong `asar/v2`): OK, 38 specs.
- Build candidate trên new stock bằng CLI: strict 0 problems, SHA khớp
  app.asar đang cài.
- AST inventory bằng oxc-parser trên cả hai frozen stocks (method/callsite
  của các leaf liên quan) + trích thân `CompileInternal`/`GenerateEditorLib`/
  `GenerateSymbolFile`.
- Đối chiếu hash slot/stock/config trên máy và tổng hợp log
  dedupe + telemetry hiện hành.
