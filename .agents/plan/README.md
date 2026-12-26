# Plan của `craftland-toolchain`

- **Ngày cập nhật:** 2026-12-26
- **Plan active duy nhất:** [`MASTER-PLAN-V2.md`](MASTER-PLAN-V2.md) — clean-room big-bang `compiler-v2/` trên branch `feat/compiler-v2`, V1 chạy song song tới cutover.
- **Plan phase thi công:**
  - [`PHASE-0-BOOTSTRAP-BASELINE.md`](PHASE-0-BOOTSTRAP-BASELINE.md) — Done (bootstrap, dọn branch, đo baseline).
  - [`PHASE-0.5-CACHE-CONTAINMENT.md`](PHASE-0.5-CACHE-CONTAINMENT.md) — Next (cầm máu 1.8 GB cache trên V1).
  - [`PHASE-1-TYPED-FOUNDATION.md`](PHASE-1-TYPED-FOUNDATION.md) — Done (E-054: `config`, `contract`, `diag`, `dialect`, archguard, doctor reference checks).
  - [`PHASE-2-SOURCE-GENERATION.md`](PHASE-2-SOURCE-GENERATION.md) — Done (E-055: single-read `source` + `Generation`, 20.16 ms / 4.19 MB / 1,396 allocs).
  - Các phase 2→7 được đặc tả ở `MASTER-PLAN-V2.md`; viết file `PHASE-*.md` task-level ngay trước khi bắt đầu từng phase.
- **Lịch sử (chỉ đọc):** các `PHASE-*`/`ROADMAP-*`/`TRACK-A-*` cũ trong `.agents/archived/` (sẽ dọn dần về đó); `docs/superpowers/plans/2026-12-25-asar-v2.md` thuộc Track B `asar/v2`, độc lập.

## Cách dùng

Đọc `AGENTS.md` → `.agents/HANDOFF.md` → `MASTER-PLAN-V2.md` → `PHASE-*.md` đang làm → `.agents/memory/DEBT.md`. Không lệch thứ tự phase; nếu thực tế buộc lệch, sửa plan trước kèm lý do.
