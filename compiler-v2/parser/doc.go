// Package parser is a pure recursive-descent + Pratt parser that turns FC
// tokens into the typed ast hierarchy. It performs no I/O, caching or
// concurrency; syntax errors are structured contract.Diagnostic values with
// source spans, and unsupported constructs fail closed.
package parser
