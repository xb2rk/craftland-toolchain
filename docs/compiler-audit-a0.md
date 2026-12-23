# A0 — Deep Audit: `compiler/` (2026-12-23)

Phạm vi: toàn bộ module `craftland/compiler` tại HEAD, đối chiếu `docs/cache-handoff-2026-12-23.md`.
Phương pháp: đo LOC/coverage/deps thật (`go vet`, `go test -cover ./...`, `go list -deps`, benchmark hermetic), grep inventory (disk format, `os.ReadFile`, hash helper, diagnostics, opcode, comment khảo cổ, duplicate helper), và đọc các file đầu mối.

## 1. Số đo nền

| Hạng mục | Giá trị |
|---|---|
| LOC production (không test, gồm generated) | ~37.5k dòng trong `compiler/` |
| Generated ANTLR (`parser/gen` 16.5k + `parser/antlr` 11.6k + `parser/lexer` 1.3k) | ~29.4k dòng — chiếm phần lớn module |
| Binary `fccompiler` | 8.23 MB; `go list -deps ./cmd/fccompiler` vẫn chứa `antlr` + `parser/gen` |
| `go vet ./...` | sạch |
| Test ở HEAD | **3 test parity fail** — `backend/parity_test.go:213,547` dùng `../../testdata/corpus` (trỏ ra ngoài module); corpus thật ở `compiler/testdata/corpus` (28 fixture) |
| Coverage tiêu biểu | `parser` 91.8%, `studiowrap` 78.4%, `contract` 78.5%, `cache` 74.3%, `validate` 62.9%; `bind`/`emit`/`incremental`/`parallel` **0% in-package** (được test gián tiếp qua `internal/compiler` + `backend` — rủi ro ownership, không phải không được test); `generation` 10.7%, `loader` 9.2%, `syntax` 6.4%, `snapshot` 17.9% in-package |
| Benchmark hermetic (mini) | Compile 4.22ms/op (551KB, 5507 allocs); SnapshotLoad 2.41ms/op; IndexNoCache 0.63ms/op; **IndexParseCacheWarm 1.69ms/op — chậm hơn không-cache trên file nhỏ** |

## 2. Correctness surface — bất khả xâm phạm khi rewrite

Các invariant sau đã được chứng minh bằng corpus/golden/parity và là parity gate cho mọi rewrite:

- Allocator tất định theo (seed, namespace, canonical key), SymbolRef trước ID, freeze trước emit (`internal/alloc/alloc.go:1-19`).
- Canonical parity với stock (không so byte vì stock ID không tất định): corpus 28 fixture + mutation/reject parity (`backend/parity*.go`).
- Fail-closed→stock ở slot wrapper; Publish/Build luôn stock-direct (`studiowrap/run.go:311-327`, spec asar `publish-route`).
- L3 exact-bundle: key đầy đủ + verify proof + producer namespace (`cache/cache.go:83-94,479-510`).
- L2 chỉ chứa dữ liệu trước ID và freeze-safe (`incremental/graph.go:3-10`, `emit/bundle.go:409-412`).

## 3. Findings theo chiều audit

### 3a. Data flow lặp (chi phí cold & warm-hit)

Đường cold hiện tại đọc/parse cùng một dữ liệu nhiều lần:

1. `snapshot.Load` scan+hash toàn bộ sources/EditorGen (`snapshot.go:322-383`), harvest toolchain (`generation/context.go:70-115`), `HarvestRegistry` parse **toàn bộ** toolchain `.fcc` + mirror (`generation/registry.go:35-98`), rồi `editorSemanticDigest` lại đọc + `ParseEditorSnapshot` toàn bộ EditorGen (`snapshot.go:198-212`).
2. `Backend.compile` gọi lại `Verify…` = **load lại toàn bộ bước 1** (`compiler/api.go:167`); `generation.pinCache` chỉ cứu được khâu encode registry trong cùng process (`context.go:128,154-157`) — vô dụng với production one-shot vì mỗi compile là process mới.
3. `LoadEditorSnapshot` parse EditorGen **lần nữa** nếu miss disk-cache, rồi `verifyEditorFiles` hash lại từng file bằng `HashFileHex` (`loader/editor_disk.go:62-96`).
4. Builtin load parse mirror JSON **lần 2** (`loader/builtin.go:79`) và `LoadCallables` parse lại toàn bộ toolchain `.fcc` **lần 2** (`compiler/builtin_disk.go:26-35`) — trùng đúng công việc `HarvestRegistry` vừa làm ở bước 1.
5. Index đọc + hash lại từng source file (`compiler/index.go:152-160`); `emit/bundle.go:343-361` còn có nhánh đọc lại + parse lại khi thiếu `GraphTree`.
6. L2 digest (`asmDep+declDep`) tính **3 lần/graph**: pass 1, parallel lookup, store (`emit/bundle.go:266-280,536-538`); `l2ProjectImportClosure` đệ quy + sort lại cho từng graph.
7. L3-hit vẫn trả tiền: `Get` verify = hash mọi output file, rồi `writeBundleAtomic` lại hash cả output dir (`dirMatchesBundle`, `studiowrap/output.go:121-159`) — nhưng Studio xoá `compiled/` trước mỗi compile nên fastpath này gần như không bao giờ trúng; thay vì hardlink từ L3 `files/`, nó copy bytes. Telemetry còn ghi file + đọc/ghi `last_identity.json` trên mọi compile kể cả hit (`studiowrap/telemetry.go:44-64,95-128`).

