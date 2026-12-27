# V1-BIND-EVIDENCE.md — Audit toàn bộ code bind/semantic/validate V1 cho Hướng 2

> Tài liệu audit chứng cứ (read-only). Mục đích: cung cấp bằng chứng `path:line`, comment WHY/invariant nguyên văn, đoạn code quyết định, luồng dữ liệu, thứ tự gọi và ánh xạ sang Hướng 2 (typed contract, single-read, hand-written parser) trước khi clean-room rewrite.
>
> Phạm vi đọc trọn vẹn (100% số dòng của mọi file trong 4 nhóm):
>
> - `compiler/internal/bind/*` — 35 file
> - `compiler/internal/validate/*` — 4 file
> - `compiler/internal/compiler/*` — 30 file (11 production + 18 test + 1 `.tmp`)
> - `compiler/contract/*` — 5 file
>
> Tổng: **74 file / 12.483 dòng** (trong đó 1 file `.tmp` là bản copy rác của `parse_cache_test.go`, không phải source biên dịch nhưng vẫn đã đọc; 73 file `.go` = 12.277 dòng còn lại).
>
> Không sửa code production. Không tạo file nào khác ngoài tài liệu này.

---

## 0. Bảng kê file đã đọc (chứng minh đọc trọn vẹn)

| #   | Đường dẫn                                                | Số dòng | Vai trò chính                                                                                                                         |
| --- | -------------------------------------------------------- | ------: | ------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `compiler/contract/contract.go`                          |     172 | `PreparedInputs`, `BundleIdentity`, `Diagnostic`, `Proof`, `VerifiedBundle`, `CompilerBackend`                                        |
| 2   | `compiler/contract/contract_test.go`                     |     173 | Identity/proof determinism, tamper controls                                                                                           |
| 3   | `compiler/contract/doc.go`                               |      13 | Contract package doc                                                                                                                  |
| 4   | `compiler/contract/hash.go`                              |     177 | `Identity`, `ProofFor`, `VerifyProof`, `BundleDigest`, `FileDigests`                                                                  |
| 5   | `compiler/contract/identity_semantic_test.go`            |      22 | Semantic EditorGen digest vs raw                                                                                                      |
| 6   | `compiler/internal/bind/aliases.go`                      |      92 | `AliasNode`, `aliasAccepts`, alias declarations                                                                                       |
| 7   | `compiler/internal/bind/assembly.go`                     |     138 | `AssemblyBindings`, `bindAssemblyAliasNodes`, `AssemblyTupleDeclare`                                                                  |
| 8   | `compiler/internal/bind/binding.go`                      |     278 | `GraphCtx` slot/value scope, `bindExpectedType` dispatcher, `bindAfter`                                                               |
| 9   | `compiler/internal/bind/binding_calls.go`                |     234 | `callCandidates`, `visibleBuiltinCalls`, `bindCall`, `validCallOutputs`, `acceptCallMode`                                             |
| 10  | `compiler/internal/bind/binding_types.go`                |     197 | `bindCast`, `bindLiteralCast`, `runtimeCastTarget`, `entityCast`, `canAssign`, `operandAssignable`, `callArgumentAssignable`          |
| 11  | `compiler/internal/bind/bindingkey.go`                   |      98 | `BindingKey`, `BindKey`, derived allocator/binding key builders                                                                       |
| 12  | `compiler/internal/bind/bindings.go`                     |      32 | `IDSpace`, `Bindings.Bind` conflict rejection                                                                                         |
| 13  | `compiler/internal/bind/body_ir.go`                      |     176 | `bindStatement`, `lowerStatement`, `bindAnonymous`, `omitReleaseCall`                                                                 |
| 14  | `compiler/internal/bind/builtin_bind.go`                 |      60 | `BindBuiltinPropertyNames`, `bindBuiltinProperty`                                                                                     |
| 15  | `compiler/internal/bind/collection_ir.go`                |     269 | `CollectionABI`, `CollectionAPIs`, read/write/literal binding & lowering                                                              |
| 16  | `compiler/internal/bind/control.go`                      |     233 | `controlAST`, `bindControl`, `bindBranches`, `lowerControl`, `bindLoopBody`                                                           |
| 17  | `compiler/internal/bind/declarations.go`                 |     281 | `DeclarationRegistry`, import resolution, `Visible`, `External`                                                                       |
| 18  | `compiler/internal/bind/editor_graphs.go`                |      35 | `bindEditorGraphField`                                                                                                                |
| 19  | `compiler/internal/bind/element_enums.go`                |     109 | `requiredElementEnums`, `ResolveElementEnums`                                                                                         |
| 20  | `compiler/internal/bind/enums.go`                        |     160 | `projectEnumType`, `builtinEnumStorage`, `enumElement`, `enumScalar`, `enumAcceptsValue`, `bindEnum`                                  |
| 21  | `compiler/internal/bind/emit_lower.go`                   |     301 | `lowerFunction`, `LowerOperand`, `enumBoxed`, `EnumWireValue`, `lowerCall`, `bindStatementCall`                                       |
| 22  | `compiler/internal/bind/entity_return.go`                |     180 | `entityReturnBinding`, `returnTypeID`, `BindStockReturnTypes`                                                                         |
| 23  | `compiler/internal/bind/graph.go`                        |     276 | `Index`, `GraphCtx`, `BoundGraph`, `RecordGraphEnum`, `checkPlatform`, `graphDeclareValue`                                            |
| 24  | `compiler/internal/bind/graphfile.go`                    |     731 | `storageTypeIDFor`, `BindGraphFile`, `LowerGraphFile`, `bindGraphFields`, `bindFunction`, `bindAssignment`, `bindLocal`, `bindReturn` |
| 25  | `compiler/internal/bind/helpers.go`                      |      70 | `WalkCallers`, `statementCaller`, syntax.Node wrappers                                                                                |
| 26  | `compiler/internal/bind/listeners.go`                    |      38 | `listenerID`                                                                                                                          |
| 27  | `compiler/internal/bind/opcodes.go`                      |      44 | OB56 opcode + return sentinel constants                                                                                               |
| 28  | `compiler/internal/bind/operators.go`                    |     200 | `binaryOperators`, `bindOperator`, `bindBinaryOperatorMode`, `lowerOperator`                                                          |
| 29  | `compiler/internal/bind/project_calls.go`                |     210 | `graphImport`, `graphProjection`, `projectSelector`, `bindGraphField`, `lowerGraphFieldWrite`, `propertyAssignmentMode`               |
| 30  | `compiler/internal/bind/replication.go`                  |     249 | `visibleDeclAt`, `bindProperty`, `bindEditorProperty`, `bindEvent`, `entityComponentAssignable`                                       |
| 31  | `compiler/internal/bind/resource.go`                     |     298 | `bindEditorEnum`, `bindComponentView`, `ComponentType`, `ResolveTypeLiteral`, `namedTypeID`                                           |
| 32  | `compiler/internal/bind/source_types.go`                 |     382 | `assignmentCompatibleAtMode`, `strictIDPair`, `nullableDeclaration`, `sameSourceType`, `functionSignature`, `bindFunctionValue`       |
| 33  | `compiler/internal/bind/symbol_phase.go`                 |     255 | `ResolveBoundGraphTypes`, `PreInternAssemblyFieldTypes`, `resolve*` replay                                                            |
| 34  | `compiler/internal/bind/tuple_assembly.go`               |      12 | `AllObjectTypes`                                                                                                                      |
| 35  | `compiler/internal/bind/tuple_fields.go`                 |     119 | `tupleDeclarationAt`, `bindTupleField`, `bindTupleLiteral`, `BindTupleDefault`                                                        |
| 36  | `compiler/internal/bind/type_model.go`                   |      86 | `isKnownType`, `scalarCarrier`, `nilCastDefault`, `LoopIndexType`                                                                     |
| 37  | `compiler/internal/bind/types.go`                        |      98 | (xem §3.11 — chưa tách ở trên; đọc trọn)                                                                                              |
| 38  | `compiler/internal/bind/typid.go`                        |     175 | `TypeIDOfSource`, `baseTypeIDOf`, `derivedTypeOf`, `AssemblyGenericFamily`                                                            |
| 39  | `compiler/internal/bind/vector_expr.go`                  |     147 | `VectorExpressions`, `vectorABIFor`, `bindVector*`                                                                                    |
| 40  | `compiler/internal/bind/witnessbind.go`                  |      70 | `BindEditorIDs`, `BindStockReceiverTypes`                                                                                             |
| 41  | `compiler/internal/compiler/alloc_input.go`              |      45 | `allocIndexOf`, `bindIndexOf`, `allocEditorOf`                                                                                        |
| 42  | `compiler/internal/compiler/api.go`                      |     347 | `Backend.Compile` orchestration + `diagnosticsFromRaw`                                                                                |
| 43  | `compiler/internal/compiler/ast.go`                      |      19 | `ProjectIndex` pipeline view                                                                                                          |
| 44  | `compiler/internal/compiler/backend_test.go`             |     262 | Golden/proof/invalid fixture/no-stock-spawn guards                                                                                    |
| 45  | `compiler/internal/compiler/benchmark_test.go`           |     220 | Perf baselines                                                                                                                        |
| 46  | `compiler/internal/compiler/builtin_cache.go`            |      64 | `builtinCacheKey`, `sync.Map` in-process cache                                                                                        |
| 47  | `compiler/internal/compiler/builtin_disk.go`             |      62 | disk builtin index parse/validate                                                                                                     |
| 48  | `compiler/internal/compiler/carrier_test.go`             |      81 | Carrier pin & literal encoding tests                                                                                                  |
| 49  | `compiler/internal/compiler/disk_cache_test.go`          |     231 | Cache corruption/tamper rebuild tests                                                                                                 |
| 50  | `compiler/internal/compiler/enum_registry_test.go`       |     113 | Mirror ↔ reviewed dialect enum table parity                                                                                           |
| 51  | `compiler/internal/compiler/fuzz_test.go`                |      38 | Lexer/parser fuzz seed                                                                                                                |
| 52  | `compiler/internal/compiler/hermetic_test.go`            |     280 | Hermetic determinism/implicit enum tests                                                                                              |
| 53  | `compiler/internal/compiler/index.go`                    |     258 | `indexPreparedSources`, `buildSourceIndex`, `indexGraphImportSpellings`                                                               |
| 54  | `compiler/internal/compiler/l2_graph_cache_test.go`      |     560 | L2 invalidation/corruption/interface mutation matrix                                                                                  |
| 55  | `compiler/internal/compiler/l2_interface_test.go`        |     115 | `L2InterfaceDigest` sensitivity                                                                                                       |
| 56  | `compiler/internal/compiler/opcodes.go`                  |      37 | Opcode aliases from `bind`                                                                                                            |
| 57  | `compiler/internal/compiler/parse.go`                    |      38 | `parsePositioned`                                                                                                                     |
| 58  | `compiler/internal/compiler/parse_cache_test.go`         |     206 | Parse cache hit/corrupt/scope tests                                                                                                   |
| 59  | `compiler/internal/compiler/parse_cache_test.go.tmp`     |     206 | Bản copy `.tmp` (đã đọc, không biên dịch)                                                                                             |
| 60  | `compiler/internal/compiler/paths.go`                    |      34 | `localImportPath`, `pathBase`                                                                                                         |
| 61  | `compiler/internal/compiler/pipeline_test.go`            |     168 | Allocator determinism, assembly bindings                                                                                              |
| 62  | `compiler/internal/compiler/preview_diagnostics.go`      |      94 | `newPreviewDiagnostics`, regex parse of stringly diagnostics                                                                          |
| 63  | `compiler/internal/compiler/project_incremental_test.go` |     155 | Full vs incremental project parity                                                                                                    |
| 64  | `compiler/internal/compiler/repo_guard_test.go`          |     323 | stdlib/single codec/import DAG guard                                                                                                  |
| 65  | `compiler/internal/compiler/stable_ids_test.go`          |     120 | Stable ID order-independence/probing                                                                                                  |
| 66  | `compiler/internal/compiler/symbol_phase_test.go`        |      57 | Deterministic symbol phase, frozen type table                                                                                         |
| 67  | `compiler/internal/compiler/testenv_test.go`             |      55 | Fixture/synthetic EditorGen helpers                                                                                                   |
| 68  | `compiler/internal/compiler/tuple_assembly_test.go`      |      25 | Erased generic family binding                                                                                                         |
| 69  | `compiler/internal/compiler/type_model_test.go`          |      93 | Enum carrier inference, LoopIndexType                                                                                                 |
| 70  | `compiler/internal/compiler/wirehelpers.go`              |      31 | compwire thin wrappers                                                                                                                |
| 71  | `compiler/internal/validate/graph.go`                    |     124 | `validateForceExports`, `checkCallerRoles`, `walkFuncTree`, `checkVVRoles`                                                            |
| 72  | `compiler/internal/validate/resolve.go`                  |     210 | `validateAliases`, `propertyOwnedBy`, `decodeBlob`, `checkUnknown`                                                                    |
| 73  | `compiler/internal/validate/validate.go`                 |     564 | `ValidateErr` full bundle/assembly/manifest/graph validator                                                                           |
| 74  | `compiler/internal/validate/validate_test.go`            |     358 | Negative controls for validator                                                                                                       |

> Bảng trên liệt kê đủ **74 file** theo thứ tự `find | sort` (bao gồm cả `types.go` ở số 37), tổng **12.483 dòng**. Mọi file đều đã được mở đọc toàn bộ từ dòng 1 đến dòng cuối. Xem §11 để đối chiếu số dòng theo từng nhóm.

---

## 1. Luồng dữ liệu & thứ tự gọi tổng thể (V1)

```
contract.PreparedInputs (snapshot có hash toolchain/EditorGen/sources)
  └─ compiler/api.go:136 Backend.compile
       ├─ :140 in.Identity(...) -> contract.BundleIdentity (hash.go:15)
       ├─ :167 snapshot.VerifyWithContextRegistryContext -> generation.Context
       ├─ :174 dialect.DescriptorFor -> d.Features (TupleAssembly, EnforcePlatform, IndexedUpdate)
       ├─ :203 loader.LoadEditorSnapshot -> *loader.EditorSnapshot (EditorDecl, EnumBases, Components, Props, Events, Graphs)
       ├─ :223 loadBuiltinIndexContext -> *loader.BuiltinSymbol (TypesByName, EnumsByFile, Callables, Properties, APIsByFile, ...)
       ├─ :232 emit.OperandRolesFor(bs, editor.Profile.Roles()) -> roles (dùng bởi validate)
       ├─ :236 indexPreparedSources -> ProjectIndex{Files, Order, declarations}
       ├─ :242 bind.NewDeclarationRegistry(&idx.ProjectIndex, bs, editor)
       ├─ :243 emit.GenerateBundle(...)  [biên giới emit — nơi gọi bind]
       │     (thứ tự bind nội tại, suy từ symbol_phase.go:10-24 và graphfile.go:165-274)
       │     1. bind.BindEditorIDs / BindBuiltinPropertyNames / BindStockReceiverTypes / BindStockReturnTypes
       │     2. bind.BindGraphFile(fi, root, al, editor, bs, idx) cho từng .fcg  -> BoundGraph
       │        └─ bindGraphFields -> bindNamedFunction/bindEventRule -> bindFunctionBody -> bindBlockFrom
       │           └─ bindStatement -> bindExpectedType (dispatcher) / bindAssignment / bindControl
       │     3. bind.ResolveElementEnums (dialect lookup, fail-closed)
       │     4. bind.PreInternAssemblyFieldTypes; bind.ResolveBoundGraphTypes(bg, ...)
       │     5. al.FreezeTypes()
       │     6. bind.LowerGraphFile(bg, ...) -> *wire.Msg ("Graph")
       │     7. emit: assemblies + ScriptManifest + autres; bind.AssemblyBindings(assemblies)
       ├─ :251 if len(bundle.Diagnostics) != 0 -> diagnosticsFromRaw -> *CompileError (KHÔNG có Files)
       ├─ :256 bundle.MaterializeFiles() -> map[string][]byte
       ├─ :262 contract.ProofFor(identity, files)
       ├─ :264-286 build generation.EditorDeclarations
       └─ :288 validate.Validate(Options{Files, Identity, Proof, Context, EditorGenDir, Editor})
            └─ validate.ValidateErr:
                 VerifyIdentity -> VerifyProof -> manifest decode (DisallowUnknownFields)
                 -> decode assemblies (sorted .fccb) -> declare symbol tables
                 -> validateAliases -> partial fields -> graph inventory (decodeBlob/checkUnknown)
                 -> ScriptDepend rows -> GenMaps -> graph members -> checkGraph (parallel, sorted graphIDs)
                    -> generation.ValidateGraphSignatures -> rule/function/variable role checks
                    -> walkCallers cross-graph link checks
                 -> validateForceExports
```

**Điểm then chốt về thứ tự:** `BindGraphFile` **không** cấp phát type ID hay lower wire (`graphfile.go:165-167`); `ResolveBoundGraphTypes` replay đúng thứ tự lowering để mọi derived/runtime ID được intern **đúng một lần** trước `FreezeTypes` (`symbol_phase.go:10-24`). Đây là invariant dễ vỡ nhất khi tách parser/single-read: nếu thứ tự replay lệch thứ tự lower, `internType` sau freeze trả 0 và fail-closed.

---

## 2. `compiler/contract/*` — Hợp đồng đầu ra & identity

### 2.1 `contract/contract.go`

**`contract.go:1-6` comment nguyên văn:**

```go
// Package contract defines the stable data contracts shared by the FCG
// compiler engine, the cache coordinator (phase R2) and the thin wrapper.
//
// The package is stdlib-only and depends on no other compiler package.
// Identity hashing deliberately excludes machine-local absolute paths,
// worker counts and timing.
```

**`contract.go:14-20`** — `GeneratorName = "craftland-emitter"`, `GeneratorVersion = "0.2.0-v2"`, `SchemaVersion = "ob56-wire-1"`, `ValidatorVersion = "r1"`. Producer namespace nằm trong identity để cache không bao giờ phục vụ chéo backend (`contract.go:77-80`):

```go
// BundleIdentity is the complete content-addressed identity of a bundle.
// Key is sha256 over the canonical identity payload. Producer namespaces
// (stock vs emitter, with version) are part of the identity so caches can
// never serve across backends.
```

**`contract.go:22-30`** — `InvocationKind`: `preview` / `publish`; comment: `Publish remains on stock direct until the phase B3 runtime gate passes; the kind is recorded for routing but does not alter bundle identity.` → **Hướng 2: giữ** routing tách biệt identity.

**`contract.go:32-38`** — `SourceFile{Path, SHA256, Size}`; invariant: `Path is always project-relative, slash-normalized, and never absolute.`

**`contract.go:40-75`** — `PreparedInputs`: các field runtime-only `json:"-"` (`Root`, `AssetsDir`, `EditorGenDir`, `CompilerPath`, `ToolchainDir`, `DialectProfilesPath`) bị loại khỏi identity; `DialectProfilesPath` comment: `It never affects BundleIdentity; the selected profile/toolchain hashes already do.`; `EditorGenSemanticDigest` comment:

```go
	// EditorGenSemanticDigest is a digest of the parsed compiler-consumed editor
	// snapshot (semantic). When set, it is used for bundle identity keying so
	// no-op Studio editorGen regeneration does not bust L3.
```

→ **Hướng 2: giữ nguyên ý tưởng semantic-vs-raw digest**, nhưng chuyển sang `compiler-v2/contract/types.go` (`Identity`, `Flags`, `Hash256`, `Artifact`, `Proof`) đã define. Điểm dễ sai: nếu single-read chỉ hash file raw mà quên semantic digest, L3 cache bị invalidate oan khi Studio ghi lại editorGen không đổi nội dung semantic (xem `identity_semantic_test.go:5-21`).

**`contract.go:108-117`** — `Diagnostic{Severity, File, Line, Column, Code, Message}` dạng **stringly**: `Diagnostic classes are intentionally stable for parity comparison; wording may evolve.` → **Hướng 2: THAY** bằng `compiler-v2/contract/types.go:90-96 Diagnostic{Code DiagCode, Severity Severity, Phase Phase, Span Span, Message string}`; không parse lại `file:line:col` từ text (xem §9.2 `preview_diagnostics.go`).

**`contract.go:136-147`** — `VerifiedBundle`: `Files contains the Studio-visible output tree (never StringCollection.json and never internal proof files).`

**`contract.go:157-165`** — `CompilerBackend` interface, invariant: `Implementations must be safe for one call at a time; callers pin one PreparedInputs per invocation.`

### 2.2 `contract/hash.go`

- `hash.go:11-48` `PreparedInputs.Identity`: comment `The identity includes source/EditorGen digests, toolchain/profile/registry digests, dialect, flags and versions; it excludes absolute paths, worker count, timestamps and log level.` Luồng: `SortSourceFiles(Sources)` → `digestFileList` → `SortSourceFiles(EditorGenFiles)` → `digestFileList` raw → `semantic := EditorGenSemanticDigest` (fallback raw) → struct `BundleIdentity` → `identityKey(id)`.
- `hash.go:50-56` `digestFileList`: `fmt.Fprintf(h, "%s\x00%s\x00%d\n", f.Path, f.SHA256, f.Size)` — delimiter NUL + sorted path → order-independent.
- `hash.go:58-69` `identityKey`: `Key = ""`, `json.Marshal(id)` (field order cố định theo struct), `sha256`; invariant comment: `Field order is fixed by the struct, and all collections are already canonicalized into scalar digests, so the hash is stable across Go versions and map order.`
- `hash.go:71-80` `VerifyIdentity`: chặn `Key == ""` và mismatch.
- `hash.go:82-101` `ProofFor`: **không ghi timestamp** (`No wall-clock timestamp is recorded so proofs are reproducible.`); `ManifestDigest` = sha256 của `ScriptManifest.json`; `TotalBytes` = tổng `len(data)`.
- `hash.go:103-131` `VerifyProof`: kiểm `Version != ""`, `VerifyIdentity`, `VerifyFileDigests`, `TotalBytes`, `ManifestDigest`, và `else if proof.ManifestDigest != "" -> "proof references missing manifest"`.
- `hash.go:133-148` `BundleDigest`: sort names, `fmt.Fprintf(h, "%s\x00%d\n", name, len(data))` rồi `h.Write(data)`.
- `hash.go:160-177` `VerifyFileDigests`: so sánh `len(files) != len(expected)` + từng path/digest → chặn file thừa lẫn thiếu.
  → **Hướng 2: giữ** canonical hashing, thay `map[string]string` bằng `[]FileDigest` sorted (`compiler-v2/contract/types.go:136-139`, `hash.go` tương ứng) để không phụ thuộc map iteration.

