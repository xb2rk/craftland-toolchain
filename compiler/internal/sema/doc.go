// Package sema owns declaration registry and, in later
// increments, every name/type resolution decision (one resolve,
// one encode: lower copies Ref/Facts, emit only encodes).
//
// The registry indexes parsed declarations from three origins
// (project, builtin libraries, editor tier) and resolves import
// visibility, qualified names, ambiguity, and the per-callsite
// prelude fallback. Semantics follow GRAMMAR §3.3 (import forms)
// and the frozen V1 bind/declarations.go (drift audit 15.13),
// which remain the oracle where GRAMMAR is silent; the typed
// SymbolID/Symbol shape follows archived V3 sema/registry.go.
//
// Deliberate boundaries of this increment:
//   - Enum members are not yet indexed as symbols; they land
//     with the element-enum facts family (ast.EnumMember carries
//     no Node identity yet).
//   - Symbols carry no wire IDs: mirror/editor numeric joins
//     belong to the member/call families that consume them.
//   - The registry performs no I/O and no type checking; member
//     type resolution is owned by the per-family checkers.
package sema
