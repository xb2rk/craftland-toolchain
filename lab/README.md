# lab

Nơi đặt oracle, differential harness, mutation generator, benchmark, thử nghiệm REA/Ghidra/WASM.

- **Trạng thái:** `wasm/` đã có code B4 (4 tool TS, 10/10 test, instrumentation pinned Editor/Game); các lab khác còn khung.
- **Boundary:** **không được production import** (`compiler/`, `wrapper/`, `tools/` không phụ thuộc `lab/`). Lab được phép dùng Go/JS/Python tùy nhu cầu nghiên cứu, nhưng kết quả production phải được hiện thực lại trong unit chính kèm test T1.
- **Dữ liệu:** corpus, evidence, log benchmark để ngoài Git (`corpus/`, `evidence/`); chỉ fixture nhỏ/expected/manifest hash vào Git.
- **Quy tắc oracle:** ghi SHA binary/extension, ngày, lệnh, kết quả vào `.agents/memory/EVIDENCE.md`; không copy mã decompile vào production.

Việc dự kiến: harness differential stock vs emitter (R1/R2), mutation generator từ PVZ (R2/R3), benchmark (R2/R5), grammar oracle từ `server_syntax.js` (R1), nghiên cứu WASM (Track B4).
