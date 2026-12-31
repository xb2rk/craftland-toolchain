# ROADMAP — refactor/v1 big-bang compiler

Đóng băng 2026-12-28 trên branch `refactor/v1` (tag `pre-bigbang-2026-12-28`, backup ngoài repo
`Temp/opencode/pre-bigbang-backup-20261228`). File này là plan có luật: lệch thứ tự/phạm vi thì sửa
file này kèm lý do **trước** khi code lệch (core-rewrite-guard rule 9). Trạng thái từng tính năng nằm
ở `compiler/FEATURE-MATRIX.json` (máy-kiểm-chứng), không nằm ở đây.

> **Cleanup note (2026-12-31):** phase/audit records (`docs/PHASE*.md`, dated drift and
> responsibility audits) and the former `archived/` tree were removed from `main` after
> the `v1.0.0` tag and are preserved there. References below to those paths point at
> that snapshot, not at the current tree.

## Vì sao big-bang lần này (bằng chứng)

- V1 hoàn thiện nhất về ngữ nghĩa nhưng `bind` trộn bind+lower+facts (35 file / 6.333 LOC), thứ tự
  `if` là tri thức ngầm, parser ANTLR ~22k dòng sinh tự động. (`archived/compiler-v1`: 193 file src,
  64.918 LOC gồm generated, 64 test file / 10.257 LOC.)
- V2 generic theo stock thất bại vì black-box. V2.5 ba từ vựng carrier cùng tồn tại, nợ theo census.
- V3 (`archived/compiler-v3`: 76 file src / 20.225 LOC, 47 test / 6.317 LOC, không `testdata/`) có
  hình thái tốt (typed diag, snapshot, mirror per-file, bundle atomic, archguard) nhưng thoái hóa
  thành vá: P0-A deps heuristic trong session, P0-B assembly tối thiểu, P1-C validator 103 LOC so
  với 898 của V1, P1-B platform 2 điểm, tính tương đương sema↔bind chưa chứng minh (drift audit §12/§15,
  `docs/V3_V1_DRIFT_AUDIT_2026-04-28.md`).
- Quyết định: `compiler/` mới trống, mang **ngữ nghĩa + bằng chứng của V1** vào **hình thái của V3**,
  với cơ chế chống drift bằng máy kiểm chứng (matrix bijection, archguard, parity harness) thay vì kỷ luật nhớ.

## Nguyên tắc bất biến

1. Một lần resolve, một lần encode: sema chốt `Ref` + `Facts`; lower chép, emit chỉ encode.
2. Một câu hỏi, một chủ sở hữu (sema/alloc/wire/dialect/validate); DAG khóa bằng archguard.
3. Matrix trước, code sau; row `ported` ⇔ fixture tồn tại và xanh.
4. Thay package = xóa đường cũ trong cùng increment. Audit kết thúc bằng test đỏ, không bằng docs thuần.
5. Parity (field-diff canonical với stock/V1 corpus) là định nghĩa của xong; số diag chỉ là điều cần.
6. Custom nội bộ tự do (table-driven, rule có ID + WHY + nguồn); giữ gofmt/vet/cổng local một lệnh.

## Baseline Phase 0 (2026-12-28, lệnh thật)

- `archived/compiler-v1`: `GOWORK=off go build ./...` — PASS.
- `archived/compiler-v3`: `GOWORK=off go build ./...` — PASS.
- `tools`: `go build ./...` — PASS.
- `compiler` (mới): `go vet ./...` + `go test ./... -count=1` — PASS (archguard: schema matrix + cấm trùng literal ID-space).
- CI: `.github/workflows/verify.yml` → `archived/ci/verify.yml` (đã tắt; file cũ trỏ `compiler/go.mod`
  chưa tồn tại nên đỏ triền miên). Khôi phục ở Phase 8.

## Phase 0 — Freeze & governance — **DONE (commit đầu trên refactor/v1)**

- Branch `refactor/v1`, tag `pre-bigbang-2026-12-28`, backup ngoài repo.
- `compiler-v2.5/`, `compiler-v3/` → `archived/`; `go.work` dùng `./compiler` + `./tools`.
- `compiler/go.mod` (`craftland/compiler`), `cmd/fccompile` skeleton fail-closed,
  `FEATURE-MATRIX.json` seed 38 row, `internal/archguard` ratchet đầu tiên (schema + literal),
  `AGENTS.md` viết lại một nguồn sự thật, roadmap này.
- Việc phụ chờ duyệt riêng: build index codegraph cho `archived/*` và zvec-grep cho workspace
  (job nền, cần chấp thuận theo luật từng công cụ).
- **Cổng:** matrix test xanh; 4 module build xanh; không code logic nào trong `compiler/` ngoài skeleton.

## Phase 1 — Foundations (mỗi mục = 1 increment: fixture đỏ → port → cổng xanh) — **DONE (2026-12-28)**

Các increment đã land: `contract` (`3ab94bd`, Bag + field ratchet đầu tiên), `dialect-constants`
(`1489c00` + rename `IDFloor` `51d3133`), `dialect-carrier` (`6c597af`), `wire` (`cd1acf6`),
`source` (`722a799`), `toolchain` (`5d8fc31`). Cổng cuối: 6/6 row Phase 1 `ported`;
`go test ./compiler/... -count=1` + `go vet` xanh; mirror-pin parity trên stock OB56 thật
(`TestRealStockMirror`: 599 types, mọi pin dialect khớp); bench nền đã ghi (dialect lookup
31/14 ns, wire encode+decode VarValue ~1,7 µs). Việc còn treo có chủ đích: opcode/feature
tables (dialect, chờ consumer Phase 3/4), `BlobID/GraphID` + canonical path (assembly
Phase 5), IDFieldSpaces (parity Phase 6).

Thứ tự: `contract` → `dialect` → `wire` → `source` → `toolchain`.

> **Note drift Phase 1 (2026-12-28, user-approved):** `dialect` tách thành hai increment theo hai row
> matrix — `dialect-constants` land trước (commit `1489c00`), `dialect-carrier` sau. Hằng số đặt tên
> `IDFloor` (không phải `OB56Floor` như V3): có từ thời OB55, mang sang OB56 nguyên trạng, không mang
> ý nghĩa OB56. Phần order còn lại (`wire` → `source` → `toolchain`) giữ nguyên; `wire`/`source` độc lập
> tương đối nên có thể xen kẽ, đường găng là `dialect-carrier` → `toolchain`.

- `contract`: typed diag Bag + span + digest (port V3, đối chiếu GRAMMAR về mã lỗi phải tương thích V1).
- `dialect`: **increment quan trọng nhất của phase** — một row/carrier sở hữu mọi fact theo mẫu
  V1 `carrier.go` D-050 (`int`: pin 3, ràng buộc int32 cho enum, zero/encode, numeric/boxed/runtimeCast;
  `int64`: pin 108), hằng số `IDFloor`/`MaxStableID` khai một lần, `ValidatePins` fail-closed với mirror.
  Quy ước phiên bản (xác nhận 2026-12-28): `1.14.x` = OB56, `1.13.x` = OB55, `x` đổi theo hotfix trong OB —
  pin của dialect chốt theo *dòng OB + capability* (mirror pin IDs), patch binary cụ thể chỉ là thông tin
  reference ở INDEX. Lưu ý nguồn gốc hằng số: `100000` và `2^53-1` có từ compiler thời OB55, mang nguyên
  sang OB56 — không phải tính năng OB56, và không được gán provenance OB56 trong code/comment.
  Enum storage kind đặt tên riêng (`EnumStorageKind`) để hết trùng chữ "carrier".
- `wire`: schemas là chủ sở hữu duy nhất; typed Msg. Không bảng schema thứ hai ở dialect.
- `source`: snapshot single-read, duplicate path fail-loud (port V3).
- `toolchain`: mirror per-file, editor snapshot, builtin symbols; UIDSeed > MaxStableID reject.
- **Cổng:** unit + mirror-pin parity (load release OB56 thật một lần/phase), vet, bench nền cho dialect lookup.
  Field-count ratchet trong archguard land cùng increment với struct lõi đầu tiên (`contract`:
  `Diagnostic`=5, `Span`=6 — commit `3ab94bd`); struct lõi của dialect/wire/source/toolchain vào bảng khi chúng land.

## Phase 2 — Frontend + alloc + ir — **DONE (2026-12-28)**

Các increment đã land: `frontend-lexer-parser` (`0a5b329`) + corpus differential luôn-chạy
61/61 file sạch (`889ed48`), `alloc-ids` phần 1 (`1279d6c`; phần 2 ở Phase 3.1 cùng registry),
`ir-model` (`0409383`). Cổng cuối Phase 2: parser corpus xanh; alloc determinism test; archguard
mở rộng DAG + field ratchet cho ast/ir.

- `frontend`: lexer/parser/AST viết tay (nền từ V2.5/V3 vốn đã sạch), fixture đối chiếu
  `archived/compiler-v1/testdata/corpus` đã dọn đường dẫn tuyệt đối; ANTLR của V1 chỉ làm oracle.
- `alloc`: ID tất định theo khóa, freeze sau symbol phase theo đúng thứ tự lowering của V1.
- `ir`: typed, tự chứa, **không import ast** (siết hơn V3); `TypeRef` mang handle carrier của dialect.
- **Cổng:** parser corpus xanh; alloc determinism test (đổi thứ tự file không đổi ID); archguard mở rộng DAG.
  Field ratchet cho struct lõi của ir/frontend khi chúng land; dispatcher đúng một cấp (switch theo kind,
  ủy quyền hàm `checkXxx` có tên, cấm policy check nằm trong dispatcher).

## Phase 3 — Sema theo họ hành vi (mỗi họ = 1 increment, đúng thứ tự rủi ro) — **DONE (2026-12-29)**

Registry (`1386865`) → type/assign (`d80eaac`) → cast (`d870f86`) → derived types (`ae208ed`) →
call candidates (`99e8ab6`) → operators (`238769b`) → control (`8ff829c`) → collections
(`2058503`) → vector (`fb9c50e`) → tuple fields (`a5d1c83`) → graph refs (`f23280f`) →
element-enum (`7435d29`) → platform close (`a9b1548`). Mọi row sema `ported`;
`ob56-deltas` đóng ở `intentional-delta` (switch semantics chờ stock probe Phase 6/7).
Cổng phase: `go test ./compiler/... -count=1` 12 package ok, vet/gofmt sạch, corpus
differential 105/105, AST goldens 66 khớp V3 đóng băng, parity smoke 48 sets tất định.
Chưa có bằng chứng parity output với stock — field-diff thật ở Phase 6 khi có emit.

Hai ruling còn giá trị áp dụng (user-approved 2026-12-28): (S7) `derived types` đứng ngay sau cast
vì cast/call cần derived identity; (S1) symbol phase không replay như V1 §15.18 — checker chạy
tuần tự theo topo file và intern trực tiếp, `FreezeTypes` một lần ở ranh giới session; pass replay
chỉ thêm nếu seam song song hoá (Phase 9) cần. Luật làm việc từng họ (fixture theo rule ID, ordered
rule table, Ref envelope+sealed payload) nằm ở `AGENTS.md`; trạng thái từng row nằm ở
`compiler/FEATURE-MATRIX.json`; lý do các quyết định nằm ở engram theo topic của họ.

## Phase 4 — Lower + emit (graph)

- `lower` mỏng chép Ref/Facts vào IR; thiếu kind trong Ref union phải là compile error, không fallback.
- `emit` tách file theo trách nhiệm (envelope/stmt/call/control/value/operators/literal);
  literal đi qua carrier row ở dialect, hết switch theo tên chuỗi.
- **Cổng:** field-level fixture so với V1 corpus (opcode/operand/return carriers), bench emit so baseline Phase 1.

## Phase 5 — Assembly + facts/index + bundle — **DONE (2026-12-29)**

- Emit assembly theo **decl-kind table** với golden field-test từng loại (event args, component
  bases/defaults/readonly, tuple decl, alias tree, enum carrier decode, type/funcpoint) — P0-B làm đúng ngay đầu.
