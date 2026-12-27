# Phase 4.5 - Compiler V2 Strangler/Rebuild Plan (OB56)

- **Date:** 2026-12-18
- **Status:** Proposed (after r7; plantsvspet 1 diff remains)
- **Goal:** đưa compiler OB56 tới ~90% đúng với stock theo bằng chứng, đồng thời có kiến trúc chuyên nghiệp/generic để người khác bảo trì/mở rộng. Tối ưu hiệu năng chỉ làm khi không làm mờ tính đúng và ưu tiên sau correctness.
- **Non-goals:** đổi target ABI/OB56, copy decompile vào production, vá theo tên project/graph, hoặc mở Preview/Publish local cache trước khi qua gate.

## 1. Tại sao parser/lexer/grammar đúng vẫn lệch

Stock compiler là pipeline nhiều pha có trạng thái, không phải `parse -> emit bytes`. Bằng chứng REA/Ghidra/probe đã chốt:

| Pha (stock)                   | Bằng chứng REA/Ghidra                                                                                                                                                                                                                                                                                                         | Quyết định thực sự                                                                          | Hệ quả nếu chỉ làm parser/AST                                                                               |
| ----------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------- |
| Parse (ANTLR `FCG.g4/FCC.g4`) | Grammar + tree node types; hex-float drift đã thấy ở lexer.                                                                                                                                                                                                                                                                   | Cây cú pháp, literal token.                                                                 | Chỉ sửa được lỗi cú pháp (vd hex float).                                                                    |
| Thu thập symbol/type          | `EnterGraphDecl @0x879060` (`FCCompiler.go:964`) chỉ đăng ký tên graph vào `refScriptMapping`/check trùng, không cấp ID. `_MergeAlias @0x8251c0` (`AliasCompilerHelper.go:114`) khi tạo alias/type node mới gán `id = DAT_00f384c8 + 1` rồi ghi lại counter toàn cục.                                                         | Đăng ký tên, merge alias/type tree, cấp script/derived type ID theo thứ tự/state.           | ID sai/missing cho type chưa khai báo (`plantsvspet` local `entity<Client_UIWeather graph>` = stock ID 22). |
| Bind/resolve                  | `FCGCallArgTypeCheck @0x855c20` (mode + expected type + `SetExpectedType` + default arg); `assignmentCheckWithContext @0x8319a0` (phân nhánh theo dst/src TypeID, string/int64/BigFloat/list/map/enum/entity); `ParseIdentifier/ParseVarModifyExpr/ParseTypeCast/ParseNumber` (0x8664a0/0x830200/0x832fc0/0x894a20/0x8a3100). | Overload, carrier, implicit conversion, literal boxing, cast validity, lvalue/type operand. | "Parse được" nhưng sai TypeID/carrier/slot/wire (W-01..W-09).                                               |
| Post-validate/lowering        | `CheckControlFlowLaws @0x854a80`; build body/index/return/call (`0x860900/0x867b20/0x861bc0/0x862e00/0x85ea60/0x85eb40/0x85ec20`).                                                                                                                                                                                            | Luật return/control-flow, chọn nhánh index/call, materialize IR có kiểu.                    | Chấp nhận source invalid hoặc emit wire sai.                                                                |
| Emit/pack                     | `Pack*` dùng ID/slot đã resolve.                                                                                                                                                                                                                                                                                              | Serialize bytes.                                                                            | Mọi quyết định sai ở trên thành diff byte.                                                                  |

Kết luận: grammar đúng là cần nhưng chỉ là tầng nhỏ. ~90% độ đúng đến từ **mô hình semantic + allocation + ABI binding**.

## 2. Hiện trạng đo được (2026-12-18, sau r7)

### 2.1 Gate đã xanh

- `crafttool verify`: OK.
- Corpus + reject parity: OK.
- Project parity (stock 3349e38d / OB56): PlantsVsZombiesFCC 323/323, DigAPet 257/257, fish-it 526/526, LethalRun 116/116, StealAPet 301/301 equal.
- Còn lại: `plantsvspet` 1 diff graph (`Client_WeatherMgr.fcg`, local `uiWeather` type operand stock `22` vs candidate derived ID) — diff cấp phát/binding ID, không phải grammar.

### 2.2 Nợ cấu trúc (đo bằng `rg` trên production)

