// Package ir is the typed intermediate representation between
// sema and emit: a self-contained, lowered mirror of the frontend
// AST in which every node already carries its resolved type and
// the semantic facts emit needs. Lower (Phase 4) copies sema's
// resolutions into these nodes verbatim; emit only encodes. IR
// contains no name-resolution decisions and must never re-derive
// semantics from names.
//
// Self-containment is enforced by archguard: this package imports
// contract, dialect, and sema (for the Ref envelope only) — never
// frontend/ast (stricter than V3, whose IR embedded ast enums and
// sema god-structs). The operator/literal/family vocabularies
// below therefore mirror the AST's deliberately: same names, same
// declaration order, so the frontend->sema->lower mapping stays
// mechanical while the types remain independent (an AST change
// cannot silently change IR). The sema edge is one-directional:
// sema payloads never reference ir types, so no cycle can form;
// if a future payload needs an IR type, that type moves down a
// layer instead of widening this import.
//
// Envelope discipline (anti-bloat law): Expr, Stmt, TypeRef and
// HeaderDecl are small envelopes (kind + span + sealed payload).
// Adding a kind means adding a payload struct, never a field on
// the envelope. Expr.Ref carries the sealed sema Ref union
// (Phase 3): lower copies it verbatim and emit switches on it;
// the zero Ref is the unresolved state, never a valid outcome.
package ir
