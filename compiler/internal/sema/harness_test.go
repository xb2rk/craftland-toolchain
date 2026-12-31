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

// verdictCase is the one case schema every stock-verdict
// fixture in corpus_v1 shares: inline sources (main plus
// optional lib/libfg project files) or one directory per
// case (dir runner), an accept/reject expectation, and
// optional exact error count / first-error span pins.
type verdictCase struct {
	ID     string  `json:"id"`
	Main   string  `json:"main"`
	Lib    *string `json:"lib"`
	Libfg  *string `json:"libfg"`
	Expect string  `json:"expect"`
	Errors *int    `json:"errors,omitempty"`
	Span   string  `json:"span,omitempty"`
}

// loadVerdictCases reads a matrix.json/cases.json verdict
// fixture, failing on an empty file or a duplicate case id
// (a shadowed case would silently stop pinning anything).
func loadVerdictCases(t *testing.T, path string) []verdictCase {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Cases []verdictCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("cases: %v", err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("empty cases file")
	}
	seen := map[string]bool{}
	for _, tc := range spec.Cases {
		if seen[tc.ID] {
			t.Fatalf("duplicate case id %q", tc.ID)
		}
		seen[tc.ID] = true
	}
	return spec.Cases
}

// loadBuiltinStubs reads named builtin stub headers once;
// cases parse them fresh per case so module state never
// leaks between cases.
func loadBuiltinStubs(t *testing.T, dir string, names ...string) map[string][]byte {
	t.Helper()
	src := map[string][]byte{}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		src[name] = data
	}
	return src
}

func errorSpan0(d contract.Diagnostic) string {
	return fmt.Sprintf("%s:%d:%d", d.Span.Path, d.Span.StartLine, d.Span.StartCol-1)
}

func collectErrors(items []contract.Diagnostic) (errs []contract.Diagnostic) {
	for _, d := range items {
		if d.Severity == contract.SeverityError {
			errs = append(errs, d)
		}
	}
	return errs
}

// inlineVerdictOpts parameterizes the ways the matrix
// runners historically differed: visibility fixtures must
// parse cleanly (parse errors are fixture bugs there,
// verdicts elsewhere), and the older runners sorted the
// project files by path before Build.
type inlineVerdictOpts struct {
	RequireCleanParse bool
	SortProject       bool
}

// runInlineVerdicts drives inline-source cases against
// the given builtin stubs: parse errors are the verdict
// unless RequireCleanParse, otherwise Build + CheckProgram
// decide, with optional exact error-count and first-span
// pins.
func runInlineVerdicts(t *testing.T, cases []verdictCase, builtinSrc map[string][]byte, builtinNames []string, opts inlineVerdictOpts) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			bag := &contract.Bag{}
			var builtin []*ast.File
			id := contract.FileID(10)
			for _, name := range builtinNames {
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
			if tc.Libfg != nil {
				libF := parser.ParseFile(source.File{ID: contract.FileID(2), Path: "Assets/Lib.fcg", Bytes: []byte(*tc.Libfg)}, bag)
				if libF == nil {
					t.Fatalf("libfg parse nil: %v", bag.Items())
				}
				project = append(project, libF)
			}
			if tc.Lib != nil {
				libF := parser.ParseFile(source.File{ID: contract.FileID(3), Path: "Assets/Lib.fcc", Bytes: []byte(*tc.Lib)}, bag)
				if libF == nil {
					t.Fatalf("lib parse nil: %v", bag.Items())
				}
				project = append(project, libF)
			}
			if opts.RequireCleanParse && bag.HasErrors() {
				t.Fatalf("fixture must parse cleanly: %v", bag.Items())
			}
			errs := collectErrors(bag.Items())
			if len(errs) == 0 {
				if opts.SortProject {
					sort.Slice(project, func(i, j int) bool { return project[i].Path < project[j].Path })
				}
				reg := Build(project, builtin, nil, nil)
				res := CheckProgram(reg, project, PlatformGate{})
				errs = append(errs, collectErrors(res.Diags.Items())...)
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
				if gotSpan := errorSpan0(errs[0]); gotSpan != tc.Span {
					t.Errorf("%s: first error span = %s (rule %s, %q), want %s", tc.ID, gotSpan, errs[0].Rule, errs[0].Message, tc.Span)
				}
			}
		})
	}
}

// runDirVerdicts drives one-directory-per-case fixtures:
// every .fcg/.fcc in the case dir is one tiny project that
// must parse cleanly, then Build + CheckProgram decide
// the verdict. A case Span pins a diagnostic at that
// location anywhere in the bag. Every case dir on disk
// must be listed (no orphan fixtures).
func runDirVerdicts(t *testing.T, root string, cases []verdictCase) {
	t.Helper()
	listed := map[string]bool{}
	for _, tc := range cases {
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
						if errorSpan0(d) == tc.Span {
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
