# V1 IR / Emit / Generation / Wire / Backend — Evidence cho clean-room rewrite Hướng 2

> Audit đọc **toàn bộ 51 file `.go` (10.075 dòng)** của 7 nhóm:
> `compiler/internal/ir`, `compiler/internal/emit`, `compiler/internal/generation`,
> `compiler/internal/compwire`, `compiler/internal/blobcodec`, `compiler/internal/carrier`,
> `compiler/backend`. Không đọc corpus/testdata; không sửa code production.
> Mọi `path:line` là đường dẫn tương đối repo tại trạng thái audit (2026-12-26).
>
> Mục đích: làm **bằng chứng quyết định** cho Hướng 2 (clean-room rewrite) — phân biệt
> (a) external contract phải giữ nguyên để Studio/stock parity, (b) internal representation
> tự do đổi, (c) rủi ro ID không ổn định / fixed ID liên quan `DEBT-001`.
>
> Định nghĩa "byte parity" trong repo này (`docs/CONTRACTS.md:25`,
> `compiler/backend/parity.go:3-6`): **không so byte** giữa stock và candidate vì stock
> cấp ID tất định theo counter mỗi lần chạy; so **canonical name/owner-level parity**.
> Ngược lại, **cấu trúc wire (field number, kind, tag, envelope), tên file output và
> ScriptManifest schema là external contract bắt buộc phải khớp byte-level** với Studio.

---

## 0. Bảng kê file `.go` đã đọc (đầy đủ, số dòng)

|   # | File                                                | Dòng | Nhóm       | Vai trò chính                                                                                 |
| --: | --------------------------------------------------- | ---: | ---------- | --------------------------------------------------------------------------------------------- |
|   1 | `compiler/internal/ir/ir.go`                        |  297 | ir         | Vocabulary bound IR (Block, StatementIR, CallIR, TypedOperand, …)                             |
|   2 | `compiler/internal/ir/ir_test.go`                   |   72 | ir         | Test runtime/entity/prefix/scope                                                              |
|   3 | `compiler/internal/ir/methods.go`                   |  107 | ir         | Evaluation-order helper, HasRuntimeValue, IsEntity, RecordComponents                          |
|   4 | `compiler/internal/emit/aliases.go`                 |   43 | emit       | `emitAlias`, UgcType declare=1 + derived child IDs                                            |
|   5 | `compiler/internal/emit/assembly.go`                |  284 | emit       | `EmitAssemblyForFile`, `ugcTypeMsg`, `enumItems`, `defaultValueMsg`, `displayPath`, `EmitCtx` |
|   6 | `compiler/internal/emit/bundle.go`                  | 1090 | emit       | `GenerateBundle`, L2 graph cache, digests, manifest assembly, validation                      |
|   7 | `compiler/internal/emit/dependency.go`              |  268 | emit       | `DependencyRow`, `ScriptManifest`, `buildDependencyIndex`, `dependencyIndex.graphRow`         |
|   8 | `compiler/internal/emit/editorlink.go`              |   20 | emit       | `validateEditorGraphLink`                                                                     |
|   9 | `compiler/internal/emit/files.go`                   |   78 | emit       | `MaterializeFiles`, `ScriptManifestFileName`, `ParseScriptManifest`, `SourceKeyFromDisplay`   |
|  10 | `compiler/internal/emit/links.go`                   |   73 | emit       | `validateGraphLinks`                                                                          |
|  11 | `compiler/internal/emit/profile.go`                 |   67 | emit       | `Profile` (`FC_COMPILER_PROFILE`)                                                             |
|  12 | `compiler/internal/emit/tuple.go`                   |  225 | emit       | Tuple/generic assembly declarations, `BindAssemblyGenerics`, fixed erased IDs                 |
|  13 | `compiler/internal/emit/validate.go`                |  154 | emit       | Pinned OB56 scalar IDs, `ValidateIntrinsics`, `ValidateBuiltinScalars`, `OperandRolesFor`     |
|  14 | `compiler/internal/generation/config.go`            |   13 | generation | External EditorGen path/name constants                                                        |
|  15 | `compiler/internal/generation/context.go`           |  174 | generation | Toolchain/Compatibility/SymbolIdentity, `NewGenerationFromProfiles`                           |
|  16 | `compiler/internal/generation/declarations.go`      |   85 | generation | `declarations` signature extraction                                                           |
|  17 | `compiler/internal/generation/declarations_test.go` |   62 | generation | ANTLR-oracle differential pin                                                                 |
|  18 | `compiler/internal/generation/fingerprint.go`       |   22 | generation | `HashFileHex`                                                                                 |
|  19 | `compiler/internal/generation/genmaps.go`           |   13 | generation | `EnumInfo`, `GenMaps`                                                                         |
|  20 | `compiler/internal/generation/graphwalk.go`         |   99 | generation | Grafted wire field numbers, `WalkFuncTree`, `WalkVVTree`                                      |
|  21 | `compiler/internal/generation/manifest.go`          |   69 | generation | `BlobSourcePath`, `ResourceKeyIDs`                                                            |
|  22 | `compiler/internal/generation/registry.go`          |  254 | generation | `Registry`, `HarvestRegistry`, `inferOperandRole`, `Context` accessors                        |
|  23 | `compiler/internal/generation/registry_test.go`     |   27 | generation | Role inference test                                                                           |
|  24 | `compiler/internal/generation/symbolparts.go`       |  226 | generation | Stable/volatile `EditorGenSymbol.json` split                                                  |
|  25 | `compiler/internal/generation/validate.go`          |  168 | generation | `PartialFields`, `callerKindTag`, `ValidateGraphSignatures`                                   |
|  26 | `compiler/internal/compwire/access.go`              |  185 | compwire   | Field number constants, `IDFieldSpaces`, accessors                                            |
|  27 | `compiler/internal/compwire/fuzz_test.go`           |   25 | compwire   | Codec fuzz seeds                                                                              |
|  28 | `compiler/internal/compwire/helpers.go`             |   63 | compwire   | `NewMsg`, `V64`, `S1`, `Sub`, `FuncVal`, `ListVal`, `Caller`                                  |
|  29 | `compiler/internal/compwire/validate.go`            |   81 | compwire   | `EncodeCandidate`, `ValidateCandidate`, `IDFields`, `UnorderedFields`                         |
|  30 | `compiler/internal/compwire/value.go`               |   82 | compwire   | `VarValue*` scalar constructors, `VectorPayload`                                              |
|  31 | `compiler/internal/compwire/wire.go`                |  373 | compwire   | `RawField`, `ParseFields`, `EncodeFields`, `Schemas`, `EncodeMsg`, `DecodeMsg`, envelope      |
|  32 | `compiler/internal/compwire/wire_test.go`           |  397 | compwire   | Codec roundtrip / unknown fields / malformed tests                                            |
|  33 | `compiler/internal/blobcodec/codec.go`              |  477 | blobcodec  | `Writer`/`Reader`, varint/map/node framing                                                    |
|  34 | `compiler/internal/blobcodec/codec_test.go`         |  123 | blobcodec  | Roundtrip tests                                                                               |
|  35 | `compiler/internal/blobcodec/disk.go`               |  157 | blobcodec  | `DiskCache`, `EncodeDiskEntry`, `DecodeDiskEntry`, `DiskCacheKey`                             |
|  36 | `compiler/internal/blobcodec/indexcodec.go`         |  357 | blobcodec  | Param/Member/Decl/FileIndex codec                                                             |
|  37 | `compiler/internal/carrier/carrier.go`              |  651 | carrier    | `carrierDescriptor`, `Registry`, OB56 `Table`, enum decoders, BigFloat                        |
|  38 | `compiler/internal/carrier/carrier_test.go`         |  131 | carrier    | Zero/literal/enum/carrier flag tests                                                          |
|  39 | `compiler/backend/backend.go`                       |  115 | backend    | `LoadOptions`, `Backend`, `Compile`, `CompileForParity`                                       |
|  40 | `compiler/backend/backend_test.go`                  |   74 | backend    | Alternate reviewed profiles test                                                              |
|  41 | `compiler/backend/bindingkey.go`                    |   20 | backend    | Re-export `bind.BindingKey` builders                                                          |
|  42 | `compiler/backend/bindingkey_test.go`               |   36 | backend    | Key format stability tests                                                                    |
|  43 | `compiler/backend/canonical.go`                     |  138 | backend    | `canonicalizer` (ID-independent comparison)                                                   |
|  44 | `compiler/backend/canonical_schema_test.go`         |   76 | backend    | `nonIDVarFields`, schema classification guard                                                 |
|  45 | `compiler/backend/carrier_metadata_test.go`         |  180 | backend    | Stock carrier matrix parity test                                                              |
|  46 | `compiler/backend/mutation_parity_test.go`          |  174 | backend    | Mutation differential parity                                                                  |
|  47 | `compiler/backend/parity.go`                        |  961 | backend    | `CompareOutputs`, witness binding, canonical manifest rows                                    |
|  48 | `compiler/backend/parity_test.go`                   |  652 | backend    | Stock parity suite, tamper tests                                                              |
|  49 | `compiler/backend/typeoperand.go`                   |  398 | backend    | `typeof` witness capture/replay/binding                                                       |
|  50 | `compiler/backend/typeoperand_test.go`              |   56 | backend    | Ordinary boxed int64 vs typeof witness                                                        |
|  51 | `compiler/backend/witness.go`                       |  103 | backend    | `bindEventTypes`, `bindEventTypeWitness`                                                      |

**Tổng: 51 file, 10.075 dòng.**

---

## 1. Tổng quan ranh giới Hướng 2 (external contract vs internal)

### 1.1 External contract — PHẢI GIỮ NGUYÊN (khớp Studio/stock)

| Mặt                        | Bằng chứng `path:line`                                                                                                                  | Hệ quả cho Hướng 2                                                                                                                                                                               |
| -------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Blob envelope              | `compiler/internal/compwire/wire.go:360-373`                                                                                            | Mọi `.fccb` và graph blob là `UGCVersionControlData` với **field 2, wire 2 (`0x12`) + length + payload**. Không được thay field number.                                                          |
| Proto field layout         | `compiler/internal/compwire/wire.go:139-216`                                                                                            | Bảng `Schemas` 17 message types; field number + kind + wire type là hợp đồng nhị phân với stock/Studio.                                                                                          |
| Tên file output            | `compiler/internal/emit/files.go:62-63`, `compiler/internal/emit/files.go:37`, `compiler/internal/generation/config.go:6-12`            | `<BlobID>.fccb` cho assembly, `<BlobID>` (không suffix) cho graph, `ScriptManifest.json`; `EDITOR_GEN_RESOURCE_REGISTERATION_ID` giữ nguyên typo.                                                |
| Manifest JSON schema       | `compiler/internal/emit/dependency.go:19-33`                                                                                            | `ScriptDepend`, `ModuleDepend`, `ForceExportScripts`, `GraphID2Path`, `ElementEnumValueIDs`; mỗi `DependencyRow` gồm `Scripts`, `ComponentItems`, `PartialPropItems`, `EnumItems`, `EventItems`. |
| Path normalization         | `compiler/internal/emit/assembly.go:279-284`, `compiler/internal/emit/files.go:73-78`, `compiler/internal/generation/manifest.go:12-27` | `Assembly.OriginalScriptPath` = `./Assets/...` hoặc `./...` (nếu đã có `Assets/`); manifest `GraphID2Path` = `./Assets/...`; base64 decode của `BlobID` lấy từ `"./"` onward.                    |
| Scalar/carrier pin IDs     | `compiler/internal/emit/validate.go:29-51`, `compiler/internal/carrier/carrier.go:52-65`                                                | OB56 1.14.0 ID cố định: `0,2,3,4,5,6,159,87,108,164,1027,358,180`. Drift = fail-closed.                                                                                                          |
| Caller-kind / generic tags | `compiler/internal/generation/validate.go:80-90`, `compiler/internal/emit/tuple.go:13-20,124-133`                                       | `FuncCaller.Type` 55/56/1012/1013/1014/1015; `UgcType.Declare` 64 (tuple), 16 (generic); `GenericsID` List=1, Map=216; erased `List<object>`/`Map<object,object>`.                               |
| Void/none sentinels        | `compiler/internal/generation/validate.go:92-98,109-112`                                                                                | `^uint64(1)` / `^uint64(0)` cho void/none.                                                                                                                                                       |
| Stable EditorGen identity  | `compiler/internal/generation/symbolparts.go:13-19,73-79,202-226`, `compiler/internal/generation/config.go:3-5`                         | `EditorGenSymbol.json`, tách stable vs volatile (`ERes*`, `Res`), normalize suffix `EDITOR_GEN_RESOURCE_REGISTERATION_ID` + `[0-9A-Za-z]*` → `'X'`.                                              |

### 1.2 Internal — TỰ DO ĐỔI trong Hướng 2

- `compiler/internal/ir/*` là pure data, **không bao giờ ra wire trực tiếp** (`ir.go:1-7`); có thể thay representation, field, enum, thậm chí thay `map[int][]any` bằng typed `WireMessage` theo `docs/CONTRACTS.md:7`.
- `EmitCtx`, `Builder`, `graphBindJob`, `graphPlanItem`, `TypeOperandPlan` (`emit/assembly.go:41-51`, `emit/dependency.go:35-49`, `emit/bundle.go:33-59`) là orchestration nội bộ.
- L2 cache format (`L2GraphCacheVersion`, `L2AllocatorVersion`, `GraphCacheEntry`, digest functions ở `emit/bundle.go:61-91,709-1090`) và L1/index codec (`blobcodec/*`) là **machine-local**, có thể thay hoàn toàn (v2 dùng `BlobStore` + `CachePolicy`, `docs/ARCHITECTURE.md:30-32`), miễn không làm đổi output bytes.
- Parity/witness machinery (`backend/parity.go`, `backend/typeoperand.go`, `backend/canonical.go`, `backend/witness.go`) thuộc **verification harness**, không nằm trong production output; v2 nên tái dùng _ý tưởng_ canonicalization nhưng tự do đổi implementation.
- `emit/profile.go` chỉ là telemetry (`FC_COMPILER_PROFILE`), không vào identity/output.

### 1.3 Rủi ro ID & DEBT-001 (tóm tắt, chi tiết ở §14)

`DEBT-001` (`.agents/memory/DEBT.md:9-16`): V1/V2 cấp ID từ **declaration-site / derived key tất định**, không tái hiện counter/order-state toàn cục của stock. Mọi chỗ cấp ID cần audit:

- `emit/aliases.go:28-31` — `c.Alloc.StableID("alias", childSite)` với site = `d.File+"#"+d.Name+"/<i>"`.
- `emit/bundle.go:130` — `alloc.AllocateWithEditor(..., e.Profile.Symbol.Seed, EditorAllocInput(e))`.
- `emit/bundle.go:333-410` — thứ tự bind → `ResolveBoundGraphTypes` → `PreInternAssemblyFieldTypes` → `FreezeTypes` **quyết định ID derived**; cache hit restore derived ở `emit/bundle.go:305-330` phải khớp thứ tự canonical.
- `emit/bundle.go:573-577` — `ids.Bind(TypeSpace, t.ID, "struct:"+t.Key)` cho mọi derived type.
- `emit/validate.go:36-51` + `carrier/carrier.go:54-65` + `generation/validate.go:84-90` + `emit/tuple.go:20` — **fixed ID** (bắt buộc giữ; không phải derived).
- `backend/parity.go:312-335,370-400,796-951` + `backend/typeoperand.go:361-397` + `backend/witness.go:15-44` — toàn bộ hệ thống "witness" tồn tại **chỉ vì ID generated khác stock**; nếu Hướng 2 giải được DEBT-001 (tái hiện counter stock), có thể bỏ phần lớn lớp này, ngược lại phải mang sang.

---

## 2. `compiler/internal/compwire` — Wire protocol & codec (EXTERNAL CONTRACT)

### 2.1 Package doc / invariant (nguyên văn)

`compiler/internal/compwire/wire.go:1-9`:

```go
// Package compwire is the compiler wire-protocol definition shared by
// the wrapper and the fake compiler: the Schemas table mirroring the
// real compiler's protobuf field layout, plus the Msg codec over it.
// This is the single most protocol-sensitive table in the codebase: if
// the compiler renumbers a field, Schemas here and the field-number
// constants in internal/compwire (historical name: internal/wrapper/message.go) must change together, and
// TestReplayCompilerSchema guards the pairing against the pinned
// compiler binary's embedded descriptors.
```

`compiler/internal/compwire/wire.go:139-147`:

```go
// Schemas mirrors the real compiler's protobuf field layout per
// message type (field number -> name/kind/sub-message). This is the
// single most protocol-sensitive table in the wrapper: if the
// compiler renumbers a field or changes a kind, decode/encode and
// every gate built on them (interface sets, paired walks, the
// field-17 remap, unknown-field detection) silently follow the
// wrong layout. Fields not listed here are preserved verbatim
// in Msg.U (see Msg).
```

