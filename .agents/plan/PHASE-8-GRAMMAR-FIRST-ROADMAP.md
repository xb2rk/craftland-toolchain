# Phase 8 — GRAMMAR-first Catalog Roadmap (G0–G8)

> **Ngày chốt:** 2026-12-27 · Thay thế `MASTER-PLAN-V2.md` + `PHASE-7-CUTOVER.md` + cách tiếp cận stock-first của `PHASE-7-SEMANTIC-SPEC.md` (cả ba đã vào `.agents/archived/plan/`, xem `INDEX.md` ở đó).
> **Trạng thái:** G0+G1 **DONE** (E-073); G2 **DONE** (E-074): `RuleID` từ catalog nhúng (`contract/diag_rules.go` + bản sinh tự động, regen tất định), mọi điểm phát trong `sema/parser/lexer/resolve/lower/emit/validate/session` dùng Rule + template stock (lỗi nội bộ wire/proof dùng rule nội bộ ≥1001), alias `AliasOp` union/intersection ở AST→parser→`TypeSystem` (cycle fail-closed), gate determinism xanh. Baseline mới: 21 pass / 30 false-reject / 19 false-accept / 8 wrong-code / 2 manifest (`lab/stock-oracle/expected/baseline.md`). G3 **DONE** (E-075 audit + E-076): `sema.Registry` thay `Index` (big-bang), `DeclRef{Site,ReadOnly,Platform}`, `Visible/External`, EditorGen `.fcc` được ghi nhận thật + symbol json merge ID, `EnumItems` typed `ElementValue` (decode int/string/float/bool/color/âm), **1.325 implicit enums** decode trong `dialect.Descriptor` (generator từ V1 `profiles.json`, pin sha mới), `PropertyRef` typed, `ParamRef` (hết `ast.Param` trong signature), parser generic dùng `Args` cấu trúc (`sema` đọc trực tiếp, string-split chỉ còn cho synthetic refs), `CarrierRegistry` thêm `ParseIntLiteral/ParseFloatLiteral/BigFloatParts/UnquoteFCString/OperatorABI` (bitwise `OpBitwiseCommon` selector theo V1, `Connect`, int64/BigFloat% reject) + zero vector/BigFloat; S-001/S-013 đã gắn mã. Baseline: 20 pass / 29 false-reject / 21 false-accept / 8 wrong-code / 0 wrong-message / 2 manifest. G4 **DONE** (E-077): ma trận chuyển đổi theo ngữ cảnh (strict-id-pair theo mirror ID thô, nominal, enum/element, nil/[notnull], collection đệ quy, function-type), `CallTable` lọc ứng viên platform→args→out-shape→assignability với đúng mã catalog, async/return/cast/composite đầy đủ, `SymbolAllocator` dùng chung + topo + freeze cuối; IDA severity vào **DEBT-014** (retry trước G5/G6). Baseline: **74 pass / 0 false-reject / 2 false-accept / 2 wrong-code / 2 manifest**. G4.5 **DONE** (E-078): xoá package `resolve` chết, port 5 file test cũ sang `sema` (vet + test toàn cây xanh lần đầu), tách file theo trách nhiệm (`sema`: registry/record/lookup/editor/decls/expr/convert; `ast`: lõi/decls/stmt/expr; parser `hand_type.go`), representation về một đường (`Result` structured, `Types.Ref` điền lúc build, một `Display()` duy nhất, set scalar gom một chỗ, strict-pair theo mirror ID). Harness giữ nguyên 74 pass. B2+G5 **DONE** (E-079): invariant Ref + xoá nhánh tách chuỗi (test khoá fail-closed), xoá Outs/API chết; IR typed payloads + methods; lower literal fail-closed + OperatorABI + block scope. Baseline giữ 74 pass. G6 **DONE** (E-080): emit tách trách nhiệm + EmitAll, opcode/selector từ IR, CodeBlock-per-arm, for-range 1020, LocString f12, zero theo carrier, wire packed; assembly enum/alias/tuple/component/event đủ shape + default composite; validate bundle + pins fail-closed; session wiring manifest từ facts + phân loại project/library đúng stock. Spike Ghidra DEBT-014: 0/94 (không có registry tập trung; chi tiết `lab/oracle/ida-severity.md`). Baseline: **75 pass / 0 false-reject / 2 false-accept / 2 wrong-code / 1 manifest**. Kế tiếp: G7 (canonical parity đầy đủ + cache/slot).
> **Authority số 1:** `project.fc-format/docs/GRAMMAR.md` (1080 dòng; §2 token, §3 file forms, §4 declarations/decorators, §5 graph body, §6 signatures, §7 statements, §8 expressions/precedence, §9 types, §10 literals, §11 ambiguity, §13 rule index 124, §14 concordance). **`GRAMMAR.md` đã reconciled từ bundle `server_syntax.js` (A1 thắng khi mâu thuẫn, §1.1–1.3) — đọc nó trước, không tự mò stock.**
> **Authority phụ:** `compiler/internal/parser/grammar/*.g4` (chỉ khi GRAMMAR im lặng), `ext.ffugclanguage/dist/server_syntax.js`, `docs/OB56-COMPILER-REWRITE-SPEC.md §3` + `BuiltinSymbol.json`/`EditorGenSymbol.json` (wire/ABI/ID), stock `fccompile.exe 3349e38d…` (pin diag-code/bytes, trọng tài accept/reject), V1 `file:line` (bằng chứng đối chiếu, **không** phải lệnh), REA/IDA (chỉ khi 5 tầng trên không giải thích được).
> **Điểm xuất phát đã đo:** frontend 382/382 + 124/124 DONE; mini 3/3 byte-identical; `sema/` 4 cấu trúc có nền nhưng enum/property còn stringly; 94 mã `Error_*` của stock mới phủ ~3/94 trong expected cũ; 36.373/55.092 dòng chênh là ANTLR sinh (bỏ, D-063), 18.719 là gap thật.
> **Chính sách test (2026-12-27):** `go test` unit/package/fixture **bắt buộc** (red-first); **Project Full cấm tuyệt đối** tới G8 + phép tường minh của chủ repo — xem `AGENTS.md §Luật test` và `TEST-PLAN.md`.

