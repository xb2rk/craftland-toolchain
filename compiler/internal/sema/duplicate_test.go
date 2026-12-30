package sema

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// TestCheckerDuplicateIdentifiers pins stock duplicate- and
// missing-identifier verdicts over the data-driven cases in
// testdata/corpus_v1/sema-duplicate-identifiers (see its
// cases.json for the probed semantics). Each case dir is one
// tiny project; the verdict is reject-vs-accept only —
// diagnostic rule text/counts are deliberately not pinned.
func TestCheckerDuplicateIdentifiers(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-duplicate-identifiers")
	raw, err := os.ReadFile(filepath.Join(root, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Cases []struct {
			ID     string `json:"id"`
			Expect string `json:"expect"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("cases.json: %v", err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("empty cases.json")
	}
	listed := map[string]bool{}
	for _, tc := range spec.Cases {
		if listed[tc.ID] {
			t.Fatalf("duplicate case id %q", tc.ID)
		}
		listed[tc.ID] = true
		t.Run(tc.ID, func(t *testing.T) {
			dir := filepath.Join(root, tc.ID)
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var files []*ast.File
			bag := &contract.Bag{}
			for i, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				if !strings.HasSuffix(name, ".fcg") && !strings.HasSuffix(name, ".fcc") {
					continue
				}
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				f := parser.ParseFile(source.File{ID: contract.FileID(i + 1), Path: "Assets/" + name, Bytes: data}, bag)
				if f == nil {
					t.Fatalf("parse %s returned nil", name)
				}
				files = append(files, f)
			}
			if len(files) == 0 {
				t.Fatalf("case %s has no source files", tc.ID)
			}
			if bag.HasErrors() {
				t.Fatalf("case %s must parse cleanly: %v", tc.ID, bag.Items())
			}
			sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
			reg := Build(files, nil, nil, nil)
			res := CheckProgram(reg, files, PlatformGate{})
			switch tc.Expect {
			case "reject":
				if !res.Diags.HasErrors() {
					t.Errorf("case %s: want rejection (stock verdict), got clean check", tc.ID)
				}
			case "accept":
				if res.Diags.HasErrors() {
					t.Errorf("case %s: want clean check (stock verdict), got %v", tc.ID, res.Diags.Items())
				}
			default:
				t.Fatalf("case %s: unknown expect %q", tc.ID, tc.Expect)
			}
		})
	}
	// Every case dir on disk must be listed (no orphan fixtures).
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() && !listed[e.Name()] {
			t.Errorf("fixture dir %s has no cases.json entry", e.Name())
		}
	}
}
