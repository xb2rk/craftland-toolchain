# Phase 8 census baseline — diag của project thật

Chạy (chỉ PVZ + fish-it có editorGen trên đĩa; 4 project còn lại thiếu
`Temp/UGCLanguage/editorGen` nên diag của chúng phần lớn là noise môi
trường — không dùng để cluster):

```bash
export CRAFTLAND_PROJECTS_ROOT='C:/Users/N0BODY/Documents/Craftland Studio/Projects'
go test ./compiler/internal/session/ -run 'TestRealProjectCompile/(pvz|fishit)' -count=1 -v
# kèm mẫu span + dòng source (3 mẫu/message):
CRAFTLAND_DIAG_DETAIL=1 go test ./compiler/internal/session/ -run 'TestRealProjectCompile/(pvz|fishit)' -count=1 -v
```

## Baseline 2026-12-29 (trước đợt generic A–G)

| Project | Files | Diags |
|---|---|---|
| PVZ | 329 | 230 |
| fish-it | 525 | 314 |

Sau fix enum bare-member (xem dưới): PVZ **182**, fish-it **164**.
Sau Pattern F hoàn thiện + ma trận nil stock-probe: PVZ **173**, fish-it **160**.
Sau out-var bindAfter commit (V1 bindOperator): PVZ **35**, fish-it **160**.
Sau string-rule trước alias expansion: PVZ **21**, fish-it **33**.
Sau cast builtin-define + indexed-compound base-type + constructor rule:
cả hai project **0 diag ở stage check** (lần đầu đạt được).

Sau đợt lower (wire-ID join + head-ident + signature verdicts):
**0 diag ở stage lower** ở cả hai project — compile tiến tới stage
emit. Điểm chặn hiện tại là emit wire joins:

- PVZ 246 diag: `emit.missing_id` x215 (graph field operands
  Sprite/Effect/Prefab/Sound chưa resolve được registration ID ở
  emit), `emit.unsupported` x30 (enum values dạng `"/204/..."` của
  editor enums chưa decode được ở emit).
- fish-it 1702 diag: `emit.missing_id` x1701 (event rule/value ID
  mapping thiếu — mirror events join cho emit chưa nối).

Sau đợt emit→assembly (editor graph/enum joins by target identity,
entity-backed string enum encoding, event WireID + checker
listener binding, member-prop wire joins, editor negative-ID
allocation, native-prop index seeding): cả hai project qua emit,
generics, facts, graphrow, manifest và materialize — dừng ở stage
validate.

Sau đợt validate mirror merge (`validate.Options.Mirror` +
`AllocatedEnums`, khôi phục generation.Context tables của V1):
**PVZ và fish-it compile sạch end-to-end — 0 diag, bundleFiles
330 / 526, deterministic qua hai lần compile.** Stock bundle cũng
không chứa builtin/editor assemblies (Temp/Build của PVZ chỉ có
project assemblies) — validator resolve stock refs từ mirror +
snapshot tables, đúng thiết kế V1.

Census cũ để tham chiếu (stage check): PVZ 230→…→35→21→10→7→0;
fish-it 314→…→160→33→5→3→0.

## Cluster (theo message, PVZ+fish-it, trạng thái sau fix enum)

- `binary operands invalid` — 73 (PVZ). Mẫu: so sánh enum đã resolve
  (`wantItem != ItemIDType.DefaultFist`) và toán tử trên biến out-var
  chưa resolve được — hậu quả phụ của cluster scope, không phải lỗi
  toán tử thuần.
- `cannot assign value to target` — 12 PVZ + 90 fish-it. Mẫu fish-it:
  ghi qua chuỗi entity member `thisEntity<C>.ItemName<W>.Content = ...`.
- `graph field write rejected` — 38 fish-it. Mẫu:
  `samples = List<StringOrLocString>{}` (empty list literal).
- `cast rejected by rule ` — 11 PVZ + 28 fish-it (rule ID rỗng khi
  không rule nào accept). Mẫu: `sourceUID as UUID`.
- `tuple literal plan rejected` — 9 PVZ. Mẫu:
  `List.Append(result, GrantEntry{...})` — tuple lit làm call arg.
- `initializer does not fit declared type` — 7 PVZ + 3 fish-it.
- `indexed compound update invalid` — 3 PVZ + 2 fish-it. Mẫu:
  `_ItemsPurchased[playerUID] += quantity`.
- `unresolved name <out-var>` — nhiều (PVZ JsonUtil/Storage codec).
  Mẫu: `if !TryParse(..., out var emptyDocument) || Has(emptyDocument,...)`
  và các dòng sau — out-var khai báo trong condition phải sống đến
  hết block bao ngoài. **Đã sửa generic**: V1 bindOperator bind toán
  hạng phải bằng `bindAfter([left], right)`; checker commit outputs
  giữa các toán hạng (binary/for/switch sequences). PVZ 173→35.
- `call to X does not bind` — phần lớn là hậu quả của unresolved
  out-var / enum member ở cùng biểu thức.

## Đã sửa generic

- **Enum bare-member** (`elementenums.go decodeEnumMembers`): enum
  không member nào mang literal (stock `ItemIDType`, project protocol
  enums) mặc định carrier `int` và valid như V1
  `carrier.EnumCarrierKind`. Editor-origin chỉ bind member từ decl
  khi decl mang literal (declared-value editor enums); member trần
  của editor chỉ qua snapshot join. Hiệu quả census: PVZ 230→182,
  fish-it 314→164.
- **Pattern F hoàn thiện** (`assign.go CompatibleValue`): mọi write-site
  (assign/return/init/tuple/collection/call/graph-field) qua một cổng
  duy nhất với `CastValue` form; xoá `Assignable`/`GraphFieldWriteOK`/
  `callArgumentAssignable` exported. Ma trận nil probe trực tiếp trên
  stock OB56 `fccompile.exe`: var/assign nil vào được
  string/object/Type/Color/List/Map/entity, bị reject ở
  int/float/bool/int64; `return nil` được mọi result type (nil bind
  theo expected). Census: PVZ 182→173, fish-it 164→160.

## Phase 8R Increment 0 baseline (2026-12-29, máy công ty)

Chạy với `CRAFTLAND_PROJECTS_ROOT='D:\Craftland Projects'` — cả 6 project
đều có `Temp/UGCLanguage/editorGen` trên đĩa tại máy này (diag của chúng
là gap ứng viên thật, không phải cascade môi trường như máy nhà):

| Project | Files | Diags | Bundle |
|---|---|---|---|
| PlantsVsZombiesFCC | 330 | **0** | 331, deterministic |
| fish-it | 536 | **0** | 537, deterministic |
| DigAPet | 256 | **0** | 257, deterministic |
| LethalRun | 115 | **0** | 116, deterministic |
| plantsvspet | 118 | **0** | 119, deterministic |
| StealAPet-…-build | 319 | **0** | 320, deterministic |

PVZ 330 file (không phải 329 như runbook): +1 file mới
`Assets/Scripts/Systems/Debug/Server_DebugBenchmark.fcg` — nguồn của
3 diag ngữ nghĩa cuối (đã xử lý ở increment này). Plantsvspet 489 diag
ban đầu không phải snapshot stale: editorGen có thật và khớp; toàn bộ
là gap ứng viên (xem các fix generic bên dưới).

Lưu ý vận hành (phát sinh lúc đóng increment): fish-it được cập nhật
cây nguồn (525→536 files) và rebuild editorGen hai lần trong phiên —
bản rebuild trung gian thiếu symbol mới (`NotifyKind` enum) khiến
census vọt lên 917 diag toàn `unresolved_name` (môi trường, không phải
gap ứng viên); rebuild hoàn chỉnh xong census về 0/537. Trước khi kết
luận diag là gap ứng viên, luôn kiểm tra symbol có trong
`EditorGenLib.fcc`/`EditorGenSymbol.json` hiện tại hay không.

### Generic fixes của Increment 0 (mỗi fix một chủ sở hữu, fixture đỏ trước)

- **Same-mirror builtin identity** (`sema/assign.go sameMirrorNamed`,
  wired vào `assignable` + `cast.go sameOrNominal`): tên builtin khác
  nhau nhưng cùng mirror ID là một type (stock deprecated aliases).
  Bằng chứng: `BuiltinSymbol.json` CustomUIWidgetID=CustomHudWidgetID=325,
  DefaultUIType=PlayerUISwitchType=247, ThreeStatusSwitch=
  CommonUISwitchValue=268; probe tươi I0P2/I0P4 accept cả hai chiều.
  V1 arm `sameBuiltinType` đã bị bỏ khi chuyển sang SymbolID — khôi phục
  qua bảng `wireIDs` đã join (chỉ origin khớp, type/enum space không chéo).
  Đóng toàn bộ `call_none` của digapet/lethalrun/stealapet.
- **Number/BigFloat matrix** (`strictIDPair` + Number arm trong
  `assignable`): stock probe I0P3 — `Number` nhận int/int64/float/
  BigFloat/Number (kể cả làm call arg), `BigFloat` nhận `Number` ngoài
  container; chiều ngược (Number→int/float/int64, BigFloat→float) reject.
- **BigFloat literal rounding** (`wire/varvalue.go`): stock làm tròn mọi
  literal xuống 18 chữ số thập phân có nghĩa (probe I0P6/I0P7 giải mã
  trực tiếp từ output stock: `12345678901234567890 → 123456789012345679e2`,
  pi → `314159265358979324e-17`, `0.1 → 1e-1`). V1 `ParseUint` exact
  tràn uint64 — thay bằng rounding trên chuỗi thập phân.
