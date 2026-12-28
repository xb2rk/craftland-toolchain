# v2.5 / v1 / v2 Inventory (Deep Audit P2–P6 + P7 Seam)

Mục tiêu: deep audit toàn bộ `compiler-v2.5/` hiện tại từ **P2 → P6** (kèm seam P7 đang WIP: `emit`/`wire`/`session`/`validate`/`assembly`/`oracle`), đối chiếu trực tiếp với **`archived/compiler-v1/`** (behavior authority đã verify trên 6 project lớn) và chỉ rút bài học kiến trúc/boundary/OOP có chọn lọc từ **`archived/compiler-v2/`** (không copy coupling/simulation đường cụt của V2).

- **Ngày audit:** 2026-12-28
- **Phạm vi:** 80 file `.go` trong `compiler-v2.5/` (`cmd/fccompile` + `internal/*`).
- **Mức kiểm chứng:** đọc code trực tiếp (có số dòng), đối chiếu code-to-code với V1 `internal/bind/*`, và chạy thật `go test` / `go vet`.
- **Trạng thái file cũ:** Bản 2026-12-27 đã lỗi thời (khi đó chỉ có 45 file `.go`, `sema/check.go` 1363 dòng và `sema/registry.go` 1227 dòng vượt ratchet, `ir/lower/emit/wire/assembly/validate/oracle` mới chỉ là `doc.go`). Tài liệu này thay thế hoàn toàn bản cũ.

---

## 1. Evidence live baseline (`go test` / `go vet`)

Chạy ngày 2026-12-28 trên working tree hiện tại:

```text
go test ./compiler-v2.5/... -count=1
# craftland/compiler-v2.5/internal/emit [craftland/compiler-v2.5/internal/emit.test]
compiler-v2.5\internal\emit\emit_test.go:35:13: not enough arguments in call to Emit
	have (ir.Program)
	want (ir.Program, *toolchain.Generation)
compiler-v2.5\internal\emit\emit_test.go:52:13: not enough arguments in call to Emit
	have (ir.Program)
	want (ir.Program, *toolchain.Generation)
# craftland/compiler-v2.5/internal/session
compiler-v2.5\internal\session\session.go:62:18: not enough arguments in call to emit.Emit
	have (ir.Program)
	want (ir.Program, *toolchain.Generation)

PASS: internal/archguard (0.970s), internal/contract (0.875s), internal/dialect (0.890s),
      internal/frontend/lexer (1.224s), internal/frontend/parser (2.832s),
      internal/ir (0.732s), internal/lower (1.192s), internal/sema (1.170s),
      internal/source (0.722s), internal/toolchain (1.012s)
FAIL (build failed): internal/emit, internal/oracle, internal/session
NO TEST FILES: cmd/fccompile, internal/assembly, internal/frontend/ast, internal/validate, internal/wire

go vet ./compiler-v2.5/...
FAIL: cùng lỗi signature emit.Emit tại session/session.go:62 và emit/emit_test.go:35
```

- **Những blocker của bản 2026-12-27 đã được xử lý xong:**
  - `sema/check.go` (527) & `sema/registry.go` (474) đã split dưới cap 800 dòng; `archguard` ratchet đã rỗng và **PASS**.
  - `CarrierKind` đã mở rộng đủ `Int/String/Color/Bool/Float/Vector` (có `vectorHead` check) tại `sema/typemodel.go:11-105`.
  - `dialect.BuiltinType` đã thành SSoT cho scalar kind & wire pins (`dialect/dialect.go:59-169`).
  - `editor_mirror.go` đã dùng `int64` cho `EditorEnum.ID` & `EventsByFile` (hết bug cast `uint64`).
- **Rác working tree:** có file untracked `$p` ở repo root (`git status --short`).

---

## 2. Kết luận tổng quan (Verdict)

| Trục đánh giá | Kết luận ngắn |
| --- | --- |
| **Kiến trúc & Boundary** | Đúng hướng: single-read `source.Snapshot`, typed `contract`/`dialect`, core thuần qua `archguard`, split file `frontend`/`sema` sạch (< 800 dòng). |
| **Health hiện tại** | **Đang vỡ build** ở `emit_test.go`, `session.go`, `oracle` do lệch signature `emit.Emit`. `wire` chưa có test nào. |
| **Parity so với V1** | **Có 11 drift hành vi thật** ở `sema` (`check_call`, `check_expr`, `check`, `typemodel_assign`, `registry_resolve`). Chưa an toàn để khóa làm chuẩn trước khi sửa hoặc pin fixture. |
| **SSoT & Coupling** | Còn **16 wrapper `sorted*Keys` dư**, `EditorGenSymbol.json` bị **đọc/parse 2 lần**, `ir` import ngược `frontend/ast`, `sema.Build` gọi thẳng `parser.ParseFile`, `emit.go` chứa nhiều magic number/hardcode/hand-rolled parser, `wire` còn nguyên `map[int][]any` copy từ V1. |

---

## 3. P0 — Lỗi thật & vi phạm contract cần sửa ngay

