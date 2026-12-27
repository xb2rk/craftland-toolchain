package parser

import (
	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
)

// Engine is the explicit hand-written FC parser (Hướng 2, D-063).
// Adding a construct means adding one rule function, its G-xxx decision and
// a fixture in the 382-file oracle matrix — never editing a generic engine.
type Engine struct{}

// New returns the hand parser engine.
func New() (*Engine, error) { return &Engine{}, nil }

// Default returns the hand parser engine over the reviewed FC grammar.
func Default() (*Engine, error) { return &Engine{}, nil }

// Parse parses src into a typed AST and structured diagnostics.
func Parse(src []byte, file contract.FileID) (*ast.File, []contract.Diagnostic) {
	return parseHand(src, file)
}

// Parse parses src with this engine.
func (e *Engine) Parse(src []byte, file contract.FileID) (*ast.File, []contract.Diagnostic) {
	return parseHand(src, file)
}
