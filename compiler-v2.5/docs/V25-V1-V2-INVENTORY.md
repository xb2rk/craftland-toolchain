# v2.5 / v1 / v2 Inventory (deep audit)

Mục tiêu: so sánh toàn bộ `compiler-v2.5` hiện có với `archived/compiler-v1` (behavior authority) và `archived/compiler-v2` (architecture lesson). Không ép v2.5 = V2; V1 behavior là chuẩn port. V2 chỉ lấy bài học có bằng chứng.

Ngày audit: 2026-12-27  
Phạm vi: toàn bộ file Go trong `compiler-v2.5/internal` + `cmd/fccompile` (45 file `.go`). Đối chiếu bằng đọc code V1/V2 tương ứng + grep + chạy test.

## Evidence đã chạy

```text
go test ./compiler-v2.5/... -count=1
FAIL internal/archguard (TestFrontendSemaFileSizes)
  - compiler-v2.5/internal/sema/check.go: 1262 lines (ratchet 1229)
  - compiler-v2.5/internal/sema/registry.go: 1226 lines (ratchet 1034)
PASS internal/contract
PASS internal/dialect
PASS internal/frontend/lexer
PASS internal/frontend/parser
PASS internal/sema
PASS internal/session
PASS internal/source
PASS internal/toolchain
no test files: cmd/fccompile, internal/assembly, internal/emit, internal/frontend/ast, internal/ir, internal/lower, internal/oracle, internal/validate

go vet ./compiler-v2.5/...  (pass ở audit trước; chưa rerun sau lần sửa cuối của user)
```

Ghi chú: FAIL là guard kích thước file (kỷ luật split), không phải compile/runtime sema. Nhưng nó là blocker theo rule repo.

## Snapshot cấu trúc

### v2.5 (hiện có)
- `cmd/fccompile/main.go` (stub)
- `internal/contract/{diag,digest,span,doc}.go` + test
- `internal/dialect/{dialect,doc}.go` + tests/bench
- `internal/source/{snapshot,doc}.go` + tests/bench
- `internal/toolchain/{load,editor,editor_mirror,generation,doc}.go` + tests
- `internal/frontend/ast/{ast,decls,exprs,stmts,types}.go`
- `internal/frontend/lexer/{token,lexer,doc}.go` + tests/fuzz/equiv/bench
- `internal/frontend/parser/{parser,parser_decl,parser_expr,parser_stmt,parser_type}.go` + tests/fuzz/corpus/bench
- `internal/sema/{check,registry,typemodel,doc}.go` + tests
- `internal/session/{session,doc}.go` + test
- stub docs only: `internal/{assembly,emit,ir,lower,oracle,validate}/doc.go`
- guard: `internal/archguard/archguard_test.go`

### V1 (authority behavior)
- parser/frontend: `internal/parser/lexer_hand.go`, `parser_hand*.go`, ANTLR equiv tests.
- sema/bind monolith by concern: `internal/bind/*` (type_model, enums, operators, graphfile, body_ir, calls, builtin_bind, ...).
- carrier facts: `internal/carrier/carrier.go` (descriptor table).
- toolchain/generation: `internal/generation/*`, `internal/loader/*`.
- source/snapshot: `internal/snapshot/*`.
- compile pipeline: `internal/compiler/*`, `internal/incremental/*`, `internal/emit/*`, `internal/alloc/*`, `internal/ir/*`, `internal/validate/*`, `internal/compwire/*`, `internal/dialect/*`.

### V2 (lesson/reference)
- typed packages: `ast`, `lexer`, `parser`, `sema`, `ir`, `lower`, `emit`, `assembly`, `validate`, `source`, `toolchain`, `dialect`, `contract`, `diag`, `session`, `blobstore`, `parity`, `policy`.
- có `sema/carrier.go` (CarrierRegistry) nhưng semantics khác V1 (xem mục enum carrier).

## Ma trận theo subpackage/file

