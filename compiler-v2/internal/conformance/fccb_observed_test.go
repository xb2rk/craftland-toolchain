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

func TestM4B_StockFCCBInnerUnknownWireTypesFailClosed(t *testing.T) {
	// F-M4B-004: inner f1 payload contains non-standard wire types; strict
	// DecodeRaw must fail closed (not guess).
	b, err := os.ReadFile(filepath.Join("testdata", "mini.stock.Comp.fcc.fccb.bin"))
	if err != nil {
		t.Fatal(err)
	}
	top, err := wire.DecodeRaw(b)
	if err != nil {
		t.Fatal(err)
	}
	inner, err := wire.DecodeRaw(top[0].Bytes)
	if err != nil {
		t.Fatal(err)
	}
	// inner f1 is the nested payload
	var f1 []byte
	for _, f := range inner {
		if f.Number == 1 && f.Wire == 2 {
			f1 = f.Bytes
			break
		}
	}
	if len(f1) == 0 {
		t.Fatal("missing f1")
	}
	// DecodeRaw can parse outer layers but must fail closed on unknown wire type
	// somewhere inside nested payload (F-M4B-004 observed wt3/wt4/wt6).
	foundErr := findUnknownWireType(f1)
	if foundErr == nil {
		t.Fatal("expected unknown wire type inside f1 payload, got none")
	}
	t.Logf("fail-closed as expected: %v", foundErr)
}

func findUnknownWireType(b []byte) error {
	fields, err := wire.DecodeRaw(b)
	if err != nil {
		if isUnsupportedWireType(err) {
			return err
		}
		return nil
	}
	for _, f := range fields {
		if f.Wire == 2 {
			if err := findUnknownWireType(f.Bytes); err != nil {
				return err
			}
		}
	}
	return nil
}

func isUnsupportedWireType(err error) bool {
	return err != nil && (contains(err.Error(), "unsupported wire type"))
}

func contains(s, sub string) bool { return len(s) >= len(sub) && (index(s, sub) >= 0) }
func index(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub { return i }
	}
	return -1
}
