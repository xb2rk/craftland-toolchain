# V1-INFRA-EVIDENCE — Audit hạ tầng V1 cho clean-room rewrite Hướng 2

Phạm vi: đọc TOÀN BỘ mã nguồn (kể cả `_test.go`) của `compiler/internal/{alloc,cache,incremental,loader,snapshot,filelock,parallel,pathutil,studiowrap,testenv}`, `compiler/cmd/*`, `compiler/contract/*`, `compiler/cache/*` (L3 thực tế nằm ở `compiler/cache/`, không phải `compiler/internal/cache/`), và `compiler/README.md`. Không sửa code production.

Quy ước: mọi trích dẫn comment là **nguyên văn** kèm `path:line`; đoạn code là trích ngắn có line. Mục "Hướng 2" phân loại: **GIỮ** = external contract (Studio/CLI/on-disk parity), **THAY** = internal có thể thay tự do, **DEBT** = cần tránh trong `compiler-v2/`.

---

## 1. Bảng kê file `.go` đã đọc (số dòng)

| File                                                   |       Dòng | Vai trò                                                      |
| ------------------------------------------------------ | ---------: | ------------------------------------------------------------ |
| `compiler/cache/cache.go`                              |        723 | L3 exact-bundle Store: Get/Put/Stats/Clean/Prune             |
| `compiler/cache/cache_concurrent_test.go`              |        129 | Đa tiến trình Put/Get, repair corrupt                        |
| `compiler/cache/cache_concurrent_windows_test.go`      |         37 | Windows sharing-violation không mất bundle                   |
| `compiler/cache/cache_lockfree_test.go`                |        118 | Get/Put không block sau stripe lock; orphan sweep            |
| `compiler/cache/cache_test.go`                         |        473 | Round-trip, namespace, tamper, prune, concurrency            |
| `compiler/cache/entry_lock.go`                         |         37 | Đường dẫn stripe lock `locks/l3/%02x.lock`                   |
| `compiler/cache/maintain.go`                           |        314 | Maintain 2 pass (age/quota), async single-flight, rotateLogs |
| `compiler/cache/maintain_test.go`                      |        282 | Combined budget, log rotation, mtime, async prune            |
| `compiler/cache/policy.go`                             |         46 | CachePolicy + DefaultPolicy                                  |
| `compiler/cmd/fccache/main.go`                         |        173 | CLI `stats/clean/prune/maintain`                             |
| `compiler/cmd/fccache/main_test.go`                    |         52 | Usage/errors                                                 |
| `compiler/cmd/fccompiler/main.go`                      |         86 | Dispatch slot vs dev                                         |
| `compiler/cmd/fccompiler/main_test.go`                 |         32 | `isSlotInvocation`                                           |
| `compiler/contract/contract.go`                        |        172 | PreparedInputs/BundleIdentity/Proof/Backend                  |
| `compiler/contract/contract_test.go`                   |        173 | Identity canonical, proof tamper                             |
| `compiler/contract/doc.go`                             |         13 | Package doc                                                  |
| `compiler/contract/hash.go`                            |        177 | Identity/Proof/Verify/Digest                                 |
| `compiler/contract/identity_semantic_test.go`          |         22 | Semantic EditorGen digest trong identity                     |
| `compiler/internal/alloc/alloc.go`                     |        402 | Allocator/StableID/AllocateWithEditor/topoOrder              |
| `compiler/internal/alloc/alloc_test.go`                |        108 | Determinism, freeze, restore/rollback                        |
| `compiler/internal/alloc/derived.go`                   |        148 | DerivedType/InternType/FreezeTypes/ValidateL2Derived         |
| `compiler/internal/alloc/enumvalue.go`                 |         16 | EnumValue                                                    |
| `compiler/internal/alloc/facts.go`                     |         89 | Facts/BoundProperty/element witnesses                        |
| `compiler/internal/filelock/filelock.go`               |         64 | Acquire/Release/Lock                                         |
| `compiler/internal/filelock/filelock_flock.go`         |         31 | POSIX `Flock`                                                |
| `compiler/internal/filelock/filelock_other.go`         |         14 | Fallback unsupported                                         |
| `compiler/internal/filelock/filelock_test.go`          |         49 | Mutual exclusion, kernel release                             |
| `compiler/internal/filelock/filelock_windows.go`       |         44 | `LockFileEx` FAIL_IMMEDIATELY                                |
| `compiler/internal/incremental/graph.go`               |        523 | L2 per-graph cache + canonical codec                         |
| `compiler/internal/incremental/graph_test.go`          |         18 | Empty key miss                                               |
| `compiler/internal/incremental/parse.go`               |        264 | L1 parse cache + framing                                     |
| `compiler/internal/loader/builtin.go`                  |        171 | `LoadBuiltinSymbol` mirror IDs                               |
| `compiler/internal/loader/callable.go`                 |         24 | Callable                                                     |
| `compiler/internal/loader/codec.go`                    |        390 | BuiltinSymbol disk codec                                     |
| `compiler/internal/loader/editor.go`                   |        356 | `ParseEditorSnapshot`, reserved IDs, BlobID                  |
| `compiler/internal/loader/editor_disk.go`              |        476 | EditorGen disk cache, `SemanticDigest`                       |
| `compiler/internal/loader/editor_graphs.go`            |         71 | `pairGraphDeclarations`                                      |
| `compiler/internal/loader/editor_semantic_test.go`     |         52 | SemanticDigest bỏ raw hashes                                 |
| `compiler/internal/loader/libraries.go`                |         85 | `LoadCallables` tuần tự                                      |
| `compiler/internal/loader/listener.go`                 |         12 | ListenerSignature                                            |
| `compiler/internal/loader/loader_test.go`              |         48 | Mirror test                                                  |
| `compiler/internal/loader/properties.go`               |         62 | `readBuiltinProperties`, `indexBuiltinPropertyNames`         |
| `compiler/internal/parallel/parallel.go`               |         65 | `DefaultWorkers`, `ForContext`                               |
| `compiler/internal/pathutil/path.go`                   |         51 | `FileExists`, `Resolve`, `LockNameForCwd`                    |
| `compiler/internal/pathutil/read.go`                   |         12 | `ReadFileBytes`                                              |
| `compiler/internal/snapshot/fuzz_test.go`              |         24 | Fuzz symbol fingerprint                                      |
| `compiler/internal/snapshot/snapshot.go`               |        383 | `Load*`, `Verify*`, `scanFiles`                              |
| `compiler/internal/snapshot/snapshot_test.go`          |         60 | Normalize registration suffix                                |
| `compiler/internal/studiowrap/args.go`                 |        138 | `flagSpecs`, `parseInvocation`, `extractDevFlags`            |
| `compiler/internal/studiowrap/args_test.go`            |         71 | Canonical/delegate tests                                     |
| `compiler/internal/studiowrap/dev.go`                  |        224 | `RunDev`, `parseDevConfig`                                   |
| `compiler/internal/studiowrap/dev_test.go`             |        213 | Precedence, publish warning                                  |
| `compiler/internal/studiowrap/identitydiff_test.go`    |         36 | IdentityChanged                                              |
| `compiler/internal/studiowrap/lock.go`                 |        129 | `projectLock`, pid diagnostic                                |
| `compiler/internal/studiowrap/lock_test.go`            |        103 | Timeout, cancel, dead holder                                 |
| `compiler/internal/studiowrap/mode.go`                 |         88 | `resolveMode`, `projectAllowed`, `resolveWorkers`            |
| `compiler/internal/studiowrap/mode_test.go`            |         69 | Mode/allowlist/workers                                       |
| `compiler/internal/studiowrap/output.go`               |        191 | `writeBundleAtomic`, hardlink, fast-path                     |
| `compiler/internal/studiowrap/output_fastpath_test.go` |         65 | Fast path/hardlink                                           |
| `compiler/internal/studiowrap/p3_test.go`              |        393 | Shadow mode parity/errors                                    |
| `compiler/internal/studiowrap/run.go`                  |        676 | `Main`, `Run` — external contract chính                      |
| `compiler/internal/studiowrap/run_test.go`             |        832 | Harness, routes, lock, stock discovery                       |
| `compiler/internal/studiowrap/shadow.go`               |        133 | `shadow.jsonl`, `appendShadowLog`                            |
| `compiler/internal/studiowrap/telemetry.go`            |        151 | `telemetry.jsonl`, `identityDiff`                            |
| `compiler/internal/testenv/testenv.go`                 |        316 | Hermetic fixture + stock helper                              |
| **TỔNG**                                               | **10.999** | 65 file `.go` + `compiler/README.md` (75 dòng)               |

---

## 2. External contract phải giữ nguyên (Studio slot / CLI / on-disk)

