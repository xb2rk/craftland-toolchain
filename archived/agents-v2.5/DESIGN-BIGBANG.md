# Design — Big-bang rewrite compiler-v3 (ngắn gọn, đóng băng 2026-12-28)

Quyết định: **audit sâu trước (đã làm, xem `INVENTORY-V1-V25.md`), rồi big-bang
rewrite** trong module mới `compiler-v3/`, **V1 làm gốc ngữ nghĩa**, V2 làm gốc
tổ chức (descriptor + tách emit + parity). `compiler-v2.5/` đóng băng làm
fallback cho tới khi v3 qua cổng parity cuối; không phát triển tiếp trên v2.5.

## 1. Vì sao big-bang (bằng chứng, không phải cảm tính)

- `emit.go` phình 509 → **2.699 dòng** trong một đợt census-driven; ~569 dòng
  `if`/`case`/`switch`; một câu hỏi resolve bị trả lời ở 3 nơi (sema, lower,
  emit) bằng 3 cơ chế. Mỗi đợt census lại thêm một nhánh, không nhánh nào bị
  xoá — đây là cơ chế sinh nợ, không phải lỗi cá nhân.
- Seam P6 (Increment 4 trong inventory cũ) chưa bao giờ được đóng băng:
  `ir` import `frontend/ast`, hai kiểu `SymbolID`, sema tự parse file.
  Mọi lớp phía trên vì thế trả giá bằng fallback theo chuỗi.
- Kết luận: sửa increment trên nền này vẫn rẻ hơn viết lại *nếu* chỉ thiếu
  vài fact; nhưng phần thiếu đã là toàn bộ lớp resolve. Viết lại lớp đó một
  lần cho đúng hợp đồng rẻ hơn vá nó lần thứ mười.

## 2. Nguyên tắc (bất biến, không thương lượng)

1. **Một lần resolve, một lần encode.** Mọi tên trong source được sema
   resolve thành closed `Ref` union (§4). Emit không bao giờ tra tên chuỗi
   để quyết định ngữ nghĩa; nó chỉ encode kind + payload đã chốt.
2. **Single-source cho mọi tri thức về ngôn ngữ.** Builtin/type/carrier/opcode/
   field đều nằm trong `dialect.Descriptor` (§5). Ra ngoài `dialect`, không
   một chỗ nào được so sánh tên type bằng chuỗi (`"BigFloat"`, `"int64"`…)
   hay chứa magic number wire.
3. **Không vá theo census.** Thứ tự công việc đến từ inventory đóng băng này.
   Project thật chỉ là cổng nghiệm thu. Bucket mới xuất hiện → thêm hàng vào
   inventory (kèm nguồn V1/stock) trước, mới đụng code.
4. **Core thuần, seam từ đầu.** `frontend/sema/ir/lower/emit/assembly/validate`
   không IO, không goroutine, không đọc đĩa lần hai. Mọi IO/cache/daemon nằm
   ở `session` + `toolchain` (§7).
5. **Parity là định nghĩa của "xong".** Không claim hạng mục nào xong bằng
   đếm diag. Cổng là field-diff canonical (§8).
6. **Chống bloat bằng luật + cơ chế, không bằng kỷ luật nhớ.** Grammar-closed
   dùng enum + exhaustive fixture; semantics-open (carrier/ABI/operator) dùng
   hàng dữ liệu descriptor, cấm enum+switch; cấm god-struct payload (payload
   sealed theo kind); field-count của struct lõi nằm dưới ratchet của
   archguard (thêm field là phải sửa inventory có chủ đích); không default
   âm thầm cho vocabulary mở. Chi tiết và bằng chứng đo: `INVENTORY-V1-V25.md` §8.

## 3. Kiến trúc đích