`compiler/internal/compwire/wire.go:17`: `// ---------- generic protobuf wire layer (order-preserving) ----------`

### 2.2 Raw protobuf layer — tag / wire types

`compiler/internal/compwire/wire.go:19-24`:

```go
type RawField struct {
	Num  int
	Wire int
	Var  uint64
	Data []byte // wire2 payload or wire5/wire1 fixed bytes
}
```

- Tag = `uint64(f.Num<<3 | f.Wire)` varint (`EncodeFields`, `wire.go:103-118`); `parseVarint` (`wire.go:26-40`) 7-bit continuation; `num = tag >> 3`, `wire = tag & 7` (`wire.go:47-53`).
- Wire types chấp nhận: `0` varint (`Var`), `2` length-delimited (`Data`), `5` fixed32 (4 bytes), `1` fixed64 (8 bytes); mọi wire khác dừng parse tại field đầu tiên lỗi (`wire.go:54-91`).
- **Fuzz-found guard** (`wire.go:62-71`, nguyên văn):

```go
			// Unsigned comparison: int(ln) overflows negative for huge
			// lengths from malformed input (fuzz-found 2026-12-12: made
			// go panic in make() below). For every length that fits the
			// remaining bytes this is exactly the old guard; only the
			// malformed-overflow case changes (return prefix fields
			// instead of panicking). This is the one deliberate
			// divergence from the v1-verbatim body.
			if ln > uint64(len(data)-i) {
				return out
			}
```

- `EncodeFields` (`wire.go:102-118`) preserves **thứ tự input**; `DecodeMsg`/`EncodeMsg` sắp xếp field theo `sort.Ints(nums)` rồi `sort.SliceStable(items, ... num)` (`wire.go:302-307,352`), unknown fields `m.U` re-emitted verbatim **sau** các known fields (`wire.go:349-351`).
- Byte-stability invariant: `encode(decode(encode(m))) == encode(m)` (`wire_test.go:176-179,214-216`); `TestMalformedKeepsValidPrefix` (`wire_test.go:327-341`); fuzz `FuzzWireRoundTrip` (`wire_test.go:343-378`), `FuzzCompwire` (`fuzz_test.go:9-25`).

### 2.3 Bảng `Schemas` đầy đủ — 17 message types (`wire.go:147-216`)

Ký hiệu: `KVar` = wire0 varint (`uint64`), `KStr` = wire2 UTF-8 (`string`), `KMsg` = wire2 sub-message (`*Msg`), `KPacked` = wire2 packed varints (`[]uint64`), `KFixed` = wire5 (4-byte little-endian), `KOpaque` = wire2 raw bytes / wire0 varint (`[]byte`/`uint64`). Định nghĩa `FKind` ở `wire.go:122-137`.

#### `Graph` (`wire.go:148-151`)

| Field | Name      | Kind | Wire | Sub          |
| ----: | --------- | ---- | ---- | ------------ |
|     1 | ID        | KStr | 2    | —            |
|     2 | Rules     | KMsg | 2    | `Rule`       |
|     3 | Variables | KMsg | 2    | `VarDef`     |
|     4 | Functions | KMsg | 2    | `FuncCaller` |
|     5 | Name      | KStr | 2    | —            |
|     6 | declare   | KVar | 0    | —            |

Constants: `GraphFieldID=1`, `GraphFieldRules=2`, `GraphFieldVariables=3`, `GraphFieldFunctions=4`, `GraphFieldName=5` (`access.go:92-96`). `Graph.declare` là non-ID flags (`backend/canonical_schema_test.go:13`).

#### `Rule` (`wire.go:152-154`)

| 1 | EventType | KVar | 0 | ID space `event` |
| 2 | CallerData | KMsg | 2 | `FuncCaller` |

`RuleFieldEventType=1`, `RuleFieldCallerData=2` (`access.go:98-99`).

#### `VarDef` (`wire.go:155-157`)

| 1 | ID | KStr | 2 | source declaration position string |
| 2 | Name | KStr | 2 | — |
| 3 | TypeID | KVar | 0 | ID space `type` |
| 4 | Value | KMsg | 2 | `VarValue` |

`VarDefFieldID=1`, `VarDefFieldName=2`, `VarDefFieldTypeID=3`, `VarDefFieldValue=4` (`access.go:101-104`).

#### `FuncCaller` (`wire.go:158-162`)

| Field | Name          | Kind    | Wire | Sub / ID space                   |
| ----: | ------------- | ------- | ---- | -------------------------------- |
|     1 | ID            | KStr    | 2    | `idPos` declaration position     |
|     2 | Name          | KStr    | 2    | `"Invoke ..."` / function name   |
|     3 | Type          | KVar    | 0    | `api` (opcode / caller-kind tag) |
|     4 | Params        | KMsg    | 2    | `VarValue` (repeated, ordered)   |
|     5 | SubCallerData | KMsg    | 2    | `FuncCaller` (nested)            |
|     6 | UseUpvalue    | KVar    | 0    | non-ID flag                      |
|     7 | ParamTypes    | KPacked | 2    | `type`                           |
|     8 | DefParamInfos | KMsg    | 2    | `FuncDefParam`                   |
|     9 | ReturnType    | KVar    | 0    | `type`                           |

Constants `access.go:106-114`; `FuncCaller.Type` pinned tags `55,56,1012,1013,1014,1015` (`generation/validate.go:80-90`: `// callerKindTag reports the fixed FuncCaller.Type values the compiler / stamps on project calls: 55/56 = func-point variable call, 1012/1013 = / global/entity, 1014/1015 = local. They are binary constants of the / pinned profile, never generation-allocated.`).
Constructor `compwire.Caller` (`helpers.go:48-63`) sets fields 1,2,3, optional 4,5.

#### `FuncDefParam` (`wire.go:163-165`)

| 1 | IsUpvalue | KVar | 0 | non-ID |
| 2 | Type | KVar | 0 | `type` |
| 3 | OutType | KVar | 0 | `type` |

`access.go:116-118`.

#### `VarValue` (`wire.go:166-173`)

| Field | Name            | Kind    | Wire | Ghi chú                                  |
| ----: | --------------- | ------- | ---- | ---------------------------------------- |
|     1 | IsList          | KVar    | 0    | flag                                     |
|     2 | ListValue       | KMsg    | 2    | `VarValue`                               |
|     3 | FuncValue       | KMsg    | 2    | `FuncCaller`                             |
|     4 | BoolValue       | KVar    | 0    | 0/1 payload                              |
|     5 | IntValue        | KVar    | 0    | int payload (signed bit pattern)         |
|     6 | FloatValue      | KFixed  | 5    | little-endian float32 (4 bytes)          |
|     7 | StringValue     | KStr    | 2    | —                                        |
|     8 | Vector3Value    | KOpaque | 2    | `VectorPayload` (field<<3\|5)            |
|     9 | EntityRefValue  | KStr    | 2    | —                                        |
|    10 | QuaternionValue | KOpaque | 2    | `VectorPayload`                          |
|    11 | Vector2Value    | KOpaque | 2    | `VectorPayload`                          |
|    12 | LocStringValue  | KStr    | 2    | —                                        |
|    13 | IsMap           | KVar    | 0    | flag                                     |
|    14 | MapValue        | KMsg    | 2    | `MapValue`                               |
|    15 | IsFuncPoint     | KVar    | 0    | flag                                     |
|    16 | IsInt64         | KVar    | 0    | boxed-int64 tag                          |
|    17 | Int64Value      | KVar    | 0    | **inherited ID space** (event/prop/type) |
|    18 | BigFloatValue   | KMsg    | 2    | `BigFloatValue`                          |

Constants `access.go:120-130`. **Quan trọng:** `VarValue.Int64Value` (field 17) không có space cố định trong `IDFieldSpaces`; `canonical.key` suy từ `inherited` role hoặc `c.typeOperands[m]` (`backend/canonical.go:70-75`). `nonIDVarFields` khẳng định field 17 là "inherited-space Int64Value" (`backend/canonical_schema_test.go:22`).
`UnorderedFields` (`validate.go:75-81`) **không** đánh dấu `VarValue.ListValue` là unordered → thứ tự list có nghĩa.

#### `BigFloatValue` (`wire.go:174-176`)

| 1 | Mantissa | KVar | 0 | payload (signed) |
| 2 | Exponent | KVar | 0 | payload (signed) |

`access.go:132-133`; encoder `carrier.bigFloatLiteralValue` (`carrier.go:528-579`).

#### `MapValue` (`wire.go:177-179`)

| 1 | Keys | KMsg | 2 | `VarValue` |
| 2 | Values | KMsg | 2 | `VarValue` |

`access.go:135-136`.

#### `Assembly` (`wire.go:180-184`)

| 1 | CustomTypeMap | KMsg | 2 | `TypeTree` |
| 2 | CustomEnumData | KMsg | 2 | `EnumType` (unordered) |
| 3 | CustomEventData | KMsg | 2 | `CustomEvent` (unordered) |
| 4 | CustomAPIData | KMsg | 2 | `CustomAPI` (unordered) |
| 5 | OriginalScriptPath | KStr | 2 | `displayPath(file)` |

`AssemblyFieldCustomTypeMap=1`, `AssemblyFieldCustomEnumData=2`, `AssemblyFieldCustomEventData=3`, `AssemblyFieldCustomAPIData=4` (`access.go:70,71,138,139`); field 5 dùng trực tiếp số `5` (`emit/assembly.go:196`, `backend/parity.go:190,206`).

#### `TypeTree` (`wire.go:185-187`)

| 1 | TypeMap | KMsg | 2 | `UgcType` (unordered) |
| 2 | CmpProps | KMsg | 2 | `TypeProp` (unordered) |
| 3 | Components | KMsg | 2 | `TypeComp` (unordered) |

`TypeTreeFieldTypeMap=1` (`access.go:72`), `TypeTreeFieldCmpProps=2`, `TypeTreeFieldComponents=3` (`access.go:141-142`).

#### `UgcType` (`wire.go:188-192`)

| Field | Name          | Kind    | Wire | ID space                                                             |
| ----: | ------------- | ------- | ---- | -------------------------------------------------------------------- |
|     1 | Declare       | KVar    | 0    | non-ID flags (1=enums/type/alias, 2=component, 16=generic, 64=tuple) |
|     2 | BaseTypeIDs   | KPacked | 2    | `type`                                                               |
|     3 | AcceptTypeIDs | KPacked | 2    | `type`                                                               |
|     4 | ID            | KVar    | 0    | `type`                                                               |
|     5 | Name          | KStr    | 2    | —                                                                    |
|     6 | GenericsID    | KVar    | 0    | `type` (family tag 1=List, 216=Map)                                  |
|     7 | T0ID          | KVar    | 0    | `type`                                                               |
|     8 | Attributes    | KVar    | 0    | non-ID                                                               |
|     9 | T1ID          | KVar    | 0    | `type`                                                               |

Constants `access.go:73-76,144-148`; `IDFieldSpaces["UgcType"]` (`access.go:174`).

#### `TypeProp` (`wire.go:193-196`)

| 1 | ID | KVar | 0 | `owner.property` |
| 2 | Type | KVar | 0 | `type` |
| 3 | DefaultValue | KMsg | 2 | `VarValue` |
| 4 | Attributes | KVar | 0 | non-ID (`4` base, `|32` readonly) |
| 5 | Name | KStr | 2 | — |

`TypePropFieldID=1`, `TypePropFieldType=2`, `TypePropFieldName=5` (`access.go:150-152`); `IDFieldSpaces` (`access.go:175`).

#### `TypeComp` (`wire.go:197-199`)

| 1 | ID | KVar | 0 | `type` |
| 2 | Props | KPacked | 2 | `owner.property` (unordered except tuple) |
| 3 | Addables | KPacked | 2 | `type` |
| 4 | MutuallyExclusives | KPacked | 2 | `type` |

`TypeCompFieldID=1`, `TypeCompFieldProps=2`, `TypeCompFieldAddables=3`, `TypeCompFieldMutuallyExclusives=4` (`access.go:154-157`); unordered rule `backend/canonical.go:118-121`: `unorderedField = c.ids[bind.TupleSpace][owner] == ""`.

#### `EnumType` (`wire.go:200-202`)

| 1 | TypeID | KVar | 0 | `type` |
| 2 | ItemTypeID | KVar | 0 | `type` |
| 3 | ItemData | KMsg | 2 | `EnumItem` |
| 4 | Name | KStr | 2 | — |

`EnumTypeFieldTypeID=1`, `EnumTypeFieldItemTypeID=2`, `EnumTypeFieldItemData=3`, `EnumTypeFieldName=4` (`access.go:77-80`).

#### `EnumItem` (`wire.go:203-205`)

| 1 | Name | KStr | 2 | — |
| 2 | Value | KMsg | 2 | `VarValue` |

`EnumItemFieldName=1`, `EnumItemFieldValue=2` (`access.go:81-82`).

#### `CustomEvent` (`wire.go:206-208`)

| 1 | ID | KVar | 0 | `event` |
| 2 | Name | KStr | 2 | — |
| 3 | ArgsType | KPacked | 2 | `type` |
| 4 | Attribute | KVar | 0 | non-ID (khai báo ở map sau field 5) |
| 5 | ArgsName | KStr | 2 | repeated string (`wire.MsgStr` takes first; emitter sets `ev.V[5] = names` as `[]any` of `string`) |

`CustomEventFieldID=1`, `CustomEventFieldName=2`, `CustomEventFieldArgsType=3` (`access.go:159-161`); `argsName` field 5 dùng trực tiếp (`emit/assembly.go:178`, `backend/witness.go:73`). Lưu ý cache `generation/graphwalk.go` **không** dùng field 4/5 của CustomEvent.

#### `CustomAPI` (`wire.go:209-212`)

| 1 | Attribute | KVar | 0 | non-ID |
| 2 | ID | KVar | 0 | `api` |
| 3 | Name | KStr | 2 | — |
| 4 | Args | KMsg | 2 | `CustomParam` |
| 5 | ReturnType | KVar | 0 | `type` |

`CustomAPIFieldID=2`, `CustomAPIFieldReturnType=5` (`access.go:163-164`).

#### `CustomParam` (`wire.go:213-215`)

| 1 | IsOut | KVar | 0 | non-ID |
| 2 | Type | KVar | 0 | `type` |
| 3 | Name | KStr | 2 | — |

`CustomParamFieldType=2` (`access.go:166`).

### 2.4 Codec behavior (`wire.go:225-358`)

`DecodeMsg` (`wire.go:225-276`): field không có trong `sch` → `m.U = append(m.U, f)` (unknown preserved verbatim); `KStr` chấp nhận wire2 hoặc fallback `f.Var`; `KPacked` chấp nhận wire2 (`unpackVarints`) hoặc wire0 đơn (`[]uint64{f.Var}`); `KMsg` đệ quy nếu `spec.Sub` tồn tại trong `Schemas`, nếu không lưu `[]byte` thô; `KFixed` lưu 4-byte; `KOpaque` lưu bytes hoặc varint.
`EncodeMsg` (`wire.go:293-358`): `KFixed` luôn wire5; `KPacked` luôn wire2 packed; `KMsg` chấp nhận `*Msg`, `[]byte` thô hoặc `uint64` (wire0); `KOpaque` chấp nhận `[]byte`/`uint64`; `m.U` append cuối rồi stable sort theo `num`.
`Msg` (`wire.go:218-223`):

```go
type Msg struct {
	V map[int][]any
	U []RawField // unknown fields preserved verbatim
}
```

> **Hướng 2:** thay `map[int][]any` bằng typed `WireMessage{Fields []Field}` + sealed `FieldValue` (`docs/CONTRACTS.md:7`), nhưng **bắt buộc giữ** `unknown fields verbatim`, field ordering canonical, tag/wire mapping và `encode(decode(encode(x))) == encode(x)`.

### 2.5 Envelope (`wire.go:360-373`)

```go
// unwrap returns field 2 (ContentData) payload of a UGCVersionControlData blob.
func UnwrapBlob(data []byte) []byte {
	for _, f := range ParseFields(data) {
		if f.Num == 2 && f.Wire == 2 {
			return f.Data
		}
	}
	return data
}

// wrapBlob wraps a graph payload in the compiled-blob envelope (inverse of unwrapBlob).
func WrapBlob(inner []byte) []byte {
	return EncodeFields([]RawField{{Num: 2, Wire: 2, Data: inner}})
}
```

Wire tag = `(2<<3)|2 = 0x12`, rồi varint length, rồi payload. `UnwrapBlob` trả nguyên input nếu không có field 2/wire2 (`wire_test.go:282-286`). Dùng cho **cả `.fccb` và graph blob** (`emit/files.go:51`), và cả khi decode stock (`backend/parity.go:588-602`).

### 2.6 Field classification tables (single source beside `Schemas`)

`compiler/internal/compwire/access.go:169-185` (nguyên văn comment + bảng):

