# Audit toàn cục 2026-12-29 — chỗ nào hand-written lẻ, chỗ nào đã có luật chung

> **SUPERSEDED (2026-12-29, Inc10):** snapshot tại Inc0 (`d7a11e4`) cộng
> Addendum sau Inc7. Các finding đã được xử lý qua Inc1–Inc10 — trạng thái
> hiện tại xem các mục DONE trong `docs/ROADMAP.md` Phase 8R và
> `docs/PHASE8-CENSUS.md`. File này giữ làm bằng chứng lịch sử, không còn
> là bản đồ việc-open.

Phạm vi: toàn bộ `compiler/` sau khi đóng Phase 8R Increment 0 (commit `d7a11e4`).
Mục đích: trả lời "ngoài đống đã lên roadmap, còn chỗ nào phải big-bang/băm file thật sự
không" bằng bằng chứng file:line, không bằng cảm giác. Kết quả map trực tiếp vào
các increment của Phase 8R trong `docs/ROADMAP.md`.

## 1. Một literal bị parse 3–4 lần bằng 4 parser khác nhau (increment 4)

Lexer chỉ quét text (`frontend/lexer`), AST giữ `LiteralPayload{Text}` dạng text thuần.
Sau đó mỗi stage tự parse lại bằng luật hơi khác nhau:

- `sema/cast.go:419` `parseIntegerLiteral` — ParseInt base-0 rồi base-10 (comment ghi rõ
  "mirrors V1 syntax.ParseIntegerLiteral": logic của V1 được chép sang tay lần hai).
- `sema/control.go:71` ParseInt base-10 cho for-step.
- `sema/elementenums.go:51` ParseInt base-0 sau khi strip `_`.
- `emit/literal.go` `parseIntLiteral` (base-0, :137), `parseFloatLiteral` (:143),
  `unquoteString` (:147), `decodeRuneLiteral` (:160), `parseColorLiteral` (:173).
- `emit/value.go:328` `literalNumber` parse lại lần nữa cho numeric path.
- `wire/varvalue.go` `VarValueBigFloat` tự viết decimal parser riêng (:120, vừa được
  sửa ở Increment 0 để làm tròn 18 số — bản thân việc phải viết tay decimal rounding
  chính là triệu chứng).

Cùng một chữ `"0123"` hay `"1_000"` có thể cho kết quả khác nhau tùy stage vì mỗi nơi
chọn base/strip khác nhau. Generic fix duy nhất đúng: **parse một lần ở frontend** thành
typed `LiteralValue` (int64/float64/string/bool/rune/color + decimal parts cho BigFloat),
các stage sau chỉ tiêu thụ. Đây là increment 4 trong roadmap mới — xếp **trước** carrier
behavior (increment 5) vì các bảng hành vi cần typed input.

## 2. JSON decode: signed/unsigned lẫn lộn theo từng struct, số âm là mìn chờ nổ (increment 7)

- Mirror doc (`toolchain/load.go`): mọi ID là `int64` — đúng, vì stock props có ID âm
  thật (`-174009`… trong BuiltinSymbol.json, đã thấy khi audit wire join).
- Editor snapshot doc (`toolchain/editor_snapshot.go:286,289`): `Components[].ID` và
  `Props[].ID` là **`uint64` trần**, trong khi Enums/Events/APIs trong cùng struct lại
  là `int64`. Nếu một bản rebuild editorGen nào đó cấp component/prop ID âm (cùng thói
  quen cấp ID cục bộ của stock), `json.Unmarshal` fail toàn bộ snapshot — đúng loại lỗi
  "json → số âm không hoạt động" đã gặp ở dạng khác trong phiên.
- Enum item values: mirror giữ dạng text thô (`"3"`, `"-19"`, string có quoting) rồi
  sema re-parse bằng ParseInt (`elementenums.go:51`); editor có `decodeEditorEnumItem`
  tự tay phân biệt string/int từ RawMessage. Hai đường decode cho cùng một khái niệm.