```text
compiler-v3/
  cmd/fccompile/
  internal/
    contract/   Span, Diagnostic(+Sort), Digest — port từ v2.5 (sạch)
    dialect/    Descriptor{opcodes, carriers, Features, Floor, Pins}
                Lookup + ValidatePins (fail-closed) — học V2 pins.go
                (wire layout thuộc wire.Schemas — xem §5)
    source/     single-read Snapshot immutable (deep-copy Bytes)
    toolchain/  Mirror + EditorSnapshot + BlobID — port từ TP-A
    frontend/   lexer/parser/ast — REUSE nguyên từ v2.5 (phần lành nhất)
    sema/       registry + checker → closed Ref union (§4)
    ir/         typed IR, enum tự chứa (không import ast), dùng chung SymbolID typed
    lower/      mỏng: chép Ref/facts vào IR, không resolve lại
    alloc/      deterministic keyed IDs — port từ TP-D (đã sạch, có test)
    emit/       graph.go stmt.go value.go call.go control.go operators.go literal.go
    assembly/   .fccb messages + manifest + files (bundle, fail-closed trước khi ghi)
    validate/   schema invariants + link/row consistency
    parity/     test-only canonical comparator (port thiết kế V2)
    session/    orchestrate: parse 1 lần → sema → lower → alloc → emit → validate → assembly
```

Luồng dữ liệu một chiều: `Snapshot → AST → sema(Ref) → IR → wire.Msg → bytes`.
`Generation` (toolchain data) đi song song vào sema/emit qua tham số typed;
không package nào tự đọc file trong lõi.

## 4. Closed Ref union — hợp đồng trung tâm

Mọi lần sema `checkExpr`/`checkMember`/`checkCall`/`checkIdent` thành công
đều ghi **đúng một** `Ref` cho node đó. Emit switch trên `Ref.Kind` là
exhaustive (compiler ép: thêm kind mới là compile error ở mọi switch).

```go
type RefKind uint8
const (
    RefLocalSlot RefKind = iota
    RefSelfField          // graph field của chính graph đang biên dịch (pos)
    RefGraphField         // module đích + field pos
    RefPropertyRead       // prop ID + host-l-shape (postfix | variable)
    RefPropertyValue      // prop ID dạng boxed value
    RefTupleField         // slot index
    RefVectorAxis         // getter/setter opcode đã chốt
    RefEnumValue          // literal đã decode (text/kind/boxed)
    RefEventValue         // event ID
    RefGraphRef           // module canonical
    RefFuncValue          // module + funcpoint slot + receiver Ref?
    RefCall               // CallInfo (xem dưới)
)

type CallInfo struct {
    OpcodeKind  // builtin | local | graph | indirect (start là biến thể)
    APIID       uint64 // builtin: từ mirror (module,name) đã resolve
    Module      string // local/graph: module đích
    DeclSpan    contract.Span
    Result      ir.TypeRef // nil = void; object ⇒ vắng f9
    Mode        // plain | start | wait
}
```

Payload đính kèm theo kind trong struct `Ref` nhỏ (không phình như `Expr`
hiện tại với ~20 con trỏ): `Slot int`, `Module string`, `Pos string`,
`ID uint64 + IDFromAllocator bool`, `Enum RefEnum`, `Call *CallInfo`.
Form chưa resolve được ⇒ `sema.unsupported_ref` với span ngay tại sema;
census khi đó đo **coverage của sema tại một chỗ**, không còn là
`emit.unsupported` rải rác.

Hệ quả trực tiếp: các fallback trong emit của v2.5 (`graphFieldTarget`,
`propertyTarget`, `qualifiedStaticValue`, `propertyID`/event quét bảng,
`funcPointMemberValue` theo tên) **không tồn tại** ở v3 — chúng là việc của
sema, và emit chỉ còn ~10 case encode.

## 5. Single-source: builtin / type / carrier / opcode

Hiện trạng ba từ vựng cùng tồn tại (gốc của cảm giác "lẻ tẻ"): `dialect.BuiltinType`
(pins), `sema.CarrierKind` (`typemodel.go`), và tên chuỗi rải khắp nơi
(`tn == "BigFloat"` trong emit, `isScalarCarrierName`, `typeNameOf` switch…).
Thiết kế mới: **một bảng duy nhất** trong descriptor, học đúng bài học D-050
của V1 (một `carrierDescriptor` sở hữu mọi fact của carrier):

```go
type CarrierSpec struct {
    Name        string // "int", "BigFloat", ...
    ScalarKind  ScalarKind
    WirePin     uint64
    PinRequired bool
    ZeroLiteral string
    Numeric     bool
    BoxedInt64  bool
    RuntimeCast bool
    // encode/zero/decode là hàm gắn với spec (đăng ký một lần)
}
```

