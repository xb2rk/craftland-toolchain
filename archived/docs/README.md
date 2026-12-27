# Docs — spec WHY/HOW ổn định

Trạng thái sống, quyết định, nợ và bằng chứng nằm ở [`.agents/`](../.agents/README.md); luật và đọc-first nằm ở [`AGENTS.md`](../AGENTS.md).

| File                                                               | Nội dung                                                                                                                           |
| ------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------- |
| [`REFERENCE-INDEX.json`](REFERENCE-INDEX.json)                     | Nguồn sự thật machine-readable cho mọi path/hash máy thật (bản prose: [`.agents/REFERENCES.md`](../.agents/REFERENCES.md))         |
| **External** `project.fc-format/docs/GRAMMAR.md`                   | **Single source of truth FC grammar** (1066 dòng; path đầy đủ trong `.agents/REFERENCES.md`); đọc trước khi viết lexer/parser/bind |
| [`ARCHITECTURE.md`](ARCHITECTURE.md)                               | WHY/HOW của `compiler-v2`: DAG, phase pipeline, single-read, Generation, cache bounded                                             |
| [`CONTRACTS.md`](CONTRACTS.md)                                     | WHY/HOW của hợp đồng typed, identity/proof, wire, external contract với Studio                                                     |
| [`OB56-COMPILER-REWRITE-SPEC.md`](OB56-COMPILER-REWRITE-SPEC.md)   | Luật wire/ABI OB56 đã probe (evidence cho cả V1 và v2)                                                                             |
| [`compiler-audit-a0.md`](compiler-audit-a0.md)                     | Audit nền V1: số đo, hotspot đọc lặp, decision matrix                                                                              |
| [`perf-baseline.md`](perf-baseline.md)                             | Baseline hiệu năng lịch sử; baseline hiện hành: [`.agents/memory/EVIDENCE.md` E-052](../.agents/memory/EVIDENCE.md)                |
| `cache-handoff-2026-12-23.md`, `editor-perf-publish-2026-12-23.md` | Handoff lịch sử (chỉ đọc)                                                                                                          |
| `superpowers/`                                                     | Spec/plan Track B `asar/v2` (độc lập với compiler)                                                                                 |

Nguyên tắc: `README` = usage/index; `docs/` = kiến trúc và hợp đồng ổn định; `.agents/` = trạng thái/quyết định/nợ/bằng chứng; lịch sử để git log. Không để docs lệch code — mỗi phase cập nhật docs trong cùng increment.
