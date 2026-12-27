# V1-PARSER-EVIDENCE — Audit toàn bộ front-end V1 (lexer / hand parser / grammar / syntax index)

Phạm vi đã đọc trọn vẹn (không chỉ docs):

- `compiler/internal/parser/grammar/FCGLexer.g4` (136 dòng), `FCGParser.g4` (144 dòng) = **124 rule** (lexer + parser).
- `compiler/internal/parser/lexer_hand.go` (957 dòng), `parser_hand.go` (1263 dòng), `parser_hand_file.go` (429 dòng) = **2.649 dòng hand-written**.
- `compiler/internal/parser/lexer_equiv_test.go` (219), `parser_equiv_test.go` (295).
- `compiler/internal/syntax/{build,doc,index,indexbuild,kind,literals,node,project,sourcetype,tokind,wrapper, syntax_test}.go` (1.984 dòng).
- `compiler/internal/dialect/dialect.go` (283), `dialect_test.go` (147).
- Đối chiếu `C:\Users\N0BODY\Documents\Craftland Studio\Projects\PlantsVsZombiesFCC\tools\fc-format\docs\GRAMMAR.md`.

Quy ước: `path:line` là dòng thật đã đọc; comment trong dấu `"` là **nguyên văn**. Nhãn Hướng 2: **GIỮ** (external/hành vi bắt buộc), **THAY** (internal tự do), **BẪY** (điểm dễ lệch khi rewrite).

---

## 1. Kiến trúc front-end V1 & hợp đồng tương đương

`lexer_hand.go:1-5`:

> `// Hand-written FC lexer producing the same token stream as the ANTLR`
> `// lexer (grammar/FCGLexer.g4): two modes (DEFAULT and MODE1 with`
> `// semicolon insertion), longest match wins, ties go to the earlier`
> `// rule. Token type numbers mirror FCGLexer* constants exactly so the`
> `// differential test can compare streams token for token.`

`parser_hand.go:1-6`:

> `// Hand-written recursive-descent parser for the FC grammar producing`
> `// syntax.Node trees identical in shape to the ANTLR converter output`
> `// (syntax.Build over the generated parser). Rules mirror`
> `// grammar/FCGParser.g4 one to one; expression precedence follows the`
> `// ANTLR alternative order. Production cutover is Lane 5; until then`
> `// the ANTLR recognizer remains the oracle for differential tests.`

`syntax/index.go:3-8`:

> `// Index model produced by the compiler front end (moved from`
> `// internal/compiler in V2-3a, D-047/D-048): declarations, members and`
> `// file indexes are pure data over Node, so every later zone (alloc,`
> `// bind, emit, incremental codecs) depends on this package instead of`
> `// on the pipeline package. JSON tags are the parse-cache/snapshot`
> `// contract and must not change without a cache format bump.`

**Hướng 2:** Đây chính là nền tảng của Hướng 2 — **GIỮ** mô hình "lexer hai chế độ + recursive descent rule-per-function + typed syntax.Node/Index", **THAY** mọi tham chiếu ANTLR bằng `fc.grammar.json` + 379/379 matrix làm authority. Không mang theo `syntax/build.go` (ANTLR tree → Node) hay `antlroracle` vào production; ANTLR chỉ ở `//go:build oracle`.

---

## 2. Lexer: 124 token + hai mode + NLSEMI

### 2.1 Bảng token & mode

- `lexer_hand.go:15-147` định nghĩa `TokEOF=-1` và 129 token `1..129` khớp `FCGLexer*.g4` rule order (`DEFINE=1 … OTHER=129`). **GIỮ** bảng số này nếu muốn tương thích `TokKind` / differential test; trong Hướng 2 có thể thay bằng enum có tên (`TokenKind`), nhưng phải giữ **thứ tự ưu tiên** (longest match, ties → rule sớm hơn).
- `lexer_hand.go:149-157` `HandToken{Type,Text,Channel,Line,Col}` — line 1-based, col 0-based (`lexer_hand.go:149-150`: `// Line is 1-based, Col 0-based, matching the ANTLR token conventions.`).
- `lexer_hand.go:159-224` `keywords` 59 từ, `mode1` flag = true cho danh sách kết thúc expression:
  `break, continue, return, thisEntity, globalEntity, object, Type, bool, int, int64, float, string, Color, Vector2, Vector3, Quaternion, List, Map, LocString, entity, true, false, nil`.