- `dialect.Lookup` là cửa ngõ duy nhất cho carrier/opcode: `CarrierByName`,
  `OpcodeByName`. Ngoài `dialect`, code dùng `CarrierID`/`OpcodeID` typed.
  **Quyền sở hữu schema (chốt ở increment 3):** field layout của wire thuộc
  `wire.Schemas` là duy nhất; descriptor không chứa bảng schema thứ hai
  (bản v2.5 có `Descriptor.Schemas` trùng lặp và chết vì không ai nạp).
  Descriptor sở hữu opcode/carrier/features/pins và tham chiếu schema bằng tên.
- `ValidatePins` chạy lúc load toolchain: pin lệch khỏi OB56 ⇒ fail-closed,
  không lặng lẽ đánh số lại wire (mẫu V2 `emit/pins.go`, V1
  `ValidateBuiltinScalars`).
- `ir.TypeRef` mang `Carrier CarrierID` + `Origin Kind` (đã có ở TP-C) —
  mọi quyết định storage/zero/encode đọc từ spec qua ID, không đọc tên.

## 6. Emit tách theo trách nhiệm (học V2, không học sema của V2)

Mỗi file một việc, giống cấu trúc V2 đã kiểm chứng:

| File | Việc |
|---|---|
| `graph.go` | Graph/VarDef/FuncDef/Rule shape |
| `stmt.go` | dispatch statement, DefLocalVar, assign/compound/inc-dec |
| `call.go` | `RefCall` → caller (4 opcode-kind × start) |
| `control.go` | if/while/for/for-range/break/continue/CodeBlock + slot restore |
| `value.go` | Ref → VarValue (local/field/property/index/literal/composite) |
| `operators.go` | compare/arithmetic/bitwise/not/concat/vector binary (bảng selector) |
| `literal.go` | literal text → VarValue qua carrier spec (`strconv`, hết parser tự viết — đóng P0-4) |

Mỗi lowerer nhận `Ref`/`ir` node thuần + `Lookup` + `Allocator`. Không file
nào chứa cả graph envelope lẫn literal parsing như `emit.go` hiện tại.

## 7. Mở rộng: cache/blob, incremental, hot-reload/daemon

Thiết kế để các tính năng này là **thêm package mới ở seam có sẵn**, không
sửa lõi:

- **Cache/blob**: `session.Store` (đã có seam từ v2.5) + khóa cache suy từ
  dữ liệu xác định: `(Generation.Digest, source digest, allocator seed)`.
  Allocator keyed-hash (TP-D) làm ID ổn định không phụ thuộc thứ tự →
  cache per-graph có ý nghĩa thật (bài học L2 của V1). Blob là output của
  `assembly` thuần (bytes-in/bytes-out), nên cache nằm hoàn toàn ở session.
- **Incremental**: đơn vị là một graph; dependency của graph = tập module
  import + tập symbol nó dùng — suy trực tiếp từ Ref trong sema (đã là
  dữ liệu typed). Session tính closure → chỉ biên dịch lại graph đổi +
  graph phụ thuộc đổi. Không cần sửa sema/emit.
- **Hot-reload/daemon**: `session` giữ `Generation` + `Index` + program;
  nhận snapshot mới → rebuild Index (phần rẻ, đo được) → chỉ emit lại
  graph đổi (đã cache ở Store). Compiler chạy như thư viện thuần nên daemon
  chỉ là vòng lặp mỏng quanh session.
- Ràng buộc cứng từ ngày đầu: core không IO/goroutine/global mutable
  (archguard giữ), `Generation`/`Index` bất biến sau khi build — đây là
  điều kiện để cache/parallel/daemon an toàn, và nó rẻ khi thiết kế từ đầu,
  rất đắt khi thêm sau.

## 8. Parity & benchmark policy

- **Định nghĩa xanh**: field-diff canonical giữa stock decode và v2.5/v3
  `wire.Msg`: decode theo schema, sort collection không thứ tự, relabel ID
  theo từng ID-space (alpha-renaming, thiết kế của V2 `parity`). Số diag = 0
  chỉ là điều kiện cần, không bao giờ đủ.
