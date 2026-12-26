package parser

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite golden AST snapshots")

func TestGoldenAST(t *testing.T) {
	for _, name := range []string{"core/Assets/Main.fcg", "core/Assets/Lib.fcc", "edge/Assets/Edge.fcg"} {
		t.Run(name, func(t *testing.T) {
			f, diags := parseFixture(t, name)
			if len(diags) != 0 {
				t.Fatalf("parse diagnostics: %+v", diags)
			}
			got, err := json.MarshalIndent(f, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			golden := filepath.Join(repoRoot(t), "compiler-v2", "parser", "testdata", filepath.Base(name)+".golden.json")
			if *updateGolden {
				if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(golden, append(got, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("golden missing (run go test ./compiler-v2/parser -update): %v", err)
			}
			if string(got)+"\n" != string(want) {
				t.Fatalf("AST golden drift for %s", name)
			}
		})
	}
}