| Subpackage/file v2.5 | V1 | V2 | Hiện trạng | Verdict chuẩn |
|---|---|---|---|---|
| `cmd/fccompile/main.go` | CLI/compile pipeline thật (`internal/compiler`, cmd) | `cmd/fccompiler-v2/main.go` có wiring | Stub | OK bring-up; chưa nối pipeline. Chuẩn: wiring mỏng gọi session, không nhét logic compile. |
| `internal/contract/*` | lỗi/diag rải, ít typed thống nhất | `contract/*` + `diag/*` có RuleID/Phase/Span/Identity/Proof/Artifact | Typed nhỏ gọn (RuleID/Phase/Severity/Span/Digest/Collector) | Đúng hướng. Thiếu Identity/Proof/Artifact nhưng chỉ nên thêm khi emit/validate cần. Không copy toàn bộ V2. |
| `internal/source/snapshot.go` | `internal/snapshot/*` | `source/manager.go` (single IO boundary, hash, semantic fingerprint) | Read-once immutable snapshot, normalize path, duplicate reject, copy bytes, digest | Khớp mục tiêu. Chuẩn: source chỉ IO+snapshot; không normalize EditorGen semantic ở đây (đã tách toolchain). |
| `internal/toolchain/load.go` | `internal/loader/builtin.go` + generation loader | `toolchain/load.go` | Parse BuiltinSymbol.json typed enough; có merge semantics (dup/ambiguous) | Gần V1/V2 ở semantics merge. Còn stringly JSON keys (boundary), thiếu pin/stream-hash như V2. Chuẩn: giữ typed merge semantics, thêm fixture parity với stock mirror. |
| `internal/toolchain/editor.go` | `internal/generation/*` normalize/fingerprint | không tương đương trực tiếp | Normalize registration ID + stable/generation fingerprint projection; allowlisted `map[string]interface{}` | Đúng bài học V1. Rủi ro drift schema. Chuẩn: boundary JSON chỉ ở file này + golden fixture EditorGenSymbol thật. |
| `internal/toolchain/editor_mirror.go` | V1 loader/editor snapshot parse | V2 toolchain/builtin/editor handling | Typed parse EditorGen components/enums/events | Tốt hơn map-object lan ra sema. Có bug type: event ID cast `uint64(e.ID)` dù nguồn `int64` (signed). Chuẩn: giữ typed mirror, sửa signedness + test. |
| `internal/toolchain/generation.go` | `generation/context`/config | `toolchain/generation.go` | Chỉ gom mirror/libs/editor sources/fingerprint | OK tối giản. Chuẩn: mở rộng khi session cần, không IO. |
| `internal/dialect/dialect.go` | `internal/dialect/dialect.go` + compwire/abi facts rải | `dialect/*` descriptor+lookup+opcodes+idfields | Typed scalar/field/opcode/lookup/digest, không có OB56 data thật | Đúng khung V2 nhẹ. Chưa đủ dữ liệu. Chuẩn: descriptor/ABI từ nguồn có pin; không hardcode số wire. |
| `internal/frontend/ast/*` | syntax/AST cũ hơn, nhiều chỗ stringly | `ast/*` typed | Typed AST split decl/stmt/expr/type, có span | Tốt. Chuẩn: AST thuần, không semantic text reparsing. |
| `internal/frontend/lexer/*` | `parser/lexer_hand.go` (ANTLR-equivalent) | `lexer/hand.go` (V2) | Hand lexer typed Kind, EOS/NLSEMI/CRLF/BOM/NBSP/raw-string/comment/number | Gần V1 nhất trong các phần. Có fuzz/equiv tests. Còn risk parity edge-case với V1/stock. Chuẩn: giữ hand lexer typed + differential fixtures với V1. |
| `internal/frontend/parser/*` | `parser/parser_hand*.go` | `parser/hand*.go` | Hand RD parser, genericFirst/noTuplePrefix/speculative, depth guard | Đúng hướng V1. Rủi ro parity ambiguity hotspots. Chuẩn: fixture matrix theo GRAMMAR + V1 acceptance. |
| `internal/sema/registry.go` | `bind/*` symbol/import/builtin bind phases | `sema/registry.go` | Index tiered (mirror/editor/lib/project), import resolution, wire-id join | Tốt hơn V1 về boundary. Nhưng file quá lớn (1226), đang vượt ratchet. Chuẩn: split theo build/join/resolve/lookup, giữ behavior. |
| `internal/sema/typemodel.go` | `bind/type_model.go` + carrier logic rải | `sema/types.go` + `sema/carrier.go` | TypeInfo/Classify/Assignable/Domain có typed model; carrier enum hẹp | Có tiến bộ typed model. Còn hardcode string names/IDs và carrier sai hẹp. Chuẩn: giữ typed model, sửa carrier theo typed AST, gom constants. |
| `internal/sema/check.go` | `bind/graphfile.go`,`operators.go`,`body_ir.go`,`control.go`,`calls*.go`... | `sema/bind.go`,`expr.go`,`decls.go`,`calls.go`,`convert.go`... | Có checker cơ bản (graph/header/stmt/expr/call/assign/return/loop) | Chưa parity V1. Nhiều nhánh im lặng/unknown fallback. File 1262 dòng vượt ratchet. Chuẩn: rule matrix + split + no unknown-pass-through. |
| `internal/session/session.go` | `internal/compiler/*` | `session/compile.go` | Stub validate input only | OK bring-up. Chuẩn: orchestration mỏng, core phase thuần. |
| `internal/{ir,lower,emit,assembly,validate,oracle}/doc.go` | có đầy đủ ở V1/V2 | có đầy đủ ở V2 | Stub | Chưa làm. Chuẩn: implement theo slice có fixture/oracle. |

