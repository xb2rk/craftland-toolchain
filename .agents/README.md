# `.agents/` — bộ nhớ và kế hoạch của `craftland-toolchain`

Thư mục này là nguồn ngữ cảnh chính thức cho người và AI làm việc trên repo. Nó được version cùng code để kế hoạch, quyết định và bằng chứng không bị trôi khỏi thực tế.

## Đọc nhanh theo thứ tự

1. [`plan/MASTER-PLAN.md`](plan/MASTER-PLAN.md) — bức tranh đầy đủ: kiến trúc, monorepo, compiler, cache, wrapper, test, roadmap R0–R5, Track B.
2. [`plan/TEST-PLAN.md`](plan/TEST-PLAN.md) — chiến lược test 3 tầng T1/T2/T3, corpus, mutation, property/fuzz, gate CI.
3. [`plan/TRACEABILITY.md`](plan/TRACEABILITY.md) — yêu cầu ↔ unit ↔ test/gate ↔ phase.
4. [`plan/README.md`](plan/README.md) — trạng thái plan hiện tại và file đang active.
5. [`memory/DECISIONS.md`](memory/DECISIONS.md) — các quyết định đã chốt (ADR rút gọn).
6. [`memory/CONTEXT.md`](memory/CONTEXT.md) — môi trường máy, đường dẫn, pin của repo cũ.
7. [`memory/GLOSSARY.md`](memory/GLOSSARY.md) — thuật ngữ dùng trong plan/code.
8. [`memory/EVIDENCE.md`](memory/EVIDENCE.md) — sổ bằng chứng REA/Ghidra/oracle.
9. [`archived/OLD-REPO.md`](archived/OLD-REPO.md) — bản ghi repo cũ đã đóng băng.

## Quy tắc cập nhật

- **`plan/`**: kế hoạch đang sống. Cập nhật trạng thái phase, deliverable, gate khi làm xong; không xóa lịch sử quyết định.
- **`memory/`**: thông tin bền vững. Quyết định mới = thêm mục mới (append-only), không sửa lịch sử đã chốt; nếu đổi quyết định thì ghi rõ "thay thế D-xxx".
- **`archived/`**: tài liệu đã đóng băng/chỉ đọc. Không sửa để "cho khớp" hiện tại; nếu cần thay đổi thì tạo bản mới trong `plan/` hoặc `memory/`.
- Khi hoàn thành một phase: cập nhật `plan/PHASE-*.md` tương ứng, thêm entry vào `CHANGELOG.md`, thêm bằng chứng vào `memory/EVIDENCE.md` (hoặc trỏ tới log ngoài Git), rồi cập nhật `plan/TRACEABILITY.md` nếu có yêu cầu mới.
- Không đưa log benchmark, corpus lớn, binary hoặc dump REA vào Git; chỉ đưa tổng kết, hash, lệnh tái lập và fixture nhỏ.
