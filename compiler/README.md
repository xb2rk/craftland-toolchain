# compiler

Go module `craftland/compiler` — trái tim của toolchain: compiler FCG tất định, dialect descriptor, parser/index, symbolic HIR, allocator, emit, validator độc lập và cache engine (L1/L2/L3).

- **Trạng thái:** R0 skeleton (`internal/contract/doc.go`), R1 bắt đầu hiện thực.
- **Stack:** Go 1.27.5, stdlib-only.
- **Boundary:** chỉ import stdlib + package nội bộ `craftland/compiler/...`; không biết argv/env Studio; không chứa JS; không gọi compiler stock lúc runtime.

## Layout dự kiến

```text
compiler/
├─ cmd/fcbackend/            # backend CLI nếu tách process ở R2
└─ internal/
   ├─ contract/              # PreparedInputs, BundleIdentity, VerifiedBundle, Backend
   ├─ dialect/               # descriptor, implicit enum, platform rules, features
   ├─ compwire/              # codec wire duy nhất
   ├─ snapshot/              # đọc/chuẩn hóa input, hash, manifest
   ├─ compiler/{lexer,parser,index,bind,ir,alloc,emit,bundle,validate}/
   ├─ cache/                 # coordinator/key/stage/archive/proof/prune
   └─ testdata/              # fixture nhỏ + golden canonical
```

## Nguyên tắc

- Tất định: sort trước khi hash/ghi; worker count không đổi output.
- SymbolRef trước ID; allocator là nơi duy nhất cấp ID/slot.
- Dialect là dữ liệu; không `exec` stock khi chạy production.
- Validator không dùng chung code emit.
- Cache L1/L2 chỉ chứa dữ liệu trước ID; L3 exact bundle key đầy đủ + verify.

## Kiểm tra

```powershell
go vet ./...
go test ./...
go test -fuzz=FuzzWire -fuzztime=30s ./...   # khi có target
```

Chi tiết: [`.agents/plan/MASTER-PLAN.md`](../.agents/plan/MASTER-PLAN.md) mục 4–5; gate R1: [`PHASE-1-COMPILER-CORE.md`](../.agents/plan/PHASE-1-COMPILER-CORE.md).