## Tình huống cụ thể (cross-cutting)

### 1) Enum carrier (issue user nêu) — SAI/HẸP ở v2.5

**V1 (`archived/compiler-v1/internal/carrier/carrier.go`):**
- Carrier là descriptor table generic (`carrierDescriptor`) với `matchEnum/enumConstraint/decodeEnum/zero/encode/pin...`.
- Enum literal classification đi qua `EnumLiteralKind` theo registry order; hỗ trợ carrier có matcher (bool/string/int/Color/float...). Vector có nhánh riêng (`matchVectorEnum`/arity) theo carrier kind.
- Int có `enumConstraint` (int32 range). Không có literal nào => default int (V1 enum inference path).
- Mixed carrier => invalid.
- Điểm mạnh: một nguồn sự thật cho carrier facts. Điểm yếu V1: dựa text-matcher (`matchEnum func(t string)`) vì AST cũ giữ literal text.

**V2 (`archived/compiler-v2/sema/carrier.go`):**
- `CarrierRegistry` tập trung vào numeric/vector operator ABI + zero/literal kind cơ bản.
- `LiteralKind` chỉ nhận `LitInt/LitFloat/LitBool/LitString/LitColor` => không có vector enum carrier.
- Không thấy enum carrier inference tổng quát như V1 (logic enum carrier nằm rải/khác). Đây là điểm V2 chưa phải lesson tốt để copy cho enum.

**v2.5 (`compiler-v2.5/internal/sema/typemodel.go:10-90`):**
- `CarrierKind` chỉ có `CarrierUnknown/Int/String/Color`.
- `EnumCarrier` duyệt members; `literalCarrier` chỉ map `LitString->String`, `LitColor->Color`, còn lại -> `CarrierInt`.
- Hậu quả: bool literal / float literal / vector literal (nếu biểu diễn bằng `VectorLitExpr` hoặc literal khác) bị ép thành int carrier => sai.
- `carrierScalar` map Color->int+ColorCarrier flag, String->string, default->int. Mất phân biệt bool/float/vector.

**Verdict chuẩn (nên làm cho v2.5):**
- Giữ hướng generic hơn V1 nhưng typed: phân loại carrier từ AST node type (`ast.LiteralExpr.Kind`, `ast.VectorLitExpr.Head`, unary minus bọc literal), không regex/text-match.
- Mở `CarrierKind` tối thiểu: `Int,String,Color,Bool,Float,Vector2,Vector3,Quaternion` (hoặc `Vector` + head kind) theo nguồn GRAMMAR/V1 carrier support.
- `EnumCarrier` trả carrier typed + validity; mixed => diag.
- `TypeInfo` cần mang carrier đủ để assignability/default/zero/wire không ép sai (không chỉ `ColorCarrier bool`).
- `strictIn`/domain checks phải dùng carrier typed, không ép qua `DomainOf` làm mất bool/float/vector.
- Cần fixture vàng: enum bool, enum float, enum vector2/3/quaternion, mixed carrier invalid, default-no-literal int.

