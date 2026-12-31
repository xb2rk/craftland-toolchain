package parser

import (
	"strings"
	"testing"

	"craftland/compiler-v2.5/internal/frontend/ast"
	"craftland/compiler-v2.5/internal/source"
)

// GRAMMAR §14.3: every §13 rule exercised below traces to a GRAMMAR.md
// section noted in the case name. Valid inputs must parse with zero
// diagnostics; invalid inputs must produce at least one diagnostic
// (never a panic, never silent acceptance).

func mustParse(t *testing.T, name, src string) *ast.File {
	t.Helper()
	res := ParseFile(source.File{ID: 1, Path: name + ".fcg", Bytes: []byte(src)})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("%s: diags: %+v", name, res.Diagnostics)
	}
	if res.File == nil {
		t.Fatalf("%s: nil file", name)
	}
	return res.File
}

func mustFail(t *testing.T, name, src string) {
	t.Helper()
	res := ParseFile(source.File{ID: 1, Path: name + ".fcg", Bytes: []byte(src)})
	if len(res.Diagnostics) == 0 {
		t.Fatalf("%s: expected diagnostics, got none (file=%+v)", name, res.File)
	}
}

func graphFunc(t *testing.T, f *ast.File, graphIdx, bodyIdx int) *ast.FuncDecl {
	t.Helper()
	if f.Graph == nil {
		t.Fatalf("expected graph file, kind=%v", f.Kind)
	}
	fn, ok := f.Graph.Body[bodyIdx].(*ast.FuncDecl)
	if !ok {
		t.Fatalf("body[%d] is %T, want *ast.FuncDecl", bodyIdx, f.Graph.Body[bodyIdx])
	}
	_ = graphIdx
	return fn
}

func TestParse_GraphMinimal(t *testing.T) {
	f := mustParse(t, "minimal", "graph Main {\n  func Add(a int, b int) int {\n    return a + b\n  }\n}")
	if f.Kind != ast.GraphFileKind || f.Graph.Name != "Main" {
		t.Fatalf("file=%+v", f)
	}
	fn := graphFunc(t, f, 0, 0)
	if fn.Name != "Add" || len(fn.Sig.Params) != 2 || fn.Sig.Result == nil {
		t.Fatalf("fn=%+v", fn)
	}
	ret := fn.Body.Stmts[0].(*ast.ReturnStmt)
	bin := ret.Value.(*ast.BinaryExpr)
	if bin.Op != ast.OpAdd {
		t.Fatalf("expr=%T %+v", ret.Value, ret.Value)
	}
}