### 2.3 Contract tests (chứng cứ hành vi)

- `contract_test.go:33-48` `TestIdentityCanonicalAndOrderIndependent`: đổi thứ tự `Sources` không đổi `Key`.
- `contract_test.go:50-61` `TestIdentityExcludesLocalPathsAndWorkers`: đổi `Root`, `AssetsDir`, `EditorGenDir`, `CompilerPath`, `ToolchainDir` không đổi identity.
- `contract_test.go:63-100` `TestIdentitySensitiveToOutputFields`: 16 mutation đều phải đổi `Key` + producer name/version.
- `contract_test.go:110-165` `TestProofDeterministicAndVerifiesFiles`: `GeneratedAtUnix == 0`; chặn content tamper, extra/missing file, digest tamper, total-bytes tamper, manifest-digest tamper.
- `identity_semantic_test.go:5-21`: `EditorGenSemanticDigest` đổi thì `EditorGenDigest` và `Key` đổi nhưng `EditorGenRawDigest` giữ nguyên.

---

## 3. `compiler/internal/bind/*` — Chi tiết từng rule/kiểu/kiểm tra

### 3.1 `bind/graph.go` — State, facts, diagnostics, graph identity

**`graph.go:1-6` comment nguyên văn:**

```go
// Package bind owns graph binding and lowering: syntax trees become
// bound IR (internal/ir) and then wire messages, under the allocator
// freeze rules (wave V2-3e-3b). The lowering methods on GraphCtx stay
// here until the emit zone extraction (V2-4), because Go methods
// cannot split across packages; they are marked as lowering at each
// definition site.
```

→ Đây là bằng chứng V1 **trộn bind + lowering** trong cùng package; Hướng 2 nên tách rõ `resolve` (typed, thuần) khỏi `emit` (wire).

**`graph.go:18-24` `Index`**: `{Files map[string]*syntax.FileIndex, Order []string, Declarations *DeclarationRegistry}` — comment: `the bind view of the project index: files, order and the declaration registry installed by bundle assembly.`

**`graph.go:34-58` `GraphCtx`** — comment:

```go
// GraphCtx carries per-graph binding state. Fields are exported
// because the pipeline constructs contexts for probing and witness
// replay; treat them as bind-internal outside this package.
```

Các field quan trọng: `Alloc`, `Editor`, `BS`, `Idx`, `Unresolved map[string]bool`, `Facts *alloc.Facts`, `File`, `Display`, `Owner`, `Platform`, `Scope *ir.ValueScope`, `NextSlot`, `LoopDepth`, `AsyncContext`, `ReturnSource syntax.SourceType`, `Anonymous *anonymousTable`, `TupleDefaults map[*syntax.Decl]bool`, `FieldTypes map[fieldTypeKey]syntax.SourceType`, `UsedDerived map[string]alloc.DerivedType`, `TypeOperands map[*wire.Msg]uint64`.
→ **Hướng 2: THAY** bằng immutable scoped resolution context (không để `Unresolved` là `map[string]bool` stringly; dùng `contract.Diagnostic` có `Span` + `DiagCode`; `TypeOperands map[*wire.Msg]uint64` là wire-pointer map, bỏ hoàn toàn).

**`graph.go:62-67` `anonymousTable{graph, base, funcs}`** — comment `Stock appends anonymous functions after the named graph functions.` → giữ slot numbering deterministic.

**`graph.go:69-74` `unres(what string)`**:

```go
func (c *GraphCtx) unres(what string) {
	if c.Unresolved == nil {
		c.Unresolved = map[string]bool{}
	}
	c.Unresolved[c.File+":"+what] = true
}
```

→ **Điểm dễ sai cực lớn**: mọi diagnostic V1 là chuỗi `"<file>:<code>:<detail>"`, bị `preview_diagnostics.go` parse ngược bằng regex. Hướng 2: thay bằng `diag.Collector` + `contract.DiagCode` + `contract.Span` (`compiler-v2/diag/collector.go`).

**`graph.go:76-87` `graphFacts()`** — comment:

```go
// GraphFacts returns the per-file fact table. A lowering worker owns
// its own table; contexts built only for assembly probing fall back to
// the allocator's table so legacy behavior is unchanged.
```

**`graph.go:89-93` `recordEnum`** → `RecordGraphEnum`.
**`graph.go:95-106` `Declarations()`** — lazy build `NewDeclarationRegistry(c.SyntaxIndex(), c.BS, editor)` nếu bundle assembly chưa cài; điều kiện `if c.Alloc != nil { editor = c.Editor }` (probed contexts không lấy editor).
**`graph.go:116-142` `RecordGraphEnum`** — comment:

```go
// RecordGraphEnum folds one bound operand's enum usage into the
// facts table. It is a free function because Facts lives in the alloc
// package while the operand vocabulary lives in ir.
```

Logic:

```go
	if op.EnumLocal != 0 {
		f.Enums[op.EnumLocal] = true
		// Resolving a bare type name in an expression also records the
		// type load. A declaration annotation or a qualified enum lookup
		// does not go through that stock identifier path.
		if unqualified {
			f.Components[op.EnumLocal] = true
		}
	}
	if op.ElementEnum != 0 && int64(op.ElementEnum) > 0 {
		var value any = op.Enum.Integer
		if op.Enum.IsString {
			value = op.Enum.Str
		}
		...
		f.Elements[op.ElementEnum][value] = true
	}
```

→ **Enum witness**: `unqualified` do `recordsBareEnumType(expr, qualifier)` (`enums.go:13-15`) quyết định; `f.Elements` dùng `map[any]bool` với key `int64` hoặc `string` → **Hướng 2: THAY** bằng typed `EnumWitness{EnumID SymbolID, Value EnumValue}` (closed union), không `map[any]bool`. Điểm dễ sai: element enum có `int64(op.ElementEnum) > 0` guard (âm = sentinel); bare enum name ghi cả `Components` còn qualified thì không (ảnh hưởng assembly `ComponentItems` và manifest).

**`graph.go:144-146` `scalarDefault`** → `carrier.Table.ZeroWire(typ)`.
**`graph.go:148-158` `checkPlatform`**:

```go
func (c *GraphCtx) checkPlatform(platform, name, pos string) {
	if platform == "" || c.Platform == "" || platform == c.Platform ||
		c.Alloc == nil || c.Editor == nil || !c.Editor.Contract.EnforcePlatform {
		return
	}
	kind := "CallNonServerMetaWithServer"
	if c.Platform == "client" {
		kind = "CallNonClientMetaWithClient"
	}
	c.unres("Error_" + kind + ":" + name + ":" + pos)
}
```

→ Giữ rule dưới dạng typed `Platform` enum + `DiagPlatformMismatch`; position không nên nối chuỗi.

**`graph.go:160-202` `pos`, `tokAt`, `itoa`**: `pos` = `c.Display + ":" + line + ":" + col`; `tokAt` lấy token channel-0 đầu tiên theo DFS; `itoa` tự cài (tránh `strconv`?). → Hướng 2: dùng `contract.Span{File FileID, Start, End}` từ AST, không tái dựng `./Assets/...:l:c` text.

**`graph.go:204-240` `BoundGraph` & `BoundGraphField`** — comment:

```go
// BoundGraph is one bound .fcg graph awaiting symbol-phase type
// resolution and lowering. The pipeline reads its facts, derived
// table and diagnostics after lowering.
```

`BoundGraphField{Name, Typ, Pos, TypSource, HasInit, Bound, Compatible, Value, StorageID}`; `initialOperand()` (`235-240`): trả `&f.Value` chỉ khi `HasInit && Bound && Compatible && !f.Value.IsNil`.

**`graph.go:242-257` `graphRegistrationID`, `CandidateGraphID`** — comment:

```go
	// Stock GraphID is base64 of "./Assets/..." style path with the
	// namespace prefix. Canonical comparison keys graphs by path, so a
	// stable synthetic ID derived from the display path is sufficient
	// for this slice; manifest generation will adopt the stock formula.
```

`graphRegistrationID` = `"own://" + displayPath(file)`; `CandidateGraphID` = `editor.BlobID(file)` nếu có editor snapshot.
→ **Nợ có chủ đích**: ID synthetic thay base64 stock; Hướng 2 cần policy ID tập trung + test khóa (xem `AGENTS.md` DEBT).

**`graph.go:259-269` `graphDeclareValue`** — comment `Stock uses the server flags when the platform decorator is omitted.`; `v := uint64(12)` + `1` nếu `IsStatic` + `8` nếu `Platform != "client"` → wire field 6.

**`graph.go:271-276` `displayPath`**: `"Assets/..."` → `"./Assets/..."`; else `"./Assets/" + file` (ảnh hưởng mọi `Pos` và GraphID synthetic).

---

### 3.2 `bind/declarations.go` — Declaration registry & import visibility

**`declarations.go:13-50`** — `DeclarationOrigin` (`ProjectDeclaration`, `BuiltinDeclaration`, `EditorDeclaration`), `DeclarationModule{Origin, Path}`, `DeclarationKey{Kind, Name}`, `declarationEntry`, `declarationImport`, `DeclarationRegistry`:

```go
// DeclarationRegistry indexes immutable source declarations. Numeric
// mirror IDs and graph registrations are joined by the adapters in
// their own wire domains.
```

**`declarations.go:52-98` `NewDeclarationRegistry`**: comment `builds the registry for a project index plus the builtin and editor declaration files.` Bỏ file `ParseErrs != 0`; sort `maps.Keys(files)`; index `entries[{d.Kind,d.Name}]`, `members[d][{m.Kind,m.Name}]`, `imports[module]` qua `ResolveDeclarationImport`.
**`declarations.go:100-118` `ResolveDeclarationImport`**: project path trước (`ManifestImportTarget`), sau đó basename-only (`target == pathBase(target)`) trong `editor.DeclarationFiles/Editor.Files` rồi `bs.Libraries`.
**`declarations.go:120-143` `ManifestImportTarget`, `localImportPath`**: cắt `./Assets/`, chặn `filepath.IsAbs`, join với `filepath.Dir(file)`, `filepath.ToSlash(filepath.Clean(local))`, chặn `!filepath.IsLocal(name) || name == "."`. (Bản copy trùng ở `compiler/paths.go:10-23` và `bind/declarations.go:130-143` — **Hướng 2: một implementation duy nhất** trong `resolve`.)
**`declarations.go:153-161` `QualifiedDeclaration(text)`**: `strings.Cut(text, ".")` → `(qualifier, name)` (chỉ cắt dấu `.` đầu tiên).
**`declarations.go:163-176` `sourceModule`/`SourceModule`**: ưu tiên `ProjectDeclaration → EditorDeclaration → BuiltinDeclaration`, fallback `ProjectDeclaration`.
**`declarations.go:178-217` `importCount`, `qualifiedImport`, `QualifiedImport`, `Visible`**:

```go
// QualifiedImport returns the module bound to qualifier for name, or
// the zero module when the alias is missing or ambiguous.
// Visible reports whether target is visible from from for name.
```

`Visible`: nếu `qualifier != ""` → `target.Path != "" && qualifiedImport(from, qualifier, name) == target`; else `from == target || importCount(from, target, "", name) != 0`.
→ **Điểm dễ sai**: `qualifiedImport` đếm số import có cùng `Alias`; nếu `count != 1` trả zero module → ambiguity fail-closed. `importCount` cho phép nhiều import trùng cùng target (không chặn duplicate import).
**`declarations.go:219-240` `External`** — comment:

```go
// External finds the unique declaration of kind/name in origin visible
// from file (with the prelude fallback when allowed).
```

Logic quan trọng: nếu có ≥1 `imported` → trả `(imported, imports == 1)` (**không** fallback); nếu `imports == 0` → trả `(fallback, fallbacks == 1)` với điều kiện `prelude && qualifier == ""`. → **Điểm dễ sai**: khi có 2 imported declaration cùng tên, trả `(non-nil, false)` — caller phải kiểm tra bool, không được chỉ kiểm tra `d != nil`.
**`declarations.go:242-280`** `MembersOf`, `ProjectImportModules`, `ProjectImports`, `EntriesFor`, `Entry`, `ResolvedImport`.
→ **Hướng 2: GIỮ cấu trúc registry nhưng typed**: `resolve.Index` đã có (`compiler-v2/resolve/index.go`), thay `map[DeclarationKey][]*syntax.Member` bằng typed `DeclRef`/`SymbolID`, import visibility là field/edge có nghĩa, không string kind (`"type"`, `"enum"`, ... dùng `ast.DeclKind`).

---

### 3.3 `bind/bindings.go` & `bind/bindingkey.go` — Canonical ID binding keys

**`bindings.go:5-32`**:

```go
// IDSpace classifies a canonical binding namespace.
const (
	TypeSpace  IDSpace = "type"
	PropSpace  IDSpace = "owner.property"
	EventSpace IDSpace = "event"
	ApiSpace   IDSpace = "api"
	TupleSpace IDSpace = "tuple"
)
// Bindings maps ID spaces to ID->name Bindings for canonical parity.
// Bind records one ID->name binding, rejecting conflicts.
func (b Bindings) Bind(space IDSpace, id uint64, name string) error {
	if id == 0 || name == "" {
		return fmt.Errorf("invalid %s binding %d=%q", space, id, name)
	}
	...
	if old, exists := b[space][id]; exists && old != name {
		return fmt.Errorf("%s %d resolves to both %q and %q", space, id, old, name)
	}
```

→ **Duplicate detection**: 1 ID → 2 tên = lỗi; nhiều ID → cùng tên **không** bị chặn ở `Bind` (chỉ bị chặn ở `AssemblyBindings:79-92` và `validate` theo space).

**`bindingkey.go:8-31`** — comment:

```go
// BindingKey is the shared identity for stock-vs-candidate ID binding and for
// derived-type allocation. It is structural (space + kind + canonical name),
// never a display spelling. Callers build keys; allocators/comparators consume
// them through BindKey. This vocabulary lives in the bind zone so emitter,
// allocator and comparator all build keys the same way (S6).
type BindingKey struct {
	Space IDSpace // compwire ID space: type/func/field/graph/...
	Kind  string  // semantic kind: func, func-decl, entity, generic, event, ...
	Name  string  // canonical name in that space/kind
}
func (k BindingKey) String() string { return string(k.Space) + "\x00" + k.Kind + "\x00" + k.Name }
// BindKey applies one binding key to an ID table: the single point where
// comparator/witness passes turn a structural key into a name binding.
// NamedBindingKey wraps an authoritative name (editor/builtin registry
// names that need no derivation) as a key.
```

Các derived key builders (`bindingkey.go:33-98`) — tất cả tạo `Name` dạng `"struct:..."` để phân biệt với tên khai báo thường:

- `FuncDerivedAllocatorKey(class) = class`
- `FuncDeclAllocatorKey(file, name) = "runtime:func-declaration:" + file + ":" + name`
- `EntityRuntimeAllocatorKey(file, name) = "runtime:entity:" + file + "#" + name`
- `FuncDerivedBindingName(class) = "struct:" + class`; `FuncDerivedBindingKey` = `{TypeSpace, "func", ...}`
- `FuncDeclBindingKey` = `{TypeSpace, "func-decl", "struct:" + FuncDeclAllocatorKey}`
- `EntityRuntimeBindingKey` = `{TypeSpace, "entity", "struct:" + EntityRuntimeAllocatorKey}`
- `EventShapeBindingKey(shapeKind, shapeKey)` = `{TypeSpace, shapeKind, "struct:" + shapeKey}`
- `GenericTypeBindingKey(family, parts)` = `{TypeSpace, "generic", "struct:" + family + json.Marshal(parts)}`
- `ReceiverBindingKey(global)` = `{TypeSpace, "receiver", "struct:runtime:globalEntity" | "struct:runtime:thisEntity"}`
- `LocalTypeBindingKey(key)` — comment `names a graph-local type by its semantic scope key (function/rule + local identity, D-046 Option B)` = `{TypeSpace, "local-type", "struct:localtype:" + key}`
- `FuncReturnBindingKey(file, op, name)` — comment:

```go
// FuncReturnBindingKey names a FuncCaller return type paired across
// stock/candidate by source file, call opcode and callee name. The
// file scope keeps names unique across graphs without embedding
// numeric stock IDs.
```

= `{TypeSpace, "func-return", fmt.Sprintf("struct:ret:%s:%d:%s", file, op, name)}`.
→ **Hướng 2: GIỮ** nguyên tắc "structural key, không display spelling", **THAY** `Kind string` bằng typed `BindingKind` enum và `Bindings` bằng `map[contract.SymbolID]SymbolRef` có conflict check; không ghép `json.Marshal(parts)` vào tên key nếu có thể dùng struct key.

---

### 3.4 `bind/type_model.go` — Type semantics dùng chung

**`type_model.go:3`** — `// Type semantics shared by lowering, casts and control flow.`

**`type_model.go:11-43` `isKnownType(file, typ)`** — comment nguyên văn:

```go
// isKnownType reports whether typ names a language value type that can carry
// a default value. Scalar carriers have populated zeros; every other known
// type (enum, nominal, alias, tuple, collection, entity, object) uses an
// empty VarValue as its zero.
```

Thứ tự kiểm tra (data flow): `carrier.Table.IsValueCarrier(typ)` → `typ == "object" || isEntity(typ)` → `syntax.CollectionTypes(typ)` → `c.tupleDeclarationAt(file, typ)` → `c.aliasDeclaration(file, typ)` → `len(c.nominalParents(file, typ)) != 0 || c.nominalAssignable(file, "object", typ)` → `c.enumElement(file, typ) != "" || c.enumScalar(file, typ) != ""` →

```go
	// An enum without an explicit carrier is int-backed, which enumScalar
	// reports; this fallback covers declarations not yet resolved above.
	if _, ok := c.visibleDeclAt(file, "enum", typ); ok {
		return true
	}
```

→ Dùng bởi `localDefault` (`graphfile.go:488-496`). **Hướng 2: GIỮ** dạng `TypeInfo.IsValueType` (computed từ declaration table), bỏ lookup lặp 8 nhánh.

**`type_model.go:45-69` `scalarCarrier(file, typ)`** — comment:

```go
// scalarCarrier follows enum element/scalar bases and nominal parents until
// it reaches a scalar primitive. It returns "" for reference-like values.
```

```go
	seen := map[string]bool{}
	for typ != "" && !seen[typ] {
		seen[typ] = true
		if carrier.Table.IsValueCarrier(typ) { return typ }
		if base := c.enumElement(file, typ); base != "" { typ = base; continue }
		if scalar := c.enumScalar(file, typ); scalar != "" { typ = scalar; continue }
		if parents := c.nominalParents(file, typ); len(parents) != 0 {
			typ = parents[len(parents)-1]
			continue
		}
		return ""
	}
```

→ **Cyclic refs**: `seen` chặn cycle; **điểm dễ sai**: lấy `parents[len(parents)-1]` (gốc xa nhất), không phải cha trực tiếp. Nếu hai chain enum↔nominal đan xen, `seen` chỉ chặn lặp name, không chặn đổi file context. Hướng 2: resolve carrier bằng graph BFS có visited `SymbolID` + cycle diagnostic.

**`type_model.go:71-78` `nilCastDefault(file, typ)`** — comment:

```go
// nilCastDefault is the value produced by (nil as T): the scalar zero of
// T's carrier chain when one exists, otherwise nil (caller emits {}).
```

→ `scalarCarrier` → `scalarDefault`, else `nil`. Ảnh hưởng `LowerOperand` (`emit_lower.go:81-91`): `op.NilCast` -> scalar zero, không phải `{}`.

**`type_model.go:80-86` `LoopIndexType(actual)`** — comment:

```go
// Counted loops accept int, float and Number operands for their bounds
// and step; int64 and BigFloat are rejected by stock
// (Error_NonNumericForLoop). Branch conditions are passed to the runtime
// as bound operands.
func LoopIndexType(actual string) bool {
	return actual == "int" || actual == "float" || actual == "Number"
}
```

→ Dùng `control.go:82`. Test khóa: `type_model_test.go:82-93`. **Hướng 2: GIỮ** dạng `CarrierID` set; **điểm dễ sai**: `Number` được nhận dù `numericForArithmetic` cũng nhận `BigFloat` — hai rule khác nhau cho loop vs arithmetic.

---

### 3.5 `bind/source_types.go` — Assignability trung tâm (rule phức tạp nhất)

**`source_types.go:11-14` `bindTypedValue`**:

```go
func (c *GraphCtx) bindTypedValue(expr *syntax.Node, expected syntax.SourceType) (irpkg.TypedOperand, bool) {
	value, ok := c.bindExpectedType(expr, expected)
	return value, ok && c.assignmentCompatibleAt(expected.File, expected.Text, value)
}
```

Luồng: bind expression dưới expected → kiểm assignability. Dùng cho map/list/tuple fields.

**`source_types.go:24-52` `assignmentCompatibleAtMode`** — **comment WHY nguyên văn (audit E-020)**:

```go
// assignmentCheckWithContext in stock accepts a small set of ID-pair
// conversions beyond same-type assignment (audit E-020): BigFloat (69)
// accepts int/int64/float, float and int64 accept int, int accepts Type
// (1027), and ScriptID/GraphID (286) accept StaticScriptID/StaticGraphID
// (287). Inside a container comparison the BigFloat pair is blocked by
// containerAssignmentCheckWithContext, so it only applies at scalar level.
```

