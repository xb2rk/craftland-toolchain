# TYPED-AST-INVENTORY — S0 cho lát syntax (D-047)

- **Ngày:** 2026-12-22
- **Trạng thái:** S0 inventory xong; shape typed AST ở mục 6 được chốt tại D-049; thứ tự slice cuối cùng theo đợt V2 (D-048, mục 9)
- **Tiến độ:** V2-1a xong (lõi `internal/syntax` + guard/equivalence tests trên 43 fixture); V2-1b xong — index builders, các trường node trên `Decl`/`Member`/`Param`/`FileIndex` và `sourceType.node` đều là `*syntax.Node`, `gnode`/`dumpTree` đã xoá, cache codec encode `Kind`/`TokKind` trực tiếp (magic `FCL2IDX`, format 5, parser v6; L2 `fcg-l2-graph-v2`, format 2). Nợ chuyển tiếp còn lại: các wrapper mỏng trong `internal/compiler/ast.go` (xoá ở V2-3)
- **Cơ sở:** commit `651d90c` (Bước 1–2: `internal/parser`, `internal/parallel`, `TestRepoGuardsImportDAG`, D-047)
- **Quyết định đã chốt:** lát syntax **thiết kế lại typed AST ngay**, không dùng phương án read-only `gnode` chuyển tiếp

## 1. Bề mặt `gnode` hiện tại

`gnode` (`compiler/internal/compiler/ast.go`) là cây trộn lẫn rule node và terminal node trong một struct:

| Field                             | Ý nghĩa                                                       | Lưu ý cho typed AST                                                               |
| --------------------------------- | ------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| `Rule string`                     | Tên rule của nút (chỉ có ở rule node; terminal node để trống) | Stringly-typed: mọi so khớp đều là so chuỗi — sai một ký tự là lặng lẽ không khớp |
| `Tok string`, `Children []*gnode` | Text và các nút con                                           | Consumer dựa mạnh vào thứ tự con vị trí                                           |
| `TokType int`, `Channel int`      | Loại token ANTLR và kênh (0 = kênh chính)                     | `hashNode`, `tokTextJoined` chỉ đọc kênh 0                                        |

Cây chỉ được dựng bởi hai đường:

1. `dumpTree` trong `ast.go`: duyệt `antlr.Tree`, terminal → node giữ `Tok/TokType/Channel/Line/Col`; `RuleContext` → node giữ `Rule` lấy từ `ruleNames[GetRuleIndex()]`. Fallback dùng `reflect.TypeOf(t).String()` rồi lower-case chữ đầu — đây là nguồn drift tiềm ẩn (tên rule suy từ tên type generated thay vì từ grammar).
2. `treeReader.readNode` trong `parse_cache.go`: dựng lại cây từ L1 parse cache (đối tác ghi là `treeWriter.putNode`). `cache_codec.go` có cặp tương ứng `putMaybeNode`/`readMaybeNode` cho các pointer node gắn trên decl/member.

`parser.Source.RuleNames()` là nguồn tên rule duy nhất cho đường 1; đường fallback không có guard test nào đối chiếu với grammar.

## 2. Consumer map (production, 28 file dùng `gnode`)

Đếm truy cập field `Rule/Tok/TokType/Channel/Line/Col/Children` — file dẫn đầu:

| File           | Hits | File               | Hits |
| -------------- | ---- | ------------------ | ---- |
| `ast.go`       | 59   | `replication.go`   | 21   |
| `binding.go`   | 54   | `parse_cache.go`   | 17   |
| `emitgraph.go` | 44   | `project_calls.go` | 16   |
| `index.go`     | 29   | `collection_ir.go` | 11   |

Ba mẫu truy cập chiếm phần lớn coupling:

- **Đọc token stream:** `chan0Toks`/`allChan0`/`tokTextJoined`/`hashNode` (`ast.go`) và `firstTok` (`parse.go`) — được dùng ở khắp nơi để lấy text, hash chữ ký/khối thân, và vị trí (Line/Col). `hashNode` băm theo `TokType + Tok` của token kênh 0 theo thứ tự duyệt.
- **Tìm con theo tên rule:** `findChild`/`findChildren` (`ast.go`), `unwrapTo` (`binding_types.go`) — khoảng **58 rule distinct** được gọi qua `findChild(ren)` (`qualifiedIdent` 22 lần, `domainType` 14, `codeBlock` 9, `expression` 8…).
- **Truy cập con theo vị trí:** `Children[i` xuất hiện nhiều nhất ở `binding.go` (19), `emitgraph.go` (10), `replication.go` (10). Mẫu điển hình: `expr.Rule == "expression" && len(Children) == 3 && Children[1].Tok == "."` — kiểm tra cấu trúc biểu thức bằng đếm con + token trần.

