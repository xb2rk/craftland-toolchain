# Audit-1 — Wire format, loader/path, validate, orchestrator + V2 spot (2026-12-29)

Tiếp nối `docs/PHASE8-V1-AUDIT.md` (Audit-0: ID census + register bind/emit/alloc/
generation/carrier). Audit-1 phủ bốn vùng Audit-0 chưa chạm — `compwire` vs `wire`,
`loader/blobcodec/snapshot` vs `source/toolchain`, `validate` hai bên, orchestrator
V1 `compiler/` + `generation.Context` vs `session` hiện tại — cộng một spot-check V2
(`policy/id.go`, `blobstore`, đường `FixedTypes`) để rút ràng buộc cho D1/Phase 9.
Cuối tài liệu là trang design **identity lifecycle** (đầu ra thiết kế kèm audit này).

Phương pháp: đọc trực tiếp code hai bên; đối chiếu schema wire bằng script parse cả hai
bảng `Schemas` (91 field/phía) so từng (message, number) → (name, kind, sub-message),
kết quả **91/91 khớp, 0 diff**. Đếm và trích dẫn điểm chạm bằng `rg`.

## 1. Wire format: `compwire` (V1) vs `wire` (hiện tại) — ported, không drift

- **Schema table tương đương tuyệt đối.** Cả hai phía đều có 91 field trên 18 message kinds.
  Bộ kind giống hệt về tập: V1 `KVar/KStr/KMsg/KPacked/KFixed/KOpaque`
  (`compwire/wire.go:122`) ↔ hiện tại `KindVarint/KindString/KindMessage/KindPacked/
  KindFixed/KindOpaque`. Đối chiếu máy (message, field number) → tên rút gọn, kind,
  sub-message: **91 common, 0 diff, không field nào chỉ có một phía**.
- **`IDFieldSpaces` giống hệt nội dung** (26 entry, 4 space `type/owner.property/event/api`):
  V1 `compwire/access.go:173` ↔ hiện tại `wire/schema.go:116`. Đây là SOT phân loại đã được
  port nguyên vẹn — việc thêm cột provenance (plan §7) là mở rộng, không phải sửa drift.
- **Encoding primitives giống nhau:** cả hai dùng `binary.PutUvarint` cho varint
  (`compwire/wire.go:98`, `wire/wire.go:93`); số âm đi qua tầng byte dạng two's complement
  ở cả hai — xác nhận quyết định §2.1 của plan: uint64 chỉ thuộc tầng byte của định dạng.
- **Unknown-field preservation cả hai phía:** V1 giữ field không thuộc schema trong `Msg.U`
  và re-emit verbatim khi encode (`compwire/wire.go` doc + `EncodeMsg`); hiện tại giữ nguyên
  cơ chế này (`wire/msg.go:41,257,324` — "unknown fields are re-emitted verbatim"). Hệ quả:
  decode stock không bao giờ mất dữ liệu, và schema gate luôn-chạy (`parity.UnknownFields`,
  Inc10) là lưới bắt khi stock thêm field mới.
- **Khác biệt hình thức (không ngữ nghĩa):** V1 dùng `map[string]map[int]FSpec` với tên
  chuỗi; hiện tại typed `MessageKind` + `Field{Msg, Num}` handles + bảng validate lúc init
  (sort theo field number, comment `schema.go:265` tự ghi "most protocol-sensitive data").
  Đây là nâng cấp typed đúng hướng, giữ nguyên layout.
- **Rủi ro bất đối xứng đọc/ghi đã đóng:** trước audit này, bằng chứng chỉ là "đọc được output
  stock" (187 oracle fixtures + 6 project harvest). Đối chiếu bảng hai chiều ở trên đóng nốt
  chiều ghi: kind/sub của mọi field do emit ghi ra đều là kind/sub của định dạng gốc.

Verdict: **ported**. Không việc gì cho D-domain ở wire ngoài mở rộng cột provenance (§5).

## 2. Loader / snapshot / blobcodec / path — ported phần đường dẫn; thiếu tầng disk-cache và verify

