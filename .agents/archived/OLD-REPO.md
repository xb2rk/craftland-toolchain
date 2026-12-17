# Repo cũ `craftland-patcher` — đã đóng băng

- **Trạng thái:** Frozen / read-only (không phát triển tiếp)
- **Đường dẫn local:** `C:\Users\N0BODY\Documents\Git\craftland-patcher`
- **Nhánh/commit ghi nhận:** `phase3/emit` @ `3ad503c1bd8d5806c5cf3e6c828b5b2a3515fc27` (2026-12-17)
- **Lý do:** chưa có người dùng bên ngoài; codebase trộn nhiều trách nhiệm (Go wrapper/compiler lab/ASAR/loader/JS/Python), wrapper phình to để bù compiler stock; chuyển sang repo mới `craftland-toolchain`.
- **Vai trò còn lại:**
  - Oracle tham chiếu hành vi/format cũ khi cần.
  - Nguồn pin phát hành cũ (`releases/v2.0.12-rc.5.json`), binary rollback, ASAR candidate/loader đã pin.
  - Tài liệu tham chiếu: `docs/architecture/cc12/OB56-NEXT.md`, `OB56-HANDOFF.md`, `PRODUCTION-INTEGRATION.md`, `PHASE3.md`; `lab/cc12-oracle/full` (~62 file Go, ~31k dòng, package main + wire/profile/cache riêng).
- **Việc cần làm khi bắt đầu R1/R2:** có thể tag repo cũ `oracle/ob56-2026-12-17` (chưa thực hiện trong bootstrap repo mới) và ghi hash binary stock/ASAR vào manifest oracle.
- **Không làm:** không thêm feature/refactor mới ở repo cũ; không dual-maintain; không trộn cache/format mới vào đó.
