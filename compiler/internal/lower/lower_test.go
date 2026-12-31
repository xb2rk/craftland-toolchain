package lower_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/lower"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
)

const fixtureRoot = "../../testdata/corpus_v1/sema-checker-walker"

func parseAt(t *testing.T, paths ...string) []*ast.File {
	t.Helper()
	var files []*ast.File
	for i, p := range paths {
		b, err := os.ReadFile(filepath.Join(fixtureRoot, filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{
			ID:    contract.FileID(i + 1),
			Path:  p,
			Bytes: b,
		}, bag)
		if f != nil && strings.HasPrefix(p, "builtin/") {
			f.Path = filepath.Base(p)
		}
		if f == nil || bag.HasErrors() {
			t.Fatalf("fixture %s must parse cleanly (%d diags)", p, len(bag.Items()))
		}
		files = append(files, f)
	}
	return files
}

type pipeline struct {
	files []*ast.File
	reg   *sema.Registry
	res   sema.CheckResult
	al    *alloc.Allocator
	ir    []*ir.File
	bag   *contract.Bag
}

func runPipeline(t *testing.T, mutate func(*sema.CheckResult)) *pipeline {
	t.Helper()
	project := parseAt(t,
		"project/Assets/Types.fcc",
		"project/Assets/Other.fcg",
		"project/Assets/Main.fcg",
	)
	builtin := parseAt(t, "builtin/Lib.fcc")
	reg := sema.Build(project, builtin, nil, nil)
	res := sema.CheckProgram(reg, project, sema.PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("checker diags on valid fixture: %v", res.Diags.Items())
	}
	if mutate != nil {
		mutate(&res)
	}
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	reg.InternDerivedTypes(&res)
	al.FreezeTypes()
	irFiles, bag := lower.LowerProject(project, &res, reg, al, 0)
	return &pipeline{files: project, reg: reg, res: res, al: al, ir: irFiles, bag: bag}
}

// TestEmptyBraceLiteralByTargetType pins type-directed
// lowering of the bare {} literal: the parser speculatively
// parses it as a list, but in a Map-typed field it must
// lower to an (empty) map literal — stock encodes IsMap,
// and an IsList value in a map field surfaces at runtime
// as a nil/incorrect map. In a List-typed field it stays a
// list literal.
func TestEmptyBraceLiteralByTargetType(t *testing.T) {
	src := `static graph Main {
  _M Map<string, int> = {}
  _L List<int> = {}
}
`
	bag := &contract.Bag{}
	project := []*ast.File{parser.ParseFile(source.File{
		ID: contract.FileID(1), Path: "Assets/Main.fcg", Bytes: []byte(src),
	}, bag)}
	if bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	builtin := parseAt(t, "builtin/Lib.fcc")
	reg := sema.Build(project, builtin, nil, nil)
	res := sema.CheckProgram(reg, project, sema.PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("checker diags: %v", res.Diags.Items())
	}
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	reg.InternDerivedTypes(&res)
	al.FreezeTypes()
	irFiles, lbag := lower.LowerProject(project, &res, reg, al, 0)
	if lbag.HasErrors() {
		t.Fatalf("lower diags: %v", lbag.Items())
	}
	var g *ir.Graph
	for _, f := range irFiles {
		if f.Graph != nil && f.Graph.Name == "Main" {
			g = f.Graph
		}
	}
	if g == nil {
		t.Fatal("Main graph not lowered")
	}
	for _, fld := range g.Fields {
		if fld.Init == nil {
			continue
		}
		switch fld.Name {
		case "_M":
			if _, ok := fld.Init.Payload.(*ir.MapPayload); !ok {
				t.Errorf("_M init payload = %T, want MapPayload (bare {} in Map field)", fld.Init.Payload)
			}
		case "_L":
			if _, ok := fld.Init.Payload.(*ir.ListPayload); !ok {
				t.Errorf("_L init payload = %T, want ListPayload (bare {} in List field)", fld.Init.Payload)
			}
		}
	}
}

// TestOutVarArgNameSpanAnchor: call-site out-var args keep
// the name-token span as their operand/declpos anchor
// (stock wire sample: ReadIntWithRetry/SetMaterialProperty
// out-var args sit on the name, unlike declaration out
// params which sit on the out keyword — see emit test).
func TestOutVarArgNameSpanAnchor(t *testing.T) {
	src := "static graph Main {\n" +
		"  func G(out var v int) { v = 1 }\n" +
		"  func F() {\n" +
		"    G(out var total)\n" +
		"  }\n" +
		"}\n"
	bag := &contract.Bag{}
	project := []*ast.File{parser.ParseFile(source.File{
		ID: contract.FileID(1), Path: "Assets/Main.fcg", Bytes: []byte(src),
	}, bag)}
	if bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	builtin := parseAt(t, "builtin/Lib.fcc")
	reg := sema.Build(project, builtin, nil, nil)
	res := sema.CheckProgram(reg, project, sema.PlatformGate{})
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	reg.InternDerivedTypes(&res)
	al.FreezeTypes()
	irFiles, lbag := lower.LowerProject(project, &res, reg, al, 0)
	if lbag.HasErrors() {
		t.Fatalf("lower diags: %v", lbag.Items())
	}
	found := false
	var walk func(e *ir.Expr)
	walk = func(e *ir.Expr) {
		if e == nil {
			return
		}
		if _, isOutVar := e.Payload.(*ir.OutVarPayload); isOutVar {
			p := e.Payload.(*ir.OutVarPayload)
			found = true
			// Line 4: "    G(out var total)" —
			// 'out' starts at rune column 7, name at 15.
			if p.NameSpan.StartCol != 15 {
				t.Errorf("NameSpan col = %d, want 15 (name token)", p.NameSpan.StartCol)
			}
		}
		if cp, ok := e.Payload.(*ir.CallPayload); ok && cp != nil {
			walk(cp.Callee)
			for _, a := range cp.Args {
				walk(a)
			}
		}
	}
	for _, f := range irFiles {
		if f.Graph == nil {
			continue
		}
		for _, fn := range f.Graph.Funcs {
			var walkBlock func(b *ir.Block)
			walkBlock = func(b *ir.Block) {
				if b == nil {
					return
				}
				for _, s := range b.Stmts {
					if s.Payload == nil {
						continue
					}
					if cp, ok := s.Payload.(*ir.CallStmtPayload); ok {
						walk(cp.Call)
					}
				}
			}
			walkBlock(fn.Body)
		}
	}
	if !found {
		t.Fatal("no out-var arg lowered")
	}
}

func mainGraph(t *testing.T, p *pipeline) *ir.Graph {
	t.Helper()
	for _, f := range p.ir {
		if f.Graph != nil && f.Graph.Name == "Main" {
			return f.Graph
		}
	}
	t.Fatal("Main graph not lowered")
	return nil
}

func findFunc(t *testing.T, g *ir.Graph, name string) *ir.Func {
	t.Helper()
	for i := range g.Funcs {
		if g.Funcs[i].Name == name {
			return &g.Funcs[i]
		}
	}
	t.Fatalf("func %q not found", name)
	return nil
}

func varDeclSlots(b *ir.Block) map[string]int {
	out := map[string]int{}
	var walk func(s *ir.Stmt)
	walk = func(s *ir.Stmt) {
		if s == nil {
			return
		}
		switch p := s.Payload.(type) {
		case *ir.VarDeclPayload:
			out[p.Name] = p.Slot
		case *ir.BlockPayload:
			if p.Block != nil {
				for _, c := range p.Block.Stmts {
					walk(c)
				}
			}
		case *ir.IfPayload:
			if p.Then != nil {
				for _, c := range p.Then.Stmts {
					walk(c)
				}
			}
			walk(p.Else)
		case *ir.WhilePayload:
			if p.Body != nil {
				for _, c := range p.Body.Stmts {
					walk(c)
				}
			}
		case *ir.ForPayload:
			if p.Body != nil {
				for _, c := range p.Body.Stmts {
					walk(c)
				}
			}
		}
	}
	if b != nil {
		for _, s := range b.Stmts {
			walk(s)
		}
	}
	return out
}

func findFors(b *ir.Block) []*ir.ForPayload {
	var out []*ir.ForPayload
	var walk func(s *ir.Stmt)
	walk = func(s *ir.Stmt) {
		if s == nil {
			return
		}
		switch p := s.Payload.(type) {
		case *ir.ForPayload:
			out = append(out, p)
			if p.Body != nil {
				for _, c := range p.Body.Stmts {
					walk(c)
				}
			}
		case *ir.BlockPayload:
			if p.Block != nil {
				for _, c := range p.Block.Stmts {
					walk(c)
				}
			}
		}
	}
	if b != nil {
		for _, s := range b.Stmts {
			walk(s)
		}
	}
	return out
}

// TestLowerValidFixtureSlots pins the slot numbering contract
// on the valid fixture: params 0..2, out-var declared during
// its call's arg lowering before the enclosing var-decl, and
// slot recycling across sibling loop scopes.
func TestLowerValidFixtureSlots(t *testing.T) {
	p := runPipeline(t, nil)
	if p.bag.HasErrors() {
		t.Fatalf("lower diags: %v", p.bag.Items())
	}
	run := findFunc(t, mainGraph(t, p), "Run")
	for i, prm := range run.Params {
		if prm.Slot != i {
			t.Errorf("param %d (%q) slot = %d, want %d", i, prm.Name, prm.Slot, i)
		}
	}
	slots := varDeclSlots(run.Body)
	if slots["total"] != 3 {
		t.Errorf("total slot = %d, want 3 (params 0-2, body scope starts at 3)", slots["total"])
	}
	// fresh is an out-var argument inside r's initializer call:
	// its slot is declared during that call's arg lowering,
	// before r itself is declared.
	freshSlot := -1
	var findOut func(e *ir.Expr)
	findOut = func(e *ir.Expr) {
		if e == nil {
			return
		}
		switch pl := e.Payload.(type) {
		case *ir.OutVarPayload:
			if pl.Name == "fresh" {
				freshSlot = pl.Slot
			}
		case *ir.CallPayload:
			findOut(pl.Callee)
			for _, a := range pl.Args {
				findOut(a)
			}
		}
	}
	var findInStmt func(s *ir.Stmt)
	findInStmt = func(s *ir.Stmt) {
		if vd, ok := s.Payload.(*ir.VarDeclPayload); ok && vd.Name == "r" {
			findOut(vd.Init)
		}
	}
	if run.Body != nil {
		for _, s := range run.Body.Stmts {
			findInStmt(s)
		}
	}
	if freshSlot != 4 {
		t.Errorf("fresh (out var) slot = %d, want 4", freshSlot)
	}
	if slots["r"] != 5 {
		t.Errorf("r slot = %d, want 5 (declared after its init's out-var)", slots["r"])
	}
	fors := findFors(run.Body)
	if len(fors) != 2 {
		t.Fatalf("fors = %d, want 2", len(fors))
	}
	iterSlot := fors[0].Clause.IterSlot
	if fors[1].Range.KeySlot != iterSlot {
		t.Errorf("range key slot = %d, want recycled iterator slot %d", fors[1].Range.KeySlot, iterSlot)
	}
	if fors[1].Range.ValueSlot != iterSlot+1 {
		t.Errorf("range value slot = %d, want %d", fors[1].Range.ValueSlot, iterSlot+1)
	}
	// Synthesized step: 2-arg for i = 1, 3 lowers Step literal 1.
	step := fors[0].Clause.Step
	if step == nil {
		t.Fatal("index-for step not synthesized")
	}
	lp, isLit := step.Payload.(*ir.LiteralPayload)
	n, nOK := int64(0), false
	if isLit {
		n, nOK = lp.Value.Int64()
	}
	if !isLit || lp.Value.Kind != dialect.LitInt || lp.Text != "1" || !nOK || n != 1 {
		t.Errorf("synthesized step = %+v, want LitInt 1", step.Payload)
	}
}

// TestLowerDefaultsPadding: a call omitting a defaulted
// parameter lowers with the default padded (stock callers
// carry the full parameter list).
func TestLowerDefaultsPadding(t *testing.T) {
	p := runPipeline(t, nil)
	if p.bag.HasErrors() {
		t.Fatalf("lower diags: %v", p.bag.Items())
	}
	run := findFunc(t, mainGraph(t, p), "Run")
	var found *ir.CallPayload
	var walkE func(e *ir.Expr)
	walkE = func(e *ir.Expr) {
		if e == nil {
			return
		}
		switch pl := e.Payload.(type) {
		case *ir.CallPayload:
			if id, ok := pl.Callee.Payload.(*ir.IdentPayload); ok && id.Name == "Answer" {
				found = pl
			}
			if id, ok := pl.Callee.Payload.(*ir.MemberPayload); ok && id.Name == "Answer" {
				found = pl
			}
			walkE(pl.Callee)
			for _, a := range pl.Args {
				walkE(a)
			}
		case *ir.BinaryPayload:
			walkE(pl.Left)
			walkE(pl.Right)
		case *ir.MemberPayload:
			walkE(pl.Object)
		}
	}
	var walkS func(s *ir.Stmt)
	walkS = func(s *ir.Stmt) {
		if s == nil {
			return
		}
		switch pl := s.Payload.(type) {
		case *ir.VarDeclPayload:
			walkE(pl.Init)
		case *ir.ReturnPayload:
			walkE(pl.Value)
		case *ir.BlockPayload:
			for _, c := range pl.Block.Stmts {
				walkS(c)
			}
		case *ir.ForPayload:
			if pl.Body != nil {
				for _, c := range pl.Body.Stmts {
					walkS(c)
				}
			}
		}
	}
	if run.Body != nil {
		for _, s := range run.Body.Stmts {
			walkS(s)
		}
	}
	if found == nil {
		t.Fatal("Answer call not found in lowered Run")
	}
	if len(found.Args) != 2 {
		t.Fatalf("Answer call args = %d, want 2 (default padded)", len(found.Args))
	}
	if lp, ok := found.Args[1].Payload.(*ir.LiteralPayload); !ok || lp.Text != "2" {
		t.Errorf("padded arg = %+v, want literal 2", found.Args[1].Payload)
	}
}

// TestLowerHeaderKinds: every header decl kind in Types.fcc
// lowers with its sealed payload and (for project symbols) an
// allocated numeric ID.
func TestLowerHeaderKinds(t *testing.T) {
	p := runPipeline(t, nil)
	if p.bag.HasErrors() {
		t.Fatalf("lower diags: %v", p.bag.Items())
	}
	var typesFile *ir.File
	for _, f := range p.ir {
		if filepath.ToSlash(f.Path) == "project/Assets/Types.fcc" {
			typesFile = f
		}
	}
	if typesFile == nil {
		t.Fatal("Types.fcc not lowered")
	}
	byKind := map[ir.HeaderKind]ir.HeaderDecl{}
	for _, h := range typesFile.Headers {
		if _, exists := byKind[h.Kind]; !exists {
			byKind[h.Kind] = h
		}
	}
	// Tick is the first event header in the file; the map
	// keeps first-per-kind (Pulse header follows it).
	// No HeaderDefine row: plain project defines are
	// unregistered shadows (stock semantics) and the
	// checker aborts before lowering; the HeaderDefine
	// payload shape stays pinned in ir tests.
	for _, tc := range []struct {
		kind ir.HeaderKind
		name string
	}{
		{ir.HeaderFuncPoint, "ScoreFunc"},
		{ir.HeaderEvent, "Tick"},
		{ir.HeaderDeclareGraph, "Api"},
	} {
		h, ok := byKind[tc.kind]
		if !ok || h.Name != tc.name {
			t.Errorf("header %v %q missing (have %v)", tc.kind, tc.name, byKind)
			continue
		}
		// Graphs allocate no numeric ID at the symbol phase
		// (registration strings belong to assembly, Task 5);
		// every other header kind must carry its allocated ID.
		if tc.kind == ir.HeaderDeclareGraph {
			if h.HasSymbol {
				t.Errorf("declare graph SymbolID = %d, want none (Task 5 owns registration)", h.SymbolID)
			}
			continue
		}
		if !h.HasSymbol || h.SymbolID == 0 {
			t.Errorf("header %q SymbolID = %d has=%v, want allocated", tc.name, h.SymbolID, h.HasSymbol)
		}
	}
	// Alias headers: ScoreText (leaf) and WideScore (union).
	var sawWide bool
	for _, h := range typesFile.Headers {
		if h.Kind != ir.HeaderAlias {
			continue
		}
		pl := h.Payload.(*ir.AliasHeaderPayload)
		if h.Name == "WideScore" {
			sawWide = true
			ap, ok := pl.Type.Payload.(*ir.AliasPayload)
			if !ok || len(ap.Alternatives) != 2 {
				t.Errorf("WideScore type = %+v, want alias of 2", pl.Type)
			}
		}
	}
	if !sawWide {
		t.Error("WideScore alias header missing")
	}
	// Declare graph carries fields + funcs.
	api := byKind[ir.HeaderDeclareGraph]
	if dg, ok := api.Payload.(*ir.DeclareGraphHeaderPayload); !ok || len(dg.Graph.Fields) != 1 || len(dg.Graph.Funcs) != 1 {
		t.Errorf("Api declare payload = %+v", api.Payload)
	}
	// FuncPoint payload is a func type ref.
	fp := byKind[ir.HeaderFuncPoint]
	if _, ok := fp.Payload.(*ir.FuncPointHeaderPayload); !ok {
		t.Errorf("ScoreFunc payload = %T", fp.Payload)
	}
	// Component bases from [combine Counter] and the readonly
	// field flag land on the payload.
	view := byKind[ir.HeaderComponent]
	if view.Name != "View" {
		t.Fatalf("component header = %q", view.Name)
	}
	vp := view.Payload.(*ir.ComponentHeaderPayload)
	baseName, baseOK := "", false
	if len(vp.Bases) == 1 {
		_, baseName, baseOK = vp.Bases[0].Named()
	}
	if len(vp.Bases) != 1 || !baseOK || baseName != "Counter" {
		t.Errorf("View bases = %+v, want [Counter]", vp.Bases)
	}
	var sawReadonly bool
	for _, f := range vp.Fields {
		if f.Name == "Serial" && f.ReadOnly {
			sawReadonly = true
		}
		if f.Name == "Title" && f.ReadOnly {
			t.Error("Title must not be readonly")
		}
	}
	if !sawReadonly {
		t.Error("Serial readonly flag missing")
	}
}

// TestLowerAnonCaptureSlot: an anonymous function frame starts
// numbering at the enclosing frame's next slot. Stock rejects enclosing-local
// capture inside anon bodies (probe 2026-12-30), so the
// fixture body uses only its own param.
func TestLowerAnonCaptureSlot(t *testing.T) {
	p := runPipeline(t, nil)
	if p.bag.HasErrors() {
		t.Fatalf("lower diags: %v", p.bag.Items())
	}
	fn := findFunc(t, mainGraph(t, p), "WithAnon")
	if fn.Body == nil || len(fn.Body.Stmts) == 0 {
		t.Fatal("WithAnon body missing")
	}
	vd, ok := fn.Body.Stmts[0].Payload.(*ir.VarDeclPayload)
	if !ok || vd.Init == nil {
		t.Fatalf("first stmt = %+v", fn.Body.Stmts[0].Payload)
	}
	ap, ok := vd.Init.Payload.(*ir.AnonFuncPayload)
	if !ok {
		t.Fatalf("inc init = %T, want anon func", vd.Init.Payload)
	}
	anon := ap.Func
	// Stock wire (probes 2026-12-30): the anon param starts
	// AFTER the enclosing local (inc) is allocated — the
	// pending declaration counts into the child base.
	if len(anon.Params) != 1 || anon.Params[0].Slot != 2 {
		t.Fatalf("anon params = %+v, want step at slot 2 (enclosing next + pending decl)", anon.Params)
	}
	// Body: return step * 2; step reads its own slot 2.
	if anon.Body == nil || len(anon.Body.Stmts) == 0 {
		t.Fatal("anon body missing")
	}
	ret, ok := anon.Body.Stmts[0].Payload.(*ir.ReturnPayload)
	if !ok || ret.Value == nil {
		t.Fatalf("anon return = %+v", anon.Body.Stmts[0].Payload)
	}
	bin, ok := ret.Value.Payload.(*ir.BinaryPayload)
	if !ok {
		t.Fatalf("anon return expr = %T", ret.Value.Payload)
	}
	stepID, ok := bin.Left.Payload.(*ir.IdentPayload)
	if !ok || stepID.Name != "step" || stepID.LocalSlot != 2 {
		t.Errorf("step operand = %+v, want LocalSlot 2", bin.Left.Payload)
	}
}

// TestLowerSwitchShape: switch lowers structurally with a
// capture slot for the subject; bodies lower in child scopes
// without disturbing the lower Bag beyond checker failures
// the session owns (the invalid fixture's default-first
// switch is diagnosed in sema, lowered structurally here).
func TestLowerSwitchShape(t *testing.T) {
	project := parseAt(t, "invalid/Assets/Bad.fcg")
	reg := sema.Build(project, nil, nil, nil)
	res := sema.CheckProgram(reg, project, sema.PlatformGate{})
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	reg.InternDerivedTypes(&res)
	al.FreezeTypes()
	irFiles, _ := lower.LowerProject(project, &res, reg, al, 0)
	if len(irFiles) != 1 || irFiles[0].Graph == nil || len(irFiles[0].Graph.Funcs) != 1 {
		t.Fatalf("ir files = %+v", irFiles)
	}
	fn := irFiles[0].Graph.Funcs[0]
	var sawSwitch bool
	var walk func(s *ir.Stmt)
	walk = func(s *ir.Stmt) {
		if s == nil {
			return
		}
		switch pl := s.Payload.(type) {
		case *ir.SwitchPayload:
			sawSwitch = true
			if pl.Subject == nil || pl.SubjectSlot < 0 || len(pl.Clauses) != 2 ||
				!pl.Clauses[0].IsDefault || pl.Clauses[1].IsDefault || pl.Clauses[1].Value == nil {
				t.Errorf("switch payload = %+v", pl)
			}
		case *ir.BlockPayload:
			for _, c := range pl.Block.Stmts {
				walk(c)
			}
		}
	}
	for _, s := range fn.Body.Stmts {
		walk(s)
	}
	if !sawSwitch {
		t.Error("no StmtSwitch lowered")
	}
}

// TestLowerFailClosed: deleting a verdict (or inventing a Ref
// on a structural node) must produce lower diagnostics, never
// a silent IR node.
func TestLowerFailClosed(t *testing.T) {
	// Missing entry for a call node.
	p := runPipeline(t, func(res *sema.CheckResult) {
		for n, rv := range res.ByNode {
			if _, isCall := n.(*ast.CallExpr); isCall && rv.HasRef {
				delete(res.ByNode, n)
				return
			}
		}
	})
	if !hasRule(p.bag, lower.RuleLowerMissingEntry) {
		t.Errorf("missing call entry: bag = %v, want %s", p.bag.Items(), lower.RuleLowerMissingEntry)
	}
	// Ref invented on a literal (structural node).
	p2 := runPipeline(t, func(res *sema.CheckResult) {
		for n, rv := range res.ByNode {
			if lit, isLit := n.(*ast.LiteralExpr); isLit && lit.Kind == ast.LitInt && rv.HasType {
				rv.Ref = sema.NewLocalRef(contract.Span{})
				rv.HasRef = true
				res.ByNode[n] = rv
				return
			}
		}
	})
	if !hasRule(p2.bag, lower.RuleLowerUnexpectedRef) {
		t.Errorf("ref on literal: bag = %v, want %s", p2.bag.Items(), lower.RuleLowerUnexpectedRef)
	}
}

func hasRule(bag *contract.Bag, rule contract.RuleID) bool {
	for _, d := range bag.Items() {
		if d.Rule == rule {
			return true
		}
	}
	return false
}

// TestLowerDerivedAndHeaders: List<int> param carries the
// interned derived ID; header decls lower with payloads.
func TestLowerDerivedAndHeaders(t *testing.T) {
	p := runPipeline(t, nil)
	if p.bag.HasErrors() {
		t.Fatalf("lower diags: %v", p.bag.Items())
	}
	run := findFunc(t, mainGraph(t, p), "Run")
	nums := run.Params[1]
	if nums.Name != "nums" {
		t.Fatalf("nums type = %+v", nums.Type)
	}
	if _, isGeneric := nums.Type.Payload.(*ir.GenericPayload); !isGeneric {
		t.Fatalf("nums type = %+v", nums.Type)
	}
	if !nums.Type.IDs.HasDeclared || nums.Type.IDs.Declared == 0 {
		t.Fatalf("nums derived Declared = %d has=%v, want interned", nums.Type.IDs.Declared, nums.Type.IDs.HasDeclared)
	}
	var typesFile *ir.File
	for _, f := range p.ir {
		if filepath.ToSlash(f.Path) == "project/Assets/Types.fcc" {
			typesFile = f
		}
	}
	if typesFile == nil {
		t.Fatal("Types.fcc not lowered")
	}
	var sawTuple, sawEnum bool
	for _, h := range typesFile.Headers {
		if h.Kind == ir.HeaderTuple && h.Name == "Pair" {
			sawTuple = true
			pl := h.Payload.(*ir.TupleHeaderPayload)
			if len(pl.Fields) != 2 || pl.Fields[0].Type == nil || pl.Fields[0].Type.Carrier != dialect.BuiltinInt {
				t.Errorf("Pair fields = %+v", pl.Fields)
			}
		}
		if h.Kind == ir.HeaderEnum && h.Name == "Mood" {
			sawEnum = true
			pl := h.Payload.(*ir.EnumHeaderPayload)
			if len(pl.Members) != 2 || pl.Members[0].Value == nil {
				t.Errorf("Mood members = %+v", pl.Members)
			}
		}
	}
	if !sawTuple || !sawEnum {
		t.Fatalf("headers tuple=%v enum=%v", sawTuple, sawEnum)
	}
}

// TestLowerEntityRefs pins entity-ref semantics in IR: both entity
// refs carry RefEntityRef with only Global differing, type is
// the bare entity generic, and <View> postfix retargets.
func TestLowerEntityRefs(t *testing.T) {
	p := runPipeline(t, nil)
	if p.bag.HasErrors() {
		t.Fatalf("lower diags: %v", p.bag.Items())
	}
	fn := findFunc(t, mainGraph(t, p), "EntityRefs")
	if fn.Body == nil || len(fn.Body.Stmts) < 2 {
		t.Fatalf("EntityRefs body = %+v", fn.Body)
	}
	globals := map[bool]bool{}
	for _, s := range fn.Body.Stmts[:2] {
		vd, ok := s.Payload.(*ir.VarDeclPayload)
		if !ok || vd.Init == nil {
			continue
		}
		mem, ok := vd.Init.Payload.(*ir.MemberPayload)
		if !ok {
			t.Fatalf("init kind %T, want member", vd.Init.Payload)
		}
		gp, ok := mem.Object.Payload.(*ir.GenericPostfixPayload)
		if !ok {
			t.Fatalf("member object %T, want generic postfix", mem.Object.Payload)
		}
		if len(gp.Args) != 1 {
			t.Fatalf("postfix = %+v", gp)
		}
		ent := gp.Object
		if _, isEntity := ent.Payload.(*ir.EntityRefPayload); !isEntity || !ent.Ref.Validate() || ent.Ref.Kind != sema.RefEntityRef {
			t.Fatalf("entity expr = %+v refkind=%v", ent, ent.Ref.Kind)
		}
		payload := ent.Ref.Payload.(*sema.EntityRefPayload)
		globals[payload.Global] = true
		if _, isGeneric := ent.Type.Payload.(*ir.GenericPayload); !isGeneric {
			t.Errorf("entity type payload = %T, want generic entity", ent.Type.Payload)
		}
	}
	if !globals[true] || !globals[false] {
		t.Fatalf("entity globals coverage = %v", globals)
	}
}