```go
// IDFieldSpaces classifies numeric schema fields by ID space for the
// canonical comparator. It lives beside Schemas so the
// comparator table is generated from schema data, not hand-copied numbers.
// Values: "type", "owner.property", "event", "api".
var IDFieldSpaces = map[string]map[int]string{
	"UgcType":      {UgcTypeFieldBaseTypeIDs: "type", UgcTypeFieldAcceptTypeIDs: "type", UgcTypeFieldID: "type", UgcTypeFieldGenericsID: "type", UgcTypeFieldT0ID: "type", UgcTypeFieldT1ID: "type"},
	"TypeProp":     {TypePropFieldID: "owner.property", TypePropFieldType: "type"},
	"TypeComp":     {TypeCompFieldID: "type", TypeCompFieldProps: "owner.property", TypeCompFieldAddables: "type", TypeCompFieldMutuallyExclusives: "type"},
	"EnumType":     {EnumTypeFieldTypeID: "type", EnumTypeFieldItemTypeID: "type"},
	"CustomEvent":  {CustomEventFieldID: "event", CustomEventFieldArgsType: "type"},
	"CustomAPI":    {CustomAPIFieldID: "api", CustomAPIFieldReturnType: "type"},
	"CustomParam":  {CustomParamFieldType: "type"},
	"VarDef":       {VarDefFieldTypeID: "type"},
	"Rule":         {RuleFieldEventType: "event"},
	"FuncCaller":   {FuncCallerFieldType: "api", FuncCallerFieldParamTypes: "type", FuncCallerFieldReturnType: "type"},
	"FuncDefParam": {FuncDefParamFieldType: "type", FuncDefParamFieldOutType: "type"},
}
```

`IDFields` flatten từ `IDFieldSpaces` (`validate.go:61-73`); `UnorderedFields` (`validate.go:75-81`):

```go
// UnorderedFields lists collections whose element order is immaterial
// in the stock contract.
var UnorderedFields = map[FieldKey]bool{
	{"Assembly", AssemblyFieldCustomEnumData}: true, {"Assembly", AssemblyFieldCustomEventData}: true, {"Assembly", AssemblyFieldCustomAPIData}: true,
	{"TypeTree", TypeTreeFieldTypeMap}: true, {"TypeTree", TypeTreeFieldCmpProps}: true, {"TypeTree", TypeTreeFieldComponents}: true, {"TypeComp", TypeCompFieldProps}: true,
	{"Graph", GraphFieldVariables}: true, {"Graph", GraphFieldFunctions}: true,
}
```

`EncodeCandidate`/`ValidateCandidate` (`validate.go:5-53`) fail-closed trên mọi field/value type không khai báo được trong `Schemas`; hàm này là **internal safety gate**, có thể giữ như một phần của `validate` trong Hướng 2.

`helpers.go:3-7`:

```go
// Generic wire Msg constructors shared by bind and emit lowering.
// These are the exact shapes the compiler helpers built inline for
// years; they live with the field constants so every zone encodes
// identically.
```

`NewMsg`, `V64`, `S1`, `Sub`, `MsgsToAny` (`helpers.go:8-32`); `FuncVal(caller)` = `{3: [caller]}` (`helpers.go:34-37`); `ListVal(items)` = `{1: [1], 2?: items}` (`helpers.go:39-46`); `Caller(idPos, name, typ, params, subs)` = `{1:idPos, 2:name, 3:typ, 4?:params, 5?:subs}` (`helpers.go:48-63`).

`value.go:5-9`:

```go
// VarValue constructors for the scalar carriers. These are the exact
// wire shapes the compiler's emit helpers built inline for years;
// they live with the field constants so every zone (carrier registry,
// lowering) encodes values identically.
```

- `VarValueInt(n)` → `{5: uint64(n)}` (`value.go:14-15`).
- `VarValueBool(b)` → `{4: 0|1}` (`value.go:17-24`).
- `VarValueString(s)` → `{7: s}` (`value.go:26-27`).
- `VarValueFloat(f)` → `{6: little-endian float32 bits}` (`value.go:29-34`).
- `VarValueInt64(id)` → `{16: 1, 17: id}` (`value.go:36-42`).
- `BoxedInt64Value(id)` → như trên nhưng **xoá field 17 nếu `id==0`** (`value.go:44-52`, comment: `// BoxedInt64Value builds the boxed int64 form where zero omits the / value field (a Type/0 reference encodes as IsInt64 alone).`).
- `VectorPayload(vals)` (`value.go:54-67`, nguyên văn):

```go
// VectorPayload encodes nonzero float32 components as
// (field<<3|5) + 4-byte little-endian float, verified against stock
// vector dumps. Zero components are omitted entirely.
```

với `field = i+1` → Vector3 fields 1,2,3, Vector2 fields 1,2, Quaternion fields 1..4, tất cả wire5 (`tag = byte((i+1)<<3|5)`).

- `VarValueVector3` → `{8: VectorPayload(x,y,z)}` (`value.go:69-72`); `VarValueVector2` → `{11: ...}` (`value.go:74-77`); `VarValueQuaternion` → `{10: ...}` (`value.go:79-82`).

---

## 3. `compiler/internal/emit` — Assembly / bundle / manifest / links

### 3.1 `emit/assembly.go` — Layout contract & EmitCtx

Comment đầu file (`assembly.go:3-16`, nguyên văn):

```go
// Phase 3 slice 2: assembly (.fccb) emitter for .fcc files.
// Field layout mirrors internal/compwire Schemas (vendored in
// ./wire) and is verified against stock dumps (phase3dump_test.go):
//
//   - enum decl   -> UgcType{declare:1, base:[itemType], id, name}
//     + EnumType{tid, itemType, items(name, VarValue), name}
//   - component   -> UgcType{declare:2, base:[164], id, name}
//     + TypeProp{id, type, default?, attributes:4, name}
//     + TypeComp{id, props:[...]}
//   - type/alias  -> UgcType{declare:1, base:[resolvedTarget], id, name}
//   - header event-> CustomEvent{id, name} (args filled in later slice)
//
// Comparison against stock is canonical (name/owner level), never
// byte level: numeric IDs come from the deterministic allocator.
```

`EmitCtx` (`assembly.go:41-51`):

```go
type EmitCtx struct {
	Alloc         *alloc.Allocator
	Editor        *loader.EditorSnapshot
	Idx           *bind.Index
	BS            *loader.BuiltinSymbol
	Unresolved    map[string]bool
	File          string
	assemblyTypes map[uint64]*wire.Msg
	usedDerived   map[string]alloc.DerivedType
	TypeOperands  map[*wire.Msg]uint64
}
```

`TypeOperandPlan` (`assembly.go:31-39`, nguyên văn):

```go
// TypeOperandPlan is one captured typeof witness from emission: the
// emitted wire root and the operand marks recorded while emitting it
// (see EmitCtx.TypeOperands). The parity comparator binds these
// structural anchors instead of replaying emission.
```

`typeIDOfSource` (`assembly.go:74-83`) ủy quyền cho `bind.GraphCtx.TypeIDOfSource`, chia sẻ `Unresolved`/`usedDerived`/`TypeOperands` để "diagnostics and interning stay coherent".

`EmitAssemblyForFile(fi, ctx)` (`assembly.go:85-217`) — quy tắc từng `d.Kind`:

- `"enum"` (`assembly.go:95-107`): `tid := ctx.Alloc.Types[d.Name]`; `enumItems(d)` → `itemType, items`; `EnumType{V:{1:tid, 2:itemType, 3:items, 4:d.Name}}`; `UgcType{declare:1, base:[itemType], id:tid, name:d.Name}`. Nếu `!valid` hoặc `d.ElementType != "" && BS.TypesByName[d.ElementType] != itemType` → `ctx.unres("enum-value:"+d.Name)`.
- `"type"` (`assembly.go:108-109`): `ctx.unres("Error_IdentifierUndefined:" + d.Name)` — không emit UgcType (nominal type chỉ là alias/carrier).
- `"alias"` (`assembly.go:110-111`): `ctx.emitAlias(d)`.
- `"funcpoint"` (`assembly.go:112-114`, nguyên văn):

```go
		case "funcpoint":
			// Function declaration types are bound from code sites. The stock
			// header blob carries no runtime type declaration for them.
```

- `"tuple"` (`assembly.go:115-121`): chỉ emit khi `ctx.Editor.Contract.TupleAssembly` (`ctx.assemblyTypes != nil`) → `emitTupleDeclaration(d)` trả `(typ, props, layout)`.
- `"component"` (`assembly.go:122-160`): `cid := ctx.Alloc.Types[d.Name]`; `bases := []uint64{componentBase}` (=164); mỗi `d.ComponentBases` → `g.ComponentType(base)` (bỏ qua nếu 0 hoặc == cid, otherwise `unres("unresolved component relation:...")`). Emit `UgcType{declare:2, base:bases, id:cid, name:d.Name}`. Mỗi field member: `pid := ctx.Alloc.Props[d.Name+"."+m.Name]`; `attributes := uint64(4)`; `if m.ReadOnly { attributes |= 32 }`; `TypeProp{V:{1:pid, 2:assemblyPropertyTypeFor(...), 4:attributes, 5:m.Name}}`; nếu `defaultValueMsg != nil` → `pm.V[3] = []any{dv}`. Cuối `TypeComp{V:{1:cid, 2:propIDs}}`.
- `"event"` (`assembly.go:161-180`): `CustomEvent{V:{1: ctx.Alloc.EventID(file, d.Name), 2: d.Name}}`; mỗi param → `types = append(types, ctx.typeIDOfSource(...))`, `names = append(names, p.Name)`; nếu có types: `ev.V[3] = []any{types}` (`ArgsType`, packed), `ev.V[5] = names` (`ArgsName`).
- Sau vòng lặp: `ctx.assemblyTypes` được append **theo `slices.Sorted(maps.Keys(ctx.assemblyTypes))`** (`assembly.go:183-185`) để ổn định thứ tự derived generic declarations.
- Header-vs-graph rule (`assembly.go:186-195`, nguyên văn):

```go
	// Stock emits an (often empty) assembly for every header file,
	// including tuple-only files, but never for graph (.fcg) files.
	// Mirror that: header files always get an assembly; graph files
	// only when they declare assembly-shaped header decls (rare).
	isHeader := strings.HasSuffix(fi.Path, ".fcc") || strings.HasSuffix(fi.Path, ".fcgt")
```

- Root `Assembly` (`assembly.go:196-216`): `asm := &wire.Msg{V: map[int][]any{5: {displayPath(fi.Path)}}}`; `tt.V[1]=typeMap`, `tt.V[2]=cmpProps`, `tt.V[3]=compList`; nếu `len(tt.V)>0` → `asm.V[1] = []any{tt}`; `asm.V[2]=enums`; `asm.V[3]=events`. Field 4 (`CustomAPIData`) **không bao giờ emit**.

`ugcTypeMsg` (`assembly.go:219-226`): `{1:declare, 2:base, 4:id, 5:name}`.

`enumItems` (`assembly.go:228-245`, nguyên văn):

```go
// enumItems builds EnumItem messages and decides the item type:
// string if any explicit item value is a quoted string, else int.
// Missing values auto-increment from the previous explicit value
// (stock behaviour verified on ResultCode: UnknownError=-1 explicit,
// following items continue from it).
```

Thực tế item type lấy từ `carrier.DecodeEnumValues(d)` (`assembly.go:234`), mỗi item `EnumItem{1:item.Name, 2:Sub(bind.EnumWireValue(...))}`.

`defaultValueMsg` (`assembly.go:247-277`, nguyên văn):

```go
// Assembly int64 field defaults use an unboxed integer. Graph code boxes
// explicit int64 casts.
```

Trả `nil` nếu `InitText` rỗng hoặc `TypeText` bắt đầu `entity<`; nếu `TypeText == "Type"` → `g.BindTypeValue(m.InitNode)` rồi `g.LowerOperand(value)`; `bool/float/string` → `carrier.Table.EncodeLiteral(t, tt)`; mặc định `syntax.ParseIntegerLiteral(t)` → `wire.VarValueInt(n)` (unboxed field 5); nếu fail → `ctx.unres(m.Name+":default:"+tt+"="+t)`.

`displayPath` (`assembly.go:279-284`):

```go
func displayPath(file string) string {
	if strings.HasPrefix(file, "Assets/") {
		return "./" + file
	}
	return "./Assets/" + file
}
```

### 3.2 `emit/aliases.go` — Alias encoding & derived child ID

`emitAlias` (`aliases.go:11-43`): đệ quy trên `syntax.Node` qua `bind.AliasNode(node)` → `(op, leaf, children)`.

- Mặc định `field := wire.UgcTypeFieldAcceptTypeIDs` (field 3); nếu `op == "&"` → `field = wire.UgcTypeFieldBaseTypeIDs` (field 2).
- Nếu `op == ""`: `refs = append(refs, c.typeIDOfSource(syntax.SourceType{Text: leaf, File: c.File, Node: node}))`.
- Nếu `op != ""`: với mỗi child `i`, nếu child có `childType != ""` → `c.typeIDOfSource(...)`; ngược lại **cấp ID derived tại declaration site**:

```go
					childSite := site + "/" + strconv.Itoa(i)
					childID := c.Alloc.StableID("alias", childSite)
					emit(child, childID, "", childSite)
					refs = append(refs, childID)
```

(`aliases.go:28-31`), với `site` ban đầu = `d.File+"#"+d.Name` (`aliases.go:41`).

- Message: `wire.NewMsg(map[int][]any{wire.UgcTypeFieldDeclare: wire.V64(4), wire.UgcTypeFieldID: wire.V64(id), field: {refs}})` (`aliases.go:35`), tức **`Declare=4`** cho alias (khác 1/2/16/64); `Name` (field 5) chỉ set khi `name != ""` (root alias, `aliases.go:36-38`).
- **DEBT-001 risk:** `StableID("alias", childSite)` gắn ID vào vị trí khai báo + chỉ số con; nếu stock cấp ID theo global counter/order khác, đây là nguồn diff ID không giải thích được.

### 3.3 `emit/tuple.go` — Tuple & generic assembly contract

`tuple.go:13-20` (nguyên văn):

```go
const (
	assemblyTupleDeclare   = 64
	assemblyGenericDeclare = 16
)

// GenericsID is the family tag carried by UgcType, distinct from the
// erased parameter carrier used by graph callers.
var assemblyGenericFamily = map[string]uint64{"List": 1, "Map": 216}
```

`emitTupleDeclaration` (`tuple.go:22-61`):

- `id := c.Alloc.Types[decl.Name]`; `UgcType{1: 64, 4: id, 5: decl.Name}` (không có `BaseTypeIDs`).
- Mỗi `tuple-field`: `pid := c.Alloc.Props[decl.Name+"."+member.Name]`; `positions = append(positions, pid)`; `TypeProp{1: pid, 5: member.Name, 4: 4}`; field 2 (`Type`) nếu `assemblyPropertyTypeFor(...) != 0`; field 3 (`DefaultValue`) = `wire.Sub(binder.LowerOperand(value))` nếu `BindTupleDefault` thành công và `!value.IsNil` (comment `tuple.go:49-53`).
- Layout: `TypeComp{1: id, 2: positions}`.

`assemblyPropertyTypeFor` (`tuple.go:63-70`) → `c.typeIDOfSource(t)` rồi `c.emitAssemblyGeneric(id)` (khi `assemblyTypes != nil`).
`emitAssemblyGeneric` (`tuple.go:72-93`): nếu `id` khớp `assemblyGenericFamily` (`List=1`, `Map=216`) → `AssemblyGeneric(id, family, nil)`; ngược lại tìm trong `c.Alloc.DerivedTable()` có `typ.ID == id && family != 0 && len(typ.Parts) > 0` → `AssemblyGeneric(id, family, typ.Parts)` rồi đệ quy cho từng part.
`AssemblyGeneric(id, family, parts)` (`tuple.go:95-107`): `UgcType{1:16, 4:id, 6:family, 7?:parts[0], 9?:parts[1]}`.

`BindAssemblyGenerics` (`tuple.go:109-225`, nguyên văn comment `124-126`):

```go
	// Erased generic carriers are the assembly-level family declarations
	// whose arguments are all "object". Their IDs are fixed by the contract
	// and graph event witnesses may refer to them directly.
	erased := map[uint64]struct {
		name  string
		parts []string
	}{
		assemblyGenericFamily["List"]: {"List", []string{"object"}},
		assemblyGenericFamily["Map"]:  {"Map", []string{"object", "object"}},
	}
```

- Kiểm tra conflict: cùng `id` nhưng `EncodeMsg(t,"UgcType")` khác → `conflicting assembly generic type` (`tuple.go:115-121`).
- `bindName` (`tuple.go:146-151`) dùng `bindpkg.BindKey(ids, bindpkg.GenericTypeBindingKey(family, parts), id)` và trả `family + "<" + join(parts,",") + ">"`.
- Erased declaration validation (`tuple.go:158-166`): nếu có `UgcType` với `Declare=16` cho `id ∈ {1,216}` thì **`GenericsID` phải bằng `id`, T0ID/T1ID phải bằng 0**, nếu không `invalid erased generic declaration`.
- Đệ quy `bind(id)` (`tuple.go:152-213`) phát hiện cyclic (`active[id]`), `unknown assembly generic family`, `unexpected second List argument`, gán tên `"List<part>"` / `"Map<part,value>"`.
- **EXTERNAL CONTRACT:** `1` và `216` là fixed ID, không được derived/đổi trong Hướng 2.

