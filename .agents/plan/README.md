# Plan của `craftland-toolchain`

- **Ngày lập:** 2026-12-17
- **Trạng thái:** R2 core đã đạt gate (T1 + corpus T2 + smoke thật mini + PVZ parity; `E-005`, `E-006`). R2.5 performance hardening + incremental L2: A-low (`E-008`) + A-big-1 (`E-009`) + A-big-2 (`E-010`) + B1 (`E-011`) xong, A-hit skip theo timebox, B2/B3 hoãn theo số đo; P2 parameterized CLI/cache management (`E-012`) xong. Tiếp theo P3 wrapper cutover/Studio; P6 tự sinh EditorGenLib cuối roadmap optional.
- **Repo:** `craftland-toolchain` (repo mới), thay thế `craftland-patcher` đã đóng băng.
- **Nguyên tắc:** tài liệu là hợp đồng; gate phải xanh mới sang phase sau; mọi thay đổi hành vi phải có oracle/test.

## Các file

| File                                                                       | Mục đích                                                                            | Trạng thái  |
| -------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- | ----------- |
| [`MASTER-PLAN.md`](MASTER-PLAN.md)                                         | Kiến trúc, quyết định, pipeline, cache, wrapper, roadmap R0–R5, Track B, risk       | Active      |
| [`TEST-PLAN.md`](TEST-PLAN.md)                                             | Chi tiết test 3 tầng, corpus, mutation, fuzz/property, coverage, CI, evidence       | Active      |
| [`TRACEABILITY.md`](TRACEABILITY.md)                                       | Ma trận yêu cầu ↔ unit/package ↔ test/gate ↔ phase                                  | Active      |
| [`PHASE-0-BOOTSTRAP.md`](PHASE-0-BOOTSTRAP.md)                             | Checklist bootstrap repo, tooling, CI, docs                                         | Done        |
| [`PHASE-1-COMPILER-CORE.md`](PHASE-1-COMPILER-CORE.md)                     | Chi tiết lát cắt compiler core đầu tiên                                             | Done        |
| [`PHASE-2-CACHE-WRAPPER.md`](PHASE-2-CACHE-WRAPPER.md)                     | Cache L1/L3 + wrapper mỏng; T3 Studio/pilot còn chờ R3                              | Done (core) |
| [`PHASE-3-PERFORMANCE-INCREMENTAL.md`](PHASE-3-PERFORMANCE-INCREMENTAL.md) | R2.5: performance hardening A-low/A-big/A-hit + incremental L2 B1/B2; roadmap sau B | Active      |

## Cách dùng

- Trước khi code: đọc `MASTER-PLAN.md` + `TEST-PLAN.md` + phase đang làm.
- Khi phát hiện hành vi chưa rõ: dừng code, ghi câu hỏi, theo quy trình oracle/REA trong `MASTER-PLAN.md` mục 8, ghi kết luận vào `memory/EVIDENCE.md` và tạo fixture/test trước khi sửa code.
- Hoàn thành phase: cập nhật bảng trạng thái ở file này và phase tương ứng, cập nhật `TRACEABILITY.md`.
