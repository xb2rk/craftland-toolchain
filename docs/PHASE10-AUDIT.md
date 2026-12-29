# Phase 10.0 Audit — internal simplification big-bang (evidence)

Ngày 2026-12-29. Phạm vi: toàn bộ `compiler/` sống (không sửa code trong
đợt này). Phương pháp bốn lớp: (1) quét tự động LOC/hàm/export/comment,
(2) deadcode analyzer từ hai entrypoint `cmd/fccompile` + `cmd/fcwrap`,
(3) đọc tay theo chủ sở hữu package, (4) đo hiệu năng (stage-timing bước 0
của 9.2 + pprof `BenchmarkCompile` có sẵn). Mỗi finding có nhãn:
**DELETE** (xoá chết), **SIMPLIFY** (giữ hành vi, gọn hơn),
**REDESIGN** (đổi cấu trúc trong package), **KEEP** (giữ nguyên, kèm lý do).

Nguyên tắc xuyên suốt của các increment sau audit: behavior byte-identical
trên 6 project thật là cổng mặc định; đổi behavior phải khai row
`intentional-delta` trước. Thuật toán lexer/parser không đụng (đã chốt từ
Phase 3). `archived/` đóng băng, không viết lại.

## Số liệu nền

- 32.725 dòng code sống (150 file, không test). Lớn nhất: `sema` 9.857
  dòng/43 file, `emit` 3.747, `frontend/parser` 2.218, `assembly` 1.689,
  `lower` 1.587, `toolchain` 1.500. File đơn lẻ lớn nhất: `parity.go`
  1.118, `lexer.go` 670, `sema/check_expr.go` 619, `lower/lower.go` 614,
  `parser_expr.go` 585, `emit/assembly.go` 548.
- 373 exported funcs (đếm bằng AST thô) + types/consts ≈ 785 khai báo
  exported (đếm bằng rg). `sema` một mình 140 exported funcs.
- **68 hàm unreachable** theo deadcode từ hai cmd (kèm test của chúng).
- **118 exported funcs không có tham chiếu nào ngoài package định nghĩa**
  (đếm theo tên trên toàn repo; con số này gồm cả symbol chỉ test nội bộ
  package dùng — dùng làm tín hiệu để rà soát thủ công, không xoá mù).
- **568 dòng comment khảo cổ** (nhắc V1/V2/V3/"Phase N"/legacy trong
  comment code sống), tập trung ở `sema` (236), `assembly` (56), `emit` (54).
- Hàm dài nhất: `wire.IDSpaceOf` 265 (bảng dữ liệu thuần — xem KEEP),
  `lower.eventListener` 246/36 nhánh, `validate.Validate` 229/49 nhánh,
  `sema.vectorBinaryTry` 195, `session.Compile` 175/28 nhánh,
  `assembly.GraphRow` 167/43 nhánh, `studiowrap.run` 149/26 nhánh,
  `lower.expr` 146/42 nhánh.
- Hiệu năng (đo bước 0 ngày 2026-12-29, trước parallel waves): validate
  22%, materialize 18%, check 13%, emit-graphs 12%, intern 10%, lower 10%,
  graphrow 7%, parse 6%. Sau hai wave song song, cold wall giảm 32–37%;
  phần tuần tự còn lại: check+intern (whole-program), validate
  loadAssemblies/decode, graphrow+ValidateRows, Materialize encode.
  Alloc profile của `BenchmarkCompile`: `wire.DecodeMsg`/`EncodeMsg` +
  `Msg.Add/Set` chiếm ~35% allocation space; `lexer.emitEOS` +
  `emitToken` ~11% (tăng trưởng slice token); `sema.checker.record` ~5%.

## Findings theo package

### contract (416 dòng)
- P10-contract-01 **DELETE**: `Bag.Warning`, `Bag.Warningf`, `Bag.Sorted`,
  `compareDiagnostics` unreachable; `KeyedTable.Lookup`/`Keys` unreachable
  (bảng chỉ dùng qua match nội bộ). Gỡ hoặc nối vào caller thật.
