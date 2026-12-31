package sema

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// TestStatementVerdicts pins stock statement verdicts
// (matrix.json in testdata/corpus_v1/sema-statements, probed
// against stock fccompile 2026-12-31): permissive
// conditions, for-index/range typing, switch default
// placement, jump placement, compound/++/-- typing, and
// assignable target shapes. Builtin stubs are the
// sema-visibility ones (shared minimal headers).
func TestStatementVerdicts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-statements")
	raw, err := os.ReadFile(filepath.Join(root, "matrix.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Cases []struct {
			ID     string `json:"id"`
			Main   string `json:"main"`
			Expect string `json:"expect"`
			Errors *int   `json:"errors,omitempty"`
			Span   string `json:"span,omitempty"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("empty matrix.json")
	}
	builtinRoot := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-visibility", "builtin")
	builtinSrc := map[string][]byte{}
	for _, name := range []string{"Convert.fcc", "List.fcc", "Strings.fcc", "StdLibrary.fcc", "Collection.fcc"} {
		data, err := os.ReadFile(filepath.Join(builtinRoot, name))
		if err != nil {
			t.Fatal(err)
		}
		builtinSrc[name] = data
	}
	for _, tc := range spec.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			bag := &contract.Bag{}
			var builtin []*ast.File
			id := contract.FileID(10)
			for _, name := range []string{"Convert.fcc", "List.fcc", "Strings.fcc", "StdLibrary.fcc", "Collection.fcc"} {
				f := parser.ParseFile(source.File{ID: id, Path: name, Bytes: builtinSrc[name]}, bag)
				id++
				if f == nil {
					t.Fatalf("builtin %s parse nil: %v", name, bag.Items())
				}
				builtin = append(builtin, f)
			}
			mainF := parser.ParseFile(source.File{ID: contract.FileID(1), Path: "Assets/Main.fcg", Bytes: []byte(tc.Main)}, bag)
			if mainF == nil {
				t.Fatalf("main parse nil: %v", bag.Items())
			}
			var errs []contract.Diagnostic
			collect := func(items []contract.Diagnostic) {
				for _, d := range items {
					if d.Severity == contract.SeverityError {
						errs = append(errs, d)
					}
				}
			}
			collect(bag.Items())
			if len(errs) == 0 {
				reg := Build([]*ast.File{mainF}, builtin, nil, nil)
				res := CheckProgram(reg, []*ast.File{mainF}, PlatformGate{})
				collect(res.Diags.Items())
			}
			got := "accept"
			if len(errs) > 0 {
				got = "reject"
			}
			if got != tc.Expect {
				t.Errorf("%s: verdict = %s, want stock %s; diags=%v", tc.ID, got, tc.Expect, errs)
			}
			if tc.Errors != nil && len(errs) != *tc.Errors {
				t.Errorf("%s: error count = %d, want %d; diags=%v", tc.ID, len(errs), *tc.Errors, errs)
			}
			if tc.Span != "" && len(errs) > 0 {
				d := errs[0]
				gotSpan := fmt.Sprintf("%s:%d:%d", d.Span.Path, d.Span.StartLine, d.Span.StartCol-1)
				if gotSpan != tc.Span {
					t.Errorf("%s: first error span = %s (rule %s, %q), want %s", tc.ID, gotSpan, d.Rule, d.Message, tc.Span)
				}
			}
		})
	}
}
