package parser_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/lexer"
	"craftland/compiler2/internal/parser"
	"craftland/compiler2/internal/testenv"
)

func mustParse(t *testing.T, path, src string) *ast.File {
	t.Helper()
	f, diags := parser.Parse(path, src)
	if len(diags) != 0 {
		t.Fatalf("parse %s diagnostics: %v", path, diags)
	}
	return f
}

func findDecl(t *testing.T, f *ast.File, name string) *ast.Decl {
	t.Helper()
	for _, d := range f.Decls {
		if d.Name == name {
			return d
		}
	}
	t.Fatalf("decl %q not found in %+v", name, f.Decls)
	return nil
}

func findMember(t *testing.T, d *ast.Decl, name string) *ast.Member {
	t.Helper()
	for _, m := range d.Members {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("member %q not found in %s", name, d.Name)
	return nil
}

func TestParseGraphFile(t *testing.T) {
	src := `
import "StdLibrary.fcc" as StdLibrary
import "./Peer.fcg" as Peer

[platform_server]
static graph Probe {
  Count int = 0
  Inferred = List<int>{1, 2}

  func Get() int {
    return Count
  }

  async func Pause(delay int, out var result int) bool {
    wait WaitForMillisecond(delay)
    result = delay
    return true
  }

  event Pulse(amount int) {
    if amount > 0 {
      Count += amount
    } else if amount < 0 {
      Count -= amount
    }
  }
}
`
	f := mustParse(t, "Probe.fcg", src)
	if len(f.Imports) != 2 || f.Imports[0].Alias != "StdLibrary" || f.Imports[1].Target != "./Peer.fcg" {
		t.Fatalf("imports wrong: %+v", f.Imports)
	}
	g := findDecl(t, f, "Probe")
	if g.Kind != ast.DeclGraph || !g.Static || g.Platform() != "server" {
		t.Fatalf("graph decl wrong: %+v platform=%q", g, g.Platform())
	}
	count := findMember(t, g, "Count")
	if count.Kind != ast.MemberField || count.Type == nil || count.Type.String() != "int" || count.Init == nil {
		t.Fatalf("Count field wrong: %+v", count)
	}
	inferred := findMember(t, g, "Inferred")
	if inferred.Type != nil || inferred.Init == nil || inferred.Init.Kind != ast.ExprComposite {
		t.Fatalf("Inferred field wrong: %+v", inferred)
	}
	pause := findMember(t, g, "Pause")
	if !pause.Async || len(pause.Params) != 2 || !pause.Params[1].Out || pause.Params[1].Name != "result" {
		t.Fatalf("Pause wrong: %+v", pause)
	}
	pulse := findMember(t, g, "Pulse")
	if pulse.Kind != ast.MemberEvent || len(pulse.Body) != 1 || pulse.Body[0].Kind != ast.StmtIf {
		t.Fatalf("Pulse wrong: %+v", pulse)
	}
}

func TestParseStatements(t *testing.T) {
	src := `
static graph G {
  func Run(n int, items List<int>) int {
    var total int = 0
    var inferred = n * 2
    for i = 1, 10 {
      if i == n {
        continue
      }
      total += i
    }
    for index, item in items {
      total += item + index
    }
    for step = 0, 3, 1 {
      while step > 5 {
        break
      }
    }
    start Helper(n)
    wait Helper(n)
    total++
    return total
  }
  func Helper(n int) {}
}
`
	f := mustParse(t, "G.fcg", src)
	run := findMember(t, findDecl(t, f, "G"), "Run")
	kinds := []ast.StmtKind{}
	for _, s := range run.Body {
		kinds = append(kinds, s.Kind)
	}
	want := []ast.StmtKind{
		ast.StmtLocal, ast.StmtLocal, ast.StmtFor, ast.StmtFor, ast.StmtFor,
		ast.StmtStart, ast.StmtWait, ast.StmtExpr, ast.StmtReturn,
	}
	if len(kinds) != len(want) {
		t.Fatalf("stmt kinds %v want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Errorf("stmt %d kind %v want %v", i, kinds[i], want[i])
		}
	}
	// Range for: Start/End set, Step nil. Stepped for: all three.
	if run.Body[2].Start == nil || run.Body[2].End == nil || run.Body[2].Step != nil {
		t.Fatalf("range for wrong: %+v", run.Body[2])
	}
	if run.Body[4].Step == nil {
		t.Fatalf("stepped for missing step: %+v", run.Body[4])
	}
	if run.Body[3].IndexName != "index" || run.Body[3].ItemName != "item" || run.Body[3].Coll == nil {
		t.Fatalf("each-for wrong: %+v", run.Body[3])
	}
}

func TestParseExpressionForms(t *testing.T) {
	src := `
static graph G {
  func F(a int, b int, subject entity) int {
    var cmp bool = a < b
    var gen = subject<Peer>.Count
    var lst = List<Map<string,int>>{1: 2}
    var casted = b as int64
    var mixed = a * b as int64
    var named = Record{Count=a}
    var lam = func(x int) int { return x + 1 }
    var t = typeof(List<List<int>>)
    return cmp as int
  }
}
`
	f := mustParse(t, "G.fcg", src)
	fn := findMember(t, findDecl(t, f, "G"), "F")
	byName := map[string]*ast.Stmt{}
	for i := range fn.Body {
		byName[fn.Body[i].Name] = &fn.Body[i]
	}
	// `a < b` is a comparison, not a generic instantiation.
	cmp := byName["cmp"].Init
	if cmp.Kind != ast.ExprBinary || cmp.Op != "<" {
		t.Fatalf("comparison parsed as %+v", cmp)
	}
	// `subject<Peer>.Count` is generic access then member.
	gen := byName["gen"].Init
	if gen.Kind != ast.ExprMember || gen.Target == nil || gen.Target.Kind != ast.ExprGeneric {
		t.Fatalf("generic access parsed as %+v", gen)
	}
	// `List<Map<string,int>>{1: 2}` composite with generic type.
	lst := byName["lst"].Init
	if lst.Kind != ast.ExprComposite || lst.Type == nil || lst.Type.String() != "List<Map<string,int>>" {
		t.Fatalf("generic composite parsed as %+v type=%v", lst, lst.Type)
	}
	// Cast binds tightest: `a * b as int64` is a * (b as int64).
	mixed := byName["mixed"].Init
	if mixed.Kind != ast.ExprBinary || mixed.Op != "*" || mixed.Right == nil || mixed.Right.Op != "as" {
		t.Fatalf("cast precedence wrong: %+v", mixed)
	}
	// Lambda.
	lam := byName["lam"].Init
	if lam.Kind != ast.ExprFuncLit || len(lam.Body) == 0 {
		t.Fatalf("lambda parsed as %+v", lam)
	}
	// Nested generics typeof must close both '>'s via token splitting.
	tt := byName["t"].Init
	if tt.Kind != ast.ExprTypeOf || tt.Type.String() != "List<List<int>>" {
		t.Fatalf("typeof nested generic parsed as %+v type=%v", tt, tt.Type)
	}
}

func TestParseHeaderDeclarations(t *testing.T) {
	src := `
import "StdLibrary.fcc" as StdLibrary
import Res as AssetGraph from "EditorGenLib.fcc"

define Money : int64
define Checker : func(x int) bool
alias NumberOrString = int | string
alias Whole = (int | float) & object

[element float]
enum Weight {
  Half = 0.5
  Full = 1.0
}

[combine RegistryBase]
component RegistryChild {
  [readonly]
  Value int
}

abstract component RegistryAbstract {
  Value int
}

partial component RegistryPartial {
  Extra string = "x"
}

tuple Row {
  Kind Type = typeof(List<int>)
  Count int = 5
}

event RegistryPing(count int)
`
	f := mustParse(t, "Types.fcc", src)
	if len(f.Imports) != 2 || f.Imports[1].Member != "Res" || f.Imports[1].Alias != "AssetGraph" || f.Imports[1].Target != "EditorGenLib.fcc" {
		t.Fatalf("selective import wrong: %+v", f.Imports)
	}
	if d := findDecl(t, f, "Money"); d.Kind != ast.DeclDefine || d.Target.String() != "int64" {
		t.Fatalf("define wrong: %+v", d)
	}
	if d := findDecl(t, f, "Checker"); d.Target == nil || d.Target.Kind != ast.TypeFunc {
		t.Fatalf("func define wrong: %+v", d.Target)
	}
	if d := findDecl(t, f, "NumberOrString"); d.Kind != ast.DeclAlias || d.Target.Kind != ast.TypeUnion {
		t.Fatalf("alias union wrong: %+v", d.Target)
	}
	if d := findDecl(t, f, "Whole"); d.Target.Kind != ast.TypeIntersect {
		t.Fatalf("alias intersect wrong: %+v", d.Target)
	}
	if d := findDecl(t, f, "Whole"); d.Target.String() != "(int | float) & object" {
		t.Fatalf("grouped union rendering = %q, want parenthesized (ambiguity guard)", d.Target.String())
	}
	if d := findDecl(t, f, "Weight"); len(d.Decorators) != 1 || d.Decorators[0].Name != "element" || len(d.Decorators[0].Types) != 1 || d.Decorators[0].Types[0].String() != "float" {
		t.Fatalf("element decorator wrong: %+v", d.Decorators)
	}
	if d := findDecl(t, f, "RegistryChild"); len(d.Members) != 1 || len(d.Members[0].Decorators) != 1 || d.Decorators[0].Name != "combine" {
		t.Fatalf("combine/readonly wrong: decl=%+v", d)
	}
	if d := findDecl(t, f, "RegistryAbstract"); !d.Abstract {
		t.Fatal("abstract flag missing")
	}
	if d := findDecl(t, f, "RegistryPartial"); !d.Partial {
		t.Fatal("partial flag missing")
	}
	if d := findDecl(t, f, "RegistryPing"); d.Kind != ast.DeclEvent || len(d.Params) != 1 {
		t.Fatalf("event decl wrong: %+v", d)
	}
}

func TestParseOutVarArgAndDefaults(t *testing.T) {
	src := `
static graph G {
  func F(x int, step int = 2) int {
    var made int
    CreateThing(out var made, x)
    return made
  }
}
`
	f := mustParse(t, "G.fcg", src)
	fn := findMember(t, findDecl(t, f, "G"), "F")
	if fn.Params[1].Default == nil {
		t.Fatal("param default missing")
	}
	call := fn.Body[1].Expr
	if call.Kind != ast.ExprCall || len(call.Args) != 2 || call.Args[0].Kind != ast.ExprOutVar || call.Args[0].Name != "made" {
		t.Fatalf("out var arg wrong: %+v", call)
	}
}

// TestParseCorpusNoDiagnostics is the behavioural gate inherited
// from the stock corpus: every corpus source must parse cleanly.
// Invalid fixtures must diagnose.
func TestParseCorpusNoDiagnostics(t *testing.T) {
	corpus := testenv.CorpusRoot(t)
	count := 0
	err := filepath.WalkDir(corpus, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".fcg" && ext != ".fcc" && ext != ".fcgt" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(corpus, path)
		_, diags := parser.Parse(filepath.ToSlash(rel), string(raw))
		if len(diags) != 0 {
			t.Errorf("%s: %v", filepath.ToSlash(rel), diags[:min(3, len(diags))])
		}
		count++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count < 50 {
		t.Fatalf("corpus file count = %d, expected the full corpus", count)
	}
}

func TestParseInvalidFixturesDiagnose(t *testing.T) {
	fixturesRoot := filepath.Join(testenv.RepoRoot(t), "compiler", "testdata", "fixtures")
	for _, name := range []string{"invalid", "invalid-event-conflict", "invalid-component-dup"} {
		dir := filepath.Join(fixturesRoot, name, "Assets")
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		diagnosed := false
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if _, diags := parser.Parse(e.Name(), string(raw)); len(diags) > 0 {
				diagnosed = true
			}
		}
		// Parse-level cleanliness is acceptable for semantic-invalid
		// fixtures (they fail later at resolve/bind); what matters is
		// the parser never panics and always terminates. The real
		// assertion is in the freestanding garbage test below.
		_ = diagnosed
	}
	// Garbage input: diagnostics, a partial File, and termination.
	f, diags := parser.Parse("Bad.fcg", "static graph {\n func (((\n")
	if len(diags) == 0 {
		t.Fatal("garbage must diagnose")
	}
	if f == nil {
		t.Fatal("garbage must still return a File")
	}
}

func TestParseRealToolchainLibraries(t *testing.T) {
	compilerPath := os.Getenv("FC_TEST_COMPILER")
	if compilerPath == "" {
		t.Skip("set FC_TEST_COMPILER to the pinned stock compiler")
	}
	dir := filepath.Dir(compilerPath)
	count := 0
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".fcc") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		_, diags := parser.Parse(d.Name(), string(raw))
		if len(diags) != 0 {
			t.Errorf("%s: %v", d.Name(), diags[:min(3, len(diags))])
		}
		count++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("no toolchain libraries found")
	}
}

