# compiler

Go module `craftland/compiler` — trái tim của toolchain: compiler FCG tất định, dialect descriptor, parser/index, symbolic HIR, allocator, emit, validator độc lập và cache engine (L1/L2/L3).

- **Trạng thái:** R1 hoàn thành (compiler core + contract + dialect; gate T1 + parity fixture pass, `E-003`). Tiếp theo: R2.
- **Stack:** Go 1.27.5, stdlib-only.
- **Boundary:** chỉ import stdlib + package nội bộ `craftland/compiler/...`; không biết argv/env Studio; không chứa JS; không gọi compiler stock lúc runtime.

## Layout hiện tại

```text
compiler/
├─ cmd/fcbackend/            # CLI backend: snapshot → compile → validate → output/proof
├─ testdata/
│  ├─ fixtures/{mini,invalid,enums}/Assets/*.{fcg,fcc}
│  └─ golden/mini-synthetic.json
└─ internal/
   ├─ contract/              # PreparedInputs, BundleIdentity, VerifiedBundle, Backend, proof
   ├─ dialect/               # descriptor OB56/1.14.0, profiles.json + ImplicitEnumValues
   ├─ compwire/              # codec wire duy nhất + fuzz/roundtrip tests
   ├─ snapshot/              # đọc/chuẩn hóa input, hash, verify drift
   ├─ generation/            # toolchain/registry/EditorGen bindings + hash helpers
   ├─ pathutil/              # path/hash tiện ích nội bộ
   ├─ compiler/              # parser/{grammar,antlr,lexer,gen}, index, bind/HIR, alloc, emit, manifest, api
   └─ validate/              # validator độc lập (không import compiler/emit)
```

## Nguyên tắc

- Tất định: sort trước khi hash/ghi; worker count không đổi output.
- SymbolRef trước ID; allocator là nơi duy nhất cấp ID/slot.
- Dialect là dữ liệu; không `exec` stock khi chạy production.
- Validator không dùng chung code emit.
- Cache L1/L2 chỉ chứa dữ liệu trước ID; L3 exact bundle key đầy đủ + verify.

## Kiểm tra

```powershell
go run ./tools/cmd/crafttool verify
go test ./compiler/... ./tools/...
go test ./compiler/internal/compwire -run=^$ -fuzz=FuzzCompwire -fuzztime=30s
go test ./compiler/internal/compiler -run=^$ -fuzz=FuzzLexerParser -fuzztime=30s
go test ./compiler/internal/snapshot -run=^$ -fuzz=FuzzEditorGenSymbolFingerprint -fuzztime=30s
```

Chi tiết: [`.agents/plan/MASTER-PLAN.md`](../.agents/plan/MASTER-PLAN.md) mục 4–5; gate R1: [`PHASE-1-COMPILER-CORE.md`](../.agents/plan/PHASE-1-COMPILER-CORE.md).
