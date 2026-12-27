# REBOOT-V2-EVIDENCE — Audit toàn bộ nhánh `origin/feat/compiler-v2-reboot` @ `7350ac8`

Phạm vi đã đọc trọn vẹn (không checkout, đọc qua `git show origin/feat/compiler-v2-reboot:<path>`):

- **87 file `.go` / 11.005 dòng** (mọi file production + test), `compiler-v2/README.md`, `compiler-v2/go.mod`, `compiler-v2/docs/perf-baseline-v2.md`, `.agents/plan/COMPILER-V2-REBOOT-PLAN.md`, **10 fact records** `facts/records/*.json` + `facts.go` + `facts_test.go`, lịch sử `git log --oneline` (đọc 60 commit gần nhất).
- Không dùng code/harness/hooks của nhánh này cho Hướng 2; chỉ lấy **facts + quy tắc "diff detects, REA explains"**.

---

## 1. Kiến trúc & lời hứa thiết kế (đúng hướng, nhưng khác với Hướng 2)

`COMPILER-V2-REBOOT-PLAN.md`:

- Mục tiêu: `compiler-v2/` clean-room, DAG một chiều `syntax -> sema -> lowering -> backend/ob56 -> validate`, `model` thuần data, `conformance` cách ly, Go 1.27.5 stdlib-only, module `craftland/compiler-v2`.
- Global constraints: typed IDs/newtypes (`SourceID/NodeID/SymbolID/TypeID/GraphID/SlotID`), closed enums/sealed node types, `map[string]any` **chỉ ở decode edge**, deterministic (worker-count independent), generic-first (không special-case project/file), fail-closed, big-bang by layer, measure before optimize, read once/share.
- Stock fact-finding rule (đây là đóng góp có giá trị nhất):
  > `- A parity diff **detects** a mismatch; it does **not** explain the mechanism.`
  > `- Confirm mechanisms with **REA + Ghidra** (budget **25 minutes per analysis**).`
  > `- Record every fact as a fact record: {input, tool/version, evidence, conclusion} before encoding into model/ or a test.`
  > `- Each fact => one typed descriptor/data entry + one minimal reproducing test. No ad-hoc if.`

`README.md:7`: `// The earlier compiler2 effort proved stock parity was reachable, but the path there was driven by parity-diff/fact-finding and the core accumulated coupling to stock quirks.` — tự thừa nhận vấn đề mà reboot sau đó **lặp lại ở M4**.

`guard/guard_test.go:14-18`:

> `// TestImportBoundaries enforces the compiler-v2 architecture DAG.`
> `// Why a test (not a doc): boundaries rot quietly.`

Bảng `rules` tại `guard_test.go:50-73`liệt kê 19 package key + hard ban `craftland/compiler/` và `craftland/compiler2` (`115`), bỏ qua `_test.go` (`95-97`).

### Đánh giá so với Hướng 2

| Kế thừa                                                                                                                                                                                                                                                     | Không kế thừa                                                                                                                                                                                                                                                                                                         |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Typed IDs (`ir/id.go:3-31`), sealed Node (`ir/node.go:113-135`), `diag.Diagnostic` có `Code/Pos` (`diag/diag.go:69-77`), `source.File` read-once + SHA256 (`source/source.go:15-45`), `model` descriptor data (`model/descriptor.go:3-9`), `guard_test` DAG | Front-end **synthetic subset** (`syntax/parser.go:13-21` chỉ 6 dạng câu lệnh) thay cho 124 rule thật; `cache.Memory` unbounded `map[Key]any` (`cache/cache.go:16-42`) thay BlobStore có quota; `symalloc` copy V1 (`symalloc/alloc.go:1-3`); `compwire/stock_schema.go` "ported from v1" (`5-9`); harness diff-driven |

---

## 2. Toàn bộ 10 fact records (nguyên văn + verdict IDA độc lập)

Xem bảng verdict chi tiết + pseudocode IDA tại `.agents/audit/IDA-FACT-EVIDENCE.md`. Tóm tắt ở đây để đối chiếu source code:

