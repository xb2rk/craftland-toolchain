# Inventory gộp V1 + v2.5 → đích v3 (2026-12-28)

Một inventory duy nhất cho cả đợt audit: V1 là gốc ngữ nghĩa, v2.5 là hiện
trạng cần dọn, cột cuối là quyết định đích cho big-bang rewrite
(`DESIGN-BIGBANG.md`). Thay thế trạng thái của `V25-V1-V2-INVENTORY.md`
(bản đó đóng băng lúc `emit.go` mới 509 dòng và build đang vỡ).

Cách đọc cột "Trạng thái": ✅ đã xong ở v2.5 hiện tại · 🟡 có một phần ·
❌ chưa có · ❓ có vẻ còn, đợt port phải verify lại bằng test (không tin
văn bản, kể cả văn bản này).

## 1. Bản đồ V1 — cái gì sở hữu tri thức gì (nguồn sự thật ngữ nghĩa)

| Package (V1) | Sở hữu | File neo |
|---|---|---|
| `bind` | Toàn bộ resolve + lowering ngữ nghĩa: gọi hàm, control, assignment, collection, vector, tuple, operator, cast, resource/type-literal, replication/property, event, graph field | `binding.go`, `binding_calls.go`, `binding_types.go`, `control.go`, `collection_ir.go`, `vector_expr.go`, `tuple_fields.go`, `operators.go`, `resource.go`, `replication.go`, `project_calls.go`, `emit_lower.go`, `graphfile.go`, `body_ir.go`, `opcodes.go` |
| `carrier` | **SSoT cho carrier**: một descriptor/ carrier sở hữu pin/zero/encode/decode-enum/numeric/boxedInt64/runtimeCast (bài học D-050: trước đó mỗi fact bị encode ở ≥6 chỗ) | `carrier/carrier.go:13-40, 301+` |
| `compwire` | Wire schema codec + field constants + `VarValue*`/`Caller` builders dùng chung mọi zone | `compwire/wire.go`, `access.go`, `value.go`, `helpers.go` |
| `alloc` | ID xác định key-addressed (`StableID`), named spaces (type/prop/event), derived-type interning, facts per-file | `alloc/alloc.go`, `derived.go`, `facts.go` |
| `loader` | Mirror load + pin validation; `EditorSnapshot` (prefix/seed/reserved/registrations, `BlobID`) | `loader/editor.go`, `editor_disk.go`, `editor_graphs.go` |
| `emit` | Bundle: assemblies `.fccb`, dependency index, manifest rows, materialize files, validate pins/links | `emit/bundle.go`, `assembly.go`, `files.go`, `validate.go`, `dependency.go`, `links.go`, `tuple.go` |
| `generation` | Profile: Floor, seed pairing, fingerprint stable/volatile | `generation/context.go`, `registry.go` |
| `dialect` | Profile OB56: pins, Features (`TupleAssembly/EnforcePlatform/IndexedUpdate`), Roles, implicit enum values | `dialect/profiles.json`, `dialect.go` |

Điểm kiến trúc quan trọng nhất của V1: **bind và lower sống trong một
`GraphCtx`** — allocator, editor snapshot, symbol tables ở ngay tại chỗ
resolve. v2.5 tách sema/lower/emit nên mọi thứ V1 có "miễn phí" đều phải
thành fact tường minh. Đây là lý do tồn tại của Ref union trong thiết kế v3.

## 2. Bản đồ v2.5 hiện tại (đo hôm nay)

Production 14.450 LOC / 54 file; test 3.399 LOC / 29 file.

