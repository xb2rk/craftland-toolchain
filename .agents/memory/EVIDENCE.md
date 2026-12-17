# Evidence Log

- **Ngày mở:** 2026-12-17
- **Quy tắc:** append-only; mỗi mục gồm ngày, mục tiêu, môi trường/SHA, lệnh, kết quả/tóm tắt, kết luận, fixture/ADR liên quan. Log/artifact lớn lưu ngoài Git ở `evidence/` và chỉ trích đường dẫn.

## E-001 — Bootstrap repo mới

- **Ngày:** 2026-12-17
- **Môi trường:** Windows; Go 1.27.5; Node 24.22.3; npm 12.0.2; Git 2.52.0.
- **Lệnh:** `npm install --no-audit --no-fund`; `go run ./tools/cmd/crafttool bootstrap|doctor|verify`.
- **Kết quả (2026-12-17):**
  - `npm install`: thêm 1 package (prettier 3.10.3), lockfile `package-lock.json` đã tạo.
  - `bootstrap`: OK, Go workspace modules `compiler, tools`.
  - `verify`: OK — gofmt sạch; `go vet ./...` + `go test ./...` cho `compiler` (`internal/contract`, no test files) và `tools` (`internal/crafttool` test PASS ~0.8s); prettier check all matched.
  - `doctor`: OK — Go 1.27.5, Node v24.22.3, npm 12.0.2, git 2.52.0, đủ file bắt buộc.
- **Kết luận:** repo bootstrap sẵn sàng cho R1; `crafttool verify` là gate T1 ban đầu. Log chi tiết nằm trong phiên làm việc, không cần lưu ngoài Git.

## E-002 — Tham chiếu oracle stock OB56 (từ repo cũ)

- **Ngày:** 2026-12-17 (kế thừa phân tích repo cũ)
- **Oracle:** `fccompile_external_OB56.exe`, SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c`, version 1.14.0, Go 1.21.13, PE x86-64, `trimpath=true`.
- **Evidence cũ:** REA `inspect_go_binary` `ev_fafc9391d6f127812bb8a48934f326a785dd5decd072cb56adc42c42e0ae2876`; `inspect_pe_imports` `ev_f973473452a0309a2b1de76debd4ee0528a32922c82a868cc885ec1f2ad982f6`; pclntab 24.754 function.
- **Kết luận:** binary đơn luồng, không có flag parallel/incremental/cache; wrapper cũ phải bù trừ bằng merge/remap; emitter mới cần tự sở hữu parallelism/incremental/cache.
- **Ghi chú REA:** Ghidra 12.1.4 startup lần đầu chậm/timeout; lần sau ưu tiên static REA + pclntab + JS oracle trước, tăng startup timeout khi cần decompile.

## E-003 — R1 compiler core: implicit enum offline + cổng kiểm chứng

- **Ngày:** 2026-12-17
- **Môi trường:** Windows; Go 1.27.5; Node 24.22.3; npm 12.0.2; Git 2.52.0. Oracle OB56 `fccompile_external_OB56.exe` SHA-256 `3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c` (1.14.0); libraries `d2074b18…`, mirror `655e0099…`; EditorGen PVZ thật (stable `stable:549f353e…`, volatile `generation:4f53cda1…`, seed 100017).
- **Mục tiêu:** đạt gate R1 — vertical slice compiler core, dialect implicit enum dữ liệu offline, validator độc lập, determinism và parity canonical với stock.
- **Thu thập enum offline:** chạy stock trên project tạm `ElementWitness.fcg` (`var witness0 VFXType = VFXType.FrozenGrenade`, `witness1 VFXType.Thunder`); giải mã Graph thấy operand string lần lượt `UGC_T_37_WZY_WS_VFX4`, `WS_VFX_THUNDER`, storage type ID `380` (EffectID). Ghi vào `compiler/internal/dialect/profiles.json` (`ImplicitEnumValues`) và fixture `compiler/testdata/fixtures/enums/Assets/Enums.fcg`; runtime emitter không spawn stock.
- **Lệnh:**
  - `go run ./tools/cmd/crafttool verify`
  - `go test ./compiler/internal/compiler -run 'TestCompileMiniEndToEnd|TestCompileDeterministicAcrossWorkers|TestGoldenMiniSynthetic|TestCompileImplicitEnumsFixture|TestMissingImplicitEnumFailsClosed|TestParityMiniWithStock|TestParityImplicitEnumsWithStock|TestRejectParityInvalidWithStock|TestNoStockSpawnInProductionSources|TestRepoGuardsStdlibAndSingleCodec' -count=1 -v`
  - `go test ./compiler/internal/validate -count=1 -v`
  - `go test -race ./compiler/internal/compiler -run TestCompileDeterministicAcrossWorkers -count=1`
  - fuzz smoke: `FuzzCompwire`, `FuzzLexerParser`, `FuzzEditorGenSymbolFingerprint` (`-fuzztime=2s`).
- **Kết quả (2026-12-17):**
  - `crafttool verify`: OK — gofmt sạch; `go vet` sạch; toàn bộ Go tests pass (`internal/compiler`, `compwire`, `contract`, `dialect`, `snapshot`, `validate`, `tools/crafttool`); prettier check pass.
  - `TestParityMiniWithStock`: pass — canonical assembly/graph, owner/PropID, dependency manifest rows khớp stock; `TestParityImplicitEnumsWithStock`: pass — `ElementEnumValueIDs["29"] = ["UGC_T_37_WZY_WS_VFX4","WS_VFX_THUNDER"]`, graph canonical parity; `TestRejectParityInvalidWithStock`: pass.
  - `TestCompileDeterministicAcrossWorkers`: 1/2/4/1 worker byte-identical; race detector pass.
  - Validator: positive pass; 9 negative controls (proof/identity/file/owner-PropID/event/return type/graph link/unknown wire/missing graph blob) đều bị reject; thêm 1 blob không tham chiếu bị reject.
  - Golden `compiler/testdata/golden/mini-synthetic.json` khớp; identity key `d3abdc70c4133b972dde2fb6b0ff156e9f3295c5cd712d51089131d74505605a`; proof totalBytes 2432.
  - Fuzz smoke pass: `FuzzCompwire` ~114k execs/2s, `FuzzEditorGenSymbolFingerprint` ~193k execs/2s, `FuzzLexerParser` 431 execs/2s; không panic/hang.
  - `TestMissingImplicitEnumFailsClosed` (`VFXType.Sphere` không có trong bảng) fail-closed với lỗi nêu rõ key, không spawn stock.
- **Kết luận:** R1 đạt toàn bộ gate phase; sẵn sàng commit và chuyển R2.
- **Fixture/test/ADR cập nhật:** `compiler/testdata/fixtures/enums/Assets/Enums.fcg`; `compiler/internal/dialect/profiles.json`; `compiler/testdata/golden/mini-synthetic.json`; tests R1; `E-002` (oracle); quyết định `D-006`.

## Mẫu ghi mới

```text
## E-xxx — <mục tiêu ngắn>
- Ngày:
- Binary/extension/SHA:
- Câu hỏi:
- Lệnh/probe:
- Kết quả (tóm tắt, log ở evidence/...):
- Kết luận:
- Fixture/test/ADR cập nhật:
```
