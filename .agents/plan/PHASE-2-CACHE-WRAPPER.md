# Phase R2 — Cache L1/L3 + Wrapper mỏng

- **Trạng thái:** R2 core Done (T1 + corpus T2 + smoke thật mini; T3 Studio/PVZ còn chờ project state sạch)
- **Phụ thuộc:** R1/R1.1/R1.2 xanh
- **Mục tiêu:** compiler tự sở hữu cache/incremental; wrapper mỏng thay slot `fccompile_external.exe`; Preview dùng emitter+cache, mọi lỗi/không hỗ trợ fallback stock direct; Publish luôn stock direct.

## Phạm vi đã hiện thực

1. **Public API cho unit khác**
   - Chuyển `contract` ra `compiler/contract` (leaf stdlib-only) để wrapper/cache import không qua `internal`.
   - Thêm `compiler/backend`: `LoadInputs` + adapter `Backend` implement `contract.CompilerBackend`.
   - Thêm `compiler/cache`: L3 exact-bundle store `Open/Get/Put/Prune`, namespace `bundles/<producer>/<producerVersion>/<identityKey>`, atomic stage + fsync + rename, verify identity/producer/proof/validation/exact file set, từ chối `StringCollection.json`, entry hỏng bị xóa + báo lỗi fail-closed, prune bảo vệ entry vừa dùng trong `recentUseGrace`.
2. **L1 parse/declaration cache**
   - `compiler/internal/compiler/parse_cache.go`: cache cây parse (dữ liệu trước ID) theo key `sha256(file bytes)` + parser/grammar version + dialect ID; header chứa content digest/scope/parser version + digest payload; ghi atomic, entry hỏng/trailing bị xóa và parse lại; không cache file có parse error.
   - `CompileOptions.ParseCacheDir` là đường dẫn machine-local, không vào `BundleIdentity`; wrapper truyền `<cacheRoot>/l1`.
   - Test chứng minh file không đổi không parse lại; sửa 1 file chỉ miss đúng file đó; đổi dialect không dùng chéo.
3. **Wrapper `craftland/wrapper` (vào `go.work`)**
   - `cmd/fcwrap` + `internal/fcwrap`: parser argv Studio (`-i -o -e -s -g -bnd -d`); delegate nguyên argv cho help/version/`-c`/`-k`/`-m`/`-beta`/`-agent`/`-session`/`-elog`/flag lạ/positional/thiếu required/multi-input.
   - Route: `FCC_BUILD_KIND=publish` → stock direct; `preview`/`editor`/rỗng → lock project (file O_EXCL + heartbeat + token, tránh reclaim lock live và tránh xóa lock bị thay) → snapshot → L3 lookup → hit ghi output atomic; miss compile+validate → L3 Put → ghi output atomic; mọi lỗi snapshot/compile/validation/output → stock direct fallback với argv gốc.
   - Output staging cùng filesystem + swap, giữ output cũ nếu lỗi.
   - Telemetry JSONL: `ts, route, reason, kind, cacheHit, identityKey, producer, producerVersion, files, bytes, exit, elapsedMs, warning, diagnostics, validation`.
   - Env: `FC_CACHE_DIR`, `FC_WRAPPER_STOCK`, `FC_WRAPPER_TELEMETRY`, `FC_WRAPPER_WORKERS`, `FCC_BUILD_KIND`.
4. **L2 bound HIR cache:** chưa bật; chưa có benchmark chứng minh phần bind/emit đủ lớn sau khi L1 + builtin index cache đã giảm chi phí (D-005: bật khi đo thấy đáng).

## Gate R2 (phần T1/T2)

- [x] `crafttool verify` xanh (gofmt, go vet/test cả `compiler`, `wrapper`, `tools`, prettier).
- [x] L1: `TestParseCacheOnlyReparsesChangedFile`, `TestParseCacheCorruptEntryRemovedAndRebuilt`, `TestParseCacheSkipsParseErrorsAndBadEntries`, `TestHermeticCompileWithParseCache`.
- [x] L3: roundtrip, producer namespace, tamper file/metadata/trailing/extra/missing/stale, `StringCollection.json` reject, path traversal reject, atomic stage cleanup, concurrent Put/Get, prune oldest + protect recently used.
- [x] Wrapper: argv/delegated table, Preview compile → cache hit + atomic swap, Publish/`-c` delegate stock, snapshot/compile/validation/output/symbol fallback, cache corruption rebuild + warning, project lock busy/serialization, concurrent builds an toàn, telemetry schema, `findStockCompiler`.
- [x] T2 corpus 19/19 canonical parity vẫn xanh sau refactor/cache (`TestParityCorpusWithStock`).
- [x] T2 project PVZ thật: `TestParityProjectWithStock` **PASS** (110.43s) sau khi EditorGenLib được build lại (322 file nguồn / 5,066,119 bytes; `EditorGenSymbol.json` SHA-256 `06DC0BEA...`, `EditorGenLib.fcc` SHA-256 `6F5B4B5B...`); `E-006`.
- [x] Smoke thật với stock OB56 + toolchain thật trên fixture mini: Preview lần đầu `emitter-compile` exit 0, lần hai `emitter-cache-hit` exit 0, 5 entry L1 được tạo; Publish route `stock-direct` giữ nguyên exit code stock.
- [x] Smoke thật wrapper trên bản copy PVZ (322 file nguồn): Preview cold `emitter-compile` exit 0 (~24.3s, 323 output files/22.2 MB, 322 L1 entries); HIT `emitter-cache-hit` exit 0 (~4.1s); warm-edit 1 file `emitter-compile` exit 0 (~14.1s, 323 L1 entries). `E-006`.
- [ ] T3 Studio/PVZ thật trong editor + Run Game + rollback binary (thuộc R3; PVZ parity/CLI đã chạy lại).
- [ ] Machine-wide cross-process parse slot semaphore: hiện cap worker trong process + project lock; để R3 nếu đo thấy tranh CPU giữa nhiều project.

## Benchmark L1 (hermetic mini, 4 worker, cùng máy)

- `BenchmarkIndexHermeticMiniNoCache`: ~35.6 ms/op, ~30.7 MB/op, 415k allocs/op.
- `BenchmarkIndexHermeticMiniParseCacheWarm`: ~1.34 ms/op, ~130 KB/op, 1.5k allocs/op (~26x nhanh hơn, ~235x ít allocation hơn).
- `BenchmarkCompileHermeticMini` (chưa bật L1): ~51.8 ms/op, ~33.9 MB/op.

## Bằng chứng

- `E-005` trong `.agents/memory/EVIDENCE.md`.