| Contract                                                                                                                                       | Nguồn                                                                 |
| ---------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- |
| Slot argv `-i -o -e -s -bnd` (value), `-g -d` (bool), còn lại delegate nguyên văn                                                              | `compiler/internal/studiowrap/args.go:14-38`, `run.go:272-293`        |
| Slot mode phát hiện theo argv hoặc tên file `fccompile.exe` / `fccompile_*`; dev flag override                                                 | `compiler/cmd/fccompiler/main.go:9-16,58-86`                          |
| Env: `FCC_BUILD_KIND`, `FCC_COMPILE_PURPOSE`, `FC_CACHE_DIR`, `FC_WRAPPER_MODE                                                                 | ROLLBACK                                                              | ALLOWLIST                                 | STOCK           | TELEMETRY                    | SHADOW_LOG | PROFILE | DIALECT_PROFILES | DIALECT_ID`, `FC_WRAPPER_WORKERS`, `FC_BACKEND_*` | `run.go:212-262,365-371`, `mode.go:11-88`, `dev.go:151-223` |
| Publish/build luôn stock-direct (`FCC_BUILD_KIND=publish                                                                                       | build`)                                                               | `run.go:295-307`, `compiler/README.md:60` |
| L3 layout `<cacheRoot>/v2/l3/<key[:2]>/<key>/{entry.json,files/}`; `locks/`, `telemetry.jsonl`, `shadow.jsonl`, `last_identity.json`, `v2/inc` | `cache.go:34-45,523-539`, `entry_lock.go:16-19`, `run.go:225-251,371` |
| Lock files persistent, không xóa                                                                                                               | `filelock.go:6-8`, `entry_lock.go:13-15`, `cache.go:363-367`          |
| `GeneratorName/Version/SchemaVersion/ValidatorVersion` trong `BundleIdentity`                                                                  | `contract.go:14-20`, `contract/hash.go:15-48`                         |
| Output tree Studio-visible: không `StringCollection.json`, không proof nội bộ                                                                  | `contract.go:136-147`, `cache.go:33,554-574`                          |
| `fccache stats                                                                                                                                 | clean                                                                 | prune                                     | maintain -root` | `cmd/fccache/main.go:27-173` |

---

## 3. Bằng chứng theo rule / policy / ID / quota / concurrency

### 3.1 Contract & Identity

**A1 — Version constants & boundary.** `compiler/contract/contract.go:1-20` (`GeneratorName`, `GeneratorVersion`, `SchemaVersion`, `ValidatorVersion`), `compiler/contract/doc.go:1-13`.

- Comment WHY (`contract.go:1-6`): `// Package contract defines the stable data contracts shared by the FCG compiler engine, the cache coordinator (phase R2) and the thin wrapper. // // The package is stdlib-only and depends on no other compiler package. // Identity hashing deliberately excludes machine-local absolute paths, // worker counts and timing.`
- Code: `contract.go:15-20`: `GeneratorName = "craftland-emitter"`, `GeneratorVersion = "0.2.0-v2"`, `SchemaVersion = "ob56-wire-1"`, `ValidatorVersion = "r1"`.
- Hành vi: mọi thay đổi producer/validator version làm đổi `BundleIdentity.Key` (`contract_test.go:93-99`) → cache không phục vụ nhầm backend.
- Hướng 2: **GIỮ** giá trị/namespace producer nếu cần Studio parity; **THAY** internal Go API. Comment `contract.go:22-24` ghi chú lịch sử "Publish remains on stock direct until phase B3" — thực tế đã là routing cố định ở `run.go:295-301`.

**A2 — PreparedInputs runtime-only vs identity.** `contract/contract.go:40-75` (`PreparedInputs`), `contract/hash.go:11-80` (`Identity`, `digestFileList`, `identityKey`, `VerifyIdentity`).

- Comment WHY (`contract.go:40-42`): `// PreparedInputs is an immutable snapshot of everything that can affect a // build. The location fields (Root, AssetsDir, ...) are runtime-only and are // excluded from JSON/identity hashing.`
- Comment WHY (`contract.go:52-54`): `// DialectProfilesPath is a runtime-only alternate reviewed dialect file // (same JSON shape as the embedded profiles.json). It never affects // BundleIdentity; the selected profile/toolchain hashes already do.`
- Comment WHY (`hash.go:11-14`): `// Identity derives the complete bundle identity for the given producer. // The identity includes source/EditorGen digests, toolchain/profile/registry // digests, dialect, flags and versions; it excludes absolute paths, worker // count, timestamps and log level.`
- Comment WHY (`hash.go:58-60`): `// identityKey hashes the identity payload with Key zeroed. Field order is // fixed by the struct, and all collections are already canonicalized into // scalar digests, so the hash is stable across Go versions and map order.`
- Code: `contract.go:47-55` các field `json:"-"`; `hash.go:16-22` sort `Sources`/`EditorGenFiles`, `semantic := p.EditorGenSemanticDigest` fallback `raw`; `hash.go:50-56` `fmt.Fprintf(h, "%s\x00%s\x00%d\n", f.Path, f.SHA256, f.Size)`; `hash.go:61-69` `json.Marshal(id)` → `sha256.Sum256(b)`.
- Hành vi: đổi thứ tự `Sources` không đổi key (`contract_test.go:33-48`); đổi `Root/AssetsDir/...` không đổi key (`contract_test.go:50-61`); đổi bất kỳ hash/dialect/seed/debug/optimize/producer/validator → đổi key (`contract_test.go:63-100`).
- Hướng 2: **GIỮ** danh sách field vào identity + công thức hash (đây là contract với Studio cache key & parity); **THAY** cấu trúc internal. **DEBT**: `identityKey` phụ thuộc field order của Go struct + `encoding/json` (đã comment rõ) — trong `compiler-v2` nên dùng codec tường minh (BlobStore hash) nhưng phải giữ cùng output byte-for-byte nếu muốn tương thích key cũ.

**A3 — Proof determinism.** `contract/hash.go:82-177` (`ProofFor`, `VerifyProof`, `BundleDigest`, `FileDigests`, `VerifyFileDigests`).

- Comment WHY (`hash.go:82-83`): `// ProofFor builds a deterministic proof for the given identity and files. // No wall-clock timestamp is recorded so proofs are reproducible.` (`contract.go:127` `GeneratedAtUnix` chỉ `omitempty`, luôn 0 trong `ProofFor`).
- Comment WHY (`hash.go:133-134`): `// BundleDigest hashes the output file set canonically (sorted paths, length // prefixed contents). It is used as the bundle content digest in proofs.`
- Code: `hash.go:84-101` tổng byte + `ScriptManifest.json` sha256 + `Files: FileDigests(files)`; `hash.go:105-131` verify version/identity/digests/total/manifest; `hash.go:135-148` sort tên rồi `%s\x00%d\n` + `h.Write(data)`.
- Hướng 2: **GIỮ** `Proof` shape/verify (L3 `validateBundle` phụ thuộc); **THAY** implementation.

**A4 — Snapshot single-read & drift verify.** `compiler/internal/snapshot/snapshot.go:24-46,48-196,214-287,312-383`.

- Comment WHY (`snapshot.go:48-50`): `// Load scans the project and toolchain and returns deterministic inputs. // Every path stored in the returned value is project-relative and slash // normalized; machine-local absolute paths remain runtime-only fields.`
- Comment WHY (`snapshot.go:273-279`): `// Prefer semantic editor snapshot comparison (ignores no-op Studio regen).`
- Comment WHY (`snapshot.go:312-320`): `// Registration suffix is editor-session noise; the codebase already // normalizes it for symbol fingerprinting. Canonicalize here so // EditorGenDigest (and thus L3 identity) is stable across no-op rebuilds.`
- Comment WHY (`snapshot.go:323-326`): `// Collect candidate paths first (walk order is deterministic), // then read+hash them in parallel into indexed slots. Output is // sorted by path exactly as the sequential version produced, so // identity fingerprints are unchanged.`
- Code: `snapshot.go:112-127` scan `.fcg/.fcc/.fcgt` trong Assets + mọi file EditorGen với normalize; `snapshot.go:183-187` `EffectiveSeed = max(Seed, d.Profile.Floor)`; `snapshot.go:190-195` `editorSemanticDigest`; `snapshot.go:322-383` `WalkDir` → `parallel.ForContext` `os.ReadFile` + `sha256.Sum256` → `sort.Slice(out, path)`.
- Hành vi: `sameLocalPath` (`snapshot.go:289-296`) case-insensitive trên Windows để bắt buộc `ToolchainDir == Dir(CompilerPath)` (`snapshot.go:96-100`). `Verify*` recompute và so sánh `comparePrepared`, không so runtime path (`snapshot.go:214-216`).
- Hướng 2: **GIỮ** `normalizeEditorGenSymbol` + semantic editor digest (tránh L3 bust khi Studio regen no-op); **DEBT**: `os.ReadFile` nằm trong snapshot (I/O layer) — Hướng 2 tách pure core khỏi `BlobStore`/adapter I/O; seed/floor phải là policy duy nhất không hardcode (`testenv.go:40` Floor 100000, `alloc.go:60` allocFloor 100000).