- **Validate derived table** (`validate.Options.DerivedIDs` + ratchet
  5→6 ở archguard): func-class derived ID chỉ xuất hiện trong caller
  ReturnType, stock không khai báo assembly entry nào cho chúng (probe
  I0P8 giải mã blob: không section declaration) — session inject bảng
  derived của allocator, đúng hình V1 `generation.Context`. Bảng riêng
  ngoài `types` để generic ID đã khai báo trong assembly không conflict tên.
- **Editor part-import member** (`member-editor-part-import` trong bảng
  member + `ResolvePartImportGraph`): `RT.Speed`/`AnimRes.X` qua
  part-import alias tới editor declare graph. Trước đây rule này chỉ có
  trong comment. V1 `bindEditorGraphField`.
- **Postfix graph precedence** (`resolvePostfixArg`): `expr<Arg>` thử
  graph alias/same-module graph trước `resolveType` — nếu không, prelude
  component trùng tên (builtin `Bag` trong Collection.fcc) thắng và mọi
  `thisEntity<Bag>.…` của plantsvspet đều unresolved. Probe I0P9: stock
  accept postfix, bác `entity<Bag>` ở type-position (Decl) — precedence
  chỉ áp ở postfix, type-position giữ nguyên thứ tự cũ.
- **Comparator path canonicalization** (`parity.canonicalPathString` +
  manifest `pathOf`): `Graph.ID` (base64 đường dẫn), `FuncCaller.ID`
  (position strings) và script IDs ngoài inventory được fold về
  `normalizePath` key — trước đây field-diff thật đầu tiên toàn nhiễu
  502 graph diffs chỉ vì spelling đường dẫn tuyệt đối/tương đối.

### Field-diff vs stock — mốc fish-it (Increment 0)

Stock chạy tại project root thật (copy tạm `EditorGenSymbol.json` vào
root rồi xóa). Số đo đầu (cây 525 files): stock tự bác đúng 1 lỗi
`Error_PropInitNotConst` (`Vector2{208 * 2, 286 * 2}`) nhưng vẫn xuất
đủ bundle — candidate chấp nhận form này (permissiveness delta). Sau
khi cây fish-it được cập nhật (536 files), đo lại: **stock build sạch
exit 0** (lỗi trên không còn trong cây mới), output 537 files.

`TestRealProjectStockCompare` (sau canonicalization fix, cây 536 files):
stock=537 candidate=537 files; **assemblies=22, graphs=500,
manifest=462**. Các cụm diff còn lại là diff thật, thuộc phạm vi
Phase 8R increment 2/3 (không sửa trong Increment 0):

- Event ID allocation/binding: candidate render `#3000` thay vì
  `event:<Name>` (bảng bindings candidate không bind được event ID
  tự cấp; thứ tự CustomEventData trong assemblies cũng khác — increment 2).
- Position column lệch 1 ở một số caller ID (`:27:9` stock vs `:27:10`
  candidate) — semantics cột cần probe (increment 3).
- Assembly generic registration thừa/sai chỗ (`UgcType` Declare=16 xuất
  hiện ở nơi stock không có; `GenericsID` mang struct ID thay vì family
  tag `#1`) và tuple declare gating (`Declare=64 type:RodTuple` vs
  `struct:List<3>`) — decl-kind handlers (increment 3).
- Manifest: `Scripts` còn blob-ID chưa fold hết ở một số row và
  `$elementEnum` candidate rỗng so với stock — facts/manifest (increment 2/3).

### Stock probes của Increment 0 (fixtures trong lab/stock-oracle/fixtures)

Chạy tươi bằng stock `fccompile.exe` OB56 (release + ob56ext cùng sha),
editor pin PVZ, đúng pattern `lab/stock-oracle/run.sh`. Kết quả từng
probe đã chốt thành Go test cùng commit:

| Probe | Kết quả stock | Chốt trong code |
|---|---|---|
| I0P1_sibling_define_reject | reject ngay khai báo chuỗi nominal project (`IdentifierUndefined` từng define) | ghi nhận cho truth-table increment 2; candidate hiện vẫn walk project nominal parents — divergence cần probe lại khi làm ID resolution |
| I0P2_enum_mirror_alias | accept cả hai chiều (247) | `TestAssignableSameMirrorBuiltin` |
| I0P3_number_bigfloat_accept | accept (8 ô) | `TestAssignableMatrix` |
| I0P3_number_bigfloat_reject | reject `Error_AssignmentTypeNotMatch` (4 ô) | `TestAssignableMatrix` |
| I0P4_range_widget | accept (325) | `TestAssignableSameMirrorBuiltin` |
| I0P6_bigfloat_literals | accept; mantissa làm tròn 18 số | `wire_test.go` BigFloat table |
| I0P7_bigfloat_rounding | accept; `0.1→1e-1`, pi→18 số | `wire_test.go` BigFloat table |
| I0P8_derived_sig | accept; không có declaration nào cho derived func-class trong blob | `TestDerivedIDOptionResolvesFuncClassReturnType` |
| I0P9_postfix_alias_graph | accept postfix; (bản có thêm Decl `entity<Bag>` bị bác `Error_TypeUndefined` ở type-position) | `TestCheckerEntityAliasGraphPrecedence` |

Lưu ý hạ tầng: `lab/stock-oracle/gen_seeds.py` hiện tham chiếu
`compiler/testdata/corpus` không còn tồn tại nên không chạy được trên
cây hiện tại (rot có từ trước Increment 0); entries I0P* trong
`seeds.json` được append đúng schema/hash của generator, và matrix
expected sẽ regenerate khi chạy lại `run.sh` sau khi sửa generator.

## Phase 8R Increment 4 — literal-once (2026-12-29)

Probe tươi bằng stock `fccompile.exe` OB56 (release, sha `dac143c…`,
như doctor) trên editor pin PVZ; 23 fixture `I4P1`–`I4P23` trong
`lab/stock-oracle/fixtures` (seeds.json 89→112, append đúng hash
generator), giá trị giải mã từ blob output stock bằng bộ giải mã
tạm trên `wire` (đã xóa sau khi dùng). Bảng sự thật đã chốt:

| Probe | Stock | Chốt trong code |
|---|---|---|
| I4P15 | `0123`→83, `0o123`→83, `0777`→511 (legacy-octal) | int parse = `ParseInt` base-0 (`ast.ParseLiteralValue`) |
| I4P1 | `08` bị grammar bác tại ký tự `8` | `I64OK=false` (không giá trị) |
| I4P2 | `0x10/0XFF/0b101/0o17/1_000` → 16/255/5/15/1000 | khớp base-0 + strip `_` |
| I4P3 | `1__000` bị bác | candidate còn chấp nhận (strip-all) — divergence ghi nhận, không thuộc Inc4 |
| I4P4/I4P5 | for-bound hex `0x0,0x10` và underscore `1_0,2_0`: accept, step synth +1 | **delta:** candidate cũ bác (base-10 ở `control.go`); typed value sửa đúng stock — test `TestIndexPlanFor` pin cả octal (`0123`=83) |
| I4P6 | int64-max → int: accept (boxed int64); 2^63 → int: reject `AssignmentTypeNotMatch` | `I64OK=false` → emit unsupported (reject cùng chiều) |
| I4P7 | >int64-max → int64: reject `UncompilableValue` | `I64OK=false` cùng chiều |
| I4P8 | float `1_0.5/.5/0x1.8p1/0123.5/1e3` → 10.5/0.5/3/123.5/1000 | `ParseFloat` gồm hex-float |
| I4P9/I4P18/I4P21 | hex-float, `0x10`, `0123` → BigFloat: reject `UncompilableValue` | **delta:** candidate cũ mã hoá `0123`→123 (sai giá trị); nay `DecOK=false` cho spelling prefixed/leading-zero |
| I4P22 | BigFloat `1_000`→1e3, `0`, `0123.5`→1235e-1, `00.5`→5e-1 | float leading-zero là decimal parts hợp lệ |
| I4P10 | color `#F00`→-16776961, `#F008`→-16777080, `#FF0000`→-16776961, `#FF000080`→-16777088 | khớp thuật toán expand cũ từng chút |
| I4P11 | `#FF` reject | `ColorOK=false` |
| I4P19 | `"x\ty"`→tab; raw `` `raw\n` `` → newline (stock giải escape cả raw); `"q\"z"`→`q"z` | **delta:** candidate cũ giữ backslash trong raw; đã gộp theo stock. Rg toàn bộ Assets 6 project: không raw string nào chứa backslash → cổng không đổi |
| I4P12/I4P16 | rune `'\n'`/`'A'` → int: stock reject `UncompilableValue` | candidate vẫn chấp nhận qua rune-decode — **divergence ghi nhận**, thuộc phân loại sema chứ không phải parse; không sửa trong Inc4 |
| I4P13 | `3i` → float: stock reject | `LitImag` không mang giá trị số (giữ hành vi cũ) |
| I4P14/I4P17/I4P20/I4P23 | enum đặt đầu `.fcg`/trong graph/import đều bị grammar bác tại chỗ khai báo — không harvest được sequential từ stock bằng fixture này | sequential giữ nguyên thuật toán cũ trên typed value; cổng thay thế: enum assemblies của fish-it trong field-diff (không đổi) |

