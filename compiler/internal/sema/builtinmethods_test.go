package sema

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// TestBuiltinMethodsStockVerdicts pins stock verdicts for
// builtin List/Map/Strings method calls and async start/wait
// shapes (matrix.json, probed 2026-12-30 against fccompile
// dac143c3). Builtin signatures are the verbatim release
// header lines in builtin/ stubs; each case compiles against
// them at the sema layer (accept = clean check).
func TestBuiltinMethodsStockVerdicts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-builtin-methods")
	raw, err := os.ReadFile(filepath.Join(root, "matrix.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Cases []struct {
			ID     string  `json:"id"`
			Main   string  `json:"main"`
			Lib    *string `json:"lib"`
			Libfg  *string `json:"libfg"`
			Expect string  `json:"expect"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("matrix.json: %v", err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("empty matrix.json")
	}
	// Builtin stubs parsed once; Build indexes them per case
	// (cheap) so module state never leaks between cases.
	builtinSrc := map[string][]byte{}
	for _, name := range []string{"List.fcc", "Map.fcc", "Strings.fcc", "StdLibrary.fcc"} {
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
			for _, name := range []string{"List.fcc", "Map.fcc", "Strings.fcc", "StdLibrary.fcc"} {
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
			if tc.Libfg != nil {
				libF := parser.ParseFile(source.File{ID: contract.FileID(2), Path: "Assets/Lib.fcg", Bytes: []byte(*tc.Libfg)}, bag)
				if libF == nil {
					t.Fatalf("libfg parse nil: %v", bag.Items())
				}
				project = append(project, libF)
			}
			got := "accept"
			if bag.HasErrors() {
				got = "reject"
			} else {
				reg := Build(project, builtin, nil, nil)
				res := CheckProgram(reg, project, PlatformGate{})
				if res.Diags.HasErrors() {
					got = "reject"
				}
			}
			if got != tc.Expect {
				t.Errorf("%s: verdict = %s, want stock %s", tc.ID, got, tc.Expect)
			}
		})
	}
}
