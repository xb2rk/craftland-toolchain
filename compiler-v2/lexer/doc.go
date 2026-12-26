// Package lexer turns FC source bytes into typed tokens with byte spans,
// line/column positions and virtual NLSEMI statement terminators. It is pure:
// no I/O, no cache, no environment and no goroutines.
package lexer
