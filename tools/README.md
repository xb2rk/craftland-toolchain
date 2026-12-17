# tools

Go module `craftland/tools` — CLI `crafttool` làm entrypoint duy nhất cho dev/CI.

- **Trạng thái:** R0 + P2: `bootstrap`, `doctor`, `verify`, `bench`, `parity`, `cache stats|clean|prune`, `version`, `help` + unit test.
- **Stack:** Go 1.27.5 stdlib-only; chạy subprocess tới các unit (`go test`, `npm run ...`, `go run ./compiler/cmd/fccache`), không import domain compiler/ASAR.

## Lệnh

```powershell
go run ./tools/cmd/crafttool doctor
go run ./tools/cmd/crafttool bootstrap
go run ./tools/cmd/crafttool verify
go run ./tools/cmd/crafttool verify --skip-format
go run ./tools/cmd/crafttool bench
go run ./tools/cmd/crafttool bench --project "C:\...\PlantsVsZombiesFCC" --bench BenchmarkCompileProject --benchtime 1x
go run ./tools/cmd/crafttool parity
go run ./tools/cmd/crafttool parity --project "C:\...\PlantsVsZombiesFCC" --test '^TestParityProjectWithStock$'
go run ./tools/cmd/crafttool cache stats --root out/cache
go run ./tools/cmd/crafttool cache prune --root out/cache --max-bytes 1073741824
go run ./tools/cmd/crafttool cache clean --root out/cache
go run ./tools/cmd/crafttool version
```

### verify làm gì

1. `gofmt -l` trên các module trong `go.work` → fail nếu có file chưa format.
2. Với mỗi module: `go vet ./...` rồi `go test ./...`.
3. Kiểm prettier đã cài rồi `npm run format:check` (trừ `--skip-format`).

## Kế hoạch bổ sung

- `oracle`: chạy T2 differential với stock binary + corpus manifest ngoài Git (R1/R2).
- `pin`/`release`: sinh/verify `release/manifest.json` hash chéo unit (R3/R4).
- `evidence`: tạo entry/log ngoài Git đúng mẫu.

`bench`/`parity` nhận `--project`/`--editorgen`/`--compiler` và export env `FC_TEST_PROJECT`/`FC_TEST_EDITORGEN`/`FC_TEST_COMPILER`; `cache` delegate cho `compiler/cmd/fccache` để logic cache nằm trong package `compiler/cache`.

Mã nguồn: `cmd/crafttool/main.go` (mỏng), `internal/crafttool/crafttool.go` (logic + test).
