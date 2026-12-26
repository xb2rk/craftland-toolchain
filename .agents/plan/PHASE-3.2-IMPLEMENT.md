# Phase 3.2 — Rule-Family Frontend Implementation (CHƯA THỰC THI)

> **Trạng thái: DONE (2026-12-26, E-060) — 379/379 khớp oracle, 0 mismatch.** Engine Option A thay thế hoàn toàn parser cũ trong cùng increment.

**Goal:** Implement `lexer → ast → parser → resolve` đúng theo `PHASE-3-GRAMMAR-DECISIONS.md`, mỗi slice gate bằng `matrix.json` đã pin.

## Nguyên tắc thi công

- Mỗi hàm parse tương ứng **một rule family** trong §13/`.g4`; diagnostic mang `G-xxx`/số rule, không text tự chế.
- Token kinds 1:1 với `FCGLexer.g4` / §2.3; NLSEMI/EOS theo §2.7 + V8, không heuristic riêng.
- Ambiguity §11.1–11.8 giải quyết **đúng một chỗ** theo parse context, không vá lookahead khi thấy lỗi corpus.
- Rule chưa cài → `DiagUnsupportedFeature` kèm số rule + entry `DEBT-007`; **không đoán AST**.
- Mỗi slice: test đỏ từ matrix → implement → matrix xanh cho slice → coverage ≥95% → commit. Không chạy toàn corpus để "xem còn sót gì rồi vá".

## Slices

| Slice | Rule family                                                        | Gate                                          |
| ----- | ------------------------------------------------------------------ | --------------------------------------------- |
| 3.2.1 | Lexer + NLSEMI + token vocabulary (§2)                             | matrix phần lexer + fuzz 30s, coverage ≥95%   |
| 3.2.2 | AST typed sealed + imports + declarations/decorators (§3, §4)      | matrix phần header `.fcc`, ≥95%               |
| 3.2.3 | Type expressions + precedence/expressions + ambiguity §11 (§8, §9) | matrix phần type/expr, ≥95%                   |
| 3.2.4 | Statements + graph body + call modes/out var (§5, §6, §7, §10)     | matrix phần `.fcg`, ≥95%                      |
| 3.2.5 | Resolve index + import cycle + symbol refs                         | matrix full + determinism 1/4/8 workers, ≥95% |

## Gate cuối Phase 3

`matrix.json` full xanh (hoặc mọi khác biệt đã nằm trong `DEBT-007` có số rule + evidence OB56); fuzz lexer/parser 30s; bench `BenchmarkParseRealProject` không regress >5% so baseline đã ghi; `go test -cover -race`, `crafttool verify`, `doctor` OK.