| Mechanism V1 | Nằm ở V1 | Bản hiện tại | Verdict |
| --- | --- | --- | --- |
| `BlobID` = base64(prefix \|\| displayPath), fail-closed khi path không biểu diễn được; `displayPath` thêm `./`/`./Assets/` | `loader/editor.go` | `assembly/path.go BlobID/DisplayPath/EditorBlobID/GraphIDFunc` (doc tự ghi "fail-closed exactly as V1") | ported; chủ sở hữu chuyển toolchain→assembly (canonical-path-id) — đúng một-chủ |
| `ParseEditorSnapshot` + `EditorGenKeySalt`/`EditorDiskKey`, encode/decode snapshot xuống disk cache | `loader/editor.go`, `editor_disk.go` | `toolchain.ParseEditorSnapshot/LoadEditorSnapshot` (JSON parse + fingerprint stable/generation, `editor_snapshot.go:356,499`); **không có disk cache** | drift có chủ đích (chưa port): mỗi compile parse lại JSON; thuộc Phase 9 perf seam |
| `EncodeBuiltinSymbol`/`DecodeBuiltinSymbol` (blobcodec binary) + `builtinDiskKey(compilerHash, librariesHash, mirrorHash)` | `loader/codec.go`, `compiler/builtin_disk.go` | `toolchain.ParseMirror/LoadMirror` đọc JSON + pin sha256 (`load.go:333`, `checkPin`); **không có disk cache, không caller production** (xem §4) | chưa port — Phase 9 |
| `snapshot.Load/Verify/VerifyWithContextRegistry*` (verify cây nguồn đã prepare so với registry/editor) | `snapshot/snapshot.go` | `source.ReadSnapshot` (Files/ByPath/Digest/NormalizePath, single-read) + pin check khi load mirror/editor; **không có Verify tương đương tường minh** | drift nhẹ: phần verify "đầu vào đúng như đã pin" nằm ở sha pin; phần verify chéo registry chưa có tương đương — open item A-VERIFY cho Phase 9 input design |
| `blobcodec.Writer/Reader` typed (PutInt64/PutStringMap/PutNode...) phục vụ digest + cache entries | `blobcodec/codec.go`, `indexcodec.go` | `contract.Digest/SumParts` + fingerprint tự chế theo domain | chưa port dạng tổng quát — Phase 9 rút một writer dùng chung nếu cache land |
| `DiskCache` (shard theo `key[:2]`, `.bin`, entry quá cỡ bị loại, key = sha256 các part length-prefixed) | `blobcodec/disk.go` | không có | chưa port — Phase 9; thiết kế key của V1 là đầu vào tốt (xem §5) |

Điểm cần nhấn: **đường dẫn A2 là phần loader đã port chắc nhất** (BlobID/displayPath giữ
fail-closed của V1) — không cần đụng khi làm D5/D0 ngoài việc giữ nguyên owner ở assembly.

## 3. Validate — ported gần như 1:1, là package port sạch nhất

Danh sách hàm hai bên đối chiếu trực tiếp:

- V1 `validate/graph.go`: `validateForceExports`, `checkCallerRoles`, `checkVVRoles`,
  `walkFuncTree`, `checkVVSub` ↔ hiện tại `validate/graph.go` cùng năm tên (thêm receiver
  `symbolTables` và `checkGraph`/`validateExternalGraphLink` từ `validate.go` của V1).
- V1 `validate/resolve.go`: `walkCallers`, `resolvesType`, `validateAliases`, `ctxScalar`,
  `resolvesEnum`, `resolvesEvent`, `propertyOwnedBy`, `componentName`, `decodeBlob`,
  `checkUnknown` ↔ hiện tại tách sang `resolve.go` (`resolvesType/Enum/Event/TypeLike`,
  `propertyOwnedBy`, `componentName`, `packedIDs`), `load.go` (`validateAliases`,
  `mergeMirror/mergeEditor/mergeEditorProps`, `loadAssemblies`), `wirewalk.go`
  (`decodeBlob`, `checkUnknown`, `walkCallers`).
