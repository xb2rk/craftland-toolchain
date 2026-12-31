# Phase 1 — `compiler-v2` Typed Foundation

> **For agentic workers:** REQUIRED SUB-SKILL: `core-rewrite-guard`. Xây từ nền trắng trong `compiler-v2/`; **không copy code từ `archived/compiler2-2026-12`**.

**Goal:** Dựng module `craftland/compiler-v2` với hợp đồng typed, descriptor data-driven, config bất biến, diagnostic có span và archguard khóa DAG ngay từ package đầu tiên.

**Architecture:** `contract/config/diag/dialect` là leaf stdlib-only; `Generation` mang mọi tri thức đời compiler dưới dạng data pin hash; không `map[string][]any`, không env trong core, không IO trong pure stage.

**Tech Stack:** Go 1.27.5 stdlib-only, `go.work` 3 module.

**Spec:** `MASTER-PLAN-V2.md` §Hợp đồng typed, `docs/ARCHITECTURE.md`, `.agents/REFERENCES.md`.

## Global Constraints

- Package doc + doc exported symbol bắt buộc; comment chỉ why/invariant.
- Mọi môi trường/flag chỉ đọc ở `cmd/`/adapter, đi vào `Config` bất biến sau `Validate()`.
- Descriptor thiếu opcode/pin/schema → fail-closed error có mã, không mặc định lặng lẽ.
- Archguard chạy ở mọi task, chỉ siết (không nới) mà không sửa plan trước.

## Review Focus

1. Identity domain separation: đổi từng field → key đổi; cùng input → cùng key.
2. Descriptor drift: hash pin lệch → fail-closed, không fallback sang Go const.
3. `map[string][]any` tái xuất hiện ở boundary mới → archguard bắt.
4. `go.work` thêm module làm `crafttool verify` đỏ ở CI (`go-version-file: compiler/go.mod`) → cập nhật verify/CI trong cùng increment.

---

### Task 1.1: Module scaffold + `config` + archguard

**Files:**

- Create: `compiler-v2/go.mod`, `compiler-v2/config/config.go`, `compiler-v2/config/config_test.go`, `compiler-v2/config/archguard_test.go`
- Modify: `go.work`, `tools/internal/crafttool/verify.go` (nếu verify chỉ chạy `compiler` + `tools`), `.github/workflows/verify.yml`

**Interfaces:**

- Produces: `type Config struct { ToolchainDir, CompilerPath, AssetsDir, EditorGenDir, CacheRoot, DialectID string; Workers int; Debug, Optimize bool }`, `func (c Config) ApplyDefaults()`, `func (c Config) Validate() error`, `func DefaultWorkers() int`.

- [ ] **Step 1: Test đỏ**: `TestConfigRejectsMissingToolchainDir`, `TestConfigValidateSetsWorkers`, `TestArchGuardNoAmbientEnvInCore`, `TestArchGuardNoStringlyMaps`.
- [ ] **Step 2: Chạy FAIL**
- [ ] **Step 3: Implement** scaffold + config + guard (guard quét AST/import + regex cấm `map[string][]any`, `os.Getenv`, `os.ReadFile` trong core).
- [ ] **Step 4: `go test ./compiler-v2/... -count=1 && go run ./tools/cmd/crafttool verify`**
- [ ] **Step 5: Commit** `feat(compiler-v2): typed config and architecture guards`

### Task 1.2: `contract` — identity, proof, Diagnostic, WireMessage, Bundle

**Files:**

- Create: `compiler-v2/contract/{doc.go,identity.go,proof.go,diagnostic.go,wire.go,bundle.go}` + `_test.go` tương ứng

**Interfaces:**

- Produces: các kiểu trong `MASTER-PLAN-V2.md` §Hợp đồng typed (`FileID`, `SymbolID`, `CarrierID`, `Opcode`, `FieldNo`, `Phase`, `DiagCode`, `Span`, `Diagnostic`, `FieldValue` sealed, `Field`, `WireMessage`, `Artifact`, `Bundle`, `Identity`, `Proof`), `func ComputeIdentity(...) Identity`, `func VerifyProof(Proof, []Artifact) error`.

- [ ] **Step 1: Test đỏ**: `TestIdentityDeterministicAndDomainSeparated`, `TestIdentityChangesWhenAnyFieldChanges`, `TestWireMessageFieldOrderStable`, `TestDiagnosticHasTypedCodeAndSpan`, `TestVerifyProofRejectsMutatedArtifact`.
- [ ] **Step 2: Chạy FAIL**
- [ ] **Step 3: Implement** canonical binary encoding (length-prefixed, domain-separated), sealed `FieldValue` với concrete typed variants.
- [ ] **Step 4: `go test ./compiler-v2/contract -count=1 -race`; fuzz identity encoding 30s**
- [ ] **Step 5: Commit** `feat(compiler-v2): typed contract, identity and sealed wire values`

### Task 1.3: `diag` + `dialect` descriptor v2 + data pin

**Files:**

- Create: `compiler-v2/diag/{diag.go,collector.go}`, `compiler-v2/dialect/{descriptor.go,validate.go,doc.go}`, `compiler-v2/dialect/data/profiles.json`, `compiler-v2/dialect/data/implicit_enums.json` (tách provenance, không lẫn data sinh tự động)
- Test: `diag/*_test.go`, `dialect/*_test.go`

**Interfaces:**

- Produces: `type Collector struct{}` với `Add(Diagnostic)`, `Sorted() []Diagnostic`; `type Descriptor struct{...}`, `func LoadDescriptor(raw []byte, implicit []byte) (Descriptor, error)`, `func (d Descriptor) Validate() error`.

- [ ] **Step 1: Test đỏ**: `TestCollectorDedupByCodeSpan`, `TestDescriptorRejectsMissingOpcodePin`, `TestDescriptorRejectsCarrierPinDrift`, `TestDescriptorHashStable`.
- [ ] **Step 2: Chạy FAIL**
- [ ] **Step 3: Implement**; nguồn data pin lấy từ `compiler.release.1140` (`BuiltinSymbol.json` + 48 `.fcc`) theo `docs/OB56-COMPILER-REWRITE-SPEC.md`, **không copy code Go của V1 hay `compiler2`**.
- [ ] **Step 4: `go test ./compiler-v2/... -count=1 && go run ./tools/cmd/crafttool verify`**
- [ ] **Step 5: Commit** `feat(compiler-v2): structured diagnostics and hash-pinned descriptor`

### Task 1.4: `docs/ARCHITECTURE.md` + `docs/CONTRACTS.md` (WHY/HOW)

**Files:** Create `docs/ARCHITECTURE.md`, `docs/CONTRACTS.md`; update `docs/README.md`.

- [ ] **Step 1: Viết** sơ đồ DAG, phase pipeline, bất biến, lý do typed union thay `map[string][]any`, lý do identity domain-separated, extension playbook sơ bộ.
- [ ] **Step 2: Kiểm** `npm run format:check`; mọi path trong docs khớp `docs/REFERENCE-INDEX.json`.
- [ ] **Step 3: Commit** `docs(compiler-v2): architecture and contract WHY/HOW`

## Gate cuối Phase 1

`go test ./compiler-v2/... -count=1` PASS; `crafttool verify` OK; archguard bắt được violation mẫu (test có chủ đích); không có `map[string][]any` hay `os.Getenv` trong core.