**A5 — EditorGen semantic digest.** `loader/editor_disk.go:113-192` (`EditorSnapshot.SemanticDigest`), test `loader/editor_semantic_test.go:10`.

- Comment WHY (`editor_disk.go:113-117`): `// SemanticDigest hashes the compiler-consumed semantic content of the editor // snapshot. It intentionally excludes raw EditorGen file hashes and symbol // volatile/stable fingerprint strings; those can change when Studio regenerates // editorGen without changing the parsed semantic snapshot. Any semantic field // that affects bind/emit/validate must be included (fail-closed by inclusion).`
- Code: `editor_disk.go:133`: `// NOTE: deliberately NOT including e.Files (raw editorGen file hashes).`; `editor_disk.go:122-132` ghi version/seed/profile/registry/contract/Prefix, `134-189` ghi Types/Reserved/Props/Enums/EnumBases/EnumStorage/EnumTypes/Components/Events/Graphs/GraphIDs/DeclarationFiles, `190-191` `sha256.Sum256(w.Buf)`.
- Hướng 2: **GIỮ** nguyên tắc "semantic, fail-closed by inclusion"; **THAY** codec.

### 3.2 ID allocation

**B1 — Allocator invariant & StableID.** `alloc/alloc.go:1-20,35-62,95-113,124-181`.

- Comment WHY (`alloc.go:1-19`): `// Package alloc owns deterministic, key-addressed ID allocation for the // compiler (wave V2-3b, D-047/D-048). // // The allocator assigns every symbol a stable ID derived from its // namespace and canonical name/signature (or derived-type key) in // [effective seed + 1, 2^53 - 1]. Adding, removing or reordering // unrelated graph bodies therefore never changes an existing symbol ID, // which is the prerequisite for the machine-local per-graph cache. // Collisions and reserved EditorGen IDs are resolved by deterministic // keyed probing; exhausting the range is fail-closed through Exceeded. // ... // The former back-pointer to the editor snapshot is gone: callers pass // the editor-derived allocation inputs (floor, reserved IDs, tuple // assembly) explicitly through Editor, and read editor semantics from // their own editor handle.`
- Comment WHY (`alloc.go:141-144`): `// StableID derives a key-addressed ID in [SeedEff+1, 2^53-1]. Reordering // files or a graph body never changes a symbol's ID; reserved EditorGen IDs // and collisions probe deterministically with a keyed salt. Exhausting the // entire range is reported through Exceeded and fails closed.`
- Code: `alloc.go:59-62` `allocFloor = 100000`, `StableMaxID = (1<<53)-1`; `alloc.go:145-167` `minID := SeedEff+1`, `span := StableMaxID-minID+1`, vòng `salt` gọi `stableHash` → `minID + h%span`, bỏ `0`/`reserved`/`taken`, hết vòng `a.Exceeded = true; return 0`; `alloc.go:176-181` `sha256("%s\x00%s\x00%d")` lấy 8 byte BigEndian & `StableMaxID`; `alloc.go:97-113` `ensureTaken` lập bảng `namespace\x00key`.
- Hướng 2: **THAY** (internal; AGENTS.md cấm hardcode ID — floor/reserved phải đi qua một policy duy nhất); **GIỮ** tính chất key-addressed, phạm vi `(SeedEff, 2^53-1]`, fail-closed khi exhaustion, và không back-pointer tới editor snapshot.

**B2 — Phân bổ theo topo order + reserved EditorGen + duplicate events.** `alloc/alloc.go:183-303,305-368`.

- Comment WHY (`alloc.go:183-192`): `// Allocate assigns IDs for idx in deterministic topo order with no // editor inputs. seed is the raw UIDSeed from the symbol mirror. // // AllocateWithEditor is Allocate with editor-derived inputs. The // effective seed is max(seed, floor), where floor is the editor // profile floor when present and allocFloor otherwise. A non-nil // editor also enables the derived-type and facts tables.`
- Comment WHY (`alloc.go:305-307`): `// topoOrder returns project files in import-topological order: // dependencies before dependents; ties (and cycles) broken by // slash-path sort so the order is a pure function of the index.`
- Comment WHY (`alloc.go:253-254`): `// Stock TypeByID has no graph names (registration string // space) and no tuple names (tuples are structural).`
- Comment WHY (`alloc.go:288-289`): `// Stock PropNameIndex covers component fields only // (Owner.Member); graph fields are locals, not props.`
- Comment WHY (`alloc.go:294-296`): `// Member events (listeners inside graphs) are not // allocated event IDs by stock; only header-declared // top-level events are. Keep them out of Events.`
- Code: `alloc.go:217-227` đếm `eventCounts` trước; `alloc.go:266-282` nếu `eventCounts[name] > 1` cấp riêng `StableID("event", name+"\x00"+file)` lưu `eventSites[{file,name}]` và `Events[name]` lấy ID đầu; `alloc.go:308-344` `sort.Strings(paths)` + DFS có `stack` chống cycle; `alloc.go:346-368` `resolveImportTarget` exact join rồi unique-basename.
- Hành vi: IDs không đổi khi thêm/xóa/đổi thứ tự graph body (`alloc_test.go:26-49`).
- Hướng 2: **THAY** implementation nhưng **GIỮ** quy tắc "import-topological + slash sort", per-site duplicate events, và phạm vi namespace type/prop/event như external wire contract. **DEBT**: `alloc.go:346-350` thừa nhận duplicated path helpers (`resolveImportTarget`, `pathDir`, `pathBase`, `cleanSlash`) — gom vào pathutil/policy duy nhất ở Hướng 2.

**B3 — Derived-type freeze & L2 validation.** `alloc/derived.go:5-148`.

- Comment WHY (`derived.go:15-19`): `// InternType returns the stable ID for a derived-type key, allocating // it on first use. After FreezeTypes a miss records the key in // MissingTypes and returns 0 instead of allocating an order-dependent // ID during lowering: the deterministic symbol phase must have // pre-resolved every type the lowering pass can request.`
- Comment WHY (`derived.go:43-45`): `// FreezeTypes makes the derived/runtime type table immutable. It is // called after the deterministic symbol phase and before any graph // lowering, so parallel workers can never allocate order-dependent IDs.`
- Comment WHY (`derived.go:70-71`): `// ValidateL2Derived independently checks a cached per-graph derived table // against the deterministic allocator without mutating the real allocator.`
- Code: `derived.go:20-41` hit trả về; nếu `frozen` → record `missingTypes[key]`, return 0; `derived.go:72-95` probe tái tính `InternType` khớp `t.ID`/`Kind`/`Parts`, từ chối `ID==0 || <=SeedEff || >StableMaxID`; `derived.go:100-124` `RestoreDerived` kiểm tra `reserved`, `taken` collision; `derived.go:128-137` `RollbackDerived`; `derived.go:139-148` `DerivedTypes()` sort theo ID.
- Hướng 2: **GIỮ** freeze-before-parallel-lowering + fail-closed missing; **THAY** bảng derived.

**B4 — Facts & element witnesses.** `alloc/facts.go:8-89`, `alloc/enumvalue.go:3-16`.

- Comment WHY (`facts.go:15-19`): `// Facts is the per-file record of what binding/lowering actually used: // enum types and values, events, components and properties. Dependency // indexing and the L2 graph cache consume it after lowering. The record // helpers that interpret bound operands live with bind (they need the // operand vocabulary); this type is the plain table they fill.`
- Comment WHY (`facts.go:56-58`): `// SetElementWitnesses records the implicit element-enum witnesses // required by the indexed source, checking that every member of one // element type agrees on its storage type.`
- Code: `facts.go:20-26` `Facts{Enums, Events, Elements map[uint64]map[any]bool, Components, Properties map[BoundProperty]bool}`; `facts.go:59-70`不一致 `LocalType` → error.
- Hướng 2: **THAY** `map[uint64]map[any]bool` bằng kiểu đã đặt tên (AGENTS.md cấm `any` làm khóa ngữ nghĩa); **GIỮ** kiểm tra storage-type consistency.

**B5 — EditorGen ID reservation & pairing.** `loader/editor.go:86-242,300-347`, `loader/editor_graphs.go:31-71`.

- Comment WHY (`editor_graphs.go:31-32`): `// EditorGen serializes external registration IDs separately from the // exported names and types in its FCC. Pair each field by declaration.`
- Code: `editor.go:91-94` decode base64 `NameSpace.Name`, yêu cầu `len(prefix)%3==0` và `UIDSeed == ctx.Symbol.Seed`; `editor.go:111-128` mỗi `FileSpaces[].Path` phải local `.fcc`, basename duy nhất; `editor.go:136-155` component/prop → `e.Reserved[p.ID]=true`; `editor.go:222-239` event/API → `Reserved[id]=true`; `editor.go:300-307` `addType` → `Reserved[id]=true`; `editor.go:329-338` `BlobID` = `base64(prefix + displayPath(file))`; `editor_graphs.go:33-70` ghép graph/field registration ID với declaration, từ chối ambiguity.
- Hướng 2: **GIỮ** `Reserved` + `BlobID` vì đây là wire contract với EditorGen/Studio; **DEBT**: `os.ReadFile` tại `editor.go:118` thuộc I/O adapter, tách khỏi pure parsed-index core.