Thiết kế đã land: `dialect.LiteralValue` + `dialect.Decimal` là
vocabulary dùng chung (ir cấm import ast); `frontend/ast.ParseLiteralValue`
là điểm parse duy nhất, parser gọi trong `litTok`/`basicLit`
(`Value` đặt `json:"-"` để AST goldens V3 đóng băng nguyên vẹn).
`ir.LiteralPayload{Text, Value}` (`ir.LiteralKind` bị xóa hẳn),
`sema.ValueForm.Literal` thay `LiteralText`, `ResolvedEnumItem`/
`EnumValueRefPayload` mang typed value (editor join build typed từ
`EditorEnumValue` tại join; decode JSON của toolchain vẫn Inc7).
`wire.VarValueBigFloat(dialect.Decimal)` chỉ encode + làm tròn 18
số (thuật toán Inc0 giữ nguyên). Đã xóa: `parseIntegerLiteral`
(sema), `parseIntLiteral/parseFloatLiteral/unquoteString/
decodeRuneLiteral/parseColorLiteral/litText` (emit), nhánh
encode-from-text của `zeroValue` (dead: mọi carrier có
`ZeroLiteral` đều có `ZeroKind` tường minh). `emit.literalNumber`
còn lại ở dạng đọc typed. Archguard: ratchet `dialect.LiteralValue`=12,
`dialect.Decimal`=3, `ast.LiteralExpr` 4→5, `ir.LiteralPayload` 3→2;
DAG nới `ast→dialect`, `wire→dialect`, `parser→dialect` kèm lý do.

Cổng thật của increment (đo lại 2026-12-29): `go test ./compiler/... -count=1`
với env 6 project: 18 package ok (thêm `frontend/ast` có
truth-table test mới), vet/gofmt sạch; census đủ 6 project 0 diag
deterministic (pvz 330/331, fishit 536/537, digapet 256/257,
lethalrun 115/116, plantsvspet 118/119, stealapet 319/320; ~28s);
field-diff fish-it vs stock `Temp/UGCLanguage/compiled`:
assemblies=23, graphs=500, manifest=462 — trùng khít baseline
Inc3-perf; bench `EmitPipeline` (100x) 0.550 ms/op so baseline đo
lại đầu phiên 0.573 ms/op (−4.0%, không regression).

## Phase 8R Increment 5 — carrier behavior một chỗ (2026-12-29)

Probe tươi bằng stock `fccompile.exe` OB56 (release, sha `dac143c…`,
như doctor) trên editor pin PVZ; 15 fixture `I5P1`–`I5P15` trong
`lab/stock-oracle/fixtures` (seeds.json 112→127, append đúng hash
generator), giá trị giải mã từ blob output stock bằng bộ giải mã tạm
trên `wire` (đã xóa sau khi dùng). Các ô cast/encode này trước Inc5
chưa có bằng chứng stock (chỉ có S009 `5 as int/bool` và assign-context
của I0P6/I0P7, I4P*). Bảng sự thật đã chốt:

| Probe | Stock | Chốt trong bảng Inc5 |
|---|---|---|
| I5P8, S009 | int→int64 boxed 5; `5 as int` IntValue 5 | giữ giá trị (`castActInt64Raw`/`castActIntRaw`); sema: cast-declared (int64 đi qua row keep) |
| I5P15 | `1.5 as float` giữ FloatValue 1.5 | **delta:** emit cũ đọc zero slot; nay special cell `LitFloat×Float = encodeTarget` |
| I5P1/I5P7 | int→float / float→int: zero slot | numeric default = zero (đã đúng từ trước) |
| I5P3 | float→int64: boxed zero (IsInt64 không Int64Value) | **delta:** emit cũ fallthrough mã hoá float 1.5; nay numeric default zero khớp verdict zero của sema (fallback row) |
| I5P6/I5P13/I5P14, S009 | int→string `""`, float→string `""`, int→bool false | **delta:** emit cũ fallthrough giá trị tự nhiên cho các target số-không-khớp; nay numeric default zero khi target có carrier row — khớp sema fallback verdict ở cả ba ô |
| I5P9/I5P12 | bool→int, string→int: zero | match-carrier default = zero (đã đúng từ trước) |
| I5P10 | int gán vào float (không cast): IntValue 5 | encode plan `LitInt×Float` giữ nguyên (không phải ô cast) |
| I5P11 | float gán vào int64: reject `AssignmentTypeNotMatch` | assignability không đổi trong Inc5; không có row nào mới |
| I5P2/I5P4 | **stock panic** (`CompileArgValue2VarValueData`: int32/float32 không phải BigFloatConstant, không output) | divergence ghi nhận, **không sửa**: candidate giữ zero slot (sema fallback + emit numeric zero). Stock không có wire output nên không có gì để pin ngoài crash |
| I5P5 | **stock reject** `Error_NotSupportFeature` (object làm cast target) | divergence ghi nhận, **không sửa**: candidate giữ zero (empty VarValue). Đổi sang reject là thay đổi ngữ nghĩa sema ngoài phạm vi table-ize của Inc5 |

Thiết kế đã land: bảng hành vi nằm ở đúng package chủ của câu hỏi —
emit sở hữu encode/zero/cast-literal-encode/enum-decode
(`emit/carrier_behavior.go`: `zeroWireByKind` theo `ZeroKind`,
`encodePlanTable`/`defaultEncodePlan`, `castLitSpecialTable`/
`castLitDefaultMode`/`litCarrierByKind`, `enumDecodeCarrierFamilies`/
`enumDecodeDefaultByKind`, `enumItemTargetByKind`,
`assemblyDefaultInt` cho ô int64-default của assembly — điểm thứ sáu
tìm thấy bằng grep audit, cùng họ literal); sema sở hữu literal-cast
match (`sema/cast_literal.go`: `litCastRows` ordered trên
`contract.Row`, body của outer rule `cast-literal` giữ nguyên ID).
dialect **không đổi một dòng** (facts đã đủ: `ZeroKind`/`BoxedInt64`/
`Numeric`/`PrimitiveLiteral`/`EnumLiteral`/`EnumStorage`; ratchet
`Carrier`=17 giữ nguyên). Toàn bộ switch cũ bị xóa trong cùng commit:
`encodeLiteral`/`zeroValue` (literal.go), `emitCastValue` arms +
`litCarrierOf` + nhánh carrier của `emitEnumRefValue` (value.go),
chọn `lt` + đọc row chết (assembly.go), if-chain của
`ruleCastLiteral` (cast.go). Dispatcher chỉ tra bảng.
`assign.go` không đụng: audit cho thấy phần literal của nó chỉ là
operand-shape (`scalarCarrierOf` ở strict-pair matrix, đất của
Inc6) — không có cặp literal-cast bị quyết lại ở đó.

Archguard mới `TestCarrierBehaviorSingleOwner`
(`carrier_dispatch_test.go`): cấm switch-case/`==` trực tiếp trên
`dialect.Builtin*`/`Zero*` trong emit+sema ngoài bảng allowlist kèm
lý do từng file/hàm (bảng Inc5; vocabulary helpers
`carrierOf`/`typeNameOf`/`valueOf`/`isEntityType`…; các chủ tương lai
Inc6 operators/vector, assignability matrix, `castRules` rows,
storageRules). Test ép cả hai chiều: vi phạm mới đỏ, entry allowlist
không còn trỏ tới hàm thật cũng đỏ. Ratchet mới: `emit.encodeKey`=2,
`emit.castLitKey`=2, `sema.litCastCtx`=3. Ghi nhận nợ classification
còn trùng: `sema/check.go literalCarrier` (ast kind→carrier, dùng cho
typing nút literal) chưa gộp với `litCarrierByKind` phía emit —
khác vocabulary đầu vào (ast.LiteralKind vs dialect.LiteralKind),
ngoài phạm vi Inc5.

LOC prod non-test: 27427 → 27689 (**+262**). Lý do văn bản (vượt
ngưỡng +150): các switch cũ là code rất gọn (~190 dòng bị xóa ở
literal/value/assembly/cast) vì chúng giấu quyết định trong thân
hàm; Inc5 trả chi phí tường minh cho từng ô (hai file bảng mới 388
dòng gồm data + runner + provenance comment bắt buộc theo luật
rule-table) để máy kiểm được exhaustiveness và archguard khóa được
điểm quyết định. Đây là tăng trưởng một lần của cơ chế, không phải
thêm hành vi: số ô hành vi không đổi trừ ba delta probe-backed ở
trên (I5P3, I5P15, numeric-default zero).

Cổng thật của increment (đo lại 2026-12-29): `go test ./compiler/... -count=1`
với env 6 project: 18 package ok (`frontend/ast` từ Inc4 giữ nguyên),
vet/gofmt sạch; census đủ 6 project 0 diag deterministic (pvz 330/331,
fishit 536/537, digapet 256/257, lethalrun 115/116, plantsvspet 118/119,
stealapet 319/320; ~31s); field-diff fish-it vs stock
`Temp/UGCLanguage/compiled`: assemblies=23, graphs=500, manifest=462 —
trùng khít baseline Inc4 trên cùng stock output. Bench `EmitPipeline`:
mốc tuyệt đối của Inc4 (0.550 ms/op, máy rảnh) không tái lập được trong
phiên này do tải máy dao động ±20% (cùng một cây đo lại cho biên
0.57–1.07 ms/op); đo A/B xen kẽ cùng máy với cây Inc4 (worktree tại
`1450dd7`, 200x): base median ~0.85 ms/op, Inc5 median ~0.84 ms/op —
không thấy hồi quy rõ ràng attributable cho bảng tra; ghi nhận đây là
giới hạn của proxy bench hiện tại (bench e2e cấp project thuộc Inc10).

## Phase 8R Increment 6 — operators thành ma trận dữ liệu (2026-12-29)

