# Phase 8 — B2 + G5 Task-Level Plan (resume-safe)

> **Trạng thái tại lúc viết:** G0–G4.5 DONE (E-073..E-078). Baseline harness: **74 pass / 0 false-reject / 2 false-accept / 2 wrong-code / 2 manifest** (`lab/stock-oracle/expected/baseline.md`). Toàn bộ `go test ./compiler-v2/...` xanh, `go vet ./compiler-v2/...` sạch. Lệnh cấm test trên Project Full vẫn hiệu lực (AGENTS.md) — mọi gate dưới đây chỉ dùng fixture/unit + harness `sema`/`session` trong `testdata/`.
> **Cách dùng khi resume:** đọc file này từ mục đang làm, chạy gate của mục đó, tick xong mới sang mục sau. Nếu một mục làm lệch số harness (khác 74 pass) thì dừng, truy nguyên trong mục đó, không chồng thêm thay đổi.

---

## B2 — Đóng nợ representation (làm trước G5, gate: vẫn 74 pass)

- [x] **B2.1** `sema/bind.go` `ForStmt`: thay `ParseTypeRef(ast.TypeRef{Name: iterType.Name})` bằng `b.ts.refOf(iterType)` để lấy element type của range.
- [x] **B2.2** Điền `Ref` tại mọi constructor `TypeInfo` còn thiếu: `addType` (bind.go:265), `record.go` addDecl/resolveAliases entries, `editor.go` Types entries, `resolveType` fallback (bind.go:295), graph-func registration (decls.go:100, kèm `Func`). Invariant mục tiêu: mọi `TypeInfo` production đều có `Ref` hoặc `Func` hoặc tên thuần không chứa `<`.
- [x] **B2.3** Xoá `CallSignature.Outs` (ghi ở record.go/calls.go/expr.go, chỉ đọc ở `OutType` không còn caller): out params suy ra từ `Params` lọc `IsOut`. Xoá luôn `OutType`, `ResultTypeRef`, `LookupCall`, `MatchOne` nếu `rg` xác nhận 0 caller ngoài định nghĩa.
- [x] **B2.4** `isNumericTypeName`/`isBasicScalar` (bind.go) chuyển sang tra `numericCarrierNames`/`scalarCarrierNames` trong `carrier.go` (một nguồn duy nhất).
- [x] **B2.5** Xoá nhánh tách chuỗi `<...>` trong `sema/types.go:parseTypeRef` (fallback tổng hợp). Thêm test khoá trong `sema/types_test.go`: `ParseTypeRef(ast.TypeRef{Name:"List<int>"})` (không Args) trả `Unknown=true`; structured Args vẫn đúng. Nếu harness regress khỏi 74: dừng, ghi lại điểm synthetic còn sót bằng `rg "TypeRef\{Name:"` và quay lại B2.1/B2.2 cho điểm đó — không khôi phục nhánh.
- [x] **B2.6** Gate: `go build ./compiler-v2/...`, `go vet ./compiler-v2/...` + `-tags parity ./compiler-v2/session/`, `go test ./compiler-v2/... -count=1`, harness `TestCorpusParityFixtures` = **74 pass** (sinh lại baseline.md).

## G5.1 — Mở rộng từ vựng IR (`compiler-v2/ir/program.go` + `ir/methods.go` mới)

Authority: V1 `compiler/internal/ir/ir.go:19-297`, `ir/methods.go`; GRAMMAR §7/§8/§10.

