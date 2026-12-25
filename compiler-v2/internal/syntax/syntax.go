package syntax

// Package syntax owns lexing/parsing of FCG source into typed AST nodes.
//
// Why this boundary exists: syntax knows source text and AST shape, but it does
// not know types, symbols, or target encoding. Keeping parse free of sema/emit
// concerns lets us cache and test it in isolation.