| Package | LOC (file lớn nhất) | Trạng thái thật |
|---|---|---|
| `frontend/{lexer,parser}` | 628 / 499 | Lành nhất; inventory verdict KEEP. **Reuse nguyên cho v3.** |
| `toolchain` | `editor_snapshot.go` 483, `load.go` 412 | Đã single-read (TP-A); vẫn còn 11 wrapper `sorted*` |
| `sema` | `check_call.go` 659, `check.go` 549 | Resolve nằm rải: `checkMember` nhiều nhánh + `member_facts.go` (fact mọc theo đợt) |
| `ir` | 495 | Import ngược `frontend/ast`; `Expr` ~20 payload pointer; `TypeRef` vừa thêm `Origin` (TP-C) |
| `lower` | 681 | Đang dày dần thành nơi resolve thứ hai (classify + tuple ordering + header) |
| `emit` | **`emit.go` 2.699** | Một file ôm graph/stmt/value/call/member/literal; ~569 dòng if/case/switch; fallback theo tên chuỗi còn ở `graphFieldTarget`/`propertyTarget` |
| `alloc` | mới (TP-D) | Sạch, có test — port nguyên |
| `session` | ~74 | Orchestrate thuần; vẫn assemble cả khi validate lỗi (qua TP-F mới sửa) |
| `assembly`/`validate` | 19 / ~60 | Mới có khung; assembly thật chưa làm |
| `parity` | — | Chưa tồn tại (oracle chỉ đếm diag) |

## 3. Đối chiếu inventory cũ → trạng thái hôm nay (verify một phần có ghi rõ)

| Mục cũ | Trạng thái | Bằng chứng / ghi chú |
|---|---|---|
| P0-1 build vỡ do `Emit` signature | ✅ xong | Suite xanh (nhiều lần chạy) |
| P0-2 ghi `sema.Kind` thẳng vào opcode | ✅ xong | Call classification dùng opcode consts theo tier |
| P0-4 literal parser tự viết | ❌ còn | `parseInt64/parseFloat/unquote` tay ở `emit.go:2666+` (thiếu hex/underscore/exponent/escape đầy đủ) → v3: `literal.go` qua carrier spec + `strconv` |
| P0-5 magic numbers rải trong emit | 🟡 còn một phần | Opcode đã tập trung thành const đầu file; field số `6` và các hằng carrier string vẫn rải → v3: descriptor Lookup |
| P0-6 `checkCond` sót domain | ❓ | Chưa verify lại đợt này; đưa vào fixture chốt ở increment sema của v3 |
| P0-7 EditorGen đọc 2 lần | ✅ xong (TP-A) | `LoadEditorSnapshot` đọc 1 lần, fingerprint từ cùng bytes |
| P0-8 snapshot không deep-copy `Bytes` | ❓ | `snapshot.go:128` vẫn copy khi build `File`; bất biến của `Files()` cần test riêng |
| P0-9 wire varint/`KMsg` zero-field | 🟡 | Nil-safety đã có + `wire_test.go`; guard overflow một phần (`wire.go:62`) — cần fuzz khi port |
| D-1 `out var` trùng tên | ❌ có vẻ còn | Không thấy `outNames` check trong `check_call.go` → chốt bằng fixture ở v3 increment 4 |
| D-2 call mode start/wait/async | ❌ có vẻ còn | Không thấy `AsyncContext`/`acceptCallMode` trong sema v2.5 |
| D-3 unary `-` nhận int64 | ❓ | Cần fixture; đưa vào increment 4 |
| D-4 for thiếu step | 🟡 | Emit đã suy ±1 từ literal; sema check ràng buộc chưa verify |
| D-5 cast vào tuple | ❓ | Cần fixture chốt |
| D-6/D-7 ambiguity fallback chọn bừa | 🟡 | `resolve()` vẫn sort-rồi-chọn ở vài đường editor/mirror; ambient graph project-wide còn |
| D-8 empty generic family order | ❓ | Cần fixture chốt |
| D-9 `List.New/Map.New` assignability | 🟡 | Đã xử lý đường `checkExprExpected`, chưa trong `strictIn` |
| D-12/D-13 import path & tier priority | 🟡 | Đã sửa một phần ở các đợt trước; `moduleTier` vẫn linear scan |
| 16 wrapper `sorted*Keys` | 🟡 còn 11 | Đếm `func sorted` hôm nay = 11 |
| `ir` import `ast`; `sema.Build` tự parse | ❌ còn | `ir.go:6`, `registry.go:411` |
| `emit.go` 509 dòng | ❌ vượt | 2.699 dòng — hotspot số một |
| Hiệu năng `Symbols()` sort mỗi lần gọi | ✅ xong hôm nay | Cache `sorted` + `byModule`; DigAPet census 528s → 36s |

