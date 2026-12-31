# `.agents/` — trạng thái sống, quyết định, nợ, bằng chứng

Tài liệu kỹ thuật ổn định (WHY/HOW) nằm ở [`docs/`](../docs/README.md); luật và reference index nằm ở [`AGENTS.md`](../AGENTS.md).

## Đọc nhanh theo thứ tự

1. [`HANDOFF.md`](HANDOFF.md) — trạng thái mới nhất, lệnh đã chạy, việc còn lại.
2. [`REFERENCES.md`](REFERENCES.md) + [`docs/REFERENCE-INDEX.json`](../docs/REFERENCE-INDEX.json) — đường dẫn/hash máy thật.
3. [`plan/README.md`](plan/README.md) → [`plan/MASTER-PLAN-V2.md`](plan/MASTER-PLAN-V2.md) — kế hoạch thực thi duy nhất đang sống.
4. [`memory/DECISIONS.md`](memory/DECISIONS.md) — ADR append-only (đọc 5 mục cuối).
5. [`memory/DEBT.md`](memory/DEBT.md) — sổ nợ được phép hoãn + test khóa + trigger mở lại.
6. [`memory/EVIDENCE.md`](memory/EVIDENCE.md) — số đo, parity, command tái lập.
7. [`memory/CONTEXT.md`](memory/CONTEXT.md), [`memory/GLOSSARY.md`](memory/GLOSSARY.md) — môi trường & thuật ngữ.
8. [`archived/`](archived/) — plan/đợt cũ đã đóng băng, chỉ đọc.

## Quy tắc cập nhật

- `plan/`: chỉ **một** plan active (`MASTER-PLAN-V2.md` + các `PHASE-*.md` tương ứng). Plan cũ chuyển vào `archived/` kèm dòng "superseded by" — không xóa lịch sử.
- `memory/DECISIONS.md`: append-only, thêm `D-xxx` mới, không sửa quyết định cũ; đổi quyết định = ghi "thay thế D-xxx".
- `memory/DEBT.md`: mọi nợ hoãn phải có policy tập trung trong code + test khóa + trigger mở lại; không TODO rải rác.
- `memory/EVIDENCE.md`: ghi số + lệnh tái lập + hash; raw dump/log lớn để ngoài Git (`evidence/`).
- Không đưa binary, corpus lớn, log benchmark, dump REA vào Git.
