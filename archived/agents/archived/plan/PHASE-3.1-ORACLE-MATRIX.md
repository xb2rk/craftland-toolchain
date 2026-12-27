# Phase 3.1 — Oracle & Expected Matrix (CHƯA THỰC THI)

> **Trạng thái: DONE (2026-12-26, E-059).** Dựng lưới expected TRƯỚC khi implement parser; 379/379 accept, sha256 tái lập được.

**Goal:** Với bất kỳ fixture nào, biết trước **accept/reject + rule inventory** từ oracle độc lập; corpus không còn đóng vai trò "tìm bug rồi vá".

## Deliverables

1. `lab/grammar-oracle/` (test-only, không ship production):
   - Chạy compiled ANTLR (`ext.ffugclanguage/dist/server_syntax.js` qua Node) hoặc ANTLR sinh từ `compiler/internal/parser/grammar/*.g4` (4.9.3) để lấy accept/reject + rule index coverage.
   - Ngoài ra chạy stock `fccompile.exe` (pin `3349e38d…` 1.14.0, `FC_REQUIRE_STOCK_PARITY=1`) cho accept/reject ngữ nghĩa ở mức file.
   - Ghi rõ: oracle chỉ dùng lab/test, production binary không chứa ANTLR.
2. `compiler-v2/parser/testdata/matrix.json` — expected matrix đóng băng:
   - 301 file corpus `fc-format` + 48 `.fcc` stock 1.14.0 + 315 `.fcg` PVZ `Assets` + **core/edge fixtures tự viết** phủ §11.1–11.8.
   - Mỗi entry: `path`, `sha256`, `expected` (`accept`/`reject`), `rule_inventory` (danh sách rule index từ oracle), `source` (oracle id).
3. `compiler-v2/testenv/` — hạ tầng test dùng chung duy nhất, đọc path từ `docs/REFERENCE-INDEX.json` (không relative giòn).

## Gate

Matrix chạy với oracle **không có failed case chưa giải thích**; mọi rule OB56 khác OB55 được khoanh vùng trong `PHASE-3-GRAMMAR-DECISIONS.md`; `go test ./lab/...` (nếu có) OK. Chưa viết parser production.
