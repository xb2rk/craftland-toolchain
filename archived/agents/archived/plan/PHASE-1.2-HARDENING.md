# Phase 1.2 — Hardening Phase 1 & 2 (PLANNED, CHƯA THỰC THI)

> **Trạng thái: DONE (2026-12-26, E-057, D-061, D-062).** Đây là backlog P0/P1 từ deep audit Phase 1–2 (`.agents/memory/EVIDENCE.md` E-056), xong trước Phase 3.2/4.

**Goal:** Đóng các lỗ thiết kế phát hiện khi audit và khớp nguyên tắc cache hygiene của V1.

> **Điều chỉnh gate (theo yêu cầu chủ repo, 2026-12-26):** **không ép coverage ≥95% theo package**. Thay vào đó test phải có **core + edge case chất lượng**, đặc biệt các case người dùng dễ làm/phá và dễ gây **false positive** (accept sai, key trùng/không đổi, validate chặn sai, cache miss giả, trùng tên namespace, input rỗng/lạ, thứ tự map, tamper dữ liệu). Mọi test phải có intent rõ (tên hành vi + nhận xét ngắn về invariant/risk), không test để đạt con số.

**Architecture:** Giữ nguyên contract typed + single-read; tách semantic digest khỏi raw fingerprint; build indexed lookup trong `Generation`; config thuần không IO.

**Tech Stack:** Go 1.27.5 stdlib-only, `compiler-v2/`.

**Spec:** `AGENTS.md`, `docs/ARCHITECTURE.md`, `docs/CONTRACTS.md`, `docs/cache-handoff-2026-12-23.md` (semantic EditorGen digest), `.agents/memory/EVIDENCE.md` E-055/E-056.

## Global Constraints

- Không thay external contract đã chốt (`docs/CONTRACTS.md`); mọi thay đổi là nội bộ `compiler-v2`, không shim.
- Mỗi task: test đỏ (core + edge + false-positive) → implement → `go test -race` → commit revert được.
- Không thêm REA/Oracle; dùng evidence V1 đã có.

## Tasks (theo thứ tự, chưa bắt đầu)

### 1.2.1 — `Config` thuần + `CachePolicy` trong Config

- Bỏ `os.Stat` khỏi `config.Validate()` (chuyển kiểm tồn tại sang adapter/`toolchain.Load`); `Validate()` không mutate (trả `ValidatedConfig` hoặc idempotent).
- Thêm `CachePolicy` vào `config.Config` theo D-057 để Phase 6 không phải nhồi field muộn.
- Gate: test core+edge cho defaults/env-free/idempotent; archguard chặn `os.Stat` trong core.

### 1.2.2 — `dialect` O(1) lookup + `SchemaSet` + fail-closed đầy đủ

- Xây `Lookup` (map keyed by typed ID/name, build một lần lúc load, bất biến) trong `Generation`, thay slice scan ở hot path.
- Thay `WireCodec{Schema: WireSchemas[0].ID}` bằng `SchemaSet` theo `SchemaKind` typed (assembly/graph/manifest); xóa placeholder trong cùng increment.
- `Descriptor.Validate()` kiểm `ImplicitEnumsSha` khác rỗng + mọi pin hex hợp lệ.
- Ghi ADR đổi `Libraries` pin (`a9cb8c43…` canonical path+digest+size vs `d2074b18…` của V1) vào `DECISIONS.md`.
- Gate: test reject descriptor thiếu implicit hash, trùng carrier/schema, lookup O(1) đúng pin.

### 1.2.3 — `source` namespace + cap + hủy có chủ đích

- Key `byPath` bằng `SourceKey{Kind, Path}` thay chỉ path (tránh Assets/EditorGen trùng tên âm thầm).
- Giới hạn kích thước/file và tổng bytes (theo `maxFileSize` V1); cancel worker sớm khi một job lỗi.
- Ghi rõ lý do filter `.fcg/.fcc/.fcgt` + `EditorGenSymbol.json` vào `docs/ARCHITECTURE.md` (có evidence từ V1/corpus).
- Gate: test trùng tên hai namespace, test vượt cap, test file lạ/BOM/case-fold.

### 1.2.4 — Semantic EditorGen digest (P0, chống hồi quy cache V1)

- Tách `Generation.SemanticDigest` thành hai phần: toolchain pins + **EditorGen semantic digest** (từ parsed EditorGen, loại bỏ ID volatile/no-op regen) thay `Sources.Fingerprint()` raw.
- Đối chiếu với `EditorSnapshot.SemanticDigest()` của V1 (`docs/cache-handoff-2026-12-23.md`, `91e0522`) bằng fixture EditorGen drift.
- Gate: test no-op regen thì semantic digest không đổi, đổi semantic field thì đổi; test pin drift / thiếu file / EditorGen mất trên đĩa.

### 1.2.5 — `contract` & `resolve` chặt hơn

- `contract`: domain/version tag trong `ComputeIdentity`; canonicalize `Proof.Files` trước khi so; `WireMessage.Canonical()` từ chối trùng `FieldNo`; bounds cho `ListVal`.
- `resolve`: phát hiện import cycle (đối chiếu `_TopologicalSort` V1); dùng `NameID` interner trong `SymbolKey` hoặc xóa field chết.
- Gate: test tamper identity/proof, duplicate wire field, import cycle, self-import, duplicate symbol; archguard siết chặn `os.Stat` và `map[string]` trái phép trong core.

## Gate cuối Phase 1.2

`go test ./compiler-v2/... -count=1 -race` xanh với core+edge+false-positive tests; `crafttool verify` + `doctor` OK; ADR pin + DEBT-008..011 cập nhật; **không bắt đầu Phase 3.2 cho tới khi xong 1.2.4**.
