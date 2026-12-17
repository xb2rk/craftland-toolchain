# Phase R1 — Compiler Core + Contract + Dialect

- **Trạng thái:** Done (đạt toàn bộ gate R1; bằng chứng `E-003`)
- **Phụ thuộc:** R0 xanh
- **Mục tiêu:** một vertical slice compiler chạy end-to-end từ `PreparedInputs` nhỏ → `VerifiedBundle`, tất định, có validator độc lập và parity canonical với stock trên fixture mini. Chưa cần cache bền vững hay wrapper thật.

## Phạm vi công việc

1. **Contract & snapshot**
   - Hiện thực `PreparedInputs`, `BundleIdentity`, `VerifiedBundle`, `CompilerBackend` trong `compiler/internal/contract`.
   - Hàm hash canonical (sort key, không map order); test field nào vào identity.
   - Snapshot loader từ thư mục project mini + manifest; normalize path.
2. **Dialect & compwire**
   - `dialect`: descriptor OB56/1.14.0 tối thiểu; load/validate; implicit enum table cho fixture; fail-closed descriptor thiếu.
   - `compwire`: một codec duy nhất + test roundtrip/fuzz; không tạo wire thứ hai trong `lab`/package khác.
3. **Parser/index**
   - Đưa/tái cấu trúc lexer + generated parser (từ lab hoặc regenerate) vào `compiler/internal/compiler/{lexer,parser}` với grammar version.
   - `index`: declaration index sort hoàn toàn; test import/decorator/alias.
4. **Bind/IR symbolic**
   - `bind` resolve symbol thành `SymbolRef` (module + declaration + vị trí), chưa cấp ID số.
   - `ir`: typed HIR đủ cho fixture mini (type/graph/assembly/event/property/enum/tuple...).
5. **Allocator tất định**
   - `alloc`: thứ tự toàn cục cố định cho TypeID/PropID/EventID/GraphID + SlotPlan; test map order independence.
6. **Emit + bundle**
   - `emit`: sinh output canonical cho fixture mini (assembly/graph/manifest/wire).
   - `bundle`: đóng gói `VerifiedBundle` + binding evidence + digest.
7. **Validator độc lập**
   - `validate`: đọc lại output/manifest/binding, không import emit; negative controls: owner/PropID, event edge, type/signature, proof/identity.
8. **Differential harness khung + T1**
   - `lab/oracle` hoặc `tools` subcommand khung để chạy stock vs emitter trên fixture; fixture nhỏ + golden canonical.
   - `go test`/fuzz targets: lexer/parser, compwire, snapshot; determinism 1/2/4 worker (khi bật parallel).

## Gate R1

- [x] `crafttool verify` xanh (T1).
- [x] 1 project mini compile end-to-end → `VerifiedBundle` hợp lệ (`TestCompileMiniEndToEnd`, `TestGoldenMiniSynthetic`).
- [x] Canonical parity với stock trên toàn bộ fixture mini (`TestParityMiniWithStock`) và fixture implicit enum (`TestParityImplicitEnumsWithStock`).
- [x] Reject parity trên fixture lỗi (`TestRejectParityInvalidWithStock`); validator độc lập fail các negative control (`TestNegativeControls`: proof/identity/file/owner-PropID/event/return type/graph link/unknown wire/missing graph).
- [x] Test chứng minh emitter/compiler không spawn stock lúc runtime (`TestNoStockSpawnInProductionSources`); implicit enum lấy từ bảng offline trong `compiler/internal/dialect/profiles.json`, fail-closed khi thiếu (`TestMissingImplicitEnumFailsClosed`).
- [x] 1/2/4 worker ra output byte-identical (`TestCompileDeterministicAcrossWorkers`); parse song song theo file, merge theo thứ tự chuẩn; race detector pass.
- [x] Không thêm Go dependency ngoài stdlib; không có wire/profile trùng (`TestRepoGuardsStdlibAndSingleCodec`).

## Kết quả hiện thực

- **Contract & snapshot:** `contract.PreparedInputs`, `BundleIdentity`, `VerifiedBundle`, `CompilerBackend`, `Proof`/verify canonical; `snapshot.Load`/`VerifyWithContext` hash source/EditorGen/toolchain, fail-closed khi snapshot drift.
- **Dialect:** descriptor OB56/1.14.0 data-driven trong `compiler/internal/dialect/profiles.json`; bảng `ImplicitEnumValues` capture offline cho `VFXType.FrozenGrenade`/`VFXType.Thunder` (storage EffectID=380), không exec stock runtime.
- **Parser/index:** grammar `cc12-antlr4.9.3` vendored trong `compiler/internal/compiler/parser`; bỏ package-global `tokPos`, hỗ trợ parse song song 1/2/4 worker.
- **Bind/IR/allocator:** `SymbolRef`/declaration index trước ID; thứ tự cấp ID cố định, không phụ thuộc map order; mọi giới hạn `BundleIdentity` loại trừ path tuyệt đối/worker/timing.
- **Emit/bundle:** `compiler/internal/compiler/api.go` compile end-to-end ra output tree + manifest + proof; CLI `compiler/cmd/fcbackend`; golden `compiler/testdata/golden/mini-synthetic.json`.
- **Validator độc lập:** `compiler/internal/validate` chỉ import `compwire`/`contract`/`generation`; kiểm identity/proof/file digest, owner/PropID, event, return type, graph link, wire field lạ, graph blob thiếu.
- **Fixtures:** `compiler/testdata/fixtures/{mini,invalid,enums}`; test T1 và parity T2 chạy bằng stock OB56 + EditorGen PVZ thật.
- **Fuzz smoke:** `FuzzCompwire`, `FuzzLexerParser`, `FuzzEditorGenSymbolFingerprint` pass; seed corpus chạy trong `go test`.

## Không làm trong R1

- Cache bền vững/coordinator (R2).
- Wrapper process thật (R2).
- Cutover/Studio (R3).
- ASAR/loader (Track B).