- `lexer_hand.go:242-286` `puncts` 45 mục, longest-match-first; `mode1` flag = true cho `++ -- ) } ] # >`.
- `FCGLexer.g4:36-38,43-44,47-64,65,67,69,71,76-79,86,109-125` → `-> mode(MODE1)` trên cùng tập trên; `FCGLexer.g4:131-136` `mode MODE1` gồm `WS_NLSEMI`, `COMMENT_NLSEMI`, `LINE_COMMENT_NLSEMI`, `EOS = (';' | blockComment | newlineRun)`, `OTHER` (empty match → về DEFAULT_MODE, channel 1).

### 2.2 Cơ chế auto-semicolon (`MODE1`)

`lexer_hand.go:316-351` `LexHand`:

> `// LexHand tokenizes src with the hand lexer and returns the full token`
> `// stream (including hidden-channel tokens and a final EOF token) plus`
> `// the count of token recognition errors (unmatched characters, which`
> `// ANTLR skips after reporting).`

- Vòng lặp `l.next()` → nếu `tokErrorSkip` (`lexer_hand.go:10-12`: `// tokErrorSkip is an internal sentinel: skip n input bytes as a lexer recognition error without emitting a token (ANTLR error recovery).`) thì `l.advance(n); l.errs++`; nếu `n<0` thì skip 1 rune + `errs++`; khi `tok.mode1After()` → `l.mode1=true`; khi `TokEOS` hoặc `TokOTHER` → `l.mode1=false` (`lexer_hand.go:342-347`).
- `lexer_hand.go:353-366` `mode1After()` liệt kê đúng tập token chuyển sang MODE1 (kể cả `TokIDENTIFIER`, mọi literal, `TokRPAREN/TokRCURLY/TokRBRACKET`, `++`, `--`, `#`, `>`).
- `lexer_hand.go:474-517` `nextMode1()` xây candidates `WS_NLSEMI/COMMENT_NLSEMI/LINE_COMMENT_NLSEMI/EOS`, chọn **độ dài lớn nhất**; nếu không có → `TokOTHER` (empty, channel 1, `mode1=false`). `EOS` phát ở channel 0, các hidden ở channel 1 (`lexer_hand.go:512-516`).

**BẪY Hướng 2:** NLSEMI không phải "chèn `;`" đơn giản — nó là **chuyển mode sau token kết thúc expression**, và `EOS` bao gồm cả block comment `/*...*/` lẫn newline run; `TokGREATER` bật MODE1 để `a > b` kết thúc câu lệnh nhưng `>>` / `>=` / `>` trong generic type lại cần xử lý riêng ở parser (`genericFirst`). Phải test riêng probe MODE1 (`lexer_equiv_test.go:155-161`: `// lexerProbes returns systematic probe inputs ... Each probe is checked bare and in MODE1 contexts (after an identifier), which is where the guessed patterns from the reconstructed grammar (lost characters in .g4 text) can diverge.`).

### 2.3 Số literal, chuỗi, escape, comment

