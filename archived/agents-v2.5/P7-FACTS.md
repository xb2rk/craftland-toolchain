# P7 FACTS — đóng băng hợp đồng facts cho emit (v2.5)

Ngày đóng băng: 2026-12-28. Trạng thái: **frozen** — mọi thay đổi hành vi
P7 từ đây phải truy được về một hàng trong bảng này; census chỉ là cổng
nghiệm thu, không dùng để chọn việc. Nguồn shape: [`P7-AUDIT.md`](P7-AUDIT.md)
(V1 `file:line`). File này là phần còn thiếu mà lần port trước bỏ qua:
**facts đầu vào** của từng category, nơi sản xuất, và nơi tiêu thụ.

## 0. Luật luồng facts

1. Chiều chảy một chiều: `toolchain.Generation` → `sema.Index` →
   `sema.CheckResult` (facts) → `lower` (baking vào IR) → `emit` (encode).
   Emit **không** đọc file, **không** tra tên chuỗi để resolve ngữ nghĩa.
2. Mọi resolve tên→định danh xảy ra ở sema. Cái emit nhận được là ID/span/
   kind đã chốt. Tra bảng bằng khóa typed (symbol tuple, tên canonical đã
   resolve) là hợp lệ; tra bằng tên viết trong source (alias, qualifier
   chưa resolve) là cấm.
3. Chưa resolve được ⇒ diagnostic `emit.unsupported.<category>` có span.
   Không phát wire giả (pos bịa, ID 0 thay cho unresolved, tên placeholder).
   Ngoại lệ duy nhất đã có ở V1 và giữ nguyên: editor-less fallback
   `own://` cho graph ID (`bind/graph.go:252-257`) và `f9` vắng mặt khi
   result là object (`emit_lower.go:22-24`).
4. `lower` không resolve lại bằng chuỗi; nó chỉ chép facts từ
   `CheckResult` và sema `TypeInfo` vào IR (kể cả khi phải gọi lại
   `Index.Classify`/`Index.Lookup` bằng FileID đã có).

## 1. Catalog facts theo nhà sản xuất

### 1.1 toolchain.Generation (thêm mới ở đợt refactor này)

| Fact | Nguồn | Ghi chú |
|---|---|---|
| `Mirror` (types/enums/APIs/events/components theo file) | đã có | key = basename module |
| `EditorSnapshot` (mới): `Prefix []byte`, `Contract{3 flags}`, `UIDSeed`, `Reserved map[uint64]bool`, editor types/props/events/graphs đã parse | `EditorGenSymbol.json` `NameSpace{Name,UIDSeed}` + file spaces; V1 `loader/editor.go:86-102` | Prefix = base64-decode(NameSpace.Name); len%3==0, rỗng ⇒ lỗi load |
| `BlobID(file) (string,error)` | snapshot prefix | `base64(prefix‖displayPath(file))`, validate local path (V1 `editor.go:329-338`); không có snapshot ⇒ `own://`+displayPath |
| `Floor uint64`, `Features{ TupleAssembly, EnforcePlatform, IndexedUpdate }` | hằng số dialect profile OB56 trong `dialect` (đội V1 `generation` profile) | seedEff = max(UIDSeed, Floor); contract lấy từ Features (V1 `compiler/api.go:203-207`) |
| API/type/enum/prop/event ID lookup theo `(file,name)` và unique-name | mirror + snapshot | resolver typed trong toolchain; sema gọi, emit không gọi |

`EditorMirror` hiện tại được thay bằng `EditorSnapshot` đầy đủ ở
`toolchain` (giữ `ComponentsByFile/EnumsByFile/EventsByFile` cho sema).
`sema.Index` nhận snapshot thay cho `editorMirror`.

### 1.2 sema (CheckResult mở rộng)

Hiện có: `ExprTypes`, `Calls{Target,Sig}`, `MemberFacts` (enum/property/
graphfield một phần).

Phải bổ sung:

| Fact | Sản xuất tại | Nội dung chốt |
|---|---|---|
| Call target span | `lower` tra `Index.Lookup(fact.Target)` | `ir.CallExpr.TargetSpan`; emit dùng làm declPos cho project calls (xoá funcPos fallback) |
| MemberFact.Property: `ID,HasID` | sema từ mirror/editor component tables | emit encode thẳng; project component ⇒ HasID=false (allocator, §TP-D) |
| MemberFact.Event (mới): `ID` | sema từ mirror/editor events | ident/member event-as-value encode boxed ID |
| MemberFact.TupleField (mới): `Slot int` | sema khi object type là tuple | key literal cho ListGetElement |
| IdentFact.GraphRef (mới) | sema `checkIdent`: tên là graph (trực tiếp hoặc qua import alias) | `GraphModule` canonical; emit encode BlobID(module) |
| Tuple decl facts | sema `Index` (symbol KindTuple đã có Fields) | lower dùng để sắp thứ tự fields + điền default |
| Module imports | sema `FileInfo.Imports` đã resolve | lower chép vào `ir.Module.Imports` cho manifest |
| Mọi `Expr` có `ExprTypes` | checker đã ghi qua `checkExpr` | cấm đường nào gọi thẳng `checkExprInner` mà sót ghi (audit lúc refactor) |

