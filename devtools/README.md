# devtools

Unit công cụ dev (Node/TS): `fc-format`/`fclint` v2, VS Code extension, tích hợp grammar/CST từ compiler.

- **Trạng thái:** chưa bắt đầu; Track B5.
- **Nguồn hiện tại:** `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\tools\fc-format` (tự viết, không vướng bản quyền, ~90% case đã verify, 10% edge case backlog).

## Hướng

- Giữ hoạt động độc lập trong project game trước; chưa port vội vào đây.
- Khi compiler có CST/grammar ổn định: dùng chung dialect/grammar version, formatter có thể là oracle phụ cho parser.
- Mỗi thay đổi formatter/linter đi kèm corpus + test; lưu edge case tìm được thành fixture nhỏ.
- Không trở thành dependency runtime của compiler/wrapper.

Chi tiết: [`.agents/plan/MASTER-PLAN.md`](../.agents/plan/MASTER-PLAN.md) Track B5.
