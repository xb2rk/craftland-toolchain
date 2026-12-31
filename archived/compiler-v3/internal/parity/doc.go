// Package parity is the canonical comparator: it proves two wire
// messages (or wrapped blobs) structurally equal modulo the ID
// allocation the two compilers deliberately do not share (stock
// counter IDs vs candidate key-addressed IDs).
//
// Comparison is schema-guided (pinned wire.Schemas): message trees
// are canonicalized with repeated message fields sorted, and every
// ID-space value (wire.IDFieldSpaces) is relabeled by first
// occurrence within its space, so equality means same structure and
// same reference topology.
//
// The package is test-only in practice: production session never
// imports it (archguard DAG). Inputs are plain bytes/messages;
// parity performs no IO.
//
// Known limitation (inherited from the V2 design): outside
// name-carrying declarations, IDs are labeled by first occurrence
// (alpha-renaming). A permutation of not-yet-seen IDs inside one
// ordered packed list is then invisible when the surrounding shapes
// are identical. Fixture design should establish IDs through
// name-carrying or structurally distinct sites first.
package parity
