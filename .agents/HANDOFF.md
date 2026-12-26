# Handoff — craftland-toolchain (2026-12-26)

- **Repo:** `C:\Users\N0BODY\Documents\Git\craftland-toolchain`
- **Branch đang làm:** `feat/compiler-v2` @ `03a7b20` — **tree sạch**, `go test ./compiler-v2/...` PASS.
- **Nhánh cũ:** `archived/compiler2-2026-12` @ `e677ea5` (cây `compiler2`, chỉ lưu trữ). Remote chưa đẩy do thiếu GitHub auth (DEBT-006).
- **V1 (`compiler/`):** đóng băng tính năng, chạy song song làm baseline/fallback; Phase 0.5 đã chặn phình cache.

## Đã làm hôm nay

1. Bootstrap + branch hygiene + reference registry + baseline (E-052); heredoc của plan/governance xem `docs/README.md`, `AGENTS.md`.
2. Phase 0.5 cache containment (E-053: **1.8 GB → 1.1 GB**, freed 714 MB, bench không regress).
3. Phase 1 typed foundation (E-054) + Phase 2 single-read (E-055: **20.16 ms / 4.19 MB / 1,396 allocs**, −75% time / −93% bytes / −99.7% allocs so V1).
4. **Audit + dọn WIP (E-056, D-059, D-060):** phát hiện vòng test→vá ở Phase 3 do plan under-specified; dọn WIP sang `Temp/opencode/phase3-wip-2026-12-26`; đưa `project.fc-format/docs/GRAMMAR.md` (1066 dòng) vào authority registry; viết lại plan theo luật **spec-first**; **chưa đụng fix P0/P1** theo yêu cầu.

## Điểm authority quan trọng nhất (luôn đọc trước khi code)

- `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\tools\fc-format\docs\GRAMMAR.md` — single source of truth FC grammar (token vocabulary, 124 rule, precedence, §11 ambiguity resolutions).
- `compiler/internal/parser/grammar/{FCGParser.g4,FCGLexer.g4}` — đối chiếu OB56.
- `docs/REFERENCE-INDEX.json` + `.agents/REFERENCES.md` — 7 reference path + hash, `crafttool doctor` kiểm.

## Phase 1.2 DONE (2026-12-26, E-057, D-061, D-062)

Hardening P0/P1 xong: Config thuần + CachePolicy; dialect O(1) Lookup + SchemaSet + fail-closed implicit hash; source namespace/cap/cancel + FC-only filter; **semantic EditorGen digest** (P0, chống cache miss giả); contract domain tag/canonical proof/fail-closed wire; resolve import cycle; archguard AST. Test core+edge+false-positive, `go test -race` xanh. Gate coverage ≥95% đã bỏ theo yêu cầu (D-062).

## Phase 3.0 DONE (2026-12-26, E-058)

Chủ repo duyệt **Option A** (declarative bảng + generic hand engine + typed AST; ANTLR chỉ ở lab). Đã viết design doc `docs/superpowers/specs/2026-12-26-compiler-v2-grammar-engine-design.md`, bảng `G-001..G-085` (`.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md`) và `compiler-v2/grammar/fc.grammar.json` (**124/124 rule khớp `.g4`**). Chưa có code parser production mới.

## Phase 3.1 DONE (2026-12-26, E-059)

Oracle test-only `//go:build oracle` tận dụng ANTLR V1 (`lab/grammar-oracle/run.sh`), `matrix-manifest.json` đóng băng **379/379 accept** (48 `.fcc` + 324 PVZ + 7 fixture §11), sha256 tái lập được; `go list -deps ./compiler-v2/...` sạch ANTLR.

## Phase 3.2 DONE (2026-12-26, E-060)

Engine Option A thay thế hoàn toàn parser cũ: `grammar` (Spec embed 124 rule), `lexer` (MODE1/NLSEMI), `ast` sealed, `parser` (dispatch table + Pratt theo precedence table + typed builders). **379/379 khớp oracle ANTLR, 0 mismatch**; fuzz 30s PASS; `go test -race`, `verify`, `doctor` OK. Bench đầu tiên: 1.83 s / 137 MB / 1,006k allocs (chưa tối ưu).

## Việc tiếp theo (theo [`plan/MASTER-PLAN-V2.md`](plan/MASTER-PLAN-V2.md))

1. **Phase 4** — `ir` + `bind` + `alloc` trên typed AST (không CST), `Facts` thuộc bind, nợ fail-closed theo `DEBT-007`.
2. **Phase 3.2** ([`PHASE-3.2-IMPLEMENT.md`](plan/PHASE-3.2-IMPLEMENT.md)) — implement theo rule family, gate từng slice bằng matrix.
3. Chờ auth GitHub để đẩy archived branch + nhả `origin/feat/compiler-v2` (DEBT-006).

## Lệnh tái lập nhanh

```bash
go run ./tools/cmd/crafttool doctor
go run ./tools/cmd/crafttool verify
go test ./compiler-v2/... -count=1 -cover -race
go test ./compiler/cache -count=1 -race
```