## 4. Ánh xạ quyết định: V1 → v2.5 → v3 (SSoT)

| Khái niệm | V1 (gốc) | v2.5 (rải) | v3 (đích, một chỗ duy nhất) |
|---|---|---|---|
| Builtin/carrier (pin, zero, encode, numeric, boxedInt64, runtimeCast) | `carrier` descriptor registry | `dialect.BuiltinType` + `sema.CarrierKind` + tên chuỗi trong emit ≈ 3 từ vựng | `dialect.CarrierSpec` một bảng; nơi khác chỉ dùng `CarrierID` |
| Opcode/field/selector | `bind/opcodes.go` + `compwire` consts | const đầu `emit.go` + số thô rải rác | `dialect.Descriptor` + `Lookup`; `ValidatePins` fail-closed |
| Type identity | `syntax.SourceType` + allocator IDs | `sema.TypeInfo` → `ir.TypeRef` (mất `Symbol/ColorCarrier` một thời gian) | `TypeRef{Carrier, Origin, SymbolID}` chép nguyên từ sema, không suy từ tên |
| Resolve member/call/ident | `GraphCtx` một ngữ cảnh | 3 nơi (sema/lower/emit) | **Ref union duy nhất trong sema**; emit exhaustive switch |
| ID allocation | `alloc.Allocator` | port ở TP-D | Giữ nguyên (đã sạch) |
| Editor | `loader.EditorSnapshot` | TP-A snapshot | Giữ nguyên, thêm pin/contract từ descriptor |
| Bundle/manifest | `emit/bundle.go` | Chưa có (session gọi Assemble từng graph) | `assembly` thuần bytes-in/bytes-out + `session` orchestrate |
| Parity | Comparator canonical ở V1 backend tests | Oracle đếm diag | `parity` test-only kiểu V2 (alpha-renaming theo ID-space) |

## 5. Hotspot phức tạp được đo (để đợt port xử lý đúng chỗ)

1. `emit/emit.go` 2.699 LOC — tách 7 file theo trách nhiệm (thiết kế §6).
2. `emitMemberAssign` + `emitCall` + `emitValueExpr`: ba hàm to nhất, đều là
   switch theo hình dạng cú pháp thay vì theo Ref — sẽ bị thay bằng Ref
   switch ngắn khi sema exhaustive.
3. `ir.Expr`: ~20 trường payload pointer, thêm field theo từng đợt
   (`Fact`, `HasValue`…). Ở v3: `Expr` mang `Ref` + payload nhỏ theo kind;
   thêm kind mới là sửa một chỗ + exhaustive check bắt mọi switch thiếu.
4. `checkMember` trong sema: điểm quyết định trung tâm — ở v3 đây là nơi
   **duy nhất** được chứa logic resolve member, có fixture cho từng form.

## 6. Kết luận inventory

- V1 không cần "học lại": mọi shape/fact cần thiết đã được audit ở
  `P7-AUDIT.md` + `P7-FACTS.md` và giữ nguyên giá trị cho v3.
- v2.5 không cần vứt hết: frontend, toolchain (TP-A), alloc (TP-D), wire
  schemas, và toàn bộ fixture/test là tài sản mang sang.
- Phần phải viết lại đúng một lần: **lớp resolve** (sema Ref union) và
  **lớp encode** (emit tách file, descriptor-driven). Đó là hai chỗ duy
  nhất mà nợ tích luỹ có hệ thống; các phần còn lại là port cơ học.

## 7. Single-source inventory — quét toàn cây 2026-12-28 (không mẫu)

Định nghĩa "single-source" ở đây: mỗi khái niệm dưới đây có **đúng một
bảng/hàm sở hữu** trong v3; mọi nơi khác tham chiếu qua ID typed. Cột
"hôm nay" là số nơi khái niệm đang bị định nghĩa/so sánh rải rác trong
v2.5 (đo bằng grep toàn cây, không đọc mẫu).