- `facts` + dependency index từ assembly đã emit + graphRow role-aware + owner validation — P0-A/C;
  session không bao giờ chứa heuristic quét ID/stem. Facts lấy từ IR Ref sau freeze (approach A, chốt cùng user):
  property/event/enum + component view; recorder element-enum merge program-wide (drift đã ghi matrix).
  `OutputBuffer` được checker tiêu thụ làm header-deferral (commitOutputs timing), không retire.
- Canonical path/ID một hàm duy nhất trong `internal/assembly` (đúng quy tắc `Assets/` của V1);
  emit chỉ ủy quyền qua Deps seams, hết công thức tạm. Wire ID-space table về đúng chủ ở `wire/schema.go`.
- Bundle: `Materialize` (duplicate/fail-closed guards) + `WriteBundle` atomic transplant từ V3 session;
  `BindAssemblyGenerics` port validation của V1 `tuple.go` dạng thuần (drift BindKey đã ghi).
- **Cổng:** false-positive suite (int literal/opcode/no-role int64 không sinh dep; cùng tên khác module không lẫn),
  manifest end-to-end qua check→lower→emit→assembly→index→bundle trên checker fixture.
  `go test ./compiler/... -count=1` 15 package ok (thêm assembly), vet/gofmt sạch,
  parity smoke 48 sets/105 files tất định qua cả assembly stage, bench pipeline ~0.99ms/op
  (baseline 1.38ms/op — không regression). Matrix: 31 ported / 4 inventoried (Phase 6+).

## Phase 6 — Validate + parity harness — **DONE (2026-12-29)**

Các increment đã land: `4dcd8b3` probe harvest (manifest không trailing newline — stock thắng V1;
unary `~` int-only opcode 118; switch desugar của stock là `$switch`+multi-Compare — shape delta ghi
`ob56-deltas`; condition permissive xác nhận bằng stock chạy tươi) → `b30cac8` `validate-semantic`
(bytes-only, fixture false_positive 8 mutation + role case) → `4bcd1c8` `parity-comparator`
(alpha-renaming theo `wire.IDSpaceOf`, pair file theo manifest path không theo BlobID) →
`b2cd539` `session-orchestration` (+ `ManifestInput` import edges/ModuleDepend, operand-role profile
suy từ builtin signatures, bundle modes) → `9fa516d` `mutation-reject-parity` (+ harness project thật
env-gated PVZ/fish-it; fix async-result theo GRAMMAR §4.7 từ S017) → `de68065` close seams
(element-enum keys dạng số, walker default-diag, bỏ `errBind`). **Cổng:** validator reject đúng tập
fixture sai; harness một lệnh local (`go test ./compiler/... -count=1`); stock reject parity 3/3
(S014/S015/S017) với `CRAFTLAND_PROJECTS_ROOT` đặt vào hai project thật tạm thời. Matrix: 35 ported /
0 inventoried / 6 deferred-seam / 1 intentional-delta. Project thật qua được stage check một phần —
`call_none`/`unresolved_name` census thuộc Phase 8 cutover (field-diff đầy đủ), không thuộc Phase 6.

- `validate` ngữ nghĩa độc lập (unknown fields, ID tồn tại, owner/prop, signatures, caller roles,
  cross-graph links, force-export) — đọc artifact, không import emit/sema.
- Parity comparator theo thiết kế `CompareOutputs` của V1 (assembly/graph/manifest/bindings/inventory),
  mạnh hơn comparator của V3; canonicalize `lab/stock-oracle/expected` (bỏ đường dẫn temp tuyệt đối đóng băng sẵn).
- Mutation/reject parity vs stock.
- **Cổng:** validator reject đúng tập fixture sai; harness chạy được một lệnh local.

## Phase 7 — Hoàn thiện matrix — **DONE (2026-12-29)**

- Cổng hình thức đã đạt từ Phase 6 (0 `inventoried`); Phase 7 audit dual-oracle từng họ
  (GRAMMAR > stock probe tươi > V1 test inventory) và chốt gap bằng fixture đỏ trước khi sửa.
- Đã land: `6894d48` entity — bare `entity` resolve trong `ResolveType` + `DerivedTypeID` pin 240
  (stock probe: param bare mang type ID 240; `entity<Comp> -> bare` chấp nhận, chiều ngược bác;
  nil vào entity/collection được chấp nhận), alias 2-hop + cycle fail-closed (trước: stack overflow);
  `b494e70` platform — property platform theo FIELD decorator (stock probe hai chiều), bỏ
  `PointReplication` chết; `379c2ee` validate — mutation mới cho force-export, VarDef lồng,
  generic/alias, external graph link (coverage 55.6% → 76.3%).
- `ob56-deltas` giữ `intentional-delta`: shape switch của stock (`$switch` + multi-Compare) cần
  fixture field-level trên output stock đã harvest vào `testdata/stock_oracle` mới land được.
- **Cổng:** `go test ./compiler/... -count=1` 17 package ok, vet/gofmt sạch; census không
  regression so Phase 6 — PVZ 9190 → 8742 diag, fish-it 21309 → 19719 diag (giảm nhờ bare entity
  resolve). Matrix giữ nguyên 35 ported / 1 intentional-delta / 6 deferred-seam / 0 inventoried.

## Phase 8 — Cutover

**DONE (2026-12-29).** Định nghĩa cổng chốt lại sau Audit-0/Audit-1
(`docs/PHASE8-V1-AUDIT.md`, `docs/PHASE8-AUDIT1.md`): parity là **isomorphism**
(F1 khớp tuyệt đối + bijection witness nhất quán cho F2/A1 + chuẩn hoá spelling A2
+ collection không xác định của stock so như tập có khoá), không phải đếm field-diff
thô về 0 — stock tự nó không xác định run-to-run (C2a) và số ID tự cấp là artifact
của traversal (bài học V2 đã debunk). Kiến trúc đích sau big-bang là identity
lifecycle collect → assign → freeze → stamp → encode thuần → assemble từ stamp →
validate theo provenance. Census đầy đủ ở `docs/PHASE8-CENSUS.md` (mục C0 baseline
+ mục đóng Phase 8). Văn bản cũ của mục này ("equal modulo sổ intentional-delta",
field-diff đủ 6 project làm cổng) đã bị thay bởi định nghĩa trên — lịch sử giữ
trong census và git history.

- Field-diff vs stock đủ 6 project (smoke project nhỏ nhất mỗi increment từ Phase 4
  trở đi): số diff thô với stock từ nay là **thông tin ledger**, không phải cổng đóng —
  các lớp còn lại đã phân loại ở census (thứ tự khai báo event trong assembly, lặp
  Scripts ×3 của stock, spelling literal int64, vị trí neo ở vài shape caller).
  Cổng cứng: isomorphism trên hermetic corpus + V1 parity + schema gate
  (`parity.UnknownFields` hard-fail) + census 6 project 0 diag deterministic +
  entrypoint thật `cmd/fccompile`.
- Bench tổng thể: `BenchmarkCompile` hermetic ~9.3 ms/op median (3×2s, máy này)
  so baseline Inc10 ~14.1 ms/op — không regression >5% attributable; dao động tải
  máy ±20% đã ghi từ Inc5, đọc số ngắn hạn thận trọng.
- CI khôi phục ở `.github/workflows/verify.yml` (commit `bcc67e6`): hai lane —
  `go` nhanh trên Ubuntu (gofmt+vet+test compiler/tools) và `verify` đầy đủ trên
  Windows (asar build/test + `crafttool verify`); cổng CI = lệnh local Phase 6.
  (Văn bản cũ ở mục này nhắc đường dẫn/`go-version-file` không còn đúng sau lần
  viết lại ở `bcc67e6` — lịch sử nằm trong commit đó.)
- Big-bang D0–D7 theo V1 đã land: Generation-as-SOT + entrypoint thật (D0),
  allocator hàm thuần của tập danh tính (D1), bảng quyết định sema + sửa gốc A-UIW
  (D2), stamp mọi ID ngữ nghĩa vào IR (D3), emit thuần encoder xoá oracle (D4),
  facts một nguồn + bảng join đóng băng + Scripts công thức V1 (D5), validate
  theo provenance (D6), parity cổng isomorphism (D7). Bằng chứng từng bước ở
  census (mục C8+C9, D0–D7) và engram topics `refactor-v1/bigbang-*`.
- Deferred-seam: xem Phase 9 (cache/blob, incremental, parallel, daemon/hot-reload) — làm sau cutover
  theo từng increment, không chặn cutover.
- Dọn vật lý đã làm: `.agents/v2.5/` → `archived/agents-v2.5/`;
  `docs/HANDOFF-INC1.md`/`HANDOFF-INC8.md` đã xoá (đã banner SUPERSEDED từ Inc10c,
  nội dung còn trong git history + engram). Giữ `archived/compiler-v1` làm oracle
  ngữ nghĩa cho tới khi Phase 9 xong.

## Phase 8R — Responsibility restructure: big-bang theo cơ chế rule chung (DONE 2026-12-29, đóng tại Inc10)

Bối cảnh: Phase 0–7 DONE, Patterns A–G đã consolidation (engram
`refactor-v1/patterns-ag-consolidation`), PVZ/fish-it từng compile sạch end-to-end trên máy nhà.
Audit máy công ty 2026-12-29 (engram `refactor-v1/company-census-20261229`,
`refactor-v1/responsibility-audit-20261229`) cho thấy nợ chính không còn là ngữ nghĩa từng điểm
mà là **trộn responsibility và quyết định bị hỏi lại ở nhiều stage**: resolve type→wire ID nằm ở
emit (`emit/types.go` decision list 9 tầng + khôi phục identity từ tên), lookup property cài hai
bản (emit/facts), operators rải switch ở sema+emit, validate/session/toolchain còn stringly
(space theo `"type"/"enum"`, tên `"EventID"/"PropID"`, section `"Props"/"Funcs"`), `dialect-carrier`
chỉ giữ facts nên hành vi carrier bị switch lại ở từng consumer. Bài học chọn lọc: từ V1 lấy
tách file theo họ hành vi + ý tưởng một-row-một-carrier (D-050); từ V3 lấy hình thái package +
archguard chống drift; tránh lỗi V1 (god-object, switch chuỗi, key bare-name) và lỗi V3
(heuristic trong session, `check.go` god-file, validator tối thiểu).

### Nguyên tắc bất biến cho 8R

1. **Một cơ chế rule chung, nhiều bảng theo domain.** FCG có nhiều domain (GRAMMAR §4 decl kinds:
   define/alias/enum/tuple/component/funcpoint/event/graph; §9–10 carriers/collection/vector/entity)
   và mỗi domain có luật riêng, nhưng cùng một dạng câu hỏi: ordered rules, rule khớp đầu tiên thắng.
   Cơ chế (`contract`: `Rule{ID, Why, Source}` + runner) dùng chung; rows thuộc package chủ của câu hỏi.
2. **Probe là nguồn của row, không phải trí nhớ.** Hạ tầng `lab/stock-oracle` (stock `fccompile.exe`
   trên fixture biệt lập, mỗi seed bắt buộc `grammarRef`) mở rộng thành **truth table theo từng câu hỏi**:
   sinh fixture bao phủ cặp (carrier × dạng type × context) → stock accept/reject + wire output thật.
   Row chỉ `ported` khi khớp 100% truth table của probe đó. Thứ tự nguồn khi xung đột:
   stock probe tươi > GRAMMAR (authority văn bản) > V1 code (giả thuyết về thứ tự rule ban đầu).
   Tên rule: `<domain>-<question>-<n>` (vd `cast-entity`, `storage-tuple-erased`, `asm-tuple-layout`);
   diagnostic mang rule ID (luật AGENTS hiện hành, mở rộng áp dụng thống nhất).
3. **Một câu hỏi, một chủ sở hữu — kể cả các câu hỏi đang bị hỏi hai lần.** Resolve ID (storage +
   derived) thuộc sema, stamp vào IR lúc lower (lower chạy sau freeze); emit chỉ encode số đã stamp.
   Lookup member/property thuộc Registry; facts/validate tiêu thụ kết quả, không tự tra theo tên.
4. **Exhaustiveness bằng máy, học từ matrix bijection.** Mọi enum kind/space/carrier đều phải có row
   ở bảng của mọi stage liên quan; archguard test ép điều này (thêm kind mà thiếu handler = đỏ).
