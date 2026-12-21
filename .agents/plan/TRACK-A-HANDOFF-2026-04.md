# Track A Handoff (focused) — 2026-04

## Mục tiêu

- Refactor/bao quát **Track A (OB56 compiler)** theo cách generic (không heuristic theo project/tên), tập trung 5 project đã convert + có `Temp/UGCLanguage/editorGen` sẵn.
- Không làm A1 REA deep trace và **không đụng plantsvspet** (theo chỉ đạo user).
- Không đổi behavior: mọi slice phải xanh gate.

## Ràng buộc / quy tắc bắt buộc

- **KHÔNG hardcode theo project/tên/heuristic.** Chỉ sửa generic compiler/tooling.
- **Gate mỗi slice** (nhưng **KHÔNG commit từng gate nhỏ**):
  - `go vet ./compiler/internal/compiler/...` (khi đổi Go)
  - `go run ./tools/cmd/crafttool verify --skip-format` => phải `[verify] OK`
  - 5-project parity (stock OB56): `go run ./tools/cmd/crafttool parity --test '^TestParityProjectWithStock$' --project <P> --editorgen <P>/Temp/UGCLanguage/editorGen --compiler "<stock exe>"`
- **Commit rule (user yêu cầu):** chỉ commit 1 lần khi xong hẳn cả cụm tính năng/round hoặc khi user yêu cầu commit. CẤM commit 1 nhỏ = 1 commit.
- Không dùng JS/Python/PowerShell để patch code/file; dùng `tools.read/edit/write` (shell chỉ để build/test/probe).
- Không dọn file lạ của user. Dọn `Temp/opencode` và opencode npm cache khi cần.
- Preview/Publish vẫn giữ stock direct cho đến khi đủ gate (không đổi hành vi sản phẩm).

## Gate / môi trường đã dùng

- Stock compiler: `C:\Users\hoangtuan.ngo_ctv\AppData\Local\Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release\fccompile_external_OB56.exe`
- 5 project gate (ổn định):
  - `D:/Craftland Projects/PlantsVsZombiesFCC`
  - `D:/Craftland Projects/DigAPet`
  - `D:/Craftland Projects/fish-it`
  - `D:/Craftland Projects/LethalRun`
  - `D:/Craftland Projects/StealAPet-2611041441-build`
- Lệnh parity mẫu (PowerShell shell, chỉ chạy test): chạy lần lượt từng project với `--editorgen <project>/Temp/UGCLanguage/editorGen`.

## Đã làm (evidence)

- Branch: `main` (clean tại thời điểm handoff).
- Đã có 58 commit focused no-behavior-change đã push: `e856007..8781c06` (2026-04-18).
- Mỗi commit trong dải này được ghi nhận là đã pass: `go vet` (khi áp dụng) + `crafttool verify --skip-format` OK + 5-project parity PASS (PVZ/DigAPet/fish-it/LethalRun/StealAPet).
- Các commit gần cuối (ví dụ): `b044ef0`, `b2e788f`, `b689a08`, `b3e0366`, `9783530`, `33ca7ba`, `9407648`, `3cc1a35`, `f750eb7`, `853489f`, `151fd58`, `b12c7fe`, `8781c06`.

## Phạm vi đã chạm (thực tế, cơ học)

### A5 (ABI/constants/table) — mới một phần

- Đã gom/thêm constants ABI rải rác: `abiTypeLocString/Color/Vector2/Vector3/Quaternion`, `abiTypeEntity`; thay literal `Color`/number/entity ở một số path.
- Chưa có bảng/table ABI/intrinsic/call mapping hoàn chỉnh; còn nhiều literal/mapping phân tán.

### S2 (TypeRef/TypeShape) — mới wiring nhẹ

