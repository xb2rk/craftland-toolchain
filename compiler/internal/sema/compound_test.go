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

// TestCompoundVerdicts pins stock compound-assignment
// verdicts (matrix.json in testdata/corpus_v1/
// sema-compound, probed against stock fccompile
// 2026-12-31, batch 4): local/graph-field/component-field/
// indexed targets x ops x value types, including the
// value-fit vs operator-error folding, the enum and
// BigFloat-mod exceptions, and bracket-anchored index
// key failures. Builtin stubs are the sema-visibility
// ones.
func TestCompoundVerdicts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-compound")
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
				sort.Slice(project, func(i, j int) bool { return project[i].Path < project[j].Path })
				reg := Build(project, builtin, nil, nil)
				res := CheckProgram(reg, project, PlatformGate{})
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