```go
func (c *GraphCtx) assignmentCompatibleAtMode(file, typ string, value irpkg.TypedOperand, inContainer bool) bool {
	if operandAssignable(typ, value) || typ == "string" && value.Typ != "" ||
		c.declarationValueAssignable(syntax.SourceType{Text: typ, File: file}, value) ||
		c.aliasAccepts(file, typ, value) || c.strictIDPair(file, typ, value, inContainer) {
		return true
	}
	if c.componentTypeAssignable(value.Source.File, typ, value.Typ) { return true }
	if c.enumAcceptsValue(file, typ, value) { return true }
	if scalar := c.enumScalar(value.Source.File, value.Typ); scalar != "" && scalar == typ { return true }
	if value.Call != nil && collectionConstructorFits(typ, value.Call.Target) { return true }
	if c.collectionAssignable(file, typ, value) { return true }
	return value.IsNil && !value.NilCast && c.nullableDeclaration(file, typ)
}
```

→ **12 nhánh OR theo thứ tự ưu tiên**; `typ == "string" && value.Typ != ""` là coercion cực rộng (bất kỳ typed operand nào gán vào string đều được nhận; đi kèm `bindLiteralCast` chuyển literal sang zero của carrier). **Hướng 2: GIỮ hành vi nhưng tách thành named predicates** trong `resolve/assign.go` (không OR chain không tên), và thay magic ID bằng `contract.SymbolID` constants có tên trong dialect policy.

**`source_types.go:54-80` `strictIDPair`** — **hardcoded IDs**, comment dẫn chiếu ở trên:

```go
	switch expectedID {
	case 69: // BigFloat
		return !inContainer && (actualID == 3 || actualID == 108 || actualID == 4)
	case 4: // float
		return actualID == 3
	case 108: // int64
		return actualID == 3
	case 3: // int
		return actualID == 1027 // Type
	case 286: // ScriptID / GraphID
		return actualID == 287 // StaticScriptID / StaticGraphID
	}
```

→ **Theo AGENTS.md/DEBT**: đây là nợ fixed-ID phải gom vào **một policy duy nhất** + `.agents/memory/DEBT.md` + test khóa hành vi + trigger mở lại. **Hướng 2: KHÔNG copy số裸露**; đưa vào `dialect.Descriptor.IDPairs` (tên ↔ ID) với `inContainer` flag typed.

**`source_types.go:82-110` `nullableDeclaration`** — comment:

```go
// OB56 attaches nullability to the visible declaration. Names sharing a
// builtin Type ID can carry different [notnull] annotations.
```

Thứ tự: `Type`/`Color`/alias → true; functionSignature → true; tupleDeclarationAt → true; `visibleDeclAt(file,"type",typ)` → `!d.NotNull`; `visibleDeclAt(file,"component",typ)` → true; rồi `External` với `EditorDeclaration, BuiltinDeclaration` (prelude allowed cho "type"/"component"). **Điểm dễ sai**: `nil` chỉ được phép khi `!value.NilCast` (tức `(nil as T)` không được gán tiếp chỗ khác).

**`source_types.go:112-126` `declarationValueAssignable`, `declarationAssignable`** — comment:

```go
// A declaration and an enum's declared carrier obey the same identity and
// inheritance checks. Runtime scalar encoding is independent of those checks.
```

`declarationValueAssignable` kiểm `declarationAssignable(want, actual) || declarationAssignable(want, c.enumElementType(actual.File, actual.Text))`.

**`source_types.go:128-142` `sameBuiltinType`** — comment `Component/type and enum mirror IDs live in separate name indexes.`; check `BS.TypesByName` và `BS.EnumsByName` rồi `namedTypeID` hai bên phải bằng nhau.

**`source_types.go:143-154` `collectionAssignable`**:

```go
	return c.assignmentCompatibleAtMode(file, wantKey, ref(actualKey), true) &&
		c.assignmentCompatibleAtMode(file, wantItem, ref(actualItem), true)
```

→ Đây là nơi `inContainer = true` được truyền để chặn BigFloat pair.
**`source_types.go:156-164` `componentTypeAssignable`**: `entityComponentAssignable` hoặc cả hai là `List<...>` đệ quy trên element.

**`source_types.go:166-190` `nominalParents` / `nominalAssignable`**:

```go
	seen := map[string]bool{}
	var parents []string
	for !seen[typ] {
		seen[typ] = true
		if base := c.BS.NominalBases[typ]; base != "" {
			typ = base
		} else if d, ok := c.visibleDeclAt(file, "type", typ); ok && d.NominalBase != "" {
			file, typ = d.File, d.NominalBase
		} else { break }
		parents = append(parents, typ)
	}
```

→ **Cyclic refs**: `seen` chặn theo tên (không theo `(file,name)`), và `nominalAssignable` chỉ so sánh `parent == want` (không resolve ID); **Hướng 2**: dùng `SymbolID` visited set + typed `NominalEdge`.

**`source_types.go:192-238` `sameParamTypes`, `sameSourceType`, `sameFunctionParameters`**:

- `sameSourceType(a,b)` (`208-225`): nhanh `(a.File==b.File && a.Text==b.Text)` → collection đệ quy → **6 kind** `[]string{"type","enum","component","tuple","alias","funcpoint"}` (nếu một bên có declaration thì cả hai phải resolve **cùng pointer** `left == right`) → fallback `a.Text == b.Text || c.sameBuiltinType(a,b)`.
  → **Điểm dễ sai**: nếu một bên resolve được declaration và bên kia không → `false` fail-closed, **không** fallback text. `syntax.SourceType` là `Text + File + Node` → cùng tên ở hai file khác nhau có thể khác declaration.

**`source_types.go:240-268` `functionSignature`**: lấy `KindAnonFuncHeaderDecl` hoặc `KindFuncHeaderDecl` từ `typ.Node`, hoặc `visibleDeclAt(typ.File,"funcpoint",typ.Text)` → `d.FunctionHeader, d.File`; dựng `loader.Callable` với `Name = "Func(" + params + ")" + result` (prefix `"async "` nếu async), `File`, `Params`, `Async`, `Result`, `ResultType`. → **Hướng 2**: `ast.FuncTypeRef` (`compiler-v2/ast/ast.go:63-67`) đã có sẵn; bỏ string name ghép.

**`source_types.go:270-276` `sameFunctionType`**: so sánh `Async`, result `sameSourceType`, params `sameFunctionParameters` (chiều actual/expected đảo).
**`source_types.go:278-317` `FunctionResultClass`, `signatureIdentity`, `sourceTypeIdentity`** — comment:

```go
// Named function types use their declaration ID. Inline return signatures
// use the compiler's interned shape, with out flags encoded on parameters.
```

```go
func (c *GraphCtx) FunctionResultClass(typ syntax.SourceType) string {
	if d, named := c.visibleDeclAt(typ.File, "funcpoint", typ.Text); named {
		return "runtime:func-declaration:" + d.File + ":" + d.Name
	}
	f, ok := c.functionSignature(typ)
	if !ok { return "" }
	return "runtime:func:" + c.signatureIdentity(f)
}
```

`signatureIdentity` marshal struct `{Async bool, Params []string, Result string}` sang JSON string → dùng làm `internType` key.
→ **Điểm dễ sai**: `out` flag **không** nằm trong `signatureIdentity` (dù comment nói "with out flags encoded on parameters"); `sourceTypeIdentity` trả `kind:file:name` cho declaration, collection `family<key,value>`, đệ quy functionSignature. **Hướng 2**: typed `FuncShape{Async, []ParamShape{Type, IsOut}, Result}` làm key struct, không JSON string.

**`source_types.go:319-382` `bindFunctionValue`**: tìm graph chứa func, slot = index trong `graph.Members` (tăng kể cả member không phải `func`! `slot++` ở cuối mọi vòng), filter theo `sameFunctionType` nếu expected là function signature, chặn 2 overload cùng khớp (`result.FunctionValue != nil -> false`). Trả `TypedOperand{Typ: actual.Text, Source: actual, FunctionValue: &FunctionValue{Graph: id, Slot: slot, Receiver: receiver}}`.

---

### 3.6 `bind/binding_types.go` — Casts, coercion, operator assignability

**`binding_types.go:13-40` `bindCast(value, target)`** — 9 nhánh OR:

```go
	enumCast := c.enumScalar(c.File, value.Typ) == target.Text || c.enumScalar(target.File, target.Text) == value.Typ ||
		value.Enum != nil && target.Text == "string"
	if c.declarationValueAssignable(target, value) || enumAssignableTo(value, target.Text) || enumCast ||
		c.declarationValueAssignable(c.enumElementType(target.File, target.Text), value) || c.entityCast(value, target.Text) ||
		c.enumAcceptsValue(target.File, target.Text, value) ||
		(value.HasRuntimeValue() && c.runtimeCastTarget(target)) || c.tupleCastAllowed(value, target) {
		value.Typ, value.Source = target.Text, target
		return value, true
	}
	if value.IsNil { value.Typ, value.Source = target.Text, target; value.NilCast = true; return value, true }
	if typ, ok := c.editorEnumCast(value, target.Text); ok { ... }
	if value.Literal != "" { return c.bindLiteralCast(value, target) }
```

→ **Thứ tự quan trọng**: `NilCast` chỉ set **sau** khi các cast thông thường fail; `editorEnumCast` trước `bindLiteralCast`. **Hướng 2**: mọi nhánh thành typed `CastRule` có tên + priority, emit `DiagTypeMismatch` kèm `Span`.

**`binding_types.go:42-63` `bindLiteralCast`** — **comment WHY/E-021 nguyên văn**:

```go
	case (value.Typ == "int" || value.Typ == "float") && (target.Text == "int" || target.Text == "float"):
		// Explicit scalar casts of constants read the target carrier slot.
		// A constant in a different carrier has no value in that slot.
		value.Literal = "0"
	...
	case c.scalarCarrier(target.File, target.Text) != "":
		// A constant in a different carrier reads the target carrier
		// slot, which holds its zero value (verified in stock dumps
		// for string/bool/int targets, audit E-021).
		value.Literal = carrier.Table.ZeroLiteral(c.scalarCarrier(target.File, target.Text))
```

`int -> int64` phải parse `syntax.ParseIntegerLiteral` hợp lệ; cuối cùng set `value.Typ, value.Source = target.Text, target`.
→ **Điểm dễ sai cực kỳ quan trọng**: cast literal sang carrier khác **không convert giá trị**, mà thay bằng **zero literal của carrier đích**. Hướng 2 phải có test khóa hành vi này, nếu "sửa" thành convert số sẽ lệch stock wire.

**`binding_types.go:65-71` `isBigFloatType`**: `namedTypeID` == `BS.TypesByName["BigFloat"]`.
**`binding_types.go:73-93` `runtimeCastTarget`**: `carrier.Table.IsRuntimeCast` ∨ collection ∨ functionSignature ∨ `sameBuiltinType(target,target) || aliasDeclaration` ∨ `enumScalar != ""` ∨ `enumElement != ""`.
**`binding_types.go:95-106` `tupleCastAllowed`** — comment:

```go
// Stock only casts to a tuple type from object or List<object>
// (Error_TupleCastSourceInvalid otherwise).
```

**`binding_types.go:108-119` `unwrapTo`**: đi xuống chain 1-child đến `Kind == rule`.
**`binding_types.go:121-128` `canAssign`, `numberType`, `rootEntityType`**:

```go
func canAssign(want, actual string) bool {
	return actual != "" && (want == actual || want == "object" || (rootEntityType(want) && isEntity(actual)) ||
		(want == "Number" && numberType(actual)))
}
```

→ `Number` nhận `int|float|Number`;任何 type nhận vào `object`; root entity `entity`/`entity<Entity>` nhận mọi `entity<...>`.
**`binding_types.go:130-149` `entityCast`** — comment:

```go
	// Resource enum values cast directly to a typed entity view in
	// stock (e.g. EResKeySound.MoleSound as entity<SoundEffect>).
	...
	// A runtime caller or read keeps its operand under a typed entity
	// assertion. Literal conversions use a distinct wire representation.
```

**`binding_types.go:151-160` `operandAssignable`**: `canAssign` ∨ `(want=="float"||want=="int64") && v.Typ=="int"` ∨ `enumAssignableTo` ∨ `v.EnumBase == want` ∨ `rootEntityType(want) && v.IsEntity()` ∨ `v.IsNil && !v.NilCast && (isEntity(want) || collection)`.
**`binding_types.go:162-170` `enumAssignableTo`**:

```go
	if value.Enum.Carrier != "" { return target == value.Enum.Carrier }
	return value.Enum.IsString && target == "string" || !value.Enum.IsString && target == "int"
```

→ **Enum witness rule**: enum không explicit carrier → `string` nếu `IsString`, else `int`.
**`binding_types.go:172-188` `callArgumentAssignable`**: `assignmentCompatibleAt(f.File, want, value)` ∨ function param (`value.IsNil && !value.NilCast || sameFunctionType`) ∨ builtin `List<object>` nhận tuple (`tupleDeclarationAt`) ∨ builtin erased `List`/`Map` với element/key `object`.
**`binding_types.go:190-197` `resultType`** — comment: `The generic collection retains its element types in the binder, even when a FuncDefParam uses the erased collection type in the wire ABI.`
→ **Hướng 2: GIỮ** phân biệt **source type** (generic đầy đủ) vs **wire storage type** (erased), vì đây là nguồn gốc của nhiều lỗi ID/type.

---

### 3.7 `bind/aliases.go` — Alias union/intersection

**`aliases.go:8-23` `aliasDeclaration`**: `visibleDeclAt(file,"alias",typ)` → nếu `Alloc.Types[name] != 0` trả nil (được ưu tiên project declaration) → `External(EditorDeclaration, ..., false)` → `External(BuiltinDeclaration, ..., true)`.
**`aliases.go:25-53` `AliasNode`** — comment:

```go
// AliasNode decomposes an alias declaration node: parentheses are
// preserved in the parsed declaration but erased when they do not
// change the operation. A change of operator remains a nested type.
```

Xử lý: 1 child `KindDomainType` → leaf; 3 child `(` `)` → đệ quy bỏ ngoặc; `op = "|" | "&"` → flatten child cùng op.
**`aliases.go:59-92` `aliasAccepts`**:

```go
	seen := map[*syntax.Decl]bool{}
	...
	for _, child := range children {
		if match := accepts(at, child); match == (op == "|") {
			return match
		}
	}
	return op == "&"
```

Leaf: `operandAssignable(leaf, v) || declarationValueAssignable(...) || componentTypeAssignable(...)` rồi đệ quy `aliasDeclaration(at, leaf)` với `seen` guard + `defer delete(seen,d)` (chặn alias cycle).
→ **Cyclic refs**: `seen` theo `*syntax.Decl` + backtrack → đúng cho direct/indirect alias cycle. **Hướng 2**: thay bằng `AliasExpr` AST typed (Hướng 2 parser tự viết) + visited `SymbolID` cycle diagnostic (`DiagImportCycle` hoặc新增 `DiagAliasCycle`), không dfs trên `syntax.Node` parse-tree.

---

### 3.8 `bind/tuple_fields.go`, `bind/tuple_assembly.go`

**`tuple_fields.go:8-20` `tupleDeclarationAt`**: loại sớm `""`, `"object"`, `isEntity`, `BS.TypesByName[typ] != 0`, `BS.EnumsByName[typ] != 0`, `syntax.CollectionTypes` → rồi `visibleDeclAt(file,"tuple",typ)`.
**`tuple_fields.go:22-55` `bindTupleField`** — comment:

```go
// Tuple fields use their ordered declaration slot in the List ABI. The
// tuple shape still supplies the source type for chaining and assignment.
```

Duyệt `d.Members` đếm `slot` **tăng cho mọi member** (`slot++` ngoài `if m.Kind != "tuple-field"`), trả `CollectionReadIR{Family:"List", Base, Typ:m.TypeText, Source:TypeAt(m.TypeNode,d.File), Key: int literal slot}`. Chặn duplicate field name (`ir.Typ != ""`).
**`tuple_fields.go:57-104` `bindTupleLiteral`**: `typ` từ `KindTupleLiteralType` hoặc `expected`; `overrides` map chặn duplicate named field; duyệt declaration fields theo thứ tự: override → `bindTypedValue`, else `field.InitNode != nil` → `BindTupleDefault`, else `DefaultValue: true` operand; trả `out, len(overrides) == 0` (chặn field lạ).
**`tuple_fields.go:106-119` `BindTupleDefault`** — cycle guard:

```go
	if c.TupleDefaults[d] {
		return irpkg.TypedOperand{}, false
	}
	...
	c.TupleDefaults[d] = true
	defer delete(c.TupleDefaults, d)
	declaration := *c
	declaration.File, declaration.Display = d.File, displayPath(d.File)
	declaration.Scope, declaration.Owner = nil, ""
	return declaration.bindTypedValue(expr, expected)
```

→ **Cyclic refs**: chặn tuple default tự tham chiếu qua `TupleDefaults` per-decl + backtrack. **Hướng 2**: giữ visited set dạng `Set[SymbolID]`, không copy `GraphCtx` value.
**`tuple_assembly.go:3-12` `AllObjectTypes(parts)`** — comment: `AllObjectTypes reports whether every part ID is the object carrier (0) and at least one part exists.` Dùng `typid.go:159-163` để map erased generic → family ID 1/216.

---

### 3.9 `bind/typid.go` — Type ID resolution & derived type recursion

**`typid.go:10-17` `TypeIDOfSource`** — comment:

```go
// TypeIDOfSource resolves a carried syntax.SourceType: derived shapes
// key by spelling, collections and entity<...> are recognized from the
// parsed node when present, and everything else goes through the
// scoped namedTypeID lookup in baseTypeIDOf. Moved from emitCtx in
// V2-3e-3b: emit keeps a thin delegating wrapper.
```

**`typid.go:19-79` `typeIDOfSourceAt(file, t)`** thứ tự:

1. `derivedTypeOf(text, map[string]bool{}, file)` (`25`)
2. `t.Node != nil`: `functionSignature` → `FunctionResultClass` → `Alloc.DerivedTable()[class]` hoặc `Alloc.InternType(class,"func",nil)`, fallback `BS.TypesByName["FuncPoint"]` (`29-43`); comment:

```go
			// Stock interns a derived func shape ID for every
			// func-typed position (fields, params, locals); intern
			// on demand during the symbol phase, fall back to the
			// FuncPoint carrier only after freeze on a miss.
```

3. `t.Collection()` → `BS.TypesByName[text]` hoặc `BS.TypesByName[family]` (`44-49`)
4. `entityInnerSource(t)` → thử `graphImport(inner, true/false)` → `InternType("runtime:entity:"+fi.Path+"#"+decl.Name,"entity",nil)`, else đệ quy `typeIDOfSourceAt(file, inner)` (`50-57`)
5. Node-less `entity<...>` (`62-70`), `List<`/`Map<` (`71-77`) → tương tự
6. `baseTypeIDOf(file, text)` (`78`)

**`typid.go:92-108` `baseTypeIDOf`** — comment fail-closed (audit A-06):

```go
	// No bare-name fallback: every context carries a declaration site,
	// so an unscoped name fails closed instead of being rescued by a
	// global name index (audit A-06).
	c.unresAt(file, "unresolved-type:"+text)
	return 0
```

→ **Hướng 2: GIỮ** nguyên tắc scoped resolution, KHÔNG fallback global; bỏ `unresAt` stringly.

**`typid.go:126-169` `derivedTypeOf(text, path, file)`** — **cyclic refs guard + fail-closed**:

```go
	if path[shape.Key] {
		c.unresAt(file, "recursive type "+text)
		return 0, true
	}
	path[shape.Key] = true
	defer delete(path, shape.Key)
	var parts []uint64
	for _, part := range shape.Parts {
		id, ok := c.derivedTypeOf(part, path, file)
		if !ok { id = c.typeIDOfSourceAt(file, syntax.SourceType{Text: part, File: file}) }
		if id == 0 && part != "object" {
			c.unresAt(file, "unresolved type member "+part)
			return 0, true
		}
		parts = append(parts, id)
	}
```

`shape.Kind == "tuple" && Editor.Contract.TupleAssembly` → `Alloc.Types[shape.Name]`; `AllObjectTypes(parts)` → `AssemblyGenericFamily[shape.Kind]` (List=1, Map=216); else `InternType(shape.Key, shape.Kind, parts)` + `recordDerived`.
→ **Điểm dễ sai**: trả `(0, true)` khi cycle/unresolved member để **chặn** fallback `baseTypeIDOf` (bool `ok=true` nghĩa là "đã xử lý, đừng thử tiếp"); dễ hiểu nhầm thành thành công. Hướng 2: trả `Result[TypeID, Diagnostic]` rõ ràng.
**`typid.go:171-173` `AssemblyGenericFamily = {"List": 1, "Map": 216}`** — fixed IDs, đưa vào dialect policy.

---

### 3.10 `bind/enums.go` — Enum storage, carrier & binding

**`enums.go:11-15` `recordsBareEnumType`** — comment:

```go
// A scalar default looks up an enum value directly. An executable bare
// identifier also resolves its enum as a type in the current file.
func recordsBareEnumType(expr *syntax.Node, qualifier string) bool {
	return qualifier == "" && expr.Kind != syntax.KindIdentLiteralValue
}
```

→ Quyết định có ghi `f.Components[enumLocal]` hay không (`RecordGraphEnum`).
**`enums.go:17-32` `projectEnumType(file, typ)`**:

```go
	name := typ[strings.LastIndex(typ, ".")+1:] // lấy bare name
	id := c.Alloc.Types[name]
	if id == 0 { return 0, 0 }
	d, ok := c.visibleDeclAt(file, "enum", typ)
	if !ok { return 0, 0 }
	_, base, valid := carrier.DecodeEnumValues(*d)
	if !valid || (d.ElementType != "" && c.BS.TypesByName[d.ElementType] != base) { return 0, 0 }
	return base, id
```