### 2) Hardcoded strings cho type/builtin names ("object", "Type", "Color", "void", "func", "List/Map/entity")

**V1:** có string names nhưng carrier/type facts được gom ở carrier/bind tables nhiều hơn; vẫn còn nhiều string checks rải (di sản).
**V2:** cũng còn string names trong nhiều nơi (`carrierName`, type strings) nhưng có một số registry.
**v2.5:** đã typed hơn về AST/diag, nhưng semantics sema còn hardcode string:

- `typemodel.go:125-173`: reserved scalar table bằng string keys; special-case `"Color"`, `"Type"`.
- `typemodel.go:149,200-214`: tạo `ClassFunc` với `Name:"func"`.
- `typemodel.go:555-587`: `scalarWireIDs` map string->uint64 và `nullableOf` so `"Type"|"Color"`.
- `check.go:50,391,496,541`: sentinel `"void"`, `"func"`, `"Type"`.
- `check.go:837,1157`: so `"object"` trực tiếp.
- `check.go/typemodel.go`: `GenericBase == "List"|"Map"|"entity"`.
- `registry.go:40,71,79,887`: stringify `"unknown"|"func"`.

**Verdict:** không chấp nhận tiếp tục lan rộng. Cho phép string ở boundary (lexer keyword spelling, JSON schema keys, diagnostic message text). Logic sema phải dùng typed constants/helpers (`IsObjectTop`, `BuiltinTypeName`, `GenericBaseKind`/const, wire-id named const).

### 3) Magic wire IDs / numeric constants

**V1:** có pin constants trong carrier (`PinObject/PinInt...`) và checks rải.
**V2:** descriptor/ABI/pins tập trung hơn (`dialect/lookup`, contract wire helpers).
**v2.5:** `strictIDPair` hardcode `69/4/108/3/286/287/1027`; `scalarWireIDs` hardcode map. Có comment nhưng chưa có source-of-truth typed.

**Verdict:** gom named constants có citation nguồn (OB56 mirror/pin). Nếu descriptor chưa có dữ liệu thật, vẫn phải là constant tập trung, không rải số trong logic.

### 4) Unknown pass-through / semantics im lặng

**V1:** có nhiều chỗ fallback nhưng gắn với behavior stock cụ thể; vẫn rủi ro nhưng đã được corpus/history định hình.
**V2:** cũng có fallback nhưng có diag/proof/corpus tests rộng hơn ở vài khu.
**v2.5:** `ClassUnknown` thường được trả và rồi được `StrictAssignable/PermissiveAssignable` cho qua (`unknown` => true). `checkFor` range key/value đang gán unknown. `checkCompound`/`GenericPostfixExpr` có fallback im lặng.

**Verdict:** không dùng unknown-pass-through làm "đơn giản hóa". Unknown chỉ hợp lệ khi đã emit diag nguồn gốc; các rule còn lại phải có policy rõ (reject/accept) theo GRAMMAR/V1 fixture.

### 5) IO boundary / single-read / purity

**V1:** có nhiều giai đoạn nhưng cũng từng có IO/rải (đã được refactor dần theo history).
**V2:** rõ ràng hơn: `source.Manager` single IO boundary; core packages thuần hơn.
**v2.5:** đúng hướng. `source.ReadSnapshot` đọc 1 lần; `archguard` cấm IO/import nguy hiểm trong core; `editor.go` là boundary JSON allowlist.

**Verdict:** giữ. Mở rộng archguard cho `map[string][]any`, project-specific hardcode heuristics, và file-size split (đã có).

### 6) Toolchain mirror/editor fingerprint

**V1:** generation/config có normalize registration ID + fingerprint parts; loader có merge semantics phức tạp.
**V2:** toolchain load/hash/pin mạnh, có parallel read.
**v2.5:** có normalize/fingerprint và mirror parse typed. Thiếu stream-hash/pin enforcement đầy đủ như V2; editor_mirror mới typed nhưng có signedness bug.

**Verdict:** giữ hướng V1 semantics + V2 typed loader discipline. Cần fixture vàng từ EditorGenSymbol/BuiltinSymbol thật.

