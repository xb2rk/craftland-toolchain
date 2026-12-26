# Phase 1.2 — Hardening Phase 1 & 2 (PLANNED, CHƯA THỰC THI)

> **Trạng thái: PLANNED — chưa đụng code.** Đây là backlog P0/P1 từ deep audit Phase 1–2 (`.agents/memory/EVIDENCE.md` E-056), phải xong **trước Phase 4** vì bind/emit sẽ phụ thuộc vào contract/dialect/source/toolchain.

**Goal:** Đóng các lỗ thiết kế phát hiện khi audit, đưa mọi package Phase 1–2 lên coverage ≥95% và khớp nguyên tắc cache hygiene của V1.

**Architecture:** Giữ nguyên contract typed + single-read; tách semantic digest khỏi raw fingerprint; build indexed lookup trong `Generation`; config thuần không IO.

**Tech Stack:** Go 1.27.5 stdlib-only, `compiler-v2/`.

**Spec:** `AGENTS.md`, `docs/ARCHITECTURE.md`, `docs/CONTRACTS.md`, `docs/cache-handoff-2026-12-23.md` (semantic EditorGen digest), `.agents/memory/EVIDENCE.md` E-055/E-056.

## Global Constraints

- Không thay external contract đã chốt (`docs/CONTRACTS.md`); mọi thay đổi là nội bộ `compiler-v2`, không shim.
- Mỗi task: test đỏ → implement → `go test -cover` ≥95% package → commit revert được.
- Không thêm REA/Oracle; dùng evidence V1 đã có.

## Tasks (theo thứ tự, chưa bắt đầu)

### 1.2.1 — `Config` thuần + `CachePolicy` trong Config

- Bỏ `os.Stat` khỏi `config.Validate()` (chuyển kiểm tồn tại sang adapter/`toolchain.Load`); `Validate()` không mutate (trả `ValidatedConfig` hoặc idempotent).
- Thêm `CachePolicy` vào `config.Config` theo D-057 để Phase 6 không phải nhồi field muộn.
- Gate: `config` coverage ≥95%; archguard chặn `os.Stat` trong core.

### 1.2.2 — `dialect` O(1) lookup + `SchemaSet` + fail-closed đầy đủ

- Xây `Lookup` (map keyed by typed ID/name, build một lần lúc load, bất biến) trong `Generation`, thay slice scan ở hot path.
- Thay `WireCodec{Schema: WireSchemas[0].ID}` bằng `SchemaSet` theo `SchemaKind` typed (assembly/graph/manifest); xóa placeholder trong cùng increment.
- `Descriptor.Validate()` kiểm `ImplicitEnumsSha` khác rỗng + mọi pin hex hợp lệ.
- Ghi ADR đổi `Libraries` pin (`a9cb8c43…` canonical path+digest+size vs `d2074b18…` của V1) vào `DECISIONS.md`.
- Gate: `dialect` ≥95%, test reject descriptor thiếu implicit hash.

### 1.2.3 — `source` namespace + cap + hủy có chủ đích

- Key `byPath` bằng `SourceKey{Kind, Path}` thay chỉ path (tránh Assets/EditorGen trùng tên âm thầm).
- Giới hạn kích thước/file và tổng bytes (theo `maxFileSize` V1); cancel worker sớm khi một job lỗi.
- Ghi rõ lý do filter `.fcg/.fcc/.fcgt` + `EditorGenSymbol.json` vào `docs/ARCHITECTURE.md` (có evidence từ V1/corpus).
- Gate: `source` ≥95%, test trùng tên hai namespace, test vượt cap.

### 1.2.4 — Semantic EditorGen digest (P0, chống hồi quy cache V1)

- Tách `Generation.SemanticDigest` thành hai phần: toolchain pins + **EditorGen semantic digest** (từ parsed EditorGen, loại bỏ ID volatile/no-op regen) thay `Sources.Fingerprint()` raw.
- Đối chiếu với `EditorSnapshot.SemanticDigest()` của V1 (`docs/cache-handoff-2026-12-23.md`, `91e0522`) bằng fixture EditorGen drift.
- Gate: test no-op regen thì semantic digest không đổi, đổi semantic field thì đổi; `toolchain` ≥95%.

### 1.2.5 — `contract` & `resolve` chặt hơn

- `contract`: domain/version tag trong `ComputeIdentity`; canonicalize `Proof.Files` trước khi so; `WireMessage.Canonical()` từ chối trùng `FieldNo`; bounds cho `ListVal`.
- `resolve`: phát hiện import cycle (đối chiếu `_TopologicalSort` V1); dùng `NameID` interner trong `SymbolKey` hoặc xóa field chết.
- Gate: `contract`, `diag`, `resolve` ≥95%; archguard dùng `go/ast` thay regex để bắt `os.Stat` và `map[string]` trong core.

## Gate cuối Phase 1.2

`go test ./compiler-v2/... -count=1 -cover -race` với **mọi package ≥95%**; `crafttool verify` + `doctor` OK; ADR pin + DEBT-008..011 cập nhật; **không bắt đầu Phase 3.2 cho tới khi xong 1.2.4**.