Tổng: 25 điểm `os.ReadFile` trong production (không tính generated), 18 điểm dùng 3 hash-helper khác nhau (`HashFileHex`/`DigestHex`/`DigestBytes`).

### 3b. Hardcoded OB56 inventory (cho việc chuyển vào descriptor)

- Carrier pins: const trong `carrier/carrier.go:54-65` **và bị định nghĩa lại** trong `emit/validate.go:36-51` (kèm thêm Component/EventID/Property) — hai nguồn sự thật cho cùng một bảng.
- Opcode: `bind/opcodes.go` và bản sao literal trong `validate/validate.go:50-58,92` + `generation/validate.go:86` (`55,56,1012,1013…`).
- Wire schema: `Schemas` map trong `compwire/wire.go:147-216` (đã có test replay guard — giữ cơ chế guard đó khi chuyển thành data).
- Role names (`DispatchEvent`, …): `profiles.json:17-50` — phần này đã là data, tốt.
- `SchemaVersion = "ob56-wire-1"` const trong `contract/contract.go:18`.
- `profiles.json`: 188KB / 7.189 dòng, phần lớn là `ImplicitEnumValues` sinh offline — nằm lẫn trong file profile viết tay, không có provenance/regenerate recipe.

### 3c. Representation debt

- CST `syntax.Node` (hình ANTLR) rò rỉ vào binder: ~90 tham chiếu `syntax.Node` trong `internal/bind` + `blobcodec`; binder walk cây bằng `FindChild/Chan0Tokens/TokenText` (`syntax/node.go:43-115`) thay vì làm việc trên typed AST.
- Diagnostics dạng chuỗi: 53 call site `c.unres("…:"+pos)` ghi vào `map[string]bool`, sau đó `compiler/preview_diagnostics.go:21-51` dùng **regex parse ngược** file/line/code. Mất dedup có cấu trúc và span.
- Stringly-typed: 24 điểm so sánh `Kind == "graph"/"event"/…` trong production; kiểu là `TypeText`; khóa symbol là `file+"\x00"+name` (`loader/editor.go:309`).
- Tìm kiếm tuyến tính: `EditorSnapshot.FindProp` scan toàn bộ `Props` mỗi lần gọi (`loader/editor.go:316-327`) — trong khi props đã có khóa tự nhiên `(library, owner, name)`.
- Key nội bộ bằng `json.Marshal` ở hot path: `bind/types.go:21,39,73`, `bind/source_types.go:300`, `bind/bindingkey.go:73`, `bind/resource.go:187` — thay được bằng struct key/`blobcodec.Writer` rẻ và tất định hơn.
- Helper trùng lặp: `displayPath` định nghĩa 3 nơi (`bind/graph.go:271`, `emit/assembly.go:279`, `loader/editor.go:342`); `sameLocalPath` 2 nơi (`snapshot.go:289`, `studiowrap/run.go:569`).

### 3d. Cache/codec inventory

| Lớp | Magic/version | Ghi chú |
|---|---|---|
| L1 parse | `FCL2IDX` v5 + `parseCacheParserVer="fcg-antlr4.9.3-index-v6"` (`incremental/parse.go:22-27`) | Framing riêng, không qua envelope chung; tên version còn mang "antlr" dù production dùng hand parser; warm **chậm hơn parse lại** với file nhỏ (đo ở §1) |
| L2 graph | `FCL2GRF` v2 (`incremental/graph.go:31-40`) | Codec facts bằng tay ~370 dòng (`putGraphFacts/readGraphFacts`); logic đúng nhưng là nợ bảo trì lớn nhất nhóm cache |
| EditorGen disk | `FCL1EDGN` v3 (`loader/editor_disk.go:18-22`) | Đã dùng envelope `blobcodec` |
| Builtin disk | `FCL1BSYM` v2 (`compiler/builtin_disk.go:16-20`) | Đã dùng envelope `blobcodec` |
| L3 bundle | `craftland-cache-l3-v1` JSON meta + thư mục `files/` (`cache/cache.go:28-44`) | Thiết kế tốt nhất nhóm: lock-free publish bằng rename + recheck, verify khi restore |

