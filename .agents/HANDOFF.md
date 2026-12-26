# Handoff — craftland-toolchain (2026-12-26)

- **Repo:** `C:\Users\N0BODY\Documents\Git\craftland-toolchain`
- **Branch đang làm:** `feat/compiler-v2` (mới, từ `main` @ `8a79152`)
- **Nhánh cũ:** `archived/compiler2-2026-12` @ `e677ea5` (cây `compiler2` đợt trước, **chỉ lưu trữ, không đụng**). Remote `origin/feat/compiler-v2` vẫn trỏ `e677ea5` do push bị chặn thiếu GitHub credentials — cần đẩy archived + xóa tên cũ khi có auth.
- **V1 (`compiler/`):** đóng băng tính năng, chạy song song làm baseline/fallback tới cutover. Không vá representation của V1 (trừ Phase 0.5 cache containment để cầm máu đĩa).

## Đã làm trong bootstrap (2026-12-25/26)

1. Dọn 10 file untracked dang dở của đợt VNEXT Phase 1 vào `C:\Users\N0BODY\AppData\Local\Temp\opencode\vnest-phase1-leftovers\` (không xóa vĩnh viễn); `.gitignore` bổ sung `asar/dist/`, `.cgcignore`.
2. Rename local `feat/compiler-v2` → `archived/compiler2-2026-12`; tạo `feat/compiler-v2` sạch từ `main`.
3. `npm --prefix asar/v2 ci && npm --prefix asar/v2 run build` → `crafttool bootstrap` + `crafttool verify` **OK** (prettier cảnh báo 4 file cũ, verify vẫn OK).
4. Đo baseline đầy đủ: xem [`.agents/memory/EVIDENCE.md` E-052](../memory/EVIDENCE.md). Tóm tắt:
   - Hermetic: `CompileHermeticMini` 4.23 ms / 599.6 KB / 5519 allocs; `IndexNoCache` 0.689 ms; `IndexParseCacheWarm` 0.835 ms (**warm chậm hơn no-cache**); `SnapshotLoad` 1.834 ms.
   - Pinned (1.14.0): `LoadBuiltinIndexPinnedCold` 81.4 ms / 61.9 MB / 456k allocs; `CompilePinnedToolchainMini` 28.8 ms / 5.6 MB / 19.3k allocs.
   - Parity 1.14.0: `TestParityMiniWithStock` PASS 6/6; `TestParityProjectWithStock` PVZ PASS **325/325** (90.36 s).
   - `TestParityCorpusWithStock` **FAIL do path lỗi có từ trước** (`parity_test.go:219` trỏ `../../testdata/corpus` thay vì `compiler/testdata/corpus`); 33 fixture tồn tại.
   - Stock 1.14.1 (`DAC143C3…`) bị `unreviewed_toolchain` fail-closed trên `profiles.json` pin 1.14.0.
   - Cache máy: **1.8 GB / 23.774 file** (~448 MB rác layout cũ, ~1.27 GB L2+L3 không eviction).

## Phase 0.5 DONE (2026-12-26, E-053)

Cache containment trên V1: `CachePolicy` + `Maintainer` gộp L1/L2/L3/logs/legacy, auto-prune async, rotate log, bỏ `Chtimes` trên hit và `fsync` rebuildable, `fccache maintain` / `crafttool cache maintain`. Chạy thật: **1.8 GB / 23.774 file → 1.1 GB / 14.166 file** (freed 714 MB, legacy `l1/` + `bundles/` xóa sạch, managed ≤ 1 GiB). Bench hermetic/pinned không regress >5% so E-052.

## Phase 1 DONE (2026-12-26, E-054)

`compiler-v2/` module `craftland/compiler-v2` đã vào `go.work`; landing `config`, `contract`, `diag`, `dialect` + `archguard`; `crafttool doctor` kiểm 7 reference + 5 hash pin (`doctor: OK`). `go test ./compiler-v2/... -race` PASS; `crafttool verify` OK.

## Phase 2 DONE (2026-12-26, E-055)

`source.Manager` + `toolchain.Load → Generation`: đọc 1 lần/file, 4 pin đối chiếu fail-closed, archguard khóa IO boundary. Bench cold **20.16 ms / 4.19 MB / 1,396 allocs** so baseline V1 **81.4 ms / 61.9 MB / 456k allocs** (~−75% time, ~−93% bytes, ~−99.7% allocs).

## Việc tiếp theo (theo [`plan/MASTER-PLAN-V2.md`](plan/MASTER-PLAN-V2.md))

1. **Phase 3** — frontend thuần `lexer`/`parser`/`ast`/`resolve` + test-data tự viết + fuzz.
2. Tiếp tục Phase 4→7 (xem master plan); viết `PHASE-*.md` task-level ngay trước khi bắt đầu từng phase.
3. Chờ auth GitHub để đẩy `archived/compiler2-2026-12` và nhả tên `origin/feat/compiler-v2` (DEBT-006).

## Lệnh tái lập nhanh

```bash
go run ./tools/cmd/crafttool bootstrap
go run ./tools/cmd/crafttool verify
go test ./compiler/... -count=1
go test ./compiler/internal/compiler -run "^$" -bench "BenchmarkCompileHermeticMini|BenchmarkLoadBuiltinIndexPinnedCold" -benchmem -benchtime=20x -count=1
FC_TEST_COMPILER='C:\Users\N0BODY\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0\library\release\fccompile.exe' FC_TEST_PROJECT='C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC' go test ./compiler/backend -run TestParityProjectWithStock -count=1
```
