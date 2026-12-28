// Package ir is the typed intermediate representation between
// sema and emit: a self-contained, lowered mirror of the frontend
// AST in which every node already carries its resolved type and
// the semantic facts emit needs. Lower (Phase 4) copies sema's
// resolutions into these nodes verbatim; emit only encodes. IR
// contains no name-resolution decisions and must never re-derive
// semantics from names.
//
// Self-containment is enforced by archguard: this package imports
// only contract and dialect — never frontend/ast (stricter than
// V3, whose IR embedded ast enums and sema god-structs). The
// operator/literal/family vocabularies below therefore mirror the
// AST's deliberately: same names, same declaration order, so the
// frontend->sema->lower mapping stays mechanical while the types
// remain independent (an AST change cannot silently change IR).
//
// Envelope discipline (anti-bloat law): Expr, Stmt, TypeRef and
// HeaderDecl are small envelopes (kind + span + sealed payload).
// Adding a kind means adding a payload struct, never a field on
// the envelope. The sema Ref union is intentionally absent until
// Phase 3 designs it; when it lands, Expr gains the Ref slot in
// the same commit as the sealed Ref payloads — no placeholder
// field is carried speculatively here.
package ir