- P10-contract-02 **SIMPLIFY**: `diag.go` là vocabulary trung tâm nhưng
  `Sorted()` (định danh diagnostic theo thứ tự đọc) chưa ai dùng — nếu gỡ
  thì mọi sắp xếp diagnostic đều dựa vào thứ tự phát sinh (đã đúng vì merge
  canonical everywhere).

### dialect (1.247 dòng)
- P10-dialect-01 **DELETE/SIMPLIFY**: `AllCarriers`, `AllOpcodes`,
  `RequiredOpcodes`, `AllHeaderKinds` không có caller production (chỉ
  archguard cross-check dùng gián tiếp qua package khác). Giữ lại đúng
  những gì archguard cần, xoá phần còn lại.
- P10-dialect-02 **KEEP**: bảng carrier/opcode là single source theo thiết
  kế (một hàng một carrier ở dialect). `scalar.go::String` 108 dòng là
  bảng format, không phải độ phức tạp.

### source (185 dòng) — finding lớn nhất đợt
- P10-source-01 **REDESIGN (quyết định kiến trúc) — ĐÃ LÀM ở 10.2**: toàn bộ API
  `Snapshot` (`ReadSnapshot`, `Files`, `Len`, `File`, `ByPath`, `Digest`)
  unreachable từ cả hai cmd — session/backend làm việc thẳng với
  `[]source.File`. Hoặc nối `Snapshot` vào đường nạp của backend (đây là
  hình dạng daemon tương lai cần) hoặc xoá cả package API này, chỉ giữ
  `File`/`DigestFiles`/`NormalizePath`. Không giữ trạng thái "có mà không
  ai dùng" thêm một phase nữa. → Kết quả: giữ + nối vào LoadInputs, cắt
  4 method thừa (xem mục Kết quả thực thi 10.2).

### toolchain (1.500 dòng)
- P10-toolchain-01 **DELETE**: `NewGeneration` (wrapper không caller —
  mọi nơi dùng `NewGenerationFull`), `LoadEditorFingerprint`,
  `EditorSnapshot.GraphRegistrationID`/`GraphFieldID`/`EnumMemberValue`
  unreachable.
- P10-toolchain-02 **SIMPLIFY**: `ParseEditorSnapshot` 144 dòng/32 nhánh và
  `ParseMirror` 129/31 là loader phản xạ JSON lớn; tách phần decode thuần
  khỏi phần dựng bảng là ứng viên, nhưng rủi ro hồi quy cao — chỉ làm khi
  có test pin JSON fixture đầy đủ (đã có ở toolchain-generation fixture).
- P10-toolchain-03 **KEEP**: fingerprint ổn định hoá volatile (ERes/Res)
  là tài sản ngữ nghĩa cho L3; không đơn giản hoá phần này.

### alloc (368 dòng)
- P10-alloc-01 **DELETE**: `Allocator.SeedEff`, `Exceeded`, `Reserve`,
  `IsReserved`, `DerivedByID`, `DerivedType.FamilyID` unreachable.
  `Reserve`/`IsReserved` đặc biệt: reserved set hiện đi qua constructor —
  API bề mặt này là tàn dư trước D0.

### wire (1.210 dòng)
- P10-wire-01 **KEEP**: `IDSpaceOf` 265 dòng là bảng phân loại ID-space
  dạng dữ liệu (0 nhánh) — độ dài là bản chất, không phải nợ.
- P10-wire-02 **REDESIGN (perf)**: `Msg` map[field][]value khiến mọi
  `GetMessages`/`GetVar` hash key; alloc profile cho thấy Encode/Decode
  chiếm ~35% allocation của compile hermetic. Ứng viên: đường encode để
  dành sẵn dung lượng (EncodeMsg/EncodeFields), và validate đi bộ một lượt
  trên cây thay vì nhiều lượt `Get*` (xem P10-validate-02). Đo trước/sau
  bằng bench + binary, không đổi bytes.

