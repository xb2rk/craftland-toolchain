# patchmod

Unit riêng cho đóng gói/đồng bộ patch module ngoài `app.asar` (thư mục `_patchmods` của Studio).

- **Trạng thái:** B0 inventory; chưa port code. Loader runtime contract thuộc `asar/src/loader/` (B1); unit này sẽ lo packaging/sync/release và không import chéo `asar`.
- **Stack dự kiến:** Node/TS, package/lock riêng, `node --test`.
- **Nguyên tắc:**
  - Manifest + module phải hash-verify trước khi sync.
  - `DISABLE` là kill-switch; thiếu manifest/module phải fail-safe về stock.
  - Dry-run mặc định; chỉ ghi khi có `--apply`/`--execute` và user duyệt.
  - Không chứa compiler/ASAR codec; giao tiếp với `asar` qua CLI/artifact.

Chi tiết: [`../.agents/plan/PHASE-5-TRACK-B.md`](../.agents/plan/PHASE-5-TRACK-B.md).
