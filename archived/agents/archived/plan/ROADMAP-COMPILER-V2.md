# ROADMAP - Compiler V2 (OB56) / Toolchain

- **Ngày:** 2026-12-18
- **Trạng thái:** Active proposal (nguồn thực thi cho giai đoạn tới)
- **Phạm vi:** compiler backend OB56 (`compiler/internal/compiler`, `compiler/internal/compwire`, `compiler/contract`, `compiler/backend`) + wrapper/CLI/tooling + tích hợp EditorGen/Studio.
- **Ràng buộc:** không copy decompile vào production; không vá theo tên project/graph; mọi luật nhạy cảm phải có evidence (REA/Ghidra/probe) + fixture/gate; raw REA/probe để ngoài git (`evidence/oracle/...`).

## 0. Baseline hiện tại (điểm xuất phát)

### 0.1 Gate/Parity đã đo

- `crafttool verify`: OK.
- Corpus + reject parity: OK.
- Project parity (stock `fccompile_external_OB56.exe`, hash `3349e38d...`, OB56): PlantsVsZombiesFCC 323/323, DigAPet 257/257, fish-it 526/526, LethalRun 116/116, StealAPet 301/301 = **equal**.
- Còn lại: `plantsvspet` 1 diff graph `Script/Player/Client_WeatherMgr.fcg` (local `uiWeather: entity<Client_UIWeather graph>`, stock type operand ID `22`, candidate derived/intern ID).

### 0.2 Kết luận quan trọng về `plantsvspet`

Diff này **không phải** do chưa rebuild EditorGenLib bằng GUI.

- Bằng chứng parity: stock và candidate chạy trên cùng workspace staged (`Assets` + `EditorGen`) rồi mới compare (`compiler/internal/compiler/parity_test.go`, `assertParityWithStock`/mode matrix). Snapshot EditorGen giống nhau cho cả hai bên.
- Bằng chứng REA: `EnterGraphDecl @0x879060` (`fcg_parser/src/FCCompiler.go:964`) chỉ đăng ký tên graph vào `refScriptMapping` và check trùng tên; **không cấp ID**. `_MergeAlias @0x8251c0` (`fcg_parser/src/AliasCompilerHelper.go:114`) khi tạo alias/type node mới gán `id = DAT_00f384c8 + 1` rồi ghi lại counter toàn cục.
- Suy luận: ID `22` là ID type-tree/script theo trạng thái compile/merge của stock. Candidate rơi sang derived ID vì binding/allocation chưa cùng mô hình stock. Đây là bài toán R-01/S3.

### 0.3 Vì sao parser/lexer/grammar đúng vẫn lệch

Stock compiler là pipeline 5 pha có trạng thái:

| Pha                    | Bằng chứng REA/Ghidra                                                                                                                                                                                                                                                                                                                                                                                                             | Quyết định                                                                                   | Lỗi khi làm nửa vời                        |
| ---------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- | ------------------------------------------ |
| Parse                  | `FCG.g4/FCGLexer.g4/FCGParser.g4` regen ANTLR 4.9.3; `HEX_FLOAT_LIT` fix (E-032). `parser.Source` tái dùng lexer/parser/prediction tables (`compiler/internal/compiler/parser/source.go`).                                                                                                                                                                                                                                        | Cây cú pháp/token.                                                                           | Chỉ lỗi cú pháp.                           |
| Symbol/type collection | `EnterGraphDecl @0x879060`; `_MergeAlias @0x8251c0` counter `DAT_00f384c8` (E-038).                                                                                                                                                                                                                                                                                                                                               | Đăng ký symbol, merge alias/type tree, cấp node ID theo order/state.                         | Sai/missing type ID (plantsvspet).         |
| Bind/resolve           | `FCGCallArgTypeCheck @0x855c20` (mode+expected type+default arg, E-020); `assignmentCheckWithContext @0x8319a0` (E-019/E-021/E-022); `ParseIdentifier @0x8664a0`; `ParseVarModifyExpr @0x830200`; `parse_var_modify @0x867b20/0x861bc0/0x862e00`; `parse_index_call @0x860900`; `parse_branch/loop/trigger @0x85ea60/0x85eb40/0x85ec20`; `ParseTypeCast @0x832fc0`; `ParseNumber @0x894a20/0x8a3100` (E-023..E-028/E-033..E-036). | Overload, conversion, carrier, literal boxing, lvalue/type operand, call/index/branch shape. | Parse được nhưng sai TypeID/carrier/slot.  |
| Post-validate/lowering | `CheckControlFlowLaws @0x854a80` (E-026).                                                                                                                                                                                                                                                                                                                                                                                         | Return/control-flow legality, canonical lowering.                                            | Invalid code được chấp nhận hoặc wire sai. |
| Emit/pack              | `Pack*` dùng ID/slot đã resolve.                                                                                                                                                                                                                                                                                                                                                                                                  | Serialize wire bytes.                                                                        | Quyết định sai phía trên thành byte diff.  |

