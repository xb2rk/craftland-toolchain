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
