package conformance_test

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/wire"
)

func TestM4B_DecodeRealStockGraphProtobuf(t *testing.T) {
	// Evidence-backed repro: real stock-compiled Lib.fcg (mini fixture) is
	// standard protobuf wire and can be decoded by compiler-v2.
	b, err := os.ReadFile(filepath.Join("testdata", "mini.stock.Lib.fcg.bin"))
	if err != nil {
		t.Fatal(err)
	}

	fields, err := wire.DecodeRaw(b)
	if err != nil {
		t.Fatalf("decode raw protobuf: %v", err)
	}
	if len(fields) != 1 {
		t.Fatalf("top-level fields=%d want 1", len(fields))
	}
	if fields[0].Number != 2 || fields[0].Wire != 2 {
		t.Fatalf("top-level field = num=%d wire=%d want num=2 wire=2(len)", fields[0].Number, fields[0].Wire)
	}

	inner, err := wire.DecodeRaw(fields[0].Bytes)
	if err != nil {
		t.Fatalf("decode inner: %v", err)
	}

	// Observed facts (F-M4B-002): f1 graph id, f3 msg, f4 msgs (nodes), f5 name, f6 varint.
	var gotID, gotName string
	var gotF6 uint64
	var nodeCount int
	for _, f := range inner {
		switch {
		case f.Number == 1 && f.Wire == 2:
			gotID = string(f.Bytes)
		case f.Number == 5 && f.Wire == 2:
			gotName = string(f.Bytes)
		case f.Number == 6 && f.Wire == 0:
			gotF6 = f.Varint
		case f.Number == 4 && f.Wire == 2:
			nodeCount++
		}
	}

	if gotID != "u61z4Fw9Li9Bc3NldHMvTGliLmZjZw==" {
		t.Fatalf("graph id=%q", gotID)
	}
	if gotName != "Lib" {
		t.Fatalf("graph name=%q", gotName)
	}
	if gotF6 != 21 {
		t.Fatalf("f6=%d want 21", gotF6)
	}
	if nodeCount < 2 {
		t.Fatalf("node messages=%d want >=2", nodeCount)
	}
	t.Logf("decoded stock graph: id=%s name=%s f6=%d nodes=%d", gotID, gotName, gotF6, nodeCount)
}

func TestM4B_RawRoundtripRealStockGraphs(t *testing.T) {
	names := []string{"mini.stock.Lib.fcg.bin", "mini.stock.Main.fcg.bin", "mini.stock.Uses.fcg.bin"}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			fields, err := wire.DecodeRaw(b)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			out, err := wire.EncodeRaw(fields)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if string(out) != string(b) {
				t.Fatalf("roundtrip mismatch: got %d bytes want %d", len(out), len(b))
			}
		})
	}
}
