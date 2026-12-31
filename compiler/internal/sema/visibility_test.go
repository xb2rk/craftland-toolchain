package sema

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// TestVisibilityVerdicts pins stock visibility verdicts
// (matrix.json in testdata/corpus_v1/sema-visibility, probed
// against stock fccompile): bare builtin names resolve only
// through an imported owning module, qualified names only
// through their alias, and unresolved heads/members report
// a single diagnostic at the name span. Builtin stubs in
// builtin/ mirror the real library headers' shapes.
func TestVisibilityVerdicts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-visibility")
	raw, err := os.ReadFile(filepath.Join(root, "matrix.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Cases []struct {
			ID     string  `json:"id"`
			Main   string  `json:"main"`
			Lib    *string `json:"lib"`
			Expect string  `json:"expect"`
			Errors *int    `json:"errors,omitempty"`
			Span   string  `json:"span,omitempty"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("empty matrix.json")
	}
	builtinSrc := map[string][]byte{}
	for _, name := range []string{"Convert.fcc", "List.fcc", "Strings.fcc", "StdLibrary.fcc", "Collection.fcc"} {
		data, err := os.ReadFile(filepath.Join(root, "builtin", name))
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
			var project []*ast.File
			mainF := parser.ParseFile(source.File{ID: contract.FileID(1), Path: "Assets/Main.fcg", Bytes: []byte(tc.Main)}, bag)
			if mainF == nil {
				t.Fatalf("main parse nil: %v", bag.Items())
			}
			project = append(project, mainF)
			if tc.Lib != nil {
				libF := parser.ParseFile(source.File{ID: contract.FileID(3), Path: "Assets/Lib.fcc", Bytes: []byte(*tc.Lib)}, bag)
				if libF == nil {
					t.Fatalf("lib parse nil: %v", bag.Items())
				}
				project = append(project, libF)
			}
			if bag.HasErrors() {
				t.Fatalf("fixture must parse cleanly: %v", bag.Items())
			}
			sort.Slice(project, func(i, j int) bool { return project[i].Path < project[j].Path })
			reg := Build(project, builtin, nil, nil)
			res := CheckProgram(reg, project, PlatformGate{})
			var errs []contract.Diagnostic
			for _, d := range res.Diags.Items() {
				if d.Severity == contract.SeverityError {
					errs = append(errs, d)
				}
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
