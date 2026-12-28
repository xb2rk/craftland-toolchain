// Package assembly owns everything between emit and the bundle
// on disk: canonical source->display->graphID spelling, typed
// per-graph facts derived from IR, the dependency index built
// from emitted assemblies, role-aware manifest rows, generic
// binding validation, and atomic bundle materialization.
//
// Ownership rules (one question, one owner):
//   - How a source path spells itself in artifacts: here
//     (path.go), the single function emit's Deps seams call.
//   - What a graph depends on: GraphFacts (facts.go) merged
//     with the wire visit in graphRow (dependency.go). No wire
//     int scans without a schema ID-space or an operand role,
//     and no name/stem heuristics anywhere (the V3 session
//     P0-A drift this package replaces).
//   - Whether generic assembly declarations agree: generics.go.
//   - How the bundle reaches disk: bundle.go (staged temp +
//     swap + unique backup, transplanted from V3 session).
//
// Facts are numeric (allocator IDs) like V1's alloc.Facts, but
// derived here from IR Ref payloads after the freeze — sema
// resolves once, lower copies, emit encodes, assembly reads.
// The element-enum recorder merge is program-wide (the recorder
// carries no per-file attribution): drift vs V1 recorded in
// FEATURE-MATRIX facts-index-graphrow.
package assembly