Probe tươi bằng stock `fccompile.exe` OB56 (release, sha `dac143c…`,
như doctor) trên editor pin PVZ; 60 fixture `I6P01`–`I6P60` trong
`lab/stock-oracle/fixtures` (seeds.json 127→187, append đúng hash
generator; enum đặt ở `Types.fcc` riêng + import `"./Types.fcc"` —
enum trong `.fcg` bị parser stock reject). Mỗi fixture một graph
biệt lập; candidate đối chiếu bằng session compile trên cả 60
fixture (test tạm, đã xóa). Kết quả: **57/60 ô khớp accept/reject**;
ba ô lệch stock giữ hành vi candidate làm divergence ghi nhận:

| Probe | Stock | Candidate (giữ nguyên) |
|---|---|---|
| I6P42 | Vector3/float **accept** (exit 0, blob chứa `Invoke Mul` — reciprocal scale) | `sema.operand_invalid` reject (vector ABI không có `/`) |
| I6P46 | `float += int64` **reject** `Error_AssignmentTypeNotMatch` (expected float, actual int64) | accept (compound promotion về float) |
| I6P55 | compound trên vector local (`+=` và `*=` tách riêng đều reject) `Error_NonNumericForArithmetic` ở tầng typing | reject ở tầng emit setter-mode (`assignmentMode`: Vector3 carrier Numeric=false → `emit.unsupported`) — cùng verdict reject, khác lớp |

Các ô khớp đáng chú ý đã chốt vào bảng: `!` không giới hạn operand
kể cả nil/vector/string/int64 (I6P09–I6P12); `±` exact
int/float/Number/BigFloat, reject int64/string/vector/enum;
`~` int-only; promotion BigFloat>float>Number>int64(compound)>int
và `%` cấm BigFloat; int64 plain reject mọi partner; string concat
either-side kể cả string-enum+string (I6P24) và quirk fallthrough
Vector3+string (I6P44); bitwise/shift exact int; equality any-pair
kể cả nil==nil; ordering nil accept, string/bool/vector/string-enum
reject, int-enum + int64/BigFloat accept; logical exact bool;
vector scale hai chiều + same-carrier `±` accept, mismatch/
vector+int/vector*vector/Quaternion reject; compound int64 (local
+ indexed) accept, string local/indexed `+=` accept, map indexed
accept, Number+=int64/BigFloat accept, int+=BigFloat reject (kết
quả BigFloat không vừa int), bitwise compound int-only, bool
compound reject, BigFloat `%=` reject, axis compound accept.

Thiết kế đã land: sema sở hữu typing matrix
(`sema/operator_matrix.go`: bảng `binaryOpFamily` op→family,
`arithRank` promotion, `classifyOpnd` phân lớp operand, 7 binary
rows + 3 unary rows trên `contract.Row` với rule ID `op-*`;
`vectorBinaryTry` là thân row `op-vector-abi` — hàm
`VectorBinaryResult` bị xóa, không caller ngoài);
`compoundWantOK` nuốt gate compound của graph-field từ
`assign.go` (verdict giữ nguyên từng chữ, kể cả việc gate reject
string-want `+=` trong khi plain `BinaryResultMode` concat);
`sema/operators.go` chỉ còn dispatcher classify+`RunOrdered`.
Emit sở hữu wire matrix trong `emit/operators.go`: `operatorTable`
giữ nguyên dạng data, thêm `assignBaseTable`/`assignTokenTable`/
`vectorOpTokenTable`/`unaryOpTable` (thay 4 switch cũ) và predicate
chủ duy nhất `compoundIsStringAdd`/`isCompoundAssignOp` dùng ở
`assignmentMode` + 5 điểm rewrite string-`+=` trong
`emit/assign.go`. `emitBinaryValues` giữ nguyên logic shape
(vector intrinsic hai chiều scale, param order bitwise) — chỉ
thay nguồn tra cứu. Không đổi public API nào trừ
`sema.VectorBinaryResult` (đã xóa cùng commit, không dual-path).
Nợ `sema/check.go literalCarrier` chưa đụng: nó map ast-literal-kind
→ carrier cho typing nút literal, không nằm trên đường operator.

Archguard mới `TestOperatorMatrixSingleOwner`
(`operator_dispatch_test.go`): cấm switch-case/`==` trực tiếp trên
`ast.Op*`/`ir.Op*`/`ir.AssignOp*` trong sema+emit+lower ngoài bảng
allowlist kèm lý do (hai file matrix; `lower` map* vocabulary
translation + `stmt` shape check; var tables của vector.go).
Đã kiểm chứng đỏ bằng cách chèn tạm một switch vào dispatcher
rồi gỡ. Allowlist carrier của Inc5 thu hẹp cùng commit:
entry `sema/operators.go` bị xóa (dispatcher sạch), wildcard
`sema/vector.go`/`sema/assign.go` thành từng hàm có lý do.
Ratchet mới: `sema.opndClass`=5, `sema.binOpCtx`=8,
`sema.unOpCtx`=3, `sema.arithRankRow`=2, `emit.assignBaseRow`=2,
`emit.assignTokenRow`=2, `emit.vectorOpTokenRow`=2,
`emit.unaryOpRow`=2. Provenance test mở rộng cho
`binaryOpRows`/`unaryOpRows`.

LOC prod non-test: 27690 → 27586 (**−104**, cùng lệnh
`git ls-files 'compiler/**/*.go'` trừ `_test.go` đo trước/sau
trong phiên; mốc Inc5 ghi 27689). Đây là increment đầu tiên của
8R giảm LOC: bảng family/rank thay hai tầng switch lồng nhau của
sema, và các switch token/base của emit vốn đã gần dạng bảng —
chi phí data nhỏ hơn code điều khiển bị xóa.

Cổng thật của increment (đo lại 2026-12-29): `go test ./compiler/... -count=1`
với env 6 project: 18 package ok, vet/gofmt sạch; census đủ 6
project 0 diag deterministic (pvz 330/331, fishit 536/537,
digapet 256/257, lethalrun 115/116, plantsvspet 118/119,
stealapet 319/320); field-diff fish-it vs stock
`Temp/UGCLanguage/compiled`: assemblies=23, graphs=500,
manifest=462 — trùng khít baseline Inc5 trên cùng stock output.
Bench `EmitPipeline` A/B xen kẽ cùng máy với cây Inc5 (worktree
`4baa568`, 200x, 7 vòng): median Inc6 ~0.872 ms/op, Inc5 ~0.894
ms/op (−2.5%, trong biên dao động ±30% của cùng một cây dưới tải
hiện tại) — không hồi quy rõ ràng attributable cho bảng tra.

## Phase 8R Increment 7 — hết stringly + JSON-once ở các biên (2026-12-29)

Validate: `spaceHandlers` đăng ký theo `wire.Field` (`UgcType_ID`/
`EnumType_TypeID`/`CustomEvent_ID`/`CustomAPI_ID`), init assert
`wire.IDSpaceOf(field) == space` — schema đổi phân loại là panic
lúc load, không lặng lẽ vào sai bảng. Toàn bộ symbol tables
(types/enums/events/apis/components/props/aliases/pins/derived/
editor*) key bằng `dialect.ID`; `Options.AllocatedEnums`/
`DerivedIDs` cũng typed. Chuyển đổi `Uint64()`/`IDFromUint64()`
chỉ ở biên wire (đọc assembly/graph varint, `packedIDs`) và biên
JSON manifest. `resolvesEvent` nhận diện sentinel bằng
`IsReturnSentinel()` + `id < 0` (stock âm luôn resolve, giữ hành vi
cũ `int64(id) < 0`). Manifest rows giữ `[]uint64` (artifact JSON).

Roles: `session/roles.go` không còn so `Name == "EventID"/"PropID"`;
tên param qua `dialect.CarrierByName` (biên name→identity duy nhất
theo luật AGENTS), dispatch so handle typed. Validate dispatch
role bằng hằng `assembly.SpaceEvent`/`SpaceProp` thay chuỗi trần.

Toolchain ID: mirror mọi map ID + `MirrorComponent/MirrorProp.ID` +
accessor `TypeID/EnumID/UniqueAPI` sang `dialect.ID` (sentinel
ambiguous-enum 0 giữ hành vi quan sát được, comment rõ). Editor doc:
`Components`/`Props` từ `uint64` trần sang `dialect.ID` — ID âm
trong JSON không còn làm fail cả snapshot (fixture đỏ
`TestEditorSnapshotNegativeComponentIDs` với component −174009 /
prop −174010). `EditorSnapshot` + bảng liên quan key typed;
`UIDSeed` giữ `uint64` (seed, không phải ID).

Enum typed tại decode edge: `EditorEnumValue.UnmarshalJSON`
decode một lần (string→`Str`, integer→`Integer`, còn lại
`Has=false` rồi item bị drop — đúng tập shape đường hand-parse cũ
bỏ). Mirror bỏ giữ literal text: `EnumItems`/`EnumItemsByFile`
thành map `EditorEnumValue`; xóa `decodeEditorEnumItem`. Digest
mirror giữ byte shape trước Inc7 cho item chuỗi (JSON-quoted) để
không đổi cache identity.

Fingerprint: `memberCollectionDesc{name, raw}` là nguồn duy nhất
tên section + accessor, thay switch tay trong `collection()` và
list chuỗi riêng; golden fingerprint không đổi một byte.