| # | Khái niệm | Hôm nay trong v2.5 (số nơi sở hữu/so sánh) | SSoT ở v3 |
|---|---|---|---|
| S1 | Tên/pin/scalar kind của builtin types | `dialect.builtinInfo` (bảng thật) **nhưng cộng thêm** `typeNameOf` switch trong emit viết lại bảng tên từ enum (1), `isScalarCarrierName` danh sách tên trong emit (2), 31 chỗ so chuỗi tên type trong `emit.go`, 9 chỗ trong `dialect.go` | Một `CarrierSpec` trong descriptor: tên, pin, scalar kind. Ngoài `dialect`, cấm so tên; dùng `CarrierID` |
| S2 | CarrierKind (int/string/color/bool/float/vector) | Enum riêng `sema.CarrierKind` (`typemodel.go:11`) — **không có BigFloatint64**, song song với `Dialect.ScalarKind`; `carrierScalar()` dịch qua lại | Bỏ enum thứ hai: carrier là trường của `CarrierSpec`, sema đọc qua `Lookup` |
| S3 | Zero value theo carrier | `emit.zeroValue` switch theo tên (2584) + cast-zero logic trong `emitCastValue` + tuple default nhánh riêng | `CarrierSpec.zero()` — một hàm; mọi nơi cần zero đều gọi nó |
| S4 | Literal text → VarValue | Tay: `parseInt64/parseFloat/unquote` trong emit (2666+) **và** `strconv.*` ở 4 file khác (emit, member_facts, editor_snapshot, wire/value) — hai hệ song song | `CarrierSpec.encode(text)` dùng `strconv`; một đường duy nhất (đóng P0-4) |
| S5 | BigFloat | Tên chuỗi `"BigFloat"` ở: dialect table, emit (`tn=="BigFloat"` ×nhiều, `arithmeticResultName`, `isNumericTypeName`), sema (`DomainBigFloat`, `BuiltinBigFloat`), wire `VarValueBigFloat` — 4 nơi, 3 cơ chế | Thuộc tính `numeric/boxed` trên `CarrierSpec`; emit hỏi spec, không hỏi tên |
| S6 | Opcode wire | 22 const hardcode đầu `emit.go` (68–89); `dialect.Descriptor.Opcodes` tồn tại nhưng **không caller thật nào nạp dữ liệu** (mọi `NewGeneration*` ở production/test đều truyền `desc=nil` hoặc desc rỗng) — descriptor là hạ tầng chết | Descriptor nạp opcode thật từ profile; emit tra `Lookup.Opcode(name)`; `ValidatePins` fail-closed |
| S7 | Field number của schema | `wire` constants phần lớn đã sạch; còn sót số thô (`1` cho IsList trong helpers, `4` bool…) | Const trong `wire` theo schema; cấm số thô ngoài `wire` |
| S8 | Operator → opcode/selector/mode | Ba bảng: `binaryOpInfo` (emit), `assignmentMode` map chuỗi trong emit (860), `checkBinaryOperands` switch trong sema, `assignBaseOp` dịch ngược trong emit | Một bảng operator trong descriptor: token → {opcode, selector, kind}; sema và emit cùng đọc |
| S9 | Collection intrinsic (List/Map get/set) | `collectionABI` trong emit (tên + lib theo chữ) | Bảng ABI trong descriptor theo family; ID qua mirror `Lookup` |
| S10 | Vector ABI (ctor/axis/binary) | `vectorSpecs` trong emit theo tên + `isVectorType` trong sema theo tên/enum — hai nơi | Bảng vector ABI trong descriptor theo `CarrierID` |
| S11 | "Type này là numeric/vector/string?" | Ít nhất 5 hàm: `DomainOf` (sema), `isVectorType` (sema), `isNumericTypeName` (emit), `typeNameOf` (emit), `SameType` (sema) — cùng câu hỏi, đáp án có thể lệch nhau | Thuộc tính trên `CarrierSpec` (`Numeric`, `IsVector`…); `TypeRef` mang `CarrierID` nên hỏi một chỗ |
| S12 | SymbolID | Định nghĩa 2 lần: `sema.SymbolID` (typed Tier/Kind) và `ir.SymbolID` (uint8, phải cast ở lower) | Một kiểu duy nhất ở `contract` hoặc `sema`, `ir` dùng chung |
| S13 | Enum member decode | Ba nơi: `sema.EnumCarrier`+`carrierScalar`, `recordEnumMemberFact` decode auto-increment, emit `qualifiedEnumValue` + toolchain `decodeEditorEnumItem` | Một hàm decode trong `dialect`/carrier spec; sema ghi kết quả vào Ref, emit không decode lại |
| S14 | displayPath | 2 định nghĩa: `toolchain.DisplayPath` (`editor_snapshot.go:98`) và `emit.displayPath` (`emit.go:97`) | Một hàm ở `contract` (cùng `Span`/`Digest`) |
| S15 | Sorted-keys helpers | Generic `sortedKeys` định nghĩa 3 lần (sema, toolchain, emit `sortedKeysOf`, editor_snapshot `sortedKeysOf` = 4) + 7 wrapper một dòng = 11 hàm `sorted*` | Một helper generic ở `contract` (hoặc stdlib `slices.Sorted(maps.Keys)`) |
| S16 | Symbol listing/sort | Đã cache hôm nay (`Index.sorted`), nhưng cơ chế `sortedIDs` sort bằng `id.String()` trong comparator vẫn là thiết kế dễ tái phát | Cache một lần ở `buildIndexes`; cấm sort trong hot path (đã ghi vào design §8) |
| S17 | Diagnostic helpers | 5 hàm `diag(` khác nhau (lower, emit, parser, sema Index, sema checker) — chấp nhận được về hình thức, nhưng `contract.Collector` chưa có `Sort` chuẩn | Giữ helper mỏng theo package nhưng trên một `Collector` có `Sort` duy nhất |
| S18 | Quote strip / span join | `stripQuotes` (sema) vs `unquote` (emit) trùng vai; `spanBetween` là alias của `spanOf` | Một helper ở `contract`/frontend dùng chung |
| S19 | Graph ID / BlobID | Đã về một mối qua `Generation.GraphID` (TP-A) — mẫu tốt duy nhất hiện nay | Giữ nguyên mẫu này cho mọi khái niệm: một provider typed ở toolchain |
| S20 | Resolve member/call/ident | Rải 3 lớp (mục 5 ở trên): sema facts + lower classify fallback + emit fallback theo tên | Ref union duy nhất ở sema (design §4); emit exhaustive switch |

