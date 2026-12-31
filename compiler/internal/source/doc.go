// Package source provides the single-read immutable input
// snapshot. Every source byte enters the compiler through this
// package exactly once; later phases consume Snapshot values and
// never touch the filesystem. Duplicate normalized paths fail
// loud — silently keeping one of two files claiming the same
// identity is how nondeterministic builds are born.
package source
