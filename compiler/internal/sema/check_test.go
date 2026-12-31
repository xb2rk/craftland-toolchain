package sema

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

const checkerFixtureRoot = "../../testdata/corpus_v1/sema-checker-walker"

func buildCheckerFixture(t *testing.T) (*Registry, []*ast.File, *ast.File) {
	t.Helper()
	root := filepath.Join(checkerFixtureRoot)
	project := parseFixtureAt(t, root, "project/Assets/Types.fcc", "project/Assets/Other.fcg", "project/Assets/Main.fcg")
	builtin := parseFixtureAt(t, root, "builtin/Lib.fcc")
	// Builtin modules are keyed by bare file name in the
	// real loader; mirror that so the import in Main.fcg
	// resolves this stub.
	for _, f := range builtin {
		f.Path = filepath.Base(f.Path)
	}
	reg := Build(project, builtin, nil, nil)
	var main *ast.File
	for _, f := range project {
		if f.Path == "project/Assets/Main.fcg" {
			main = f
		}
	}
	if main == nil {
		t.Fatal("Main.fcg not in fixture")
	}
	return reg, project, main
}

// findNodes collects every AST node of type T under root via a
// hand walk over the node kinds the fixture uses.
func walkNodes(n ast.Node, visit func(ast.Node)) {
	if n == nil {
		return
	}
	visit(n)
	switch v := n.(type) {
	case *ast.File:
		if v.Graph != nil {
			walkNodes(v.Graph, visit)
		}
		for _, d := range v.HeaderDecls {
			walkNodes(d, visit)
		}
	case *ast.GraphDecl:
		for _, d := range v.Body {
			walkNodes(d, visit)
		}
	case *ast.FuncDecl:
		if v.Body != nil {
			walkNodes(v.Body, visit)
		}
	case *ast.EventListenerDecl:
		if v.Body != nil {
			walkNodes(v.Body, visit)
		}
	case *ast.BlockStmt:
		for _, s := range v.Stmts {
			walkNodes(s, visit)
		}
	case *ast.VarDeclStmt:
		if v.Decl != nil && v.Decl.Init != nil {
			walkNodes(v.Decl.Init, visit)
		}
	case *ast.AssignStmt:
		walkNodes(v.Target, visit)
		walkNodes(v.Value, visit)
	case *ast.ReturnStmt:
		if v.Value != nil {
			walkNodes(v.Value, visit)
		}
	case *ast.IfStmt:
		walkNodes(v.Cond, visit)
		walkNodes(v.Then, visit)
		if v.Else != nil {
			walkNodes(v.Else, visit)
		}
	case *ast.WhileStmt:
		walkNodes(v.Cond, visit)
		walkNodes(v.Body, visit)
	case *ast.ForStmt:
		if v.Range != nil {
			walkNodes(v.Range.Expr, visit)
		}
		if v.Clause != nil {
			walkNodes(v.Clause.Start, visit)
			walkNodes(v.Clause.End, visit)
			if v.Clause.Step != nil {
				walkNodes(v.Clause.Step, visit)
			}
		}
		walkNodes(v.Body, visit)
	case *ast.BinaryExpr:
		walkNodes(v.Left, visit)
		walkNodes(v.Right, visit)
	case *ast.UnaryExpr:
		walkNodes(v.Value, visit)
	case *ast.MemberExpr:
		walkNodes(v.Object, visit)
	case *ast.IndexExpr:
		walkNodes(v.Object, visit)
		walkNodes(v.Index, visit)
	case *ast.CallExpr:
		walkNodes(v.Callee, visit)
		for _, a := range v.Args {
			walkNodes(a, visit)
		}
	case *ast.GenericPostfixExpr:
		walkNodes(v.Object, visit)
	case *ast.ParenExpr:
		walkNodes(v.Value, visit)
	case *ast.VectorLitExpr:
		for _, e := range v.Elems {
			walkNodes(e, visit)
		}
	case *ast.CastExpr:
		walkNodes(v.Value, visit)
	}
}

func findIdents(root ast.Node) []*ast.IdentExpr {
	var out []*ast.IdentExpr
	walkNodes(root, func(n ast.Node) {
		if v, ok := n.(*ast.IdentExpr); ok {
			out = append(out, v)
		}
	})
	return out
}

func findCalls(root ast.Node) []*ast.CallExpr {
	var out []*ast.CallExpr
	walkNodes(root, func(n ast.Node) {
		if v, ok := n.(*ast.CallExpr); ok {
			out = append(out, v)
		}
	})
	return out
}

