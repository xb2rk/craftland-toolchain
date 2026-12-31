package sema

import (
	"encoding/json"
	"fmt"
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

// TestCheckerVerdictFixtures drives the stock-probed
// accept/reject fixtures in
// testdata/corpus_v1/sema-verdicts (see its cases.json).
// Each case dir is one tiny project; the pinned verdict is
// reject-vs-accept at the sema layer only. New domain probes
// land here as additional case dirs.
func TestCheckerVerdictFixtures(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-verdicts")
	raw, err := os.ReadFile(filepath.Join(root, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Cases []struct {
			ID     string `json:"id"`
			Expect string `json:"expect"`
			// Span, when set, pins the first error
			// diagnostic's rendered location
			// ("Assets/<file>:<line>:<col0>") so anchor
			// regressions fail here, not in the editor.
			Span string `json:"span,omitempty"`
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
				} else if tc.Span != "" {
					found := false
					for _, d := range res.Diags.Items() {
						if d.Severity != contract.SeverityError {
							continue
						}
						got := fmt.Sprintf("%s:%d:%d", d.Span.Path, d.Span.StartLine, d.Span.StartCol-1)
						if got == tc.Span {
							found = true
							break
						}
					}
					if !found {
						t.Errorf("case %s: want error span %s, got %v", tc.ID, tc.Span, res.Diags.Items())
					}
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
