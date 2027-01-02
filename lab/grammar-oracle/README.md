# Grammar oracle (retired 2027-01-02)

**Trạng thái:** harness này **không còn chạy được** — nó trỏ vào
`compiler/internal/parser/antlroracle` và `compiler-v2/` đã bị xoá khỏi
`main` ở đợt big-bang refactor. Bản đóng băng của ANTLR runtime +
grammar OB55 + oracle harness nằm ở tag `v1.0.0`:
`archived/compiler-v1/internal/parser/{antlr,gen,grammar,antlroracle}`.
Checkout tag đó (hoặc `git show v1.0.0:...`) khi cần tra cứu.

**Vì sao không khôi phục vào main:** grammar oracle là OB55 trong khi
stock binary OB56 thật là oracle chính xác hơn cho mọi probe
accept/reject/span (xem `lab/stock-oracle/run.sh`); khôi phục ~29k dòng
ANTLR runtime/generated vào cây chính chỉ để làm test-oracle là đi
ngược mục tiêu dọn sạch sau big-bang. Bài họcerror-strategy duy nhất
được mang sang hand parser: lỗi kiểu mismatched-token neo tại token
lệch; lỗi kiểu no-viable-alternative neo tại token đầu của construct
(callee khi arg rỗng, toán tử khi thiếu toán hạng, object khi thiếu
tên member/index, từ khoá vector khi thiếu `{`).

---

# Grammar oracle (test-only, lịch sử)

**WHY:** `compiler-v2` không đưa ANTLR vào production (29.4k dòng generated/runtime của V1, binary 8.23 MB). Tuy nhiên ANTLR đã có trong V1 (`compiler/internal/parser/antlroracle`) là nguồn expected accept/reject + rule inventory độc lập, nên tận dụng làm **oracle lab/test-only** dưới build tag `oracle`.

**HOW:** `bash lab/grammar-oracle/run.sh` gọi `go test -tags oracle ./compiler/internal/parser/antlroracle` trên 3 root (48 `.fcc` OB56 1.14.0, 324 Assets PVZ, 7 fixture tự viết phủ §11), sinh JSONL `path, sha256, accept, errs, rule_hash, rule_count` vào ngoài Git (`%LOCALAPPDATA%\Temp\opencode\grammar-oracle-out`).

**Invariant / boundary:**

- `oracle_test.go` có `//go:build oracle`: **không bao giờ** biên dịch vào `fccompiler` production; `go list -deps ./compiler-v2/...` sạch ANTLR.
- `compiler-v2/parser/testdata/matrix-manifest.json` là bản đóng băng (379/379 accept, kèm sha256 của từng JSONL) để Phase 3.2 gate từng slice mà **không dùng corpus làm debugger**.
- Khi cần expected chi tiết theo rule: đặt `ORACLE_FULL_RULES=1` để JSONL kèm danh sách rule name.

**Provenance:** `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md` (`G-001..G-085`), `docs/superpowers/specs/2026-12-26-compiler-v2-grammar-engine-design.md`.