`sortedKeys`: xóa `validate.sortedKeys`, `validate.sortedStringKeys`,
`parity.sortedKeys2`; mọi nơi dùng `contract.SortedKeys`. Cạnh DAG
`parity → contract` (lá, chỉ SortedKeys) nới trong allowlist kèm
lý do; ratchet `toolchain.EditorEnumValue` 4→5 (+Has). Archguard
mới `TestStringlySurfacesBanned` (`stringly_surface_test.go`): AST
scan cấm sorter tự chế ngoài contract, `declare(<string>)` trong
validate, và so tên `"EventID"`/`"PropID"` bằng chuỗi ở mọi package
— đã kiểm chứng đỏ bằng mutation tạm (file probe so chuỗi) rồi gỡ,
xanh lại sau khi gỡ.

Divergence: không có thay đổi ngữ nghĩa quan sát được. Hai điểm
cần nêu: (1) mirror digest của item chuỗi giữ dạng JSON-quoted như
trước (chủ đích, xem trên) thay vì unquoted; (2) `EnumItems` của
mirror đổi kiểu giá trị từ `string` sang `EditorEnumValue` — API
breaking có chủ đích trong cùng commit, consumer duy nhất là
toolchain digest/test (sema không đọc EnumItems của mirror).

LOC prod non-test: 27971 → 28060 (**+89**, cùng lệnh
`git ls-files 'compiler/**/*.go'` trừ `_test.go`): chi phí của
bảng space handler + `UnmarshalJSON` + descriptor table lớn hơn
phần xóa (2 sorter, hand-parse, switch fingerprint).

Cổng thật của increment (đo lại 2026-12-29): `go test
./compiler/... -count=1` với env 6 project: 18 package ok,
vet/gofmt sạch; census đủ 6 project 0 diag deterministic (pvz
330/331, fishit 536/537, digapet 256/257, lethalrun 115/116,
plantsvspet 118/119, stealapet 319/320); field-diff fish-it vs
stock `Temp/UGCLanguage/compiled` (`CRAFTLAND_STOCK_OUT_FISHIT`):
assemblies=23, graphs=500, manifest=462 — trùng khít baseline
Inc6 trên cùng stock output. Bench `EmitPipeline` A/B xen kẽ cùng
máy với cây Inc6 (worktree `c9d04e2`, 200x, 7 vòng): median Inc7
~0.773 ms/op, Inc6 ~0.825 ms/op (−6.3%, trong biên dao động tải;
bench này chỉ đi qua emit nên kỳ vọng trung tính) — không hồi quy.

## Phase 8R Increment 8 — vocabulary + sealed payloads (2026-12-29)

Thuần thay đổi tầng kiểu (không đổi ngữ nghĩa quan sát được):

- Enum dùng chung về `dialect/vocab.go`: `HeaderKind` (+`AllHeaderKinds` giữ tên,
  không đổi thành `DeclKind` như dự thảo), `BinaryOp`, `UnaryOp` (const đổi tên
  `UnaryPos/Neg/Not/BitNot` trong dialect vì `OpNot` đã là opcode handle),
  `AssignOp` (+`Binary()` chuyển về dialect), `GenericFamily`, `AliasOp`.
  `frontend/ast` và `ir` chỉ còn alias re-export; xóa mirror enum, `dialectKindOf`
  ở parser, `familyName`. Archguard mới `TestVocabularySingleOwner` cấm định nghĩa
  lại các enum này ngoài `vocab.go` (đã xanh ngay lần chạy đầu — các alias dùng
  selector type nên không bị tính là định nghĩa).
- `dialect.LiteralValue` sealed: envelope `{Kind, Lit}` + 8 payload theo kind +
  accessor (`Int64`/`Float64`/`DecimalOf`/`StrVal`/`RuneVal`/`BoolVal`/`ColorVal`)
  + constructor cho literal tổng hợp (`IntLiteralOf`/`StringLiteralOf`).
  `ParseLiteralValue` vẫn là điểm parse duy nhất; mọi consumer
  (cast_literal, control, elementenums, editor_join, emit encode/enum-decode,
  assembly enum sequencing) chuyển sang accessor.
- `ir.TypeRef` một nguồn sự thật (6 field): xóa `SymbolID`/`HasSymbol`/`Name` trên
  envelope; named identity ở `NamedTypePayload{Symbol, Name}`; wire identity chỉ
  còn `IDs`. `ir.HeaderDecl` thêm `Symbol sema.SymbolID` (9 field) lower stamp qua
  `markHeader`; emit xóa `numToSym`/`symbolOf`/`symByID`/`tupleSyms` — tuple
  detection đọc payload, enum-assembly/layout đọc `h.Symbol` trực tiếp. Thuật toán
  lexer/parser giữ nguyên; AST goldens không đổi một byte (alias giữ JSON shape).
- `sema/check.go` 941→755: header rows chuyển nguyên vẹn sang `check_header.go`.

Cổng thật: `go test ./compiler/... -count=1` 18 package ok, vet/gofmt sạch;
census đủ 6 project 0 diag deterministic (pvz 330/331, fishit 536/537, digapet
256/257, lethalrun 115/116, plantsvspet 118/119, stealapet 319/320);
field-diff fish-it trên cùng stock output với mốc đo lại Inc0
(`fishit-real2`, cây 536 files): assemblies=22, graphs=500, manifest=462 —
trùng mốc Inc0 đo lại trên output này (Inc7 ghi 23 trên thư mục stock đã
regenerate); bench `EmitPipeline` các lần đo đơn lẻ 0.84–1.01 ms/op,
allocs/op hằng định 5691 (độ dao động tải máy ±20% như đã ghi ở Inc5/6).

## Phase 8R Increment 9 (2026-12-29, hai commit)

9a (`26175ad`): keyed dispatch dùng chung + generics nội bộ + operators array +
exhaustiveness scans. `contract.KeyedTable` thay 3 wrapper header tự chế và bảng
collect thứ tư; classifier duy nhất `ast.DeclKindOf`. `EmitAssemblies` tự collect
generics từ TypeRefs đã stamp (`collectHeaderGenerics`): entry points giữ đúng thứ
tự encounter cũ (fields của tuple/component rồi event params, theo thứ tự header);
`PreRegisterGenerics`, `genericCollectRows`, `Deps.Generics` và lời gọi riêng ở
session bị xóa. Operators phía emit chuyển sang mảng index theo enum dày đặc;
`assignBaseTable` bị xóa nhờ `dialect.AssignOp.Binary()` (Inc8 đã đặt method này
về dialect). Archguard: `TestEmitKindDispatchExhaustiveness` (case labels của emit
so với `ir.AllStmtKinds`/`AllExprKinds`, Ref kinds theo selector presence vì một
số kind đi đường Validate-guarded if thay vì case) và
`TestFactsPayloadDispatchExhaustiveness` (mọi stmt/expr/header payload phải có
case trong facts walker). Ratchet bị xóa cho 9 struct wrapper đã chết; `emit.Deps`
7→6.

9b: carrier func-tables + cast stamp + identity oracle. Encode và enum-decode
chứa hàm trực tiếp (xóa `encodePlan`/`enumDecodeAction` và hai vòng switch gián
tiếp). Cast matrix một chủ ở sema: `Registry.litCastAction` suy ra từ
`CastResult` (kể cả nhánh overflow int64 → zero slot và nil form → zero slot),
checker stamp vào `Resolved.LitCast`, lower chép vào `ir.CastPayload.LitAction`,
emit chỉ thực thi bốn action — `castLitSpecialTable`/`castLitDefaultMode`/
`litCarrierByKind` phía emit bị xóa. Pin bằng `TestLitCastAction` (sema, gồm cả
ô overflow và nil form) và giữ nguyên các ô I5P* ở emit value tests.
Identity theo tầng purity đã chốt: Registry giữ allocator + mirror
(`AttachAllocator`, ratchet 11→12) và expose oracle methods (`APIID`,
`EventIDByName`, `DerivedByID`, `IDFor`, `StableID`, `PropBinding` không tham số
allocator); `emit.Deps` còn `Reg` + hai seam spelling + hai bool editor;
DAG của emit bỏ cạnh `alloc` và `toolchain`; archguard
`TestEmitIdentityOracleOnly` cấm selector bảng mirror trong emit. `DeriveFacts`
tự gắn allocator vào registry khi caller chưa gắn (giữ hợp đồng cũ của API).
Ratchet mới: `contract.KeyedRow`=2, `contract.KeyedTable`=2, `ir.CastPayload`
2→4, `sema.Resolved` 7→9.

Cổng thật: `go test ./compiler/... -count=1` 18 package ok, vet/gofmt sạch;
census đủ 6 project 0 diag deterministic ở lần đo cuối (pvz **331**/332 —
cây PVZ thêm thư mục Compensation untracked trong phiên, đạt sạch sau khi
file ổn định; fishit 536/537, digapet 256/257, lethalrun 115/116,
plantsvspet 118/119, stealapet 319/320); field-diff fish-it trên cùng stock
output `fishit-real2`: assemblies=22, graphs=500, manifest=462 — không hồi
quy; bench `EmitPipeline` A/B xen kẽ cùng máy với cây inc9a
(worktree `26175ad`, 3 vòng 200ms): median inc9b ~0.912 ms/op vs inc9a
~0.909 ms/op (+0.3%, trong nhiễu tải) — không hồi quy.

## Phase 8R Increment 10 (2026-12-29) — đóng 8R