- [x] Thêm `CallMode` (`CallNormal/CallStart/CallWait`) + trường `Mode` trên `CallValue`; thêm `OutArg{Name string, Slot SlotID, Type TypeID}` và trường `Outs []OutArg` trên `CallValue`.
- [x] Thêm `ValueKind`: `ValueProperty`, `ValueCollectionRead`, `ValueGraphField`, `ValueVectorAxis`, `ValueEnum`, `ValueLocString`, `ValueFuncValue`; payload tương ứng `PropertyValue{Owner,Name,ID,ReadOnly}`, `CollectionRead{Target,Index,IsMap}`, `GraphFieldRef{Graph,Name}`, `VectorAxisValue{Base,Axis}`, `EnumValueIR{Enum,Member,Value,LocalType}`, `LocStringValue{Key,Args}`, `FunctionValueIR{Target,ResultType}` gắn vào `Value` như các payload hiện có.
- [x] `BinaryValue` thêm `Opcode string` + `Selector int`; `FieldAssignInstr` thêm `Op BinaryOp` (0 = gán thường); `ReturnInstr` thêm `Source ReturnSource` (`ReturnNone/ReturnValue`).
- [x] `Func` thêm `Scopes []Scope` với `Scope{Locals []ScopeLocal}`, `ScopeLocal{Name string, Slot SlotID}` — bản ghi của block scope để emit ở G6 không phải suy lại.
- [x] `ir/methods.go`: `CallValue.OutDeclarations() []OutArg`, `Func.VisibleSlot(stack []Scope, name) (SlotID,bool)` (hoặc API tương đương đơn giản), giữ mọi helper thuần dữ liệu.
- [x] Test mới `ir/program_test.go`: dựng Program chứa các payload mới, kiểm tra JSON field ổn định + `OutDeclarations` thứ tự positional.
- [x] Gate: build/vet + `go test ./compiler-v2/ir/... ./compiler-v2/lower/... ./compiler-v2/emit/...` xanh (chưa đổi lower nên harness phải giữ 74).

## G5.2 — Di chuyển lower theo từ vựng mới (`compiler-v2/lower/lower.go`)

- [x] Literal fail-closed: thay `fmt.Sscanf` (lower.go:360,367) bằng `sema.ParseIntLiteral`/`ParseFloatLiteral`; lỗi parse → diagnostic qua collector (`RuleUncompilableValue`, phase emit) thay vì im lặng thành 0. Gỡ import `fmt` nếu hết dùng.
- [x] Toán tử: `BinaryExpr` điền `Opcode`/`Selector` từ `sema.CarrierRegistry.OperatorABI` (construct qua `bf.Witness.Registry.Mirror`); compound assignment giữ `Op` (kể cả member/indexed qua `FieldAssignInstr.Op` và read-modify-write cho indexed bằng `CollectionRead` + binary + write-back dạng `AssignInstr` trên temp slot nếu cần theo V1 collection ABI).
- [x] Giá trị typed: `MemberExpr` phân biệt enum-witness (→ `ValueEnum`), vector axis X/Y/Z trên carrier vector (→ `ValueVectorAxis`), property tĩnh/đọc field (→ `ValueProperty`/`ValueGraphField`); `IndexExpr` → `ValueCollectionRead` thay cho `CallBuiltin "Get"` giả; `LocStringLitExpr` → `ValueLocString`; `FuncLitExpr`/funcpoint → `ValueFuncValue`; `TypeofExpr` giữ `ValueTypeof` kèm structured ref nếu có.
- [x] Block scope trong lowerer: ngăn xếp scope theo tên→slot (khớp binder), cấp slot đơn điệu không tái sử dụng trong một hàm, frame base = params rồi biến lặp; ghi `Func.Scopes` từ ngăn xếp này.
- [x] Test mới trong `lower/lower_test.go`: hex/bin/oct literal thành đúng giá trị, `0x` hỏng sinh diagnostic, compound member giữ `Op`, indexed read là `CollectionRead`, block-scope shadowing phân giải đúng slot.
- [x] Gate: suite toàn cây xanh + harness vẫn **74 pass** (sinh lại baseline.md). Nếu harness lệch: dừng, truy nguyên theo từng fixture regress (đừng vá lan).

## G5.3 — Đóng G5

- [x] Chạy `go test ./compiler-v2/... -count=1`, `go vet ./compiler-v2/...`, `go vet -tags parity ./compiler-v2/session/`, `go test ./compiler-v2/sema/ -race -count=1`.
- [x] Chạy harness đủ 80 fixture, sinh lại `lab/stock-oracle/expected/baseline.md`, ghi số vào EVIDENCE (E-079), cập nhật trạng thái trong `PHASE-8-GRAMMAR-FIRST-ROADMAP.md` + `HANDOFF.md` (mục này được viết trước một bước nếu session gián đoạn).
- [x] Retry IDA severity (DEBT-014) vẫn để trước G6; nếu vẫn không được thì giữ nguyên nợ, không chặn G5.

## Ngoài phạm vi (để G6/G7, không làm ở đây)

Emit/assembly/validate theo IR mới, manifest 3-pass, canonical comparator, cache/slot runtime, parser strictness cho 2 fixture syntax, event-conflict dispatch. G5 chỉ đổi biểu diễn trung gian + lower, không đổi wire đã phát ra.