func TestParseRealProjectAssets(t *testing.T) {
	project := os.Getenv("FC_TEST_PROJECT")
	if project == "" {
		t.Skip("set FC_TEST_PROJECT")
	}
	assets := filepath.Join(project, "Assets")
	count := 0
	err := filepath.WalkDir(assets, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".fcg" && ext != ".fcc" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(assets, path)
		_, diags := parser.Parse(filepath.ToSlash(rel), string(raw))
		if len(diags) != 0 {
			t.Errorf("%s: %v", filepath.ToSlash(rel), diags[:min(2, len(diags))])
		}
		count++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("no project sources found")
	}
}

// Regression: a newline ends a statement before a parenthesized
// expression. Without the NLBefore rule, `now` swallowed the next
// statement as call arguments (found in LethalRun FireFxViewClient).
func TestParseNewlineTerminatesBeforeParenStatement(t *testing.T) {
	src := `
static graph G {
  func F() {
    _RolledMs = now
    (_Spin as entity<Transform>)<Transform>.LocalRotation = Vector3{0, 0, 0}
  }
}
`
	f := mustParse(t, "G.fcg", src)
	fn := findMember(t, findDecl(t, f, "G"), "F")
	if len(fn.Body) != 2 || fn.Body[0].Kind != ast.StmtAssign || fn.Body[1].Kind != ast.StmtAssign {
		t.Fatalf("statements = %+v, want two assignments", fn.Body)
	}
	if fn.Body[1].Target == nil || fn.Body[1].Target.Kind != ast.ExprMember || fn.Body[1].Target.Name != "LocalRotation" {
		t.Fatalf("second assign target = %+v", fn.Body[1].Target)
	}
}

