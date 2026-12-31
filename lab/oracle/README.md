# `lab/oracle/` — G0 stock diagnostic catalog (Phase 8)

- `catalog.json` — đủ **94** mã `[Error_*]` của stock `fccompile.exe 3349e38d…` (template + placeholders + severity + phase + `triggerRule` trích `GRAMMAR.md §`/OB56) và **6** chuỗi warning không gắn mã (`needs-probe`). Pin SHA-256 của EXE/`BuiltinSymbol.json`/EditorGen trong header.
- `extract_catalog.py` — extractor tất định từ raw bytes của EXE (không sửa tay vào catalog). Chạy lại phải ra cùng SHA-256:

```bash
python lab/oracle/extract_catalog.py
python lab/oracle/extract_catalog.py   # hash thứ hai phải trùng hash thứ nhất
```

- Tiêu thụ: `lab/stock-oracle/run.sh` đối chiếu pin; `compiler-v2/session/corpus_parity_test.go` (tag `parity`) kiểm tra pin trước khi chạy fixture. Map mã catalog → `contract.RuleID` là việc của G2.
