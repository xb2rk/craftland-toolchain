# Phase 7 — Bước 0: Semantic Decision Table & Stock Expected Matrix

> **Trạng thái:** Bước 0 hoàn tất. **Không đụng `compiler-v2/`**, **không chạy `go test`/bất kỳ lệnh test nào** (luật tuyệt đối `AGENTS.md`).
> **Authority:** `project.fc-format/docs/GRAMMAR.md` (§3–§11, §14.3), `compiler/internal/parser/grammar/*.g4`, `docs/OB56-COMPILER-REWRITE-SPEC.md` §1–§3, `BuiltinSymbol.json`, `EditorGenSymbol.json`/`EditorGenLib.fcc`, `FACTS-REBOOT-AUDIT.md`, `.agents/audit/V1-V2-EXHAUSTIVE-FILE-AUDIT.md`.
> **Expected matrix:** sinh bằng stock `fccompile.exe 3349e38d…` trên **fixture cô lập** qua `lab/stock-oracle/run.sh` → `lab/stock-oracle/expected/expected.jsonl` + `expected/<case>/{stdout.log,stderr.log,out/*}`.
> **Quy tắc:** mọi quyết định semantic chỉ được thêm vào `compiler-v2/sema` khi có mã `S-xxx` + fixture + expected stock ở dưới đây. V1 `file:line` là **bằng chứng đối chiếu**, không phải lệnh; stock là trọng tài cuối.

---

## 1. Expected Matrix (stock đã chạy 2026-12-27)

| Case | Fixture | Stock exit | Expected stock stderr / DiagCode | Output files |
|---|---|---:|---|---|
| `S001_scope` | `S001_scope/Graph.fcg` | 0 | — | 2 (graph + manifest) |
| `S002_for` | `S002_for/Graph.fcg` | 0 | — | 2 |
| `S003_out` | `S003_out/Graph.fcg` | 0 | — | 2 |
| `S004_callmode` | `S004_callmode/Graph.fcg` | 0 | — | 2 |
| `S005_unary` | `S005_unary/Graph.fcg` | 0 | — | 2 |
| `S006_alias` | `S006_alias/Header.fcc` | 0 | — | 1 (.fccb) |
| `S007_vector` | `S007_vector/Graph.fcg` | 0 | — | 2 |
| `S008_bitwise` | `S008_bitwise/Graph.fcg` | 0 | — | 2 |
| `S009_cast` | `S009_cast/Graph.fcg` | 0 | — | 2 |
| `S010_collection` | `S010_collection/Graph.fcg` | 0 | — | 2 |
| `S011_editorgen` | `S011_editorgen/Graph.fcg` | **1** | `[Error_AssignmentTypeNotMatch] expected int, actually Property` | 2 |
| `S011a_editor_accept` | `S011a_editor_accept/Graph.fcg` | 0 | — | 2 |
| `S012_numeric` | `S012_numeric/Graph.fcg` | 0 | — | 2 |
| `S013_localstring` | `S013_localstring/Graph.fcg` | 0 | — | 2 |
| `S014_platform_reject` | `S014_platform_reject/Graph.fcg` | **1** | `[Error_CallNonServerMetaWithServer]` | 2 |
| `S015_readonly_reject` | `S015_readonly_reject/Graph.fcg` | **1** | `[Error_AssignmentTypeNotMatch] expected Property, actually int` | 2 |
| `S016_ambiguous_import` | `S016_ambiguous_import/Graph.fcg` | **0** | — (bare `Log` với StdLibrary + Math **được accept**) | 2 |
| `S017_async_result_reject` | `S017_async_result_reject/Graph.fcg` | **1** | `[Error_NoReturnInAsyncFunc]` | 2 |

> Ghi chú setup đã hiệu chỉnh theo `OB56 §1` (*probe sai setup = không kết luận*): `-s EditorGenSymbol.json` được stock resolve relative到 workspace root; `wait`/`start` bắt buộc callee `async func` và caller `async func`; `Res.Prefab` là `Map`, truy cập bằng `[EResKeyPrefab.ZombieInfo]`; `LogInfo` (StdLibrary) thay `Log` (Math).

---

## 2. Bảng quyết định `S-xxx` — authority + V1 bằng chứng + V2 hiện trạng (`file:line`)

