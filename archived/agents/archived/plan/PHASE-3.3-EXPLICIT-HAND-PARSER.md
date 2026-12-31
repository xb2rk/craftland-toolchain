# Phase 3.3 — Explicit Hand-Written Frontend (Hướng 2)

> **Authority:** `.agents/memory/D-063` (Hướng 2), `E-061` (deep audit), `E-062` (`DEBT-012` CLOSED), `.agents/plan/PHASE-3-GRAMMAR-DECISIONS.md` (`G-001..G-088`), `compiler-v2/grammar/fc.grammar.json` (124/124 rule), `compiler-v2/parser/testdata/matrix-manifest.json` (**382/382 accept, 124/124 rule**), `project.fc-format/docs/GRAMMAR.md`, `ext.ffugclanguage/dist/server_syntax.js`.
> **Luật:** thay package, **xóa đường Option A trong cùng increment**, test đỏ ở boundary mới trước, gate sau mỗi slice. Không CST/ANTLR/dual-path/shim. Comment chỉ WHY/invariant. Không ép coverage 95% (D-062); core+edge+false-positive + `-race` + fuzz 30s + bench/baseline có số.
> **Không đụng:** opcode, wire field, type ID/opcode mapping, `BuiltinIndex`, allocator → Phase 4–5. Phase 3.3 = **0 truy vấn IDA/Ghidra** (Tầng 0 authority đủ).

## Điểm xuất phát

- ANTLR đã test-only (`//go:build oracle`, `lab/grammar-oracle/run.sh`); `go list -deps ./compiler-v2/...` sạch ANTLR.
- Option A đang chạy: `compiler-v2/lexer/engine.go` (213), `compiler-v2/parser/{engine,decl,stmt,expr}.go` (1.459), `compiler-v2/grammar/spec.go`, `compiler-v2/ast/ast.go` (535, typed AST đã đủ 124 rule → **mở rộng thay vì thay representation**), `compiler-v2/resolve/*` (phụ thuộc `ast`).
- `compiler-v2/parser/engine_test.go` có allowlist `[G-084]` cho 2 fixture `amb_anonfunc.fcg`, `stmt_funcpoint.fcg` → phải bỏ ở slice 3.3.6.

## Slice (mỗi slice: test đỏ → implement → xóa cũ → gate)

### 3.3.0 — Gate harness & contract

- Giữ `matrix-manifest.json` 382/382, `GRAMMAR.md`, `fc.grammar.json`, `lab/grammar-oracle`.
- Thêm harness differential `//go:build oracle` so token stream & cây parse với V1 `LexHand`/`HandSource` (không import V1 vào production hoặc test thường).
- Gate: `go test -tags oracle`, `go list -deps ./compiler-v2/...` sạch ANTLR, archguard `config/archguard_test.go` sạch.

### 3.3.1 — Hand lexer (thay `compiler-v2/lexer`)

- `token.go`: 129 hằng số từ `grammar.TokenKind` (authored bởi `FCGLexer.g4`), bảng `keywords` (59 từ, `mode1` flag), bảng `puncts` (longest-first), `mode1After()`.
- `hand.go`: 2 mode `DEFAULT`/`MODE1`, `EOS = ';' | block comment | newline run`, channel 1 cho WS/comment, longest-match, tie `\x`/octal → `BYTE_VALUE`, error-skip có progress, Unicode ident, raw/interp string, số/underscore, color hex, BOM reject.
- **Xóa** `lexer/engine.go`, `lexer/engine_test.go` trong cùng increment.
- Gate: differential token stream 382 file + systematic MODE1 probes; `FuzzLexer` 30s; `go test ./compiler-v2/... -race`.

### 3.3.2 — AST typed扩展 (`compiler-v2/ast`)

- `ast/ast.go` đã là sealed typed hierarchy → **mở rộng** với `Decorator`, `IdentLiteralValue`, `AssignOp` đủ 11 toán tử (G-033), `CompositeKind` (list/tuple/map), `ImportPartDecl`, `DefineFuncPointDecl`, `EventQualified`, `ForParen`, `FuncTypeRef` đầy đủ, giữ tương thích `resolve`.
- Gate: golden AST trên 10 fixture authored + 382 file; archguard.

### 3.3.3 — File / Import / Declaration / Decorator (`G-008..G-023, G-046..G-051, G-079, G-081`)

- `parser/hand.go` + `parser/hand_decl.go`: `sourceFile` → `looksLikeGraphFile()` token prediction; `importFile`/`importPartFile`; `headerDecl` + `scanHeaderKeyword`; `defineTypeOrFuncPoint`/`defineIsFuncPoint`; `aliasStmt` Pratt `AND>OR`; `enumBlock`; `tupleBlock`; `componentBlockDecl`; `decorators(ctx)` 9 context + `decoratorBody`.
- **Giữ `parser/engine.go` tạm** làm entry API đến slice 3.3.6; **xóa `parser/decl.go`** trong slice này.

### 3.3.4 — Signature & Statement (`G-024..G-038, G-085`)

