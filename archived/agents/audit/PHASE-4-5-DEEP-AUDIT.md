# Deep Audit + Benchmark — Phase 4 & 5 (2026-12-27)

> Phạm vi: mọi package `compiler-v2/` sau Phase 4 (`ir`, `builtin`, `policy`, `bind`, `lower`) và Phase 5 (`dialect` mở rộng, `wire`, `emit`, `validate`), cộng frontend E-063/E-064. Dừng trước Phase 6 theo yêu cầu.

## 1. Inventory & sạch nợ

| Nhóm                                              |                       Số dòng | Ghi chú                                                              |
| ------------------------------------------------- | ----------------------------: | -------------------------------------------------------------------- |
| Frontend (`ast, grammar, lexer, parser, resolve`) |                         4,721 | 382/382 + 124/124 rule, decorator/partial/abstract typed (E-064)     |
| Phase 4 (`ir, builtin, policy, bind, lower`)      |                         2,948 | typed IDs, pinned mirror, IDPolicy key-addressed, Facts tagged union |
| Phase 5 (`dialect, wire, emit, validate`)         |                         1,306 | 27 opcode, 12 carrier, 51 WireFields, ABI pins, TLV typed            |
| Nền (`config, contract, diag, source, toolchain`) |                         2,686 | Identity/Proof read-once, `Generation.Builtins`                      |
| **Tổng**                                          | **~11,661 dòng / 19 package** | 70+ `Test/Fuzz/Benchmark`                                            |

Grep nợ production: **0** `map[string][]any`, **0** `map[any]` làm khóa ngữ nghĩa, **0** `os.Getenv`/`os.ReadFile` ngoài `source`/`toolchain`, **0** `O_APPEND`, **0** `//----` banner, **0** `antlr` trong `go list -deps ./compiler-v2/...`. Archguard DAG xanh.

## 2. Benchmark (AMD Ryzen 7 8745H, Go 1.27.5, `count=1`)

| Benchmark                                       |                                                          Trước audit |                          Sau audit | Ghi chú                                                                 |
| ----------------------------------------------- | -------------------------------------------------------------------: | ---------------------------------: | ----------------------------------------------------------------------- |
| `BenchmarkParseRealProject` (324 PVZ / 5.39 MB) |                                 0.2235 s / 74.43 MB / 407,096 allocs |                         giữ nguyên | tốt hơn E-060 Option A 1.83 s / 137 MB / 1,006k                         |
| `BenchmarkLoadPinnedToolchainCold`              |                                    28.5 ms / 5.41 MB / 12,922 allocs |                         giữ nguyên | đã gồm `builtin.Parse` + checkPin mirror                                |
| `BenchmarkEmitGraph` (1 graph)                  |                                        109 µs / 55.2 KB / 538 allocs | **27.7 µs / 13.7 KB / 254 allocs** | `dialect.Lookup.FieldNo` O(1) thay `WireFields` sortedAlloc mỗi lần tra |
| `BenchmarkValidateGraph`                        |                                         11.2 µs / 6.7 KB / 59 allocs |   **10.3 µs / 6.7 KB / 59 allocs** | ổn định                                                                 |
| `BenchmarkFullPipeline` (emit+validate)         | 7.10 ms / 2.03 MB / 12,189 allocs _(sai: gồm setup mirror mỗi vòng)_ | **35.0 µs / 20.4 KB / 313 allocs** | tách setup ra `b.ResetTimer()`                                          |

`pprof -alloc_space` ban đầu chỉ 44% nằm ở `builtin.Parse` + `os.readFileContents` của harness → sau khi tách setup, `emit` giảm 75% thời gian / 75% bytes nhờ O(1) field lookup.

## 3. Findings đã sửa trong audit (có bằng chứng test/fuzz)

| ID  | Mức | Vấn đề                                                                    | Cách sửa                                               | Bằng chứng                                                                      |
| --- | --- | ------------------------------------------------------------------------- | ------------------------------------------------------ | ------------------------------------------------------------------------------- |
| A-1 | P1  | `bind` từ chối int literal gán vào field `int64` (false positive)         | `TypeInfo.LiteralInt` + widen sang mọi numeric carrier | `TestCoreEdgeAndFalsePositivePipeline` (`A int64 = 9223372036854775807`) PASS   |
| A-2 | P1  | `x++` bị kiểm tra carrier của `Value=nil` → false positive                | Nhánh riêng `AssignInc/Dec` chỉ kiểm target numeric    | cùng test PASS                                                                  |
| A-3 | P1  | `wire.Decode` chấp nhận **field number 0** (protobuf bắt đầu từ 1)        | fail-closed `f.No == 0`                                | `FuzzWireDecode` 30s / 2,460,626 execs PASS (trước đó tìm thấy lỗi `399a2041…`) |
| A-4 | P2  | `dialect.Lookup.WireFields` cấp slice sorted mỗi lần `emit` tra tên field | thêm `FieldNo` O(1) không cấp phát                     | bench `EmitGraph` 109 → 27.7 µs                                                 |
| A-5 | P2  | `BenchmarkFullPipeline` tính cả chi phí load mirror                       | `b.ResetTimer()` sau setup                             | bench 7.10 ms → 35.0 µs                                                         |

