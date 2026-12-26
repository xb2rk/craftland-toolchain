# Grammar oracle (test-only)

**WHY:** `compiler-v2` không đưa ANTLR vào production (29.4k dòng generated/runtime của V1, binary 8.23 MB). Tuy nhiên ANTLR đã có trong V1 (`compiler/internal/parser/antlroracle`) là nguồn expected accept/reject + rule inventory độc lập, nên tận dụng làm **oracle lab/test-only** dưới build tag `oracle`.

**HOW:** `bash lab/grammar-oracle/run.sh` gọi `go test -tags oracle ./compiler/internal/parser/antlroracle` trên 3 root (48 `.fcc` OB56 1.14.0, 324 Assets PVZ, 7 fixture tự viết phủ §11), sinh JSONL `path, sha256, accept, errs, rule_hash, rule_count` vào ngoài Git (`%LOCALAPPDATA%\Temp\opencode\grammar-oracle-out`).

**Invariant / boundary:**

- `oracle_test.go` có `//go:build oracle`: **không bao giờ** biên dịch vào `fccompiler` production; `go list -deps ./compiler-v2/...` sạch ANTLR.
- `compiler-v2/parser/testdata/matrix-manifest.json` là bản đóng băng (379/379 accept, kèm sha256 của từng JSONL) để Phase 3.2 gate từng slice mà **không dùng corpus làm debugger**.
- Khi cần expected chi tiết theo rule: đặt `ORACLE_FULL_RULES=1` để JSONL kèm danh sách rule name.

**Provenance:** `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md` (`G-001..G-085`), `docs/superpowers/specs/2026-12-26-compiler-v2-grammar-engine-design.md`.