func findMembers(root ast.Node) []*ast.MemberExpr {
	var out []*ast.MemberExpr
	walkNodes(root, func(n ast.Node) {
		if v, ok := n.(*ast.MemberExpr); ok {
			out = append(out, v)
		}
	})
	return out
}

func findOutVars(root ast.Node) []*ast.OutVarArgExpr {
	var out []*ast.OutVarArgExpr
	walkNodes(root, func(n ast.Node) {
		if v, ok := n.(*ast.OutVarArgExpr); ok {
			out = append(out, v)
		}
	})
	return out
}

func findFors(root ast.Node) []*ast.ForStmt {
	var out []*ast.ForStmt
	walkNodes(root, func(n ast.Node) {
		if v, ok := n.(*ast.ForStmt); ok {
			out = append(out, v)
		}
	})
	return out
}

func findFuncDecls(root ast.Node) []*ast.FuncDecl {
	var out []*ast.FuncDecl
	walkNodes(root, func(n ast.Node) {
		if v, ok := n.(*ast.FuncDecl); ok {
			out = append(out, v)
		}
	})
	return out
}

func findFieldDecls(root ast.Node) []*ast.FieldDecl {
	var out []*ast.FieldDecl
	walkNodes(root, func(n ast.Node) {
		if v, ok := n.(*ast.FieldDecl); ok {
			out = append(out, v)
		}
	})
	return out
}

func scalarIs(h TypeHandle, b dialect.BuiltinType) bool {
	p, ok := h.Payload.(*ScalarTypePayload)
	return ok && p.Carrier == b
}

// TestCheckerValidFixtureClean: the hand-built valid fixture
// must check with zero diagnostics, and every expression node
// the walker visits must carry a resolved entry.
func TestCheckerValidFixtureClean(t *testing.T) {
	reg, project, _ := buildCheckerFixture(t)
	res := CheckProgram(reg, project, PlatformGate{})
	if res.Diags.HasErrors() {
		for _, d := range res.Diags.Items() {
			t.Errorf("unexpected diag %s %s: %s", d.Rule, d.Phase, d.Message)
		}
		t.Fatalf("%d diags on valid fixture", len(res.Diags.Items()))
	}
	for _, f := range project {
		walkNodes(f, func(n ast.Node) {
			switch n.(type) {
			case *ast.File, *ast.GraphDecl, *ast.FieldDecl, *ast.FuncDecl,
				*ast.EventListenerDecl, *ast.BlockStmt, *ast.TupleDecl,
				*ast.ComponentDecl, *ast.EnumDecl:
				return
			}
			if _, ok := res.ByNode[n]; !ok {
				t.Errorf("node %T at %v has no Resolved entry", n, n.Span())
			}
		})
	}
}