- Hiện tại thêm: `shapes`/`graphMembersOf`/`opcodeCode` (`validate.go`) và bảng
  `DerivedIDs` inject từ session (Audit-0 §3.4) — phần thêm này là điểm chạm drift duy nhất:
  không phải check mới, mà là **nguồn bảng** cho các check cũ bị lắp tay ở session thay vì
  nằm trong Generation.

Verdict: **ported**. Validate là minh chứng ngược: khi V1 đã có package-shape sạch, bản port
giữ được gần như từng hàm. Việc còn lại chỉ là D0/D6 (bảng từ Generation, provenance thay range).

## 4. Orchestrator — drift lớn nhất của Audit-1: pipeline chưa có đường chạy thật ngoài test

- **V1 có một backend sản phẩm:** `compiler.Backend.Compile(ctx, PreparedInputs, opts)
  → VerifiedBundle`, kèm `CompileForParity` trả thêm `ParitySourceData` gồm syntax index,
  identity, **các plan đã bind và bảng alloc (types/props/derived)** — tức comparator của V1
  nhận oracle từ chính lần compile đó, không dựng lại registry thứ hai. Đây chính là bản
  thiết kế sẵn cho nâng cấp đã ghi ở Audit-0 §3.5.
- **V1 `generation.Context` là SOT mang bảng:** `Exe`, `Profile{Toolchain{Compiler,
  Libraries, Mirror, MetaTypeMap} (hash từng file), Version/Schema/Adapter, Floor, Roles}`,
  `ProfileHash`, `Registry` (đã harvest), `Encoded` + `RegistryHash`,
  `Symbol{Seed, Stable, Volatile}`. Mọi bảng cố định và danh tính thế hệ nằm trong một đối tượng.
- **Bản hiện tại:** `session.Compile(Request{Generation, Files, ...})` là pipeline thật và
  chạy sạch trên 6 project qua test harness — nhưng **`cmd/fccompile/main.go` vẫn là skeleton
  Phase 0, in thông báo rồi `os.Exit(2)`**. Không có caller production nào gọi
  `LoadMirror`/`LoadEditorSnapshot`/`NewGenerationFull` (chỉ định nghĩa + test);
  `loadGeneration` dựng Generation chỉ tồn tại trong `realproject_test.go`.
  Nói thẳng: compiler chưa có binary chạy được; mọi bằng chứng "chạy thật" đến nay đều qua test.
- `Generation` hiện tại (`Mirror, Libs, EditorLibs, Editor, EditorStable, Digest/
  RawDigest/SemanticDigest`) đã có khung SOT đúng hướng (kế cả bài học DEBT-009: volatile
  không bust identity — chỗ này hiện tại **tốt hơn** V1 L2 vốn gồm cả `EditorVolatile`
  vào global digest, xem §5), nhưng session vẫn lắp tay `Roles`, `AllocatedEnums`,
  `DerivedIDs` và gọi `SymbolNumbers` nhiều lần thay vì Generation mang sẵn.

Verdict: **drift cấu trúc/orchestration, không phải drift ngữ nghĩa**. Việc của D0: (i) thiết kế
Generation theo mẫu Context của V1 (thêm: reserved set, bảng derived đã freeze, roles —
đều do toolchain/session điền một lần); (ii) wiring tối thiểu `cmd/fccompile` → dựng
Snapshot/Generation từ đường dẫn thật → `session.Compile` → materialize ra đĩa.
Kiến nghị land (ii) cùng D0, không đợi Phase 9: một pipeline không có đường chạy thật thì
mọi cổng "editor chấp nhận" đều là giả định.

## 5. V2 spot-check — hai bài học ràng buộc và một thiết kế cache đáng học

### 5.1. Allocator của V2: cùng thiết kế lõi, khác hai điểm

