# Design — Compiler-v2 Declarative Grammar Engine (Option A)

> **Approved approach:** A — declarative grammar data + generic hand-driven engine + typed AST. Chủ repo duyệt 2026-12-26.
> **Status:** Design approved; Phase 3.0 spec extraction → 3.1 oracle/matrix → 3.2 implementation.

## Intent & why

V1 bắt đầu với ANTLR 4.9.3 (29.4k dòng generated + runtime, binary 8.23 MB) rồi chuyển sang hand parser `lexer_hand.go`/`parser_hand.go`, nhưng **cố sinh CST `syntax.Node` giống cây ANTLR** để chạy equiv test. Hệ quả: CST rò vào binder (~90 chỗ `FindChild/Chan0Tokens`), mỗi thay đổi grammar kéo theo binder/cache codec, và thiếu tài liệu WHY/HOW nên khó mở rộng.

Mục tiêu: giữ **tốc độ hand parser** và **không ANTLR trong production**, đồng thời biến grammar thành **dữ liệu khai báo có nguồn sự thật**, để thêm/sửa một luật OB56 là _thêm entry + một builder nhỏ + fixture_, không săn `if` rải rác.

## Goals / non-goals / anti-goals

- **Goals:** 1 nguồn sự thật grammar (`compiler-v2/grammar/fc.grammar.json` + bảng `G-xxx`); engine nhỏ chạy theo bảng; typed AST sealed phát thẳng từ parser; ANTLR chỉ ở `lab/` làm oracle; diagnostic có `G-xxx`/rule + `Span`.
- **Non-goals:** không tự viết lại ANTLR; không hỗ trợ mọi rule 124 ngay ngày 1 nếu chưa có expected matrix; không tối ưu parser trước khi có số.
- **Anti-goals (sẽ là thất bại):** CST kiểu ANTLR rò vào bind; `map[string][]any`/diagnostics chuỗi; vá lookahead bằng corpus lặp; generated ANTLR vào production binary; comment kể lịch sử "port of V1".

## Constraints & authorities

- `compiler/internal/parser/grammar/{FCGLexer.g4,FCGLexer.g4→FCGParser.g4}` (280 dòng, tái dựng từ ATN stock OB56): token vocabulary, MODE1/NLSEMI, 124 rule, precedence.
- `project.fc-format/docs/GRAMMAR.md` (1066 dòng, OB55-based + concordance 301 file): §11 8 ambiguity resolutions, §13 rule index, §14 anchors.
- `docs/OB56-COMPILER-REWRITE-SPEC.md`, 48 `.fcc` stock 1.14.0, PVZ `Assets`: OB56 delta & token survey.
- `docs/REFERENCE-INDEX.json` + `.agents/REFERENCES.md` cho mọi path.

## Approaches (đã cân nhắc trước khi chọn)

| Hướng                                                     | Đánh đổi                                                                                                      | Chọn?                                  |
| --------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- | -------------------------------------- |
| **A. Declarative bảng + generic hand engine + typed AST** | Tốn thiết kế bảng/engine ban đầu; đổi luật = đổi dữ liệu + 1 builder + fixture; nhanh, không ANTLR, không CST | ✅ **Chọn**                            |
| B. Hand rule-per-function + typed AST                     | Nhanh hơn một nhịp; vẫn sửa dispatch/precedence ở vài chỗ, dễ trượt về vá hàm                                 | Không (lặp rủi ro V1 ở quy mô nhỏ hơn) |
| C. Sinh parse table từ `.g4` (LALR/tree-sitter)           | Declarative nhưng bảng hộp đen, khó debug, xung đột MODE1 NLSEMI + 8 ambiguity ngữ cảnh                       | Không                                  |

## Kiến trúc Option A