### 7) Frontend lexer/parser

**V1:** hand lexer/parser parity với ANTLR/stock behavior; nhiều edge-case đã battle-tested.
**V2:** có hand lexer/parser nhưng kiến trúc khác.
**v2.5:** gần V1 nhất, code sạch hơn, typed AST/tokens. Có fuzz/equiv/corpus tests, nhưng chưa đủ differential với V1/stock cho mọi ambiguity hotspot.

**Verdict:** đây là phần nên tiếp tục "port V1 theo hạng mục", không lấy AST/lowering V2. Cần parity matrix.

### 8) Sema/registry/check

**V1:** đầy đủ nhưng monolith/rải (`bind/*`). Khó mở rộng nhưng behavior giàu.
**V2:** tách hơn nhưng vẫn có coupling và một số semantics khác.
**v2.5:** boundary tốt hơn V1, nhưng mới partial và đang phình file. Có nguy cơ "đơn giản hóa sai" bằng unknown fallback.

**Verdict:** giữ tách phase của v2.5; port behavior từ V1 theo rule matrix; không copy monolith V1, không copy coupling V2.

### 9) Session/IR/lower/emit/assembly/validate/oracle

**V1:** có đầy đủ pipeline.
**V2:** có đầy đủ pipeline nhưng nặng.
**v2.5:** session stub, còn lại doc-only.

**Verdict:** đúng trạng thái bring-up. Chỉ implement khi có fixture/oracle. Session phải là orchestrator mỏng.

## Hardcode/magic inventory (hiện còn)

### String semantics trong logic (cần loại)
- `sema/typemodel.go`: `"object","bool","int","int64","float","string","Color","Type","func"`.
- `sema/check.go`: `"void","func","Type","object","List","Map","entity"`.
- `sema/registry.go`: `"unknown","func"` (display).
- `toolchain/load.go`: tên type builtin trong data table (`object`, `Type`, ...).

### Magic numbers
- `parser/parser.go`: `maxParseDepth=512` (guard, chưa có citation mạnh).
- `sema/typemodel.go`: `maxClassifyDepth=32` (guard).
- `sema/typemodel.go`: wire IDs `0,2,3,4,5,69,87,108,286,287,1027` (cần named const + nguồn).

### Boundary string keys chấp nhận được (nhưng phải gom/khóa)
- `toolchain/editor.go` JSON keys (`NameSpace`, `FileSpaces`, `Path`, `Symbol`, `ID`, `Name`, `Items`, `Value`, ...), allowlisted.
- `toolchain/editor_mirror.go`, `toolchain/load.go` JSON field names cho schema.

## Kế hoạch vá theo priority (không code ở audit này)

### P0 (blocker/đúng-sai semantics)
1. Sửa enum carrier v2.5 theo AST typed (bool/float/vector2/vector3/quaternion + int/string/color), không text-match. Thêm fixtures.
2. Tách `sema/check.go` và `sema/registry.go` để qua archguard file-size (split thật, không nới ratchet).
3. Gom builtin type names/generic base/wire IDs thành typed constants/helpers; thay so sánh `"object"/"Type"/...` trong logic.

### P1 (parity)
4. Lexer/parser differential fixtures với V1 cho ambiguity hotspots.
5. Registry/import/wire-join parity fixtures với V1/V2 cases.
6. Sửa `editor_mirror.go` signedness (`int64` IDs) + tests.

### P2 (mở pipeline)
7. Session orchestrator mỏng + parse/sema diagnostics.
8. IR/lower/emit/assembly/validate/oracle theo slice + oracle/stock/corpus.

## Kết luận thẳng

- v2.5 **đúng hướng kiến trúc**: sạch hơn V1 ở boundary, gọn hơn V2.
- v2.5 **chưa đủ parity V1**: sema mới partial, enum carrier đang sai hẹp, còn unknown-pass-through.
- V2 đáng lấy: single-read, typed contract, descriptor/lookup, parity harness mindset, cache/seam. Không đáng copy: monolith session và coupling.
- Chuẩn compiler cho v2.5: **V1 behavior + v2.5 typed boundary + V2 lessons có chọn lọc**. 