---

## 0. Nguyên tắc GRAMMAR-first (bắt buộc mọi increment)

1. **Mở GRAMMAR.md trước.** Mỗi luật thêm vào `sema`/`ir`/`lower` phải trích `GRAMMAR §` cụ thể. Bảng sẵn có, không cần "khám phá": `forClause/rangeClause` (§7.8, `FCGParser.g4:84-88`), `wait/start` + async (§4.7, §7.4), `out var` param/arg (§6.2–6.5, §11.8), unary `! ~ - +` + cast precedence (`a + b as float ≡ a + (b as float)`, §8.1/§8.6), alias `|`/`&` (§4.3/§9.4), vector/list/map/tuple literals (§10.1), generic-vs-comparison + `<<`/`>>` (§11.1/§11.7), LocString composite (§10.1), graph field không có `var` (§5/§7.5), decorator/platform/readonly (§4.1), 124 rule (§13), fixture anchors (§14.1–14.3).
2. **Expected matrix sinh từ GRAMMAR, stock chỉ pin.** Mỗi hàng matrix: `grammarRef` (§/rule) → fixture PRE → expected (accept/reject + nếu reject: diag code từ catalog G0 + span + SHA-256 artifact). Một hàng không có `GRAMMAR §` chỉ hợp lệ cho wire/diag-code (trích `OB56 §`/mirror/catalog).
3. **GRAMMAR không chứa** (phải lấy từ nguồn phụ, ghi rõ): mã diag + template + severity (catalog G0 từ binary), opcode/field-number/carrier-ID/zero rules (OB56 + mirror + `dialect.Descriptor`), conversion matrix chi tiết theo ngữ cảnh (OB56 V-01/V-02 + probes đã chốt), ID policy (DEBT-001: core key-addressed, stock counter chỉ witness).
4. **Generic, không migrate V1.** Đơn vị = thay package; mọi bảng là dữ liệu pin (catalog/descriptor/mirror), không `switch` khóa tên; `switch` trên kiểu đã đặt tên hợp lệ. Cấm `map[string][]any`, diag chuỗi, regex reverse-parse, `TypeText` suy nghĩa, hardcode project/enum/graph/ID.
5. **Gate lặp được.** Mỗi increment: fixture đỏ ở boundary mới → implement → xóa đường cũ cùng increment → `go test` phạm vi fixture/package + `go vet` + archguard. **Không** mở rộng sang Project Full.

### Bản đồ "V1 có gì / V2 thiếu-sai" → G nào (đã đối chiếu `file:line`, 2026-12-27)

