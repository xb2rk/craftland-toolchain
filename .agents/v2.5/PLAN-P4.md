# P4 Plan — Frontend (lexer/parser/ast)

## Scope
- Typed lexer + parser + AST for FC grammar.
- Pure frontend packages, deterministic, no IO/map[string]any.
- GRAMMAR-first (`project.fc-format/docs/GRAMMAR.md`) with V1 hand parser
  (`archived/compiler-v1/internal/parser/parser_hand*.go`, `lexer_hand.go`)
  as behavior baseline; V2 (`archived/compiler-v2`) consulted only for
  typed-Type lessons (recursive TypeRef/DomainType shapes, no string keys).

## Rebuild decision (2026-12-27)
P4.2 skeleton encoded invented grammar (C-style `for`, `define Name Type`,
`struct` decl, colon struct literal, lib import without required alias).
Per core-rewrite-guard this is a package replacement, not a patch:
delete `frontend/ast` + `frontend/parser` sources/tests and rebuild from
GRAMMAR §2–§11 + V1 hand parser rule-for-rule, emitting typed AST and
typed diagnostics. Lexer is retained and refined in the same increment
(V1 MODE1/EOS-capable set, GRAMMAR §2.1 whitespace). P3 foundation
(contract/source/dialect/toolchain) is unchanged except additive
frontend rule IDs.

## Checklist
- [x] P4.0 Plan + testdata skeleton
- [x] P4.1 Lexer (tokens, spans, keywords, literals, comments) + tests/bench/fuzz smoke
- [x] P4.1a Lexer quality: named char constants + CRLF/CR line-break handling + tests
- [x] P4.1b Lexer parity: V1 MODE1 EOS-capable set + NBSP/FF whitespace (GRAMMAR §2.1/§2.7)
- [x] P4.2 AST+parser rebuild from GRAMMAR/V1 (replace package, delete old)
- [x] P4.3 Decls/statements full GRAMMAR (§3–§7): file forms, decorators,
      define/alias/enum/tuple/component, func/event/graph/declare-graph,
      graph body, signatures/params, all statements incl. start/wait,
      for clause+range, switch
- [x] P4.4 Expressions/types/literals full GRAMMAR (§8–§11): DomainType/
      TypeRef/generic/func-point types, basicLit+composites
      (vector/list/map/tuple/LocString/bare), precedence incl. tight `as`,
      shift reassociation, generic postfix, heads retry, expression retry
- [~] P4.5 Oracle/corpus differential (follow-up): table-driven GRAMMAR
      fixtures + lexer/parser fuzz smoke done in this increment;
      stock/corpus differential still pending
- [x] Full `go test ./compiler-v2.5/... -count=1` + `go vet` green

## Acceptance
- Deterministic parse/diag output; typed diagnostics with spans/rule IDs.
- No panic on malformed input/fuzz.
- Every §13 rule exercised by at least one table-driven fixture (GRAMMAR §14.3).
- No dual-path/shim left from the deleted skeleton; debt grep clean.
