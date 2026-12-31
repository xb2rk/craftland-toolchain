package sema

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// Intentional delta (FEATURE-MATRIX row func-out-interning):
// stock interns func-class signatures ignoring per-parameter
// out flags, so whichever of two same-shape signatures is
// declared first dictates out-validation at every func-value
// call through the shared class (Error_ParamIsOut /
// Error_ParamIsNotOut by declaration order; stock probes
// 2026-12-31, PVZ _REQUIREMENT_HANDLERS shape). The checker
// here keeps each declared type's own out flags: extracting
// handlers from a prepare map (out params) and an apply map
// (same arity/types, no out params) into annotated variables
// and calling each with its declared shape is clean in both
// declaration orders, and assigning across the two shapes
// rejects at the assignment. These cases pin the deliberate
// divergence; the stock-true matrices stay untouched.
func TestFuncOutInterningDelta(t *testing.T) {
	const handlers = "  func F1(n int, out var payload int) bool { payload = n\n    return true }\n" +
		"  func F2(n int, payload int) bool { return payload > 0 }\n"
	const prepField = "  _PREP Map<int, func(n int, out var payload int) bool> = {1: F1}\n"
	const applyField = "  _APPLY Map<int, func(n int, payload int) bool> = {1: F2}\n"
	cases := []struct {
		name      string
		src       string
		wantError bool
	}{
		{
			name: "prepare first, extract and call both",
			src: "static graph P {\n" + prepField + applyField + handlers +
				"  func Run() int {\n" +
				"    var a func(n int, out var payload int) bool = _PREP[1]\n" +
				"    var b func(n int, payload int) bool = _APPLY[1]\n" +
				"    var x int = 0\n" +
				"    if a(1, out var p) {\n      x = p\n    }\n" +
				"    if b(1, 2) {\n      x += 1\n    }\n" +
				"    return x\n  }\n}\n",
		},
		{
			name: "apply first, extract and call both",
			src: "static graph P {\n" + applyField + prepField + handlers +
				"  func Run() int {\n" +
				"    var b func(n int, payload int) bool = _APPLY[1]\n" +
				"    var a func(n int, out var payload int) bool = _PREP[1]\n" +
				"    if b(1, 2) {\n      return 1\n    }\n" +
				"    if a(1, out var p) {\n      return p\n    }\n" +
				"    return 0\n  }\n}\n",
		},
		{
			name: "apply element assigned to prepare-typed var rejects",
			src: "static graph P {\n" + prepField + applyField + handlers +
				"  func Run() int {\n" +
				"    var a func(n int, out var payload int) bool = _APPLY[1]\n" +
				"    if a(1, out var p) {\n      return p\n    }\n" +
				"    return 0\n  }\n}\n",
			wantError: true,
		},
		{
			name: "prepare element assigned to apply-typed var rejects",
			src: "static graph P {\n" + prepField + applyField + handlers +
				"  func Run() int {\n" +
				"    var b func(n int, payload int) bool = _PREP[1]\n" +
				"    if b(1, 2) {\n      return 1\n    }\n" +
				"    return 0\n  }\n}\n",
			wantError: true,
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
			if tc.wantError && !res.Diags.HasErrors() {
				t.Errorf("want rejection, got clean check (diags %v)", res.Diags.Items())
			}
			if !tc.wantError && res.Diags.HasErrors() {
				t.Errorf("want clean check, got %v", res.Diags.Items())
			}
		})
	}
}
