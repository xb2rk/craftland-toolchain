# Plan của `craftland-toolchain`

- **Ngày cập nhật:** 2026-12-26
- **Plan active duy nhất:** [`MASTER-PLAN-V2.md`](MASTER-PLAN-V2.md) — clean-room big-bang `compiler-v2/` trên branch `feat/compiler-v2`, V1 chạy song song tới cutover.
- **LUẬT SPEC-FIRST:** trước khi code lexer/parser/bind → `PHASE-3.0-GRAMMAR-SPEC.md` → `PHASE-3.1-ORACLE-MATRIX.md` → mới `PHASE-3.2-IMPLEMENT.md`. Không dùng corpus làm debugger test→vá.

## Các file phase

| File                                                               | Trạng thái                                                                                                       |
| ------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------- |
| [`PHASE-0-BOOTSTRAP-BASELINE.md`](PHASE-0-BOOTSTRAP-BASELINE.md)   | Done (E-052)                                                                                                     |
| [`PHASE-0.5-CACHE-CONTAINMENT.md`](PHASE-0.5-CACHE-CONTAINMENT.md) | Done (E-053: 1.8 GB → 1.1 GB)                                                                                    |
| [`PHASE-1-TYPED-FOUNDATION.md`](PHASE-1-TYPED-FOUNDATION.md)       | Done (E-054)                                                                                                     |
| [`PHASE-2-SOURCE-GENERATION.md`](PHASE-2-SOURCE-GENERATION.md)     | Done (E-055: 20.16 ms / 4.19 MB / 1,396 allocs)                                                                  |
| [`PHASE-1.2-HARDENING.md`](PHASE-1.2-HARDENING.md)                 | **Done** (E-057: Config thuần, Lookup/SchemaSet, source namespace/cap, semantic digest, contract/resolve guards) |
| [`PHASE-3.0-GRAMMAR-SPEC.md`](PHASE-3.0-GRAMMAR-SPEC.md)           | **PLANNED** (trích `GRAMMAR.md` + `*.g4`)                                                                        |
| [`PHASE-3.1-ORACLE-MATRIX.md`](PHASE-3.1-ORACLE-MATRIX.md)         | **PLANNED** (oracle + `matrix.json`)                                                                             |
| [`PHASE-3.2-IMPLEMENT.md`](PHASE-3.2-IMPLEMENT.md)                 | **BLOCKED** bởi 1.2 / 3.0 / 3.1                                                                                  |

## Lịch sử

`PHASE-3-FRONTEND.md` (under-specified, dẫn đến vòng test→vá) đã bị thay thế bởi bộ 3.0/3.1/3.2; bản cũ lưu tại `Temp/opencode/phase3-wip-2026-12-26/plan/`. `docs/superpowers/plans/2026-12-25-asar-v2.md` thuộc Track B `asar/v2`, độc lập.

## Cách dùng

Đọc `AGENTS.md` → `.agents/HANDOFF.md` → `MASTER-PLAN-V2.md` → `PHASE-*.md` đang làm → `.agents/memory/DEBT.md`. Không lệch thứ tự phase; nếu thực tế buộc lệch, sửa plan trước kèm lý do.
