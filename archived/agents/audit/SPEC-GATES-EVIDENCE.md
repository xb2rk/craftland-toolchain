# SPEC-GATES-EVIDENCE — Audit authority ngữ pháp, gate G-xxx, matrix 379/379 & governance

Đọc trọn: `compiler/internal/parser/grammar/{FCGLexer.g4,FCGParser.g4}` (280 dòng / **124 rule**),
`C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\tools\fc-format\docs\GRAMMAR.md` (1066 dòng) + `docs/GRAMMAR_AND_SYNTAX.md` + `docs/ARCHITECTURE.md` + `docs/history/*`,
`compiler-v2/grammar/fc.grammar.json` (398 dòng), `compiler-v2/parser/testdata/matrix-manifest.json`,
`.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md` (`G-001..G-088`),
`docs/superpowers/specs/2026-12-26-compiler-v2-grammar-engine-design.md`,
`.agents/memory/{DECISIONS,EVIDENCE,DEBT}.md`, `.agents/HANDOFF.md`, `AGENTS.md`, `docs/REFERENCE-INDEX.json`.

---

## 1. Authority & thứ tự ưu tiên

| Nguồn                                                                       | Vai trò                                                                                                              | Bằng chứng                                                               |
| --------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| `project.fc-format/docs/GRAMMAR.md` (1066 dòng)                             | Single source of truth ngữ pháp (§2 token, §8.1 precedence, §11 ambiguity, §13 rule index, §14 concordance 301 file) | `AGENTS.md` luật spec-first (D-059)                                      |
| `compiler/internal/parser/grammar/FCGLexer.g4` (136) + `FCGParser.g4` (144) | 124 rule OB56 dựng từ ATN stock                                                                                      | E-058: set bằng đúng 124 rule                                            |
| `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md`                                 | `G-001..G-088`: mỗi dòng có rule `.g4`, § `GRAMMAR.md`, WHY/HOW, invariant, fixture; không ô TBD                     | `G-084` fail-closed `DiagUnsupportedFeature`, `G-085` reject switch/case |
| `compiler-v2/grammar/fc.grammar.json`                                       | Spec typed 124 rule + 43 token MODE1 + 11 precedence levels + typeWords/assignOps/decorators/composites              | Archguard/authority; E-058                                               |
| `compiler-v2/parser/testdata/matrix-manifest.json`                          | 379/379 expected accept (48 stock 1.14.0 + 324 PVZ + 7 authored) với 3 JSONL sha256                                  | E-059; oracle `//go:build oracle` + `lab/grammar-oracle/run.sh`          |

---

## 2. Bảng 124 rule `.g4` ↔ `fc.grammar.json` ↔ `G-xxx`

Sinh trực tiếp từ 124 phần tử `rules` của `fc.grammar.json` đối chiếu `PHASE-3-GRAMMAR-DECISIONS.md`. `(implicit)` = rule cấu trúc được bao phủ bởi G của rule cha / nhóm G.

