// Package resolve builds a deterministic symbol index and interner from typed
// ASTs. It is pure: no I/O, no env, no goroutines. Symbols are keyed by typed
// struct values (origin, owner, name, kind) rather than concatenated strings.
package resolve