### Đọc bảng này thế nào

- S1–S5, S8–S11, S13 là **một cụm duy nhất**: tri thức về type/carrier bị
  mã hoá lại bằng tên chuỗi ở mọi tầng. Gộp chúng về `CarrierSpec` +
  `Lookup` trong descriptor là thay đổi có đòn bẩy lớn nhất.
- S6 là phát hiện quan trọng nhất của đợt quét: hạ tầng descriptor **đã
  được xây nhưng chưa từng được nạp dữ liệu thật** — mọi caller đều truyền
  `desc=nil`. Cái chết của nó không phải do thiết kế sai, mà do không ai
  bắt buộc dùng. Ở v3, `ValidatePins` + việc `session` bắt buộc truyền
  descriptor đã nạp là thứ biến nó từ trang trí thành hợp đồng.
- S19 là bằng chứng chiều ngược lại: khái niệm nào về một mối (GraphID)
  thì không còn nợ ở khái niệm đó nữa.
- Các mục còn lại (S7, S14–S18) là dọn dẹp cơ học, làm cùng increment khi
  chạm tới package tương ứng, không làm thành một đợt riêng.

## 8. Bloat audit — god-struct và closed-enum cho vocabulary mở (quét toàn cây)

Đây là cơ chế sinh nợ mà mục 7 nhắm tới, đo cụ thể:

### 8.1 God-struct (union payload bằng con trỏ, phình theo từng đợt)

