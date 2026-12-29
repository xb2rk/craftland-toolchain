# P7 Audit (V1-first) — generic emit matrix cho v2.5

Ngày: 2026-12-28. Nguồn: đọc trực tiếp `archived/compiler-v1/internal/{bind,emit,carrier,compwire}`
(V1 là behavior authority, đã verify trên 6 project thật). V2 chỉ tham khảo
kiến trúc. File này **thay thế** các khẳng định suy đoán trong
`P7-WIRE-INVENTORY.md` §§5–8 khi hai bên mâu thuẫn; mọi dòng dưới đây có
`file:line` của V1.

## 0. Cơ chế generic (đề xuất cho v2.5 emit)

V1 không có "bảng opcode tra theo tên"; nó có **một đường lowering duy nhất**
`TypedOperand -> VarValue` + vài lowerer theo category, với mọi ID giải
quyết từ typed facts (mirror/editor/project tables). v2.5 nên giữ đúng hình này,
đổi packed single-switch hiện tại (`emitValueExpr` switch theo `ExprKind`)
thành 3 lớp nhỏ, dễ mở rộng:

1. **Category dispatch thuần cấu trúc** — `emitValueExpr` chỉ rẽ theo
   `ir.ExprKind` sang các lowerer `lowerCallExpr/lowerMember/lowerIndex/
   lowerLiteral/lowerList...`. Không đọc tên hàm/target ở lớp này.
2. **Resolvers typed, tách riêng khỏi lowerers** — func table của chương
   trình (name+owner → `ir.Func` của chính graph đó, và `NameSpan` của nó),
   mirror API lookup theo `(module,name)`, storage-type resolver theo
   decision list §5. Lowerer chỉ hỏi resolver, không tự map chuỗi.
3. **Fail-closed có span** — mọi unresolved trả `emit.unsupported.<category>`
   (đã có) + bắt buộc mang span thật; cấm pos giả (`:0:0`, `col+i`) — đã
   áp dụng một phần ở P7-A, mở rộng dần.

Nguyên tắc mở rộng: thêm một category = thêm 1 lowerer + 1 mục trong bảng
dưới đây + 1 fixture. Không thêm `if/switch` theo tên project/API cụ thể.

## 1. Calls (V1 `emit_lower.go:193-243`, `binding_calls.go:220-231`, `graphfile.go:672-700`)

Phân loại theo (indirect?, graph-bound?, builtin?) — thứ tự ưu tiên trong
`lowerCall`: Builtin → Indirect → GraphID → Local.

| Loại | Opcode | Name | Params (theo thứ tự) | Điều kiện |
|---|---|---|---|---|
| Builtin API | `f.APIID` (mirror) | `Invoke <name>` | args thô (out-arg = `VarValueString(pos)`) | bare name hoặc `Qual.Name` |
| Indirect (func value) | 55 / start 56 | `Invoke <name>` | `[receiverValue, ListVal(args)]` | callee là value có func-signature |
| Graph func | 1012 / start 1013 | `Invoke <name>` | `[receiver, VarValueString(graphID), VarValueString(declPos), ListVal(args)]` | qua import/instance |
| Local func | 1014 / start 1015 | `Invoke <name>` | `[VarValueString(declPos), ListVal(args)]` | cùng graph |

- `f1` pos: callee token; **ngoại lệ**: statement `start`/`wait` đặt
  `f1` = vị trí prefix token (chỉ khi indirect/builtin:
  `emit_lower.go:266-268`); builtin qua qualifier dùng vị trí qualifier
  làm `builtinPosition` (`binding.go:259-260`).
- `f9`: chỉ set khi `ResultID != 0` (`emit_lower.go:239-241`); call statement
  **không** tự thêm RetSub — caller của statement dùng `wire.Caller` trần,
  trừ các statement-caller liệt kê ở §2 được bọc `statementCaller` (f9=RetSub).
- `start` chỉ đổi opcode (55→56, 1012→1013, 1014→1015); **builtin không có
  biến thể start** (đi thẳng APIID). `wait` không có opcode riêng: giống
  plain invoke, chỉ khác điều kiện bind (`acceptCallMode`: start→async,
  wait→async+async-context, expression→sync+có result, statement→sync hoặc
  async-trong-async).
- Receiver mặc định của graph call không instance: `graphReceiver` →
  GlobalEntity caller (`project_calls.go:196-201`).
- Args: default-param **được điền ở bind** (`binding_calls.go:151-160`,
  chỉ param không-out có `DefaultExpr` literal); emit không điền.
  Out arg encode thành `VarValueString(position)` (`emit_lower.go:65-66`).
- Release-mode: `LogInfo/LogWarning/LogError/Assert` bị omit khỏi output
  khi không debug (`body_ir.go:154-161`) — **không làm ở v2.5 mặc định**
  (session.Compile không có concept debug flag; ghi backlog).