| Nhóm nợ                                                                      |                                                             Số liệu | Rủi ro                                                                  |
| ---------------------------------------------------------------------------- | ------------------------------------------------------------------: | ----------------------------------------------------------------------- |
| Mirror name lookup (`TypesByName[`, `EnumsByName[`, `APIsByFile[`)           |                                                          32 / 7 / 8 | Bypass identity đã resolve; dễ lệch khi thêm type/API.                  |
| Tái dựng shape từ spelling (`cleanType`, `findTypeShape`, `typeIDOf(`)       |                                                           6 / 3 / 2 | Trùng logic binder; nguồn fallback text.                                |
| Nhánh theo string kind (`int64/string/Number/BigFloat/Type/Property`)        |                                                        9/12/5/7/2/1 | Luật ABI nằm rải rác.                                                   |
| Bảng intrinsic theo tên (`collectionAPIs`, `vectorExpressions`, `uniqueAPI`) |                                                           6 / 6 / 4 | Cần thiết vì mirror không có chữ ký, nhưng phải REA-pin và gom một chỗ. |
| Comparator/witness riêng lẻ                                                  |                                    6 bind pass + type-operand plans | Mỗi loại ID mới = thêm một witness; dấu hiệu patchwork.                 |
| Mismatch cấp phát ID                                                         |                  stock counter/order-state vs candidate hash-stable | Undeclared IDs lộ diff số; comparator phải vá.                          |
| Adapter EditorGen heuristic                                                  | prefix `EResKey*`, `blobID` prefix+path, force-export theo listener | Chưa probe đủ biên.                                                     |

### 2.3 Điểm nóng code (file production lớn)

`emitgraph.go` 28k, `parity_compare.go` 22k, `emit.go` 19k, `l2_graph_cache.go` 17k, `manifest.go` 17k, `index.go` 15k, `cache_codec.go` 14k, `binding.go` 13k, `source_types.go` 13k, `emit_lower.go` 13k, `canonical.go` 12k. Ranh giới bind/emit/witness đang chồng.

## 3. Mục tiêu kiến trúc (đích đến)

Không phải "nhiều file hơn", mà là **một chiều dữ liệu rõ**:

```text
source (.fcg/.fcc) + EditorGen + builtin mirror
  -> Parse (AST)
  -> Index/Symbol (declarations, scopes, aliases, imports)
  -> Bind/Resolve (typed IR nodes, resolved overloads, carriers, conversions)
  -> Type/ID Plan (one binding-key registry, allocation policy)
  -> Lower (control-flow/literal/call/index/collection canonical forms)
  -> Emit (wire graph/assembly/manifest/resources)
  -> Verify (self-check) / Compare (oracle gate only)
```

### 3.1 Ranh giới module đề xuất

| Module (đích)                           | Trách nhiệm                                                                                             | Không được làm                                  |
| --------------------------------------- | ------------------------------------------------------------------------------------------------------- | ----------------------------------------------- |
| `compiler/internal/front` (parse/index) | Parse AST, project index, file graph, import resolution.                                                | Không quyết định TypeID/carrier.                |
| `compiler/internal/semantic`            | Scope, symbol table, overload resolution, assignability/cast rules, type shape inference.               | Không encode wire field numbers.                |
| `compiler/internal/ir`                  | Typed IR node (`Expr`, `Stmt`, `Call`, `LValue`, `TypeRef/Shape`).                                      | Không chứa text fallback.                       |
| `compiler/internal/layout` (idplan)     | Một `BindingKey` registry + allocator policy (stock-order hoặc declared metadata, theo S3).             | Không có witness comparator riêng theo loại ID. |
| `compiler/internal/lower`               | Chuẩn hoá literal/cast/collection/index/string-concat/branch về dạng emit được.                         | Không gọi mirror name lookup ad-hoc.            |
| `compiler/internal/emit`                | Chỉ map IR đã resolve -> compwire Msg/bytes.                                                            | Không resolve overload/cast/ID.                 |
| `compiler/internal/abi`                 | Bảng ABI đã pin bằng REA/mirror (scalar IDs, opcode, carrier, intrinsic signatures, conversion matrix). | Không suy luận từ tên project.                  |
| `compiler/internal/oracle` (test-only)  | So sánh stock, witness bind-by-key, diff report.                                                        | Không tham gia đường emit production.           |

Repo hiện là package đơn `internal/compiler`; strangler có thể bắt đầu bằng tách file + type nội bộ trước, rồi tách package khi biên đã sạch.

## 4. Bằng chứng còn thiếu (REA/Ghidra) để chốt 90%

Các điểm này phải có evidence trước khi code lớn:

| ID   | Câu hỏi                                                                                         | Hàm/điểm REA cần đọc                                                                                                                                        | Quyết định bị chặn                   |
| ---- | ----------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------ |
| R-01 | Script/entity-graph local type ID (`plantsvspet` ID 22) được cấp ở đâu, theo thứ tự nào?        | `_MergeAlias` callers, TypeTree build/add, graph compile order (`CompileAll`/`compileFCGFiles`/graph decl loop), nơi gán type cho param/local entity graph. | S3 allocation policy.                |
| R-02 | Derived func/container IDs không khai báo: stock cấp khi nào?                                   | Hàm cấp ID type mới trong TypeTree/TypeFactory; callsites từ bind/lower.                                                                                    | S3 + xoá witness func field đặc thù. |
| R-03 | Quy tắc export EditorGen đầy đủ?                                                                | `_IsExportGraph`, resource pack/manifest path, `EResKey*` handling, param-type force export.                                                                | S5 adapter.                          |
| R-04 | Default arg / variadic / generic bound ở mọi call mode?                                         | `FCGCallArgTypeCheck` nhánh default/variadic/generic; callsites đặc biệt.                                                                                   | S1/S2 call resolver completeness.    |
| R-05 | Luật `TypeID` cho type-operand/listener/member-ref ở mọi context?                               | `parseTypeRefExpr*`, `parse_var_modify`, `parse_listener_*`, `PackExprNodeForType`.                                                                         | S2/S1 type operand plan.             |
| R-06 | Control-flow legality đầy đủ (missing return/branch reachability)?                              | `CheckControlFlowLaws`, return stmt validation.                                                                                                             | lower/validate parity.               |
| R-07 | Canonicalization/packing order của stock cho field/list không có trong schema witness hiện tại? | `Pack*` cho assembly/graph lists, deterministic order sites.                                                                                                | canonical/diff stability.            |

Nguyên tắc: mỗi R-0x xong phải có entry E-0xx (địa chỉ + source file + rule rút ra + fixture/probe).

## 5. Lộ trình strangler (làm từng bước, luôn có gate)

### S0 - Baseline freeze (ngay)

- **Code:** không đổi behavior.
- **Việc:** chốt baseline parity artifacts cho 6 project (5 equal + plantsvspet known diff), lưu manifest hash ngoài git; thêm script tái chạy nhanh.
- **Gate:** reproduce đúng kết quả hiện tại.
- **Thoát:** baseline có thể so sánh trước/sau từng slice.

### S1 - Một BindingKey registry dùng chung (đòn bẩy lớn nhất)

- **Vấn đề:** 6 witness bind pass + emitter alloc đang là hai bộ luật.
- **Thiết kế:** `BindingKey{Space, Kind, OwnerKey, Name, SignatureShape}`; builder dùng chung bởi emitter và oracle compare. Key là dữ liệu cấu trúc, không dùng display string thô.
- **Code:**
  - thêm `binding_key.go` (builder + canonical signature);
  - đổi `alloc`/`symbol_phase` cấp derived ID qua builder;
  - đổi `parity_compare`/`type_operand_witness` bind theo key index;
  - xoá bind pass đặc thù khi key coverage đủ.
- **Gate:** 5 project đang equal vẫn equal; plantsvspet không tệ hơn; `crafttool verify` xanh.
- **Ước lượng rủi ro:** trung bình; dễ rollback vì chỉ chạm binding layer.

### S2 - Typed IR + shape từ binder (bỏ parse spelling)

- **Vấn đề:** shape/type tái dựng từ string (`cleanType/findTypeShape`).
- **Thiết kế:** binder trả `TypedExpr/TypedStmt/TypedLValue` có `TypeRef{Kind, Args, EntityKey, FuncSig, Raw}`; lower/emit chỉ đọc shape.
- **Code:**
  - tạo `ir.go`/`type_ref.go`;
  - chuyển `bindOperand/bindCall/bindCast` trả typed IR;
  - chuyển `emit_lower.go`/`emitgraph.go` sang consume IR;
  - để `cleanType/findTypeShape` chỉ ở compatibility shim cho debug.
- **Gate:** corpus + reject + 6 project parity.
- **Lợi ích:** xóa nguyên nhân "vá thêm một nhánh string nữa".

### S3 - Chốt cấp phát ID (quyết định bằng REA R-01/R-02)

- **Vấn đề:** stock counter/order-state vs candidate hash-stable.
- **Lựa chọn (chọn sau evidence):**
  - **A. Reproduce stock order:** cấp ID tuần tự theo cùng thứ tự compile/merge/type-tree. Đúng byte-for-byte nhưng nhạy thứ tự.
  - **B. Fully declared/bindable IDs:** mọi derived/script/entity-graph type được materialize có metadata key để loader/compare bind theo key; số ID không còn là semantic.
- **Khuyến nghị:** ưu tiên B nếu không phá runtime/loader OB56; nếu B không được, làm A nhưng vẫn giữ BindingKey làm nguồn sự thật.
- **Gate:** plantsvspet 323/323 equal; không còn comparator đặc thù cho script-type local.