→ storage `base` từ `carrier.DecodeEnumValues`, id từ allocator; kiểm chéo `ElementType` mirror.
**`enums.go:34-47` `builtinEnumStorage`**: `External(file, BuiltinDeclaration, "enum", typ, true)` → `BS.TypesByName[match.ElementType]` nếu có, else `carrier.DecodeEnumValues` kind.
**`enums.go:49-68` `enumElement` / `enumElementType`**: ưu tiên `visibleDeclAt` project → `Editor.EnumBases[d.Name]` → builtin `carrier.EnumBaseName`. Trả `syntax.SourceType{Text, File: d.File}` (file của declaration, quan trọng cho scoped lookup).
**`enums.go:70-89` `enumAcceptsValue(file, typ, value)`**: chỉ xét `BuiltinDeclaration` enum có `AcceptedTypes`; `file = value.Source.File` (fallback `c.File`); `actual = enumElementType(file, value.Typ)` (fallback `value.Typ`); duyệt `d.AcceptedTypes` → `declarationAssignable(SourceType{accepted, d.File}, actual)`.
**`enums.go:91-106` `enumScalar`**: `projectEnumType` → nếu `id == 0` và Editor != nil lấy `e.EnumStorage[typ]` → else `builtinEnumStorage`; chỉ map `carrier.PinInt → "int"`, `carrier.PinString → "string"`, còn lại `""`.
→ **Điểm dễ sai**: enum storage `int64`/`Color` không có scalar string name → `enumScalar == ""`; `enumBoxed` (`emit_lower.go:146-159`) xử lý riêng.
**`enums.go:108-160` `bindEnum`** — rule chi tiết:

```go
	if qualifier != "" { typeName = qualifier + "." + typeName }
	head, _, _ := strings.Cut(typeName, ".")
	if _, shadowed := c.value(head); shadowed { return ..., false }   // shadowing bởi local/field
	d, ok := c.visibleDecl("enum", typeName)
	if !ok { match, visible := c.Declarations().External(c.File, BuiltinDeclaration, "enum", typeName, false); ... }
	items, _, valid := carrier.DecodeEnumValues(*d)
	...
	for i, v := range items {
		if v.Name == item {
			if value != nil { return ..., false } // duplicate enum member -> fail-closed
			value = &items[i]
		}
	}
```

`out = TypedOperand{Typ:d.Name, Enum:value, EnumBase:carrier.EnumBaseName(*d), EnumLocal:c.Alloc.Types[d.Name], Source:{d.Name, srcFile}}`; nếu `d.ElementType != "" && out.EnumLocal == 0`: `out.ElementEnum = BS.EnumsByFile[d.File][d.Name]`; nếu `Editor != nil && out.ElementEnum != 0`: lấy witness `c.Alloc.ElementWitness(d.Name + "." + item)` (nếu thiếu → fail-closed), gán `out.Enum = &witness`. Cuối `c.recordEnum(out, recordsBareEnumType(expr, qualifier))`.
→ **Enum witness 3 nguồn**: (1) project enum (`Alloc.Types[d.Name]` + `DecodeEnumValues`), (2) editor enum (`Editor.Enums`, `e.Types[owner]`, §3.12), (3) builtin implicit element enum (`ResolveElementEnums` + `Alloc.ElementWitness`, §3.11). **Hướng 2: GIỮ** 3 nguồn nhưng unify thành `EnumResolution{ID SymbolID, Storage CarrierID, Value EnumValue, IsElement bool, Bare bool}` typed; chặn duplicate member sớm ở parser/resolve thay vì vòng lặp runtime.

---

### 3.11 `bind/element_enums.go` — Implicit builtin element enums (dialect witness)

**`element_enums.go:15-21` `elementEnumRequest{typ, member string; id, storage uint64; lib string}`**.
**`element_enums.go:23` `validEnumIdent = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")`**.
**`element_enums.go:25-66` `requiredElementEnums`** — comment nguyên văn:

```go
// requiredElementEnums scans the indexed source for implicit element-enum
// member chains (for example VFXType.FrozenGrenade). The numeric values
// come exclusively from the reviewed dialect table captured offline;
// nothing is spawned at runtime.
```

Luồng: duyệt `idx.Files[path].RefChains` → `LastIndexByte(chain,'.')` → `validEnumIdent` cho member → `r.External(fi.Path, BuiltinDeclaration, "enum", chain[:dot], true)` → kiểm `def.ElementType != ""`, `bs.EnumsByFile[def.File][def.Name] != 0`, `filepath.IsLocal(lib) && filepath.Base(lib)==lib && validEnumIdent(TrimSuffix(lib,".fcc"))` → xác nhận member tồn tại trong `def.Members` → `requests[typ+"."+member] = {typ, member, id:bs.EnumsByFile[lib][typ], storage:bs.TypesByName[def.ElementType], lib}` → sort theo `typ+"."+member`.
→ **Single-read relevance**: `RefChains` là danh sách chuỗi do parser/IndexParsedFile trích từ cây parse; Hướng 2 nên trích trực tiếp từ `ast.MemberExpr` typed, không regex/quét chuỗi.

**`element_enums.go:68-108` `ResolveElementEnums`** — comment:

```go
// resolveElementEnums resolves required implicit enum members from the
// dialect descriptor. Missing reviewed values fail closed with an error
// that names every missing key; no stock compiler process is spawned.
```

```go
	d, err := registry.DescriptorFor(e.Profile.Profile)
	...
	v, ok := dialect.LookupImplicitEnum(d, key)
	...
	if v.Integer == 0 && !v.IsString && v.String == "" && v.Name == "" { missing = append(missing, key); continue }
	if v.Name == "" { v.Name = r.member }
	out[key] = alloc.EnumValue{Name: v.Name, Integer: v.Integer, Str: v.String, IsString: v.IsString, LocalType: v.LocalType}
	...
	return out, fmt.Errorf("missing reviewed implicit enum values in dialect %s: %s", d.ID, strings.Join(missing, ", "))
```

→ **Fail-closed có bằng chứng**: `backend_test.go:135-168 TestMissingImplicitEnumFailsClosed` & `hermetic_test.go:188-214`. **Hướng 2: GIỮ** fail-closed + danh sách đủ missing keys; thay `map[string]alloc.EnumValue` bằng `map[EnumKey]EnumValue` typed; không spawn stock.

---

### 3.12 `bind/resource.go` — Editor enum, component view, type literals, namedTypeID

**`resource.go:16-65` `bindEditorEnum`** — comment:

```go
// EditorGen binds a declared enum to either its mirrored values or its
// declaration values according to the paired symbol's ID space.
```

Token shape: 3 hoặc 5 token (`qualifier "." owner "." name`); chặn shadow bởi `c.value(owner)` / `c.value(qualifier)` / `c.Alloc.Types[owner] != 0`; `module, values := c.editorEnumValues(qualifier, owner)`; `out.Typ = owner`, `Enum=&v`, `EnumBase=e.EnumBases[owner]`, `Source={owner, module}`; `id := e.Types[owner]`; nếu `e.EnumTypes[id] == owner` → `EnumLocal=id`, `recordEnum(out, recordsBareEnumType(...))`.
**`resource.go:67-86` `editorEnumValues`**: duyệt `r.EntriesFor("enum", name)` origin `EditorDeclaration` + `r.Visible`; lấy `c.Editor.Enums[loader.SymbolSite(entry.Module.Path, name)]`; nếu 2 module có values khác nhau → `return "", nil` (ambiguity fail-closed); dùng `maps.Equal` để so sánh map values.
→ **Duplicate detection**: hai editor enum module cùng visible với **cùng** values thì OK, **khác** values thì fail-closed.

**`resource.go:88-108` `editorEnumCast`** — comment:

```go
// A cast to a generated enum of the same scalar layout is a source type
// assertion. The stock caller retains the input value and its debug site.
```

`store := e.EnumStorage[name]`; chặn nếu `store == 0 || c.Alloc.Types[name] != 0`; `allowed := value.HasRuntimeValue() || store == carrier.PinString && value.Typ == "string" || store == carrier.PinInt && value.Typ == "int"`.

**`resource.go:110-133` `bindComponentView`**: shape `expr<Type>` 4 children; `host.IsEntity()` bắt buộc; `id := c.ComponentType(text)`; nếu `id == 0` cho phép `graphImport(text, true)` (instance graph component view); đặt `host.Typ = "entity<"+text+">"`, `host.Source = {host.Typ, c.File}`, `host.ComponentView = id`. `LowerOperand` (`emit_lower.go:53-57`) ghi `f.Components[op.ComponentView] = true`.
**`resource.go:135-158` `ComponentType`**: ưu tiên `visibleDecl("component", text)` → `Alloc.Types[d.Name]`; else `Editor.Components[name]` (kèm visibility `EditorGenLibrary` khi có qualifier) → `BS.ComponentMirror[d.File][name].ID` → `BS.TypesByName[name]` (khi `BS.Components[name]`).
→ **Điểm dễ sai**: Splits qualifier bằng `QualifiedDeclaration` rồi dùng **bare `name`** cho `Editor.Components` và `BS.TypesByName` → hai component cùng tên ở hai module đụng nhau. Hướng 2: key theo `(ModuleID, Name)`.

**`resource.go:160-167` `BindTypeValue`**: `KindTypeofExpr` → `ResolveTypeLiteral` → `TypedOperand{Typ:"Type", TypeValue:&value}`.
**`resource.go:169-201` `ResolveTypeLiteral`** — comment:

```go
// A type literal can refer to a registered type or to a structural type
// that the symbol pass must intern before graph serialization.
```

Collection: `parts` = value (và key trước nếu Map), `allObjects = all part.ID == PinObject && part.Kind == ""` → nếu allObjects `ID: AssemblyGenericFamily[family], Spelling` (không intern), else `Kind: family, Key: family + string(json.Marshal(names)), Spelling, Parts`. `entity<...>` → `entityReturnBinding` hoặc `"runtime:entity:Unresolved:"+owner`, `Kind:"entity"`, `Component:component`. `namedTypeID` → `ID` + spelling; fallback `ID: RetVoid`.
**`resource.go:203-213` `boundTypeArgument`** — comment:

```go
	// Stock interns distinct unresolved arguments inside a structural
	// type. The same spelling by itself produces the unresolved sentinel.
```

→ unresolved argument `ID=0, Kind="unresolved", Key="Unresolved:"+Spelling` (khác với `RetVoid` khi đứng riêng).
**`resource.go:215-226` `typeLiteralSpelling`** — comment `A qualified and bare name share a structural key when they resolve to the same declaration at this site.` → rút gọn thành bare name nếu `namedTypeID(qualified) == namedTypeID(bare)`.
**`resource.go:228-249` `typeLiteralID`, `lowerTypeLiteral`**: đệ quy `typeLiteralID(part)` → `internType(value.Key, value.Kind, parts)`; `lowerTypeLiteral` gọi `value.RecordComponents(c.Facts)` và lưu `c.TypeOperands[operand] = id` nếu `id > Alloc.SeedEff && id <= alloc.StableMaxID && !Alloc.IsReserved(id)`.
→ **Hướng 2: BỎ** `TypeOperands map[*wire.Msg]uint64` (wire-pointer map), thay bằng `[]TypeOperandPlan` typed (v2 đã có ý tưởng `emit.TypeOperandPlan`, `api.go:89`).

**`resource.go:251-298` `namedTypeID(file, typ)`** — comment:

```go
// Resolve names using the declaration site. Builtin ABI-only scalar and
// generic spellings still come from the pinned symbol mirror.
```

Thứ tự 4 tầng:

1. Project `visibleDeclAt(file, kind, typ)` với `kind ∈ {"type","enum","tuple","alias","component","funcpoint"}` → `Alloc.Types[d.Name]`, `ok = id != 0`
2. Editor `r.External(file, EditorDeclaration, kind, typ, qualifier=="" && kind=="component")` → `e.Types[d.Name]`
3. Builtin enum `r.External(file, BuiltinDeclaration, "enum", typ, true)` → `BS.EnumsByFile[d.File][name]`
4. Nếu `qualifier == ""`: `BS.TypesByName[name]` → `BS.EnumsByName[name]` → `return 0, name == "object"` (**object đặc biệt: ID 0 nhưng ok=true**)
5. Qualified: builtin `"component"` → `BS.ComponentMirror`; builtin `"type"|"alias"` → `BS.TypesByName[d.Name]`.
   → **Điểm dễ sai**: `object` có ID=0 nhưng `ok=true`; `derivedTypeOf` xử lý `part != "object"` riêng (`typid.go:153`). Hướng 2 phải có `TypeRef.Object` riêng, không dùng 0 vừa là sentinel vừa là object.

---

### 3.13 `bind/witnessbind.go` — Canonical ID witnesses (stock parity)

**`witnessbind.go:10-34` `BindEditorIDs(ids Bindings, e *loader.EditorSnapshot)`** — comment:

```go
// BindEditorIDs binds editor components, events, enums and props into
// the canonical ID tables.
```

4 vòng lặp: `e.Components` → `NamedBindingKey(TypeSpace,"editor-type",name)`; `e.Events` → `NamedBindingKey(EventSpace,"editor-event",loader.SymbolName(site))` + `signature.ID`; `e.EnumTypes` → `(TypeSpace,"editor-enum",name)`; `e.Props` → `(PropSpace,"editor-prop", p.Component+"."+p.Name)`. Mọi ID đều đi qua `BindKey` → `Bindings.Bind` conflict check.
**`witnessbind.go:36-70` `BindStockReceiverTypes`** — comment nguyên văn:

```go
// BindStockReceiverTypes binds the stock receiver type witness: the
// stock binary uses one return type per receiver kind in a generation,
// bound only at the no-argument intrinsic with the matching opcode and
// name. An inconsistent or colliding witness cannot authorize
// comparison.
```

Luồng: `WalkCallers(g, "Graph", ...)` → lọc `OpGlobalEntity`/`OpThisEntity` → `ReceiverBindingKey(global)` → kiểm `MsgStr(Name) == "Invoke ThisEntity" | "Invoke GetGlobalEntity"` **và** `len(Params) == 0` (nếu không → `"unproved receiver shape"`) → `id := MsgVar(ReturnType)` phải `id > seed` **và** `seen[key]` nhất quán (nếu không → `"unproved receiver type %d for %s"`) → `BindKey(ids, bk, id)`.
→ **Hướng 2: GIỮ** ý tưởng witness (so sánh stock vs candidate bằng structural key), nhưng thay `map[string]uint64` + `fmt.Errorf` bằng typed `WitnessError`; không hardcode `"Invoke ThisEntity"` text làm identity (dùng `Opcode + ReceiverKind`).

---

### 3.14 `bind/entity_return.go` — Return type projection & stock return witness

**`entity_return.go:13-15` comment**:

```go
// Stock uses the plain component ID for slots and parameter metadata.
// A function returning a component-qualified entity carries the ID of
// the corresponding entity type allocated within this generation.
```

**`entity_return.go:16-62` `entityReturnClass` / `entityReturnBinding`**:

- parse `entity<owner>`; nếu `visibleDeclAt(t.File,"component",owner)` → `("runtime:entity:" + decl.File + "#" + decl.Name, Alloc.Types[decl.Name])`.
- else `QualifiedDeclaration(owner)` → bare `name`: `BS.Components[name]` → `BS.TypesByName[name]`; `Editor.Components[name]`; qualified → `BS.ComponentMirror[d.File][name].ID` hoặc `e.Components[name]`; `id == 0 → ("",0)`.
- `switch name`: `"Entity" → "runtime:thisEntity"`; `"Global" → "runtime:globalEntity"`; else `"runtime:entity:" + strconv.FormatUint(id,10)`.
  → **Hướng 2**: tách `ClassKey` thành typed sum (`LocalComponent{File,Name}`, `BuiltinComponent{ID}`, `RootEntity`, `GlobalEntity`), không ghép chuỗi `"runtime:entity:"+id`.

**`entity_return.go:64-71` `callableReturnID(result, noResult)`** — comment `A declared return and a caller share the type projection. Their respective no-result markers differ, and discarding a result preserves its type.` → function declaration dùng `RetVoid` (-1), caller dùng `RetSub` (-2).
**`entity_return.go:73-101` `returnTypeID(t)`** thứ tự: `"Property"` → `BS.TypesByName["Property"]` → `projectEnumType` → Editor (`e.Types[typ]` enum, `entityReturnClass` → `internType`, `FunctionResultClass` → `internType`) → `builtinEnumStorage` + `BS.EnumsByFile` → `storageTypeIDFor`.
**`entity_return.go:103-106` `builtinReturnKey{id uint64, name string}`**.
**`entity_return.go:108-180` `BindStockReturnTypes`** — comment:

```go
// Use stock function declaration sites and paired builtin declarations as
// independent witnesses. A conflicting raw ID leaves the corpus gate red.
```

- `classOf(typ)` = `entityReturnClass` else `FunctionResultClass`.
- `callTypes[builtinReturnKey{f.APIID, "Invoke " + f.Name}] = class`; nếu 2 callable cùng key mà class khác → `conflicts[key] = true` (bỏ qua khi walk callers).
- `record(class, f)`: lấy `ReturnType`, bỏ qua `RetVoid`/`RetSub`; `id <= e.Profile.Symbol.Seed` hoặc `seen[class] != 0 && seen[class] != id` → `"conflicting return-type witness %s=%d"`; else `BindKey(ids, FuncDerivedBindingKey(class), id)`.
- Duyệt stock graphs: map `functions[FuncCallerFieldID]`, khớp `pos` + `m.Name` từ `fi.Decls` → `record(classOf(m.Result), f)`; rồi `WalkCallers` → `record(callTypes[key], f)`.
  → **Hướng 2**: witness graph phải là typed relation `(Opcode, Callee, ClassKey) → SymbolID`, không map key ghép `"Invoke "+name`.

---

## 4. Chưa xong — các phần tiếp theo

### 3.15 `bind/types.go` — TypeShape & internType routing

**`types.go:10-13` `TypeShape{Kind, Key, Name string; Parts []string}`** — **đây chính là kiểu stringly bị AGENTS.md cấm trong `compiler-v2`** (`map[string][]any` / diagnostics chuỗi / type shape dạng text).
**`types.go:15-25` `FindTypeShape(idx, typ string)`**: `syntax.CollectionTypes(typ)` → `parts = [CleanType(elem)]` (thêm `CleanType(key)` đầu nếu Map) → `sig, _ := json.Marshal(parts)` → `Key = family + string(sig)`; else `findTupleShape(idx, typ)`.
**`types.go:27-43` `TypeShapeOfSourceType`** — comment nguyên văn:

```go
// TypeShapeOfSourceType resolves a type shape from a typed source
// type (syntax tree node) instead of its spelling: collections
// decompose from the node, named tuples from the declaration index.
// It is the typed counterpart of FindTypeShape for callers that carry
// a TypeNode (comparator witnesses); FindTypeShape remains for the
// string-based production path in derivedTypeOf.
```

→ Bằng chứng V1 đã có **hai đường song song** (string-based production vs node-based comparator) — **Hướng 2: BỎ đường string, chỉ giữ một đường typed** từ `ast.TypeRef` (`compiler-v2/ast/ast.go:71-78`) → `TypeShape{Kind TypeShapeKind, Parts []TypeKey}`.
**`types.go:45-75` `findTupleShape`**: duyệt **tất cả** `idx.Files` (không scoped!), nếu có 2 tuple cùng tên → fail-closed `(TypeShape{}, false)`; mọi member phải có `Kind=="tuple-field"`, `Name!=""`, `TypeText!=""`; `Key = "tuple:" + tuple.Name + ":" + json.Marshal(fields)`.
→ **Duplicate detection & scoped lookup khác nhau**: `findTupleShape` là global (comparator/witness), còn `tupleDeclarationAt` (`tuple_fields.go:12-20`) là scoped `visibleDeclAt`. **Điểm dễ sai cực lớn**: nếu hai file khai báo tuple cùng tên, production scoped resolve được nhưng `derivedTypeOf` → `findTupleShape` fail-closed. Hướng 2: unify một resolve scoped duy nhất.
**`types.go:77` `CleanType(s)`**: `strings.Join(strings.Fields(s), "")` (xóa mọi whitespace).
**`types.go:79-86` `memberTypeSpelling`** — comment `prefers the typed member node over the stored text spelling (identical after whitespace removal).`
**`types.go:88-98` `internType`** — comment:

```go
// internType routes graph-scope type requests through a per-graph derived
// witness map so a successful lowering can be persisted in the L2 cache.
```

`Alloc.InternType(key, kind, parts)` rồi copy `Alloc.DerivedTable()[key]` vào `c.UsedDerived[key]`. → `UsedDerived` là cơ chế L2 cache witness; Hướng 2 nên tách rõ derived-type allocation khỏi graph binding state.

---

### 3.16 `bind/binding.go` — Scope, value lookup, expression dispatcher

**`binding.go:3`** — `// Value scopes, operand binding and symbolic output declarations.`
**`binding.go:12-26` `declareSlot` / `declareTypedSlot`**:

```go
func (c *GraphCtx) declareTypedSlot(name string, typ syntax.SourceType, pos string) {
	if _, exists := c.Scope.Values[name]; exists || name == "" {
		c.unres("duplicate local:" + name)
		return
	}
	c.Scope.Values[name] = irpkg.ValueSymbol{Kind: irpkg.LocalSlot, Owner: c.Owner, Name: name, Typ: typ.Text, Position: pos, Slot: c.NextSlot, Source: typ}
	c.NextSlot++
}
```

→ **Duplicate detection**: local/param/field-shadowing cùng scope bị chặn; slot number tăng **kể cả** khi duplicate (vì `return` sớm trước `NextSlot++`). Comment `binding.go:12-14`: `Restored in V2-3d: these GraphCtx helpers were inside the excised valueScope/valueSymbol definition block in binding.go; they are bind behavior, not IR vocabulary.`
**`binding.go:28-37` `value(name)`**: `c.Scope.Find(name)` → nếu không có thì `c.fieldPos(name)` lấy field của graph hiện tại qua `graphMemberType`. → **Shadowing**: local > graph field.
**`binding.go:39-72` `graphMemberType(file, owner, m)`** — comment:

```go
	// Implicitly typed fields can contain any of the explicitly typed
	// initializer forms. Use declaration syntax, including nested type arguments.
```

Thứ tự: `m.TypeNode` → tìm `KindListT`/`KindMapT`/`KindDomainType` trong initializer → `carrier.Table.LiteralKind(m.InitText)` → cache `c.FieldTypes[fieldTypeKey{file,m.Name}]`:

```go
	// Cache the declaration's type, including the unresolved sentinel used
	// while resolving it, so inference cannot recurse through field cycles.
	c.FieldTypes[key] = typ
	binder := *c
	binder.File, binder.Display, binder.Owner, binder.Scope = file, displayPath(file), owner, nil
	if op, ok := binder.bindExpectedType(m.InitNode, typ); ok { ... c.FieldTypes[key] = typ }
```

→ **Cyclic refs**: cache sentinel `typ` (rỗng) **trước** khi đệ quy inference → chặn field-init cycle; copy `GraphCtx` value để đổi `Scope=nil`, `File=declaration file`.
**`binding.go:74-83` `callSyntax`** — comment:

```go
// The call AST retains source syntax. Resolved targets and operand types
// travel through a separate IR record consumed by wire lowering.
```

**`binding.go:94-122` `bindAfter` / `bindAfterType`** — comment:

```go
// Bind a later expression against the declarations produced by earlier
// operands. The overlay is private to this binding attempt. The enclosing
// statement commits effects only after binding has selected the call.
```

Tạo clone `Scope` (`maps.Clone(scope.Values)`) với `defer` restore; `OutputDeclarations()` của prefix được declare tạm; duplicate out name → fail. → **Hướng 2: GIỮ** transaction/overlay semantics cho out-params; implement bằng immutable scope push/pop.

**`binding.go:128-268` `bindExpectedType(expr, expected)`** — **dispatcher trung tâm, thứ tự 20 nhánh** (call order cực kỳ quan trọng; đổi thứ tự dễ đổi ngữ nghĩa):

1. `129-131`: expr nil → false
2. `132-135`: `( expr )` → unwrap đệ quy
3. `136-143`: `KindLocStrV` → bind `text` phải `"string"`, `args` phải `"List<object>"` → `LocStringIR`
4. `144-146`: `KindVectorV` → `bindVectorLiteral`
5. `147-155`: `KindBasicLit` → `carrier.Table.LiteralKind(raw)`; **nếu `(typ=="int"||typ=="float") && isBigFloatType(expected.File, expected.Text)` → `typ = "BigFloat"`** (coercion theo expected); `Position: c.pos(tokAt(literal))`
6. `156-182`: `len(tokens)==1` (single identifier):
   - `c.value(raw)` → symbol
   - `"thisEntity"` → `entity<Entity>`, `"globalEntity"` → `entity<Global>`
   - `"nil"` → `Typ:"nil", IsNil:true`
   - `carrier.Table.LiteralKind(raw)` (literal dạng token đơn)
   - `c.bindEvent("", raw)` → `eventOperand(sig.ID)` (ghi `facts.Events[id] = true`)
   - `c.bindGraphRef(raw)` → `ScriptID`/`StaticScriptID`
   - `c.bindFunctionValue("", raw, nil, expected)`
7. `183-185`: `bindProperty`
8. `186-188`: `bindGraphField`
9. `189-191`: `bindCollectionRead` (bao gồm `bindTupleField`)
10. `192-199`: `expr` dạng `qualifier.Ident` → `projectSelector` → `bindFunctionValue`
11. `200-202`: `bindVectorAxis`
12. `203-205`: `bindComponentView`
13. `206-208`: `bindEditorEnum`
14. `209-211`: `BindTypeValue` (`typeof`)
15. `212-218`: `expr` có `"as"` → `bindOperand(left)` rồi `bindCast(value, TypeAt(right, c.File))`
16. `219-229`: 3 token `A . B` → `bindEvent` → `bindEnum` → `bindPropertyValue`
17. `230-237`: 5 token `A . B . C` → `bindEnum` → `bindPropertyValue`
18. `238-240`: `bindCollectionLiteral(expr, expected)`
19. `241-243`: `bindTupleLiteral(expr, expected.Text)`
20. `244-246`: `bindOperator`
21. `247-254`: call thường `callee(args...)` → `callTarget` → `collectCallArgs` → `bindCall`
22. `255-266`: qualified call `qualifier.func(args...)` → `projectSelector` → `bindCall`
    → **Điểm dễ sai**: `expected` chỉ được dùng ở nhánh 5 (BigFloat), 4/18/19 (collection/tuple), và 10/22 (function value); **không** truyền vào `bindCall`/`bindOperator`. Enum đứng trước property value, event đứng trước enum. **Hướng 2: GIỮ thứ tự ưu tiên này dưới dạng typed `ExprKind` switch** (vì AST đã phân nhánh sẵn, không cần đoán `len(tokens)`), và đưa `expected: Option[TypeRef]` xuyên suốt mọi nhánh.

**`binding.go:270-275` `eventOperand(id)`**: `facts.Events[id] = true`; trả `TypedOperand{Typ:"EventID", Event:id}`.

---

### 3.17 `bind/binding_calls.go` — Candidate resolution, overload, default/out args

**`binding_calls.go:12-74` `callCandidates(s callSyntax)`**:

- `s.indirect != nil` → `functionSignature(s.indirect.Source)` → 1 callable
- `s.qualifier != ""`:
  - comment `A local or field shadows an import in value position. Receiver-style dispatch needs instance type and method evidence, so leave it open.` → `if _, shadow := c.value(s.qualifier); shadow && s.receiver == nil { return nil }`
  - `graphProjection(s.qualifier, s.receiver)` → duyệt `decl.Members` `m.Kind=="func" && m.Name==s.name`, dựng `loader.Callable` kèm `Position = displayPath(target.Path):m.Line:m.Col`, `GraphID: GID`, `ResultType:m.ResultNode`
  - nếu `s.receiver != nil` → `return nil` (không fallback builtin)
  - `r.QualifiedImport(..., s.qualifier, s.name)` phải `Origin == BuiltinDeclaration`, rồi lọc `BS.Callables[s.name]` theo `b.File == module.Path`
- không qualifier: `Scope.Find(s.name)` shadowed → nil; tìm local `graph` funcs trong `fi.Decls` trước; nếu có local → **không** xét builtin; else `visibleBuiltinCalls(fi, s.name)`.

**`binding_calls.go:76-105` `visibleBuiltinCalls`** — **comment WHY (quan trọng)**:

```go
// Resolve the package before considering argument conversions. In stock,
// two imported modules exporting Length are ambiguous even when the
// argument is valid for only one of their declarations.
```

```go
	...
	if module != "" && module != candidate.File { return nil } // 2 module khác nhau -> ambiguous
	...
	// Stock resolves a bare API name only through an imported package
	// (otherIdentifierPackageMapping); without an import the name is
	// undefined even when exactly one library declares it.
	return nil
```

→ **Duplicate/ambiguity detection**: chặn ambiguity **trước** khi xét argument type; bare API name **không** fallback sang library duy nhất nếu chưa import. Hướng 2: import table typed + `DiagAmbiguousCall` / `DiagMissingImport`, không dựa vào `BS.Callables[name]` global.

**`binding_calls.go:107-201` `bindCall(s callSyntax)`** — 4 pha:

1. (`115-134`) duyệt `s.args`: `KindOutVarArgExpr` → kiểm `name != ""`, không duplicate trong `outNames`, không tồn tại trong `c.Scope.Values`, thêm `TypedOperand{OutName:name, Position}`; arg thường → `c.bindAfter(ir.InputPrefix(ir.Operands), arg, "")`, nếu fail ghi `argumentGap{len(ir.Operands), arg}` (vẫn append zero operand giữ index).
2. (`138-181`) duyệt `c.callCandidates(s)`:
   - `len(f.Params) < len(args) || !acceptCallMode(f, s.mode)` → skip
   - nếu có `unbound` hoặc `len(f.Params) > len(args)`: rebind gap với `expected = f.Params[gap.index]` dùng `bindAfterType(ir.InputPrefix(candidate[:gap.index]), ...)`; append default args liên tiếp (`p.DefaultExpr != nil && !p.IsOut`), **break** nếu default không bind được hoặc không phải literal/nil (`value.Literal == "" && !value.IsNil`)
   - `len(candidate) != len(f.Params)` → skip
   - so khớp từng param: `(operation.OutName != "") != p.IsOut || (!p.IsOut && !callArgumentAssignable(...))` → fail candidate
   - **nếu `found` đã true mà có candidate thứ 2 khớp → `return {}, false`** (ambiguity fail-closed)
3. (`182-199`) nếu found: `ir.Result = {f.Result, f.File, f.ResultType}`, `checkPlatform`, `ir.Operands = matched`, gán `Typ`/`Source` cho out operands từ `ir.Target.Params[i]`, `validCallOutputs(ir)`, nếu `f.Builtin && s.builtinPosition != ""` → `ir.Position = s.builtinPosition`.
   → **Điểm dễ sai**: default argument `break` tại param đầu tiên không phải literal → các param default sau bị cắt, có thể làm call không khớp; out-arg validation vừa kiểm scope vừa kiểm `OutputDeclarations`.

**`binding_calls.go:203-218` `validCallOutputs`**: duyệt `OutputDeclarations()` của `TypedOperand{Call:&ir}`, chặn `c.Scope == nil`, duplicate trong `seen` hoặc trong `c.Scope.Values`.
**`binding_calls.go:220-231` `acceptCallMode`**:

```go
	case irpkg.CallStart: return f.Async
	case irpkg.CallWait: return f.Async && c.AsyncContext
	case irpkg.CallExpression: return !f.Async && f.Result != ""
	default: return !f.Async || c.AsyncContext
```

→ **Call mode rule**: `start` bắt buộc async, `wait` bắt buộc async + trong async context, expression bắt buộc sync + có result. Hướng 2: `ast.CallMode` enum + typed `Callable.Async`.
**`binding_calls.go:233-234`** comment mở đầu rule tiếp theo: `// EventID alone does not prove that a dispatch carries the declared payload. // Use the candidate declaration and the builtin's unique boxed-list parameter.` (triển khai ở emit/parity, không nằm trọn trong nhóm audit này).

---

### 3.18 `bind/collection_ir.go` — Collection ABI, reads/writes/literals

**`collection_ir.go:13-23` `CollectionABI`** — comment nguyên văn (bằng chứng REA):

```go
type CollectionABI struct {
	Library, Read, Write, Erased string
	// Native signatures derived from stock header-decl constructors
	// (REA: ListGetElementHeaderDecl 0x834ba0, ListSetElementHeaderDecl
	// 0x834640, MapGetElementHeaderDecl 0x835560, MapSetElementHeaderDecl
	// 0x835000): parameter type-node
	// offsets identify List/Map erased receiver, int index for List,
	// object key/value for Map, object return for reads, none for writes.
	ReadParams, WriteParams []string
	ReadReturn, WriteReturn string
}
```

**`collection_ir.go:25-32` `CollectionAPIs`**:

```go
	"List": {Library:"List.fcc", Read:"ListGetElement", Write:"ListSetElement", Erased:"List<object>",
		ReadParams:[]string{"List<object>","int"}, ReadReturn:"object", WriteParams:[]string{"List<object>","int","object"}},
	"Map":  {Library:"Map.fcc", Read:"MapGetValue", Write:"SetElement", Erased:"Map<object, object>",
		ReadParams:[]string{"Map<object, object>","object"}, ReadReturn:"object", WriteParams:[]string{"Map<object, object>","object","object"}},
```

→ **Hướng 2: GIỮ** bảng ABI này dưới dạng typed `CollectionABI{Intrinsic Opcode, ParamTypes []TypeRef, ...}` lấy từ dialect/toolchain mirror, không hardcode `"List.fcc"`/tên API text.
**`collection_ir.go:34-44` `CallableMatchesSignature`**: so sánh `len(Params)`, `Result`, từng `p.Type`, `!p.IsOut`.
**`collection_ir.go:46-51` `collectionConstructorFits`** — comment:

```go
	// List.New supplies an untyped container. A read or clone of an
	// existing List<object> keeps its object element type.
```

**`collection_ir.go:53-81` `bindCollectionRead`**: nếu 3 children có `.` → `bindTupleField`; nếu 2 children với `KindIndex` → `bindOperand(base)` → `typ = base.Source` (fallback `base.Typ, c.File`) → `typ.Collection()` → `bindAfterType([base], indexExpr, keyType)` → `assignmentCompatibleAt(keyType.File, keyType.Text, key)` → `CollectionReadIR{Family, Typ:valueType.Text, Base, Key, Source:valueType}`.
**`collection_ir.go:83-110` `collectionAPIID(spec, write)`** — **comment fail-closed (quan trọng)**:

```go
// collectionAPIID resolves a collection intrinsic by signature when a
// source declaration exists, falling back to the pinned mirror entry
// for native APIs that have no .fcc declaration (e.g. ListGetElement
// exists only in BuiltinSymbol.json). A declared candidate whose
// shape disagrees with the erased receiver fails closed.
```

Logic: `mirrorID = BS.APIsByFile[spec.Library][name]`; duyệt `BS.Callables[name]` cùng file → nếu `!CallableMatchesSignature(...) || cand.APIID != mirrorID` → `return 0`; có sigID thì trả, else `mirrorID`.
→ **Điểm dễ sai**: trả `0` khi signature disagreement → `lowerCollectionRead`/`Write` gọi `unres` fail-closed, **không** fallback mirror. Hướng 2 giữ nguyên fail-closed này.
**`collection_ir.go:112-121` `lowerCollectionRead`** → `wire.Caller(pos, "Invoke "+spec.Read, id, [base,key], nil)`.
**`collection_ir.go:123-159` `bindIndexedUpdate`** — comment:

```go
// Capture dynamic address operands once, then use the same typed address
// for reading and writing the element. Native temp slots live to block exit.
```

`assignmentCompatibleAt(n.Source.File, n.Typ, ir.Value)`; `capture(value)` bỏ qua literal/enum/nil, else tạo `LocalIR{Declaration: fmt.Sprintf("%s:$modify:%d", ir.Pos, slot-c.Scope.BaseSlot), Value:value}` + `ValueSymbol` slot mới; `n.Base, n.Key = capture(...)`; `current = TypedOperand{CollectionRead:n}`; `bindCompoundOperator` (cho phép int64, `operators.go:78-83`); kiểm lại `assignmentCompatibleAt`; set `ir.Value`, `ir.Assignment = "="`.
→ **Điểm dễ sai**: `$modify:<slot>` name ghép từ `ir.Pos` → position text ảnh hưởng debug identity; Hướng 2 dùng `Span` typed.
**`collection_ir.go:161-170` `lowerCollectionWrite`** → `statementCaller(pos, "Invoke "+spec.Write, id, [base,key,value], nil)`.
**`collection_ir.go:172-229` `bindCollectionLiteral`**:

- Map (`KindMapV`): `typ` từ `KindMapT` hoặc `expected`; phải `family=="Map"`; mỗi entry đúng 2 expression; `bindTypedValue(key,keyType)` + `bindTypedValue(value,valueType)`.
- List (`KindListV`): `typ` từ `KindListT` hoặc `expected`; comment `Empty braces use the list grammar alternative even in Map context.` → nếu `expected` là Map và `len(items)==0` → trả empty Map entries; nếu `typ == "object"` → `List<object>`; nếu `typ.Text == ""` và empty → fail; mỗi item `bindTypedValue(item, element)`.
  **`collection_ir.go:231-247` `lowerMap`**: `VarValueFieldIsMap:1`, `MapValueFieldKeys`, `MapValueFieldValues`.
  **`collection_ir.go:249-269` `lowerValueWrite`** — comment:

```go
// A local setter retains both the numeric slot and the declaration's
// debug identity. Modes are the same as project-property setters.
```

`propertyAssignmentMode(target.Typ, assignment)` + `assignmentCompatibleAt(target.Source.File, target.Typ, v)`; `LocalSlot` → `OpSetLocalVarByIndex` [slot, rhs, mode, pos]; else `OpSetSelfGraphProperty` [pos, rhs, mode].

---

### 3.19 `bind/operators.go` — Operator table & numeric coercion

**`operators.go:10-29` `binaryOperators`** map text → `irpkg.BinaryOperator{Op, Selector}`:
`<,<=,>=,>,==,!=,&&,||` → `OpCompare(1060)` selector 1..8; `+,-,*,/,%` → `OpArithmetic(1061)` selector 1..5; `&,|,^,<<,>>` → `OpBitwiseCommon(117)` selector 6..10.

**`operators.go:31-70` `bindOperator`**: `!` → `Not` (`Typ:"bool"`); unary `-` → `*` with `-1` literal, **chỉ** nhận `numberType(v.Typ) || v.Typ == "BigFloat"`; 3 children paren → unwrap; binary: `l = bindOperand(k[0])`, `r = bindAfter([l], k[2], "")`; thử `bindVectorOperator` trước `bindBinaryOperator`.

**`operators.go:72-83` `bindBinaryOperator` / `bindCompoundOperator`** — comment:

```go
// A compound write uses the same scalar operator as its read/compute/write
// expression, with the write site as the position of the generated operation.
// bindCompoundOperator serves indexed compound updates, whose
// read-compute-write lowering accepts int64 arithmetic even though
// stock rejects int64 in arithmetic expressions.
```

**`operators.go:85-133` `bindBinaryOperatorMode`**:

- `token == "+"` và một bên `"string"` → `Concat: true`, `Typ:"string"`
- `OpBitwiseCommon`: cả hai phải `"int"`, `pos = leftPos` (position rule khác thường!)
- `OpArithmetic`: `numericForArithmetic(typ) || allowInt64 && typ=="int64"`; `%` chặn `BigFloat`; result type precedence `BigFloat > float > Number > int64(only allowInt64) > l.Typ`
- `OpCompare`: `==`/`!=` comment `// OB56 accepts equality between unrelated types with a warning.` không kiểm type; `&&`/`||` cả hai `"bool"`; còn lại `canOrder(l) && canOrder(r)`; result `"bool"`.

**`operators.go:135-152` numeric rule** — comment:

```go
// Stock arithmetic expressions accept int, float, Number and BigFloat
// operands; int64 is rejected (Error_NonNumericForArithmetic), and the
// modulus operator additionally rejects BigFloat.
func numericForArithmetic(typ string) bool {
	return numberType(typ) || typ == "BigFloat"
}
```

`canOrder(value)`: `IsNil || numberType || carrier.Table.IsNumeric(value.Typ)` OR `scalarCarrier(file, value.Typ)` là numeric → cho phép enum orderable qua carrier.
→ **Điểm dễ sai**: 3 bộ numeric khác nhau: arithmetic `{int,float,Number,BigFloat}` (không int64), loop `{int,float,Number}` (không BigFloat/int64), compound indexed update thêm int64. Hướng 2: 3 named predicate có test riêng.

**`operators.go:154-200` `lowerOperator`, `lowerBinary`**: `Not` → `OpNot` + return `carrier.PinBool`; `Concat` → `BS.UniqueAPI("Connect")` + return `PinString` (fail-closed `"string-connect"`); binary params `[left, VarValueInt(Selector), right]`, Bitwise `[left,right,VarValueInt(Selector)]`; return `PinBool` / `numberTypeID()` / `PinInt`.

---

### 3.20 `bind/project_calls.go` — Graph imports, projections, field addresses, assignment modes

**`project_calls.go:15-61` `graphImport(qualifier, instance)`**:

- `qualifier == "" || Alloc == nil` → false
- `!instance`: `c.value(qualifier)` shadowed → false
- `qualifier == c.Owner`: tìm `d.Kind=="graph" && d.Name==qualifier && d.IsStatic != instance` trong file hiện tại → `CandidateGraphID`
- duyệt `caller.Imports` khớp `im.Alias == qualifier`, **chặn** nếu tìm thấy >1 import hoặc `im.Ident != ""` (import cụ thể symbol không phải graph); `target = ManifestImportTarget`, bắt buộc `.fcg`; `fi.ParseErrs != 0` → false; tìm graph `d.IsStatic != instance`.
  → **Điểm dễ sai**: `d.IsStatic != instance` — instance receiver (`instance=true`) cần **non-static graph**, static/receiver-nil cần `IsStatic=true`; nhưng `graphProjection` (`73-79`) có ngoại lệ: nếu `receiver.Entity == "globalEntity"` và lần đầu fail → thử `graphImport(qualifier, false)` (globalEntity dùng static graph).

**`project_calls.go:63-71` `bindGraphRef`**: instance → `Typ:"ScriptID"`, static → `Typ:"StaticScriptID"`, `GraphRef: id`.
**`project_calls.go:80-96` `projectSelector(left)`**: bare alias → `(alias, nil, true)`; hoặc 4 children `left < Type >` với `receiver = bindOperand(k[0])` phải `receiver.IsEntity()` → `(tokTextJoined(k[2]), &receiver, true)`.
**`project_calls.go:98-137` `bindGraphField`**: shape `left . right` (`KindQualifiedIdent`) → `projectSelector` → `graphProjection`:

- nếu không khớp và `receiver != nil` → fail
- nếu không khớp và `receiver == nil` → fallback `bindEditorGraphField(qualifier, name)`, set `GID, Typ, Position=field.ID, External=true, Source={member.Typ, c.File}`
- nếu khớp: `field.GID = GID`, `field.Self = fi.Path == c.File`, duyệt `d.Members` `m.Kind=="field" && m.Name==name`; `typ = graphMemberType(fi.Path, d.Name, &m)`; chặn `field.Typ != "" || typ.Text == ""` (duplicate field); `field.Position = displayPath(fi.Path):m.Line:m.Col`.
  **`project_calls.go:139-150` `runtimeEntity(name,pos)`**: `OpThisEntity` `"Invoke ThisEntity"` / `OpGlobalEntity` `"Invoke GetGlobalEntity"`; nếu `Editor != nil` → `f.V[ReturnType] = internType("runtime:"+name, "entity", nil)`.
  **`project_calls.go:152-162` `lowerGraphField`** → `OpGetGraphField(2003)` với `fieldAddress` `[receiver, GID, Position]`; `pos = MemberPosition` hoặc `SelectorPosition` nếu có receiver.
  **`project_calls.go:164-186` `lowerGraphFieldWrite`** — comment:

```go
	// Stock addresses writes to a declaration in the current graph by
	// its local field key, including qualified writes through a receiver.
```

