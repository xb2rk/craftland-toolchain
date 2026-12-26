// Package parser is the data-driven FC parser engine. It consumes the
// declarative grammar Spec and the lexer token stream, dispatches declaration
// and statement builders by typed TokenKind, and evaluates expression
// precedence from the spec's precedence table. It emits a typed AST directly
// (no CST, no ANTLR, no I/O, no goroutines).
package parser