### frontend (lexer 1.035 + parser 2.218 + ast 1.225)
- P10-frontend-01 **KEEP (thuật toán)**: lexer/parser giữ nguyên theo
  quyết định cũ.
- P10-frontend-02 **DELETE**: `lexer.KeywordText`, `EOSCapable`,
  `IsKeyword`, `IsLiteral`, `LookupKeyword` không caller ngoài package —
  rà soát và thu hẹp export.
- P10-frontend-03 **SIMPLIFY (perf nhẹ)**: token slice tăng trưởng dần
  (`emitToken`/`emitEOS` trong alloc top) — preallocate theo dung lượng
  file là thay đổi một dòng, cần đo.

### sema (9.857 dòng — package lớn nhất, 140 exported funcs)
- P10-sema-01 **SIMPLIFY (diện rộng)**: kho export phình nhất repo;
  deadcode liệt kê ~22 hàm unreachable (`DefaultGuard` bộ ba,
  `OutputBuffer.IsPending/IsDeclared`, `Registry.Castable`,
  `ResolveGraphProjection`, `RequiredElementEnums`,
  `ResolveElementEnumValues`, `Registry.HasAllocator`, `IsKnownType`,
  `NeedsTempCapture`, `IndexWriteOK`, `VectorAxisWriteOK`, các
  `String()` của enum nội bộ…). Phần lớn dùng nội bộ sema → thu hẹp thành
  unexported hoặc xoá, giữ nguyên những gì lower/emit/ir/parity dùng thật.
- P10-sema-02 **SIMPLIFY**: `vectorBinaryTry` (195), `assignable` (143),
  `checkExprInner` (121), `InternDerivedTypes` (115) là bốn hàm to nhất;
  `operator_matrix.go`/`assign_core.go` là nơi rule-table nên tách hàng
  khỏi thân hàm (đúng mẫu `storageRules`/`declaredRules` đã có).
- P10-sema-03 **KEEP**: các ordered rule tables (`storageRules`,
  `declaredRules`, `returnRules`, cast tables) là tài sản đã kiểm chứng
  bằng fixture theo rule ID — chỉ dọn comment quanh chúng, không đổi cấu
  trúc quyết định.
- P10-sema-04 **SIMPLIFY (comment)**: 236 dòng comment khảo cổ (nhiều nhất
  repo) — chuẩn hoá còn pin nguồn ngắn (tên file V1 + hàng matrix), xoá
  kể chuyện lịch sử.

### ir (1.005 dòng)
- P10-ir-01 **DELETE**: `AllHeaderKinds`, `AllExprKinds`, `AllStmtKinds`
  không caller production (archguard dùng qua gián tiếp). Cùng nhóm với
  P10-dialect-01: giữ đúng tập archguard cần.

### lower (1.587 dòng)
- P10-lower-01 **SIMPLIFY**: `eventListener` 246 dòng/36 nhánh và `expr`
  146/42 là hai hàm rối nhất còn lại; `event-listener` đã từng là nguồn
  bug witness (D3) nên tách theo pha (collect → stamp) với test pin
  hiện có, không đổi hành vi.
- P10-lower-02 **DELETE**: `HeaderKinds` unreachable phía production
  (archguard cross-check giữ riêng).

### emit (3.747 dòng)
- P10-emit-01 **SIMPLIFY**: `tupleAssemblyOn` 131 dòng tên là predicate
  nhưng thân là logic dựng bảng — đổi tên/tách pha cho đúng bản chất.
  `emitCall` 126, `emitValueExpr` 109: ứng viên tách theo họ call.
- P10-emit-02 **KEEP**: builder clone dùng chung index (9.3 wave 2) là
  cấu trúc đúng; không quay lại builder dùng chung mutable.
- P10-emit-03 **DELETE**: `AssemblyHeaderKinds` chỉ phục vụ archguard —
  ghi nhận là test-surface, không phải production API.

