# Docs

Tài liệu sống của repo nằm trong [`.agents/`](../.agents/README.md):

- [`.agents/plan/MASTER-PLAN.md`](../.agents/plan/MASTER-PLAN.md) — kiến trúc + roadmap.
- [`.agents/plan/TEST-PLAN.md`](../.agents/plan/TEST-PLAN.md) — chiến lược test/oracle.
- [`.agents/plan/TRACEABILITY.md`](../.agents/plan/TRACEABILITY.md) — yêu cầu ↔ unit ↔ test.
- [`.agents/memory/`](../.agents/memory/) — quyết định, ngữ cảnh, glossary, evidence.
- [`.agents/archived/`](../.agents/archived/) — tài liệu đóng băng.
- [Spec triển khai đồng bộ compiler OB56](OB56-COMPILER-REWRITE-SPEC.md) — bằng chứng đã chốt, probe còn mở và gate tích hợp.

Khi một chủ đề ổn định, tài liệu chính thức sẽ được đưa vào `docs/`:

| File dự kiến             | Nội dung                                                                                                        | Khi nào |
| ------------------------ | --------------------------------------------------------------------------------------------------------------- | ------- |
| `ARCHITECTURE.md`        | Sơ đồ package, luật phụ thuộc, ownership, invariant                                                             | Sau R1  |
| `CONTRACTS.md`           | Định nghĩa chính xác `PreparedInputs`, `BundleIdentity`, `VerifiedBundle`, `CompilerBackend`, cache/proof/route | R1      |
| `PIPELINE.md`            | Lexer/parser/index/bind/IR/alloc/emit/validate                                                                  | R1      |
| `DIALECT-AND-GRAMMAR.md` | Descriptor, schema, grammar pipeline từ `server_syntax.js`                                                      | R1      |
| `CACHE-INCREMENTAL.md`   | L1/L2/L3, key/invalidation, atomicity/verify/prune                                                              | R2      |
| `WRAPPER.md`             | Argv/env/lock/route/fallback/cutover/rollback                                                                   | R2      |
| `TESTING.md`             | Bản ổn định của test plan + lệnh chạy/CI                                                                        | R2      |
| `OPERATIONS.md`          | Build/pin/release/install/rollback, quan hệ ASAR                                                                | R3      |
| `RISKS.md` + ADR         | Rủi ro, quyết định thay thế                                                                                     | Khi cần |

Nguyên tắc: plan quyết định trước, docs chính thức hóa sau khi phase tương ứng ổn định; không để docs lệch code.