### 3.4 `emit/validate.go` — Pinned scalar IDs & intrinsic validation

Comment `validate.go:12-14`:

```go
// loadBuiltinSymbol loads the builtin mirror through the loader and
// applies the pipeline-owned pin validations (carrier scalars and
// intrinsics) fail-closed. The loader itself performs no validation.
```

Comment `validate.go:29-35` (nguyên văn):

```go
// Pinned builtin scalar IDs for OB56 1.14.0 (BuiltinSymbol Components
// in StdLibrary.fcc). These constants are the expected ABI values;
// validateBuiltinScalars derives the actual IDs from the pinned
// mirror on every load/decode and fails closed on drift instead of
// silently renumbering the wire format (audit B-01). Vector2, Color
// and Component are optional because the minimal hermetic fixture
// omits them; when present their IDs must still match.
```

Bảng constant `validate.go:36-51`:

```go
	scalarObject   = 0
	scalarBool     = 2
	scalarInt      = 3
	scalarFloat    = 4
	scalarString   = 5
	scalarVector3  = 6
	scalarVector2  = 159
	scalarColor    = 87 // StdLibrary component Color
	scalarInt64    = 108
	componentBase  = 164
	scalarTypeID   = 1027 // StdLibrary Type (identity type)
	scalarEventID  = 358  // StdLibrary EventID (identity type)
	scalarProperty = 180  // StdLibrary Property (identity type)
	enumBaseInt    = scalarInt
```

`pinnedScalars` (`validate.go:53-66`) kiểm tra `Component=164`, `EventID=358`, `Property=180` (đều `required:false`, nhưng fail nếu IDs lệch khi có mặt).
`ValidateIntrinsics` (`validate.go:68-107`): duyệt `bind.CollectionAPIs` trong `bs.APIsByFile[spec.Library]`, bắt buộc `Read`/`Write` có ID != 0 và khớp `bind.CallableMatchesSignature(cand, spec.ReadParams, spec.ReadReturn)` / `WriteParams,WriteReturn`; với `Math.fcc` kiểm tra mọi tên trong `bind.VectorExpressions` (constructor, axis read/write, binary).
`ValidateBuiltinScalars` (`validate.go:109-129`): gọi `carrier.Table.ValidatePins(bs.TypesByName)` rồi `pinnedScalars`.
`OperandRolesFor` (`validate.go:131-154`): map `name -> generation.OperandRole` từ `bs.APIsByFile`, chỉ chấp nhận `Space ∈ {"prop","event"}` và `Position >= 0`, phát lỗi nếu conflicting role hoặc thiếu API role.

### 3.5 `emit/dependency.go` — Decl dependency closure & ScriptManifest

```go
type DependencyRow struct {
	Scripts          []string
	ComponentItems   []uint64
	PartialPropItems map[string][]uint64
	EnumItems        []uint64
	EventItems       []uint64
}

type ScriptManifest struct {
	ScriptDepend        map[string]DependencyRow
	ModuleDepend        []string
	ForceExportScripts  map[string][]string
	GraphID2Path        map[string]string
	ElementEnumValueIDs map[string]json.RawMessage
}
```

(`dependency.go:19-33`) — **EXTERNAL CONTRACT** (Studio đọc `ScriptManifest.json`; so sánh canonical ở `backend/parity.go:439-476,720-794`).

`buildDependencyIndex(asms, e, ids)` (`dependency.go:62-108`):

- seed từ editor snapshot: `e.Components` → `compPaths[id]=""`; `e.Events` → `eventPaths[signature.ID]=""`; `e.Props` → `d.props[id] = propertyEdge{p.Owner, p.Name, p.Component}`, `compPaths[p.Owner]=""`; `e.EnumTypes` → `enumPaths[id]=""`.
- duyệt assemblies: `tree := wire.MsgFirst(asm, 1)`; `TypeComp` (field 3): bỏ qua nếu `ids[TupleSpace][owner] != ""`; `d.compPaths[owner] = file`; với mỗi `pid` packed ở `TypeComp.Props` (field 2): `ownerName := ids[TypeSpace][owner]`, `name, ok := strings.CutPrefix(ids[PropSpace][pid], ownerName+".")`; conflicts → `fmt.Errorf("conflicting property binding %d for component %s", pid, ownerName)` (`dependency.go:89-96`).
- `EnumType` từ `asm.V[2]` → `d.enumPaths[EnumType.TypeID]=file`; `CustomEvent` từ `asm.V[3]` → `d.eventPaths[CustomEvent.ID]=file`.

`dependencyIndex.graphRow(g, roles, e, facts)` (`dependency.go:110-252`):

- `addProperty` (`dependency.go:114-132`, nguyên văn):

```go
		// Native stable properties have a signed mirror identity. They
		// still need a binding, but are outside PartialPropItems.
		if int64(id) < 0 && owner == 0 && d.propertyNames[id] != "" {
			return nil
		}
```

Sau đó kiểm tra `d.props[id]` tồn tại và `owner == 0 || owner == p.owner`; nếu `p.owner >= e.Profile.Profile.Floor` → `comps[p.owner] = true`; thêm vào `props[p.owner][id]`.

- Từ `facts` (`dependency.go:134-163`): `facts.Events` phải có declaration (`d.eventPaths`), `facts.Properties` phải có owner != 0, `facts.Enums` với `id >= Floor`, `facts.Components` với `id >= Floor` và (`d.compPaths` hoặc `d.enumPaths`).
- `visit(m, schema, parent)` (`dependency.go:164-220`):
  - `schema == "Rule"`: `Rule.EventType` (field 1) nếu có trong `d.eventPaths` → `events[id]=true`.
  - `op := FuncCaller.Type` (field 3); với mỗi field/value `*wire.Msg`: nếu `schema=="FuncCaller"` thì role = `roles[op]` khi `field == FuncCallerFieldParams (4)` và `special.Position == i`, else `OperandRole{}`; đệ quy `wire.Schemas[schema][field].Sub`.
  - Với `uint64` / `[]uint64`: nếu `wire.IDFields[FieldKey{schema,field}] == "type"` (`bind.TypeSpace`) và `d.compPaths[id]` tồn tại và `id >= Floor` → `comps[id]=true`.
  - Đặc biệt `schema == "VarValue" && field == VarValueFieldInt64Value (17)` (`dependency.go:202-215`): `parent.Space == "prop"` → `addProperty(id,0)`; `parent.Space == "event"` → phải có `d.eventPaths[id]` else `"event operand %d has no declaration"`, rồi `events[id]=true`.
- Kết quả: `row.ComponentItems = sortedIDs(comps)`, `EnumItems`, `EventItems`; `row.PartialPropItems[strconv.FormatUint(owner,10)] = sortedIDs(ps)` (**owner key là decimal string**); `row.Scripts` = blob IDs từ `e.BlobID(path)` cho components/enums/events có path != "", cộng `imports[file]` ở `bundle.go:515`, sort + compact (`dependency.go:233-251`, `bundle.go:515-520`).
- `newManifest()` (`dependency.go:263-268`) khởi tạo 4 map rỗng.

### 3.6 `emit/files.go` — MaterializeFiles & manifest IO

`MaterializeFiles` (`files.go:11-60`, nguyên văn comment `11-13`):

```go
// materializeFiles encodes the compiled graph/assembly blobs and the
// ScriptManifest into the in-memory Studio output tree. It performs the
// same pre-write checks the disk path performs and never writes files.
```

Checks fail-closed (`files.go:15-30`): `len(b.Diagnostics) != 0`, `len(b.graphs) == 0`, `buildDependencyIndex`, `validatePropertyRows`, `validateGraphLinks`.
Với mỗi file trong `b.assemblies` (suffix `.fccb`) và `b.graphs` (không suffix): `id := b.Editor.BlobID(file)`; `bytes := group.encoded[file]` hoặc `wire.EncodeCandidate(m, group.schema)`; **`files[id+group.suffix] = wire.WrapBlob(bytes)`** (`files.go:31-53`).
Manifest: `json.MarshalIndent(b.manifest, "", "  ")` + `'\n'`, lưu tại `ScriptManifest.json` (`files.go:54-59`).

```go
// ScriptManifestFileName is the Studio-visible manifest file name.
const ScriptManifestFileName = "ScriptManifest.json"
```

(`files.go:62-63`).
`SourceKeyFromDisplay(p)` (`files.go:73-78`): replace `\`→`/`, trim `"./"`, trim `"Assets/"` — dùng trong parity để map path về source-relative key.

### 3.7 `emit/links.go` & `emit/editorlink.go` — Graph link validation

`links.go:17-19` (nguyên văn):

```go
// Check registration, import edge and declaration independently of
// the binder. A valid graph ID alone does not authorize another graph's
// property or function declaration.
```

`validateGraphLinks` (`links.go:20-73`): xây `members[id]` từ mỗi graph:

- `functions[FuncCaller.ID (1)] = FuncCaller.Name (2)` từ `Graph.Functions` (4)
- `fields[VarDef.ID (1)] = true` từ `Graph.Variables` (3)
  Dùng `bind.WalkCallers(g, "Graph", ...)` với `op ∈ {OpInvokeGraphFunc, OpStartGraphFunc, OpGetGraphField, OpSetGraphField}`; `p := FuncCaller.Params (4)`, bắt buộc `len(p) >= 3` (`"incomplete graph link"`):
- `to := wire.MsgStr(p[1], VarValue.StringValue (7))` — target graph ID
- `at := wire.MsgStr(p[2], VarValue.StringValue (7))` — member name
- Nếu `b.Editor.GraphIDs[to]` (external EditorGen graph): phải **không** có `b.manifest.GraphID2Path[to]` và không nằm trong `row.Scripts` (`"external graph registration appears in project inventory"`), rồi `validateEditorGraphLink(op, ext, at, p[0])`.
- Nếu graph nội bộ: `members[to]` tồn tại, `GraphID2Path[to] != ""`, và (`to == from` hoặc `row.Scripts` chứa `to`); nếu `fn` → `name := strings.TrimPrefix(FuncCaller.Name, "Invoke ")`, phải khớp `target.functions[at]`; else `target.fields[at]` phải true.

`validateEditorGraphLink` (`editorlink.go:12-19`):

```go
	host := wire.MsgFirst(receiver, wire.VarValueFieldFuncValue)
	hostOp, _ := wire.MsgVar(host, wire.FuncCallerFieldType)
	if op != bind.OpGetGraphField || !target.FieldIDs[fieldID] || hostOp != bind.OpGlobalEntity ||
		wire.MsgStr(host, wire.FuncCallerFieldName) != "Invoke GetGlobalEntity" || len(wire.MsgList(host, wire.FuncCallerFieldParams)) != 0 {
		return fmt.Errorf("invalid external graph field reference")
	}
```

→ External graph link chỉ hợp lệ ở dạng `GetGraphField` trên `Invoke GetGlobalEntity` không params, field ID phải nằm trong `EditorGraph.FieldIDs`.

### 3.8 `emit/bundle.go` — GenerateBundle pipeline & L2 cache (INTERNAL)

`L2GraphCacheVersion = "fcg-l2-graph-v2"`, `L2AllocatorVersion = "stable-id-v1"` (`bundle.go:61-66`, comment `// L2 cache format versions (shared with the incremental store in / internal/compiler until V2-5; single source here)`). `GraphCacheEntry` (`bundle.go:68-78`) chứa `File, SourceDigest, InterfaceDigest, GraphBytes, Row, Facts, Derived`; `GraphCacheStats` (`80-83`), `GraphCache` interface (`85-91`). `BundleInput` (`95-108`).

`GenerateBundle` (`bundle.go:110-605`) — sequence **load-bearing cho ID allocation**:

1. `b.Alloc = alloc.AllocateWithEditor(alloc.Index{Files: idx.Files, Order: idx.Order}, e.Profile.Symbol.Seed, EditorAllocInput(e))` (`bundle.go:130`).
2. `bind.ResolveElementEnums(idx, bs, e, registry)` → `b.Alloc.SetElementWitnesses` (`bundle.go:139-146`).
3. Vòng `idx.Order` (`bundle.go:154-201`): thu thập `imports`, `modules`, `projectImports`, `l2Unsafe`, `sourceDigests`; parse errors → `b.Diagnostics[file+":parse"]`; emit assembly + `wire.EncodeCandidate(asm, "Assembly")`; capture `TypeOperandPlans[file]`.
4. `bind.AssemblyBindings(b.assemblies)` → `bind.BindEditorIDs` → `BindAssemblyGenerics` → `bind.BindBuiltinPropertyNames` → `buildDependencyIndex` (`bundle.go:202-218`).
5. `ModuleDepend` sorted, `ScriptDepend[id] = DependencyRow{Scripts: sortedCompact(imports[file])}` cho import-only files (`bundle.go:219-236`).
6. `globalDigest = L2GlobalDigest(...)` nếu `graphCache != nil` (`bundle.go:237-246`, comment tại `237-242` nguyên văn):

```go
	// Build stable digests once. Logic-only graph body edits keep this
	// unchanged while changing only the edited graph's source digest.
	// globalDigest captures env/identity (no decls). Per-graph dep digest
	// captures only imported assembly bytes + declaration signatures of the
	// graph's own file and transitively imported project files. Any global env
	// change misses (fail-closed); unrelated decl/assembly changes do not.
```

7. Cache lookup song song (`bundle.go:248-303`): `cacheDigest := globalDigest + "\x00" + asmDep + "\x00" + declDep`; `item.key = graphCacheKey(cacheDigest, file, fi.SourceDigest)`; validate `b.Alloc.ValidateL2Derived(entry.Derived)` → `decodeL2GraphMessage` → assign `item.hit`, `item.hitGraph`.
8. Restore derived types **theo canonical file order** (`bundle.go:305-330`), rollback nếu conflict.
9. Bind graph files miss (`bundle.go:333-398`, nguyên văn `333-336`):

```go
	// Bind every graph file without a valid cache entry first. Binding
	// resolves names/scopes and records per-file facts but allocates no
	// derived type IDs, so the symbol phase below can assign IDs in canonical
	// file order before any lowering.
```

10. Symbol resolution & typemap freeze (`bundle.go:400-410`): `bind.ResolveBoundGraphTypes` cho mỗi miss theo `items` order → `bind.PreInternAssemblyFieldTypes` → `b.Alloc.FreezeTypes()`.
11. Lowering song song sau freeze (`bundle.go:412-463`, nguyên văn `412-415`):

```go
	// Lowering runs after the type table is frozen, so workers only read
	// shared symbols and write file-local facts/unresolved maps. The main
	// goroutine later merges results in canonical ordering, mixing cached
	// hits and freshly lowered misses.
```

Mỗi job: `bind.LowerGraphFile` → `wire.EncodeCandidate(g, "Graph")` → `d.graphRow(...)`. 12. Merge canonical (`bundle.go:467-555`): kiểm tra `e.BlobID(file) == wire.MsgStr(g, GraphFieldID)` (`"graph identity does not bind to path"`), `GraphID2Path[id] = displayPath(file)` (`"graph ID collision"`), `needsForceExport` static graph có event member (`bundle.go:609-621`) → `ForceExportScripts[id] = []string{id}`, cộng imports vào `row.Scripts`, `ScriptDepend[id] = row`, `TypeOperandPlans` capture, chuẩn bị `pendingStores`. 13. `MissingTypes` → diagnostics (`bundle.go:556-560`); `ElementEnumValueIDs[strconv.FormatUint(kind,10)]` = sorted JSON scalar values (`bundle.go:561-572`); `ids.Bind(TypeSpace, t.ID, "struct:"+t.Key)` cho mọi derived type (`bundle.go:573-577`); `Exceeded` → `"ID space exhausted"`; `validateGraphLinks` → `b.Diagnostics["graph-link:..."]`; store L2 nếu không có diagnostics (`bundle.go:578-603`).

Các digest helpers (đều dùng `blobcodec.Writer` + SHA-256, internal cache-only):

- `EditorAllocInput` (`bundle.go:697-707`): `Reserved`, `TupleAssembly`, `Floor`.
- `L2GlobalDigest` (`bundle.go:709-840`, comment `709-714` nguyên văn):

```go
// L2GlobalDigest hashes environment inputs that can affect any graph:
// build identity, EditorGen/toolchain/profile, dialect features, operand roles,
// element witnesses, and ALL non-graph (.fcc/.fcgt) declaration signatures.
// Non-graph decls are treated as global (fail-closed) because graphs may
// reference them without explicit project-graph imports. Graph (.fcg) decls are
// handled per-graph via L2DeclDepDigest for dependency-precise invalidation.
```