|   # | Rule                          | G-xxx trực tiếp                                 |
| --: | ----------------------------- | ----------------------------------------------- |
|   1 | `sourceFile`                  | G-008                                           |
|   2 | `headerFile`                  | G-008, G-011                                    |
|   3 | `headerDecl`                  | (implicit G-015..G-022)                         |
|   4 | `defineType`                  | G-015                                           |
|   5 | `defineTypeHeader`            | G-015                                           |
|   6 | `defineFuncPointType`         | G-016                                           |
|   7 | `decoratorForTypeDecl`        | (implicit G-012/G-013)                          |
|   8 | `decoratorCustomDecl`         | G-012                                           |
|   9 | `decoratorAcceptDecl`         | G-013                                           |
|  10 | `decoratorElementDecl`        | G-013                                           |
|  11 | `decoratorForAliasDecl`       | (implicit G-012)                                |
|  12 | `defineAlias`                 | G-017                                           |
|  13 | `defineAliasHeader`           | (implicit G-017)                                |
|  14 | `aliasStmt`                   | G-017, G-051                                    |
|  15 | `decoratorForEnumDecl`        | (implicit G-012/G-013)                          |
|  16 | `defineEnum`                  | G-018                                           |
|  17 | `defineEnumHeader`            | (implicit G-018)                                |
|  18 | `enumBlock`                   | G-018                                           |
|  19 | `decoratorForEnumElementDecl` | (implicit G-012)                                |
|  20 | `enumStmtDecl`                | G-018                                           |
|  21 | `enumStmt`                    | G-018                                           |
|  22 | `defineTuple`                 | G-019                                           |
|  23 | `tupleBlock`                  | G-019                                           |
|  24 | `decoratorForComponentDecl`   | (implicit G-013)                                |
|  25 | `decoratorBridgingDecl`       | G-013                                           |
|  26 | `decoratorCombineDecl`        | G-013                                           |
|  27 | `defineComponent`             | G-020                                           |
|  28 | `defineComponentHeader`       | G-020                                           |
|  29 | `componentDecl`               | G-020                                           |
|  30 | `componentFieldDecl`          | G-020                                           |
|  31 | `componentBlockDecl`          | (implicit G-020)                                |
|  32 | `decoratorForFuncDecl`        | (implicit G-012)                                |
|  33 | `defineFunc`                  | G-021                                           |
|  34 | `funcHeaderDecl`              | G-021                                           |
|  35 | `anonFuncHeaderDecl`          | G-016, G-046, G-050                             |
|  36 | `decoratorForEventDecl`       | (implicit G-012)                                |
|  37 | `defineEvent`                 | G-021                                           |
|  38 | `eventHeaderDecl`             | G-021                                           |
|  39 | `defineGraph`                 | G-022                                           |
|  40 | `decoratorForGraph`           | (implicit G-012)                                |
|  41 | `declareGraph`                | G-022                                           |
|  42 | `declareGraphBlock`           | (implicit G-022)                                |
|  43 | `declareGraphDefProp`         | G-022                                           |
|  44 | `declareGraphDefFunc`         | (implicit G-022)                                |
|  45 | `graphFile`                   | G-008, G-011                                    |
|  46 | `importDecl`                  | (implicit G-009/G-010)                          |
|  47 | `importFile`                  | G-009, G-010, G-079                             |
|  48 | `importPartFile`              | G-010, G-079                                    |
|  49 | `graphDecl`                   | G-023                                           |
|  50 | `graphBlock`                  | G-023                                           |
|  51 | `graphElementList`            | G-023                                           |
|  52 | `decoratorForFieldDecl`       | (implicit G-012/G-014)                          |
|  53 | `decoratorReadOnlyDecl`       | (implicit G-012)                                |
|  54 | `propertyDecl`                | G-023                                           |
|  55 | `fieldDecl`                   | G-019                                           |
|  56 | `identLiteralValue`           | (implicit G-023, V1 `parser_hand.go:1084-1134`) |
|  57 | `anonFuncDecl`                | G-031, G-034                                    |
|  58 | `funcDecl`                    | G-023                                           |
|  59 | `eventDecl`                   | G-023                                           |
|  60 | `eventListenHeaderDecl`       | (implicit G-023)                                |
|  61 | `signature`                   | G-024, G-050                                    |
|  62 | `result`                      | G-024, G-076                                    |
|  63 | `parametersWithOut`           | G-024                                           |
|  64 | `parameterWithOutDecl`        | G-025                                           |
|  65 | `outVar`                      | G-025, G-027                                    |
|  66 | `parameters`                  | G-026                                           |
|  67 | `parameterDecl`               | G-026                                           |
|  68 | `codeBlock`                   | G-038                                           |
|  69 | `statementList`               | G-028                                           |
|  70 | `statement`                   | G-028, G-085                                    |
|  71 | `returnStmt`                  | G-029                                           |
|  72 | `breakStmt`                   | G-029                                           |
|  73 | `continueStmt`                | G-029                                           |
|  74 | `expressionStmt`              | G-035, G-038                                    |
|  75 | `ifStmt`                      | G-035                                           |
|  76 | `ifBranchStmt`                | G-035                                           |
|  77 | `elseBranchStmt`              | G-035                                           |
|  78 | `elseIfBranchStmt`            | G-035                                           |
|  79 | `forExpression`               | (implicit G-036/G-037)                          |
|  80 | `forExpressionStmt`           | (implicit G-036/G-037)                          |
|  81 | `forStmt`                     | G-036                                           |
|  82 | `forClause`                   | G-036                                           |
|  83 | `rangeClause`                 | G-037, G-086                                    |
|  84 | `whileStmt`                   | G-038                                           |
|  85 | `localVarDecl`                | G-031                                           |
|  86 | `varSelfModify`               | G-032                                           |
|  87 | `varModify`                   | G-033                                           |
|  88 | `funcPointModify`             | G-034                                           |
|  89 | `funcCallStatement`           | G-030                                           |
|  90 | `expressionBitShiftOp`        | (implicit G-006/G-082)                          |
|  91 | `expression`                  | G-039..G-045, G-076, G-080..G-082, G-087        |
|  92 | `primaryExpr`                 | (implicit G-039)                                |
|  93 | `index`                       | G-042, G-081                                    |
|  94 | `outVarArgExpr`               | G-027, G-041                                    |
|  95 | `operand`                     | G-045                                           |
|  96 | `typeofExpr`                  | G-044                                           |
|  97 | `literalList`                 | G-053, G-054                                    |
|  98 | `colorV`                      | G-052                                           |
|  99 | `vectorV`                     | G-052, G-053                                    |
| 100 | `listV`                       | G-054, G-057                                    |
| 101 | `listT`                       | G-047, G-049, G-054                             |
| 102 | `tupleV`                      | G-055                                           |
| 103 | `tupleLiteralType`            | G-055                                           |
| 104 | `tupleNamedFieldList`         | G-055                                           |
| 105 | `tupleNamedField`             | G-055                                           |
| 106 | `mapV`                        | G-056                                           |
| 107 | `mapLiteralList`              | G-056                                           |
| 108 | `mapLiteralListItem`          | G-056                                           |
| 109 | `mapT`                        | G-047, G-049, G-056                             |
| 110 | `entityT`                     | G-047, G-049                                    |
| 111 | `locStrV`                     | G-057                                           |
| 112 | `domainType`                  | G-046, G-049                                    |
| 113 | `type_`                       | G-015, G-016, G-046                             |
| 114 | `typeReservedWord`            | G-046, G-047                                    |
| 115 | `general_identifier_token`    | G-048                                           |
| 116 | `typeNotReservedWord`         | G-046                                           |
| 117 | `qualifiedIdent`              | G-009, G-010, G-079, G-086 + mọi decl           |
| 118 | `basicLit`                    | G-052                                           |
| 119 | `nil_`                        | G-052                                           |
| 120 | `boolV`                       | G-052                                           |
| 121 | `integer`                     | G-052                                           |
| 122 | `float_`                      | G-052                                           |
| 123 | `string_`                     | G-009, G-010, G-052                             |
| 124 | `eos`                         | G-002, G-011, G-014, G-028                      |

