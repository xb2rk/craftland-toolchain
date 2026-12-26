# Phase 3.0 — Grammar Spec Extraction (SPEC-FIRST, CHƯA THỰC THI)

> **Trạng thái: DONE (2026-12-26, E-058).** Thay thế `PHASE-3-FRONTEND.md` (under-specified, đã archive). Không viết lexer/parser cho tới khi Phase 3.1 matrix xong.

**Goal:** Có đặc tả implementation-ready cho toàn bộ FC grammar trước khi gõ một dòng parser, để không bao giờ dùng corpus làm debugger test→vá.

**Sources of truth (đọc theo thứ tự):**

1. `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\tools\fc-format\docs\GRAMMAR.md` (1066 dòng, 2026-12-26) — single source of truth: §1.2 124 rule, §2 token vocabulary, §8.1 precedence, §9 types, §11 ambiguity resolutions, §13 rule index, §14 concordance.
2. `compiler/internal/parser/grammar/FCGParser.g4` + `FCGLexer.g4` — đối chiếu rule/token của V1 (OB56) với GRAMMAR.md (OB55-based); ghi delta OB56.
3. `project.fc-format/docs/GRAMMAR_AND_SYNTAX.md` + `baselines/plantsvszombies.json` (301-file corpus, 124/124 rule).
4. `ext.ffugclanguage/dist/server_syntax.js` — compiled ANTLR oracle (chỉ đọc/xác nhận rule list).
5. `BuiltinSymbol.json` + 48 `.fcc` + PVZ `Assets` — token-level survey các hình thức declaration/type/attribute thực tế.

## Deliverables

- `docs/GRAMMAR.md` (trong repo này) — bản traceability: **mỗi quyết định lexer/parser ∈ rule/§ của authority**, gồm:
  - bảng token 1:1 với `FCGLexer.g4` / §2.3 (kể cả `RAW_STRING_LIT`, `TERMINATOR`, `NLSEMI`, `EOS`, `<<`/`>>` tách thành 2 `<`/`>`, `<<=`/`>>=` single);
  - bảng 124 rule → hàm parse tương ứng (§13);
  - bảng precedence/associativity đầy đủ (§8.1);
  - bảng 8 ambiguity §11.1–11.8 kèm quyết định + rule/evidence (không dùng heuristic ad-hoc);
  - **delta OB55 → OB56** thu thập từ `.g4` + V1 hand parser (`parser_hand.go`/`lexer_hand.go`, đọc quyết định không copy code).
- `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md` — bảng quyết định có số thứ tự `G-001..G-nnn`, mỗi dòng: `construct | rule | decision | evidence | test fixture`.
- **Token-level survey** (không cần parser): liệt kê mọi keyword/modifier/decorator/type-form/call-mode xuất hiện trong 48 `.fcc` + 315 `.fcg` PVZ, đối chiếu với §2.4/§4/§9; mọi cái lạ = delta cần ghi.

## Gate

Mọi token/rule/ambiguity trong GRAMMAR.md và `.g4` đều có một dòng `G-xxx` + evidence + fixture dự kiến; **không có ô "TBD"**; không dòng code parser nào được viết trước gate này.