10a (`41fc25f`, cơ học thuần): băm file god theo domain — `sema/check.go`
760 → `check.go` (walker/registry entry) + `check_result.go` (Resolved/
CheckResult types) + `check_scope.go` (locals/scopes/output buffer) +
`check_graph.go` (graph/field/func/listener + signatures) + `check_type.go`
(resolveType/valueOf/literal carrier/platform điểm nối; `check_header.go`
từ Inc8 giữ nguyên); `sema/assign.go` 635 → cổng tương thích ở file gốc +
`assign_core.go` (assignable/alias/func-signature) + `assign_matrix.go`
(strictIDPair/sameMirrorNamed/nominal) + `assign_nil.go` (NilAssignable/
entity views); `assembly/dependency.go` 638 → `manifest.go` (shapes +
BuildManifest) + `index.go` (SymbolNumbers/BindingNames/BuildIndex/
ValidateRows) + `graphrow.go` (GraphRow); `validate/resolve.go` 525 →
`tables.go` (symbolTables + space handlers) + `load.go` (loadAssemblies/
merge/aliases) + `resolve.go` (predicates) + `wirewalk.go`
(decodeBlob/checkUnknown/walkCallers); `emit/assembly.go` generics tách
sang `generics.go`; `toolchain/editor.go` → `fingerprint.go` (rename thuần,
fingerprint là domain duy nhất của file). `frontend/lexer.go` **không
tách** (một scanner state machine dùng chung `Lexer`; tách theo nhóm hàm
chỉ thêm file). Không hàm nào đổi thân; cổng sau mỗi nhóm tách là test
của package liên quan.

10b (`785d962`): sửa lab SOT + schema gate + bench e2e.
- `gen_seeds.py`: đường dẫn corpus/fixtures trỏ lại layout
  `corpus_v1/frontend-lexer-parser/`; `LAB_REF` bổ sung đủ I4P1–I4P23;
  fail-fast khi thiếu assets dir hoặc thiếu grammarRef (không còn
  fallback `GRAMMAR §13` im lặng cho lab fixtures); output ghi LF.
  Tái sinh ra đúng 187 seeds như bản kê tay cũ (0 added/removed;
  143 entries đổi chỉ ở assetsDir/run/editorGenKind/grammarRef).
- `run.sh` + `extract_catalog.py`: bỏ đường dẫn ext 1.12.0 đã biến mất —
  discovery theo thứ tự env `FC_1140_EXE` → LocalAppData release →
  ext 1.12.1; fail-fast khi không tìm thấy binary. Catalog tái sinh:
  94 error codes + 6 warnings **không đổi một entry nào**, chỉ pins đổi
  (stock `dac143c3…`, editor pin PVZ hiện tại); `pins.json` khớp catalog.
- Tái sinh toàn bộ: matrix 187 rows (exit 0×104, exit 1×80, exit 2×3 —
  hai panic BigFloat-cast của stock I5P2/I5P4 và panic enum-assembly
  v1invalid đã biết từ trước); so với matrix cũ 80 rows: **0 thay đổi
  ngữ nghĩa** trên mọi field ổn định (exit/codes/spans/fileCount/
  manifestPaths/messages). `expected/<case>/out/` materialize cho đủ
  187 case; tên blob gốc mã hóa đường dẫn tuyệt đối của work dir và
  vượt giới hạn 260 ký tự của Windows khi commit (158/414 files) nên
  bản đóng băng dùng surrogate ngắn (`g0`, `a0.fccb`…) với manifest keys
  remap theo, nội dung byte-identical. Một seed setup-fail thật duy
  nhất: `I4P20_enum_fcc` (import `Graph.fcc` không có trên đĩa theo
  cách stock resolve — fixture giữ nguyên để cổng bắt được nó).
- Schema gate: `parity.UnknownFields` dùng chung; test luôn-chạy
  `TestStockOracleSchemaCoverage` quét mọi seed output, đối chiếu
  số file với `fileCount` trong matrix (thư mục rỗng chỉ hợp lệ khi
  fileCount=0), assert không unknown field nào — kết quả lần đo đầu:
  187/187 claimed. `TestRealProjectStockCompare` hard-fail khi stock
  output của project thật chứa schema gap (0 gaps trên fish-it).
- Bench: `BenchmarkCompile` hermetic trong session (fake generation +
  96 graph file in-memory qua toàn bộ pipeline, setup ngoài timer):
  các lần đo 300ms cho 14.08–14.64 ms/op, ~10.0 MB/op,
  121384 allocs/op — mốc chính thức **~14.1 ms/op** cho cổng >5%
  từ nay; `EmitPipeline` các lần đo đơn lẻ 200ms: 0.87–1.11 ms/op,
  allocs hằng định 5692 (dao động tải như đã ghi).

Cổng đóng 8R: `go test ./compiler/... -count=1` 18 package ok,
vet/gofmt sạch; census đủ 6 project 0 diag deterministic (pvz
332/333 — cây tiếp tục được sửa trong phiên; fishit 536/537, digapet
256/257, lethalrun 115/116, plantsvspet 118/119, stealapet 319/320);
field-diff fish-it trên cùng stock output `fishit-real2`:
assemblies=22, graphs=500, manifest=462 — không hồi quy. Giảm các
con số diff là việc của Phase 8 cutover, không thuộc 8R.

Backlog sau 8R (không chặn đóng, ghi để không quên): (1) `sema`
`GenericTypePayload.Family` còn là `string` so với `"entity"` ở ~15
điểm và `alloc.DerivedType.Kind` còn là chuỗi `"List"/"Map"` với hai
switch theo chuỗi ở emit — đổi sang enum typed giữ nguyên giá trị
chuỗi (hash ID không đổi); (2) cắt phình `Source` trong
FEATURE-MATRIX về anchor ngắn theo luật AGENTS (lý do dài đã có
trong census/engram này); (3) stamp prop/event/API ID vào IR và bỏ
hẳn `Reg` oracle khỏi emit nếu còn muốn tầng purity cao nhất.

## Phase 8 Cutover C0 (2026-12-29) — baseline 6 project + phân cụm

Quyết định mở màn (user chốt 2026-12-29): đích đến là **equal modulo sổ
intentional-delta**; switch giữ `ob56-deltas` là intentional-delta
(không implement shape `$switch` trong cutover này); 5 project tham
khảo đứng yên, chỉ PVZ trôi theo nhịp dev của user nên số PVZ chỉ có
giá trị tại thời điểm đo. CI viết lại hiện đại ở commit `bcc67e6`:
hai lane (go nhanh trên Ubuntu gồm gofmt+vet+test cho compiler và
tools; verify đầy đủ trên Windows gồm asar build/test + `crafttool
verify --skip-format`), PR run cũ bị cancel khi có push mới (branch
push vẫn queue để giữ lịch sử kiểm chứng), `paths-ignore` cho vùng
docs/archived/corpus/.engram, timeout + `permissions: contents: read`.
Prettier rời cổng enforced vì `format:check` đang đỏ 55 file trên
vùng frozen/testdata không được reformat; giữ lệnh local
`crafttool verify` không `--skip-format` làm hygiene.

Harvest stock tươi cả 6 project: copy `Assets` sang temp, chạy stock
`dac143c3…` tại root của bản copy (stock resolve
`-s EditorGenSymbol.json` theo project root), `-e` trỏ editorGen thật
của từng project. Cả 6 exit 0. Field-diff đầu tiên đủ 6 project
(`TestRealProjectStockCompare`, `CRAFTLAND_STOCK_OUT_<KEY>` trỏ vào
các thư mục harvest):

| project | stock files | assemblies | graphs | manifest | missing cand/stock |
|---|---|---|---|---|---|
| pvz | 333 | 6 | 323 | 315 | 0/0 |
| fishit | 537 | 23 | 500 | 462 | 0/0 |
| digapet | 257 | 0 | 255 | 244 | 0/0 |
| lethalrun | 116 | 0 | 115 | 105 | 0/0 |
| plantsvspet | 119 | 1 | 117 | 112 | 0/0 |
| stealapet | 301 (cand 320) | 3 | 292 | 297 | 20/1 |

Phân cụm theo first-diff (một file tính một lần — bucket là
lower-bound của nguyên nhân, không cộng dồn được):

- **caller-position** (lớn nhất, ~920 file): `FuncCaller.ID` lệch vị
  trí, cả cột (`:27:9` stock vs `:27:10` candidate) lẫn dòng
  (stealapet HudDebug `:146:10` vs `:155:1…`) — semantics vị trí cần
  lab probe trước khi sửa.
- **vardef-abspath** (~480 file): `VarDef.ID` stock ghi đường dẫn
  tuyệt đối, candidate ghi display path; comparator chưa fold field
  này trong khi `Graph.ID`/`FuncCaller.ID`/`OriginalScriptPath` đã
  fold từ Inc0. Thuần nhiễu spelling — C1.
- **event binding** (~200 file): `Rule.EventType` stock tự cấp số
  (`#3008`, `#20`) phía này, candidate bind tên (`event:<Name>`)
  phía kia tuỳ điểm chạm — alpha-renaming chưa nối được; chạm
  backlog Inc10 (stamp event ID vào IR).
- **manifest scripts** (gần như toàn bộ manifest diffs): `Scripts[]`
  của stock lặp phần tử (cùng file nhiều lần), candidate không lặp —
  semantics danh sách cần inspect + probe.
- **$elementEnum**: candidate rỗng ở cả 6 project trong khi stock có
  giá trị — facts chưa nối vào manifest của real-project compile.
- **assembly**: generic `Declare=16` thừa phía candidate (pvz 5,
  fishit 5 + 1 `GenericsID`), thứ tự section
  CustomEventData/CustomEnumData, stealapet 3 "other".
