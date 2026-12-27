// Package parser implements the explicit hand-written FC recursive-descent
// parser (Hướng 2, D-063): one named function per FCGParser.g4 rule, Pratt
// expression precedence, bounded follow-set retries for the 8 ambiguities
// (G-075..G-082), and typed AST + diagnostics (no CST, no ANTLR, no I/O,
// no goroutines). The authority is GRAMMAR.md, FCGLexer.g4/FCGParser.g4,
// G-001..G-088, fc.grammar.json and the 382-file oracle matrix.
package parser