Kết luận: grammar đúng là cần nhưng nhỏ; độ đúng chủ yếu đến từ semantic + allocation + ABI binding.

## 1. Nợ cấu trúc cần trả (đo thực tế)

Đo bằng `rg` trên production (`compiler/internal/compiler`, `compiler/internal/generation`, `compiler/internal/validate`, trừ parser generated/tests):

| Nợ                                                                            |                                                                                                                                                                                                                        Số liệu | Vì sao nguy hiểm                                       |
| ----------------------------------------------------------------------------- | -----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------: | ------------------------------------------------------ |
| Mirror name lookup (`TypesByName[`, `EnumsByName[`, `APIsByFile[`)            |                                                                                                                                                                                                                     32 / 7 / 8 | Bypass identity đã resolve; dễ lệch khi thêm type/API. |
| Shape tái dựng từ spelling (`cleanType`, `findTypeShape`, `typeIDOf(`)        |                                                                                                                                                                                                                      6 / 3 / 2 | Trùng logic binder; tạo fallback text.                 |
| String-kind ABI (`== "int64"/"string"/"Number"/"BigFloat"/"Type"/"Property"`) |                                                                                                                                                                                                                   9/12/5/7/2/1 | Luật ABI rải rác, khó audit.                           |
| Intrinsic theo tên (`collectionAPIs`, `vectorExpressions`, `uniqueAPI`)       |                                                                                                                                                                                                                      6 / 6 / 4 | Phải gom và REA-pin; không để rải rác.                 |
| Comparator/witness patchwork                                                  |                                                                                                                                                                                               6 bind pass + type-operand plans | Mỗi loại ID mới thêm một witness; gốc chắp vá.         |
| Cấp phát ID                                                                   |                                                                                                                                                                             stock counter/order-state vs candidate hash-stable | ID undeclared lộ diff số.                              |
| File nóng                                                                     | `emitgraph.go` 28k, `parity_compare.go` 22k, `emit.go` 19k, `l2_graph_cache.go` 17k, `manifest.go` 17k, `index.go` 15k, `cache_codec.go` 14k, `binding.go` 13k, `source_types.go` 13k, `emit_lower.go` 13k, `canonical.go` 12k | Ranh giới bind/emit/witness chồng.                     |

## 2. Mục tiêu kiến trúc đích (compiler backend v2)

### 2.1 Data flow một chiều

```text
.fcg/.fcc + EditorGen + builtin mirror
  -> front: parse + index + imports
  -> semantic: symbols/scopes/overload/cast/type inference
  -> ir: TypedExpr/TypedStmt/TypedLValue/TypeRef (no text fallback)
  -> layout/idplan: BindingKey registry + allocation policy
  -> lower: canonical literal/cast/call/index/collection/branch/return
  -> emit: IR resolved -> compwire Msg/bytes
  -> oracle(test-only): stock compare/bind-by-key diff
```

### 2.2 Ranh giới module

| Module          | Trách nhiệm                                                                                                     | Cấm                                   |
| --------------- | --------------------------------------------------------------------------------------------------------------- | ------------------------------------- |
| `front`         | Parse AST, project index, file graph, import resolution.                                                        | Quyết định TypeID/carrier.            |
| `semantic`      | Scope/symbol/overload/assignability/cast/literal typing.                                                        | Encode wire field numbers.            |
| `ir`            | Typed IR + TypeRef/Shape + source loc.                                                                          | Text fallback suy nghĩa.              |
| `layout`        | BindingKey + ID allocation policy + namespace ownership.                                                        | Witness comparator theo từng loại ID. |
| `lower`         | Chuẩn hoá control-flow/call/index/collection/cast/literal.                                                      | Mirror name lookup ad-hoc.            |
| `emit`          | IR đã resolve -> wire/msg/manifest/resource.                                                                    | Resolve overload/cast/ID.             |
| `abi`           | Bảng REA/mirror-pinned: scalar IDs, opcodes, conversion matrix, numeric domains, intrinsic signatures/carriers. | Suy luận từ tên project.              |
| `oracle` (test) | Compare stock/candidate, diff report.                                                                           | Tham gia production emit.             |