| ID / Quyết định | Authority | Fixture / Expected | V1 evidence (`file:line`) | V2 trước Big-Bang (`file:line`) — **thiếu/sai** | Target `sema` |
|---|---|---|---|---|---|
| **S-001** Graph field là ambient value scope cho mọi func trong graph | `GRAMMAR.md §5, §7.5`; `FCGParser.g4:54,90` | `S001_scope` accept | `bind/graphfile.go:276-308,406-419` (bindGraphFields + frame base) | `bind/types.go:265-305` chỉ `_ = b.sym(policy.SpaceProp, v.Name)`, **không** đưa field vào scope → `unresolved name Count` | `sema/bind.go` `bindDecls` graph-field block |
| **S-002** `forClause` giữ `init` identifier; `rangeClause` có key/value; header có thể bọc `()` | `GRAMMAR.md §7.8`, `.g4:84-88`, `G-036/G-037` | `S002_for` accept | `parser/parser_hand.go:1005-1022`; `bind/control.go:63-133` (step `±1`, LoopIndexType, temp slot) | `parser/hand_stmt.go:243-261` **bỏ `q1`** → `unresolved sample`; `emit/emit.go:255` mọi loop → `ProcessCtlForIndex`, `OpProcessCtlForRange=1020` **không dùng**; `bind` không suy step/element type | B1 parser + `sema` ForStmt + B4 emit range opcode |
| **S-003** `out var` param & positional `out var` argument; out type tách khỏi storage ABI | `GRAMMAR.md §6.2, §6.3, §6.5, §11.8`; `OB56 B-05` | `S003_out` accept | `bind/binding.go:97-121` (`bindAfter` clone scope); `bind/binding_calls.go:116-127,203-215`; `bind/emit_lower.go:39-43` (`Type/OutType=PinString`, `UseUpvalue=1`) | `parser/hand_expr.go:197,251` parse đúng nhưng `bind/types.go:619` **no-op**; `lower/lower.go` đưa thẳng vào `Args`; `emit/emit.go` **không có out-param upvalue encoding** | `sema/calls.go` `Outs` positional + `sema/bind.go` out scope + B4 emit |
| **S-004** `wait`/`start` là prefix statement; callee & caller phải `async func` | `GRAMMAR.md §7.4, V5`; `OB56 §2 V-05` | `S004_callmode` accept; reject nếu callee/caller không async (`Error_AsyncCallFuncWithNotAsync`, `Error_FuncDefMissAsync`) | `parser/parser_hand.go:898-942`; `bind/binding_calls.go:220`; `bind/emit_lower.go:217-237` | `parser/hand_stmt.go:162-167` tạo `CallModeStmt` nhưng `bind/types.go:366-449` & `lower/lower.go:189-299` **không có case** → drop im lặng | `sema/bind.go` `CallModeStmt` + `Index.Calls[].Async` + B4 emit |
| **S-005** Unary `! ~ - +`; `-` trên số gộp literal; `~` giữ `UnBitNot` | `GRAMMAR.md §8.1 level10, §11.5` | `S005_unary` accept | `parser/parser_hand.go:749-762` giữ `TokBITNOT`; `bind/operators.go:40-49` (`-`→`* -1`) | `parser/hand_expr.go:224-228` **map `~`→`UnNeg`**, `ast.UnBitNot` chết, `lower/lower.go:394-395` unreachable | B1 parser + `sema` |
| **S-006** Alias RHS `A \| B` (union) và `A & B` (intersection) có tag riêng | `GRAMMAR.md §4.3, §9.4`; `.g4:19` | `S006_alias` accept (1 `.fccb`) | `bind/aliases.go:28-92` (`AliasNode`, `aliasAccepts`, `seen` cycle guard, `\|`≥1, `&`=all) | `parser/hand_expr.go:544-547` `_ = op` **vứt toán tử**; `session/compile.go:118-150` (đã xóa) chỉ gập chuỗi; `TypeSystem` chưa có alias union | B1 AST tag + `sema/types.go` `AliasOf` |
| **S-007** Vector literal/axis/binary intrinsic theo mirror ID (`Vector3=6`, `Vector2=159`, `Math.fcc` Add/Sub/Mul/GetX…) | `GRAMMAR.md §9.1, §8.2`; mirror `Math.fcc` | `S007_vector` accept | `carrier/carrier.go:383-398`; `bind/vector_expr.go:7-146` (`vectorABIFor` theo ID, `vectorIntrinsic`, `bindVectorAxis`, `bindVectorOperator`) | `bind/types.go:63-77` reject mọi vector; `lower/lower.go:457` thành `ValueComposite`; `emit/emit.go:448` thành `ListValue` | `sema/carrier.go` `VectorIntrinsic` + B4 lower/emit |
| **S-008** Bitwise `& \| ^ << >>` → `OpBitwiseCommon=117`, selector param thứ 3, chỉ `int` | `GRAMMAR.md §8.1 level4–7`; `bind/opcodes.go` | `S008_bitwise` accept | `bind/operators.go:10-28,95-99,193` | `emit/emit.go:430-446` **mọi op → `OpArithmetic`/`OpCompare`**; `profiles.json:27` pin `OpBitwiseCommon` nhưng **0 call site** | `sema/carrier.go` `BinaryCarrier` + B4 emit |
| **S-009** `as` binds tighter: `a + b as float ≡ a + (b as float)`; literal cast khác carrier → zero đích | `GRAMMAR.md §8.1 note, §8.6`; `OB56 V-02` | `S009_cast` accept | `parser/parser_hand.go:602,608`; `bind/binding_types.go:13-57` | parser đúng, `bind/types.go:513-521` gọi `factsForCast` thô; `emit/emit.go:497-507` zero hardcode | `sema` Cast + `CarrierRegistry.ZeroValue` |
| **S-010** `List<T>`/`Map<K,V>` index read, compound indexed update có temp capture, erased `object` widening | `GRAMMAR.md §9.2, §8.3`; `OB56 §2 V-01` | `S010_collection` accept | `bind/collection_ir.go:13-263` (`CollectionAPIs`, `collectionAPIID` mirror fail-closed, `bindIndexedUpdate`, `lowerMap`) | `lower/lower.go:482-486` `a[i]` → `CallBuiltin "Get"` **giả định**; `a[i]+=1` rơi slot 0; `assembly/assembly.go` không generic | `sema/types.go` `ElementType/KeyType` + B4 collection ABI |
| **S-011** EditorGen property operand (`Global.GameTimeCount`) có carrier `Property`, **không** tự gán vào `int`; `EResKeyPrefab` ambient khi import `EditorGenLib.fcc`; `Res.Prefab[...]` Map access | `EditorGenSymbol.json`, `EditorGenLib.fcc:1242`; `GRAMMAR.md §3.3`; `OB56 §3.1` | `S011_editorgen` **reject** `Error_AssignmentTypeNotMatch`; `S011a_editor_accept` accept | `loader/editor.go:86-127,148-150` (`Props`, `EnumBases`, `DeclarationFiles`); `bind/builtin_bind.go:20-60`; `bind/resource.go:18-110,253-297` | `session` không có `EditorSnapshot`; `bind/enum.go:11` `EditorEnums` nil; `emit/emit.go:267` mọi property write → `SetSelfGraphProperty` | `sema/index.go` `EditorTypes/EnumBases/Properties` 4-layer |
| **S-012** `int64` boxed (`f16=1`, `f17`), float `f32` (`F-M4B-006`), `Number` promotion | mirror `BuiltinSymbol.json`; `OB56 V-01/V-02` | `S012_numeric` accept | `carrier/carrier.go:343-356,370-381`; `compwire/value.go:30-52` (`VarValueInt64`, `BoxedInt64Value(0)` xoá f17) | `emit/emit.go:497-507` zero mọi type → `IntValue(0)` (sai float/int64/vector) | `sema/carrier.go` `ZeroValue` + B4 emit |
| **S-013** `LocString{...}` → `@LOC_STRING_V2`, assignable sang `string` | `GRAMMAR.md §10.1`; `OB56 §3.2` | `S013_localstring` accept | `bind/binding.go:136-143`; `bind/emit_lower.go:108-113` | `bind/types.go:618` trả `LocString`; `emit/emit.go:448` thành `ListValue` thường | `sema` `Assignable(string←typed)` + B4 emit |
| **S-014** Platform `[platform_server/client]` + `[readonly]` + duplicate decl + missing return | `GRAMMAR.md §4.1, §5`; `OB56 V-04` | `S014_platform_reject` `[Error_CallNonServerMetaWithServer]`; `S015_readonly_reject` `[Error_AssignmentTypeNotMatch]` | `bind/graph.go:148-157` (`checkPlatform`); `bind/graphfile.go:352-354,522-525`; `bind/replication.go:42-55` | `dialect/descriptor.go:117` `EnforcePlatform` **chỉ là field, 0 code tiêu thụ**; `emit`/`bind` không `readonly`, không `missing-return` | `sema/index.go` `DeclRef.Platform/ReadOnly` + B4 validate |
| **S-015** Ambiguous bare import: hai stdlib cùng export `Log` vẫn accept | `OB56 V-05` (đối chiếu stock) | `S016_ambiguous_import` **accept** | `bind/binding_calls.go:76-95,176-178` | `session` flat `CallableReturns` ghi đè theo thứ tự file (không xét ambiguity) | `sema/calls.go` `LookupCall` + expected `S016` |
| **S-016** `async func` không có `result`; dùng `out var` | `GRAMMAR.md §6.4`; `.g4` | `S017_async_result_reject` `[Error_NoReturnInAsyncFunc]` | `bind/graphfile.go:346` | V2 không check `Async + Result` | `sema/calls.go` `CallSignature.Async` |
| **S-017** Declaration registry 4 nguồn precedence: mirror > EditorGen > headers > project; `Visible`/`External` theo call site | `OB56 §3.1`; `GRAMMAR.md §3.3, V1/V3/V4` | `S001`, `S011a` | `bind/declarations.go:54,103,163,212,221`; `bind/replication.go:17-55`; `bind/resource.go:253-297` | `bind/types.go:354-364` `lookup` chỉ scopes + `bf.Types`, **không origin/visibility/ambiguity**; `resolve/index.go:99-132` bỏ 6 `DeclKind`, bỏ `ImportPartDecl` | `sema/index.go` `DeclRef{Origin,Module,Kind,Owner}` |
| **S-018** Strict ID-pair + conversion theo ngữ cảnh (local/arg/return/cast/field/element) | `OB56 V-01, §3.2` (`69/3/108/4/1027/286/287`) | `S009`, `S012`, `S013` | `bind/source_types.go:16-319` (`strictIDPair`, `nullableDeclaration`, `nominalAssignable`, `collectionAssignable`, `sameFunctionType`) | `bind/types.go:632-646` `checkAssignable` 5 điều kiện, **không strictIDPair/nominal/function-type** | `sema/types.go` `AssignContext` + `StrictIDPair` |
| **S-019** Tuple declaration/field/default + generic `List`/`Map` assembly | `GRAMMAR.md §4.5, §9.2`; `OB56 §3.1` | `S006_alias`, `S010_collection` | `bind/tuple_fields.go:8-119`; `emit/tuple.go:22-225`; `bind/tuple_assembly.go:5` | `assembly/assembly.go:31-89` chỉ `AliasDecl`/`ComponentDecl`; `DeclareTuple/DeclareGeneric` constants **không dùng**; `bind` no-op `TupleExpr`/`NamedFieldExpr` | B4 `assembly` + `sema` tuple |
| **S-020** Wire field/opcode/ABI pins + `ScriptManifest` 3-pass + `ElementEnumValueIDs` | `F-M4A-002`, `F-M4B-002..006`, `F-REA-004..010`; `compwire/wire.go:147-218` | mọi fixture accept (2 file output) | `compwire/{access,validate,value,wire}.go`; `emit/dependency.go:62-268`; `bind/element_enums.go:29-109` (1.325 implicit enum) | `emit/manifest.go:60-66` `ComponentItems/EnumItems/EventItems="null"`, `ElementEnumValueIDs={}`; `implicit_enums.json` **rỗng** vs V1 1.325; `validate/validate.go:14-136` 1 tầng | B4 emit/validate/manifest + `sema/index.go` EnumItems |
| **S-021** ID policy: key-addressed stable, topo-order pre-intern, collision fail-closed; stock counter **không dùng** | `DEBT-001`, `F-REA-007` (`GenCustomUID=++qword_F384C8 @ 0x869c00`), `D-063` | parity chỉ external contract | `alloc/alloc.go:185-310` (`topoOrder`); `alloc/derived.go:20-148` (`RestoreDerived`, `RollbackDerived`); `bind/symbol_phase.go:25-255` | `policy/id.go:133-140` **hash collision trả 0 không set Exceeded**; `InternDerived:150` mất struct-kind; `TypeRequests` không tiêu thụ | `sema` `Policy` + B4 symbol phase |
| **S-022** Anonymous func / `FuncPointModify` / `omitReleaseCall` (LogInfo/LogWarning/LogError/Assert trong release) | `GRAMMAR.md §4.7, §7.6`; `OB56 §3.2` | `S013_localstring`, `S004_callmode` | `bind/body_ir.go:12-161`; `bind/emit_lower.go:177-246`; `bind/symbol_phase.go:114` | `bind/types.go:591-605` chỉ bind scope; `lower/lower.go` **không có** anonymous/release omit | B2 `ir` + B4 lower/emit |