- **stealapet orphan emission**: candidate emit thừa 20 file (18
  graphs `*Announcement*`/`EventMeteor*` + `RegistryEnums`/
  `RegistryEvents` .fccb) mà stock không emit, và thiếu 1 file stock
  có — rule phát file của stock cần probe riêng.

Thứ tự xử lý: C1 fold VarDef.ID (đo lường) → C2 caller-position probe
→ C3 manifest scripts + $elementEnum → C4 event binding → C5 assembly
generics/ordering → C6 orphan emission. Cổng mỗi increment: lab probe
tươi + fixture đỏ trước → sửa ở chủ sở hữu → full test/vet → census
không hồi quy ngoài bucket đích → ghi số trước/sau tại đây.

**C1 (fold `VarDef.ID`, thuần comparator):** `canonicalPathString`
thêm `wire.VarDef_ID` vào nhóm fold đường dẫn (cùng tiền lệ Inc0:
`Graph.ID`/`FuncCaller.ID`/`OriginalScriptPath`) + case pin trong
`TestPathStringCanonicalization`. Đo lại trên cùng stock outputs:
**graphs không giảm một file nào** (pvz 323, fishit 500, lethalrun
115) vì mọi graph đều còn diff caller-position phía sau VarDef
trong canonical text — bucket vardef-abspath biến mất khỏi phân
cụm, caller-position hấp thụ toàn bộ (pvz 163→303, fishit 273→435,
lethalrun 38→101 theo first-diff). C1 không sửa output nào; nó loại
một lớp nhiễu spelling để tiến độ C2 đo được thật, và khẳng định
fold an toàn vì `normalizePath` giữ hậu tố `:dòng:cột` — lệch vị
trí thật vẫn lộ.

**C2a (cột position 0-based, sửa compiler):** dump có cấu trúc
(test tạm trong session, đã xóa sau chẩn đoán) trên 5 graphs mẫu
của 3 project: số entries VarDef+FuncCaller bằng nhau từng file và
thứ tự walk giống hệt, mọi cặp trên cùng một token đều lệch cột
đúng 1 (kể cả `VarDef.ID`), dòng luôn khớp. Stock ghi cột 0-based
nơi lexer của ta ghi 1-based. Sửa tại một điểm duy nhất —
`emit.posString` (`emit.go`) trừ cột 1; mọi `FuncCaller.ID`,
`VarDef.ID` và declPos dạng chuỗi đều qua đây. 13 kỳ vọng trong
emit tests cập nhật theo span nguồn của từng fixture (giá trị thực
sau sửa khớp cột-1 của span đó trong mọi trường hợp).

Cùng dump đó phát hiện: **thứ tự `Graph.Variables` của stock không
xác định run-to-run** — chạy stock hai lần trên cùng cây lethalrun
cho hai thứ tự VarDef khác nhau (`_LastPlayed` đầu danh sách ở lần
1, đúng thứ tự khai báo ở lần 2), và mỗi lần là một rotation của
thứ tự khai báo: đúng mô hình Go map iteration với starting offset
ngẫu nhiên. Thứ tự Variables là tập hợp có khóa tên chứ không phải
dãy có thứ tự — comparator phải canonicalize (C2c); bắt chước thứ
tự ngẫu nhiên của stock là vô nghĩa và phá deterministic của ta.

Đo lại trên cùng stock outputs (full test 18 package ok, vet
sạch): graphs pvz 323→323, fishit 500→492, lethalrun 115→115.
caller-position theo first-diff sập xuống (pvz 303→81, fishit
435→89, lethalrun 101→45) chứng minh sửa đúng lớp; số graphs chưa
giảm vì mọi graph còn ít nhất một diff tiếp theo — bucket "other"
mới gồm hai lớp nhiễu đo lường còn lại: `VarValue.StringValue`
chứa position string chưa được fold (C2b) và thứ tự VarDef (C2c).

**C2b (fold `VarValue.StringValue`):** declPos trong FuncCaller
params cũng là position string qua `emit.posString` nhưng nằm ở
field `VarValue.StringValue` nên chưa được fold — cùng họ nhiễu
spelling với C1. `canonicalPathString` thêm field này (guard chứa
`Assets/` giữ nguyên) + case pin trong
`TestPathStringCanonicalization`. Đo lại trên cùng stock outputs:
graphs pvz 323→312, fishit 492→480, lethalrun 115→109. Phần còn
lại theo first-diff chủ yếu là thứ tự VarDef (C2c) và một số điểm
neo position còn lệch — đào tiếp sau C2c.

**C2c (canonicalize thứ tự VarDef):** `parity.writeMsg` sort
`Graph.Variables` theo (tên, ID đã fold) trước khi render (trên
bản sao; không mutate message đã decode) + test pin hoán vị
(`TestVarDefOrderCanonicalized`). Lý do đã chốt ở C2a: thứ tự
Variables của stock là Go-map iteration không xác định run-to-run
nên chỉ so sánh được như tập có khóa tên. Đo lại: graphs pvz
312→309, fishit 480→474, lethalrun 109→105; caller-position theo
first-diff sập tiếp (pvz 130→28, fishit 148→55, lethalrun 57→9)
và dồn vào bucket "other" — lớp diff ngữ nghĩa thật nằm sâu trong
thân graph (ReturnType của FuncCaller, thứ tự params, zero value),
đào tiếp ở C3 theo từng dạng.

**C3 (receiver return types — sema/lower/emit/parity):** cơ chế
lấy từ V1 (`runtimeEntity` intern + `BindStockReceiverTypes`,
archived `bind/project_calls.go`/`witnessbind.go`) và pin bằng
dump trên stock thật: stock intern một return ID cho mỗi receiver
kind toàn generation (`runtime:thisEntity` /
`runtime:globalEntity`), không khai báo trong assembly nào nên
bindings thuần không nối được. Bốn phần: sema thêm
`ReceiverReturnID` (intern, gated theo editor như V1) +
pre-intern trong symbol phase (`InternDerivedTypes` — bắt buộc vì
lower chạy sau freeze) + cờ `hasEditor` (ratchet Registry 12→13);
lower override stamp Return cho EntityRef exprs từ Ref payload;
emit `entityCaller` chép stamp và fallback qua Registry oracle
cho receiver tổng hợp ở `graphFieldReceiver`/
`graphCallReceiver` (không có node sema tương ứng); parity
`bindReceiverWitness` bind tên chuẩn hoá
`struct:runtime:<kind>` khi mọi witness caller cùng kind đồng
nhất một ID lớn hơn IDFloor, không bind khi bất đồng (đúng tinh
thần V1). Tests mới ở cả bốn tầng (sema intern + hit sau freeze,
emit stamp tay + nhánh tổng hợp, parity witness equal/ambiguous).
Dump chẩn đoán tạm (đã xóa): 0 presence mismatch trên 6 file mẫu
sau sửa; hai lỗi thứ tự đã bắt và sửa trong lúc làm: intern sau
freeze trượt (phải pre-intern ở symbol phase) và receiver tổng
hợp không có stamp (fallback qua oracle). Đo lại trên cùng stock
outputs (full test/vet/gofmt sạch): graphs pvz 309→306, fishit
474→456, lethalrun 105→100. Mẫu "other" còn lại xếp lớp theo
first-diff: VarValue.StringValue dạng base64-blobID chưa fold
(~335), ReturnType derived phía candidate chưa nối tên (~237),
zero Map/List (~88), cột lệch còn sót ở một dạng caller (~80) —
xử lý tiếp theo thứ tự đó.

**C4 (fold blob-ID base64 trong `VarValue.StringValue`):** các
StringValue mang blob ID là base64 của đường dẫn tuyệt đối (stock
chạy trên bản copy temp, candidate trên cây gốc) nên không fold
được bằng kiểm tra chứa `Assets/` trực tiếp. `canonicalPathString`
thử decode base64 cho field này: decode được và chứa Assets/ thì
normalize như `Graph.ID` (guard giữ nguyên cho chuỗi thường) +
case pin trong `TestPathStringCanonicalization`. Đo lại trên cùng
stock outputs (full test xanh): graphs pvz 306→235, fishit
456→431, lethalrun 100→71. Lớp nhiễu đo lường theo first-diff đã
hầu hết đóng; phần còn lại là diff ngữ nghĩa thật (ReturnType ở
caller thường, zero shape, cột sót) — đào tiếp theo mẫu bằng dump
có cấu trúc.

**C5 (entity return projection + derived witness):** dump quét
toàn cục lethalrun+PVZ phân loại ReturnType mismatch theo
presence/tên bind hai phía cho thấy hai lớp: kết quả
`entity<Entity>`/`entity<Global>` mang receiver ID (stock intern
một ID mỗi kind cho mọi caller trả entity gốc, không chỉ chính
biểu thức receiver) trong khi candidate ghi storage projection
của component; và `entity<ProjectComp>` mang derived ID vô danh
phía stock trong khi candidate ghi wire ID của component (số 14
bind tên "Player"). Cơ chế V1 (`entityReturnBinding`: Entity→
runtime:thisEntity, Global→runtime:globalEntity, project
component→runtime:entity:file#name, builtin/editor khác→
runtime:entity:wireID, chỉ khi có editor) đã pin bằng source thật
(`BossOf(... ) entity<Entity>`, builtin `GetChildByName ...
entity<Entity>`, `GetLocalPlayer() entity<Player>`). Sửa: sema
`returnID` thêm nhánh entity (gate hasEditor) gọi
`entityReturnID` dùng chung key với `ReceiverReturnID`;
`InternDerivedTypes` đã pre-intern receiver keys từ C3. Parity:
receiver witness gom theo TÊN caller (bắt cả caller thường dùng
lại receiver ID) + `bindDerivedReturnIDs` đặt tên ordinal
`struct:derived:<n>` theo thứ tự gặp đầu tiên cho ReturnType ID
vô danh còn lại — có ghi giới hạn positional trong comment (hai
shape hoán đổi vị trí thì ordinal không phân biệt được; identity
của shape pin ở tầng sema bởi `TestTypeIDsEntityReturn`).
Đo lại đủ 6 project trên cùng stock outputs (full test/vet/gofmt
sạch): graphs pvz 235→231, fishit 431→426, digapet 255→181 (so
C0), lethalrun 71→64, plantsvspet 117→110 (so C0), stealapet
292→264 (so C0).