Hash tuần tự: version tags, 12 `identity` strings, `Seed`, `EffectiveSeed`, `Debug`, `Optimize`, `EditorGenDigest`, `EditorGenFileCount`, 3 contract bools, sorted `e.Files`, `alloc.SeedEff`, sorted `ElementsTable`, `ElementStorageTable`, sorted role IDs, rồi **mọi non-`.fcg` declaration signatures** (`L2GlobalDigest` bỏ qua `.fcg`).

- `L2AssemblyDepDigest` (`bundle.go:842-868`): sorted unique module names + SHA-256 assembly bytes.
- `l2ProjectImportClosure` (`bundle.go:870-884`): transitive project imports, sorted.
- `L2DeclDepDigest` (`bundle.go:886-966`, comment `886-888` + dòng `942` `// BodyHash excluded (logic-only).`).
- `L2AllDeclDigest` (`bundle.go:968-1040`), `L2InterfaceDigest` (`bundle.go:1042-1050`), `decodeL2GraphMessage` (`bundle.go:1052-1070`), `graphCacheKey` (`bundle.go:1087-1090`).

`validatePropertyRows` (`bundle.go:636-653`, comment `636-637`):

```go
// This verifier validates bound pairs independently of the emitter's type
// resolver. The manifest cannot switch a property to an unrelated owner.
```

`propertyRows` (`bundle.go:623-634`) chỉ dùng trong test/diagnostic. `sameElementValues`, `elementValueKeys` (`bundle.go:655-691`) so sánh `ElementEnumValueIDs` theo scalar keys.

### 3.9 `emit/profile.go` — Telemetry (INTERNAL)

`Profile` (`profile.go:10-17`): `started`, `stages`, `Counts`; `StartProfile()` (`19-26`) đọc `FC_COMPILER_PROFILE`, trả `nil` nếu rỗng → mọi method nil-safe no-op (`Start`, `Record`, `Merge`, `Report` ở `profile.go:28-67`). `Report()` in một dòng JSON `fc-compiler-profile {...}` ra stderr.

---

## 4. `compiler/internal/ir` — Bound IR vocabulary (INTERNAL)

`ir/ir.go:1-8` (nguyên văn):

```go
// Package ir owns the bound intermediate representation vocabulary:
// statements, functions, calls, operands and the small record types
// they compose (wave V2-3d). Bind constructs these values from syntax
// trees; emit lowers them to wire messages. The types are pure data -
// all behavior (binding, lowering, type resolution) stays in
// internal/compiler until the bind zone extraction (V2-3e), so this
// package depends only on syntax, loader and alloc vocabulary.
```

→ **Không có wire field number nào trong IR**; mọi field dưới đây là internal representation. Hướng 2 tự do thay thế hoàn toàn bằng typed AST/IR theo `docs/ARCHITECTURE.md:15`.

### 4.1 Bảng node/field IR đầy đủ

| Type               | `path:line`        | Fields                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | Comment WHY/invariant (nguyên văn)                                                                                                                                                     |
| ------------------ | ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Block`            | `ir/ir.go:16-19`   | `[]StatementIR`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | `// Block is a bound statement sequence: resolved operands and lexical / slot identities. Wire lowering never walks its syntax or modifies a value scope.`                             |
| `StatementIR`      | `ir/ir.go:21-31`   | `Local *LocalIR`, `Assignment *AssignmentIR`, `Call *CallIR`, `Result *TypedOperand`, `Control *ControlIR`, `Pos string`, `Jump string`                                                                                                                                                                                                                                                                                                                                                                                                                         | `// StatementIR is one bound statement: exactly one of Local, Assignment, / Call, Result or Control is set (Jump marks loop break/continue).`                                          |
| `LocalIR`          | `ir/ir.go:33-40`   | `Pos`, `Type syntax.SourceType`, `Value TypedOperand`, `Declaration string`, `StorageID uint64`                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | `// LocalIR is a bound local variable declaration.`                                                                                                                                    |
| `FunctionIR`       | `ir/ir.go:42-52`   | `Name`, `Pos`, `Result syntax.SourceType`, `Params []syntax.Param`, `Body Block`, `EventID *uint64`, `ParamIDs []uint64`, `ResultID uint64`                                                                                                                                                                                                                                                                                                                                                                                                                     | `// FunctionIR is one bound function, anonymous function or event rule.`                                                                                                               |
| `AssignmentIR`     | `ir/ir.go:54-66`   | `Pos`, `Assignment`, `Value TypedOperand`, `Index *CollectionReadIR`, `Field *GraphFieldIR`, `Property *PropertyIR`, `PropertyMode int64`, `Symbol *ValueSymbol`, `Call *CallIR`, `Locals []LocalIR`                                                                                                                                                                                                                                                                                                                                                            | `// AssignmentIR is a bound assignment / self-modify / property write.`                                                                                                                |
| `CallMode`         | `ir/ir.go:68-77`   | `CallExpression=0`, `CallStatement=1`, `CallStart=2`, `CallWait=3`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | `// CallMode distinguishes expression calls from statement calls and / start/wait launch modes.`                                                                                       |
| `CallIR`           | `ir/ir.go:79-89`   | `Target loader.Callable`, `Result syntax.SourceType` (`// effective result of the operation, independent of mode`), `ResultID uint64`, `Position`, `Operands []TypedOperand`, `Mode`, `Receiver *TypedOperand`, `Indirect *TypedOperand`                                                                                                                                                                                                                                                                                                                        | `// CallIR is a bound call with its resolved operands and result type.`                                                                                                                |
| `StorableKind`     | `ir/ir.go:91-97`   | `LocalSlot=1`, `GraphField=2`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | `// StorableKind classifies a resolved value's storage.`                                                                                                                               |
| `ValueSymbol`      | `ir/ir.go:99-109`  | `Kind`, `Owner`, `Name`, `Typ`, `Position`, `Slot int`, `Source syntax.SourceType`                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | `// ValueSymbol is a resolved value with declaration identity, not just / a spelling.`                                                                                                 |
| `ValueScope`       | `ir/ir.go:111-116` | `Parent *ValueScope`, `Values map[string]ValueSymbol`, `BaseSlot int`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | `// ValueScope is a lexical scope chain of resolved values.`                                                                                                                           |
| `TypedOperand`     | `ir/ir.go:133-165` | `Typ`, `Position`, `Source`, `Symbol ValueSymbol`, `Literal string`, `List []TypedOperand`, `Entries []MapEntry`, `Event uint64`, `OutName`, `Enum *alloc.EnumValue`, `EnumBase`, `TypeValue *TypeLiteral`, `PropertyValue uint64`, `FunctionValue *FunctionValue`, `GraphRef`, `EnumLocal uint64`, `ElementEnum uint64`, `Property *PropertyIR`, `GraphField *GraphFieldIR`, `CollectionRead *CollectionReadIR`, `IsNil`, `NilCast`, `ComponentView uint64`, `Call *CallIR`, `Operator *OperatorIR`, `LocString *LocStringIR`, `DefaultValue`, `Entity string` | `// TypedOperand is one bound operand value: a symbol, literal, call / result, collection read, property reference or composite value, / discriminated by which payload field is set.` |
| `MapEntry`         | `ir/ir.go:167-171` | `Key, Value TypedOperand`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | `// MapEntry is one key/value pair of a bound map literal.`                                                                                                                            |
| `LocStringIR`      | `ir/ir.go:173-177` | `Text, Arguments TypedOperand`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | `// LocStringIR is a bound localized-string literal.`                                                                                                                                  |
| `CollectionReadIR` | `ir/ir.go:179-187` | `Family`, `Typ`, `Position`, `Base`, `Key`, `Source`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | `// CollectionReadIR is a bound collection element read.`                                                                                                                              |
| `GraphFieldIR`     | `ir/ir.go:189-202` | `GID`, `Member`, `Typ`, `Position`, `QualifierPosition`, `SelectorPosition`, `MemberPosition`, `Receiver *TypedOperand`, `Source`, `External`, `Self`                                                                                                                                                                                                                                                                                                                                                                                                           | `// GraphFieldIR is a bound cross-graph field reference.`                                                                                                                              |
| `PropertyIR`       | `ir/ir.go:204-213` | `Component`, `Member`, `Position`, `Source`, `ID uint64`, `Receiver TypedOperand`, `ReadOnly`                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | `// PropertyIR is a bound component property reference.`                                                                                                                               |
| `ControlKind`      | `ir/ir.go:215-223` | `BranchControl=1`, `WhileControl=2`, `IndexControl=3`, `RangeControl=4`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | `// ControlKind classifies bound control flow.`                                                                                                                                        |
| `ControlIR`        | `ir/ir.go:225-234` | `Kind`, `Pos`, `Values []TypedOperand`, `Vars []ValueSymbol`, `Body Block`, `Arms []BranchIR`, `Valid`                                                                                                                                                                                                                                                                                                                                                                                                                                                          | `// ControlIR is a bound if/while/for statement.`                                                                                                                                      |
| `BranchIR`         | `ir/ir.go:236-242` | `Condition TypedOperand`, `Body Block`, `Pos`, `Valid`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | `// BranchIR is one arm of a bound branch statement.`                                                                                                                                  |
| `BinaryOperator`   | `ir/ir.go:244-248` | `Op uint64`, `Selector int64`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | `// BinaryOperator is a pinned wire operator selector.`                                                                                                                                |
| `OperatorIR`       | `ir/ir.go:250-258` | `Binary BinaryOperator`, `Pos`, `Left`, `Right TypedOperand`, `Not`, `Concat`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | `// OperatorIR is a bound binary/unary operator expression.`                                                                                                                           |
| `VectorABI`        | `ir/ir.go:260-266` | `Constructor string`, `Axes map[string]VectorAxisABI`, `Binary map[string]string`                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | `// VectorABI is the intrinsic axis/binary operation table for one / vector type, from the pinned Math.fcc mirror.`                                                                    |
| `VectorAxisABI`    | `ir/ir.go:268-272` | `Read`, `Write string`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | `// VectorAxisABI names one axis getter/setter pair.`                                                                                                                                  |
| `VectorAxisIR`     | `ir/ir.go:274-279` | `Base TypedOperand`, `ABI VectorAxisABI`, `Pos`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | `// VectorAxisIR is a bound vector component access.`                                                                                                                                  |
| `TypeLiteral`      | `ir/ir.go:281-290` | `ID uint64`, `Kind`, `Key`, `Spelling`, `Parts []TypeLiteral`, `Component uint64`                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | `// TypeLiteral is a bound type value: a registered type ID or a / structural type the symbol pass interns before serialization.`                                                      |
| `FunctionValue`    | `ir/ir.go:292-297` | `Graph`, `Slot int`, `Receiver *TypedOperand`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | `// FunctionValue is a bound function reference value.`                                                                                                                                |

### 4.2 IR methods — evaluation order invariants (`ir/methods.go`)

- `CallIR.InputReceiver` (`methods.go:9-16`): `Indirect` wins over `Receiver` (`// ... when / the call is indirect or method-shaped`).
- `CallIR.InputPrefix(args)` (`methods.go:18-25`): `// InputPrefix returns the operands evaluated before args (the receiver / operand when present), matching bind order.` → `[receiver, args...]`.
- `TypedOperand.OutputDeclarations()` / `walkOutputDeclarations` (`methods.go:27-77`, nguyên văn `27-29`):

```go
// OutputDeclarations yields the out-parameter operands spelled inside
// op, in evaluation order. Outputs become visible after evaluating
// the call's input operands.
```

Thứ tự: `Call` → visit receiver rồi `ir.Operands...`, sau đó yield mọi `arg.OutName != ""` (`methods.go:44-54`); `Operator` → Left, Right; `Property` → Receiver; `GraphField` → Receiver; `CollectionRead` → Base, Key; `FunctionValue` → Receiver; `LocString` → Text, Arguments; `List` → từng item; `Entries` → Key, Value.

- `TypedOperand.HasRuntimeValue` (`methods.go:79-85`): `Symbol.Kind != 0 || Call != nil || Property != nil || GraphField != nil || CollectionRead != nil || Operator != nil || Entity != ""`.
- `TypedOperand.IsEntity` / `isEntityType` (`methods.go:87-96`): `typ == "entity" || (HasPrefix("entity<") && HasSuffix(">"))`, hoặc `Enum != nil && isEntityType(EnumBase)`; comment `// The string check mirrors the compiler-side isEntity helper exactly.` — **đây là nợ stringly-type cần thay bằng typed type trong Hướng 2**.
- `TypeLiteral.RecordComponents` (`methods.go:98-107`): fold `Component` và mọi `Parts` vào `alloc.Facts.Components`.

Test pins: `ir/ir_test.go:11-72` (`TestOperandRuntimeValueAndEntity`, `TestCallPrefixAndOutputDeclarations`, `TestRecordComponents`, `TestValueScopeChain`).

---

## 5. `compiler/internal/generation` — Generation identity, registry, roles, EditorGen fingerprint

### 5.1 `generation/config.go` — EXTERNAL CONTRACT

`config.go:3-13` (nguyên văn):

```go
// Generation-identity path/name constants shared by compiler, snapshot and
// the independent validator. Values are an external contract with the
// editor and on-disk snapshots.
const (
	EditorGenSymbolName = "EditorGenSymbol.json"
	ExtFCCB             = ".fccb"

	// RegistrationIDPrefix keeps the compiler's (mis)spelling,
	// REGISTERATION, in generated files; do not "correct" it.
	RegistrationIDPrefix = "EDITOR_GEN_RESOURCE_REGISTERATION_ID"
)
```

### 5.2 `generation/context.go` — Pinning & hashes

Comment `context.go:13-16`:

```go
// Reviewed toolchains are data. A matching executable alone is insufficient:
// the compiler loads the sibling .fcc tree before compiling the project.
// Review data itself lives in the dialect package; this package pins a
// generation context from an explicit reviewed profile list.
```

Types (`context.go:18-42`): `Toolchain{Compiler, Libraries, Mirror, MetaTypeMap}`, `Compatibility{Toolchain, Version, Schema, Adapter, Floor uint64, Roles map[string]OperandRole}`, `OperandRole{Space string, Position int}`, `Context{Exe, Profile, ProfileHash, Registry, Encoded, RegistryHash, Symbol}`, `SymbolIdentity{Seed uint64, Stable, Volatile string}`.

- `DigestBytes` = SHA-256 hex (`context.go:44`); `JsonDigest` = `DigestBytes(json.Marshal(v))` (`46-52`).
- `ReadIdentity(eg)` (`54-68`): đọc `EditorGenSymbol.json`, require `NameSpace.UIDSeed != nil && *UIDSeed <= 1<<53-1` else `invalid_uid_seed`; lấy `SymbolFingerprintParts` rồi `SymbolPartsParseable` else `invalid_symbol`.
- `ReadToolchain(exe)` (`70-115`): `Compiler = HashFileHex(exe)`, walk sibling `.fcc` → `Libraries = JsonDigest(hashes of relative path→SHA256)`, `Mirror = DigestBytes(BuiltinSymbol.json)`, optional `UGCMetaTypeMap.bytes`.
- `pinCache` (`117-128`, nguyên văn `124-127`):

```go
// The generation context is immutable once pinned. Reusing it for identical
// toolchain/profile/EditorGen content avoids re-harvesting declarations in
// the same process, while the caller still re-reads and hashes the input
// files around Verify to detect drift fail-closed.
```

- `NewGenerationFromProfiles` (`130-174`): match `profiles[i].Toolchain == tc` (ambiguous → `ambiguous_profile`), bắt buộc `Adapter == "fcc-v1"`, `Schema != ""`, `Floor != 0` else `unreviewed_toolchain`; cache key = `{exe, toolchain, profileHash, symbol}`; `encoded = json.Marshal({Profile, Registry})`; `RegistryHash = DigestBytes(encoded)`.

### 5.3 `generation/registry.go` — Builtin harvest & operand roles

`Registry` (`registry.go:14-26`): `APIEntry{ID, Owner, Name, Signatures []Declaration}`, `Registry{Types, Events, Enums map[uint64]string, TypeAliases map[uint64][]string, APIIDs map[uint64]bool, Properties map[int64][]string, APIs map[string]APIEntry, Roles map[string]OperandRole}`.
`APIKey(id, name)` = `U64s(id) + "|" + name` (`registry.go:28-29`).
`HarvestRegistry(files, mirror, p)` (`registry.go:35-162`):

- parse `BuiltinSymbol.json` → `FileSpaces[]` với `Components[] {ID int64, Name, Props[]}`, `Events/APIs/Enums []symbol`.
- `put` (`57-66`): bỏ `id < 0 || name == ""`; nếu ID trùng tên khác → đặt `name=""` (alias conflict) nhưng **vẫn giữ key** (`index[k]=name`) để `Context.StableOperand` nhận diện map presence.
- `Components`: `r.Types[v.ID]=v.Name`, `TypeAliases[v.ID]` append name, `Properties[prop.ID]` append `v.Name+"."+prop.Name`.
- `APIs`: `a.ID <= 0` bỏ qua; `APIIDs[uint64(a.ID)]=true`; `r.APIs[APIKey(...)]=APIEntry{..., decls[a.Name]}`; trùng key khác owner → `APIEntry{}`.
- `inferOperandRole(a)` (`registry.go:164-189`, nguyên văn `164-166`):