```text
compiler-v2/grammar/fc.grammar.json   # data: tokens, MODE1, precedence, rules, decorators, G-xxx index
        │ (đọc 1 lần lúc build engine; embed hoặc adapter-supplied)
        ▼
compiler-v2/lexer/   engine(spec) → Token{Kind,Span,Line,Col}  [pure, bảng MODE1/NLSEMI]
        ▼
compiler-v2/ast/     sealed Node hierarchy (Decl/Stmt/Expr/TypeRef) + Span
        ▼
compiler-v2/parser/  engine(spec): rule dispatch + Pratt(prec table) + follow-set recovery
                       └─ mỗi production → 1 typed builder function (nhỏ, có tên)
        ▼
compiler-v2/resolve/ Index + import cycle + symbol refs (đã có Phase 1.2)
```

- **Thêm keyword/token:** thêm entry `tokens` + `TokenKind` enum (sinh/đối chiếu guard) + fixture.
- **Thêm rule/decorator/composite:** thêm entry `rules`/`decorators`/`composites` + 1 AST type + 1 builder + `G-xxx` + fixture từ `matrix.json`.
- **Đổi precedence:** đổi 1 dòng `precedence` + chạy lại matrix, không đụng engine.
- **ANTLR V1:** `lab/grammar-oracle/` (build tag `oracle`), sinh expected accept/reject + rule inventory cho `matrix.json`; production `go list -deps` không chứa `antlr`.

## WHY/HOW documentation law

- `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md`: mỗi `G-xxx` = `construct | rule .g4 | § GRAMMAR | tại sao chọn | cách engine giải | invariant | fixture khóa`. Không có ô TBD.
- `docs/GRAMMAR.md` (trong repo này): traceability OB55→OB56, tại sao engine chạy theo bảng, tại sao ANTLR chỉ ở lab.
- Comment code chỉ _why/invariant_; lịch sử để `.agents/memory/DECISIONS.md` + git log.

## What's left to the builder

1. **Phase 3.0:** chốt `G-xxx` + `fc.grammar.json` + token/delta survey (không code parser).
2. **Phase 3.1:** `lab/grammar-oracle` tận dụng ANTLR V1 + stock → `matrix.json` đóng băng.
3. **Phase 3.2:** implement lexer engine → ast → parser engine/builders → resolve, mỗi slice gate bằng matrix + `-race` + fuzz 30s + bench so baseline. Chưa cài rule = `DiagUnsupportedFeature` kèm `G-xxx` + `DEBT-007`.

## Amendment 2026-12-26 — D-063 / E-061: Hướng 2 thay Option A

Option A (declarative bảng + generic hand-driven engine) đã được xây ở Phase 3.2 (E-060), nhưng sau deep audit toàn bộ V1 + reboot (`.agents/memory/FACTS-REBOOT-AUDIT.md`) chủ repo chốt **Hướng 2**: **explicit hand-written rule-per-function** kiểu V1 (`compiler/internal/parser/{lexer_hand,parser_hand,parser_hand_file}.go`), **không** CST/ANTLR trong production.

- **Giữ nguyên từ design này:** authority `GRAMMAR.md` + `FCGLexer.g4`/`FCGParser.g4` + `ext.ffugclanguage/dist/server_syntax.js` (124/124 rule), bảng `G-001..G-088`, `compiler-v2/grammar/fc.grammar.json` (archguard), oracle test-only `//go:build oracle`, matrix 379/379 → 382/382, luật fail-closed `DiagUnsupportedFeature(G-xxx)`/`DEBT-007`, và luật spec-first.
- **Thay:** cơ chế thực thi thay bằng 1 hàm/rule + Pratt expression + MODE1/NLSEMI + speculative retry theo follow-set; xóa package Option A trong cùng increment khi slice thay thế xanh gate.
- **Lý do:** V1 hand parser đã khớp 124 rule khi có differential gate; reboot diff-driven rơi vào ~30 commit vá cục bộ (`.agents/audit/REBOOT-V2-EVIDENCE.md` §4).