### S4 - ABI table hóa (generic, không rải rác)

- **Vấn đề:** luật ABI nằm trong if/else.
- **Code:** gom vào `abi/` (data + test):
  - scalar IDs/opcodes (đã có nền),
  - conversion matrix (ID pair đã probe),
  - numeric domains,
  - intrinsic signatures (List/Map/Vec/Str/NewList/NewMap) với REA evidence,
  - carrier rules cho literal/index/call return.
- **Gate:** bảng có test "missing entry => fail"; parity không đổi.

### S5 - EditorGen adapter chuẩn hóa (R-03)

- **Code:** thay heuristic prefix bằng luật đã probe; tách `editorgen` package rõ input/output.
- **Gate:** editorgen fixtures + real projects có EditorGen.

### S6 - Dọn comparator thành oracle-only

- **Vấn đề:** comparator đang mang logic "sửa nghĩa".
- **Code:** comparator chỉ bind theo BindingKey/index công khai; không suy luận kiểu từ tên file/field đặc thù ngoài key builder chung.
- **Gate:** diff report vẫn đọc được; không còn pass bind mang tính vá.

### S7 - Hiệu năng sau correctness

- Chỉ sau S1-S3 xanh: profile compile/parity, tối ưu parse cache/L2/index.
- Không đổi key/ABI/hash input semantics khi tối ưu cache.

## 6. Đề xuất "đập đi xây lại" có kiểm soát

Có thể rebuild, nhưng theo strangler nội bộ (không big-bang mù):

1. **Giữ nguyên contract ngoài:** `compiler/contract`, `compiler/backend`, CLI, cache key schema versioning.
2. **Tạo lõi mới song song:** `semantic + ir + layout + lower + emit` (tên gói có thể điều chỉnh theo repo thực tế).
3. **Cổng một chiều:** frontend chỉ tạo AST/index; semantic chỉ tạo typed IR; emit chỉ ăn IR đã resolve.
4. **Cutover theo lát cắt:** chuyển từng đường (literal/cast/call/index/collection/entity) sang IR mới, giữ đường cũ chỉ đến khi parity xanh.
5. **Xóa code cũ khi hết đường đi:** cấm giữ "fallback text" sau khi slice đó có gate.
6. **Oracle song song:** stock compare là cổng bắt buộc; không chấp nhận "gần đúng".

Điều này cho "rebuild" thực chất nhưng không mất khả năng kiểm chứng.

## 7. Definition of Done cho "90% đúng"

- 6/6 project smoke/parity mục tiêu equal (bao gồm plantsvspet).
- Corpus + reject parity xanh.
- Mọi luật ABI nhạy cảm có evidence (E-xxx) hoặc test fixture trích từ probe.
- Không còn bind pass comparator theo loại ID đặc thù; chỉ còn binding-key/index chung.
- Không còn suy luận semantic từ text spelling ở đường emit/bind chính.
- `crafttool verify` xanh; docs (EVIDENCE/DECISIONS/CHANGELOG) cập nhật.
- Thêm loại cú pháp/ABI mới chỉ cần sửa 1 nơi ở ABI + 1 nơi ở semantic/lower, không vá comparator.

## 8. Việc làm ngay (đề xuất thực thi)

1. **REA R-01/R-02**: trace cấp ID type tree/alias/graph-local entity type (đóng plantsvspet bằng bằng chứng).
2. **Thiết kế S1 BindingKey** (doc + skeleton type, chưa đổi behavior).
3. **S1a**: chuyển func-derived ID (vừa xong) sang builder chung làm mẫu.
4. **S1b**: chuyển assembly field/return/receiver/event/generic/typeof.
5. **S2**: đưa TypeRef/TypedIR vào biên bind->emit cho call/cast/index trước.
6. **S3**: chốt allocation policy theo kết quả R-01/R-02.
7. Mỗi bước: chạy parity target + full gate; commit nhỏ; evidence append-only.

## 9. Rủi ro và kiểm soát

| Rủi ro                           | Kiểm soát                                                                           |
| -------------------------------- | ----------------------------------------------------------------------------------- |
| Tái hiện sai thứ tự cấp ID stock | Chỉ chọn A sau khi có trace R-01/R-02; nếu không đủ bằng chứng dùng B.              |
| Refactor làm vỡ parity đang xanh | Baseline freeze S0; chạy 5 project equal sau mọi slice.                             |
| Overfit comparator               | Comparator chỉ được bind bằng BindingKey chung; cấm thêm tên field/project đặc thù. |
| Mirror/EditorGen drift           | Hash pin + schema guard + probe biên R-03.                                          |
| Tối ưu làm mờ bug                | Không tối ưu trước S1-S3; profile sau correctness.                                  |