5. **Không facade/shim.** Mỗi increment xóa đường cũ trong cùng commit; cổng hồi quy là census thật
   (baseline dưới đây) + probe truth tables bị đụng + full suite.

### Baseline bắt buộc giữ (điểm neo sống: `docs/PHASE8-CENSUS.md` mục mới nhất)

> Cập nhật Inc10 (2026-12-29): mục baseline cũ tại đây (fish-it 525/0,
> PVZ 4 diag, plantsvspet 489 của thời Inc0) đã bị thay bởi các mục
> increment trong PHASE8-CENSUS.md — đọc mục mới nhất ở đó làm mốc,
> không đọc khối này như trạng thái hiện tại.

- `go test ./compiler/... -count=1`: 18 package ok; `go vet` sạch.
- Census (`CRAFTLAND_PROJECTS_ROOT` đặt vào thư mục 6 projects, `TestRealProjectCompile`):
  cổng cứng là **0 diag + deterministic** cho cả 6 project; số source/bundle
  files là thông tin tại thời điểm đo (cây project do user sửa liên tục —
  PVZ đã đi 330→331→332 files trong riêng đợt Inc9/Inc10), không phải hằng số.
  Số đo mới nhất nằm ở mục Inc9/Inc10 của `docs/PHASE8-CENSUS.md`.
- Bench: cổng hồi quy chính là `BenchmarkCompile` hermetic trong session
  (Inc10) + `EmitPipeline` làm mốc phụ; baseline số liệu trong census Inc10.

### Thứ tự increment (mỗi increment = 1 commit nhỏ, revert được)

0. **Probe harness theo câu hỏi + field-diff điểm khởi đầu.** Mở rộng `lab/stock-oracle` để harvest
   truth tables cho các câu hỏi sẽ đụng ở increment 2–5 (storage/derived ID, operators, literal/zero,
   assembly từng decl-kind). Chạy `TestRealProjectStockCompare` cho fish-it (project duy nhất đủ điều kiện
   ngay) để có mốc parity trước khi đụng wire identity. Đồng thời xử lý các diag census nhỏ bằng generic fix
   ở chủ sở hữu (cụm `call_none`, BigFloat của PVZ bằng probe; plantsvspet regen editorGen trước khi kết luận gap).
   **DONE (2026-12-29)**: cả 6 project thật 0 diag/deterministic (baseline mới trong
   `docs/PHASE8-CENSUS.md`); 6 generic fix đã land (same-mirror identity, Number/BigFloat matrix,
   BigFloat 18-digit rounding, validate DerivedIDs, editor part-import member, postfix graph
   precedence) kèm probe fixtures `lab/stock-oracle/fixtures/I0P*` (I0P1–I0P9 trừ P5 đã gộp vào
   I0P3) và Go tests tương ứng; field-diff fish-it mốc đầu (đo lại trên cây 536 files sau cập nhật
   của user, stock build sạch): assemblies=22, graphs=500, manifest=462 (cụm event-binding/
   position-column/generic-registration để lại cho increment 2/3).
   Plantsvspet không cần regen editorGen — snapshot khớp, 489 diag là gap ứng viên thuần.
1. **Rule engine chung trong `contract`** + migrate 3 bảng sẵn có lên cơ chế chung (`castRules`,
   `memberRulesList`, `attemptMatrix`): thuần refactor, 0 đổi hành vi, fixture theo rule ID giữ nguyên.
   **DONE (2026-12-29)**: `contract.Rule{ID,Why,Source}` + `Row[C,T]` + `RunOrdered`/`Filter`
   (`internal/contract/rule.go`, ratchet `contract.Rule`=3/`Row`=2); cả 3 bảng migrate giữ nguyên
   thứ tự row và rule ID (attempts nhận ID metadata mới `attempt-*`, không phải diagnostic ID);
   `memberRulesList` giữ builder-per-call tránh init cycle; provenance test pin unique ID +
   non-empty Why/Source. Cổng thật: `go test ./compiler/... -count=1` 17 package ok, vet sạch,
   census pvz 0 diag/331 bundleFiles + fishit 0 diag/537 bundleFiles deterministic
   (`CRAFTLAND_PROJECTS_ROOT=D:\Craftland Projects`), bench `EmitPipeline` 0.973 ms/op vs
   baseline 1.02 ms/op (−4.6%, trong ngưỡng 5%).
2. **ID resolution một chủ (increment big-bang trung tâm)**: decision list của `emit/types.go` thành ordered
   rule table ở sema (`storage-*` rows, probe-pinned); lower stamp storage ID + derived ID vào `ir.TypeRef`;
   emit xóa mirror/editor lookup và khôi phục identity từ tên; `assembly/facts` dùng ID đã stamp, xóa `propIDFor` trùng.
   **DONE (2026-12-29)**: `dialect.ID` (int64, `Uint64`/`IDFromUint64`, `IsAllocated`/`IsStock`/
   `IsReturnSentinel`) + `IDFloor`/`MaxStableID`/`RetVoid`/`RetSub` chuyển typed; alloc/sema
   (`DerivedTypeID`, `WireID`) trả `dialect.ID`. Bảng `storageRules` 13 rows trong
   `sema/storage_ids.go` giữ đúng thứ tự V1/emit cũ; `Registry.PropBinding` là lookup property
   duy nhất (emit `propID`/`propIDFor` và assembly `propBinding` cũ xóa). `ir.TypeRef` thêm field
   lồng `IDs TypeIDs{Storage,Declared,Return + Has*}` (ratchet 8→9, `sema.Registry` 9→10 do
   mirror retention); lower stamp sau freeze (kể cả generic args đệ quy, unknown/alias roots),
   emit/assembly chỉ đọc stamp và chuyển `Uint64()` ở biên wire — toàn bộ mirror/editor lookup
   theo tên trong `emit/types.go` đã xóa. Cổng thật: `go test ./compiler/... -count=1` 17 package
   ok, vet/gofmt sạch, census đủ 6 project 0 diag deterministic (pvz 330/331, fishit 536/537,
   digapet 256/257, lethalrun 115/116, plantsvspet 118/119, stealapet 319/320), field-diff fish-it
   vs stock `compiled/` = assemblies=23 graphs=500 manifest=462 — **trùng khít với baseline đo lại
   tại commit Inc1 trên cùng stock output** (mốc Inc0 ghi 22 do thư mục `compiled/` trên đĩa đã
   được stock regenerate từ đó; không hồi quy do Inc2), bench `EmitPipeline` 0.956 ms/op (đo lại
   0.786 ms/op; không chậm hơn baseline 1.02 ms/op). JSON docs của toolchain/validate chưa chuyển `uint64` trần
   theo quyết định ở Inc7.
3. **Decl-kind handler tables**: đăng ký handler theo `ir.HeaderKind` cho sema/lower/emit-assembly; archguard ép
   exhaustiveness; tách `emitTupleLikeAssembly` thành handler tuple/component riêng dùng chung helper layout;
   đăng ký generics thành pre-pass tường minh ở session thay vì side-effect lúc encode.
   **DONE (2026-12-29)**: bảng ordered `contract.Row` ở cả ba stage — sema `headerCheckRows` (keyed theo
   ast decl type vì ir↔sema đã có cạnh Ref, gồm ca extra GraphDecl), lower `headerRows`, emit-assembly
   `assemblyHeaderRows` + accumulator; rule ID `check-header-*`/`lower-header-*`/`asm-*`, thứ tự row và
   diagnostic giữ nguyên từng chữ. `archguard.TestHeaderKindExhaustiveness` ép đủ 9 kind của
   `ir.AllHeaderKinds()` ở lower+emit (set equality) và số lượng ở sema, kèm white-box provenance/coverage
   tests từng bảng (đã kiểm chứng đỏ khi gỡ một collect row của pre-pass). `emitTupleLikeAssembly` tách
   thành `emitTupleAssembly`/`emitComponentAssembly` trên helper chung `emitLayoutProps`. Generic
   registration thành pre-pass tường minh: `emit.PreRegisterGenerics` (emit sở hữu collect + recursion,
   encounter order như đường cũ) do session gọi sau lower, kết quả qua `Deps.Generics`; `registerGeneric`
   bị xóa, encode chỉ materialize bằng `genericDeclFor`. Envelope ID chuyển nốt sang `dialect.ID`
   (`ir.HeaderDecl.SymbolID`/`Graph.SymbolID`/`EventListener.EventID` — quyết định của increment này;
   `tupleFields`/`numToSym` rekey theo `dialect.ID`, `.Uint64()` chỉ còn ở biên wire). Ratchet mới:
   `emit.Deps`=7 (+Generics) và 8 struct ctx/row của ba bảng. Cổng thật: `go test ./compiler/... -count=1`
   17 package ok, vet/gofmt sạch, census đủ 6 project 0 diag deterministic (pvz 330/331, fishit 536/537,
   digapet 256/257, lethalrun 115/116, plantsvspet 118/119, stealapet 319/320), field-diff fish-it
   assemblies=23 graphs=500 manifest=462 — **trùng khít baseline Inc2 trên cùng stock output**, bench
   `EmitPipeline` 0.557/0.577 ms/op (100x; lần đo thứ ba 1.29 ms/op dưới tải) so mốc đo lại Inc2
   0.786 ms/op — không regression. Không row nào lệch semantics mới phát sinh; cụm generic/event diff
   đã biết trong assemblies=23 giữ nguyên không sửa.
4. **Literal-once**: một literal được parse đúng một lần ở frontend thành typed value
   (`ast.LiteralValue`: int64/float64/string/bool/rune/color + decimal parts cho BigFloat trong dialect);
   sema/emit/wire tiêu thụ typed value, xóa toàn bộ re-parser (`sema/cast.go parseIntegerLiteral`,
   `control.go`, `elementenums.go` ParseInt, `emit/literal.go` parseInt/Float/unquote/rune/color,
   `emit/value.go literalNumber`); `wire.VarValueBigFloat` chỉ còn encode từ decimal parts đã parse.
   Truth tables: probe I0P6/I0P7 + numeric probes mới cho int/float/color edge (hex, underscore, leading-zero).
   **DONE (2026-12-29)**: typed value nằm ở `dialect.LiteralValue` + `dialect.Decimal`
   (ir cấm import ast nên type dùng chung phải ở vocabulary leaf), parse duy nhất tại
   `frontend/ast.ParseLiteralValue` do parser gọi (`Value` `json:"-"` — AST goldens V3
   đóng băng giữ nguyên, giá trị typed pin bằng truth-table test mới trong `frontend/ast`).
   `ir.LiteralKind` bị xóa; `ir.LiteralPayload{Text, Value}`, `sema.ValueForm.Literal`,
   `ResolvedEnumItem`/`EnumValueRefPayload` mang typed value; editor join build typed từ
   `EditorEnumValue` tại join (decode JSON toolchain vẫn Inc7); `wire.VarValueBigFloat(Decimal)`
   chỉ encode + làm tròn 18 số. Xóa toàn bộ re-parser đã liệt kê + nhánh encode-from-text
   chết của `zeroValue`. Probe tươi `I4P1`–`I4P23` (chi tiết + delta trong
   `docs/PHASE8-CENSUS.md` mục Inc4): ngữ nghĩa int là base-0 gồm legacy-octal
   (`0123`=83); ba delta probe-backed so với candidate cũ — for-bound hex/underscore
   nay accept đúng stock, BigFloat với int leading-zero/prefixed nay reject đúng stock
   (trước mã hoá sai giá trị 123), raw string giải escape đúng stock (không project nào
   trong 6 project dùng raw-chứa-backslash). Divergence ghi nhận không sửa: rune→int
   candidate permissive hơn stock, underscore đặt sai quy cách candidate còn chấp nhận.
   Ratchet mới: `dialect.LiteralValue`=12, `dialect.Decimal`=3, `ast.LiteralExpr` 4→5,
   `ir.LiteralPayload` 3→2; DAG nới `ast→dialect`, `wire→dialect`, `parser→dialect`.
   Cổng thật: `go test ./compiler/... -count=1` 18 package ok (thêm `frontend/ast`),
   vet/gofmt sạch, census đủ 6 project 0 diag deterministic (pvz 330/331, fishit 536/537,
   digapet 256/257, lethalrun 115/116, plantsvspet 118/119, stealapet 319/320),
   field-diff fish-it assemblies=23 graphs=500 manifest=462 — trùng khít baseline
   Inc3-perf, bench `EmitPipeline` 0.550 ms/op (đo lại đầu phiên 0.573, −4.0%).
