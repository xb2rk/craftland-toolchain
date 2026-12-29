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