(Inventory này là baseline; khi có thay đổi code/file mới, append thêm dòng evidence + verdict, không xóa lịch sử verdict cũ.)

## Appendix A — File-by-file inventory (45 file .go)

Ghi chú: `LOC` = dòng file hiện tại. `Verdict` = OK / OK có rủi ro / CẦN SỬA.

| File | Pkg | LOC | V1 counterpart | V2 counterpart | Vai trò | Verdict |
|---|---|---:|---|---|---|---|
| `cmd/fccompile/main.go` | main | 8 | cmd/compiler pipeline | `cmd/fccompiler-v2/main.go` | Stub entrypoint | OK bring-up; chưa wiring. |
| `internal/archguard/archguard_test.go` | archguard_test | 141 | (không có) | `config/archguard_test.go` | Guard: cấm any-map ngoài allowlist, cấm IO core, ratchet size frontend/sema | ĐANG FAIL vì sema vượt ratchet (check 1363>1229, registry 1227>1034). Guard đúng; cần split code. |
| `internal/assembly/doc.go` | assembly | 4 | emit/assembly V1 | `assembly/*` | Stub | Chưa implement. |
| `internal/contract/doc.go` | contract | 4 | n/a | `contract/doc.go` | Doc | OK. |
| `internal/contract/span.go` | contract | 17 | spans rải | `contract/types.go` | FileID+Span | OK. |
| `internal/contract/diag.go` | contract | 91 | lỗi rải | `diag/*`,`contract/diag_rules*` | RuleID/Phase/Severity/Diagnostic/Collector | OK; rule set còn nhỏ, cần mở khi có phase mới. |
| `internal/contract/digest.go` | contract | 35 | hash rải | `contract/identity.go` | Digest SHA-256 + SumParts | OK. |
| `internal/contract/contract_test.go` | contract | 56 | n/a | tests | Unit tests contract | Cơ bản. |
| `internal/dialect/doc.go` | dialect | 4 | n/a | `dialect/doc.go` | Doc | OK. |
| `internal/dialect/dialect.go` | dialect | 344 | `internal/dialect`+compwire | `dialect/descriptor,lookup,opcodes,idfields` | ScalarKind, FieldHandle/Lookup, Descriptor, Digest, pins | Khung tốt; chưa có OB56 data/pin validation thật. |
| `internal/dialect/dialect_test.go` | dialect | 124 | n/a | tests | Unit tests | Cơ bản. |
| `internal/dialect/dialect_bench_test.go` | dialect | 18 | n/a | n/a | Bench | OK. |
| `internal/emit/doc.go` | emit | 4 | `internal/emit/*` | `emit/*` | Stub | Chưa implement. |
| `internal/frontend/ast/ast.go` | ast | 93 | syntax nodes | `ast/ast.go` | Node/Decl/Stmt/Expr interfaces, File/Import/Decorator | OK typed. |
| `internal/frontend/ast/decls.go` | ast | 219 | syntax decls | `ast/decls.go` | Decl nodes | OK. |
| `internal/frontend/ast/exprs.go` | ast | 281 | syntax exprs | `ast/expr.go` | Expr nodes | OK. |
| `internal/frontend/ast/stmts.go` | ast | 216 | syntax stmts | `ast/stmt.go` | Stmt nodes | OK. |
| `internal/frontend/ast/types.go` | ast | 142 | type syntax | V2 type nodes | TypeRef/DomainType/Signature/Param/AliasExpr | OK. |
| `internal/frontend/lexer/doc.go` | lexer | 3 | n/a | `lexer/doc.go` | Doc | OK. |
| `internal/frontend/lexer/token.go` | lexer | 412 | lexer_hand token ids | `grammar/tokens.go` | Kind enum, String, IsKeyword/IsLiteral/EOSCapable | Rủi ro: IsKeyword phụ thuộc range; String/switch thủ công; cần guard test. |
| `internal/frontend/lexer/lexer.go` | lexer | 683 | `internal/parser/lexer_hand.go` | `lexer/hand.go` | Hand lexer (EOS/NLSEMI/BOM/NBSP/CRLF/comments/strings/numbers) | Gần V1 nhất; cần differential parity fixtures. |
| `internal/frontend/lexer/lexer_test.go` | lexer | 255 | lexer tests | lexer tests | Unit tests | Có. |
| `internal/frontend/lexer/equiv_test.go` | lexer | 95 | lexer_equiv_test | tương tự | Equiv tests | Phạm vi còn hẹp. |
| `internal/frontend/lexer/lexer_fuzz_test.go` | lexer | 22 | fuzz | fuzz | Fuzz | OK. |
| `internal/frontend/lexer/lexer_bench_test.go` | lexer | 48 | bench | bench | Bench | OK. |
| `internal/frontend/parser/parser.go` | parser | 433 | `parser_hand.go` | `parser/hand.go` | Core cursor/diag/depth/speculation | `maxParseDepth=512` magic guard (cần nguồn/ghi rõ guard). |
| `internal/frontend/parser/parser_decl.go` | parser | 525 | parser_hand decl | `parser/hand_decl.go` | Decl/import/graph parsing | Cần matrix parity GRAMMAR. |
| `internal/frontend/parser/parser_expr.go` | parser | 524 | parser_hand expr | `parser/hand_expr.go` | Expr parsing, generic/tuple ambiguity | Hotspot parity. |
| `internal/frontend/parser/parser_stmt.go` | parser | 395 | parser_hand stmt | `parser/hand_stmt.go` | Stmt/control parsing | Cần fixtures. |
| `internal/frontend/parser/parser_type.go` | parser | 199 | parser_hand type | `parser/hand_type.go` | Type parsing | OK. |
| `internal/frontend/parser/parser_test.go` | parser | 223 | parser tests | parser tests | Unit tests | Cơ bản. |
| `internal/frontend/parser/corpus_test.go` | parser | 62 | corpus parse | parity tests | Corpus smoke | Chưa parity sâu. |
| `internal/frontend/parser/parser_fuzz_test.go` | parser | 31 | fuzz | fuzz | Fuzz | OK. |
| `internal/frontend/parser/parser_bench_test.go` | parser | 33 | bench | bench | Bench | OK. |
| `internal/ir/doc.go` | ir | 4 | `internal/ir/*` | `ir/*` | Stub | Chưa implement. |
| `internal/lower/doc.go` | lower | 4 | bind/lower V1 | `lower/*` | Stub | Chưa implement. |
| `internal/oracle/doc.go` | oracle | 4 | testenv/oracle | parity | Stub | Chưa implement. |
| `internal/sema/doc.go` | sema | 4 | n/a | `sema/doc.go` | Doc | OK. |
| `internal/sema/registry.go` | sema | 1227 | `bind/*` symbol/import | `sema/registry.go` | Index/tiers/import/wire-join/lookup/roles | CẦN SỬA: vượt file-size ratchet; đa trách nhiệm; string display hardcode. |
| `internal/sema/typemodel.go` | sema | 796 | `bind/type_model.go` + `carrier/carrier.go` | `sema/types.go` + `sema/carrier.go` | Carrier/TypeInfo/classify/assignability/domain | CẦN SỬA: enum carrier hẹp (int/string/color only) => sai bool/float/vector; hardcode type names+wire IDs+magic numbers. |
| `internal/sema/check.go` | sema | 1363 | `bind/graphfile/operators/body_ir/calls/control` | `sema/bind/expr/decls/calls/convert` | Checker | CẦN SỬA: vượt ratchet; unknown pass-through/fallback im lặng; hardcode "object/Type/void/func/List/Map/entity"; range key/value unknown. |
| `internal/sema/sema_test.go` | sema | 526 | bind tests | sema tests | Registry/type model tests | Cần thêm case carrier bool/float/vector + wire-id/nullable. |
| `internal/sema/check_test.go` | sema | 196 | bind tests | sema tests | Checker tests | Mỏng. |
| `internal/session/doc.go` | session | 4 | n/a | `session/doc.go` | Doc | OK. |
| `internal/session/session.go` | session | 46 | compiler pipeline | `session/compile.go` | Skeleton compile (validate inputs) | OK seam; chưa pipeline. |
| `internal/session/session_test.go` | session | 30 | compiler tests | session tests | Skeleton tests | Cơ bản. |
| `internal/source/doc.go` | source | 4 | n/a | `source/doc.go` | Doc | OK. |
| `internal/source/snapshot.go` | source | 135 | `internal/snapshot/*` | `source/manager.go` | Single-read immutable snapshot | Tốt. Cần test biên path/.. . |
| `internal/source/snapshot_test.go` | source | 81 | snapshot tests | source tests | Unit tests | Có. |
| `internal/source/snapshot_bench_test.go` | source | 28 | bench | bench | Bench | OK. |
| `internal/toolchain/doc.go` | toolchain | 4 | n/a | `toolchain/doc.go` | Doc | OK. |
| `internal/toolchain/load.go` | toolchain | 437 | `internal/loader/builtin.go` | `toolchain/load.go` | BuiltinSymbol parse + lib/editor source load | JSON boundary stringly; cần fixture parity stock mirror. |
| `internal/toolchain/editor.go` | toolchain | 233 | `internal/generation/*` | (không 1-1) | Normalize EditorGenSymbol + fingerprint | Allowlisted any-map; cần golden fixtures. |
| `internal/toolchain/editor_mirror.go` | toolchain | 216 | loader editor snapshot | builtin/editor parse | Typed EditorGen mirror parse | CẦN SỬA: cast `uint64(e.ID)` cho event ID signed int64 (mất dấu/giá trị âm). |
| `internal/toolchain/generation.go` | toolchain | 97 | generation context | `toolchain/generation.go` | Gom generation inputs | OK. |
| `internal/toolchain/load_test.go` | toolchain | 147 | loader tests | toolchain tests | Tests | Có. |
| `internal/toolchain/editor_test.go` | toolchain | 128 | generation tests | n/a | Tests | Có. |
| `internal/toolchain/toolchain_test.go` | toolchain | 24 | n/a | n/a | Smoke | Mỏng. |
| `internal/validate/doc.go` | validate | 4 | `internal/validate/*` | `validate/*` | Stub | Chưa implement. |