- `toolchain/editor.go` (fingerprint): walker JSON viết tay trên `json.RawMessage`,
  switch theo tên section dạng chuỗi (`"Props"/"Funcs"/"Vars"/"Items"/"Params"/"Members"/"APIs"`,
  :97-107) — thêm một loại section mới là sửa walker tay.

Generic fix: một kiểu ID có dấu duy nhất dùng cho **mọi** trường ID trong cả hai
doc, chỉ đổi sang uint64 hai-bù ở biên wire encode; enum item decode typed ngay tại decode
edge (đúng luật "map[string]any chỉ ở decode edge"); fingerprint sections thành
descriptor table. Đã đưa vào increment 7.

**Quyết định kiểu ID (chốt sau audit):** `dialect.ID` — newtype `int64` duy nhất cho mọi ID
tầng domain, với ba miền giá trị bất biến bằng predicate chứ không bằng ba kiểu riêng:
allocated `(IDFloor, MaxStableID]`, stock bất kỳ `int64` kể cả âm, return sentinel
`RetVoid/RetSub` không phải ID. Presence bằng `Has*` bool ở biên API (idiom sẵn có của
`ir.TypeRef.HasSymbol`), không dùng `0` làm unset toàn cục vì `0` là pin `object` hợp lệ.
2^53−1 là trần của allocator trước biên JS, không phải giới hạn của JSON decode ở Go
(int64 từ decimal text chính xác tới ±2⁶³−1; toolchain hiện không có đường decode qua
float64). Định nghĩa kiểu ở increment 2, chuyển doc JSON ở increment 7 — xem
`docs/ROADMAP.md` mục Phase 8R, quyết định kiểu ID.

## 3. Dispatch theo Kind bị cài lại ở từng stage (increment 3 + 9)

Lower có 13 switch, emit khoảng 30 switch, assembly facts 4 switch theo payload —
cùng một tập enum (`ir` stmt/expr Kind, sema `Ref` payload kinds) được dispatch bằng
tay ở từng stage. Thêm một Kind mới không có chốt chặn máy nào bắt phải thêm handler
ở đủ mọi stage (khác với matrix bijection hiện ép được cho FEATURE-MATRIX rows).
Increment 3 lo decl-kind; increment 9 mới lo toàn bộ stmt/expr/ref dispatch bằng
archguard exhaustiveness trên rule engine của increment 1.

## 4. File god còn lại (increment 8)

| File | LOC | Trộn những gì |
|---|---|---|
| `sema/check.go` | 817 | walker + scope locals + OutputBuffer + CheckResult types + inference hook |
| `sema/assign.go` | 651 | assign matrix + cast-value forms + nominal + entity views |
| `emit` (package) | 3627 / 1 builder | 89 methods trên một `builder`; increment 2/3 sẽ rút ruột phần types/assembly |
| `assembly/dependency.go` | 638 | manifest shapes + index + graphRow |
| `frontend/lexer.go` | 670 | tokenize + scan number/string (điểm nối increment 4) |
| `validate/resolve.go` | ~480 | decode + symbol tables + merge editor/mirror + alias check |

Ngược lại các package này **đã sạch, không cần big-bang**: `ir` (789 LOC, sealed
payloads đúng kỷ luật — chỉ cần thêm trường stamp ở increment 2, là breaking change
có chủ đích), `alloc` (278 LOC; tên space dạng chuỗi là byte-contract với V1, giữ),
`contract`, `source`, `dialect` (facts/one-row-per-carrier đã đúng mẫu D-050; thiếu
hành vi là increment 5 chứ không phải cấu trúc), `wire` (schema table chính là nguồn
duy nhất — việc cần làm là probe gate increment 10 để drift lộ sớm, không phải viết lại).

## 5. Trùng lặp nhỏ nhưng có hệ thống (increment 7)

`SortedKeys` generic có sẵn ở `contract/keys.go:9` nhưng validate tự cài thêm hai bản
(`sortedKeys` validate.go:236, `sortedStringKeys` resolve.go:89) và parity cài bản thứ
ba `sortedKeys2` (parity.go:551). Ba bản cùng một thuật toán — dấu hiệu của việc copy
thay vì dùng chung, gom về một chỗ ở increment 7.

## 6. Điểm mù đo lường (increment 10)

