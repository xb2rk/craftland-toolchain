# tools

Go module `craftland/tools` — CLI `crafttool` làm entrypoint duy nhất cho dev/CI.

- **Trạng thái:** R0 đã có `bootstrap`, `doctor`, `verify`, `version`, `help` + unit test.
- **Stack:** Go 1.27.5 stdlib-only; chạy subprocess tới các unit (`go test`, `npm run ...`), không import domain compiler/ASAR.

## Lệnh

```powershell
go run ./tools/cmd/crafttool doctor
go run ./tools/cmd/crafttool bootstrap
go run ./tools/cmd/crafttool verify
go run ./tools/cmd/crafttool verify --skip-format
go run ./tools/cmd/crafttool version
```

### verify làm gì

1. `gofmt -l` trên các module trong `go.work` → fail nếu có file chưa format.
2. Với mỗi module: `go vet ./...` rồi `go test ./...`.
3. Kiểm prettier đã cài rồi `npm run format:check` (trừ `--skip-format`).

## Kế hoạch bổ sung

- `oracle`: chạy T2 differential với stock binary + corpus manifest ngoài Git (R1/R2).
- `bench`: benchmark cold/HIT/warm-edit/RSS (R2/R5).
- `pin`/`release`: sinh/verify `release/manifest.json` hash chéo unit (R3/R4).
- `evidence`: tạo entry/log ngoài Git đúng mẫu.

Mã nguồn: `cmd/crafttool/main.go` (mỏng), `internal/crafttool/crafttool.go` (logic + test).