---

## 3. Tổng hợp `G-001..G-088` (giữ nguyên làm gate Hướng 2)

| Nhóm              | ID             | Nội dung chốt                                                                                                                                                                        | Đánh giá khi chuyển Hướng 2                                                                                                                      |
| ----------------- | -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| G1 Lexer & NLSEMI | `G-001..G-007` | 2 mode + 43 token MODE1; `EOS`/channel1; keyword/type words; Unicode ident; số/literal longest-match; operator longest-first & `<<`/`>>` không token đơn; comment channel 1          | **GIỮ NGUYÊN VĂN**; đây là điểm khác biệt lớn nhất giữa reboot (`syntax/lexer.go` không MODE1) và V1/hướng 2                                     |
| G2 File/Import    | `G-008..G-011` | `.fcg` vs `.fcc`; alias bắt buộc/1 token; `import X [as A] from`                                                                                                                     | **GIỮ**                                                                                                                                          |
| G3 Declarations   | `G-012..G-023` | decorator custom/accept/element/combine/bridging/readonly; stacked `eos`; define/alias union/enum/tuple/component/func/event/declare graph/graph                                     | **GIỮ** (lưu ý rule chưa có V1 fixture 3 rule: `anonFuncDecl`, `decoratorBridgingDecl`, `funcPointModify` — theo `ORACLE_FULL_RULES=1` 121/124)  |
| G4 Signatures     | `G-024..G-027` | result optional, `out var` 1 unit, default `basicLit`, call-site out arg                                                                                                             | **GIỮ**                                                                                                                                          |
| G5 Statements     | `G-028..G-038` | follow-set recovery; return/break/continue; start/wait call; var decl không đoán type; ++/--; 10 assign ops; func-point assign; if/else; for bounds/step/range; while                | **GIỮ**                                                                                                                                          |
| G6 Expressions    | `G-039..G-045` | 11 precedence levels Pratt data-driven; cast `as`; `(out var...)`; postfix/call/index/generic; unary; typeof; thisEntity/globalEntity                                                | **GIỮ** (đối chiếu V1 `parser_hand.go:589-603` có 13 mức tách cast/call/postfix; phải khóa bằng fixture `expr_cast.fcg` để không lệch)           |
| G7 Types          | `G-046..G-051` | `domainType`, reserved/general type words, `listT/mapT/entityT` type-position, func type, alias AND/OR                                                                               | **GIỮ**                                                                                                                                          |
| G8 Literals       | `G-052..G-057` | basicLit, vectorV, listV/tupleV/mapV, locStrV                                                                                                                                        | **GIỮ**                                                                                                                                          |
| G9 8 Ambiguities  | `G-075..G-082` | NLSEMI; generic `<...>` vs comparison; `{` composite vs block; first-separator map/struct/data; import alias 1 token; unary vs binary; `[` decorator vs index; `<<`/`>>` & `out var` | **GIỮ**; đối chiếu cơ chế V1 `parseExprRetry` + `noTuplePrefix` + `braceLiteral` + `tryIdentLiteralValue` (đã ghi trong `V1-PARSER-EVIDENCE.md`) |
| G10 OB56 delta    | `G-083..G-085` | mọi khác biệt ghi entry trước code; rule chưa cài fail-closed `DiagUnsupportedFeature`; switch/case reject                                                                           | **GIỮ**                                                                                                                                          |
| G11 OB56 pinned   | `G-086..G-088` | `for item in items` / `for _, element in elements`; `effect<Effect>.Color = tint`, `List.Contain(...)`; `Type{Field = value}`                                                        | **GIỮ** (E-060)                                                                                                                                  |