- `lexer_hand.go:383-472` `nextDefault()`: whitespace (`TokWS`), terminator (`TokTERMINATOR`), `/` → block/line comment hoặc error-skip **to EOF** cho block comment chưa đóng (`lexer_hand.go:399-409`: `// Unterminated block comment: ANTLR consumes to EOF.`), `#` → `TokCOLORHEX`, `"`/`\``/`'`→ string/raw/rune,`\` → escape, digit hoặc `.digit` → `numberToken`, `_`/non-ASCII/ASCII letter → `identToken`, còn lại punctuation longest-match.
- `lexer_hand.go:432-445` escape: `// ANTLR tie-breaks \x and octal escapes to BYTE_VALUE (the HEX/OCTAL_BYTE_VALUE rules are unreachable duplicates).` → `TokBYTEVALUE` cho `\x`/octal, `TokLITTLEUVALUE` cho `\u`, `TokBIGUVALUE` cho `\U`. **GIỮ** tie-break này (FCGLexer.g4:119-123 có 3 rule trùng chéo).
- `lexer_hand.go:595-601` `failLen`: `// failLen guarantees error-skip progress.` (tối thiểu 1 byte).
- `lexer_hand.go:603-660` `interpretedStringLen`/`rawStringLen`/`runeLitLen`: trả `(matchLen, failLen)`; `runeLitLen` có comment `// ANTLR consumes the offending newline too.` (`lexer_hand.go:651-653`); raw string ` ` `` (rỗng 2 ký tự) hợp lệ (`lexer_hand.go:625-627`).
- `lexer_hand.go:662-704` `byteEscapeLen`: octal cho phép `_` giữa các chữ số (`lexer_hand.go:696-700`), `\x`/`\u`/`\U` yêu cầu ít nhất 1 hex; `// byteEscapeLen returns the match length, or a negative marker plus the ANTLR error-skip length: viable prefix + the dead-end char.`
- `lexer_hand.go:706-715` `colorHexLen`: `#` + ít nhất 1 hex (`FCGLexer.g4:113`).
- `lexer_hand.go:717-784` `floatDigits`, `hexDigitsF`, `exponentLen`, `digitTail`: underscore **không được ở đầu/cuối** chuỗi số; `digitTail` (`lexer_hand.go:765-766`): `// digitsWithUnderscores matches the integer-literal tail: first digit class required, then (('_'?) digit_class)*.`
- `lexer_hand.go:786-858` `numberToken`: longest-match giữa `DECIMAL_LIT`, `BINARY_LIT`, `OCTAL_LIT`, `HEX_LIT`, `FLOAT_LIT`, `HEX_FLOAT_LIT` (`0x` lowercase only per `lexer_hand.go:847`), `IMAGINARY_LIT`; tie-breaks theo rule order. `FCGLexer.g4:109-117` là authority. `DECIMAL_FLOAT_LIT` (110) / `BYTE_VALUE` (119) / `OCTAL_BYTE_VALUE` (120) / `HEX_BYTE_VALUE` (121) / `LITTLE_U_VALUE` (122) / `BIG_U_VALUE` (123) / `TERMINATOR`/`WS` dạng tổ hợp là các rule bị chặn bởi rule trước (unreachable/duplicate) — **GIỮ** để bảng số không lệch, nhưng Hướng 2 có thể gom vào một bảng rule duy nhất có comment giải thích tie-break.
- `lexer_hand.go:860-957` `floatLitLen`/`hexFloatLen`/`imaginaryLen`: 3 alternative mỗi loại theo `FCGLexer.g4:114-117`; exponent bắt buộc cho dạng `digits exp`, `0x...pExp`.

---

## 3. Parser: ánh xạ từng rule `FCGParser.g4` → hàm V1 (`path:line`)

Tất cả 70 parser rule (FCGParser.g4:6-144) có hàm tương ứng trong `parser_hand.go` / `parser_hand_file.go`. Bảng dưới là **mapping đầy đủ**, kèm quyết định xử lý ambiguity.

### 3.1 File level & import (`parser_hand_file.go:7-99`)

