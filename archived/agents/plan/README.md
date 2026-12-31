# Plan của `craftland-toolchain`

- **Ngày cập nhật:** 2026-12-27
- **Plan active duy nhất (compiler-v2):** [`PHASE-8-GRAMMAR-FIRST-ROADMAP.md`](PHASE-8-GRAMMAR-FIRST-ROADMAP.md) — GRAMMAR-first, catalog 94 mã, G0–G8. Đọc kèm [`TEST-PLAN.md`](TEST-PLAN.md) (chính sách test T1/T2/T3).
- **Track B (`asar`) độc lập:** [`PHASE-5-TRACK-B.md`](PHASE-5-TRACK-B.md).
- **Phase cũ** (Phase 0–4, 7, `MASTER-PLAN*`, …) đã dọn vào [`../archived/plan/`](../archived/plan/INDEX.md) — chỉ tra cứu, không dùng làm hướng dẫn hiện hành.
- **LUẬT GRAMMAR-first:** mọi luật mới trích `project.fc-format/docs/GRAMMAR.md §` trước; expected matrix sinh từ GRAMMAR, stock chỉ pin diag/bytes. Test unit/package/fixture **bắt buộc**; **Project Full cấm tuyệt đối** tới G8 + phép tường minh (xem `../AGENTS.md §Luật test`).
- **CẬP NHẬT D-063 / E-061:** Hướng 2 (hand parser rule-per-function) giữ nguyên; `fc.grammar.json` 124/124 + matrix 382/382 vẫn là gate. Bảng `G-001..G-088` ở `../archived/plan/PHASE-3-GRAMMAR-DECISIONS.md` là lịch sử — authority hiện hành là `GRAMMAR.md`.

## Cách dùng

Đọc `AGENTS.md` → `.agents/HANDOFF.md` → file này → `PHASE-8-GRAMMAR-FIRST-ROADMAP.md` (increment đang làm) → `.agents/memory/DEBT.md`. Không lệch thứ tự increment; nếu thực tế buộc lệch, sửa plan trước kèm lý do.
