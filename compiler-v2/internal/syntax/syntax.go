package syntax

import (
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/source"
)

// Parser turns one source snapshot into a syntax-level module.
//
// Boundary: syntax knows source text and AST shape, but it does not know
// types, symbols, or target encoding. Keeping parse free of sema/emit concerns
// lets us cache and test it in isolation.
type Parser interface {
	Parse(file source.File) (*ir.Module, diag.Diagnostics)
}