### 2.3 Quy tắc kiến trúc

- Mỗi luật ABI mới phải có: evidence (E-xxx) + test.
- Emit không được "đoán nghĩa".
- Comparator/oracle không được "vá nghĩa"; chỉ bind theo key/index chung.
- Thêm feature chỉ sửa `abi` + `semantic/lower` (+ emit mapping nếu có wire mới), không thêm special-case project.

## 3. Roadmap tổng quan (end-to-end)

## Track A - Compiler correctness (P0, đang chặn)

### A0. Baseline freeze

- Lưu baseline parity 6 project (5 equal + plantsvspet known diff), log môi trường/compiler hash.
- Gate: reproduce được y hệt.

### A1. REA/Ghidra questions phải chốt

| ID   | Câu hỏi                                                                           | Hàm/điểm REA                                                                                                                                     | Chốt gì                               |
| ---- | --------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------- |
| R-01 | Graph-local entity/script type ID (plantsvspet ID 22) cấp ở đâu, theo thứ tự nào? | callers `_MergeAlias @0x8251c0`, TypeTree build/add/register, `CompileAll`/graph decl/type merge path, chỗ gán type cho param/local entity graph | S3 allocation policy; fix plantsvspet |
| R-02 | Derived func/container IDs không khai báo cấp khi nào?                            | TypeTree/TypeFactory alloc + bind/lower callsites                                                                                                | Bỏ witness đặc thù func               |
| R-03 | Luật export EditorGen đầy đủ?                                                     | `_IsExportGraph`, resource pack/manifest, xử lý `EResKey*`, param-type force export                                                              | S5 EditorGen adapter                  |
| R-04 | Default/variadic/generic ở mọi call mode?                                         | nhánh `FCGCallArgTypeCheck @0x855c20`                                                                                                            | call resolver completeness            |
| R-05 | Luật type-operand/listener/member-ref TypeID?                                     | `parseTypeRefExpr*`, `parse_var_modify @0x867b20/0x861bc0/0x862e00`, `parse_listener_*`, `PackExprNodeForType`                                   | type operand / event binding          |
| R-06 | Control-flow legality đầy đủ?                                                     | `CheckControlFlowLaws @0x854a80` và return/branch validation                                                                                     | lower/validate                        |
| R-07 | Canonical pack/order còn lại?                                                     | `Pack*` assembly/graph lists/fields                                                                                                              | canonical/diff stability              |
| R-08 | Parser prediction/error-recovery có khác mặc định?                                | entry parse FCG/FCC, mode SLL/LL fallback, error strategy                                                                                        | chỉ làm nếu có fixture khác biệt      |

Mỗi R-xx xong phải có: raw text/bundle ngoài git, entry E-0xx trong `.agents/memory/EVIDENCE.md`, fixture/probe hoặc quyết định "không cần đổi".

### A2. S1 - BindingKey chung (đòn bẩy lớn nhất)

- Thiết kế `BindingKey{Space, Kind, Owner, Name, SignatureShape, Discriminator}`.
- Builder dùng chung: emitter alloc + oracle compare.
- Chuyển dần: func-derived IDs (đã có nền) -> assembly field -> return -> receiver -> event/generic -> typeof/type-operand.
- Xóa comparator bind pass đặc thù khi key coverage đủ.
- Gate: 5 project equal giữ nguyên; plantsvspet không tệ hơn; `crafttool verify` xanh.

### A3. S2 - Typed IR + TypeRef/Shape

- Thêm `TypeRef/Shape` + typed nodes (`Expr/Stmt/LValue/Call/Cast/Index/...`).
- Binder trả typed IR; lower/emit không parse type string.
- `cleanType/findTypeShape` chỉ còn shim debug, rồi xóa.
- Gate: corpus+reject+6 project.

### A4. S3 - Cấp phát ID (quyết định bằng R-01/R-02)

- Option A: tái hiện order/counter stock (đúng nếu chứng minh đủ).
- Option B: mọi derived/script/entity-graph type đều bindable bằng metadata key (ưu tiên nếu OB56 chấp nhận).
- Không special-case `Client_UIWeather`/ID `22`.
- Gate: `plantsvspet` equal.

### A5. S4 - ABI table hóa

- Gom scalar/opcode/conversion/numeric domain/intrinsic signatures/carrier rules vào `abi` + tests.
- "Missing ABI entry => fail test" cho case đã biết.
- Gate: parity không đổi.

### A6. S5 - EditorGen adapter chuẩn hóa

- Chốt R-03, thay heuristic prefix bằng luật probe.
- Gate: editorgen fixtures + real projects.

