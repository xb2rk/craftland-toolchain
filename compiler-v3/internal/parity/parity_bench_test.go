package parity_test

import (
	"fmt"
	"testing"

	"craftland/compiler-v3/internal/parity"
	"craftland/compiler-v3/internal/wire"
)

func benchGraph(vars int) *wire.Msg {
	defs := make([]*wire.Msg, 0, vars)
	for i := 0; i < vars; i++ {
		defs = append(defs, varDef(fmt.Sprintf("v%d", i), uint64(i%7+2)))
	}
	return graph("BenchGraph", defs)
}

func BenchmarkEqualGraph(b *testing.B) {
	a := benchGraph(64)
	c := benchGraph(64)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if !parity.Equal(a, c, "Graph") {
			b.Fatal("identical graphs must compare equal")
		}
	}
}

func BenchmarkCompareBlobsGraph(b *testing.B) {
	a := benchGraph(64)
	c := benchGraph(64)
	ab := wire.EncodeMsg(a, "Graph")
	cb := wire.EncodeMsg(c, "Graph")
	if len(ab) == 0 || len(cb) == 0 {
		b.Fatal("encode produced empty blob")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		ok, diff := parity.CompareBlobs(ab, cb, "Graph")
		if !ok {
			b.Fatalf("blobs must compare equal: %s", diff)
		}
	}
}