---

## 3. Kiểm kê đầy đủ V1 ↔ V2 mặt ngữ nghĩa (mọi hạng mục, có `file:line`)

> Nguồn: `.agents/audit/V1-V2-EXHAUSTIVE-FILE-AUDIT.md` (258/258 file) + `.agents/audit/V1-V2-DEEP-AUDIT-2026-12-27.md` + `.agents/audit/V1-V2-FILE-INVENTORY-258.md`.

### 3.1 Declaration / Scope / Index
| V1 có | V1 `file:line` | V2 thiếu / sai (trước Bước 1) | V2 `file:line` |
|---|---|---|---|
| Registry 4 origin + `Visible`/`External`/`QualifiedImport`/`importCount` | `bind/declarations.go:54,103,163,178,212,221` | `lookup` chỉ scopes + bf.Types, không origin/visibility | `bind/types.go:354-364` (đã xóa) |
| `FileIndex` + `Decl`/`Member`/`Param`/`RefNames`/`RefChains` + `Hash` | `syntax/indexbuild.go:235-475`, `syntax/node.go:74-95` | `resolve/index.go:99-118` bỏ 6 DeclKind; duplicate event check sai thứ tự `:119-132` | `resolve/index.go:99-132` |
| `ImportPartDecl` resolve (`import Foo from "..."`) | `parser/parser_hand_file.go:88-99`, `resolveDeclarationImport:103` | `resolve/resolve.go:45-61` chỉ `ImportDecl`; `idx==nil` panic `:38` | `resolve/resolve.go:38,45-61` |
| `EditorSnapshot` (`EditorGenLib.fcc` + `EditorGenSymbol.json`, `EnumBases`, `Props`, `Graphs`, `DeclarationFiles`, disk cache `FCL1EDGN`) | `loader/editor.go:19,33-51,86-127,187-233`; `loader/editor_disk.go:18-80,118-192`; `loader/editor_graphs.go:33-71` | **0** (package `editor` sinh ra trong vòng vá đã xóa) | — |
| `1.325` implicit enum values | `internal/dialect/profiles.json:1`; `bind/element_enums.go:29-109` | `dialect/data/implicit_enums.json:4` `"members": {}`; `dialect/descriptor.go:231-236` chỉ băm SHA không decode | `implicit_enums.json:4` |
| `BindBuiltinPropertyNames` + `bindBuiltinProperty` (owner/type/readonly/platform) | `bind/builtin_bind.go:11-60`; `loader/properties.go:17-62` | role `Get/SetReplicationData` chỉ nằm `profiles.json:18-19`, 0 code tiêu thụ | `profiles.json:18-19` |
| `ComponentMirror`, `Properties`, `Callables`, `Listeners`, `inferOperandRole` | `generation/registry.go:35-162`; `loader/libraries.go:18-85` | `builtin/index.go:100-181` chỉ ID/API/enum items, **không parse** 48 `.fcc` signature | `builtin/index.go:100-181` |