Ngoài ra có hơn **70 hàm** trong production nhận/trả `*gnode` trực tiếp, phần lớn là các hàm bind kiểu `func (c *graphCtx) bindX(expr *gnode)` và các header-builder trong `ast.go` (`memberFromField`, `memberFromFunc`, `memberFromEvent`, `paramsOf`, `nominalTypeDecl`, `collectMembers`).

So chuỗi với `.Rule`: `expression` 18 lần, `qualifiedIdent` 8, `domainType` 7, `general_identifier_token` 3, còn lại mỗi rule 1–2 lần. Các `switch` theo rule nằm ở `collectMembers` (decl kinds), `body_ir.bindStatement` (loại statement), `control.controlAST` (branch kinds).

## 3. Vocabulary đối chiếu với grammar

- `FCGParser.g4` có **124 rule**; package generated `gen` có đúng **124 `Context`** tương ứng 1-1 (có accessor `AllXxx()`/`GetRuleContext()` cho từng context).
- Khoảng **80/124 rule** có consumer trực tiếp (qua `findChild`, so `.Rule`, hoặc switch); phần còn lại chủ yếu được tới qua walk đệ quy và token stream.
- `TokType` trần: giá trị **60** (IDENTIFIER) được so trực tiếp ở 5 site trong `ast.go`/`index.go`, giá trị **70** ở một site trong `index.go` — typed AST phải thay bằng hằng token có tên, nếu không lỗi sẽ chỉ lộ khi số thứ tự token trong grammar thay đổi.
- So text token (`.Tok ==`): `"."` 8, ` "("` 7, `")"` 4, `async` 3, `static` 2, `as`/`:`/`!`/`-` mỗi thứ 1 — đây là bề mặt “cấu trúc biểu thức” mà typed node sẽ thay bằng accessor có tên.

## 4. Pointer node gắn trên model index

`Decl`/`Member`/`Param`/`FileIndex` (cùng file `ast.go`) mang các trường con trỏ `*gnode` chưa export:

| Field                                                      | File production dùng |
| ---------------------------------------------------------- | -------------------- |
| `typeNode`                                                 | 13                   |
| `initNode`                                                 | 7                    |
| `resultNode`                                               | 5                    |
| `graphTree` (trên `FileIndex`)                             | 4                    |
| `funcHeader`, `aliasExpr`, `functionHeader`, `defaultExpr` | 3 mỗi trường         |

Đây là bề mặt nối giữa tầng index (syntax) với bind/emit: bind đọc `typeNode` để suy kiểu, đọc `initNode`/`defaultExpr` cho giá trị mặc định… Typed AST thay các trường này bằng node đã có kiểu (mục 6); shape JSON của `Decl`/`Member`/`Param`/`FileIndex` (tag `json`) giữ nguyên vì parse cache và snapshot đang dựa vào đó.

## 5. Coupling với cache và hash — ràng buộc cứng

- L1 parse cache ghi cây bằng `treeWriter.putNode` (magic `FCL1IDX`); L2 graph cache dùng magic `FCL2GRF` + version `fcg-l2-graph-v1`. Đổi biểu diễn cây ⇒ **bump version/magic**, cache cũ trên máy phải miss chứ không được đọc sai. Sai lệch một trường cũng phải fail-closed như các guard hiện tại.
- `hashNode` quyết định `SigHash`/`BodyHash` và identity của bundle — mọi thay đổi thứ tự token, bỏ token kênh khác 0, hay đổi `TokType` đều làm lệch hash. Typed builder phải tái tạo đúng token stream kênh 0 (kèm `TokType`, `Line`/`Col`) hoặc chủ động chấp nhận bump identity và cập nhật golden có ghi bằng chứng.
- `dumpTree` giữ cả token kênh khác 0 trong `Children` (comment chỉ bị bỏ qua khi đọc qua `chan0Toks`). Builder mới phải giữ nguyên tập token này để cache codec và debug dump tương đương.

## 6. Đề xuất shape typed AST (hybrid — chờ duyệt ở S1)

Không làm 124 struct riêng ngay từ đầu (builder + accessor cho 124 context là khối lượng lớn và ít giá trị ở các rule hiếm khi được chạm tới). Đề xuất hai lớp:

1. **Lõi node:** một struct `Node` giữ `Kind` (`enum` theo rule index của grammar, thay `Rule string`), dữ liệu terminal (`Tok`, `TokKind` có tên thay `TokType` trần, `Channel`, `Line`, `Col`), và `Children`. `Kind` lấy từ `GetRuleIndex()` là nguồn duy nhất — loại bỏ hẳn đường fallback `reflect`.
2. **Wrapper có kiểu cho rule “nóng”:** các view struct mỏng ôm `*gnode` kèm accessor có tên cho những rule được dùng nhiều nhất và dễ sai nhất khi truy cập vị trí: `Expression` (selector/call/cast/index pattern hiện đang đếm con), `QualifiedIdent`, `DomainType`, nhóm statement (`IfStmt`/`ForStmt`/`WhileStmt`…), nhóm header (`FuncHeaderDecl`, `EventHeaderDecl`…). Rule còn lại dùng lõi `Node` + `Kind`.

