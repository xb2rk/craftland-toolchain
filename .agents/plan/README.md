# Plan của `craftland-toolchain`

- **Ngày lập:** 2026-12-17
- **Trạng thái:** R1 — Compiler core (đạt gate; bằng chứng `E-003`). Tiếp theo: R2 — Incremental + parallel + cache + wrapper.
- **Repo:** `craftland-toolchain` (repo mới), thay thế `craftland-patcher` đã đóng băng.
- **Nguyên tắc:** tài liệu là hợp đồng; gate phải xanh mới sang phase sau; mọi thay đổi hành vi phải có oracle/test.

## Các file

| File                                                   | Mục đích                                                                      | Trạng thái |
| ------------------------------------------------------ | ----------------------------------------------------------------------------- | ---------- |
| [`MASTER-PLAN.md`](MASTER-PLAN.md)                     | Kiến trúc, quyết định, pipeline, cache, wrapper, roadmap R0–R5, Track B, risk | Active     |
| [`TEST-PLAN.md`](TEST-PLAN.md)                         | Chi tiết test 3 tầng, corpus, mutation, fuzz/property, coverage, CI, evidence | Active     |
| [`TRACEABILITY.md`](TRACEABILITY.md)                   | Ma trận yêu cầu ↔ unit/package ↔ test/gate ↔ phase                            | Active     |
| [`PHASE-0-BOOTSTRAP.md`](PHASE-0-BOOTSTRAP.md)         | Checklist bootstrap repo, tooling, CI, docs                                   | Done       |
| [`PHASE-1-COMPILER-CORE.md`](PHASE-1-COMPILER-CORE.md) | Chi tiết lát cắt compiler core đầu tiên                                       | Done       |

## Cách dùng

- Trước khi code: đọc `MASTER-PLAN.md` + `TEST-PLAN.md` + phase đang làm.
- Khi phát hiện hành vi chưa rõ: dừng code, ghi câu hỏi, theo quy trình oracle/REA trong `MASTER-PLAN.md` mục 8, ghi kết luận vào `memory/EVIDENCE.md` và tạo fixture/test trước khi sửa code.
- Hoàn thành phase: cập nhật bảng trạng thái ở file này và phase tương ứng, cập nhật `TRACEABILITY.md`.