Chưa có bench end-to-end cấp project: con số hiệu năng hiện tại là proxy từ thời gian
census (fish-it ~16s/536 files). Cổng ">5% phải có lý do" của AGENTS.md chưa đo được
thật. Increment 10 thêm bench `session.Compile` trên project fixture nhỏ + wire schema
probe gate trên toàn bộ stock outputs đã harvest.

## Kết luận thứ tự

1 (rule engine) → 2 (ID một chủ) → 3 (decl-kind handlers) → 4 (literal-once) →
5 (carrier behavior) → 6 (operators matrix) → 7 (stringly + JSON-once) →
8 (băm file god) → 9 (dispatch exhaustiveness) → 10 (schema gate + bench e2e).
Lý do literal-once đứng trước carrier behavior: bảng hành vi của increment 5 phải có
typed literal input, nếu không sẽ lại phải parse text trong từng row.

## Addendum sau Inc7 (2026-12-29) — vì sao Inc8→10 được viết lại thành đợt hợp nhất

Audit lại Inc1–Inc7 (7 đã DONE ở commit `10fa0ac`) cho thấy các increment chạy đúng
nhịp (census/field-diff đứng nguyên từng increment) nhưng generic hoá từng chỗ sinh
ra năm triệu chứng của **generic hoá trước khi chốt vocabulary/ownership**:

1. Ba wrapper bảng header giống hệt nhau (`headerCheckRow`/`headerRow`/
   `assemblyHeaderRow`) + 3 vòng collect lặp; phía sema key bằng chuỗi vì không
   import được `ir` (`sema/check.go` header rows). Kind rời nhau bị ép vào ordered
   runner — type-switch trá hình.
2. Bảng map sang enum "plan" rồi switch lại: `encodePlan`→`runEncodePlan`,
   `castLitAction`, `enumDecodeAction` (`emit/carrier_behavior.go`).
3. Emit tự chế 5 bảng linear-search cho operators + mirror `assignBaseTable` chép
   `ast.AssignOp.Binary` chỉ vì thiếu vocabulary leaf dùng chung.
4. Hai nguồn sự thật identity trong `ir.TypeRef`: `SymbolID`/`HasSymbol` cũ song
   song `IDs.Declared` mới; emit phải khôi phục identity bằng reverse-map `numToSym`.
5. `dialect.LiteralValue` là god-struct 12 field — đúng mẫu "only the fields for
   Kind are meaningful" mà AGENTS cấm cho Ref/TypeRef; emit tự phân loại cast-lit
   (`castLitSpecialTable`/`litCarrierByKind`) song song với quyết định của sema.

**Quyết định frontend (chốt):** giữ nguyên thuật toán lexer scanner + recursive-descent
parser (được pin bởi corpus differential 105/105, 66 AST goldens, fuzz/invalid-pinned
tests, 23 probe literal I4P*); viết lại tầng kiểu phía trên nó (AST enums/payloads về
`dialect`). Viết lại cả thuật toán quét/parse phải chứng minh lại toàn bộ biên tokenization/
recovery/literal semantics mà không mua thêm gì về cấu trúc — phần rối nằm ở mirror
vocab + literal text, không nằm ở thuật toán. Escape hatch đã ghi trong roadmap Inc8.

**Thiết kế hợp nhất chốt cho Inc8→10** (một primitive cho mỗi dạng quyết định):
ordered rows chỉ cho quyết định có thứ tự; keyed handler cho kind rời nhau; array
indexing cho ma trận đóng kín; func-table cho encoding; facts thuần ở `dialect`.
Vocabulary leaf duy nhất là `dialect` (sửa quyết định Inc3-perf ghi "leaf contract":
`contract` chỉ giữ primitive generic + diag). Sema quyết → lower stamp → emit chỉ
encode: emit đích không còn `Mirror`/`Reg`/`Alloc`/`Editor` trong `Deps`.
Chi tiết từng increment nằm trong `docs/ROADMAP.md` mục Phase 8R (Inc8 vocabulary +
sealed payloads, Inc9 dispatch một chủ + emit thuần, Inc10 băm file god + cổng đo lường).