| ID                                           | Method                               | Kết luận gốc                                                                           | Verdict audit (IDA @ 3349e38d…)                                                                                                      |
| -------------------------------------------- | ------------------------------------ | -------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| `F-M4A-001-stock-identity`                   | `rea+ghidra`                         | Go PE x86_64 `3349e38d…` 12,196,352B, 24,801 proc / 31,063 str                         | CONFIRMED định danh; proc/string count PARTIAL (chỉ Ghidra overview cũ)                                                              |
| `F-M4A-002-stock-manifest-contract`          | `rea+ghidra+stock-run`               | `ScriptManifest.json`, `GenScriptManifest.*`, 5 key manifest                           | CONFIRMED (`0x9fe2c6`, `GenManifestFile` = `json.MarshalIndent(..., "  ", 2)` + `ExportCodeFile`); 5 key PARTIAL                     |
| `F-M4A-003-stock-output-naming`              | `stock-run+decode-observation`       | base64url(prefix `0xBBAD73E05C3D` + display path); prefix semantics **chưa confirmed** | **UNCLEAR** (prefix có trong reboot `emit.go:906` nhưng chưa REA-confirm; IDA `find_regex` không thấy text)                          |
| `F-M4B-001-compiled-graph-protobuf-wire`     | `rea+ghidra+stock-run-bytes`         | Go protobuf nhúng (2663/2529 strings), `.fcg` = protobuf TLV                           | PARTIAL (cần quét protobuf trên 3349e38d; TLV đã có từ capture)                                                                      |
| `F-M4B-002-stock-graph-protobuf-observed`    | decode capture                       | f2 envelope, f1 graphID, f3/f4 msg, f5='Lib', f6=21                                    | CONFIRMED observed-presence                                                                                                          |
| `F-M4B-003-stock-graph-node-header-observed` | decode capture                       | f1 span, f2 name, f3 varint (1011)                                                     | CONFIRMED header; ngữ nghĩa f3 UNCLEAR                                                                                               |
| `F-M4B-003-symbols-fixedid-debt`             | live oracle + REA/Ghidra             | `GenCustomUID = DAT_00f384c8++`; stock ID không ổn định                                | **CONFIRMED mạnh** bằng IDA `0x869c00`/`0x894580`/`0x84bd60` → **REJECTED-FOR-OUR-ARCH** (bridge chỉ đúng cho conformance branch đó) |
| `F-M4B-004-stock-fccb-observed`              | `rea+ghidra+stock-run-bytes`         | `.fccb @ 0x9f8a57`, f2→f5 path + f1 payload, inner wt3/wt4/wt6                         | CONFIRMED địa chỉ + hàm chứa; inner UNCLEAR                                                                                          |
| `F-M4B-005-fccb-suffix-xref`                 | `rea+ghidra`                         | xref `0x9f8a57→0x8abb56` concat `.fccb`                                                | PARTIAL (`0x8abb56` thuộc `main.GenPreCompileAssembly @ 0x8aa820`, concat chờ decompile hàm lớn)                                     |
| `F-M4B-006-float-wire`                       | `v1-proven-code+stock-oracle-compat` | float VarValue = field 6 f32 LE                                                        | CONFIRMED (V1 `compwire/value.go` + sweep)                                                                                           |

**Bài học về fact records:** `facts_test.go:10-221` chỉ kiểm tra _chuỗi có xuất hiện trong JSON_ (`strings.Contains(rec.Evidence, "procedure_count=24801")`), không tái chạy REA/probe. Với Hướng 2, fact phải gắn **Evidence ID + target sha256 + method + giới hạn**, và verdict `CONFIRMED/PARTIAL/UNCLEAR/REJECTED-FOR-OUR-ARCH` mới được phép vào model.

---

## 3. Audit từng package (đọc trọn, có `path:line`)

### `internal/source`, `diag`, `ir`, `model`, `alloc`, `cache`