5. **Carrier behavior một chỗ**: dialect giữ facts; hành vi (zero/literal match+encode/enum decode) khai báo thành
   bảng keyed theo carrier trong đúng package chủ, dispatcher chỉ tra bảng; archguard cấm switch trực tiếp trên
   carrier ngoài các bảng đó. (Bài học D-050 của V1, giữ ranh giới package thay vì closures trong dialect.)
   Đứng sau increment 4 vì các bảng hành vi tiêu thụ typed literal value.
   **DONE (2026-12-29)**: bảng ở emit (`carrier_behavior.go`: zero theo `ZeroKind`, encode plan theo
   (kind × target carrier), cast-lit special/default mode, enum-decode families/defaults, assembly target
   + int64-default cell) và sema (`cast_literal.go`: `litCastRows` ordered trên `contract.Row`, verdict giữ
   nguyên, outer rule ID `cast-literal` giữ nguyên); dialect không đổi một dòng (ratchet `Carrier`=17).
   Xóa toàn bộ switch cũ ở literal/value/assembly/cast trong cùng commit; `assign.go` không đụng (audit:
   không có cặp literal-cast bị quyết lại ở đó). Archguard `TestCarrierBehaviorSingleOwner` cấm dispatch
   trực tiếp trên carrier trong emit+sema ngoài bảng allowlist kèm lý do (kể cả chiều ngược: entry stale
   cũng đỏ); ratchet mới `emit.encodeKey`=2, `emit.castLitKey`=2, `sema.litCastCtx`=3. Probe tươi
   `I5P1`–`I5P15`: ba delta probe-backed phía emit — float→int64 zero (I5P3, khớp verdict zero có sẵn của
   sema), float→float giữ giá trị (I5P15), numeric-default zero cho int/float→string/bool (I5P6/I5P13/I5P14,
   khớp sema fallback); divergence ghi nhận không sửa: stock panic khi literal cast sang BigFloat
   (I5P2/I5P4) và stock reject cast target object (I5P5). LOC prod non-test 27427→27689 (**+262**, lý do văn
   bản trong census mục Inc5: chi phí tường minh một lần của bảng + provenance thay cho switch gọn giấu
   quyết định). Cổng thật: `go test ./compiler/... -count=1` 18 package ok, vet/gofmt sạch, census đủ 6
   project 0 diag deterministic (pvz 330/331, fishit 536/537, digapet 256/257, lethalrun 115/116,
   plantsvspet 118/119, stealapet 319/320), field-diff fish-it assemblies=23 graphs=500 manifest=462 —
   trùng khít baseline Inc4, bench `EmitPipeline` A/B xen kẽ cùng máy (200x, dưới tải): base Inc4 median
   ~0.85 ms/op, Inc5 ~0.84 ms/op — không hồi quy rõ ràng (mốc tuyệt đối 0.550 của Inc4 đo lúc máy rảnh,
   tải hiện tại dao động ±20%; bench e2e thuộc Inc10).
6. **Operators thành ma trận dữ liệu** `(op × lớp trái × lớp phải) → result carrier/opcode` từ probe truth table
   (gồm unary/binary/compound, vector, collection); xóa switch operators ở sema+emit.
   **DONE (2026-12-29)**: sema sở hữu typing matrix (`sema/operator_matrix.go`: `binaryOpFamily` +
   `arithRank` + `classifyOpnd` + 7 binary/3 unary ordered rows `op-*` trên `contract.Row`;
   `VectorBinaryResult` gấp vào row `op-vector-abi` rồi xóa; `compoundWantOK` nuốt gate compound
   của graph-field từ `assign.go`, verdict giữ nguyên); `sema/operators.go` chỉ còn dispatcher.
   Emit sở hữu wire matrix (`emit/operators.go`: `assignBaseTable`/`assignTokenTable`/
   `vectorOpTokenTable`/`unaryOpTable` thay 4 switch, `compoundIsStringAdd`/`isCompoundAssignOp`
   chủ duy nhất cho 5 điểm rewrite string-`+=` ở `emit/assign.go`). Probe tươi `I6P01`–`I6P60`
   (60 ô, candidate khớp stock 57/60; ba divergence giữ hành vi candidate có ghi nhận trong
   census: vector `/`, compound float+=int64, compound vector khác lớp reject). Archguard
   `TestOperatorMatrixSingleOwner` cấm dispatch trực tiếp trên operator ở sema+emit+lower ngoài
   bảng kèm lý do (đã kiểm chứng đỏ); allowlist carrier Inc5 thu hẹp (bỏ entry
   `sema/operators.go`, vector/assign thành từng hàm). LOC prod non-test 27690→27586 (**−104**).
   Cổng thật: `go test ./compiler/... -count=1` 18 package ok, vet/gofmt sạch, census đủ 6 project
   0 diag deterministic (pvz 330/331, fishit 536/537, digapet 256/257, lethalrun 115/116,
   plantsvspet 118/119, stealapet 319/320), field-diff fish-it assemblies=23 graphs=500
   manifest=462 — trùng khít baseline Inc5, bench `EmitPipeline` A/B xen kẽ 7 vòng với cây Inc5:
   median Inc6 ~0.872 ms/op vs Inc5 ~0.894 ms/op (trong nhiễu tải máy, không hồi quy rõ ràng).
7. **Hết stringly + JSON-once ở các biên**: validate register space handlers theo `wire.IDSpaceOf`; roles suy từ carrier
   identity của mirror signatures (không so tên); toolchain dùng `dialect.ID` (int64 newtype, xem quyết định
   kiểu ID bên dưới) cho mọi trường ID của cả mirror lẫn editor doc —
   hiện editor components/props là `uint64` trần nên ID âm từ JSON sẽ làm fail cả snapshot (mirror đã int64);
   xóa hand-parse `RawMessage` (`decodeEditorEnumItem`, mirror enum item giữ text rồi re-parse) thành typed value
   ngay tại decode edge; editor fingerprint sections thành descriptor table; gom 3 bản `sortedKeys`
   (contract làm chuẩn, xóa bản ở validate ×2 và parity `sortedKeys2`).
   **DONE (2026-12-29)**: validate đăng ký 4 space handler theo `wire.Field`
   (`spaceHandlers` trong `validate/resolve.go`, init assert `wire.IDSpaceOf(field)==space`);
   toàn bộ bảng symbol của validate key bằng `dialect.ID`, chuyển `Uint64()`/`IDFromUint64()` chỉ ở
   biên wire/JSON; `resolvesEvent` dùng `IsReturnSentinel` có tên thay kiểm tra varint trần.
   Manifest rows (`assembly.DependencyRow` + manifestDoc) giữ `uint64` — artifact biên wire.
   Roles ở `session/roles.go` suy từ carrier identity: tên param qua `dialect.CarrierByName` (biên
   name→identity duy nhất), dispatch so handle `BuiltinEventID`/`BuiltinPropID`. Mirror (mọi map ID,
   `MirrorComponent`/`MirrorProp.ID`, accessor) và editor doc (Components/Props `uint64` trần → `dialect.ID`)
   typed hết; ID âm JSON decode nguyên vẹn tới ±2^63−1 (fixture đỏ
   `TestEditorSnapshotNegativeComponentIDs`). Enum item decode typed ngay tại edge:
   `EditorEnumValue.UnmarshalJSON` (+`Has`) dùng chung cho mirror lẫn editor, xóa
   `decodeEditorEnumItem` và đường giữ text+re-parse; digest mirror giữ nguyên byte shape cũ
   (số qua `FormatInt`, chuỗi qua JSON-quoted). Fingerprint sections thành descriptor table
   `memberCollectionDesc` (một nguồn tên+accessor, hash golden giữ nguyên). Xóa cả 3 bản `sortedKeys`
   tự chế, dùng `contract.SortedKeys` (DAG parity nới thêm cạnh lá `contract` kèm lý do).
   Archguard `TestStringlySurfacesBanned` cấm quay lại cả ba bề mặt (data-driven, đã kiểm chứng đỏ
   bằng mutation tạm rồi gỡ); ratchet `toolchain.EditorEnumValue` 4→5 (+Has).
   LOC prod non-test 27971→28060 (**+89**: bảng handler + `UnmarshalJSON` + descriptor thay các hack
   gọn hơn nhưng giấu quyết định). Cổng thật: `go test ./compiler/... -count=1` với env 6 project
   18 package ok, vet/gofmt sạch, census đủ 6 project 0 diag deterministic (pvz 330/331, fishit 536/537,
   digapet 256/257, lethalrun 115/116, plantsvspet 118/119, stealapet 319/320), field-diff fish-it
   assemblies=23 graphs=500 manifest=462 — trùng khít baseline Inc6, bench `EmitPipeline` A/B xen kẽ
   7 vòng với cây Inc6: median Inc7 ~0.773 ms/op vs Inc6 ~0.825 ms/op (trong nhiễu tải, không hồi quy).

**Quyết định kiểu ID (chốt 2026-12-29, áp dụng từ increment 2):** một kiểu duy nhất
`dialect.ID` (newtype trên `int64`; dialect đã sở hữu `IDFloor`/`MaxStableID`) cho mọi ID
ở tầng domain (sema/alloc/ir/assembly/validate/session). Ba miền giá trị, một kiểu vật lý:

- **Allocated ID** (ta tự cấp): bất biến `IDFloor < id ≤ MaxStableID` (2^53−1), allocator đảm bảo;
  trần này giữ nguyên vì ID tự cấp đi qua biên JS/float64.
- **Stock ID** (mirror/editor): bất kỳ `int64` nào kể cả âm (local ID của stock, vd prop `-174009`);
  candidate không bao giờ tự cấp vùng này. Âm ở đây là ID thật, round-trip nguyên vẹn.
- **Return sentinel** (`RetVoid=-1`, `RetSub=-2`): không phải ID, không bao giờ lọt vào ID space;
  validate nhận diện bằng predicate có tên thay cho kiểm tra `id < 0` rải rác hiện nay.