- **Không chạy đủ 6 project mỗi increment.** Chính sách:
  - Mỗi increment: unit fixtures + field-diff nhỏ + smoke project nhỏ nhất
    (LethalRun) — phút, không phải chục phút.
  - Cuối mỗi phase (sema xong / emit xong / bundle xong): census đủ 6.
  - Benchmark hiệu năng (`go test -bench`) chỉ khi chạm hot path, kèm
    ngân sách thời gian cho census (phát hiện hồi quy kiểu 528s phải fail
    được bằng test, không bằng cảm giác).
- Bài học 528s: hồi quy bậc hai trong `Symbols()` sort lại mỗi lần gọi.
  Ở v3: mọi lookup theo chỉ mục dựng một lần ở `buildIndexes`; không sort
  trong hot path (ghi vào archguard/guideline).

## 9. Thứ tự increment (mỗi bước có cổng riêng, revert được)

0. Checkpoint v2.5 (đã xong: `9bcdaf0` + docs này). Đóng băng v2.5.
1. **Khung + parity harness**: module v3 rỗng, canonical comparator, định
   nghĩa fixture/expected; cổng: comparator phân biệt được fixture đúng/sai.
2. **Frontend reuse**: chép lexer/parser/ast của v2.5, chạy nguyên bộ test
   corpus của nó trong cây mới; cổng: test xanh không sửa.
3. **toolchain/dialect/wire/alloc** (+ các mục gộp đã thống nhất): port
   TP-A/TP-D; descriptor được nạp thật (`OB56Descriptor()`, `ValidatePins`
   fail-closed — nil descriptor bị từ chối, không còn đường chết như v2.5);
   wire là chủ duy nhất của schema layout; archguard kiểu AST (khóa DAG +
   parity test-only + ratchet số field); fuzz cho wire decode/round-trip;
   cổng: pin drift bị từ chối bằng test, fuzz không panic, archguard xanh
   trên DAG hiện có (alloc không phụ thuộc sema — việc phân bổ theo Index
   là adapter ở increment 4, ở phía sema).
4. **Sema + Ref union**: registry + checker; chốt drift D-1..D-13 bằng
   fixture accept/reject từng rule; cổng: corpus diag-gate 6 project
   (số diag của sema, không phải emit) + không còn `unsupported_ref` ngoài danh sách đã biết.
   **Đã xong** (v3): port sema từ v2.5; D-1 (out-var trùng/redeclare theo
   scope hiện tại của V1), D-2 (call mode start/wait/async — event rule
   bind async=true), D-3 (unary `-`/`+` loại int64; `!` giữ chặt bool/int
   chờ stock probe), D-4 (iterator luôn int, thiếu step cần literal bound),
   D-5 (tuple cast chỉ từ object/List&lt;object&gt;), D-7 (bỏ ambient graph
   fallback), D-8, D-9 (CtorFamily provenance), D-10 (reverse nominal chỉ
   cho literal), D-12, D-13 đều đã chốt bằng fixture + cổng 6 project 0 diag.
   Ngoại lệ còn ghi nhận: D-6 (ambiguity editor/mirror vẫn chọn ứng viên
   đầu theo thứ tự xác định — giữ nguyên hành vi v2.5, chờ stock evidence),
   D-11 (editor enum nhận nil — giữ nguyên). Ref union: mọi node
   Ident/Member/Call/EntityRef đã qua checker đều có Ref; độ phủ 6 project
   = 0 missing (~452k refs).
5. **IR/lower mỏng**: enum tự chứa, SymbolID chung, lower chỉ chép Ref;
   cổng: IR không chứa quyết định resolve (kiểm bằng grep/agent review).
   **Đã xong** (v3): package `ir` (TypeRef chép nguyên TypeInfo gồm alias
   alternatives; Expr/Stmt payload sealed theo kind; Ref mang nguyên văn)
   + `dialect.CarrierSpec()` làm seam thuộc tính carrier (zero/encode để
   inc6) + `lower.LowerProject` chép AST/Refs/ExprTypes, tự cấp slot local.
   SymbolID giữ định nghĩa duy nhất trong sema (IR tham chiếu, không dời
   sang contract). Cổng: archguard cấm lower gọi ResolveType/ResolveCallable;
   corpus lower 6 project 0 diag.