### 1.3 lower (baking vào IR)

| Việc | Chi tiết |
|---|---|
| TypeRef từ `TypeInfo` ở mọi vị trí (param/field/result/local/cast) | thay `lowerDomainType(AST)` bằng classify qua Index theo FileID của module; AST chỉ là fallback khi module không có trong Index (hermetic) |
| `ir.TypeRef.OriginKind` (mới) | `sema.Kind` của symbol nguồn (0 = none); `AliasOrigin` suy ra từ `OriginKind==KindAlias` |
| `ir.CallExpr.TargetSpan` | từ `Index.Lookup` |
| `ir.MemberExpr.Fact` | chép từ `MemberFacts` (đã có) + các kind mới ở §1.2 |
| `ir.IdentExpr.Fact` (mới) | graph-ref fact |
| Tuple literal | sắp fields theo khai báo tuple; field thiếu ⇒ operand default mang `Type` của field (emit dùng `zeroValue`) |
| Header decls vào IR | `ir.Module.Header` gồm enum/alias/type/component/event khai báo (kèm span, members, defaults) cho assembly |
| Imports vào module | `ir.Module.Imports []string` (module paths đã resolve) |

### 1.4 Allocator (package mới `internal/alloc`, port V1 `alloc.Allocator`)

- `StableID(namespace,key)`: sha256(`ns\x00key\x00salt`) → uint64 & (2^53-1),
  map vào `[seedEff+1, 2^53-1]`, probing khi reserved/collision
  (V1 `alloc.go:145-181`).
- Ba không gian: `Types` (key=name), `Props` (key=`Owner.Member`),
  `Events` (key=name; trùng tên đa file ⇒ per-site `name\x00file` thắng).
- Phân bổ kiểu: enum/alias/funcpoint/component (+ `type` khi không editor;
  tuple chỉ khi `Features.TupleAssembly`) — V1 `alloc.go:246-283`.
  Graph names và member events **không** phân bổ.
- Derived types: intern structural types (collection/entity/funcpoint
  đã resolve) khi emit cần (`typeof`, storage, assembly).
- Vòng đời: xây một lần trong `session.Compile` từ Index + Generation,
  truyền vào emit. Emit intern derived trong lúc hạ (thứ tự module theo
  snapshot order) — keyed hash làm ID ổn định không phụ thuộc thứ tự
  trừ trường hợp collision probing (rủi ro đã ghi nhận, chấp nhận).

## 2. Matrix category (shape xem P7-AUDIT.md, file này chỉ chốt facts)

Ký hiệu trạng thái: ✅ đã có+đúng · 🟡 có nhưng sai/thiếu một phần ·
❌ chưa có · Các đường 🟡/❌ trong emit hiện tại dùng fallback chuỗi sẽ bị
xoá khi làm hàng đó.