**Mâu thuẫn cần ghi nhận (mâu thuẫn tài liệu, không phải mâu thuẫn ngữ pháp):**

1. `E-058` chọn **Option A** (declarative data + generic engine) và đánh giá Option B "rule-per-function dễ trượt vá hàm"; người dùng sau đó chốt **Hướng 2** = explicit rule-per-function kiểu V1. Phải sửa plan/ghi ADR mới trước khi code, không lệch lặng lẽ (luật `core-rewrite-guard` #9).
2. `PHASE-3-GRAMMAR-DECISIONS.md:63` (G-033) bị vỡ bảng markdown do `|=|` không escape — cần sửa thành `\|=\|`/`\`|=\`` khi cập nhật plan.
3. `G-040` ghi cast ở mức postfix mạnh nhất; V1 `parser_hand.go:608` đặt `precCast=13` cao nhất (trước cả `precCall=12`), tức `a + b as float` → `a + (b as float)` — cần khóa bằng `expr_cast.fcg` tương đương V1.
4. `G-008` ghi `.fcg → graphFile, .fcc → headerFile` do caller quyết định, trong khi V1 `parser_hand_file.go:14-44` `looksLikeGraphFile()` quyết định bằng lookahead token (không phụ thuộc extension). Hướng 2 cần chọn một trong hai và khóa bằng `matrix-manifest.json`.

---

## 4. Matrix 379/379 & oracle chống tự lừa

`matrix-manifest.json`:

- `stock.1140`: 48 file `C:\Users\N0BODY\.vscode\extensions\craftlandstudio.ffugclanguage-1.12.0\library\release`, sha256 JSONL `c7e1c8eb7dd0d3d25e73d8407213522b3d578b1aa2dddf439ce4748641f7d6f8`.
- `project.pvz`: 324 file `...PlantsVsZombiesFCC\Assets`, sha256 `830ad6cbf7fc81e60669b349568cf800a10f9ce7c2f0509d18b5a7271e2f4e9f`.
- `compiler-v2.authored`: 7 fixture, sha256 `ef62882533188a6618c4bab7ee652bd95401de19c19c1201f99ccee8beff6462`.
- Tổng 379 accept / 0 reject. `lab/grammar-oracle/run.sh` tái sinh đúng 3 sha256 (E-059).
- `go list -deps ./compiler-v2/...` sạch ANTLR; ANTLR chỉ tồn tại ở `compiler/internal/parser/antlroracle` dưới `//go:build oracle` và `lab/`.
- `ORACLE_FULL_RULES=1` (E-060) đo **121/124 rule** xuất hiện trong 379 file; 3 rule chưa có fixture: `anonFuncDecl`, `decoratorBridgingDecl`, `funcPointModify` → phải bổ sung fixture trước khi nhận "đầy đủ 124/124 hành vi".

---

## 5. Chỉ mục quyết định / bằng chứng / nợ còn hiệu lực

- **D-055** big-bang clean-room `compiler-v2`, V1 đóng băng làm baseline/fallback, không copy `compiler2/` archived (xem cuối `DECISIONS.md`).
- **D-056** `AGENTS.md` + `docs/REFERENCE-INDEX.json` là nguồn path/hash thật, không mò/đoán.
- **D-057** cache quota gộp, auto-prune, không touch-on-hit, không fsync rebuildable, rotate log.
- **D-058** baseline E-052 là ngưỡng chặn regression >5%.
- **D-059** luật spec-first (GRAMMAR.md + `.g4` + oracle matrix trước code), cấm corpus làm debugger; **đã sửa** bằng D-062 bỏ gate coverage 95%.
- **D-061** Libraries pin v2 `a9cb8c43da710305a161a86eb9ad2c5d8aea91da2ddbf90152a904a48c2fda74` (canonical path+digest+size), không so hash với V1 `d2074b18…`.
- **D-062** gate test = core + edge + chống false positive, `-race`, parity/bench có số; **không ép coverage ≥95%**.
- **E-052..E-060** (xem `.agents/memory/EVIDENCE.md`): baseline, cache containment 1.8→1.1 GB, Phase 1, Phase 2 (20.16 ms / 4.19 MB / 1,396 allocs), Phase 1.2 hardening, Phase 3.0/3.1/3.2 (379/379, fuzz 30s PASS, bench 1.83 s / 137 MB / 1,006k allocs).
- **DEBT-001** fixed ID / GenCustomUID (đã REA-root-caused bởi IDA ở `.agents/audit/IDA-FACT-EVIDENCE.md`: stock counter không ổn định → không áp bridge vào core mình); **DEBT-006** push remote thiếu GitHub credential; **DEBT-007** rule chưa cài fail-closed; **DEBT-008..011** hardening Phase 1.2.

---

## 6. Kết luận gate cho Hướng 2

Hướng 2 **không được** nới gate: mọi slice rewrite phải giữ đồng thời

1. `G-001..G-088` (đặc biệt 8 ambiguity + NLSEMI + fail-closed G-084/G-085),
2. `fc.grammar.json` 124/124 rule authority + archguard,
3. `matrix-manifest.json` 379/379 accept khớp oracle (0 mismatch), bổ sung fixture cho 3 rule còn thiếu,
4. V1 rule catalogue (`V1-PARSER-EVIDENCE.md`, `V1-BIND-EVIDENCE.md`, `V1-EMIT-WIRE-EVIDENCE.md`, `V1-INFRA-EVIDENCE.md`) làm bằng chứng `path:line` + comment gốc,
5. IDA/REA fact verdicts (`IDA-FACT-EVIDENCE.md`) chỉ dùng để **xét đúng/sai/không rõ**, không để vá diff-driven.