| `.g4` rule                                                                     | Hàm V1                                                                                   | Ghi chú / bẫy                                                                                                                                                                                                                                                                                       |
| ------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `sourceFile: graphFile \| headerFile` (6)                                      | `sourceFile` `parser_hand_file.go:7-12`                                                  | `looksLikeGraphFile()` `parser_hand_file.go:14-44`: `// looksLikeGraphFile predicts sourceFile's alternative the way ANTLR adaptive prediction does: skip imports, decorators and an optional STATIC, then check for GRAPH.` **GIỮ** chiến lược lookahead có bound này (không backtrack toàn file). |
| `headerFile` (7), `headerDecl` (8)                                             | `headerFile:72-79`, `headerDecl:137-180`                                                 | `scanHeaderKeyword()` `185-205` bỏ decorator/SEMI/EOS rồi dispatch theo keyword. `headerDecl` comment `parser_hand_file.go:170-171`: `// Only defineFunc/defineEvent carry their eos here; every other define form ends with an internal eos in its own rule.` **BẪY** dễ lệch EOS.                 |
| `graphFile` (50), `graphDecl` (54), `graphBlock` (55), `graphElementList` (56) | `graphFile:63-70`, `graphDecl:101-108`, `graphBlock:110-112`, `graphElementList:114-133` | `graphElementList` dispatch `FUNC/ASYNC`→`funcDecl`, `EVENT`→`eventDecl`, else `propertyDecl`; vòng có `if p.pos == before { p.advance() }` chống infinite loop (`128-130`).                                                                                                                        |
| `importDecl` (51), `importFile` (52), `importPartFile` (53)                    | `importDecl:81-86`, `importFile:88-90`, `importPartFile:92-99`                           | `importDecl` quyết định bằng `p.peek(1)` là string literal hay identifier (`82`). `importFile` **bắt buộc** `AS`, `importPartFile` `AS` optional + `FROM`.                                                                                                                                          |

### 3.2 Header declarations (`parser_hand_file.go:207-429`)

| `.g4` rule                                                                                                                                                                                                                    | Hàm V1                                                                                                                                        | Ghi chú / bẫy                                                                                                                                                                                                                                                                                     |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `defineType` (9), `defineTypeHeader` (10), `defineFuncPointType` (11)                                                                                                                                                         | `defineTypeOrFuncPoint:210-215`, `defineIsFuncPoint:217-239`, `defineType:241-245`, `defineTypeHeader:247-254`, `defineFuncPointType:256-259` | `defineTypeOrFuncPoint` comment `207-209`: `// defineTypeOrFuncPoint dispatches defineFuncPointType vs defineType: a top-level COLON after the type followed by an anonymous func header selects the func-pointer form.` `defineIsFuncPoint` quét depth-0 `COLON` tới `SEMI/EOS/EOF` (`217-239`). |
| `decoratorForTypeDecl` (12), `decoratorCustomDecl` (13), `decoratorAcceptDecl` (14), `decoratorElementDecl` (15), `decoratorForAliasDecl` (16)                                                                                | `decorators:1153-1159`, `curDecorator:1161-1163`, `decoratorWrapperKind:1165-1186`, `decoratorBody:1188-1229`                                 | 9 `decoratorContext` (`1138-1150`) quyết định `syntax.Kind` wrapper; `decoratorBody` dispatch theo `ACCEPT/ELEMENT/BRIDGING/COMBINE/READONLY/IDENTIFIER` (`1190-1228`). **GIỮ** context-sensitive wrapper kind vì `syntax.IndexParsedFile` dựa vào nó.                                            |
| `defineAlias` (17), `defineAliasHeader` (18), `aliasStmt` (19)                                                                                                                                                                | `defineAlias:261-265`, `defineAliasHeader:267-270`, `aliasStmt:1233-1235`, `parseAlias:1237-1263`                                             | `parseAlias` precedence climbing `OR=1, AND=2`, ngoặc đơn đệ quy `parseAlias(0)`.                                                                                                                                                                                                                 |
| `decoratorForEnumDecl` (20), `defineEnum` (21), `defineEnumHeader` (22), `enumBlock` (23), `decoratorForEnumElementDecl` (26), `enumStmtDecl` (27), `enumStmt` (28)                                                           | `defineEnum:272-276`, `defineEnumHeader:278-285`, `enumBlock:287-298`, `enumStmtDecl:300-304`, `enumStmt:306-313`                             | `PARTIAL` optional; `enumStmt` = `qualifiedIdent (ASSIGN basicLit)? eos`.                                                                                                                                                                                                                         |
| `defineTuple` (24), `tupleBlock` (25)                                                                                                                                                                                         | `defineTuple:315-317`, `tupleBlock:319-330`                                                                                                   | `tupleBlock` dùng `fieldDecl` + `eos` lặp tới `}`.                                                                                                                                                                                                                                                |
| `decoratorForComponentDecl` (29), `decoratorBridgingDecl` (30), `decoratorCombineDecl` (31), `defineComponent` (32), `defineComponentHeader` (33), `componentDecl` (34), `componentFieldDecl` (35), `componentBlockDecl` (36) | `defineComponent:332-336`, `defineComponentHeader:338-345`, `componentDecl:347-349`, `componentBlockDecl:351-366`                             | `ABSTRACT                                                                                                                                                                                                                                                                                         | PARTIAL` là **bắt buộc** khi có (`(ABSTRACT \| PARTIAL)?`trong`.g4:33`nghĩa là nhóm optional, không phải chọn lẫn);`componentFieldDecl`=`(decoratorForFieldDecl eos)* fieldDecl`. |
| `decoratorForFuncDecl` (37), `defineFunc` (38), `funcHeaderDecl` (39), `anonFuncHeaderDecl` (40)                                                                                                                              | `defineFunc:368-372`, `funcHeaderDecl:326-333`, `anonFuncHeaderDecl:335-342`                                                                  | `ASYNC` optional; `signature` xử lý ở `parser_hand.go:318-324`.                                                                                                                                                                                                                                   |
| `decoratorForEventDecl` (41), `defineEvent` (42), `eventHeaderDecl` (43)                                                                                                                                                      | `defineEvent:374-378`, `eventHeaderDecl:380-382`                                                                                              | `EVENT qualifiedIdent parameters`.                                                                                                                                                                                                                                                                |
| `decoratorForGraph` (45), `declareGraph` (46), `declareGraphBlock` (47), `declareGraphDefProp` (48), `declareGraphDefFunc` (49), `defineGraph` (44)                                                                           | `defineGraph:384-388`, `declareGraph:390-397`, `declareGraphBlock:399-416`, `declareGraphDefProp:418-420`, `declareGraphDefFunc:422-429`      | `declareGraphBlock` dispatch `atAnonFuncStart()` (`parser_hand.go:186-188`) để chọn func vs prop.                                                                                                                                                                                                 |