Không nhất quán: `fsync` ở cả 4 điểm (`blobcodec/disk.go:95`, `incremental/parse.go:150`, `cache/cache.go:692,706`) cho dữ liệu rebuildable; L1 tự framing trong khi 3 lớp còn lại dùng envelope chung; mỗi lớp tự quản stats/corrupt khác nhau. `emit/bundle.go` còn giữ **ba bản sao** logic serialize decl để hash (`L2GlobalDigest` ~90 dòng, `L2DeclDepDigest`, `L2AllDeclDigest` — `bundle.go:706-963`), chỉ khác phạm vi file.

### 3e. Boundary & god-file

- `bind` (5.935 prod lines, 35 file) + `emit` (2.123) + `compiler` (949) là lõi compile; `emit/bundle.go` một file ôm: assembly emit, L2 key/digest (×3), graph bind orchestration, manifest, element enums — god-file theo đúng nghĩa.
- `backend` production 1.645 dòng, phần lớn là **parity replay** (`parity.go` 924 dòng tự dựng lại binding/witness để so output) — công cụ test nằm trong public API (`CompareOutputs`, `ParitySourceIndex`, `NewWithGraphCacheDir`, stats hooks đều exported).
- `studiowrap/run.go` (633 dòng) ôm cả serve + shadow + fallback + stock discovery + telemetry.
- Global mutable state: `carrier.Table` (global registry, 15 điểm dùng ngoài package), `generation.pinCache` (`sync.Map`), failed-validation dựa vào pinCache trong process.
- Comment khảo cổ: 45 điểm nhắc `V2-x/Lane/D-xxx/wave/slice` trong 29 file; header `parser_hand.go:5` ghi "Production cutover is Lane 5; until then ANTLR remains the oracle" — đã sai (hand parser là production); `bind/graph.go:3-6` ghi lowering "stay here until V2-4" — đã xong từ lâu; tiền tố lỗi runtime vẫn là `fcwrap:` (10 điểm trong `studiowrap/run.go`) dù binary là `fccompiler`. 56 điểm `_ =` nuốt lỗi (phần lớn là cleanup cache best-effort — chấp nhận được, cần phân loại thay vì xoá máy móc).

## 4. Decision Matrix