```go
// inferOperandRole derives canonical operand positions from a library
// signature: EventID and PropID parameters carry IDs that are renumbered by
// every compilation and therefore need a canonical name binding.
```

Quét `d.Params`: `"EventID"` → `Space="event"`, `"PropID"` → `Space="prop"`; conflict position → error.

- Profile roles bổ sung (`registry.go:124-142`, nguyên văn `124-125`):

```go
	// Reviewed profile roles supplement signatures (for APIs whose declaration
	// is not shipped in a library .fcc) and must agree with inferred roles.
```

Bắt buộc `Space ∈ {"event","prop"}`, `Position >= 0`, API tồn tại, không drift.

- Event signature check (`registry.go:143-156`): API có role `event` phải có ít nhất 1 declaration và `d.Params[role.Position] == "EventID"` (comment `// missing event declaration` / `// event signature drift`).

`Context` accessors (`registry.go:191-254`, nguyên văn `191-197`):

```go
// The registry accessors below are the pin boundary: production pins
// exactly one immutable generation context per invocation
// (runProfiled, CAS before any worker starts), so helpers that already
// hold the context use its methods, while deep callers without one
// (canon/transform/walk visitors) go through the delegating package
// functions. A nil context fails closed everywhere except protectedID,
// where unpinned means "protect everything".
```

- `ScalarNames()` = `Registry.Types` (nil → empty map); `Roles()` = `Registry.Roles`; `RoleOf(f)` (`212-216`): trim `"Invoke "` rồi `"Entity."` từ `FuncCaller.Name`, lookup `Roles()[name]`.
- `ReservedID(id)` (`218-226`, nguyên văn `218-220`):

```go
// A registered compiler has a reserved domain below the allocator floor.
// The interval from the floor to UIDSeed may contain editor-owned partials
// that still require owner and manifest checks, never blanket identity.
```

→ `id < c.Profile.Floor`.

- `StableOperand(space, id)` (`228-246`): `int64(id) < 0 || id == 0` → true (signed mirror / object); `"event"` → `Registry.Events[id]`; `"prop"` → `len(Registry.Properties[int64(id)])>0`; `"sigtype"` → `APIIDs[id]`; else `TypeAliases[id]` hoặc `Enums[id]`.
- `OwnerMatches(owner, name)` (`248-254`): `slices.Contains(Registry.TypeAliases[owner], name)`.

### 5.4 `generation/validate.go` — callerKindTag, sentinels, signature validation

`callerKindTag` (`validate.go:80-90`, nguyên văn):

```go
// callerKindTag reports the fixed FuncCaller.Type values the compiler
// stamps on project calls: 55/56 = func-point variable call, 1012/1013 =
// global/entity, 1014/1015 = local. They are binary constants of the
// pinned profile, never generation-allocated.
func callerKindTag(id uint64) bool {
	switch id {
	case 55, 56, 1012, 1013, 1014, 1015:
		return true
	}
	return false
}
```

`ValidateGraphSignatures` (`validate.go:92-98`, nguyên văn `92-97`):

```go
// ValidateGraphSignatures resolves every signature-space reference in a
// graph. Call-site Type fields must be a registry API ID, a caller-kind
// tag, or a named func-point type; return/parameter types must resolve
// by name (sentinels ^uint64(1)/^uint64(0) are the compiler's void/none
// encodings). Declared functions skip the Type check: anonymous func-point
// types have no name to resolve and are covered by the remap plan.
```

`resolveType` (`validate.go:109-132`): chấp nhận `^uint64(1)`/`^uint64(0)`, `GenMaps.TypeByID`, `ctx.ScalarNames()`, `TypeAliases`, `EnumByTID` map presence, `Registry.Enums` map presence, hoặc `!ctx.ReservedID(id)`; comment `116-125` giải thích alias/enum blank-name conflict (`SoundEffectType/SoundEffects share ID 31`).
`check(f, declared)` (`validate.go:133-156`): `FuncCaller.Type` (field 3) bắt buộc `APIIDs || callerKindTag || TypeByID`; `ReturnType` (field 9), `ParamTypes` packed (field 7), `DefParamInfos[].Type/OutType` (fields 2/3) qua `resolveType`. Duyệt `Graph.Functions` với `declared=true`, `Graph.Rules[].CallerData` với `declared=false`.

`PartialFields` (`validate.go:12-78`): `EditorDeclarations{Components, Enums, Events, Properties PartialFields, Graphs map[string]map[string]bool}`; `ParsePartialFields` chỉ chấp nhận duy nhất `file.Path == "EditorGenLib.fcc"`, owner ID/name unique, prop ID/name unique, comment `24-25`:

```go
// Partial fields on built-in components are declared in EditorGenLib.
// Bare names such as Arg0 are not unique, so the component is kept.
```

### 5.5 `generation/graphwalk.go` — Grafted field numbers

Comment `graphwalk.go:5-6`: `// Protobuf field numbers for the graph shapes consumed by signature / validation. Values mirror the compiler's wire schema.`
Constants `graphwalk.go:7-30` (khớp `compwire/access.go`): `graphFieldRules=2`, `graphFieldFunctions=4`, `ruleFieldCallerData=2`, `funcCallerFieldName=2`, `Type=3`, `Params=4`, `SubCallerData=5`, `ParamTypes=7`, `DefParamInfos=8`, `ReturnType=9`, `funcDefParamFieldType=2`, `OutType=3`, `varValueFieldListValue=2`, `FuncValue=3`, `MapValue=14`, `mapValueFieldKeys=1`, `Values=2`.
`WalkFuncTree` (`48-68`): callback f, rồi `Params` → `WalkVVTree`, rồi `SubCallerData` → `WalkFuncTree(s,false)`.
`WalkVVTree` (`70-99`): `ListValue` → `FuncValue` → `MapValue.Keys` → `MapValue.Values`.

### 5.6 `generation/manifest.go` — Blob path & resource key IDs

`BlobSourcePath(name)` (`manifest.go:12-27`, nguyên văn `12`):

```go
// The blob name contains a compiler prefix before the base64 source path.
```

Bỏ suffix `.fccb`, pad `=` đến bội 4, `base64.StdEncoding.DecodeString`, cắt từ chỉ số `"./"` đầu tiên (nếu có). Dùng trong `backend/parity.go:727,734` để decode `ScriptManifest.json` keys về source path.
`ResourceKeyIDs(dir)` (`manifest.go:29-69`, nguyên văn `29-30`):

```go
// Resource graph keys can be absent from the compiler TypeMap. Only
// empty EResKey declarations with a unique positive ID and name qualify.
```

Đọc `EditorGenSymbol.json`, chọn `fs.Path == "EditorGenLib.fcc"`, `e.ID > 0`, `strings.HasPrefix(e.Name,"EResKey") && len > len("EResKey")`, `e.Items != nil && len(e.Items)==0`, rồi loại nếu `counts[id] != 1 || names[name] != 1`.

### 5.7 `generation/symbolparts.go` — EditorGen stable/volatile split (EXTERNAL CONTRACT)

Comment `symbolparts.go:13-14`:

```go
// EditorGenSymbol.json fingerprint parts: a stable projection plus a
// volatile generation token. The split replaces runtime stock probing.
```

Constants `SymbolStableUnparseable="stable:unparseable"`, `SymbolGenerationUnparseable="generation:unparseable"` (`16-19`); `symbolMemberCollections = ["Props","Funcs","Vars","Items","Params","Members","APIs"]` (`24`).
`isEResName` (`63-65`): `strings.HasPrefix(name,"ERes")`; `isVolatileSymbolName` (`67-71`): `ERes*` hoặc `name=="Res"` (comment `67-68`: `// isVolatileSymbolName matches every entry whose ID the editor / rerandomizes per regeneration: ERes*, EResKey* and the Res graph.`).
`SymbolFingerprintParts(data)` (`73-192`, nguyên văn `73-78`):

```go
// SymbolFingerprintParts splits EditorGenSymbol.json content into a stable
// projection and a volatile generation token. ERes entries never
// contribute IDs to the stable half; their values are sorted. The suffix
// normalized before parsing keeps a registration-session change from
// changing either identity. Parse failure returns distinct unparseable
// markers that SymbolPartsParseable rejects.
```

- `NormalizeSymbolBytes(data)` (`202-226`): thay mọi `EDITOR_GEN_RESOURCE_REGISTERATION_ID` + `[0-9A-Za-z]*` bằng chính prefix + `'X'`.
- Sort `FileSpaces` theo `(Path, symbolSortKey)`, sort `secNames`, `members`, `entries`, `items`, `tokenPairs` → SHA-256 JSON → `"stable:<hex>"`, `"generation:<hex>"`.
- ERes entries: `{"eres", name, sorted(items)}` (không ID); non-ERes: `{"entry", name, idString, sorted(members)}`; volatile entries đóng góp `[name, idString]` vào `tokenPairs`.
  `SymbolPartsParseable` (`194-200`, nguyên văn `194-196`):

```go
// SymbolPartsParseable reports whether both parts came from a parseable
// symbol (neither empty nor an unparseable fallback). Two identical
// unparseable symbols must never pass as equal.
```

### 5.8 `generation/declarations.go`, `fingerprint.go`, `genmaps.go`

- `declarations(source parser.HandSource, owner string, data []byte) map[string][]Declaration` (`declarations.go:17-68`): extract `KindHeaderFile` → `KindHeaderDecl` → `KindDefineFunc` → `KindFuncHeaderDecl` (`KindQualifiedIdent`, `KindSignature` → `KindParametersWithOut`/`KindParameterWithOutDecl`/`KindDomainType`, `KindResult`). Comment `8-10`:

```go
// Declaration is the signature information needed for a wire operand role.
// The source type parser also handles multiline signatures, default arguments
// and inline function types in the declarations used by the binder.
```

`declarations_test.go:12-44` pins differential parity với ANTLR oracle (`TestDeclarationsMatchANTLROracle`), lưu ý `TokenText-vs-GetText difference` cho generic spacing.

- `HashFileHex(path)` = SHA-256 hex (`fingerprint.go:10-22`).
- `genmaps.go:3-13`: `EnumInfo{Name, Rev map[uint64]string}`, `GenMaps{TypeByID map[uint64]string, EnumByTID map[uint64]EnumInfo}` — input của `ValidateGraphSignatures`.

---

## 6. `compiler/internal/carrier` — OB56 carrier descriptor registry (PINNED EXTERNAL CONTRACT)

`carrier/carrier.go:3-40` (nguyên văn, trích đủ vì là WHY cốt lõi):

```go
// Carrier knowledge for the OB56 type system lives in one descriptor
// registry (D-050, wave V2-2). Before this slice the same facts were
// re-encoded as string switches in at least six places: the wire zero
// (scalarDefault), the source zero literal (scalarZeroLiteral), literal
// classification (primitiveLiteralType), enum carrier inference and
// decoding (enumLiteralCarrier/enumValues), the runtime-cast target list
// (runtimeCastTarget), and the literal encoder (encodeLiteralValue).
// Adding a carrier (bool/string/Color beside int, as happened in the
// past) meant editing every switch consistently.
//
// Each carrierDescriptor now owns its facts exactly once:
//
//   - pinID: the pinned OB56 mirror ID, validated on every builtin load
//     by validateBuiltinScalars (drift fails closed, D-033); hasPin=false
//     means the type is not part of the pinned scalar table.
//   - zeroLiteral/zero: the source-text zero and its wire encoding.
//     zero == nil marks a name that is registered (for pins or cast
//     targets) but is not a value carrier - scalarCarrier never stops
//     there, matching the old scalarDefault == nil behavior.
//   - matchPrimitive: literal classification for operand typing
//     (primitiveLiteralType). Vector literals deliberately have none;
//     bindVectorLiteral handles them structurally.
//   - matchEnum/enumConstraint: enum carrier classification. The int
//     descriptor carries the OB56 int32-range constraint, so enum
//     inference stays a registry lookup instead of a special case.
//   - decodeEnum: per-member enum value decoding with the integer
//     auto-increment state threaded through.
//   - encode: literal text to wire VarValue for encodeLiteralValue.
//   - numeric/boxedInt64: ordering and int64-boxing classification.
//   - runtimeCast: membership in the runtimeCastTarget set.
//   - namedBase: whether enumBaseName reports the carrier name as the
//     enum element type (false for int/string, whose bases are implied).
//
// Adding a carrier for a future dialect means adding one descriptor
// (plus a parity test); no switch elsewhere changes. Type-name checks
// that are about operand typing rather than carrier resolution (for
// example arithmetic operand rules in operators.go) intentionally stay
// where they are.
```

Pinned OB56 mirror IDs (`carrier.go:52-65`, comment `52-53`):

```go
// Pinned OB56 mirror IDs for the carrier types (validated against the
// mirror on every builtin load by the pipeline; drift fails closed).
const (
	pinObject  = 0
	pinBool    = 2
	pinInt     = 3
	pinFloat   = 4
	pinString  = 5
	pinVector3 = 6
	pinVector2 = 159
	pinColor   = 87
	pinInt64   = 108
	pinType    = 1027
)
```

Exported aliases `PinType=1027`, `PinBool=2`, `PinInt=3`, `PinFloat=4`, `PinColor=87`, `PinInt64=108`, `PinObject=0`, `PinVector2=159`, `PinVector3=6`, `PinString=5` (`carrier.go:179-208`).

`carrierDescriptor` (`carrier.go:67-92`) fields: `name`, `pinID`, `hasPin`, `pinRequired`, `zeroLiteral`, `zero func()*wire.Msg`, `matchPrimitive`, `matchEnum`, `enumConstraint`, `encode`, `decodeEnum`, `literalPrefix`, `numeric`, `boxedInt64`, `runtimeCast`, `namedBase`. `literalPrefix` comment `83-85`: `// literalPrefix, when set, makes this descriptor a prefix carrier in / encodeLiteralValue dispatch (Color "#", Vector2{, ...), in registry / declaration order.`

`Registry` (`carrier.go:94-101`, comment `96-100`):

```go
type Registry struct {
	byName map[string]*carrierDescriptor
	// all keeps declaration order, which is load-bearing in two places:
	// literalKind checks matchers in order (bool, string, int, Color,
	// float) and prefix encode dispatch visits Color before the vector
	// Table. Do not sort.
	all []*carrierDescriptor
}
```

→ **Declaration order is a semantic invariant**, không được sort trong Hướng 2 nếu port policy này.

Methods:

- `Lookup`, `IsValueCarrier` (`103-113`: `ok && d.zero != nil`), `ZeroLiteral` (`115-122`, fallback `"0"`), `IsNumeric`, `IsBoxedInt64`, `IsRuntimeCast` (`124-137`).
- `LiteralKind(s)` (`139-148`, order-sensitive `r.all`).
- `EnumLiteralKind(lit)` (`150-169`): empty literal → `("", true)` ("carries no vote"); matcher + `enumConstraint` fail → `("", false)`.
- `Pin` / `Pins()` / `ValidatePins(typesByName)` (`171-237`, fail-closed `builtin scalar %q id=%d, want pinned OB56 id=%d`).
- `ZeroWire(name)` (`239-247`).
- `EncodeLiteral(text, typeText)` (`248-277`): prefix carriers first (`d.literalPrefix != "" && (typeText == d.name || strings.HasPrefix(t, d.literalPrefix))`), then `"true"/"false"` → bool, then explicit `typeText ∈ {"float","int64","BigFloat","string"}`, then `matchStringLiteral`, else `encodeUntypedLiteral`.
- `encodeUntypedLiteral(t)` (`279-290`): `syntax.ParseIntegerLiteral` → nếu ngoài int32 `[-2147483648,2147483647]` → `wire.BoxedInt64Value(uint64(n))` (field 16 + optional 17), ngược lại `wire.VarValueInt(n)` (field 5); nếu `ParseFloat` OK → `wire.VarValueFloat`. **Đây là quy tắc boxing wire quan trọng.**
- `Table` built in `init()` (`292-299`, comment `292-296`: tránh initialization cycle vì `float.zero` → `Table.EncodeLiteral`).

Bảng 13 descriptor theo declaration order (`carrier.go:301-442`):