## Appendix B — Search checklist đã quét

- Quét toàn bộ file: `find compiler-v2.5/internal -maxdepth 3 -type f -name '*.go' | sort` (45 file).
- Quét stringly maps: `map[string]interface{}`/`map[string]any` chỉ còn `toolchain/editor.go` và rule archguard.
- Quét hardcode type-name strings: thấy `object/void/unknown/func/Type` còn trong `sema/typemodel.go`, `sema/check.go`, `sema/registry.go`, `toolchain/load.go` (data) và tests/lexer/dialect display.
- Quét generic base strings: `List/Map/entity` còn rải trong sema logic.
- So sánh carrier V1/V2/v2.5: V1 `internal/carrier/carrier.go` (descriptor table generic), V2 `sema/carrier.go` (operator ABI + literal kind cơ bản), v2.5 `sema/typemodel.go` (CarrierKind hẹp Int/String/Color).
- Đã chạy `go test ./compiler-v2.5/... -count=1` (FAIL archguard file-size ratchet; package khác PASS).

## Appendix C — Vấn đề cần xử lý trước (theo objective hiện tại)

1. **Enum carrier (P0):** mở rộng carrier typed theo AST node (Bool/Float/Vector2/Vector3/Quaternion, giữ Int/String/Color). Sửa `EnumCarrier/literalCarrier/carrierScalar/TypeInfo/assignability` để không ép qua int. Thêm tests.
2. **Hardcode string semantics (P0):** gom builtin type names/generic base/wire IDs vào constants/helpers typed; bỏ so sánh `"object"/"Type"/"void"/"func"` trong logic.
3. **File-size ratchet (P0 blocker):** split `sema/check.go` và `sema/registry.go` theo concern.
4. **Signedness bug (P1):** `toolchain/editor_mirror.go` cast `uint64(e.ID)` cho event ID signed. 

Nguồn đối chiếu chính: `archived/compiler-v1/internal/carrier/carrier.go`, `archived/compiler-v1/internal/bind/type_model.go`, `archived/compiler-v1/internal/parser/lexer_hand.go`, `archived/compiler-v2/sema/carrier.go`, `archived/compiler-v2/source/manager.go`, `archived/compiler-v2/toolchain/load.go`, `archived/compiler-v2/session/compile.go`, `compiler-v2.5/internal/*`.