`field.Self` → `lowerValueWrite` (local field key); else `propertyAssignmentMode` + `assignmentCompatibleAt` → `OpSetGraphField(2002)` `[receiver, GID, Position, rhs, mode]`.
**`project_calls.go:203-210` `propertyAssignmentMode(typ, assignment)`**:

```go
	if assignment == "=" { return 0, true }
	op := binaryOperators[strings.TrimSuffix(assignment, "=")]
	return op.Selector, strings.HasSuffix(assignment, "=") &&
		(op.Op == OpArithmetic && (typ == "int" || typ == "int64" || typ == "float" || typ == "Number" || typ == "BigFloat") || op.Op == OpBitwiseCommon && typ == "int")
```

→ **Điểm dễ sai**: `binaryOperators` map lookup không kiểm `ok`; nếu `op` zero value (`Op:0, Selector:0`) thì trả `(0,false)`, an toàn nhưng ngầm. `+=` trên `string` bị xử lý riêng ở `graphfile.go:527-531` và `569-585` (rewrite sang StrConcat), không qua mode này.

---

### 3.21 `bind/editor_graphs.go`, `bind/builtin_bind.go`, `bind/listeners.go`

**`editor_graphs.go:5-35` `bindEditorGraphField(local, name)`**: `c.value(local)` shadowed → false; duyệt `r.ProjectImports(r.SourceModule(c.File))` với `im.Import.Ident != ""`; alias = `im.Alias` hoặc `im.Import.Ident`; phải khớp `local`; `g := e.Graphs[SymbolSite(im.Module.Path, im.Import.Ident)]`; nếu `picked.ID != "" || g.ID == "" || im.Module.Origin != EditorDeclaration` → fail (chặn ambiguity); trả `picked, picked.Fields[name], ok`.

**`builtin_bind.go:9-18` `BindBuiltinPropertyNames`** — comment `binds every indexed builtin property ID to its display name for the canonical comparator.` → `NamedBindingKey(PropSpace,"builtin-prop",name)`.
**`builtin_bind.go:20-60` `bindBuiltinProperty(text, member, pos, host)`**:

- `c.Alloc.Types[owner] != 0` → false (project declaration ưu tiên)
- duyệt `BS.Properties[owner+"."+member]`, bỏ qua nếu `BS.PropertyNames[p.ID] == ""`
- `imported := qualifier == "" && p.Library == "StdLibrary.fcc" || registry.Visible(...)` → `visible`; else nếu `qualifier == ""` → `prelude`
- `if len(visible)==0 { visible = prelude }` — comment:

```go
		// Some partial builtin components are visible through their base
		// component even when the file declaring the field was not imported.
```

- consistency check: mọi `p` trong visible phải cùng `ID`, `Type`, `ReadOnly`, `Platform`, nếu không → fail-closed
- `checkPlatform`, trả `PropertyIR{Component:owner, Member:member, Source:{selected.Type, selected.Library}, ID, Receiver:host, ReadOnly}`.

**`listeners.go:8-38` `listenerID(qualifier, name, params)`** — comment:

```go
// Pin a listener to either a source event declaration or an unambiguous
// official declaration paired with the builtin numeric symbol mirror.
```

- `bindEvent` thành công → `checkPlatform` + `sameParamTypes(sig.Params, sig.Module, params, c.File)`
- else qualifier → `QualifiedImport` phải BuiltinDeclaration
- duyệt `BS.Listeners[name]` lọc theo module và `sameParamTypes`; nếu 2 candidate khác `ID` hoặc `Platform` → fail-closed (`return 0,false`); `checkPlatform`; trả `selected.ID`.

---

## 5. `bind` — Statements, control flow, symbol phase, assembly

### 5.1 `bind/body_ir.go`

**`body_ir.go:12-22` `bindAnonymous`**: slot = `table.base + len(table.funcs)`, tạo `name = fmt.Sprintf("AnonFunc:%d:%d", token.Line, token.Col)`, `child := *c`, `bindFunction(header, name, c.pos(token), body, c.NextSlot)`; comment stock: `Stock registers the literal body at this site without an assignment caller.` (`111`).
**`body_ir.go:24-30` `commitOutputs`**: declare mọi `OutputDeclarations()` của operands vào scope.
**`body_ir.go:36-52` `bindBlockFrom`** — comment:

```go
// Native debug temporaries count declarations made by the frame prefix,
// including function parameters and iterator slots installed before a body.
```

Tạo `irpkg.NewScope(parent)`, `Scope.BaseSlot = frameBase`, `defer restore`; duyệt `KindStatement`.
**`body_ir.go:54-69` `lowerBlock`**: với mỗi statement, emit `lowerLocal` cho `stmt.Assignment.Locals` **trước** `lowerStatement(stmt)` (capture temps).
**`body_ir.go:71-109` `bindStatement`** dispatch: `LocalVarDecl`, `VarModify`, `VarSelfModify`, `ReturnStmt`, `FuncCallStatement` (+`commitOutputs(Call)`), `IfStmt|ForStmt|WhileStmt` → `controlAST` → `bindControlStatement`, `BreakStmt|ContinueStmt` chỉ hợp lệ khi `c.LoopDepth != 0` (else `c.unres("jump-outside-loop:...")`), `FuncPointModify` → `bindAnonymousModification`, default `unres("unsupported-statement:...")`.
**`body_ir.go:124-150` `lowerStatement`**: `Result` → `LowerOperand` rồi `OpProcessCtlReturn`; `Jump` → `OpProcessCtlBreak`/`OpProcessCtlContinue`.
**`body_ir.go:152-161` `omitReleaseCall`** — comment:

```go
// The reviewed CallStack.Filter uses builtin IDs, so aliases share the same
// rule for optimized compilation.
```

Bỏ `LogInfo`, `LogWarning`, `LogError`, `Assert` từ `BS.APIsByFile["StdLibrary.fcc"]` khi `!Alloc.Debug && Editor != nil && target.APIID != 0 && target.Builtin`. → **Điểm dễ sai**: rule này được lặp ở `symbol_phase.go:114` và `body_ir.go:131` — nếu chỉ bỏ một chỗ, symbol phase intern type thừa/thiếu → lệch ID.

---

### 5.2 `bind/control.go`

**`control.go:11-24` `branchSyntax`, `controlSyntax`** typed syntax adapters.
**`control.go:26-61` `controlAST`**: `IfStmt` → arms `ElseIfBranchStmt`/`IfBranchStmt`/`ElseBranchStmt` (else condition nil); `WhileStmt` → 1 expression; `ForStmt` → `ForClause` (`IndexControl`) hoặc `RangeClause` (`RangeControl`), args = `KindExpression`, names = `KindQualifiedIdent`; valid cần `body != nil && len(args) > 0`.
**`control.go:63-76` `bindControlStatement`**: gọi `bindControl` → nếu fail `c.unres("control-binding:...")`; `commitOutputs(ir.Values...)`; `ir.Body = c.bindLoopBody(ir.Vars, s.body)` (body luôn bind kể cả khi invalid).
**`control.go:78-138` `bindControl`**:

- `WhileControl`: đúng 1 arg, `read(arg, false)`
- `IndexControl`: đúng 1 name + 2 hoặc 3 args; `addVar(name, "int")`; mọi arg phải `LoopIndexType`; nếu 2 args → `strconv.ParseInt(literalOnly(...))` cả hai phải literal int, tự tính `step = 1` hoặc `-1` nếu `a > b`, append literal step
- `RangeControl`: đúng 2 names + 1 arg; `bound` → `typ = ir.Values[0].Source` (fallback `.Typ, c.File`); `typ.Collection()` → `addVar(name0, key)`, `addVar(name1, element)`, trả `iterable`
  → **Điểm dễ sai**: `literalOnly` (`graphfile.go:601-630`) chỉ chấp nhận literal bọc trong `primaryExpr/operand`; 2-arg for với biến bound bị từ chối dù `LoopIndexType` đúng.
  **`control.go:140-161` `bindBranches`**: mỗi arm condition bind + `commitOutputs(guard)` (out-params trong if condition có thể declare vào scope arm); else condition = `bool true`; invalid arm → `ir.Valid = false` + `c.unres`.
  **`control.go:163-184` `lowerBranches`**: bỏ arm invalid, `OpCodeBlock(1011)` cho từng body, `OpProcessCtlIf(1001)`.
  **`control.go:186-217` `lowerControl`**: `operands = [v.Position strings cho ir.Vars] + [values]`; `While`→`OpProcessCtlWhile(1007)`, `Index`→`OpProcessCtlForIndex(1002)`, `Range`→`OpProcessCtlForRange(1020)`.
  **`control.go:219-231` `bindLoopBody`**: `c.LoopDepth++` **trước** bind body (cho phép break/continue), `defer` restore scope/slot/depth; declare iterator vars với tên/type/position.

---

### 5.3 `bind/graphfile.go` — File-level bind & lower (731 dòng)

**`graphfile.go:1-45`** comment shape wire transcribed từ stock dumps (`TestPhase3DumpGraph`), liệt kê field `Graph{1:registrationID, 2:Rules, 3:Variables, 4:Functions, 5:Name, 6:declare}`, `VarDef`, `FuncCaller`, `Rule`, statement opcodes. → Tài liệu WHY gốc cho wire shape; Hướng 2 chuyển sang schema typed (`compiler-v2/contract/wire.go`).

**`graphfile.go:58-76` `fieldPos(name)`**: tìm `graph` decl đầu tiên trong `Idx.Files[c.File]`, member `Kind=="field" && Name==name` → `"<Display>:<Line>:<Col>"`. Dùng bởi `value(name)` (`binding.go:32`) để graph field đứng sau local scope.
**`graphfile.go:78-101` `typeID`, `numberTypeID`, `typeIDFor`, `typeIDAt`** wrappers.
**`graphfile.go:103-163` `storageTypeIDFor(file, t)`** — **comment WHY nguyên văn**:

```go
// Graph variables, function signatures and local slots erase the collection
// shape on the wire while the source binder retains the key/element types.
// storageTypeIDFor is the syntax.SourceType-carrying storage projection:
// inline function types and collections are recognized from the
// parsed node when present, with text only as fallback.
```

Thứ tự 10 nhánh:

1. `typ == "nil"` → `RetSub` — comment `An inferred nil local keeps the nil type node's ID (-2) as its storage type in stock (audit E-021).`
2. `visibleDeclAt(file,"alias",typ)` → `carrier.PinObject`
3. `functionSignature(t)` → `BS.TypesByName["FuncPoint"]`
4. `namedTypeID(file,typ) == BS.TypesByName["Property"]` → storage carrier `BS.TypesByName["int64"]` (fallback `carrier.PinInt64`) — comment `Storage carrier for Property is int64, derived from the pinned mirror instead of the bare constant.`
5. `projectEnumType` → id
6. `builtinEnumStorage` → id
7. `Alloc.ElementStorage(typ)` → id
8. Editor `EnumBases[typ]` → recursive `typeIDOfSourceAt`; `EnumStorage[typ]` → id
9. `t.Collection()` hoặc tuple (`family = "List"`) → `typeIDOfSourceAt(abi.Erased)` (`List<object>`/`Map<object, object>`)
10. `typeIDFor(file,t)`
    → **Hướng 2: GIỮ** tách `SourceType` vs `StorageType` dưới dạng hai field typed trên `ResolvedType`, không hai hàm trả `uint64` dễ nhầm.

**`graphfile.go:165-237` `BindGraphFile`** — comment:

```go
// bindGraphFile resolves names, scopes and declaration facts for one .fcg
// file. It never lowers wire messages and never allocates derived type IDs,
// so the symbol phase can run every binding before IDs are frozen.
```

Luồng: tìm `graph` decl đầu tiên; `platform := gd.Platform` (default `"server"`); tạo `GraphCtx{..., Unresolved: map[string]bool{}, Facts: alloc.NewFacts(), UsedDerived: ..., FieldTypes: ...}`; `CandidateGraphID`; nếu `gd.IsStatic` → `c.Anonymous = &anonymousTable{graph: GID}`, `base++` cho mỗi `func` member; `decl := findChild(findChild(root,KindGraphFile),KindGraphDecl)`; `bg.Fields = c.bindGraphFields(decl)`; `walk(decl)` tìm `KindFuncDecl` → `bindNamedFunction`, `KindEventDecl` → `bindEventRule`, **dừng ở `KindCodeBlock`**; comment:

```go
	// Functions and rules: walk the tree to find funcDecl/eventDecl nodes
	// in source order (index Members loses body subtrees, so re-walk root).
```

Nếu `c.Anonymous != nil` → append `c.Anonymous.funcs` **sau** named functions.
→ **Điểm dễ sai**: `walk` dừng ở `KindCodeBlock` → anonymous function **bên trong thân hàm** không bị bind bởi `walk`; chúng được bind qua `bindAnonymous` trong `bindLocal`/`bindAnonymousModification`, nên thứ tự xuất hiện trong `bg.Functions` là tất cả anon appended cuối theo thứ tự gặp.
**`graphfile.go:239-274` `LowerGraphFile`** — comment:

```go
// lowerGraphFile builds the Graph Msg for a previously bound .fcg file.
// The allocator is frozen at this point: lowering only reads type IDs and
// writes facts into the file-local table.
```

Tạo `GraphCtx` mới chia sẻ `Unresolved`, `Facts`, `Derived`, `TypeOperands`; `Graph{1:GID, 2:Rules, 3:Variables, 4:Functions, 5:Name, 6:graphDeclareValue}`; lower fields/functions/listeners.

**`graphfile.go:276-306` `bindGraphFields`** — duplicate field check:

```go
		if seenFields[m.Name] {
			c.unres("duplicate graph field:" + m.Name + ":" + f.Pos)
		}
```

`init` từ `KindOperand` hoặc `KindIdentLiteralValue`; `bindExpectedType(init, TypeAt(m.TypeNode,c.File))`; nếu implicit type (`f.Typ == ""`) lấy `op.Typ`/`op.Source`; `f.Compatible = ok && !op.IsNil && c.assignmentCompatible(f.Typ, op)`.
→ **Điểm dễ sai**: `!op.IsNil` khiến field init `nil` **không** compatible dù `nullableDeclaration` cho phép nil; `initialOperand()` cũng loại `IsNil`.
**`graphfile.go:308-334` `lowerGraphFields`**: không init → `scalarDefault(f.Typ)`; có init → `initialOperand()` → `LowerOperand`, nếu `!f.Bound || (value == nil && !f.Value.IsNil)` → `unres("graph-default:...")`; `VarDef{1:f.Pos, 2:f.Name, 3:f.StorageID(if !=0), 4:Sub(value)}`.

**`graphfile.go:336-356` `bindNamedFunction`, `bindFunction`**:

```go
	if result.Text != "" && !blockHasReturn(f.Body) {
		c.unres("missing-return:" + pos)
	}
```

`blockHasReturn` (`358-375`) đệ quy vào `Control.Body` và `Control.Arms[].Body` (nhưng **không** kiểm `AsyncContext` hay `jump`).
**`graphfile.go:377-404` `bindEventRule`**: header `KindEventListenHeaderDecl` hoặc `KindEventHeaderDecl`; `qs = findChildren(hdr, KindQualifiedIdent)`; `name = identOf(last)`, `owner = identOf(first)` nếu >1; `listenerID(owner, name, params)` → nếu không known `unres("event-type:...")`; `FunctionIR{..., EventID:&evType}`; `bindFunctionBody(..., async=true)`.
**`graphfile.go:406-417` `bindFunctionBody`** — **comment WHY (loop depth)**:

```go
	// loopDepth is inherited from the definition site: stock accepts
	// break/continue inside an anonymous function defined in a loop.
```

Copy `binder := *c`, `Scope = NewScope(nil)`, `NextSlot = firstSlot`, `AsyncContext, ReturnSource = async, f.Result`; declare params slots; `bindBlockFrom(body, firstSlot)`.
**`graphfile.go:419-469` `bindLocal`**: expected `KindDomainType`; expression → `bindExpectedType` + `assignmentCompatibleAt`; anonymous → `sameFunctionType`; không init → `DefaultValue: true`; `declareTypedSlot(name, ir.Type, pos)` **trước** `bindAnonymous` (scope có sẵn biến đang định nghĩa); `ir.Type.Text == ""` → `unres("local-type:...")`.
**`graphfile.go:471-483` `lowerLocal`** → `OpDefLocalVar(2004)` `[declaration(hoặc ir.Pos), value, boxedTypeOrInt64(ir.StorageID)]`.
**`graphfile.go:485-496` `localDefault`** — comment:

```go
// Scalar defaults use the same carrier in named fields and local slots
// (carrier registry, D-050). Missing reference defaults are represented
// separately by each storage site.
```

`scalarDefault(typ)` → nếu nil và `!isKnownType(file,typ)` → `nil` (gây `unres("local-encoding")`); nếu known → `{}`.

**`graphfile.go:498-599` `bindAssignment`** — **6 dạng target theo thứ tự**:

1. `bindCollectionRead(lhs)` → `ir.Index`
2. `bindGraphField(lhs)` → `ir.Field`
3. `bindProperty(lhs)` → chặn `property.ReadOnly` → `unres("Error_Readonly:...")`; `propertyAssignmentMode`; đặc biệt `string +=` comment:

```go
		if property.Source.Text == "string" && assignment == "+=" && !unitStep {
			// Rewritten to an explicit StrConcat below (stock
			// StrConcatHeaderDecl), so no setter mode is needed.
			allowed, mode = true, 0
		}
```

không allowed → `unres("replication-assignment:...")` 4. `bindVectorAddress(lhs)` → `typ.Text = "float"`, `ir.Call = bindVectorWrite` 5. `c.value(bareValueName(lhs))` → `ir.Symbol` 6. không khớp → `unres("assignment-target:...")`
Sau đó: `value = default int literal "1"` nếu `unitStep`, else `bindAfterType(address, rhs, typ)`; `ir.Property` phải `assignmentCompatibleAt`; `commitOutputs(address...)`; `ir.Assignment == "+=" && !unitStep` → rewrite `string` thành `bindBinaryOperator("+", ...)` + `ir.Assignment = "="` + `ir.PropertyMode = 0`; `ir.Index` → nếu `assignment != "=" && Editor.Contract.IndexedUpdate` → `bindIndexedUpdate`, else chỉ `=` + `assignmentCompatibleAt`; `commitOutputs(value)`.
→ **Điểm dễ sai**: `commitOutputs(address...)` sau khi bind rhs (scope chỉ chứa out-params từ address sau khi rhs đã bind xong); `Error_Readonly` là stringly diagnostic nên không có `DiagCode` typed.

**`graphfile.go:632-645` `bindSelfModify`**: `++ → bindAssignment(lhs, nil, "+=", true)`, `-- → "-="`.
**`graphfile.go:647-662` `bindReturn`**: kiểm `(expr != nil) != (c.ReturnSource.Text != "")` → `unres("return-value:...")`; bind expr với `c.ReturnSource`; không expr → `TypedOperand{IsNil:true}`.
**`graphfile.go:664-670` `lowerRead`**: `LocalSlot` → `OpGetLocalVarByIndex(95)` `[int(slot), string(pos)]`; else `OpGetSelfGraphProperty(2014)` `[string(pos)]`.
**`graphfile.go:672-700` `callTarget` / `indirectCallTarget`**: `bareValueName` → nếu `c.value(name)` tồn tại và `functionSignature(point.Source)` → indirect call; ngược lại `callSyntax{name}`; dạng `a.b` → `projectSelector`; 3 token `A.B` → qualifier/name; cuối cùng `bindOperand(lhs)` → indirect nếu function typed.
**`graphfile.go:702-731` `bareValueName`, `tailIdent`, `collectCallArgs`**: `bareValueName` chỉ khi `len(allChan0(n)) == 1`; `collectCallArgs` lấy `KindExpression` và `KindOutVarArgExpr` từ `rest`.

---

### 5.4 `bind/symbol_phase.go` — Deterministic pre-freeze type allocation

**`symbol_phase.go:10-24` comment nguyên văn (invariant cốt lõi)**:

```go
// Deterministic symbol phase for graph files.
//
// Binding runs first for every .fcg file and produces BoundGraph values.
// resolveBoundGraphTypes then replays the type-resolution order that the
// lowering pass would use, so every derived/runtime type ID is allocated
// exactly once, in canonical file order, before any worker lowers a graph.
// After freezeTypes, lowering only reads the immutable table; a missing
// request is a compiler bug reported as a fail-closed diagnostic instead of
// an order-dependent allocation.

// resolveBoundGraphTypes allocates all type IDs a later lowerGraphFile call
// can request. The traversal mirrors the lowering order in emit_lower.go,
// emitgraph.go, body_ir.go and control.go; keeping it adjacent to those
// files makes drift visible in review. Missing entries are caught by the
// frozen internType fail-closed path.
```

**`ResolveBoundGraphTypes` (`25-49`)**: fields (`initialOperand` → `resolveOperand`, rồi `f.StorageID = storageTypeIDFor(c.File, effective)`) → `resolveFunctionTypes` cho `Functions` rồi `Listeners`.
**`PreInternAssemblyFieldTypes` (`51-80`)** — comment `preInternAssemblyFieldTypes interns derived func classes used by tuple/component field types before the type table is frozen...`; duyệt `idx.Order`, `tuple|component`, `tuple-field|field`, `functionSignature` → `FunctionResultClass` → `internType(class,"func",nil)`.
**`resolveFunctionTypes` (`82-94`)**: `resolveBlock(f.Body)` **trước** `f.ParamIDs` và `f.ResultID = callableReturnID(f.Result, RetVoid)` nếu không event.
**`resolveBlock`/`resolveStatement`/`resolveLocal`/`resolveAssignment`/`resolveGraphFieldWrite`/`resolveGraphFieldAddress`/`resolveControl`/`resolveOperand`/`resolveCall`/`resolveOperator`/`resolveRuntimeEntity` (`96-255`)**: replay đúng thứ tự `lowerBlock`/`lowerStatement`/`LowerOperand`:

- `resolveStatement` bỏ qua `stmt.Call` nếu `omitReleaseCall` (khớp `body_ir.go:131`)
- `resolveControl` branch: `resolveBlock(arm.Body)` **trước** `resolveOperand(arm.Condition)` (khớp `lowerBranches` (`control.go:167-171`) lower body trước condition!)
- `resolveCall`: indirect/receiver/globalEntity → operands → `ResultID = callableReturnID(ir.Result, RetSub)`
- `resolveOperator`: left → (nếu `Not` return) → right → (nếu `Concat` return) → nếu `OpArithmetic` gọi `c.numberTypeID()` — comment `lowerBinary resolves the Number carrier after both operands.`
  → **Hướng 2: GIỮ** ý tưởng "two-pass: resolve → freeze → emit", nhưng **BỎ** việc replay thủ công hai bộ traversal dễ drift: thay bằng một IR typed duy nhất chứa mọi `TypeRequest` (syntax-directed, single pass), rồi allocate theo thứ tự canonical. Bằng chứng drift risk: chính comment `symbol_phase.go:23` thừa nhận phải giữ hai file cạnh nhau.

---

### 5.5 `bind/assembly.go` — Reading emitted ownership edges back

**`assembly.go:11-12` `const AssemblyTupleDeclare = 64`** — tag declare của tuple.
**`assembly.go:14-94` `AssemblyBindings(assemblies)`** — comment:

```go
// Read the emitted ownership edges independently of the allocator. Build the
// maps over all assemblies before canonicalizing any cross-file references.
```

2 pha:

- Pha 1 (`19-55`) duyệt **mọi** assembly: `TypeTreeFieldTypeMap` → `TypeSpace[id]=name`; nếu `field 1 == 64` → `TupleSpace[id]=name`; `CmpProps` → `props[id]=name`, chặn `id==0 || name=="" || (ok && old != name)`; `CustomEventData` → `EventSpace`; field `4`(api map) → `ApiSpace`.
- Pha 2 (`56-78`): `bindAssemblyAliasNodes(b, tree)` rồi `TypeTreeFieldComponents` → `owner = b[TypeSpace][ownerID]`, mỗi `propID` trong `MsgPacked(TypeCompFieldProps)` → `PropSpace[propID] = owner + "." + props[propID]`, chặn owner/prop unresolved; cuối mọi `props` phải có owner (`"property %d has no owner"`).
- Pha 3 (`79-92`) duplicate name detection:

```go
	for space, ids := range b {
		if space == EventSpace {
			// Identical header event declarations in separate files get
			// distinct stock IDs; canonical identity is the event name.
			continue
		}
		seen := map[string]uint64{}
		for id, name := range ids {
			if old, ok := seen[name]; ok && old != id {
				return nil, fmt.Errorf("ambiguous declaration %q: %d and %d", name, old, id)
			}
```

→ **Điểm dễ sai**: `EventSpace` **được phép** nhiều ID cùng tên (header event per-file), các space khác thì không; `seen` duyệt `map[uint64]string` (iteration order không deterministik) nên **thông báo lỗi có thể khác nhau giữa các lần chạy** dù tập conflict giống nhau. Hướng 2: sort ID trước khi detect conflict để error deterministic.
**`assembly.go:96-138` `bindAssemblyAliasNodes(ids, tree)`**: lấy các `UgcType` có `UgcTypeFieldDeclare == 4`: có tên → `roots` (sort theo name), không tên + `id != 0` → `unnamed[id]`; DFS từ root qua `UgcTypeFieldBaseTypeIDs` và `UgcTypeFieldAcceptTypeIDs`, đặt tên `fmt.Sprintf("alias:%s/%d/%d", name, field, i)` cho unnamed child; `visit` kiểm `child == nil || ids[TypeSpace][id] != ""` → skip (đây là cycle guard ngầm vì child đã bound thì không đệ quy tiếp).
→ **Cyclic refs**: alias cycle trong assembly không bị phát hiện lỗi mà bị **bỏ qua** ở `visit` (đã bound), rồi `validateAliases` (`resolve.go:39-84`) mới phát hiện `cyclic alias`. Hướng 2: detect cycle ở resolve phase bằng visited set.

---

## 6. `compiler/internal/validate/*` — Independent bundle validator

### 6.1 `validate/validate.go` — `ValidateErr` (564 dòng)

**`validate.go:20-32` `Options`** — comment:

```go
// Options is the complete input to an independent validation run.
// Workers bounds parallel per-graph validation. Zero or negative means
// sequential. Worker count never changes the reported result: errors
// are collected in sorted graph-ID order.
```

**`validate.go:34-48` `manifestDoc`, `manifestRow`**: `ScriptDepend map[string]manifestRow`, `ModuleDepend []string`, `ForceExportScripts map[string][]string`, `GraphID2Path map[string]string`, `ElementEnumValueIDs map[string]json.RawMessage`; `manifestRow{Scripts, ComponentItems, PartialPropItems map[string][]uint64, EnumItems, EventItems}`. → Hướng 2: manifest typed struct với `[]SymbolID` không `map[string][]uint64` key parse từ decimal string.
**`validate.go:50-58`** constants `manifestFile="ScriptManifest.json"`, `opInvokeGraphFunc=1012`, `opStartGraphFunc=1013`, `opSetGraphField=2002`, `opGetGraphField=2003`, `opGlobalEntity=10002` (**trùng** `bind/opcodes.go` — Hướng 2 phải có **một nguồn opcode** duy nhất).
**`validate.go:60-72` `genericDeclarationName(m)`**: `tag == 1 && t1 == 0` → `"struct:List<%d>"`, `tag == 216` → `"struct:Map<%d,%d>"`, else `"struct:generic:%d<%d,%d>"` — structural identity cho generic không tên.
**`validate.go:74-90` `validateExternalGraphLink`**: chỉ `opGetGraphField`, Params[0] phải `VarValueFieldFuncValue` với `hostOp == opGlobalEntity`, `Name == "Invoke GetGlobalEntity"`, `len(Params)==0`.
**`validate.go:92` `callerKindTags = {55,56,1012,1013,1014,1015}`** (duplicate của opcode constants).
**`validate.go:94-104` `Validate`, `ValidateErr`** comment `Validate returns a structured result; Result.Valid is true only when every check passes.` / `ValidateErr performs the checks and returns the first failure.` → Chỉ trả **lỗi đầu tiên** (`contract.ValidationResult.Errors []string` nhưng `Validate` gán 1 phần tử), không phải collector. Hướng 2: dùng `diag.Collector` gom toàn bộ lỗi có `DiagCode` + `Span`.

**Thứ tự kiểm tra trong `ValidateErr` (`104-564`)**:

1. (`105-108`) bundle rỗng → `"validate: empty bundle"`
2. (`109-111`) `contract.VerifyIdentity(opts.Identity)`
3. (`112-114`) `Proof.Identity != Identity`
4. (`115-117`) `Proof.Version != contract.ValidatorVersion`
5. (`118-120`) `contract.VerifyProof(opts.Proof, files)`
6. (`121-136`) đọc `ScriptManifest.json` với `dec.DisallowUnknownFields()`, bắt buộc `GraphID2Path` và `ScriptDepend` không rỗng/nil
7. (`138-167`) khởi tạo bảng `types`, `enums`, `components`, `events`, `apis`, `propNames`, `propOwners`, `propsByOwner` + closure `declare(space,id,name)` chặn `id==0 || name==""` và conflict `old != name`
8. (`169-263`) liệt kê `.fccb` **sort tên** → `decodeBlob(...,"Assembly")` → `checkUnknown(...,"Assembly")` → khai báo:
   - `TypeTreeFieldTypeMap`: `declareKind == 4` → alias (chặn `id==0 || aliases[id]!=nil`); `declareKind == 16` không tên → `genericDeclarationName(ty)` — comment:

```go
				// Structural generic declarations (List/Map instantiations)
				// carry no display name; give them a deterministic structural
				// identity so signature/store type references resolve.
```

- `AssemblyFieldCustomEnumData` → `declare("enum", ...)`
- `AssemblyFieldCustomEventData` → `declare("event", ...)`
- assembly field `4` → `declare("api", ...)`
- `CmpProps` → `propNames[id]` conflict check
- `TypeTreeFieldComponents` → `ownerName := types[owner]` bắt buộc; `components[owner]=ownerName`; mỗi propID phải có `propNames[pid]`; `propOwners[pid]` **không được có 2 owner khác nhau** (`"property %d has multiple owners %d and %d"`)

9. (`264-268`) mọi propName phải có owner
10. (`270-290`) merge `opts.Editor` (Components→types+components, Enums→enums, Events→events) → `validateAliases(aliases, types, enums, opts.Context)`
11. (`291-314`) `partial` = `generation.ReadPartialFields(EditorGenDir)` merge `editor.Properties`; field có `Owner==0 || Component=="" || Name==""` bị **bỏ qua** — comment `// Ignore synthetic zero fields rather than accepting an empty owner.`; điền `propOwners`, `propNames` cho partial chưa có owner
12. (`311-314`) `resourceKeys = generation.ResourceKeyIDs(EditorGenDir)`
13. (`316-353`) graph inventory: mỗi `(gid, rel)` trong `GraphID2Path` phải `filepath.IsLocal(gid) && filepath.Base(gid)==gid && !strings.Contains(gid,"\\")`, `rel` kết thúc `.fcg`, `strings.TrimPrefix(generation.BlobSourcePath(gid),"./") == strings.TrimPrefix(rel,"./")`; blob tồn tại; `decodeBlob(...,"Graph")` + `checkUnknown(...,"Graph")`; `GraphFieldID == gid`; mọi file không phải manifest/`.fccb`/`.json` phải nằm trong `graphsByID` (`"unreferenced graph blob"`)
14. (`355-405`) `ScriptDepend` rows: key/dependency path local-only; ComponentItems phải `resolvesType || resolvesEnum || ctxScalar || resourceKeys`; EnumItems phải `resolvesEnum || resourceKeys`; EventItems phải `resolvesEvent`; `PartialPropItems` ownerKey parse `uint64` canonical (không `"01"`), mỗi id phải `propertyOwnedBy`; gom `allowedProps[graphID]`
15. (`407-425`) dựng `generation.GenMaps{TypeByID, EnumByTID}` từ types/enums/editor/resourceKeys
16. (`427-442`) `graphMembers`: map `gid → {functions: FuncCaller.ID → FuncCaller.Name, fields: VarDef.ID}`
17. (`444-524`) `checkGraph(gid,g)` — **comment `// Graph member inventory for link validation.` / `// Validate graph inventory and graph blobs.` / `// Rule event listeners must reference declared events.` / `// Cross-graph links require a recorded dependency edge.`**:
    - `generation.ValidateGraphSignatures(files[gid], gm, opts.Context)` (khi Context != nil) → kiểm unresolved return type (bằng chứng `validate_test.go:224-249`)
    - `GraphFieldRules`: `RuleFieldEventType` phải `resolvesEvent`; `checkCallerRoles` trên `RuleFieldCallerData`
    - `checkCallerRoles` cho mọi `GraphFieldFunctions`
    - `checkVVRoles` cho `VarDefFieldValue` của mọi `GraphFieldVariables`
    - `walkCallers(g,"Graph",...)` với op `1012|1013|2002|2003`: `p` phải ≥3, `to = p[1].string`, `at = p[2].string`; nếu `to` thuộc `opts.Editor.Graphs` (external graph) → không được có trong project inventory / ScriptDepend, và phải `validateExternalGraphLink`; else `members[to]` phải tồn tại, `to != gid` phải nằm trong `row.Scripts`; nếu `fn` → `target.functions[at] == strings.TrimPrefix(Name,"Invoke ")`; else `target.fields[at]`
18. (`525-559`) chạy `checkGraph` tuần tự (`workers<=1`) hoặc worker pool với `graphErrs[i]` indexed → **deterministic error order** theo `graphIDs` đã sort
19. (`560-563`) `validateForceExports(manifest, files)`

→ **Hướng 2: GIỮ** kiểm tra cấu trúc/ownership/link/role như mộtvalidator độc lập, **THAY** `map[uint64]string`/`map[int][]any` bằng typed symbol tables, `checkUnknown` bằng schema codec typed (`compiler-v2/contract/wire.go`), và lỗi chuỗi bằng `diag.Collector`.

### 6.2 `validate/graph.go` — Role & dependency walkers

**`graph.go:12-24` `validateForceExports`**: mọi gid/list item trong `ForceExportScripts` phải có `GraphID2Path`.
**`graph.go:26-28` `checkCallerRoles`** → `walkFuncTree(f, false, ...)` (tham số `declared` **không dùng** trong `walkFuncTree` — code chết).
**`graph.go:30-57` `checkVVRoles`** vs **`graph.go:97-124` `checkVVSub`** — **hai hàm gần như trùng lặp** (chỉ khác `checkVVRoles` gọi `checkCallerRoles`, `checkVVSub` gọi `walkFuncTree`), đệ quy qua `VarValueFieldListValue`, `VarValueFieldFuncValue`, `MapValueFieldKeys`, `MapValueFieldValues`. → Hướng 2: **một** typed recursive walker duy nhất.
**`graph.go:59-95` `walkFuncTree`** — rule cốt lõi:

```go
	if ctx != nil {
		role := ctx.RoleOf(f)
		if role.Space != "" && role.Position >= 0 {
			args := compwire.MsgList(f, compwire.FuncCallerFieldParams)
			if role.Position < len(args) {
				arg := args[role.Position]
				if id, ok := compwire.MsgVar(arg, compwire.VarValueFieldInt64Value); ok {
					switch role.Space {
					case "event":
						if !resolvesEvent(events, id, ctx) {
							return fmt.Errorf("validate: %s: unresolved event operand %d (%s)", ...)
						}
					case "prop":
						if int64(id) > 0 && !ctx.ReservedID(id) && !allowed[id] {
							return fmt.Errorf("validate: %s: unbound property operand %d (%s)", ...)
						}
```

→ **Role check**: vị trí tham số cụ thể theo opcode được cung cấp bởi `generation.Context.RoleOf(f)`; ID trong `VarValueFieldInt64Value` phải resolve được event hoặc nằm trong `allowedProps[gid]` (trừ reserved ID / `int64(id) <= 0`). **Hướng 2: GIỮ** role table dạng typed map `Opcode → OperandRole{Space RoleSpace, Position int}` (xem `l2_interface_test.go:43` cũng dùng `generation.OperandRole`), không string `"event"`/`"prop"`.

### 6.3 `validate/resolve.go` — Aliases, ownership, blob decode

**`resolve.go:13-33` `walkCallers`** — **bản copy y hệt** `bind/helpers.go:15-35 WalkCallers` (khác chữ hoa). → Hướng 2: một codec/schema walker duy nhất.
**`resolve.go:35-37` `resolvesType`**: `types[id] != "" || components[id] != ""`.
**`resolve.go:39-84` `validateAliases`** — **cyclic alias detection & coverage**:

```go
	visited, active := map[uint64]bool{}, map[uint64]bool{}
	var visit func(uint64) error
	visit = func(id uint64) error {
		if active[id] { return fmt.Errorf("validate: cyclic alias %d", id) }
		if visited[id] { return nil }
		active[id] = true
		alias := aliases[id]
		base := compwire.MsgPacked(alias, compwire.UgcTypeFieldBaseTypeIDs)
		accept := compwire.MsgPacked(alias, compwire.UgcTypeFieldAcceptTypeIDs)
		if (len(base) == 0) == (len(accept) == 0) {
			return fmt.Errorf("validate: invalid alias relation %d", id)
		}
		refs := base; if len(refs) == 0 { refs = accept }
		for _, ref := range refs {
			if aliases[ref] != nil { visit(ref) }
			else if ref != 0 && types[ref] == "" && !ctxScalar(ctx, ref) && !resolvesEnum(enums, types, ref, ctx) {
				return fmt.Errorf("validate: alias %d references unknown type %d", id, ref)
			}
		}
		delete(active, id); visited[id] = true
		return nil
	}
	for id, alias := range aliases {
		if compwire.MsgStr(alias, compwire.UgcTypeFieldName) != "" { visit(id) } // chỉ root có tên
	}
	if len(visited) != len(aliases) {
		return fmt.Errorf("validate: unreferenced anonymous alias")
	}
```

→ **Rule**: alias phải có **đúng một trong hai** `BaseTypeIDs`/`AcceptTypeIDs` (XOR); cycle qua `active`; mọi anonymous alias phải reachable từ một named alias. **Hướng 2: GIỮ** 3 rule này dạng typed `AliasDecl{Kind Base|Accept, Refs []SymbolID}` + `DiagImportCycle`; sorted ID để error deterministic.
**`resolve.go:86-91` `ctxScalar`**: `ctx.ScalarNames()[id] != "" || len(ctx.Registry.TypeAliases[id]) > 0`.
**`resolve.go:93-103` `resolvesEnum`**: `enums[id] != ""` hoặc `ctx.Registry.Enums[id]`.
**`resolve.go:105-116` `resolvesEvent`**: `id == 0 || id == ^uint64(0) || id == ^uint64(1)` (sentinel 0/-1/-2 hợp lệ), else `events[id]` hoặc `ctx.StableOperand("event", id)`.
**`resolve.go:118-152` `propertyOwnedBy`** — **comment WHY**:

```go
		// EditorGen partial fields carry the canonical component owner.
		...
			// Owner aliases are only accepted when both sides resolve.
```

Thứ tự: `propOwners[id]` → `partial[id]` (cho phép `field.Owner == owner` hoặc hai bên resolve qua `ctx.OwnerMatches` + `componentName`) → `propNames[id]` prefix trước dấu `.` → `ctx.Registry.Properties[int64(id)]` với `ctx.OwnerMatches`.
**`resolve.go:154-159` `componentName(types, components, id)`**: `components[id]` else `types[id]`.
**`resolve.go:161-181` `decodeBlob(data, schema)`**: quét `compwire.ParseFields`, bắt buộc có field `Num==2 && Wire==2` (UGC blob envelope) → `UnwrapBlob` → `DecodeMsg(inner,schema)`; lỗi `"missing UGC blob envelope"` / `"empty %s payload"` / `"unreadable %s payload"`.
**`resolve.go:183-201` `checkUnknown(m, schema)`**: `len(m.U) != 0` → `"unknown %s field(s)"`; đệ quy mọi `*compwire.Msg` con qua `compwire.Schemas[schema][field].Sub`.
**`resolve.go:203-210` `containsString`**.

---

## 7. `compiler/internal/compiler/*` — Pipeline, diagnostics, cache guards

### 7.1 `api.go`

**`api.go:22-24` Backend** — comment `reads the pinned toolchain libraries and EditorGen snapshot but never spawns the stock compiler executable.`
**`api.go:59-70` `CompileError{Diagnostics []contract.Diagnostic}`**.
**`api.go:72-101` `Compile`, `ParitySourceData`, `CompileForParity`** — comment:

```go
// ParitySourceData is the raw source snapshot CompileForParity hands
// to the backend parity comparator (V2-4c): plain syntax index plus
// the generation identity it was built for.
// Plans and the allocator snapshot let the parity comparator bind
// typeof witnesses from this compile instead of replaying emission.
```

→ `Plans map[string]emit.TypeOperandPlan`, `AllocTypes`, `AllocProps`, `AllocDerived`.
**`api.go:136-327` `Backend.compile`** — call order đã nêu ở §1. Các invariant:

- `:140` `identity := in.Identity(...)`
- `:181-186` `d.ID != in.DialectID` / `genCtx.ProfileHash != in.ProfileHash || genCtx.RegistryHash != in.RegistryHash` → fail-closed `"toolchain registry/profile hash drifted from PreparedInputs"`
- `:212-214` `editor.Profile.ProfileHash != in.ProfileHash || ...` → `"EditorGen pairing drifted from PreparedInputs"`
- `:223-235` builtin index + `emit.OperandRolesFor(bs, editor.Profile.Roles())`
- `:242` `bi.Declarations = bind.NewDeclarationRegistry(&idx.ProjectIndex, bs, editor)` — **lắp registry vào bind index**
- `:251-254` nếu có `bundle.Diagnostics` → `diagnosticsFromRaw` → `*CompileError`; **không** materialize files
- `:288-304` `validate.Validate` → nếu invalid trả `out` kèm `Files` + error `"independent validation failed: ..."`
  → **Hướng 2: GIỮ** fail-closed drift checks + "diagnostics chặn trước materialize", **THAY** `diagnosticsFromRaw` regex bằng typed diagnostics trực tiếp từ `diag.Collector`.

**`api.go:329-347` `diagnosticsFromRaw(raw map[string]bool)`** → `newPreviewDiagnostics(raw)` → `contract.Diagnostic` với `Severity:"error"`, `Code: issue.code`, `Message: code + ": " + detail`.

### 7.2 `preview_diagnostics.go` — Stringly diagnostic reverse-parsing (PHẢI BỎ)

**`preview_diagnostics.go:21`** `var previewLocation = regexp.MustCompile(\`(?:^|:)(\./Assets/[^:\r\n]+\.(?:fcg|fcc|fcgt)):(\d+):(\d+)(?::|$)\`)`
**`preview_diagnostics.go:23-51` `newPreviewDiagnostics(raw map[string]bool)`**:

- Tách `file, message, found := strings.Cut(item, ":")`; nếu không có `:` hoặc ext không phải `.fcg|.fcc|.fcgt` → `file = "", message = item`
- Dùng `previewLocation.FindStringSubmatchIndex` để **trích lại** `./Assets/<file>:<line>:<col>` từ message, rồi `TrimPrefix("./Assets/")`
- `d.code, d.detail, found = strings.Cut(message, ":")`; nếu `!found && d.code != "parse" && d.line == 0` → `d.code, d.detail = "unresolved", message`
- Sort theo `diagnosticPriority(code)` rồi `file, line, column, code, detail`