### assembly (1.689 dòng)
- P10-assembly-01 **SIMPLIFY**: `GraphRow` 167/43 nhánh, `Materialize`
  110/21 (vừa được song song hoá — thân hàm giờ có hai pha encode/merge
  nên tách pha merge thành hàm riêng), `BuildIndex` 115,
  `BindAssemblyGenerics` 134.
- P10-assembly-02 **DELETE**: `containsString` (manifest.go) và
  `SourceKeyFromDisplay` (path.go) unreachable; các helper trùng với
  `contract.SortedKeys` ở vài chỗ tự sort tay.
- P10-assembly-03 **PERF**: graphrow chạy tuần tự trong session (~7%
  bước 0) — ứng viên song song hoá đợt 3 cũ giờ nằm trong phase này
  (đã hoãn ở 9.3, nay làm cùng lúc dọn `GraphRow`).

### validate (1.180 dòng)
- P10-validate-01 **SIMPLIFY**: `Validate` 229 dòng/49 nhánh là god-function
  cuối cùng của pipeline; hai vòng loop đã song song hoá bằng slots nên
  thân hàm đọc như ba hàm dính nhau — tách pha inventory / script-depend /
  per-graph thành hàm riêng giữ nguyên thứ tự diagnostic.
- P10-validate-02 **REDESIGN (perf)**: per-graph checks đi bộ cây wire
  nhiều lượt (`walkCallers`, `walkFuncTree`+`checkVVSub` chồng lấp) — gộp
  một lượt đi bộ duy nhất là cải tiến vượt V1 đã nêu từ bước 0, nhắm
  thẳng ~22% còn lại. Cần test mutation hiện có làm cổng.
- P10-validate-03 **KEEP**: nguyên tắc bytes-only độc lập (không sema/emit)
  là bất biến kiến trúc, không nới.

### parity (1.145 dòng, nhưng `parity.go` một mình 1.118)
- P10-parity-01 **SIMPLIFY**: file đơn lẻ lớn nhất repo chứa comparator +
  binder + canonicalization + witness. Tách theo họ (binder/witness/
  compare) thuần cơ học, test hiện có phủ đủ.
- P10-parity-02 **DELETE**: `UnknownFields` và `Report.Summary`
  unreachable phía production (được giữ cho lab test — cân nhắc chuyển
  hẳn vào test helper hoặc xoá).

### session (838 dòng)
- P10-session-01 **SIMPLIFY**: `Compile` 175 dòng/28 nhánh là composition
  root — tách từng stage thành hàm nhỏ có tên theo phase (đã có ranh giới
  tự nhiên: parse/build/check/lower/emit/facts/manifest/validate/mode)
  để đọc được như mục lục; không đổi thứ tự stage.
- P10-session-02 **SIMPLIFY**: `modes.go::msgJSON` trả `map[string]any`
  cho JSON sidecar — biên JSON nên chấp nhận được, nhưng gom về một
  builder có typed shape để hết stringly keys thừa.
- P10-session-03 **DELETE (docs)**: harness census trong
  `realproject_test.go` vẫn tự dựng generation và bỏ `editorStable` —
  chuyển sang `backend.LoadInputs` (ghi nhận từ 9.4b) hoặc ghi rõ lý do
  giữ trong comment harness.

### backend (595 dòng) + studiowrap (956 dòng) + blobstore (395) + parallel (81)
- P10-backend-01 **DELETE**: `BundleDigest`, `SortSourceFiles` (backend
  tự viết lại một bản đã có ở hai nơi: sort tay trong khi `contract`
  không có — thống nhất một owner), `Backend.Name`/`Version` không ai gọi
  (interface V1 fidelity không còn tồn tại — hoặc nối vào một interface
  thật của studiowrap hoặc xoá).
- P10-wrap-01 **SIMPLIFY**: `studiowrap.run` 149 dòng/26 nhánh gộp cả
  routing lẫn hai flow shadow/editor — tách hàm resolve-kind và
  resolve-mode thuần để test routing không cần dựng cả harness.