var validPrograms = []struct{ name, src string }{
	{"static_graph", "static graph BigNumberLibrary {\n}"},
	{"decorator_graph", "[platform_client]\ngraph Client {\n}"},
	{"graph_fields", "graph G {\n  _K string = \"v\"\n  _L List<entity<Entity>> = nil\n  _N int = 22\n  c Color = Color.Red\n}"},
	{"header_define", "define MyType: int\ndefine Plain\n"},
	{"header_funcpoint", "define Callback: func(player entity<Player>)\ndefine Predicate: func(x int) bool\n"},
	{"header_alias", "alias NumberLike = int | float\nalias E = entity<Player> & Transform\n"},
	{"header_enum", "[element int]\nenum ScoreType {\n  SUCCESS = 0\n  UnknownError = -1\n}\n"},
	{"header_tuple", "tuple BigNumber {\n  blocks List<int> = List<int>{0}\n  decimalPos int = 0\n  isNegative bool = false\n}\ntuple S {\n  position Vector3\n  yaw float\n}\n"},
	{"header_component", "[bridging]\ncomponent Bridge {\n  x int\n}\ncomponent Monster {\n  HP int\n  [readonly]\n  HostTeam entity<Team>\n}\n"},
	{"header_func_event", "func ClampScore(score int) int\nevent NiceReady(count int)\n"},
	{"header_declare_graph", "declare static graph G {\n  Prop int\n  func DoWork(x int) bool\n}\n"},
	{"imports_lib", "import \"List.fcc\" as List\ngraph G {\n}"},
	{"imports_part", "import Foo from \"./Foo.fcg\"\nimport Bar as Baz from \"./Bar.fcg\"\ngraph G {\n}"},
	{"func_async_out_default", "graph G {\n  async func Read(sheet string, out var value int, out var code int = 0) {\n  }\n  func F(a int = 0, b string = \"x\") int {\n    return a\n  }\n}"},
	{"anon_func", "graph G {\n  func F() {\n    var cb = func(x int) int {\n      return x\n    }\n    cb = func(y int) int {\n      return y + 1\n    }\n  }\n}"},
	{"event_listener", "graph G {\n  event Host.Ready(player entity<Player>) {\n  }\n  event Simple() {\n  }\n}"},
	{"local_vars", "graph G {\n  func F() {\n    var a int\n    var b string = \"abc\"\n    var pos = Vector3{0, 0, 0}\n    var c func(cb int) bool\n  }\n}"},
	{"assign_forms", "graph G {\n  func F() {\n    x = 1\n    x += 2\n    x <<= 1\n    x >>= 2\n    x++\n    x--\n    arr[0] = 3\n    obj.Field = 4\n  }\n}"},
	{"call_stmts", "graph G {\n  func F() {\n    Foo(1, 2)\n    wait WaitForMillisecond(100)\n    start ShowTip(\"t\", \"d\",)\n    TryGet(out var score)\n    a.b.c(1)\n  }\n}"},
	{"control_if", "graph G {\n  func F() int {\n    if a > 0 {\n      return 1\n    } else if a < 0 {\n      return -1\n    } else {\n      return 0\n    }\n  }\n}"},
	{"control_while_for", "graph G {\n  func F() {\n    var i int = 0\n    while i < 10 {\n      i = i + 1\n      if i == 5 {\n        break\n      }\n      continue\n    }\n    for idx = 0, 10 {\n    }\n    for j = 0, 10, 2 {\n    }\n    for (k2 = 0, 3) {\n    }\n    for key, item in items {\n    }\n    for playerUID, _ in Pending {\n    }\n    for (key2, val2 in items) {\n    }\n  }\n}"},
	{"control_switch", "graph G {\n  func F() {\n    switch value {\n    case 1:\n      Foo()\n    case 2:\n      Bar()\n    default:\n      Baz()\n    }\n  }\n}"},
	{"switch_tuple_subject", "graph G {\n  func F() {\n    switch Point{x = 1} {\n    case 1:\n    }\n  }\n}"},
	{"expr_unary_cast_typeof", "graph G {\n  func F() {\n    var a int = -1\n    var b bool = !flag && ~mask == 0\n    var c int = (x + y) as int\n    var d bool = typeof(int)\n    var e int = +z\n  }\n}"},
	{"expr_generic_postfix", "graph G {\n  func F() {\n    var p float = thisEntity<Transform>.Position\n    var q int = player<Player>.Score\n  }\n}"},
	{"composites", "graph G {\n  func F() {\n    var v Vector3 = Vector3{1, 2, 3}\n    var l List<int> = List<int>{1, 2}\n    var m Map<string, int> = Map<string, int>{\"a\": 1}\n    var bare = {1, 2}\n    var bareMap = {\"k\": 9}\n    var st Point = Point{x = 1, y = 2}\n    var st2 Mod.Point = Mod.Point{x = 1}\n    var ls = LocString{\"key\", {a, b}}\n    var ls2 = LocString{\"k2\", List<string>{}}\n    var nested Map<object, object> = Map<object, object>{\"seed\": List<object>{1}}\n    var empty Map<string, int> = {}\n    var col Color = #FF00FF\n  }\n}"},
	{"types_nested", "graph G {\n  func F(a List<List<int>>, b Map<string, List<int>>, c entity<Player>, d StdLib.Foo) {\n  }\n}"},
	{"return_forms", "graph G {\n  func F() {\n    return MyType{x = 1}\n  }\n  func G() {\n    return\n  }\n}"},
	{"paren_call_tuple", "graph G {\n  func F() {\n    Foo((out var x))\n  }\n}"},
}

func TestParse_ValidPrograms(t *testing.T) {
	for _, tc := range validPrograms {
		t.Run(tc.name, func(t *testing.T) {
			mustParse(t, tc.name, tc.src)
		})
	}
}

var invalidPrograms = []struct{ name, src string }{
	{"lib_import_missing_alias", "import \"List.fcc\"\ngraph G {\n}"},
	{"graph_missing_name", "graph {\n}"},
	{"func_missing_params", "graph G {\n  func F {\n  }\n}"},
	{"local_colon_type", "graph G {\n  func F() {\n    var x: int = 1\n  }\n}"},
	{"for_c_style_semicolons", "graph G {\n  func F() {\n    for i = 0; i < 3; i++ {\n    }\n  }\n}"},
	{"bare_expr_stmt", "graph G {\n  func F() {\n    1 + 2\n  }\n}"},
	{"unterminated_string", "graph G {\n  func F() {\n    var s string = \"abc\n  }\n}"},
	{"params_trailing_comma", "graph G {\n  func F(a int,) {\n  }\n}\n"},
	{"anon_params_trailing_comma", "graph G {\n  func F() {\n    var cb = func(x int,) int {\n      return x\n    }\n  }\n}\n"},
	{"tuple_same_line_fields", "tuple T { x int y int }\n"},
	{"decorator_same_line_graph", "[platform_client] graph G {\n}\n"},
}

func TestParse_InvalidPrograms(t *testing.T) {
	for _, tc := range invalidPrograms {
		t.Run(tc.name, func(t *testing.T) {
			mustFail(t, tc.name, tc.src)
		})
	}
}

func TestParse_CastBindsTightest(t *testing.T) {
	// GRAMMAR §8.1: a + b as float == a + (b as float)
	f := mustParse(t, "cast_tight", "graph G {\n  func F() {\n    var x float = a + b as float\n  }\n}")
	fn := graphFunc(t, f, 0, 0)
	decl := fn.Body.Stmts[0].(*ast.VarDeclStmt).Decl
	bin, ok := decl.Init.(*ast.BinaryExpr)
	if !ok || bin.Op != ast.OpAdd {
		t.Fatalf("init=%T %+v", decl.Init, decl.Init)
	}
	if _, ok := bin.Right.(*ast.CastExpr); !ok {
		t.Fatalf("right=%T, want *ast.CastExpr (cast must bind tightest)", bin.Right)
	}
}