`Kind` enum khai báo tay trong package `syntax` mới kèm **guard test đối chiếu với `parser.Source.RuleNames()`** (đếm + thứ tự), để thêm rule vào grammar mà quên khai báo sẽ fail test ngay — đây là điểm thay thế guard cho đường fallback `reflect` cũ.

## 7. Sub-slice thực thi và tiêu chí qua cổng

| Slice | Việc                                                                                                                                                  | Cổng qua                                                                                                |
| ----- | ----------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| S1    | Tạo `internal/syntax`: `Node`, `Kind`, `TokKind`, builder từ `gen` tree chạy song song (chưa consumer), guard test `Kind` ↔ `RuleNames()`             | `verify` xanh; test tương đương token-stream giữa builder mới và `dumpTree` trên corpus                 |
| S2    | Chuyển tầng index: `parseSourceTree`, `indexParsedFile`, các header-builder trong `ast.go` sang typed node; `Decl`/`Member`/`Param` trỏ node có kiểu  | `verify` + parity corpus; `SigHash`/`BodyHash` không đổi trên corpus (hoặc bump identity có bằng chứng) |
| S3    | Chuyển bind theo cụm: `binding.go` → `body_ir`/`control` → `collection_ir`/`project_calls`/`replication`…; thay mẫu đếm con bằng wrapper `Expression` | `verify` + parity sau từng cụm; phạm vi diff của mỗi cụm vừa với một PR                                 |
| S4    | Chuyển emit: `emitgraph`, `emit_lower` và các file còn lại (`aliases`, `enums`, `resource`, `vector_expr`, `tuple_fields`…)                           | `verify` + parity; `graphCtx` redesign để ở lát emit theo D-047, không làm trong lát này                |
| S5    | Bump cache codec (magic/version L1, `cache_codec`), xoá `gnode`/`dumpTree`/fallback `reflect`; L2 tái kiểm chứng theo version mới                     | `verify` + corpus parity + test cache determinism; xoá sạch tham chiếu `gnode` trong production         |

**Ngoài phạm vi lát syntax:** thiết kế lại `graphCtx` (lát emit), generic hoá pipeline, đổi shape JSON của model index.

## 8. Rủi ro đã thấy trong inventory

- **Error node:** `dumpTree` có nhánh terminal và nhánh `RuleContext`; node thuộc loại khác rơi vào fallback `reflect`. Builder mới phải định nghĩa tường minh xử lý error node của ANTLR thay vì kế thừa fallback này.
- **Token kênh khác 0** nằm lẫn trong `Children` — wrapper theo vị trí con phải lọc kênh nhất quán với `chan0Toks` cũ, nếu không mẫu đếm con sẽ lệch.
- **Fallback tên type:** một số site tra tên type bằng token đầu tiên khi walk không ra (`domainTypeName`, `typeNameOf`) — hành vi này phải giữ nguyên trong S2, không “sửa sạch” nhân tiện.
- **Phạm vi `Decl.Kind`:** chuỗi kind (`type`/`enum`/`alias`/`funcpoint`/`component`/`graph`/`func`/`event`) là vocabulary riêng của tầng index, không phải rule của grammar — giữ nguyên, không gộp vào `Kind`.

## 9. Ánh xạ sang đợt V2 (D-048)

Quyết định ngày 2026-12-22: toàn bộ lát syntax nằm trong **một đợt V2 duy nhất** (một lần landing/bump version, không dual-version, không migration cache vì chưa có user/cache phải giữ). Ánh xạ slice cũ → slice V2:

| Slice ở mục 7                | Slice V2                                | Ghi chú                                                                                                           |
| ---------------------------- | --------------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| S1 + S2                      | V2-1 Syntax                             | Typed AST hybrid (D-049) + chuyển index; dual-run builder ở đầu slice vẫn giữ để có cổng tương đương token-stream |
| S3 + S4 (bind/emit một phần) | V2-3 IR/bind/alloc → V2-4 Emit/pipeline | Theo đúng lộ trình D-048; `graphCtx` redesign ở V2-4                                                              |
| S5                           | V2-5 Incremental + V2-6 Landing         | Cache format mới duy nhất (không đọc cache cũ); xoá `gnode` hoàn toàn trước landing                               |

Shape ở mục 6 giữ nguyên làm đề xuất đã chốt (D-049); phần “đề xuất” trong mục 6 đọc kèm D-049.