- P10-blob-01 **KEEP**: blobstore nhỏ, đúng vai trò leaf; chỉ có
  `DefaultPolicy` hi vọng giữ nguyên.
- P10-parallel-01 **KEEP**: 81 dòng mẫu mực, không nợ.

### contract/keyed + header tables (xuyên package)
- P10-x-01 **KEEP**: bộ ba header tables ở lower/sema/emit trên
  `contract.KeyedTable` là chủ ý kiến trúc (archguard ép tập bằng nhau);
  chỉ dọn 2 method chết `Lookup`/`Keys` của KeyedTable.

## Tài liệu sống lệch với code (lớp 4)

- P10-docs-01 **SIMPLIFY**: AGENTS.md sơ đồ cấu trúc đích + câu "cache/
  incremental/parallel/studiowrap là deferred-seam (Phase 8+)" đã lỗi thời
  (cả bốn đã land; daemon mới là deferred). Cập nhật khi làm increment
  docs kèm theo.
- P10-docs-02 **SIMPLIFY**: matrix row `seam-cache-l3-fccache` còn
  `deferred-seam` dù store+L3 đã land ở 9.1 — tách row: phần đã có
  (store+CLI) → ported, phần V1 còn thiếu (filelock/fccache binary
  riêng/Prune-Clean naming) giữ deferred hoặc ghi rõ đã chủ ý thay thế.
- P10-docs-03 **DELETE (comment)**: 568 dòng comment khảo cổ ở trên —
  chuẩn hoá hàng loạt theo luật AGENTS (giữ pin nguồn: file V1 + row
  matrix; xoá tường thuật "bản cũ từng…"). Đây là việc cơ học lớn nhất,
  rủi ro thấp nhất, làm theo package cùng đợt với code của package đó.

## Backlog xếp hạng (đề xuất thứ tự increment)

| Ưu tiên | Increment | Package | Nhãn chính | Rủi ro | Gần đúng |
|---|---|---|---|---|---|
| 1 | 10.1 Xoá chết đợt 1 (deadcode list trừ test-surface archguard) | alloc, contract, backend, toolchain, assembly, source (phần API chết không thuộc Snapshot) | DELETE | Thấp | deadcode chạy lại = 0 ngoài whitelist test-surface |
| 2 | 10.2 Quyết định `source.Snapshot`: nối vào backend hoặc xoá API | source, backend, session | REDESIGN | Trung bình | một trong hai: có caller production hoặc package còn `File`/`DigestFiles` |
| 3 | 10.3 Tách `validate.Validate` theo pha + gộp một lượt đi bộ (perf 22%) | validate | SIMPLIFY+perf | Trung bình | mutation tests + binary 6 project identical; đo trước/sau |
| 4 | 10.4 Tách `parity.go` theo họ + xoá test-surface thừa | parity | SIMPLIFY | Thấp | comparator tests + stock lab gates |
| 5 | 10.5 Tách stage trong `session.Compile` + typed JSON sidecar | session | SIMPLIFY | Thấp–TB | hermetic + census identical |
| 6 | 10.6 Thu hẹp export sema + tách hàng rule-table khỏi thân hàm to | sema | SIMPLIFY | TB (chạm fixture rule) | full suite + census; không đổi thứ tự quyết định |
| 7 | 10.7 Tách pha `lower.eventListener`/`expr`; `assembly.GraphRow` + song song graphrow | lower, assembly | SIMPLIFY(+perf) | TB | witness tests + binary identical |
| 8 | 10.8 Comment khảo cổ chuẩn hoá + docs drift (AGENTS/matrix) | toàn repo | SIMPLIFY | Rất thấp | grep đếm lại ≈ còn đúng các pin nguồn |
| 9 | 10.9 Wire codec allocation (pre-size encode, lexer preallocate) | wire, frontend/lexer | perf | Thấp | bench alloc trước/sau; bytes identical |

Mọi increment: `go test ./compiler/... -count=1` + vet + parity liên quan +
binary 6 project khi chạm ngữ nghĩa; ghi số LOC trước/sau trong commit.

