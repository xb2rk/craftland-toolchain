package lower_test

import (
	"testing"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/lower"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/toolchain"
)

const testMirror = `{
  "FileSpaces": [
    {"Path": "StdLibrary.fcc", "Symbol": {
      "Components": [
        {"ID": 0, "Name": "object", "Props": null},
        {"ID": 2, "Name": "bool", "Props": null},
        {"ID": 3, "Name": "int", "Props": null},
        {"ID": 4, "Name": "float", "Props": null},
        {"ID": 5, "Name": "string", "Props": null},
        {"ID": 358, "Name": "EventID", "Props": null}
      ],
      "APIs": [{"Name": "NativePrint", "ID": 700}]
    }}
  ]
}`

const lowerLib = "enum E {\n  A = 1\n}\ntuple Point {\n  x int\n  y int\n}\nfunc TryGet(out var v int) bool\nfunc TakesInt(x int) int\n"

func lowerProject(t *testing.T, src string) []*ir.File {
	t.Helper()
	m, err := toolchain.ParseMirror([]byte(testMirror))
	if err != nil {
		t.Fatal(err)
	}
	libFiles := []source.File{
		{ID: 1, Path: "libs/Game.fcc", Digest: contract.SumSHA256([]byte(lowerLib)), Bytes: []byte(lowerLib)},
		{ID: 2, Path: "libs/StdLibrary.fcc", Digest: contract.SumSHA256([]byte("func NativePrint(s string)\n")), Bytes: []byte("func NativePrint(s string)\n")},
	}
	gen := toolchain.NewGenerationFromInputs("test", nil, m, libFiles)
	files := []source.File{{ID: 1, Path: "main.fcg", Digest: contract.SumSHA256([]byte(src)), Bytes: []byte(src)}}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema diags: %+v", res.Diagnostics)
	}
	out, diags := lower.LowerProject(res)
	if len(diags) != 0 {
		t.Fatalf("lower diags: %+v", diags)
	}
	if len(out) != 1 || out[0].Graph == nil {
		t.Fatalf("lowered=%+v", out)
	}
	return out
}

func walkStmts(b *ir.Block, fn func(*ir.Stmt)) {
	if b == nil {
		return
	}
	for _, s := range b.Stmts {
		fn(s)
		walkStmt(s, fn)
	}
}

func walkStmt(s *ir.Stmt, fn func(*ir.Stmt)) {
	switch p := s.Payload.(type) {
	case *ir.BlockPayload:
		walkStmts(p.Block, fn)
	case *ir.IfPayload:
		walkStmts(p.Then, fn)
		if p.Else != nil {
			fn(p.Else)
			walkStmt(p.Else, fn)
		}
	case *ir.WhilePayload:
		walkStmts(p.Body, fn)
	case *ir.ForPayload:
		walkStmts(p.Body, fn)
	case *ir.SwitchPayload:
		for _, c := range p.Clauses {
			walkStmts(c.Body, fn)
		}
	}
}

func walkExprs(e *ir.Expr, fn func(*ir.Expr)) {
	if e == nil {
		return
	}
	fn(e)
	switch p := e.Payload.(type) {
	case *ir.MemberPayload:
		walkExprs(p.Object, fn)
	case *ir.CallPayload:
		walkExprs(p.Callee, fn)
		for _, a := range p.Args {
			walkExprs(a, fn)
		}
	case *ir.UnaryPayload:
		walkExprs(p.Value, fn)
	case *ir.BinaryPayload:
		walkExprs(p.Left, fn)
		walkExprs(p.Right, fn)
	case *ir.CastPayload:
		walkExprs(p.Value, fn)
	case *ir.GenericPostfixPayload:
		walkExprs(p.Object, fn)
	case *ir.IndexPayload:
		walkExprs(p.Object, fn)
		walkExprs(p.Index, fn)
	case *ir.ListPayload:
		for _, el := range p.Elems {
			walkExprs(el, fn)
		}
	case *ir.MapPayload:
		for _, it := range p.Items {
			walkExprs(it.Key, fn)
			walkExprs(it.Value, fn)
		}
	case *ir.TuplePayload:
		for _, f := range p.Fields {
			walkExprs(f.Value, fn)
		}
	case *ir.VectorPayload:
		for _, el := range p.Elems {
			walkExprs(el, fn)
		}
	case *ir.LocStringPayload:
		walkExprs(p.Text, fn)
		walkExprs(p.Args, fn)
	case *ir.AnonFuncPayload:
		walkStmts(p.Func.Body, func(s *ir.Stmt) {})
	}
}