| Hạng mục | V1 evidence | V2 hiện trạng | G |
|---|---|---|---|
| EditorSnapshot (enum/type/graph/property, disk codec, graphs) | `loader/editor.go:86-127`, `editor_disk.go`, `editor_graphs.go` (903 dòng) | 0; `sema/index.go` chưa nạp snapshot | **G3** |
| 1.325 implicit enum values | `dialect/profiles.json`, `bind/element_enums.go:29-109` | `implicit_enums.json` `"members": {}` | **G3** |
| Registry 4 tầng + `Visible`/`External`, overload, out, default, platform | `bind/declarations.go:54,103,163,212,221`, `binding_calls.go:12-220` | `sema/index.go` 4 tầng; `calls.go` 54 dòng, `Visible` chưa theo call site | **G3+G4** |
| 13 carrier descriptor + vector intrinsic (mirror `Math.fcc`) | `carrier/carrier.go:301-442`, `bind/vector_expr.go:7-146` | `sema/carrier.go` pin tĩnh; reject/zero còn ở `emit` | **G3** |
| Collection/tuple ABI + indexed compound | `bind/collection_ir.go:13-263`, `tuple_fields.go:8-119`, `emit/tuple.go:22-225` | `lower/lower.go:488` builtin `"Get"` giả; `sema/bind.go:530` Tuple/NamedField no-op | **G5+G6** |
| Canonical parity + witness `typeof`/event | `backend/{parity,typeoperand,canonical,witness}.go` (1.735 dòng) | 0 | **G1+G7** |
| `blobcodec` + L1/L2 + `Cache.Validate/PruneAsync/sweepOrphans` | `loader`+`incremental` (787) + `cache/cache.go:490-574` | `blobstore` raw KV (257 dòng), Get không verify hash | **G7** |
| Slot runtime (dev/mode/lock/shadow/telemetry/self-hash/fallback) | `studiowrap/*` (1.730 dòng) | `wrap.go:130-131` đẩy stock ra caller | **G7** |
| Validate toàn bundle + pin builtin + links/deps | `validate/*` (898) + `emit/validate.go:68-154`, `links/editorlink/files/dependency.go` | `validate.go` 140 dòng TLV 1 tầng | **G6** |
| Diag catalog (94 `Error_*` + ~6 warning) | `preview_diagnostics.go:21` regex (V1 nợ) | `contract/types.go:37-49` chỉ 8 `DiagCode`; expected cũ 3/94 | **G0+G2** |

P0 sai wire còn nguyên trong `emit`/`lower` (`OpBitwiseCommon=117` không dùng, `ForRange=1020` không dùng, property→`SetSelfGraphProperty`, zero→`IntValue(0)`, chỉ `Graphs[0]`, `a[i]→"Get"`, `Sscanf` hex/bin/oct=0, compound mất Op, slot đụng, không block scope, `TypeComp.Props` unpacked, manifest null/`{}`, `policy` collision chưa set `Exceeded`, `blobstore` 3 lỗi, `contract.WireMessage.Canonical()` mất `Order`) — chủ sở hữu ở G5/G6/G7, liệt kê tường minh từng dòng trong bảng G tương ứng dưới đây. Ba mục đã sửa từ trước (`forClause.Key`, `~→UnBitNot`, short-circuit pass-1) không lặp lại.

---

## G0 — Stock diagnostic catalog (data, không code production)

**Authority:** GRAMMAR không chứa diag code → nguồn hợp lệ duy nhất là binary stock (94 template `[Error_*]` + `ErrorSeverity_None/Warning/Error/Panic`) + ~6 chuỗi warning không tag (`Warning: NameSpaceInvoke`, `WARNING:`, shadow, deprecated, preview-state, cannot-compare); `Info_Annotation/Info_Location` là protobuf, loại. Điều kiện kích hoạt mỗi mã suy từ GRAMMAR § tương ứng + OB56 §3 (ghi `triggerRule`), phase theo pipeline thật.

- Tạo `lab/oracle/catalog.json`: 94 entry `{code, template, severity, phase, triggerRule (GRAMMAR § hoặc OB56 mục), fixture?, status: verified|needs-probe}` + mục warning riêng; pin hash EXE/EditorGen/mirror trong catalog header. `scripts` trích template từ binary phải tái lập byte-equal (không sửa tay).
- Gate: `jq` đếm 94/94; chạy lại extractor 2 lần ra cùng hash. **Không đụng `compiler-v2/`.**