## Kết quả thực thi 10.1 (2026-12-29)

Đã xoá 15 hàm unreachable, deadcode 68 → 53, binary byte-identical
(LethalRun kiểm chứng SHA-256): alloc `SeedEff`/`Reserve`/`IsReserved`/
`FamilyID`/`DerivedByID` (+field `byID` và test của nó), contract
`Bag.Warning` + `KeyedTable.Lookup`, backend `BundleDigest`/
`SortSourceFiles`/`Name`/`Version`, toolchain `NewGeneration`/
`LoadEditorFingerprint`, assembly `containsString`/`SourceKeyFromDisplay`
(+test nghịch đảo của nó).

Giữ lại có chủ ý sau đối chiếu tham chiếu (khác nhãn DELETE ban đầu):
`alloc.Exceeded` (tín hiệu fail-closed được sema/alloc test pin),
`contract.Bag.Sorted`+`compareDiagnostics` (parity test dùng để so
diagnostic tất định), `Bag.Warningf` (contract test pin dedupe warning),
`KeyedTable.Keys` (lower/emit/sema HeaderKinds dùng), toolchain
`GraphRegistrationID`/`GraphFieldID`/`EnumMemberValue` (toolchain test pin
parse snapshot; Phase 11 có thể cần registration IDs), các `All*`
enumeration ở dialect/ir (test pin vocabulary + archguard exhaustiveness).
Nhóm sema ~22 hàm unreachable để dành 10.6 rà soát theo từng symbol đối
chiếu test nội bộ sema.

## Kết quả thực thi tour T5 sema (2026-12-29)

Toàn bộ test suite của sema chuyển sang white-box (`package sema`): 18 file
`package sema_test` đổi package + strip prefix `sema.` (~295 refs), gộp
namespace với 3 file đã white-box từ trước. Va chạm tên duy nhất tìm thấy
trước khi chuyển là `enumMember` (helper test vs method của checker — Go
cho phép cùng tồn tại, compiler xác nhận). Sau chuyển đổi, thu hẹp export
theo danh sách đã đối chiếu zero-ref-production-ngoài-sema: 13 funcs +
1 type hạ xuống unexported (`isKnownType`, `nilCastDefault`, `castable`,
`indexWriteOK`, `needsTempCapture`, `vectorAxisWriteOK`,
`requiredElementEnums`, `resolveElementEnumValues`, `elementEnumItem`,
`resolveGraphProjection`, `newDefaultGuard`/`defaultGuard`,
`OutputBuffer.isPending/isDeclared`). Exported funcs của sema: 152 → 139
(đếm bằng git grep cùng một phương pháp trước/sau). Archguard ratchet entry
`sema.DefaultGuard` → `sema.defaultGuard` theo tên mới.

Hoãn trong trạm này (đã ghi nhận từ 10.6): mổ `Registry` god-struct thành
các index con — thay đổi này chạm mọi constructor/caller trong sema với
giá trị cấu trúc thấp hơn rủi ro phá vỡ thứ tự index; đánh giá lại khi
tour sema quay lại lần hai, không gộp vào đợt chuyển đổi cơ học này.

## Kết quả thực thi tour T11 parity mức C (2026-12-29)

Decode-once: `decodedBundle` mới (decode.go) decode mỗi blob đúng một lần
cho mỗi phía — assemblies (.fccb), inventory graphs và manifest
(`assembly.ScriptManifest`, xoá `manifestDoc`/`manifestRow` trùng lặp thứ
hai sau validate) — và được dùng chung bởi binder, ba witness pass,
inventory pairing và canonical rendering thay vì mỗi pass tự decode lại.
BindingsOf giữ nguyên API công khai bằng wrapper trên `bindingsOf(db,…)`;
thứ tự duyệt (tên file đã sort) giữ nguyên từng pass. Typed diffs:
`Report.Diffs []Diff{Kind, File, Detail}` với năm `DiffKind` (assembly,
graph, manifest, missing-stock, missing-candidate) thay cho năm field
`[]string` song song; accessors `MissingStock()`/`AssemblyDiffs()`/… trả
đúng chuỗi cũ (sorted, "file: detail") để studiowrap và census test không
đổi hành vi; `Equal`/`TotalDiff` giữ nguyên logic trên `len(Diffs)`.
DAG thêm cạnh `parity -> assembly` kèm lý do trong archguard.

