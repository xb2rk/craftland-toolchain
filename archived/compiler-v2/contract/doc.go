// Package contract defines the typed, stdlib-only vocabulary shared across
// compiler-v2 stages. Every concept has a named type and every relationship is
// a typed field: no untyped string-to-slice maps, no stringly-typed diagnostics, and no
// reverse-parsing of messages. Identity and proof use canonical binary
// encoding with domain separation so keys are reproducible across processes
// and independent of paths, worker counts and timing.
package contract
