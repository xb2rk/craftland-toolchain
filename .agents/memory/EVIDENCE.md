# Evidence Log

- **Ngày mở:** 2026-12-17
- **Quy tắc:** append-only; mỗi mục gồm ngày, mục tiêu, môi trường/SHA, lệnh, kết quả/tóm tắt, kết luận, fixture/ADR liên quan. Log/artifact lớn lưu ngoài Git ở `evidence/` và chỉ trích đường dẫn.

## E-001 — Bootstrap repo mới

- **Ngày:** 2026-12-17
- **Môi trường:** Windows; Go 1.27.5; Node 24.22.3; npm 12.0.2; Git 2.52.0.
- **Lệnh:** `npm install --no-audit --no-fund`; `go run ./tools/cmd/crafttool bootstrap|doctor|verify`.
- **Kết quả (2026-12-17):**
  - `npm install`: thêm 1 package (prettier 3.10.3), lockfile `package-lock.json` đã tạo.
  - `bootstrap`: OK, Go workspace modules `compiler, tools`.
  - `verify`: OK — gofmt sạch; `go vet ./...` + `go test ./...` cho `compiler` (`internal/contract`, no test files) và `tools` (`internal/crafttool` test PASS ~0.8s); prettier check all matched.
  - `doctor`: OK — Go 1.27.5, Node v24.22.3, npm 12.0.2, git 2.52.0, đủ file bắt buộc.
- **Kết luận:** repo bootstrap sẵn sàng cho R1; `crafttool verify` là gate T1 ban đầu. Log chi tiết nằm trong phiên làm việc, không cần lưu ngoài Git.

## E-002 — Tham chiếu oracle stock OB56 (từ repo cũ)

- **Ngày:** 2026-12-17 (kế thừa phân tích repo cũ)
- **Oracle:** `fccompile_external_OB56.exe`, SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c`, version 1.14.0, Go 1.21.13, PE x86-64, `trimpath=true`.
- **Evidence cũ:** REA `inspect_go_binary` `ev_fafc9391d6f127812bb8a48934f326a785dd5decd072cb56adc42c42e0ae2876`; `inspect_pe_imports` `ev_f973473452a0309a2b1de76debd4ee0528a32922c82a868cc885ec1f2ad982f6`; pclntab 24.754 function.
- **Kết luận:** binary đơn luồng, không có flag parallel/incremental/cache; wrapper cũ phải bù trừ bằng merge/remap; emitter mới cần tự sở hữu parallelism/incremental/cache.
- **Ghi chú REA:** Ghidra 12.1.4 startup lần đầu chậm/timeout; lần sau ưu tiên static REA + pclntab + JS oracle trước, tăng startup timeout khi cần decompile.

## Mẫu ghi mới

```text
## E-xxx — <mục tiêu ngắn>
- Ngày:
- Binary/extension/SHA:
- Câu hỏi:
- Lệnh/probe:
- Kết quả (tóm tắt, log ở evidence/...):
- Kết luận:
- Fixture/test/ADR cập nhật:
```