## 2. Statements / control / assignment (V1 `control.go`, `body_ir.go`, `collection_ir.go:251-269`)

| Construct | Opcode | Params | Subs | f9 |
|---|---|---|---|---|
| Return | 1006 | đúng 1: value, hoặc **empty VarValue** khi void (`graphfile.go:661` + `body_ir.go:141`) | — | không (`wire.Caller` trần) |
| DefLocalVar | 2004 | `[declPosStr, init, BoxedInt64Value(storageID)]` | — | RetSub |
| SetLocalVarByIndex | 94 | `[slotInt, rhs, modeInt, declPosStr]` | — | RetSub |
| GetLocalVarByIndex | 95 | `[slotInt, declPosStr]` | — | (value caller, không f9) |
| SetSelfGraphProperty | 2013 | `[fieldPosStr, rhs, modeInt]` | — | RetSub |
| GetSelfGraphProperty | 2014 | `[fieldPosStr]` | — | (value) |
| SetGraphProperty | 2002 | `[receiver, graphIDStr, fieldPosStr, rhs, modeInt]` | — | RetSub |
| GetGraphProperty | 2003 | `[receiver, graphIDStr, fieldPosStr]` | — | (value) |
| If | 1001 | `[cond1, cond2(false-arm=true lit), ...]` — **mỗi arm một cond**, arm else dùng literal `true` | mỗi arm 1 CodeBlock | RetSub |
| While | 1007 | `[cond]` | body phẳng (không CodeBlock) | RetSub |
| ForIndex | 1002 | `[iterPosStr, start, end, step]`; thiếu step → tự suy `±1` từ literal start/end (`control.go:106-117`) | body phẳng | RetSub |
| ForLoopRange | 1020 | `[keyPosStr, valPosStr, iterable]` | body phẳng | RetSub |
| Break/Continue | 1004/1005 | — | — | RetSub |
| CodeBlock | 1011 | `ListVal(nil)` | body | không |

- **Slot allocation**: một counter `NextSlot` duy nhất cho toàn bộ hàm;
  params chiếm slot đầu (`graphfile.go:412-415`); **mọi block mở scope con
  nhưng slot KHÔNG được tái sử dụng khi thoát block** — `bindBlockFrom`
  restore `NextSlot` về giá trị trước block (`body_ir.go:43-46`)… thực tế:
  restore xảy ra, nên slot của locals trong block được **recycle** cho
  block anh em; riêng loop body: iterator vars được declare trước
  `bindBlockFrom(body, slot)` với `frameBase=slot` (`control.go:219-231`),
  và indexed-update captures tạo slot `$modify:n` sống tới hết block.
  v2.5 hiện **không restore** (slot tăng đơn điệu) — sai lệch với stock ở
  các hàm có nhiều block anh em; cần quyết định khi làm for/collection.
- **Compound assign**: không có opcode riêng. Hai đường:
  (a) target local/field/property/index: giữ nguyên setter + `mode` số
      (`propertyAssignmentMode`, `project_calls.go:203-210`): `=`→0;
      compound chỉ hợp lệ khi (arithmetic ∧ type∈{int,int64,float,Number,
      BigFloat}) ∨ (bitwise ∧ type=int), mode = selector của toán tử.
  (b) `string +=`: rewrite thành `Connect` + plain `=` (`graphfile.go:579-585`).
  `++`/`--` = compound `+=1`/`-=1` ở bind (`graphfile.go:639-641`).
- **Indexed compound** (`arr[i] += v`): khi editor contract bật
  `IndexedUpdate`, V1 capture base/key vào temp slots `$modify:n` (chỉ khi
  không phải literal/enum/nil), đọc-giá trị-hiện-tại, áp operator, rồi ghi
  plain `=` (`collection_ir.go:125-159`). Đây là lý do `lowerBlock` emit
  `stmt.Assignment.Locals` (DefLocalVar tạm) **trước** statement chính
  (`body_ir.go:57-63`).
- **While/for body phẳng** (subs = statements trực tiếp), khác If (CodeBlock
  từng arm). v2.5 hiện: while phẳng ✓, if CodeBlock ✓ nhưng params sai
  (chỉ thêm `true` khi có else; đúng là mỗi else-arm thêm một `true`).

## 3. Values / operands (V1 `emit_lower.go:52-138`, `collection_ir.go`)

`LowerOperand` là hàm duy nhất biến operand thành VarValue; thứ tự ưu tiên:
ComponentView → DefaultValue → OutName → Symbol(read) → Property →
GraphField → CollectionRead → IsNil → Call → List → Entries(map) →
LocString → Event → TypeValue → PropertyValue → FunctionValue → GraphRef →
Enum → Entity → Operator → Literal(carrier).