## G1 — Layer 0 harness lặp được + khung canonical comparator

**Authority:** GRAMMAR §14.3 (mỗi rule §13 có fixture/corpus anchor) + §14.1 anchors; V1 seed `compiler/testdata/corpus/*` (32 case), `fixtures/invalid*` (8), `carrier-identity/reject` (17, đã có stock code+line ở `compiler/backend/parity_test.go:39-100`), 18 fixture Bước 0 cũ.

- Tổng quát `lab/stock-oracle/run.sh`: setup fail-closed (copy `EditorGenSymbol.json` cả root lẫn `EditorGen/`, `EditorGenLib.fcc` — bài học `LoadSymbolFile failed`), pin hash, ghi `expected/matrix.jsonl` `{fixtureSha, exit, codes[], spans[], artifactSha256[], stockSha}`. Mỗi hàng bắt buộc có `grammarRef`.
- Dựng lại `compiler-v2/session/corpus_parity_test.go` (build tag `parity`, **chỉ fixture trong `testdata/`**, không nhận env/path project): chạy `session.Compile` trên cùng workspace → so (a) accept/reject + code/span theo catalog, (b) canonical output ID-independent. Gate đầu tiên phải **đỏ thật và ghi baseline** (không vá để xanh).
- Khung `compiler-v2/parity` (test-only trước): canonicalizer/witness theo mô hình `backend/canonical.go:40-130` nhưng tự viết sạch; **tiêu thụ `contract.WireMessage.Order` (`contract/wire.go:57`)** — cấm sort-numeric làm mất thứ tự field có chủ đích. Cập nhật `config/archguard_test.go` **trước** khi thêm package.
- Gate: `go test ./compiler-v2/session/ -tags parity -run '<Fixture>' -count=1`; matrix lặp 2 lần byte-equal.

## G2 — Diagnostic từ catalog + alias tag + determinism

**Authority:** GRAMMAR §4.3/§9.4 (alias `|`/`&`), §11 (ambiguity); OB56 §3.2.

- `contract/types.go`: mở rộng từ 8 `DiagCode` sang `RuleID` intern từ catalog + `Severity` + `Phase` + `StockCode`; `diag.Collector` phát từ entry, code lạ fail-closed. Xóa diag chuỗi ad-hoc trong `sema` (hiện 11 điểm phát, gộp `DiagTypeMismatch` ×7…); cấm tái `GraphCtx.unres(string)`/regex reverse-parse.
- `parser/hand_expr.go:536-550`: giữ toán tử alias → `ast.TypeRef.AliasOp = Union|Intersection` (hiện `_ = op`); regression bằng fixture §9.4.
- Gate determinism: mọi lần duyệt map trong `sema` phải sort trước khi phát diag/ký hiệu (chặn alias map-order cũ); test permuted-map.
- Gate: `go test ./compiler-v2/{contract,diag,sema,parser}/... -count=1`; grep sạch string diagnostic trong core.

## G3 — `sema/registry.go` (thay `index.go`) + `CarrierRegistry` đầy đủ ⭐ nền

**Authority:** GRAMMAR §3.3 imports, §4 declarations/decorators ([platform_*]/[readonly]), §9 types; OB56 §3.1 (4 nguồn precedence mirror > EditorGen > headers > project; `Visible`/`External` theo call site).

- `Registry` (đổi tên từ `Index`, không song song): `DeclRef{Origin, Module, Kind, Owner, Site, Type TypeRef, Storage TypeRef, ReadOnly, Platform}`; `Visible(from,name)`/`External(origin,kind,qualified)`; nạp **EditorGenSnapshot** thật (parse `EditorGenLib.fcc`+`EditorGenSymbol.json`, enum/type/graph/property + disk digest) và **1.325 implicit enum** decode thành `EnumValue` tagged union (`Int/Str/Color/Vector/LiteralCarrier` + `LocalType`) — thay `EnumItems map[string]string` / `EnumBases map[string]string` ở `index.go:52,243-260` (hiện chỉ ghi member string → mất enum số). `CallSignature` dùng `[]ParamRef{Name, Type TypeRef, IsOut, Default}`, không lọt `ast.Param`.
- `CarrierRegistry`: 13 descriptor hành vi (pin bằng mirror ID, zero wire, literal classify/encode incl. hex/bin/oct/underscore/hex-float/unescape + BigFloat mantissa×10^exp + boxed int64, enum decode, `OpBitwiseCommon`, `Connect` cho `string+`, vector intrinsic theo **ID** mirror `Math.fcc`), thay zero/string-switch rải ở `emit`/`bind`.
- `TypeSystem`: `TypeRef` dựng trực tiếp từ `ast.TypeRef{Name,Args,Alternatives,Func,Nullable}` (`ast/ast.go:77-84`), **xóa** parse chuỗi `<...>` ở `types.go:30-56`.
- Gate: fixture GRAMMAR §4.2–4.6, §9 + carrier reject (17) + enums fixture; gắn mã `S-001` (ambient field scope, `bind/graphfile.go:276-308`) và xử lý nil-assignable ở `types.go:98-107` theo GRAMMAR §10.2/OB56 kèm expected.