Quy tắc kèm theo: (1) `0` không bao giờ là "unset" toàn cục — presence thể hiện bằng `Has*` bool
ở biên API như `ir.TypeRef` hiện nay (`HasSymbol`), vì `0` là pin `object` hợp lệ trong type space;
(2) chuyển sang `uint64` two's-complement chỉ xảy ra tại biên wire encode/decode qua đúng một cặp
method (`ID.Uint64()` / `IDFromUint64(u)`), tầng `wire` giữ `VarintValue uint64` như cơ chế mã hóa;
(3) JSON decode của mọi ID là `dialect.ID` (int64 từ decimal text, chính xác tới ±2⁶³−1; trần 2^53
chỉ áp cho ID tự cấp). Kiểu được định nghĩa ở increment 2 (cùng lúc stamp vào `ir.TypeRef`),
increment 7 chuyển các doc JSON sang kiểu này. Không tách ba kiểu riêng cho ba miền — các miền
gặp nhau liên tục (mirror join, facts, validate) nên tách kiểu chỉ sinh conversion ở mọi biên.
8. **Vocabulary + sealed payloads — big-bang tầng kiểu (kể cả frontend AST)**: thiết kế hợp nhất chốt
   2026-12-29 sau audit Inc1–Inc6 (`docs/RESPONSIBILITY-AUDIT-20261229.md` mục Addendum): một
   primitive cho mỗi dạng quyết định (ordered rows cho quyết định có thứ tự ưu tiên; keyed handler
   cho kind rời nhau; array indexing cho ma trận đóng kín; func-table cho encoding), một vocabulary
   leaf duy nhất, sema quyết định → lower stamp → emit chỉ encode.
   **Quyết định frontend (chốt): giữ nguyên thuật toán lexer scanner + recursive-descent parser,
   chỉ viết lại tầng kiểu của frontend.** Lý do bằng chứng: lexer/parser hiện tại được pin bởi
   corpus differential 105/105 với V1, 66 AST goldens khớp bản V3 đóng băng, fuzz + invalid-pinned
   recovery tests và 23 probe literal I4P* — viết lại thuật toán quét/parse phải chứng minh lại toàn
   bộ các biên đó (tokenization, recovery counts, octal/raw-string semantics) mà không mua thêm gì về
   cấu trúc, vì phần rối nằm ở **tầng kiểu** (enum mirror, literal text) chứ không ở thuật toán quét.
   Escape hatch: nếu trong lúc chuyển tầng kiểu phát hiện logic parser tự thân rối quá mức chuyển cơ
   học (không phải đổi tên kiểu/vocab), dừng lại và báo cáo để chốt lại — không tự ý viết lại parser.
   Nội dung:
   - Mọi enum dùng chung về leaf `dialect` (vốn đã sở hữu opcode/carrier/LiteralKind/ScalarKind):
     `ir.HeaderKind` → `dialect.HeaderKind` (+`AllHeaderKinds`), `ast.BinaryOp`/`ast.UnaryOp`/`ast.AssignOp`/
     `GenericFamily`/`AliasOp` và các mirror phía `ir` → `dialect.BinaryOp`…; xóa toàn bộ mirror enum,
     `familyName`, `assignBaseTable`. (`contract` chỉ giữ primitive generic + diag — sửa quyết định
     Inc3-perf ghi ở inc9 cũ: leaf đúng là `dialect` vì đây là từ vựng ngôn ngữ/wire do dialect sở hữu,
     mọi package cần nó đều đã import dialect).
   - `dialect.LiteralValue` hết god-struct 12 field (đúng mẫu AGENTS cấm cho Ref): envelope
     `{Kind, Lit}` + sealed payload theo kind (`IntLit{I64,I64OK,Dec,DecOK}`, `FloatLit{...}`,
     `StringLit`, `RuneLit`, `BoolLit`, `ColorLit`, `ImagLit`, `NilLit`); parse điểm duy nhất giữ
     nguyên ở `frontend/ast.ParseLiteralValue`.
   - `ir.TypeRef` hết hai nguồn sự thật: xóa `SymbolID`/`HasSymbol`/`Name` trên envelope; identity
     vào payload `NamedType{Symbol sema.SymbolID, Name string (chỉ để hiển thị)}`, wire identity chỉ
     còn `IDs` (storage/declared/return). Xóa reverse-map `numToSym`/`symbolOf` ở emit — tuple
     detection đọc payload trực tiếp.
   - AST goldens: cập nhật trong cùng commit kèm diff có chủ đích (JSON shape của AST đổi theo kiểu
     mới); cổng thật là corpus differential + parser/invalid tests + literal truth-table tests,
     không phải golden cũ (golden là pin hình thái, không phải pin ngữ nghĩa).
   - Tách file bị đụng bởi thay đổi kiểu: nhóm header rows của `sema/check.go` (đã phình 817→941 sau
     Inc3) ra `check_header.go`; `frontend/lexer.go` (670) chỉ tách scanner helpers (number/string)
     khi thực sự chạm vào, không refactor lan man.
   **Cổng:** `go test ./compiler/...` 18 package ok + vet/gofmt; corpus differential 105/105;
   census đủ 6 project 0 diag deterministic; field-diff fish-it không hồi quy so baseline Inc7
   (assemblies=23 graphs=500 manifest=462).
   **DONE (2026-12-29)**: enum dùng chung về `dialect/vocab.go` (`HeaderKind` giữ tên cũ thay vì
   đổi thành `DeclKind` như dự thảo — tên là hợp đồng của bảng Inc3; `BinaryOp`/`UnaryOp`/`AssignOp`/
   `GenericFamily`/`AliasOp` + const unary đổi tên `Unary*` trong dialect để khỏi đè opcode handle
   `OpNot`); `ast`/`ir` chỉ còn alias re-export, `AssignOp.Binary()` chuyển về dialect (xóa mirror
   phía ast). `dialect.LiteralValue` sealed envelope `{Kind, Lit}` + 8 payload theo kind + accessor
   (`Int64()`/`Float64()`/`DecimalOf()`…); `frontend/ast.ParseLiteralValue` là điểm parse duy nhất,
   `dialectKindOf` bị xóa (ast.LiteralKind nay là alias của dialect.LiteralKind). `ir.TypeRef` 6 field
   (ratchet 9→6): envelope chỉ còn Class/Carrier/Scalar/ColorCarrier/IDs/Payload; named identity ở
   `NamedTypePayload{Symbol, Name}`; `HeaderDecl` thêm `Symbol sema.SymbolID` (ratchet 8→9) do lower
   stamp, emit xóa `numToSym`/`symbolOf`/`symByID`/`tupleSyms` — tuple detection đọc payload.
   Thuật toán lexer/parser **giữ nguyên** (escape hatch không kích hoạt); AST goldens không đổi một
   byte nào (alias giữ nguyên JSON shape — cổng corpus differential xanh là bằng chứng). Archguard
   thêm `TestVocabularySingleOwner` cấm định nghĩa lại enum dùng chung ngoài `dialect/vocab.go`.
   `sema/check.go` 941→755 dòng: header rows + `HeaderDeclKinds` + `checkHeaderDecl` chuyển nguyên
   vẹn sang `sema/check_header.go` (192 dòng). Ratchet: `dialect.LiteralValue` 12→2, `ir.TypeRef` 9→6,
   `ir.HeaderDecl` 8→9. Cổng thật: `go test ./compiler/... -count=1` 18 package ok, vet/gofmt sạch,
   census đủ 6 project 0 diag deterministic (pvz 330/331, fishit 536/537, digapet 256/257,
   lethalrun 115/116, plantsvspet 118/119, stealapet 319/320), field-diff fish-it trên cùng stock
   output với mốc đo lại Inc0: assemblies=22 graphs=500 manifest=462 (Inc7 ghi 23 trên thư mục
   stock output đã regenerate — không hồi quy), bench `EmitPipeline` các lần đo đơn lẻ
   0.84–1.01 ms/op (allocs/op hằng định 5691; tải máy dao động ±20% như đã ghi ở Inc5/Inc6).
9. **Một chủ cho dispatch + emit thuần encode**: phần hành vi còn sót của hướng hợp nhất — mỗi dạng
   quyết định đúng một primitive, xóa các lớp gián tiếp/trá hình sinh ra ở Inc3/Inc5/Inc6:
   - Keyed handler dùng chung: thêm helper keyed-table vào `contract` (builder + lookup + exhaustiveness
     test helper); ba bảng header (sema/lower/emit-assembly) bỏ wrapper tự chế `{Kind, Row}` và 3 vòng
     collect giống hệt nhau (`sema/check_header.go` headerCheckRows keyed bằng chuỗi `"Func"/"Event"…` →
     keyed bằng `dialect.HeaderKind` qua classifier decl→kind đặt ở `ast`, chủ sở hữu của decl types).
   - Stage dispatch exhaustiveness: mọi IR stmt/expr Kind và sema Ref payload kind phải có handler ở
     lower + emit (+ facts walker); archguard liệt kê set-equality trên cùng enum `dialect` (không còn
     đếm-theo-tên như hiện tại phía sema).
   - Carrier encoding là func-table thật: bảng chứa **hàm** encode/decode trực tiếp thay vì enum
     `encodePlan`/`castLitAction`/`enumDecodeAction` rồi switch lại (`emit/carrier_behavior.go`);
     sema sở hữu cast action (keep/zero/encode-target) và stamp vào Ref payload lúc check — emit xóa
     `castLitSpecialTable`/`litCarrierByKind` tự phân loại song song (hiện là hai chủ cho một quyết định).
   - Emit không tra tên nữa theo **tầng purity đã chốt khi làm** (thay cho đích stamp-toàn-bộ ban đầu):
     `Alloc`/`Mirror`/snapshot rời khỏi `emit.Deps` (còn `Reg` oracle + `GraphID`/`DisplayPath` +
     hai bool editor); mọi lookup số qua method của Registry (`PropBinding` không tham số allocator,
     `APIID`, `EventIDByName`, `DerivedByID`, `IDFor`, `StableID`); session gắn allocator vào registry
     (`AttachAllocator`). Stamp prop/event/API ID vào IR payloads và loại hẳn `Reg` khỏi emit là
     quyết định mở sau Inc9, không nhồi vào increment này.
   - Generics registration thành pha nội bộ của emit (collect từ stamped TypeRefs rồi encode trong cùng
     entry point), xóa điểm gọi `emit.PreRegisterGenerics` riêng ở session và field `Deps.Generics`.
   - Emit operators: bảng đóng kín chuyển sang array indexing theo `dialect.BinaryOp`/`AssignOp`
     (enum dày đặc, O(1)) thay 5 vòng linear-search tự chế; xóa mirror `assignBaseTable` (đã thừa sau Inc8).
   **Cổng:** như Inc8; field-diff không hồi quy (cụm event-binding trong graphs=500 được phép giảm
   nếu stamp event ID sửa đúng — ghi số thật trước/sau, không bắt buộc giảm trong increment này).
   **DONE (2026-12-29, hai commit `26175ad` inc9a + inc9b)**: (9a) `contract.KeyedTable` dùng chung;
   ba bảng header chuyển keyed bằng `dialect.HeaderKind` qua `ast.DeclKindOf` (sema bỏ key chuỗi,
   GraphDecl giữ fallback row riêng), 3 wrapper + 3 vòng collect biến mất; generics collect thành
   pha nội bộ của emit (`collectHeaderGenerics` walk payload TypeRefs — `PreRegisterGenerics`,
   `genericCollectRows`, `Deps.Generics` và lời gọi ở session đều xóa); emit operators chuyển sang
   array indexing theo enum dày đặc, `assignBaseTable` xóa nhờ `dialect.AssignOp.Binary()`;
   archguard `TestEmitKindDispatchExhaustiveness`/`TestFactsPayloadDispatchExhaustiveness` quét
   case labels của emit + facts so với `ir.AllStmtKinds`/`AllExprKinds` và danh sách payload.
   (9b) Carrier encode/enum-decode thành func-table thật (xóa `encodePlan`→switch và
   `enumDecodeAction`→switch); sema sở hữu cast action — `Registry.litCastAction` stamp vào
   `Resolved.LitCast` rồi `ir.CastPayload.LitAction` (kèm `HasLitCast`/`HasLitAction` cho literal
   và nil), emit chỉ thực thi (xóa `castLitSpecialTable`/`castLitDefaultMode`/`litCarrierByKind`
   phía emit; test pin `TestLitCastAction` ở sema + các ô I5P* ở emit giữ nguyên kết quả);
   identity theo tầng purity: Registry giữ allocator+mirror và expose oracle methods,
   `emit.Deps` còn `Reg` + `GraphID`/`DisplayPath` + `HasEditor`/`TupleAssembly`
   (ratchet 7→6 sau khi Generics rời đi ở 9a), DAG emit bỏ cạnh `alloc`/`toolchain`,
   archguard `TestEmitIdentityOracleOnly` cấm selector bảng mirror trong emit.
   Ratchet mới: `contract.KeyedRow`=2, `contract.KeyedTable`=2, `ir.CastPayload` 2→4,
   `sema.Resolved` 7→9, `sema.Registry` 11→12; xóa ratchet của 9 struct wrapper đã chết.
   Cổng thật: `go test ./compiler/... -count=1` 18 package ok, vet/gofmt sạch; census đủ 6 project
   0 diag deterministic (pvz 331/332 — cây PVZ thêm file Compensation untracked trong phiên và
   đạt sạch ở lần đo cuối, fishit 536/537, digapet 256/257, lethalrun 115/116, plantsvspet 118/119,
   stealapet 319/320); field-diff fish-it trên cùng stock output `fishit-real2`:
   assemblies=22 graphs=500 manifest=462 — không hồi quy; bench `EmitPipeline` A/B xen kẽ cùng máy
   với cây inc9a (worktree `26175ad`, 3 vòng 200ms): median inc9b ~0.912 ms/op vs inc9a ~0.909 ms/op
   (+0.3%, trong nhiễu tải) — không hồi quy.
