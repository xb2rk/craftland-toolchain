# wrapper

Go adapter mỏng thay slot `fccompile_external.exe` của Craftland Studio.

- **Trạng thái:** P3 code hoàn thành (R2 core + P2 + P3 mode/allowlist/rollback/canonical shadow; `E-013`); T3 Studio/PVZ thật là gate thủ công còn lại.
- **Stack:** Go 1.27.5, stdlib-only; module `craftland/wrapper`, chỉ import API public `compiler/contract`, `compiler/backend`, `compiler/cache`.
- **Entrypoint:** `wrapper/cmd/fcwrap`.

## Trách nhiệm

1. Parse invocation/argv/env Studio (`-i -o -e -s -g -bnd -d`); flag lạ/help/version/`-c`/`-k`/`-m`/`-beta`/`-agent`/`-session`/`-elog` delegate nguyên argv cho stock.
2. Lock theo project (file lock có heartbeat + token) trước khi snapshot/ghi output.
3. Chọn mode: `off`/rollback/không nằm trong allowlist → chạy stock trực tiếp (`stock-direct`); `shadow` → chạy stock (output thật, authoritative) rồi compile emitter vào memory, so canonical và ghi `shadow.jsonl`; `serve` (mặc định) → snapshot → L1/L2/L3 → emitter, fallback stock khi lỗi/không hỗ trợ.
4. **Publish (`FCC_BUILD_KIND=publish`):** luôn stock direct.
5. **Preview (`preview`/`editor`/rỗng):** emitter + L3 nếu verify OK; snapshot/compile/validation/output lỗi → stock direct fallback argv gốc.
6. Ghi output atomic (stage cùng filesystem + swap), telemetry JSONL, trả đúng exit code stock/emitter.

## Mode, pilot, shadow

- `FC_WRAPPER_MODE`: `serve` (mặc định), `shadow`, `off`. Giá trị lạ → `stock-direct` reason `unsupported-mode:<raw>` (không bao giờ tự rơi vào emitter).
- `FC_WRAPPER_ROLLBACK`: `1/true/yes/on` → ép `stock-direct` reason `rollback`, thắng cả allowlist/mode.
- `FC_WRAPPER_ALLOWLIST`: rỗng hoặc `*` = mọi project; còn lại danh sách `,`/`;` gồm basename (case-insensitive) hoặc đường dẫn (resolve theo cwd). Không khớp → `stock-direct` reason `not-allowlisted`.
- `shadow`: stock luôn ghi output thật và exit code stock được trả nguyên; emitter/L3 chỉ chạy vào memory, không ghi đè output. Sau đó wrapper gọi `backend.CompareOutputs` (canonical: inventory + assembly + graph + manifest + bindings; **không** so byte vì stock ID đổi mỗi lần chạy) và ghi một dòng vào `shadow.jsonl` (hoặc `FC_WRAPPER_SHADOW_LOG`):
  - `status`: `equal` | `diff` | `emitter-error` | `compare-error` | `stock-failed`
  - `diff`: `stockFiles`, `emitterFiles`, counts đầy đủ + mẫu tối đa 32 tên/nhóm (`missingStock`, `missingEmitter`, `assemblyDiffs`, `graphDiffs`, `manifestDiffs`, `bindingDiffs`)
  - `cacheHit`, `identityKey`, `emitterMs`, `compareMs`, `error`.
- Telemetry thêm `mode`, `shadowStatus`, `shadowEqual` (bool), `shadowDiff` (tổng số mục khác) cho shadow.

## Env

- `FCC_BUILD_KIND`: `publish` → stock direct; `preview`/`editor`/rỗng → theo mode.
- `FC_WRAPPER_MODE`: `serve` (mặc định) | `shadow` | `off`.
- `FC_WRAPPER_ROLLBACK`: truthy → stock direct (rollback pin).
- `FC_WRAPPER_ALLOWLIST`: pilot allowlist (basename/path, `,`/`;`, rỗng/`*` = all).
- `FC_CACHE_DIR`: cache root (mặc định `UserCacheDir/craftland-toolchain/cache`, fallback `<exeDir>/.fc-cache`).
- `FC_WRAPPER_STOCK`: đường dẫn compiler stock (mặc định tìm sibling `fccompile_external.real.exe`, `fccompile_external_OB56.exe`, `fccompile.exe`, hoặc `fccompile_external_<sha8>.exe`).
- `FC_WRAPPER_TELEMETRY`: telemetry JSONL (mặc định `<cacheRoot>/telemetry.jsonl`).
- `FC_WRAPPER_SHADOW_LOG`: shadow JSONL (mặc định `<cacheRoot>/shadow.jsonl`).
- `FC_WRAPPER_WORKERS`: giới hạn worker parse (mặc định `min(GOMAXPROCS, 4)`).
- `FC_WRAPPER_DIALECT_PROFILES`: file JSON descriptor dialect reviewed khác (rỗng = embedded `profiles.json`); đường dẫn tương đối theo cwd.
- `FC_WRAPPER_DIALECT_ID`: pin đúng ID dialect reviewed (rỗng = khớp profile theo toolchain hash).
- `FC_WRAPPER_PROFILE`: in profile từng stage ra stderr.

## Cache/log layout & kích thước

- L1 parse/declaration: `<cacheRoot>/l1/<2hex>/<key>.bin` (+ `l1/_builtin`, `l1/_editorgen`), mỗi entry ≤ 256 MiB.
- L2 graph cache: `<cacheRoot>/l1/_graphs`, mỗi entry ≤ 256 MiB.
- L3 bundle: `<cacheRoot>/bundles/<producer>/<version>/<identityKey>/` (`entry.json` + `files/`), meta ≤ 4 MiB/file ≤ 512 MiB; entry hỏng bị xóa và rebuild fail-closed; không lưu `StringCollection.json`.
- Lock: `<cacheRoot>/locks/<hash>.lock`.
- `telemetry.jsonl` (~0.4–0.6 KB/lần build) và `shadow.jsonl` (vài KB/dòng khi diff) là append-only, chưa tự rotate.
- Đo PVZ (`cache-b1`): L3 85.3 MB/1296 file (1 bundle ~21–22 MB/323 file), L1 56.4 MB/643 file (`_graphs` 21.3 MB/316 file). `fccache clean|prune -max-bytes` chỉ tác động L3; L1/L2 chưa có prune tự động.

## Không làm

Không sở hữu thuật toán compiler/cache/canonical compare (chỉ gọi `compiler/backend`, `compiler/cache`); không chứa merge-serve, stub-slicing, parallel-iso, remap ID; không ghi đè output stock trong shadow; không gọi stock runtime ngoài route stock/fallback/shadow.

## Kiểm tra

```powershell
cd wrapper
go test -race ./... -count=1
```

Chi tiết: [`.agents/plan/MASTER-PLAN.md`](../.agents/plan/MASTER-PLAN.md) mục 6; [`.agents/plan/PHASE-3-PERFORMANCE-INCREMENTAL.md`](../.agents/plan/PHASE-3-PERFORMANCE-INCREMENTAL.md) mục 7; evidence `E-013`/`D-018`.
