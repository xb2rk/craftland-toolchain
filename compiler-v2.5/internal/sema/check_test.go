package sema

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/source"
	"craftland/compiler-v2.5/internal/toolchain"
)

func checkProject(t *testing.T, libSrc, mainSrc string) []contract.Diagnostic {
	t.Helper()
	gen := testGen(t, map[string]string{"Game.fcc": libSrc})
	_, diags := Check(gen, []source.File{srcFile(1, "main.fcg", mainSrc)})
	return diags
}

func rules(diags []contract.Diagnostic) map[contract.RuleID]int {
	out := map[contract.RuleID]int{}
	for _, d := range diags {
		out[d.Rule]++
	}
	return out
}

const checkLib = "enum E {\n  A = 1\n}\nfunc WithDefault(a int = 0, b string = \"x\") int\nfunc TryGet(out var v int) bool\nfunc TakesInt(x int) int\n"

func TestCheckAccepts(t *testing.T) {
	cases := map[string]string{
		"arith_return":              "import \"Game.fcc\" as Game\ngraph Main {\n  func F(a int) int {\n    return a + 1\n  }\n}\n",
		"widening":                  "graph Main {\n  func F() {\n    var f float = 1\n    var l int64 = 2\n  }\n}\n",
		"default_omitted":           "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var x int = Game.WithDefault()\n    var y int = Game.WithDefault(1)\n  }\n}\n",
		"out_var":                   "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var ok bool = Game.TryGet(out var score)\n    var z int = score\n  }\n}\n",
		"enum_assign":               "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var e Game.E = Game.E.A\n    var i int = e\n  }\n}\n",
		"string_accepts":            "graph Main {\n  func F() {\n    var s string = 42\n    s += 1\n  }\n}\n",
		"all_paths_return":          "graph Main {\n  func F(a int) int {\n    if a > 0 {\n      return 1\n    } else {\n      return 0\n    }\n  }\n}\n",
		"int_condition":             "graph Main {\n  func F(a int) {\n    if a {\n      a = 0\n    }\n  }\n}\n",
		"unknown_member_permissive": "graph Main {\n  func F(e entity<Player>) {\n    var n int = e.UnknownProp\n  }\n}\n",
	}
	for name, mainSrc := range cases {
		t.Run(name, func(t *testing.T) {
			diags := checkProject(t, checkLib, mainSrc)
			if len(diags) != 0 {
				t.Fatalf("diags: %+v", diags)
			}
		})
	}
}

func TestCheckRejects(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want contract.RuleID
	}{
		{"assign_mismatch", "graph Main {\n  func F() {\n    var x int = \"s\"\n  }\n}\n", contract.RuleSemaTypeMismatch},
		{"return_mismatch", "graph Main {\n  func F() int {\n    return \"s\"\n  }\n}\n", contract.RuleSemaReturnMismatch},
		{"missing_return", "graph Main {\n  func F() int {\n    var x int = 1\n  }\n}\n", contract.RuleSemaReturnMismatch},
		{"void_return_value", "graph Main {\n  func F() {\n    return 1\n  }\n}\n", contract.RuleSemaReturnMismatch},
		{"async_result", "graph Main {\n  async func F() int {\n    return 1\n  }\n}\n", contract.RuleSemaReturnMismatch},
		{"unresolved_call", "graph Main {\n  func F() {\n    Nope()\n  }\n}\n", contract.RuleSemaUnresolvedName},
		{"unresolved_name", "graph Main {\n  func F() {\n    var x int = missing\n  }\n}\n", contract.RuleSemaUnresolvedName},
		{"unknown_var_type", "graph Main {\n  func F() {\n    var x Nope = 1\n  }\n}\n", contract.RuleSemaUnresolvedName},
		{"too_many_args", "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    Game.TakesInt(1, 2)\n  }\n}\n", contract.RuleSemaArityMismatch},
		{"missing_arg", "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    Game.TakesInt()\n  }\n}\n", contract.RuleSemaArityMismatch},
		{"arg_type_mismatch", "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    Game.TakesInt(\"s\")\n  }\n}\n", contract.RuleSemaTypeMismatch},
		{"out_needs_outvar", "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    Game.TryGet(1)\n  }\n}\n", contract.RuleSemaOutArg},
		{"outvar_to_value_param", "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    Game.TakesInt(out var v)\n  }\n}\n", contract.RuleSemaOutArg},
		{"int64_float_mix", "graph Main {\n  func F() {\n    var a int64 = 1\n    var b float = a + 1.5\n  }\n}\n", contract.RuleSemaBadOperand},
		{"break_outside_loop", "graph Main {\n  func F() {\n    break\n  }\n}\n", contract.RuleSemaControlFlow},
		{"for_string_bound", "graph Main {\n  func F() {\n    for i = \"a\", 3 {\n    }\n  }\n}\n", contract.RuleSemaTypeMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := checkProject(t, checkLib, tc.src)
			if rules(diags)[tc.want] == 0 {
				t.Fatalf("want rule %s, got %+v", tc.want, diags)
			}
		})
	}
}