6. **Emit tách file**: graph/stmt/value/call/control/operators/literal;
   cổng: field-diff fixtures + LethalRun parity.
   **Đã xong** (v3): package `emit` tách theo trách nhiệm
   (graph/stmt/expr/call/operators/literal/types/member_assign), opcode
   tra descriptor Lookup, carrier qua `CarrierSpec`, bảng operator +
   vector/collection ABI là dữ liệu trong dialect, một đường encode
   literal qua `strconv`, `sema.Allocate` adapter nối alloc với Index.
   Cổng parity: **115/115 graph LethalRun bằng stock canonical**
   (env-gated `TestEmitParityStock` chạy `fccompile` thật; chuẩn hoá
   Graph.ID/base64 staging path). Emit corpus 6 project 0 unsupported
   (1 ngoại lệ BigFloat mantissa overflow khớp V1). Toàn bộ quy tắc
   stock đã học nằm trong engram `architecture/compiler-v3-parity-rules`.
   **Audit cleanup đợt 3 (sau inc6, đã xong):** Phase 0–2 sửa drift + SSoT
   (`dialect.CallerName` một nguồn cho mọi caller-name literal,
   `ThisEntityOwner`/`GlobalEntityOwner`, `wire.BoxedInt64Value`,
   `testkit.MirrorPin`); Phase 3 khóa identity — slot invariant giữa
   lower/emit qua `declareChecked` (lower cấp `$modify` capture slot đúng
   thứ tự V1 `bindIndexedUpdate`), allocation event/type/prop theo
   identity (`TypeIDFor`/`PropIDFor`/`EventIDFor`, header event cấp trước,
   listener map về ID đã khai báo, listener-only dùng chung một ID theo
   tên), emit bỏ fallback tra tên, lookup index dựng một lần trong builder;
   Phase 4 tách `check_call.go` theo trách nhiệm
   (`check_binary.go`/`member_types.go`/`check_lit.go`). Cổng cuối:
   `go vet` + full test xanh; emit corpus 6/6 project 0 diag; parity
   **LethalRun 115/115 và plantsvspet 117/117** canonical-equal với stock.
7. **Assembly/manifest/validate/session bundle**: cổng: vật hoá được bộ
   file như stock (tên blob, manifest rows) trên fixture + LethalRun.
8. **Đóng cổng toàn cục**: census 6 project + parity report từng project;
   chỉ khi cả 6 qua mới bỏ đóng băng v2.5.

## 10. Phi-mục tiêu

- Không port cơ chế simulation/coupling của V2 (chỉ port tổ chức + comparator).
- Không tối ưu hiệu năng trước khi đúng (parity trước, benchmark sau ở hot path đã đo).
- Không giữ tương thích API cũ của v2.5 (`Emit(prog, gen)`…): người dùng duy
  nhất là `session` của chính nó.
- Không thêm tính năng ngôn ngữ ngoài GRAMMAR/V1 evidence; mọi rule mới cần
  nguồn + fixture trước khi code.

## 11. Rủi ro lớn nhất và cách giảm

- **Mất tiến độ corpus-green của v2.5 (3 project 0 diag về số lượng)**:
  giảm bằng module song song + cổng parity từng package; v2.5 đóng băng
  không mất đi.
- **Sema là phần khó, không tránh được**: giảm bằng việc chốt D-1..D-13 thành
  fixture ngay ở increment 4, không để thành kiến thức ngầm trong code.
- **V2 comparator có giới hạn đã biết** (alpha-renaming mù với permutation
  trong packed list): chấp nhận có ghi nhận, bổ sung bằng ID-binding qua
  allocator khi cần (cả hai compiler đều dùng cùng allocator semantics thì
  so sánh trực tiếp được).

## 12. Quyết định đã chốt trong tài liệu này (người duyệt sửa tại đây)

