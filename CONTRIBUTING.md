# Contributing

## Trước khi code

- Đọc phase đang làm trong [`.agents/plan/`](.agents/plan/) và quyết định liên quan trong [`.agents/memory/DECISIONS.md`](.agents/memory/DECISIONS.md).
- Nếu hành vi chưa rõ: tạo fixture nhỏ + chạy oracle/REA trước, ghi kết luận vào `memory/EVIDENCE.md`, rồi mới sửa code.
- Thay đổi kiến trúc/hợp đồng phải có mục quyết định mới hoặc ADR; không sửa lịch sử quyết định cũ.

## Quy trình thay đổi

1. Tạo nhánh ngắn gọn (`feat/...`, `fix/...`, `docs/...`).
2. Viết/cập nhật test trước hoặc cùng lúc với code.
3. Chạy `crafttool verify` (T1) trước khi commit; với thay đổi compiler/cache/studiowrap phải chạy T2/T3 tương ứng và ghi evidence.
4. Cập nhật `CHANGELOG.md`, plan/traceability nếu có thay đổi phạm vi/gate.
5. Commit message rõ loại (`feat`, `fix`, `test`, `docs`, `refactor`, `chore`), mô tả hành vi thay đổi và gate đã chạy.

## Quy tắc code

- Go: `gofmt`, `go vet`, stdlib-only; package comment + comment cho invariant phức tạp; không thêm dependency nếu chưa có ADR.
- JS/TS: prettier; unit `node --test`; runtime inject vào Studio giữ JS thuần khi có thể.
- Không commit binary, corpus lớn, log benchmark, dump REA/Ghidra; dùng `evidence/`/`corpus/` (đã ignore) và ghi hash/tóm tắt.
- Không sửa golden output để test xanh nếu chưa chứng minh bằng oracle.
- Mỗi bug fix/feature phải có fixture/regression test; mỗi chiều cache key mới phải có test invalidation.

## Review checklist

- [ ] Đúng phase/scope, không kéo trách nhiệm unit khác vào.
- [ ] Boundary import đúng (compiler + tools + asar; Studio adapter nằm trong `compiler/internal/studiowrap`).
- [ ] Test T1 xanh; T2/T3 nếu cần có evidence.
- [ ] Không đổi output ngoài dự kiến; nếu đổi, có lý do + golden/oracle cập nhật.
- [ ] Docs/plan/traceability/CHANGELOG cập nhật.