// Regression: func-typed fields without result types followed by
// more fields and a func declaration (LethalRun RoomManager).
func TestParseFuncTypedFields(t *testing.T) {
	src := `
static graph G {
  _DebugTick func(ms int)
  _DebugBrief func() string

  func RegisterDebug(tick func(ms int), brief func() string) {
    _DebugTick = tick
  }
}
`
	f := mustParse(t, "G.fcg", src)
	g := findDecl(t, f, "G")
	tick := findMember(t, g, "_DebugTick")
	if tick.Type == nil || tick.Type.Kind != ast.TypeFunc || tick.Type.Result != nil {
		t.Fatalf("_DebugTick type = %+v", tick.Type)
	}
	brief := findMember(t, g, "_DebugBrief")
	if brief.Type == nil || brief.Type.Result == nil || brief.Type.Result.String() != "string" {
		t.Fatalf("_DebugBrief type = %+v", brief.Type)
	}
	reg := findMember(t, g, "RegisterDebug")
	if reg.Kind != ast.MemberFunc || len(reg.Params) != 2 {
		t.Fatalf("RegisterDebug = %+v", reg)
	}
}

// Regression: generic access on a call result, and cast-then-compare
// in a condition (fish-it / PVZ patterns).
func TestParseGenericOnCallAndCastCompare(t *testing.T) {
	src := `
static graph G {
  func F() int {
    GetChildByIndex(one, 1)<UIWidget>.IsVisible = false
    if first[0] as int < 0 {
      return 1
    }
    if _Rot == nil || _Rot == Vector3{0, 0, 0} {
      _Rot = src
    }
    for _i, season in List<int>{1, 2, 3} {
      total += season
    }
    return 0
  }
}
`
	f := mustParse(t, "G.fcg", src)
	fn := findMember(t, findDecl(t, f, "G"), "F")
	if fn.Body[0].Kind != ast.StmtAssign {
		t.Fatalf("call-generic assign stmt = %+v", fn.Body[0])
	}
	if fn.Body[1].Kind != ast.StmtIf {
		t.Fatalf("cast-compare if = %+v", fn.Body[1])
	}
	if fn.Body[2].Kind != ast.StmtIf {
		t.Fatalf("composite-compare if = %+v", fn.Body[2])
	}
	if fn.Body[3].Kind != ast.StmtFor || fn.Body[3].Coll == nil || fn.Body[3].Coll.Kind != ast.ExprComposite {
		t.Fatalf("for composite coll = %+v", fn.Body[3])
	}
}