**`preview_diagnostics.go:53-60` `diagnosticPriority`**: `parse`, `unresolved-type`, `"unproved import"`, `"unproved relative import"` → 0, còn lại 1.
**`preview_diagnostics.go:66-94` `write`**: map code → human message (`unresolved-type`→`"Cannot resolve type"`, `parse`→`"Unable to parse source"`, `assignment-value`→`"Cannot bind assignment value"`, `local-value`→`"Cannot bind local initializer"`, `unbound-call-statement`→`"Cannot resolve call"`), in `[Phase 3.10 <code>] ...` + `\n\t./Assets/<file>:<line>:<col>`.
→ **Điểm dễ sai lớn nhất của V1**: diagnostic đi `GraphCtx.unres(string)` → `map[string]bool` (mất trùng lặp, mất thứ tự) → regex parse ngược vị trí/code/detail → `contract.Diagnostic` text. Một detail chứa `./Assets/x.fcg:1:2` có thể bị nhận nhầm thành location. **Hướng 2: BỎ TOÀN BỘ**; dùng `compiler-v2/diag/collector.go` + `contract.Diagnostic{Code DiagCode, Phase, Span}`, sort theo `(Span.File, Span.Start, Code)`.

### 7.3 `index.go` — Single-read source indexing (bối cảnh cho Hướng 2)

**`index.go:3-4`** — `// Source parsing and project declaration index. Workers parse independent files; the ordered index is assembled deterministically afterwards.`
**`index.go:25-43` `indexFile`, `parseSourceTree`, `sourceParser`** — comment:

```go
// One project owns the ANTLR recognizers and their prediction tables. The
// copied tree has no references to the recognizers or their input streams.
```

→ V1 dùng `parser.HandSource` (đã có hand-written parser ở V1) nhưng vẫn giữ `syntax.Node` generic tree.
**`index.go:84-86` `indexedSourceExtension`**: `.fcg`, `.fcc`, `.fcgt`.
**`index.go:98-147` `buildSourceIndex`** — comment:

```go
	// Start the large files early, then let free workers take the next job.
	// Parse completion order never changes diagnostics or the assembled index.
```

và

```go
	// Workers produce file-local trees only. Identity allocation still consumes
	// the same ordered index, independent of when any worker finishes.
```

`workers = min(max(1,workers), max(1,len(sources)))`; results ghi vào `entries[i]`/`failures[i]` theo index; assemble `idx.Order` theo `sources` rồi `sort.Strings(idx.Order)`; `indexGraphImportSpellings(root, idx)`.
**`index.go:149-215` `indexSourceFile`**: `os.ReadFile` (đọc **1 lần**) → `loader.DigestHex(data)` → nếu `source.SHA256 != "" && (source.SHA256 != digest || source.Size != len(data))` → `"snapshot: project source changed while indexing"`; cache key `ParseCacheKey(cacheScope, digest)`; nếu `graphFile && keepGraphs && cached.GraphTree == nil` → xóa cache rebuild fail-closed; cache chỉ store khi `errs == 0`; gán lại `cached.Path = path` và `cached.Decls[i].File = path` khi restore.
**`index.go:217-258` `indexGraphImportSpellings`** — comment:

```go
// Stock assigns graph blob and debug identities to the logical source path.
// On a case-insensitive filesystem an import may name the same file under a
// second spelling. Prove the physical identity before indexing that unit.
```

Dùng `strings.ToLower(file)` để group `.fcg`, nếu 2 file cùng folded path → `byFoldedPath[key] = ""` (ambiguous); kiểm `os.SameFile(want, actual)` rồi clone `FileIndex` với `unit.Path = name`, append vào `idx.Files` và `idx.Order`.
→ **Hướng 2: GIỮ** single-read + digest verify + `os.SameFile` case-fold alias; **THAY** `syntax.Node` bằng `ast.File` typed.

### 7.4 Các file pipeline nhỏ

- **`alloc_input.go:11-23`** `allocIndexOf`, `bindIndexOf` — adapter sang `alloc.Index` / `bind.Index`; `:25-36` `allocEditorOf`; `:38-45` `graphCacheInterface`.
- **`ast.go:12-19`** `ProjectIndex{syntax.ProjectIndex, profile, declarations}`.
- **`builtin_cache.go:11-26`** `builtinCacheKey{compilerHash,librariesHash,mirrorHash}` — comment `Identical content at different installation paths parses once per process.`; `sync.Map` + `sync.Once`.
- **`builtin_cache.go:49-64`** `loadBuiltinIndexContext` — comment `checks cancellation around the shared parse. The cache stores only completed immutable results, never a canceled partial parse.`
- **`builtin_disk.go:3-6`** — comment `Machine-local disk cache for the parsed toolchain library index. The key is derived from the exact compiler/library/mirror hashes recorded in PreparedInputs; entries are checksummed, corrupt entries are removed and rebuilt from the pinned toolchain files fail-closed.`; `builtinDiskMagic="FCL1BSYM"`, `format=2`, `version="builtin-index-v3"`. `parseBuiltinIndex` → `emit.LoadBuiltinSymbol` + `loader.LoadCallables`; `loadBuiltinIndexFromDisk` validate `emit.ValidateBuiltinScalars(bs)` + `emit.ValidateIntrinsics(bs)` trước khi tin cache.
- **`opcodes.go:5-6`** — `// Opcode aliases: the pinned values live in internal/bind (V2-3e-3b); these keep the established names in emit/parity code.` → bản alias thứ 3 sau `bind/opcodes.go` và `validate/validate.go:50-58`.
- **`parse.go:5-38`** `tokInfo`, `parsePositioned` — comment `Positions are not stored in a package-global map; callers that need token offsets walk the returned tree themselves.`
- **`paths.go:8-34`** `localImportPath`, `pathBase` — **bản copy trùng** `bind/declarations.go:130-151`.
- **`wirehelpers.go:3-31`** thin wrappers `msg`, `strVal`, `intVal`, `boolVal`, `v64`, `s1`, `sub`, `msgsToAny`, `funcVal`, `listVal`, `caller`, `statementCaller` → **Hướng 2: BỎ** `map[int][]any` hoàn toàn.

---

## 8. `bind/opcodes.go` — Bảng opcode & sentinel (nguồn pinned)

**`opcodes.go:3-6`** comment nguyên văn:

```go
// OB56 FuncCaller opcode constants and return-type sentinels. These
// values are part of the pinned wire ABI (guarded by the dialect
// profile schema digest); they were previously scattered across the
// emit/control/project-call files.
```

Nhóm 1 (`9-21`, untyped const): `OpSetLocalVarByIndex=94`, `OpGetLocalVarByIndex=95`, `OpBitwiseCommon=117`, `OpProcessCtlIf=1001`, `OpProcessCtlReturn=1006`, `OpCodeBlock=1011`, `OpInvokeLocalFunc=1014`, `OpCompare=1060`, `OpArithmetic=1061`, `OpNot=1065`, `OpDefLocalVar=2004`, `OpSetSelfGraphProperty=2013`, `OpGetSelfGraphProperty=2014`.
Nhóm 2 (`24-39`, `uint64`): `OpInvokeFunctionValue=55`, `OpStartFunctionValue=56`, `OpProcessCtlForIndex=1002`, `OpProcessCtlBreak=1004`, `OpProcessCtlContinue=1005`, `OpProcessCtlWhile=1007`, `OpInvokeGraphFunc=1012`, `OpStartGraphFunc=1013`, `OpInvokeLocalFuncAsync=1015`, `OpProcessCtlForRange=1020`, `OpSetGraphField=2002`, `OpGetGraphField=2003`, `OpThisEntity=10000`, `OpGlobalEntity=10002`.
Sentinels (`41-44`): `RetVoid = 18446744073709551615 (-1)`, `RetSub = 18446744073709551614 (-2)`.
→ **Hướng 2: GIỮ** một bảng opcode typed duy nhất `contract.Opcode` (`compiler-v2/contract/types.go:8`), **XÓA** `compiler/internal/compiler/opcodes.go` alias và các literal trùng trong `validate/validate.go`.

---

## 9. Bằng chứng từ test files (hành vi phải khóa trong Hướng 2)

| File:line                                                | Test                                                       | Hành vi khóa                                                                                                                                                                                                                 |
| -------------------------------------------------------- | ---------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `compiler/internal/compiler/type_model_test.go:11-67`    | `TestEnumCarrierInference`                                 | `DecodeEnumValues`: int → `PinInt`, string → `PinString`, color `#FF0000` → `PinColor` + base `"Color"`                                                                                                                      |
| `type_model_test.go:69-80`                               | `TestEnumCarrierRejectsMixedKinds`                         | enum trộn string/int bị từ chối, `EnumBaseName == ""`                                                                                                                                                                        |
| `type_model_test.go:82-93`                               | `TestLoopIndexTypes`                                       | `{int,float,Number}` nhận; `{string,int64,BigFloat,bool}` chặn                                                                                                                                                               |
| `carrier_test.go:24-47`                                  | `TestCarrierPinsValidateAgainstMirror`                     | drift/missing required scalar (`bool`, `int`) fail-closed; scalar optional được phép thiếu                                                                                                                                   |
| `carrier_test.go:49-72`                                  | `TestEncodeLiteralViaRegistry`                             | `true`, `#ff0000`, `Vector3{1,2,3}`, `1.5`, `"x"`, `42`, `3000000000` (boxed int64), `""`→nil, `"garbage"`→nil                                                                                                               |
| `enum_registry_test.go:18-113`                           | `TestParityBuiltinEnumRegistryWithReviewedProfile`         | mirror `BuiltinSymbol.json` ↔ `profiles.json.ImplicitEnumValues` phải bằng hệt (kèm `LocalType = carrier`)                                                                                                                   |
| `backend_test.go:135-168` / `hermetic_test.go:188-214`   | `TestMissingImplicitEnumFailsClosed`                       | thiếu 1 reviewed implicit enum → lỗi `"missing reviewed implicit enum values in dialect ...: VFXType.Sphere"`                                                                                                                |
| `backend_test.go:170-191` / `hermetic_test.go:216-235`   | `TestCompileRejectsInvalidFixture`                         | `*CompileError`, có diagnostics, `Validation.Valid=false`, **0 file output**                                                                                                                                                 |
| `backend_test.go:196-219` / `hermetic_test.go:237-260`   | `TestGoldenMiniSynthetic` / `TestHermeticGoldenMini`       | byte-level golden identity + proof (`testdata/golden/mini-*.json`)                                                                                                                                                           |
| `backend_test.go:240-262`                                | `TestNoStockSpawnInProductionSources`                      | cấm `os/exec`, `exec.Command`, `os.StartProcess`, `probeElements`, `tokPos` trong production `.go`                                                                                                                           |
| `symbol_phase_test.go:14-39`                             | `TestHermeticSymbolPhaseDeterministic`                     | workers 1/2/4/8/1 cho cùng identity/proof/files                                                                                                                                                                              |
| `symbol_phase_test.go:41-57`                             | `TestFrozenTypeTableRejectsLateAllocation`                 | sau `FreezeTypes`, intern key cũ vẫn trả ID; key mới trả 0 + ghi `MissingTypes`                                                                                                                                              |
| `stable_ids_test.go:9-84`                                | `TestStableSymbolIDsIndependentOfFileOrderAndAdditions`    | đổi thứ tự file / thêm decl không đổi ID của symbol cũ; đổi seed đổi toàn bộ ID                                                                                                                                              |
| `stable_ids_test.go:86-120`                              | `TestStableIDCollisionProbeReservedAndExhaustion`          | probe salt tăng dần khi trùng reserved; cạn span → fail-closed `Exceeded`                                                                                                                                                    |
| `pipeline_test.go:61-116`                                | `TestAllocatorDeterministic`                               | `SeedEff` clamp ≥100000; ID nằm `(SeedEff, 2^53-1]`; graph-local `Lib.Count` **không** thành prop, component `Widget.Value` thành prop                                                                                       |
| `pipeline_test.go:118-160`                               | `TestEmitAssemblySynthetic`                                | `AssemblyBindings` trả đúng `{"Widget.Value","Widget.Label"}`; round-trip wire không unknown field                                                                                                                           |
| `tuple_assembly_test.go:12-25`                           | `TestBindAssemblyGenericsBindsErasedFamilies`              | `struct:List["object"]` ↔ family 1, `struct:Map["object","object"]` ↔ family 216                                                                                                                                             |
| `repo_guard_test.go:18-100`                              | `TestRepoGuardsStdlibAndSingleCodec`                       | stdlib-only, một codec `compwire`, một `profiles.json`, không `go.mod require`/`go.sum`                                                                                                                                      |
| `repo_guard_test.go:106-323`                             | `TestRepoGuardsImportDAG`                                  | allowlist import DAG cứng D-047 (mọi cạnh phải có, không cạnh thừa)                                                                                                                                                          |
| `validate_test.go:126-289`                               | `TestNegativeControls`                                     | proof tamper, identity tamper, file content tamper, owner PropID mismatch, unresolved event, unresolved return type, missing graph link dependency, unknown wire field, missing graph blob                                   |
| `validate_test.go:291-344`                               | `TestParallelValidationDeterministic`                      | workers 0/1/2/4/8 cùng lỗi chính xác (sorted graph IDs)                                                                                                                                                                      |
| `validate_test.go:346-358`                               | `TestUnknownTopLevelFileIsReported`                        | file lạ dù proof đúng vẫn bị `"unreferenced graph blob"`                                                                                                                                                                     |
| `l2_interface_test.go:14-95`                             | `TestL2InterfaceDigestLogicBoundaryAndIdentitySensitivity` | `BodyHash` (logic-only) **không** đổi interface digest; `SigHash`, line, imports, mọi identity field, element witness, assembly bytes đều đổi                                                                                |
| `l2_graph_cache_test.go:328-410`                         | `TestL2GraphCacheInterfaceMutationsFallBackAndMatchFull`   | 10 mutation (thêm/xóa graph, đổi import, thêm/đổi tên/đổi type component member, đổi enum member, đổi event signature, đổi graph func signature, đổi EditorGen) → cached result == full compile; đổi EditorGen → 0 graph hit |
| `parse_cache_test.go:16-82`, `disk_cache_test.go:40-231` | cache corruption tests                                     | corrupt entry bị xóa + rebuild fail-closed, không đổi identity/proof/files                                                                                                                                                   |

---

## 10. Tổng hợp: Ánh xạ Hướng 2 & điểm dễ sai

### 10.1 Nhóm hành vi PHẢI GIỮ (bằng chứng parity)

1. **Thứ tự ưu tiên expression binding** (`binding.go:128-268`) và **call candidate ambiguity fail-closed trước khi xét args** (`binding_calls.go:76-105`).
2. **Tách SourceType (generic) vs StorageType (erased)** (`source_types.go:190-197`, `graphfile.go:103-163`).
3. **12 nhánh assignability** + `inContainer` chặn BigFloat pair (`source_types.go:24-80`).
4. **Literal cast = zero của carrier đích**, không convert giá trị (`binding_types.go:42-63`, E-021).
5. **3 nguồn enum witness** (project `DecodeEnumValues`, editor `Editor.Enums`, implicit dialect `ResolveElementEnums` fail-closed) + `recordsBareEnumType` quyết định `Components` fact (`enums.go`, `resource.go`, `element_enums.go`, `graph.go:119-142`).
6. **Collection ABI fail-closed** khi declared signature lệch erased receiver (`collection_ir.go:83-110`).
7. **Symbol phase 2-pass + frozen type table** (`symbol_phase.go:10-49`), `omitReleaseCall` đồng bộ ở `body_ir.go:131` và `symbol_phase.go:114`.
8. **Receiver & return type witnesses** (`witnessbind.go:41-70`, `entity_return.go:108-180`).
9. **Validator độc lập**: identity/proof/manifest/alias cycle/ownership/role/cross-graph link/unknown fields/force exports (`validate.go`, `resolve.go`, `graph.go`).
10. **Case-fold physical import alias** (`index.go:217-258`), **single-read + digest drift** (`index.go:149-160`).
11. **Canonical identity exclude local paths/workers/timestamp** (`contract/hash.go`), semantic EditorGen digest tách raw.

### 10.2 Nhóm PHẢI BỎ / THAY bằng typed contract Hướng 2

| V1                                                                                       | Vấn đề                                                   | Hướng 2 thay thế                                                                  |
| ---------------------------------------------------------------------------------------- | -------------------------------------------------------- | --------------------------------------------------------------------------------- |
| `GraphCtx.unres(string)` + `Unresolved map[string]bool` + `preview_diagnostics.go` regex | stringly diagnostics, mất vị trí/độ ưu tiên, parse ngược | `contract.Diagnostic{Code DiagCode, Severity, Phase, Span}`, `diag.Collector`     |
| `syntax.Node` + `Kind` + `Tok` + `allChan0` + `tokTextJoined`                            | parse-tree generic, đếm token để đoán ngữ nghĩa          | `ast.File` sealed hierarchy (`compiler-v2/ast/ast.go`), `TypeRef`, `Expr`, `Stmt` |
| `TypeShape{Kind,Key,Name string; Parts []string}`, `json.Marshal` làm key                | stringly type key                                        | typed `TypeShape` / `TypeKey` trong `resolve`, `ast.TypeRef`                      |
| `map[int][]any` wire + 3 bản opcode constants                                            | không type-safe, dễ lệch                                 | `compiler-v2/contract/wire.go` + một `contract.Opcode` enum                       |
| `Bindings map[IDSpace]map[uint64]string`, `Kind string`                                  | stringly namespace                                       | `BindingKey{Space, Kind enum, SymbolID}` + conflict check sorted                  |
| `map[any]bool` element facts, `TypeOperands map[*wire.Msg]uint64`                        | map hóa wire pointer / any                               | typed `EnumWitness`, `[]TypeOperandPlan`                                          |
| Hai bản `WalkCallers` / `checkVVSub`≈`checkVVRoles`, `localImportPath`×2, `opcodes`×3    | trùng lặp dễ drift                                       | một walker + một import resolver + một opcode table                               |
| `strictIDPair` magic `69/3/4/108/1027/286/287`, `AssemblyGenericFamily{List:1,Map:216}`  | fixed ID rải rác                                         | gom vào một dialect ID policy + `.agents/memory/DEBT.md` + test khóa              |
| `findTupleShape` global vs `tupleDeclarationAt` scoped                                   | resolve không nhất quán                                  | một scoped `resolve.Index` duy nhất                                               |
| Replay traversal `symbol_phase.go` song song lowering                                    | drift order → lệch ID                                    | một IR typed sinh `[]TypeRequest` theo thứ tự canonical, allocate rồi emit        |
| `validate.ValidateErr` trả 1 lỗi đầu tiên                                                | không đầy đủ                                             | `diag.Collector` gom mọi lỗi                                                      |
| `AssemblyBindings` duyệt map không sort                                                  | error message nondeterministic                           | sort `ID` trước detect conflict                                                   |

### 10.3 Điểm dễ sai xếp theo chủ đề

- **Type coercion**: `typ=="string" && value.Typ!=""` (`source_types.go:31`); BigFloat coercion của literal theo `expected` (`binding.go:150-152`); literal cast gán zero carrier (`binding_types.go:48-57`); `int`/`int64`/`BigFloat` khác nhau giữa loop (`type_model.go:84`) vs arithmetic (`operators.go:138`) vs compound indexed update (`operators.go:81`, `allowInt64`); `Number` nhận int/float (`binding_types.go:126`); bitwise positional rule `pos = leftPos` (`operators.go:99`); `string +=` rewrite sang StrConcat (`graphfile.go:527-531`, `569-585`).
- **Enum witness**: `recordsBareEnumType` (`enums.go:13`) → `f.Components`; `EnumLocal` vs `ElementEnum`; `Alloc.ElementWitness(name+"."+item)` fail-closed (`enums.go:150-156`); `enumBoxed` int64 cho `Type/EventID/Property` (`emit_lower.go:146-159`); `EnumWireValue` 4 nhánh literal/string-isEntity/boxed/int (`emit_lower.go:161-175`); `ResolveElementEnums` thiếu key → fail-closed toàn bộ (`element_enums.go:105-107`); `editorEnumValues` hai module khác values → ambiguity (`resource.go:80-82`).
- **Duplicate detection**: `Bindings.Bind` chặn 1-ID-2-nama nhưng `AssemblyBindings:79-92` mới chặn 2-ID-1-name (trừ `EventSpace`); `visibleDeclAt` (`replication.go:21-56`) chặn mọi project duplicate trừ event (event chỉ cần visible duplicates giống `Platform`, `SigHash`, `sameParamTypes`); `External` (`declarations.go:221-240`) trả `(decl,false)` khi có ≥2 imports; `visibleBuiltinCalls` chặn 2 package cùng tên API **trước** khi xét args; `bindEnum` chặn duplicate enum member; `bindGraphFields`, `declareTypedSlot`, `bindTupleLiteral`, `bindCall` (`found` thứ 2) đều fail-closed; `findTupleShape` chặn 2 tuple cùng tên global.
- **Cyclic refs**: `scalarCarrier` (`type_model.go:48`), `nominalParents` (`source_types.go:167`), `aliasAccepts` (`aliases.go:60`), `derivedTypeOf` (`typid.go:126`), `graphMemberType` (`binding.go:55-60`), `BindTupleDefault` (`tuple_fields.go:106`), `validateAliases` (`resolve.go:40`), `bindAssemblyAliasNodes` (guard ngầm qua `ids[TypeSpace][id] != ""`); `seen` đa số theo tên/chuỗi thay vì `(FileID, SymbolID)` → để lỗ khi cùng tên ở hai file.
- **Diagnostics**: V1 mất Span gốc, sort theo priority code, prefix `[Phase 3.10 ...]`; Hướng 2 phải có `Span` từ parser và `DiagCode` closed registry từ đầu, không bao giờ parse message text.

---

## 11. Đối chiếu số dòng theo nhóm (xác minh đọc trọn vẹn)

| Nhóm                                          | Số file |  Tổng dòng |
| --------------------------------------------- | ------: | ---------: |
| `compiler/contract/*`                         |       5 |        557 |
| `compiler/internal/bind/*`                    |      35 |      6.333 |
| `compiler/internal/validate/*`                |       4 |      1.256 |
| `compiler/internal/compiler/*` (kể cả `.tmp`) |      30 |      4.337 |
| **Tổng**                                      |  **74** | **12.483** |

> Mọi file trong bảng §0 đều đã được đọc từ dòng 1 tới dòng cuối bằng tool `read`; không có file nào bị bỏ sót hoặc đọc cắt đoạn.
