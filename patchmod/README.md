# patchmod

Unit riêng cho đóng gói/đồng bộ patch module ngoài `app.asar` (thư mục `_patchmods` của Studio).

- **Trạng thái:** B1 — loader runtime host/snippet/sync/verify nằm trong `asar/runtime/` + `asar/src/loader/` (CLI `asar-tool loader ...`); sync mặc định dry-run và chặn live install dir. Unit này sẽ lo packaging/release riêng và không import chéo `asar`.
- **Stack dự kiến:** Node/TS, package/lock riêng, `node --test`.
- **Nguyên tắc:**
  - Manifest + module phải hash-verify trước khi sync.
  - `DISABLE` là kill-switch; thiếu manifest/module phải fail-safe về stock.
  - Dry-run mặc định; chỉ ghi khi có `--apply`/`--execute` và user duyệt.
  - Không chứa compiler/ASAR codec; giao tiếp với `asar` qua CLI/artifact.

Chi tiết: [`../.agents/plan/PHASE-5-TRACK-B.md`](../.agents/plan/PHASE-5-TRACK-B.md).