**B6 — Builtin mirror ambiguity.** `loader/builtin.go:75-171`, `loader/libraries.go:13-85`, `loader/properties.go:14-62`.

- Comment WHY (`libraries.go:13-17`): `// Read signatures from the same library files that contributed the API // mirror. The mirror alone establishes an ID, never an overload signature. // Parsing is sequential on purpose: reusing one ANTLR parser keeps its // prediction DFA cache warm, while per-worker parsers multiplied both // allocations and peak memory in the pinned-toolchain benchmark.`
- Comment WHY (`properties.go:14-16`): `// Pair the native property identity with the declaration and the source // type from the reviewed library. An ID in the mirror alone cannot type an // expression. Partial/editor declarations use their own generation registry.`
- Comment WHY (`properties.go:42-43`): `// Multiple spellings of one stable field may appear in the shipped libraries. // Require the same owner identity, then choose a deterministic display name.`
- Code: `builtin.go:118-126` enum conflict đặt `EnumsByName[e.Name]=0`; `builtin.go:134-144` API conflict xóa khỏi `APIsByFile`; `builtin.go:160-171` `UniqueAPI` chỉ trả ID khi mọi file đồng ý; `libraries.go:48-50` `if errs != 0 { return nil } // no signature witness from recovered trees`; `properties.go:50-61` owner conflict → xóa `PropertyNames[p.ID]`, chọn `key < old`.
- Hướng 2: **GIỮ** fail-closed ambiguity; **DEBT**: comment `libraries.go:15-17` nói ANTLR nhưng production đã là hand parser (`main.go` / README:35) — không copy comment lỗi thời vào v2; đọc library tuần tự vẫn hợp lý để tái dùng parser/bộ nhớ.

### 3.3 Cache L1/L2 & disk codec

**C1 — L1 ParseCache.** `compiler/internal/incremental/parse.go:1-28,43-110,119-164,166-263`.

- Comment WHY (`parse.go:3-6`): `// L1 parse/declaration cache. Entries are keyed by source bytes, parser // grammar version and dialect ID, and contain only the reconstructed parse // tree (pre-ID data). They are written atomically and verified on restore; // corrupt entries are removed and the file is reparsed fail-closed.`
- Comment WHY (`parse.go:43-44`): `// openParseCache returns a disk-backed L1 cache rooted at root. An empty root // disables the cache; callers treat a nil cache as a no-op.`
- Comment WHY (`parse.go:63-65`): `// sub returns the named sub-cache rooted below this cache root, or nil // when caching is disabled. The blob store itself lives in blobcodec // (V2-3c-1a); this keeps the parse-cache-relative layout in one place.`
- Code: `parse.go:22-28` `parseCacheMagic="FCL2IDX"`, `parseCacheFormat=5`, `parseCacheParserVer="fcg-antlr4.9.3-index-v6"`, `sha256.Size` header, `maxParseCacheFileBytes = 256<<20`; `parse.go:73-77` `ParseCacheKey = sha256(parserVer\x00scope\x00contentDigest\x00)`; `parse.go:79-81` Path `<root>/<key[:2]>/<key>.bin`; `parse.go:83-110` single `os.Stat` → size cap → `os.ReadFile` → `DecodeParseEntry`, mọi lỗi `os.Remove(entry)` + miss; `parse.go:119-164` `.parse-*.tmp` → `os.Rename`, recheck `entry` trước/sau; `parse.go:184-190` header `magic+format+sha256(body)+body`; `parse.go:193-263` verify magic/format/digest/contentDigest/scope/parserVer/`fi.SourceDigest`/`fi.ParseErrs==0`/treeFlag/`r.Pos==len(r.Data)`.
- Hướng 2: **THAY** (internal L1, nằm dưới BlobStore có quota); **GIỮ** nguyên tắc chỉ cache pre-ID, verify digest + fail-closed corrupt removal, tên `.parse-*.tmp` (sweeper `cache.go:411-413` phụ thuộc). **DEBT**: `parseCacheParserVer` vẫn mang nhãn ANTLR dù parser production là hand parser.

**C2 — L2 GraphCache.** `compiler/internal/incremental/graph.go:1-40,59-150,152-235,356-418`.

- Comment WHY (`graph.go:3-14`): `// Machine-local L2 per-graph cache. It is keyed by the compiler/allocator // version, the full symbol/interface digest (declarations, EditorGen, // toolchain, dialect features, roles and element witnesses), the graph path // and the graph source digest. A logic-only body/comment edit changes only // the edited graph's source digest, so unchanged graphs can reuse their // canonical blob, manifest row and fact table while the edited graph is // re-lowered. Anything that changes the symbol interface misses every key // and falls back to a full compile fail-closed. // // Entries are private to the compiler, checksummed with SHA-256 and never // participate in BundleIdentity. Corrupt entries are removed and treated as // misses.`
- Comment WHY (`graph.go:125-126`): `// reject converts an optimistic load hit into a miss after semantic // validation failed. The corrupt entry is removed; the caller lowers normally.`
- Comment WHY (`graph.go:363-364`): `// Elements map enum storage ID -> set of int64/string values. Values are // encoded independently so sorting is total and independent of Go types.`
- Code: `graph.go:31-40` `GraphMagic="FCL2GRF"`, `GraphFormat=2`, `maxL2GraphBytes=256<<20`; `graph.go:59-65` `parseCache.Sub("_graphs")`; `graph.go:86-115` `disk.Get(key)` → `blobcodec.DecodeDiskEntry` → `DecodeGraphEntry` → so khớp `File`, `SourceDigest`, `InterfaceDigest`, kích thước; mọi lỗi `disk.Remove(key)` + corrupt++ + miss; `graph.go:127-134` `RejectGraph` giảm hits, tăng misses, invalidate; `graph.go:152-180` sort `Derived` theo `(Key, ID)`; `graph.go:356-418` sort map keys, tag element `0=int64,1=string,2=bool`, sort theo bytes; `graph.go:231-233` chặn trailing data.
- Hướng 2: **THAY** (internal, đi qua BlobStore/quota); **GIỮ** interface-digest keying, fail-closed corrupt removal, canonical sorting, và không cho L1/L2 vào `BundleIdentity` (`compiler/README.md:52`).

**C3 — EditorGen/Builtin disk codec.** `loader/editor_disk.go:18-111,194-398`, `loader/codec.go:8-128`.

- Comment WHY (`editor_disk.go:24-30`): `EditorGenKeySalt` gồm `editorDiskVersion` + mọi `(Path,SHA256,Size)`; `editor_disk.go:98-111` `EditorDiskKey` gồm version/profileHash/registryHash/stable/volatile/seed/contract flags/keySalt.
- Code: `editor_disk.go:32-49` thử `disk.Get(key)` → decode → `decodeEditorSnapshot` → `verifyEditorFiles(e, dir)` (hash lại từng file trên đĩa) mới trả hit; lỗi → `disk.Remove(key)`; `editor_disk.go:50-79` đọc `EditorGenSymbol.json` + `EditorGenLib.fcc`, kiểm tra `SymbolFingerprintParts == ctx.Symbol.Stable/Volatile`, `verifyEditorFiles`, rồi ghi cache.
- Comment WHY (`codec.go:124-126`): `// Pin validation intentionally lives in the pipeline wrappers // (loadBuiltinSymbol / loadBuiltinIndexFromDisk in // internal/compiler): the carrier pins it checks are compiler-owned.`
- Hướng 2: **THAY** codec (BlobStore), **GIỮ** re-hash file trước khi tin cache (single-read/verify drift).

### 3.4 L3 exact-bundle store, quota & maintenance

**D1 — L3 layout & lock-free Get/restoreEntry.** `compiler/cache/cache.go:1-9,29-45,47-89,103-169,576-683`.

