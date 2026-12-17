# wrapper

Go adapter mỏng thay slot `fccompile_external.exe` của Craftland Studio.

- **Trạng thái:** chưa hiện thực (bắt đầu R2); chưa đưa vào `go.work`.
- **Stack:** Go 1.27.5, stdlib-only; module dự kiến `craftland/wrapper`, chỉ import `compiler/contract` + API backend/cache.

## Trách nhiệm

1. Parse invocation/argv/env theo contract tương thích Studio; lock project.
2. Chụp snapshot → `PreparedInputs`; gọi cache coordinator/backend.
3. Route policy:
   - **Publish:** luôn stock direct (tới khi Track B3 package runtime gate + ADR).
   - **Preview:** emitter nếu dialect hỗ trợ + verify OK; còn lại/lỗi → stock direct fallback.
4. Stream output/exit code; telemetry JSONL một schema.
5. Không chứa merge-serve, stub-slicing, parallel-iso, remap ID hay thuật toán canonical.

## Việc cần làm ở R2

- Contract CLI Studio (argv/env/exit/staging/output tree) + test với fake invocation.
- Lock project + stage atomic + rollback/fallback test.
- Shadow log schema + cutover runbook (R3).
- Không đưa binary/artifact vào Git.

Chi tiết: [`.agents/plan/MASTER-PLAN.md`](../.agents/plan/MASTER-PLAN.md) mục 6.
