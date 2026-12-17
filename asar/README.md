# asar

Unit Node/TypeScript cho việc patch Craftland Studio `app.asar`: specs JSON, loader, runtime modules, trial/acceptance harness.

- **Trạng thái:** chưa chuyển sang repo mới (Track B0–B1); repo cũ giữ pin/specs làm tham chiếu.
- **Stack dự kiến:** Node >= 24, TypeScript cho logic/spec tooling, JS thuần cho module inject vào runtime Studio, `node --test`; `package.json` + lockfile riêng trong `asar/`.
- **Boundary:** không import Go/compiler; chỉ giao tiếp qua artifact/CLI/manifest hash. Không viết lại compiler trong đây.

## Nguyên tắc

- Giữ nguyên pin ASAR/loader đang chạy cho tới khi có gate riêng.
- Không gộp build/test ASAR vào Go module; CI path filter riêng.
- Sidecar hook `phase310-preview` là bridge tạm — gỡ khi wrapper mới tự route Preview.
- Không đưa binary/asar/app.asar vào Git; test bằng fixture nhỏ hoặc trỏ đường dẫn ngoài Git.

Chi tiết: [`.agents/plan/MASTER-PLAN.md`](../.agents/plan/MASTER-PLAN.md) mục 7 + Track B.