// TestCheckerRefKinds pins the resolution outcome per node
// family in the valid fixture: local, self-field, call, enum
// value, tuple field, vector axis, graph field, property.
func TestCheckerRefKinds(t *testing.T) {
	reg, project, main := buildCheckerFixture(t)
	res := CheckProgram(reg, project, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("fixture diags: %v", res.Diags.Items())
	}
	kindOf := func(n ast.Node) RefKind {
		r, ok := res.ByNode[n]
		if !ok {
			t.Fatalf("no entry for %T %v", n, n.Span())
		}
		if !r.HasRef {
			return RefNone
		}
		return r.Ref.Kind
	}
	// Ident "step" (param) and "Score" (self field).
	var sawLocal, sawSelf bool
	for _, id := range findIdents(main) {
		switch id.Name {
		case "step", "total", "fresh":
			if kindOf(id) != RefLocal {
				t.Errorf("ident %q kind = %v, want RefLocal", id.Name, kindOf(id))
			}
			sawLocal = true
		case "Score":
			if kindOf(id) != RefSelfField {
				t.Errorf("ident Score kind = %v, want RefSelfField", kindOf(id))
			}
			sawSelf = true
		}
	}
	if !sawLocal || !sawSelf {
		t.Fatalf("missing ident cases local=%v self=%v", sawLocal, sawSelf)
	}
	// Calls: Bump (own graph), WithOut (out), Other.Ping
	// (qualified), BuiltinAdd (builtin), inc (indirect through
	// a funcpoint-typed local: no target by design, stock
	// probes 2026-12-30).
	var sawOwn, sawOut, sawQualified, sawBuiltin, sawIndirect bool
	for _, c := range findCalls(main) {
		r, ok := res.ByNode[c]
		if !ok || !r.HasRef || r.Ref.Kind != RefCall {
			t.Errorf("call at %v kind = %v ok=%v, want RefCall", c.Span(), r.Ref.Kind, ok)
			continue
		}
		p := r.Ref.Payload.(*CallRefPayload)
		if !p.HasTarget {
			if id, isIdent := c.Callee.(*ast.IdentExpr); isIdent && id.Name == "inc" {
				sawIndirect = true
				continue
			}
			t.Errorf("call at %v has no target", c.Span())
			continue
		}
		switch cal := c.Callee.(type) {
		case *ast.IdentExpr:
			if cal.Name == "Bump" {
				sawOwn = true
			}
			if cal.Name == "WithOut" {
				sawOut = true
			}
			if cal.Name == "BuiltinAdd" {
				sawBuiltin = true
			}
		case *ast.MemberExpr:
			if cal.Name == "Ping" {
				sawQualified = true
			}
		}
	}
	if !sawOwn || !sawOut || !sawQualified || !sawBuiltin || !sawIndirect {
		t.Fatalf("call coverage own=%v out=%v qualified=%v builtin=%v indirect=%v", sawOwn, sawOut, sawQualified, sawBuiltin, sawIndirect)
	}
	// Member families.
	var sawEnum, sawTuple, sawAxis, sawProp, sawGraphField, sawStatic bool
	for _, m := range findMembers(main) {
		r, ok := res.ByNode[m]
		if !ok || !r.HasRef {
			t.Errorf("member %q at %v has no Ref", m.Name, m.Span())
			continue
		}
		switch r.Ref.Kind {
		case RefEnumValue:
			sawEnum = true
		case RefTupleField:
			sawTuple = true
		case RefVectorAxis:
			sawAxis = true
		case RefProperty:
			p := r.Ref.Payload.(*PropertyRefPayload)
			if p.Static {
				sawStatic = true
			} else {
				sawProp = true
			}
		case RefGraphField:
			sawGraphField = true
		}
	}
	if !sawEnum || !sawTuple || !sawAxis || !sawProp || !sawGraphField || !sawStatic {
		t.Fatalf("member coverage enum=%v tuple=%v axis=%v prop=%v graphfield=%v static=%v",
			sawEnum, sawTuple, sawAxis, sawProp, sawGraphField, sawStatic)
	}
	// Out var arg resolves to the winner param type (int).
	for _, o := range findOutVars(main) {
		r, ok := res.ByNode[o]
		if !ok || !r.HasType || !scalarIs(r.Type, dialect.BuiltinInt) {
			t.Errorf("out var %q resolved = %+v ok=%v, want int", o.Name, r, ok)
		}
	}
	// For range/index stmts carry step/index facts; index for first.
	fors := findFors(main)
	if len(fors) != 3 {
		t.Fatalf("fors = %d, want 3 (index loop, range loop, shadowed-init range regression)", len(fors))
	}
	for _, f := range fors {
		r, ok := res.ByNode[f]
		if !ok {
			t.Fatalf("for at %v has no Resolved", f.Span())
		}
		if f.Clause != nil && (!r.HasStepDelta || r.StepDelta != 1) {
			t.Errorf("index for StepDelta = %d has=%v, want 1/true", r.StepDelta, r.HasStepDelta)
		}
	}
}

// TestCheckerInvalidFixtureDiags: the invalid fixture must
// produce diagnostics (never panic, never silent accept) for
// bad assign, jump outside loop, switch, unresolved name —
// and still return a result map.
func TestCheckerInvalidFixtureDiags(t *testing.T) {
	root := filepath.Join(checkerFixtureRoot)
	project := parseFixtureAt(t, root, "invalid/Assets/Bad.fcg")
	reg := Build(project, nil, nil, nil)
	res := CheckProgram(reg, project, PlatformGate{})
	if !res.Diags.HasErrors() {
		t.Fatal("invalid fixture produced no diagnostics")
	}
	seen := map[string]bool{}
	for _, d := range res.Diags.Items() {
		seen[string(d.Rule)] = true
	}
	for _, want := range []string{string(RuleSemaAssignMismatch), string(RuleSemaUnresolvedName), string(RuleSemaJumpOutsideLoop), string(RuleSemaSwitchDefault)} {
		if !seen[want] {
			t.Errorf("missing diag rule %q (seen %v)", want, seen)
		}
	}
}

