# `.agents/archived/plan/` — Phase cũ đã đóng / bị thay thế (chỉ đọc)

> Dọn ngày 2026-12-27 theo chỉ đạo chủ repo. Các file ở đây **không còn là hướng dẫn hiện hành**;
> plan sống duy nhất là [`../../plan/PHASE-8-GRAMMAR-FIRST-ROADMAP.md`](../../plan/PHASE-8-GRAMMAR-FIRST-ROADMAP.md)
> (G0–G8). Ngữ pháp lấy từ `project.fc-format/docs/GRAMMAR.md` (§1–§14), không lấy lại từ các phase dưới.
> Lịch sử quyết định/bằng chứng vẫn ở [`../../memory/`](../../memory/) (`DECISIONS.md`, `EVIDENCE.md`, `DEBT.md`)
> và [`../../audit/`](../../audit/); thư mục này chỉ giữ nguyên văn bản plan cũ để tra cứu.

## Master plan cũ

| File | Trạng thái cũ | Thay bởi |
|---|---|---|
| `MASTER-PLAN.md` | V1 master (R0–P6, 2026-12-17) | `PHASE-8` G0–G8 + `TEST-PLAN.md` |
| `MASTER-PLAN-V2.md` | Clean-room V2 master (Phase 0–7) | `PHASE-8` G0–G8 |
| `ROADMAP-COMPILER-V2.md` | Proposal OB56 backend (2026-12-18) | `PHASE-8` |
| `TRACEABILITY.md` | Trace R0–R2/P4 V1 | `PHASE-8` §Phụ lục + `EVIDENCE.md` |

## Phase 0–2 (V1 bootstrap / typed foundation / source generation) — DONE

| File | Evidence | Ghi chú |
|---|---|---|
| `PHASE-0-BOOTSTRAP.md` | R0 | Bootstrap V1 |
| `PHASE-0-BOOTSTRAP-BASELINE.md` | E-052 | Baseline parity/bench/cache |
| `PHASE-0.5-CACHE-CONTAINMENT.md` | E-053 | 1.8 GB → 1.1 GB (việc V1, đã xong) |
| `PHASE-1-COMPILER-CORE.md` | E-003 | Vertical slice V1 R1 |
| `PHASE-1-TYPED-FOUNDATION.md` | E-054 | `compiler-v2` typed foundation |
| `PHASE-1.2-HARDENING.md` | E-057 (D-061/D-062) | Hardening Phase 1–2 |
| `PHASE-2-CACHE-WRAPPER.md` | R2 core | V1 cache/wrapper; V2 thay ở G7 |
| `PHASE-2-SOURCE-GENERATION.md` | E-055 | Single-read `Generation` (giữ invariant ở `PHASE-8` G3) |

## Phase 3 (grammar / parser) — DONE, authority nay là `GRAMMAR.md`

| File | Evidence | Thay bởi |
|---|---|---|
| `PHASE-3.0-GRAMMAR-SPEC.md` | E-058 | `GRAMMAR.md` §1–§13 + `compiler-v2/grammar/fc.grammar.json` (124/124) |
| `PHASE-3.1-ORACLE-MATRIX.md` | E-059 | `parser/testdata/matrix-manifest.json` 382/382 + `PHASE-8` G1 |
| `PHASE-3.2-IMPLEMENT.md` | E-060 | **Đã bị xóa cùng increment** ở E-063 (Option A) |
| `PHASE-3.3-EXPLICIT-HAND-PARSER.md` | E-063 (D-063) | Hand parser hiện hành; gate giữ ở `PHASE-8` G1 |
| `PHASE-3-GRAMMAR-DECISIONS.md` | E-058/E-062 (`G-001..G-088`) | `GRAMMAR.md` §8.1/§11/§13 (bảng G là lịch sử; xé nhỏ khi cần) |
| `PHASE-3-PERFORMANCE-INCREMENTAL.md` | E-013/E-014/E-015 (V1) | `PHASE-8` G7 (L1/L2/L3 của V2) |

## Phase 4–7 (bind/emit audit, IR, cutover cũ) — DONE hoặc bị thay

| File | Trạng thái | Thay bởi |
|---|---|---|
| `PHASE-4-COMPILER-AUDIT.md` | Audit tĩnh V1 (2026-12-18) | `.agents/audit/V1-V2-EXHAUSTIVE-FILE-AUDIT.md` (258 file) |
| `PHASE-4-COMPILER-REWRITE.md` | Rewrite lát cắt V1 (2026-12-18) | Lịch sử V1 — xem `EVIDENCE.md` E-019..E-051 |
| `PHASE-4-COMPILER-V2-PLAN.md` | Proposed (2026-12-18) | `PHASE-8` |
| `PHASE-4-IR-BIND-ALLOC.md` | DONE (E-065/E-066) | `sema/` hiện hành; mở rộng ở `PHASE-8` G3–G6 |
| `PHASE-7-CUTOVER.md` | B1–B5 + cấm `go test` tuyệt đối | **`PHASE-8` G0–G8** (điều khoản test đã gỡ theo chỉ đạo 2026-12-27) |
| `PHASE-7-SEMANTIC-SPEC.md` | Bước 0: `S-001..S-022` + 18 fixture stock-first | `PHASE-8` §0 (GRAMMAR-first) + G0 catalog + G1 import seed V1 testdata |

## Handoff / inventory cũ

| File | Trạng thái |
|---|---|
| `TRACK-A-HANDOFF-2026-04.md` | Handoff Track A (2026-04), đã lỗi thời → `.agents/HANDOFF.md` |
| `TYPED-AST-INVENTORY.md` | Inventory typed AST V1 (DONE, D-049) → `compiler-v2/ast/` hiện hành |
| `V2-3-ZONES.md` | Inventory đợt V2-3 V1 (DONE) → audit 258 file |

## Không nằm ở đây

- `PHASE-5-TRACK-B.md` vẫn ở `.agents/plan/` — Track B (`asar`) độc lập với roadmap compiler-v2.
- `TEST-PLAN.md` vẫn ở `.agents/plan/` — chính sách test sống (T1/T2/T3), được `PHASE-8` §1 chiếu tới.