- Comment WHY (`cache.go:1-8`): `// Package cache implements the L3 exact-bundle artifact store shared by the // compiler tooling and the thin wrapper. // // Entries are addressed by the full contract.BundleIdentity key and stored // under <root>/v2/l3/<key-prefix>/<key>/. // Restoring an entry verifies the identity, producer namespace, proof digests // and exact file set before returning a bundle. Corrupt entries are removed // and reported as errors so callers can rebuild fail-closed.`
- Comment WHY (`cache.go:39-44`): `// Entries accessed recently are protected from prune so an in-flight // restore or a just-written entry is never deleted underneath its user. // Orphan staging dirs/temp files from killed writers are swept by // Clean only once they are far older than any live write can be.`
- Comment WHY (`cache.go:103-107`): `// Get looks up want in the producer namespace. A missing entry returns // (zero, false, nil). A corrupt or mismatched entry is removed and reported // as an error with hit=false. Reads are lock-free: published entries are // immutable (writers only ever rename a complete staging dir into place), // so a reader can never block behind — or be blocked by — a writer.`
- Comment WHY (`cache.go:116-120`): `// restoreEntry verifies and returns the published entry at dir, if any. // Only proof/format failures or a missing part of an existing entry justify // removing the published directory, and the removal is guarded by the // directory mtime captured before the read: if a writer replaced the entry // mid-read, the fresh entry is retried instead of being deleted.`
- Code: `cache.go:29-45` `entryFormat="craftland-cache-l3-v1"`, `metadataName="entry.json"`, `filesDirName="files"`, `l3DirName="v2/l3"`, `manifestName="ScriptManifest.json"`, `maxMetaSize=4<<20`, `maxFileSize=512<<20`, `recentUseGrace=5*time.Minute`, `orphanMaxAge=time.Hour`; `cache.go:121-169` mtime guard `if !cur.ModTime().Equal(before.ModTime()) && attempt == 0 { continue }` rồi `os.RemoveAll(dir)` best-effort (Windows có thể từ chối unlink khi reader giữ handle); `cache.go:576-683` `os.Stat(metaPath)` size cap → `os.ReadFile` → `json.Decoder.DisallowUnknownFields()` + kiểm tra trailing → `meta.Identity == want` → `filesDir` exact count → `ValidateFileName` từng file → `contract.VerifyProof`.
- Hành vi: `TestEntryAccessDoesNotBlockOnStripeLock` (`cache_lockfree_test.go:12-43`), `TestSharingViolationPreservesBundle` (`cache_concurrent_windows_test.go:10-37`) xác nhận sharing violation KHÔNG bị coi là `errCorruptEntry` và không xóa bundle hợp lệ; `TestHitDoesNotRewriteDirMtime` (`maintain_test.go:224-249`) xác nhận Get không sửa mtime dir (L3 "last use" thực chất là mtime lúc Put, protected bởi `recentUseGrace`; comment tại `cache_test.go:412` "A successful restore refreshes the entry's last-use timestamp" là **sai lệch** với `cache.go:123` `os.Stat` không đổi mtime — cần tránh lặp lại trong v2).
- Hướng 2: **GIỮ** external contract layout + lock-free immutable publish + mtime-guarded corrupt removal + verify-before-serve; **THAY** disk implementation bằng `BlobStore` có quota (giữ `entry.json` shape nếu cần tương thích cache root cũ). **DEBT**: `os.ReadFile` tại `cache.go:585,665` thuộc tầng BlobStore, không được lọt vào pure core.

**D2 — Put validation & atomic publish.** `cache.go:171-276,490-574,694-704`.

- Comment WHY (`cache.go:171-173`): `// Put stores a verified bundle atomically. Only bundles with a valid // identity, matching producer fields, valid independent-validation verdict // and verifying proof are accepted.`
- Comment WHY (`cache.go:226-227`): `// Stage files are rebuildable cache data: write them concurrently without // fsync, and publish the completed stage by atomic rename.`
- Comment WHY (`cache.go:244-249`): `// Publish lock-free: entries are immutable once renamed into place, so // writers recheck at the commit point instead of holding a lock across // the whole stage write. Concurrent publishers of the same identity // race here; exactly one rename lands and the rest observe a valid hit // on retry. Losing the race is success — the deferred cleanup discards // the losing staging dir.`
- Comment WHY (`cache.go:554-556`): `// ValidateFileName rejects empty, traversal, unsupported or reserved output // names. StringCollection.json is editor state and never belongs in a cached // or emitted bundle.`
- Code: `cache.go:174-276` `validateBundle` → `entryDir` → `restoreEntry` (hit thì return) → `os.MkdirTemp(parent, ".stage-")` → `writeCacheFile(meta)` → `parallel.ForContext` ghi files → vòng 5 lần `restoreEntry` + `os.RemoveAll(dir)` + `os.Rename(stage, dir)` + `MaintainAsync`; `cache.go:490-521` `validateBundle` (VerifyIdentity, producer match, Validation.Valid, Proof.Identity, proof version, nonempty + `ScriptManifest.json`, ValidateFileName, VerifyProof); `cache.go:523-539` `entryDir` kiểm tra `len(Key)==64` + lowercase hex + `safeSegment` producer; `cache.go:557-574` `ValidateFileName` (`filepath.IsLocal`, cấm `/\:`, control chars, `StringCollection.json` case-insensitive, `entry.json`); `cache.go:694-704` `writeCacheFile` dùng `O_CREATE|O_EXCL|O_WRONLY`, **không fsync**.
- Hướng 2: **GIỮ** "không fsync trên rebuildable cache", atomic rename + commit recheck, `ValidateFileName`; **THAY** storage bằng BlobStore có quota. `TestConcurrentStoreProcesses` (`cache_concurrent_test.go:15-105`) và `TestConcurrentPutGet` (`cache_test.go:440-473`) là bằng chứng concurrency cần tái lập.

**D3 — Stats/Clean/Prune + entry stripe lock.** `cache.go:278-488`, `cache/entry_lock.go:13-37`.

- Comment WHY (`cache.go:278-280`): `// Stats summarizes the L3 bundle store. Corrupt entries are counted by // size/directory but are not validated or removed by Stats; callers that // need fail-closed cleanup should use Get or Clean explicitly.`
- Comment WHY (`cache.go:363-367`): `// Clean removes every L3 bundle entry and returns how many entries and bytes // were removed. Lock files, telemetry and unrelated cache layers are // preserved. It also sweeps orphaned staging dirs/temp files left by killed // writers once they are older than orphanMaxAge; the sweep is not counted in // the returned entry totals.`
- Comment WHY (`cache.go:387-389`): `// sweepOrphans deletes staging dirs and temp files matching the writer // naming schemes once they are older than orphanMaxAge. It is best-effort: // every error is ignored so maintenance can never fail on debris cleanup.`
- Comment WHY (`cache.go:419-422`): `// Prune removes oldest entries, skipping entries accessed within // recentUseGrace, until the total bytes of cached entries are at most // maxBytes or only protected entries remain.`
- Comment WHY (`cache.go:461-464`): `// Maintenance try-locks the entry stripe and rechecks last use before // pruning an entry found by an earlier directory walk. A busy stripe means // a writer may be publishing that entry right now, so the entry is skipped // instead of blocking: maintenance must never hang behind a live compile.`
- Comment WHY (`entry_lock.go:13-15`): `// entryLockPath maps an entry dir to its persistent striped lock file. The // bounded stripe set is never pruned: deleting a lock file could let // another process lock a different inode than a racing acquirer.`
- Code: `entry_lock.go:16-19` `sha256(filepath.Base(dir))` → `<root>/locks/l3/%02x.lock`; `entry_lock.go:24-37` `tryLockEntry` trả `busy=true` trên `filelock.ErrBusy`; `cache.go:438-443` sort `(mod, dir)` oldest-first; `cache.go:465-488` try-lock → recheck `os.Stat` + `time.Since(mod) < grace` → `os.RemoveAll`; `cache.go:390-417` sweep `.stage-*` dirs và `.cache-*.tmp`/`.parse-*.tmp` cũ hơn 1h.
- Hướng 2: **GIỮ** striped persistent lock + non-blocking skip + privilege: "maintenance không bao giờ block behind compile"; **THAY** quota sang BlobStore unified.

**D4 — Combined quota & log rotation.** `cache/policy.go:5-46`, `cache/maintain.go:13-119,156-314`.

