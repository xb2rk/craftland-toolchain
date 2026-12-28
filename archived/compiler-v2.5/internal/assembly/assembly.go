package assembly

import (
	"craftland/compiler-v2.5/internal/wire"
)

// Result is assembled output.
type Result struct {
	Blob []byte
}

// Assemble wraps a graph payload as a compiled blob (P7 vertical slice).
func Assemble(graph *wire.Msg) Result {
	if graph == nil {
		return Result{}
	}
	inner := wire.EncodeMsg(graph, "Graph")
	return Result{Blob: wire.WrapBlob(inner)}
}