| ID | File:Line | Vấn đề & Evidence | Tại sao sai / Rủi ro | Verdict |
| --- | --- | --- | --- | --- |
| P0-1 | `internal/session/session.go:62`, `internal/emit/emit_test.go:35,52` | Gọi `emit.Emit(lr.Program)` trong khi `emit.go:26` đổi thành `Emit(prog ir.Program, gen *toolchain.Generation)` (`b.gen` hiện chưa được dùng). | Làm gãy build `emit`, `session`, `oracle` và fail `go vet`. | **FIX** |
| P0-2 | `internal/emit/emit.go:277` | `m.V[wire.FuncCallerFieldType] = wire.V64(uint64(c.Target.Kind))` | Ghi ordinal enum nội bộ (`sema.Kind`) thẳng vào field opcode wire (`FuncCallerFieldType`) — **sai ABI**. | **FIX** |
| P0-3 | `internal/emit/emit.go:370` | `if e.Unary.Op == 2 { // OpNeg in AST; best-effort }` | Magic number thay vì hằng enum có kiểu; dễ lệch âm thầm nếu thứ tự enum thay đổi. | **FIX** |
| P0-4 | `internal/emit/emit.go:405-438` | Tự viết `parseInt64`, `parseFloat`, `unquote`. | Bỏ sót hex (`0x`), underscore (`1_000`), exponent (`1e-5`), float suffix, overflow, escape sequence và raw string (`` `...` ``). Dùng `strconv`. | **FIX** |
| P0-5 | `internal/emit/emit.go:51,99-103` | Hardcode field `6` (dù `wire/wire.go:150` đã định nghĩa `"declare"` ở field 6), hardcode `opProcessCtlReturn = 1006`, `opFuncDefCaller = 1011`. | Rải magic wire numbers ở `emit.go` thay vì SSoT tại `wire` / `dialect.Descriptor`. | **FIX** |
| P0-6 | `internal/sema/check.go:406-414` | `checkCond` switch `DomainOf(t)` chỉ xử lý `DomainBool`, `DomainInt`, `DomainFloat`, `DomainNotNumeric`. | `DomainInt64`, `DomainBigFloat`, `DomainNumber`, `DomainString` rơi khỏi switch và **âm thầm pass** (ví dụ `if ("abc")` không báo lỗi). | **FIX** |
| P0-7 | `internal/toolchain/editor.go:102-232`, `internal/toolchain/editor_mirror.go:164-174`, `internal/oracle/stock_test.go:47-50` | `EditorGenSymbol.json` bị **đọc và parse 2 lần**; `editor.go` là allowlist `map[string]interface{}` duy nhất trong `archguard_test.go:17-19`. | Vi phạm luật **single-read** và SSoT. Nên có 1 loader đọc 1 lần, trả cả `EditorMirror` + `EditorStable` (tốt nhất bỏ `map[string]interface{}`). | **FIX** |
| P0-8 | `internal/source/snapshot.go:28-35` | `Snapshot.Files()` copy slice header nhưng **không copy `File.Bytes`**. | Caller có thể mutate `f.Bytes[i]` làm hỏng tính bất biến của `Snapshot`. | **FIX** |
| P0-9 | `internal/wire/wire.go:27-40,322-329,346` | (1) `parseVarint` thiếu guard `shift >= 64` / 10 bytes. (2) `EncodeMsg` case `KMsg` nếu `v` không phải `*Msg`/`[]byte`/`uint64` vẫn đi xuống dòng 346 và **emit field 0 varint 0 giả**. | Input lỗi gây varint overflow hoặc xuất wire byte hỏng mà không báo lỗi. | **FIX** |
| P0-10 | Repo root `$p` | File rác untracked `$p` từ `git status --short`. | Ô nhiễm working tree. | **DELETE** |

---

## 4. Drift hành vi thật: v2.5 vs V1 (behavior authority)

So sánh trực tiếp từng rule trong `compiler-v2.5/internal/sema/` với `archived/compiler-v1/internal/bind/`:

| # | Quy tắc | V1 (reference 6 projects) | v2.5 (hiện tại) | Mức độ | Verdict |
| --- | --- | --- | --- | --- | --- |
| D-1 | **`out var` trùng tên / redeclare** | `bind/binding_calls.go:116-125,203-218`: **cấm** 2 `out var` trùng tên trong cùng call và **cấm** trùng tên biến đã có trong scope. | `sema/check_call.go:366-371`: gọi thẳng `c.define(out.Name, want)` — **âm thầm overwrite** biến cũ và cho trùng tên trong cùng call. | **Cao** | **FIX-DRIFT** |
| D-2 | **Call mode `start`/`wait`/async/void** | `bind/binding_calls.go:220-231`: `CallStart` cần `f.Async`; `CallWait` cần `f.Async && AsyncContext`; `CallExpression` cần `!f.Async && f.Result != ""`; call thường cấm `async` ngoài `AsyncContext`. | `sema/check_call.go:326-390`: **chưa check** call mode / `AsyncContext` (kể cả gọi hàm `void` ở expression position). | **Cao** | **FIX-DRIFT** |
| D-3 | **Unary `-` và `!` operand domain** | `bind/operators.go:40-49`: unary `-` chỉ nhận `int/float/Number/BigFloat` (**loại `int64`**). | `sema/check_expr.go:298-301`: dùng `isNumericDomain(d)` → **chấp nhận luôn `int64`**. Ngoài ra `!` ở v2.5 chấp nhận cả `int`. | **Trung bình** | **FIX-DRIFT** |
| D-4 | **`for` index loop khi thiếu `step`** | `bind/control.go:100,106-117`: biến lặp luôn có type `int`; khi chỉ có 2 bound bắt buộc parse được literal `int64` để suy step `1`/`-1`. | `sema/check.go:378-387`: gán `c.define(cl.Var, startT)` (theo `startT`) và **không check** ràng buộc literal khi thiếu `step`. | **Trung bình** | **FIX-DRIFT** |
| D-5 | **`checkCast` vào tuple** | `bind/binding_types.go:97-106`: **chỉ** cho cast sang tuple từ `object` hoặc `List<object>`. | `sema/check_call.go:65-69`: chỉ bác `src.Class == ClassScalar && !isObjectTop(src)` → lọt `List<int>`, `entity`, tuple khác. | **Trung bình** | **FIX-DRIFT** |
| D-6 | **Ambiguity ở `TierEditor` / `TierMirror`** | `bind/binding_calls.go:79-105`: hai package imported cùng khai báo tên → trả `nil` (ambiguous), không chọn bừa. | `sema/registry_resolve.go:231-265`: khi `len(ecands) > 1` hoặc `len(mcands) > 1`, sort theo `ID.String()` rồi **âm thầm lấy phần tử đầu**. | **Trung bình** | **PIN / AUDIT** |
| D-7 | **Project graph ambient fallback** | `bind/binding_calls.go` không mở bare graph project-wide không qua import. | `sema/registry_resolve.go:269-280`: mọi `KindGraph` ở `TierProject` đều visible unqualified trong toàn project. | **Thấp–TB** | **PIN / STOCK-CHECK** |
| D-8 | **Generic container rỗng trong `strictIn`** | `bind/source_types.go:143-154`: so `want == actual` (family phải khớp) trước khi đệ quy. | `sema/typemodel_assign.go:115-119`: `if len(actual.Args) == 0 { return true }` đặt **trước** check `actual.Family != expected.Family`. | **Thấp–TB** | **FIX-DRIFT** |
| D-9 | **`List.New`/`Map.New` trong assignability** | `bind/source_types.go:45-47`: nằm ngay trong `assignmentCompatibleAtMode` (mọi ngữ cảnh assign/arg/return). | `sema/check_expr.go:153-162`: chỉ xử lý ở `checkExprExpected`, **không** có trong `strictIn`. | **Thấp–TB** | **FIX-DRIFT** |
| D-10 | **Reverse nominal direction** | `bind/source_types.go:123-126`: chỉ kiểm tra chiều xuôi `nominalAssignable(actual -> want)`. | `sema/typemodel_assign.go:69-76`: tự thêm chiều ngược (`expected`'s nominal parents reaching `actual`). | **Thấp–TB** | **PIN / FIX-DRIFT** |
| D-11 | **`nullableOf` với `TierEditor` enum (`ERes*`)** | `bind/source_types.go:84-110`: không có case `KindEnum && TierEditor`; và chặn `nil` sau cast (`!value.NilCast`). | `sema/typemodel_assign.go:225-228`: cho mọi enum `TierEditor` nhận `nil` (comment: corpus-proven returns); chưa có cờ `NilCast`. | **Thấp** | **KEEP + FIXTURE** |
| D-12 | **Import path `./Assets/`, `IsLocal`, bare lib fallback** | `bind/declarations.go:109,130-143`: strip `./Assets/`, reject path không local (`!filepath.IsLocal`), và chỉ fallback editor/builtin khi `target == pathBase(target)`. | `sema/registry_build.go:236-275`: không strip `./Assets/`, không chặn `../` thoát root, và gọi `path.Base(target)` kể cả khi `target` có thư mục (ví dụ `../bad/Math.fcc` có thể match release `Math.fcc`). | **Trung bình** | **FIX-DRIFT** |
| D-13 | **Thứ tự ưu tiên `TierEditor` vs `TierLib` khi trùng basename** | `bind/declarations.go:109-116`: kiểm tra `editor` **trước** `BuiltinDeclaration` (`bs`). | `sema/registry_build.go:281-288`: `moduleTier` duyệt tuyến tính `ix.files` (đang xếp `TierLib` trước `TierEditor` tại `registry.go:424-432`) → **`TierLib` che mất `TierEditor`**, ngược hẳn V1. | **Trung bình** | **FIX-DRIFT** |

### Bổ sung drift & bug edge-case từ deep-read Lexer/Parser

| # | File:Line | Vấn đề cụ thể | Verdict |
| --- | --- | --- | --- |
| L-1 | `frontend/lexer/lexer.go:201-205` | `skipSpacesAndComments` kiểm tra `len(l.toks)>0 && l.toks[len(l.toks)-1].Kind == EOS && !l.nlsemi` sau `skipBlockComment()` — nếu trước block comment 1 dòng là `;` (ví dụ `x; /* c */ y`), hàm trả `true` sai logic (nên cho `skipBlockComment()` trả `bool`). | **FIX-P1** |
| L-2 | `frontend/lexer/lexer.go:307-316,392-400` | `1e`, `1e+` (exponent không có chữ số) âm thầm emit `FloatLit` không diagnostic. | **FIX-P1** |
| L-3 | `frontend/lexer/lexer.go:330-385` | `0x`, `0b`, `0o` (prefix không có chữ số) âm thầm emit `IntLit` không diagnostic. | **FIX-P1** |
| L-4 | `frontend/lexer/lexer.go:495-511` | `lexColor` nhận độ dài bất kỳ `>= 1` (`#a`, `#1234567890`), đẩy lỗi sang `emit.go` (chỉ nhận 3/4/6/8). | **PIN / FIX-P1** |
| L-5 | `frontend/lexer/lexer.go:513-532,571-589` | `lexPlusMinus` và `lexAmpPipe` **giống hệt nhau** — duplicate helper; `lookupKeyword` (`L665-670`) là wrapper dư; `errorf` (`L170`) nhận `fmt.Sprintf(...)` dù không format. | **REFACTOR-P1** |
| P-1 | `frontend/parser/parser_expr.go:226-228,470-473` | `atBasicLitStart()` và `parsePrefix()` chỉ check `IntLit \| FloatLit` sau `-`, **thiếu `ImagLit`** dù `basicLit()` (`L29-31`) có xử lý `-<imag>`. | **FIX-P1** |
| P-2 | `frontend/parser/parser_stmt.go:46-49` | `stmtListUntil` dùng `if p.atAny(Semi, EOS)` (1 lần) thay vì `for` → gặp `;;` sẽ đẩy `;` thứ 2 vào `exprStatement()` gây lỗi `"expected expression"`. | **FIX-P1** |
| P-3 | `frontend/parser/parser_stmt.go:252-264` | `withHeadRetry` hardcode `p.noTuplePrefix = false` thay vì save/restore giá trị cũ (giống bug `genericFirst` ở `parser.go:289-301`). | **FIX-P1** |
| P-4 | `frontend/parser/parser_expr.go:440-442` | `callArgumentList()` cho phép trailing comma (`foo(a, b,)`) — cần pin stock probe (note: decl params đã probe reject). | **PIN** |
| P-5 | `frontend/parser/parser_stmt.go:294-298` | `finishFor` là wrapper 4 dòng chỉ gọi đúng 1 chỗ. | **HYGIENE-P2** |
| P-6 | `frontend/parser/parser_decl.go:132-156` | `defineIsFuncPoint` không chặn `depth < 0` khi gặp dấu đóng lạc. | **HYGIENE-P2** |
| P-7 | `frontend/parser/parser_expr.go:496-515` | `parsePrimary` chấp nhận `(out var x)` trong expression position (cần pin xem V1/stock có cho không). | **PIN** |

---

## 5. P1 — Single-Source-of-Truth, Duplicate & Coupling

### A. Duplicate helpers (cần gom về 1 chỗ)
1. **16 wrapper 1 dòng quanh `sortedKeys`**:
   - `toolchain/load.go:293-295`: `sortedFileKeys`, `sortedCompKeys` (cộng `Mirror.Digest()` tự viết sort thủ công ở dòng 238–270).
   - `toolchain/editor_mirror.go:152-160`: `sortedEditorFiles`, `sortedEditorCompKeys`, `sortedEditorEnumFiles`, `sortedEditorEnumKeys`, `sortedEditorEventFiles`.
   - `sema/registry.go:334-344`: `sortedEditorCompFiles`, `sortedEditorEnumFiles`, `sortedEditorEnumKeys`, `sortedKeys64Files`.
   - `sema/registry_resolve.go:302-310`: `sortedKeys64`, `sortedIDFiles`, `sortedCompFiles`, `sortedCompKeys`.
   - `sema/registry_build.go:379`: `sortedNamesOf`.
   - → Gom về 1 helper generic duy nhất (hoặc `maps.Keys` + `slices.Sort`).
2. **Duplicate binary/hash helpers**:
   - `dialect/dialect.go:340-343` `i64be` trùng hoàn toàn với `contract/digest.go:38-42` `contract.IDBytes`.
   - `toolchain/editor.go:206-215` gọi thẳng `sha256.Sum256` + `hex.EncodeToString` thay vì `contract.SumSHA256`.
3. **Duplicate alias 1 dòng & quote strip**:
   - `frontend/parser/parser.go:248` `spanBetween` = alias của `spanOf`.
   - `sema/check.go:525` `typeName` = alias của `t.Display()`.
   - `sema/registry_build.go:207` `stripQuotes` trùng vai trò với `emit/emit.go:433` `unquote`.
4. **Duplicate JSON schema structs**:
   - `toolchain/load.go:52-77` (`mirrorFile`) và `toolchain/editor_mirror.go:37-63` (`editorMirrorDoc`) lặp schema `Components`/`Props`/`Enums`/`Events`.
5. **Duplicate `SymbolID` mất type safety**:
   - `sema.SymbolID` (`sema/registry.go:86-92`) dùng typed `Tier`/`Kind`, còn `ir.SymbolID` (`ir/ir.go:18-25`) nhân bản bằng `uint8` (`lower.go:379` phải cast).
6. **Duplicate raw field constants trong `wire`**:
   - `wire/value.go:23,33,71,76,81` dùng số `4,6,8,10,11` thay vì hằng `VarValueField*`.
   - `wire/helpers.go:41` dùng số `1` thay vì `VarValueFieldIsList`.
   - `wire/access.go` thiếu `GraphFieldDeclare = 6`.
   - `wire/wire.go:1` vẫn ghi stale comment `// Package compwire...`.

### B. Coupling ngược / rò rỉ abstraction giữa các phase
1. **`ir` import trực tiếp `frontend/ast`** (`ir/ir.go:6`): phụ thuộc `ast.TypeKind`, `ast.GenericFamily`, `ast.AssignOp`, `ast.UnaryOp`, `ast.BinaryOp`. Nên tách enum riêng trong `ir` (hoặc `dialect`/`contract`).
2. **`sema.Build` gọi thẳng `parser.ParseFile`** (`sema/registry.go:404`): khóa đường parallel/cache parse của `session` ở P8. Nên tách seam để `session` parse 1 lần và truyền AST vào `sema.Build`.
3. **Mất thông tin khi lower `sema` → `ir`** (`lower/lower.go`):
   - `lowerSemaType` (`L396-416`) bỏ rơi `ColorCarrier`, `Symbol`, `Func`.
   - `lowerDomainType` (`L418-430`) bỏ rơi `dt.Qualifier` và để `Builtin = 0`.
   - `IdentExpr` (`L264-266`) không bao giờ gắn `Symbol`/`HasSym` vì `sema.CheckResult` chưa export ident facts.
   - `lowerLiteralKind` (`L432-449`) thiếu `ast.LitImag`, `ast.LitRune` (rơi về `ir.LitInvalid`).
   - `lowerVarDeclStmt` (`L177-187`) vs `lowerField` (`L70-80`) và `lowerAnonFunc` (`L240-253`) vs `lowerFunc` (`L82-93`) trùng logic.
4. **String fallback còn sót sau khi đã có `dialect.BuiltinType`**:
   - `sema/check.go:504-517` (`isVectorType`) và `sema/typemodel.go:506-514` (`isEntityLike`) vẫn fallback so chuỗi `t.Name` và `t.Symbol.ID.Name`.
   - `sema/registry_build.go:296-305` (`harvestRoles`) so chuỗi `string(RoleEventID)` / `string(RolePropID)` thay vì `dialect.BuiltinByName`.
5. **Diagnostic chưa có canonical `Sort()`**: `contract/diag.go:66-101` (`Collector.Items()` trả thứ tự chèn).
6. **Lỗ hổng `archguard`** (`archguard/archguard_test.go`):
   - Thiếu `"wire"` trong `core` packages (`L47-50`).
   - `TestFrontendSemaFileSizes` chưa canh `ir`, `lower`, `emit`, `wire`.
   - `TestCorePackagesNoDirectIO` dùng `strings.Contains` thô (`"\"os\""`) thay vì `go/parser`, và chưa cấm `time.Now`/`math/rand`.

---

## 6. P2 — Băm nhỏ responsibility & Hygiene

- **`emit/emit.go` (509 dòng)**: mixed CRLF/LF (`L442, L487, L507`), gôm emit graph/stmt/value + literal parsing + `stmtKindName`/`exprKindName` (nên là `String()` method trong `ir/ir.go`). Đề xuất tách: `emit_graph.go`, `emit_stmt.go`, `emit_value.go`, `emit_literal.go`.
- **`frontend/parser/parser.go:289-301`**: `parseExprRetry` hardcode reset `p.genericFirst = true` thay vì save/restore giá trị cũ.
- **`sema/check.go:134,205,241,443`**: báo lỗi `"unknown type %s"` in `dt.Type.Name` thay vì `dtDisplay(dt)` → mất qualifier/generic.
- **`sema/registry_build.go:281-288`**: `moduleTier(base)` linear scan `ix.files` mỗi lần resolve import (nên build map 1 lần).
- **`session/session.go:65-69`**: vẫn gọi `assembly.Assemble(g)` kể cả khi `validate.ValidateGraph(g)` báo lỗi; `opts` chưa dùng.
- **Unnecessary byte copies**: `source/snapshot.go:128` và `toolchain/load.go:402` đều `append([]byte(nil), data...)` lên slice mà `fs.ReadFile` vừa cấp phát mới.

---

## 6b. Hiệu năng, Allocation & Đề xuất tối ưu (Hot-path Audit)

| Mức độ | File:Line | Hotspot | Đề xuất tối ưu |
| --- | --- | --- | --- |
| **CRITICAL** | `internal/toolchain/editor.go:76-88,130-135` | `symSortKey` gọi **`json.Marshal` bên trong comparator của `sort.SliceStable`** trên `map[string]interface{}` → $O(N \log N)$ lần re-serialize JSON khi sort `FileSpaces`, `entries`, `items`, `members`! | Sort trực tiếp theo typed fields (`Path`, `Name`, `ID`) từ struct typed đã parse 1 lần chung với `editor_mirror.go`. |
| **CRITICAL** | `internal/frontend/parser/parser_expr.go:200-211` | `braceLiteral()` backtrack **tuần tự `listV` → `tupleV` → `mapV`** với full recursive parse. Nested `{ { ... } }` có thể nổ **$O(3^d)$**. | Nhìn token phân biệt ngay sau phần tử đầu (`,`/`}` → list, `=` → tuple, `:` → map) thay vì re-parse cả cây. |
| **HIGH** | `internal/sema/registry_resolve.go:27-45` | `ParsedByOrig` **duyệt tuyến tính `ix.files` 2 lần** cho mỗi file. `lower.Lower` gọi trong vòng lặp → **$O(N^2)$** (PVZ ~100k, fish-it ~275k vòng lặp). | Thêm `byOrigID map[contract.FileID]*FileInfo` trong `buildIndexes()` → $O(1)$. |
| **HIGH** | `internal/sema/registry_build.go:322-329` | `sortedIDs()` cấp phát & sort lại toàn bộ 13k–15k symbols và gọi `id.String()` (nối chuỗi!) trong comparator **mỗi lần** gọi (`buildIndexes`, `harvestRoles`, `buildComponentBases`, `Digest`, `Symbols`). | So sánh trực tiếp các field `(Tier, Module, Kind, Owner, Name)` (0 allocation), hoặc cache `sortedIDs` sau `buildIndexes`. |
| **HIGH** | `internal/sema/registry_build.go:281-288` | `moduleTier(base)` linear scan `ix.files` trên mỗi import. | Precompute `map[string]Tier` 1 lần (đồng thời sửa bug ưu tiên `TierEditor > TierLib`, D-13). |
| **MEDIUM** | `internal/wire/wire.go:346,350` | `EncodeMsg` gọi `EncodeFields([]RawField{rf})` (cấp phát slice + buffer mới) **cho từng field** rồi mới sort & copy vào `bytes.Buffer`. | Sort keys/items trước, encode thẳng vào 1 `[]byte` buffer duy nhất. |
| **MEDIUM** | `internal/frontend/lexer/lexer.go:56-60,513-597` | `Lex()` không pre-alloc `l.toks`; `simple`/`lexEqOp`/`lexPlusMinus`/`lexAngle` cấp phát `string` mới cho từng `(`, `)`, `,`, `+`, `==`. | Pre-alloc `make([]Token, 0, len(src)/4)` và dùng static string từ `kind.String()` cho operator/punctuator. |
| **MEDIUM** | `internal/sema/registry_resolve.go:170-217` | `resolve()` cấp phát `foundModules` + `seenSym` map trên **mọi** lần resolve unqualified chạm imports. | Fast-path khi chỉ có 1 import match / slice nhỏ thay vì 2 map cho hot path. |
| **LOW** | `internal/frontend/parser/parser_decl.go:475-501` | `tryIdentLiteralValue()` speculate `domainType()` rồi `typeRule()` **2 lần** trên mọi field init (`x = 1`, `x = "a"`). | Fast-check lookahead `.` trước khi speculate. |

---

## 7. File-by-file inventory (80 file `.go`)

### P3 — Foundation (`contract`, `source`, `dialect`, `toolchain`, `archguard`)

| File | LOC | Vai trò | Verdict |
| --- | ---: | --- | --- |
| `internal/archguard/archguard_test.go` | 129 | Guard no any-map, no core IO, file-size cap 800 | **REFACTOR-P1**: thêm `wire` vào core, mở size cap cho `ir`/`lower`/`emit`/`wire`, dùng `go/parser`. |
| `internal/contract/doc.go` | 3 | Doc package | **KEEP** |
| `internal/contract/span.go` | 16 | `FileID`, `Span` | **KEEP** |
| `internal/contract/diag.go` | 101 | `RuleID`, `Phase`, `Severity`, `Diagnostic`, `Collector` | **REFACTOR-P1**: thêm `SortDiagnostics` chuẩn. |
| `internal/contract/digest.go` | 42 | `Digest`, `SumSHA256`, `SumParts`, `IDBytes` | **KEEP** (nguồn SSoT cho `i64be` & `sortedKeys`). |
| `internal/contract/contract_test.go` | 55 | Unit tests | **KEEP** |
| `internal/source/doc.go` | 3 | Doc package | **KEEP** |
| `internal/source/snapshot.go` | 134 | Single-read immutable `Snapshot`, `NormalizePath` | **FIX-P0**: deep-copy `Bytes` trong `Files()`; bỏ copy dư sau `fs.ReadFile`. |
| `internal/source/snapshot_test.go` | 80 | Unit tests | **KEEP** |
| `internal/source/snapshot_bench_test.go` | 27 | Bench | **KEEP** |
| `internal/dialect/doc.go` | 3 | Doc package | **KEEP** |
| `internal/dialect/dialect.go` | 343 | `ScalarKind`, `BuiltinType` pins SSoT, `Descriptor`/`Lookup` | **REFACTOR-P1**: xóa `i64be` trùng `contract.IDBytes`. |
| `internal/dialect/dialect_test.go` | 123 | Unit tests | **KEEP** |
| `internal/dialect/dialect_bench_test.go` | 17 | Bench | **KEEP** |
| `internal/toolchain/doc.go` | 3 | Doc package | **KEEP** |
| `internal/toolchain/generation.go` | 96 | `Generation` + Raw/Semantic digest split | **KEEP** |
| `internal/toolchain/load.go` | 435 | `ParseMirror`, `ValidateScalars`, `LoadLibSources`/`LoadEditorSources` | **REFACTOR-P1**: bỏ wrapper `sortedFileKeys`/`sortedCompKeys`, dùng chung JSON struct với `editor_mirror.go`. |
| `internal/toolchain/editor.go` | 232 | `NormalizeSymbolBytes`, `EditorFingerprintParts` (`map[string]interface{}`) | **FIX-P0**: gộp single-read với `editor_mirror.go`, dùng `contract.SumSHA256`, bỏ allowlist `any`-map. |
| `internal/toolchain/editor_mirror.go` | 174 | Typed `EditorMirror` (`int64` IDs) | **REFACTOR-P1**: bỏ 5 wrapper `sortedEditor*`, gộp read với `editor.go`. |
| `internal/toolchain/load_test.go` | 146 | Tests | **KEEP** |
| `internal/toolchain/editor_test.go` | 127 | Tests | **KEEP** |
| `internal/toolchain/toolchain_test.go` | 23 | Smoke test | **KEEP** |

### P4 — Frontend (`ast`, `lexer`, `parser`)

| File | LOC | Vai trò | Verdict |
| --- | ---: | --- | --- |
| `internal/frontend/ast/ast.go` | 92 | Core interfaces `Node`/`Decl`/`Stmt`/`Expr`, `File`, `ImportDecl`, `Decorator` | **KEEP** |
| `internal/frontend/ast/decls.go` | 218 | Decl nodes | **KEEP** |
| `internal/frontend/ast/exprs.go` | 280 | Expr nodes | **KEEP** |
| `internal/frontend/ast/stmts.go` | 215 | Stmt nodes | **KEEP** |
| `internal/frontend/ast/types.go` | 141 | TypeRef/DomainType/Signature/AliasExpr | **KEEP** |
| `internal/frontend/lexer/doc.go` | 2 | Doc package | **KEEP** |
| `internal/frontend/lexer/token.go` | 391 | `Kind`, keyword tables, `EOSCapable` | **KEEP** |
| `internal/frontend/lexer/lexer.go` | 670 | Hand lexer (V1 parity, NLSEMI, BOM, CRLF, NBSP) | **KEEP** (gần V1 nhất, dưới cap 800). |
| `internal/frontend/lexer/lexer_test.go` | 254 | Unit tests | **KEEP** |
| `internal/frontend/lexer/equiv_test.go` | 94 | Golden equiv vs V1 | **KEEP** |
| `internal/frontend/lexer/lexer_fuzz_test.go` | 21 | Fuzz | **KEEP** |
| `internal/frontend/lexer/lexer_bench_test.go` | 47 | Bench | **KEEP** |
| `internal/frontend/parser/parser.go` | 432 | Core cursor, depth guard 512, speculation, `parseExprRetry` | **HYGIENE-P2**: save/restore `genericFirst`, xóa alias `spanBetween`. |
| `internal/frontend/parser/parser_decl.go` | 501 | Decl/import/graph parsing | **KEEP** |
| `internal/frontend/parser/parser_stmt.go` | 393 | Stmt/control parsing | **KEEP** |
| `internal/frontend/parser/parser_expr.go` | 523 | Expr parsing, generic/tuple ambiguity | **KEEP** |
| `internal/frontend/parser/parser_type.go` | 198 | Type parsing | **KEEP** |
| `internal/frontend/parser/parser_test.go` | 222 | Unit tests | **KEEP** |
| `internal/frontend/parser/corpus_test.go` | 61 | Corpus differential test | **KEEP** |
| `internal/frontend/parser/parser_fuzz_test.go` | 30 | Fuzz | **KEEP** |
| `internal/frontend/parser/parser_bench_test.go` | 32 | Bench | **KEEP** |

### P5 — Sema (`internal/sema`)

| File | LOC | Vai trò | Verdict |
| --- | ---: | --- | --- |
| `internal/sema/doc.go` | 3 | Doc package | **KEEP** |
| `internal/sema/registry.go` | 474 | `Tier`/`Kind`/`SymbolID`/`Symbol`/`Index`/`Build` | **REFACTOR-P1**: tách parse khỏi `Build`, bỏ 4 wrapper `sorted*`, xem lại `literalFromRaw`. |
| `internal/sema/registry_build.go` | 434 | Register mirror/headers/project, join wire IDs, imports, roles | **REFACTOR-P1**: bỏ `sortedNamesOf`/`stripQuotes`, cache `moduleTier`, dùng `dialect.BuiltinByName` ở `harvestRoles`. |
| `internal/sema/registry_resolve.go` | 312 | `ResolveType`/`ResolveCallable`, `Digest` | **FIX-DRIFT / P1**: pin ambiguity fallback ở `TierEditor`/`TierMirror` & ambient graph; bỏ 4 wrapper `sorted*`. |
| `internal/sema/typemodel.go` | 519 | `CarrierKind` (đủ 6 loại), `TypeInfo`, `Classify`, `SameType`, `DomainOf` | **REFACTOR-P1**: giảm string fallback ở `isEntityLike`. |
| `internal/sema/typemodel_assign.go` | 378 | `StrictAssignable`, `strictIDPair`, `nullableOf`, `entityAssignable`, `PermissiveAssignable` | **FIX-DRIFT**: check family trước empty args (D-8), hỗ trợ `List.New`/`Map.New` (D-9), pin D-10/D-11. |
| `internal/sema/check.go` | 527 | `Check`/`CheckWithResult`, graph/header/stmt/for/cond/return/compound | **FIX-P0 / DRIFT**: sửa `checkCond` (P0-6), `checkFor` (D-4), dùng `dtDisplay(dt)` trong diag, bỏ alias `typeName` & string fallback `isVectorType`. |
| `internal/sema/check_call.go` | 522 | `checkCast`, `checkMember`, composites, `checkCallNode`/`callSignature` | **FIX-DRIFT**: `out var` duplicate/redeclare (D-1), call mode `start`/`wait`/async (D-2), tuple cast (D-5). |
| `internal/sema/check_expr.go` | 410 | `checkExpr`, `checkExprExpected`, `checkIdent`, `checkUnary`, `checkBinaryOperands` | **FIX-DRIFT**: unary `-` loại `int64` & rà lại `!` (D-3); export ident symbol facts cho P6. |
| `internal/sema/sema_test.go` | 530 | Registry & typemodel tests | **KEEP** |
| `internal/sema/check_test.go` | 267 | Checker tests | **KEEP** (bổ sung tests cho D-1..D-11). |
| `internal/sema/check_more_test.go` | 52 | Extra checker tests | **KEEP** |
| `internal/sema/check_more2_test.go` | 42 | Extra checker tests | **KEEP** |
| `internal/sema/check_coverage_test.go` | 12 | Coverage test | **KEEP** |

### P6 + P7 Seam (`ir`, `lower`, `wire`, `emit`, `validate`, `assembly`, `session`, `oracle`, `cmd`)

| File | LOC | Vai trò | Verdict |
| --- | ---: | --- | --- |
| `internal/ir/doc.go` | 3 | Doc package | **KEEP** |
| `internal/ir/ir.go` | 407 | Typed IR nodes (`Program/Module/Graph/Stmt/Expr`) | **REFACTOR-P1**: bỏ import `frontend/ast`, dùng chung `SymbolID`, thêm `StmtKind.String()` & `ExprKind.String()`. |
| `internal/ir/ir_test.go` | 10 | Smoke test | **KEEP** (mở rộng test). |
| `internal/lower/doc.go` | 3 | Doc package | **KEEP** |
| `internal/lower/lower.go` | 453 | Lower AST + `sema.CheckResult` → `ir.Program` | **REFACTOR-P1**: giữ `Qualifier`/`Builtin`/`LitImag`/`LitRune`, gắn `Ident.Symbol`, gộp `lowerVarDecl`/`lowerFuncParts`. |
| `internal/lower/lower_test.go` | 237 | Unit tests | **KEEP** |
| `internal/wire/wire.go` | 374 | Protobuf codec + `Schemas` table (`map[int][]any`) | **FIX-P0 / P1**: guard `parseVarint`, fix `KMsg` zero-field bug, sửa comment `compwire`, thêm tests/fuzz. |
| `internal/wire/access.go` | 186 | Msg getters + field constants | **REFACTOR-P1**: thêm `GraphFieldDeclare = 6`. |
| `internal/wire/value.go` | 83 | Scalar/vector `VarValue` builders | **REFACTOR-P1**: thay raw numbers `4,6,8,10,11` bằng hằng. |
| `internal/wire/helpers.go` | 64 | `NewMsg`, `FuncVal`, `ListVal`, `Caller` | **REFACTOR-P1**: thay raw `1` bằng `VarValueFieldIsList`. |
| `internal/emit/doc.go` | 3 | Doc package | **KEEP** |
| `internal/emit/emit.go` | 509 | IR → `*wire.Msg` (WIP vertical slice) | **FIX-P0 / SPLIT-P2**: sửa P0-2..P0-5, chuẩn hóa LF, tách `emit_{graph,stmt,value,literal}.go`. |
| `internal/emit/emit_test.go` | 60 | Unit tests | **FIX-P0**: cập nhật lời gọi `Emit(prog, gen)`. |
| `internal/validate/doc.go` | 3 | Doc package | **KEEP** |
| `internal/validate/validate.go` | 27 | Kiểm tra tên graph cơ bản (WIP) | **KEEP** (thêm unit test). |
| `internal/assembly/doc.go` | 3 | Doc package | **KEEP** |
| `internal/assembly/assembly.go` | 19 | Encode + wrap blob (WIP) | **KEEP** (thêm unit test). |
| `internal/session/doc.go` | 3 | Doc package | **KEEP** |
| `internal/session/session.go` | 71 | Orchestrator `Compile` | **FIX-P0**: truyền `gen` vào `emit.Emit`, skip `Assemble` khi `validate` có lỗi, sort diagnostics. |
| `internal/session/session_test.go` | 29 | Unit tests | **KEEP** |
| `internal/oracle/doc.go` | 3 | Doc package | **KEEP** |
| `internal/oracle/stock_test.go` | 94 | Stock vs v2.5 smoke harness | **FIX-P1**: sẽ build xanh sau P0-1; sửa double-read `EditorGenSymbol.json` sau P0-7. |
| `cmd/fccompile/main.go` | 7 | Stub CLI entrypoint | **KEEP** |

---

## 8. Thứ tự refactor đề xuất (increment nhỏ, revert được)

1. **Increment 1 — Build xanh & P0 safety:** sửa `emit.Emit` callers (`session.go`, `emit_test.go`), xóa file rác `$p`, sửa `checkCond` (P0-6), `emit.go` (P0-2..P0-5 + LF), `snapshot.go` deep-copy (P0-8), `wire.go` varint/`KMsg` bug (P0-9).
2. **Increment 2 — V1 Parity (D-1 → D-5, D-8, D-9):** chốt rule `out var` redeclare, call mode `start`/`wait`/async, unary `-`, `for` index loop, tuple cast, empty generic container family, `List.New`/`Map.New` — kèm fixture accept/reject cho từng rule.
3. **Increment 3 — SSoT & Single-read:** gộp đọc `EditorGenSymbol.json` 1 lần (bỏ allowlist `map[string]interface{}`), xóa 16 wrapper `sorted*Keys`, xóa `i64be`/`spanBetween`/`typeName`/`stripQuotes`, thêm `contract.SortDiagnostics`, gom JSON structs giữa `load.go` và `editor_mirror.go`.
4. **Increment 4 — Khóa seam P6 trước khi mở P7:** đưa `StmtKind.String()`/`ExprKind.String()` về `ir`, tách enum IR khỏi `frontend/ast`, dùng chung `SymbolID`, giữ `Qualifier`/`Builtin`/`LitImag`/`LitRune` & export `Ident` symbol facts từ `sema`, thêm tests/fuzz cho `wire` và mở rộng `archguard`.