- Đã normalize qua `TypeRef` ở nhiều entrypoint low-risk: `type_model` (`isKnownType`/`scalarCarrier`/`nilCastDefault`), `binding_types` (`canAssign`/`operandAssignable`/`enumAssignableTo`/`rootEntityType`/`scalarZeroLiteral`/`collectionTypes`/`numberType`), `emit` (`baseTypeIDOf`/`typeIDOf` paths đã có), `emit_lower` (`encodeLiteralValue`/`literalVarValue`), `emitgraph` (`scalarDefault`), `resource` (`namedTypeID`/`componentType`), `aliases` (`aliasDeclaration`), `tuple_fields` (`tupleDeclaration`/`tupleDeclarationAt`/`bindTupleLiteral`/`bindTupleField`), `source_types` (`nominalParents`/`nominalAssignable`/`collectionAssignable`/`componentTypeAssignable`/`functionSignature`/`sameFunctionType`/`sameSourceType`/`sameBuiltinType`), `replication` (`isEntity`/`entityComponentAssignable`/`componentName`), `enums` (`enumElement`/`enumElementType`/`enumScalar`), `binding.go` (`bindAfterType` expected).
- Chưa propagate TypeRef/TypeShape end-to-end qua bind/lower/emit trung tâm; còn nhiều nơi dùng raw type string.

### S1 (BindingKey/bind-pass) — mới một phần

- Có sẵn `BindingKey/bindKey/bindDerivedTypeID` (`binding_key.go`); đã migrate một số bind/witness/path và bỏ direct `bind(typeSpace,...)` còn lại trong `parity_compare.go` (return/local var type bind paths).
- Chưa dọn hết bind-pass/comparator đặc thù trong parity compare / các site khác.

## Còn thiếu (chính, cần làm tiếp)

1. **A5 hoàn thiện có kiểm soát**: lập bảng/table cho ABI scalar/type/intrinsic/call mapping còn rải rác; chỉ thay cơ học, gate 5 project sau mỗi cụm.
2. **S2 nối sâu hơn**: đưa TypeRef/TypeShape qua các đường bind/lower/emit trung tâm (không chỉ normalize đầu vào). Ưu tiên path có type string quyết định hành vi nhưng vẫn no-behavior-change.
3. **S1 dọn bind/compare đặc thù**: migrate các bind/comparator pass ad-hoc còn lại sang BindingKey/bindKey nơi semantics tương đương; tránh đổi matching semantics.
4. **A4**: chỉ làm khi xuất hiện symptom thật trên 5 project (hiện chưa có).
5. **A6**: defer (phụ thuộc REA evidence / R-03; user chọn bỏ A1/REA).
6. **A7**: refactor kiến trúc lớn (defer), cần thiết kế + slice có gate.

## File trọng tâm

- `.agents/plan/ROADMAP-COMPILER-V2.md` (roadmap Track A-F)
- `.agents/memory/DECISIONS.md` (D-046 Option B)
- `.agents/memory/EVIDENCE.md` (evidence cũ; không thêm REA mới)
- `compiler/internal/compiler/abi_types.go` (A5 constants)
- `compiler/internal/compiler/binding_key.go` (S1 BindingKey)
- `compiler/internal/compiler/type_ref.go` (S2 TypeRef/TypeShape)
- `compiler/internal/compiler/binding_types.go`, `binding.go`, `type_model.go`, `source_types.go`, `tuple_fields.go`, `enums.go`, `emit.go`, `emitgraph.go`, `emit_lower.go`, `resource.go`, `aliases.go`, `replication.go` (S2 wiring hiện có)
- `compiler/internal/compiler/parity_compare.go` (S1 bind/compare còn đặc thù)

## Cách làm tiếp (khuyến nghị cho AI tiếp theo)

- Chọn **1 cụm nhỏ nhưng có ý nghĩa** (không micro-commit). Ví dụ: “normalize+wiring TypeRef cho toàn bộ X path” hoặc “gom ABI table cho nhóm Y”.
- Trong lúc làm: chạy `verify --skip-format` và 5-project parity nhiều lần.
- Khi cụm xong xanh: báo user, **chờ user xác nhận rồi mới commit 1 lần**.
- Không đụng plantsvspet / A1 REA. Không đổi Preview/Publish.
- Không dùng JS/Python/PowerShell để patch code/file.

## Trạng thái repo khi viết handoff

- `git status` sạch.
- HEAD: `8781c06` (`main`, đã push origin/main).
- Temp/cache đã dọn ở cuối round trước (`Temp/opencode` empty, opencode npm cache removed).