10. **Băm file god còn lại + cổng đo lường + đóng Phase 8R**: phần cơ học thuần, làm cuối khi cơ chế đã ổn:
    - `sema/check.go` (còn lại sau Inc8) → walker/scope/output-buffer/result tách file;
      `sema/assign.go` (635) → assign / nominal / entity-view;
      `assembly/dependency.go` (638) → index/graphrow/manifest;
      `validate/resolve.go` (525) → load/tables/merge/aliases;
      `toolchain/editor.go` (374) fingerprint walker tách khỏi snapshot parse (đã có descriptor từ Inc7).
      Điều kiện làm: chỉ tách file, không đổi hành vi; census + field-diff đứng nguyên từng commit tách.
    - Wire schema probe gate: test đi qua toàn bộ output của `lab/stock-oracle/expected` và stock outputs
      của 6 project (env-gated), assert decode không field lạ nào (`Msg.U` rỗng) — schema drift lộ ngay
      thay vì chờ field-diff.
    - Bench e2e: `BenchmarkCompile` trong `session` trên project fixture nhỏ (testdata mini), ghi baseline
      vào census doc; từ đây cổng regression >5% đo trên bench này thay cho proxy census.
    - Sửa `lab/stock-oracle/gen_seeds.py` đã rot (tham chiếu `compiler/testdata/corpus` không còn tồn tại —
      ghi nhận từ Inc0) và regenerate `seeds.json` + expected matrix bằng `run.sh`; dọn các probe dir tạm
      còn sót ngoài repo (mọi fixture có giá trị đã nằm trong `lab/stock-oracle/fixtures/I0P*`/`I4P*`/`I5P*`/`I6P*`).
    - Đóng Phase 8R: cập nhật FEATURE-MATRIX ghi chú các row `sema-*`/`emit-*`/`parity-comparator` theo thiết
      kế hợp nhất; Phase 8 cutover (field-diff đủ 6 project, khôi phục CI, dọn vật lý) chạy sau khi 8R đóng,
      không gộp vào increment này.
    **Cổng đóng 8R:** như trên + field-diff đủ 6 project vs stock đã chạy một lượt và ghi số vào
    `docs/PHASE8-CENSUS.md` (giảm từ 23/500/462 là mục tiêu của Phase 8 cutover, không phải của 8R).
    **DONE (2026-12-29, ba commit `41fc25f` inc10a + `785d962` inc10b + đóng gói này)**: 10a băm file
    cơ học theo domain (check/assign/dependency/resolve splits + emit generics + fingerprint rename;
    lexer giữ nguyên một scanner). 10b sửa lab SOT (gen_seeds về layout corpus_v1 + LAB_REF đủ
    I4P* + fail-fast, stock discovery bỏ đường dẫn 1.12.0 đã biến mất, catalog/pins tái sinh theo
    binary hiện tại — 94 codes không đổi, chỉ pins đổi), tái sinh đủ 187 seed rows + materialize
    expected outputs dưới surrogate names (blob names gốc vượt giới hạn đường dẫn Windows),
    0 thay đổi ngữ nghĩa so với matrix cũ 80 rows; schema gate `parity.UnknownFields` luôn-chạy
    trên lab (187/187 claimed, đối chiếu fileCount) và hard-fail trong
    `TestRealProjectStockCompare`; `BenchmarkCompile` hermetic trong session (baseline
    ~14.1 ms/op, 121384 allocs/op) làm cổng >5%. 10c reconciliation docs: banner SUPERSEDED cho
    HANDOFF-INC1/INC8 và audit Inc0, mục baseline cũ trong roadmap thay bằng pointer về census.
    Cổng thật: `go test ./compiler/... -count=1` 18 package ok, vet/gofmt sạch; census đủ 6 project
    0 diag deterministic (pvz 332/333, fishit 536/537, digapet 256/257, lethalrun 115/116,
    plantsvspet 118/119, stealapet 319/320); field-diff fish-it trên cùng stock output
    `fishit-real2`: assemblies=22 graphs=500 manifest=462, gaps=0 — không hồi quy.
    **Phase 8R đóng tại đây.** Việc còn lại thuộc Phase 8 cutover (field-diff đủ 6 project để giảm
    22/500/462, bench tổng thể, khôi phục CI, dọn vật lý) rồi Phase 9 deferred seams.

### Quan hệ với Phase 8 (cutover) và Phase 9

- Phase 8 không bị thay thế: field-diff đủ 6 project, bench tổng thể, khôi phục CI, dọn vật lý vẫn là cổng
  cutover cuối. 8R xen vào trước khi cutover đóng: increment 0 chạy field-diff fish-it làm mốc; increment 2
  (đụng wire identity) bắt buộc field-diff lại ngay trong increment đó; các increment còn lại dùng census +
  probe truth tables làm cổng, field-diff toàn bộ 6 project chạy khi 8R đóng.
- Phase 9 (cache/incremental/parallel/daemon/studiowrap) giữ nguyên sau cutover; lưu ý increment 2 của 8R
  (ID đã stamp trong IR, không resolve lại ở emit) làm L2 per-graph cache của Phase 9 có ngữ nghĩa rõ hơn —
  không đổi thiết kế Phase 9, chỉ ghi nhận điểm nối.

**Cổng của từng increment 8R:** fixture đỏ theo rule ID trước → implement → xóa đường cũ → truth table probe
liên quan xanh 100% → census không hồi quy so baseline (fish-it 0/537 bắt buộc; các project khác không tăng diag)
→ `go test ./compiler/... -count=1` + vet xanh → cập nhật matrix/engram cùng commit. Regression bench >5%
phải có lý do văn bản trong commit.

## Phase 9 — Deferred seams: cache/blob, incremental, parallel, daemon (sau cutover)

Thiết kế theo `archived/agents-v2.5/DESIGN-BIGBANG.md` §7 + bằng chứng V1 (`internal/incremental` 787 LOC,
cache L3 + `cmd/fccache`, `internal/filelock`, `internal/parallel`, `internal/studiowrap`).
Nguyên tắc xuyên suốt: mọi thứ dưới đây nằm ở `session` trở lên; core thuần (archguard cấm IO/spawn)
là điều kiện tiên quyết đã giữ từ Phase 1, nên các mục này là thêm package ở seam có sẵn, không sửa lõi.
Thứ tự increment:

1. **Store + khóa cache** (chia nhỏ theo độ đúng đắn giảm dần, lệch thứ tự chữ
   ban đầu kèm lý do tại đây): key suy từ dữ liệu tất định
   `(Generation.Digest, source digest, allocator seed)` — allocator keyed-hash
   thuần-tập-đanh-tính (D1) làm ID ổn định không phụ thuộc thứ tự nên cache
   per-graph có ý nghĩa thật.
   - **9.1a Store nền tảng**: package `internal/blobstore` (leaf stdlib-only,
     mẫu V2 `blobstore` D-057 + V1 `blobcodec.DiskCache`): entry một-blob
     content-keyed, framing integrity SHA-256 fail-closed, publish nguyên tử
     bằng stage+rename dưới try-lock (entry bận thì skip, không block compile),
     purge tuổi+quota (`Maintain`: hết hạn trước, vượt quota xoá cũ nhất,
     bỏ qua grace window + entry đang khoá). CLI qua `fccompile cache
     stats|purge` (một binary; bề mặt Studio sau này gọi thư viện).
   - **9.1b L3 exact-bundle — DONE 2026-12-29** (làm trước L1/L2 vì đúng đắn trivially với
     kiến trúc hiện tại): key gồm semantic digest + snapshot digest + mode/gate
     + phiên bản format/allocator; hit dựng lại Bundle + ReturnOracle không
     compile. Invariant: output có cache ≡ không cache từng byte.
   - **9.1c L2 per-graph — DONE rồi GỠ 2026-12-29 sau đo bước 0 của mục 2**:
     bản đầu cache lowered IR bằng gob theo interface-digest; đo trên LethalRun
     cho thấy gob encode/decode đắt hơn phần lower tiết kiệm được (cold +770ms,
     đường L2-hit vẫn chậm hơn no-cache ~490ms) → đã gỡ bỏ, giữ L3. Hướng
     per-graph còn lại thuộc mục 2 (state trong RAM cho daemon) hoặc wire-level
     disk cache nếu batch-compile lớn cho thấy đáng.
   - **L1 parse cache: hoãn** chờ profiling cho thấy parse chiếm tỷ lệ đáng kể
     (AST codec + bind lại FileID là chi phí chính, lợi ích chưa đo).
2. **Incremental** (đo bước 0 ngày 2026-12-29 trên bản sao LethalRun, 115 files):
   full compile trong session ~830ms theo stage — validate 22%, materialize 18%,
   check 13%, intern 10%, lower 10%, emit-graphs 12%, graphrow 7%, parse 6%;
   L3 hit đưa wall-clock xuống ~170ms. Hướng còn lại là **state trong RAM cho
   daemon (mục 5)**: giữ AST/IR/facts/verdicts của snapshot trước, tính
   affected-set từ dep closure (module imports + symbol đã dùng suy từ `Ref`
   payloads của sema), chỉ lower/emit/graphrow/validate lại phần bị ảnh hưởng
   và tái dùng IR trong RAM cho phần còn lại — không codec đĩa. Đơn vị là một
   graph; closure của graph = module imports + symbol đã dùng. Incremental
   checking thật (bỏ check cho file không đổi) chỉ xét lại khi profiling daemon
   cho thấy check là cổ chai đo được.
3. **Parallel — DONE phần đầu 2026-12-29**: `internal/parallel` port theo mẫu V1 (pool claim
   nguyên tử, mặc định 4 workers theo số đo PVZ của V1, caller sở hữu per-index slots và merge
   theo thứ tự canonical). Đã song song hoá: session `parseAll`, `lower.LowerProject` (lowerer +
   Bag riêng theo file trên index read-only dùng chung), `assembly.WriteBundle` staged writes,
   `validate` vòng `checkGraph` theo graph (wave 1: −10–14%). Wave 2 cùng ngày, sau khi audit
   state từng stage: `emit.EmitGraphs` (builder clone dùng chung index read-only, anonFuncs là
   state tạm theo graph), validate decode loop + ScriptDepend loop (slots + Bag riêng, merge
   sorted-gid), `assembly.Materialize` encode/naming (merge giữ ngữ nghĩa fail-đầu-tiên-theo-
   thứ-tự-input). Đo cold no-cache 6 project: wave2 giảm thêm ~25% so với wave1, tổng −32..37%
   so với bản trước parallel (PVZ 3.15s→2.16s, DigAPet 3.03s→1.91s, StealAPet 2.48s→1.67s;
   output byte-identical từng wave). Còn tuần tự (audit đã kết luận khó/nguy hiểm): check + intern
   (whole-program state của sema), validate `loadAssemblies` (ghi bảng symbol), graphrow +
   `ValidateRows` ở session/assembly (đợt 3 rút gọn: chủ dự án chốt hoãn — xem Phase 10),
   `EmitAssemblies` (0.2%, bỏ qua).
   Row matrix `seam-parallel` → ported cùng commit wave 1.
4. **Backend public API — DONE 2026-12-29** (9.4a identity core `8e2a563` + 9.4b adapter):
   `internal/backend` một package sở hữu identity/proof (`BundleIdentity` hash namespace riêng
   `bundle-identity-v1` trên cùng part-list `Generation.IdentityParts` với L3 cache key — key cũ
   giữ nguyên bytes), `LoadInputs` (gom toàn bộ glue load từ cmd: resolve release, mirror/editor/libs,
   walk Assets), `Backend.Compile` → `VerifiedBundle` (identity + proof + validation + diagnostics),
   `Publish` (verify proof rồi `assembly.WriteBundle` nguyên tử). `cmd/fccompile` thành thin shell
   (~190 dòng, chủ yếu cache admin); vòng ghi file tay bị xoá — `WriteBundle` cuối cùng có caller
   production. Lệch V1 có chủ ý: không field Debug/Optimize/dialect-profile (dialect cố định OB56),
   không port máy móc parity của backend V1 (`ReturnOracle` thay thế). Binary A/B byte-identical
   6 project, nhanh hơn nhờ publish nguyên tử song song. Hoãn: migrate census harness sang
   `LoadInputs` (harness hiện bỏ editorStable — để Phase 10 audit).