### 3.2 Carrier / Operator / Literal
| V1 có | V1 `file:line` | V2 thiếu / sai | V2 `file:line` |
|---|---|---|---|
| 13 carrier descriptor hành vi (pin, zero, literal matcher, enum decode, BigFloat mantissa/exponent, boxed int64) | `carrier/carrier.go:301-442`, `:528-578`, `:626-650` | `dialect.Carriers` tĩnh 11 entry + `emit.go:497-507` zero hardcode | `dialect/descriptor.go:62-67`, `emit/emit.go:497-507` |
| `OpBitwiseCommon=117`, `Connect` (`string +`), `int64` reject, `%` BigFloat reject, `canOrder` | `bind/operators.go:85-140,154-190` | mọi op → `OpArithmetic`/`OpCompare`; selector mặc định 1/5 | `emit/emit.go:430-491` |
| Vector ABI + constructor/axis/compound write + `scalar*vector` swap | `bind/vector_expr.go:7-146` | **0** | `bind/types.go:63-77` (đã xóa) |
| Literal parse `0xFF`, `0b`, `0o`, hex-float, imaginary, `unquoteStringTok` unescape | `syntax/literals.go:17-80`; `lexer_hand.go:786-957` | `lower.go:357-370` `Sscanf` bỏ lỗi → hex/bin/oct thành **0**; `unquote:535-540` không unescape | `lower/lower.go:357-370,535-540` |
| `LocString` → `@LOC_STRING_V2` | `bind/emit_lower.go:108-113` | `ListValue` thường | `emit/emit.go:448` |