- Comment WHY (`policy.go:5-8`): `// CachePolicy bounds every machine-local cache layer under one budget: // L1 parse, L2 graph, L3 bundle, telemetry/shadow logs and orphan staging. // Quota is combined, not per-layer, so old layers cannot grow without limit // while a newer layer appears to stay under its own cap.`
- Comment WHY (`policy.go:10-32`): `MaxBytes` total retained (0 = chỉ đo baseline); `MinFreeDisk` dừng ghi khi đĩa còn ít (0 = tắt); `MaxAge`; `RecentUseGrace`; `LogMaxBytes`; `LogMaxFiles`; `PruneAsync`; `RemoveLegacy` (`// Only explicit maintenance enables this; a running compile must never // delete directories that another process might still inspect.`).
- Code (`policy.go:37-45` `DefaultPolicy`): `MaxBytes: 1<<30` (1 GiB combined), `MaxAge: 14*24h`, `RecentUseGrace: recentUseGrace` (5m), `LogMaxBytes: 8<<20`, `LogMaxFiles: 3`, `PruneAsync: true`, `MinFreeDisk: 0`, `RemoveLegacy: false`.
- Comment WHY (`maintain.go:23-26`): `// Maintain enforces one combined budget over L1/L2/L3, logs and legacy // layouts. Age expiry runs first, then quota eviction in oldest-first order. // Entries inside RecentUseGrace or holding an entry stripe lock are skipped // rather than deleted underneath a live compile.`
- Comment WHY (`maintain.go:97-99`): `// MaintainAsync schedules bounded single-flight maintenance without blocking // the caller. Requests arriving while a pass is running are coalesced into one // follow-up pass so the last Put is never left unpruned.`
- Comment WHY (`maintain.go:121-122`): `// removeLegacyLayouts deletes pre-v2 cache roots once the v2 layout is active. // Deleting them before v2 exists would destroy the only live cache.`
- Code: `maintain.go:34-94` sweepOrphans → removeLegacy (nếu bật) → `rotateLogs` → `collectCandidates` + `activeLogBytes` → sort oldest-first → Pass 1 `MaxAge` → Pass 2 `MaxBytes`; `maintain.go:100-119` `atomic.Bool active/pending`, `maintenanceDelay=400ms`, vòng lặp `Maintain(p)` với `p.RemoveLegacy=false`; `maintain.go:156-225` gồm L3 entries (có stripe lock), mọi file dưới `v2/` trừ `l3`, `.cache-*`, `.parse-*`, cộng `telemetry.jsonl*`/`shadow.jsonl*` (active log đếm riêng); `maintain.go:245-314` `rotateOneLog`: xóa backup `maxFiles`, dịch `.n -> .(n+1)`, rename active → `.1`, tạo file active rỗng (`os.WriteFile(path, nil, 0o644)`); `maintain.go:227-243` lỗi `os.Remove` file (Windows reader) → bỏ qua.
- Hành vi: `TestCacheBoundedAfterNIdentityChanges`, `TestAllLayersPrunedIncludingLogs`, `TestLogRotation`, `TestPutTriggersBoundedMaintenance` (`maintain_test.go:63-270`) chứng minh combined budget thực thi được.
- Hướng 2: **GIỮ** nguyên tắc combined quota + age-first/quota-second + async single-flight + log rotation; **DEBT**: (1) `MinFreeDisk` được khai báo `policy.go:13-15` nhưng **không có chỗ nào đọc** trong nhóm này; (2) `Store.SetPolicy` (`cache.go:58-62`) gán `s.policy` không đồng bộ với goroutine `MaintainAsync` đọc `effectivePolicy()` ở Put — cần atomic/mutex trong v2; (3) `rotateLogs` chỉ chạy trong `Maintain`, không phải lúc append — xem 3.6.

**D5 — CLI fccache.** `compiler/cmd/fccache/main.go:1-173`.

- Comment WHY (`main.go:1-4`): `// Command fccache inspects and maintains the machine-local L3 bundle cache. // It intentionally has no compiler/wrapper dependencies beyond the public // cache package so ops and crafttool can manage caches without loading the // compiler engine.`
- Code: `main.go:28-31` `-version` (ldflags `main.version`); `main.go:39` `-root` default `FC_CACHE_DIR` else `os.UserCacheDir()/craftland-toolchain/cache` else `./.fc-cache`; `main.go:42-44` `DefaultPolicy()` + `RemoveLegacy=true`, `PruneAsync=false`; `main.go:45-55` lệnh `stats|clean|prune|maintain`; `main.go:93-102` output `root/l3_entries/l3_bytes/l3_oldest/l3_newest` + `dir.v2/inc.*`, `dir.v2/l3.*`.
- Hướng 2: **GIỮ** CLI contract/subcommand/output keys nếu crafttool vẫn gọi; **THAY** backend.

### 3.5 Locking & concurrency

**E1 — OS advisory filelock.** `compiler/internal/filelock/filelock.go:1-64`, `filelock_windows.go:24-44`, `filelock_flock.go:11-31`, `filelock_other.go:10-14`.

- Comment WHY (`filelock.go:1-8`): `// Package filelock provides non-blocking OS advisory file locks shared by // the wrapper project lock and cache maintenance. Acquire tries exactly // once and reports ErrBusy under contention instead of waiting, so callers // own their retry policy and deadline. The kernel releases the lock when // the holding handle closes — including on process death — so a killed // holder can never leave stale lock state behind. Lock files are // persistent by design and must never be deleted: a racing acquirer could // otherwise lock a different inode than the current holder.`
- Comment WHY (`filelock_windows.go:26-27`): `// FAIL_IMMEDIATELY turns contention into an instant // ERROR_LOCK_VIOLATION; the caller decides how long to keep polling.`
- Code: `filelock.go:31-47` `os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)` + `tryLock(f)`; `filelock_windows.go:11-16,28` `LOCKFILE_EXCLUSIVE_LOCK|LOCKFILE_FAIL_IMMEDIATELY`, errno 33 → `ErrBusy`; `filelock_flock.go:13` `LOCK_EX|LOCK_NB`, `EWOULDBLOCK` → `ErrBusy`, `EINTR` retry; `filelock.go:55-64` `Release` idempotent unlock+close, giữ lại file.
- Hướng 2: **GIỮ** kernel-release semantics + không xóa lock file; **THAY** implementation. `TestCloseWithoutReleaseFreesLock` (`filelock_test.go:33-49`) là bằng chứng bắt buộc.

**E2 — projectLock polling & PID diagnostic.** `compiler/internal/studiowrap/lock.go:20-129`.

- Comment WHY (`lock.go:20-26`): `// projectLock serializes builds for one project root. It is an OS advisory // lock on a handle held for the whole compile: the kernel releases it the // moment the process dies, so a killed compiler can never leave stale lock // state that later runs must wait out or reclaim by guessing from mtimes // and pids. The lock file is persistent (never deleted) and its pid line is // diagnostic only — it names the holder in timeout errors, never decides // correctness.`
- Comment WHY (`lock.go:86-89`): `// writeLockDiagnostic records the holder pid for timeout messages. It is // best-effort and purely informational. The text starts at offset 1: on // Windows the locked first byte cannot be read through another handle, so // both the write (through the lock handle itself) and the read skip it.`
- Code: `lock.go:33-36` `lockNameForPath = sha256(strings.ToLower(filepath.Clean(path)))[:8] + ".lock"`; `lock.go:38-76` default `timeout=10m`, `poll=25ms`, vòng `filelock.Acquire` + timer/ctx; `lock.go:90-93` `WriteAt(diag, 1)`; `lock.go:95-116` `readLockPID` `Seek(1,0)` rồi parse `pid=`.
- Hướng 2: **GIỮ** khóa theo project root trong suốt compile, PID chỉ để diagnostic; **THAY** đường dẫn/layout lock (external contract: `cacheRoot/locks/<hash>.lock`).

**E3 — deterministic worker pool.** `compiler/internal/parallel/parallel.go:1-65`.

- Comment WHY (`parallel.go:1-3`): `// Package parallel provides the deterministic worker pool shared by the // compiler pipeline stages. It carries no compiler types: callers own the // per-index result slots and merge them in canonical order.`
- Comment WHY (`parallel.go:13-16`): `// DefaultWorkers is the default parallelism cap for compile work. // Measured on PVZ cold compile: 4 workers beat 8/16 (contention in // preencode/bindLower grows CPU totals without reducing wall time), // so defaults stay modest; callers may still pass explicit counts.`
- Comment WHY (`parallel.go:28-31`): `// ForContext runs fn(worker, index) for every index in [0, jobs). // Work is claimed atomically so uneven graph sizes self-balance; results are // written into caller-owned per-index slots and merged by the caller in // canonical order. Cancellation stops new claims after the current item.`
- Code: `parallel.go:17-26` `min(NumCPU, 4)` ≥ 1; `parallel.go:32-65` `atomic.Int64 next`, `workers = min(max(1,workers), jobs)`, fast path 1 worker.
- Hướng 2: **GIỮ** cap 4 mặc định (có measurement) + per-index slot canonical merge; **THAY** internal pool; **DEBT**: pure core của `compiler-v2` cấm goroutine (`AGENTS.md`), nên pool chỉ được phép ở tầng orchestrator/BlobStore, không trong core tính toán.

**E4 — pathutil.** `compiler/internal/pathutil/path.go:1-51`, `read.go:1-12`.

- Comment WHY (`path.go:21-23`): `// Resolve canonicalizes the existing prefix of a proposed output path. // EvalSymlinks alone leaves missing outputs under Windows short names while // expanding their existing parents, breaking comparisons with filepath.Rel.`
- Comment WHY (`path.go:46-47`): `// LockNameForCwd is v1's lock file name: hex of the first 8 bytes of // sha256(cwd), plus ".lock" (16 hex chars + suffix).`
- Code: `path.go:29-44` đi ngược lên tới `EvalSymlinks` thành công rồi `filepath.Join(resolved, suffix)`; `path.go:48-51` `sha256(cwd)[:8]`; `read.go:5-11` `ReadFileBytes` trả nil trên mọi lỗi.
- Hướng 2: **GIỮ** `Resolve` (Windows short-name trap) và `LockNameForCwd` nếu tương thích lock cũ; **DEBT**: `ReadFileBytes` nuốt lỗi + `os.ReadFile` chỉ ở I/O adapter, không dùng trong pure core.

