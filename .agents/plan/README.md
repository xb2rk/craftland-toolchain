# Plan của `craftland-toolchain`

- **Ngày lập:** 2026-12-17
- **Trạng thái** — R2/R2.5, P2, P3 code và P4 increment 2 đã có kết quả trong [handoff](../HANDOFF.md). Compiler v1 ổn định ở `compiler/`. `feat/compiler-v2` đã park thành `archive/compiler-v1.5-stock-parity`; reboot B+ chạy trên `feat/compiler-v2-reboot` (`compiler-v2/`) theo [COMPILER-V2-REBOOT-PLAN.md](COMPILER-V2-REBOOT-PLAN.md). Conformance/parity (REA+Ghidra fact records) là M4/M5 (deferred).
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
| [`PHASE-4-COMPILER-REWRITE.md`](PHASE-4-COMPILER-REWRITE.md)               | Hợp đồng binder → cấp ID → emitter, tích hợp `.fcc`/EditorGen, oracle OB56 và gate  | Kế hoạch    |
| [`PHASE-4-COMPILER-AUDIT.md`](PHASE-4-COMPILER-AUDIT.md)                   | Audit phần chưa generic của compiler OB56 (P0/P1/P2) và spec tái cấu trúc           | Active      |
| [`PHASE-4-COMPILER-V2-PLAN.md`](PHASE-4-COMPILER-V2-PLAN.md)               | Kế hoạch strangler V2: vì sao parser đúng vẫn lệch, nợ cấu trúc, lát cắt S1-S5      | Đề xuất     |
| [`ROADMAP-COMPILER-V2.md`](ROADMAP-COMPILER-V2.md)                         | Roadmap tổng quan chi tiết (REA/Ghidra evidence, Track A-F, bước đầu tiên)          | Active      |
| [`COMPILER-V2-REBOOT-PLAN.md`](COMPILER-V2-REBOOT-PLAN.md)                 | Reboot B+: core sạch `compiler-v2/`, parity-isolated, milestones M0-M5              | Active      |

## Cách dùng

- Trước khi code: đọc `MASTER-PLAN.md` + `TEST-PLAN.md` + phase đang làm.
- Khi phát hiện hành vi chưa rõ: dừng code, ghi câu hỏi, theo quy trình oracle/REA trong `MASTER-PLAN.md` mục 8, ghi kết luận vào `memory/EVIDENCE.md` và tạo fixture/test trước khi sửa code.
- Hoàn thành phase: cập nhật bảng trạng thái ở file này và phase tương ứng, cập nhật `TRACEABILITY.md`.