func TestLowerSlotsAndRefsCopied(t *testing.T) {
	src := "import \"Game.fcc\" as Game\ngraph Main {\n  n int = 1\n  func F(x int) int {\n    var y int = x + n\n    var ok bool = Game.TryGet(out var v)\n    return Game.TakesInt(y + v)\n  }\n}\n"
	files := lowerProject(t, src)
	g := files[0].Graph
	if len(g.Fields) != 1 || g.Fields[0].Name != "n" {
		t.Fatalf("fields=%+v", g.Fields)
	}
	if len(g.Funcs) != 1 {
		t.Fatalf("funcs=%d", len(g.Funcs))
	}
	fn := g.Funcs[0]
	if len(fn.Params) != 1 || fn.Params[0].Slot != 0 {
		t.Fatalf("params=%+v want x slot 0", fn.Params)
	}
	varSlots := map[string]int{}
	identSlots := map[string]int{}
	sawSelfField, sawCall := false, false
	walkStmts(fn.Body, func(s *ir.Stmt) {
		if p, ok := s.Payload.(*ir.VarDeclPayload); ok {
			varSlots[p.Name] = p.Slot
		}
	})
	// Walk every expr under the body via statements' payloads is
	// covered by a dedicated recursive walk below.
	walkStmts(fn.Body, func(s *ir.Stmt) {
		switch p := s.Payload.(type) {
		case *ir.ReturnPayload:
			walkExprs(p.Value, func(e *ir.Expr) {
				if ip, ok := e.Payload.(*ir.IdentPayload); ok {
					identSlots[ip.Name] = ip.LocalSlot
				}
				if e.Kind == ir.ExprCall && e.HasRef {
					sawCall = true
				}
			})
		case *ir.VarDeclPayload:
			walkExprs(p.Init, func(e *ir.Expr) {
				if ip, ok := e.Payload.(*ir.IdentPayload); ok {
					identSlots[ip.Name] = ip.LocalSlot
					if e.HasRef && e.Ref.Kind == sema.RefSelfField && ip.Name == "n" {
						sawSelfField = true
					}
				}
				if op, ok := e.Payload.(*ir.OutVarPayload); ok {
					varSlots["out:"+op.Name] = op.Slot
				}
			})
		}
	})
	if varSlots["y"] != 1 || varSlots["ok"] != 3 {
		t.Fatalf("var slots=%v want y=1 ok=3 (out-var v commits during init, before ok)", varSlots)
	}
	if varSlots["out:v"] != 2 {
		t.Fatalf("out var slot=%v want 2", varSlots)
	}
	if identSlots["x"] != 0 || identSlots["y"] != 1 || identSlots["v"] != 2 {
		t.Fatalf("ident slots=%v", identSlots)
	}
	if !sawSelfField {
		t.Fatal("self-field ref for n not copied to IR")
	}
	if !sawCall {
		t.Fatal("call ref not copied to IR")
	}
}

func TestLowerSlotRecyclingAndPlatform(t *testing.T) {
	src := "[platform_client]\ngraph Main {\n  func F() int {\n    var a int = 1\n    if true {\n      var b int = 2\n      a = b\n    }\n    if true {\n      var c int = 3\n      a = c\n    }\n    return a\n  }\n}\n"
	files := lowerProject(t, src)
	if !files[0].Graph.PlatformClient {
		t.Fatal("platform_client decorator not recorded")
	}
	slots := []int{}
	walkStmts(files[0].Graph.Funcs[0].Body, func(s *ir.Stmt) {
		if p, ok := s.Payload.(*ir.VarDeclPayload); ok {
			slots = append(slots, p.Slot)
		}
	})
	if len(slots) != 3 || slots[0] != 0 || slots[1] != 1 || slots[2] != 1 {
		t.Fatalf("slots=%v want [0 1 1] (sibling blocks recycle)", slots)
	}
	plain := lowerProject(t, "graph Main {\n}\n")
	if plain[0].Graph.PlatformClient {
		t.Fatal("platform_client must default false (server flags)")
	}
}

