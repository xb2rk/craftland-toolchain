# Phase 4 — IR + Bind + Alloc (big-bang chính)

> **Authority:** `D-063` (Hướng 2), `E-061`/`FACTS-REBOOT-AUDIT.md` (IDA facts + 10 adjudicated reboot facts), `.agents/audit/V1-{BIND,EMIT-WIRE,INFRA}-EVIDENCE.md`, `E-063`/`E-064` (frontend 382/382 + 124/124), `D-061` (mirror pin `655e0099…`), `DEBT-001`.
> **Quyết định đã chốt với chủ repo:** giữ layout phẳng tới Phase 6 (tránh đụng harness differential); `BuiltinIndex` parse từ `toolchain.Generation.Mirror` đã read-once + `checkPin("mirror", "655e0099…")`.
> **Luật:** test đỏ → implement → xóa cũ cùng increment → gate. Core thuần stdlib, không IO/env/goroutine; `map[string][]any`/`any` semantic key/diag chuỗi bị cấm; không stock-seq bridge. Không ép coverage 95% (D-062).

## Kiến trúc

| Package   | Nội dung                                                                                                                                                                                                                                                                                                     | Nguồn / cải tiến                                                                        |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------- |
| `ir`      | Typed IDs (`NodeID/SymbolID/TypeID/GraphID/SlotID`, 0=invalid), sealed `Program/Graph/Field/Func/Instr/Value`                                                                                                                                                                                                | Thiết kế typed từ reboot, **không copy**                                                |
| `builtin` | `BuiltinIndex` parse pinned `BuiltinSymbol.json` → `TypesByName`, `EnumsByName`, `EnumItems`, `APIsByFile`, `EventsByFile`, `Components`, `Properties`; `ValidateBuiltinScalars`/`ValidateIntrinsics` fail-closed                                                                                            | V1 `loader/builtin.go:22-90`, `emit/validate.go:68,109`                                 |
| `policy`  | Một policy duy nhất: `IDPolicy` (floor `100000`, `(1<<53)-1`, `SeedEff=max(UIDSeed,floor)`, reserved EditorGen, SHA-256 key-addressed probe, freeze, exhaustion fail-closed), `ObjectEncodingPolicy` (`0` symbol vs `1` graph param/return), `GenericFamilyPolicy` (`List=1/Map=216` ABI vs mirror `19/217`) | V1 `alloc/alloc.go:141-181`, IDA `CompileFunctionReturnTypeID`, `FACTS-REBOOT-AUDIT.md` |
| `bind`    | `IndexParsedFile`/`ProjectIndex`, import/cycle resolve, `Resolver` scopes, `TypeModel` + 3 bộ numeric + scalar carrier (E-021), `EnumWitness` 3 nguồn, `Facts` tagged union, `[]TypeRequest` một phát, `Diagnostic{Code,Phase,Span}`                                                                         | `V1-BIND-EVIDENCE.md`, `resolve/`                                                       |
| `lower`   | AST + Bind → `ir.Program`, slot 0-based per-function, span `./Assets/<file>:line:col0`                                                                                                                                                                                                                       | V1 `lowering/lower.go:183-185`                                                          |

## Slice

| Slice   | Deliverable                                                                                          | Gate                                                                                                                              |
| ------- | ---------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| **4.0** | `ir` + `builtin` + `policy` + tích hợp `Generation.Builtins`                                         | Pin/drift/collision/exhaustion tests; `bool=2,int=3,float=4,string=5`; `List/Map 1/216` tách mirror `19/217`; `object 0/1` policy |
| **4.1** | `bind.ProjectIndex` + import/cycle/case-fold + EditorGen reserved                                    | 382 file + import/cycle/ambiguity fixtures; determinism 1/2/4                                                                     |
| **4.2** | `TypeModel` + scalar carrier + 3 bộ numeric + cast E-021 + alias/union/intersection                  | Coercion core+edge+false-positive                                                                                                 |
| **4.3** | Enum witness 3 nguồn + `Facts` tagged union + manifest kind derive từ mirror/profiles                | Mixed-carrier reject, element witness consistency                                                                                 |
| **4.4** | `IDPolicy` allocator single-owner + `topoOrder` + duplicate events + `FreezeTypes` + `[]TypeRequest` | ID bất biến khi đổi thứ tự/ thêm xóa graph; freeze miss fail-closed                                                               |
| **4.5** | `lower` AST+Bind → `ir.Program` + span col0                                                          | Determinism worker 1/2/4/8 cùng bytes; mutation/reject; `-race`; fuzz 30s; bench so E-064                                         |

## Gate chung

`go test ./compiler-v2/... -count=1 -race`, `go vet`, archguard `allowedEdges`, `crafttool verify`/`doctor`, core+edge+false-positive, fuzz 30s, bench regression >5% chặn, grep nợ sạch.

## Nối tiếp

Phase 5: descriptor opcode/wire (từ `V1-EMIT-WIRE-EVIDENCE.md` + IDA facts) + `compwire` + `emit` + `validate` độc lập. Phase 6: `BlobStore` quota+rotation, `Session`, `cmd/` + `studiowrap`, chuẩn hóa layout + dời harness sang `lab/`.