### 3.6 Studio slot external contract (ưu tiên GIỮ)

**F1 — Slot vs dev dispatch.** `compiler/cmd/fccompiler/main.go:1-86`.

- Comment WHY (`main.go:1-16`): `// Command fccompiler is the stock-compatible compiler binary: one // executable for both roles. ... // Slot mode is selected when argv carries any Studio flag // (-i/-o/-e/-s/-g/-bnd) or when the binary itself carries a slot // file name (fccompile.exe / fccompile_external*): an installed // slot binary must be indistinguishable from stock, including // -ver/-h delegation. Explicit dev flags (--assets/--compiler/...) // override the name rule: Studio never sends them, so an operator // can still drive the installed binary in dev mode.`
- Code: `main.go:32-37` `isSlotInvocation(argv0, args)` → `studiowrap.Main` else `studiowrap.RunDev`; `main.go:44-56` `devFlagNames`; `main.go:58-86` kiểm tra dev flag trước, rồi tên `fccompile.exe`/prefix `fccompile_`, rồi `-i/-o/-e/-s/-g/-bnd` (bare hoặc `=value`), dừng ở `--`.
- Hướng 2: **GIỮ nguyên văn** (đây là hợp đồng với Studio slot installer).

**F2 — Argv surface & delegation.** `compiler/internal/studiowrap/args.go:14-138`.

- Comment WHY (`args.go:14-16`): `// flagSpecs mirrors the Studio compiler CLI surface. Only canonical // preview flags are routed to the emitter; help/version/agent/release or // unknown flags delegate untouched to the stock compiler.`
- Comment WHY (`args.go:100-106`): `// extractDevFlags pulls the unified binary's dev-only performance // flags (-workers/--workers and -cache/--cache/-parseCache, either // "-flag value" or "-flag=value") out of a Studio invocation so a // human running the slot binary manually can tune them without // breaking argv delegation to stock. All other tokens pass through // untouched (including other dev-only flags, which then delegate as // unknown flags exactly as before).`
- Code: `args.go:17-38` canonical `-i/-o/-e/-s/-bnd` value, `-g/-d` bool; delegate `-c,-k,-m,-beta,-h,--help,-help,-ver,-version,--version,-agent,-session,-elog`; `args.go:59-97` `delegateReason`: `delegate-token`, `missing-value`, `unknown-flag`, `positional`, `missing-required` trong `[-i,-o,-e,-s]`, `unsupported-multiple-inputs` nếu `-i` chứa `;`; `args.go:107-138` tách `-workers`/`-cache` khỏi argv delegation.
- Hướng 2: **GIỮ** bảng flag + delegate reason; **DEBT**: reason là string tự do (`args.go:63`...) dùng cho telemetry — trong v2 nên là enum có tên, serialize ra cùng JSON string.

**F3 — Run routing, kind/mode, cache, shadow/serve, fallback.** `compiler/internal/studiowrap/run.go:162-676`.

- Comment WHY (`run.go:178-180`): `// Run executes one Studio compiler invocation. Preview invocations try the // emitter and L3 cache; Publish, delegated flags, unsupported invocations // and emitter errors fall back to the stock compiler directly.`
- Comment WHY (`run.go:596-600`): `// Never delegate to ourselves: after a multi-name install the // sibling slot files (fccompile.exe, fccompile_external_OB56.exe) // may be this same binary, so candidates matching the running // executable's hash are skipped.`
- Comment WHY (`run.go:612-613`): `// Prefer known stock backups (created by crafttool install), then // the original slot names, then any hashed/original-named backup.`
- Code (argv/env): `run.go:211-262` `FCC_BUILD_KIND`, `FCC_COMPILE_PURPOSE` (cắt 32 ký tự), `-cache` > `FC_CACHE_DIR` > `os.UserCacheDir()/craftland-toolchain/cache` > `<exeDir>/.fc-cache`; `FC_WRAPPER_TELEMETRY` > `<cacheRoot>/telemetry.jsonl`; `FC_WRAPPER_STOCK` > `findStockCompiler(exeDir)`.
- Code (routing): `run.go:291-293` delegate → `stock-direct`; `run.go:295-307` `publish`→`stock-direct/publish-direct`, `build`→`stock-direct/build-direct`, `""/preview/editor`→preview, kind khác→`stock-direct/unsupported-build-kind`; `run.go:309-317` `resolveMode` (`FC_WRAPPER_MODE`, `FC_WRAPPER_ROLLBACK`); `run.go:319-332` `-s` phải trỏ `EditorGenSymbol.json` trong `-e`, `projectAllowed(FC_WRAPPER_ALLOWLIST)`; `run.go:334-357` lock `<cacheRoot>/locks/<hash>.lock`, timeout 10m/poll 25ms; `run.go:359-371` `cache.Open(cacheRoot)`, `LoadOptions` (ProjectID=basename rootAbs, Debug=`-d`, `DialectProfilesPath`, `DialectID`), `CompileOptions{Workers: resolveWorkers(...), CacheDir: cacheRoot/v2/inc}`.
- Code (shadow): `run.go:372-486` chạy stock trước với **argv gốc**, rồi `CompileForParity` + `runEmitterBundle(shadow=true)`, `cfg.Compare` (canonical parity), recheck `LoadInputs` identity (`run.go:457-465`), ghi `shadow.jsonl`; mọi lỗi vẫn trả `stockCode`.
- Code (serve): `run.go:488-557` `LoadInputs` lỗi → `stock-fallback/snapshot:...`; `runEmitterBundle` → cache hit/compile; lỗi compile/validation → `stock-fallback/compile:...` hoặc `validation-failed`; `writeBundleAtomic` lỗi → `stock-fallback/output:...`; thành công → `emitter-cache-hit` / `emitter-compile` exit 0.
- Hướng 2: **GIỮ TOÀN BỘ** routing/env/fallback/stock-discovery (kể cả tự-hash để tránh self-delegate); **THAY** `cfg.Compiler` backend; **DEBT** `shortReason` (`run.go:668-676`) cắt 512 ký tự string reason → v2 dùng typed route/reason rồi render ra telemetry JSON giữ nguyên.

**F4 — Mode/allowlist/workers.** `compiler/internal/studiowrap/mode.go:11-88`.

- Comment WHY (`mode.go:11-13`): `// resolveMode maps FC_WRAPPER_MODE/FC_WRAPPER_ROLLBACK to a routing mode. // Unknown values and rollback pin resolve to stock-direct reasons, never // silently to the emitter.`
- Comment WHY (`mode.go:39-41`): `// projectAllowed implements pilot/allowlist routing. An empty allowlist or // "*" allows every project. Entries are comma/semicolon separated and may be // a project basename (case-insensitive) or a path resolved against cwd.`
- Code: `mode.go:14-28` rollback truthy → `off/rollback`; `""|serve`→serve, `shadow`→shadow, `off`→`off/mode-off`, khác→`""/unsupported-mode:...`; `mode.go:66-88` precedence `-workers` > `cfg.Workers` > `FC_BACKEND_WORKERS` > `FC_WRAPPER_WORKERS` > `parallel.DefaultWorkers()`.
- Hướng 2: **GIỮ** fail-closed mode resolution + allowlist + worker precedence.

**F5 — Dev CLI precedence.** `compiler/internal/studiowrap/dev.go:21-224`.

- Comment WHY (`dev.go:26-29`): `// RunDev is the direct dev-mode entry point (the former fcbackend // CLI): load inputs, compile, validate, write the output tree plus a // proof JSON report. Flags take precedence over FC_BACKEND_* // environment variables, which take precedence over defaults.`
- Code: `dev.go:45-47` cảnh báo `-kind publish` dev vẫn emit bằng backend mới; `dev.go:151-223` `flag.Visit` → `resolveString`/`resolveBool` (flag > `FC_BACKEND_*` > default), `FC_BACKEND_PARSE_CACHE` fallback khi chưa set `-cache`, workers validate > 0, required `-assets/-editorGen/-compiler/-out`, `root=Dir(assets)`, `toolchain=Dir(compiler)`, kind `preview|publish`.
- Hướng 2: **GIỮ** precedence và warning publish; **DEBT** `os.WriteFile` tại `dev.go:88,103` không atomic (dev-only, chấp nhận được nhưng nên dùng cùng atomic writer).

**F6 — Atomic output swap.** `compiler/internal/studiowrap/output.go:20-191`.