## 4. Còn lại / roadmap cải tiến (không patch vội)

| Mức | Hạng mục                                                                                                               | Vị trí                            | Đề xuất                                                                                       |
| --- | ---------------------------------------------------------------------------------------------------------------------- | --------------------------------- | --------------------------------------------------------------------------------------------- |
| P1  | `emit` chưa emit selector cho binary/unary/call args (VD `binarySpec` V1 `emit.go:501-549`, argBox packing `:713-727`) | `emit/emit.go:fillVarValue`       | Phần hoàn thiện byte-parity Phase 5/6; dùng `lookup.OpcodeByName` + `ABI`                     |
| P1  | Chưa có canonical byte-parity vs stock captured fixtures (`mini.stock.Lib.fcg.bin`)                                    | Phase 6 Session                   | Gate parity + REA explain-on-diff (Tầng 1 → IDA hẹp)                                          |
| P2  | `bind.TypeRequests` phát derived IDs nhưng `lower` chưa tiêu thụ hết cho generic call/return signature                 | `bind/types.go`, `lower/lower.go` | Nối `TypeRequest` → `ir.Func.ReturnType`/call target ở Phase 6                                |
| P2  | `wire.Encode` nhánh `ListVal` truyền `msg.Schema` cho item (đúng scalar lặp, chưa nested message list)                 | `wire/codec.go`                   | Ràng buộc schema nested khi cần (fail-closed)                                                 |
| P2  | `emit` chưa có `ScriptManifest.json` / `.fccb` assembly                                                                | Phase 6                           | Dùng `F-M4A-002`, `F-M4B-005`, `GraphID2Path` display path (không prefix `F-M4A-003` UNCLEAR) |
| P3  | `BlobStore` quota+rotation, `Session`, `cmd/`, `studiowrap`, chuẩn hóa `internal/` + dời harness sang `lab/`           | Phase 6                           | Như đã chốt với chủ repo                                                                      |

## 5. Đánh giá bộ test (core / edge / lạ / chống false positive)

| Loại                      | Có  | Ví dụ                                                                                                                                                                                          |
| ------------------------- | --- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Core                      | ✓   | `TestBuiltinIndexFromPinnedMirror`, `TestBindFilePinnedIDsAndElementWitness`, `TestEndToEndEmitValidateAndDeterminism`, `TestIDPolicyKeyAddressedDeterminism`, `TestMatrixAuthoredParsesClean` |
| Edge                      | ✓   | deep nesting 50 cấp, int64 max / negative float / empty string, mirror thiếu scalar, drift scalar, freeze/exhaustion, corrupt envelope/wire, trailing tokens, BOM, unterminated string         |
| Lạ / chống false positive | ✓   | `TestCoreEdgeAndFalsePositivePipeline` (valid blob không bị reject, literal widening, `x++`), `TestArchGuardSelfCheckNoFalsePositives`, `TestCheckImportCycles` acyclic guard, permuted proof  |
| Differential              | ✓   | hand lexer/parser vs V1 506 file/probes, oracle 382/382, rule 124/124                                                                                                                          |
| Fuzz 30s                  | ✓   | `FuzzLexer` 287k, `FuzzParser` 149k, `FuzzWireDecode` 2.46M, `FuzzValidateGraphBytes` 4.14M — đều PASS                                                                                         |
| **Gap**                   | !   | Chưa có golden byte-parity vs stock corpus; chưa fuzz `bind`/`lower`/`emit` ở mức AST ngẫu nhiên (Phase 6)                                                                                     |

## 6. Gate đã chạy

`go test ./compiler-v2/... -count=1 -race` PASS · `go vet ./compiler-v2/...` sạch · `crafttool verify`/`doctor` OK · 382/382 + 124/124 + differential 506 · `go list -deps` sạch ANTLR.
