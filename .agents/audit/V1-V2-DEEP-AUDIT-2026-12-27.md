# Deep Audit V1 ↔ V2 ↔ Stock — 2026-12-27 (E-070 / DEBT-013)

> Phạm vi: toàn bộ `compiler/` (V1) và `compiler-v2/` (V2), đối chiếu `BuiltinSymbol.json`, `EditorGenSymbol.json`/`EditorGenLib.fcc`, `project.fc-format/docs/GRAMMAR.md`, `compiler/internal/parser/grammar/*.g4`, `mini.stock.*`, và stock `fccompile.exe 3349e38d…`.
> Luật: **diff detects, REA explains**; mọi nhận định kèm `file:line` đã đọc; không hardcode tên project/enum/graph vào core.

## 1. Kết luận

Các audit trước (`PHASE-4-5-DEEP-AUDIT.md`, E-066..E-068) **đúng về phạm vi chúng đo** (frontend 124/124 + 382/382, typed DAG, byte-identity 3 fixture mini, bench, `-race`), nhưng **không bao giờ đo semantic parity V1↔V2 trên project thật**. Kết quả là V2 hiện là _frontend hoàn chỉnh + skeleton bind/lower/emit đúng cho 5 file mini_, còn thiếu ~86,5% binder, ~100% carrier/vector ABI, ~100% EditorGen declaration scope, ~86,5% validator so với V1. `DEBT-005` đã liệt kê đúng các mục này nhưng bị xếp "hoãn" trong khi governance báo "DONE / tất cả gate xanh" → **mở lại thành `DEBT-013` chặn cutover**.

## 2. Quy mô (đếm trực tiếp)

|                   | file `.go` (all / non-test) | dòng (all / non-test) |
| ----------------- | --------------------------: | --------------------: |
| V1 `compiler/`    |                   257 / 193 |   **75.175 / 64.918** |
| V2 `compiler-v2/` |                     89 / 65 |    **12.864 / 9.826** |

| Subsystem                                    |                   V1 |                                     V2 |         Tỷ lệ |
| -------------------------------------------- | -------------------: | -------------------------------------: | ------------: |
| `parser` + `syntax` / `lexer`+`parser`+`ast` |        2.649 + 1.775 |                      871 + 1.970 + 648 | ≈ tương đương |
| `bind`                                       |  **6.333 / 35 file** |                       **853 / 5 file** |    **13,5 %** |
| `carrier` + `bind/vector_expr.go`            |        **651 + 140** |                                  **0** |       **0 %** |
| `loader` (`EditorSnapshot`)                  |            **1.647** | **0** (`toolchain` 278 + `source` 349) |       **0 %** |
| `alloc` / `policy`                           | **655** (topo-order) |                     **204** (per-file) |          31 % |
| `emit` / `emit`+`assembly`                   |            **2.302** |                              589 + 116 |          31 % |
| `validate` (+ `emit/validate.go`)            |        **898 + 131** |                                **140** |    **13,5 %** |
| `studiowrap`                                 |            **1.730** |                                **210** |          12 % |

### 2.1 Giải mã tại sao V1 nhiều hơn V2 ~55.092 dòng (non-test)

| Thành phần                                                                                              |    V1 dòng | Ghi chú                                                                                                               |
| ------------------------------------------------------------------------------------------------------- | ---------: | --------------------------------------------------------------------------------------------------------------------- |
| **Generated ANTLR runtime** `compiler/internal/parser/antlr/`                                           | **13.835** | V2 **không copy** (Hướng 2: hand parser; ANTLR chỉ test-only `//go:build oracle`)                                     |
| **Generated parser/listener** `compiler/internal/parser/gen/` (`fcg_parser.go` **19.679**, +2 listener) | **21.218** | sinh từ `.g4`, không viết tay                                                                                         |
| **Generated lexer** `compiler/internal/parser/lexer/fcg_lexer.go`                                       |      1.320 | sinh từ `.g4`                                                                                                         |
| **→ Tổng generated ANTLR**                                                                              | **36.373** | **56,0 % V1 · 66,0 % toàn bộ delta 55.092**                                                                           |
| V1 **hand parser** (`lexer_hand.go` 957 + `parser_hand.go` 1.263 + `parser_hand_file.go` 429)           |  **2.649** | V2 `lexer` 871 + `parser` 1.970 + `ast` 648 + `grammar` 189 = **3.678** → **frontend viết tay V2 thực ra LỚN HƠN V1** |
| V1 **không gồm ANTLR**                                                                                  | **28.545** | so V2 **9.826** → **delta thật của phần viết tay = 18.719 dòng**                                                      |