**D1+D3 typed hygiene (không đổi ngữ nghĩa):** intern key của
entity derived types gộp về một nguồn trong `sema` (derived.go:
`entityDerivedKey`/`entityWireKey`/`receiverReturnKey` dùng chung
cho DerivedTypeID, entityReturnID, ReceiverReturnID);
`GenericTypePayload.Family` và `GenericType()` chuyển từ `string`
sang `dialect.GenericFamily` (mọi so sánh với "entity" thành so
enum, DerivedKey render qua `String()` nên intern key giữ nguyên
byte); `alloc.DerivedType.Kind` và tham số kind của `InternType`
chuyển sang `alloc.DerivedKind` typed (giá trị chuỗi giữ nguyên
vì chúng là hậu tố namespace StableID), và hai switch List/Map
trùng lặp trong emit gộp thành một `DerivedType.FamilyID()` duy
nhất. Full test/vet/gofmt xanh sau mỗi bước.

**D2 (derived return witness theo class):** nửa comparator của
C5 được thay bằng cơ chế kiểu V1 `BindStockReturnTypes`:
`sema.ReturnClassKey` là nguồn key ngữ nghĩa duy nhất (entity
theo `entityReturnKey` dùng chung với đường intern, inline func
theo `FuncClassKey`); `BuiltinReturnClasses` (opcode→class từ
mirror callables) và `DeclaredReturnClasses` (file+name→class từ
project funcs) dựng bảng oracle; parity nhận oracle tùy chọn qua
`Compare(..., oracle)` — có oracle thì bind theo class
(`struct:class:<key>`) fail-closed khi witness xung đột (một
class hai ID hoặc một ID hai class thì không bind, diff lộ ra),
không có oracle (hermetic) mới dùng ordinal C5. Session test
dựng oracle từ một registry thứ hai dựng giống hệt Compile
(class key độc lập allocator nên khớp). Test mới: parity
(buildin/declared class equal + conflict không equal), sema C5
giữ nguyên. Đo lại đủ 6 project (full test xanh): graphs pvz
231→233 trên bản harvest cũ, nhưng harvest lại PVZ từ cây hiện
tại cho 227 và hai graph "tăng" kia là drift của cây PVZ giữa hai
lần harvest (EventType allocation đã dịch chuyển) — không phải
regression của oracle; năm project còn lại không đổi (fishit
426, digapet 181, lethalrun 64, plantsvspet 110, stealapet 264).

**C6+C7 (manifest Scripts + element-enum registration):**
Scripts pin bằng controlled probe + harvest toàn project:
stock Scripts = project imports theo thứ tự khai báo lặp đúng
3 lần, không sort/dedupe (V1 sort+compact lệch OB56 ở điểm này —
intentional-delta của V1, candidate theo stock). Session bỏ sort
ScriptImports; assembly thay Scripts bằng imports×3 khi có edges.
Facts ghi theo bind points kiểu V1: chỉ prop đã cấp phát
(>IDFloor) vào PartialPropItems; enum items từ type positions
(fields/params/results/vars/typeof/postfix — KHÔNG từ cast
targets) với joined wire ID cho builtin/editor types; editor
enum value refs chỉ ghi khi joined ID thuộc vùng đã cấp phát
(EResKeyEffect 741421 vào, EResCSV ID âm ra). Element enums:
checker ghi request tại resolveEnumItem duy nhất (xoá hai điểm
ghi trùng ở member/expr), chỉ khi enum builtin có `[element T]`
với T là define (BuiltInUIType `[element Type]` và
LevelObjectType bị loại trên mọi stock manifest); bảng giá trị
reviewed port từ V1 profiles.json (1325 entries) vào dialect
embedded JSON; session resolve + phát values theo encounter
order với key numeric qua EnumIDs. Lethalrun manifest về 0 diff;
PVZ/fishit/digapet/plantsvspet/stealapet manifest giảm còn
42/36/30/3/149. Residual đã biết: digapet $elementEnum còn lệch
key VFXType (join số 29 chưa nối được trong SymbolNumbers);
graphs/assemblies/orphan-emission là việc tiếp theo.

**C8+C9 (structural generic naming + receiver span):** parity
đặt tên derived types theo cấu trúc bằng fixpoint trên bindings
(struct:List<int> thay vì số thô) và retire ordinal fallback —
derived return chỉ còn bind theo class qua oracle (kèm test
fake-oracle); event witness theo tên listener fail-closed.
Emit generic collection quay về đúng trigger V1
(assemblyPropertyTypeFor): chỉ tuple/component field types
đăng ký declarations, event params không đăng ký — erased
families chỉ khai báo khi field thật sự tham chiếu chúng
(stock: PVZ đúng một lần ở CustomTuple, fishit bằng không).
Receiver của graph field reads neo tại dot token
(SelectorPosition của V1) thay vì đầu alias — calls vẫn neo
tại member name. ReturnClassKey mở rộng cho entity<Graph>.
Đo lại: fishit graphs 384→280, lethalrun 64→47, assemblies
fishit 23→16, PVZ manifest còn 6 trên harvest tươi (số PVZ
dao động theo cây đang sửa, chỉ dùng làm thông tin).

## Đóng Phase 8 (2026-12-29) — big-bang D0–D7 theo V1

Sau Audit-0 (`docs/PHASE8-V1-AUDIT.md`) và Audit-1 (`docs/PHASE8-AUDIT1.md`,
gồm V2 spot-check), đợt redesign theo domain đã land trọn trong các commit
`4eede67` (D0) → `03cc2a9` (D1) → `57508de` (D2a) → `926599f` (D2b) →
`c833d29` (D3) → `ce83ba9` (D4) → `291903e` (D5) → `a408a58` (D6) →
`26f79c2` (D7). Cổng đóng đổi từ "field-diff thô bằng 0 modulo ledger" sang
**isomorphism**: F1 khớp tuyệt đối qua snapshot pin, F2/A1 so qua bijection
witness nhất quán toàn cục, A2 chuẩn hoá spelling, collection không xác định
của stock (`Graph.Variables`) so như tập có khoá. Số diff thô với stock trên
project thật từ nay là thông tin ledger trong mục này, không phải cổng.

Số đo cuối (full gate trên máy này, `CRAFTLAND_PROJECTS_ROOT` đặt đúng):

- `go test ./compiler/... -count=1` xanh toàn bộ (18 package + cmd), gồm census
  đủ 6 project thật qua `TestRealProjectCompile`: **0 diag, deterministic**
  (pvz 332/333, fishit 536/537, digapet 256/257, lethalrun 115/116,
  plantsvspet 118/119, stealapet 319/320 — số file/cây tại thời điểm đo;
  PVZ trôi theo nhịp dev của user nên chỉ có giá trị tại thời điểm đo).
- Entrypoint thật `cmd/fccompile` (thay skeleton Phase 0): chạy trên LethalRun
  cho 116 files; output sau D3/D4/D5/D6/D7 đối chiếu từng bước bằng hash
  toàn bundle (graphs+assemblies identical qua D4–D7; manifest chỉ khác ở
  Scripts sau D5: 1230 → 410 entries = đúng loại bỏ ×3 của stock, sorted+unique).
- `BenchmarkCompile` hermetic: median ~9.3 ms/op (3 lần × 2s) so baseline
  Inc10 ~14.1 ms/op — không có regression >5% attributable (dao động tải máy
  ±20% đã ghi từ Inc5; lần đo ngắn 300ms đầu phiên cho 15.0 ms/op rồi đo dài
  về 8.7–9.5, đọc số ngắn hạn thận trọng).
- Fishit stock-compare (harvest tươi trong hồ sơ C0–C9): assemblies=16,
  graphs=280 ở lần đo C9; sau D7 conflicts chỉ còn cặp đối xứng
  `event witness OnSinkSection disagrees` hai phía (triệt tiêu trong Equal).
  Các diff còn lại là lớp đã phân loại ở các mục C2–C9 (thứ tự khai báo
  CustomEventData trong assembly, neo vị trí ở vài shape caller, spelling
  literal int64, thứ tự Rule) — thông tin ledger, không chặn Phase 9.

Dọn vật lý kèm đóng: `.agents/v2.5/` → `archived/agents-v2.5/` (git mv),
`docs/HANDOFF-INC1.md` + `docs/HANDOFF-INC8.md` đã xoá (banner SUPERSEDED từ
Inc10c; nội dung còn trong git history + engram), tham chiếu đường dẫn cũ trong
AGENTS.md/ROADMAP đã cập nhật. Matrix hiện tại: 35 ported / 6 deferred-seam /
2 intentional-delta (`ob56-deltas`, `manifest-scripts-order` thêm ở D5) /
0 inventoried. Việc tiếp theo là Phase 9 (cache/blob, incremental, parallel,
backend API, daemon, studiowrap) theo thứ tự trong ROADMAP.
