package compwire

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDecodeRealStockGraph(t *testing.T) {
	// Real stock-compiled graph (mini/Lib.fcg), captured by conformance harness.
	b, err := os.ReadFile(filepath.Join("..", "conformance", "testdata", "mini.stock.Lib.fcg.bin"))
	if err != nil {
		t.Fatal(err)
	}
	inner := UnwrapBlob(b)
	msg, err := Decode(inner, "Graph", StockOB56Schema())
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if msg.GetStr(5) != "Lib" {
		t.Fatalf("name=%q", msg.GetStr(5))
	}
	if got := msg.GetStr(1); got == "" {
		t.Fatalf("missing graph id")
	}
	// f6 declare observed as 21 in raw decode (F-M4B-002)
	decl, ok := msg.GetVar(6)
	if !ok || decl != 21 {
		t.Fatalf("declare=%d ok=%v", decl, ok)
	}
	// roundtrip through schema-driven codec preserves bytes semantically (re-encode)
	out, err := Encode(msg, StockOB56Schema())
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	msg2, err := Decode(out, "Graph", StockOB56Schema())
	if err != nil {
		t.Fatalf("re-decode: %v", err)
	}
	if msg2.GetStr(5) != "Lib" || msg2.GetStr(1) != msg.GetStr(1) {
		t.Fatalf("roundtrip mismatch: %+v", msg2)
	}
}