|   # | name         |    line |        pinID | zeroLiteral           | zero wire                            | matchPrimitive     | matchEnum                                                                                                              | enumConstraint                                                                                                                                             | encode → wire                             | literalPrefix | flags                                       |
| --: | ------------ | ------: | -----------: | --------------------- | ------------------------------------ | ------------------ | ---------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------- | ------------- | ------------------------------------------- |
|   1 | `bool`       | 305-313 |   2 required | `false`               | `{4:0}`                              | matchBoolLiteral   | matchBoolLiteral                                                                                                       | —                                                                                                                                                          | `VarValueBool`                            | —             | runtimeCast, namedBase                      |
|   2 | `string`     | 314-327 |   5 required | `""`                  | `{7:""}`                             | matchStringLiteral | matchStringLiteral                                                                                                     | —                                                                                                                                                          | `VarValueString` via `StringLiteralValue` | —             | runtimeCast                                 |
|   3 | `int`        | 328-341 |   3 required | `0`                   | `{5:0}`                              | matchIntLiteral    | matchIntLiteral                                                                                                        | `n == int64(int32(n))` (`334-337`: `// OB56 can box int64 in a graph, but its enum assembly encoder / only accepts the narrower integer literal carrier.`) | (none → `encodeUntypedLiteral`)           | —             | numeric, runtimeCast                        |
|   4 | `int64`      | 342-354 | 108 required | `0`                   | `BoxedInt64Value(0)` = `{16:1}`      | —                  | —                                                                                                                      | —                                                                                                                                                          | `BoxedInt64Value`                         | —             | numeric, boxedInt64, runtimeCast, namedBase |
|   5 | `Color`      | 355-368 |  87 optional | `#00000000`           | `{5:0}`                              | matchColorLiteral  | matchColorLiteral                                                                                                      | —                                                                                                                                                          | `VarValueInt(color)`                      | `#`           | runtimeCast, namedBase                      |
|   6 | `float`      | 369-382 |   4 required | `0`                   | `Table.EncodeLiteral("0","float")`   | matchFloatLiteral  | matchFloatLiteral                                                                                                      | —                                                                                                                                                          | `VarValueFloat` (KFixed wire5)            | —             | numeric, runtimeCast, namedBase             |
|   7 | `Vector3`    | 383-396 |   6 required | `Vector3{0,0,0}`      | `VarValueVector3(0,0,0)` = `{8:...}` | —                  | `matchVectorEnum("Vector3{",3)`                                                                                        | —                                                                                                                                                          | `VarValueVector3`                         | `Vector3{`    | runtimeCast, namedBase                      |
|   8 | `Vector2`    | 397-410 | 159 optional | `Vector2{0,0}`        | `VarValueVector2(0,0)` = `{11:...}`  | —                  | `matchVectorEnum("Vector2{",2)`                                                                                        | —                                                                                                                                                          | `VarValueVector2`                         | `Vector2{`    | runtimeCast, namedBase                      |
|   9 | `Quaternion` | 411-425 |            — | `Quaternion{0,0,0,0}` | `VarValueQuaternion` = `{10:...}`    | —                  | **none** (`415-416`: `// No enum matcher: stock rejects quaternion-carried enums, as / before this registry existed.`) | —                                                                                                                                                          | `VarValueQuaternion`                      | `Quaternion{` | runtimeCast, namedBase                      |
|  10 | `BigFloat`   | 426-435 |            — | —                     | nil                                  | —                  | —                                                                                                                      | —                                                                                                                                                          | `bigFloatLiteralValue` → `{18: {1?,2?}}`  | —             | numeric                                     |
|  11 | `object`     |     438 |   0 required | —                     | nil                                  | —                  | —                                                                                                                      | —                                                                                                                                                          | —                                         | —             | runtimeCast                                 |
|  12 | `Type`       |     439 |         1027 | —                     | nil                                  | —                  | —                                                                                                                      | —                                                                                                                                                          | —                                         | —             | runtimeCast                                 |
|  13 | `LocString`  |     440 |            — | —                     | nil                                  | —                  | —                                                                                                                      | —                                                                                                                                                          | —                                         | —             | runtimeCast                                 |

Matchers (`carrier.go:444-478`): `matchBoolLiteral`, `matchStringLiteral` (`"` hoặc backtick, first==last), `matchIntLiteral`, `matchColorLiteral`, `matchFloatLiteral` (hex float hoặc contains `.eE` with `ParseFloat(...,32)`), `matchVectorEnum(prefix, arity)`.
Enum decoders (`carrier.go:480-526`):

- `decodeStringEnum`: `IsString=true`, `strconv.Unquote`.
- `decodeColorEnum`: `syntax.ParseColorLiteral` → `Integer`.
- `decodeIntEnum` (`504-519`, nguyên văn `508-509`): `// Keep the legacy shape: the member still takes the current / auto-increment slot before the enum is rejected.` → invalid literal vẫn `*autoNext++`; explicit value `*autoNext = n`; empty/missing → `v.Integer = *autoNext; *autoNext++`.
- `decodeLiteralEnum`: `v.Literal = t; return t != ""`.

`bigFloatLiteralValue` (`carrier.go:528-579`, comment `528-529`):

```go
// bigFloatLiteralValue encodes a BigFloat literal as decimal mantissa *
// 10^exponent with trailing decimal zeros stripped.
```

→ `VarValue.BigFloatValue` (field 18) → `BigFloatValue{Mantissa(1), Exponent(2)}`; mantissa/exponent omitted nếu 0; digits=="" → empty `BigFloatValue` message.

`EnumCarrierKind` (`584-605`), `EnumBaseName` (`607-620`), `DecodeEnumValues` (`622-651`, comment `622-625`):

```go
// DecodeEnumValues decodes every member of an enum declaration through
// its carrier descriptor, returning the values, the pinned item type
// ID, and whether the declaration is valid (mixed carriers, missing
// literal-carried values and bad literals are invalid).
```

`itemType` mặc định `pinInt=3`, override bằng `dc.pinID` nếu descriptor có pin; enum 받 `value.Carrier`, `decode = dc.decodeEnum` hoặc `decodeLiteralEnum`.

Test pins: `carrier/carrier_test.go:9-131`.

---

## 7. `compiler/internal/blobcodec` — Machine-local cache framing (INTERNAL)

`blobcodec/codec.go:1-12` (nguyên văn):

```go
// Package blobcodec provides the binary framing and node/index codecs
// shared by the machine-local caches (L1 parse, L2 graph, builtin and
// EditorGen disk payloads). It is a leaf below syntax: formats are
// private to the compiler, every entry carries magic/version framing
// in its owner cache, and corrupt payloads fail closed at decode.
//
// Writer and Reader own varint/string/map framing and the pre-ID tree
// and index encodings (Param/Member/Decl/FileIndex). Callers own the
// nodes counter threaded through PutNode/ReadNode and the entry
// framing (magic, format byte, SHA-256) around each payload. Formats
// bump with no migration readers (D-048).
```

→ **Internal, self-contained, không ra Studio.** Hướng 2 có thể bỏ hoàn toàn thay bằng `BlobStore`. Nhưng vẫn ghi lại để làm bằng chứng parity/cache-invalidation:

- Limits `MaxNodes=5_000_000`, `MaxDepth=4096` (`codec.go:23-28`, comment `// MaxNodes and MaxDepth bound tree/index decoding (fail-closed on / corrupt or hostile payloads)`).
- `SortedKeys` / `SortedUint64Keys` canonical map order (`codec.go:30-39,116-124`); `PutCount` = `0` nếu nil, `n+1` otherwise (`53-59`), `ReadCount` đảo và chặn `> MaxNodes` (`254-267`).
- Primitives: `PutBool→uvarint 0/1`, `PutInt64→uvarint(uint64)`, `PutString→len varint + bytes`, `PutBytes→PutCount+bytes`, `PutUvarint`, `PutInt` (negative clamps to 0, comment `342-344`), `ReadInt` overflow check `> math.MaxInt` (`397-406`).
- `PutNode`/`ReadNode` (`codec.go:354-381,421-477`), comment `365-366`:

```go
	// Kind is biased by +2 (KindError=-2, KindNone=-1, rules >= 0) and
	// TokType by +1 (EOF=-1) because putInt only emits unsigned varints.
```

Field order: `Kind+2`, `RawRule`, `Tok`, `TokType+1`, `Channel`, `Line`, `Col`, childCount, children đệ quy; decode validate `KindError <= Kind < KindCount`.

- `EncodeDiskEntry(magic, format, key, payload)` (`disk.go:110-123`, nguyên văn `110-111`):

```go
// EncodeDiskEntry frames payload as magic || format || sha256(key ||
// payload) || key || payload, the shared on-disk entry envelope.
```

`DecodeDiskEntry` (`disk.go:125-147`) verify header + SHA-256 + key; `DiskCacheKey(parts...)` (`disk.go:149-157`) = hex SHA-256 của `fmt.Fprintf(h, "%d:%s\x00", len(p), p)` cho từng part.

- `DiskCache` (`disk.go:3-7,18-108`): shard `key[:2]/key+".bin"`; `maxFileBytes = 512 << 20`; `Put` temp file + rename, no-op nếu đã tồn tại; corrupt/oversized `Get` xoá entry rồi trả lỗi; `len(key)<2` → `os.ErrNotExist` (miss, không panic).
- `indexcodec.go`: field order tuần tự của `PutParam` (`9-19`), `PutMember` (`78-109`), `PutDecl` (`174-202`), `PutFileIndex` (`277-299`); `ReadFileIndex` gán lại `fi.Decls[i].File = fi.Path` (`indexcodec.go:341`). `PutDeclarationFiles`/`ReadDeclarationFiles` (`269-275`) dùng `PutStringValues`/`ReadStringValues` (sorted map keys).

---

## 8. `compiler/backend` — Public API & canonical parity harness

### 8.1 Public API (`backend/backend.go`, `bindingkey.go`)

`backend.go:1-5`:

```go
// Package backend is the public, stable entry point to the deterministic
// compiler engine for other workspace units such as the thin Studio wrapper.
// It exposes snapshot loading and the contract.CompilerBackend implementation
// without leaking internal compiler types.
```

`ProducerName = contract.GeneratorName`, `ProducerVersion = contract.GeneratorVersion` (`backend.go:15-19`). `LoadOptions` (`22-38`) gồm `DialectID`, `DialectProfilesPath`; `LoadInputs` (`41-56`) ủy quyền `snapshot.LoadWithContextContext`.
`Backend` (`59-98`) wrap `internal/compiler.Backend`; `CompileForParity` (`101-115`) trả thêm `*ParitySourceIndex` gồm `index`, `identity`, `assetsDir`, `snapTypes`, `snapProps`, `snapDerived`, `plans`.
`bindingkey.go:1-4`: `// BindingKey vocabulary lives in internal/bind (S6): the bind zone owns / key construction so emitter, allocator and comparator share builders.` Re-export `FuncDerivedAllocatorKey`, `FuncDeclAllocatorKey`, `EntityRuntimeAllocatorKey`, `FuncDerivedBindingName`, `FuncDerivedBindingKey`, `FuncDeclBindingKey`, `EntityRuntimeBindingKey` (`bindingkey.go:12-20`).
Key format pins (`bindingkey_test.go:9-36`):

- `FuncDerivedBindingKey(class)` → `{Space: TypeSpace, Kind: "func", Name: "struct:" + class}`, `String()` = `"type\x00func\x00struct:"+class`.
- `EntityRuntimeBindingKey("A/Player.fcg","Player").Name = "struct:runtime:entity:A/Player.fcg#Player"`.
- `FuncDeclBindingKey("A/Types.fcg","MyFunc").Name = "struct:runtime:func-declaration:A/Types.fcg:MyFunc"`.

### 8.2 `backend/canonical.go` — Canonical ID-independent comparison

`canonical.go:15-22`: `fieldKey = wire.FieldKey`, `idFields = wire.IDFields`, `unordered = wire.UnorderedFields` (single source).
`distinctEventRules` (`24-38`): mọi `Graph.Rules` có `Rule.EventType != 0` và không trùng → unordered.
`canonicalizer` (`40-47`): `ids bind.Bindings`, `roles map[uint64]generation.OperandRole`, `typeOperands map[*wire.Msg]bool`, `unproven map[string]bool` (`// Nil for pure structural unit checks. The corpus uses this to require / explicit evidence for every generation-sensitive operand encountered.`).
`ref(space, id)` (`49-55`):

```go
	if name, ok := c.ids[space][id]; ok {
		return []string{string(space), name}
	}
	// Unknown IDs remain numeric. Never discard them by range or token text.
	return id
```

`key(m, schema, inherited)` (`57-130`) — **luật canonical hoàn chỉnh**:

- `Graph.ID` (field 1) bỏ qua (`// The caller validates graph identity against the manifest/path.`).
- `space := bind.IDSpace(idFields[FieldKey{schema, field}])`.
- `VarValue.Int64Value` (field 17): `space = inherited`; nếu `c.typeOperands[m]` → `space = bind.TypeSpace` (`70-75`); nếu `inherited ∈ {EventSpace, PropSpace}` và `v != 0` và `c.ids[inherited][v] == ""` và `c.unproven != nil` → đánh dấu `unproven["<space>:<id>"]` (`96-98`).
- Khi gặp `*wire.Msg`: tính `next` cho child — nếu `schema=="FuncCaller"`: `next = ""`, ngoại lệ `op == bind.OpDefLocalVar && field == Params(4) && slot == 2` → `next = bind.TypeSpace` (`// Third DefLocalVar parameter is the local's storage type ID.`), hoặc `role := c.roles[op]` và `field == Params && role.Position == slot` → `bind.EventSpace` / `bind.PropSpace` (`82-93`).
- `[]uint64` (packed): mỗi ID → `c.ref(space, id)` riêng lẻ (`100-108`).
- Unordered sorting (`117-124`): `unordered[k]`; riêng `TypeComp.Props` (field 2) unordered **chỉ khi** `c.ids[bind.TupleSpace][owner] == ""`; `Graph.Rules` (field 2) unordered nếu `distinctEventRules(values)`.
- Output: `json.Marshal(struct{ Fields map[int][]json.RawMessage; Unknown []byte }{fields, wire.EncodeFields(m.U)})` — **unknown fields vẫn tham gia so sánh**.

`canonical_schema_test.go:9-31` bảng `nonIDVarFields` (mọi numeric field không phải ID) và `TestCanonicalIDFieldsCoverSchema` (`33-76`) đảm bảo **mọi** `KVar`/`KPacked` field trong `Schemas` được phân loại đúng một trong `idFields` hoặc `nonIDVarFields`, và `unordered` chỉ trỏ tới collection field.

### 8.3 `backend/parity.go` — `CompareOutputs` (ORACULAR CONTRACT)

`parity.go:3-6` (nguyên văn):

```go
// Canonical (ID-independent) output parity between the stock compiler's output
// tree and an emitter bundle. Stock allocates symbol IDs independently on every
// run, so parity is defined at the canonical name/owner level rather than byte
// equality. The comparator never mutates either side.
```

`ParityRequest` (`39-53`), `ParitySourceIndex` (`55-68`), `ParityReport` (`90-131`: `StockFiles`, `EmitterFiles`, `MissingStock`, `MissingEmitter`, `AssemblyDiffs`, `GraphDiffs`, `ManifestDiffs`, `BindingDiffs`; `TotalDiff`, `Equal`, `Summary`).

`CompareOutputs` (`136-478`) — các bước:

1. File inventory: sort `stockNames`, so với `req.EmitterFiles` (`138-167`).
2. Assembly decode: mọi `*.fccb` → `decodeAssembly` = `DecodeMsg(UnwrapBlob(data), "Assembly")`; key = `emit.SourceKeyFromDisplay(Assembly.OriginalScriptPath (5))` (`176-212`).
3. Manifest `ScriptManifest.json` parse (`214-232`).
4. Graph decode: lặp `stockManifest.GraphID2Path` → `SourceKeyFromDisplay(rel)` làm key, đọc blob `<id>` → `decodeGraph` = `DecodeMsg(UnwrapBlob, "Graph")` (`234-271`).
5. Nạp `editor` = `readEditorSnapshot(...)` (`674-692`: `dialect.Profiles()` → `generation.NewGenerationFromProfiles` → `dialect.DescriptorFor` → `loader.LoadEditorSnapshot` với `EmitterContract{TupleAssembly, EnforcePlatform, IndexedUpdate}`), `bs = emit.LoadBuiltinSymbol`, `loader.LoadCallables`, `roles = emit.OperandRolesFor`, `source = req.projectIndex()` (`273-301`).
6. `stockIDs = bind.AssemblyBindings(stockAsms)`, `candIDs = bind.AssemblyBindings(candAsms)`; `bindSide` chạy song song cho 2 vế (`312-353`):
   - `bind.BindEditorIDs`
   - `emit.BindAssemblyGenerics`
   - `bindEventTypes` (`witness.go:46-103`)
   - `bind.BindBuiltinPropertyNames`
   - `bind.BindStockReceiverTypes`
   - `bind.BindStockReturnTypes`
   - `bindAssemblyFieldTypes` (`parity.go:480-586`)