// TestCheckerEntityRefsV3 pins the user-ruled semantics:
// thisEntity/globalEntity are bare-entity typed singletons
// distinguished only by RefEntityRef.Global; the component
// view comes from the explicit <T> postfix, never from the
// bare reference itself.
func TestCheckerEntityRefs(t *testing.T) {
	reg, project, main := buildCheckerFixture(t)
	res := CheckProgram(reg, project, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("fixture diags: %v", res.Diags.Items())
	}
	var sawThis, sawGlobal bool
	walkNodes(main, func(n ast.Node) {
		er, ok := n.(*ast.EntityRefExpr)
		if !ok {
			return
		}
		r, ok2 := res.ByNode[er]
		if !ok2 || !r.HasRef || r.Ref.Kind != RefEntityRef {
			t.Errorf("entity ref at %v kind = %v, want RefEntityRef", er.Span(), r.Ref.Kind)
			return
		}
		if !r.HasType || !SameType(r.Type, GenericType(dialect.FamilyEntity, nil)) {
			t.Errorf("entity ref type = %+v, want bare entity generic", r.Type)
		}
		p := r.Ref.Payload.(*EntityRefPayload)
		if p.Global {
			sawGlobal = true
		} else {
			sawThis = true
		}
	})
	if !sawThis || !sawGlobal {
		t.Fatalf("entity coverage this=%v global=%v", sawThis, sawGlobal)
	}
}

// TestCheckerDeterministic: two runs over the same inputs give
// identical diagnostic sets and identical resolved kinds/types.
func TestCheckerDeterministic(t *testing.T) {
	reg, project, _ := buildCheckerFixture(t)
	a := CheckProgram(reg, project, PlatformGate{})
	b := CheckProgram(reg, project, PlatformGate{})
	if len(a.Diags.Items()) != len(b.Diags.Items()) || len(a.ByNode) != len(b.ByNode) {
		t.Fatalf("run mismatch: diags %d vs %d, nodes %d vs %d",
			len(a.Diags.Items()), len(b.Diags.Items()), len(a.ByNode), len(b.ByNode))
	}
	for n, ra := range a.ByNode {
		rb, ok := b.ByNode[n]
		if !ok {
			t.Fatalf("node %T missing in second run", n)
		}
		if ra.HasRef != rb.HasRef || ra.HasType != rb.HasType || ra.TempCaptureObject != rb.TempCaptureObject || ra.TempCaptureIndex != rb.TempCaptureIndex {
			t.Errorf("node %T flags differ between runs", n)
		}
		if ra.HasRef && ra.Ref.Kind != rb.Ref.Kind {
			t.Errorf("node %T kind %v vs %v", n, ra.Ref.Kind, rb.Ref.Kind)
		}
		if ra.HasType && rb.HasType && !SameType(ra.Type, rb.Type) {
			t.Errorf("node %T type differs between runs", n)
		}
	}
}

// TestCheckerCorpusSmoke runs the walker over every frozen
// corpus set (including invalid/recovery fixtures): it must
// never panic and must be deterministic across two runs. This
// is a robustness smoke, not a correctness gate — diagnostics
// on invalid inputs are expected and only compared for
// stability.
func TestCheckerCorpusSmoke(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "frontend-lexer-parser")
	sets := map[string][]string{}
	for _, sub := range []string{"corpus", "fixtures"} {
		base := filepath.Join(root, sub)
		err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext != ".fcg" && ext != ".fcc" {
				return nil
			}
			rel, rerr := filepath.Rel(base, p)
			if rerr != nil {
				return rerr
			}
			key := sub + "/" + strings.Split(filepath.ToSlash(rel), "/")[0]
			sets[key] = append(sets[key], p)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(sets) == 0 {
		t.Fatal("no corpus sets found")
	}
	keys := make([]string, 0, len(sets))
	for k := range sets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	total := 0
	for _, key := range keys {
		paths := sets[key]
		sort.Strings(paths)
		var files []*ast.File
		for i, p := range paths {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			rel, _ := filepath.Rel(root, p)
			f := parser.ParseFile(source.File{
				ID:    contract.FileID(i + 1),
				Path:  filepath.ToSlash(rel),
				Bytes: b,
			}, &contract.Bag{})
			if f != nil {
				files = append(files, f)
			}
		}
		reg := Build(files, nil, nil, nil)
		a := CheckProgram(reg, files, PlatformGate{})
		b2 := CheckProgram(reg, files, PlatformGate{})
		if len(a.Diags.Items()) != len(b2.Diags.Items()) || len(a.ByNode) != len(b2.ByNode) {
			t.Errorf("set %s: nondeterministic walker (diags %d/%d nodes %d/%d)",
				key, len(a.Diags.Items()), len(b2.Diags.Items()), len(a.ByNode), len(b2.ByNode))
		}
		total += len(files)
	}
	if total < 100 {
		t.Fatalf("corpus smoke covered %d files, want >=100", total)
	}
}