- `parser/hand_stmt.go`: `signature`/`parametersWithOut`/`outVar` 1 đơn vị, default `basicLit`; `statementList` follow-set recovery; `return/break/continue`; `start/wait`; `var` không đoán type; `++/--`; 11 assign ops; `funcPointModify`; `if/else if/else`, `for` bounds/step/range, `while` + retry `noTuplePrefix=true`; **switch/case reject** `G-085`.
- **Xóa `parser/stmt.go`** trong slice này.

### 3.3.5 — Expression / Literal / Ambiguity (`G-039..G-045, G-052..G-057, G-075..G-082, G-086..G-088`)

- `parser/hand_expr.go`: Pratt **13 mức** (`precCast=13 > precCall=12 > precPostfix=11 > precUnary=10 …`, G-040); `parseExprRetry` generic-first + follow-set; `tryGenericPostfix`; `braceLiteral` (`listV→tupleV→mapV`); `tryIdentLiteralValue` 2 dạng; `atTupleLiteralTypeStart`; trailing comma; `typeof`, `thisEntity/globalEntity`.
- **Xóa `parser/expr.go`** trong slice này.

### 3.3.6 — Cutover Option A

- **Xóa** `parser/engine.go`, `grammar/spec.go`; đơn giản hóa `lexer.New()` / `parser.Parse()` không còn phụ thuộc `grammar.Spec`; cập nhật `config/archguard_test.go` edges nếu cần; bỏ allowlist `[G-084]` trong `parser/engine_test.go`; cập nhật `doc.go`.
- Gate tổng: **382/382 + 124/124 rule**, differential tree vs V1 `HandSource`, `FuzzParser` 30s, `go test -race`, `go vet`, `crafttool verify` + `doctor`, bench so E-060 (1.83 s / 137 MB / 1,006k allocs; regression >5% phải có lý do ghi trong commit).

## Rủi ro & khóa

| Rủi ro                                              | Khóa                                                |
| --------------------------------------------------- | --------------------------------------------------- |
| NLSEMI / MODE1 (43 token)                           | differential token stream + systematic MODE1 probes |
| 8 ambiguity `G-075..G-082`                          | speculative retry + follow-set + `noTuplePrefix`    |
| Cast precedence `a + b as float ≡ a + (b as float)` | `expr_cast.fcg` + oracle tree                       |
| 2 rule `[G-084]`                                    | implement + bỏ allowlist cùng increment             |
| Perf regex-from-option-A                            | dispatch first-byte/class, bench có số              |
| Dual-path                                           | mỗi slice xóa file cũ ngay khi xanh                 |

## Kết quả thực thi (E-063, 2026-12-27) — DONE toàn bộ 7 slice

- **Thay package**: `compiler-v2/lexer/hand.go` (explicit 2-mode/NLSEMI lexer, 129 token `grammar/tokens.go`), `compiler-v2/parser/{hand,hand_decl,hand_stmt,hand_expr}.go` (rule-per-function, Pratt 13 mức, follow-set retry), mở rộng `compiler-v2/ast/ast.go` (Decorator/ImportPart/DefineFuncPoint/IdentLiteral/MapEntry/Tuple/11 assign ops/CompositeKind).
- **Xóa trong cùng increment**: `lexer/engine.go`, `lexer/engine_test.go`, `parser/{decl,stmt,expr}.go`, `grammar/spec.go`; bỏ allowlist `[G-084]` trong `parser/engine_test.go`; archguard DAG sạch.
- **Gate**: oracle ANTLR **382/382 accept, 0 mismatch** (stock 48 + PVZ 324 + authored 10); differential vs V1 `LexHand`/`HandSource` **506 file/probes, 0 mismatch** (token stream + accept/reject); `ORACLE_FULL_RULES=1` **124/124 rule**; `FuzzLexer` 287k execs / `FuzzParser` 149k execs (30s mỗi cái) PASS; `go test ./compiler-v2/... -count=1 -race` + `go vet` + `crafttool verify`/`doctor` OK; `go list -deps` sạch ANTLR.
- **Bench (profile-driven)**: Option A E-060 `1.83 s / 137 MB / 1,006k allocs` → Hướng 2 `0.240 s / 74.3 MB / 407.5k allocs` (nhanh hơn 87%, ít hơn 46% bytes và 60% allocs). Tối ưu theo `pprof`: bỏ `cands` heap mỗi token MODE1, lọc channel 1 trong lúc scan, bỏ copy slice thứ 2.

## Nối tiếp

Phase 4: `BuiltinIndex` (parse `BuiltinSymbol.json` pinned `655e0099…` + `ValidateBuiltinScalars/Intrinsics`), `ir` + `bind` + `IDPolicy` key-addressed (DEBT-001), `Facts` typed. Phase 5: descriptor opcode/wire + `compwire` + `emit` + `validate`. Chỉ bật IDA/Ghidra khi có diff mà Tầng 1 không giải thích được (_diff detects, REA explains_).
