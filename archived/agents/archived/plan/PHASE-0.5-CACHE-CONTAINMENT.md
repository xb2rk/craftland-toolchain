# Phase 0.5 — Cache Containment (V1)

> **Trạng thái: DONE (2026-12-26).** Bằng chứng: `.agents/memory/EVIDENCE.md` E-053 (1.8 GB → 1.1 GB, freed 714 MB, bench không regress).
> **For agentic workers:** REQUIRED SUB-SKILL: `core-rewrite-guard`. Đây là thay đổi có kiểm soát trên V1 để cầm máu đĩa, **không** mở rộng tính năng V1.

**Goal:** Biến cache 1.8 GB / 23.774 file không giới hạn thành cache có quota gộp, tự dọn, không rác layout cũ, không block compile.

**Architecture:** Một `CachePolicy` typed + một `Maintainer` duy nhất quét `v2/l3`, `v2/inc`, legacy `bundles/`/`l1/`, logs và staging; LRU theo age thật (không `Chtimes` trên hit), try-lock + `recentUseGrace`, chạy async sau `Put`. Thiết kế này là bản nháp để `compiler-v2` sinh ra đã đúng ngay từ Phase 6.

**Tech Stack:** Go stdlib-only, `compiler/cache`, `compiler/internal/incremental`, `compiler/internal/blobcodec`, `compiler/internal/studiowrap`, `compiler/cmd/fccache`, `tools/internal/crafttool`.

**Spec:** `.agents/memory/EVIDENCE.md` E-052 (đo Actual), `.agents/memory/DEBT.md` DEBT-003, `AGENTS.md`.

## Global Constraints

- Không đổi định dạng entry hợp lệ đang đọc được (`v2/l3`, `v2/inc`); chỉ thêm policy + maintenance + dọn layout cũ đã bị thay bởi `b833483`.
- Try-lock như D-053: maintenance không bao giờ block compile; entry vừa dùng trong `recentUseGrace` (5 phút) hoặc đang locked thì skip.
- Không `fsync` trên dữ liệu rebuildable; giữ nguyên `fsync` cho output thật vào Studio (`studiowrap/output.go`).
- Mặc định quota: `MaxBytes = 1 GiB`, `MaxAge = 14 ngày`, `LogMaxBytes = 8 MiB`, `LogMaxFiles = 3`; overrides qua env chỉ ở adapter (`studiowrap`, `fccache`, `crafttool`).

## Review Focus

1. Reader đang mở hardlink từ L3 khi prune trên Windows → test concurrency + `-race`.
2. `os.Chtimes` bỏ đi có làm LRU sai không → thay bằng mtime tự nhiên của `Put`/`Get`-không-touch; test thứ tự prune.
3. Legacy `bundles/` + `l1/` có reader nào còn trỏ không → guard xác nhận layout `v2` active trước khi xóa một lần.
4. Prune chạy async sau `Put` không làm tăng đáng kể wall time → bench trước/sau.

---

### Task 0.5.1: `CachePolicy` + `Maintainer` gộp mọi lớp

**Files:**

- Create: `compiler/cache/policy.go`, `compiler/cache/maintain.go`
- Test: `compiler/cache/maintain_test.go`

**Interfaces:**

- Consumes: `Store` (`compiler/cache/cache.go`), `OpenParseCache`/`OpenGraphCache` (`internal/incremental`), `blobcodec.DiskCache`.
- Produces:
  - `type CachePolicy struct { MaxBytes int64; MinFreeDisk int64; MaxAge time.Duration; RecentUseGrace time.Duration; LogMaxBytes int64; LogMaxFiles int; PruneAsync bool }`
  - `func DefaultPolicy() CachePolicy`
  - `func (s *Store) Maintain(p CachePolicy) (removed int, freed int64, err error)` — quét L3 + L1/L2 + logs + legacy + staging.
  - `func (s *Store) MaintainAsync(p CachePolicy)` — bounded, single-flight, không block caller.

- [ ] **Step 1: Viết test đỏ**
  - `TestCacheBoundedAfterNIdentityChanges`: 50 identity khác nhau (~21 MB mỗi cái giả lập) → tổng bytes ≤ `MaxBytes`.
  - `TestAllLayersPrunedIncludingLogs`: tạo entry L3/L1/L2 + telemetry/shadow vượt ngưỡng → tất cả được đưa về dưới quota; legacy `bundles/`, `l1/` bị xóa.
  - `TestPruneSkipsRecentAndLocked`: entry trong `RecentUseGrace` hoặc đang giữ `tryLockEntry` không bị xóa.
  - `TestLogRotation`: `telemetry.jsonl`/`shadow.jsonl` vượt `LogMaxBytes` → tối đa `LogMaxFiles` file, tổng ≤ quota.