## Kết quả thực thi 10.6 (2026-12-29)

Phần thiết kế: `assignable` (143 dòng if-chain tuần tự) thành **ordered rule
table** `assignableRules` (15 rows có ID, dùng chung `contract.Row` +
`RunOrdered`): same-type → mirror-alias → object-root → number-union →
bare-entity → entity-view → string-any → alias-want → alias-actual →
func-signature (row quyết định cả khi false) → enum-carrier → strict-id-pair
→ nominal-chain → enum-element (fall-through khi false) →
collection-recurse. Thứ tự và seen-guard mutations giữ nguyên từng row
(guard nằm trong row sở hữu nó); bảng khởi tạo trong `init()` để phá vòng
khởi tạo đệ quy (var initializer tham chiếu `assignable` là initialization
cycle), đúng tiền lệ init-populated tables trong dialect/wire. Archguard:
allowlist entry của assign_core chuyển từ `assignable` sang `init` kèm lý
do (các so sánh carrier giờ nằm trong bảng rows).

`operator_matrix.go` không cần đụng: nó vốn đã là ordered rows mẫu mực
(`vectorBinaryTry` chỉ là thân của row `op-vector-abi`).

Xoá đúng một hàm zero-ref thật: `Registry.HasAllocator`. **Giữ lại** sau đối
chiếu tham chiếu (khác nhãn DELETE ban đầu): `PlatformGate.OK` (platform_test
dùng qua receiver), toàn bộ nhóm helper mà black-box test của sema pin
(`IsKnownType`, `Castable`, `IndexWriteOK`, `NeedsTempCapture`,
`NilCastDefault`, `VectorAxisWriteOK`, `RequiredElementEnums`,
`ResolveElementEnumValues`, `ElementEnumItem`, `ResolveGraphProjection`,
`NewDefaultGuard` trio, `OutputBuffer.IsPending/IsDeclared`) và các
`String()` methods. Lý do hoãn thu hẹp export: helpers dùng chung
(`resolveOK`/`namedType` định nghĩa ở type_test.go, dùng bởi ~10 test file
kể cả các file behavior-level như check/derived/call) khiến việc chuyển
white-box phải làm toàn bộ suite một lần — việc này thuộc trạm sema của
tour, không thuộc đợt dọn dễ-trước của backlog hiện tại.

## Kết quả thực thi 10.5 (2026-12-29)

`session.Compile` (175 dòng) tách thành `pipeline` struct với năm stage
method (`setup`/`front`/`emit`/`assemble`/`validateMode`/`finish`) — mỗi
method chứa nguyên văn đoạn thân cũ của nó, abort vẫn giữ nguyên tên stage,
`Compile` chỉ còn vòng chạy stage. Field của pipeline đúng bằng các giá trị
đi qua ranh giới stage (builtin/reg/al/res/irFiles/roles/graphRes/asms/
tables/bundle/out); logic trong từng stage không đổi một dòng ngữ nghĩa
nào (chuyển đổi cơ học có assert từng pattern). Điểm đọc được ngay: toàn
bộ pipeline là danh sách stage (setup → front → emit → assemble →
validateMode → finish), rẽ nhánh early-exit thống nhất qua `*Result`.

`modes.go`: JSON sidecar (keepname debug export) được đặt tên miền giá trị:
`sidecarDoc`/`sidecarValue` với hợp đồng "mọi lá đều JSON-native theo cấu
trúc trong valueJSON"; bản thân thuật toán giữ nguyên vì keys là schema
field names động theo từng message kind — struct typed cố định sẽ tệ hơn.
Bytes JSON không đổi (map marshal sorted-key như cũ).