`policy/id.go` (213 dòng) là key-addressed allocation như V1/hiện tại: SHA-256 của
`space\0name\0salt`, mask 2^53−1, probing qua reserved/collision, freeze + MissingTypes
fail-closed. Hai khác biệt đáng ghi:

- **Salt encode dạng binary 8-byte** thay vì decimal của V1 → số cấp phát của V2 **khác V1**
  với cùng key. Vô hại về chức năng (số là nội bộ) nhưng phá tương thích cache giữa các đời
  compiler — cùng lý do bản hiện tại giữ nguyên byte format của V1 (`alloc.go:78`).
  Ràng buộc cho D1: byte format của hash là hợp đồng, đổi nó là đổi họ cache.
- **Probe có chặn cứng** `maxCollisionRounds = 1024` rồi fail-closed `Exceeded`;
  bản hiện tại vòng `salt < span` (span tới ~2^53) — về thực tế không bao giờ chạy hết,
  nhưng là một vòng lặp không có biên lý thuyết. D1 nên học chặn của V2.

### 5.2. `FixedTypes` — cơ chế "bắt số stock" và lý do nó nát

V2 mang một đường xuyên suốt: `session.Options.FixedTypes` (doc: *"evidence-backed external
ID overrides for canonical stock parity (never derived by guessing)"*) → `sema.BuildRegistry`
→ `BindProject` → `policy.SetFixed(space, name, id)` → allocator tra bảng fixed **trước**
khi hash. Tức là mỗi khi số tự cấp không khớp stock, V2 giải quyết bằng một dòng override
có "bằng chứng" cho từng tên.

Đây là tiền lệ trực tiếp của cụm diff Phase 8 vừa qua, và là cơ chế bị debunk: bảng override
lớn dần theo số ngoại lệ phát hiện được, biến allocator từ hàm thuần của danh tính thành
nơi chứa ngoại lệ, và vẫn không đạt 100% vì số stock còn phụ thuộc thứ tự traversal.
Ràng buộc rút ra cho D1 (ghi vào design §6): **ID cố định chỉ được join từ snapshot F1;
cấm bảng override theo tên ở allocator** — nếu một symbol cần số F1 thì nó phải đến từ
mirror/editor join, không phải từ danh sách tay.

Điểm V2 làm đúng mà bản hiện tại làm rơi: `IDPolicy` giữ API `Reserve(id)` và tập reserved
làm một phần của policy (khớp finding A-RESERVED của Audit-0 — V1 và V2 đều có, bản hiện tại
làm mất ở khâu wiring).

### 5.3. Cache: V1 L2 theo interface-digest; V2 blobstore theo bounded store

- **V1 L2 (`emit/bundle.go`):** key một graph =
  `DiskCacheKey(L2GraphCacheVersion, L2AllocatorVersion, interfaceDigest, file, sourceDigest)`
  trong đó `interfaceDigest = globalDigest + declDigest + assemblyDepDigest` và
  global digest gói cả identity (producer/schema/validator/dialect/compiler/library/mirror/
  profile/registry/editor-stable/**volatile**, seed/effective-seed, element tables, roles).
  Entry đọc lại còn bị kiểm tra `BlobID` khớp graph đích (`decodeL2GraphMessage`) mới dùng.
  Bài học: key theo **interface của graph** (giao diện khai báo + deps đã compile) chứ không
  theo toàn bộ cây nguồn; và version của định dạng cache + của allocator là hai hằng riêng
  trong key — đổi một trong hai là bust sạch theo thiết kế.
- **V2 `blobstore`:** một bounded store là ranh giới IO duy nhất cho cache/log: quota tổng
  (evict age-first/quota-second), publish nguyên tử qua staging+rename, try-lock theo file,
  **integrity header SHA-256 32-byte trong từng blob** (fail-closed: hỏng thì xoá, không
  suy integrity từ tên file), key logic dạng `parse:<digest>` cho stage parse.
  Bài học cho Phase 9: cache là thành phần có chính sách riêng (quota/eviction/integrity),
  không phải thư mục ghi tự do; và hỏng cache phải tự lành bằng cách xoá entry.
- **Bản hiện tại:** không có blobstore/disk-cache nào (đã xác nhận bằng grep) — sạch để thiết
  kế lại từ hai bài học trên thay vì port nguyên một trong hai.

## 6. Design: identity lifecycle (đề xuất cho D1–D4, chờ duyệt cùng báo cáo này)

Một đường duy nhất của danh tính xuyên pipeline; mỗi giai đoạn cấm làm việc của giai đoạn sau:

1. **Collect (sema):** symbol phase + checking thu thập *tập danh tính* theo từng space —
   SymbolID typed cho A1, structural key (qua builder duy nhất) cho F2. Chưa có số nào.
2. **Assign (alloc, tại biên session):** freeze tập danh tính → sort theo danh tính trong
   từng space → cấp số bằng StableID/InternType với byte format đóng băng của V1;
   reserved = tập reserved của snapshot F1 (truyền từ Generation); probe có chặn cứng
   (bài học V2) và fail-closed khi hết chặn. Sau assign: freeze, mọi miss là lỗi.
3. **Stamp (lower):** mọi slot số trong IR được điền từ bảng đã freeze, **kèm lớp provenance
   của slot** (F1/F2/A1/S suy từ bảng TypeIDSet/builder nguồn, không suy từ range).
   IR sau stamp là artifact tự đủ — encode lại bao nhiêu lần cũng ra cùng một bundle.
4. **Encode (emit thuần):** IR → wire. Cấm resolve tên, cấm mint số, cấm oracle.
   Generic collection đọc danh tính + cờ "cần khai báo" đã stamp.
5. **Assemble:** facts ghi từ stamp (ghi lúc check/lower tại bind point như V1, không tái suy
   sau freeze); manifest join bằng SymbolID typed; một nguồn cho mỗi row.
6. **Validate:** kiểm F1 exact với bảng của Generation; kiểm tự nhất quán A1/F2 bằng
   provenance đã stamp; không so range thô.

Hợp đồng phụ trợ:

- Builder đóng băng byte là điểm duy nhất biến danh tính thành chuỗi key/hash input;
  mọi nơi khác dùng typed handle/SymbolID.
- Bảng `idFieldSpaces` thêm cột provenance F1/F2/A1/A2/S — SOT phân loại cho
  parity/validate/facts đọc chung.
- `Compile` trả kèm oracle (bài học `CompileForParity` của V1): parity và test dùng oracle
  từ chính lần compile, hết dựng registry thứ hai.
- `uint64` chỉ ở codec varint của wire và phép hash của alloc (Audit-0 §2.1 đã chốt);
  trong domain mọi khoá là `dialect.ID`.
- Cache key (Phase 9) chỉ gồm: fingerprint F1 (stable) + hash cây nguồn + phiên bản
  cache/allocator. Số tự cấp không bao giờ nằm trong key theo dạng thô.

## 7. Verdict tổng của Audit-1 + open items

- Wire format: **ported, 0 drift** (91/91 field). Loader/path: ported phần A2; thiếu disk-cache
  và Verify-equivalent (Phase 9). Validate: **ported gần 1:1**. Orchestrator: **drift lớn nhất** —
  chưa có entrypoint chạy thật (`cmd` skeleton, loader không caller production).
- V2 spot: học được chặn probe + bài học cấm override-table; blobstore/V1-L2 là đầu vào thiết kế
  Phase 9, không port nguyên vẹn.
- Open items mới: **A-VERIFY** (semantics của `snapshot.Verify*` của V1 — định nghĩa lại ở
  Phase 9 input design); **A-ENTRY** (wiring tối thiểu cmd→session.Compile — khuyến nghị land cùng D0);
  **A-PROBE-BOUND** (áp chặn 1024 như V2 vào D1).
- Thứ tự tiếp theo như plan: duyệt báo cáo + design §6 → D0 (Generation-as-SOT + entrypoint wiring)
  → D1 (allocator hàm thuần, reserved thật, chặn probe) → D2 (bảng quyết định sema phủ ma trận).