// TestCheckerSigsRecorded: function signatures and field types
// land in the typed side tables lower will consume.
func TestCheckerSigsRecorded(t *testing.T) {
	reg, project, main := buildCheckerFixture(t)
	res := CheckProgram(reg, project, PlatformGate{})
	funcs := findFuncDecls(main)
	if len(funcs) == 0 {
		t.Fatal("no FuncDecls in Main")
	}
	for _, fn := range funcs {
		sig, ok := res.Sigs[fn]
		if !ok {
			t.Errorf("func %q has no ResolvedSig", fn.Name)
			continue
		}
		if len(sig.Params) != len(fn.Sig.Params) {
			t.Errorf("func %q sig params = %d, want %d", fn.Name, len(sig.Params), len(fn.Sig.Params))
		}
	}
	for _, fd := range findFieldDecls(main) {
		rf, ok := res.Fields[fd]
		if !ok {
			t.Errorf("field %q has no ResolvedField", fd.Name)
			continue
		}
		if !rf.Type.Valid() {
			t.Errorf("field %q type invalid", fd.Name)
		}
	}
}

// TestCheckerOutVarHeaderCommitTiming pins bindAfter
// commit timing (bind/operators.go bindOperator binds the
// right operand with bindAfter([left], right);
// bind/control.go commits header outputs before the body):
// `Try(out var x) && x > 0` resolves x in the right operand
// and in the body, but the producing call itself never sees
// its own output. Consumes OutputBuffer in the checker.
func TestCheckerOutVarHeaderCommitTiming(t *testing.T) {
	src := `graph G {
  func Try(out var v int) bool {
    v = 1
    return true
  }

  func HeadUse() int {
    var total int = 0
    if Try(out var x) && x > 0 {
      total = x
    }
    return total
  }

  func BodyUse() int {
    var total int = 0
    if Try(out var y) {
      total = y
    }
    return total
  }
}
`
	bag := &contract.Bag{}
	f := parser.ParseFile(source.File{ID: 1, Path: "Assets/G.fcg", Bytes: []byte(src)}, bag)
	if f == nil || bag.HasErrors() {
		t.Fatalf("parse: %v", bag.Items())
	}
	reg := Build([]*ast.File{f}, nil, nil, nil)
	res := CheckProgram(reg, []*ast.File{f}, PlatformGate{})
	var unresolved []string
	for _, d := range res.Diags.Items() {
		if d.Rule == RuleSemaUnresolvedName {
			unresolved = append(unresolved, d.Message)
		}
	}
	// Both header right-operand use (x) and body use (y)
	// resolve after the bindAfter commit; nothing is unresolved.
	if len(unresolved) != 0 {
		t.Fatalf("unresolved = %v, want none (bindAfter exposes left outputs to the right operand); all diags=%v", unresolved, res.Diags.Items())
	}
}

// TestAsyncResultRejected pins GRAMMAR §4.7 / stock
// Error_NoReturnInAsyncFunc (lab S017): async funcs must
// not declare a result type; sync funcs still may.
func TestAsyncResultRejected(t *testing.T) {
	src := `
static graph G {
  async func Bad() int {
    return 1
  }
  async func Ok(out var v int) {
    v = 1
  }
  func Fine() int {
    return 1
  }
}
`
	bag := &contract.Bag{}
	f := parser.ParseFile(source.File{ID: 1, Path: "Assets/G.fcg", Bytes: []byte(src)}, bag)
	if f == nil || bag.HasErrors() {
		t.Fatalf("parse: %v", bag.Items())
	}
	reg := Build([]*ast.File{f}, nil, nil, nil)
	res := CheckProgram(reg, []*ast.File{f}, PlatformGate{})
	found := 0
	for _, d := range res.Diags.Items() {
		if strings.Contains(d.Message, "async func must not declare a result type") {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("async-result diags = %d, want 1; all=%v", found, res.Diags.Items())
	}
}
