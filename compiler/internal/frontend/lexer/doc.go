// Package lexer tokenizes FC source (GRAMMAR §2). It is a
// hand-written scanner over snapshot bytes: longest-match operators,
// NLSEMI insertion after EOS-capable tokens, diagnostics as typed
// contract values. Pure: no IO, never panics on malformed input.
package lexer