5. **Daemon / hot-reload — DEFER sau Phase 10 (chốt 2026-12-29)**: không có client sống lâu
   (Studio/studiowrap đều invoke từng lần build), `IncrementalState` sẽ bị thiết kế lại bởi
   đại tu API của Phase 10, và CLI+L3 đã nhanh khi không đổi. Chuyển xuống phase QoL sau
   Phase 10 nếu lúc đó còn nhu cầu đo được. Row matrix `seam-daemon-hotreload` giữ deferred.
6. **Studiowrap slot mode — DONE 2026-12-29** (9.6a workers plumbing `57faf1a` + studiowrap):
   `internal/studiowrap` + `cmd/fcwrap`. Routing theo kind (env `FCC_BUILD_KIND`): publish/build
   luôn stock-direct, preview/editor vào mode `off|shadow|serve|dangerous` (serve là
   mặc định, `editor` là alias legacy được canonicalize về serve); mode `dangerous` mới cho phép
   thay slot publish nhưng đòi **hai công tắc** (mode + consent: `FC_WRAP_DANGEROUS=1` hoặc
   slot-local `dangerousEnabled:true` cạnh binary) và allowlist tường minh, telemetry gắn cờ. Flag lạ + delegate flags (`-k/-m/-c/-agent/-session/-beta`...) đi
   stock nguyên xi. Config Go-native: mặc định code ← file JSON (`.fcwrap.json` ở project root
   hoặc cạnh binary) ← dev flags `-fcwrap-*` (lớp CLI khi chạy tay); env chỉ còn bootstrap
   (`FC_WRAP_CONFIG`) + kill-switch rollback. Workers/cache/lock timeout/allowlist đều cấu hình
   được; `session.Request.Workers` luồn xuống parse/lower/emit/validate (output bất biến).
   Shadow: stock publish, mình compile phụ + `parity.Compare` (kèm `ReturnOracle` từ
   `VerifiedBundle`) + telemetry JSONL; editor: mình publish, lỗi thì fallback stock.
   Kiểm chứng binary với stock thật trên bản sao LethalRun: editor = output fccompile
   byte-identical; dangerous chỉ mở khi đủ hai khoá; shadow publish đúng cây stock vừa chạy
   (stock tự nó không tất định giữa hai lần chạy) và ghi diffs đúng lớp ledger đã biết.
   Sửa 2026-12-29 (chủ dự án): định nghĩa routing được khôi phục đúng nghĩa — serve/editor
   chỉ sở hữu luồng editor/debug (preview/editor: save UI, auto-save, play preview);
   publish/build chỉ qua mode `dangerous` (thử nghiệm publish bằng compiler mình), giữ
   nguyên hai khoá + allowlist + telemetry gắn cờ. Điểm nghẽn cũ là khoá env
   (`FC_WRAP_DANGEROUS=1`) không bấm được từ Studio desktop, nên consent thứ hai chuyển
   sang file máy cục bộ cạnh binary slot (`fcwrap.json`, trường `dangerousEnabled`,
   installer ghi một lần, không ghi đè, không commit được): intent (mode+allowlist) ở
   config project, consent ở máy. Env/dev-flag vẫn là đường tắt cho CLI chạy tay.
   app.asar giữ nguyên vai gắn nhãn `FCC_BUILD_KIND`, không bypass patch catalog.
   Giảm thiểu cùng ngày (chủ dự án): dangerous từ desktop chỉ cần **một file** — khi không
   có `.fcwrap.json` ở project, slot `fcwrap.json` chính là config được tìm thấy (mode +
   allowlist + `dangerousEnabled` cùng file, installer ghi sẵn cả ba trường); file ở
   project chỉ là surface override tuỳ chọn theo project, không bắt buộc.

**Cổng của mỗi mục:** output phải *không đổi* so với đường không cache/không parallel/đầy đủ
(invariant parity trên fixture của Phase 5–6) — cache/parallel chỉ được nhanh hơn, không được khác;
cải tiến hiệu năng phải có số bench trước/sau trong commit.

## Phase 10 — Tour đại tu theo package (sau khi Phase 9 đóng)

Quyết định 2026-12-29 (chủ dự án): Phase 10 đi theo **tour từng package** — mỗi trạm là
một increment đại tu trọn vẹn một package (hoặc cụm domain): được big-bang, rewrite,
di chuyển code và viết lại test *trong* package; mục tiêu là code sạch, dễ mở rộng và
bảo trì, tối giản hoá và — nơi có số đo — nhanh hơn. Audit nền tảng:
`docs/PHASE10-AUDIT.md` (10.0 DONE). Các mục backlog 10.1–10.6 đã xong được hấp thụ vào
trạm tương ứng bên dưới; 10.7–10.9 không còn là increment riêng mà nằm trong trạm của
package chúng thuộc về.

### Nguyên tắc xuyên tour

1. **Một câu hỏi, một chủ sở hữu** (luật AGENTS): mỗi trạm truy quét các chỗ đang có
   2–3 chủ sở hữu cùng trả lời một câu hỏi và gộp về một.
2. **Data thay code:** họ quyết định có thứ tự thành ordered rule table
   `Rule{ID, Why, Source}` (tiền lệ: sema storage/cast/op tables, parity
   `pathFoldRules`, `assignableRules`).
3. **Xoá concept hơn là thêm layer:** không abstraction/interface mới khi chưa có
   ≥2 implementation thật; ưu tiên cắt khái niệm thừa.
4. **File là chương:** một file một mối quan tâm, cỡ ~300–500 dòng; god-file được tách.
5. **Test pin behavior, không pin API nội bộ:** helper chỉ test dùng thì unexport
   (white-box) hoặc xoá.

### Hàng rào

- Contract liên-package đóng băng trong từng trạm (package khác chỉ sửa call-site cơ
  học); test của package khác và các cổng ngoài (stock oracle, census) là bất khả xâm
  phạm. Output mặc định byte-identical trên 6 project thật; đổi behavior phải khai row
  `intentional-delta` trước.
- **Không làm dù được phép big-bang:** query-driven checker (số đo bước 0 không ủng
  hộ); đổi wire representation khỏi map (rủi ro vào phần được stock pin từng byte,
  bằng chứng perf chưa đủ — wire chỉ ăn allocation wins).
- Thuật toán lexer/parser giữ nguyên; `archived/` đóng băng evidence.

### SOT hoá đã lên lịch trong tour

- Manifest schema một type duy nhất (validate bỏ `manifestDoc` riêng, dùng
  `assembly.ScriptManifest`).
- Path canonical key một chủ sở hữu (assembly) cho parity/validate tiêu thụ.
- Header-kind universe một nguồn (ir) cho ba header tables tự định nghĩa payload riêng.
- Đã xong trước tour: blob decode về `wire` (10.4), snapshot digest về `source` (9.4),
  set-digest về `source.DigestFiles` (10.2).

### Các trạm tour

- **T1 contract + dialect**: gộp họ Row (`keyed.go` → `rule.go`), tỉa vocabulary thừa.
- **T2 wire**: allocation wins của codec (pre-size), giữ representation map.
- **T3 source + alloc + toolchain**: source đã xong ở 10.2, alloc ở 10.1; toolchain
  tách decode khỏi dựng bảng ở `ParseMirror`/`ParseEditorSnapshot`.
- **T4 frontend — DONE 2026-12-29**: xoá `KeywordText` (pin completeness viết lại qua `String()`), hạ cấp `lookupKeyword`/`eosCapable`/`isLiteral` về nội bộ (gộp hai bản lookupKeyword trùng), preallocate token slice. Thuật toán giữ nguyên.
- **T5 sema — DONE 2026-12-29**: toàn bộ suite chuyển white-box (18 file), 13 funcs +
  type `defaultGuard` hạ unexported (exported funcs 152→139); mổ `Registry` god-struct
  hoãn sang lần quay lại sema (rủi ro/đổi-được thấp). (10.6 assignable rule table đã xong.)
- **T6 ir — DONE 2026-12-29**: `MemberPayload` 12 fields (sát trần, stamp theo từng
  RefKind) gom thành ba struct con theo họ — `PropStamp`/`ReceiverStamp`/`EditorStamp`
  với presence bằng nil thay cho cặp `Has*` (7 fields, ratchet hạ trần kèm entry mới);
  các payload khác giữ nguyên sealed-pay-per-kind như cũ.
- **T7 lower — DONE (verdict) 2026-12-29**: số đo 246 dòng của `eventListener` là artifact
  của bảng `headerRows` nằm liền sau (hàm thật ~48 dòng); `expr` là dispatch switch thuần
  — không tách pha vô ích. Chỉ strip phase-tags trong comment lower. Chi tiết ở audit.
- **T8 emit — DONE 2026-12-29**: `EmitAssemblies` song song hoá bằng per-file builder clone (state curPath/assemblyTypes/Bag), giữ sort-by-path đầu ra.
- **T9 assembly — DONE 2026-12-29**: `GraphRow` trích `rowSets`+`addFacts`/`addProperty` (bỏ closures dùng chung), dedupe về `slices.Compact`; vòng graphrow trong session song song hoá (slots, merge theo thứ tự graph).
- **T10 validate — DONE 2026-12-29**: validate dùng `assembly.ScriptManifest`/
  `DependencyRow` (xoá `manifestDoc`/`manifestRow` trùng); `genericDeclarationName`
  trùng lặp gộp về `wire.GenericDeclarationName`; `loadAssemblies` song song hoá pha
  decode (slots theo tên đã sort, merge bảng tuần tự giữ ngữ nghĩa first-wins).
- **T11 parity — DONE 2026-12-29**: mức C đã lưu engram hoàn thành — decode-once
  (`decodedBundle` dùng chung binder/witness/compare), manifest schema về
  `assembly.ScriptManifest`, `Report` typed diffs với accessors giữ nguyên chuỗi cũ.
- **T12 session + backend + studiowrap — DONE 2026-12-29**: routing studiowrap tách thành
  hàm thuần `resolveRoute`/`modeStockReason` có table test; AGENTS.md drift sửa (sơ đồ
  cấu trúc + câu deferred-seam lỗi thời). Sau đó (2026-12-29) gộp binary như V1:
  `fccompile` duy nhất tự nhận diện slot argv/`wrap` subcommand, xoá `cmd/fcwrap`;
  stock discovery ưu tiên `.real.exe` cạnh binary trong slot.
  cấu trúc + câu deferred-seam lỗi thời). Seam IncrementalState đã có sẵn từ pipeline
  stages (10.5), daemon vẫn hoãn sau phase này.

Đã xong trước khi tour hoá (giữ nguyên giá trị, không làm lại): 10.1 xoá chết đợt 1,
10.2 Snapshot nối vào backend, 10.3 validate tách pha + gộp walkCallers, 10.4 parity
tách file + `pathFoldRules`, 10.5 session pipeline stages, 10.6 assignable rule table.

**Cổng của mỗi trạm:** full suite + census 6 project, output byte-identical, ghi LOC
trước/sau + số đo perf (nếu có) trong commit. Cổng của phase: toàn bộ tour xong, số
LOC + exported-surface before/after tổng hợp trong audit doc.

## Phase 11 — app.asar × compiler pairing + tự sinh EditorGenLib

Quyết định 2026-12-30: Phase 11 là phase điều tra và khoá contract giữa app.asar với
compiler trước khi rework editor guard. Phần tự-sinh-EditorGenLib gốc giữ nguyên là
11.3/11.4 bên dưới, đặt sau khi chuỗi label và vòng đời EditorGen đã được chứng minh.

- **11.0 Baseline/inventory — DONE 2026-12-30** (`docs/PHASE11-BASELINE.md`): chốt HEAD,
  hash hai frozen baselines (new `32d0f0d4…` 1.20.4825069, old `50f8678c…` 1.20.4813431),
  catalog (38 specs, 25 selected production khớp bộ selected), candidate đang cài khớp
  rebuild từ stock thật, AST inventory toàn bộ caller tới Compile/CompileInternal/
  GenerateEditorLib trong frozen stocks, producer/input của GenerateSymbolFile,
  randomness inventory, dedupe-key + log timing thực tế, trạng thái slot lúc đo
  (quan trọng: slot hiện chứa stock, chưa arm wrapper — xem baseline §2).
  Vá kèm phát hiện trong lúc đo: asar parity pin cũ bị bỏ lại sau fix publish-route
  (`eb16965`, asar tests 61/61 xanh sau re-pin).