### A7. S6 - Comparator oracle-only

- Comparator chỉ bind bằng BindingKey/index chung.
- Diff report giữ đọc được.
- Gate: không còn bind pass vá nghĩa.

## Track B - Compiler backend v2 structure (P1, sau A có gate)

### B1. Package/module split (strangler)

- Tách theo ranh giới 2.2 trong `internal/compiler` trước (file/type boundary), sau đó tách package khi biên sạch.
- Không di chuyển `contract/backend` contract ra ngoài trừ khi cần versioned.

### B2. Incremental/IR/cache/parallelism có interface

- Parse cache: key theo source digest + grammar version.
- Graph IR/L2: key theo graph semantic inputs + ABI/profile hashes.
- Project index invalidation: file graph + import graph.
- Parallel scheduler: deterministic merge, không chia sẻ mutable state.

### B3. Diagnostics/provenance

- Diagnostic mang `file/line/col/code/phase/evidence-id?`.
- Debug dump IR/layout có thể bật bằng flag (dev-only).

## Track C - Wrapper / CLI / Tooling (P1)

- CLI mỏng, contract-driven (`crafttool`).
- Wrapper adapter: compile/stock oracle/cache/report tách module.
- Lệnh chuẩn: `verify`, `parity`, `probe-oracle`, `snapshot-inspect`, `editorgen-generate` (khi có).
- Không nhét luật semantic vào wrapper.

## Track D - EditorGen tự sinh (P1, giảm phụ thuộc GUI)

- Mục tiêu: không cần mở Craftland Editor GUI để rebuild EditorGenLib.
- Dùng R-03 + snapshot thực tế để thiết kế generator/adapter.
- Gate: output bindable/parity với snapshot stock/editor cho project mẫu.

## Track E - WASM / app.asar / Studio integration (P2)

- Chờ Track A xanh + contract ổn định.
- Merge branch `app.asar/wasm` sau khi có boundary rõ:
  - compiler core (Go/WASM) nhận contract input/output;
  - host adapter (Studio/app.asar/wrapper) chỉ IO/UI.
- Gate: parity giữ nguyên, smoke compile trong host.

## Track F - Performance / Release (P2)

- Chỉ tối ưu sau correctness.
- Profile hotspots (parse/bind/lower/emit/cache IO).
- Cache hit/invalidation metrics.
- Release gate: matrix parity + reject/mutation + CI + changelog/evidence.

## 4. Thứ tự thực thi khuyến nghị (ngắn gọn)

1. A0 baseline freeze.
2. A1 R-01/R-02 (song song chuẩn bị A2).
3. A2 S1 BindingKey.
4. A3 S2 Typed IR.
5. A4 S3 allocation (theo R-01/R-02).
6. A5/A6 S4+S5.
7. A7 oracle-only.
8. B/C/D (song song có kiểm soát).
9. E merge wasm/app.asar.
10. F perf/release.

## 5. Bước đầu tiên (bắt đầu ngay sau commit plan)

### Step 1A - REA R-01 (plantsvspet ID 22)

- Mở `fccompile_external_OB56.exe` bằng REA.
- Trace callers/consumers của `_MergeAlias @0x8251c0` và luồng cấp type cho graph-local entity (`Client_UIWeather graph` / graph type param-local).
- Tìm nơi counter `DAT_00f384c8` được dùng/copy cho type ID thực tế.
- Ghi `E-039` (hoặc số tiếp theo) với địa chỉ, hàm, rule, raw bundle.

### Step 1B - S1 BindingKey skeleton (không đổi behavior)

- Thêm type `BindingKey` + builder thuần (chưa nối emit) ở `compiler/internal/compiler`.
- Map 1 đường đã có bằng chứng: derived func signature key (đang dùng ở `emit.go`/`parity_compare.go`).
- Test unit cho key canonicalization.
- Chạy parity targeted (`StealAPet`, `plantsvspet`) rồi full 5 project.

### Step 1C - Quyết định S3

- Nếu R-01 cho thấy order/counter rõ và ổn định: cân nhắc A.
- Nếu không đủ ổn định: chọn B (metadata bindable).
- Ghi DECISIONS.

## 6. Definition of Done

- 6/6 project parity equal (kể cả plantsvspet).
- Corpus + reject + verify xanh.
- Luật ABI nhạy cảm có evidence + test.
- Không còn witness comparator theo loại ID đặc thù.
- Không còn semantic text-fallback ở bind/emit chính.
- Có thể thêm cú pháp/ABI mới bằng sửa cục bộ (`abi` + `semantic/lower`).