- Module mới `compiler-v3/` song song; v2.5 đóng băng sau checkpoint.
- Ref union ở sema là hợp đồng duy nhất sema→emit.
- Descriptor là SSoT duy nhất cho builtin/carrier/opcode; `ValidatePins` fail-closed.
- Wire layout thuộc `wire.Schemas` duy nhất; descriptor không chứa bảng schema.
- Archguard kiểu AST (DAG + parity test-only + field ratchet) là cơ chế bắt buộc, không phải quy ước nhớ.
- Parity (field-diff canonical) là cổng nghiệm thu; census 6 project chỉ ở cổng phase.
- Cache/incremental/hot-reload là package mới ở seam `session`, không sửa lõi.

## 13. Học từ V2 — adopt / adapt / reject (audit 2026-12-28)

V2 (`archived/compiler-v2/`) là một compiler hoàn chỉnh về tổ chức nhưng
không đạt corpus parity — nửa đường cụt nằm ở `sema`/`bind`, không nằm ở
`emit`/`parity`/`dialect`. Phân loại:

**Adopt nguyên vẹn (đã kiểm chứng bằng code + test của V2):**
- `parity` canonical comparator: decode theo schema, sort collection
  không thứ tự, alpha-renaming theo ID-space; test-only, production không
  import (khóa bằng archguard DAG). Đây là cổng TP-G của v3.
- Bộ test accept/reject kiểu stock-matrix: fixture cô lập + `matrix.jsonl`
  pin (exit, codes `Error_*`, spans, fileCount, manifestPaths, normSha)
  do script sinh từ nguồn GRAMMAR, chạy **chỉ stock** để sinh kỳ vọng.
  Ở v3: mỗi rule tranh chấp (D-1..D-13) có một seed fixture; matrix là
  cổng accept/reject, field-diff là cổng shape.
- Emit tách file theo trách nhiệm (`caller/control/graph/operators/
  values/manifest/dependency`) và mọi opcode/field qua `dialect.Lookup`.
- `pins.go` `ValidatePins` fail-closed khi descriptor drift.
- `diag`: diagnostic typed có mã đăng ký; không nơi nào parse ngược
  message text. (v3: một `Collector` duy nhất có `Sort`.)
- Archguard khóa DAG bằng `go/ast` (không phải tìm chuỗi): thêm edge là
  phải sửa bảng kèm lý do. Đây là cơ chế bắt buộc Ref union không bị
  rò rỉ ngược thành fallback ở emit.

**Adapt (lấy hình, sửa nội dung):**
- `policy` (ID allocation + ABI distinctions tập trung một chỗ, có locking
  test): ở v3 gộp vào `dialect` + `alloc`; giữ nguyên tắc "mọi magic
  number/ABI distinction có một nhà duy nhất, có test khóa giá trị".
- `blobstore` (IO boundary duy nhất cho cache/log: quota + eviction,
  publish nguyên tử, try-lock): nhận làm seam cache ở phase sau; không
  xây ngay, nhưng session phải chừa đường (mọi ghi đĩa đi qua một interface).
- Emit test kiểu `emitOne(src) -> bytes` + assert shape trên wire bytes:
  giữ phong cách này cho fixture emit của v3 (thay cho assert từng field
  lẻ tẻ), nhưng so sánh bằng canonical comparator thay vì byte equality
  (stock ID không xác định theo lần chạy — limitation V2 tự ghi nhận).
- `session` trả `Bundle` xác định kèm identity/proof: ở v3 rút gọn thành
  `Files map[string][]byte + Manifest` thuần dữ liệu.

**Reject:**
- Cách tiếp cận bind/sema simulation của V2 (đầy đủ hình thức, không đạt
  parity trên project thật) — v3 dùng sema của V1 làm gốc, không port.
- Fixture ngoài Git (`$HOME/AppData/Local/Temp/opencode/stock-fixtures`)
  và đường dẫn xuyên module (`../../compiler/testdata/...`): fixture của
  v3 nằm trong repo, sinh bằng script, có sha pin.
- `testdata` gần như rỗng trong V2 (4 file) trong khi harness thật nằm ở
  `lab/` ngoài module: v3 giữ fixture trong module của nó.
- Tách `ast`/`parser`/`grammar` thành ba package riêng như V2 gây thêm
  biên không cần thiết; v3 giữ `frontend/{lexer,parser,ast}` như v2.5
  (đã chứng minh chạy được), chỉ khóa DAG bằng archguard.