### 3.3 Types & signature (`parser_hand.go:165-342`)

- `generalIdentTypes` (`165-168`): `ELEMENT, FROM, TYPE, COLOR, LIST, MAP, ENTITY, IDENTIFIER` → `general_identifier_token` (`FCGParser.g4:135`).
- `reservedTypeWords` (`172-176`): `OBJECT, BOOL, INT, INT64, FLOAT, STRING, VECTOR2, VECTOR3, QUATERNION, LOC_STRING, STRUCT, EXPORT` → `typeReservedWord` (`FCGParser.g4:134`).
- `atDomainTypeStart` (`180-184`) thêm `ENTITY/LIST/MAP/ASYNC/FUNC`; `atAnonFuncStart` (`186-188`) = `FUNC` hoặc `ASYNC FUNC`.
- `domainType` (`227-234`): optional `qualifiedIdent DOT` prefix + `typeRule`; `typeRule` (`236-254`) dispatch theo `ENTITY <`, `LIST <`, `MAP <`, reserved, anon func header, general ident. `entityT` (`256-258`), `listT` (`260-262`), `mapT` (`264-266`).
- `signature` (`318-324`): `parametersWithOut` + optional `Result` **chỉ khi** `atDomainTypeStart()` (đây là phát hiện phụ thuộc FOLLOW, không phải lookahead mù). `parametersWithOut` (`284-297`), `parameterWithOutDecl` (`272-282`), `outVar` (`268-270`), `parametersRule` (`303-316`), `parameterDecl` (`299-301`).

### 3.4 Literals & operands (`parser_hand.go:344-585`)