7. `typeof` witness plans (`354-387`): ưu tiên `typeOperandPlansCaptured`, nếu `errCapturedIncomplete` (cache hit) fallback `typeOperandPlans` replay; rồi `stockTypes.bind` / `candidateTypes.bind` (`typeoperand.go:361-398`).
8. Gap-fill ID bindings: `bindReturnTypesByCallOp` (`796-867`, comment `389`: `// Bind unbound FuncCaller.ReturnType IDs when op+name maps 1:1 in graph pair.`) và `bindLocalVarTypeIDs` (`869-906`, comment `395`: `// Bind DefLocalVar type IDs by local var name within same function (S1).`).
9. `canonicalCompareMaps` (`618-670`) cho `"Assembly"` rồi `"Graph"`; kiểm tra `bindingNameSet(stockIDs[PropSpace]) == bindingNameSet(candIDs[PropSpace])`; gộp `unproven` sets → `BindingDiffs["unproven generation operands: stock=%d emitter=%d"]`.
10. `canonicalManifestRows` (`720-758`): `Scripts` decode qua `generation.BlobSourcePath`, sort + compact; `Props` qua `canonicalProps` (`760-781`, require `propName` có prefix `ownerName+"."`); `Components`/`Enums` qua `ids[TypeSpace]`, `Events` qua `ids[EventSpace]`; so sánh `GraphID2Path` values (`sortedStringMapValues`) và `ModuleDepend` sorted (`439-476`).

`bindAssemblyFieldTypes` (`480-586`, comment `480-482`):

```go
// bindAssemblyFieldTypes binds derived func IDs referenced only from
// assembly TypeProp fields (tuple/component) by the same class key the
// emitter interns, mirroring bindStockReturnTypes for graph returns.
```

Workers bind per file rồi merge **theo sorted file order** (`484-486`, `578-584`) để giữ `ids.Bind` conflict semantics deterministic; match prop bằng **field name trong owner**, không dùng Position (`558-559`).

`bindReturnTypesByCallOp` (`796-867`): thu thập `(FuncCaller.Type, FuncCaller.Name) → ReturnType` (bỏ `0`, `bind.RetVoid`, `bind.RetSub`); nếu 1:1 và stock đã có tên → `BindKey(candIDs, NamedBindingKey(TypeSpace,"func-return",existing), p.cand)`; ngược lại `FuncReturnBindingKey(file, op, name)` cho cả 2 vế.
`bindLocalVarTypeIDs` (`869-951`): key `"fn:"+fn+"|"+declPos` / `"rule:<i>|"+declPos`; `collectDefLocalVars` (`908-951`) tìm `OpDefLocalVar` với `len(params) >= 3`, `declPos = MsgStr(params[0], StringValue(7))`, `tid = MsgVar(params[2], Int64Value(17))`, xoá key nếu conflict.

### 8.4 `backend/witness.go` — Event type witness

`witness.go:11-14`:

```go
// bindEventTypeWitness resolves one opaque event parameter type ID. Tuple
// witnesses are named by source declaration; generic/structural witnesses
// must agree with any pre-bound assembly generic name and share one ID per
// canonical shape.
```

`bindEventTypeWitness` (`15-44`): `key := "struct:" + shape.Key`; tuple → `ids[TupleSpace][id]` phải khớp `shape.Name`; loại khác → `ids[TypeSpace][id]` phải khớp key; bắt buộc `id > seed` và `seen[key]` nhất quán; `bind.BindKey(ids, bind.EventShapeBindingKey(shape.Kind, shape.Key), id)`.
`bindEventTypes` (`46-103`, comment `46-48`):

```go
// bindEventTypes names anonymous derived event parameter types by matching
// event declarations in source order. Stock and candidate assign different
// numeric IDs to the same structural type, so parity compares their names.
```

Duyệt `Assembly.CustomEventData` (field 3), match `CustomEvent.Name` (2) với `fi.Decls` event, `len(ArgsType (3)) == len(d.Params)` và `m.V[5]` names khớp từng `p.Name`, rồi `bind.TypeShapeOfSourceType` → `bindEventTypeWitness`.

### 8.5 `backend/typeoperand.go` — `typeof` witness machinery

`typeoperand.go:25-27`:

```go
// Replay the bound source through the same wire projection. Only files with
// generation-local typeof expressions need a witness. Stable builtin values
// and the unresolved sentinel compare directly as wire integers.
```

- `scanTypeOperandWitnesses` (`34-80`): song song theo `idx.Order` phân loại `noLocalTypeLiteral=0`, `namedTypeLiteral=1`, `structuralTypeLiteral=2` qua `localTypeLiteralKind` (`228-250`): `KindTypeofExpr` → `c.ResolveTypeLiteral(TypeAt(...))`; nếu `x.Kind != ""` → structural; nếu `x.ID > c.Alloc.SeedEff && x.ID <= alloc.StableMaxID && !c.Alloc.IsReserved(x.ID)` → named; else none. `replayAll` bật khi có structural (comment `182-183`: `// Structural IDs can collide. Replay the complete allocation order / when a graph literal needs such an ID, even for graphs with no marks.`).
- `typeOperandPlansCaptured` (`84-114`, comment `84-88`) trả `errCapturedIncomplete` nếu file witness không có plan (L2 cache hit).
- `buildTypeOperandRefs` (`116-145`): editor names → alloc types/props → derived key names (`bind.FuncDerivedBindingKey(typ.Key).Name`) → generic shape naming qua `emit.AssemblyGeneric` + `emit.BindAssemblyGenerics`.
- `typeOperandPlans` (`147-218`): sequential replay (comment `150-151`: `// The emit replay below stays sequential: it interns into the shared / allocator, which is not safe for concurrent use.`).
- `walkTypeOperandPaths` (`259-284`): duyệt field sorted, `reorder := schema == "Graph" || schema == "TypeTree" && field == TypeTreeFieldCmpProps`.
- `sameTypeOperandAnchor` (`286-310`): `FuncCaller` → (Type, ID, Name); `VarDef` → (ID, Name); `Rule` → `FuncCaller` field 2; `TypeProp` → prop name qua `refs`/`actualIDs`.
- `findTypeOperandAt` (`312-341`): xử lý `step.unordered` ("Stock can permute graph roots and assembly property rows", `318`), else `len(values)==step.arity` và anchor match.
- `typeOperandBindings.bind` (`361-398`): tại mỗi marked `VarValue`, require **`IsInt64 (16) == 1`, `len(m.V)==2`, `len(m.U)==0`**, `name := refs[TypeSpace][expected]`, nếu `candidate && expected != id` → lỗi; kiểm tra shape conflict, reserved/space collision, `strings.HasPrefix(name,"struct:")`, rồi `ids.Bind` + `marks[m]=true`.
- Test `typeoperand_test.go:13-56` (`TestTypeOperandWitnessKeepsOrdinaryBoxedIntegers`) đảm bảo witness **không làm mờ boxed int64 thường**: cùng `Type` ID khác nhau giữa stock/emitter nhưng ordinary integer giữ nguyên `stockID` vẫn parity; đổi ordinary integer → diff; đổi witnessed Type ID → reject.

### 8.6 Backend test suite (evidence of external contract)

- `parity_test.go:27-32` `TestParityMiniWithStock`; `34-100` `TestCarrierIdentityWithStock` (17 reject cases map stock error code → candidate code, e.g. `Error_GenericMissmatch` → `local-value`, `Error_AssignmentTypeNotMatch` → `unbound-call-statement`, `Error_AsTypeToDiffEnum` → `return-value`); `102-132` `assertParityWithStock`; `134-146` `TestParityProjectWithStock` (`FC_TEST_PROJECT`); `148-208` `TestParityProjectModeMatrix` (debug×optimize, `Optimize` chỉ partition cache không đổi files); `210-231` `TestParityCorpusWithStock` (**DEBT-004**: `../../testdata/corpus` path sai trên `main`, thực tế `compiler/testdata/corpus`, `.agents/memory/DEBT.md:36-43`); `233-345` `TestParityImplicitEnumsWithStock` (kiểm tra `ElementEnumValueIDs["29"]` VFXType); `361-405` `TestRejectParityInvalidWithStock`; `429-543` `TestCompareOutputsDetectsTamper` (drop assembly, empty manifest `{}`, corrupt `"not-a-blob"`, stale source digest, cross-generation); `545-638` `TestParityDetectsWrongDeclaredPropertyOwner`; `640-652` `TestCompareOutputsRejectsMissingStockOutput`.
- `carrier_metadata_test.go:29-180` `TestParityCarrierMetadataWithStock`: sinh probe từ OB56 declarations + mirror, assert accept parity và reject `Error_GenericMissmatch`.
- `mutation_parity_test.go:3-7`: `// Mutation-based differential parity: apply deterministic source mutations to / corpus fixtures and require stock and emitter to agree on accept/reject. / When both accept, canonical output parity must hold; when both reject, the / emitter must produce typed diagnostics.` 9 mutations (`36-65`), fixtures `mini`, `control` (+ full env `FC_TEST_MUTATION_FULL`).
- `backend_test.go:14-74` alternate reviewed profiles fail-closed.

---

## 9. Bảng quyết định Hướng 2 & rủi ro DEBT-001

### 9.1 External contract phải giữ nguyên (byte-level where applicable)

| Hạng mục                                                                           | Nguồn evidence                                                                    | Byte parity?                         | Ghi chú                                                                  |
| ---------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- | ------------------------------------ | ------------------------------------------------------------------------ |
| Envelope `field 2 wire 2` + payload                                                | `compwire/wire.go:360-373`, `emit/files.go:51`                                    | **Có**                               | Mọi `.fccb` + graph blob                                                 |
| `Schemas` 17 message types, field no/kind/wire                                     | `compwire/wire.go:139-216`                                                        | **Có**                               | Field order canonical sort, unknown preserved                            |
| `VarValue` constructors & `VectorPayload`                                          | `compwire/value.go:5-82`                                                          | **Có**                               | float32 LE, zero components omitted, `BoxedInt64Value(0)` omits field 17 |
| Scalar pin IDs (13 ID)                                                             | `emit/validate.go:29-51`, `carrier/carrier.go:52-65`                              | **Có**                               | fail-closed trên drift                                                   |
| `componentBase=164`, `UgcType.Declare` 1/2/4/16/64                                 | `emit/assembly.go:107,134`, `emit/aliases.go:35`, `emit/tuple.go:13-20`           | **Có**                               | alias dùng `Declare=4`                                                   |
| Generic family `List=1`, `Map=216`, erased params `object`                         | `emit/tuple.go:18-20,124-133`                                                     | **Có**                               | `GenericsID == id`, `T0/T1 == 0`                                         |
| `callerKindTag` `55,56,1012..1015`; void/none `^1`/`^0`                            | `generation/validate.go:80-98`                                                    | **Có**                               | Không generation-allocated                                               |
| Tên file + `ScriptManifest.json` + `EditorGenSymbol.json` + typo `REGISTERATION`   | `emit/files.go:62-63`, `generation/config.go:3-12`                                | **Có**                               | External Studio contract                                                 |
| `ScriptManifest` fields & `PartialPropItems` decimal owner keys                    | `emit/dependency.go:19-33,227-232`                                                | Schema có, ** giá trị ID canonical** | So sánh name/owner-level (`backend/parity.go:439-476,720-794`)           |
| Path normalization `./Assets/...` & base64 blob IDs                                | `emit/assembly.go:279-284`, `emit/files.go:73-78`, `generation/manifest.go:12-27` | **Có**                               | `Assembly.OriginalScriptPath`, `GraphID2Path`                            |
| EditorGen stable/volatile fingerprint split                                        | `generation/symbolparts.go:13-19,73-79,202-226`                                   | **Có**                               | Ảnh hưởng identity/cache, không đổi output                               |
| `EditorGenSymbol.json` / `BuiltinSymbol.json` / `UGCMetaTypeMap.bytes` hash inputs | `generation/context.go:70-115`                                                    | **Có**                               | Identity                                                                 |
| Canonical parity semantics (ID-independent, unknown fields included)               | `backend/canonical.go:49-130`, `backend/parity.go:3-6`                            | **Có (gate)**                        | Studio/stock không đưa byte ID                                           |

### 9.2 Nội bộ tự do đổi trong Hướng 2

| Thành phần                                                          | Nguồn                                                                        | Lý do                                                                                                     |
| ------------------------------------------------------------------- | ---------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| `ir/*`                                                              | `ir/ir.go:1-8`                                                               | Pure data, không ra wire                                                                                  |
| `EmitCtx`, `Builder`, `graphPlanItem`, `TypeOperandPlan`            | `emit/assembly.go:41-51`, `emit/dependency.go:35-49`, `emit/bundle.go:33-59` | Orchestration                                                                                             |
| `map[int][]any` trong `compwire.Msg`                                | `compwire/wire.go:218-223`, `docs/CONTRACTS.md:7`                            | Đổi sang `WireMessage{Schema, Fields []Field}` + sealed `FieldValue`, giữ semantics                       |
| `blobcodec/*` + L2 graph cache + digests                            | `blobcodec/codec.go:1-12`, `emit/bundle.go:61-91,709-1090`                   | Machine-local, v2 `BlobStore` + `CachePolicy`                                                             |
| `generation.Context`, `Registry`, `pinCache`                        | `generation/context.go:13-16,124-128`                                        | Thuật toán pin nội bộ; giữ **kết quả hash/role** làm contract                                             |
| `carrier.Registry` implementation                                   | `carrier/carrier.go:3-40`                                                    | Ý tưởng descriptor hay, nhưng có thể chuyển sang `dialect.Descriptor` data (`docs/ARCHITECTURE.md:24-28`) |
| `emit/profile.go`                                                   | `emit/profile.go:10-17`                                                      | Telemetry                                                                                                 |
| `backend/parity.go`, `typeoperand.go`, `witness.go`, `canonical.go` | `backend/parity.go:3-6`                                                      | Verification harness, không phải production output                                                        |

### 9.3 Rủi ro ID / DEBT-001 — đăng ký chi tiết

| ID                                                  | Cơ chế cấp                                                                          | `path:line`                                                                                                 | Rủi ro khi rewrite Hướng 2                                                                                            |
| --------------------------------------------------- | ----------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| Alias anonymous child IDs                           | `c.Alloc.StableID("alias", d.File+"#"+d.Name+"/"+i)`                                | `emit/aliases.go:28-41`                                                                                     | Gắn vào declaration-site + child index; stock có thể cấp theo counter toàn cục → lệch ID                              |
| Allocator seed & reserved                           | `alloc.AllocateWithEditor(..., e.Profile.Symbol.Seed, EditorAllocInput(e))`         | `emit/bundle.go:130,697-707`                                                                                | Phải giữ `Seed`/`Floor`/`Reserved` từ `EditorGenSymbol.json` & profile                                                |
| Type/prop/derived interning order                   | bindmiss → `ResolveBoundGraphTypes` → `PreInternAssemblyFieldTypes` → `FreezeTypes` | `emit/bundle.go:333-410`                                                                                    | **Thứ tự canonical file order là load-bearing**; đổi worker/merge order đổi ID                                        |
| L2 derived restore order                            | `Restored in canonical file order`, rollback on conflict                            | `emit/bundle.go:305-330`                                                                                    | Cache hit phải sinh cùng derived ID map như cold run                                                                  |
| All derived types binding                           | `ids.Bind(TypeSpace, t.ID, "struct:"+t.Key)`                                        | `emit/bundle.go:573-577`                                                                                    | Name `struct:<key>` là canonical identity dùng bởi parity                                                             |
| Element enum witnesses                              | `bind.ResolveElementEnums` → `Alloc.SetElementWitnesses` → `ElementEnumValueIDs`    | `emit/bundle.go:139-146,561-572`                                                                            | `ElementEnumValueIDs` là manifest external contract (sorted scalar values)                                            |
| `FuncCaller.ReturnType`, `DefLocalVar` param 2 type | witness gap-fill                                                                    | `backend/parity.go:796-951`, `backend/canonical.go:84-92`                                                   | Chứng tỏ stock/candidate ID khác nhau; nếu chưa giải DEBT-001, Hướng 2 **bắt buộc** có chiến lược witness tương đương |
| `typeof` boxed int64                                | `typeOperandPlans`, `typeOperandBindings.bind`                                      | `backend/typeoperand.go:147-218,361-398`                                                                    | Không được canonicalize mọi boxed int64 như type ID; phải phân biệt bằng captured marks                               |
| Event anonymous parameter types                     | `bindEventTypes`                                                                    | `backend/witness.go:15-103`                                                                                 | Stock và candidate cấp ID khác cho cùng structural type                                                               |
| Fixed IDs (KHÔNG phải DEBT-001)                     | pins + callerKindTag + generic tags + void/none                                     | `emit/validate.go:36-51`, `carrier/carrier.go:54-65`, `generation/validate.go:80-98`, `emit/tuple.go:13-20` | **Giữ nguyên tuyệt đối**, không đưa vào IDPolicy derived                                                              |

Kết luận Hướng 2: **Không được đổi wire schema, envelope, fixed IDs, manifest schema/path contract.** Có thể thay toàn bộ IR/representation, codec nội bộ, cache, và cấu trúc generation. Với DEBT-001, nếu chưa có evidence counter của stock (bắt buộc REA/Ghidra 60 phút khi probe bế tắc, `.agents/memory/DEBT.md:15-16`), phải tập trung mọi derived ID vào **một `IDPolicy` duy nhất** với canonical binary domain-separated key + `DebtFlags` + test khóa hành vi (`TestDerivedIDPolicyStableOnCorpus` + determinism 1/2/4/8 workers) và **giữ lại cơ chế canonical witness** ở parity harness.
