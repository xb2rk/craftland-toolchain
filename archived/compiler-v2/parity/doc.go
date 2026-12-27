// Package parity is the Phase 8 G7 canonical comparator: it proves a
// candidate emitter bundle wire-identical to stock output modulo the
// ID allocation the two compilers deliberately do not share (stock
// counter IDs vs candidate key-addressed IDs, DEBT-001). Comparison
// is schema-guided (pinned dialect descriptor): message trees are
// decoded per wire schema, unordered collections sorted, and every
// ID-space value relabeled by first occurrence within its space, so
// equality means same structure and same reference topology.
//
// The package is test-only in practice: production session never
// imports it (archguard DAG). Inputs are plain bytes/maps; parity
// performs no IO.
//
// Known limitation: outside name-hinted declarations (UgcType /
// CustomEvent / CustomAPI carrying Name fields), IDs are labeled by
// first occurrence (alpha-renaming). A permutation of not-yet-seen
// IDs inside one ordered packed list is then invisible. V1 avoided
// this with per-side allocator bindings; the fixture corpus
// establishes most IDs through unordered, name-carrying collections
// first (assemblies traverse before graphs).
package parity
