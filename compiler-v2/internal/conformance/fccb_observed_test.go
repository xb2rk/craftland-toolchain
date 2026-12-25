package conformance_test

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/wire"
)

func TestM4B_StockFCCBEnvelopeObserved(t *testing.T) {
	cases := []struct {
		file string
		path string
	}{
		{"mini.stock.Comp.fcc.fccb.bin", "./Assets/Comp.fcc"},
		{"mini.stock.Alias.fcc.fccb.bin", "./Assets/Alias.fcc"},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			top, err := wire.DecodeRaw(b)
			if err != nil {
				t.Fatalf("top decode: %v", err)
			}
			if len(top) != 1 || top[0].Number != 2 || top[0].Wire != 2 {
				t.Fatalf("top=%+v", top)
			}
			inner, err := wire.DecodeRaw(top[0].Bytes)
			if err != nil {
				t.Fatalf("inner decode: %v", err)
			}
			var gotPath string
			for _, f := range inner {
				if f.Number == 5 && f.Wire == 2 {
					gotPath = string(f.Bytes)
				}
			}
			if gotPath != tc.path {
				t.Fatalf("path=%q want %q", gotPath, tc.path)
			}
		})
	}
}