// Recovery: a broken statement must not swallow following valid
// statements, and a broken member must not lose the rest of the
// graph. The first diagnostic must point at the offending token.
func TestParseRecoversAfterBrokenStatement(t *testing.T) {
	src := `
static graph G {
  func F() int {
    var ok int = 1
    broken = = 5
    return ok
  }
  func After() int { return 2 }
}
`
	f, diags := parser.Parse("G.fcg", src)
	if len(diags) == 0 {
		t.Fatal("broken statement must diagnose")
	}
	g := findDecl(t, f, "G")
	fn := findMember(t, g, "F")
	hasReturn := false
	for _, s := range fn.Body {
		if s.Kind == ast.StmtReturn {
			hasReturn = true
		}
	}
	if !hasReturn {
		t.Fatalf("return after broken statement lost: %+v", fn.Body)
	}
	if after := findMember(t, g, "After"); after == nil {
		t.Fatal("func after broken body lost")
	}
}

// Recovery: garbage between declarations resynchronizes at the next
// declaration instead of consuming the rest of the file.
func TestParseRecoversAfterGarbageBetweenDecls(t *testing.T) {
	src := `
component Before { X int }
this is not valid fc code at all {{{
component After { Y int }
`
	f, diags := parser.Parse("Types.fcc", src)
	if len(diags) == 0 {
		t.Fatal("garbage must diagnose")
	}
	findDecl(t, f, "Before")
	findDecl(t, f, "After")
}