Kiểm chứng: full suite 6 project xanh; binary LethalRun + DigAPet
byte-identical với bản trước 10.5.

## Kết quả thực thi 10.4 (2026-12-29) — mức B

`parity.go` (1.118 dòng) tách thành `binder.go` (BindingsOf + binder),
`witness.go` (event/receiver/derived-return/generic witness binders),
`canonical.go` (canonical rendering + path/manifest canonicalization),
`compare.go` (Report/Equal/UnknownFields/Compare) — thuần cơ học theo
khai báo, test hiện có xanh nguyên. Phần thiết kế mới: **path-fold thành
ordered rule table** `pathFoldRules` trong canonical.go — ba rule có ID
(`canon.path.position`, `canon.path.blob-varvalue`, `canon.path.blob-graph-id`)
mỗi rule mang `why` tại chỗ, `canonicalPathString` là vòng lặp match-first;
`TestCanonicalPathFoldRules` pin từng rule ID + fallback. Equivalence
relation của cổng parity giờ đọc được trong một bảng duy nhất thay vì suy
ra từ các nhánh switch rải rác. `foldBase64Path` dùng chung cho rule
blob-varvalue và `canonicalManifest.pathOf` (trước đây trùng logic inline).

`decodeBlob` trùng lặp ở validate và parity gộp về một chủ sở hữu:
`wire.DecodeBlob` trong wire/msg.go; cả hai bản cục bộ bị xoá.

Hoãn sang trạm parity trong tour (mức C, đã lưu engram): decode-once một
lượt qua các witness pass + `Report` typed diffs thay `[]string` (đụng
API studiowrap/test — làm khi tour tới parity).

## Kết quả thực thi 10.3 (2026-12-29)

`Validate` (229 dòng) tách thành orchestrator ~50 dòng + ba pha có tên:
`inventoryGraphs` (decode song song + unreferenced), `checkScriptDepend`,
`checkAllGraphs` — thứ tự diagnostic giữ nguyên từng pha. Trong
`checkGraph`, hai lượt `walkCallers` toàn cây (signature types + cross-graph
links) gộp thành **một lượt duyệt** với hai method `checkCallerSignature`/
`checkGraphLink` trích riêng; tập diagnostic không đổi, chỉ thứ tự trong
một graph xen kẽ theo walk order thay vì gom theo nhóm kiểm tra (mutation
tests không pin thứ tự). `walkFuncTree` hoist `GetMessages(Params)` (trước
đây gọi hai lần mỗi node).

Đo thật: LethalRun median 610→605ms, PVZ ~1.88s cả trước/sau — **không có
thay đổi tốc độ đo được** ở quy mô hiện tại (validate còn bị chi phối bởi
loadAssemblies/decode và các lượt đi bộ cấu trúc). Giá trị của 10.3 là cấu
trúc đọc được và một lượt duyệt toàn cây ít hơn; không khẳng định perf.

## Kết quả thực thi 10.2 (2026-12-29)

Chủ dự án chốt **giữ** `source.Snapshot` — và nối nó vào đường nạp thật thay
vì giữ dạng chết: `backend.LoadInputs` giờ thu thập path (.fcg/.fcc) rồi đọc
một lần qua `source.ReadSnapshot` (single-read owner), `PreparedInputs` mang
theo `Snapshot`, `Backend.Compile` lấy file từ snapshot khi có (fallback
`Files` cho input dựng tay ở test). Phần thừa của API cũ bị cắt: `Len`/
`File`/`ByPath`/`Digest` (0 caller production) cùng `byPath` index và phép
tính digest trùng lặp trong `ReadSnapshot` — set-digest vẫn thuộc
`source.DigestFiles` như cũ nên BundleIdentity và L3 key không đổi một byte
nào. Deadcode sau 10.2: 47 unreachable (cụm Snapshot biến mất hoàn toàn khỏi
danh sách). Test của source được viết lại theo bề mặt còn lại
(ReadSnapshot/Files/NormalizePath + DigestFiles).