→ **Không phải "V1 viết tay giỏi hơn nên dài hơn"**: 2/3 chênh lệch là mã sinh ANTLR bị loại bỏ có chủ đích; **1/3 còn lại (~18,7k dòng) là khoảng cách semantic/infra thật** được chia ở bảng dưới (bind +5,5k, loader/editor +1,6k, emit +1,8k, validate +0,9k, studiowrap +1,5k, blobcodec/incremental/snapshot/cache/generation +5,3k, syntax +1,8k).

## 3. Bảng khác biệt theo chức năng (`file:line`)

| Chức năng                          | V1                                                                                                              | V2                                                                                            | Verdict            |
| ---------------------------------- | --------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- | ------------------ |
| Declaration registry 4 nguồn       | `compiler/internal/bind/declarations.go:54,103,163,212,221`                                                     | `compiler-v2/bind/types.go:354-364` (`scopes`+`bf.Types`)                                     | MISSING            |
| EditorGen ambient scope            | `compiler/internal/loader/editor.go:19,42,50,86-127,187-219`; `bind/resource.go:18,253-270`                     | `session/compile.go:64-75` chỉ đọc `UIDSeed`; `bind/enum.go:49` `w.Editor` luôn nil           | MISSING            |
| Carrier registry                   | `compiler/internal/carrier/carrier.go:301-442`                                                                  | `dialect/data/profiles.json` `Carriers` (ID/Name/ZeroLiteral/Kind); `bind/types.go:59-77`     | MISSING            |
| Vector operator ABI                | `compiler/internal/bind/vector_expr.go:7-14,21-41,48-55,89-146`; mirror `Math.fcc` `Add=1506/Sub=1507/Mul=1508` | không có; `bind/types.go:491-498` reject                                                      | MISSING            |
| Operator rules                     | `bind/operators.go:31-140,154-190`                                                                              | `bind/types.go:485-512` (bitwise gộp arith, compare mặc định bool, không `canOrder`/BigFloat) | PARTIAL / SAI      |
| Type compatibility                 | `bind/binding_types.go:121-190`, `source_types.go:16-319`, `type_model.go:15-84`, `aliases.go:59`               | `bind/types.go:632-646` (5 điều kiện)                                                         | PARTIAL            |
| `outVarArgExpr`                    | `bind/binding_calls.go:203-215`; `GRAMMAR.md:500`                                                               | `bind/types.go:619` no-op                                                                     | MISSING            |
| `forClause` key                    | `FCGParser.g4:87`                                                                                               | `parser/hand_stmt.go:243-261` bỏ `q1`                                                         | **WRONG (G-036)**  |
| Collection / tuple ABI             | `bind/collection_ir.go:34-263`, `tuple_fields.go:8-106`, `emit/tuple.go:22-109`                                 | `bind/types.go:538-549`; `lower` flatten; `assembly/assembly.go:33-42` chỉ Alias/Component    | MISSING            |
| Call signature / graph link        | `bind/binding_calls.go:12-220`, `project_calls.go:15-203`, `emit/editorlink.go:12`                              | `session/index.go` + `lower/lower.go:410-435` + `emit/emit.go:298-356` (shape mini)           | PARTIAL            |
| Element enum manifest              | `bind/element_enums.go:29-109`                                                                                  | `emit/manifest.go:43-65` `ElementEnumValueIDs` luôn `{}`                                      | MISSING            |
| Validate                           | `validate/graph.go:26-97`, `resolve.go:35-203`, `validate.go:96`, `emit/validate.go:68-131`                     | `validate/validate.go:14-140`                                                                 | PARTIAL            |
| ID allocation toàn project         | `alloc/alloc.go:185-310` `AllocateWithEditor` + `topoOrder`                                                     | `policy/id.go:52-191` per-file                                                                | PARTIAL (DEBT-001) |
| Manifest dep / ForceExport / cache | `emit/dependency.go:62-263`, `bundle.go:112-1090`                                                               | `emit/manifest.go:43-65`, `blobstore` 322                                                     | PARTIAL            |
| Studio slot                        | `studiowrap` 1.730 dòng                                                                                         | `studiowrap/wrap.go` 210                                                                      | PARTIAL            |

## 4. 19 false positive PVZ + đối chứng Stock

`Session` trên PVZ 329 file: **69 → 19** sau `CallableNames`/`CallableReturns` + `Number` widening. Stock `fccompile.exe 3349e38d…` với `var a Vector3 = Vector3{1,2,3}; var b Vector3 = a + a; for i = 0,3,1 {…}` → **EXIT=0**; `out var applied` không bị từ chối (chỉ `Error_CallNonServerMetaWithServer`). V1 E-052 PVZ **325/325 parity**. Vậy:

| Diag                 | Root cause (`file:line`)                                                                                        | V1                                                                                          |
| -------------------- | --------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| `sample` ×2          | `parser/hand_stmt.go:244,261` `q1` bị bỏ                                                                        | `FCGParser.g4:87`, `bind/control.go:63-78,219`                                              |
| `applied` ×1         | `bind/types.go:619` `*ast.OutArgExpr` no-op                                                                     | `bind/binding_calls.go:203-215`                                                             |
| `PlantDebuffKind` ×4 | `session/compile.go:157-165` short-circuit pass 1 → `extra` `:168-198` không chạy                               | `bind/declarations.go:212,221`; `CustomEnum.fcc:1196`                                       |
| `EResKeyPrefab` ×1   | `session` không nạp `KindEditorGen`; `witness.Editor` nil                                                       | `loader/editor.go:86-127`, `bind/resource.go:18,261-269`; `EditorGenSymbol.json` `ID=22508` |
| `Vector3` ×15        | `bind/types.go:63-77,491-498`; `dialect.Carriers` có `Vector3 ID=6 / Vector2 ID=159 Kind=2` nhưng chưa tiêu thụ | `carrier/carrier.go:383-396`; `bind/vector_expr.go:136-146`                                 |

### 4.1 Phát hiện thêm khi tự soi V2 (edge case Phase 6)
- `compiler-v2/blobstore/store.go:69-80`: comment cam kết *"checking size and SHA-256 integrity; corrupt or mismatched entries return false and are removed fail-closed"*, nhưng `Get` **chỉ** `os.ReadFile` + check `512<<20`, **không verify hash, không xoá entry corrupt**. `Put` (`:85-108`) cũng không lưu digest sidecar → không thể verify. Đây là **claim-vs-code mismatch** cần sửa trong B4 hoặc đính chính comment + policy.
- `compiler-v2/config/archguard_test.go:17-42`: allowlist DAG hiện **không có** `carrier`/`index` package mới; khi thêm B2/B3 phải cập nhật edge trước khi code (luật archguard).

## 5. Vì sao audit trước báo OK

1. `PHASE-4-5-DEEP-AUDIT.md:3-6` tự soi V2, `§4`/`§5` đã ghi gap nhưng xếp roadmap thay vì gate chặn.
2. `E-068` gate = `go test -race`, `verify`/`doctor`, 382/382 + 124/124 + differential 506 (**parser**), mini 5 file — **không chạy `Session` PVZ**.
3. `E-067` ghi **false fact** "2 quirk string-offset của stock" (thực ra lỗi decoder của mình); đã sửa ở `E-069` sau khi decode đúng → 3/3 byte-identical.
4. `DEBT-005` liệt kê đúng các mục nhưng bị dùng như "giấy miễn trừ" → nay `DEBT-013` mở lại thành chặn Phase 7.

## 6. Big-bang increments (không vá 19 diag)

| B   | Thay package                                                                                                   | Authority                                                                                   | Gate                                                       |
| --- | -------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- | ---------------------------------------------------------- |
| B1  | `parser/hand_stmt.go` `forClause` + `bind` `OutArgExpr`                                                        | `FCGParser.g4:87,94`, `GRAMMAR.md §6.5`                                                     | 382/382 + 124/124 + 506; PVZ `sample`/`applied` = 0        |
| B2  | `compiler-v2/carrier` (mới) + `dialect.VectorABIs` + `bind/operators` + `lower`/`emit` vector intrinsic        | `carrier.go:301-442`, `vector_expr.go:7-146`, mirror `Math.fcc`                             | PVZ `Vector3` = 0; mini 3/3                                |
| B3  | `compiler-v2/index` (mới: EditorSnapshot + 4-layer `DeclRef`) + thay `bind` (xóa aliases/CallableNames ad-hoc) | `loader/editor.go`, `declarations.go`, `source_types.go`, `binding_types.go`, `resource.go` | PVZ **0 diag**, 48/48, mini 3/3                            |
| B4  | Thay `lower`/`emit`/`assembly`/`validate`                                                                      | V1 `emit_lower.go`, `collection_ir.go`, `tuple.go`, `validate/*`                            | corpus + PVZ parity có số, archguard, bench ≤5% regression |

## 7. Phụ lục inventory từng file

Xem `.agents/audit/V1-V2-EXHAUSTIVE-FILE-AUDIT.md` (đang tổng hợp từ đợt audit 258 file `.go`, không bỏ sót file nào).
