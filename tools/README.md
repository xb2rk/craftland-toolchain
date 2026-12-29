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
go run ./tools/cmd/crafttool parity --compiler "C:\...\fccompile_external_OB56.exe" --test '^TestParityCarrierMetadataWithStock$'
go run ./tools/cmd/crafttool cache stats --root out/cache
go run ./tools/cmd/crafttool cache prune --root out/cache --max-bytes 1073741824
go run ./tools/cmd/crafttool cache clean --root out/cache
go run ./tools/cmd/crafttool version
```

### verify làm gì

1. Kiểm publish-label selection (`asar/v2/catalog/catalog.json` field `selection` phải chứa `publish-route`).
2. ASAR gates (cần `asar/v2/dist` đã build — `npm --prefix asar/v2 run build`): `catalog validate` toàn catalog (Zod schema strict: unknown keys, risk enum, enforce retiredReason/retiredDate, đóng kín `dependsOn`, bắt buộc `publish-route`). CI còn chạy thêm toàn bộ test suite asar-v2 (`npm --prefix asar/v2 test`).
3. `gofmt -l` trên các module trong `go.work` → warning nếu có file chưa format.
4. Với mỗi module: `go vet ./...` rồi `go test ./...`.
5. Kiểm prettier đã cài rồi `npm run format:check` (trừ `--skip-format`).

## Kế hoạch bổ sung

- `oracle`: chạy T2 differential với stock binary + corpus manifest ngoài Git (R1/R2).
- `pin`/`release`: sinh/verify manifest hash chéo unit (R3/R4).
- `evidence`: tạo entry/log ngoài Git đúng mẫu.

`bench`/`parity` nhận `--project`/`--editorgen`/`--compiler` và export env `FC_TEST_PROJECT`/`FC_TEST_EDITORGEN`/`FC_TEST_COMPILER`; `cache` delegate cho `fccompile cache` để logic cache nằm trong binary compiler.

`parity` mặc định chạy corpus, parity project khi có `--project`, ma trận carrier sinh từ `BuiltinSymbol.json` và các khai báo `.fcc`, cùng fixture cho các ngữ cảnh binder. Hai bài kiểm carrier tự sinh hoặc mang theo EditorGen và chạy với OB56 cục bộ. Nếu thiếu compiler, lệnh parity báo lỗi để gate có verdict rõ ràng.

Mã nguồn: `cmd/crafttool/main.go` (mỏng), `internal/crafttool/crafttool.go` (logic + test).

## Install / Uninstall (Craftland Studio)

Entry points live in `scripts/` (thin wrappers, shared logic in `scripts/studio-common.ps1`); the Go dev tool itself lives in this `tools/` module:

```powershell
pwsh -ExecutionPolicy Bypass -File .\scripts\install.ps1
pwsh -ExecutionPolicy Bypass -File .\scripts\install.ps1 -StudioDir "C:\Program Files\Craftland Studio"
pwsh -ExecutionPolicy Bypass -File .\scripts\install.ps1 -NoApplyAsar   # build candidate only
pwsh -ExecutionPolicy Bypass -File .\scripts\uninstall.ps1
```

Flags: `-StudioDir`, `-SlotDir` (advanced compiler slot override), `-SkipCompiler`, `-SkipAsar`, `-NoApplyAsar` (install only).

### Behavior

- **Compiler**: delegated to `crafttool install/uninstall`.
  - `install` backs up stock slot binaries once as `*.real.exe` (`fccompile_external.exe`, `fccompile.exe`, `fccompile_external_OB56.exe`) then swaps in the built compiler. Existing backup means "already installed" (no re-backup of wrapper). Guard fail-closed: install (và `verify`) từ chối khi `asar/v2/catalog/catalog.json` (field `selection`) thiếu spec `publish-route` — spec gắn nhãn `FCC_BUILD_KIND` để wrapper route Build/Publish về stock-direct; truyền `--allow-unlabeled-publish` để bỏ qua có chủ đích.
  - `uninstall` restores `*.real.exe` backups.
- **app.asar**: hash-guarded, stock source of truth is `tools/stock-hashes.json` (`appAsar.sha256`).
  - `install` requires a trusted stock backup (`resources\app.real.asar`) with matching SHA256.
  - If `app.real.asar` is missing but `resources\app.asar` already matches the expected stock SHA256, install auto-creates `app.real.asar` as the backup (safe auto-backup).
  - If `app.real.asar` is missing and `app.asar` does not match the expected stock hash, install fails (refuses to back up an unknown/modified file).
  - Install builds a patched candidate from the verified stock, then applies it to `resources\app.asar` unless `-NoApplyAsar` is set.
  - `uninstall` verifies `app.real.asar` hash before restoring it to `resources\app.asar`.

### Logs / errors

- Logs are prefixed with `[INFO]`, `[WARN]`, `[ERROR]` and include preflight paths, hash decisions, command cwd, and a final summary.
- Exit codes: `0` success, `1` general/command failure, `2` invalid args, `3` missing prerequisite, `4` missing path/file.
- Permission-denied hint is shown only for actual access errors (common when Studio is under `Program Files`).