## G4 — Calls, conversion theo ngữ cảnh, SymbolAllocator

**Authority:** GRAMMAR §6 (signatures/out), §7.4 (start/wait), §8.6 (cast), §4.7 (async không result); OB56 V-01..V-05/B-05 (strictIDPair `69/3/108/4/1027/286/287`, default literal clone, ambiguity trước conversion).

- `CallTable`: overload + positional `out var` + default + ambiguity (bare `Log` StdLibrary+Math **accept** theo stock — expected `S016`), async/platform check; xử lý các nhánh còn no-op `sema/bind.go:530` (`OutArgExpr/NamedFieldExpr/MapEntryExpr/TupleExpr/IdentLiteralValueExpr`) và `FuncLitExpr` scope.
- `TypeSystem.Assignable`: matrix theo `AssignContext` (local/arg strict, return theo declared, cast, field, element) + alias/nominal/collection/component/function-type/`[notnull]` — thay 5 điều kiện hiện tại.
- `policy/id.go` → `SymbolAllocator` (vẫn leaf thuần): topo-order import pre-intern, derived giữ struct-kind (sửa gán `Kind="derived"`), collision **set `Exceeded`** fail-closed (sửa nhánh `:138` trả 0 im lặng), `RestoreDerived`/`RollbackDerived`. DEBT-001 giữ key-addressed.
- Gate: fixture GRAMMAR §6–§8 + 8 invalid + `outargs`/`callmodes`/`tuplefields` corpus; `go test ./compiler-v2/{sema,policy}/...`.

## G5 — Mở rộng `ir` typed + `ir/methods.go`

**Authority:** GRAMMAR §7 (blocks/loops), §8 (exprs), §10 (literals); V1 `ir/ir.go:19-293` + `ir/methods.go:11-100` làm từ vựng đối chiếu.

- Thêm vào `ir/program.go` (hiện 11-field `Value`): `OutName`, `Property{Owner,ID,ReadOnly}`, `CollectionRead{Kind,Target,Index}`, `GraphField`, `VectorAxis`, `CallMode(Start/Wait/None)`, `TypeLiteral`, `FunctionValue`, `EnumLiteral`, `LocString`, `OperatorSelector`, `BlockScope`, `ReturnSource`; `methods.go`: out-declaration visibility, block scope push/pop, frame base (param+iterator), `LoopDepth`.
- Literal parser fail-closed thay `Sscanf` (`lower.go:363,370`): `0x/0b/0o`, underscore, hex-float, imaginary reject đúng, string unescape. Compound member giữ `Op` (sửa `lower.go:229-236`).
- Cập nhật archguard trước; gate: `go test ./compiler-v2/ir/... ./compiler-v2/lower/...`.

## G6 — Thay `lower`+`emit`+`assembly`+`validate`+manifest (big-bang cụm)

**Authority:** GRAMMAR §7.8/§10/§11; OB56 §2–§3 (wire/ABI pins); V1 `bind/{control,collection_ir,operators,emit_lower,element_enums}.go`, `emit/{bundle,dependency,tuple,validate,links,editorlink,files}.go`, `validate/*`, `compwire/*` làm đối chiếu shape.