func TestParse_ShiftBelowAdditive(t *testing.T) {
	// §8.1 levels: shift(7) below additive(8): a << b + c == a << (b + c)
	f := mustParse(t, "shift_prec", "graph G {\n  func F() {\n    var x int = a << b + c\n  }\n}")
	fn := graphFunc(t, f, 0, 0)
	decl := fn.Body.Stmts[0].(*ast.VarDeclStmt).Decl
	bin := decl.Init.(*ast.BinaryExpr)
	if bin.Op != ast.OpShl {
		t.Fatalf("op=%v want Shl, init=%+v", bin.Op, decl.Init)
	}
	if _, ok := bin.Right.(*ast.BinaryExpr); !ok {
		t.Fatalf("right=%T, want additive BinaryExpr", bin.Right)
	}
}

func TestParse_HeaderKind(t *testing.T) {
	f := mustParse(t, "header_kind", "define MyType: int\nenum E {\n  A\n}\n")
	if f.Kind != ast.HeaderFileKind || f.Graph != nil || len(f.HeaderDecls) != 2 {
		t.Fatalf("file kind=%v graph=%v decls=%d", f.Kind, f.Graph, len(f.HeaderDecls))
	}
}

func TestParse_ForClauseAndRange(t *testing.T) {
	f := mustParse(t, "for_forms", "graph G {\n  func F() {\n    for i = 0, count, 1 {\n    }\n    for k, v in items {\n    }\n  }\n}")
	fn := graphFunc(t, f, 0, 0)
	c0 := fn.Body.Stmts[0].(*ast.ForStmt)
	if c0.Clause == nil || c0.Clause.Var != "i" || c0.Clause.Step == nil {
		t.Fatalf("clause=%+v", c0.Clause)
	}
	c1 := fn.Body.Stmts[1].(*ast.ForStmt)
	if c1.Range == nil || c1.Range.Key != "k" || c1.Range.Value != "v" {
		t.Fatalf("range=%+v", c1.Range)
	}
}

func TestParse_UnaryPostfixAndSwitchEmpty(t *testing.T) {
	f := mustParse(t, "unary_postfix", "graph G {\n  func F() bool {\n    return !a.b().Ready\n  }\n}")
	fn := graphFunc(t, f, 0, 0)
	ret := fn.Body.Stmts[0].(*ast.ReturnStmt)
	un, ok := ret.Value.(*ast.UnaryExpr)
	if !ok || un.Op != ast.OpNot {
		t.Fatalf("value=%T %+v", ret.Value, ret.Value)
	}
	mustParse(t, "switch_empty", "graph G {\n  func F() {\n    switch x {\n    case 1:\n    default:\n    }\n  }\n}")
}

func TestParse_DeepNestingGuarded(t *testing.T) {
	// Adversarial nesting must produce diagnostics, never a panic or
	// unbounded recursion (maxParseDepth). Shallow nesting still parses.
	cases := map[string]string{
		"parens":  "graph G {\n  func F() int {\n    return " + strings.Repeat("(", 5000) + "1" + strings.Repeat(")", 5000) + "\n  }\n}",
		"unary":   "graph G {\n  func F() bool {\n    return " + strings.Repeat("!", 5000) + "x\n  }\n}",
		"generic": "graph G {\n  func F(a " + strings.Repeat("List<", 2000) + "int" + strings.Repeat(">", 2000) + ") {\n  }\n}",
		"blocks":  "graph G {\n  func F() {\n" + strings.Repeat("    {\n", 1000) + strings.Repeat("    }\n", 1000) + "  }\n}",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			res := ParseFile(source.File{ID: 1, Path: name + ".fcg", Bytes: []byte(src)})
			if res.File == nil {
				t.Fatalf("nil file")
			}
			if len(res.Diagnostics) == 0 {
				t.Fatalf("expected depth diagnostics")
			}
		})
	}
	// Moderately nested but legitimate code still parses clean.
	mustParse(t, "nested_ok", "graph G {\n  func F() int {\n    return (((1 + 2)))\n  }\n}")
}

func TestParse_EventChainSegments(t *testing.T) {
	// Stock accepts at most one dot in an event listener name
	// (probe 2026-12-27); three segments are a parse error.
	f := mustParse(t, "event_two_seg", "graph G {\n  event A.B(x int) {\n  }\n}")
	ev, ok := f.Graph.Body[0].(*ast.EventListenerDecl)
	if !ok {
		t.Fatalf("body[0]=%T", f.Graph.Body[0])
	}
	if len(ev.Segments) != 2 || ev.Segments[0] != "A" || ev.Segments[1] != "B" {
		t.Fatalf("segments=%v", ev.Segments)
	}
	mustFail(t, "event_three_seg", "graph G {\n  event A.B.C(x int) {\n  }\n}")
}