| # | Category | Facts bắt buộc (ngoài IR thuần) | Sản xuất | Hiện trạng |
|---|---|---|---|---|
| G1 | Graph f1/blob | BlobID(file) | toolchain | 🟡 own:// mọi nơi |
| G2 | Graph f6 declare | Static + PlatformClient (đã có) | lower | ✅ |
| G3 | VarDef f1/f3/f4 | field NameSpan + storage ID | lower/alloc | 🟡 storage list thiếu bước alias/allocator |
| G4 | FuncDef f1/f4/f8/f10 | param NameSpan + storage ID từng param | lower/alloc | 🟡 như G3 |
| G5 | FuncDef f9 | result storage ID hoặc object⇒vắng f9 | alloc | 🟡 object đã xử, project types chưa |
| G6 | Rule wrapper | event ID đã bake | sema | 🟡 emit tự tra bảng theo tên |
| S1 | DefLocalVar | decl NameSpan + storage ID + init type | lower/alloc | 🟡 |
| S2 | Local read/write + mode | slot + declPos + type name cho mode | emit scope | ✅ (mode theo TypeRef resolved) |
| S3 | Self/other graph field r/w | field pos/module đã resolve | sema fact | 🟡 (khai báo trong header: chưa) |
| S4 | Property r/w/value | prop ID đã bake hoặc allocator | sema/alloc | 🟡 emit tự tra |
| S5 | Index r/w | collection family từ Type + API ID | mirror lookup là *định danh*, giữ ở emit | ✅ |
| S6 | Indexed compound | editor contract IndexedUpdate + slot allocator | dialect+emit | ❌ (diag trung thực) |
| S7 | Call local/graph | TargetSpan + result storage | sema→lower | 🟡 fallback tên còn trong emit |
| S8 | Call builtin | API ID theo (module,name) đã resolve ở sema Target | sema | 🟡 emit tra mirror theo Target.Module (định danh, giữ được) |
| S9 | Call indirect + funcpoint value | slot funcpoint | emit collector (đã có một phần) | 🟡 anon funcpoint chưa |
| S10 | Operators | result type (Expr.Type) | sema | 🟡 vector binary chưa (đang ra Arithmetic sai shape) |
| S11 | Cast | target type resolved; literal re-encode theo carrier đích | sema+emit | ✅ mức cơ bản |
| S12 | typeof | type-literal ID (mirror/editor/allocator/derived) | alloc | 🟡 project types chưa |
| S13 | List/Map literal | — | — | ✅ |
| S14 | Tuple literal/field | thứ tự fields + defaults + slot | sema→lower | ❌ |
| S15 | Vector literal/axis/binary | constructor/getter/setter/binary API IDs | mirror (định danh) | 🟡 binary ops chưa |
| S16 | LocString | text/args typed | — | ✅ |
| S17 | Enum value | literal đã decode (member/identlit) | sema fact | ✅ (mirror/editor) + allocator cho project enum *type* ở storage |
| S18 | Event value | event ID đã bake | sema | 🟡 emit tự tra |
| S19 | Graph ref value | module canonical | sema fact | ❌ (chỉ direct name qua graphPath) |
| S20 | Entity refs | — | — | ✅ |
| S21 | Nil/defaults | type của ngữ cảnh | sema/lower | 🟡 nil literal chưa dùng zeroValue theo Type |
| C1 | If/while/for/for-range/break/continue/block | cond/iter spans + slot semantics §3 | emit scope | 🟡 slot chưa restore theo block |
| C2 | Compound/inc-dec | setter mode theo type resolved | emit | ✅ trừ S6 |
| C3 | Switch | — (V1 cũng unsupported) | — | ✅ diag trung thực (V1 parity) |
| A1 | Assembly .fccb | header decls IR + allocator IDs | lower+alloc+emit | ❌ |
| A2 | Manifest/files | imports facts + BlobID + allocator facts | session | ❌ |
| A3 | Validate | schema invariants + link/row checks | validate | 🟡 mới nil-scan |

## 3. Hợp đồng slot (port V1 `bindBlockFrom`/`bindLoopBody`)

- Một counter slot cho toàn hàm; params chiếm từ 0.
- Vào mỗi block: lưu `nextSlot`; ra block: khôi phục (locals của block
  giải phóng, block anh em tái dùng slot).
- Loop: iterator vars khai báo trước body (chiếm slot), body là block con
  (restore về sau iterator), ra loop khôi phục về trước iterator.
- Out-var của call: khai báo vào scope hiện tại tại điểm call (sau khi
  lower hết args), sống tới hết block chứa.
- Anon func: graph-slot = namedCount + anonIndex (chỉ static graph có
  anon — V1 `graphfile.go:196-202`; ngoài static là unresolved như V1);
  param slots trong thân anon bắt đầu từ `nextSlot` tại điểm định nghĩa
  (V1 `bindAnonymous` truyền `firstSlot=c.NextSlot`), scope ngoài được
  chụp tại điểm định nghĩa.
- Indexed-compound captures `$modify:n` cùng cơ chế trên (S6).

## 4. Thứ tự thực thi đóng băng (dependency order)

1. **TP-A toolchain**: EditorSnapshot (prefix/contract/UIDSeed/reserved),
   Generation.BlobID, dialect Features/Floor pins. Test: BlobID khớp
   base64(prefix‖displayPath) trên fixture snapshot nhỏ.
2. **TP-B sema facts**: bake ID vào MemberFact (property/event), tuple
   slot fact, ident graph-ref fact, ghi `ExprTypes` không sót đường.
   Test: sema-level facts cho từng kind.
3. **TP-C lower baking**: classify-all-types + OriginKind, TargetSpan,
   tuple ordering/defaults, module imports, header decls IR.
4. **TP-D allocator + session wiring**: port StableID/allocation order,
   truyền alloc vào emit; storage/typeof/project-enum dùng alloc.
5. **TP-E emit refactor**: xoá toàn bộ fallback chuỗi (liệt kê ở §2 cột
   "Hiện trạng" 🟡), BlobID thật, slot semantics §3, vector binary,
   tuple lit/field, anon funcpoint + FuncPointAssign, indexed compound.
6. **TP-F assembly/manifest/validate/session bundle**: header assembly
   messages, manifest rows, materialize files (tên file = BlobID),
   validate fail-closed trước khi ghi.
7. **TP-G parity gate**: field-diff harness (stock decode ↔ v2.5 Msg,
   so theo `wire.IDFieldSpaces` cho các trường ID) trên fixtures +
   LethalRun; census 6 project chỉ để nghiệm thu cuối.

Mỗi TP: fixture đỏ trước → implement → xoá đường cũ trong cùng increment
→ `go test ./compiler-v2.5/... -count=1` + `go vet`. Không thêm category
ngoài matrix này giữa chừng; bucket census mới chỉ được ghi vào file này
thành hàng mới kèm nguồn V1 trước khi đụng code.