- Hạ đúng shape: collection ABI `ListGetElement`/`MapGetValue` + compound indexed có temp capture (thay `lower.go:488` `"Get"` giả), tuple fields/default + generic assembly (`List=1/Map=216`), `Get/SetReplicationData` (thay mọi property→`SetSelfGraphProperty` ở `emit.go:221,268`), range opcode `1020` (thay `ForIndex` ở `:255`), `OpCodeBlock` mỗi arm (thay flatten `:243-245`), bitwise `OpBitwiseCommon=117` + selector param 3 (thay `OpArithmetic` `:432`), `@LOC_STRING_V2`, `enumBoxed` int64, zero theo carrier (thay `IntValue(0)` `:383,506`), emit **mọi graph** (thay chỉ `Graphs[0]` `:44`), field/local slot tách + block scope, `KPacked` cho `TypeComp.Props`/`BaseTypeIDs` (thay unpacked `assembly.go:50,85`), `AssemblyAttr`/`ReadOnly` attrs, manifest 3-pass + `ElementEnumValueIDs` thật 1.325 (thay `null`/`{}` ở `manifest.go:49,60-66`), `ForceExportScripts` validate.
- Validation độc lập: `ValidateBuiltinScalars`/`ValidateIntrinsics` fail-closed (thay 0 hiện tại), `OperandRolesFor`, recursive role/owner/link/force-export, `editorlink` receiver check, pre-write `MaterializeFiles` fail-closed, `dependency` owner check. `omitReleaseCall` (Log*/Assert release) + anonymous func registration.
- Gate: **32 corpus accept canonical-equal** + 18 fixture GRAMMAR + mini 3/3 + `go test ./compiler-v2/{lower,emit,assembly,validate,session}/...` + `go vet` + archguard + bench fixture (regression >5% chặn).

## G7 — Parity đầy đủ + cache/blobcodec/L1-L2 + slot runtime

**Authority:** external contracts (`F-REA-002` manifest 3-pass, `F-REA-004/008/009/010` wire/envelope/float) + V1 `backend/*`, `cache/*`, `incremental/*`, `studiowrap/*` làm đối chiếu.

- `parity`: hoàn thiện canonical comparator + `typeof`/event witness (từ G1 khung) thành gate thường trực trên fixture.
- Cache: `blobstore.Get` verify SHA-256 + xóa entry hỏng fail-closed (sửa `:71-81`), rotate đúng rename+recreate không xóa active log (`:139-151`), hết TOCTOU lock (`:227-239`), quota/`PruneAsync`/`sweepOrphans`/`RemoveLegacy`/`ValidateFileName`; `blobcodec` (991) + L1 parse cache + L2 graph cache nếu bench fixture chặn.
- Slot: `studiowrap` tự chạy stock (thay đẩy ra caller `wrap.go:130-131`), self-hash guard, fallback, shadow diff, dev CLI, `FC_WRAPPER_MODE/ROLLBACK/ALLOWLIST`, project lock serialize, telemetry typed + rotate. Publish/Build luôn stock-direct.
- Gate: parity fixture + determinism 1/2/4/8 trên fixture + `doctor`/`verify` (fixture scope).

## G8 — Project Full + cutover (CHỜ PHÉP TƯỜNG MINH)

Chỉ mở khi G0–G7 xong **và** chủ repo cho phép chạy Project Full. Khi đó mới chạy: PVZ + 48 `.fcc` + 6 project, mutation full, bench full, Studio T3; archive `compiler/` → `archived/compiler-v1-2026-12`, verify/CI trỏ v2. Tới lúc đó mọi lệnh full-project vẫn cấm theo `AGENTS.md §Luật test`.

---

## Phụ lục A — Chỉ số bao phủ (đo ở mỗi increment, không báo cáo cảm tính)

- `catalogCoverage = codes có fixture chạy thật / 94` (mục tiêu G2: 94/94 có entry + fixture hoặc `needs-probe` có lý do).
- `grammarRuleCoverage = rule §13 có fixture / 124` (giữ 124/124).
- `acceptParity = corpus accept canonical-equal / 32` (G6: 32/32) + `mini 3/3`.
- `rejectParity = reject fixture khớp code+span / (catalog reject đã có fixture)`.

## Phụ lục B — Cái gì không làm

- Không mang generated ANTLR (36.373 dòng) vào production (D-063); ANTLR chỉ ở `lab/` test-only.
- Không copy code V1/reboot; V1 chỉ là seed corpus + `file:line` đối chiếu.
- Không stock-seq ID bridge (DEBT-001/F-REA-007): core key-addressed tất định.
- Không layout `internal/` trước G8 (phá harness differential).

## Phụ lục C — Nợ/blocked liên quan

- `DEBT-013` (semantic generic chưa đúng) chặn tới G6; `DEBT-001` đóng ở G7/G8; `DEBT-006` (GitHub credentials) chờ chủ repo; E-071 harness mất đã được G1 dựng lại trong Git.