- `source/source.go:15-19`: `// We read the content once and keep it here so every later stage (parse, diag rendering, caching) sees the exact same bytes. That "read once, share" rule avoids accidental drift and makes content hashing cheap and unambiguous.` **GIỮ**.
- `source/source.go:47-50`: `// Order is part of determinism: iteration and ID assignment follow insertion order, so callers must add files in a stable (e.g. sorted-path) order.` **GIỮ**.
- `diag/diag.go:28-31`: `// Code is a stable, machine-readable diagnostic identifier. A code names the rule that was violated, not the symptom text...` `CodeParseError/CodeUnsupported/CodeTypeError/CodeNameError/CodeInvariantError` (`38-42`); `Diagnostic{Severity,Code,Pos,Message}` (`72-77`). **GIỮ** (khắc phục stringly diagnostics của V1).
- `ir/id.go:3-7`: `// Using named types makes the compiler reject mixes at build time` — `NodeID/SymbolID/TypeID/GraphID/SlotID`, 0 = invalid (`27-31`). **GIỮ**.
- `ir/node.go:113-124`: sealed `Node` interface với `seal()` unexported; `Kind` 31 giá trị (`10-42`) — **khác Hướng 2**: Hướng 2 cần 124 rule/full AST từ `fc.grammar.json`, không phải subset 31 kind.
- `ir/lowered.go:3-7`: `// Why a separate shape from the AST: the emitter/validator should not walk syntax trees or re-derive meaning.` **GIỮ**.
- `model/descriptor.go:3-9`: `// Why data, not logic: stock/target facts (field numbers, encodings, roles) are volatile knowledge. Keeping them as explicit descriptors means a fact change is a data change with a test...` **GIỮ**.
- `model/manifest.go:5-19`: `Manifest` typed 5 field + `json.RawMessage` cho inner chưa confirmed. `model/ob56_real.go:3-19`: `OB56RealGraphEnvelope` partial fact-backed `ob56-real-envelope-v0-fm4b002`. **GIỮ nguyên tắc fail-closed partial descriptor**, **THAY** nội dung bằng descriptor Hướng 2.
- `alloc/alloc.go:5-9`: `// Why a single owner: ID assignment is part of the observable output...` — counter bắt đầu 1 (`18-28`). **THAY** bằng key-addressed stable allocator của V1 (`compiler/internal/alloc/alloc.go:141-181`), không Counter encounter-order.
- `cache/cache.go:11-42`: in-memory `map[Key]any` + `sync.RWMutex`, **không quota / không disk / không rotation** → **THAY** bằng BlobStore có combined quota (bài học V1 `cache/maintain.go`).

### `internal/syntax`, `sema`, `lowering` — lý do reboot không đạt full grammar

- `syntax/token.go:5-8`: `TokenKind uint8` chỉ ~50 token (so V1 129 token / `FCGLexer.g4` 65 rule). **THAY** bằng bảng token đầy đủ.
- `syntax/lexer.go:11-16`: `// It is deliberately hand-written (no generated lexer)... Unknown characters produce TokError` — **KHÔNG có MODE1/NLSEMI** (`skipSpaceAndComments` `111-131` bỏ newline hoàn toàn), không raw string/rune/color/hex float/underscore số. Đây là lệch lớn nhất so với `FCGLexer.g4`.
- `syntax/parser.go:13-21`: scope M1 chỉ `import/graph/func/var/return/assign/expr`, fail-closed. `skipAnnotation` (`55-64`) comment `// Generic skip for [annotation ...] blocks. (Debt: preserve annotation semantics.)` — bỏ decorator semantics. `parseForStmt` (`342-369`): `// DEBT: C-style for and range-for (for x in y) need full v1 port.`; `parseTypeExprText` (`643-705`) trả về **string normalized** thay typed type tree.
- `sema/resolver.go:88-92`: `// Why a dedicated pass (not "just do it in parser"): syntax should stay dumb about meaning.` **GIỮ**. `initBuiltins` (`170-178`) cấp ID 1..6 sequential cho `int/bool/string/void/object/float` — **không khớp** BuiltinSymbol.json (bool=2,int=3,float=4,string=5) nên sinh ra debt bridge ở driver/emitter. `resolveExpr` (`366-489`) có nhiều `return 0` "unresolved-but-carried" (`381-387`, `451-453`, `479-481`), `resolveTypeName` (`497-502`) chấp nhận mọi `func(...)`/`<...>`/`.` mà không bind. **THAY** bằng bind/type-model đầy đủ của V1.
- `lowering/lower.go:82-95`: `LowerWithIndex` tạo `alloc.New()` riêng cho mỗi file (encounter order) → **không deterministic khi đổi thứ tự file**, trái với tuyên bố `README.md:29`. `lowerFunc:183-185` comment `// Local index space is per-function (params then locals), 0-based. This matches stock GetLocalVarByIndex/DefLocalVar slot numbering.` **GIỮ** rule slot numbering. `lowerExpr:361-369` fold unary minus trên literal (proven Neg fixture); `372-376` `// DEBT: proper cast opcode/shape not ported; pass through inner for now.`