- `basicLit` (`346-372`): `nil_`, `boolV`, `integer` (có `MINUS` prefix), `float_` (có `MINUS`), `string_`, `colorV`, `vectorV`. `FCGParser.g4:138-143`.
- `vectorV` (`374-381`), `braceBody` (`383-394`) comment: `// braceBody parses the optional body (COMMA eos)? tail shared by vectorV/listV/tupleV/mapV after the opening brace.`; `literalList` (`396-406`), `listV` (`408-419`), `tupleV` (`421-432`), `atTupleLiteralTypeStart` (`434-442`), `tupleLiteralType` (`444-451`), `tupleNamedFieldList` (`453-463`), `tupleNamedField` (`465-467`), `mapV` (`469-480`), `mapLiteralList` (`482-492`), `mapLiteralListItem` (`494-496`), `locStrV` (`498-502`), `typeofExpr` (`504-506`).
- `operand` (`508-538`): dispatch `TYPEOF`, `THISENTITY/GLOBALENTITY`, `LOCSTRING`, `LCURLY`→`braceLiteral`, `LIST <` với `specSucceeds(... && at(TokLCURLY))`, `MAP <` tương tự, `!noTuplePrefix && atTupleLiteralTypeStart()`→`tupleV`, `atBasicLitStart()`→`basicLit`, `atGeneralIdent()`→`qualifiedIdent`.
- `braceLiteral` (`566-576`) comment: `// braceLiteral parses a bare {...} operand by trying the grammar alternatives in order (listV, tupleV, mapV) and keeping the first that parses cleanly to the closing brace.` → **BẪY**: speculative backtracking có chủ đích để phân biệt 3 literal dạng `{...}`; fallback `return p.listV()`.
- `specNode` (`554-564`), `specSucceeds` (`578-585`) luôn khôi phục `pos` + `errs`.

### 3.5 Expressions & precedence (`parser_hand.go:587-785`)

Bảng precedence `589-603` (cao → thấp): `precCast=13 (AS)`, `precCall=12`, `precPostfix=11 (DOT, index, generic <...>)`, `precUnary=10`, `precMul=9`, `precAdd=8`, `precShift=7`, `precBitAnd=6`, `precBitXor=5`, `precBitOr=4`, `precCompare=3`, `precLogicalAnd=2`, `precLogicalOr=1`. Khớp thứ tự alternative `FCGParser.g4:96-111`.

- `parseExprRetry` (`72-91`) comment nguyên văn:
  > `// parseExprRetry parses an expression under the uniform ambiguity`
  > `// procedure: try the generic-postfix reading of '<' first (ANTLR`
  > `// alternative order); if the parse does not finish cleanly at a`
  > `// follow token, rewind and reparse with the comparison reading.`
  > `// Nested entry points retry independently against their own follow`
  > `// sets. Only genuinely ambiguous inputs (both readings complete`
  > `// cleanly) can diverge from ANTLR's simulation tie-break.`
- `follow*` sets (`46-59`, `1091-1093`): `followTerm`, `followCommaRParen`, `followCommaRCurly`, `followRParen`, `followRBracket`, `followColon`, `followComma`, `followLCurly`, `followCommaLCurly`, `followLCurlyRParen`, `followStatement` (`61-70`), `followFieldValue` (`1091-1093`).
- `withTupleAllowed` (`93-102`) comment: `// withTupleAllowed runs fn with tuple-literal prefixes allowed, restoring the enclosing noTuplePrefix state afterwards. Used when entering nested contexts (parens, call arguments, indexes, brace literals) inside a reparsed condition head.`
- `tryGenericPostfix` (`681-711`): speculative `< domainType (, domainType)* >`; chỉ chạy khi `genericFirst=true`; rewind nếu không gặp `TokGREATER`.
- `parsePrefix` (`749-762`): `MINUS` + `DECIMALLIT/FLOATLIT/HEXFLOATLIT` đi thẳng `parsePrimary()` (literal âm, không phải unary operator) — khớp `FCGParser.g4:141-142`.
- `parsePrimary` (`764-785`): `( outVarArgExpr (, outVarArgExpr)* )` đặc biệt khi `peek(1)==TokOUT`; ngoặc thường retry `followRParen`; else `KindPrimaryExpr(operand())`.
- `callArguments` (`713-718`), `callArgumentList` (`720-733`) cho phép trailing comma trước `)`, `callArgument` (`735-740`), `indexRule` (`742-747`), `binaryOp` (`653-679`), `expressionStmt` (`789-794`) comment: `// ANTLR always takes the expression alternative here; the parenthesized form is expression's own paren alternative. The retry follow set is the codeBlock opener (grammar FOLLOW).`

