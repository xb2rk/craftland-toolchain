// Package policy owns the single centralised policies for ID allocation and
// ABI encoding distinctions. Every deferred debt (DEBT-001) lives here with a
// locking test, never as scattered magic numbers in bind or emit.
package policy