| Struct | Số field | Bệnh |
|---|---|---|
| `sema.Symbol` (`registry.go:104`) | ~19 (7 định danh + 12 payload/attr) | Comment tự nhận "Payloads by kind (nil when not applicable)". Mỗi loại decl mới thêm field vào đây; nơi đọc phải biết kind nào đọc field nào bằng quy ước ngầm |
| `ir.Expr` (`ir.go:329`) | 23 (Kind/Span/Type + 20 con trỏ payload) | Thêm một dạng biểu thức = thêm một con trỏ + một case ở mọi switch; field thừa luôn nil trừ một |
| `ir.Stmt` (`ir.go:191`) | 15 (Kind/Span + 13 payload) | Cùng bệnh ở tầng statement |
| `sema.TypeInfo` (`typemodel.go:142`) | 11 | Trộn 4 câu hỏi khác nhau trong một túi: class, carrier (Scalar), builtin tag, định danh symbol, generic args, func sig, alias alternatives. "ColorCarrier bool" là một carrier bị ép thành cờ phụ |
| V1 `TypedOperand` (`ir/ir.go:136`) | **28** | Gốc của pattern này; nó chạy được vì một ngữ cảnh duy nhất sở hữu nó. Khi tách sema/lower/emit, mọi field phải được sao chép qua biên hoặc bị mất → phải resolve lại (đúng những gì đã xảy ra ở TP-B/TP-E) |

**Trạng thái v3 sau đợt audit cleanup (2026-12-28):** ratchet khóa cả
`Ref=24`, `Symbol=20`, `Index=16`, `checker=13`, `TypeInfo=12`,
`EditorSnapshot=14` (`archguard_test.go` `fieldRatchet`, đo bằng
`go/ast`); `MemberFact`/`CallFact` đã xóa khỏi v3 (Ref là kênh duy
nhất); `Ref` vẫn là flat union — tách payload theo kind là
quyết định của increment 5, ratchet khóa số field cho tới khi đó.
Ref lên 25 khi thêm `EventName` (identity event theo module trong
audit cleanup phase 3).

Hậu quả đo được: `MemberFactKind` mọc 4 → 8 kind chỉ trong TP-B/TP-E; mỗi
lần mọc phải sửa 4 file (sema producer, ir mirror enum, lower conversion,
emit switch). Đây là "slap thêm field" mà người dùng nhìn thấy trong diff.

### 8.2 Closed-enum cho vocabulary mở (hội chứng "enum chỉ có string/int")

| Enum | Vấn đề |
|---|---|
| `sema.CarrierKind` (`typemodel.go:13`) | 7 giá trị: Int/String/Color/Bool/Float/Vector. **Không có BigFloat/int64/Number.** Thêm carrier = sửa enum + `String()` + `literalCarrier` + `carrierScalar` + zero/encode ở emit ≈ 5 chỗ |
| `dialect.ScalarKind` | Từ vựng thứ hai song song; `carrierScalar()` dịch hai enum bằng switch và **âm thầm rơi về ScalarInt** khi không khớp |
| `dialect.BuiltinType` | 24 giá trị, bảng `builtinInfos` là mảng song song theo thứ tự ("order must match the const block" — comment ở `dialect.go:96`): thêm một builtin phải chèn đúng vị trí ở hai nơi, compiler không bắt |
| `ast.LiteralKind` | Grammar-closed (hợp lệ), nhưng `literalCarrier` switch theo nó để suy carrier ngữ nghĩa — token kind bị dùng làm carrier kind. `LitImag` bị gộp vào Float; literal lạ **âm thầm thành CarrierInt** (`typemodel.go:55-56, 94-95`) |
| Vector ABI | `vectorSpecs` key theo **tên chuỗi** "Vector2"/"Vector3", trục là chuỗi "X"/"Y"/"Z" so tay (`emit.go:1105-1121`), lại switch theo tên ở `emitVectorValue` (2218) và `zeroValue` (2601): cùng một tri thức ở 4 chỗ. Quaternion không có spec → constructor âm thầm unsupported |
| Operator semantics | 4 bảng như mục S8 |

### 8.3 Luật chống bloat cho v3 (đưa vào thiết kế, có cơ chế bắt buộc)