### 3.6 Statements (`parser_hand.go:787-1039`)

- `codeBlock` (`796-803`), `statementList` (`805-819`): bỏ `SEMI/EOS` rồi `statement + eos`, có guard `if p.pos == before { p.advance() }` (`814-816`).
- `statement` (`821-842`) dispatch `VAR/RETURN/BREAK/CONTINUE/IF/FOR/WHILE` else `exprStatement`.
- `canStartExpression` (`844-855`), `returnStmt` (`857-863`), `localVarDecl` (`865-876`), `assignRHS` (`878-883`) (nhận `anonFuncDecl`), `anonFuncDecl` (`885-887`).
- `compoundAssignTypes` (`889-894`) 10 toán tử `+= -= *= /= %= &= ^= |= >>= <<=`.
- `exprStatement` (`896-932`) comment: `// exprStatement parses the expression-led statement forms: varSelfModify, varModify, funcPointModify, funcCallStatement.` — thứ tự: prefix `START/WAIT` → `parseExprRetry(followStatement)` → `++/--` → compoundAssign → `ASSIGN` (+ `anonFuncDecl` → `KindFuncPointModify`) → `isCallShape(e)` (`934-942`, kiểm tra `Children[0].Kind==KindExpression && Children[1].TokType==TokLParen`) → `KindFuncCallStatement`.
- `ifStmt` (`944-956`), `ifBranchStmt` (`958-976`), `forStmt` (`978-993`), `forExpressionStmt` (`995-1003`), `forExpression` (`1005-1022`), `whileStmt` (`1024-1039`). Cả `ifBranchStmt`/`forStmt`/`whileStmt` đều có **retry với `noTuplePrefix=true`**, comment `parser_hand.go:966-968`:
  > `// The '{' after the head may have been eaten as a tuple literal:`
  > `// reparse the head with tuple prefixes disallowed (the codeBlock`
  > `// itself is unaffected).`

### 3.7 Graph members & field defaults (`parser_hand.go:1041-1134`)

- `funcDecl` (`1043-1045`), `eventDecl` (`1047-1049`), `eventListenHeaderDecl` (`1051-1061`) hỗ trợ `EVENT q1 DOT q2 parameters`.
- `propertyDecl` (`1063-1068`), `fieldDecl` (`1070-1081`), `fieldValue` (`1083-1089`): `tryIdentLiteralValue()` rồi fallback `operand()`.
- `tryIdentLiteralValue` (`1107-1134`) comment nguyên văn:
  > `// Full domainType DOT qid first (covers generic/reserved bases),`
  > `// then the type_-only base (Color.Red shapes where the greedy`
  > `// domainType DOT-branch would swallow the separator). Acceptance`
  > `// requires a clean parse landing on a field-value follow token.`
  > `followFieldValue = {SEMI, EOS, EOF, RCURLY, COMMA}` (`1093`); `specNodeFollow` (`1095-1105`).

---

## 4. Bằng chứng differential & coverage (`*_equiv_test.go`)

- `lexer_equiv_test.go:105-109`: `// TestHandLexerMatchesANTLR compares the hand lexer token stream with the ANTLR lexer over in-repo fixtures, and additionally over real project Assets when FC_EQUIV_PROJECTS_ROOT points at a directory of project checkouts (D:\Craftland Projects locally).`
- `lexer_equiv_test.go:155-160`: `// lexerProbes returns systematic probe inputs for differential lexer testing: numeric literal families, escapes outside strings, string and rune forms, color literals, identifier/keyword edges and operator clusters. Each probe is checked bare and in MODE1 contexts (after an identifier), which is where the guessed patterns from the reconstructed grammar (lost characters in .g4 text) can diverge.`
- `parser_equiv_test.go:49-52`: `// compareParses reports a mismatch message or "" when the parsers agree. Valid inputs (both zero errors) must produce identical trees; invalid inputs must at least agree on rejection.`
- `parser_equiv_test.go:143-147`: `// ambiguousSnippets are inputs both readings of which complete cleanly (genuinely ambiguous under the grammar): the hand parser resolves them by alternative order, ANTLR by simulation priority, so only accept/reject agreement is asserted for these.`
- `parser_equiv_test.go:192-196`: `// kindCoverageAllowlist lists grammar kinds legitimately absent from the fixture+project corpus, with reasons. Anything else missing is a coverage hole: new grammar rules must add fixtures exercising them before they can merge.`