### `internal/compwire`, `wire`, `backend/ob56`, `validate`

- `compwire/codec.go:1-12`: `// no global mutable schema, no hardcoded field numbers in codec logic, typed kinds/enums, fail-closed on malformed input, and unknown fields preserved verbatim.` `8-12`: **Provenance note** thừa nhận layout lấy từ V1 `compiler/internal/compwire`; `DEBT-M4B-001` chờ REA. **BẪY clean-room** — Hướng 2 không copy bảng này, phải dẫn từ V1 evidence + IDA facts.
- `compwire/codec.go:232-238,327-334`: stock có thể encode varint vào field kiểu string (`FuncCaller.f1`), mixed-kind repeated; giữ nguyên chỉ khi có fact.
- `compwire/codec.go:422-446`: `WrapBlob`/`UnwrapBlob` top-level field 2 `WireLen` (0x12) — external contract **GIỮ**.
- `compwire/stock_schema.go:3-9`: 17 message types (`Graph`, `Rule`, `VarDef`, `FuncCaller`, `FuncDefParam`, `VarValue`, `BigFloatValue`, `MapValue`, `Assembly`, `TypeTree`, `UgcType`, `TypeProp`, `TypeComp`, `EnumType`, `EnumItem`, `CustomEvent`, `CustomAPI`, `CustomParam`), **ported từ V1**; field 6 `VarValue.FloatValue = KindFixed32` (f32) khớp `F-M4B-006`.
- `wire/wire.go:10-19`: synthetic M2 protobuf-like encoder (FieldDesc-driven, fail-closed unknown wire types); `wire/raw.go:20-71`: `DecodeRaw` hỗ trợ wire 0/1/2/5, fail-closed trên 3/4/6 — chính là cơ sở phát hiện `F-M4B-004` wt3/wt4/wt6.
- `backend/ob56/emit.go:13-46`: bảng opcode/type constants lấy từ V1 + mini decode (`OpSetLocalVarByIndex=94`, `OpGetLocalVarByIndex=95`, `OpCompare=1060`, `OpArithmetic=1061`, `OpNot=1065`, `OpProcessCtlIf=1001`, `OpProcessCtlWhile=1007`, `OpProcessCtlBreak=1004`, `OpProcessCtlContinue=1005`, `OpProcessCtlReturn=1006`, `OpCodeBlock=1011`, `OpInvokeGraphFunc=1012`, `OpInvokeFunc=1014`, `OpDefLocalVar=2004`, `OpSetSelfGraphProperty=2013`, `OpGetSelfGraphProperty=2014`, `OpThisEntity=10000`, `OpGlobalEntity=10002`, `RetVoid=^0`, `RetSub=^1`, `TypeInt=3`, `TypeEntity=100760`). **Đối chiếu với V1 `opcodes.go`** (làn emit/wire đã ghi đầy đủ).
- `emit.go:48-63`: `Emitter` có 4 **debt hook** `ResolveStorageType`, `BuiltinResultTypeID`, `IDAlloc`, `SymAlloc`; `buildFunc:209-223` gọi lần lượt `builtinTypeID → ResolveStorageType → SymAlloc.InternFuncSig → IDAlloc.ID("funcsig")` với comment `// debt: order-sensitive`. Đây là minh chứng cụ thể cho "patch loop" mà Hướng 2 phải tránh.
- `emit.go:904-955`: `stockGraphIDPrefix = []byte{0xBB,0xAD,0x73,0xE0,0x5C,0x3D}` + `base64URLEncode` (custom, không dùng `encoding/base64`) → `StockGraphIDFromPath`. **F-M4A-003 vẫn UNCLEAR về semantics**.
- `backend/ob56/assembly.go:24-31`: comment ghi rõ `GenCustomUID` (`FCBaseCompiler.go:72`, `DAT_00f384c8 = DAT_00f384c8 + 1`), `LoadSymbolFile clamps UIDSeed to floor`, `Observed mini (UIDSeed=100017): MyInt=100484 Widget=100531 Value=100532 Label=100533`. `IDModeHash` dùng FNV-64a (`268-276`) — **không phải** V1 SHA-256 key-addressed (`alloc.go:176-181`) → DEBT-M4B-010.
- `backend/ob56/real_emit.go:9-12,26-27,130-132,182-184`: partial fact-backed encoder/decoder cho `RealGraph` (f1/f4/f5/f6), `RealNode` (f1/f2/f3), `RealFCCBEnvelope` (f5 path, `RawF1` opaque). **GIỮ tư duy fail-closed**, không nhận diện full schema.
- `validate/validate.go:10-40`: `ValidateGraphBytes` unwrap field 2, decode `"Graph"`, kiểm tra f5/f1 không rỗng + mọi `VarDef`/`FuncCaller` có f2 name. Độc lập emit (guard: `validate -> {diag,model,wire,compwire}`). **GIỮ** (mở rộng bằng typed validator V1 `compiler/internal/validate/validate.go`).