Điểm cốt lõi cho P7-C:

- **List literal** → `wire.ListVal(items)` (f1=1 IsList + f2 items).
- **Map literal** → `{IsMap=1, MapValue{Keys, Values}}` (f13/f14).
- **LocString** → `{ListValue:[text, argsList], LocStringValue:"@LOC_STRING_V2"}`
  (`emit_lower.go:111-114`).
- **FuncPoint value** → `{ListValue:[receiver, graphIDStr, slotInt], IsFuncPoint=1}`.
- **Enum operand** → `EnumWireValue`: literal theo carrier; string-enum
  entity → EntityRefValue(f9); boxed (element int64, hoặc type ID ∈
  {Type=1027, EventID=358, Property=180}) → `VarValueInt64` boxed; còn lại
  `VarValueInt` (`emit_lower.go:161-175`).
- **typeof / Type value** → boxed int64 của type-literal ID
  (`resource.go:239-249`); structural types (collection/entity) được
  **intern** bởi allocator — v2.5 chưa có allocator, nên typeof chỉ map
  được khi type đã có ID trong mirror/editor tables; còn lại pending P7-D.
- **Cast**: không có wire op. Bind-time retag: nếu target assignable
  (decl/enum/entity/runtime-cast/tuple) → giữ nguyên operand, đổi type;
  literal cast sang carrier khác → giá trị đọc ra là **zero của carrier
  đích** (`binding_types.go:42-63`: int/float↔ nhau → `"0"`, khác carrier →
  `ZeroLiteral`). Nil cast đặt cờ `NilCast` để emit dùng typed default
  thay empty msg khi có thể. Hệ quả cho v2.5: cast trên non-literal ≈
  no-op phía wire; cast trên literal phải đổi literal theo carrier đích.
- **Vector**: literal thuần số → carrier literal (Vector2/3/Quaternion
  payload f11/f8/f10, zero components bị omit — `wire/value.go:57-82` đã
  có); literal có biểu thức → intrinsic call `NewVector2/NewVector3`
  (Math.fcc APIID) (`vector_expr.go:57-79`). Axis read/write = intrinsic
  `GetX/SetX...` (`Vector2GetX` cho Vector2); axis write compound =
  read → operator → write (`vector_expr.go:109-134`); vector binary =
  intrinsic `Add/Sub/Mul/Scale` theo ABI table (`vector_expr.go:11-16`).
- **Tuple**: field access = ListGetElement với key literal = slot index
  theo thứ tự khai báo (`tuple_fields.go:24-55`); tuple literal = ListVal
  theo thứ tự field, field thiếu → default của field (`tuple_fields.go:57-104`).
- **Collection read/write**: intrinsic API theo family — List:
  `ListGetElement`/`ListSetElement` (params `[base,key(,value)]`, pos =
  vị trí `[`), Map: `MapGetValue`/`SetElement`; ID lấy từ mirror
  `APIsByFile["List.fcc"/"Map.fcc"]` có verify signature
  (`collection_ir.go:25-32, 88-121, 161-170`).
- **Property (component) read/write**: intrinsic `GetReplicationData` /
  `SetReplicationData` (UniqueAPI), params `[host, BoxedInt64(propID)]` /
  `[host, BoxedInt64(propID), value, modeInt]`, read wrap FuncVal
  (`replication.go:198-216`). Cần propID từ editor/project component
  tables — hiện v2.5 chưa có bề mặt này; để P7-C sau khi có ID resolver.
- **Operators**: chọn theo bảng `binaryOperators` (`operators.go:10-29`):
  Compare 1060 sel 1..8 params `[l, sel, r]` f9=PinBool(2); Arithmetic
  1061 sel 1..5 params `[l, sel, r]` f9=`numberTypeID()` (int/float theo
  kiểu kết quả — **không phải luôn int** như v2.5 đang làm);
  BitwiseCommon 117 sel 6..10 params `[l, r, sel]` f9=PinInt(3), f1 =
  vị trí toán hạng trái (`operators.go:99`); Not 1065 f9=PinBool; unary
  minus = `(-1) * x` Arithmetic sel 3, Typ giữ nguyên kiểu operand;
  string `+` = intrinsic `Connect` f9=PinString(5).
  Kiểu kết quả arithmetic theo luật BigFloat>float>Number>int64(compound-
  only)>int (`operators.go:108-116`) — v2.5 `Expr.Type` từ sema đã có
  thông tin này, emit phải đọc `Type` thay vì hardcode `"int"`.

## 4. Storage type ID (V1 `graphfile.go:108-163`) — decision list theo thứ tự

