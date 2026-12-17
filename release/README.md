# release

Chứa manifest pin phát hành giữa các unit (sinh tự động bởi `crafttool`, không sửa tay).

- **Trạng thái:** chưa có manifest (R3/R4).
- **Dự kiến:** `release/manifest.json` ghi version/hash từng unit (compiler, wrapper, asar, tools), schema version, ngày build, đường dẫn artifact ngoài Git; dùng để cutover/rollback độc lập.
- Không commit binary/asar/exe vào đây.

Chi tiết: `.agents/plan/MASTER-PLAN.md` mục 3, 6.