// TestCheckRealCorpus runs the full checker over a real project
// (FC_PROJECT_ROOT) with the installed release toolchain and
// optional EditorGen tier. Stock-accepted corpus must produce
// zero diagnostics (P5.0.5 gate). Skipped when env is unset.
func TestCheckRealCorpus(t *testing.T) {
	root := os.Getenv("FC_RELEASE_ROOT")
	projRoot := os.Getenv("FC_PROJECT_ROOT")
	if root == "" || projRoot == "" {
		t.Skip("FC_RELEASE_ROOT/FC_PROJECT_ROOT not set")
	}
	fsys := os.DirFS(root)
	const pin = "655E0099AD23AD1131EC72F846E4D4797BC2848196A2F93FB40A0ACD8E1898BA"
	mirror, _, err := toolchain.LoadMirror(fsys, "BuiltinSymbol.json", pin)
	if err != nil {
		t.Fatalf("mirror: %v", err)
	}
	libs, err := toolchain.LoadLibSources(fsys, ".", nil)
	if err != nil {
		t.Fatalf("libs: %v", err)
	}
	gen := toolchain.NewGenerationFromInputs("real", nil, mirror, libs)
	if editorRoot := os.Getenv("FC_EDITOR_ROOT"); editorRoot != "" {
		efsys := os.DirFS(editorRoot)
		editorLibs, err := toolchain.LoadEditorSources(efsys, ".", nil)
		if err != nil {
			t.Fatalf("editor libs: %v", err)
		}
		stable, _, _, err := toolchain.LoadEditorFingerprint(efsys, "EditorGenSymbol.json")
		if err != nil {
			t.Fatalf("editor fingerprint: %v", err)
		}
		editorMirror, _, err := toolchain.LoadEditorMirror(efsys, "EditorGenSymbol.json", "")
		if err != nil {
			t.Fatalf("editor mirror: %v", err)
		}
		gen = toolchain.NewGenerationFull("real", nil, mirror, libs, editorLibs, stable, editorMirror)
	}
	var project []source.File
	n := 0
	err = filepath.WalkDir(projRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".fcg" && ext != ".fcc" {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(projRoot, p)
		if err != nil {
			return err
		}
		n++
		project = append(project, source.File{
			ID: contract.FileID(n), Path: filepath.ToSlash(rel),
			Digest: contract.SumSHA256(b), Bytes: b,
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	ix, diags := Check(gen, project)
	byRule := map[contract.RuleID]int{}
	unknownTypes := map[string]int{}
	for _, d := range diags {
		byRule[d.Rule]++
		if strings.HasPrefix(d.Message, "unknown type ") {
			unknownTypes[strings.TrimPrefix(d.Message, "unknown type ")]++
		}
		if byRule[d.Rule] <= 3 {
			t.Logf("diag %s %s:%d:%d %s", d.Rule, d.Span.Path, d.Span.StartLine, d.Span.StartCol, d.Message)
		}
	}
	topUnknown := make([]string, 0, len(unknownTypes))
	for name := range unknownTypes {
		topUnknown = append(topUnknown, name)
	}
	for i := 0; i < len(topUnknown); i++ {
		for j := i + 1; j < len(topUnknown); j++ {
			if unknownTypes[topUnknown[j]] > unknownTypes[topUnknown[i]] {
				topUnknown[i], topUnknown[j] = topUnknown[j], topUnknown[i]
			}
		}
	}
	for i, name := range topUnknown {
		if i >= 15 {
			break
		}
		t.Logf("unknown type %s x%d", name, unknownTypes[name])
	}
	t.Logf("real check: %d symbols, %d files, %d diags %v", len(ix.Symbols()), len(project), len(diags), byRule)
	if len(diags) != 0 {
		t.Fatalf("%d checking diagnostics on stock-accepted corpus", len(diags))
	}
}

func TestCheckStringGuard(t *testing.T) {
	// Regression guard: diagnostics from checking are typed, with spans.
	diags := checkProject(t, checkLib, "graph Main {\n  func F() {\n    var x int = \"s\"\n  }\n}\n")
	if len(diags) == 0 || diags[0].Span.StartLine == 0 {
		t.Fatalf("expected spanned diagnostic, got %+v", diags)
	}
	if !strings.Contains(diags[0].Message, "int") {
		t.Fatalf("message should name types: %q", diags[0].Message)
	}
}

func TestCheckTupleLiteralUnresolvedTypeChecksValues(t *testing.T) {
	diags := checkProject(t, checkLib, "graph Main {\n  func F() {\n    var x int = NoSuch{A: missing}\n  }\n}\n")
	r := rules(diags)
	if r[contract.RuleSemaUnresolvedName] < 2 {
		t.Fatalf("want unresolved tuple type and unresolved inner value, got %+v", diags)
	}
}

func TestCheckGraphNameNotResolvedAsCallable(t *testing.T) {
	gen := testGen(t, map[string]string{"Game.fcc": checkLib})
	_, diags := Check(gen, []source.File{
		srcFile(1, "Foo.fcg", "graph Foo {\n}\n"),
		srcFile(2, "main.fcg", "graph Main {\n  func F() {\n    Foo()\n  }\n}\n"),
	})
	r := rules(diags)
	if r[contract.RuleSemaUnresolvedName] == 0 {
		t.Fatalf("graph name should not resolve as callable: %+v", diags)
	}
}

func TestCheckWithResultRecordsExprTypesAndCallTargets(t *testing.T) {
	gen := testGen(t, map[string]string{"Game.fcc": checkLib})
	res := CheckWithResult(gen, []source.File{srcFile(1, "main.fcg", "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var x int = Game.TakesInt(1)\n  }\n}\n")})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	if len(res.ExprTypes) == 0 {
		t.Fatalf("expected expr types recorded")
	}
	if len(res.Calls) == 0 {
		t.Fatalf("expected call facts recorded")
	}
	foundTarget := false
	for _, fact := range res.Calls {
		if fact.HasTarget && fact.Sig != nil {
			foundTarget = true
			break
		}
	}
	if !foundTarget {
		t.Fatalf("expected resolved call target with signature: %+v", res.Calls)
	}
}

func TestCheckMoreRejects(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want contract.RuleID
	}{
		{"bad_unary_not_float", "graph Main {\n  func F() {\n    var x bool = !1.5\n  }\n}\n", contract.RuleSemaBadOperand},
		{"bad_unary_neg_bool", "graph Main {\n  func F() {\n    var x int = -true\n  }\n}\n", contract.RuleSemaBadOperand},
		{"bad_logical_operands", "graph Main {\n  func F() {\n    var x bool = 1 && 2\n  }\n}\n", contract.RuleSemaBadOperand},
		{"bad_order_operands", "graph Main {\n  func F() {\n    var x bool = \"a\" < \"b\"\n  }\n}\n", contract.RuleSemaBadOperand},
		{"bad_bitwise_operands", "graph Main {\n  func F() {\n    var x int = 1.0 & 2\n  }\n}\n", contract.RuleSemaBadOperand},
		{"bad_arith_operands", "graph Main {\n  func F() {\n    var x int = true + 1\n  }\n}\n", contract.RuleSemaBadOperand},
		{"continue_outside_loop", "graph Main {\n  func F() {\n    continue\n  }\n}\n", contract.RuleSemaControlFlow},
		{"self_modify_non_numeric", "graph Main {\n  func F() {\n    var s string = \"a\"\n    s++\n  }\n}\n", contract.RuleSemaBadOperand},
		{"assign_unknown_target", "graph Main {\n  func F() {\n    missing = 1\n  }\n}\n", contract.RuleSemaUnresolvedName},
		{"compound_unknown_target", "graph Main {\n  func F() {\n    missing += 1\n  }\n}\n", contract.RuleSemaUnresolvedName},
		{"cast_unknown_target", "graph Main {\n  func F() {\n    var x object = 1\n    var y Nope = (Nope)x\n  }\n}\n", contract.RuleSemaUnresolvedName},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := checkProject(t, checkLib, tc.src)
			if rules(diags)[tc.want] == 0 {
				t.Fatalf("want rule %s, got %+v", tc.want, diags)
			}
		})
	}
}