- [ ] **Step 2: Chạy test, xác nhận FAIL**
      Run: `go test ./compiler/cache -run 'TestCacheBounded|TestAllLayers|TestPruneSkipsRecent|TestLogRotation' -count=1`
- [ ] **Step 3: Implement `policy.go` + `maintain.go`**
      Dùng lại `entries()`, `dirSize()`, `removeEntry()` hiện có; mở rộng quét sang `v2/inc`, logs, legacy; sort theo `mod` (age/ASCE) + path; dừng khi tổng ≤ `MaxBytes` hoặc chỉ còn protected; single-flight `MaintainAsync` qua `sync.Mutex` + `atomic.Bool`.
- [ ] **Step 4: Chạy test xanh + race**
      Run: `go test ./compiler/cache -count=1 -race`
- [ ] **Step 5: Commit**
      `git add compiler/cache && git commit -m "perf(cache): unified bounded maintenance across L1/L2/L3, logs and legacy layouts"`

### Task 0.5.2: Bỏ touch-on-read & fsync rebuildable; tự Maintain sau Put

**Files:**

- Modify: `compiler/cache/cache.go`, `compiler/internal/incremental/parse.go`, `compiler/internal/blobcodec/disk.go`, `compiler/internal/studiowrap/run.go`

**Interfaces:**

- Consumes: `Store.MaintainAsync`, `DefaultPolicy`.
- Produces: `Put` gọi `MaintainAsync(DefaultPolicy())` sau khi publish; `restoreEntry` không gọi `os.Chtimes`; `writeSyncedFile` → `writeFile` (không `Sync()`), `syncDir` bỏ khỏi đường cache; `blobcodec.DiskCache.Put` bỏ `tmp.Sync()`.

- [ ] **Step 1: Test đỏ**
  - `TestHitDoesNotRewriteDirMtime` (trong `cache_test.go`): sau `Get` hit, `info.ModTime()` không đổi.
  - `TestPutTriggersBoundedMaintenance`: với policy nhỏ giả lập qua field/test seam, sau vài `Put` tổng entry ≤ ngưỡng.
- [ ] **Step 2: Chạy test, xác nhận FAIL**
- [ ] **Step 3: Implement** thay đổi 4 file; không đụng `studiowrap/output.go`.
- [ ] **Step 4: Gate**
      Run: `go test ./compiler/... -count=1 && go test ./compiler/internal/compiler -run '^$' -bench 'BenchmarkCompileHermeticMini|BenchmarkLoadBuiltinIndexPinnedCold' -benchmem -benchtime=20x -count=1`
      Expected: tất cả PASS, bench không regress >5%.
- [ ] **Step 5: Commit**
      `git commit -m "perf(cache): drop touch-on-hit and rebuildable fsync; trigger bounded prune after Put"`

### Task 0.5.3: `crafttool cache` + `doctor` dùng chung Maintain; đo thực tế

**Files:**

- Modify: `compiler/cmd/fccache/main.go`, `tools/internal/crafttool/crafttool.go`, `.agents/memory/EVIDENCE.md`

**Interfaces:**

- `fccache maintain [--root DIR] [--max-bytes N] [--max-age D]` gọi `Store.Maintain`; `cache stats` báo tổng gộp + legacy bytes.

- [ ] **Step 1: Test đỏ** `TestCacheMaintainCommand` trong `tools/internal/crafttool`.
- [ ] **Step 2: Chạy FAIL** → **Step 3: Implement** → **Step 4: `crafttool verify` + chạy `fccache maintain` trên `cache.root` thật, ghi số trước/sau vào EVIDENCE.md** → **Step 5: Commit**.

## Gate cuối Phase

- `crafttool verify` OK; `go test ./compiler/... -count=1 -race` OK.
- `cache.root` thực tế: từ **1.8 GB / 23.774 file** xuống ≤ 1 GiB, không còn `bundles/` hay `l1/` legacy, telemetry/shadow có rotate.
- Bench hermetic & pinned không regress >5% so E-052.