1. **Hai loại tập, hai cách đối xử.**
   - *Grammar-closed* (token kinds, AST node kinds, statement forms — hữu
     hạn theo GRAMMAR): enum được phép; mọi switch bắt buộc có
     `default` → diagnostic, và archguard kiểm tra có fixture cho từng variant.
   - *Semantics-open* (carrier, storage type, ABI intrinsic, operator): cấm
     enum + switch. Chỉ được là **hàng dữ liệu trong descriptor**
     (`CarrierSpec` sở hữu pin/zero/encode/decode/numeric/boxed/runtimeCast
     như V1 D-050). Thêm carrier = thêm một hàng + một fixture, không sửa
     một dòng code điều khiển nào.
2. **Cấm god-struct theo payload.** `Symbol` tách thành `SymbolID` +
   payload interface sealed theo kind; `TypeInfo` tách thành variant theo
   class (`ScalarType{CarrierID}`, `NamedType{SymbolID, Args}`,
   `FuncType{Sig}`, `AliasType{Op, Alts}`); `ir.Expr`/`Stmt` dùng payload
   struct theo kind qua constructor duy nhất. Thêm kind mới là thêm một
   struct nhỏ + một case, không thêm field vào struct cũ.
3. **Field provenance + ratchet.** Mỗi field của struct lõi phải có
   producer và consumer ghi trong inventory này. Archguard có danh sách
   field-count cho phép theo struct; tăng số lượng field làm build đỏ
   cho tới khi inventory được cập nhật có chủ đích. Slap thêm field
   không còn là hành động âm thầm.
4. **Không default âm thầm cho vocabulary mở.** Carrier/literal lạ ⇒
   diagnostic. Default chỉ tồn tại khi spec nói (vd enum rỗng → int là
   luật trong descriptor, có fixture), không bao giờ là nhánh `default`
   nuốt mọi giá trị chưa biết.
5. **Tên chuỗi chỉ sống ở biên.** Parser và loader được dùng tên; qua sema
   chỉ còn ID typed. Archguard cấm literal tên type (`"BigFloat"`,
   `"Vector2"`…) ngoài `dialect`/frontend/toolchain.
6. **Checklist khi gặp form mới từ corpus** (thay cho phản xạ thêm nhánh):
   form này là grammar-closed (thêm enum variant + fixture), hay hàng dữ
   liệu mới (thêm hàng descriptor + fixture), hay Ref kind mới (sema +
   emit exhaustive + hàng inventory)? Không có lựa chọn thứ tư là
   "thêm field vào struct cũ".

## 9. Bản đồ V2 liên quan (chỉ phần đáng học)

| Package | Học gì | Trạng thái ở v2.5/v3 |
|---|---|---|
| `parity` | Canonical comparator schema-guided + alpha-renaming ID-space, test-only (`parity/doc.go`) | v2.5 chưa có → v3 TP-G adopt |
| `session/corpus_parity_test.go` + `lab/stock-oracle` | Accept/reject matrix pin codes/spans/fileCount/manifestPaths, sinh bằng script chạy stock trên fixture cô lập, từ chối full project | v2.5 oracle đếm diag → v3 adopt mẫu này cho rule fixtures |
| `emit/{caller,control,graph,operators,values,manifest,dependency}.go` | Tách trách nhiệm theo file | v3 adopt cấu trúc này |
| `dialect/{descriptor,lookup,opcodes,idfields}.go` + `emit/pins.go` | Descriptor + Lookup + ValidatePins fail-closed | v2.5 descriptor chết (chưa nạp ở §7 S6) → v3 adopt + bắt buộc nạp |
| `diag` | Collector duy nhất, mã đăng ký, không parse text ngược | v2.5 có `contract.Collector` nhưng chưa Sort/đăng ký → v3 hoàn thiện |
| `config/archguard_test.go` | Khóa DAG bằng `go/ast`, edge mới phải có lý do | v2.5 archguard dùng tìm chuỗi → v3 adopt bản AST |
| `policy` | ID/ABI policy tập trung + locking test | Gộp vào `dialect`+`alloc` ở v3 |
| `blobstore` | IO boundary duy nhất, quota/eviction, publish nguyên tử, try-lock | Seam cache ở phase sau (design §7) |
| `sema`/`bind`/`lower` | — | **Reject**: simulation không đạt parity; v3 dùng V1 làm gốc |