**Hướng 2:** Thay cặp "hand vs ANTLR" bằng cặp **"engine Hướng 2 vs `matrix-manifest.json` 379/379 + `fc.grammar.json` 124/124"**; giữ nguyên nguyên tắc _mọi rule mới phải có fixture bắt buộc_ và _chỉ so accept/reject với input mơ hồ_.

---

## 5. Syntax tree & Index model (`compiler/internal/syntax/*`)

- `syntax/build.go:10-24`: ANTLR tree → `Node`; `Kind` lấy từ `GetRuleIndex()`, không từ tên rule; hai trường hợp đặc biệt (`node không phải terminal/RuleContext`, `rule index ngoài ruleNames`) tạo `KindError` mang `RawRule`. **Hướng 2: THAY/LOẠI** (không còn ANTLR trong production).
- `syntax/index.go:3-13`: `Index` gồm `Decl/Member/Param/Import/FileIndex`; `*Node` fields là pre-ID syntax pointers (read-only outside builders); JSON tags là parse-cache/snapshot contract. **GIỮ** ý tưởng "index thuần dữ liệu trước ID".
- `syntax/indexbuild.go:10-16` comment:
  > `// Index builders: turn a parsed syntax tree into the index model`
  > `// (FileIndex with declarations, members and references). They moved`
  > `// here from the compiler pipeline in V2-3b so later zones (loader in`
  > `// particular) index library sources without importing the pipeline.`
- `syntax/indexbuild.go:231-235` `IndexParsedFile(rel, digest, root, errs)` — imports, declarations, identifier refs/dotted chains, `digest` cho cache verify. Các helper chính: `nominalTypeDecl:44`, `MemberFromField:69`, `ParamsOf:91`, `MemberFromFunc:122`, `MemberFromEvent:152`, `collectMembers:193-195` (`// collectMembers walks a block subtree collecting member declarations without descending into their bodies.`), `graphBlockMembers:477`, `enumDecl:518`, `componentBases:558`, `declarationPlatform:572`, `SameParams:596`.

---

## 6. Tổng kết rule/dòng đã đọc & khuyến nghị Hướng 2

| Nhóm               | File                                          |           Dòng | Trạng thái |
| ------------------ | --------------------------------------------- | -------------: | ---------- |
| Grammar authority  | `FCGLexer.g4`, `FCGParser.g4`                 | 280 (124 rule) | Đọc trọn   |
| Hand lexer         | `lexer_hand.go`                               |            957 | Đọc trọn   |
| Hand parser        | `parser_hand.go`, `parser_hand_file.go`       |          1.692 | Đọc trọn   |
| Differential tests | `lexer_equiv_test.go`, `parser_equiv_test.go` |            514 | Đọc trọn   |
| Syntax/Index       | `syntax/*.go`                                 |          1.984 | Đọc trọn   |
| Dialect            | `dialect/*.go`                                |            430 | Đọc trọn   |
| **TỔNG**           | **19 file**                                   |      **5.857** | **100%**   |

**Giữ làm nền tảng Hướng 2:** (1) lexer 2-mode + NLSEMI + longest-match/tie-break; (2) recursive descent 1-hàm/1-rule, precedence climbing expression, speculative retry có follow-set; (3) typed AST + IndexParsedFile trước bind; (4) mọi rule mới phải có fixture + matrix gate.
**Không mang theo:** ANTLR runtime/oracle, `syntax/build.go`, `TokKind` dạng số nếu thay được bằng enum có tên, comment "Production cutover is Lane 5 / ANTLR remains oracle" (`parser_hand.go:5-6`) và nhãn parser version `fcg-antlr4.9.3-index-v6` (`incremental/parse.go:25`).