### 3.3 Type System / Conversion / Call
| V1 có | V1 `file:line` | V2 thiếu / sai | V2 `file:line` |
|---|---|---|---|
| Conversion matrix 6 kind + `strictIDPair` + `[notnull]` + `nominalParents` + `collectionAssignable` + `sameFunctionType` + `FunctionResultClass` | `bind/source_types.go:16-319`, `binding_types.go:121-190`, `type_model.go:15-86` | `checkAssignable` 5 điều kiện | `bind/types.go:632-646` (đã xóa) |
| Alias `\|`/`&` + `aliasAccepts` + cycle guard | `bind/aliases.go:8-92` | `hand_expr.go:547` vứt op | `parser/hand_expr.go:544-547` |
| Overload, default arg (literal/nil), out-var positional, import ambiguity, platform check | `bind/binding_calls.go:12-220` | `bindExpr(CallExpr)` placeholder `return TypeInfo{}` | `bind/types.go:550-581` (đã xóa) |
| `entity<Component>` return projection + `BindStockReturnTypes` | `bind/entity_return.go:16-180` | `CallIndex` lấy tên source, không chiếu entity | `session/index.go:17-57` |
| `typeof` structural interning + `ComponentView` + `namedTypeID` scoped | `bind/resource.go:110-297`, `emit/tuple.go:95-225` | `ValueNameRef{"typeof "+name}` | `lower/lower.go:476-477` |
| `ResolveBoundGraphTypes` + `PreInternAssemblyFieldTypes` + `omitReleaseCall` | `bind/symbol_phase.go:25-255`, `body_ir.go:154-161` | `TypeRequests` không tiêu thụ; release emit thừa `Log*/Assert` | `bind/types.go:235-242` (đã xóa) |

