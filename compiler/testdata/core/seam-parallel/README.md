# seam-parallel fixture

Covered by `compiler/internal/parallel/parallel_test.go` (every
index runs exactly once at any worker count; cancellation runs no
extra work) plus the full `go test ./compiler/...` suite and the
6-project census/binary runs, which pin byte-identical output
with the pool active. Stages parallelized: session `parseAll`,
`lower.LowerProject` (per-file lowerer + Bag, merged in input
order), `assembly.WriteBundle` staged writes (first error in
sorted-name order), `validate` per-graph `checkGraph`
(Bags merged in sorted-gid order), `emit.EmitGraphs`
(builder clones over read-only indexes), the validate
decode + ScriptDepend loops, and `assembly.Materialize`
encode/naming (merge replays first-failure-in-input-order).
