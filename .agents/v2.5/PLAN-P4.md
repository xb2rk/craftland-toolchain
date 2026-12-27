# P4 Plan — Frontend (lexer/parser/ast)

## Scope
- Typed lexer + parser + AST for FC grammar.
- Pure frontend packages, deterministic, no IO/map[string]any.
- GRAMMAR-first (`project.fc-format/docs/GRAMMAR.md`) with oracle/V1 parity pin.

## Checklist
- [x] P4.0 Plan + testdata skeleton
- [x] P4.1 Lexer (tokens, spans, keywords, literals, comments) + tests/bench/fuzz smoke
- [x] P4.1a Lexer quality: named char constants + CRLF/CR line-break handling + tests
- [x] P4.2 AST core nodes + parser skeleton (minimal graph/func/var/block/if/return/expr)
- [~] P4.3 Decls/statements parse (full GRAMMAR coverage) — in progress (while/break/continue/assign/member/index/unary added)
- [ ] P4.4 Expressions/precedence parse (full GRAMMAR §8)
- [ ] P4.5 Oracle/corpus differential + fuzz
- [ ] Full `go test ./compiler-v2.5/... -count=1` + `go vet` green

## Acceptance
- Deterministic parse/diag output.
- Typed diagnostics with spans/rule IDs.
- No panic on malformed input/fuzz.
- Core/edge/false-positive fixtures with source refs.