1. `nil` → RetSub (-2).
2. alias (visible decl) → PinObject (0).
3. func-signature type → `TypesByName["FuncPoint"]`.
4. type `Property` → carrier int64 (108).
5. project enum → its ID; builtin enum → storage ID.
6. `Alloc.ElementStorage(typ)` (element-enum witnesses).
7. editor enum base/storage.
8. collection family (hoặc tuple→List) → ID của erased type
   (`List<object>`/`Map<object,object>`).
9. fallback `typeIDFor` (named type ID).

v2.5 hiện tại chỉ làm bước 9 (mirror name) — thiếu 1–8 là nguyên nhân
`f9`/DefLocal operand sai trên phần lớn corpus dù không diag.

## 5. Assembly / manifest / validate (V1 `emit/assembly.go`, `emit/files.go`, `emit/validate.go`, `emit/bundle.go`)

- **Assembly messages**: chỉ sinh cho **header files** (`.fcc`/`.fcgt`
  luôn có assembly, kể cả rỗng; `.fcg` chỉ khi khai báo assembly-shaped —
  thực tế không). Nội dung theo decl: enum → UgcType(declare=1,
  base=[itemType]) + EnumType; alias → UgcType(declare=1,
  base=[resolved]); component → UgcType(declare=2, base=[164,...]) +
  TypeProp{id,type,default?,attr(4|32 readonly),name} + TypeComp;
  event header → CustomEvent{id, name, argsType?, argNames(f5)};
  funcpoint → không sinh; tuple → chỉ khi editor contract `TupleAssembly`
  (`assembly.go:90-216`).
- **Files**: tên file output = `Editor.BlobID(file)` + suffix (`.fccb`
  cho assembly, không suffix cho graph) + `ScriptManifest.json`
  (`files.go:39-58`). Không có editor snapshot → blob ID không resolve
  được (V1 fail), khác với graph `f1` fallback `own://`.
- **Manifest**: `GraphID2Path` (blobID→displayPath), `ScriptDepend`
  (graphID→{Scripts: sorted project-import blobIDs}), `ModuleDepend`
  (tên module `.fcc` đã strip đuôi, sorted), `ForceExportScripts`,
  `ElementEnumValueIDs`; validate property rows + graph links fail-closed
  trước khi ghi (`files.go:15-30`, `bundle.go:225-236`, `bundle.go:638+`).
- **Validate (V1)**: chủ yếu là **pin validation lúc load**
  (`ValidateBuiltinScalars`: scalar IDs phải khớp pin OB56 — fail-closed;
  `ValidateIntrinsics`: collection/vector intrinsics phải có trong mirror
  và khớp signature) + bundle-level link/row validation. Validate cấu
  trúc từng Msg ở V1 nằm trong khâu encode (`EncodeCandidate` theo schema).
- **Determinism**: stock **không** byte-deterministic (GenCustomUID
  counter + Go map order — ghi nhận trong `lab/stock-oracle/run.sh:95-98`);
  V1 tự thân deterministic nhờ allocator có seed từ editor symbol, và
  parity được phán xét ở mức **canonical field comparison** (tên/owner),
  không phải byte (`assembly.go:15-16`). Đây là cơ sở cho field-diff
  harness ở P7-D của v2.5.

## 6. Hệ quả thực thi cho v2.5 (thay thế kế hoạch cũ trong INVENTORY §§5–8)

Thứ tự không đổi (A→B→C→D) nhưng nội dung P7-B phải gồm cả các sửa sai
nằm ngoài danh sách TODO cũ:

1. Return: luôn đúng 1 param; void → empty VarValue; bỏ RetSub.
2. Operators: f9 theo `Expr.Type` (bool/int/float/string), bitwise f1 =
   left pos, string `+` → Connect, unary minus giữ type operand.
3. If: params = [cond từng arm], else-arm cond = literal true; while/for
   subs phẳng (đã đúng), for-index thiếu step → suy ±1 từ literals,
   for-range params `[keyPos, valPos, iterable]` (đã có spans từ P7-A).
4. Calls theo bảng §1 với func table + mirror `(module,name)` lookup;
   out-arg → VarValueString(pos); **không** tự điền default (sema/lower
   chưa điền — ghi nhận: args thiếu so với signature sẽ lệch shape;
   xử lý ở khâu lower khi có signature facts, không vá ở emit).
5. Compound/inc-dec: setter + mode theo `propertyAssignmentMode`;
   string `+=` → Connect+`=`; indexed compound giữ unsupported cho tới
   khi làm được temp-slot capture (đòi hỏi slot allocator giống V1).
6. Slot model: giữ nguyên tăng-đơn-điệu hiện tại cho P7-B (đơn giản,
   deterministic), ghi backlog "recycle slots theo block như V1" cho
   tới khi field-diff chỉ ra lệch thực tế.
