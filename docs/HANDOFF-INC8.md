# HANDOFF — Phase 8R Increment 8: vocabulary + sealed payloads (big-bang tầng kiểu)

> **SUPERSEDED (2026-12-29, Inc10):** tài liệu lịch sử tại điểm handoff Inc8
> (HEAD gồm Inc1–Inc7). Inc8/Inc9/Inc10 đã DONE — trạng thái hiện tại xem
> `docs/ROADMAP.md` Phase 8R và mục mới nhất trong `docs/PHASE8-CENSUS.md`;
> đừng chạy prompt mẫu dưới đây.

Dán nguyên văn prompt mẫu ở cuối file này vào session mới là đủ. Toàn bộ ngữ cảnh cần
thiết nằm trong repo (`AGENTS.md` + roadmap + audit) và các engram topic được liệt kê;
không cần lịch sử chat.

## Trạng thái tại điểm handoff

- Branch: `refactor/v1`, HEAD gồm Inc1–Inc7 đã DONE (Inc7 = `10fa0ac`
  "stringly+JSON-once edges"). Kiểm tra `git log --oneline -10` trước khi làm;
  pull nếu đang ở máy khác.
- Inc8→10 đã được viết lại thành đợt hợp nhất theo audit sau Inc7 — đọc
  `docs/ROADMAP.md` mục Phase 8R Inc8 trước, và mục Addendum trong
  `docs/RESPONSIBILITY-AUDIT-20261229.md` để hiểu vì sao.
- Baseline không hồi quy: `go test ./compiler/... -count=1` 18 package ok
  (env 6 project đặt thì census chạy đủ), vet/gofmt sạch; census 6 project
  0 diag deterministic; field-diff fish-it assemblies=23 graphs=500 manifest=462.

## Quyết định đã chốt — không mở lại trong lúc code

1. **Frontend: giữ thuật toán lexer/parser, chỉ viết lại tầng kiểu AST.** Không viết
   lại scanner hay recursive descent. Nếu khi chuyển kiểu phát hiện logic parser tự
   thân rối quá mức chuyển cơ học (đổi tên kiểu/vocab), dừng và báo cáo trước khi
   đụng thuật toán.
2. **Vocabulary leaf là `dialect`** (không phải `contract`): `DeclKind` (thay
   `ir.HeaderKind`), `BinaryOp`/`UnaryOp`/`AssignOp`/`GenericFamily`/`AliasOp` về
   `dialect`; xóa mirror phía `ast` và `ir`, xóa `familyName`/`assignBaseTable`.
3. **`dialect.LiteralValue` sealed**: envelope `{Kind, Lit}` + payload theo kind.
   Parse điểm duy nhất giữ nguyên `frontend/ast.ParseLiteralValue`; chỉ đổi hình
   dạng kết quả.
4. **`ir.TypeRef` một nguồn sự thật**: xóa `SymbolID`/`HasSymbol`/`Name` trên
   envelope; identity vào payload `Named{Symbol, Name}` (Name chỉ để hiển thị);
   wire identity chỉ còn `IDs`; xóa `numToSym`/`symbolOf` ở emit, tuple detection
   đọc payload trực tiếp.
5. **AST goldens được cập nhật có chủ đích** trong cùng commit (kèm diff trong
   commit message tóm tắt). Cổng ngữ nghĩa là corpus differential + parser tests,
   không phải golden cũ.

## Ngoài phạm vi của Inc8 (để Inc9/Inc10 đúng như roadmap)

- Không đổi cơ chế dispatch header/stmt (keyed helper + exhaustiveness là Inc9) —
  Inc8 chỉ đổi **tên kiểu/key** của các bảng hiện có và tách nhóm header rows ra
  khỏi `sema/check.go` thành `check_header.go`.
- Không stamp prop/event/API ID và không rút `Deps` của emit (Inc9).
- Không băm các file god còn lại ngoài phần bị đụng bởi thay đổi kiểu (Inc10).

## Các bước làm việc

1. Đọc: `AGENTS.md`, `docs/ROADMAP.md` Inc8, audit Addendum, và các file kiểu hiện
   tại (`dialect/literal.go`, `ir/typeref.go`, `ir/decl.go`, `frontend/ast/*.go`,
   enum mirror ở `ir/expr.go`/`ir/stmt.go`).
2. `git branch --show-current` = `refactor/v1`;
   `CRAFTLAND_PROJECTS_ROOT='<đường dẫn 6 projects của máy>' go run ./tools/cmd/crafttool doctor`.
3. Nêu cổng nghiệm thu trước khi code.
4. Làm theo thứ tự trong Inc8: vocab về `dialect` → AST dùng vocab mới (goldens cập
   nhật) → seal `LiteralValue` → `TypeRef` một nguồn sự thật → tách `check_header.go`.
   Xóa đường cũ trong cùng increment, không shim.
5. Cổng nghiệm thu (số thật, không đọc code báo xanh):
   - `go test ./compiler/... -count=1` + `go vet ./compiler/...` + gofmt.
   - Corpus differential + parser tests (nằm trong go test — nêu rõ kết quả khi báo cáo).
   - Census đủ 6 project 0 diag deterministic (lệnh trong `docs/PHASE8-CENSUS.md`).
   - Field-diff fish-it vs stock: assemblies=23 graphs=500 manifest=462 (không hồi quy).
6. Cập nhật `docs/ROADMAP.md` đánh dấu Inc8 DONE kèm số cổng; FEATURE-MATRIX row liên
   quan nếu mô tả ownership thay đổi. Lưu engram topic `refactor-v1/inc8-vocab-sealed`.
7. Một commit nhỏ cho increment (`phase8r inc8: ...`). Không tạo branch mới.

## Prompt mẫu cho session mới

```text
Đang ở branch refactor/v1 (craftland-toolchain), pull commit mới nhất trước. Đọc
AGENTS.md, docs/ROADMAP.md (Phase 8R Inc8 + Quyết định kiểu ID),
docs/RESPONSIBILITY-AUDIT-20261229.md (mục Addendum), docs/HANDOFF-INC8.md này, và
engram topics refactor-v1/global-audit-20261229, refactor-v1/id-type-decision,
refactor-v1/increment0-closeout. Làm Phase 8R Increment 8: vocabulary về dialect +
sealed LiteralValue + ir.TypeRef một nguồn sự thật (giữ nguyên thuật toán
lexer/parser, chỉ viết lại tầng kiểu AST; cập nhật AST goldens có chủ đích). Kiểm tra
git branch/status + crafttool doctor trước, nêu cổng nghiệm thu, chạy go test + vet +
census đủ 6 project + field-diff fish-it, cập nhật ROADMAP DONE, lưu engram topic
refactor-v1/inc8-vocab-sealed. Chỉ code trong compiler/. Báo cáo bằng số liệu lệnh thật.
```
