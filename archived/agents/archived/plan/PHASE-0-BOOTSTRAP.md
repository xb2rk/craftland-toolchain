# Phase R0 — Bootstrap + Docs

- **Trạng thái:** Done (R0 gate xanh; mục oracle/corpus manifest ngoài Git để đầu R1)
- **Phụ thuộc:** không
- **Gate thoát:** `crafttool verify` xanh; docs review; baseline oracle manifest + traceability v0.

## Checklist

- [x] Tạo repo mới `craftland-toolchain` (local Git, nhánh `main`).
- [x] Repo cũ `craftland-patcher` ghi nhận đóng băng trong `.agents/archived/OLD-REPO.md` (tag thực hiện khi chốt nhánh cũ).
- [x] `.gitattributes`, `.gitignore`, `.editorconfig`, `.prettierrc.json`, `.prettierignore`.
- [x] `package.json` + `package-lock.json` (prettier pin), `VERSION`.
- [x] `go.work` + module skeleton `compiler/`, `tools/`.
- [x] `tools/cmd/crafttool` + `tools/internal/crafttool` với `bootstrap`, `doctor`, `verify`, `version`, test đơn vị.
- [x] `.agents/plan/*`, `.agents/memory/*`, `.agents/archived/*`; `docs/README.md`; README từng unit.
- [x] `.github/workflows/verify.yml` (Windows, Go + Node, npm ci, `crafttool verify`).
- [x] `README.md`, `CONTRIBUTING.md`, `CHANGELOG.md`.
- [x] Chạy `crafttool bootstrap` + `crafttool verify` thật trên máy và ghi kết quả.
- [x] Commit bootstrap ban đầu (initial commit) sau khi verify xanh.
- [ ] Ghi manifest oracle/corpus mẫu (đường dẫn ngoài Git) vào `memory/CONTEXT.md`/`EVIDENCE.md` — có thể bổ sung ở đầu R1.

## Deliverables

- Repo build/test được với chỉ Go 1.27.5 + Node 24/npm.
- Bộ tài liệu plan đầy đủ, traceability v0, quyết định nền trong `memory/DECISIONS.md`.
- Khung monorepo sẵn sàng cho R1 (compiler core) và Track B.

## Không làm trong R0

- Không viết parser/allocator/emit (thuộc R1).
- Không viết wrapper, cache thật (R2).
- Không port ASAR/loader/JS runtime (Track B).
- Không copy code repo cũ nếu chưa có mục đích rõ; chỉ tham chiếu/tái sử dụng sau khi có test.

## Ghi chú verify

Chạy từ root repo:

```text
go run ./tools/cmd/crafttool doctor
go run ./tools/cmd/crafttool bootstrap
go run ./tools/cmd/crafttool verify
```

Kỳ vọng: `doctor` OK; `bootstrap` cài `node_modules` bằng `npm ci`; `verify` chạy gofmt, `go vet ./...`, `go test ./...` cho `compiler` và `tools`, rồi prettier check.