| Package / khối | Phán quyết | Bằng chứng chính | Phạm vi thay đổi dự kiến | Parity gate |
|---|---|---|---|---|
| `contract` | **Keep** | Data contract sạch, identity/proof đã đúng (`hash.go`) | Chuyển `SchemaVersion` thành giá trị từ descriptor; không đổi JSON shape | Golden identity files + `contract` tests |
| `dialect` | **Refactor lớn** | Descriptor đã là data nhưng `Features` chỉ 3 bool; `profiles.json` lẫn data sinh tự động | Descriptor v2: opcode table + carrier pins + wire-schema id + tách `implicit_enums.json` + provenance | `TestReplayCompilerSchema` + profile-hash drift tests |
| `generation` + `loader` (builtin/editor) | **Rewrite — gộp thành `toolchain`** | Cùng harvest mirror + toàn bộ `.fcc` hai lần (§3a.1/4); `pinCache` vô dụng one-shot; độ phủ in-package 9–11% | Một package sở hữu: đọc toolchain/EditorGen đúng một lần từ `source.Manager`, dựng cả `Registry` lẫn builtin/editor snapshot; `FindProp` thành map O(1) | Hermetic tests + pinned-toolchain tests + semantic digest không đổi |
| `snapshot` | **Rewrite** | Là lớp load 2 lần + verify-reload (§3a.1/2) | Thành lớp identity mỏng trên `source.Manager`; bỏ `Verify`-reload khỏi đường compile | Identity/golden không đổi; drift fail-closed tests |
| `parser` (hand lexer/parser) | **Rewrite nội bộ, giữ hướng hand-written** | Đúng hướng (stdlib-only) nhưng mirror CST ANTLR; header đã sai; `genericFirst` retry là cơ chế thật phải giữ ngữ nghĩa | Recursive-descent thuần sinh thẳng typed AST + span; giữ tập follow-set/retry đã chứng minh bằng equiv tests (91.8% coverage — tài sản phải giữ) | `parser_equiv_test` + lexer equiv + corpus parse |
| `parser/gen`, `parser/antlr`, `parser/lexer` (ANTLR) | **Delete khỏi module production** | 29.4k dòng generated; kéo vào binary 8.2MB; chỉ còn giá trị oracle | Chuyển xuống `lab/` (hoặc cây test-only với build tag); production `go list -deps` phải không chứa chúng | Equiv tests chạy ở lab/test cho tới khi hand parser đủ tin cậy rồi mới hạ oracle |
| `syntax` | **Rewrite** | `Node/KindError/RawRule/legacy Hash` là representation debt (§3c) | Thay bằng typed AST + declaration index + interning + `DeclKind`; `Node` chỉ còn trong parser nội bộ + oracle | Corpus index equivalence (khối decl/import/output không đổi) |
| `bind` | **Rewrite — big-bang chính** | 5.935 dòng/35 file walk CST; 0% in-package coverage; diagnostics chuỗi; `GraphCtx` 20 trường exported dùng chung probing/lowering | Typed AST → resolver → binder → lowering; `diag.Collector`; facts thuộc kết quả bind thay vì allocator | Parity corpus + mutation (full) + golden + reject fixtures — từng increment |
| `ir` | **Keep, refactor nhẹ** | Vocabulary đã tách tốt | Giữ; chỉ điều chỉnh theo AST mới | Compile + parity (gián tiếp) |
| `alloc` | **Keep thuật toán, dọn API** | Thuật toán đúng & được chứng minh (§2); điểm yếu: facts/elements sống chung vòng đời allocator vì lý do lịch sử (`alloc.go:16-19`) | Tách `Facts` về kết quả bind ở đợt rewrite bind; allocator chỉ còn cấp ID | ID-stability tests + L2 restore tests |
| `carrier` | **Refactor** | Descriptor registry là thiết kế đúng (D-050) nhưng pins vẫn là const Go và bị trùng ở `emit/validate.go` | Registry được dựng từ descriptor (pins là data); encoder/matcher theo *tên* carrier vẫn là Go (ghi rõ ranh giới data/code) | Carrier matrix tests + pin-validation fail-closed |
| `compwire` | **Keep codec, refactor schema** | Codec order-preserving + unknown-field passthrough là đúng kiểu stock; `Schemas` là bảng tay | Schema đăng ký theo `WireSchema` của descriptor; giữ replay-guard test | Roundtrip/fuzz + replay schema vs binary stock |
| `emit` | **Refactor lớn** | Logic assembly/manifest đúng; god-file + digest ×3 bản sao + re-read source (§3a.5/6) | Tách file theo trách nhiệm; một hàm serialize decl dùng cho mọi L2 digest; nhận bound IR thuần | Golden bundles byte-identical + L2 hit/miss matrix |
| `validate` | **Keep concept, refactor nguồn tri thức** | Validator độc lập đúng thiết kế; opcode const trùng lặp (§3b) | Nhận opcode từ descriptor; giữ nguyên không import emit/bind | Validate tests + mutation reject parity |
| `incremental` (L1/L2) | **Delete framing riêng; giữ logic codec** | §3d; L1 warm chậm hơn parse lại ở file nhỏ | Gộp vào `blobstore` trên envelope chung; cân nhắc ngưỡng kích thước cho L1 (chỉ cache file lớn) hoặc bỏ L1 nếu AST rẻ hơn | Cache tests hiện có (chuyển nhà) + cold/warm parity |
| `blobcodec` | **Keep, chỉnh chính sách** | `Writer/Reader/DiskCache` sạch; envelope đã chung cho 3/4 lớp | Bỏ `fsync` mặc định cho cache; thành nền của `blobstore` | Roundtrip/corrupt tests |
| `cache` (L3) | **Keep thiết kế, refactor nhỏ** | Lock-free publish + verify là chuẩn mực nhất hệ thống (§3d) | Bỏ fsync staging; thêm đường hardlink ra output | Cache concurrent/corrupt tests + Review Focus #5 |
| `backend` | **Rewrite (slim)** | Parity replay 924 dòng + test hooks trong public API (§3e) | Public chỉ còn `LoadSession/LoadInputs/New/Compile`; parity chuyển `internal/parity` (test/shadow dùng trực tiếp) | Shadow-mode tests + parity tests ở nhà mới |
| `internal/compiler` | **Rewrite vai trò** | `api.go` là orchestrator kiêm verify-reload + index + diagnostics regex (§3a.2, §3c) | Thành driver mỏng: `source.Manager` → parse/index → bind → emit → validate; không còn textbook `Verify` trên đường thường | Full test suite + benchmarks so baseline |
| `studiowrap` | **Refactor** | `run.go` ôm serve+shadow+fallback+discovery; tiền tố `fcwrap:`; telemetry IO trên đường hit | Tách `route/serve/shadow`; giữ fail-closed semantics nguyên vẹn; sửa prefix; daemon client ở đây (Task 11) | `studiowrap` tests (78% cov — giữ mức) + mode/args tests |
| `parallel` | **Keep** | 62 dòng, thiết kế đúng (per-index slots, merge canonical) | Chỉ thêm in-package tests; thu hẹp về driver per-file | Determinism matrix 1/2/4 workers |
| `filelock` | **Keep** | OS advisory lock + kernel release là đúng trên Windows | Không đổi | Lock tests |
| `pathutil` | **Absorb** | Chỉ 57 dòng và helper bị trùng ở nơi khác (§3c) | Gộp `displayPath/sameLocalPath` một bản vào `pathutil` hoặc `source` | — (đi cùng package tiêu thụ) |
| `testenv` | **Keep** | Hạ tầng hermetic/stock dùng chung tốt | Chỉ đổi tên nếu cần; giữ vai trò | — |
| `cmd/fccompiler`, `cmd/fccache` | **Keep** | Mỏng, đúng vai trò | Thêm `--daemon` (Task 11) | Cmd tests |
| Docs/comment toàn module | **Rewrite (Task 13)** | 45 điểm comment khảo cổ, một số đã sai (§3e); `README` status là câu changelog | Mô tả contract hiện tại; lịch sử để git/ADR; một `docs/ARCHITECTURE.md` làm source of truth | Grep gate ở Task 13 |