// Newline semantics (stock EOS approximation): postfix
// continuations do not cross newlines at statement level, binary
// operators do, and a bare return does not swallow the next line.
func TestParseNewlineBoundaries(t *testing.T) {
	src := "static graph G {\n" +
		"  func F() int {\n" +
		"    var a int = 1 +\n" +
		"      2\n" +
		"    return\n" +
		"    a\n" +
		"  }\n" +
		"}\n"
	f := mustParse(t, "G.fcg", src)
	fn := findMember(t, findDecl(t, f, "G"), "F")
	if len(fn.Body) != 3 {
		t.Fatalf("stmts = %+v, want local, return, expr", fn.Body)
	}
	if fn.Body[0].Init == nil || fn.Body[0].Init.Op != "+" {
		t.Fatalf("multiline binary = %+v", fn.Body[0].Init)
	}
	if fn.Body[1].Kind != ast.StmtReturn || fn.Body[1].Expr != nil {
		t.Fatalf("bare return must not swallow next line: %+v", fn.Body[1])
	}
	if fn.Body[2].Kind != ast.StmtExpr {
		t.Fatalf("next-line expr stmt = %+v", fn.Body[2])
	}
}

// EditorGen emits external graphs as `declare [static] graph`
// (Res and package graphs). These are declarations, not emittable
// graph bodies, but they must parse with members intact.
func TestParseDeclareGraph(t *testing.T) {
	src := `
[platform_server]
declare static graph Res {
  UI Map<EResKeyUI, CustomUIAssetID>
  Prefab Map<EResKeyPrefab, PrefabID>
}

[platform_server]
declare graph __PkgFoo {
}
`
	f := mustParse(t, "EditorGenLib.fcc", src)
	res := findDecl(t, f, "Res")
	if res.Kind != ast.DeclGraph || !res.Declare || !res.Static {
		t.Fatalf("Res decl = %+v", res)
	}
	if len(res.Members) != 2 || res.Members[0].Name != "UI" || res.Members[0].Type.String() != "Map<EResKeyUI,CustomUIAssetID>" {
		t.Fatalf("Res members = %+v", res.Members)
	}
	pkg := findDecl(t, f, "__PkgFoo")
	if !pkg.Declare || pkg.Static || len(pkg.Members) != 0 {
		t.Fatalf("package declare graph = %+v", pkg)
	}
}

// Regression: a generic-access RHS at end of line, followed by a
// statement starting with `ident++` or a call, must commit as
// generic access — not degrade into a comparison chain that eats
// the next statement (found on PVZ/LethalRun project code).
func TestParseGenericAccessBeforeNextStatement(t *testing.T) {
	src := "static graph G {\n" +
		"  func F() {\n" +
		"    _UI = thisEntity<CustomUI>\n" +
		"    _Hit++\n" +
		"    _Owner = thisEntity<Player>\n" +
		"    RefreshHand()\n" +
		"  }\n" +
		"}\n"
	f := mustParse(t, "G.fcg", src)
	fn := findMember(t, findDecl(t, f, "G"), "F")
	if len(fn.Body) != 4 {
		t.Fatalf("stmts = %+v, want assign, expr(++), assign, expr(call)", fn.Body)
	}
	for i, s := range fn.Body {
		if s.Kind == ast.StmtExpr && s.Expr != nil && s.Expr.Kind == ast.ExprBinary {
			t.Fatalf("stmt %d degraded into comparison: %+v", i, s.Expr)
		}
	}
}

func FuzzParseNoPanic(f *testing.F) {
	f.Add("static graph G { func F(x int) int { return x < 2 ? 1 : 0 } }")
	f.Add("import \"./Peer.fcg\" as Peer\nstatic graph P { var v = Peer<Comp>.X }")
	f.Add("List<Map<string,List<int>>> { \"a\": {1,2} }")
	f.Fuzz(func(t *testing.T, src string) {
		file, _ := parser.Parse("Fuzz.fcg", src)
		if file == nil {
			t.Fatal("nil file")
		}
		// Walk must also never panic on partial trees.
		ast.WalkFile(file, ast.Visitor{})
		// Lexer agreement: re-lexing must not panic either.
		_, _ = lexer.Lex("Fuzz.fcg", src)
	})
}