### 3.4 IR / Lower / Emit / Validate
| V1 có | V1 `file:line` | V2 thiếu / sai | V2 `file:line` |
|---|---|---|---|
| `TypedOperand` 29 field + `ValueScope` + `InputPrefix`/`OutputDeclarations`/`RecordComponents` | `ir/ir.go:19-293`, `ir/methods.go:11-100` | `ir.Value` 11 field, sealed nhưng thiếu `OutName`, `Property`, `GraphField`, `CollectionRead`, `VectorAxisIR`, `CallMode`, `TypeLiteral`, `FunctionValue` | `ir/program.go:51-257` |
| Block scope + frame base + `LoopDepth` | `bind/body_ir.go:32-54`, `bind/control.go:219-249` | `lower.go:189-207` **không push/pop block**; field/local slot đụng nhau `:106-119,:161-172`; `emit.go:282-285` ưu tiên fieldSlots | `lower/lower.go:106-119,161-172,189-207`; `emit/emit.go:282-285` |
| `OpProcessCtlForRange=1020`, `OpCodeBlock` mỗi arm | `bind/control.go:140-186` | `emit.go:255` luôn `ForIndex`; `emit.go:243-245` dàn phẳng nhánh | `emit/emit.go:243-262` |
| `Get/SetReplicationData`, `ListGetElement`/`MapGetValue`, indexed compound update temp slot | `bind/replication.go:198-218`, `bind/collection_ir.go:53-265` | `emit.go:267` mọi property → `SetSelfGraphProperty`; `lower.go:482` `a[i]` → `"Get"` | `emit/emit.go:267`, `lower/lower.go:482-486` |
| Emit mọi graph, check `no!=0`, tuple/generic assembly (`KPacked` Props), `AssemblyAttr`, `ValidateIntrinsics` | `emit/bundle.go:112-1090`, `emit/tuple.go:22-225`, `emit/assembly.go:87-284`, `emit/validate.go:68-154`, `compwire/wire.go:198,315-321` | `emit.go:35-45` chỉ `Graphs[0]`; `append` không check `no`; `assembly.go:84-86` unpacked; `ValidateIntrinsics` **0** | `emit/emit.go:35-45`, `assembly/assembly.go:31-89`, `validate/validate.go:14-136` |
| `WalkFuncTree`/`WalkVVTree`, role/owner/link/force-export validation | `validate/graph.go:26-124`, `validate/resolve.go:39-203`, `validate/validate.go:96-564`, `generation/graphwalk.go:48-99` | `validate/validate.go` chỉ 1 tầng + tên field | `validate/validate.go:14-136` |