## 5. Kiến trúc đích (nguyên tắc chốt sau A0)

Bốn nguyên tắc, khớp phát hiện ở §3:

1. **Parser thuần:** `source.Manager → lexer/parser → typed AST`. Parser không IO, không cache, không thread, không biết dialect ngoài token/quy tắc cú pháp. Cache parse (nếu còn) nằm *dưới* parser dạng storage theo content-hash, là chi tiết cài đặt không rò rỉ lên trên.
2. **Core compile là pipeline phase:** parse → index (decl/symbol) → resolve → bind → lower → allocate(freeze) → emit → validate độc lập. Mỗi phase ăn output có kiểu của phase trước; không phase nào đọc đĩa hay tự do quay lại phase trước.
3. **Tri thức stock là data:** mọi thứ thuộc về một đời compiler (opcode, pin, schema, role, feature) nằm trong `dialect.Descriptor` đã pin hash; Go code chỉ chứa thuật toán + encoder/decoder theo *tên* khái niệm.
4. **Parallelism chỉ ở driver:** per-file parse/bind/lower là các job độc lập do driver điều phối; core logic không biết tới worker. Mặc định giữ 4 như số đo hiện tại, không mở rộng.

## 6. Hệ quả cho thứ tự task trong plan

- **Task A0 (tài liệu này)** → duyệt bảng §4 là điều kiện vào của mọi rewrite.
- **Task 0** không đổi (sửa test + baseline) — làm ngay sau A0 vì rẻ và là nền của mọi gate.
- **Task 1–3** được củng cố bởi §3a: `source.Manager` + `Session` + single-read là đòn bẩy perf lớn nhất, rủi ro thấp nhất — giữ nguyên thứ tự.
- **Task 6** phải gồm cả việc xoá bản sao pin/opcode ở `emit/validate.go` và `validate/validate.go` (§3b) — nếu không, descriptor v2 vẫn còn hai nguồn sự thật.
- **Task 9 (AST/bind)** là big-bang chính như dự kiến; §3c là bằng chứng. Nên tách thêm một bước nhỏ trước nó: chuyển diagnostics sang dạng có cấu trúc (Task 7) và `DeclKind`/interning (Task 8) — thứ tự hiện tại đã đúng.
- **Task 10** cần thêm tiêu chí nghiệm thu: L1 phải chứng minh được lợi ích trên file lớn thật (số mini hiện tại cho thấy hại), nếu không thì bỏ L1 trong đợt gộp cache.
- **Task 11 (daemon)** không đổi; hồ sơ §3a cho thấy daemon (kèm fast-identity Task 5) mới là cách cắt phần lớn chi phí lặp (§3a.1–4) ở warm loop — parallelism trong process one-shot chỉ cải thiện phần còn lại.