- Comment WHY (`output.go:20-21`): `// writeBundleAtomic writes the output tree into a sibling staging directory // and swaps it into place, preserving the previous output if any step fails.`
- Comment WHY (`output.go:55-59`): `// Fast path: the destination already holds exactly this bundle // (same file set, same bytes). Repeated Preview builds with an // unchanged identity hit this and skip staging entirely; any // mismatch (including extra entries) falls through to the full // atomic stage+swap below.`
- Comment WHY (`output.go:64-67`): `// Stage writes are independent per file; run them in parallel. // Unchanged files are reused via hardlink where possible (same // volume: stage is a sibling of outDir); any link failure falls // back to writing the bytes.`
- Code: `output.go:22-117` `cache.ValidateFileName` mọi tên → `dirMatchesBundle` fast path → stage sibling `.{base}.stage-*` → `parallel.ForContext` + `os.Link` nếu `fileContentHashEqual` → `uniqueSibling(..., ".old-")` backup → `Rename(outDir, backup)` → `Rename(stage, outDir)` → rollback backup nếu rename thất bại → xóa backup; `output.go:121-177` so sánh đúng tập file/dir + sha256 nội dung.
- Hướng 2: **GIỮ** fast-path/hardlink/atomic swap (Studio yêu cầu không mất output cũ khi compile fail); **THAY** writer qua BlobStore nếu phù hợp.

**F7 — Telemetry & shadow append (O_APPEND không rotate tại writer).** `studiowrap/telemetry.go:1-151`, `studiowrap/shadow.go:1-133`.

- Comment WHY (`shadow.go:3-6`): `// Shadow mode support: a bounded canonical parity sample written to // shadow.jsonl for every shadow build. Stock allocates IDs independently on // each run, so the sample compares stock and emitter outputs at the canonical // name/owner level through the compiler's parity comparator, never by bytes.`
- Comment WHY (`shadow.go:20-21`): `// shadowDiffSample is the bounded parity breakdown written to shadow.jsonl. // Counts are complete; lists keep the first names/reasons only.`
- Code: `telemetry.go:45-65` `os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)` → write JSON+`\n` → close; `shadow.go:89-109` y hệt; `shadow.go:18` `shadowDiffListLimit = 32`; `shadow.go:111-120` `FC_WRAPPER_SHADOW_LOG` > `<cacheRoot>/shadow.jsonl`; `telemetry.go:96-151` `identityDiff` đọc/ghi `last_identity.json` so sánh 10 trường rồi ghi đè `os.WriteFile`.
- Hướng 2: **GIỮ** JSONL event shape + `identityDiff` fields (ops/telemetry); **DEBT (P0)**: cả hai writer dùng `O_APPEND` **không tự rotate**, rotation chỉ xảy ra khi `cache.Maintain` chạy (`cache/maintain.go:245-314`), và `MaintainAsync` chỉ được gọi từ `Store.Put` (`cache.go:266,272`) — nếu cache hit hoặc stock-direct lặp nhiều lần không có Put, log có thể vượt `LogMaxBytes` vô hạn. Trong `compiler-v2` mọi log phải đi qua `BlobStore` có rotation/quota ngay tại writer hoặc trên mọi invocation (không phụ thuộc Put).

**F8 — testenv.** `compiler/internal/testenv/testenv.go:1-316`.

- Comment WHY (`testenv.go:1-2`): `// Package testenv builds the hermetic toolchain/EditorGen fixture used by // T1 tests. It never reads the stock compiler or a Studio installation.`
- Comment WHY (`testenv.go:144-147`): `// After crafttool install the slot names carry our fccompiler; // the stock binary then lives at fccompile_external.real.exe. // Tests need the real stock compiler, so prefer the backup when // present (toolchain pinning downstream still verifies its hash).`
- Code: `testenv.go:28-61` profile `Floor:100000`, `Roles:{"DispatchEvent":{Space:"event",Position:0}}`; `testenv.go:130-158` `FC_TEST_COMPILER` > `LOCALAPPDATA/.../fccompile_external.real.exe` > `fccompile_external_OB56.exe`, fail nếu `FC_REQUIRE_STOCK_PARITY=1`; `testenv.go:236-248` stock argv `-i Assets -o compiled -e EditorGen -s EditorGen/EditorGenSymbol.json -g -bnd -----------boundary-----------` (+`-d`).
- Hướng 2: **GIỮ** stock argv làm oracle fixture; **THAY** test helper theo cấu trúc v2; **DEBT**: `Floor:100000` lặp ở `alloc.go:60` và `testenv.go:40` → gom về một policy duy nhất.

---

## 4. Sổ nợ & anti-pattern cần tránh trong `compiler-v2/`

| Debt                                          | Bằng chứng                                                                                                                                                                                                                                            | Hướng xử lý                                                                                                                                                 |
| --------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `O_APPEND` không rotate tại writer            | `telemetry.go:56`, `shadow.go:100`; rotation chỉ ở `cache/maintain.go:245-314`, trigger từ `cache.go:266,272`                                                                                                                                         | Mọi log qua `BlobStore` có `LogMaxBytes/LogMaxFiles`, rotate ngay khi append / mọi invocation                                                               |
| Ghi không `fsync`                             | `cache.go:226-227` comment chủ đích (`writeCacheFile` `cache.go:694-704`)                                                                                                                                                                             | **Giữ** không fsync trên rebuildable cache                                                                                                                  |
| `os.ReadFile` trong core                      | `incremental/parse.go:96`, `snapshot/snapshot.go:199,203,358`, `loader/builtin.go:80`, `loader/editor.go:118`, `loader/editor_disk.go:50,58`, `loader/libraries.go:43`, `pathutil/read.go:7`, `cache/cache.go:585,665`, `studiowrap/telemetry.go:105` | Pure core stdlib không IO/env/goroutine; toàn bộ đọc/go ghi đi qua `BlobStore` adapter có quota                                                             |
| `map[string][]any` / `any` làm khóa ngữ nghĩa | `alloc/facts.go:23` `Elements map[uint64]map[any]bool`, `incremental/graph.go:378-390,467-493` tag `any`                                                                                                                                              | Kiểu đã đặt tên (`ElementValue` tagged union)                                                                                                               |
| Diagnostics/reason dạng chuỗi tự do           | `args.go:63-94`, `run.go:264-278,495-556`, `shortReason` `run.go:668-676`; `contract.Diagnostic` có `Code` nhưng message tự do                                                                                                                        | Enum/typed reason trong core; render chuỗi chỉ ở telemetry boundary                                                                                         |
| Carbon-copy path helper & floor               | `alloc.go:346-402` vs pathutil; `allocFloor=100000` (`alloc.go:60`) lặp `testenv.go:40`                                                                                                                                                               | Một path policy + một allocation policy duy nhất, entry trong `.agents/memory/DEBT.md`                                                                      |
| Nhãn ANTLR lỗi thời                           | `incremental/parse.go:25` `fcg-antlr4.9.3-index-v6`; `loader/libraries.go:15-17` comment "ANTLR parser"                                                                                                                                               | Cập nhật thành tên hand-parser/grammar version thật                                                                                                         |
| Test comment sai về mtime                     | `cache_test.go:412` vs `maintain_test.go:224-249` + `cache.go:123`                                                                                                                                                                                    | Không kế thừa giả định "Get refresh mtime"; nếu cần LRU thật thì lưu last-use explicit                                                                      |
| `MinFreeDisk` khai báo nhưng không dùng       | `cache/policy.go:13-15` (không có nơi đọc trong nhóm này)                                                                                                                                                                                             | Cài đặt thực trong `BlobStore` hoặc bỏ field                                                                                                                |
| Race `SetPolicy` vs `MaintainAsync`           | `cache.go:58-62` gán `s.policy` trực tiếp, `cache.go:64-69` đọc không lock                                                                                                                                                                            | Atomic/mutex cho policy                                                                                                                                     |
| Hardlink/hardcode tên slot & project          | `run.go:614-652`, `testenv.go:141-179`                                                                                                                                                                                                                | `AGENTS.md` cấm hardcode ID/project/graph name trong production core; slot discovery là external contract được phép ở wrapper, nhưng phải tách rõ khỏi core |

---

## 5. Kết luận ngắn cho Hướng 2

- **Giữ nguyên external contract:** Studio slot argv/env + stock-direct publish + self-delegate guard, `BundleIdentity`/`Proof` hashing, L3 layout `v2/l3/...`, persistent lock files, atomic output swap, `fccache` CLI, telemetry/shadow JSON schema, EditorGen `Reserved`/`BlobID` wire, key-addressed ID range `(SeedEff, 2^53-1]`.
- **Thay tự do:** mọi codec L1/L2/L3 và disk layout internal, Arena/Allocator representation, pool, snapshot loader — với điều kiện **mọi cache/go ghi đi qua một `BlobStore` có combined quota + age/quota + rotation**, pure core không `os.*`/env/goroutine, không `any` làm khóa, không stringly diagnostics, không fsync trên rebuildable data.