### 3.5 Parity / Infra / Slot
| V1 có | V1 `file:line` | V2 thiếu / sai | V2 `file:line` |
|---|---|---|---|
| Canonical comparator + witness (`backend/*` 1.735 dòng) | `backend/parity.go:136-961`, `canonical.go:40-130`, `typeoperand.go:37-398`, `witness.go:15-103` | **0** | — |
| L1 parse + L2 graph cache + `FCL2IDX`/`FCL2GRF`, 4 hash pin (`EditorGenKeySalt`) | `incremental/parse.go:30-264`, `incremental/graph.go:51-523`, `blobcodec/*` 991 dòng | `session/compile.go` chỉ cache source bytes; `blobstore/store.go:69-81` `Get` **không verify SHA-256** dù doc cam kết; `:139-151` rotate **xoá active log**; `:227-239` TOCTOU | `blobstore/store.go:69-81,139-151,227-239` |
| L3 verified bundle + `ValidateFileName` + async single-flight `Maintain` + project lock | `cache/cache.go:490-574`, `cache/maintain.go:100-313`, `studiowrap/lock.go:33-127` | raw KV, `ApplyDefaults` override `PruneAsync`, `cmd/main.go` `Workers=NumCPU()` vượt cap 4 | `blobstore/store.go`, `config/config.go:95`, `cmd/fccompiler-v2/main.go:25` |
| Slot runtime tự chạy stock/fallback/self-hash guard, shadow, dev CLI, telemetry typed | `studiowrap/run.go:181-676`, `shadow.go:22-133`, `dev.go:30-224`, `telemetry.go:12-151`, `cmd/fccompiler/main.go:32-86` | `studiowrap/wrap.go` đẩy stock execution ra caller, `delegateFlags` dead code, mọi lỗi route `RouteStockDirect` | `studiowrap/wrap.go:54-59,102-105,132-167` |

---

## 4. Trạng thái `sema/` hiện tại cần rà lại theo bảng (KHÔNG dùng test để rà)

Hai nhánh đã chèn sau lần test đỏ trước khi có bảng này phải được **đối chiếu với `S-001` / `S-013` rồi gắn mã quyết định** thay vì đứng trơn:
- `compiler-v2/sema/bind.go` khối graph-field ambient scope → phải dẫn `S-001`, `V1 bind/graphfile.go:276-308`.
- `compiler-v2/sema/types.go` nhánh `srcInfo.Name == ""` (nil assignable) → phải dẫn `GRAMMAR.md §10.2`, `OB56 §3.2`, `V1 bind/source_types.go:84-109,143` + expected `S001_scope`/`S006_alias`/`S010_collection`.

Mọi sửa tiếp theo chỉ được phép khi có `S-xxx` + fixture + expected stock ở mục 1–2. **Không chạy `go test`.**
