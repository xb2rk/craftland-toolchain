# wrapper

Go adapter mỏng thay slot `fccompile_external.exe` của Craftland Studio.

- **Trạng thái:** R2 core hoàn thành (đang ở `go.work`); T3 Studio/pilot thuộc R3. Bằng chứng `E-005`.
- **Stack:** Go 1.27.5, stdlib-only; module `craftland/wrapper`, chỉ import `compiler/contract` + API `compiler/backend`/`compiler/cache`.
- **Entrypoint:** `wrapper/cmd/fcwrap`.

## Trách nhiệm

1. Parse invocation/argv/env Studio (`-i -o -e -s -g -bnd -d`); flag lạ/help/version/`-c`/`-k`/`-m`/`-beta`/`-agent`/`-session`/`-elog` delegate nguyên argv cho stock.
2. Lock theo project (file lock có heartbeat + token) trước khi snapshot/ghi output.
3. Snapshot → `PreparedInputs` → L1 parse cache (`<cacheRoot>/l1`) → L3 exact bundle lookup.
4. Route policy:
   - **Publish (`FCC_BUILD_KIND=publish`):** luôn stock direct (tới khi Track B3 package runtime gate + ADR).
   - **Preview (`preview`/`editor`/rỗng):** emitter + L3 nếu verify OK; snapshot/compile/validation/output lỗi hoặc không hỗ trợ → stock direct fallback argv gốc.
5. Ghi output atomic (stage cùng filesystem + swap), telemetry JSONL (`route, reason, kind, cacheHit, identityKey, producer/version, files, bytes, exit, elapsedMs, warning, validation`), trả đúng exit code stock/emitter.

## Env

- `FCC_BUILD_KIND`: `publish` để bypass emitter; `preview`/`editor`/rỗng dùng emitter.
- `FC_CACHE_DIR`: cache root mới (mặc định `UserCacheDir/craftland-toolchain/cache`).
- `FC_WRAPPER_STOCK`: đường dẫn compiler stock (mặc định tìm sibling `fccompile_external.real.exe`, `fccompile_external_OB56.exe`, `fccompile.exe`, hoặc `fccompile_external_<sha8>.exe`).
- `FC_WRAPPER_TELEMETRY`: đường dẫn telemetry JSONL (mặc định `<cacheRoot>/telemetry.jsonl`).
- `FC_WRAPPER_WORKERS`: giới hạn worker parse (mặc định `min(GOMAXPROCS, 4)`).
- `FC_WRAPPER_DIALECT_PROFILES`: file JSON descriptor dialect reviewed khác (rỗng = embedded `profiles.json`); đường dẫn tương đối theo cwd.
- `FC_WRAPPER_DIALECT_ID`: pin đúng ID dialect reviewed (rỗng = khớp profile theo toolchain hash).

## Không làm

Không chứa merge-serve, stub-slicing, parallel-iso, remap ID, canonical compare hay thuật toán compiler/cache.

## Kiểm tra

```powershell
cd wrapper
go test -race ./... -count=1
```

Chi tiết: [`.agents/plan/MASTER-PLAN.md`](../.agents/plan/MASTER-PLAN.md) mục 6; gate R2: [`PHASE-2-CACHE-WRAPPER.md`](../.agents/plan/PHASE-2-CACHE-WRAPPER.md).