### `internal/driver`, `moduleindex`, `conformance`

- `driver/driver.go:71-76`: `// Why a session object: it owns the shared immutable snapshots... and it gives one place to enforce determinism and stage ordering.` **GIỮ**.
- `driver/driver.go:264-270`: `// Stock-seq ID mode requires deterministic global allocation order, so run sequentially in file order...` → `workers = 1` khi `IDModeStockSeq` — bằng chứngparallellism bị hi sinh để đuổi stock counter.
- `driver/driver.go:376-411`: dựng `sa := symalloc.New(0)`, seed `UIDSeed` từ EditorGenSymbol.json (`readUIDSeed:539-556`), `em.ResolveStorageType` map alias→PinObject(0), component→ID("component"), enum→ID("enum"), fixed overrides — **toàn bộ là debt bridge**.
- `driver/driver.go:352-357`: `// Stock spans use 0-based columns (observed from live oracle mini diff).` **GIỮ** (đối chiếu V1 span formatting).
- `driver/manifest.go:24-35`: `ManifestPolicy{ScriptRefPasses:3}` với comment trích dẫn REA `HandleImportFileToManifest` tồn tại trên 3 class + `AddScriptRef` không dedupe + live mini repeat 3x. **Fact có giá trị**, nhưng cần xác minh bằng IDA `search_procedures("HandleImportFileToManifest")`.
- `moduleindex/index.go:99-106`: `// LoadProfilesJSON loads implicit element-enum values from a v1 dialect profiles.json... ApplyOB56EnumManifestKinds applies v1-proven OB56 manifest kind keys (debt)` — hardcode `EnumManifestKind["VFXType"]="29"` (`105`), vi phạm luật cấm hardcode project/enum name trong core.
- `conformance/oracle/oracle.go:27-82,121-168`: `FindStockCompiler` (`FC_TEST_COMPILER` → 4 candidate slot), `FindEditorGen` (hardcode `D:\Craftland Projects\PlantsVsZombiesFCC`), `StockArgs` (`-i Assets -o compiled -e EditorGen -s EditorGen/EditorGenSymbol.json -g -bnd -----------boundary-----------`), `RunStock`. Chỉ dùng làm **test-only oracle**, không mang path hardcode vào core Hướng 2.
- `conformance/compare/manifest.go:32-35`: `// CompareManifest compares the stable, semantically meaningful parts of two manifests. It ignores non-deterministic IDs by comparing GraphID2Path values (display paths), not keys.` **GIỮ nguyên tắc** (cũng là kết luận `F-M4A-002`).
- `conformance/compare/graph.go:9-11,113-114` & `compare/fccb.go:11-15`: partial summary, bỏ field chưa confirmed, không so GraphID. **GIỮ**.

