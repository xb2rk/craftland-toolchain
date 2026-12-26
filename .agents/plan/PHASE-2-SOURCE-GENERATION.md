# Phase 2 — Single-Read Source & Generation

> **For agentic workers:** REQUIRED SUB-SKILL: `core-rewrite-guard`. Xây trong `compiler-v2/`, không copy từ V1 hay `archived/compiler2-2026-12`.

**Goal:** Mọi byte đầu vào được đọc đúng một lần, đóng băng thành `Generation` bất biến; mọi stage sau không đụng đĩa. Đây là invariant kiến trúc, không phải tối ưu cuối.

**Architecture:** `source.Manager` là IO biên cho `Assets` + `EditorGen` (fan-out bounded theo worker, merge sort-path, case-fold lookup); `toolchain.Load` stream hash exe, đọc mỗi `.fcc` một lần, đọc mirror + meta + EditorGen từ Manager, đối chiếu pin của `dialect.Descriptor`, rồi trả `Generation`.

**Tech Stack:** Go 1.27.5 stdlib-only.

**Spec:** `docs/ARCHITECTURE.md` §2, `.agents/memory/EVIDENCE.md` E-052 (baseline 81.4 ms / 61.9 MB / 456k allocs), `docs/REFERENCE-INDEX.json`.

## Global Constraints

- Chỉ `source` và `toolchain` được phép đọc đĩa; archguard khóa điều này.
- `toolchain` không mở lại file EditorGen từ đĩa — mọi byte EditorGen đi qua `source.Manager`.
- Descriptor pin lệch → fail-closed, không fallback.
- Output không phụ thuộc worker count (merge sorted); mọi lần đọc/file đếm được qua `fileOpener` seam.

## Review Focus

1. EditorGen đọc 2 lần (Qua Manager + toolchain tự mở) → test đếm opens.
2. Windows case-fold / trùng basename → test lookup.
3. File đổi nội dung nhưng cùng size+mtime → fingerprint phải đổi (đọc bytes, không tin stat).
4. Toolchain pin drift 1.14.0 vs 1.14.1 → fail-closed rõ ràng.

---

### Task 2.1: `source.Manager` (single-read, case-fold, fingerprint)

**Files:** Create `compiler-v2/source/{doc.go,manager.go,manager_test.go}`.

**Interfaces:**

- Produces: `type SourceKind uint8` (`KindAsset`, `KindEditorGen`), `type File struct { Path string; Kind SourceKind; Bytes []byte; Digest contract.Hash256 }`, `type Options struct { AssetsDir, EditorGenDir string; Workers int }`, `func Load(ctx context.Context, opts Options) (*Manager, error)`, `func (*Manager) Get(path string) (File, bool)`, `func (*Manager) Files() []File`, `func (*Manager) Fingerprint() contract.Hash256`.

- [ ] **Step 1: Test đỏ** `TestManagerReadsEachFileOnce`, `TestManagerCaseFoldLookup`, `TestManagerFingerprintChangesOnSameSizeMtime`, `TestManagerWorkersProduceSameOrder`.
- [ ] **Step 2: FAIL** → **Step 3: Implement** → **Step 4: `go test ./compiler-v2/source -count=1 -race`** → **Step 5: Commit**.

### Task 2.2: `toolchain.Load` → `Generation`

**Files:** Create `compiler-v2/toolchain/{doc.go,generation.go,load.go,load_test.go,benchmark_test.go}`; update `compiler-v2/config/archguard_test.go` (cho phép `os.ReadFile` chỉ ở `source`/`toolchain`, thêm DAG edges).

**Interfaces:**

- Consumes: `config.Config`, `dialect.Descriptor`, `source.Manager`.
- Produces: `type Generation struct { Desc dialect.Descriptor; Pins dialect.ToolchainPins; Sources *source.Manager; Libraries []source.File; Mirror []byte; MetaTypeMapDigest contract.Hash256; DescriptorHash contract.Hash256; Codec WireCodec; SemanticDigest contract.Hash256 }`, `func Load(ctx context.Context, cfg config.Config, sources *source.Manager) (*Generation, error)`.

- [ ] **Step 1: Test đỏ** `TestHarvestOpensEachLibraryOnce`, `TestGenerationPinnedBytesAfterDiskMutation`, `TestLoadFailsOnCompilerPinDrift`, `TestArchGuardIOBoundary`.
- [ ] **Step 2: FAIL** → **Step 3: Implement** → **Step 4: Gate tests + benchmark** → **Step 5: Commit**.

## Gate cuối Phase

- `go test ./compiler-v2/... -count=1 -race`, `crafttool verify`, `crafttool doctor` OK.
- Benchmark `BenchmarkLoadPinnedToolchainCold` so với E-052 (`81.4 ms / 61.9 MB / 456k allocs`): mục tiêu ≥50% giảm (≤40.7 ms, ≤31 MB, ≤228k allocs); mọi số ghi vào `.agents/memory/EVIDENCE.md`.