func TestLowerControlFlowKinds(t *testing.T) {
	src := "import \"Game.fcc\" as Game\ngraph Main {\n  func F(n int) int {\n    var total int = 0\n    for i = 0, n, 1 {\n      total += i\n    }\n    var k int = 0\n    while k < 2 {\n      k++\n      if k == 1 {\n        continue\n      }\n      break\n    }\n    switch total {\n      case 0:\n        return -1\n      default:\n      return total\n    }\n  }\n}\n"
	files := lowerProject(t, src)
	kinds := map[ir.StmtKind]bool{}
	walkStmts(files[0].Graph.Funcs[0].Body, func(s *ir.Stmt) { kinds[s.Kind] = true })
	for _, want := range []ir.StmtKind{ir.StmtFor, ir.StmtWhile, ir.StmtIf, ir.StmtSwitch, ir.StmtBreak, ir.StmtContinue, ir.StmtAssign, ir.StmtSelfModify, ir.StmtReturn} {
		if !kinds[want] {
			t.Fatalf("missing stmt kind %v in %v", want, kinds)
		}
	}
}

func TestLowerExprForms(t *testing.T) {
	src := "import \"Game.fcc\" as Game\ngraph Main {\n  func F(n int) float {\n    var v = Vector3{1, 2, 3}\n    var xs List<int> = List<int>{1, 2}\n    var p Game.Point = Game.Point{x = 1, y = 2}\n    var m Map<string, int> = Map<string, int>{\"a\": 1}\n    var g float = n as float\n    var t = typeof(int)\n    var e int = Game.E.A\n    var a int = xs[0] + p.y + m[\"a\"] + e\n    return v.Z + g + a as float\n  }\n}\n"
	_ = ast.OpAdd
	files := lowerProject(t, src)
	kinds := map[ir.ExprKind]bool{}
	var walkAll func(e *ir.Expr)
	walkAll = func(e *ir.Expr) {
		if e == nil {
			return
		}
		kinds[e.Kind] = true
		children := []*ir.Expr{}
		switch p := e.Payload.(type) {
		case *ir.MemberPayload:
			children = append(children, p.Object)
		case *ir.CallPayload:
			children = append(children, p.Callee)
			children = append(children, p.Args...)
		case *ir.UnaryPayload:
			children = append(children, p.Value)
		case *ir.BinaryPayload:
			children = append(children, p.Left, p.Right)
		case *ir.CastPayload:
			children = append(children, p.Value)
		case *ir.IndexPayload:
			children = append(children, p.Object, p.Index)
		case *ir.ListPayload:
			children = append(children, p.Elems...)
		case *ir.MapPayload:
			for _, it := range p.Items {
				children = append(children, it.Key, it.Value)
			}
		case *ir.TuplePayload:
			for _, f := range p.Fields {
				children = append(children, f.Value)
			}
		case *ir.VectorPayload:
			children = append(children, p.Elems...)
		}
		for _, c := range children {
			walkAll(c)
		}
	}
	for _, fn := range files[0].Graph.Funcs {
		walkStmts(fn.Body, func(s *ir.Stmt) {
			if p, ok := s.Payload.(*ir.VarDeclPayload); ok {
				walkAll(p.Init)
			}
			if p, ok := s.Payload.(*ir.ReturnPayload); ok {
				walkAll(p.Value)
			}
		})
	}
	for _, want := range []ir.ExprKind{ir.ExprVectorLit, ir.ExprListLit, ir.ExprTupleLit, ir.ExprMapLit, ir.ExprCast, ir.ExprTypeof, ir.ExprIndex, ir.ExprMember} {
		if !kinds[want] {
			t.Fatalf("missing expr kind %v in %v", want, kinds)
		}
	}
}