---

## 4. Lịch sử commit & chẩn đoán "patch loop"

Đọc `git log --oneline origin/feat/compiler-v2-reboot` (60 commit gần nhất): ~**30 commit** dạng `fix(compiler-v2): match stock …; gate <fixture>` / `test(conformance): add stock-accepted … fixture`, xen kẽ 6 commit `debt(compiler-v2): …` thêm rồi gỡ:

- `d5b5f60 debt: port v1 symbol/type allocator core (symalloc)` → `3cb982a debt: wire symalloc runtime-entity interning` → `6eefa65 debt: seed symalloc from EditorGen UIDSeed` → `a7d59b7 debt: prefer symalloc for funcsig type IDs`
- `1cb6430 debt: add builtin/type-id resolver hooks` → `174b977 fix: resolve storage type hook override; symbols now byte-identical` → `a94b86a debt: allow return type/return-node type-id debt hooks` → `51f5486 fix: remove incorrect return_node hook` → `e74f784 debt: add return-node type-id hook point` → `d12352f fix: remove incorrect return_node hook (again)`
- `977c162 debt: record symbols Fixed-ID/GenCustomUID type-ID debt` → `8f73e2c debt: generalize stock-seq type-ID extraction bridge` → `6a36296 debt: close F-M4B-003 as bridge-closed` → `7350ac8 evidence: REA-root-cause F-M4B-003 GenCustomUID seq allocation`

Đây là **bằng chứng lịch sử** cho quyết định Hướng 2: không dùng diff-driven hook/bridge của nhánh này, chỉ lấy fact + quy tắc "diff detects, REA explains".

### Hiệu năng (không dùng làm mục tiêu tối ưu)

`compiler-v2/docs/perf-baseline-v2.md:21-25` (Windows amd64 i7-14700, Go 1.27.5, fixture synthetic 1 file/1 graph):
`BenchmarkSessionEndToEnd-28` 25,719 ns / 24,366 B / 237 allocs; parallel4 25,962 ns; cache hit 15,848 ns / 17,233 B / 158 allocs. Không đại diện cho project thật (so E-055 V2 hiện tại 20.16 ms / 4.19 MB / 1,396 allocs).

---

## 5. Kết luận cho Hướng 2

1. **Giữ từ reboot:** DAG guard test, typed ID/newtype + sealed node, `diag.Code` + `Pos`, `source.File` read-once + SHA256, `model` descriptor data + partial fail-closed, nguyên tắc _diff detects / REA explains_, fact record format (nâng cấp thêm Evidence ID + verdict), `CompareManifest` so display path không so ID, stock span 0-based col, opcode/slot-numbering rules (đối chiếu V1).
2. **Không lấy:** toàn bộ frontend synthetic (thiếu 70+ rule của `.g4`), `symalloc`/`stock_schema`/`emit.go` copy V1 (vi phạm clean-room), 4 debt hook + `extractStockSeqTypeIDs` bridge, `cache.Memory` unbounded, `workParallel` bên trong driver, path/enum hardcode (`VFXType→29`, `D:\Craftland Projects`), `facts_test` chỉ so chuỗi.
3. **Gate cứng Hướng 2 vẫn là:** `G-001..G-088` + 124/124 `fc.grammar.json` + 379/379 `matrix-manifest.json` + V1 evidence catalogue + IDA/REA fact verdicts.
