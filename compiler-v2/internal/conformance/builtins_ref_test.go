package conformance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Ensures compiler-v2 builtin type mapping stays grounded in stock BuiltinSymbol.json.
func TestBuiltinTypeIDs_MatchStockReference(t *testing.T) {
	// Reference: compiler/testdata/toolchain/BuiltinSymbol.json
	p := filepath.Join("..", "..", "..", "compiler", "testdata", "toolchain", "BuiltinSymbol.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read BuiltinSymbol.json: %v", err)
	}
	var root struct {
		FileSpaces []struct {
			Symbol struct {
				Components []struct {
					Name string `json:"Name"`
					ID   uint64 `json:"ID"`
				} `json:"Components"`
			} `json:"Symbol"`
		} `json:"FileSpaces"`
	}
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	got := map[string]uint64{}
	for _, fs := range root.FileSpaces {
		for _, c := range fs.Symbol.Components {
			got[c.Name] = c.ID
		}
	}
	want := map[string]uint64{"object": 0, "bool": 2, "int": 3, "float": 4, "string": 5}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("stock BuiltinSymbol mismatch for %s: got=%d want=%d", k, got[k], v)
		}
	}
	_ = got
}