- **11.1 Chứng minh publish-label chain end-to-end — bằng chứng động phần lớn DONE
  2026-12-30**: sau reinstall stock 4830487, các run thật trên PVZ cho thấy
  Publish (14:01 local) và ExportPackage/prebuild (14:04) tới wrapper với
  `kind=publish/build` + `purpose` tương ứng + `editorDigest`, đều `stock-direct`
  (argv có `-c` nên delegate ở tầng parse `delegate-token:-c` trước khi tới
  `resolveRoute`; trace trống đúng quy ước `-c`). Run/preview và editor/project-load
  đã có bằng chứng từ 11.2/11.5. Autosave: candidate đang cài **không** chứa
  `ui-autosave-no-compile` (trial, chưa selected; marker `__fcAutosaveCompile`
  vắng trong cả candidate lẫn stock) — các đợt editor-compile nền cách ~10 phút
  trong telemetry/dedupe là đường autosave contextless→`editor` chạy thật, thường
  L3-hit 35–58ms nên không hiện foreground. Contextless ngoài Studio (gọi thẳng
  binary không env, vd repro CLI 13:36) được wrapper serve ở mode serve
  (`resolveRoute` nhánh kind rỗng) — quyết định giữ/siết thuộc 11.6. Còn thiếu
  bằng chứng động riêng cho manual-direct và CheckWords (cùng default
  contextless→`editor` theo tĩnh).
- **11.2 Observatory EditorGenLib — DONE (hạ tầng + baseline log) 2026-12-30**:
  trial spec `trial-editorgen-timing` (đo từng generator con, strict-build cả hai
  baseline + chained sau publish-route), telemetry wrapper ghi purpose/trace,
  watcher editorGen + công cụ join; baseline log thật 1.014 lần regen
  (median 64ms, p90 1.035ms). Số per-generator chờ một phiên editor với trial
  được cài (phiên thật 30/12 đã chạy: header generation vài ms, Enums lạnh
  232–453ms rồi ấm ~3ms, đuôi ghi file 65–92ms ấm / ~1s lạnh; khoảng trống 2s
  cạnh nút Run nằm ở SaveProject/phases trước compile chứ không phải regen hay
  compiler) — xem `docs/PHASE11-OBSERVATORY.md`. Manh mối slot: hook tự cài lúc
  commit ghi lại cả hai binary (10:38:52 khớp commit `34ee50c`, lặp lại 10:51:11);
  việc `fccompile_external.exe` mất khoảng 09:56–10:19 chưa rõ thủ phạm, watcher còn chạy.
- **11.3 Ma trận regen — DONE phần quyết định 2026-12-30** (`docs/PHASE11-REGEN-MATRIX.md`):
  phiên 11.2 cho 5 kịch bản (cold load, Run sau load, sửa+save+Run, reopen
  project, editor-compile no-op) cộng hai storm import thật (11:02:33 và
  11:06:05, tổng 78 regen/0 spawn) và cặp preview 11:14:32/11:14:46: bốn file
  `.fcc` byte-identical qua mọi regen; trong storm churn duy nhất là tập
  item của `EResPrefab` chỉ giảm đơn điệu 223→145, không thêm item, ID
  `-673074` và `NameSpace.Name` ổn định; đến 11:14 toàn bộ giá trị item của
  UI resource enums chuyển từ placeholder (blank/0) sang giá trị thật
  (374 leaf) — producer collection/registration state chứ không phải random
  ID. Cặp Run thứ hai lúc 11:14 vẫn spawn (dedupe bị regen vô hiệu) nhưng
  emitMs 1377→50ms khớp L3 hit. Kịch bản tay thêm/xoá từng loại symbol và
  đổi tên project quyết định skip (lý do trong ma trận; watcher + diff vẫn
  armed cho thay đổi phát sinh cơ hội). Hạ tầng:
  `scripts/p11-symbol-watch.ps1`, `p11-symbol-diff.py`.
- **11.4 Identity quyết định — DONE 2026-12-30 (hybrid)** (`docs/PHASE11-IDENTITY.md`):
  compiler canonical hoá duy nhất hậu tố registration của Res (không tiêu thụ
  graph ID của snapshot — an toàn đã chứng minh bằng caller grep),
  `SemanticDigest` nay tách khỏi strict `Digest` ở tầng generation; ERes enum
  IDs giữ strict phía compiler vì chúng vào wire qua `joinEditorWireIDs`, việc
  ổn định thuộc app.asar (`editorgen-stable-ids`, giữ nguyên cơ chế, nay warn
  khi bail-out); producer completeness (tập/giá trị item) giữ strict cố ý —
  L3 miss là đúng. Tự sinh headless bị bác bỏ (manager state trong RAM).
  Kiểm chứng: test đỏ→xanh mới, probe 37 snapshot thật phân biệt trọn vẹn,
  strict-build hai baseline sạch, parity pin re-pin `7cbca5a0…`.
- **11.5 Pairing protocol — DONE 2026-12-30** (`docs/PHASE11-PAIRING.md`): env vào
  chốt đủ kind/purpose/**traceId tự mint ở compile-dedupe** (caller và quy ước
  `-c` được tôn trọng)/**`FCC_EDITORGEN_DIGEST`** tính tại spawn thay vai trò
  boolean ready cho join (ready vẫn gửi cho tương thích); spawn log kèm
  trace/editor/per-part summary để truy nguyên nhân key đổi; telemetry wrapper
  thêm `editorDigest`, **`cache` hit/miss/disabled như sự kiện ghi lại** từ
  `session.Result.CacheHit`, `sources`, `diagErrors`. Recording-only, routing
  và key derivation không đổi. Kiểm chứng: test đỏ→xanh ba tầng, asar 63/63,
  Go các package liên quan xanh + vet. App.asar cài đặt cần restart Studio.
- **11.6 Editor guard rework — DONE 2026-12-30** (`docs/PHASE11-GUARD.md`,
  mô hình build EditorGen chốt ở `docs/PHASE11-EDITORGEN.md`): publish/build
  mặc định stock và dangerous consent một-file ở slot **giữ nguyên** (đã chứng
  minh động ở 11.1); contextless serve ở wrapper **giữ tường minh** theo quyết
  định 30/12; autosave chuyển sang **smart guard** (`ui-save-compile-guard` vào
  production cả hai phía v1/v2 — skip khi save không dirty file script-affecting,
  fallback stock khi không đọc được dirty state; suppress vô điều kiện giữ dạng
  trial opt-in); loader-sync `_patchmods` **gộp vào installer** (`Invoke-AsarInstall`
  sync + hash-verify ngay sau khi apply asar, fail nếu lệch) — trước đó runtime
  là deployable thứ hai dễ quên. Gate: smart guard strict-build sạch trên cả ba
  baseline đóng băng, parity pin re-pin `3b664751…`.

Gate của phase: ma trận caller bao phủ 100% đường compile; không còn đường publish
contextless mơ hồ; no-op regen không làm L3 miss không giải thích được; publish/build
mặc định vẫn stock trừ dangerous tường minh; mọi thay đổi guard có test trên app.asar
build từ đúng stock hash đã pin.

**Trạng thái đóng phase (2026-12-30): đạt phần quyết định, chuyển Phase 12.**
`install:studio` từ HEAD `cb4f84a` xanh cả ba deployable (candidate
`8ed00f03…`, slot wrapper `68c73083…` hai tên + backup stock `dac143c3…`,
`_patchmods` sync hash-verify). Carry-over có chủ đích, không chặn: verify sống
smart guard bằng hai cú save (layout-only vs sửa script); bằng chứng động riêng
cho manual-direct/CheckWords; thủ phạm mất `fccompile_external.exe` khoảng
09:56–10:19 vẫn chưa rõ (watcher nền cũ đã chết theo shell session); máy thứ hai
(`E:\New folder\...`, Program Files) cần pull commit mới rồi cài lại.

## Phase 12 — Editor UX/perf (asar/v2 thuần, độc lập với Phase 11)

Tối ưu luồng editor: boot/load lúc mở editor; gameview (compile → assets/atlas →
scene); thiết kế lại search + lazy load (cách window 80-row hiện tại được ghi nhận
chưa đạt); UX/QOL và tính năng mới từ các trial spec sẵn có. Không đụng pairing của
Phase 11 trừ spec `publish-route` (giữ nguyên id + chuỗi label đã kiểm chứng).
Cổng: asar tests xanh + số đo trước/sau (boot, play-test, search latency) trên project thật.

- **12.0 Baseline — DONE 2026-12-30** (`docs/PHASE12-BASELINE.md`, registry hàm
  nặng `docs/PHASE12-HOTSPOTS.md`): cold launch main→index 0,87s,
  LoadProject 22,3s lạnh/11,6–15,3s ấm (pha đắt nhất `loadLastExistingFiles`),
  warm tx:build median 15,4s với compiler chỉ ~2s; cold không Temp/Cache trên
  Steal-An-Egg là convert FBX tuần tự ~0,85s/file qua `_importSingleMutex`
  (ngoại suy ~11 phút cho 797 FBX, disk ~0MB/s). Corpus đo: PVZ + Steal-An-Egg.
- **12.0 Audit đào sâu — DONE 2026-12-30** (`docs/PHASE12-AUDIT.md`): các patch
  hiện có (`io-load-yields`, `io-purge-fast`, `cache-uptodate`) đã tốt ở phần
  của chúng; nút thắt còn lại là convert trong `_importSingle` khi fingerprint
  trượt (gif/fab mỗi lần mở) và convert lạnh tuần tự qua mutex. Thứ tự ưu tiên
  P0–P5 trong audit; P0 = probe v5 quyết định import (đã cài candidate
  `c5a29409…`, chờ một lần mở warm PVZ).

## Tools consolidation — một nguồn duy nhất cho install path (sau Phase 10)

Hiện trạng: `crafttool` (Go, tools/go.mod) đã là chủ sở hữu của compiler slot
(bundle/install/uninstall/cache/verify), còn tầng app.asar (hash-guard từ
`tools/stock-hashes.json`, build npm, apply/restore) nằm trong
`scripts/studio-common.ps1`, với `install.ps1`/`uninstall.ps1` là shim mỏng.
(Cập nhật 2026-12-29: toàn bộ ps1/sh + `fcwrap.example.json` đã chuyển từ
`tools/` sang `scripts/`; `tools/` chỉ còn Go module crafttool +
`stock-hashes.json`. Root `package.json` scripts trỏ vào `scripts/`.)
Hai nửa này từng drift khỏi nhau (build path `cmd/fccompiler` chết, installer
bị ghi đè) — kế hoạch gộp: chuyển toàn bộ orchestration asar (resolve stock,
hash guard, npm build, apply/rollback) vào crafttool dưới dạng subcommand
(trước lệ `verify` đã exec node), thu hẹp ps1 còn bootstrap shim tìm Go rồi
gọi crafttool. Pin hiện tại: app.asar có SHA-256 pin trong
`tools/stock-hashes.json` (enforced fail-closed phía ps1); compiler slot
không có hash pin của stock (bundle có checksums.sha256 cho candidate).
Backup `.real.exe`: không bao giờ ghi đè; quyết định backup theo từng tên
file + so khớp nội dung với candidate (chống tự đầu độc khi reinstall cùng
binary sau khi xoá backup) — xem swapInstall. Việc gộp chỉ làm khi kiểm
chứng được trên Studio thật (build candidate + apply/rollback trên thư mục
tạm trước), không làm mù.

## Memory mỗi session (protocol)

- Mở đầu: đọc AGENTS + row matrix của package hôm nay + engram search theo topic (vd
  `refactor-v1/sema-cast`). Trong lúc: codegraph cho cấu trúc code đóng băng, zvec-grep cho ngữ nghĩa
  workspace sống, grep/rg cho exact lookup. Kết thúc: cập nhật row matrix cùng commit +
  `mem_save`/`mem_update` quyết định mới; session summary chỉ ở mốc phase.
- Thắng khi mâu thuẫn: code + fixture > matrix > engram/index (index là dẫn đường, không phải bằng chứng).
