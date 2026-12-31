package sema

import (
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// Stock warning parity (probes 2026-12-31): nested-scope
// shadowing and equality between mutually unassignable
// types compile clean but warn. The verdict matrices only
// pin accept/reject, so warning shape is pinned here.
func TestStockWarnings(t *testing.T) {
	cases := []struct {
		name       string
		src        string
		wantWarns  []string // required message substrings, one per expected warning
		wantErrors bool
	}{
		{
			name:      "nested shadow of outer local",
			src:       "static graph G {\n  func Run() int {\n    var x int = 1\n    if true {\n      var x int = 2\n    }\n    return x\n  }\n}\n",
			wantWarns: []string{"The variable has a shadow"},
		},
		{
			name:      "nested shadow of parameter",
			src:       "static graph G {\n  func Run(x int) int {\n    if true {\n      var x int = 2\n    }\n    return x\n  }\n}\n",
			wantWarns: []string{"The variable has a shadow"},
		},
		{
			name: "local shadowing a field stays silent",
			src:  "static graph G {\n  X int = 0\n  func Run() int {\n    var X int = 1\n    return X\n  }\n}\n",
		},
		{
			name: "parameter shadowing a field stays silent",
			src:  "static graph G {\n  X int = 0\n  func Run(X int) int {\n    return X\n  }\n}\n",
		},
		{
			name:       "same-scope duplicate is an error, not a warning",
			src:        "static graph G {\n  func Run() int {\n    var x int = 1\n    var x int = 2\n    return x\n  }\n}\n",
			wantErrors: true,
		},
		{
			name:      "compare mutually unassignable types warns",
			src:       "static graph G {\n  func Run(items List<int>, flag bool) bool {\n    return items != flag\n  }\n}\n",
			wantWarns: []string{"Cannot compare"},
		},
		{
			name: "compare int and float stays silent",
			src:  "static graph G {\n  func Run(a int, b float) bool {\n    return a == b\n  }\n}\n",
		},
		{
			name: "compare with nil stays silent",
			src:  "static graph G {\n  func Run(a int) bool {\n    return a == nil\n  }\n}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bag := &contract.Bag{}
			file := parser.ParseFile(source.File{ID: 1, Path: "Assets/Main.fcg", Bytes: []byte(tc.src)}, bag)
			if file == nil || bag.HasErrors() {
				t.Fatalf("fixture must parse cleanly: %v", bag.Items())
			}
			reg := Build([]*ast.File{file}, nil, nil, nil)
			res := CheckProgram(reg, []*ast.File{file}, PlatformGate{})
			var warns []contract.Diagnostic
			for _, d := range res.Diags.Items() {
				if d.Severity == contract.SeverityWarning {
					warns = append(warns, d)
				}
			}
			if len(warns) != len(tc.wantWarns) {
				t.Fatalf("warnings = %v, want %d containing %v", warns, len(tc.wantWarns), tc.wantWarns)
			}
			for i, sub := range tc.wantWarns {
				if !strings.Contains(warns[i].Message, sub) {
					t.Errorf("warning %d = %q, want substring %q", i, warns[i].Message, sub)
				}
			}
			if tc.wantErrors && !res.Diags.HasErrors() {
				t.Errorf("want errors, got clean check (diags %v)", res.Diags.Items())
			}
			if !tc.wantErrors && res.Diags.HasErrors() {
				t.Errorf("want clean check, got %v", res.Diags.Items())
			}
		})
	}
}
